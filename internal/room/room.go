package room

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/ebdonato/cockpit-board/internal/engine"
	"github.com/ebdonato/cockpit-board/internal/track"
)

type pilotRecord struct {
	id                   string
	name                 string
	color                string
	token                string
	pendingTransferToken string
	connected            bool
	seatClaimed          bool
	sockets              map[string]struct{}
	disconnectTimer      Timer
	disconnectGen        uint64
}

type subscriber struct {
	id uint64
	fn func(Notification)
}

type undoEntry struct {
	seq         int
	phase       Phase
	race        *engine.RaceState
	eventLogLen int
	description string
}

// Room is the single stateful orchestrator for the LAN Sala.
// All state mutations are serialized by a single sync.Mutex.
type Room struct {
	mu                      sync.Mutex
	clk                     Clock
	rng                     engine.RNG
	loadedTrack             *track.LoadedTrack
	seq                     int
	phase                   Phase
	pausedFromPhase         Phase
	settings                Settings
	pilots                  []*pilotRecord
	tokenIndex              map[string]*pilotRecord
	transferTokens          map[string]string // one-time transferToken -> pilotID
	socketOwner             map[string]string // socketID -> pilotID
	race                    *engine.RaceState
	intents                 map[string]*IntentEvent // pilotID -> active ephemeral intent
	transitionBuf           []EventTransition       // circular buffer of last EventBufferCapacity (100) transitions
	raceEventLog            []Event                 // canonical chronological event log for active race (truncated on Undo)
	undoStack               []undoEntry             // in-memory step-by-step Undo stack (deep-copy snapshots)
	undoBlockedByLaunchRoll bool                    // true once a 2d6 launch roll has been revealed
	autosave                AutosaveStore           // optional atomic local autosave persister
	autosaveMu              sync.Mutex              // serializes off-lock autosave disk writes
	nextPilotNum            uint64
	nextSockNum             uint64
	nextSubID               uint64
	subs                    map[uint64]subscriber
}

// New creates a new Room in lobby phase with official F-1 defaults and cryptographic RNG.
func New(loadedTrack *track.LoadedTrack, clk Clock) *Room {
	return NewWithRNG(loadedTrack, clk, engine.DefaultRNG())
}

// NewWithRNG creates a new Room with an injected deterministic RNG for testing.
func NewWithRNG(loadedTrack *track.LoadedTrack, clk Clock, rng engine.RNG) *Room {
	if clk == nil {
		clk = RealClock{}
	}
	if rng == nil {
		rng = engine.DefaultRNG()
	}
	settings := DefaultSettings()
	if loadedTrack != nil && loadedTrack.Def.DefaultLaps >= 1 && loadedTrack.Def.DefaultLaps <= 15 {
		settings.TotalLaps = loadedTrack.Def.DefaultLaps
	}
	return &Room{
		clk:         clk,
		rng:         rng,
		loadedTrack: loadedTrack,
		phase:       PhaseLobby,
		settings:    settings,
		pilots:         make([]*pilotRecord, 0, MaxPilots),
		tokenIndex:     make(map[string]*pilotRecord),
		transferTokens: make(map[string]string),
		socketOwner:    make(map[string]string),
		intents:       make(map[string]*IntentEvent),
		transitionBuf: make([]EventTransition, 0, EventBufferCapacity),
		subs:          make(map[uint64]subscriber),
	}
}

// Track returns the currently loaded track.
func (r *Room) Track() *track.LoadedTrack {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.loadedTrack
}

// SelectTrack changes the active Pista in the Lobby and broadcasts a track_selected update.
func (r *Room) SelectTrack(loaded *track.LoadedTrack) (Snapshot, error) {
	if loaded == nil {
		return Snapshot{}, newDomainError(http.StatusBadRequest, "INVALID_TRACK", "Pista inválida para seleção na Sala.")
	}
	r.mu.Lock()
	if r.phase != PhaseLobby {
		r.mu.Unlock()
		return Snapshot{}, errRoomNotInLobby("A Pista só pode ser trocada enquanto a Sala estiver no Lobby.")
	}
	r.loadedTrack = loaded
	if loaded.Def.DefaultLaps >= 1 && loaded.Def.DefaultLaps <= 15 {
		r.settings.TotalLaps = loaded.Def.DefaultLaps
	}
	r.seq++
	events := []Event{{
		Type:      "track_selected",
		TrackID:   loaded.Def.ID,
		TrackName: loaded.Def.Name,
		TrackHash: loaded.Hash,
	}}
	r.recordTransitionLocked(events)
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	r.mu.Unlock()

	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: events,
		},
	})
	return snap, nil
}

// RaceState returns a deep copy of the active race state, or nil in Lobby.
func (r *Room) RaceState() *engine.RaceState {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.race.Clone()
}

// StartRace transitions the Sala from Lobby into the official F-1 Largada sequence.
func (r *Room) StartRace() (Snapshot, error) {
	r.mu.Lock()
	if r.phase != PhaseLobby {
		r.mu.Unlock()
		return Snapshot{}, errRoomNotInLobby("A corrida só pode ser iniciada enquanto a Sala estiver no Lobby.")
	}
	if len(r.pilots) < 1 || len(r.pilots) > MaxPilots {
		r.mu.Unlock()
		return Snapshot{}, newDomainError(http.StatusConflict, "INVALID_PILOT_COUNT", "É necessário ter entre 1 e 6 Pilotos na Sala para iniciar a corrida.")
	}
	if r.loadedTrack == nil {
		r.mu.Unlock()
		return Snapshot{}, newDomainError(http.StatusConflict, "TRACK_NOT_FOUND", "Nenhuma Pista carregada na Sala.")
	}

	inputs := make([]engine.PilotInput, len(r.pilots))
	for i, p := range r.pilots {
		inputs[i] = engine.PilotInput{ID: p.id, Name: p.name, Color: p.color}
	}

	raceState, engEvents, err := engine.NewRace(r.loadedTrack, inputs, r.settings.toEngineSettings(), r.rng)
	if err != nil {
		r.mu.Unlock()
		return Snapshot{}, wrapEngineError(err)
	}

	r.race = raceState
	r.phase = Phase(raceState.Phase)
	r.pausedFromPhase = ""
	r.intents = make(map[string]*IntentEvent)
	r.undoStack = nil
	r.undoBlockedByLaunchRoll = false
	r.seq++
	events := fromEngineEvents(engEvents)
	r.raceEventLog = append([]Event(nil), events...)
	r.recordTransitionLocked(events)
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	asStore, asBytes, asClear := r.prepareAutosaveLocked()
	r.mu.Unlock()

	r.flushAutosave(asStore, asBytes, asClear)
	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: events,
		},
	})
	return snap, nil
}

// ValidateExpectedSeq checks an optional optimistic concurrency sequence number (Spec §5).
// Returns 409 STALE_STATE when expectedSeq is non-nil and does not match the current room seq.
func (r *Room) ValidateExpectedSeq(expectedSeq *int) error {
	if expectedSeq == nil {
		return nil
	}
	r.mu.Lock()
	currentSeq := r.seq
	r.mu.Unlock()
	if *expectedSeq != currentSeq {
		return &DomainError{
			HTTPStatus: http.StatusConflict,
			Code:       "STALE_STATE",
			Message:    "O estado da Sala foi atualizado por outra ação. Sincronize e tente novamente.",
			Details:    map[string]any{"currentSeq": currentSeq, "expectedSeq": *expectedSeq},
		}
	}
	return nil
}

// ExecutePilotAction validates expectedSeq (409 STALE_STATE on mismatch), applies the pilot command,
// clears active intents, advances seq, and broadcasts state_update.
func (r *Room) ExecutePilotAction(token string, expectedSeq int, action engine.ActionInput) (ActionResult, error) {
	r.mu.Lock()
	p, ok := r.tokenIndex[token]
	if !ok {
		r.mu.Unlock()
		return ActionResult{}, newDomainError(http.StatusUnauthorized, "UNAUTHORIZED", "Sessão de Piloto inválida ou expirada.")
	}
	if expectedSeq != r.seq {
		currentSeq := r.seq
		r.mu.Unlock()
		return ActionResult{}, &DomainError{
			HTTPStatus: http.StatusConflict,
			Code:       "STALE_STATE",
			Message:    "O estado da Sala foi atualizado por outra ação. Sincronize e tente novamente.",
			Details:    map[string]any{"currentSeq": currentSeq, "expectedSeq": expectedSeq},
		}
	}
	if r.race == nil {
		r.mu.Unlock()
		return ActionResult{}, newDomainError(http.StatusConflict, "NO_ACTIVE_RACE", "Não há corrida ativa na Sala.")
	}
	if r.phase == PhasePaused {
		r.mu.Unlock()
		return ActionResult{}, newDomainError(http.StatusConflict, "RACE_PAUSED", "A corrida está pausada pelo Anfitrião.")
	}
	if r.phase == PhaseSeatClaim {
		r.mu.Unlock()
		return ActionResult{}, newDomainError(http.StatusConflict, "SEAT_CLAIM_IN_PROGRESS", "Aguardando a conclusão da Retomada de Assentos pelo Anfitrião.")
	}

	prevSeq := r.seq
	prevPhase := r.phase
	prevLogLen := len(r.raceEventLog)
	var prevRace *engine.RaceState
	if action.Type != engine.ActionRollLaunch {
		prevRace = r.race.Clone()
	}

	nextState, engEvents, err := engine.ApplyAction(r.loadedTrack, r.race, p.id, action, r.rng)
	if err != nil {
		r.mu.Unlock()
		return ActionResult{}, wrapEngineError(err)
	}

	if action.Type == engine.ActionRollLaunch {
		// Revealed 2d6 launch rolls cannot be undone; clear stack and raise barrier.
		r.undoStack = nil
		r.undoBlockedByLaunchRoll = true
	} else {
		r.undoStack = append(r.undoStack, undoEntry{
			seq:         prevSeq,
			phase:       prevPhase,
			race:        prevRace,
			eventLogLen: prevLogLen,
			description: describePilotAction(p.name, action),
		})
	}

	pilotID := p.id
	_, hadIntent := r.intents[pilotID]
	delete(r.intents, pilotID)

	r.race = nextState
	r.phase = Phase(nextState.Phase)
	r.seq++
	events := fromEngineEvents(engEvents)
	r.raceEventLog = append(r.raceEventLog, events...)
	r.recordTransitionLocked(events)
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	asStore, asBytes, asClear := r.prepareAutosaveLocked()
	r.mu.Unlock()

	r.flushAutosave(asStore, asBytes, asClear)
	if hadIntent {
		dispatch(subs, Notification{
			Intent: &IntentEvent{
				Type:     "intent",
				PilotID:  pilotID,
				ActionID: nil,
				Preview:  nil,
			},
		})
	}
	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: events,
		},
	})

	return ActionResult{
		Seq:    snap.Seq,
		Room:   snap,
		Events: events,
	}, nil
}

// SetPilotIntent publishes or clears an ephemeral live intent preview for the authenticated pilot
// WITHOUT incrementing seq.
func (r *Room) SetPilotIntent(token string, actionID *string) (IntentEvent, error) {
	r.mu.Lock()
	p, ok := r.tokenIndex[token]
	if !ok {
		r.mu.Unlock()
		return IntentEvent{}, newDomainError(http.StatusUnauthorized, "UNAUTHORIZED", "Sessão de Piloto inválida ou expirada.")
	}
	pilotID := p.id

	// Clearing intent is always allowed.
	if actionID == nil || *actionID == "" {
		delete(r.intents, pilotID)
		evt := IntentEvent{
			Type:     "intent",
			PilotID:  pilotID,
			ActionID: nil,
			Preview:  nil,
		}
		subs := r.copySubsLocked()
		r.mu.Unlock()
		dispatch(subs, Notification{Intent: &evt})
		return evt, nil
	}

	if r.race == nil {
		r.mu.Unlock()
		return IntentEvent{}, newDomainError(http.StatusConflict, "NO_ACTIVE_RACE", "Não há corrida ativa na Sala.")
	}
	if r.phase == PhasePaused {
		r.mu.Unlock()
		return IntentEvent{}, newDomainError(http.StatusConflict, "RACE_PAUSED", "A corrida está pausada pelo Anfitrião.")
	}
	if r.phase == PhaseSeatClaim {
		r.mu.Unlock()
		return IntentEvent{}, newDomainError(http.StatusConflict, "SEAT_CLAIM_IN_PROGRESS", "Aguardando a conclusão da Retomada de Assentos pelo Anfitrião.")
	}

	actions := engine.AvailableActions(r.loadedTrack, r.race, pilotID)
	var matched *engine.AvailableAction
	for i := range actions {
		if actions[i].ActionID == *actionID {
			matched = &actions[i]
			break
		}
	}
	if matched == nil {
		r.mu.Unlock()
		return IntentEvent{}, newDomainError(http.StatusBadRequest, "INVALID_INTENT", "Ação de intenção inválida ou fora do turno atual.")
	}

	idCopy := matched.ActionID
	preview := &IntentPreview{
		Type:              matched.Type,
		TireType:          matched.TireType,
		RepairTrack:       matched.RepairTrack,
		RepairKind:        matched.RepairKind,
		Gear:              matched.Gear,
		UseBrake:          matched.UseBrake,
		Direction:         matched.Direction,
		RelativeAngleDeg:  matched.RelativeAngleDeg,
		Steps:             matched.Steps,
		From:              matched.From,
		Path:              append([]track.HexCoord(nil), matched.Path...),
		Destination:       matched.Destination,
		Outcome:           matched.Outcome,
		CausesAbandonment: matched.CausesAbandonment,
		TriggersRestart:   matched.TriggersRestart,
		GravelExitTo:      matched.GravelExitTo,
	}
	evt := IntentEvent{
		Type:     "intent",
		PilotID:  pilotID,
		ActionID: &idCopy,
		Preview:  preview,
	}
	evtCopy := evt
	r.intents[pilotID] = &evtCopy
	subs := r.copySubsLocked()
	r.mu.Unlock()

	dispatch(subs, Notification{Intent: &evt})
	return evt, nil
}

// AvailableActionsForPilot returns precomputed legal actions for the authenticated pilot token.
func (r *Room) AvailableActionsForPilot(token string) []engine.AvailableAction {
	if token == "" {
		return []engine.AvailableAction{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.tokenIndex[token]
	if !ok || r.race == nil || r.phase == PhasePaused || r.phase == PhaseSeatClaim {
		return []engine.AvailableAction{}
	}
	return engine.AvailableActions(r.loadedTrack, r.race, p.id)
}

// AvailableActionsForPilotID returns precomputed legal actions by pilotID (used during WS fan-out).
func (r *Room) AvailableActionsForPilotID(pilotID string) []engine.AvailableAction {
	if pilotID == "" {
		return []engine.AvailableAction{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.race == nil || r.phase == PhasePaused || r.phase == PhaseSeatClaim {
		return []engine.AvailableAction{}
	}
	return engine.AvailableActions(r.loadedTrack, r.race, pilotID)
}

// Snapshot returns a deep copy of the current RoomSnapshot.
func (r *Room) Snapshot() Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshotLocked()
}

// PauseRace suspends an active race (starting or racing), clearing live intents and blocking pilot commands.
func (r *Room) PauseRace() (Snapshot, error) {
	r.mu.Lock()
	if r.phase == PhasePaused {
		r.mu.Unlock()
		return Snapshot{}, newDomainError(http.StatusConflict, "RACE_ALREADY_PAUSED", "A corrida já está pausada.")
	}
	if r.race == nil || (r.phase != PhaseStarting && r.phase != PhaseRacing) {
		r.mu.Unlock()
		return Snapshot{}, newDomainError(http.StatusConflict, "INVALID_PHASE", "A corrida só pode ser pausada durante a largada ou em andamento.")
	}

	r.pausedFromPhase = r.phase
	r.phase = PhasePaused
	r.race.Phase = engine.PhasePaused

	clearedIntents := r.clearAllIntentsLocked()
	r.seq++
	events := []Event{{Type: "race_paused"}}
	r.recordTransitionLocked(events)
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	asStore, asBytes, asClear := r.prepareAutosaveLocked()
	r.mu.Unlock()

	r.flushAutosave(asStore, asBytes, asClear)
	for _, intentEvt := range clearedIntents {
		ev := intentEvt
		dispatch(subs, Notification{Intent: &ev})
	}
	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: events,
		},
	})
	return snap, nil
}

// ResumeRace resumes a paused race (or releases Retomada de Assentos once all active seats are claimed, US #60).
func (r *Room) ResumeRace() (Snapshot, error) {
	r.mu.Lock()
	if r.race == nil || (r.phase != PhasePaused && r.phase != PhaseSeatClaim) {
		r.mu.Unlock()
		return Snapshot{}, newDomainError(http.StatusConflict, "RACE_NOT_PAUSED", "A corrida não está pausada no momento.")
	}

	if r.phase == PhaseSeatClaim {
		unclaimed := make([]string, 0, len(r.pilots))
		for _, p := range r.pilots {
			car := r.race.CarByPilotID(p.id)
			if car == nil || car.Status == engine.CarStatusFinished || car.Status == engine.CarStatusAbandoned {
				continue
			}
			if !p.seatClaimed {
				unclaimed = append(unclaimed, p.name)
			}
		}
		if len(unclaimed) > 0 {
			r.mu.Unlock()
			return Snapshot{}, &DomainError{
				HTTPStatus: http.StatusConflict,
				Code:       "UNCLAIMED_ACTIVE_SEATS",
				Message:    fmt.Sprintf("Ainda há assentos ativos aguardando reivindicação: %s. Aguarde os Pilotos ou declare Abandono manual.", strings.Join(unclaimed, ", ")),
				Details:    map[string]any{"unclaimed": unclaimed},
			}
		}
	}

	targetPhase := r.pausedFromPhase
	if targetPhase != PhaseStarting && targetPhase != PhaseRacing {
		if r.race.Subphase != engine.SubphaseNone {
			targetPhase = PhaseStarting
		} else {
			targetPhase = PhaseRacing
		}
	}
	r.pausedFromPhase = ""
	r.phase = targetPhase
	r.race.Phase = engine.Phase(targetPhase)
	r.seq++
	events := []Event{{Type: "race_resumed", Phase: targetPhase}}
	r.recordTransitionLocked(events)
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	asStore, asBytes, asClear := r.prepareAutosaveLocked()
	r.mu.Unlock()

	r.flushAutosave(asStore, asBytes, asClear)
	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: events,
		},
	})
	return snap, nil
}

func (r *Room) clearAllIntentsLocked() []IntentEvent {
	if len(r.intents) == 0 {
		return nil
	}
	cleared := make([]IntentEvent, 0, len(r.intents))
	for pid := range r.intents {
		cleared = append(cleared, IntentEvent{
			Type:     "intent",
			PilotID:  pid,
			ActionID: nil,
			Preview:  nil,
		})
	}
	r.intents = make(map[string]*IntentEvent)
	return cleared
}

// EventsSince returns buffered transitions strictly after sinceSeq from the 100-entry circular buffer.
func (r *Room) EventsSince(sinceSeq int) EventsResponse {
	if sinceSeq < 0 {
		sinceSeq = 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	oldestSeq := 0
	if len(r.transitionBuf) > 0 {
		oldestSeq = r.transitionBuf[0].Seq
	}
	truncated := len(r.transitionBuf) > 0 && sinceSeq < oldestSeq-1

	transitions := make([]EventTransition, 0, len(r.transitionBuf))
	for _, tr := range r.transitionBuf {
		if tr.Seq > sinceSeq {
			evCopy := make([]Event, len(tr.Events))
			copy(evCopy, tr.Events)
			transitions = append(transitions, EventTransition{
				Seq:    tr.Seq,
				Events: evCopy,
			})
		}
	}

	return EventsResponse{
		CurrentSeq:  r.seq,
		OldestSeq:   oldestSeq,
		Truncated:   truncated,
		Transitions: transitions,
	}
}

func (r *Room) recordTransitionLocked(events []Event) {
	evCopy := make([]Event, len(events))
	copy(evCopy, events)
	if len(r.transitionBuf) >= EventBufferCapacity {
		copy(r.transitionBuf, r.transitionBuf[1:])
		r.transitionBuf[len(r.transitionBuf)-1] = EventTransition{Seq: r.seq, Events: evCopy}
		return
	}
	r.transitionBuf = append(r.transitionBuf, EventTransition{Seq: r.seq, Events: evCopy})
}

// RaceEventLog returns a copy of the canonical chronological event log for the active race.
// Reverted events from Undo are already truncated from this log.
func (r *Room) RaceEventLog() []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Event, len(r.raceEventLog))
	copy(out, r.raceEventLog)
	return out
}

// Undo reverts the most recent reversible step from the in-memory Undo stack,
// truncates reverted events from the canonical race event log, clears stale intents,
// increments seq, and broadcasts undo_applied. Explicitly blocks reverting revealed 2d6 launch rolls.
func (r *Room) Undo() (ActionResult, error) {
	r.mu.Lock()
	if r.race == nil || r.phase == PhaseLobby {
		r.mu.Unlock()
		return ActionResult{}, newDomainError(http.StatusConflict, "NO_ACTIVE_RACE", "Não há corrida ativa para desfazer.")
	}
	if len(r.undoStack) == 0 {
		blocked := r.undoBlockedByLaunchRoll
		r.mu.Unlock()
		if blocked {
			return ActionResult{}, newDomainError(http.StatusConflict, "UNDO_BLOCKED_LAUNCH_ROLL", "Não é possível desfazer rolagens 2d6 já reveladas da largada.")
		}
		return ActionResult{}, newDomainError(http.StatusConflict, "NOTHING_TO_UNDO", "Não há ações anteriores disponíveis para desfazer nesta sessão.")
	}

	entry := r.undoStack[len(r.undoStack)-1]
	r.undoStack = r.undoStack[:len(r.undoStack)-1]

	revertedCount := 0
	if entry.eventLogLen <= len(r.raceEventLog) {
		revertedCount = len(r.raceEventLog) - entry.eventLogLen
		r.raceEventLog = append([]Event(nil), r.raceEventLog[:entry.eventLogLen]...)
	}

	restored := entry.race.Clone()
	if r.phase == PhasePaused {
		r.pausedFromPhase = entry.phase
		restored.Phase = engine.PhasePaused
	} else {
		r.phase = entry.phase
		restored.Phase = engine.Phase(entry.phase)
	}
	r.race = restored

	clearedIntents := r.clearAllIntentsLocked()
	r.seq++

	revertedSeq := entry.seq
	newDepth := len(r.undoStack)
	ev := Event{
		Type:                "undo_applied",
		RevertedSeq:         &revertedSeq,
		UndoDepth:           &newDepth,
		RevertedEventsCount: &revertedCount,
		Reason:              entry.description,
	}
	events := []Event{ev}
	r.recordTransitionLocked(events)
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	asStore, asBytes, asClear := r.prepareAutosaveLocked()
	r.mu.Unlock()

	r.flushAutosave(asStore, asBytes, asClear)
	for _, intentEvt := range clearedIntents {
		ie := intentEvt
		dispatch(subs, Notification{Intent: &ie})
	}
	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: events,
		},
	})

	return ActionResult{
		Seq:    snap.Seq,
		Room:   snap,
		Events: events,
	}, nil
}

func describePilotAction(pilotName string, action engine.ActionInput) string {
	switch action.Type {
	case engine.ActionChooseTire:
		return fmt.Sprintf("Escolha de pneu de %s", pilotName)
	case engine.ActionMove:
		return fmt.Sprintf("Movimento de %s", pilotName)
	case engine.ActionOilStraighten:
		return fmt.Sprintf("Endireitamento de %s após Derrapagem", pilotName)
	case engine.ActionGravelReturn:
		return fmt.Sprintf("Retorno de %s da Brita", pilotName)
	case engine.ActionPitRepair, engine.ActionPitChangeTire, engine.ActionPitRequestRelease:
		return fmt.Sprintf("Ação de Pit-Stop de %s", pilotName)
	case engine.ActionStayStopped:
		return fmt.Sprintf("Permanência em Ponto Morto de %s", pilotName)
	default:
		return fmt.Sprintf("Ação de %s", pilotName)
	}
}

// CreateTransferToken immediately invalidates the pilot's old session token and issues a single-use transfer token.
func (r *Room) CreateTransferToken(pilotID string) (TransferResult, error) {
	transferToken, err := randomHexToken(32)
	if err != nil {
		return TransferResult{}, newDomainError(http.StatusInternalServerError, "INTERNAL_ERROR", "Não foi possível gerar o código de transferência.")
	}

	r.mu.Lock()
	var p *pilotRecord
	for _, cand := range r.pilots {
		if cand.id == pilotID {
			p = cand
			break
		}
	}
	if p == nil {
		r.mu.Unlock()
		return TransferResult{}, newDomainError(http.StatusNotFound, "PILOT_NOT_FOUND", "Piloto não encontrado na Sala.")
	}

	oldToken := p.token
	if oldToken != "" {
		delete(r.tokenIndex, oldToken)
		p.token = ""
	}
	if p.pendingTransferToken != "" {
		delete(r.transferTokens, p.pendingTransferToken)
	}
	r.cancelDisconnectTimerLocked(p)
	for sockID := range p.sockets {
		delete(r.socketOwner, sockID)
	}
	p.sockets = make(map[string]struct{})
	wasConnected := p.connected
	p.connected = false
	p.seatClaimed = false

	p.pendingTransferToken = transferToken
	r.transferTokens[transferToken] = p.id

	r.seq++
	events := []Event{{Type: "pilot_transfer_created", PilotID: p.id}}
	r.recordTransitionLocked(events)
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	res := TransferResult{
		PilotID:       p.id,
		PilotName:     p.name,
		PilotColor:    p.color,
		TransferToken: transferToken,
	}
	r.mu.Unlock()

	if oldToken != "" {
		dispatch(subs, Notification{
			SessionInvalidated: &SessionInvalidatedNotification{
				Tokens:  []string{oldToken},
				Code:    "SESSION_TRANSFERRED",
				Message: "Seu carro foi transferido para outro aparelho pelo Anfitrião.",
			},
		})
	}
	if wasConnected {
		dispatch(subs, Notification{
			Presence: &PresenceEvent{Type: "presence", PilotID: res.PilotID, Connected: false},
		})
	}
	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: events,
		},
	})
	return res, nil
}

// ClaimTransfer consumes a single-use transfer token and issues a brand-new session token
// for the target car without losing any race state.
func (r *Room) ClaimTransfer(transferToken string) (JoinResult, error) {
	transferToken = strings.TrimSpace(transferToken)
	if transferToken == "" {
		return JoinResult{}, newDomainError(http.StatusUnauthorized, "INVALID_TRANSFER_TOKEN", "Código de transferência inválido ou já utilizado.")
	}
	newToken, err := randomHexToken(32)
	if err != nil {
		return JoinResult{}, newDomainError(http.StatusInternalServerError, "INTERNAL_ERROR", "Não foi possível gerar o novo token de sessão.")
	}

	r.mu.Lock()
	pilotID, ok := r.transferTokens[transferToken]
	if !ok {
		r.mu.Unlock()
		return JoinResult{}, newDomainError(http.StatusUnauthorized, "INVALID_TRANSFER_TOKEN", "Código de transferência inválido, expirado ou já utilizado.")
	}
	// Single-use: consume immediately.
	delete(r.transferTokens, transferToken)

	var p *pilotRecord
	for _, cand := range r.pilots {
		if cand.id == pilotID {
			p = cand
			break
		}
	}
	if p == nil {
		r.mu.Unlock()
		return JoinResult{}, newDomainError(http.StatusNotFound, "PILOT_NOT_FOUND", "Piloto não encontrado na Sala.")
	}

	if p.token != "" {
		delete(r.tokenIndex, p.token)
	}
	p.pendingTransferToken = ""
	p.token = newToken
	p.seatClaimed = true
	r.tokenIndex[newToken] = p

	r.seq++
	events := []Event{{Type: "pilot_transferred", PilotID: p.id}}
	r.recordTransitionLocked(events)
	summary := p.summary()
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	r.mu.Unlock()

	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: events,
		},
	})

	return JoinResult{
		PilotID: summary.ID,
		Token:   newToken,
		Pilot:   summary,
	}, nil
}

// HostExtras returns host-only status fields.
func (r *Room) HostExtras() HostExtras {
	r.mu.Lock()
	canUndo := r.race != nil && r.phase != PhaseLobby && r.phase != PhaseSeatClaim && len(r.undoStack) > 0
	blocked := r.race != nil && r.phase != PhaseLobby && r.phase != PhaseSeatClaim && !canUndo && r.undoBlockedByLaunchRoll
	depth := len(r.undoStack)
	store := r.autosave
	r.mu.Unlock()

	extras := HostExtras{
		CanUndo:             canUndo,
		UndoDepth:           depth,
		UndoBlockedByLaunch: blocked,
	}
	if store != nil {
		st := store.Status()
		extras.Autosave = &st
	}
	return extras
}

// SetPhase updates the room phase (used by race transitions and tests).
func (r *Room) SetPhase(phase Phase) {
	r.mu.Lock()
	r.phase = phase
	r.seq++
	r.recordTransitionLocked([]Event{})
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	r.mu.Unlock()

	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: []Event{},
		},
	})
}

// Subscribe registers a listener notified on state updates and presence changes.
func (r *Room) Subscribe(fn func(Notification)) func() {
	r.mu.Lock()
	r.nextSubID++
	id := r.nextSubID
	r.subs[id] = subscriber{id: id, fn: fn}
	r.mu.Unlock()

	return func() {
		r.mu.Lock()
		delete(r.subs, id)
		r.mu.Unlock()
	}
}

// JoinPilot adds a new Piloto in the Lobby with an exclusive car color.
func (r *Room) JoinPilot(rawName, color string) (JoinResult, error) {
	name, err := validatePilotName(rawName)
	if err != nil {
		return JoinResult{}, err
	}
	if !isValidCarColor(color) {
		return JoinResult{}, newDomainError(http.StatusBadRequest, "INVALID_COLOR", "Equipe inválida. Escolha uma das 10 Equipes oficiais.")
	}

	token, err := randomHexToken(32)
	if err != nil {
		return JoinResult{}, newDomainError(http.StatusInternalServerError, "INTERNAL_ERROR", "Não foi possível gerar o token de sessão do Piloto.")
	}

	r.mu.Lock()
	if r.phase != PhaseLobby {
		r.mu.Unlock()
		return JoinResult{}, errRoomNotInLobby("A corrida já está em andamento. Não é possível entrar na Sala agora.")
	}
	if len(r.pilots) >= MaxPilots {
		r.mu.Unlock()
		return JoinResult{}, newDomainError(http.StatusConflict, "ROOM_FULL", "A Sala já atingiu o limite máximo de 6 Pilotos.")
	}
	if r.colorTakenLocked(color, "") {
		r.mu.Unlock()
		return JoinResult{}, newDomainError(http.StatusConflict, "COLOR_ALREADY_TAKEN", "A Equipe escolhida já está ocupada por outro Piloto.")
	}

	r.nextPilotNum++
	p := &pilotRecord{
		id:          fmt.Sprintf("pilot-%d", r.nextPilotNum),
		name:        name,
		color:       color,
		token:       token,
		connected:   false,
		seatClaimed: true,
		sockets:     make(map[string]struct{}),
	}
	r.pilots = append(r.pilots, p)
	r.tokenIndex[token] = p
	r.seq++

	summary := p.summary()
	events := []Event{{
		Type:    "pilot_joined",
		PilotID: summary.ID,
		Name:    summary.Name,
		Color:   summary.Color,
	}}
	r.recordTransitionLocked(events)
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	r.mu.Unlock()

	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: events,
		},
	})

	return JoinResult{
		PilotID: summary.ID,
		Token:   token,
		Pilot:   summary,
	}, nil
}

// AuthenticatePilot validates a bearer token and returns the pilot's view.
func (r *Room) AuthenticatePilot(token string) (PilotView, bool) {
	if token == "" {
		return PilotView{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.tokenIndex[token]
	if !ok {
		return PilotView{}, false
	}
	return p.view(), true
}

// UpdatePilotProfile updates the authenticated pilot's name and/or color in the Lobby.
func (r *Room) UpdatePilotProfile(token string, patch ProfilePatch) (PilotSummary, error) {
	if patch.Name == nil && patch.Color == nil {
		return PilotSummary{}, newDomainError(http.StatusBadRequest, "INVALID_REQUEST", "Informe ao menos o nome ou a Equipe para atualizar o perfil do Piloto.")
	}

	var validatedName string
	if patch.Name != nil {
		var err error
		validatedName, err = validatePilotName(*patch.Name)
		if err != nil {
			return PilotSummary{}, err
		}
	}
	if patch.Color != nil && !isValidCarColor(*patch.Color) {
		return PilotSummary{}, newDomainError(http.StatusBadRequest, "INVALID_COLOR", "Equipe inválida. Escolha uma das 10 Equipes oficiais.")
	}

	r.mu.Lock()
	p, ok := r.tokenIndex[token]
	if !ok {
		r.mu.Unlock()
		return PilotSummary{}, newDomainError(http.StatusUnauthorized, "UNAUTHORIZED", "Sessão de Piloto inválida ou expirada.")
	}
	if r.phase != PhaseLobby {
		r.mu.Unlock()
		return PilotSummary{}, errRoomNotInLobby("Nome e Equipe só podem ser editados enquanto a Sala estiver no Lobby.")
	}
	if patch.Color != nil && r.colorTakenLocked(*patch.Color, p.id) {
		r.mu.Unlock()
		return PilotSummary{}, newDomainError(http.StatusConflict, "COLOR_ALREADY_TAKEN", "A Equipe escolhida já está ocupada por outro Piloto.")
	}

	if patch.Name != nil {
		p.name = validatedName
	}
	if patch.Color != nil {
		p.color = *patch.Color
	}
	r.seq++

	summary := p.summary()
	events := []Event{{
		Type:    "pilot_updated",
		PilotID: summary.ID,
		Name:    summary.Name,
		Color:   summary.Color,
	}}
	r.recordTransitionLocked(events)
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	r.mu.Unlock()

	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: events,
		},
	})
	return summary, nil
}

// LeavePilot unlinks the device belonging to token (removing the pilot in Lobby).
func (r *Room) LeavePilot(token string) error {
	r.mu.Lock()
	p, ok := r.tokenIndex[token]
	if !ok {
		r.mu.Unlock()
		return newDomainError(http.StatusUnauthorized, "UNAUTHORIZED", "Sessão de Piloto inválida ou expirada.")
	}

	pilotID := p.id
	revokedToken := p.token
	if r.phase == PhaseLobby {
		r.removePilotLocked(p)
		r.seq++
		events := []Event{{Type: "pilot_left", PilotID: pilotID}}
		r.recordTransitionLocked(events)
		snap := r.snapshotLocked()
		subs := r.copySubsLocked()
		r.mu.Unlock()

		if revokedToken != "" {
			dispatch(subs, Notification{
				SessionInvalidated: &SessionInvalidatedNotification{
					Tokens:  []string{revokedToken},
					Code:    "PILOT_LEFT",
					Message: "Você saiu da Sala ou desvinculou este aparelho.",
				},
			})
		}
		dispatch(subs, Notification{
			StateUpdate: &StateUpdateNotification{
				Seq:    snap.Seq,
				Room:   snap,
				Events: events,
			},
		})
		return nil
	}

	// Outside lobby: unlink device without deleting the car.
	delete(r.tokenIndex, p.token)
	p.token = ""
	r.cancelDisconnectTimerLocked(p)
	for sockID := range p.sockets {
		delete(r.socketOwner, sockID)
	}
	p.sockets = make(map[string]struct{})
	wasConnected := p.connected
	p.connected = false
	p.seatClaimed = false
	r.seq++
	events := []Event{{Type: "pilot_left", PilotID: pilotID}}
	r.recordTransitionLocked(events)
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	r.mu.Unlock()

	if revokedToken != "" {
		dispatch(subs, Notification{
			SessionInvalidated: &SessionInvalidatedNotification{
				Tokens:  []string{revokedToken},
				Code:    "PILOT_LEFT",
				Message: "Você saiu da Sala ou desvinculou este aparelho.",
			},
		})
	}
	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: events,
		},
	})
	if wasConnected {
		dispatch(subs, Notification{
			Presence: &PresenceEvent{Type: "presence", PilotID: pilotID, Connected: false},
		})
	}
	return nil
}

// RemovePilot removes a pilot from the Lobby, or releases a claimed seat during Retomada de Assentos (Anfitrião action).
func (r *Room) RemovePilot(pilotID string) error {
	r.mu.Lock()
	if r.phase != PhaseLobby && r.phase != PhaseSeatClaim {
		r.mu.Unlock()
		return errRoomNotInLobby("Só é possível remover Pilotos no Lobby ou desvincular assentos durante a Retomada de Assentos.")
	}
	var target *pilotRecord
	for _, p := range r.pilots {
		if p.id == pilotID {
			target = p
			break
		}
	}
	if target == nil {
		r.mu.Unlock()
		return newDomainError(http.StatusNotFound, "PILOT_NOT_FOUND", "Piloto não encontrado na Sala.")
	}

	if r.phase == PhaseSeatClaim {
		revokedToken := target.token
		if revokedToken != "" {
			delete(r.tokenIndex, revokedToken)
			target.token = ""
		}
		r.cancelDisconnectTimerLocked(target)
		for sockID := range target.sockets {
			delete(r.socketOwner, sockID)
		}
		target.sockets = make(map[string]struct{})
		wasConnected := target.connected
		target.connected = false
		target.seatClaimed = false
		r.seq++
		events := []Event{{Type: "seat_released", PilotID: pilotID}}
		r.recordTransitionLocked(events)
		snap := r.snapshotLocked()
		subs := r.copySubsLocked()
		r.mu.Unlock()

		if revokedToken != "" {
			dispatch(subs, Notification{
				SessionInvalidated: &SessionInvalidatedNotification{
					Tokens:  []string{revokedToken},
					Code:    "SEAT_RELEASED",
					Message: "O Anfitrião desvinculou este assento na Retomada de Assentos.",
				},
			})
		}
		if wasConnected {
			dispatch(subs, Notification{
				Presence: &PresenceEvent{Type: "presence", PilotID: pilotID, Connected: false},
			})
		}
		dispatch(subs, Notification{
			StateUpdate: &StateUpdateNotification{
				Seq:    snap.Seq,
				Room:   snap,
				Events: events,
			},
		})
		return nil
	}

	removedToken := target.token
	r.removePilotLocked(target)
	r.seq++
	events := []Event{{Type: "pilot_removed", PilotID: pilotID}}
	r.recordTransitionLocked(events)
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	r.mu.Unlock()

	if removedToken != "" {
		dispatch(subs, Notification{
			SessionInvalidated: &SessionInvalidatedNotification{
				Tokens:  []string{removedToken},
				Code:    "PILOT_REMOVED",
				Message: "Você foi removido do Lobby pelo Anfitrião.",
			},
		})
	}
	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: events,
		},
	})
	return nil
}

// UpdateSettings updates the 5 official Sala settings in the Lobby (Anfitrião action).
func (r *Room) UpdateSettings(patch SettingsPatch) (Settings, error) {
	if patch.TotalLaps == nil && patch.WeatherDeck == nil && patch.MaxTurnAngleDeg == nil &&
		patch.TurnOrder == nil && patch.FinishRule == nil {
		return Settings{}, newDomainError(http.StatusBadRequest, "INVALID_REQUEST", "Informe ao menos uma configuração da Sala para atualizar.")
	}

	r.mu.Lock()
	if r.phase != PhaseLobby {
		r.mu.Unlock()
		return Settings{}, errRoomNotInLobby("As configurações da Sala só podem ser alteradas no Lobby.")
	}

	next := r.settings
	if patch.TotalLaps != nil {
		if *patch.TotalLaps < 1 || *patch.TotalLaps > 15 {
			r.mu.Unlock()
			return Settings{}, newDomainError(http.StatusBadRequest, "INVALID_SETTINGS", "O total de voltas deve estar entre 1 e 15.")
		}
		next.TotalLaps = *patch.TotalLaps
	}
	if patch.WeatherDeck != nil {
		if patch.WeatherDeck.Sun < 0 || patch.WeatherDeck.Rain < 0 || patch.WeatherDeck.Sun+patch.WeatherDeck.Rain != 12 {
			r.mu.Unlock()
			return Settings{}, newDomainError(http.StatusBadRequest, "INVALID_SETTINGS", "O baralho climático deve somar exatamente 12 cartas entre Sol e Chuva.")
		}
		next.WeatherDeck = *patch.WeatherDeck
	}
	if patch.MaxTurnAngleDeg != nil {
		if *patch.MaxTurnAngleDeg != 60 && *patch.MaxTurnAngleDeg != 120 {
			r.mu.Unlock()
			return Settings{}, newDomainError(http.StatusBadRequest, "INVALID_SETTINGS", "O ângulo máximo de curva deve ser 60° ou 120° (180° é sempre proibido).")
		}
		next.MaxTurnAngleDeg = *patch.MaxTurnAngleDeg
	}
	if patch.TurnOrder != nil {
		if *patch.TurnOrder != TurnOrderFixed && *patch.TurnOrder != TurnOrderDynamic {
			r.mu.Unlock()
			return Settings{}, newDomainError(http.StatusBadRequest, "INVALID_SETTINGS", "A ordem de turnos deve ser fixa ou dinâmica.")
		}
		next.TurnOrder = *patch.TurnOrder
	}
	if patch.FinishRule != nil {
		if *patch.FinishRule != FinishRuleAllFinish && *patch.FinishRule != FinishRuleFirstCrosses {
			r.mu.Unlock()
			return Settings{}, newDomainError(http.StatusBadRequest, "INVALID_SETTINGS", "A condição de encerramento informada é inválida.")
		}
		next.FinishRule = *patch.FinishRule
	}

	r.settings = next
	r.seq++
	settingsCopy := next
	events := []Event{{
		Type:     "settings_updated",
		Settings: &settingsCopy,
	}}
	r.recordTransitionLocked(events)
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	r.mu.Unlock()

	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: events,
		},
	})
	return next, nil
}

// ConnectPilotSocket registers an authenticated WebSocket for a Piloto.
// Supports multiple simultaneous sockets per token and emits presence outside seq.
func (r *Room) ConnectPilotSocket(token string) (string, PilotView, bool) {
	if token == "" {
		return "", PilotView{}, false
	}

	r.mu.Lock()
	p, ok := r.tokenIndex[token]
	if !ok {
		r.mu.Unlock()
		return "", PilotView{}, false
	}

	r.nextSockNum++
	sockID := fmt.Sprintf("sock-%d", r.nextSockNum)
	p.sockets[sockID] = struct{}{}
	r.socketOwner[sockID] = p.id
	r.cancelDisconnectTimerLocked(p)

	becameConnected := false
	if !p.connected {
		p.connected = true
		becameConnected = true
	}
	view := p.view()
	subs := r.copySubsLocked()
	r.mu.Unlock()

	if becameConnected {
		dispatch(subs, Notification{
			Presence: &PresenceEvent{
				Type:      "presence",
				PilotID:   view.PilotID,
				Connected: true,
			},
		})
	}
	return sockID, view, true
}

// DisconnectPilotSocket unregisters a WebSocket and starts the ~4 s grace timer when 0 sockets remain.
func (r *Room) DisconnectPilotSocket(sockID string) {
	if sockID == "" {
		return
	}
	r.mu.Lock()
	pilotID, ok := r.socketOwner[sockID]
	if !ok {
		r.mu.Unlock()
		return
	}
	delete(r.socketOwner, sockID)

	var p *pilotRecord
	for _, cand := range r.pilots {
		if cand.id == pilotID {
			p = cand
			break
		}
	}
	if p == nil {
		r.mu.Unlock()
		return
	}
	delete(p.sockets, sockID)
	if len(p.sockets) > 0 || !p.connected {
		r.mu.Unlock()
		return
	}

	r.cancelDisconnectTimerLocked(p)
	p.disconnectGen++
	gen := p.disconnectGen
	p.disconnectTimer = r.clk.AfterFunc(GracePeriod, func() {
		r.handleDisconnectTimeout(pilotID, gen)
	})
	r.mu.Unlock()
}

func (r *Room) handleDisconnectTimeout(pilotID string, gen uint64) {
	r.mu.Lock()
	var p *pilotRecord
	for _, cand := range r.pilots {
		if cand.id == pilotID {
			p = cand
			break
		}
	}
	if p == nil || p.disconnectGen != gen || len(p.sockets) > 0 || !p.connected {
		r.mu.Unlock()
		return
	}
	p.connected = false
	p.disconnectTimer = nil
	subs := r.copySubsLocked()
	r.mu.Unlock()

	dispatch(subs, Notification{
		Presence: &PresenceEvent{
			Type:      "presence",
			PilotID:   pilotID,
			Connected: false,
		},
	})
}

func (r *Room) cancelDisconnectTimerLocked(p *pilotRecord) {
	p.disconnectGen++
	if p.disconnectTimer != nil {
		p.disconnectTimer.Stop()
		p.disconnectTimer = nil
	}
}

func (r *Room) removePilotLocked(target *pilotRecord) {
	r.cancelDisconnectTimerLocked(target)
	if target.token != "" {
		delete(r.tokenIndex, target.token)
	}
	if target.pendingTransferToken != "" {
		delete(r.transferTokens, target.pendingTransferToken)
	}
	for sockID := range target.sockets {
		delete(r.socketOwner, sockID)
	}
	next := make([]*pilotRecord, 0, len(r.pilots)-1)
	for _, p := range r.pilots {
		if p.id != target.id {
			next = append(next, p)
		}
	}
	r.pilots = next
}

func (r *Room) colorTakenLocked(color, excludePilotID string) bool {
	for _, p := range r.pilots {
		if p.id != excludePilotID && p.color == color {
			return true
		}
	}
	return false
}

func (r *Room) snapshotLocked() Snapshot {
	pilots := make([]PilotSummary, len(r.pilots))
	for i, p := range r.pilots {
		pilots[i] = p.summary()
	}
	trackID := ""
	trackName := ""
	trackHash := ""
	if r.loadedTrack != nil {
		trackID = r.loadedTrack.Def.ID
		trackName = r.loadedTrack.Def.Name
		trackHash = r.loadedTrack.Hash
	}
	var raceView any
	if r.race != nil {
		raceView = engine.BuildView(r.loadedTrack, r.race)
	}
	return Snapshot{
		ProtocolVersion: ProtocolVersion,
		Seq:             r.seq,
		Phase:           r.phase,
		TrackID:         trackID,
		TrackName:       trackName,
		TrackHash:       trackHash,
		Settings:        r.settings,
		Pilots:          pilots,
		Race:            raceView,
	}
}

func (r *Room) copySubsLocked() []subscriber {
	out := make([]subscriber, 0, len(r.subs))
	for _, s := range r.subs {
		out = append(out, s)
	}
	return out
}

func (p *pilotRecord) summary() PilotSummary {
	return PilotSummary{
		ID:          p.id,
		Name:        p.name,
		Color:       p.color,
		Connected:   p.connected,
		SeatClaimed: p.seatClaimed,
	}
}

func (p *pilotRecord) view() PilotView {
	return PilotView{
		PilotID:   p.id,
		Name:      p.name,
		Color:     p.color,
		Connected: p.connected,
	}
}

func validatePilotName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(name)
	if n < 1 || n > 24 {
		return "", newDomainError(http.StatusBadRequest, "INVALID_PILOT_NAME", "Informe um nome de Piloto entre 1 e 24 caracteres.")
	}
	return name, nil
}

func randomHexToken(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func dispatch(subs []subscriber, n Notification) {
	for _, s := range subs {
		s.fn(n)
	}
}
