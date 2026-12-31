package engine_test

import (
	"testing"

	"github.com/ebdonato/cockpit-board/internal/engine"
	"github.com/ebdonato/cockpit-board/internal/room"
	"github.com/ebdonato/cockpit-board/internal/track"
)

func TestInRaceWeatherRoutineLeaderCrossingAndA05NextLapScheduling(t *testing.T) {
	lt := mustLoadInterlagos(t)
	settings := engine.Settings{
		TotalLaps:       3,
		WeatherDeck:     engine.WeatherDeckConfig{Sun: 6, Rain: 6},
		MaxTurnAngleDeg: 60,
		TurnOrder:       engine.TurnOrderFixed,
		FinishRule:      engine.FinishRuleAllFinish,
	}

	st := setupRacingState(t, lt, 2, settings)
	p1 := st.ActivePilotID()
	p2 := st.TurnOrder[1]
	c1 := st.CarByPilotID(p1)
	c2 := st.CarByPilotID(p2)

	// Force deterministic 10-card in-play deck: all Rain so any shuffle guarantees Rain!
	st.Weather.InPlayDeck = make([]engine.WeatherType, 10)
	for i := range st.Weather.InPlayDeck {
		st.Weather.InPlayDeck[i] = engine.WeatherRain
	}
	st.Weather.SunCount = 0
	st.Weather.RainCount = 10
	st.Weather.CurrentWeather = engine.WeatherSun
	st.Weather.ActiveWeatherPoint = 6 // WP #6 is at (3,-10), (2,-10), (3,-11) on Interlagos
	st.Weather.TriggerLap = 1
	st.RestartWindowOpen = false

	// Both cars on Slick tires -> currently Sun => VL=6.
	c1.TireType = engine.TireSlick
	c2.TireType = engine.TireSlick

	// Place leader c1 at (5,-11) facing dir 3 (started=true, lap=0 => currentLap=1), 2 steps from (3,-11) which is WP #6!
	// Place c2 behind at (6,-11) (not yet started / behind c1).
	c1.Q, c1.R, c1.Direction, c1.Gear = 5, -11, 3, 2
	c1.Started, c1.Lap, c1.MaxSectorReached = true, 0, int(track.Sector0)
	c2.Q, c2.R, c2.Direction, c2.Gear = 6, -11, 3, 1
	c2.Started, c2.Lap, c2.MaxSectorReached = false, 0, -1

	// Script RNG so after deck shuffle (9 calls to Intn for 10-card Fisher-Yates),
	// 1d6 returns 5 => 5+1 = point #6 (which leader is currently standing on -> A-05 must schedule TriggerLap = 2!).
	rng := newScriptedRNG(
		0, 0, 0, 0, 0, 0, 0, 0, 0, // 9 Fisher-Yates draws
		5, // 1d6 -> 6 (already reached by leader on lap 1!)
	)

	next, evs, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(2),
		Direction: intPtr(3),
	}, rng)
	if err != nil {
		t.Fatalf("leader move crossing WP #6 failed: %v", err)
	}

	if next.Weather.CurrentWeather != engine.WeatherRain {
		t.Fatalf("expected weather to change to rain after leader hit WP #6, got %q", next.Weather.CurrentWeather)
	}
	if next.Weather.ActiveWeatherPoint != 6 {
		t.Fatalf("expected new activeWeatherPoint=6, got %d", next.Weather.ActiveWeatherPoint)
	}
	// A-05: Point #6 is already reached/passed on lap 1 -> MUST schedule triggerLap = 2!
	if next.Weather.TriggerLap != 2 {
		t.Fatalf("A-05: expected triggerLap=2 when drawn WP #6 is already reached on lap 1, got %d", next.Weather.TriggerLap)
	}

	// Verify weather_routine event emitted with in-race metadata.
	var weatherEvt *engine.Event
	for i := range evs {
		if evs[i].Type == "weather_routine" {
			weatherEvt = &evs[i]
			break
		}
	}
	if weatherEvt == nil {
		t.Fatalf("expected weather_routine event on leader crossing WP #6, got %+v", evs)
	}
	if weatherEvt.Initial {
		t.Fatalf("in-race weather_routine must have Initial=false")
	}
	if weatherEvt.Weather != engine.WeatherRain || weatherEvt.ActiveWeatherPoint != 6 || weatherEvt.TriggerLap != 2 {
		t.Fatalf("unexpected weather_routine payload: %+v", weatherEvt)
	}
	if weatherEvt.TriggeredByPilotID != p1 || weatherEvt.TriggeredWeatherPoint != 6 {
		t.Fatalf("expected triggeredByPilotId=%s triggeredWeatherPoint=6, got %+v", p1, weatherEvt)
	}

	// Verify VL of ALL cars updated immediately (Slick in Rain => VL=5, limiter=6, mismatch=true).
	view := engine.BuildView(lt, next)
	for _, cv := range view.Cars {
		if cv.VL != 5 || !cv.TireMismatch || cv.LimiterGear == nil || *cv.LimiterGear != 6 {
			t.Fatalf("car %s VL did not update to 5 after rain routine: %+v", cv.PilotID, cv)
		}
	}

	// Non-leader (p2) now crosses WP #6 on lap 1 -> MUST NOT trigger another weather routine!
	// Also test moving leader further on lap 1 with TriggerLap == 2 -> MUST NOT re-trigger on lap 1!
	next2, evs2, err := engine.ApplyAction(lt, next, p2, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(2),
		Direction: intPtr(3),
	}, engine.NewSeededRNG(99))
	if err != nil {
		t.Fatalf("non-leader move failed: %v", err)
	}
	for _, ev := range evs2 {
		if ev.Type == "weather_routine" {
			t.Fatalf("non-leader crossing WP must NOT trigger weather_routine: %+v", ev)
		}
	}

	// Now test drawing a FUTURE point ahead of the leader on the SAME lap (e.g., leader on WP #6 draws WP #5 -> TriggerLap stays 1!).
	stFuture := st.Clone()
	rngFuture := newScriptedRNG(
		0, 0, 0, 0, 0, 0, 0, 0, 0, // 9 Fisher-Yates draws
		4, // 1d6 -> 5 (WP #5 is ahead of WP #6 on Interlagos!)
	)
	nextFuture, _, err := engine.ApplyAction(lt, stFuture, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(2),
		Direction: intPtr(3),
	}, rngFuture)
	if err != nil {
		t.Fatalf("leader move drawing future WP #5 failed: %v", err)
	}
	if nextFuture.Weather.ActiveWeatherPoint != 5 || nextFuture.Weather.TriggerLap != 1 {
		t.Fatalf("A-05: drawing future WP #5 on lap 1 should keep triggerLap=1, got wp=%d triggerLap=%d",
			nextFuture.Weather.ActiveWeatherPoint, nextFuture.Weather.TriggerLap)
	}

	// Verify A-05 TriggerLap == 2 fires when leader reaches WP #6 on lap 2!
	stLap2 := next2.Clone()
	stLap2.ActiveIndex = 0 // p1's turn
	lc := stLap2.CarByPilotID(p1)
	lc.Q, lc.R, lc.Direction, lc.Gear = 5, -11, 3, 2
	lc.Started, lc.Lap, lc.MaxSectorReached = true, 1, int(track.Sector0) // Lap 2 in progress (1 completed)!
	stLap2.CarByPilotID(p2).Q, stLap2.CarByPilotID(p2).R = 6, -9          // keep p2 behind out of the line
	stLap2.Weather.InPlayDeck = make([]engine.WeatherType, 10)
	for i := range stLap2.Weather.InPlayDeck {
		stLap2.Weather.InPlayDeck[i] = engine.WeatherSun
	}
	stLap2.Weather.SunCount, stLap2.Weather.RainCount = 10, 0

	rngLap2 := newScriptedRNG(
		0, 0, 0, 0, 0, 0, 0, 0, 0,
		0, // 1d6 -> 1 (WP #1 is near end of lap -> ahead on lap 2, so TriggerLap stays 2!)
	)
	afterLap2, evsLap2, err := engine.ApplyAction(lt, stLap2, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(2),
		Direction: intPtr(3),
	}, rngLap2)
	if err != nil {
		t.Fatalf("lap 2 WP #6 move failed: %v", err)
	}
	if afterLap2.Weather.CurrentWeather != engine.WeatherSun {
		t.Fatalf("expected weather to switch back to sun on lap 2 WP #6 trigger, got %q", afterLap2.Weather.CurrentWeather)
	}
	if afterLap2.Weather.ActiveWeatherPoint != 1 || afterLap2.Weather.TriggerLap != 2 {
		t.Fatalf("expected next WP #1 on lap 2 (triggerLap=2), got wp=%d triggerLap=%d",
			afterLap2.Weather.ActiveWeatherPoint, afterLap2.Weather.TriggerLap)
	}
	foundLap2Weather := false
	for _, ev := range evsLap2 {
		if ev.Type == "weather_routine" {
			foundLap2Weather = true
		}
	}
	if !foundLap2Weather {
		t.Fatalf("expected weather_routine event on lap 2 crossing, got %+v", evsLap2)
	}
}

func TestWeatherRoutineTriggersThroughBoxesInParallelToWeatherPoint(t *testing.T) {
	lt := mustLoadInterlagos(t)
	settings := engine.Settings{
		TotalLaps:       3,
		WeatherDeck:     engine.WeatherDeckConfig{Sun: 0, Rain: 12},
		MaxTurnAngleDeg: 60,
		TurnOrder:       engine.TurnOrderFixed,
		FinishRule:      engine.FinishRuleAllFinish,
	}

	st := setupRacingState(t, lt, 1, settings)
	p1 := st.ActivePilotID()
	c1 := st.CarByPilotID(p1)

	// Set current weather Sun, deck all Rain, active WP #6 (parallel to Boxes around q=3..2 on Interlagos!).
	st.Weather.CurrentWeather = engine.WeatherSun
	st.Weather.ActiveWeatherPoint = 6
	st.Weather.TriggerLap = 1
	st.RestartWindowOpen = false

	// Place solo leader inside Boxes at (2,-6) facing dir 3 (started=true, lap=0 => currentLap=1),
	// moving 2 steps to (0,-6) crosses WP #6 threshold while inside Boxes!
	c1.Q, c1.R, c1.Direction, c1.Gear = 2, -6, 3, 2
	c1.Status = engine.CarStatusPit
	c1.Started, c1.Lap, c1.MaxSectorReached = true, 0, int(track.Sector0)

	// Confirm threshold relationship on Interlagos.
	thresh6, ok := lt.WeatherThreshold(6)
	if !ok {
		t.Fatalf("expected WP #6 threshold on Interlagos")
	}
	progEnd, _ := lt.ProgressOf(track.HexCoord{Q: 0, R: -6})
	if progEnd < thresh6 {
		// Move from (1,-6) to (-1,-6) if needed, verify progress >= thresh6
		c1.Q = 1
		progEnd, _ = lt.ProgressOf(track.HexCoord{Q: -1, R: -6})
	}
	if progEnd < thresh6 {
		t.Fatalf("expected pit hex to exceed WP #6 threshold (%.4f), got %.4f", thresh6, progEnd)
	}

	rng := newScriptedRNG(
		0, 0, 0, 0, 0, 0, 0, 0, 0,
		3, // 1d6 -> 4 (future WP #4)
	)
	next, evs, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(2),
		Direction: intPtr(3),
	}, rng)
	if err != nil {
		t.Fatalf("pit move parallel to WP #6 failed: %v", err)
	}
	if next.Weather.CurrentWeather != engine.WeatherRain {
		t.Fatalf("expected weather_routine to trigger when leader crosses WP #6 threshold inside Boxes, got %q", next.Weather.CurrentWeather)
	}
	foundWeather := false
	for _, ev := range evs {
		if ev.Type == "weather_routine" {
			foundWeather = true
		}
	}
	if !foundWeather {
		t.Fatalf("expected weather_routine event while crossing WP #6 in Boxes, got %+v", evs)
	}
}

func TestRoomUndoRevertsInRaceWeatherRoutine(t *testing.T) {
	lt := mustLoadInterlagos(t)
	// Use 12-card deck with 6 sun / 6 rain; script deterministic sequence via Room.
	// Wait: Room wraps engine and snapshots RaceState before every non-launch action!
	rng := engine.NewSeededRNG(77)
	rm := room.NewWithRNG(lt, nil, rng)

	joined, err := rm.JoinPilot("Ayrton", "yellow")
	if err != nil {
		t.Fatalf("JoinPilot: %v", err)
	}
	if _, err := rm.StartRace(); err != nil {
		t.Fatalf("StartRace: %v", err)
	}
	snap := rm.Snapshot()
	res, err := rm.ExecutePilotAction(joined.Token, snap.Seq, engine.ActionInput{
		Type:     engine.ActionChooseTire,
		TireType: engine.TireSlick,
	})
	if err != nil {
		t.Fatalf("choose_tire: %v", err)
	}
	// Roll launch until launched (or just roll once and advance to racing)
	res, err = rm.ExecutePilotAction(joined.Token, res.Seq, engine.ActionInput{
		Type: engine.ActionRollLaunch,
	})
	if err != nil {
		t.Fatalf("roll_launch: %v", err)
	}

	// Drive straight down the pit straight until a move triggers a weather_routine (or test via Undo on any weather trigger).
	// Even better: if activeWeatherPoint != 6, drive until weather_routine occurs or check Undo after move!
	// On Interlagos, WP #6 is right after the grid (2-3 steps away!). Let's find a seed where 1st routine picks WP #6.
	var foundSeed int64 = -1
	for seed := int64(1); seed < 200; seed++ {
		tr := engine.NewSeededRNG(seed)
		rTest := room.NewWithRNG(lt, nil, tr)
		jTest, _ := rTest.JoinPilot("Ayrton", "yellow")
		_, _ = rTest.StartRace()
		s0 := rTest.Snapshot()
		r1, _ := rTest.ExecutePilotAction(jTest.Token, s0.Seq, engine.ActionInput{Type: engine.ActionChooseTire, TireType: engine.TireSlick})
		r2, _ := rTest.ExecutePilotAction(jTest.Token, r1.Seq, engine.ActionInput{Type: engine.ActionRollLaunch})
		rs := rTest.RaceState()
		if rs != nil && rs.Weather.ActiveWeatherPoint == 6 && rs.Cars[0].Gear == 1 {
			// Check if moving 2 steps in dir 3 triggers weather_routine and changes weather or activeWP!
			r3, err := rTest.ExecutePilotAction(jTest.Token, r2.Seq, engine.ActionInput{
				Type:      engine.ActionMove,
				Gear:      intPtr(2),
				Direction: intPtr(3),
			})
			if err == nil {
				for _, ev := range r3.Events {
					if ev.Type == "weather_routine" {
						foundSeed = seed
						break
					}
				}
			}
			if foundSeed >= 0 {
				// Now verify Undo restores EXACT pre-weather-routine state and truncates weather_routine event!
				beforeLogLen := len(rTest.RaceEventLog())
				undoRes, err := rTest.Undo()
				if err != nil {
					t.Fatalf("Undo after in-race weather_routine failed: %v", err)
				}
				afterUndo := rTest.RaceState()
				if afterUndo.Weather.ActiveWeatherPoint != rs.Weather.ActiveWeatherPoint ||
					afterUndo.Weather.CurrentWeather != rs.Weather.CurrentWeather ||
					afterUndo.Weather.TriggerLap != rs.Weather.TriggerLap {
					t.Fatalf("Undo did not restore weather state: got %+v want %+v", afterUndo.Weather, rs.Weather)
				}
				if len(rTest.RaceEventLog()) >= beforeLogLen {
					t.Fatalf("Undo did not truncate weather_routine from raceEventLog: before=%d after=%d", beforeLogLen, len(rTest.RaceEventLog()))
				}
				if len(undoRes.Events) == 0 || undoRes.Events[0].Type != "undo_applied" {
					t.Fatalf("expected undo_applied event, got %+v", undoRes.Events)
				}
				return
			}
		}
	}
	t.Fatalf("could not find deterministic seed triggering WP #6 on turn 1 (rm=%v)", rm != nil)
}

func TestBoxesEntryNoUpshiftPassThroughAndLapCountingA08(t *testing.T) {
	lt := mustLoadInterlagos(t)
	settings := engine.Settings{
		TotalLaps:       2,
		WeatherDeck:     engine.WeatherDeckConfig{Sun: 12, Rain: 0},
		MaxTurnAngleDeg: 60,
		TurnOrder:       engine.TurnOrderFixed,
		FinishRule:      engine.FinishRuleAllFinish,
	}

	// 1. Entering Boxes sets CarStatusPit, forbids upshifting, allows deliberate brakes,
	//    and exiting Boxes without reaching PM returns cleanly to CarStatusRacing (Golden #18).
	st := setupRacingState(t, lt, 1, settings)
	p1 := st.ActivePilotID()
	c1 := st.CarByPilotID(p1)
	st.RestartWindowOpen = false

	// Place car inside Boxes at (6,-6) facing dir 3 (along Boxes), gear 5 (Golden #18: enters in 5th).
	c1.Q, c1.R, c1.Direction, c1.Gear = 6, -6, 3, 5
	c1.Status = engine.CarStatusPit
	c1.Started, c1.Lap, c1.MaxSectorReached = true, 0, int(track.Sector2)

	// Verify upshift to 6th is FORBIDDEN while inside Boxes, while 4th/5th and deliberate brake are allowed!
	acts := engine.AvailableActions(lt, st, p1)
	foundGear4, foundGear5, foundBrake4 := false, false, false
	for _, a := range acts {
		if a.Gear != nil && *a.Gear == 6 {
			t.Fatalf("upshifting to 6th must be forbidden inside Boxes: %+v", a)
		}
		if a.Gear != nil && *a.Gear == 4 {
			foundGear4 = true
			if a.UseBrake {
				foundBrake4 = true
			}
		}
		if a.Gear != nil && *a.Gear == 5 {
			foundGear5 = true
		}
	}
	if !foundGear4 || !foundGear5 || !foundBrake4 {
		t.Fatalf("expected gears 4, 5 and deliberate braking inside Boxes, got g4=%v g5=%v brake4=%v", foundGear4, foundGear5, foundBrake4)
	}
	if _, _, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(6),
		Direction: intPtr(3),
	}, nil); err == nil {
		t.Fatal("expected ApplyAction to reject upshift to 6th inside Boxes")
	}

	// Move in 4th + brake (3 steps: (6,-6) -> (5,-6) -> (4,-6) -> (3,-6)): stays in Boxes with CarStatusPit!
	next, _, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(4),
		Direction: intPtr(3),
		UseBrake:  true,
	}, engine.NewSeededRNG(5))
	if err != nil {
		t.Fatalf("4th+brake inside Boxes failed: %v", err)
	}
	cAfter := next.CarByPilotID(p1)
	if cAfter.Status != engine.CarStatusPit || cAfter.Q != 3 || cAfter.R != -6 || cAfter.Gear != 4 {
		t.Fatalf("expected CarStatusPit at (3,-6) in 4th gear, got %+v", cAfter)
	}
	if cAfter.Wear.Tires != 1 || cAfter.Wear.Brakes != 1 {
		t.Fatalf("expected +1 Tires, +1 Brakes from deliberate braking in Boxes, got %+v", cAfter.Wear)
	}

	// Next turn: move 4 steps in 4th from (3,-6) -> (2,-6) -> (1,-6) -> (0,-6) -> (-1,-6):
	// crosses finishEdge (3,-6)->(2,-6) inside Boxes! Must count lap 1/2 AND apply +1 Tires BEFORE any Pit-Stop (A-08)!
	next2, evs2, err := engine.ApplyAction(lt, next, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(4),
		Direction: intPtr(3),
	}, engine.NewSeededRNG(6))
	if err != nil {
		t.Fatalf("crossing finish line inside Boxes failed: %v", err)
	}
	cAfter2 := next2.CarByPilotID(p1)
	if cAfter2.Lap != 1 || cAfter2.Wear.Tires != 2 || cAfter2.Status != engine.CarStatusPit || cAfter2.Q != -1 || cAfter2.R != -6 {
		t.Fatalf("A-08 crossing finish in Boxes: want lap=1 tires=2 status=pit at (-1,-6), got %+v", cAfter2)
	}
	foundLap := false
	for _, ev := range evs2 {
		if ev.Type == "lap_completed" && ev.Lap == 1 && ev.TiresWearDelta == 1 && !ev.FinishedRace {
			foundLap = true
		}
	}
	if !foundLap {
		t.Fatalf("expected lap_completed event when crossing finish line through Boxes, got %+v", evs2)
	}

	// Exit Boxes onto track from (-3,-4) -> dir 3 -> (-4,-4) -> (-5,-4) -> (-6,-4) in 3rd gear without ever stopping at PM!
	stExit := next2.Clone()
	ce := stExit.CarByPilotID(p1)
	ce.Q, ce.R, ce.Direction, ce.Gear = -3, -4, 3, 3
	ce.Status = engine.CarStatusPit
	next3, _, err := engine.ApplyAction(lt, stExit, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(3),
		Direction: intPtr(3),
	}, engine.NewSeededRNG(7))
	if err != nil {
		t.Fatalf("exiting Boxes without stopping failed: %v", err)
	}
	cAfter3 := next3.CarByPilotID(p1)
	if cAfter3.Status != engine.CarStatusRacing || cAfter3.Gear != 3 {
		t.Fatalf("Golden #18: exiting Boxes without PM must resume CarStatusRacing in 3rd gear, got %+v", cAfter3)
	}

	// 2. Stopping at PM inside Boxes enters CarStatusPitStopped and emits pit_action (entered_pit_stop).
	stStop := next2.Clone()
	cs := stStop.CarByPilotID(p1)
	cs.Gear = 1
	cs.Status = engine.CarStatusPit
	stopped, evsStop, err := engine.ApplyAction(lt, stStop, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(0),
		Direction: intPtr(cs.Direction),
	}, engine.NewSeededRNG(8))
	if err != nil {
		t.Fatalf("stopping at PM in Boxes failed: %v", err)
	}
	csAfter := stopped.CarByPilotID(p1)
	if csAfter.Status != engine.CarStatusPitStopped || csAfter.Gear != 0 {
		t.Fatalf("expected CarStatusPitStopped gear=0 after PM in Boxes, got %+v", csAfter)
	}
	foundPitEnter := false
	for _, ev := range evsStop {
		if ev.Type == "pit_action" && ev.PitAction == "entered_pit_stop" && ev.PilotID == p1 {
			foundPitEnter = true
		}
	}
	if !foundPitEnter {
		t.Fatalf("expected pit_action(entered_pit_stop) when reaching PM in Boxes, got %+v", evsStop)
	}

	// 3. Final checkered flag crossed through Boxes with Tires == 6 (A-08):
	//    MUST finish race WITHOUT applying +1 tire wear (no Abandono!).
	stFinalBox := next2.Clone()
	cf := stFinalBox.CarByPilotID(p1)
	cf.Q, cf.R, cf.Direction, cf.Gear = 3, -6, 3, 1
	cf.Status = engine.CarStatusPit
	cf.Lap = 1 // 1 of 2 completed -> next crossing is checkered flag!
	cf.MaxSectorReached = int(track.Sector2)
	cf.Wear.Tires = 6

	finalBox, _, err := engine.ApplyAction(lt, stFinalBox, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(1),
		Direction: intPtr(3),
	}, engine.NewSeededRNG(9))
	if err != nil {
		t.Fatalf("checkered flag in Boxes failed: %v", err)
	}
	cfAfter := finalBox.CarByPilotID(p1)
	if cfAfter.Status != engine.CarStatusFinished || cfAfter.Wear.Tires != 6 || cfAfter.Lap != 2 || finalBox.Phase != engine.PhaseFinished {
		t.Fatalf("A-08 checkered flag in Boxes violated: got car=%+v phase=%s", cfAfter, finalBox.Phase)
	}

	// 4. Collision inside Boxes applies the same occupancy & penalty rules as track!
	stCol := setupRacingState(t, lt, 2, settings)
	stCol.RestartWindowOpen = false
	pa := stCol.ActivePilotID()
	pb := stCol.TurnOrder[1]
	ca := stCol.CarByPilotID(pa)
	cb := stCol.CarByPilotID(pb)
	ca.Q, ca.R, ca.Direction, ca.Gear, ca.Status = 5, -6, 3, 3, engine.CarStatusPit
	cb.Q, cb.R, cb.Direction, cb.Gear, cb.Status = 3, -6, 3, 0, engine.CarStatusPitStopped

	afterCol, evsCol, err := engine.ApplyAction(lt, stCol, pa, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(3),
		Direction: intPtr(3),
	}, engine.NewSeededRNG(10))
	if err != nil {
		t.Fatalf("collision in Boxes failed: %v", err)
	}
	caAfter := afterCol.CarByPilotID(pa)
	cbAfter := afterCol.CarByPilotID(pb)
	if caAfter.Q != 4 || caAfter.R != -6 || caAfter.Gear != 0 || caAfter.Status != engine.CarStatusPitStopped {
		t.Fatalf("causador in Boxes should stop at (4,-6) in PM (pit_stopped), got %+v", caAfter)
	}
	if cbAfter.Status != engine.CarStatusPitStopped || cbAfter.Gear != 0 {
		t.Fatalf("pit_stopped target hit in Boxes must stay pit_stopped in PM, got %+v", cbAfter)
	}
	if caAfter.Wear.Suspension != 1 || caAfter.Wear.Tires != 1 || caAfter.Wear.Spoiler != 1 || caAfter.Wear.Brakes != 1 {
		t.Fatalf("causador low-speed collision wear mismatch in Boxes: %+v", caAfter.Wear)
	}
	if cbAfter.Wear.Suspension != 1 || cbAfter.Wear.Spoiler != 1 {
		t.Fatalf("target low-speed collision wear mismatch in Boxes: %+v", cbAfter.Wear)
	}
	foundColEvt := false
	for _, ev := range evsCol {
		if ev.Type == "collision" && ev.PilotID == pa && ev.TargetPilotID == pb {
			foundColEvt = true
		}
	}
	if !foundColEvt {
		t.Fatalf("expected collision event inside Boxes, got %+v", evsCol)
	}
}

func TestPitStopFastSlowNonRepairableAndTireSwapA09A10(t *testing.T) {
	lt := mustLoadInterlagos(t)
	settings := defaultTestSettings()
	st := setupRacingState(t, lt, 1, settings)
	p1 := st.ActivePilotID()
	c1 := st.CarByPilotID(p1)
	st.RestartWindowOpen = false

	// Park car in PM inside Boxes at (2,-6) facing dir 3.
	c1.Q, c1.R, c1.Direction, c1.Gear = 2, -6, 3, 0
	c1.Status = engine.CarStatusPitStopped
	c1.TireType = engine.TireSlick

	// 1. Golden #13: Fast repair (Susp=3 -> 0 in 1 turn).
	stFast := st.Clone()
	stFast.CarByPilotID(p1).Wear = engine.WearTracks{Suspension: 3, Tires: 0, Spoiler: 2, Brakes: 2}
	actsFast := engine.AvailableActions(lt, stFast, p1)
	foundFastSusp := false
	for _, a := range actsFast {
		if a.Type == engine.ActionPitRepair && a.RepairTrack == engine.RepairTrackSuspension &&
			a.RepairKind == engine.RepairKindFast && a.RepairTargetValue != nil && *a.RepairTargetValue == 0 {
			foundFastSusp = true
		}
	}
	if !foundFastSusp {
		t.Fatalf("Golden #13: expected fast suspension repair (->0) in AvailableActions, got %+v", actsFast)
	}
	afterFast, evsFast, err := engine.ApplyAction(lt, stFast, p1, engine.ActionInput{
		Type:        engine.ActionPitRepair,
		RepairTrack: engine.RepairTrackSuspension,
	}, nil)
	if err != nil {
		t.Fatalf("fast suspension repair failed: %v", err)
	}
	cf := afterFast.CarByPilotID(p1)
	if cf.Wear.Suspension != 0 || cf.Status != engine.CarStatusPitStopped || cf.Gear != 0 {
		t.Fatalf("Golden #13: expected Susp=0 pit_stopped gear=0, got %+v", cf)
	}
	if len(evsFast) == 0 || evsFast[0].Type != "pit_action" || evsFast[0].PitAction != "pit_repair" ||
		evsFast[0].RepairTrack != engine.RepairTrackSuspension || evsFast[0].RepairKind != engine.RepairKindFast ||
		evsFast[0].WearBefore == nil || *evsFast[0].WearBefore != 3 || evsFast[0].WearAfter == nil || *evsFast[0].WearAfter != 0 {
		t.Fatalf("unexpected fast repair event: %+v", evsFast)
	}

	// 2. Golden #14 & A-09: Slow repairs for ALL 4 tracks take 2 turns:
	//    Turn 1 -> top of fast area (Susp 7->4, Tires 6->5, Spoiler 4->3, Brakes 4->3)
	//    Turn 2 -> 0
	slowCases := []struct {
		track      engine.RepairTrack
		startWear  engine.WearTracks
		afterTurn1 int
		getWear    func(engine.WearTracks) int
	}{
		{engine.RepairTrackSuspension, engine.WearTracks{Suspension: 7}, 4, func(w engine.WearTracks) int { return w.Suspension }},
		{engine.RepairTrackTires, engine.WearTracks{Tires: 6}, 5, func(w engine.WearTracks) int { return w.Tires }},
		{engine.RepairTrackSpoiler, engine.WearTracks{Spoiler: 4}, 3, func(w engine.WearTracks) int { return w.Spoiler }},
		{engine.RepairTrackBrakes, engine.WearTracks{Brakes: 4}, 3, func(w engine.WearTracks) int { return w.Brakes }},
	}

	for _, sc := range slowCases {
		stSlow := st.Clone()
		stSlow.CarByPilotID(p1).Wear = sc.startWear

		// Verify turn 1 shows RepairKindSlow and RepairTargetValue == afterTurn1
		acts1 := engine.AvailableActions(lt, stSlow, p1)
		foundSlow := false
		for _, a := range acts1 {
			if a.Type == engine.ActionPitRepair && a.RepairTrack == sc.track &&
				a.RepairKind == engine.RepairKindSlow && a.RepairTargetValue != nil && *a.RepairTargetValue == sc.afterTurn1 {
				foundSlow = true
			}
		}
		if !foundSlow {
			t.Fatalf("A-09 slow repair for %s missing target=%d in AvailableActions", sc.track, sc.afterTurn1)
		}

		// Turn 1
		s1, ev1, err := engine.ApplyAction(lt, stSlow, p1, engine.ActionInput{
			Type:        engine.ActionPitRepair,
			RepairTrack: sc.track,
		}, nil)
		if err != nil {
			t.Fatalf("A-09 slow turn 1 (%s) failed: %v", sc.track, err)
		}
		if got := sc.getWear(s1.CarByPilotID(p1).Wear); got != sc.afterTurn1 {
			t.Fatalf("A-09 slow turn 1 (%s): got %d, want %d", sc.track, got, sc.afterTurn1)
		}
		if len(ev1) == 0 || ev1[0].RepairKind != engine.RepairKindSlow {
			t.Fatalf("expected RepairKindSlow on turn 1 (%s), got %+v", sc.track, ev1)
		}

		// Turn 2 (now in fast zone -> zeros to 0!)
		s2, ev2, err := engine.ApplyAction(lt, s1, p1, engine.ActionInput{
			Type:        engine.ActionPitRepair,
			RepairTrack: sc.track,
		}, nil)
		if err != nil {
			t.Fatalf("A-09 slow turn 2 (%s) failed: %v", sc.track, err)
		}
		if got := sc.getWear(s2.CarByPilotID(p1).Wear); got != 0 {
			t.Fatalf("A-09 slow turn 2 (%s): got %d, want 0", sc.track, got)
		}
		if len(ev2) == 0 || ev2[0].RepairKind != engine.RepairKindFast {
			t.Fatalf("expected RepairKindFast on turn 2 (%s), got %+v", sc.track, ev2)
		}
	}

	// Cannot swap tire compound on turn 1 of slow tire repair (Tires 6 -> 5 does not zero Tires yet).
	stSlowTire := st.Clone()
	stSlowTire.CarByPilotID(p1).Wear.Tires = 6
	stSlowTire.CarByPilotID(p1).TireType = engine.TireSlick
	if _, _, err := engine.ApplyAction(lt, stSlowTire, p1, engine.ActionInput{
		Type:        engine.ActionPitRepair,
		RepairTrack: engine.RepairTrackTires,
		TireType:    engine.TireRain,
	}, nil); err == nil {
		t.Fatal("expected ApplyAction to reject swapping tire compound on turn 1 of slow tire repair (Tires=6 -> 5)")
	}

	// 3. Golden #15: Suspension 8–9 is NON-REPAIRABLE (permanent -2 VL).
	for _, suspVal := range []int{8, 9} {
		stNR := st.Clone()
		stNR.CarByPilotID(p1).Wear.Suspension = suspVal
		for _, a := range engine.AvailableActions(lt, stNR, p1) {
			if a.Type == engine.ActionPitRepair && a.RepairTrack == engine.RepairTrackSuspension {
				t.Fatalf("Golden #15: Suspension=%d must NOT be offered as repairable", suspVal)
			}
		}
		if _, _, err := engine.ApplyAction(lt, stNR, p1, engine.ActionInput{
			Type:        engine.ActionPitRepair,
			RepairTrack: engine.RepairTrackSuspension,
		}, nil); err == nil {
			t.Fatalf("Golden #15: expected ApplyAction to reject repairing Suspension=%d", suspVal)
		}
		vl, _, _ := engine.ComputeVL(stNR.CarByPilotID(p1).Wear, engine.TireSlick, engine.WeatherSun)
		if vl != 4 {
			t.Fatalf("Golden #15: Suspension=%d must permanently reduce VL by 2 (VL=4), got %d", suspVal, vl)
		}
	}

	// 4. Golden #16a: Fast tire repair (Pneus 4, Slick) zeros Pneus AND switches to Biscoito in 1 turn!
	stTireSwap := st.Clone()
	stTireSwap.CarByPilotID(p1).Wear.Tires = 4
	stTireSwap.CarByPilotID(p1).TireType = engine.TireSlick
	afterSwap, evsSwap, err := engine.ApplyAction(lt, stTireSwap, p1, engine.ActionInput{
		Type:        engine.ActionPitRepair,
		RepairTrack: engine.RepairTrackTires,
		TireType:    engine.TireRain,
	}, nil)
	if err != nil {
		t.Fatalf("Golden #16a tire repair + swap failed: %v", err)
	}
	cs := afterSwap.CarByPilotID(p1)
	if cs.Wear.Tires != 0 || cs.TireType != engine.TireRain {
		t.Fatalf("Golden #16a: expected Tires=0 TireRain, got %+v", cs)
	}
	if len(evsSwap) == 0 || evsSwap[0].TireType != engine.TireRain {
		t.Fatalf("expected tireType=rain in pit_repair event, got %+v", evsSwap)
	}

	// 5. Golden #16b & A-10: Isolated tire swap even with Tires == 0 (Slick -> Biscoito, spends 1 turn).
	stIso := st.Clone()
	stIso.CarByPilotID(p1).Wear.Tires = 0
	stIso.CarByPilotID(p1).TireType = engine.TireSlick
	actsIso := engine.AvailableActions(lt, stIso, p1)
	foundChangeTire := false
	for _, a := range actsIso {
		if a.Type == engine.ActionPitChangeTire && a.TireType == engine.TireRain {
			foundChangeTire = true
		}
	}
	if !foundChangeTire {
		t.Fatalf("A-10: expected pit_change_tire(rain) in AvailableActions when Tires==0, got %+v", actsIso)
	}
	afterIso, evsIso, err := engine.ApplyAction(lt, stIso, p1, engine.ActionInput{
		Type:     engine.ActionPitChangeTire,
		TireType: engine.TireRain,
	}, nil)
	if err != nil {
		t.Fatalf("A-10 isolated pit_change_tire failed: %v", err)
	}
	if afterIso.CarByPilotID(p1).TireType != engine.TireRain || afterIso.CarByPilotID(p1).Wear.Tires != 0 {
		t.Fatalf("A-10: expected TireRain with Tires=0, got %+v", afterIso.CarByPilotID(p1))
	}
	if len(evsIso) == 0 || evsIso[0].Type != "pit_action" || evsIso[0].PitAction != "pit_change_tire" || evsIso[0].TireType != engine.TireRain {
		t.Fatalf("unexpected pit_change_tire event: %+v", evsIso)
	}
	// Reject swapping to same compound (no-op)
	if _, _, err := engine.ApplyAction(lt, stIso, p1, engine.ActionInput{
		Type:     engine.ActionPitChangeTire,
		TireType: engine.TireSlick,
	}, nil); err == nil {
		t.Fatal("expected ApplyAction to reject pit_change_tire to the same current compound")
	}
}

func TestPitRequestRelease2d6AndBlockedExitsA10A16(t *testing.T) {
	lt := mustLoadInterlagos(t)
	settings := defaultTestSettings()
	st := setupRacingState(t, lt, 3, settings)
	st.RestartWindowOpen = false
	p1 := st.ActivePilotID()
	p2 := st.TurnOrder[1]
	p3 := st.TurnOrder[2]
	c1 := st.CarByPilotID(p1)
	c2 := st.CarByPilotID(p2)
	c3 := st.CarByPilotID(p3)

	// Place p1 stopped at pit exit (-4,-4) facing dir 3 (dir 3 -> (-5,-4) asphalt!).
	c1.Q, c1.R, c1.Direction, c1.Gear = -4, -4, 3, 0
	c1.Status = engine.CarStatusPitStopped
	c2.Q, c2.R, c2.Direction, c2.Gear = 8, -11, 3, 2
	c3.Q, c3.R, c3.Direction, c3.Gear = 10, -11, 3, 2

	// 1. Golden #17a: Mechanic signal rolls DOUBLES (5+5) -> stays in PM (CarStatusPitStopped)!
	doublesRNG := newScriptedRNG(4, 4) // 5 + 5
	afterDoubles, evsDoubles, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
		Type:      engine.ActionPitRequestRelease,
		Direction: intPtr(3), // exit onto track (-5,-4)
	}, doublesRNG)
	if err != nil {
		t.Fatalf("pit_request_release doubles failed: %v", err)
	}
	c1Doubles := afterDoubles.CarByPilotID(p1)
	if c1Doubles.Status != engine.CarStatusPitStopped || c1Doubles.Gear != 0 || c1Doubles.Q != -4 || c1Doubles.R != -4 {
		t.Fatalf("Golden #17: doubles must keep car in PM at (-4,-4), got %+v", c1Doubles)
	}
	if len(evsDoubles) == 0 || evsDoubles[0].Type != "pit_action" || evsDoubles[0].PitAction != "pit_request_release" ||
		evsDoubles[0].Released == nil || *evsDoubles[0].Released || evsDoubles[0].Reason != "doubles" ||
		len(evsDoubles[0].Dice) != 2 || evsDoubles[0].Dice[0] != 5 || evsDoubles[0].Dice[1] != 5 {
		t.Fatalf("unexpected doubles pit_action event: %+v", evsDoubles)
	}

	// 2. Golden #17b: Mechanic signal rolls DIFFERENT (2+6) -> releases in 1st gear advancing 1 Casa onto track (-5,-4)!
	stRelease := st.Clone()
	diffRNG := newScriptedRNG(1, 5) // 2 + 6
	afterRelease, evsRelease, err := engine.ApplyAction(lt, stRelease, p1, engine.ActionInput{
		Type:      engine.ActionPitRequestRelease,
		Direction: intPtr(3), // (-4,-4) -> (-5,-4) asphalt!
	}, diffRNG)
	if err != nil {
		t.Fatalf("pit_request_release different dice failed: %v", err)
	}
	c1Rel := afterRelease.CarByPilotID(p1)
	if c1Rel.Status != engine.CarStatusRacing || c1Rel.Gear != 1 || c1Rel.Q != -5 || c1Rel.R != -4 || c1Rel.Direction != 3 {
		t.Fatalf("Golden #17: different dice must release in 1st gear to (-5,-4) racing, got %+v", c1Rel)
	}
	if len(evsRelease) == 0 || evsRelease[0].Type != "pit_action" || evsRelease[0].PitAction != "pit_request_release" ||
		evsRelease[0].Released == nil || !*evsRelease[0].Released || evsRelease[0].Dice[0] != 2 || evsRelease[0].Dice[1] != 6 {
		t.Fatalf("unexpected release pit_action event: %+v", evsRelease)
	}

	// 3. A-16: All valid exit hexes from Boxes blocked by other cars!
	// Park p1 at (2,-6) facing dir 3:
	//   - dir 4 (2,-7) is Brita!
	//   - dir 3 (1,-6) blocked by p2!
	//   - dir 2 (1,-5) blocked by p3!
	// All valid 60deg exits are blocked!
	stBlocked := st.Clone()
	stBlocked.CarByPilotID(p1).Q, stBlocked.CarByPilotID(p1).R, stBlocked.CarByPilotID(p1).Direction = 2, -6, 3
	stBlocked.CarByPilotID(p1).Status = engine.CarStatusPitStopped
	stBlocked.CarByPilotID(p2).Q, stBlocked.CarByPilotID(p2).R = 1, -6
	stBlocked.CarByPilotID(p3).Q, stBlocked.CarByPilotID(p3).R = 1, -5

	actsBlocked := engine.AvailableActions(lt, stBlocked, p1)
	foundBlockedRelease := false
	for _, a := range actsBlocked {
		if a.Type == engine.ActionPitRequestRelease && a.PitExitBlocked {
			foundBlockedRelease = true
		}
	}
	if !foundBlockedRelease {
		t.Fatalf("A-16: expected pit_request_release with PitExitBlocked=true when all pit exits are occupied, got %+v", actsBlocked)
	}

	// Rolling different dice (2+6) when all exits are blocked must keep car in PM without colliding!
	afterBlocked, evsBlocked, err := engine.ApplyAction(lt, stBlocked, p1, engine.ActionInput{
		Type: engine.ActionPitRequestRelease,
	}, newScriptedRNG(1, 5))
	if err != nil {
		t.Fatalf("A-16 blocked pit_request_release failed: %v", err)
	}
	c1Blk := afterBlocked.CarByPilotID(p1)
	if c1Blk.Status != engine.CarStatusPitStopped || c1Blk.Gear != 0 || c1Blk.Q != 2 || c1Blk.R != -6 {
		t.Fatalf("A-16: blocked pit exit after signal OK must keep car in PM at (2,-6) without colliding, got %+v", c1Blk)
	}
	foundStayed := false
	for _, ev := range evsBlocked {
		if ev.Type == "stayed_stopped" && ev.Reason == "pit_blocked" {
			foundStayed = true
		}
		if ev.Type == "collision" {
			t.Fatalf("A-16: blocked pit exit must NOT cause collision: %+v", evsBlocked)
		}
	}
	if !foundStayed {
		t.Fatalf("A-16: expected stayed_stopped(pit_blocked) event, got %+v", evsBlocked)
	}
}
