package engine_test

import (
	"testing"

	"github.com/ebdonato/cockpit-board/internal/assets"
	"github.com/ebdonato/cockpit-board/internal/engine"
	"github.com/ebdonato/cockpit-board/internal/track"
)

// scriptedRNG returns predetermined values for deterministic rule testing.
type scriptedRNG struct {
	vals []int
	idx  int
}

func newScriptedRNG(vals ...int) *scriptedRNG {
	return &scriptedRNG{vals: vals}
}

func (r *scriptedRNG) Intn(n int) int {
	if n <= 0 {
		return 0
	}
	if r.idx >= len(r.vals) {
		return 0
	}
	v := r.vals[r.idx]
	r.idx++
	if v < 0 {
		v = -v
	}
	return v % n
}

func mustLoadInterlagos(t *testing.T) *track.LoadedTrack {
	t.Helper()
	lt, err := track.Parse(assets.DefaultTrackJSON())
	if err != nil {
		t.Fatalf("parse interlagos: %v", err)
	}
	return lt
}

func defaultPilots(n int) []engine.PilotInput {
	all := []engine.PilotInput{
		{ID: "pilot-1", Name: "Ayrton", Color: "yellow"},
		{ID: "pilot-2", Name: "Alain", Color: "red"},
		{ID: "pilot-3", Name: "Nelson", Color: "blue"},
		{ID: "pilot-4", Name: "Nigel", Color: "green"},
		{ID: "pilot-5", Name: "Rubens", Color: "orange"},
		{ID: "pilot-6", Name: "Emerson", Color: "white"},
	}
	return all[:n]
}

func TestStartSequenceGridWeatherDeckTiresFirstRoutineAnd2d6Launch(t *testing.T) {
	lt := mustLoadInterlagos(t)
	settings := engine.Settings{
		TotalLaps:       7,
		WeatherDeck:     engine.WeatherDeckConfig{Sun: 6, Rain: 6},
		MaxTurnAngleDeg: 60,
		TurnOrder:       engine.TurnOrderFixed,
		FinishRule:      engine.FinishRuleAllFinish,
	}

	// Deterministic seeded RNG for NewRace (grid shuffle + 12->10 weather deck discard).
	rng := engine.NewSeededRNG(42)

	state, events, err := engine.NewRace(lt, defaultPilots(3), settings, rng)
	if err != nil {
		t.Fatalf("NewRace failed: %v", err)
	}

	// Compact grid 1..3
	if state.Phase != engine.PhaseStarting || state.Subphase != engine.SubphaseTireSelection {
		t.Fatalf("expected starting/tire_selection, got %s/%s", state.Phase, state.Subphase)
	}
	if len(state.Cars) != 3 {
		t.Fatalf("expected 3 cars, got %d", len(state.Cars))
	}
	for i, car := range state.Cars {
		wantPos := i + 1
		if car.GridPosition != wantPos {
			t.Fatalf("car %d expected compact grid pos %d, got %d", i, wantPos, car.GridPosition)
		}
		slot := lt.Derived.GridByPosition[wantPos]
		if car.Q != slot.Q || car.R != slot.R || car.Direction != slot.Direction {
			t.Fatalf("car %s not placed on grid slot %d: got (%d,%d,dir=%d) want (%d,%d,dir=%d)",
				car.PilotID, wantPos, car.Q, car.R, car.Direction, slot.Q, slot.R, slot.Direction)
		}
		if car.Gear != 0 || !car.ReserveCar || car.Lap != 0 || car.Started {
			t.Fatalf("unexpected initial car state: %+v", car)
		}
	}

	// A-01: 12 cards -> 2 hidden discarded -> 10 public in-play cards
	if len(state.Weather.InPlayDeck) != 10 {
		t.Fatalf("expected 10 in-play weather cards (A-01), got %d", len(state.Weather.InPlayDeck))
	}
	if state.Weather.SunCount+state.Weather.RainCount != 10 {
		t.Fatalf("sunCount+rainCount must equal 10, got %d+%d", state.Weather.SunCount, state.Weather.RainCount)
	}
	if state.Weather.CurrentWeather != "" || state.Weather.ActiveWeatherPoint != 0 {
		t.Fatalf("1st weather routine must not run before tire selection")
	}
	if len(events) == 0 || events[0].Type != "race_started" {
		t.Fatalf("expected race_started event, got %+v", events)
	}

	// Only active pilot (Grid 1) has availableActions for choose_tire
	p1 := state.TurnOrder[0]
	p2 := state.TurnOrder[1]
	p3 := state.TurnOrder[2]

	actsP1 := engine.AvailableActions(lt, state, p1)
	if len(actsP1) != 2 || actsP1[0].Type != engine.ActionChooseTire || actsP1[1].Type != engine.ActionChooseTire {
		t.Fatalf("expected 2 choose_tire actions for active pilot %s, got %+v", p1, actsP1)
	}
	if actsP2 := engine.AvailableActions(lt, state, p2); len(actsP2) != 0 {
		t.Fatalf("non-active pilot %s must have 0 available actions, got %d", p2, len(actsP2))
	}

	// Out-of-turn action must be rejected
	if _, _, err := engine.ApplyAction(lt, state, p2, engine.ActionInput{Type: engine.ActionChooseTire, TireType: engine.TireSlick}, rng); err == nil {
		t.Fatal("expected error for out-of-turn choose_tire")
	}

	// Grid 1 picks slick, Grid 2 picks rain, Grid 3 picks slick.
	// On Grid 3's pick, 1st Weather Routine must execute automatically!
	state, _, err = engine.ApplyAction(lt, state, p1, engine.ActionInput{Type: engine.ActionChooseTire, TireType: engine.TireSlick}, rng)
	if err != nil {
		t.Fatalf("p1 choose_tire: %v", err)
	}
	state, _, err = engine.ApplyAction(lt, state, p2, engine.ActionInput{Type: engine.ActionChooseTire, TireType: engine.TireRain}, rng)
	if err != nil {
		t.Fatalf("p2 choose_tire: %v", err)
	}

	// Control 1st weather routine RNG: deck shuffle + 1d6 weather point.
	// After p3 chooses tire, force currentWeather by checking inPlayDeck and picking weather point #4 (Intn(6) -> 3 => point 4).
	routineRNG := engine.NewSeededRNG(99)
	var routineEvents []engine.Event
	state, routineEvents, err = engine.ApplyAction(lt, state, p3, engine.ActionInput{Type: engine.ActionChooseTire, TireType: engine.TireSlick}, routineRNG)
	if err != nil {
		t.Fatalf("p3 choose_tire: %v", err)
	}

	if state.Phase != engine.PhaseStarting || state.Subphase != engine.SubphaseStartRolls {
		t.Fatalf("expected starting/start_rolls after all tire choices, got %s/%s", state.Phase, state.Subphase)
	}
	if state.Weather.CurrentWeather != engine.WeatherSun && state.Weather.CurrentWeather != engine.WeatherRain {
		t.Fatalf("expected valid weather after 1st routine, got %q", state.Weather.CurrentWeather)
	}
	if state.Weather.ActiveWeatherPoint < 1 || state.Weather.ActiveWeatherPoint > 6 {
		t.Fatalf("expected activeWeatherPoint in 1..6, got %d", state.Weather.ActiveWeatherPoint)
	}
	if state.Weather.TriggerLap != 1 {
		t.Fatalf("expected triggerLap=1 after 1st routine, got %d", state.Weather.TriggerLap)
	}
	foundWeatherEvt := false
	for _, ev := range routineEvents {
		if ev.Type == "weather_routine" {
			foundWeatherEvt = true
		}
	}
	if !foundWeatherEvt {
		t.Fatalf("expected weather_routine event after final tire choice, got %+v", routineEvents)
	}

	// Verify VL-1 applies to inadequate tires via BuildView
	view := engine.BuildView(lt, state)
	for _, cv := range view.Cars {
		mismatch := (state.Weather.CurrentWeather == engine.WeatherRain && cv.TireType == engine.TireSlick) ||
			(state.Weather.CurrentWeather == engine.WeatherSun && cv.TireType == engine.TireRain)
		wantVL := 6
		if mismatch {
			wantVL = 5
		}
		if cv.VL != wantVL || cv.TireMismatch != mismatch {
			t.Fatalf("car %s (tire=%s weather=%s): got VL=%d mismatch=%v, want VL=%d mismatch=%v",
				cv.PilotID, cv.TireType, state.Weather.CurrentWeather, cv.VL, cv.TireMismatch, wantVL, mismatch)
		}
		if mismatch && (cv.LimiterGear == nil || *cv.LimiterGear != 6) {
			t.Fatalf("expected LimiterGear=6 when VL=5, got %v", cv.LimiterGear)
		}
		if !mismatch && cv.LimiterGear != nil {
			t.Fatalf("expected LimiterGear=nil when VL=6, got %v", *cv.LimiterGear)
		}
	}

	// Start rolls (2d6):
	// Grid 1 rolls 3+4=7 (>5) -> 1st gear, advances 1 Casa across finish line on Interlagos (started=true, lap=0, tiresWear=0)
	// Grid 2 rolls 2+3=5 (<=5) -> stays on grid in PM (gear=0)
	// Grid 3 rolls 6+6=12 (>5) -> 1st gear, advances 1 Casa
	p1Start := track.HexCoord{Q: state.Cars[0].Q, R: state.Cars[0].R}
	p1Dir := state.Cars[0].Direction
	p2Start := track.HexCoord{Q: state.Cars[1].Q, R: state.Cars[1].R}
	p3Start := track.HexCoord{Q: state.Cars[2].Q, R: state.Cars[2].R}
	p3Dir := state.Cars[2].Direction

	// Scripted Intn(6) returns 0..5, so die value = val + 1
	launchRNG := newScriptedRNG(
		2, 3, // 3 + 4 = 7 (>5)
		1, 2, // 2 + 3 = 5 (<=5)
		5, 5, // 6 + 6 = 12 (>5)
	)

	state, ev1, err := engine.ApplyAction(lt, state, p1, engine.ActionInput{Type: engine.ActionRollLaunch}, launchRNG)
	if err != nil {
		t.Fatalf("p1 roll_launch: %v", err)
	}
	wantP1Dest := track.Step(p1Start, p1Dir)
	if state.Cars[0].Gear != 1 || state.Cars[0].Q != wantP1Dest.Q || state.Cars[0].R != wantP1Dest.R {
		t.Fatalf("p1 should launch in 1st gear to %+v, got gear=%d pos=(%d,%d)", wantP1Dest, state.Cars[0].Gear, state.Cars[0].Q, state.Cars[0].R)
	}
	if !state.Cars[0].Started || state.Cars[0].Lap != 0 || state.Cars[0].Wear.Tires != 0 {
		t.Fatalf("p1 crossed finish leaving grid: want started=true lap=0 tires=0, got %+v", state.Cars[0])
	}
	if len(ev1) == 0 || ev1[0].Type != "launch_rolled" || !ev1[0].Launched || ev1[0].Sum != 7 {
		t.Fatalf("unexpected p1 launch event: %+v", ev1)
	}

	state, ev2, err := engine.ApplyAction(lt, state, p2, engine.ActionInput{Type: engine.ActionRollLaunch}, launchRNG)
	if err != nil {
		t.Fatalf("p2 roll_launch: %v", err)
	}
	if state.Cars[1].Gear != 0 || state.Cars[1].Q != p2Start.Q || state.Cars[1].R != p2Start.R {
		t.Fatalf("p2 stalled on 2+3=5: should stay at %+v in PM, got gear=%d pos=(%d,%d)", p2Start, state.Cars[1].Gear, state.Cars[1].Q, state.Cars[1].R)
	}
	if len(ev2) == 0 || ev2[0].Type != "launch_rolled" || ev2[0].Launched || ev2[0].Sum != 5 {
		t.Fatalf("unexpected p2 launch event: %+v", ev2)
	}

	state, _, err = engine.ApplyAction(lt, state, p3, engine.ActionInput{Type: engine.ActionRollLaunch}, launchRNG)
	if err != nil {
		t.Fatalf("p3 roll_launch: %v", err)
	}
	wantP3Dest := track.Step(p3Start, p3Dir)
	if state.Cars[2].Gear != 1 || state.Cars[2].Q != wantP3Dest.Q || state.Cars[2].R != wantP3Dest.R {
		t.Fatalf("p3 should launch to %+v in 1st gear, got gear=%d pos=(%d,%d)", wantP3Dest, state.Cars[2].Gear, state.Cars[2].Q, state.Cars[2].R)
	}

	// Race should now transition to racing, Round 1, Grid 1 active!
	if state.Phase != engine.PhaseRacing || state.Subphase != "" || state.Round != 1 || state.ActiveIndex != 0 {
		t.Fatalf("expected racing round 1 activeIndex 0, got phase=%s subphase=%s round=%d active=%d",
			state.Phase, state.Subphase, state.Round, state.ActiveIndex)
	}
}

func intPtr(v int) *int { return &v }

func TestMovementAnglesA02AndVLDropDirectReductionA07(t *testing.T) {
	lt := mustLoadInterlagos(t)

	// Helper to create a racing state with custom settings
	startRacing := func(maxAngle int) *engine.RaceState {
		settings := engine.Settings{
			TotalLaps:       3,
			WeatherDeck:     engine.WeatherDeckConfig{Sun: 12, Rain: 0},
			MaxTurnAngleDeg: maxAngle,
			TurnOrder:       engine.TurnOrderFixed,
			FinishRule:      engine.FinishRuleAllFinish,
		}
		rng := engine.NewSeededRNG(7)
		st, _, err := engine.NewRace(lt, defaultPilots(2), settings, rng)
		if err != nil {
			t.Fatalf("NewRace: %v", err)
		}
		for _, pid := range st.TurnOrder {
			st, _, err = engine.ApplyAction(lt, st, pid, engine.ActionInput{Type: engine.ActionChooseTire, TireType: engine.TireSlick}, rng)
			if err != nil {
				t.Fatalf("choose_tire: %v", err)
			}
		}
		launchRNG := newScriptedRNG(4, 4, 4, 4) // both roll 5+5=10 (>5)
		for _, pid := range st.TurnOrder {
			st, _, err = engine.ApplyAction(lt, st, pid, engine.ActionInput{Type: engine.ActionRollLaunch}, launchRNG)
			if err != nil {
				t.Fatalf("roll_launch: %v", err)
			}
		}
		return st
	}

	// A-02: MaxTurnAngleDeg = 60 => only relative angles -60, 0, +60; never 180!
	st60 := startRacing(60)
	p1 := st60.ActivePilotID()
	acts60 := engine.AvailableActions(lt, st60, p1)
	// Car 1 is in 1st gear with VL=6 => legal gears [1, 2], 3 directions each x (no brake + brake) => 12 actions.
	if len(acts60) != 12 {
		t.Fatalf("expected 12 actions (gears 1..2 x 3 dirs x brake off/on) for 60deg, got %d", len(acts60))
	}
	car1 := st60.CarByPilotID(p1)
	reverseDir := (car1.Direction + 3) % 6
	for _, a := range acts60 {
		if a.Direction == nil || a.RelativeAngleDeg == nil {
			t.Fatalf("move action missing direction/relativeAngleDeg: %+v", a)
		}
		if *a.Direction == reverseDir {
			t.Fatalf("180deg reverse direction must NEVER appear in availableActions")
		}
		if *a.RelativeAngleDeg != -60 && *a.RelativeAngleDeg != 0 && *a.RelativeAngleDeg != 60 {
			t.Fatalf("unexpected relative angle %d for 60deg rule", *a.RelativeAngleDeg)
		}
	}
	// Attempting 180deg reverse via ApplyAction must be rejected!
	if _, _, err := engine.ApplyAction(lt, st60, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(1),
		Direction: intPtr(reverseDir),
	}, nil); err == nil {
		t.Fatal("expected ApplyAction to reject 180deg reverse move")
	}

	// A-02: MaxTurnAngleDeg = 120 => 5 directions {-120, -60, 0, +60, +120}; still never 180!
	st120 := startRacing(120)
	p120 := st120.ActivePilotID()
	acts120 := engine.AvailableActions(lt, st120, p120)
	if len(acts120) != 20 { // gears [1,2] x 5 dirs x brake off/on
		t.Fatalf("expected 20 actions (gears 1..2 x 5 dirs x brake off/on) for 120deg, got %d", len(acts120))
	}
	rev120 := (st120.CarByPilotID(p120).Direction + 3) % 6
	for _, a := range acts120 {
		if *a.Direction == rev120 {
			t.Fatalf("180deg reverse must NEVER appear even with 120deg setting")
		}
	}

	// A-07: VL drops below current gear (e.g., car in 6th gear, Susp=6 (-1) + Rain/Slick (-1) => VL=4).
	// Legal gears must allow direct reduction to VL (4th gear) instead of locking out the pilot!
	stA07 := st60.Clone()
	c := stA07.CarByPilotID(p1)
	c.Gear = 6
	c.Wear.Suspension = 6 // -1 VL
	c.TireType = engine.TireSlick
	stA07.Weather.CurrentWeather = engine.WeatherRain // -1 VL => total VL=4

	vl, lim, mismatch := engine.ComputeVL(c.Wear, c.TireType, stA07.Weather.CurrentWeather)
	if vl != 4 || lim == nil || *lim != 5 || !mismatch {
		t.Fatalf("expected VL=4 limiter=5 mismatch=true, got vl=%d lim=%v mismatch=%v", vl, lim, mismatch)
	}
	actsA07 := engine.AvailableActions(lt, stA07, p1)
	if len(actsA07) != 6 { // only gear 4 x 3 dirs x brake off/on
		t.Fatalf("A-07: expected 6 actions (direct reduction to gear 4 x 3 dirs x brake off/on), got %d", len(actsA07))
	}
	for _, a := range actsA07 {
		if *a.Gear != 4 {
			t.Fatalf("A-07: expected gear 4, got %d", *a.Gear)
		}
	}
	// Attempting to stay in 5th gear (above VL=4) must fail!
	if _, _, err := engine.ApplyAction(lt, stA07, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(5),
		Direction: intPtr(c.Direction),
	}, nil); err == nil {
		t.Fatal("expected ApplyAction to reject gear 5 when VL=4")
	}
	// Direct reduction to 4th gear must succeed!
	nextA07, evs, err := engine.ApplyAction(lt, stA07, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(4),
		Direction: intPtr(c.Direction),
	}, nil)
	if err != nil {
		t.Fatalf("A-07 direct reduction to VL=4 should succeed: %v", err)
	}
	if nextA07.CarByPilotID(p1).Gear != 4 && len(evs) == 0 {
		t.Fatalf("unexpected A-07 move result: car=%+v events=%+v", nextA07.CarByPilotID(p1), evs)
	}
}

func TestLapCountingAntiReverse3SectorsAndA08FinalLapNoTireWear(t *testing.T) {
	lt := mustLoadInterlagos(t)
	settings := engine.Settings{
		TotalLaps:       2,
		WeatherDeck:     engine.WeatherDeckConfig{Sun: 12, Rain: 0},
		MaxTurnAngleDeg: 60,
		TurnOrder:       engine.TurnOrderFixed,
		FinishRule:      engine.FinishRuleAllFinish,
	}
	rng := engine.NewSeededRNG(1)
	st, _, err := engine.NewRace(lt, defaultPilots(1), settings, rng)
	if err != nil {
		t.Fatalf("NewRace: %v", err)
	}
	p1 := st.TurnOrder[0]
	st, _, _ = engine.ApplyAction(lt, st, p1, engine.ActionInput{Type: engine.ActionChooseTire, TireType: engine.TireSlick}, rng)
	st, _, _ = engine.ApplyAction(lt, st, p1, engine.ActionInput{Type: engine.ActionRollLaunch}, newScriptedRNG(4, 4))

	// Place car just before finish edge (6,-11) -> (5,-11) dir 3, with Started=true but MaxSectorReached=0 (anti-reverse test!)
	stAntiRev := st.Clone()
	c := stAntiRev.CarByPilotID(p1)
	c.Q, c.R, c.Direction = 6, -11, 3
	c.Gear = 1
	c.Started = true
	c.Lap = 0
	c.MaxSectorReached = 0 // Has NOT visited S1 and S2!

	stAntiRev, evsAnti, err := engine.ApplyAction(lt, stAntiRev, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(1),
		Direction: intPtr(3),
	}, rng)
	if err != nil {
		t.Fatalf("anti-reverse move failed: %v", err)
	}
	if stAntiRev.CarByPilotID(p1).Lap != 0 || stAntiRev.CarByPilotID(p1).Wear.Tires != 0 {
		t.Fatalf("anti-reverse must prevent lap count and tire wear without S0->S1->S2: car=%+v", stAntiRev.CarByPilotID(p1))
	}
	for _, ev := range evsAnti {
		if ev.Type == "lap_completed" {
			t.Fatalf("unexpected lap_completed event without visiting all 3 sectors")
		}
	}

	// Now test valid intermediate lap (Lap 0 -> Lap 1 of 2): MUST apply +1 tire wear (A-08).
	stInter := st.Clone()
	ci := stInter.CarByPilotID(p1)
	ci.Q, ci.R, ci.Direction = 6, -11, 3
	ci.Gear = 1
	ci.Started = true
	ci.Lap = 0
	ci.MaxSectorReached = int(track.Sector2) // Visited S0 -> S1 -> S2!
	ci.Wear.Tires = 5

	// Check precomputed availableAction flags before applying!
	actsInter := engine.AvailableActions(lt, stInter, p1)
	var lapAct *engine.AvailableAction
	for i := range actsInter {
		if *actsInter[i].Gear == 1 && !actsInter[i].UseBrake && *actsInter[i].Direction == 3 {
			lapAct = &actsInter[i]
		}
	}
	if lapAct == nil || !lapAct.CompletesLap || lapAct.FinishesRace || lapAct.WearDelta == nil || lapAct.WearDelta.Tires != 1 {
		t.Fatalf("expected intermediate lap preview with completesLap=true tires=+1, got %+v", lapAct)
	}

	stInter, evsInter, err := engine.ApplyAction(lt, stInter, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(1),
		Direction: intPtr(3),
	}, rng)
	if err != nil {
		t.Fatalf("intermediate lap move failed: %v", err)
	}
	if stInter.CarByPilotID(p1).Lap != 1 || stInter.CarByPilotID(p1).Wear.Tires != 6 {
		t.Fatalf("expected lap=1 tires=6 after intermediate lap, got lap=%d tires=%d",
			stInter.CarByPilotID(p1).Lap, stInter.CarByPilotID(p1).Wear.Tires)
	}
	if stInter.Phase != engine.PhaseRacing {
		t.Fatalf("race should still be racing after lap 1 of 2, got %s", stInter.Phase)
	}
	foundLapEvt := false
	for _, ev := range evsInter {
		if ev.Type == "lap_completed" && ev.Lap == 1 && ev.TiresWearDelta == 1 && !ev.FinishedRace {
			foundLapEvt = true
		}
	}
	if !foundLapEvt {
		t.Fatalf("expected lap_completed event for lap 1, got %+v", evsInter)
	}

	// Golden scenario #22 (A-08): Final checkered flag lap (Lap 1 -> Lap 2 of 2) with Tires == 6!
	// MUST NOT apply +1 tire wear, MUST finish safely without Abandono!
	stFinal := stInter.Clone()
	cf := stFinal.CarByPilotID(p1)
	cf.Q, cf.R, cf.Direction = 6, -11, 3
	cf.Gear = 1
	cf.MaxSectorReached = int(track.Sector2)
	cf.Wear.Tires = 6 // One step away from 7 (Abandono)!

	stFinal, evsFinal, err := engine.ApplyAction(lt, stFinal, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(1),
		Direction: intPtr(3),
	}, rng)
	if err != nil {
		t.Fatalf("final lap move failed: %v", err)
	}
	cfAfter := stFinal.CarByPilotID(p1)
	if cfAfter.Status != engine.CarStatusFinished || cfAfter.Wear.Tires != 6 || cfAfter.Lap != 2 {
		t.Fatalf("A-08 final lap violated: expected finished with tires=6 lap=2, got %+v", cfAfter)
	}
	if stFinal.Phase != engine.PhaseFinished {
		t.Fatalf("expected PhaseFinished after solo pilot finishes, got %s", stFinal.Phase)
	}
	foundFinishEvt := false
	for _, ev := range evsFinal {
		if ev.Type == "race_finished" {
			foundFinishEvt = true
		}
	}
	if !foundFinishEvt {
		t.Fatalf("expected race_finished event, got %+v", evsFinal)
	}
}

func TestTurnOrderDynamicA04StandingsA15AndFinishRules(t *testing.T) {
	lt := mustLoadInterlagos(t)
	settings := engine.Settings{
		TotalLaps:       1,
		WeatherDeck:     engine.WeatherDeckConfig{Sun: 12, Rain: 0},
		MaxTurnAngleDeg: 60,
		TurnOrder:       engine.TurnOrderDynamic,
		FinishRule:      engine.FinishRuleFirstCrosses,
	}
	rng := engine.NewSeededRNG(123)
	st, _, err := engine.NewRace(lt, defaultPilots(3), settings, rng)
	if err != nil {
		t.Fatalf("NewRace: %v", err)
	}
	gridOrder := append([]string(nil), st.TurnOrder...)
	for _, pid := range gridOrder {
		st, _, _ = engine.ApplyAction(lt, st, pid, engine.ActionInput{Type: engine.ActionChooseTire, TireType: engine.TireSlick}, rng)
	}
	// Grid 1 stalls (1+1=2), Grid 2 launches (5+5=10), Grid 3 launches (5+5=10).
	st, _, _ = engine.ApplyAction(lt, st, gridOrder[0], engine.ActionInput{Type: engine.ActionRollLaunch}, newScriptedRNG(0, 0))
	st, _, _ = engine.ApplyAction(lt, st, gridOrder[1], engine.ActionInput{Type: engine.ActionRollLaunch}, newScriptedRNG(4, 4))
	st, _, _ = engine.ApplyAction(lt, st, gridOrder[2], engine.ActionInput{Type: engine.ActionRollLaunch}, newScriptedRNG(4, 4))

	// A-04: Round 1 MUST ALWAYS be grid order even in dynamic mode!
	if st.Round != 1 || st.TurnOrder[0] != gridOrder[0] || st.TurnOrder[1] != gridOrder[1] || st.TurnOrder[2] != gridOrder[2] {
		t.Fatalf("A-04: Round 1 must be grid order %v, got %v", gridOrder, st.TurnOrder)
	}

	// Play Round 1:
	// Grid 1 (in PM) shifts to 1st (+1 step)
	// Grid 2 (in 1st) shifts to 2nd (+2 steps) — overtakes Grid 1!
	// Grid 3 (in 1st) stays in 1st (+1 step)
	st, _, err = engine.ApplyAction(lt, st, gridOrder[0], engine.ActionInput{Type: engine.ActionMove, Gear: intPtr(1), Direction: intPtr(3)}, rng)
	if err != nil {
		t.Fatalf("r1 p1: %v", err)
	}
	// Mid-round: turn order MUST NOT change yet; next active is still gridOrder[1]
	if st.ActivePilotID() != gridOrder[1] {
		t.Fatalf("mid-round active pilot must stay gridOrder[1], got %s", st.ActivePilotID())
	}
	st, _, err = engine.ApplyAction(lt, st, gridOrder[1], engine.ActionInput{Type: engine.ActionMove, Gear: intPtr(2), Direction: intPtr(3)}, rng)
	if err != nil {
		t.Fatalf("r1 p2: %v", err)
	}
	// Even though gridOrder[1] just overtook gridOrder[0], Round 1 still finishes with gridOrder[2]!
	if st.ActivePilotID() != gridOrder[2] {
		t.Fatalf("mid-round active pilot must stay gridOrder[2], got %s", st.ActivePilotID())
	}
	st, _, err = engine.ApplyAction(lt, st, gridOrder[2], engine.ActionInput{Type: engine.ActionMove, Gear: intPtr(1), Direction: intPtr(3)}, rng)
	if err != nil {
		t.Fatalf("r1 p3: %v", err)
	}

	// Round 2 begins: A-04 recalculates turn order by A-15!
	// Grid 2 moved furthest (started=true, higher progress) -> must lead Round 2!
	if st.Round != 2 {
		t.Fatalf("expected Round 2 after all 3 cars moved, got %d", st.Round)
	}
	if st.TurnOrder[0] != gridOrder[1] {
		t.Fatalf("A-04 dynamic Round 2 should start with leader %s, got turnOrder=%v", gridOrder[1], st.TurnOrder)
	}

	// Test A-15 abandonment reverse elimination order:
	stStand := st.Clone()
	stStand.Cars[0].Status = engine.CarStatusAbandoned
	stStand.Cars[0].AbandonOrder = 1 // 1st abandoned -> MUST be LAST (P3)
	stStand.Cars[2].Status = engine.CarStatusAbandoned
	stStand.Cars[2].AbandonOrder = 2 // 2nd abandoned -> MUST be P2
	standings := engine.RankStandings(lt, stStand)
	if standings[0].PilotID != stStand.Cars[1].PilotID ||
		standings[1].PilotID != stStand.Cars[2].PilotID ||
		standings[2].PilotID != stStand.Cars[0].PilotID {
		t.Fatalf("A-15 reverse abandonment order failed: got %+v", standings)
	}

	// Test FinishRuleFirstCrosses: as soon as 1st car finishes, race ends immediately!
	stFinish := st.Clone()
	leaderID := stFinish.ActivePilotID()
	lc := stFinish.CarByPilotID(leaderID)
	// Place leader at (5,-9) facing dir 3 -> (4,-9) which is a clear finishEdge on Interlagos.
	lc.Q, lc.R, lc.Direction = 5, -9, 3
	lc.Gear = 1
	lc.Started = true
	lc.Lap = 0
	lc.MaxSectorReached = int(track.Sector2)

	stFinish, evsFin, err := engine.ApplyAction(lt, stFinish, leaderID, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(1),
		Direction: intPtr(3),
	}, rng)
	if err != nil {
		t.Fatalf("first_crosses finish move: %v", err)
	}
	if stFinish.Phase != engine.PhaseFinished || stFinish.FinishReason != string(engine.FinishRuleFirstCrosses) {
		t.Fatalf("expected immediate finish on first_crosses, got phase=%s reason=%s", stFinish.Phase, stFinish.FinishReason)
	}
	if evsFin[len(evsFin)-1].Type != "race_finished" {
		t.Fatalf("expected race_finished event last, got %+v", evsFin)
	}
}

func TestAvailableActionsPrecomputedOutcomes(t *testing.T) {
	lt := mustLoadInterlagos(t)
	settings := engine.Settings{
		TotalLaps:       3,
		WeatherDeck:     engine.WeatherDeckConfig{Sun: 12, Rain: 0},
		MaxTurnAngleDeg: 60,
		TurnOrder:       engine.TurnOrderFixed,
		FinishRule:      engine.FinishRuleAllFinish,
	}
	rng := engine.NewSeededRNG(5)
	st, _, err := engine.NewRace(lt, defaultPilots(2), settings, rng)
	if err != nil {
		t.Fatalf("NewRace: %v", err)
	}
	for _, pid := range st.TurnOrder {
		st, _, _ = engine.ApplyAction(lt, st, pid, engine.ActionInput{Type: engine.ActionChooseTire, TireType: engine.TireSlick}, rng)
	}
	for _, pid := range st.TurnOrder {
		st, _, _ = engine.ApplyAction(lt, st, pid, engine.ActionInput{Type: engine.ActionRollLaunch}, newScriptedRNG(4, 4))
	}

	p1 := st.ActivePilotID()
	p2 := st.TurnOrder[1]
	c1 := st.CarByPilotID(p1)
	c2 := st.CarByPilotID(p2)

	// Place p1 on (5,-11) dir 3, gear 2; place p2 directly ahead at (3,-11) => collision in 2 steps!
	// Direction 4 (0,-1) from (5,-11) goes off-track => gravel!
	c1.Q, c1.R, c1.Direction, c1.Gear = 5, -11, 3, 2
	c2.Q, c2.R = 3, -11

	acts := engine.AvailableActions(lt, st, p1)
	foundCollision := false
	foundGravel := false
	foundTrack := false
	for _, a := range acts {
		if *a.Gear == 2 && *a.Direction == 3 && a.Outcome == engine.OutcomeCollision && a.CollisionTargetPilotID == p2 && len(a.Path) == 1 {
			foundCollision = true
		}
		if *a.Gear == 1 && *a.Direction == 4 && a.Outcome == engine.OutcomeGravel && a.GravelExitTo != nil {
			foundGravel = true
		}
		if *a.Gear == 1 && *a.Direction == 3 && a.Outcome == engine.OutcomeTrack && len(a.Path) == 1 {
			foundTrack = true
		}
	}
	if !foundCollision || !foundGravel || !foundTrack {
		t.Fatalf("expected collision=%v gravel=%v track=%v in availableActions", foundCollision, foundGravel, foundTrack)
	}
}

