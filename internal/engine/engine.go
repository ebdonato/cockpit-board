package engine

import (
	"fmt"

	"github.com/ebdonato/cockpit-board/internal/track"
)

// NewRace initializes a new Formula 1 race from Lobby pilots (1..6):
// - Shuffles compact starting grid 1..N.
// - Prepares the 12-card weather deck, discards 2 hidden cards (A-01), revealing the 10 in-play cards.
// - Enters starting/tire_selection in grid order.
func NewRace(lt *track.LoadedTrack, pilots []PilotInput, settings Settings, rng RNG) (*RaceState, []Event, error) {
	if lt == nil {
		return nil, nil, errBadRequest("INVALID_TRACK", "Nenhuma Pista válida carregada para iniciar a corrida.")
	}
	if len(pilots) < 1 || len(pilots) > 6 {
		return nil, nil, errBadRequest("INVALID_PILOT_COUNT", "A corrida requer entre 1 e 6 Pilotos na Sala.")
	}
	if settings.TotalLaps < 1 || settings.TotalLaps > 15 {
		return nil, nil, errBadRequest("INVALID_SETTINGS", "O total de voltas deve estar entre 1 e 15.")
	}
	if settings.WeatherDeck.Sun < 0 || settings.WeatherDeck.Rain < 0 || settings.WeatherDeck.Sun+settings.WeatherDeck.Rain != 12 {
		return nil, nil, errBadRequest("INVALID_SETTINGS", "O baralho climático deve somar exatamente 12 cartas.")
	}
	if settings.MaxTurnAngleDeg != 60 && settings.MaxTurnAngleDeg != 120 {
		return nil, nil, errBadRequest("INVALID_SETTINGS", "O ângulo máximo de curva deve ser 60° ou 120°.")
	}
	if rng == nil {
		rng = DefaultRNG()
	}

	// Shuffle pilots into compact starting grid 1..N.
	shuffled := append([]PilotInput(nil), pilots...)
	for i := len(shuffled) - 1; i > 0; i-- {
		j := rng.Intn(i + 1)
		shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
	}

	cars := make([]CarState, len(shuffled))
	turnOrder := make([]string, len(shuffled))
	for i, p := range shuffled {
		gridPos := i + 1
		slot, ok := lt.Derived.GridByPosition[gridPos]
		if !ok {
			return nil, nil, errBadRequest("INVALID_TRACK", fmt.Sprintf("Posição de grid %d ausente na Pista.", gridPos))
		}
		cars[i] = CarState{
			PilotID:          p.ID,
			Name:             p.Name,
			Color:            p.Color,
			GridPosition:     gridPos,
			Q:                slot.Q,
			R:                slot.R,
			Direction:        slot.Direction,
			Gear:             0,
			Status:           CarStatusGrid,
			TireType:         TireNone,
			Wear:             WearTracks{},
			ReserveCar:       true,
			Lap:              0,
			Started:          false,
			MaxSectorReached: -1,
		}
		turnOrder[i] = p.ID
	}

	// A-01: Build 12-card weather deck, shuffle, discard 2 hidden cards, keep 10 public in-play cards.
	fullDeck := make([]WeatherType, 0, 12)
	for i := 0; i < settings.WeatherDeck.Sun; i++ {
		fullDeck = append(fullDeck, WeatherSun)
	}
	for i := 0; i < settings.WeatherDeck.Rain; i++ {
		fullDeck = append(fullDeck, WeatherRain)
	}
	for i := len(fullDeck) - 1; i > 0; i-- {
		j := rng.Intn(i + 1)
		fullDeck[i], fullDeck[j] = fullDeck[j], fullDeck[i]
	}
	inPlay := append([]WeatherType(nil), fullDeck[:10]...)
	sunCount, rainCount := 0, 0
	for _, card := range inPlay {
		if card == WeatherSun {
			sunCount++
		} else {
			rainCount++
		}
	}

	state := &RaceState{
		Phase:             PhaseStarting,
		Subphase:          SubphaseTireSelection,
		Round:             0,
		TurnOrder:         turnOrder,
		ActiveIndex:       0,
		RestartCount:      0,
		RestartWindowOpen: true,
		Weather: WeatherState{
			InPlayDeck:         inPlay,
			SunCount:           sunCount,
			RainCount:          rainCount,
			CurrentWeather:     WeatherNone,
			ActiveWeatherPoint: 0,
			TriggerLap:         0,
		},
		Cars:         cars,
		FinishOrder:  []string{},
		AbandonOrder: []string{},
		Settings:     settings,
	}

	events := []Event{{
		Type:      "race_started",
		GridOrder: append([]string(nil), turnOrder...),
		SunCount:  sunCount,
		RainCount: rainCount,
	}}
	return state, events, nil
}

// AvailableActions returns all precomputed legal actions for pilotID in the current state.
// Non-active pilots (or paused/finished races) receive an empty slice.
func AvailableActions(lt *track.LoadedTrack, state *RaceState, pilotID string) []AvailableAction {
	if lt == nil || state == nil || pilotID == "" {
		return []AvailableAction{}
	}
	if state.ActivePilotID() != pilotID {
		return []AvailableAction{}
	}

	switch state.Phase {
	case PhaseStarting:
		switch state.Subphase {
		case SubphaseTireSelection:
			return []AvailableAction{
				{
					ActionID: "choose-tire-slick",
					Type:     ActionChooseTire,
					TireType: TireSlick,
				},
				{
					ActionID: "choose-tire-rain",
					Type:     ActionChooseTire,
					TireType: TireRain,
				},
			}
		case SubphaseStartRolls:
			return []AvailableAction{
				{
					ActionID: "roll-launch",
					Type:     ActionRollLaunch,
				},
			}
		}
	case PhaseRacing:
		car := state.CarByPilotID(pilotID)
		if car == nil || car.Status == CarStatusFinished || car.Status == CarStatusAbandoned {
			return []AvailableAction{}
		}
		return computeRacingMoveActions(lt, state, car)
	}

	return []AvailableAction{}
}

// ApplyAction validates and applies a pilot command to a deep copy of state,
// returning the next canonical RaceState, typed domain events, or an EngineError.
func ApplyAction(lt *track.LoadedTrack, state *RaceState, pilotID string, action ActionInput, rng RNG) (*RaceState, []Event, error) {
	if lt == nil || state == nil {
		return nil, nil, errConflict("NO_ACTIVE_RACE", "Não há corrida ativa na Sala.")
	}
	if state.Phase == PhasePaused {
		return nil, nil, errConflict("RACE_PAUSED", "A corrida está pausada pelo Anfitrião.")
	}
	if state.Phase == PhaseFinished {
		return nil, nil, errConflict("RACE_FINISHED", "A corrida já foi encerrada.")
	}
	if state.ActivePilotID() != pilotID {
		return nil, nil, errConflict("NOT_YOUR_TURN", "Aguarde a sua vez para enviar comandos.")
	}
	if rng == nil {
		rng = DefaultRNG()
	}

	next := state.Clone()
	switch next.Phase {
	case PhaseStarting:
		switch next.Subphase {
		case SubphaseTireSelection:
			return applyChooseTire(lt, next, pilotID, action, rng)
		case SubphaseStartRolls:
			return applyRollLaunch(lt, next, pilotID, action, rng)
		default:
			return nil, nil, errConflict("INVALID_PHASE", "Subfase de largada inválida.")
		}
	case PhaseRacing:
		return applyMoveAction(lt, next, pilotID, action)
	default:
		return nil, nil, errConflict("INVALID_PHASE", "Não é possível executar ações nesta fase da Sala.")
	}
}

func applyChooseTire(lt *track.LoadedTrack, state *RaceState, pilotID string, action ActionInput, rng RNG) (*RaceState, []Event, error) {
	if action.Type != ActionChooseTire {
		return nil, nil, errBadRequest("INVALID_ACTION", "Nesta etapa da largada, escolha o tipo de pneu (Slick ou Biscoito).")
	}
	if action.TireType != TireSlick && action.TireType != TireRain {
		return nil, nil, errBadRequest("INVALID_TIRE", "Tipo de pneu inválido. Escolha Slick ou Biscoito.")
	}
	car := state.CarByPilotID(pilotID)
	if car == nil {
		return nil, nil, errBadRequest("PILOT_NOT_FOUND", "Piloto não encontrado na corrida.")
	}

	car.TireType = action.TireType
	events := []Event{{
		Type:     "tire_chosen",
		PilotID:  pilotID,
		TireType: action.TireType,
	}}

	state.ActiveIndex++
	if state.ActiveIndex >= len(state.TurnOrder) {
		// Execute 1st Weather Routine automatically!
		weatherEvt := executeWeatherRoutine(state, rng, true, 1)
		events = append(events, weatherEvt)
		state.Subphase = SubphaseStartRolls
		state.ActiveIndex = 0
	}
	return state, events, nil
}

// executeWeatherRoutine shuffles the 10 public in-play cards, reveals the top card,
// rolls 1d6 for the active Ponto Meteorológico, and sets triggerLap.
func executeWeatherRoutine(state *RaceState, rng RNG, initial bool, triggerLap int) Event {
	deck := state.Weather.InPlayDeck
	for i := len(deck) - 1; i > 0; i-- {
		j := rng.Intn(i + 1)
		deck[i], deck[j] = deck[j], deck[i]
	}
	state.Weather.CurrentWeather = deck[0]
	state.Weather.ActiveWeatherPoint = rng.Intn(6) + 1
	state.Weather.TriggerLap = triggerLap

	return Event{
		Type:               "weather_routine",
		Weather:            state.Weather.CurrentWeather,
		ActiveWeatherPoint: state.Weather.ActiveWeatherPoint,
		TriggerLap:         state.Weather.TriggerLap,
		SunCount:           state.Weather.SunCount,
		RainCount:          state.Weather.RainCount,
		Initial:            initial,
	}
}

func applyRollLaunch(lt *track.LoadedTrack, state *RaceState, pilotID string, action ActionInput, rng RNG) (*RaceState, []Event, error) {
	if action.Type != ActionRollLaunch {
		return nil, nil, errBadRequest("INVALID_ACTION", "Nesta etapa da largada, acione a rolagem de 2d6.")
	}
	car := state.CarByPilotID(pilotID)
	if car == nil {
		return nil, nil, errBadRequest("PILOT_NOT_FOUND", "Piloto não encontrado na corrida.")
	}

	d1 := rng.Intn(6) + 1
	d2 := rng.Intn(6) + 1
	sum := d1 + d2
	car.LastLaunchRoll = []int{d1, d2}

	from := track.HexCoord{Q: car.Q, R: car.R}
	to := from
	launched := sum > 5
	crossedFinish := false

	if launched {
		sim := simulateMove(lt, state, car, 1, car.Direction, false)
		car.Gear = 1
		car.Status = CarStatusRacing
		if len(sim.path) > 0 {
			car.Q = sim.destination.Q
			car.R = sim.destination.R
			to = sim.destination
			car.Started = sim.nextStarted
			car.Lap = sim.nextLap
			car.MaxSectorReached = sim.nextMaxSector
			crossedFinish = sim.crossesFinish
		}
		if sim.outcome == OutcomeGravel || sim.outcome == OutcomeCollision {
			car.Gear = 0
		}
	} else {
		car.Gear = 0
		car.Status = CarStatusRacing
	}

	gearVal := car.Gear
	events := []Event{{
		Type:          "launch_rolled",
		PilotID:       pilotID,
		Dice:          []int{d1, d2},
		Sum:           sum,
		Launched:      launched,
		Gear:          &gearVal,
		From:          &from,
		To:            &to,
		CrossedFinish: crossedFinish,
	}}

	state.ActiveIndex++
	if state.ActiveIndex >= len(state.TurnOrder) {
		// Transition to live racing: Round 1 always follows grid order (A-04).
		state.Phase = PhaseRacing
		state.Subphase = SubphaseNone
		state.Round = 1
		state.ActiveIndex = 0
	}
	return state, events, nil
}

type moveSimulation struct {
	action        AvailableAction
	path          []track.HexCoord
	destination   track.HexCoord
	outcome       Outcome
	crossesFinish bool
	completesLap  bool
	finishesRace  bool
	nextStarted   bool
	nextLap       int
	nextMaxSector int
	tiresLapWear  int
	causesAbandon bool
}

func allowedRelativeDeltas(maxAngleDeg int) []int {
	if maxAngleDeg == 120 {
		return []int{-2, -1, 0, 1, 2}
	}
	return []int{-1, 0, 1}
}

func computeRacingMoveActions(lt *track.LoadedTrack, state *RaceState, car *CarState) []AvailableAction {
	vl, _, _ := ComputeVL(car.Wear, car.TireType, state.Weather.CurrentWeather)
	cell, hasCell := lt.CellAt(track.HexCoord{Q: car.Q, R: car.R})
	inPit := hasCell && cell.Surface == "pit"
	gears := LegalGears(car.Gear, vl, inPit)
	deltas := allowedRelativeDeltas(state.Settings.MaxTurnAngleDeg)

	actions := make([]AvailableAction, 0, len(gears)*len(deltas))
	for _, g := range gears {
		if g == 0 {
			// Staying in PM (e.g. stopping in Boxes) has 0 steps and keeps current heading.
			sim := simulateMove(lt, state, car, 0, car.Direction, false)
			rel := 0
			sim.action.RelativeAngleDeg = &rel
			actions = append(actions, sim.action)
			continue
		}
		for _, delta := range deltas {
			absDir := ((car.Direction+delta)%6 + 6) % 6
			sim := simulateMove(lt, state, car, g, absDir, false)
			rel := delta * 60
			sim.action.RelativeAngleDeg = &rel
			actions = append(actions, sim.action)
		}
	}
	return actions
}

func simulateMove(lt *track.LoadedTrack, state *RaceState, car *CarState, gear int, dir int, useBrake bool) moveSimulation {
	steps := gear
	if useBrake && steps > 0 {
		steps--
	}

	start := track.HexCoord{Q: car.Q, R: car.R}
	curr := start
	path := make([]track.HexCoord, 0, steps)

	outcome := OutcomeTrack
	var gravelExitTo *track.HexCoord
	collisionTarget := ""

	nextStarted := car.Started
	nextLap := car.Lap
	nextMaxSector := car.MaxSectorReached
	crossesFinish := false
	completesLap := false
	finishesRace := false
	tiresLapWear := 0
	triggersWeather := false
	weatherPointNum := 0

	// Build occupancy index for active cars (excluding self, finished, abandoned).
	occupied := make(map[track.HexCoord]string, len(state.Cars))
	for _, other := range state.Cars {
		if other.PilotID == car.PilotID || other.Status == CarStatusFinished || other.Status == CarStatusAbandoned {
			continue
		}
		occupied[track.HexCoord{Q: other.Q, R: other.R}] = other.PilotID
	}

	activeWP := state.Weather.ActiveWeatherPoint
	activeWPThreshold, hasWPThreshold := lt.WeatherThreshold(activeWP)

	for i := 0; i < steps; i++ {
		nextHex := track.Step(curr, dir)

		// 1. Barrier or off-track => Brita (gravel)
		if lt.HasBarrier(curr, nextHex) {
			outcome = OutcomeGravel
			gCopy := nextHex
			gravelExitTo = &gCopy
			break
		}
		if _, ok := lt.CellAt(nextHex); !ok {
			outcome = OutcomeGravel
			gCopy := nextHex
			gravelExitTo = &gCopy
			break
		}

		// 2. Occupied by another active car => Collision
		if targetID, occ := occupied[nextHex]; occ {
			outcome = OutcomeCollision
			collisionTarget = targetID
			break
		}

		// 3. Advance step
		prev := curr
		curr = nextHex
		path = append(path, curr)

		// 4. Finish line crossing & 3-sector anti-reverse progression (A-08)
		if lt.IsFinishEdge(prev, curr) {
			crossesFinish = true
			if !nextStarted {
				// First positive crossing leaving the grid: starts lap 1 without lap count or tire wear.
				nextStarted = true
				nextMaxSector = int(track.Sector0)
			} else if nextMaxSector == int(track.Sector2) {
				// Completed a full valid lap (S0 -> S1 -> S2 -> finish edge)!
				nextLap++
				completesLap = true
				nextMaxSector = int(track.Sector0)
				if nextLap >= state.Settings.TotalLaps {
					// Final checkered flag: NO +1 tire wear (A-08 prevents abandonment on finish line).
					finishesRace = true
				} else {
					// Intermediate lap 1..N-1: +1 tire wear (A-08).
					tiresLapWear++
				}
			}
		}

		// Update sequential anti-reverse sector tracker while running.
		if nextStarted && !finishesRace {
			if sec, ok := lt.SectorOf(curr); ok {
				if nextMaxSector == int(track.Sector0) && sec == track.Sector1 {
					nextMaxSector = int(track.Sector1)
				} else if nextMaxSector == int(track.Sector1) && sec == track.Sector2 {
					nextMaxSector = int(track.Sector2)
				}
			}
		}

		// Check if stepping onto/past the active Ponto Meteorológico (informational flag for preview).
		if activeWP > 0 && nextStarted && (nextLap+1) >= state.Weather.TriggerLap {
			if wp, ok := lt.Derived.WeatherPointByCell[curr]; ok && wp == activeWP {
				triggersWeather = true
				weatherPointNum = activeWP
			} else if hasWPThreshold {
				if prog, ok := lt.ProgressOf(curr); ok && prog >= activeWPThreshold {
					triggersWeather = true
					weatherPointNum = activeWP
				}
			}
		}

		// Stop moving further once checkered flag is crossed.
		if finishesRace {
			break
		}
	}

	// Determine final non-accident outcome on destination cell.
	if outcome == OutcomeTrack {
		if finishesRace || completesLap {
			outcome = OutcomeFinish
		} else if destCell, ok := lt.CellAt(curr); ok {
			if destCell.Oil && len(path) > 0 {
				outcome = OutcomeOil
			} else if destCell.Surface == "pit" {
				outcome = OutcomeBoxes
			}
		}
	}

	wd := WearDelta{Tires: tiresLapWear}
	causesAbandon := (car.Wear.Tires + wd.Tires) >= 7
	var wdPtr *WearDelta
	if !wd.IsZero() {
		wdCopy := wd
		wdPtr = &wdCopy
	}

	gVal := gear
	dVal := dir
	sVal := steps
	fromCopy := start
	destCopy := curr
	brakeBit := 0
	if useBrake {
		brakeBit = 1
	}

	act := AvailableAction{
		ActionID:               fmt.Sprintf("move-g%d-b%d-d%d", gear, brakeBit, dir),
		Type:                   ActionMove,
		Gear:                   &gVal,
		UseBrake:               useBrake,
		Direction:              &dVal,
		Steps:                  &sVal,
		From:                   &fromCopy,
		Path:                   path,
		Destination:            &destCopy,
		Outcome:                outcome,
		CrossesFinish:          crossesFinish,
		CompletesLap:           completesLap,
		FinishesRace:           finishesRace,
		TriggersWeatherPoint:   triggersWeather,
		WeatherPointNumber:     weatherPointNum,
		WearDelta:              wdPtr,
		CausesAbandonment:      causesAbandon,
		GravelExitTo:           gravelExitTo,
		CollisionTargetPilotID: collisionTarget,
	}

	return moveSimulation{
		action:        act,
		path:          path,
		destination:   curr,
		outcome:       outcome,
		crossesFinish: crossesFinish,
		completesLap:  completesLap,
		finishesRace:  finishesRace,
		nextStarted:   nextStarted,
		nextLap:       nextLap,
		nextMaxSector: nextMaxSector,
		tiresLapWear:  tiresLapWear,
		causesAbandon: causesAbandon,
	}
}

func applyMoveAction(lt *track.LoadedTrack, state *RaceState, pilotID string, action ActionInput) (*RaceState, []Event, error) {
	if action.Type != ActionMove {
		return nil, nil, errBadRequest("INVALID_ACTION", "Ação inválida para o turno atual de corrida.")
	}
	if action.Gear == nil || action.Direction == nil {
		return nil, nil, errBadRequest("INVALID_MOVE", "Informe marcha e direção para executar o movimento.")
	}

	car := state.CarByPilotID(pilotID)
	if car == nil {
		return nil, nil, errBadRequest("PILOT_NOT_FOUND", "Piloto não encontrado na corrida.")
	}

	// Validate against precomputed legal AvailableActions (single source of truth).
	legal := computeRacingMoveActions(lt, state, car)
	var matched *AvailableAction
	for i := range legal {
		a := &legal[i]
		if a.Gear != nil && *a.Gear == *action.Gear &&
			a.Direction != nil && *a.Direction == *action.Direction &&
			a.UseBrake == action.UseBrake {
			matched = a
			break
		}
	}
	if matched == nil {
		return nil, nil, errBadRequest("ILLEGAL_MOVE", "Movimento ilegal: verifique a marcha permitida pela Velocidade Limite (VL) e o ângulo de curva.")
	}

	from := track.HexCoord{Q: car.Q, R: car.R}
	sim := simulateMove(lt, state, car, *action.Gear, *action.Direction, action.UseBrake)

	car.Q = sim.destination.Q
	car.R = sim.destination.R
	car.Direction = *action.Direction
	car.Gear = *action.Gear
	car.Started = sim.nextStarted
	car.Lap = sim.nextLap
	car.MaxSectorReached = sim.nextMaxSector

	if car.Gear > 4 {
		state.RestartWindowOpen = false
	}

	// Apply basic stop behavior for gravel/collision/oil so core races never deadlock;
	// Ticket #18 extends these hooks with full Quadro de Eventos penalties, recovery turns, and restarts.
	if sim.outcome == OutcomeGravel || sim.outcome == OutcomeCollision || sim.outcome == OutcomeOil {
		car.Gear = 0
	}

	// Apply lap tire wear (A-08: +1 only on intermediate laps 1..N-1).
	if sim.tiresLapWear > 0 {
		car.Wear.Tires += sim.tiresLapWear
		if car.Wear.Tires >= 7 {
			car.Wear.Tires = 7
			car.Status = CarStatusAbandoned
			state.AbandonOrder = append(state.AbandonOrder, car.PilotID)
			car.AbandonOrder = len(state.AbandonOrder)
		}
	}

	// Mark finished if final checkered flag crossed (A-08 guarantees no tire wear on final lap).
	if sim.finishesRace && car.Status != CarStatusAbandoned {
		car.Status = CarStatusFinished
		state.FinishOrder = append(state.FinishOrder, car.PilotID)
		car.FinishOrder = len(state.FinishOrder)
	}

	gVal := *action.Gear
	dVal := *action.Direction
	sVal := *sim.action.Steps
	to := sim.destination
	events := []Event{{
		Type:      "car_moved",
		PilotID:   pilotID,
		Gear:      &gVal,
		UseBrake:  action.UseBrake,
		Direction: &dVal,
		Steps:     &sVal,
		From:      &from,
		To:        &to,
		Path:      append([]track.HexCoord(nil), sim.path...),
		Outcome:   sim.outcome,
		WearDelta: sim.action.WearDelta,
	}}

	if sim.completesLap {
		events = append(events, Event{
			Type:           "lap_completed",
			PilotID:        pilotID,
			Lap:            car.Lap,
			TotalLaps:      state.Settings.TotalLaps,
			TiresWearDelta: sim.tiresLapWear,
			FinishedRace:   sim.finishesRace,
		})
	}

	// Check race finish rule.
	if checkRaceFinished(lt, state, sim.finishesRace) {
		events = append(events, Event{
			Type:      "race_finished",
			Standings: RankStandings(lt, state),
			Reason:    state.FinishReason,
		})
		return state, events, nil
	}

	// Advance turn / complete round (A-04).
	advanceRacingTurn(lt, state)
	return state, events, nil
}

func checkRaceFinished(lt *track.LoadedTrack, state *RaceState, justFinished bool) bool {
	if justFinished && state.Settings.FinishRule == FinishRuleFirstCrosses {
		state.Phase = PhaseFinished
		state.FinishReason = string(FinishRuleFirstCrosses)
		return true
	}

	activeCount := 0
	for _, c := range state.Cars {
		if c.Status != CarStatusFinished && c.Status != CarStatusAbandoned {
			activeCount++
		}
	}
	if activeCount == 0 {
		state.Phase = PhaseFinished
		state.FinishReason = string(FinishRuleAllFinish)
		return true
	}
	return false
}

func advanceRacingTurn(lt *track.LoadedTrack, state *RaceState) {
	isActive := func(pilotID string) bool {
		c := state.CarByPilotID(pilotID)
		return c != nil && c.Status != CarStatusFinished && c.Status != CarStatusAbandoned
	}

	// Advance within the current round (each active car plays once per round, A-04).
	for nextIdx := state.ActiveIndex + 1; nextIdx < len(state.TurnOrder); nextIdx++ {
		if isActive(state.TurnOrder[nextIdx]) {
			state.ActiveIndex = nextIdx
			return
		}
	}

	// Complete round finished! Start next round.
	state.Round++
	if state.Settings.TurnOrder == TurnOrderDynamic {
		// A-04: Recalculate turn order ONLY at the start of a new complete round using A-15.
		standings := RankStandings(lt, state)
		nextOrder := make([]string, 0, len(state.Cars))
		for _, st := range standings {
			if isActive(st.PilotID) {
				nextOrder = append(nextOrder, st.PilotID)
			}
		}
		state.TurnOrder = nextOrder
	} else {
		// Fixed turn order: retain original grid order among remaining active cars.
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
