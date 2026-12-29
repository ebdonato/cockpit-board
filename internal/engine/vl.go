package engine

import (
	"sort"

	"github.com/ebdonato/cockpit-board/internal/track"
)

// ComputeVL computes the Velocidade Limite (VL, 1..6), Pino Limitador (VL+1 or nil when VL==6),
// and whether the car's tire compound mismatches the current weather.
func ComputeVL(wear WearTracks, tire TireType, weather WeatherType) (vl int, limiter *int, mismatch bool) {
	penalty := 0
	if wear.Suspension >= 8 {
		penalty += 2
	} else if wear.Suspension >= 5 {
		penalty++
	}
	if wear.Tires >= 6 {
		penalty++
	}
	if wear.Spoiler >= 3 {
		penalty++
	}
	if wear.Brakes >= 4 {
		penalty++
	}
	mismatch = isTireMismatch(tire, weather)
	if mismatch {
		penalty++
	}
	vl = 6 - penalty
	if vl < 1 {
		vl = 1
	}
	if vl < 6 {
		lim := vl + 1
		limiter = &lim
	}
	return vl, limiter, mismatch
}

func isTireMismatch(tire TireType, weather WeatherType) bool {
	if weather == WeatherNone || tire == TireNone {
		return false
	}
	return (weather == WeatherRain && tire == TireSlick) ||
		(weather == WeatherSun && tire == TireRain)
}

// LegalGears returns the sorted list of legal gears for a normal racing turn,
// respecting ±1 shifts, VL, and A-07 (direct reduction to VL when VL drops below current gear).
// If inPit is true (Boxes before PM), upshifting is forbidden and PM (0) is allowed from 1st.
func LegalGears(currentGear, vl int, inPit bool) []int {
	if vl < 1 {
		vl = 1
	}
	if vl > 6 {
		vl = 6
	}
	minG := currentGear - 1
	if inPit {
		if minG < 0 {
			minG = 0
		}
	} else {
		if minG < 1 {
			minG = 1
		}
	}

	var maxG int
	if currentGear > vl {
		// A-07: VL dropped below current gear between turns -> direct reduction to VL.
		maxG = vl
	} else if inPit {
		// A-09: Upshifting forbidden inside Boxes before reaching PM.
		maxG = currentGear
		if maxG > vl {
			maxG = vl
		}
	} else {
		maxG = currentGear + 1
		if maxG > vl {
			maxG = vl
		}
	}

	var gears []int
	for g := minG; g <= maxG; g++ {
		gears = append(gears, g)
	}
	if len(gears) == 0 {
		// A-07 fallback when currentGear - 1 > vl (e.g. currentGear=6, vl=4 => direct reduction to vl=4).
		gears = append(gears, vl)
	}
	return gears
}

// RankStandings computes the official A-15 classification:
// 1. Finished cars sorted by FinishOrder ascending.
// 2. Active cars sorted by (Started/Lap desc -> BFS Progress desc -> GridPosition asc).
// 3. Abandoned cars sorted by reverse elimination order (AbandonOrder desc: first eliminated is last).
func RankStandings(lt *track.LoadedTrack, state *RaceState) []Standing {
	if state == nil || len(state.Cars) == 0 {
		return []Standing{}
	}

	type rankedCar struct {
		car      CarState
		progress float64
	}
	items := make([]rankedCar, len(state.Cars))
	for i, c := range state.Cars {
		p := 0.0
		if lt != nil {
			if val, ok := lt.ProgressOf(track.HexCoord{Q: c.Q, R: c.R}); ok {
				p = val
			}
		}
		items[i] = rankedCar{car: c, progress: p}
	}

	bucket := func(c CarState) int {
		switch c.Status {
		case CarStatusFinished:
			return 0
		case CarStatusAbandoned:
			return 2
		default:
			return 1
		}
	}

	effectiveLap := func(c CarState) int {
		if !c.Started {
			return -1
		}
		return c.Lap
	}

	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		ba, bb := bucket(a.car), bucket(b.car)
		if ba != bb {
			return ba < bb
		}
		switch ba {
		case 0: // Finished
			if a.car.FinishOrder != b.car.FinishOrder {
				return a.car.FinishOrder < b.car.FinishOrder
			}
			return a.car.GridPosition < b.car.GridPosition
		case 2: // Abandoned: reverse elimination order (first abandoned is last)
			if a.car.AbandonOrder != b.car.AbandonOrder {
				return a.car.AbandonOrder > b.car.AbandonOrder
			}
			return a.car.GridPosition < b.car.GridPosition
		default: // Active on track/grid
			// Before launch rolls begin, preserve pure grid order cleanly.
			if state.Phase == PhaseStarting && state.Subphase == SubphaseTireSelection {
				return a.car.GridPosition < b.car.GridPosition
			}
			la, lb := effectiveLap(a.car), effectiveLap(b.car)
			if la != lb {
				return la > lb
			}
			if a.progress != b.progress {
				return a.progress > b.progress
			}
			return a.car.GridPosition < b.car.GridPosition
		}
	})

	standings := make([]Standing, len(items))
	for i, it := range items {
		standings[i] = Standing{
			Position:     i + 1,
			PilotID:      it.car.PilotID,
			Name:         it.car.Name,
			Color:        it.car.Color,
			GridPosition: it.car.GridPosition,
			Lap:          it.car.Lap,
			Status:       it.car.Status,
			FinishOrder:  it.car.FinishOrder,
			AbandonOrder: it.car.AbandonOrder,
		}
	}
	return standings
}

// BuildView derives the public RaceView from canonical RaceState without mutating state.
func BuildView(lt *track.LoadedTrack, state *RaceState) *RaceView {
	if state == nil {
		return nil
	}
	standings := RankStandings(lt, state)
	posByPilot := make(map[string]int, len(standings))
	for _, st := range standings {
		posByPilot[st.PilotID] = st.Position
	}

	leaderLap := 0
	if len(standings) > 0 {
		leaderLap = standings[0].Lap
	}

	cars := make([]CarView, len(state.Cars))
	for i, c := range state.Cars {
		vl, lim, mismatch := ComputeVL(c.Wear, c.TireType, state.Weather.CurrentWeather)
		prog := 0.0
		if lt != nil {
			if p, ok := lt.ProgressOf(track.HexCoord{Q: c.Q, R: c.R}); ok {
				prog = p
			}
		}
		var rollCopy []int
		if len(c.LastLaunchRoll) > 0 {
			rollCopy = append([]int(nil), c.LastLaunchRoll...)
		}
		var gravelExitHex *track.HexCoord
		if c.GravelExitHex != nil {
			h := *c.GravelExitHex
			gravelExitHex = &h
		}
		var gravelHex *track.HexCoord
		if c.GravelHex != nil {
			h := *c.GravelHex
			gravelHex = &h
		}
		var gravelDir *int
		if c.GravelDir != nil {
			d := *c.GravelDir
			gravelDir = &d
		}
		cars[i] = CarView{
			PilotID:        c.PilotID,
			Name:           c.Name,
			Color:          c.Color,
			GridPosition:   c.GridPosition,
			Position:       posByPilot[c.PilotID],
			Q:              c.Q,
			R:              c.R,
			Direction:      c.Direction,
			Gear:           c.Gear,
			VL:             vl,
			LimiterGear:    lim,
			TireMismatch:   mismatch,
			Status:         c.Status,
			TireType:       c.TireType,
			Wear:           c.Wear,
			ReserveCar:     c.ReserveCar,
			Lap:            c.Lap,
			Started:        c.Started,
			Progress:       prog,
			LastLaunchRoll: rollCopy,
			GravelExitHex:  gravelExitHex,
			GravelHex:      gravelHex,
			GravelDir:      gravelDir,
			FinishOrder:    c.FinishOrder,
			AbandonOrder:   c.AbandonOrder,
		}
	}

	return &RaceView{
		Phase:             state.Phase,
		Subphase:          state.Subphase,
		Round:             state.Round,
		TurnOrder:         append([]string(nil), state.TurnOrder...),
		ActiveIndex:       state.ActiveIndex,
		ActivePilotID:     state.ActivePilotID(),
		LeaderLap:         leaderLap,
		RestartCount:      state.RestartCount,
		RestartWindowOpen: state.RestartWindowOpen,
		Weather: WeatherView{
			SunCount:           state.Weather.SunCount,
			RainCount:          state.Weather.RainCount,
			SunPct:             state.Weather.SunCount * 10,
			RainPct:            state.Weather.RainCount * 10,
			CurrentWeather:     state.Weather.CurrentWeather,
			ActiveWeatherPoint: state.Weather.ActiveWeatherPoint,
			TriggerLap:         state.Weather.TriggerLap,
		},
		Cars:         cars,
		Standings:    standings,
		FinishReason: state.FinishReason,
	}
}
