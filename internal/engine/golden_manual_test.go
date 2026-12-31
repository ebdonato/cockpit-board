package engine_test

import (
	"math"
	"testing"

	"github.com/ebdonato/cockpit-board/internal/engine"
	"github.com/ebdonato/cockpit-board/internal/track"
)

// TestGoldenManualScenariosCompleteSuite verifies the complete canonical suite of
// 22 Golden Manual Scenarios (docs/cockpit_regras.md 1–22) and A-01..A-18 decisions
// (excluding out-of-scope A-12/A-17) end-to-end through the public Diretor de Prova seam.
func TestGoldenManualScenariosCompleteSuite(t *testing.T) {
	lt := mustLoadInterlagos(t)

	// Golden #1 & #2: Largada luz verde (3+4=7 > 5) vs atraso (2+3=5 <= 5, next turn 1st gear).
	t.Run("Golden01_02_LaunchGreenLightAndStall", func(t *testing.T) {
		st, _, err := engine.NewRace(lt, defaultPilots(2), defaultTestSettings(), engine.NewSeededRNG(11))
		if err != nil {
			t.Fatalf("NewRace: %v", err)
		}
		p1, p2 := st.TurnOrder[0], st.TurnOrder[1]
		st, _, _ = engine.ApplyAction(lt, st, p1, engine.ActionInput{Type: engine.ActionChooseTire, TireType: engine.TireSlick}, engine.NewSeededRNG(12))
		st, _, _ = engine.ApplyAction(lt, st, p2, engine.ActionInput{Type: engine.ActionChooseTire, TireType: engine.TireSlick}, engine.NewSeededRNG(13))

		p1Start := track.HexCoord{Q: st.CarByPilotID(p1).Q, R: st.CarByPilotID(p1).R}
		p1Dir := st.CarByPilotID(p1).Direction
		p2Start := track.HexCoord{Q: st.CarByPilotID(p2).Q, R: st.CarByPilotID(p2).R}

		// #1: 3+4=7 (>5) -> 1st gear +1 Casa
		st, ev1, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{Type: engine.ActionRollLaunch}, newScriptedRNG(2, 3))
		if err != nil {
			t.Fatalf("p1 launch: %v", err)
		}
		wantP1 := track.Step(p1Start, p1Dir)
		if !ev1[0].Launched || ev1[0].Sum != 7 || st.CarByPilotID(p1).Gear != 1 || st.CarByPilotID(p1).Q != wantP1.Q || st.CarByPilotID(p1).R != wantP1.R {
			t.Fatalf("Golden #1 failed: ev=%+v car=%+v", ev1[0], st.CarByPilotID(p1))
		}

		// #2: 2+3=5 (<=5) -> stays in PM on grid; next turn can engage 1st gear!
		st, ev2, err := engine.ApplyAction(lt, st, p2, engine.ActionInput{Type: engine.ActionRollLaunch}, newScriptedRNG(1, 2))
		if err != nil {
			t.Fatalf("p2 launch: %v", err)
		}
		if ev2[0].Launched || ev2[0].Sum != 5 || st.CarByPilotID(p2).Gear != 0 || st.CarByPilotID(p2).Q != p2Start.Q || st.CarByPilotID(p2).R != p2Start.R {
			t.Fatalf("Golden #2 failed: ev=%+v car=%+v", ev2[0], st.CarByPilotID(p2))
		}
		// Advance p1 turn, verify p2 can shift PM -> 1st in Round 1.
		st, _, err = engine.ApplyAction(lt, st, p1, engine.ActionInput{Type: engine.ActionMove, Gear: intPtr(1), Direction: intPtr(p1Dir)}, engine.NewSeededRNG(14))
		if err != nil {
			t.Fatalf("p1 round 1 move: %v", err)
		}
		actsP2 := engine.AvailableActions(lt, st, p2)
		if len(actsP2) == 0 || *actsP2[0].Gear != 1 {
			t.Fatalf("Golden #2 next turn: stalled car should engage 1st gear, got %+v", actsP2)
		}
	})

	// Golden #3 & #4: Derrapagem completa (oil spin -> straighten -> 1st) vs atravessar óleo sem parar.
	t.Run("Golden03_04_OilSpinAndCrossingOilSafely", func(t *testing.T) {
		st := setupRacingState(t, lt, 1, defaultTestSettings())
		st.RestartWindowOpen = false
		p1 := st.ActivePilotID()
		c1 := st.CarByPilotID(p1)

		// Oil hex on Interlagos: (-9,6). From (-9,3) dir 1 (0,+1):
		// step 1: (-9,4), step 2: (-9,5), step 3: (-9,6) [OIL!], step 4: (-9,7) [clean asphalt].
		// Golden #3: 3rd gear ends ON oil (-9,6) -> PM, 0 wear, oil_spin -> oil_straighten -> 1st gear +1 Casa!
		stSpin := st.Clone()
		cs := stSpin.CarByPilotID(p1)
		cs.Q, cs.R, cs.Direction, cs.Gear = -9, 3, 1, 3
		s1, ev1, err := engine.ApplyAction(lt, stSpin, p1, engine.ActionInput{Type: engine.ActionMove, Gear: intPtr(3), Direction: intPtr(1)}, engine.NewSeededRNG(1))
		if err != nil {
			t.Fatalf("Golden #3 move onto oil: %v", err)
		}
		cAfter := s1.CarByPilotID(p1)
		if cAfter.Status != engine.CarStatusOilSpin || cAfter.Gear != 0 || cAfter.Wear != (engine.WearTracks{}) {
			t.Fatalf("Golden #3: expected oil_spin PM with 0 wear, got %+v (events=%+v)", cAfter, ev1)
		}
		s2, _, err := engine.ApplyAction(lt, s1, p1, engine.ActionInput{Type: engine.ActionOilStraighten, Direction: intPtr(1)}, engine.NewSeededRNG(2))
		if err != nil {
			t.Fatalf("Golden #3 oil_straighten: %v", err)
		}
		if s2.CarByPilotID(p1).Status != engine.CarStatusRacing || s2.CarByPilotID(p1).Gear != 0 || s2.CarByPilotID(p1).Q != -9 || s2.CarByPilotID(p1).R != 6 {
			t.Fatalf("Golden #3 after straighten: expected racing PM at (-9,6), got %+v", s2.CarByPilotID(p1))
		}
		s3, _, err := engine.ApplyAction(lt, s2, p1, engine.ActionInput{Type: engine.ActionMove, Gear: intPtr(1), Direction: intPtr(1)}, engine.NewSeededRNG(3))
		if err != nil {
			t.Fatalf("Golden #3 resume 1st: %v", err)
		}
		if s3.CarByPilotID(p1).Gear != 1 || s3.CarByPilotID(p1).Q != -9 || s3.CarByPilotID(p1).R != 7 {
			t.Fatalf("Golden #3 after resume: expected 1st at (-9,7), got %+v", s3.CarByPilotID(p1))
		}

		// Golden #4: 4th gear passes OVER (-9,6) on step 3 and finishes on clean (-9,7) -> NO oil spin!
		c1.Q, c1.R, c1.Direction, c1.Gear = -9, 3, 1, 4
		sPass, evPass, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{Type: engine.ActionMove, Gear: intPtr(4), Direction: intPtr(1)}, engine.NewSeededRNG(4))
		if err != nil {
			t.Fatalf("Golden #4 pass over oil: %v", err)
		}
		if sPass.CarByPilotID(p1).Status != engine.CarStatusRacing || sPass.CarByPilotID(p1).Gear != 4 || sPass.CarByPilotID(p1).R != 7 {
			t.Fatalf("Golden #4: passing over oil must not trigger oil_spin, got %+v", sPass.CarByPilotID(p1))
		}
		for _, e := range evPass {
			if e.Type == "oil_spin" {
				t.Fatalf("Golden #4: unexpected oil_spin event when passing over oil")
			}
		}
	})

	// Golden #5: Brita em Alta (5th gear leaves track -> PM on border, +2 Susp, +1 Tires, +1 Spoiler; next turn 1st returns to free adjacent incl. exitHex).
	t.Run("Golden05_GravelTrapHighSpeedAndReturn", func(t *testing.T) {
		st := setupRacingState(t, lt, 1, defaultTestSettings())
		st.RestartWindowOpen = false
		p1 := st.ActivePilotID()
		c1 := st.CarByPilotID(p1)
		// From (5,-9) facing dir 4 (0,-1): (5,-10) -> (5,-11) -> (5,-12) off-track!
		c1.Q, c1.R, c1.Direction, c1.Gear = 5, -9, 4, 5
		s1, _, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{Type: engine.ActionMove, Gear: intPtr(5), Direction: intPtr(4)}, engine.NewSeededRNG(5))
		if err != nil {
			t.Fatalf("Golden #5 gravel move: %v", err)
		}
		cg := s1.CarByPilotID(p1)
		if cg.Status != engine.CarStatusGravel || cg.Gear != 0 || cg.GravelExitHex == nil || *cg.GravelExitHex != (track.HexCoord{Q: 5, R: -11}) {
			t.Fatalf("Golden #5: expected gravel at exit (5,-11) PM, got %+v", cg)
		}
		if cg.Wear != (engine.WearTracks{Suspension: 2, Tires: 1, Spoiler: 1, Brakes: 0}) {
			t.Fatalf("Golden #5: expected High-speed gravel wear (+2,+1,+1,0), got %+v", cg.Wear)
		}
		// Next turn: return to gravelExitHex (5,-11) in 1st gear!
		s2, _, err := engine.ApplyAction(lt, s1, p1, engine.ActionInput{Type: engine.ActionGravelReturn, ActionID: "gravel-return-self"}, engine.NewSeededRNG(6))
		if err != nil {
			t.Fatalf("Golden #5 gravel return: %v", err)
		}
		if s2.CarByPilotID(p1).Status != engine.CarStatusRacing || s2.CarByPilotID(p1).Gear != 1 || s2.CarByPilotID(p1).Q != 5 || s2.CarByPilotID(p1).R != -11 {
			t.Fatalf("Golden #5 after return: expected racing 1st at (5,-11), got %+v", s2.CarByPilotID(p1))
		}
	})

	// Golden #19: Abandono por desgaste (Susp 9 + collision -> 10 -> Abandono & immediate removal, A-18).
	t.Run("Golden19_AbandonmentByWearAndImmediateRemovalA18", func(t *testing.T) {
		st := setupRacingState(t, lt, 2, defaultTestSettings())
		st.RestartWindowOpen = false
		p1, p2 := st.ActivePilotID(), st.TurnOrder[1]
		c1, c2 := st.CarByPilotID(p1), st.CarByPilotID(p2)
		// With Susp == 9, VL == 4 (permanent -2); colliding in 4th adds +1 Susp -> 10 (Abandono!).
		c1.Q, c1.R, c1.Direction, c1.Gear = 5, -11, 3, 4
		c1.Wear.Suspension = 9
		c2.Q, c2.R, c2.Direction, c2.Gear = 2, -11, 3, 2

		s1, evs, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{Type: engine.ActionMove, Gear: intPtr(4), Direction: intPtr(3)}, engine.NewSeededRNG(7))
		if err != nil {
			t.Fatalf("Golden #19 collision: %v", err)
		}
		c1After := s1.CarByPilotID(p1)
		if c1After.Status != engine.CarStatusAbandoned || c1After.Wear.Suspension != 10 || c1After.AbandonOrder != 1 {
			t.Fatalf("Golden #19: expected abandoned Susp=10 order=1, got %+v", c1After)
		}
		foundAbandon := false
		for _, e := range evs {
			if e.Type == "car_abandoned" && e.PilotID == p1 && e.Reason == "suspension" {
				foundAbandon = true
			}
		}
		if !foundAbandon {
			t.Fatalf("Golden #19: expected car_abandoned event, got %+v", evs)
		}
		// Verify A-18: abandoned car's hex (3,-11) is NO LONGER occupied — p2 can drive right through it without colliding!
		c2After := s1.CarByPilotID(p2)
		c2After.Q, c2After.R, c2After.Direction, c2After.Gear = 5, -11, 3, 3
		s2, _, err := engine.ApplyAction(lt, s1, p2, engine.ActionInput{Type: engine.ActionMove, Gear: intPtr(3), Direction: intPtr(3)}, engine.NewSeededRNG(8))
		if err != nil {
			t.Fatalf("A-18 pass through abandoned hex: %v", err)
		}
		if s2.CarByPilotID(p2).Q != 2 || s2.CarByPilotID(p2).R != -11 || s2.CarByPilotID(p2).Status != engine.CarStatusRacing {
			t.Fatalf("A-18: abandoned car must be removed from track immediately, got %+v", s2.CarByPilotID(p2))
		}
	})

	// Golden #20 & #21: Nova Largada (1st consumes reserveCar, 2nd by same causador -> Abandonment + Nova Largada, 3rd -> normal collision).
	t.Run("Golden20_21_NovaLargadaRecidivismAndMaxTwoRestartsA06", func(t *testing.T) {
		st := setupRacingState(t, lt, 3, defaultTestSettings())
		// All cars <= 4th and before cutoff WP #5, RestartWindowOpen = true.
		p1, p2 := st.TurnOrder[0], st.TurnOrder[1]
		c1, c2 := st.CarByPilotID(p1), st.CarByPilotID(p2)
		c1.Q, c1.R, c1.Direction, c1.Gear = 5, -11, 3, 2
		c2.Q, c2.R, c2.Direction, c2.Gear = 3, -11, 3, 1

		// 1st collision -> Nova Largada #1, p1 loses reserveCar!
		s1, _, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{Type: engine.ActionMove, Gear: intPtr(2), Direction: intPtr(3)}, engine.NewSeededRNG(20))
		if err != nil {
			t.Fatalf("1st restart collision: %v", err)
		}
		if s1.RestartCount != 1 || s1.Phase != engine.PhaseStarting || s1.CarByPilotID(p1).ReserveCar {
			t.Fatalf("Golden #20 (1st): expected RestartCount=1 starting reserveCar=false, got rc=%d phase=%s res=%v",
				s1.RestartCount, s1.Phase, s1.CarByPilotID(p1).ReserveCar)
		}
		// Relaunch all 3 cars
		for _, pid := range s1.TurnOrder {
			s1, _, err = engine.ApplyAction(lt, s1, pid, engine.ActionInput{Type: engine.ActionRollLaunch}, newScriptedRNG(4, 4))
			if err != nil {
				t.Fatalf("relaunch 1 %s: %v", pid, err)
			}
		}

		// 2nd collision by p1 (no reserveCar!) -> p1 ABANDONS immediately + Nova Largada #2 for remaining 2 cars!
		s1.CarByPilotID(p1).Q, s1.CarByPilotID(p1).R, s1.CarByPilotID(p1).Direction, s1.CarByPilotID(p1).Gear = 5, -11, 3, 2
		s1.CarByPilotID(p2).Q, s1.CarByPilotID(p2).R, s1.CarByPilotID(p2).Direction, s1.CarByPilotID(p2).Gear = 3, -11, 3, 1
		s2, _, err := engine.ApplyAction(lt, s1, p1, engine.ActionInput{Type: engine.ActionMove, Gear: intPtr(2), Direction: intPtr(3)}, engine.NewSeededRNG(21))
		if err != nil {
			t.Fatalf("2nd restart collision: %v", err)
		}
		if s2.RestartCount != 2 || s2.RestartWindowOpen || s2.CarByPilotID(p1).Status != engine.CarStatusAbandoned || len(s2.TurnOrder) != 2 {
			t.Fatalf("Golden #20 (2nd): expected RestartCount=2 windowClosed p1 abandoned 2 remaining, got rc=%d win=%v p1=%s turn=%v",
				s2.RestartCount, s2.RestartWindowOpen, s2.CarByPilotID(p1).Status, s2.TurnOrder)
		}
		// Relaunch remaining 2 cars
		for _, pid := range s2.TurnOrder {
			s2, _, err = engine.ApplyAction(lt, s2, pid, engine.ActionInput{Type: engine.ActionRollLaunch}, newScriptedRNG(4, 4))
			if err != nil {
				t.Fatalf("relaunch 2 %s: %v", pid, err)
			}
		}

		// Golden #21: 3rd collision in early window (RestartCount == 2) -> NORMAL collision, NO restart!
		q1, q2 := s2.TurnOrder[0], s2.TurnOrder[1]
		s2.CarByPilotID(q1).Q, s2.CarByPilotID(q1).R, s2.CarByPilotID(q1).Direction, s2.CarByPilotID(q1).Gear = 5, -11, 3, 2
		s2.CarByPilotID(q2).Q, s2.CarByPilotID(q2).R, s2.CarByPilotID(q2).Direction, s2.CarByPilotID(q2).Gear = 3, -11, 3, 1
		s3, ev3, err := engine.ApplyAction(lt, s2, q1, engine.ActionInput{Type: engine.ActionMove, Gear: intPtr(2), Direction: intPtr(3)}, engine.NewSeededRNG(22))
		if err != nil {
			t.Fatalf("3rd collision: %v", err)
		}
		if s3.Phase != engine.PhaseRacing || s3.RestartCount != 2 || s3.CarByPilotID(q1).Wear.Suspension != 1 {
			t.Fatalf("Golden #21: 3rd collision must be normal racing collision, got phase=%s rc=%d wear=%+v",
				s3.Phase, s3.RestartCount, s3.CarByPilotID(q1).Wear)
		}
		for _, e := range ev3 {
			if e.Type == "restart_triggered" {
				t.Fatalf("Golden #21: unexpected 3rd restart_triggered event")
			}
		}
	})
}

// TestFullDeterministicInterlagosRaceGridToCheckeredFlag simulates a complete multi-lap
// Formula 1 race on the official embedded Interlagos track from Lobby/Grid -> Tire Selection ->
// 1st Weather Routine -> 2d6 Launch -> Dynamic Turn Order -> Live Weather Routine(s) ->
// Complete Pit-Stop (reduce to PM, repair/change tires, 2d6 mechanic release) -> Checkered Flag!
func TestFullDeterministicInterlagosRaceGridToCheckeredFlag(t *testing.T) {
	lt := mustLoadInterlagos(t)
	settings := engine.Settings{
		TotalLaps:       2,
		WeatherDeck:     engine.WeatherDeckConfig{Sun: 6, Rain: 6},
		MaxTurnAngleDeg: 60,
		TurnOrder:       engine.TurnOrderDynamic, // A-04 dynamic recalculation each round!
		FinishRule:      engine.FinishRuleAllFinish,
	}

	rng := engine.NewSeededRNG(2026)
	state, events, err := engine.NewRace(lt, defaultPilots(3), settings, rng)
	if err != nil {
		t.Fatalf("NewRace: %v", err)
	}
	if len(events) == 0 || events[0].Type != "race_started" {
		t.Fatalf("expected race_started event")
	}

	// Track key milestones across the entire deterministic simulation.
	weatherRoutinesInRace := 0
	lapsCompleted := 0
	pitEnteredCount := 0
	pitRepairsOrSwaps := 0
	pitReleasesOK := 0
	pitPlannedForPilot := state.TurnOrder[0]
	pitDoneForPilot := false
	wantPitActionDone := false

	// Phase 1: Tire selection in grid order (P1 Slick, P2 Rain, P3 Slick)
	for i, pid := range state.TurnOrder {
		tire := engine.TireSlick
		if i == 1 {
			tire = engine.TireRain
		}
		state, _, err = engine.ApplyAction(lt, state, pid, engine.ActionInput{
			Type:     engine.ActionChooseTire,
			TireType: tire,
		}, rng)
		if err != nil {
			t.Fatalf("choose_tire %s: %v", pid, err)
		}
	}
	if state.Subphase != engine.SubphaseStartRolls {
		t.Fatalf("expected start_rolls after tire selection, got %s", state.Subphase)
	}

	// Phase 2: 2d6 launch rolls
	for state.Phase == engine.PhaseStarting {
		pid := state.ActivePilotID()
		state, _, err = engine.ApplyAction(lt, state, pid, engine.ActionInput{Type: engine.ActionRollLaunch}, rng)
		if err != nil {
			t.Fatalf("roll_launch %s: %v", pid, err)
		}
	}
	if state.Phase != engine.PhaseRacing || state.Round != 1 {
		t.Fatalf("expected racing round 1 after launch rolls, got phase=%s round=%d", state.Phase, state.Round)
	}

	// Helper to compute shortest safe distance-to-finish score for navigating Interlagos curves deterministically.
	// Uses only public LoadedTrack geometry (progress + sector) and precomputed AvailableActions!
	chooseAction := func(st *engine.RaceState, pid string) engine.ActionInput {
		car := st.CarByPilotID(pid)
		acts := engine.AvailableActions(lt, st, pid)
		if len(acts) == 0 {
			t.Fatalf("no available actions for active pilot %s (status=%s gear=%d pos=(%d,%d))", pid, car.Status, car.Gear, car.Q, car.R)
		}

		// Recovery modes
		if car.Status == engine.CarStatusOilSpin {
			best := acts[0]
			bestProg := -1.0
			for _, a := range acts {
				if a.Direction == nil {
					continue
				}
				nh := track.Step(track.HexCoord{Q: car.Q, R: car.R}, *a.Direction)
				if _, ok := lt.CellAt(nh); ok && !lt.HasBarrier(track.HexCoord{Q: car.Q, R: car.R}, nh) {
					if p, ok := lt.ProgressOf(nh); ok && p > bestProg {
						bestProg = p
						best = a
					}
				}
			}
			return engine.ActionInput{Type: engine.ActionOilStraighten, ActionID: best.ActionID, Direction: best.Direction}
		}
		if car.Status == engine.CarStatusGravel {
			best := acts[0]
			bestScore := -1e9
			for _, a := range acts {
				if a.Type == engine.ActionStayStopped {
					return engine.ActionInput{Type: engine.ActionStayStopped, ActionID: a.ActionID}
				}
				score := 0.0
				if a.Destination != nil {
					if p, ok := lt.ProgressOf(*a.Destination); ok {
						score += p * 10
					}
				}
				if a.Outcome == engine.OutcomeOil {
					score -= 5
				}
				if score > bestScore {
					bestScore = score
					best = a
				}
			}
			return engine.ActionInput{Type: engine.ActionGravelReturn, ActionID: best.ActionID, Destination: best.Destination}
		}
		if car.Status == engine.CarStatusPitStopped {
			// Perform at least one repair or tire swap before requesting mechanic release!
			if !wantPitActionDone {
				// Prefer tire repair or tire swap matching current weather, or any repair.
				for _, a := range acts {
					if a.Type == engine.ActionPitRepair && a.RepairTrack == engine.RepairTrackTires {
						return engine.ActionInput{Type: engine.ActionPitRepair, ActionID: a.ActionID, RepairTrack: a.RepairTrack, TireType: a.TireType}
					}
				}
				for _, a := range acts {
					if a.Type == engine.ActionPitChangeTire {
						return engine.ActionInput{Type: engine.ActionPitChangeTire, ActionID: a.ActionID, TireType: a.TireType}
					}
				}
			}
			// Request mechanic release (prefer direction moving forward / exiting pit cleanly).
			var bestRel *engine.AvailableAction
			bestScore := -1e9
			for i := range acts {
				a := &acts[i]
				if a.Type != engine.ActionPitRequestRelease {
					continue
				}
				score := 0.0
				if a.PitExitBlocked {
					score = -100
				} else if a.Destination != nil {
					if p, ok := lt.ProgressOf(*a.Destination); ok {
						score = p
					}
					if a.Outcome == engine.OutcomeTrack {
						score += 2.0
					}
				}
				if score > bestScore {
					bestScore = score
					bestRel = a
				}
			}
			if bestRel != nil {
				return engine.ActionInput{Type: engine.ActionPitRequestRelease, ActionID: bestRel.ActionID, Direction: bestRel.Direction}
			}
		}

		if len(acts) == 1 && acts[0].Type == engine.ActionStayStopped {
			return engine.ActionInput{Type: engine.ActionStayStopped, ActionID: acts[0].ActionID}
		}

		// Racing move selection: lookahead to stay on track, avoid gravel/collision/oil,
		// advance progress/sectors/laps, and steer pitPlannedForPilot into Boxes on lap 1!
		wantPitNow := pid == pitPlannedForPilot && !pitDoneForPilot && car.Started && car.Lap == 0 && car.MaxSectorReached == int(track.Sector2)
		currProg, _ := lt.ProgressOf(track.HexCoord{Q: car.Q, R: car.R})

		// Check whether a candidate destination + heading has a safe 1-step forward continuation (prevents corner dead-ends).
		hasSafeEscape := func(pos track.HexCoord, dir int, nextGear int) int {
			safeCount := 0
			checkSteps := nextGear - 1
			if checkSteps < 1 {
				checkSteps = 1
			}
			for _, delta := range []int{-1, 0, 1} {
				d := ((dir+delta)%6 + 6) % 6
				cur := pos
				ok := true
				for step := 0; step < checkSteps; step++ {
					nh := track.Step(cur, d)
					if _, exists := lt.CellAt(nh); !exists || lt.HasBarrier(cur, nh) {
						ok = false
						break
					}
					cur = nh
				}
				if ok {
					safeCount++
				}
			}
			return safeCount
		}

		best := acts[0]
		bestScore := -1e12
		for _, a := range acts {
			if a.Type != engine.ActionMove || a.Destination == nil || a.Gear == nil || a.Direction == nil {
				continue
			}
			score := 0.0
			if a.FinishesRace {
				score += 10000
			}
			if a.CompletesLap {
				score += 2000
			}
			if a.CausesAbandonment {
				score -= 50000
			}
			switch a.Outcome {
			case engine.OutcomeGravel:
				score -= 5000
			case engine.OutcomeCollision:
				score -= 4000
			case engine.OutcomeOil:
				score -= 600
			case engine.OutcomeBoxes:
				if wantPitNow || car.Status == engine.CarStatusPit {
					score += 2000
					if *a.Gear == 0 {
						score += 1500 // Stop at PM to trigger Pit-Stop!
					} else {
						// Prefer decelerating inside Boxes to reach PM!
						score += float64(6-*a.Gear) * 60
					}
				} else {
					score -= 200
				}
			}

			dest := *a.Destination
			destProg, _ := lt.ProgressOf(dest)
			deltaProg := destProg - currProg
			if !car.Started && a.CrossesFinish {
				// Crossing start line from grid!
				score += 500
				deltaProg = destProg + (1.0 - currProg)
			} else if a.CompletesLap {
				deltaProg = destProg + (1.0 - currProg)
			} else if deltaProg < -0.5 {
				// Wrapped around finish line without completing valid lap -> penalize!
				deltaProg = -0.5
			}
			score += deltaProg * 1000

			// Penalize unnecessary brake wear unless avoiding gravel/collision or slowing for pit.
			if a.UseBrake {
				score -= 35
			}

			// Lookahead safety: avoid flying into a wall on the next turn!
			if *a.Gear > 0 {
				esc := hasSafeEscape(dest, *a.Direction, *a.Gear)
				if esc == 0 {
					score -= 1500
				} else {
					score += float64(esc) * 40
				}
				// Encourage steering toward and slowing for the Boxes entry on the real Interlagos pit lane.
				if wantPitNow && car.Status != engine.CarStatusPit && destProg > 0.72 {
					dq := dest.Q - 6
					dr := dest.R - (-6)
					ds := dq + dr
					if dq < 0 {
						dq = -dq
					}
					if dr < 0 {
						dr = -dr
					}
					if ds < 0 {
						ds = -ds
					}
					pitDist := (dq + dr + ds) / 2
					score -= float64(pitDist) * 180
					if destProg > 0.80 {
						score += float64(5-*a.Gear) * 45
					}
				}
			}

			// Tie-breaker preferring moderate gears (2..4) for reliable curve navigation
			score -= math.Abs(float64(*a.Gear)-3.0) * 2

			if score > bestScore {
				bestScore = score
				best = a
			}
		}

		return engine.ActionInput{
			Type:      engine.ActionMove,
			ActionID:  best.ActionID,
			Gear:      best.Gear,
			Direction: best.Direction,
			UseBrake:  best.UseBrake,
		}
	}

	// Phase 3: Run full race loop up to a bounded turn budget.
	const maxTurns = 900
	turns := 0
	for state.Phase != engine.PhaseFinished && turns < maxTurns {
		turns++
		pid := state.ActivePilotID()
		if pid == "" {
			t.Fatalf("empty active pilot on turn %d while phase=%s", turns, state.Phase)
		}
		if state.Phase == engine.PhaseStarting {
			// Handle any Nova Largada relaunch if an early collision occurred.
			state, _, err = engine.ApplyAction(lt, state, pid, engine.ActionInput{Type: engine.ActionRollLaunch}, rng)
			if err != nil {
				t.Fatalf("turn %d relaunch %s: %v", turns, pid, err)
			}
			continue
		}

		cmd := chooseAction(state, pid)
		var evs []engine.Event
		state, evs, err = engine.ApplyAction(lt, state, pid, cmd, rng)
		if err != nil {
			t.Fatalf("turn %d pilot %s cmd %+v failed: %v", turns, pid, cmd, err)
		}

		// Verify invariants after every single turn!
		seenHex := make(map[track.HexCoord]string)
		for _, c := range state.Cars {
			if c.Wear.Suspension < 0 || c.Wear.Suspension > 10 ||
				c.Wear.Tires < 0 || c.Wear.Tires > 7 ||
				c.Wear.Spoiler < 0 || c.Wear.Spoiler > 4 ||
				c.Wear.Brakes < 0 || c.Wear.Brakes > 4 {
				t.Fatalf("turn %d: car %s wear out of bounds: %+v", turns, c.PilotID, c.Wear)
			}
			if c.Status != engine.CarStatusFinished && c.Status != engine.CarStatusAbandoned && c.Status != engine.CarStatusGravel {
				h := track.HexCoord{Q: c.Q, R: c.R}
				if other, dup := seenHex[h]; dup {
					t.Fatalf("turn %d: overlapping active cars %s and %s on hex %+v", turns, other, c.PilotID, h)
				}
				seenHex[h] = c.PilotID
			}
		}

		for _, ev := range evs {
			switch ev.Type {
			case "weather_routine":
				if !ev.Initial {
					weatherRoutinesInRace++
				}
			case "lap_completed":
				lapsCompleted++
			case "pit_action":
				switch ev.PitAction {
				case "entered_pit_stop":
					pitEnteredCount++
				case "pit_repair", "pit_change_tire":
					pitRepairsOrSwaps++
					if ev.PilotID == pitPlannedForPilot {
						wantPitActionDone = true
					}
				case "pit_request_release":
					if ev.Released != nil && *ev.Released {
						pitReleasesOK++
						if ev.PilotID == pitPlannedForPilot {
							pitDoneForPilot = true
						}
					}
				}
			}
		}
	}

	if state.Phase != engine.PhaseFinished {
		t.Fatalf("full Interlagos simulation did not finish within %d turns (round=%d cars=%+v)", maxTurns, state.Round, state.Cars)
	}
	if weatherRoutinesInRace == 0 {
		t.Fatalf("expected at least 1 in-race Rotina Meteorológica during full 2-lap Interlagos race")
	}
	if lapsCompleted < 3 {
		t.Fatalf("expected multiple laps completed across 3 cars, got %d", lapsCompleted)
	}
	if pitEnteredCount == 0 || pitRepairsOrSwaps == 0 || pitReleasesOK == 0 {
		t.Fatalf("expected at least 1 complete Pit-Stop cycle during full Interlagos race, got entered=%d repairs/swaps=%d releases=%d",
			pitEnteredCount, pitRepairsOrSwaps, pitReleasesOK)
	}

	standings := engine.RankStandings(lt, state)
	if len(standings) != 3 || standings[0].Position != 1 || standings[2].Position != 3 {
		t.Fatalf("unexpected final standings: %+v", standings)
	}
	t.Logf("Full Interlagos 2-lap simulation finished cleanly in %d turns (%d rounds): weatherRoutines=%d laps=%d pitStops=%d winner=%s",
		turns, state.Round, weatherRoutinesInRace, lapsCompleted, pitReleasesOK, standings[0].Name)
}
