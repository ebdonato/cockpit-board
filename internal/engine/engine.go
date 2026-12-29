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
		switch car.Status {
		case CarStatusGravel:
			return computeGravelReturnActions(lt, state, car)
		case CarStatusOilSpin:
			return computeOilStraightenActions(car)
		case CarStatusPitStopped:
			return computePitStoppedActions(lt, state, car)
		}
		if acts, handled := computeOilBlockedExitActions(lt, state, car); handled {
			return acts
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
		car := next.CarByPilotID(pilotID)
		if car == nil {
			return nil, nil, errBadRequest("PILOT_NOT_FOUND", "Piloto não encontrado na corrida.")
		}
		switch car.Status {
		case CarStatusGravel:
			return applyGravelTurnAction(lt, next, car, action, rng)
		case CarStatusOilSpin:
			return applyOilStraightenAction(lt, next, car, action)
		case CarStatusPitStopped:
			return applyPitStoppedAction(lt, next, car, action, rng)
		}
		if action.Type == ActionStayStopped {
			return applyOilStayStoppedAction(lt, next, car)
		}
		return applyMoveAction(lt, next, pilotID, action, rng)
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
	if len(deck) > 0 {
		state.Weather.CurrentWeather = deck[0]
	}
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

func isAtOrPastWeatherPoint(lt *track.LoadedTrack, h track.HexCoord, wp int) bool {
	if lt == nil || wp < 1 || wp > 6 {
		return false
	}
	if cellWP, ok := lt.Derived.WeatherPointByCell[h]; ok && cellWP == wp {
		return true
	}
	if thresh, ok := lt.WeatherThreshold(wp); ok {
		if prog, ok := lt.ProgressOf(h); ok && prog >= thresh {
			return true
		}
	}
	return false
}

// maybeTriggerWeatherRoutine evaluates A-05 after a car moves:
// If the car is the leader (A-15) and reached or crossed the active Ponto Meteorológico
// on a lap >= triggerLap (including through Boxes in parallel), reshuffles the 10 public cards,
// updates current weather & VL, draws the next point (1..6), and schedules triggerLap to the
// next lap if the newly drawn point is already reached/passed by the leader on this lap.
func maybeTriggerWeatherRoutine(lt *track.LoadedTrack, state *RaceState, car *CarState, crossedWP bool, rng RNG) *Event {
	if lt == nil || state == nil || car == nil {
		return nil
	}
	if state.Phase == PhaseFinished || car.Status == CarStatusAbandoned || car.Status == CarStatusFinished || !car.Started {
		return nil
	}
	activeWP := state.Weather.ActiveWeatherPoint
	if activeWP < 1 || activeWP > 6 {
		return nil
	}

	standings := RankStandings(lt, state)
	if len(standings) == 0 || standings[0].PilotID != car.PilotID {
		return nil
	}

	currHex := track.HexCoord{Q: car.Q, R: car.R}
	currentLap := car.Lap + 1
	triggered := crossedWP
	if !triggered && currentLap >= state.Weather.TriggerLap && isAtOrPastWeatherPoint(lt, currHex, activeWP) {
		triggered = true
	}
	if !triggered {
		return nil
	}

	prevWP := activeWP
	evt := executeWeatherRoutine(state, rng, false, currentLap)
	nextWP := state.Weather.ActiveWeatherPoint

	// A-05: If the newly drawn Ponto Meteorológico was already reached or passed by the leader
	// on the current lap, defer its trigger to the next lap (currentLap + 1).
	if isAtOrPastWeatherPoint(lt, currHex, nextWP) {
		state.Weather.TriggerLap = currentLap + 1
		evt.TriggerLap = currentLap + 1
	}

	evt.TriggeredByPilotID = car.PilotID
	evt.TriggeredWeatherPoint = prevWP
	return &evt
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

	var launchSim *moveSimulation
	if launched {
		sim := simulateMove(lt, state, car, 1, car.Direction, false)
		launchSim = &sim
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

	if launchSim != nil && launchSim.outcome == OutcomeCollision {
		if launchSim.triggersRestart {
			events = append(events, executeNovaLargada(lt, state, car, launchSim.collisionTarget)...)
			if checkRaceFinished(lt, state, false) {
				events = append(events, Event{
					Type:      "race_finished",
					Standings: RankStandings(lt, state),
					Reason:    state.FinishReason,
				})
			}
			return state, events, nil
		}
		if launchSim.collisionTarget != "" {
			if !launchSim.collisionWear.IsZero() {
				if ab, reason := applyWearDelta(&car.Wear, launchSim.collisionWear); ab {
					events = append(events, abandonCar(state, car, reason))
				}
			}
			cw := launchSim.collisionWear
			tw := launchSim.targetHitWear
			events = append(events, Event{
				Type:             "collision",
				PilotID:          pilotID,
				TargetPilotID:    launchSim.collisionTarget,
				HighSpeed:        false,
				TriggeredRestart: false,
				WearDelta:        &cw,
				TargetWearDelta:  &tw,
			})
			if target := state.CarByPilotID(launchSim.collisionTarget); target != nil && target.Status != CarStatusAbandoned {
				if target.Status != CarStatusOilSpin && target.Status != CarStatusPitStopped {
					target.Gear = 1
				}
				if ab, reason := applyWearDelta(&target.Wear, launchSim.targetHitWear); ab {
					events = append(events, abandonCar(state, target, reason))
				}
			}
			if checkRaceFinished(lt, state, false) {
				events = append(events, Event{
					Type:      "race_finished",
					Standings: RankStandings(lt, state),
					Reason:    state.FinishReason,
				})
				return state, events, nil
			}
		}
	}

	advanceStartRollsTurn(state)
	return state, events, nil
}

func advanceStartRollsTurn(state *RaceState) {
	state.ActiveIndex++
	for state.ActiveIndex < len(state.TurnOrder) {
		c := state.CarByPilotID(state.TurnOrder[state.ActiveIndex])
		if c != nil && c.Status != CarStatusAbandoned && c.Status != CarStatusFinished {
			return
		}
		state.ActiveIndex++
	}
	// Transition to live racing: Round 1 always follows grid order (A-04).
	state.Phase = PhaseRacing
	state.Subphase = SubphaseNone
	state.Round = 1
	state.ActiveIndex = 0
	for state.ActiveIndex < len(state.TurnOrder) {
		c := state.CarByPilotID(state.TurnOrder[state.ActiveIndex])
		if c != nil && c.Status != CarStatusAbandoned && c.Status != CarStatusFinished {
			return
		}
		state.ActiveIndex++
	}
}

type moveSimulation struct {
	action          AvailableAction
	path            []track.HexCoord
	destination     track.HexCoord
	outcome         Outcome
	crossesFinish   bool
	completesLap    bool
	finishesRace    bool
	nextStarted     bool
	nextLap         int
	nextMaxSector   int
	tiresLapWear    int
	causesAbandon   bool
	triggersRestart bool
	reachedCutoff   bool
	collisionTarget string
	collisionWear   WearDelta
	targetHitWear   WearDelta
	gravelWear      WearDelta
}

func allowedRelativeDeltas(maxAngleDeg int) []int {
	if maxAngleDeg == 120 {
		return []int{-2, -1, 0, 1, 2}
	}
	return []int{-1, 0, 1}
}

func canUseDeliberateBrake(car *CarState, gear int) bool {
	return car != nil && car.Wear.Brakes <= 2 && gear >= 1
}

func isHighSpeedGear(gear int) bool {
	return gear >= 5
}

func clearGravelState(car *CarState) {
	car.GravelExitHex = nil
	car.GravelHex = nil
	car.GravelDir = nil
}

func abandonCar(state *RaceState, car *CarState, reason string) Event {
	car.Status = CarStatusAbandoned
	car.Gear = 0
	clearGravelState(car)
	state.AbandonOrder = append(state.AbandonOrder, car.PilotID)
	car.AbandonOrder = len(state.AbandonOrder)
	return Event{
		Type:         "car_abandoned",
		PilotID:      car.PilotID,
		Reason:       reason,
		AbandonOrder: car.AbandonOrder,
	}
}

func collisionCausadorWear(highSpeed bool) WearDelta {
	if highSpeed {
		return WearDelta{Suspension: 2, Tires: 1, Spoiler: 1, Brakes: 1}
	}
	return WearDelta{Suspension: 1, Tires: 1, Spoiler: 1, Brakes: 1}
}

func collisionTargetWear(highSpeed bool) WearDelta {
	if highSpeed {
		return WearDelta{Suspension: 1, Spoiler: 2}
	}
	return WearDelta{Suspension: 1, Spoiler: 1}
}

func gravelTrapWear(highSpeed bool) WearDelta {
	if highSpeed {
		return WearDelta{Suspension: 2, Tires: 1, Spoiler: 1}
	}
	return WearDelta{Suspension: 1, Tires: 1, Spoiler: 1}
}

func reachedRestartCutoff(lt *track.LoadedTrack, h track.HexCoord, started bool, lap int) bool {
	if lt == nil {
		return false
	}
	if lap >= 1 {
		return true
	}
	if !started {
		return false
	}
	cutoffWP := lt.Def.RestartCutoffWeatherPoint
	if wp, ok := lt.Derived.WeatherPointByCell[h]; ok && wp == cutoffWP {
		return true
	}
	if thresh, ok := lt.WeatherThreshold(cutoffWP); ok {
		if prog, ok := lt.ProgressOf(h); ok && prog >= thresh {
			return true
		}
	}
	return false
}

func wouldTriggerRestart(lt *track.LoadedTrack, state *RaceState, mover *CarState, engagedGear int, reachedCutoffDuringMove bool) bool {
	if !state.RestartWindowOpen || state.RestartCount >= 2 || engagedGear > 4 || reachedCutoffDuringMove {
		return false
	}
	for _, c := range state.Cars {
		if c.Status == CarStatusAbandoned || c.Status == CarStatusFinished {
			continue
		}
		if c.PilotID != mover.PilotID {
			if c.Gear > 4 {
				return false
			}
			if reachedRestartCutoff(lt, track.HexCoord{Q: c.Q, R: c.R}, c.Started, c.Lap) {
				return false
			}
		}
	}
	return true
}

func executeNovaLargada(lt *track.LoadedTrack, state *RaceState, causador *CarState, targetPilotID string) []Event {
	events := []Event{{
		Type:             "collision",
		PilotID:          causador.PilotID,
		TargetPilotID:    targetPilotID,
		HighSpeed:        false,
		TriggeredRestart: true,
	}}

	state.RestartCount++
	causadorAbandoned := false
	if causador.ReserveCar {
		causador.ReserveCar = false
	} else {
		causadorAbandoned = true
		events = append(events, abandonCar(state, causador, "no_reserve_car"))
	}

	remainingOrder := make([]string, 0, len(state.Cars))
	for i := range state.Cars {
		c := &state.Cars[i]
		if c.Status == CarStatusAbandoned {
			continue
		}
		if slot, ok := lt.Derived.GridByPosition[c.GridPosition]; ok {
			c.Q = slot.Q
			c.R = slot.R
			c.Direction = slot.Direction
		}
		c.Gear = 0
		c.Status = CarStatusGrid
		c.Wear = WearTracks{}
		c.Lap = 0
		c.Started = false
		c.MaxSectorReached = -1
		c.LastLaunchRoll = nil
		clearGravelState(c)
		remainingOrder = append(remainingOrder, c.PilotID)
	}

	state.RestartWindowOpen = state.RestartCount < 2
	state.Phase = PhaseStarting
	state.Subphase = SubphaseStartRolls
	state.Round = 0
	state.TurnOrder = remainingOrder
	state.ActiveIndex = 0

	events = append(events, Event{
		Type:              "restart_triggered",
		PilotID:           causador.PilotID,
		RestartCount:      state.RestartCount,
		CausadorAbandoned: causadorAbandoned,
		GridOrder:         append([]string(nil), remainingOrder...),
	})
	return events
}

func occupiedOnTrackHexes(state *RaceState, excludePilotID string) map[track.HexCoord]string {
	occupied := make(map[track.HexCoord]string, len(state.Cars))
	for _, other := range state.Cars {
		if other.PilotID == excludePilotID ||
			other.Status == CarStatusFinished ||
			other.Status == CarStatusAbandoned ||
			other.Status == CarStatusGravel {
			continue
		}
		occupied[track.HexCoord{Q: other.Q, R: other.R}] = other.PilotID
	}
	return occupied
}

func bestReentryDirection(lt *track.LoadedTrack, hex track.HexCoord, preferredDir int) int {
	const eps = 1e-9
	currCell, hasCurr := lt.CellAt(hex)
	currProg, _ := lt.ProgressOf(hex)

	found := false
	bestDir := preferredDir
	bestDelta := 0.0
	bestCrossesFinish := false
	bestSameSurface := false
	bestAngDist := 7

	for d := 0; d < 6; d++ {
		nh := track.Step(hex, d)
		nCell, ok := lt.CellAt(nh)
		if !ok || lt.HasBarrier(hex, nh) {
			continue
		}
		nhProg, _ := lt.ProgressOf(nh)
		crossesFinish := lt.IsFinishEdge(hex, nh)
		var delta float64
		if crossesFinish {
			delta = (nhProg + 1.0) - currProg
		} else if lt.IsFinishEdge(nh, hex) {
			delta = (nhProg - 1.0) - currProg
		} else {
			delta = nhProg - currProg
		}
		sameSurface := hasCurr && nCell.Surface == currCell.Surface
		angDist := ((d - preferredDir) % 6 + 6) % 6
		if 6-angDist < angDist {
			angDist = 6 - angDist
		}

		better := false
		if !found {
			better = true
		} else if delta > bestDelta+eps {
			better = true
		} else if delta >= bestDelta-eps {
			if crossesFinish && !bestCrossesFinish {
				better = true
			} else if crossesFinish == bestCrossesFinish {
				if sameSurface && !bestSameSurface {
					better = true
				} else if sameSurface == bestSameSurface && angDist < bestAngDist {
					better = true
				}
			}
		}

		if better {
			found = true
			bestDir = d
			bestDelta = delta
			bestCrossesFinish = crossesFinish
			bestSameSurface = sameSurface
			bestAngDist = angDist
		}
	}
	return bestDir
}

func computeOilStraightenActions(car *CarState) []AvailableAction {
	curr := track.HexCoord{Q: car.Q, R: car.R}
	actions := make([]AvailableAction, 0, 6)
	for d := 0; d < 6; d++ {
		dirVal := d
		g := 0
		s := 0
		fromCopy := curr
		destCopy := curr
		actions = append(actions, AvailableAction{
			ActionID:    fmt.Sprintf("oil-straighten-d%d", d),
			Type:        ActionOilStraighten,
			Gear:        &g,
			Direction:   &dirVal,
			Steps:       &s,
			From:        &fromCopy,
			Destination: &destCopy,
			Outcome:     OutcomeOil,
		})
	}
	return actions
}

func relativeAngleIfValid(fromDir, toDir int) *int {
	diff := ((toDir - fromDir) % 6 + 6) % 6
	switch diff {
	case 0:
		v := 0
		return &v
	case 1:
		v := 60
		return &v
	case 2:
		v := 120
		return &v
	case 4:
		v := -120
		return &v
	case 5:
		v := -60
		return &v
	default:
		// 180 deg is omitted from relativeAngleDeg enum in protocol schema.
		return nil
	}
}

// computeOilBlockedExitActions handles A-11 + A-16 when a car in PM on an oil cell
// (having straightened on the previous turn) finds its chosen forward hex blocked.
// In that case it may exit in 1st gear toward any free adjacent playable Casa without colliding,
// or stay_stopped in PM if all adjacent playable Casas are occupied.
func computeOilBlockedExitActions(lt *track.LoadedTrack, state *RaceState, car *CarState) ([]AvailableAction, bool) {
	if car.Status != CarStatusRacing || car.Gear != 0 {
		return nil, false
	}
	curr := track.HexCoord{Q: car.Q, R: car.R}
	cell, ok := lt.CellAt(curr)
	if !ok || !cell.Oil {
		return nil, false
	}

	occupied := occupiedOnTrackHexes(state, car.PilotID)
	fwdHex := track.Step(curr, car.Direction)
	_, fwdValid := lt.CellAt(fwdHex)
	_, fwdOcc := occupied[fwdHex]
	fwdFree := fwdValid && !lt.HasBarrier(curr, fwdHex) && !fwdOcc
	if fwdFree {
		return nil, false
	}

	actions := make([]AvailableAction, 0, 6)
	for d := 0; d < 6; d++ {
		nh := track.Step(curr, d)
		if _, valid := lt.CellAt(nh); !valid || lt.HasBarrier(curr, nh) {
			continue
		}
		if _, occ := occupied[nh]; occ {
			continue
		}
		sim := simulateMove(lt, state, car, 1, d, false)
		sim.action.RelativeAngleDeg = relativeAngleIfValid(car.Direction, d)
		actions = append(actions, sim.action)
	}
	if len(actions) == 0 {
		g := 0
		s := 0
		fromCopy := curr
		destCopy := curr
		actions = append(actions, AvailableAction{
			ActionID:    "stay-stopped",
			Type:        ActionStayStopped,
			Gear:        &g,
			Steps:       &s,
			From:        &fromCopy,
			Destination: &destCopy,
			Outcome:     OutcomeOil,
		})
	}
	return actions, true
}

func applyOilStraightenAction(lt *track.LoadedTrack, state *RaceState, car *CarState, action ActionInput) (*RaceState, []Event, error) {
	if action.Type != ActionOilStraighten {
		return nil, nil, errBadRequest("INVALID_ACTION", "Seu carro sofreu Derrapagem: escolha uma das 6 direções para endireitar o carro.")
	}
	legal := computeOilStraightenActions(car)
	var matched *AvailableAction
	for i := range legal {
		a := &legal[i]
		if action.ActionID != "" && a.ActionID == action.ActionID {
			matched = a
			break
		}
		if action.ActionID == "" && action.Direction != nil && a.Direction != nil && *a.Direction == *action.Direction {
			matched = a
			break
		}
	}
	if matched == nil {
		return nil, nil, errBadRequest("INVALID_DIRECTION", "Direção inválida para endireitar o carro após Derrapagem (informe 0 a 5).")
	}

	dirVal := *matched.Direction
	car.Direction = dirVal
	car.Gear = 0
	car.Status = CarStatusRacing

	to := track.HexCoord{Q: car.Q, R: car.R}
	events := []Event{{
		Type:      "oil_straightened",
		PilotID:   car.PilotID,
		Direction: &dirVal,
		To:        &to,
	}}
	advanceRacingTurn(lt, state)
	return state, events, nil
}

func applyOilStayStoppedAction(lt *track.LoadedTrack, state *RaceState, car *CarState) (*RaceState, []Event, error) {
	acts, handled := computeOilBlockedExitActions(lt, state, car)
	if !handled || len(acts) != 1 || acts[0].Type != ActionStayStopped {
		return nil, nil, errBadRequest("ILLEGAL_ACTION", "A ação permanecer parado (PM) só é permitida quando todas as saídas válidas estiverem bloqueadas.")
	}
	car.Gear = 0
	to := track.HexCoord{Q: car.Q, R: car.R}
	events := []Event{{
		Type:    "stayed_stopped",
		PilotID: car.PilotID,
		To:      &to,
		Reason:  "oil_blocked",
	}}
	advanceRacingTurn(lt, state)
	return state, events, nil
}

func buildGravelReturnAction(lt *track.LoadedTrack, state *RaceState, car *CarState, exitHex, dest track.HexCoord, cell track.Cell, actionID string) AvailableAction {
	g := 1
	s := 1
	dirVal := bestReentryDirection(lt, dest, car.Direction)
	fromCopy := exitHex
	destCopy := dest

	crossesFinish := dest != exitHex && lt.IsFinishEdge(exitHex, dest)
	nextStarted := car.Started
	nextLap := car.Lap
	completesLap := false
	finishesRace := false
	tiresLapWear := 0
	if crossesFinish && !car.Started {
		nextStarted = true
	} else if crossesFinish && car.Started && car.MaxSectorReached == int(track.Sector2) {
		completesLap = true
		nextLap = car.Lap + 1
		if nextLap >= state.Settings.TotalLaps {
			finishesRace = true
		} else {
			tiresLapWear = 1
		}
	}

	triggersWeatherPoint := false
	weatherPointNumber := 0
	activeWP := state.Weather.ActiveWeatherPoint
	if activeWP > 0 && nextStarted && (nextLap+1) >= state.Weather.TriggerLap && isAtOrPastWeatherPoint(lt, dest, activeWP) {
		triggersWeatherPoint = true
		weatherPointNumber = activeWP
	}

	out := OutcomeTrack
	if finishesRace {
		out = OutcomeFinish
	} else if cell.Oil {
		out = OutcomeOil
	} else if completesLap {
		out = OutcomeFinish
	} else if cell.Surface == "pit" {
		out = OutcomeBoxes
	}

	var wdPtr *WearDelta
	if tiresLapWear > 0 {
		wd := WearDelta{Tires: tiresLapWear}
		wdPtr = &wd
	}
	causesAbandon := (car.Wear.Tires + tiresLapWear) >= 7

	return AvailableAction{
		ActionID:             actionID,
		Type:                 ActionGravelReturn,
		Gear:                 &g,
		Direction:            &dirVal,
		Steps:                &s,
		From:                 &fromCopy,
		Path:                 []track.HexCoord{destCopy},
		Destination:          &destCopy,
		Outcome:              out,
		CrossesFinish:        crossesFinish,
		CompletesLap:         completesLap,
		FinishesRace:         finishesRace,
		TriggersWeatherPoint: triggersWeatherPoint,
		WeatherPointNumber:   weatherPointNumber,
		WearDelta:            wdPtr,
		CausesAbandonment:    causesAbandon,
	}
}

func computeGravelReturnActions(lt *track.LoadedTrack, state *RaceState, car *CarState) []AvailableAction {
	exitHex := track.HexCoord{Q: car.Q, R: car.R}
	if car.GravelExitHex != nil {
		exitHex = *car.GravelExitHex
	}
	occupied := occupiedOnTrackHexes(state, car.PilotID)
	actions := make([]AvailableAction, 0, 7)

	// 1. Returning to gravelExitHex itself (if free, and adjacent to GravelHex when external Brita, A-14).
	_, exitOcc := occupied[exitHex]
	exitAdjGravel := car.GravelHex == nil || track.AreAdjacent(*car.GravelHex, exitHex)
	if !exitOcc && exitAdjGravel {
		if cell, ok := lt.CellAt(exitHex); ok {
			actions = append(actions, buildGravelReturnAction(lt, state, car, exitHex, exitHex, cell, "gravel-return-self"))
		}
	}

	// 2. Returning to any free adjacent playable Casa without crossing a Muro (and adjacent to GravelHex when external Brita, A-14).
	for d := 0; d < 6; d++ {
		nextHex := track.Step(exitHex, d)
		cell, ok := lt.CellAt(nextHex)
		if !ok || lt.HasBarrier(exitHex, nextHex) {
			continue
		}
		if _, occ := occupied[nextHex]; occ {
			continue
		}
		if car.GravelHex != nil && !track.AreAdjacent(*car.GravelHex, nextHex) {
			continue
		}
		actions = append(actions, buildGravelReturnAction(lt, state, car, exitHex, nextHex, cell, fmt.Sprintf("gravel-return-d%d", d)))
	}

	// A-16: If all valid return hexes are occupied, offer stay_stopped in PM.
	if len(actions) == 0 {
		g := 0
		s := 0
		fromCopy := exitHex
		destCopy := exitHex
		actions = append(actions, AvailableAction{
			ActionID:    "stay-stopped",
			Type:        ActionStayStopped,
			Gear:        &g,
			Steps:       &s,
			From:        &fromCopy,
			Destination: &destCopy,
			Outcome:     OutcomeTrack,
		})
	}

	return actions
}

func applyGravelTurnAction(lt *track.LoadedTrack, state *RaceState, car *CarState, action ActionInput, rng RNG) (*RaceState, []Event, error) {
	legal := computeGravelReturnActions(lt, state, car)
	exitHex := track.HexCoord{Q: car.Q, R: car.R}
	if car.GravelExitHex != nil {
		exitHex = *car.GravelExitHex
	}

	if action.Type == ActionStayStopped {
		if len(legal) != 1 || legal[0].Type != ActionStayStopped {
			return nil, nil, errBadRequest("ILLEGAL_ACTION", "Há Casas livres para retornar da Brita; escolha uma Casa de retorno em 1ª marcha.")
		}
		to := exitHex
		events := []Event{{
			Type:    "stayed_stopped",
			PilotID: car.PilotID,
			To:      &to,
			Reason:  "gravel_blocked",
		}}
		advanceRacingTurn(lt, state)
		return state, events, nil
	}

	if action.Type != ActionGravelReturn {
		return nil, nil, errBadRequest("INVALID_ACTION", "Seu carro está na Brita: escolha uma Casa livre para retornar em 1ª marcha.")
	}

	var matched *AvailableAction
	for i := range legal {
		a := &legal[i]
		if a.Type != ActionGravelReturn {
			continue
		}
		if action.ActionID != "" && a.ActionID == action.ActionID {
			matched = a
			break
		}
		if action.ActionID == "" && action.Destination != nil && a.Destination != nil && *a.Destination == *action.Destination {
			matched = a
			break
		}
	}
	if matched == nil && action.ActionID == "" && action.Destination == nil && action.Direction != nil {
		targetAdj := track.Step(exitHex, *action.Direction)
		for i := range legal {
			a := &legal[i]
			if a.Type == ActionGravelReturn && a.Destination != nil && *a.Destination == targetAdj {
				matched = a
				break
			}
		}
	}
	if matched == nil {
		return nil, nil, errBadRequest("ILLEGAL_MOVE", "Retorno da Brita inválido: escolha a Casa de saída ou uma Casa de pista livre adjacente sem cruzar Muro.")
	}

	dest := *matched.Destination
	dirVal := *matched.Direction
	car.Q = dest.Q
	car.R = dest.R
	car.Direction = dirVal
	car.Gear = 1
	car.Status = CarStatusRacing
	clearGravelState(car)

	// Process finish line & sector progression when moving from exitHex -> dest (A-08).
	if dest != exitHex && lt.IsFinishEdge(exitHex, dest) {
		if !car.Started {
			car.Started = true
			car.MaxSectorReached = int(track.Sector0)
		} else if car.MaxSectorReached == int(track.Sector2) {
			car.Lap++
			car.MaxSectorReached = int(track.Sector0)
		}
	}
	if car.Started && !matched.FinishesRace {
		if sec, ok := lt.SectorOf(dest); ok {
			if car.MaxSectorReached == int(track.Sector0) && sec == track.Sector1 {
				car.MaxSectorReached = int(track.Sector1)
			} else if car.MaxSectorReached == int(track.Sector1) && sec == track.Sector2 {
				car.MaxSectorReached = int(track.Sector2)
			}
		}
	}
	if reachedRestartCutoff(lt, dest, car.Started, car.Lap) {
		state.RestartWindowOpen = false
	}

	fromCopy := exitHex
	toCopy := dest
	events := []Event{{
		Type:      "gravel_returned",
		PilotID:   car.PilotID,
		From:      &fromCopy,
		To:        &toCopy,
		Direction: &dirVal,
		Outcome:   matched.Outcome,
	}}

	if matched.CompletesLap {
		tiresWear := 0
		if matched.WearDelta != nil {
			tiresWear = matched.WearDelta.Tires
		}
		events = append(events, Event{
			Type:           "lap_completed",
			PilotID:        car.PilotID,
			Lap:            car.Lap,
			TotalLaps:      state.Settings.TotalLaps,
			TiresWearDelta: tiresWear,
			FinishedRace:   matched.FinishesRace,
		})
	}

	if matched.WearDelta != nil && !matched.WearDelta.IsZero() {
		if ab, reason := applyWearDelta(&car.Wear, *matched.WearDelta); ab {
			events = append(events, abandonCar(state, car, reason))
		}
	}

	if matched.FinishesRace && car.Status != CarStatusAbandoned {
		car.Status = CarStatusFinished
		state.FinishOrder = append(state.FinishOrder, car.PilotID)
		car.FinishOrder = len(state.FinishOrder)
	} else if matched.Outcome == OutcomeOil && car.Status != CarStatusAbandoned {
		car.Status = CarStatusOilSpin
		car.Gear = 0
		events = append(events, Event{
			Type:    "oil_spin",
			PilotID: car.PilotID,
			To:      &toCopy,
		})
	} else if car.Status != CarStatusAbandoned {
		if destCell, ok := lt.CellAt(dest); ok && destCell.Surface == "pit" {
			car.Status = CarStatusPit
		} else {
			car.Status = CarStatusRacing
		}
	}

	if checkRaceFinished(lt, state, matched.FinishesRace) {
		events = append(events, Event{
			Type:      "race_finished",
			Standings: RankStandings(lt, state),
			Reason:    state.FinishReason,
		})
		return state, events, nil
	}

	if wEvt := maybeTriggerWeatherRoutine(lt, state, car, matched.TriggersWeatherPoint, rng); wEvt != nil {
		events = append(events, *wEvt)
	}

	advanceRacingTurn(lt, state)
	return state, events, nil
}

func addWearDelta(a, b WearDelta) WearDelta {
	return WearDelta{
		Suspension: a.Suspension + b.Suspension,
		Tires:      a.Tires + b.Tires,
		Spoiler:    a.Spoiler + b.Spoiler,
		Brakes:     a.Brakes + b.Brakes,
	}
}

func applyWearDelta(w *WearTracks, delta WearDelta) (abandoned bool, reason string) {
	w.Suspension += delta.Suspension
	if w.Suspension > 10 {
		w.Suspension = 10
	}
	w.Tires += delta.Tires
	if w.Tires > 7 {
		w.Tires = 7
	}
	w.Spoiler += delta.Spoiler
	if w.Spoiler > 4 {
		w.Spoiler = 4
	}
	w.Brakes += delta.Brakes
	if w.Brakes > 4 {
		w.Brakes = 4
	}
	if w.Suspension >= 10 {
		return true, "suspension"
	}
	if w.Tires >= 7 {
		return true, "tires"
	}
	return false, ""
}

func computeRacingMoveActions(lt *track.LoadedTrack, state *RaceState, car *CarState) []AvailableAction {
	vl, _, _ := ComputeVL(car.Wear, car.TireType, state.Weather.CurrentWeather)
	cell, hasCell := lt.CellAt(track.HexCoord{Q: car.Q, R: car.R})
	inPit := hasCell && cell.Surface == "pit"
	gears := LegalGears(car.Gear, vl, inPit)
	deltas := allowedRelativeDeltas(state.Settings.MaxTurnAngleDeg)

	actions := make([]AvailableAction, 0, len(gears)*len(deltas)*2)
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
		if canUseDeliberateBrake(car, g) {
			for _, delta := range deltas {
				absDir := ((car.Direction+delta)%6 + 6) % 6
				sim := simulateMove(lt, state, car, g, absDir, true)
				rel := delta * 60
				sim.action.RelativeAngleDeg = &rel
				actions = append(actions, sim.action)
			}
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
	reachedCutoff := reachedRestartCutoff(lt, start, nextStarted, nextLap)

	// Build occupancy index for active on-track cars (excluding self, finished, abandoned, gravel).
	occupied := occupiedOnTrackHexes(state, car.PilotID)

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

		// Track restartCutoffWeatherPoint progression (A-06).
		if !reachedCutoff && reachedRestartCutoff(lt, curr, nextStarted, nextLap) {
			reachedCutoff = true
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
		if finishesRace {
			outcome = OutcomeFinish
		} else if destCell, ok := lt.CellAt(curr); ok {
			if destCell.Oil && len(path) > 0 {
				outcome = OutcomeOil
			} else if completesLap {
				outcome = OutcomeFinish
			} else if destCell.Surface == "pit" {
				outcome = OutcomeBoxes
			}
		} else if completesLap {
			outcome = OutcomeFinish
		}
	}

	highSpeed := isHighSpeedGear(gear)
	wd := WearDelta{Tires: tiresLapWear}
	if useBrake {
		wd.Tires++
		wd.Brakes++
	}
	var collisionWear WearDelta
	var targetHitWear WearDelta
	var gravelWear WearDelta
	triggersRestart := false
	causesAbandon := false

	if outcome == OutcomeCollision {
		if wouldTriggerRestart(lt, state, car, gear, reachedCutoff) {
			triggersRestart = true
			wd = WearDelta{}
			causesAbandon = !car.ReserveCar
		} else {
			collisionWear = collisionCausadorWear(highSpeed)
			targetHitWear = collisionTargetWear(highSpeed)
			wd = addWearDelta(wd, collisionWear)
		}
	} else if outcome == OutcomeGravel {
		gravelWear = gravelTrapWear(highSpeed)
		wd = addWearDelta(wd, gravelWear)
	}
	if !triggersRestart {
		causesAbandon = (car.Wear.Suspension+wd.Suspension) >= 10 || (car.Wear.Tires+wd.Tires) >= 7
	}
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
		TriggersRestart:        triggersRestart,
		GravelExitTo:           gravelExitTo,
		CollisionTargetPilotID: collisionTarget,
	}

	return moveSimulation{
		action:          act,
		path:            path,
		destination:     curr,
		outcome:         outcome,
		crossesFinish:   crossesFinish,
		completesLap:    completesLap,
		finishesRace:    finishesRace,
		nextStarted:     nextStarted,
		nextLap:         nextLap,
		nextMaxSector:   nextMaxSector,
		tiresLapWear:    tiresLapWear,
		causesAbandon:   causesAbandon,
		triggersRestart: triggersRestart,
		reachedCutoff:   reachedCutoff,
		collisionTarget: collisionTarget,
		collisionWear:   collisionWear,
		targetHitWear:   targetHitWear,
		gravelWear:      gravelWear,
	}
}

func applyMoveAction(lt *track.LoadedTrack, state *RaceState, pilotID string, action ActionInput, rng RNG) (*RaceState, []Event, error) {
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
	legal := AvailableActions(lt, state, pilotID)
	var matched *AvailableAction
	for i := range legal {
		a := &legal[i]
		if a.Type != ActionMove {
			continue
		}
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

	if car.Gear > 4 || sim.reachedCutoff {
		state.RestartWindowOpen = false
	}

	// Apply basic stop behavior for gravel/collision/oil.
	if sim.outcome == OutcomeGravel || sim.outcome == OutcomeCollision || sim.outcome == OutcomeOil {
		car.Gear = 0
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

	// A-06: Nova Largada triggered by early low-speed collision before cutoff weather point!
	if sim.outcome == OutcomeCollision && sim.triggersRestart {
		events = append(events, executeNovaLargada(lt, state, car, sim.collisionTarget)...)
		if checkRaceFinished(lt, state, false) {
			events = append(events, Event{
				Type:      "race_finished",
				Standings: RankStandings(lt, state),
				Reason:    state.FinishReason,
			})
		}
		return state, events, nil
	}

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

	// Apply wear to moving car (brakes + lap + collision/gravel).
	var moveWear WearDelta
	if sim.action.WearDelta != nil {
		moveWear = *sim.action.WearDelta
	}
	if !moveWear.IsZero() {
		if ab, reason := applyWearDelta(&car.Wear, moveWear); ab {
			events = append(events, abandonCar(state, car, reason))
		}
	}

	// Apply gravel trap state and event (A-14).
	if sim.outcome == OutcomeGravel {
		exitCopy := sim.destination
		dirCopy := *action.Direction
		gw := sim.gravelWear
		events = append(events, Event{
			Type:          "gravel_trap",
			PilotID:       pilotID,
			HighSpeed:     isHighSpeedGear(*action.Gear),
			GravelExitHex: &exitCopy,
			GravelDir:     &dirCopy,
			WearDelta:     &gw,
		})
		if car.Status != CarStatusAbandoned {
			car.Status = CarStatusGravel
			car.Gear = 0
			car.GravelExitHex = &exitCopy
			car.GravelDir = &dirCopy
			stepHex := track.Step(exitCopy, dirCopy)
			if _, isPlayable := lt.CellAt(stepHex); !isPlayable {
				gHex := stepHex
				car.GravelHex = &gHex
			} else {
				car.GravelHex = nil
			}
		}
	}

	// Apply collision effects to target car (Quadro de Eventos, speed band of causador).
	if sim.outcome == OutcomeCollision && sim.collisionTarget != "" {
		highSpeed := isHighSpeedGear(*action.Gear)
		cw := sim.collisionWear
		tw := sim.targetHitWear
		events = append(events, Event{
			Type:             "collision",
			PilotID:          pilotID,
			TargetPilotID:    sim.collisionTarget,
			HighSpeed:        highSpeed,
			TriggeredRestart: false,
			WearDelta:        &cw,
			TargetWearDelta:  &tw,
		})
		if target := state.CarByPilotID(sim.collisionTarget); target != nil && target.Status != CarStatusAbandoned {
			if target.Status != CarStatusOilSpin && target.Status != CarStatusPitStopped {
				target.Gear = 1
			}
			if ab, reason := applyWearDelta(&target.Wear, sim.targetHitWear); ab {
				events = append(events, abandonCar(state, target, reason))
			}
		}
	}

	// Apply oil spin state and event (A-11: PM, zero mechanical wear).
	if sim.outcome == OutcomeOil && car.Status != CarStatusAbandoned && !sim.finishesRace {
		car.Status = CarStatusOilSpin
		car.Gear = 0
		oilTo := sim.destination
		events = append(events, Event{
			Type:    "oil_spin",
			PilotID: pilotID,
			To:      &oilTo,
		})
	}

	// Mark finished if final checkered flag crossed (A-08 guarantees no tire wear on final lap).
	if sim.finishesRace && car.Status != CarStatusAbandoned {
		car.Status = CarStatusFinished
		state.FinishOrder = append(state.FinishOrder, car.PilotID)
		car.FinishOrder = len(state.FinishOrder)
	} else if car.Status != CarStatusAbandoned && car.Status != CarStatusGravel && car.Status != CarStatusOilSpin {
		if destCell, ok := lt.CellAt(sim.destination); ok && destCell.Surface == "pit" {
			if car.Gear == 0 {
				car.Status = CarStatusPitStopped
				pitTo := sim.destination
				events = append(events, Event{
					Type:      "pit_action",
					PilotID:   pilotID,
					PitAction: "entered_pit_stop",
					To:        &pitTo,
				})
			} else {
				car.Status = CarStatusPit
			}
		} else {
			car.Status = CarStatusRacing
		}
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

	// A-05: In-race Rotina Meteorológica when the leader reaches/crosses active Ponto Meteorológico.
	if wEvt := maybeTriggerWeatherRoutine(lt, state, car, sim.action.TriggersWeatherPoint, rng); wEvt != nil {
		events = append(events, *wEvt)
	}

	// Advance turn / complete round (A-04).
	advanceRacingTurn(lt, state)
	return state, events, nil
}

// ApplyManualAbandon declares manual Abandono for an active car during Starting or Racing,
// removes the car from the Pista, records reverse elimination order, advances the turn
// (including starting subphases and initial Weather Routine), or finishes the race if no active cars remain.
func ApplyManualAbandon(lt *track.LoadedTrack, state *RaceState, pilotID string, rng RNG) (*RaceState, []Event, error) {
	if lt == nil || state == nil {
		return nil, nil, errBadRequest("INVALID_STATE", "Estado de corrida inválido.")
	}
	if rng == nil {
		rng = DefaultRNG()
	}

	next := state.Clone()
	car := next.CarByPilotID(pilotID)
	if car == nil {
		return nil, nil, errBadRequest("PILOT_NOT_FOUND", "Piloto não encontrado na corrida.")
	}
	if car.Status == CarStatusAbandoned || car.Status == CarStatusFinished {
		return nil, nil, errConflict("PILOT_NOT_ACTIVE", "Este Piloto não está mais ativo na Pista.")
	}

	car.Status = CarStatusAbandoned
	car.Gear = 0
	clearGravelState(car)
	next.AbandonOrder = append(next.AbandonOrder, pilotID)
	car.AbandonOrder = len(next.AbandonOrder)

	events := []Event{{
		Type:    "pilot_abandoned",
		PilotID: pilotID,
		Reason:  "manual",
	}}

	activeCount := 0
	finishedCount := 0
	for _, c := range next.Cars {
		switch c.Status {
		case CarStatusFinished:
			finishedCount++
		case CarStatusAbandoned:
		default:
			activeCount++
		}
	}

	if activeCount == 0 {
		next.Phase = PhaseFinished
		if finishedCount > 0 {
			next.FinishReason = string(FinishRuleAllFinish)
		} else {
			next.FinishReason = "all_abandoned"
		}
		events = append(events, Event{
			Type:      "race_finished",
			Standings: RankStandings(lt, next),
			Reason:    next.FinishReason,
		})
		return next, events, nil
	}

	if next.Phase == PhaseStarting {
		removedIdx := -1
		filtered := make([]string, 0, len(next.TurnOrder))
		for i, id := range next.TurnOrder {
			if id == pilotID {
				removedIdx = i
				continue
			}
			filtered = append(filtered, id)
		}
		next.TurnOrder = filtered
		if removedIdx >= 0 && removedIdx < next.ActiveIndex {
			next.ActiveIndex--
		}

		if next.ActiveIndex >= len(next.TurnOrder) {
			if next.Subphase == SubphaseTireSelection {
				weatherEvt := executeWeatherRoutine(next, rng, true, 1)
				events = append(events, weatherEvt)
				next.Subphase = SubphaseStartRolls
				next.ActiveIndex = 0
			} else if next.Subphase == SubphaseStartRolls {
				next.Phase = PhaseRacing
				next.Subphase = SubphaseNone
				next.Round = 1
				next.ActiveIndex = 0
			}
		}
		return next, events, nil
	}

	if next.ActiveIndex >= 0 && next.ActiveIndex < len(next.TurnOrder) && next.TurnOrder[next.ActiveIndex] == pilotID {
		advanceRacingTurn(lt, next)
	}
	return next, events, nil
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
