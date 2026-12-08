package room

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/ebdonato/cockpit-board/internal/track"
)

type pilotRecord struct {
	id              string
	name            string
	color           string
	token           string
	connected       bool
	seatClaimed     bool
	sockets         map[string]struct{}
	disconnectTimer Timer
	disconnectGen   uint64
}

type subscriber struct {
	id uint64
	fn func(Notification)
}

// Room is the single stateful orchestrator for the LAN Sala.
// All state mutations are serialized by a single sync.Mutex.
type Room struct {
	mu           sync.Mutex
	clk          Clock
	loadedTrack  *track.LoadedTrack
	seq          int
	phase        Phase
	settings     Settings
	pilots       []*pilotRecord
	tokenIndex   map[string]*pilotRecord
	socketOwner  map[string]string // socketID -> pilotID
	nextPilotNum uint64
	nextSockNum  uint64
	nextSubID    uint64
	subs         map[uint64]subscriber
}

// New creates a new Room in lobby phase with official F-1 defaults.
func New(loadedTrack *track.LoadedTrack, clk Clock) *Room {
	if clk == nil {
		clk = RealClock{}
	}
	settings := DefaultSettings()
	if loadedTrack != nil && loadedTrack.Def.DefaultLaps >= 1 && loadedTrack.Def.DefaultLaps <= 15 {
		settings.TotalLaps = loadedTrack.Def.DefaultLaps
	}
	return &Room{
		clk:         clk,
		loadedTrack: loadedTrack,
		phase:       PhaseLobby,
		settings:    settings,
		pilots:      make([]*pilotRecord, 0, MaxPilots),
		tokenIndex:  make(map[string]*pilotRecord),
		socketOwner: make(map[string]string),
		subs:        make(map[uint64]subscriber),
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
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	r.mu.Unlock()

	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:  snap.Seq,
			Room: snap,
			Events: []Event{{
				Type:      "track_selected",
				TrackID:   loaded.Def.ID,
				TrackName: loaded.Def.Name,
				TrackHash: loaded.Hash,
			}},
		},
	})
	return snap, nil
}

// Snapshot returns a deep copy of the current RoomSnapshot.
func (r *Room) Snapshot() Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshotLocked()
}

// HostExtras returns host-only status fields.
func (r *Room) HostExtras() HostExtras {
	r.mu.Lock()
	defer r.mu.Unlock()
	return HostExtras{CanUndo: false, UndoDepth: 0}
}

// SetPhase updates the room phase (used by race transitions and tests).
func (r *Room) SetPhase(phase Phase) {
	r.mu.Lock()
	r.phase = phase
	r.seq++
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
		return JoinResult{}, newDomainError(http.StatusBadRequest, "INVALID_COLOR", "Cor inválida. Escolha uma das 6 cores oficiais.")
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
		return JoinResult{}, newDomainError(http.StatusConflict, "COLOR_ALREADY_TAKEN", "A cor escolhida já está ocupada por outro Piloto.")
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
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	r.mu.Unlock()

	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:  snap.Seq,
			Room: snap,
			Events: []Event{{
				Type:    "pilot_joined",
				PilotID: summary.ID,
				Name:    summary.Name,
				Color:   summary.Color,
			}},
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
		return PilotSummary{}, newDomainError(http.StatusBadRequest, "INVALID_REQUEST", "Informe ao menos o nome ou a cor para atualizar o perfil do Piloto.")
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
		return PilotSummary{}, newDomainError(http.StatusBadRequest, "INVALID_COLOR", "Cor inválida. Escolha uma das 6 cores oficiais.")
	}

	r.mu.Lock()
	p, ok := r.tokenIndex[token]
	if !ok {
		r.mu.Unlock()
		return PilotSummary{}, newDomainError(http.StatusUnauthorized, "UNAUTHORIZED", "Sessão de Piloto inválida ou expirada.")
	}
	if r.phase != PhaseLobby {
		r.mu.Unlock()
		return PilotSummary{}, errRoomNotInLobby("Nome e cor só podem ser editados enquanto a Sala estiver no Lobby.")
	}
	if patch.Color != nil && r.colorTakenLocked(*patch.Color, p.id) {
		r.mu.Unlock()
		return PilotSummary{}, newDomainError(http.StatusConflict, "COLOR_ALREADY_TAKEN", "A cor escolhida já está ocupada por outro Piloto.")
	}

	if patch.Name != nil {
		p.name = validatedName
	}
	if patch.Color != nil {
		p.color = *patch.Color
	}
	r.seq++

	summary := p.summary()
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	r.mu.Unlock()

	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:  snap.Seq,
			Room: snap,
			Events: []Event{{
				Type:    "pilot_updated",
				PilotID: summary.ID,
				Name:    summary.Name,
				Color:   summary.Color,
			}},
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
	if r.phase == PhaseLobby {
		r.removePilotLocked(p)
		r.seq++
		snap := r.snapshotLocked()
		subs := r.copySubsLocked()
		r.mu.Unlock()

		dispatch(subs, Notification{
			StateUpdate: &StateUpdateNotification{
				Seq:    snap.Seq,
				Room:   snap,
				Events: []Event{{Type: "pilot_left", PilotID: pilotID}},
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
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	r.mu.Unlock()

	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: []Event{{Type: "pilot_left", PilotID: pilotID}},
		},
	})
	if wasConnected {
		dispatch(subs, Notification{
			Presence: &PresenceEvent{Type: "presence", PilotID: pilotID, Connected: false},
		})
	}
	return nil
}

// RemovePilot removes a pilot from the Lobby (Anfitrião action).
func (r *Room) RemovePilot(pilotID string) error {
	r.mu.Lock()
	if r.phase != PhaseLobby {
		r.mu.Unlock()
		return errRoomNotInLobby("Só é possível remover Pilotos enquanto a Sala estiver no Lobby.")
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
	r.removePilotLocked(target)
	r.seq++
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	r.mu.Unlock()

	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: []Event{{Type: "pilot_removed", PilotID: pilotID}},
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
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	r.mu.Unlock()

	settingsCopy := next
	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:  snap.Seq,
			Room: snap,
			Events: []Event{{
				Type:     "settings_updated",
				Settings: &settingsCopy,
			}},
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
	return Snapshot{
		ProtocolVersion: ProtocolVersion,
		Seq:             r.seq,
		Phase:           r.phase,
		TrackID:         trackID,
		TrackName:       trackName,
		TrackHash:       trackHash,
		Settings:        r.settings,
		Pilots:          pilots,
		Race:            nil,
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
