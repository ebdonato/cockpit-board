package engine

import (
	"fmt"

	"github.com/ebdonato/cockpit-board/internal/track"
)

func evaluatePitRepair(rt RepairTrack, w WearTracks) (kind RepairKind, currentVal int, targetVal int, ok bool, errMsg string) {
	switch rt {
	case RepairTrackSuspension:
		switch {
		case w.Suspension <= 0:
			return RepairKindNone, 0, 0, false, "A Suspensão já está sem desgaste para reparar."
		case w.Suspension <= 4:
			return RepairKindFast, w.Suspension, 0, true, ""
		case w.Suspension <= 7:
			return RepairKindSlow, w.Suspension, 4, true, ""
		default:
			return RepairKindNone, w.Suspension, w.Suspension, false, "Suspensão em 8–9 não é reparável nos Boxes."
		}
	case RepairTrackTires:
		switch {
		case w.Tires <= 0:
			return RepairKindNone, 0, 0, false, "Os Pneus já estão zerados; use troca isolada de composto se desejar mudar entre Slick e Biscoito."
		case w.Tires <= 5:
			return RepairKindFast, w.Tires, 0, true, ""
		case w.Tires == 6:
			return RepairKindSlow, w.Tires, 5, true, ""
		default:
			return RepairKindNone, w.Tires, w.Tires, false, "Desgaste de Pneus inválido para reparo."
		}
	case RepairTrackSpoiler:
		switch {
		case w.Spoiler <= 0:
			return RepairKindNone, 0, 0, false, "O Spoiler já está sem desgaste para reparar."
		case w.Spoiler <= 3:
			return RepairKindFast, w.Spoiler, 0, true, ""
		default:
			return RepairKindSlow, w.Spoiler, 3, true, ""
		}
	case RepairTrackBrakes:
		switch {
		case w.Brakes <= 0:
			return RepairKindNone, 0, 0, false, "Os Freios já estão sem desgaste para reparar."
		case w.Brakes <= 3:
			return RepairKindFast, w.Brakes, 0, true, ""
		default:
			return RepairKindSlow, w.Brakes, 3, true, ""
		}
	default:
		return RepairKindNone, 0, 0, false, "Trilha de reparo inválida (escolha Suspensão, Pneus, Spoiler ou Freios)."
	}
}

func computePitStoppedActions(lt *track.LoadedTrack, state *RaceState, car *CarState) []AvailableAction {
	curr := track.HexCoord{Q: car.Q, R: car.R}
	actions := make([]AvailableAction, 0, 12)

	// 1. pit_repair for each repairable wear track (A-09: fast -> 0, slow -> top of fast area; Susp 8-9 non-repairable).
	for _, rt := range []RepairTrack{
		RepairTrackSuspension,
		RepairTrackTires,
		RepairTrackSpoiler,
		RepairTrackBrakes,
	} {
		kind, _, targetVal, ok, _ := evaluatePitRepair(rt, car.Wear)
		if !ok {
			continue
		}
		if rt == RepairTrackTires && kind == RepairKindFast {
			// Zeroing Tires in 1 turn allows keeping or swapping tire compound on the same turn!
			for _, compound := range []TireType{TireSlick, TireRain} {
				tv := targetVal
				fromCopy := curr
				destCopy := curr
				actions = append(actions, AvailableAction{
					ActionID:          fmt.Sprintf("pit-repair-tires-%s", compound),
					Type:              ActionPitRepair,
					RepairTrack:       RepairTrackTires,
					RepairKind:        kind,
					RepairTargetValue: &tv,
					TireType:          compound,
					From:              &fromCopy,
					Destination:       &destCopy,
					Outcome:           OutcomeBoxes,
				})
			}
			continue
		}
		tv := targetVal
		fromCopy := curr
		destCopy := curr
		act := AvailableAction{
			ActionID:          fmt.Sprintf("pit-repair-%s", rt),
			Type:              ActionPitRepair,
			RepairTrack:       rt,
			RepairKind:        kind,
			RepairTargetValue: &tv,
			From:              &fromCopy,
			Destination:       &destCopy,
			Outcome:           OutcomeBoxes,
		}
		if rt == RepairTrackTires {
			act.TireType = car.TireType
		}
		actions = append(actions, act)
	}

	// 2. pit_change_tire (A-10): isolated compound swap even when Tires == 0, spending 1 turn.
	otherTire := TireRain
	if car.TireType == TireRain {
		otherTire = TireSlick
	}
	fromSwap := curr
	destSwap := curr
	actions = append(actions, AvailableAction{
		ActionID:    fmt.Sprintf("pit-change-tire-%s", otherTire),
		Type:        ActionPitChangeTire,
		TireType:    otherTire,
		From:        &fromSwap,
		Destination: &destSwap,
		Outcome:     OutcomeBoxes,
	})

	// 3. pit_request_release (A-10 + A-16): 2d6 mechanic signal to exit in 1st gear.
	occupied := occupiedOnTrackHexes(state, car.PilotID)
	deltas := allowedRelativeDeltas(state.Settings.MaxTurnAngleDeg)
	releaseCount := 0
	for _, delta := range deltas {
		absDir := ((car.Direction+delta)%6 + 6) % 6
		nh := track.Step(curr, absDir)
		if _, valid := lt.CellAt(nh); !valid || lt.HasBarrier(curr, nh) {
			continue
		}
		if _, occ := occupied[nh]; occ {
			continue
		}
		sim := simulateMove(lt, state, car, 1, absDir, false)
		act := sim.action
		act.ActionID = fmt.Sprintf("pit-release-d%d", absDir)
		act.Type = ActionPitRequestRelease
		rel := delta * 60
		act.RelativeAngleDeg = &rel
		actions = append(actions, act)
		releaseCount++
	}

	if releaseCount == 0 {
		// A-16: All valid adjacent exits from Boxes are currently occupied.
		g := 0
		s := 0
		fromBlk := curr
		destBlk := curr
		actions = append(actions, AvailableAction{
			ActionID:       "pit-release-blocked",
			Type:           ActionPitRequestRelease,
			PitExitBlocked: true,
			Gear:           &g,
			Steps:          &s,
			From:           &fromBlk,
			Destination:    &destBlk,
			Outcome:        OutcomeBoxes,
		})
	}

	return actions
}

func applyPitStoppedAction(lt *track.LoadedTrack, state *RaceState, car *CarState, action ActionInput, rng RNG) (*RaceState, []Event, error) {
	switch action.Type {
	case ActionPitRepair:
		return applyPitRepairAction(lt, state, car, action)
	case ActionPitChangeTire:
		return applyPitChangeTireAction(lt, state, car, action)
	case ActionPitRequestRelease:
		return applyPitRequestReleaseAction(lt, state, car, action, rng)
	case ActionStayStopped:
		legal := computePitStoppedActions(lt, state, car)
		blocked := false
		for _, a := range legal {
			if a.Type == ActionPitRequestRelease && a.PitExitBlocked {
				blocked = true
				break
			}
		}
		if !blocked {
			return nil, nil, errBadRequest("ILLEGAL_ACTION", "Nos Boxes em PM, escolha um reparo, troca de pneu ou peça o sinal do mecânico.")
		}
		to := track.HexCoord{Q: car.Q, R: car.R}
		events := []Event{{
			Type:    "stayed_stopped",
			PilotID: car.PilotID,
			To:      &to,
			Reason:  "pit_blocked",
		}}
		advanceRacingTurn(lt, state)
		return state, events, nil
	default:
		return nil, nil, errBadRequest("INVALID_ACTION", "Seu carro está em Pit-Stop (PM): escolha reparar uma trilha, trocar o pneu ou pedir o sinal do mecânico.")
	}
}

func applyPitRepairAction(lt *track.LoadedTrack, state *RaceState, car *CarState, action ActionInput) (*RaceState, []Event, error) {
	rt := action.RepairTrack
	tireChoice := action.TireType

	// Allow resolving repairTrack / tireType via ActionID if omitted.
	if rt == RepairTrackNone && action.ActionID != "" {
		for _, a := range computePitStoppedActions(lt, state, car) {
			if a.ActionID == action.ActionID && a.Type == ActionPitRepair {
				rt = a.RepairTrack
				if tireChoice == TireNone {
					tireChoice = a.TireType
				}
				break
			}
		}
	}

	kind, beforeVal, targetVal, ok, errMsg := evaluatePitRepair(rt, car.Wear)
	if !ok {
		return nil, nil, errBadRequest("ILLEGAL_REPAIR", errMsg)
	}

	if rt == RepairTrackTires {
		if kind == RepairKindSlow {
			if tireChoice != TireNone && tireChoice != car.TireType {
				return nil, nil, errBadRequest("ILLEGAL_TIRE_SWAP", "Na 1ª jogada do reparo lento de Pneus (6 → 5) ainda não é possível trocar o composto; troque ao zerar Pneus na jogada seguinte ou faça troca isolada.")
			}
		} else {
			// Fast tire repair zeros Tires and optionally switches compound on the same turn!
			if tireChoice != TireNone && tireChoice != TireSlick && tireChoice != TireRain {
				return nil, nil, errBadRequest("INVALID_TIRE", "Tipo de pneu inválido. Escolha Slick ou Biscoito.")
			}
			if tireChoice != TireNone {
				car.TireType = tireChoice
			}
		}
	}

	switch rt {
	case RepairTrackSuspension:
		car.Wear.Suspension = targetVal
	case RepairTrackTires:
		car.Wear.Tires = targetVal
	case RepairTrackSpoiler:
		car.Wear.Spoiler = targetVal
	case RepairTrackBrakes:
		car.Wear.Brakes = targetVal
	}

	car.Gear = 0
	car.Status = CarStatusPitStopped

	wb := beforeVal
	wa := targetVal
	to := track.HexCoord{Q: car.Q, R: car.R}
	ev := Event{
		Type:        "pit_action",
		PilotID:     car.PilotID,
		PitAction:   "pit_repair",
		RepairTrack: rt,
		RepairKind:  kind,
		WearBefore:  &wb,
		WearAfter:   &wa,
		To:          &to,
	}
	if rt == RepairTrackTires && kind == RepairKindFast {
		ev.TireType = car.TireType
	}
	events := []Event{ev}
	advanceRacingTurn(lt, state)
	return state, events, nil
}

func applyPitChangeTireAction(lt *track.LoadedTrack, state *RaceState, car *CarState, action ActionInput) (*RaceState, []Event, error) {
	targetTire := action.TireType
	if targetTire == TireNone && action.ActionID != "" {
		for _, a := range computePitStoppedActions(lt, state, car) {
			if a.ActionID == action.ActionID && a.Type == ActionPitChangeTire {
				targetTire = a.TireType
				break
			}
		}
	}
	if targetTire != TireSlick && targetTire != TireRain {
		return nil, nil, errBadRequest("INVALID_TIRE", "Tipo de pneu inválido para troca nos Boxes. Escolha Slick ou Biscoito.")
	}
	if targetTire == car.TireType {
		return nil, nil, errBadRequest("SAME_TIRE_TYPE", "Seu carro já está equipado com esse tipo de pneu.")
	}

	car.TireType = targetTire
	car.Gear = 0
	car.Status = CarStatusPitStopped

	to := track.HexCoord{Q: car.Q, R: car.R}
	events := []Event{{
		Type:      "pit_action",
		PilotID:   car.PilotID,
		PitAction: "pit_change_tire",
		TireType:  targetTire,
		To:        &to,
	}}
	advanceRacingTurn(lt, state)
	return state, events, nil
}

func applyPitRequestReleaseAction(lt *track.LoadedTrack, state *RaceState, car *CarState, action ActionInput, rng RNG) (*RaceState, []Event, error) {
	legal := computePitStoppedActions(lt, state, car)
	var releaseActions []AvailableAction
	for _, a := range legal {
		if a.Type == ActionPitRequestRelease {
			releaseActions = append(releaseActions, a)
		}
	}
	if len(releaseActions) == 0 {
		return nil, nil, errBadRequest("ILLEGAL_ACTION", "Não foi possível solicitar saída dos Boxes neste momento.")
	}

	var chosen *AvailableAction
	if len(releaseActions) == 1 && releaseActions[0].PitExitBlocked {
		if action.Direction != nil {
			// Explicitly validate that the requested direction isn't falsely assumed free.
			chosen = &releaseActions[0]
		} else {
			chosen = &releaseActions[0]
		}
	} else {
		if action.ActionID != "" {
			for i := range releaseActions {
				if releaseActions[i].ActionID == action.ActionID {
					chosen = &releaseActions[i]
					break
				}
			}
		} else if action.Direction != nil {
			for i := range releaseActions {
				if releaseActions[i].Direction != nil && *releaseActions[i].Direction == *action.Direction {
					chosen = &releaseActions[i]
					break
				}
			}
		} else {
			// Default exit preference: straight ahead (0 deg), otherwise first valid free exit.
			for i := range releaseActions {
				if releaseActions[i].RelativeAngleDeg != nil && *releaseActions[i].RelativeAngleDeg == 0 {
					chosen = &releaseActions[i]
					break
				}
			}
			if chosen == nil {
				chosen = &releaseActions[0]
			}
		}
	}
	if chosen == nil {
		return nil, nil, errBadRequest("ILLEGAL_MOVE", "Direção de saída dos Boxes inválida ou ocupada.")
	}

	d1 := rng.Intn(6) + 1
	d2 := rng.Intn(6) + 1
	curr := track.HexCoord{Q: car.Q, R: car.R}

	// Dobradinha (d1 == d2): stays in PM inside Boxes!
	if d1 == d2 {
		released := false
		car.Gear = 0
		car.Status = CarStatusPitStopped
		to := curr
		events := []Event{{
			Type:      "pit_action",
			PilotID:   car.PilotID,
			PitAction: "pit_request_release",
			Dice:      []int{d1, d2},
			Released:  &released,
			To:        &to,
			Reason:    "doubles",
		}}
		advanceRacingTurn(lt, state)
		return state, events, nil
	}

	// Signal OK (d1 != d2), but all valid adjacent exits are blocked (A-16)!
	if chosen.PitExitBlocked {
		released := false
		car.Gear = 0
		car.Status = CarStatusPitStopped
		to := curr
		events := []Event{
			{
				Type:      "pit_action",
				PilotID:   car.PilotID,
				PitAction: "pit_request_release",
				Dice:      []int{d1, d2},
				Released:  &released,
				To:        &to,
				Reason:    "pit_blocked",
			},
			{
				Type:    "stayed_stopped",
				PilotID: car.PilotID,
				To:      &to,
				Reason:  "pit_blocked",
			},
		}
		advanceRacingTurn(lt, state)
		return state, events, nil
	}

	// Signal OK (d1 != d2): release car in 1st gear advancing 1 Casa!
	dirVal := *chosen.Direction
	sim := simulateMove(lt, state, car, 1, dirVal, false)
	fromCopy := curr
	toCopy := sim.destination

	car.Q = sim.destination.Q
	car.R = sim.destination.R
	car.Direction = dirVal
	car.Gear = 1
	car.Started = sim.nextStarted
	car.Lap = sim.nextLap
	car.MaxSectorReached = sim.nextMaxSector
	if sim.reachedCutoff {
		state.RestartWindowOpen = false
	}

	released := true
	events := []Event{{
		Type:      "pit_action",
		PilotID:   car.PilotID,
		PitAction: "pit_request_release",
		Dice:      []int{d1, d2},
		Released:  &released,
		Direction: &dirVal,
		From:      &fromCopy,
		To:        &toCopy,
		Outcome:   sim.outcome,
	}}

	if sim.completesLap {
		events = append(events, Event{
			Type:           "lap_completed",
			PilotID:        car.PilotID,
			Lap:            car.Lap,
			TotalLaps:      state.Settings.TotalLaps,
			TiresWearDelta: sim.tiresLapWear,
			FinishedRace:   sim.finishesRace,
		})
	}

	if sim.action.WearDelta != nil && !sim.action.WearDelta.IsZero() {
		if ab, reason := applyWearDelta(&car.Wear, *sim.action.WearDelta); ab {
			events = append(events, abandonCar(state, car, reason))
		}
	}

	if sim.finishesRace && car.Status != CarStatusAbandoned {
		car.Status = CarStatusFinished
		state.FinishOrder = append(state.FinishOrder, car.PilotID)
		car.FinishOrder = len(state.FinishOrder)
	} else if sim.outcome == OutcomeOil && car.Status != CarStatusAbandoned {
		car.Status = CarStatusOilSpin
		car.Gear = 0
		events = append(events, Event{
			Type:    "oil_spin",
			PilotID: car.PilotID,
			To:      &toCopy,
		})
	} else if car.Status != CarStatusAbandoned {
		if destCell, ok := lt.CellAt(sim.destination); ok && destCell.Surface == "pit" {
			car.Status = CarStatusPit
		} else {
			car.Status = CarStatusRacing
		}
	}

	if checkRaceFinished(lt, state, sim.finishesRace) {
		events = append(events, Event{
			Type:      "race_finished",
			Standings: RankStandings(lt, state),
			Reason:    state.FinishReason,
		})
		return state, events, nil
	}

	if wEvt := maybeTriggerWeatherRoutine(lt, state, car, sim.action.TriggersWeatherPoint, rng); wEvt != nil {
		events = append(events, *wEvt)
	}

	advanceRacingTurn(lt, state)
	return state, events, nil
}
