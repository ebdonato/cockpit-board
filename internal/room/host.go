package room

import (
	"fmt"
	"net/http"

	"github.com/ebdonato/cockpit-board/internal/engine"
)

// AbandonPilot declares manual Abandono for an active pilot during a race,
// removes the car from the Pista, records reverse elimination order, advances the turn
// (or finishes the race if no active cars remain), and pushes an Undo entry.
func (r *Room) AbandonPilot(pilotID string) (ActionResult, error) {
	r.mu.Lock()
	if r.race == nil || (r.phase != PhaseStarting && r.phase != PhaseRacing && r.phase != PhasePaused && r.phase != PhaseSeatClaim) {
		r.mu.Unlock()
		return ActionResult{}, newDomainError(http.StatusConflict, "NO_ACTIVE_RACE", "Não há corrida ativa na Sala para declarar Abandono.")
	}

	origCar := r.race.CarByPilotID(pilotID)
	if origCar == nil {
		r.mu.Unlock()
		return ActionResult{}, newDomainError(http.StatusNotFound, "PILOT_NOT_FOUND", "Piloto não encontrado na corrida.")
	}
	if origCar.Status == engine.CarStatusAbandoned || origCar.Status == engine.CarStatusFinished {
		r.mu.Unlock()
		return ActionResult{}, newDomainError(http.StatusConflict, "PILOT_NOT_ACTIVE", "Este Piloto não está mais ativo na Pista.")
	}

	// Capture undo snapshot before manual Abandono (preserving effective running phase if paused/seat_claim).
	effectivePhase := r.phase
	prevRace := r.race.Clone()
	if r.phase == PhasePaused || r.phase == PhaseSeatClaim {
		effectivePhase = r.pausedFromPhase
		if effectivePhase != PhaseStarting && effectivePhase != PhaseRacing {
			if prevRace.Subphase != engine.SubphaseNone {
				effectivePhase = PhaseStarting
			} else {
				effectivePhase = PhaseRacing
			}
		}
		prevRace.Phase = engine.Phase(effectivePhase)
	}
	if r.phase != PhaseSeatClaim {
		r.undoStack = append(r.undoStack, undoEntry{
			seq:         r.seq,
			phase:       effectivePhase,
			race:        prevRace,
			eventLogLen: len(r.raceEventLog),
			description: fmt.Sprintf("Abandono manual de %s", origCar.Name),
		})
	}

	var revokedToken string
	var wasConnected bool
	if r.phase == PhaseSeatClaim {
		for _, p := range r.pilots {
			if p.id == pilotID {
				revokedToken = p.token
				if revokedToken != "" {
					delete(r.tokenIndex, revokedToken)
					p.token = ""
				}
				r.cancelDisconnectTimerLocked(p)
				for sockID := range p.sockets {
					delete(r.socketOwner, sockID)
				}
				p.sockets = make(map[string]struct{})
				wasConnected = p.connected
				p.connected = false
				p.seatClaimed = false
				break
			}
		}
	}

	next, engEvents, err := engine.ApplyManualAbandon(r.loadedTrack, prevRace, pilotID, r.rng)
	if err != nil {
		r.mu.Unlock()
		return ActionResult{}, wrapEngineError(err)
	}

	_, hadIntent := r.intents[pilotID]
	delete(r.intents, pilotID)

	events := fromEngineEvents(engEvents)
	if next.Phase == engine.PhaseFinished {
		r.phase = PhaseFinished
		r.pausedFromPhase = ""
	} else if r.phase == PhasePaused || r.phase == PhaseSeatClaim {
		if next.Phase == engine.PhaseRacing {
			r.pausedFromPhase = PhaseRacing
		}
		next.Phase = engine.PhasePaused
	} else {
		r.phase = Phase(next.Phase)
	}

	r.race = next
	r.seq++
	r.raceEventLog = append(r.raceEventLog, events...)
	r.recordTransitionLocked(events)
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	asStore, asBytes, asClear := r.prepareAutosaveLocked()
	r.mu.Unlock()

	r.flushAutosave(asStore, asBytes, asClear)
	if revokedToken != "" {
		dispatch(subs, Notification{
			SessionInvalidated: &SessionInvalidatedNotification{
				Tokens:  []string{revokedToken},
				Code:    "PILOT_ABANDONED",
				Message: "O Anfitrião declarou Abandono manual para seu carro.",
			},
		})
	}
	if wasConnected {
		dispatch(subs, Notification{
			Presence: &PresenceEvent{Type: "presence", PilotID: pilotID, Connected: false},
		})
	}
	if hadIntent {
		dispatch(subs, Notification{
			Intent: &IntentEvent{Type: "intent", PilotID: pilotID, ActionID: nil, Preview: nil},
		})
	}
	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: events,
		},
	})
	return ActionResult{Seq: snap.Seq, Room: snap, Events: events}, nil
}

// FinishRaceEarly ends an active race immediately, classifying all cars on track by A-15
// and abandoned cars by reverse elimination order.
func (r *Room) FinishRaceEarly() (ActionResult, error) {
	r.mu.Lock()
	if r.race == nil || r.phase == PhaseLobby || r.phase == PhaseFinished {
		r.mu.Unlock()
		return ActionResult{}, newDomainError(http.StatusConflict, "NO_ACTIVE_RACE", "Não há corrida em andamento para encerrar antecipadamente.")
	}

	effectivePhase := r.phase
	prevRace := r.race.Clone()
	if r.phase == PhasePaused {
		effectivePhase = r.pausedFromPhase
		if effectivePhase != PhaseStarting && effectivePhase != PhaseRacing {
			effectivePhase = PhaseRacing
		}
		prevRace.Phase = engine.Phase(effectivePhase)
	}
	r.undoStack = append(r.undoStack, undoEntry{
		seq:         r.seq,
		phase:       effectivePhase,
		race:        prevRace,
		eventLogLen: len(r.raceEventLog),
		description: "Encerramento antecipado da corrida",
	})

	next := r.race.Clone()
	next.Phase = engine.PhaseFinished
	next.FinishReason = "host_early_finish"
	standings := engine.RankStandings(r.loadedTrack, next)

	r.race = next
	r.phase = PhaseFinished
	r.pausedFromPhase = ""
	clearedIntents := r.clearAllIntentsLocked()
	r.seq++

	events := []Event{{
		Type:      "race_finished",
		Standings: standings,
		Reason:    "host_early_finish",
	}}
	r.raceEventLog = append(r.raceEventLog, events...)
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
	return ActionResult{Seq: snap.Seq, Room: snap, Events: events}, nil
}

// CancelRace aborts the current race without classification and returns connected pilots to the Lobby.
func (r *Room) CancelRace() (ActionResult, error) {
	r.mu.Lock()
	if r.phase == PhaseLobby {
		r.mu.Unlock()
		return ActionResult{}, newDomainError(http.StatusConflict, "NO_ACTIVE_RACE", "A Sala já está no Lobby.")
	}

	r.race = nil
	r.phase = PhaseLobby
	r.pausedFromPhase = ""
	r.undoStack = nil
	r.undoBlockedByLaunchRoll = false
	r.raceEventLog = nil
	r.transferTokens = make(map[string]string)
	for _, p := range r.pilots {
		p.pendingTransferToken = ""
	}
	clearedIntents := r.clearAllIntentsLocked()
	r.seq++

	events := []Event{{Type: "race_canceled"}}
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
	return ActionResult{Seq: snap.Seq, Room: snap, Events: events}, nil
}

// NewRaceSameGroup returns connected pilots from Post-Race back to the Lobby,
// preserving names, colors, and active session tokens.
func (r *Room) NewRaceSameGroup() (ActionResult, error) {
	r.mu.Lock()
	if r.phase == PhaseLobby {
		r.mu.Unlock()
		return ActionResult{}, newDomainError(http.StatusConflict, "INVALID_PHASE", "A Sala já está no Lobby pronta para uma nova corrida.")
	}

	r.race = nil
	r.phase = PhaseLobby
	r.pausedFromPhase = ""
	r.undoStack = nil
	r.undoBlockedByLaunchRoll = false
	r.raceEventLog = nil
	r.transferTokens = make(map[string]string)
	for _, p := range r.pilots {
		p.pendingTransferToken = ""
	}
	clearedIntents := r.clearAllIntentsLocked()
	r.seq++

	events := []Event{{Type: "new_race_ready"}}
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
	return ActionResult{Seq: snap.Seq, Room: snap, Events: events}, nil
}

// ResetRoom clears all pilot seats, invalidates all old tokens immediately, and returns to an empty Lobby.
func (r *Room) ResetRoom() (ActionResult, error) {
	r.mu.Lock()

	revokedTokens := make([]string, 0, len(r.pilots))
	for _, p := range r.pilots {
		r.cancelDisconnectTimerLocked(p)
		if p.token != "" {
			revokedTokens = append(revokedTokens, p.token)
		}
	}

	r.pilots = make([]*pilotRecord, 0, MaxPilots)
	r.tokenIndex = make(map[string]*pilotRecord)
	r.transferTokens = make(map[string]string)
	r.socketOwner = make(map[string]string)
	r.race = nil
	r.phase = PhaseLobby
	r.pausedFromPhase = ""
	r.undoStack = nil
	r.undoBlockedByLaunchRoll = false
	r.raceEventLog = nil
	clearedIntents := r.clearAllIntentsLocked()
	r.seq++

	events := []Event{{Type: "room_reset"}}
	r.recordTransitionLocked(events)
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	asStore, asBytes, asClear := r.prepareAutosaveLocked()
	r.mu.Unlock()

	r.flushAutosave(asStore, asBytes, asClear)
	if len(revokedTokens) > 0 {
		dispatch(subs, Notification{
			SessionInvalidated: &SessionInvalidatedNotification{
				Tokens:  revokedTokens,
				Code:    "ROOM_RESET",
				Message: "A Sala foi resetada pelo Anfitrião. Entre novamente para jogar.",
			},
		})
	}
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
	return ActionResult{Seq: snap.Seq, Room: snap, Events: events}, nil
}
