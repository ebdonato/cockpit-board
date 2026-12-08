package room

import (
	"fmt"
	"net/http"

	"github.com/ebdonato/cockpit-board/internal/engine"
	"github.com/ebdonato/cockpit-board/internal/track"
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

	next := r.race.Clone()
	car := next.CarByPilotID(pilotID)
	car.Status = engine.CarStatusAbandoned
	car.Gear = 0
	car.GravelExitHex = nil
	car.GravelDir = nil
	next.AbandonOrder = append(next.AbandonOrder, pilotID)
	car.AbandonOrder = len(next.AbandonOrder)

	_, hadIntent := r.intents[pilotID]
	delete(r.intents, pilotID)

	events := []Event{{
		Type:    "pilot_abandoned",
		PilotID: pilotID,
		Reason:  "manual",
	}}

	// Check remaining active cars.
	activeCount := 0
	finishedCount := 0
	for _, c := range next.Cars {
		switch c.Status {
		case engine.CarStatusFinished:
			finishedCount++
		case engine.CarStatusAbandoned:
		default:
			activeCount++
		}
	}

	if activeCount == 0 {
		next.Phase = engine.PhaseFinished
		if finishedCount > 0 {
			next.FinishReason = string(FinishRuleAllFinish)
		} else {
			next.FinishReason = "all_abandoned"
		}
		r.phase = PhaseFinished
		r.pausedFromPhase = ""
		events = append(events, Event{
			Type:      "race_finished",
			Standings: engine.RankStandings(r.loadedTrack, next),
			Reason:    next.FinishReason,
		})
	} else {
		// Advance active turn / starting subphase cleanly if needed.
		runningPhase := effectivePhase
		if runningPhase == PhaseStarting {
			extra := r.advanceStartingAfterAbandonLocked(next, pilotID)
			events = append(events, extra...)
			if next.Phase == engine.PhaseRacing {
				if r.phase == PhasePaused || r.phase == PhaseSeatClaim {
					r.pausedFromPhase = PhaseRacing
					next.Phase = engine.PhasePaused
				} else {
					r.phase = PhaseRacing
				}
			}
		} else {
			if next.ActiveIndex >= 0 && next.ActiveIndex < len(next.TurnOrder) && next.TurnOrder[next.ActiveIndex] == pilotID {
				advanceRacingTurnForAbandon(r.loadedTrack, next)
			}
		}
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

func (r *Room) advanceStartingAfterAbandonLocked(next *engine.RaceState, abandonedID string) []Event {
	removedIdx := -1
	filtered := make([]string, 0, len(next.TurnOrder))
	for i, id := range next.TurnOrder {
		if id == abandonedID {
			removedIdx = i
			continue
		}
		filtered = append(filtered, id)
	}
	next.TurnOrder = filtered
	if removedIdx >= 0 && removedIdx < next.ActiveIndex {
		next.ActiveIndex--
	}

	if next.ActiveIndex < len(next.TurnOrder) {
		return nil
	}

	// All remaining active cars finished this starting subphase!
	if next.Subphase == engine.SubphaseTireSelection {
		// Execute 1st Weather Routine (A-01) and enter start_rolls.
		deck := next.Weather.InPlayDeck
		for i := len(deck) - 1; i > 0; i-- {
			j := r.rng.Intn(i + 1)
			deck[i], deck[j] = deck[j], deck[i]
		}
		if len(deck) > 0 {
			next.Weather.CurrentWeather = deck[0]
		}
		next.Weather.ActiveWeatherPoint = r.rng.Intn(6) + 1
		next.Weather.TriggerLap = 1
		next.Subphase = engine.SubphaseStartRolls
		next.ActiveIndex = 0

		sun, rain := next.Weather.SunCount, next.Weather.RainCount
		wp, tl := next.Weather.ActiveWeatherPoint, next.Weather.TriggerLap
		initial := true
		return []Event{{
			Type:               "weather_routine",
			Weather:            next.Weather.CurrentWeather,
			ActiveWeatherPoint: &wp,
			TriggerLap:         &tl,
			SunCount:           &sun,
			RainCount:          &rain,
			Initial:            &initial,
		}}
	}

	if next.Subphase == engine.SubphaseStartRolls {
		next.Phase = engine.PhaseRacing
		next.Subphase = engine.SubphaseNone
		next.Round = 1
		next.ActiveIndex = 0
	}
	return nil
}

func advanceRacingTurnForAbandon(lt *track.LoadedTrack, state *engine.RaceState) {
	isActive := func(pilotID string) bool {
		c := state.CarByPilotID(pilotID)
		return c != nil && c.Status != engine.CarStatusFinished && c.Status != engine.CarStatusAbandoned
	}

	// Advance within the current round (each active car plays once per round, A-04).
	for nextIdx := state.ActiveIndex + 1; nextIdx < len(state.TurnOrder); nextIdx++ {
		if isActive(state.TurnOrder[nextIdx]) {
			state.ActiveIndex = nextIdx
			return
		}
	}

	// Round finished: advance to next round respecting Fixed or Dynamic (A-04 / A-15).
	state.Round++
	if state.Settings.TurnOrder == engine.TurnOrderDynamic {
		standings := engine.RankStandings(lt, state)
		nextOrder := make([]string, 0, len(state.Cars))
		for _, st := range standings {
			if isActive(st.PilotID) {
				nextOrder = append(nextOrder, st.PilotID)
			}
		}
		state.TurnOrder = nextOrder
	} else {
		nextOrder := make([]string, 0, len(state.Cars))
		for _, c := range state.Cars {
			if isActive(c.PilotID) {
				nextOrder = append(nextOrder, c.PilotID)
			}
		}
		state.TurnOrder = nextOrder
	}
	state.ActiveIndex = 0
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
