package engine_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/ebdonato/cockpit-board/internal/engine"
	"github.com/ebdonato/cockpit-board/internal/track"
)

func setupRacingState(t *testing.T, lt *track.LoadedTrack, pilotCount int, settings engine.Settings) *engine.RaceState {
	t.Helper()
	rng := engine.NewSeededRNG(101)
	st, _, err := engine.NewRace(lt, defaultPilots(pilotCount), settings, rng)
	if err != nil {
		t.Fatalf("NewRace: %v", err)
	}
	for _, pid := range st.TurnOrder {
		st, _, err = engine.ApplyAction(lt, st, pid, engine.ActionInput{
			Type:     engine.ActionChooseTire,
			TireType: engine.TireSlick,
		}, rng)
		if err != nil {
			t.Fatalf("choose_tire %s: %v", pid, err)
		}
	}
	launchVals := make([]int, 0, pilotCount*2)
	for i := 0; i < pilotCount; i++ {
		launchVals = append(launchVals, 4, 4) // 5+5 = 10 > 5
	}
	launchRNG := newScriptedRNG(launchVals...)
	for _, pid := range st.TurnOrder {
		st, _, err = engine.ApplyAction(lt, st, pid, engine.ActionInput{
			Type: engine.ActionRollLaunch,
		}, launchRNG)
		if err != nil {
			t.Fatalf("roll_launch %s: %v", pid, err)
		}
	}
	return st
}

func defaultTestSettings() engine.Settings {
	return engine.Settings{
		TotalLaps:       7,
		WeatherDeck:     engine.WeatherDeckConfig{Sun: 12, Rain: 0},
		MaxTurnAngleDeg: 60,
		TurnOrder:       engine.TurnOrderFixed,
		FinishRule:      engine.FinishRuleAllFinish,
	}
}

func TestDeliberateBrakingA13AndBrakeExhaustion(t *testing.T) {
	lt := mustLoadInterlagos(t)
	st := setupRacingState(t, lt, 2, defaultTestSettings())

	p1 := st.ActivePilotID()
	p2 := st.TurnOrder[1]
	c1 := st.CarByPilotID(p1)
	c2 := st.CarByPilotID(p2)

	// Golden scenario #8: Car A in 6th gear, Car B 5 hexes ahead along straight dir 3.
	// Place c1 at (5,-11), c2 at (0,-11) -> 5 steps ahead in dir 3.
	// c1 shifts to 5th + brakes -> moves 4 hexes to (1,-11), avoiding collision!
	// Wear: +1 Tires, +1 Brakes; car gear stays 5th.
	c1.Q, c1.R, c1.Direction, c1.Gear = 5, -11, 3, 6
	c1.Wear = engine.WearTracks{Suspension: 0, Tires: 0, Spoiler: 0, Brakes: 0}
	c2.Q, c2.R, c2.Direction, c2.Gear = 0, -11, 3, 2
	st.RestartWindowOpen = false

	acts := engine.AvailableActions(lt, st, p1)
	var brakeAvoidAct *engine.AvailableAction
	var noBrakeCollideAct *engine.AvailableAction
	for i := range acts {
		a := &acts[i]
		if a.Type == engine.ActionMove && a.Gear != nil && *a.Gear == 5 && a.Direction != nil && *a.Direction == 3 {
			if a.UseBrake {
				brakeAvoidAct = a
			} else {
				noBrakeCollideAct = a
			}
		}
	}
	if brakeAvoidAct == nil {
		t.Fatalf("expected 5th gear + brake action in AvailableActions, got %d actions", len(acts))
	}
	if brakeAvoidAct.Steps == nil || *brakeAvoidAct.Steps != 4 {
		t.Fatalf("5th + brake must have steps=4, got %+v", brakeAvoidAct.Steps)
	}
	if brakeAvoidAct.Outcome != engine.OutcomeTrack {
		t.Fatalf("5th + brake should avoid collision and end on track, got %s", brakeAvoidAct.Outcome)
	}
	if brakeAvoidAct.WearDelta == nil || brakeAvoidAct.WearDelta.Tires != 1 || brakeAvoidAct.WearDelta.Brakes != 1 {
		t.Fatalf("5th + brake must preview +1 Tires, +1 Brakes, got %+v", brakeAvoidAct.WearDelta)
	}
	if noBrakeCollideAct == nil || noBrakeCollideAct.Outcome != engine.OutcomeCollision {
		t.Fatalf("5th without brake must preview collision, got %+v", noBrakeCollideAct)
	}

	// Apply 5th + brake
	next, evs, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(5),
		Direction: intPtr(3),
		UseBrake:  true,
	}, nil)
	if err != nil {
		t.Fatalf("apply 5th + brake failed: %v", err)
	}
	c1After := next.CarByPilotID(p1)
	if c1After.Q != 1 || c1After.R != -11 {
		t.Fatalf("expected car at (1,-11) after 5th+brake, got (%d,%d)", c1After.Q, c1After.R)
	}
	if c1After.Gear != 5 {
		t.Fatalf("car gear must remain 5th after deliberate braking, got %d", c1After.Gear)
	}
	if c1After.Wear.Tires != 1 || c1After.Wear.Brakes != 1 || c1After.Wear.Suspension != 0 || c1After.Wear.Spoiler != 0 {
		t.Fatalf("expected wear (+1 Tires, +1 Brakes), got %+v", c1After.Wear)
	}
	if len(evs) == 0 || !evs[0].UseBrake || evs[0].Steps == nil || *evs[0].Steps != 4 {
		t.Fatalf("expected car_moved event with useBrake=true steps=4, got %+v", evs)
	}

	// Golden scenario #9: Brakes == 3 blocks deliberate braking completely!
	stLocked := st.Clone()
	stLocked.CarByPilotID(p1).Wear.Brakes = 3
	actsLocked := engine.AvailableActions(lt, stLocked, p1)
	for _, a := range actsLocked {
		if a.UseBrake {
			t.Fatalf("deliberate braking must be absent from AvailableActions when Brakes >= 3: %+v", a)
		}
	}
	if _, _, err := engine.ApplyAction(lt, stLocked, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(5),
		Direction: intPtr(3),
		UseBrake:  true,
	}, nil); err == nil {
		t.Fatal("expected ApplyAction to reject deliberate braking when Brakes == 3")
	}

	// PM (gear 0) cannot use deliberate braking (requires movement >= 1 before reduction).
	stPit := st.Clone()
	cp := stPit.CarByPilotID(p1)
	cp.Q, cp.R, cp.Direction, cp.Gear = 4, -6, 3, 1 // pit cell on Interlagos -> legal gears [0, 1]
	actsPit := engine.AvailableActions(lt, stPit, p1)
	for _, a := range actsPit {
		if a.Gear != nil && *a.Gear == 0 && a.UseBrake {
			t.Fatalf("PM (gear 0) must never allow deliberate braking: %+v", a)
		}
	}
	if _, _, err := engine.ApplyAction(lt, stPit, p1, engine.ActionInput{
		Type:      engine.ActionMove,
		Gear:      intPtr(0),
		Direction: intPtr(3),
		UseBrake:  true,
	}, nil); err == nil {
		t.Fatal("expected ApplyAction to reject deliberate braking in PM (gear 0)")
	}

	// 1st gear + brake (movement = 1 >= 1 before reduction => 0 steps, +1 Tires, +1 Brakes).
	stG1 := st.Clone()
	cg1 := stG1.CarByPilotID(p1)
	cg1.Q, cg1.R, cg1.Direction, cg1.Gear = 5, -11, 3, 1
	cg1.Wear = engine.WearTracks{Tires: 6, Brakes: 0} // +1 Tires -> 7 => causes abandonment!
	actsG1 := engine.AvailableActions(lt, stG1, p1)
	foundG1BrakeAbandon := false
	for _, a := range actsG1 {
		if a.Type == engine.ActionMove && a.Gear != nil && *a.Gear == 1 && a.UseBrake && a.Direction != nil && *a.Direction == 3 {
			if a.Steps != nil && *a.Steps == 0 && a.CausesAbandonment && a.WearDelta != nil && a.WearDelta.Tires == 1 && a.WearDelta.Brakes == 1 {
				foundG1BrakeAbandon = true
			}
		}
	}
	if !foundG1BrakeAbandon {
		t.Fatalf("expected 1st+brake action with steps=0 and causesAbandonment=true when Tires=6")
	}
}

func TestCumulativeVLAndSaturationWithoutAbandonment(t *testing.T) {
	tests := []struct {
		name         string
		wear         engine.WearTracks
		tire         engine.TireType
		weather      engine.WeatherType
		wantVL       int
		wantLimiter  *int
		wantMismatch bool
	}{
		{
			name:        "all clean, matching tire -> VL 6, no limiter",
			wear:        engine.WearTracks{},
			tire:        engine.TireSlick,
			weather:     engine.WeatherSun,
			wantVL:      6,
			wantLimiter: nil,
		},
		{
			name:        "golden #10: suspension 5 -> VL 5, limiter 6",
			wear:        engine.WearTracks{Suspension: 5},
			tire:        engine.TireSlick,
			weather:     engine.WeatherSun,
			wantVL:      5,
			wantLimiter: intPtr(6),
		},
		{
			name:        "golden #11: suspension 6 (-1) + spoiler 3 (-1) -> VL 4, limiter 5",
			wear:        engine.WearTracks{Suspension: 6, Spoiler: 3},
			tire:        engine.TireSlick,
			weather:     engine.WeatherSun,
			wantVL:      4,
			wantLimiter: intPtr(5),
		},
		{
			name:         "golden #12: slick in rain (-1) + suspension 6 (-1) -> VL 4",
			wear:         engine.WearTracks{Suspension: 6},
			tire:         engine.TireSlick,
			weather:      engine.WeatherRain,
			wantVL:       4,
			wantLimiter:  intPtr(5),
			wantMismatch: true,
		},
		{
			name:        "brakes 3 has 0 VL penalty, brakes 4 (>3) has -1 VL penalty",
			wear:        engine.WearTracks{Brakes: 3},
			tire:        engine.TireSlick,
			weather:     engine.WeatherSun,
			wantVL:      6,
			wantLimiter: nil,
		},
		{
			name:        "brakes 4 (>3) -> VL 5, limiter 6",
			wear:        engine.WearTracks{Brakes: 4},
			tire:        engine.TireSlick,
			weather:     engine.WeatherSun,
			wantVL:      5,
			wantLimiter: intPtr(6),
		},
		{
			name:        "tires 6 (-1) + suspension 8 (-2) + spoiler 4 (-1) -> VL 2, limiter 3",
			wear:        engine.WearTracks{Suspension: 8, Tires: 6, Spoiler: 4},
			tire:        engine.TireRain,
			weather:     engine.WeatherRain,
			wantVL:      2,
			wantLimiter: intPtr(3),
		},
		{
			name:         "all 5 cumulative penalties clamp at VL 1 (never 0), limiter 2",
			wear:         engine.WearTracks{Suspension: 9, Tires: 6, Spoiler: 4, Brakes: 4},
			tire:         engine.TireSlick,
			weather:      engine.WeatherRain,
			wantVL:       1,
			wantLimiter:  intPtr(2),
			wantMismatch: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			vl, lim, mismatch := engine.ComputeVL(tc.wear, tc.tire, tc.weather)
			if vl != tc.wantVL || mismatch != tc.wantMismatch {
				t.Fatalf("ComputeVL(%+v): got vl=%d mismatch=%v, want vl=%d mismatch=%v",
					tc.wear, vl, mismatch, tc.wantVL, tc.wantMismatch)
			}
			if (lim == nil) != (tc.wantLimiter == nil) || (lim != nil && *lim != *tc.wantLimiter) {
				t.Fatalf("ComputeVL limiter: got %v, want %v", lim, tc.wantLimiter)
			}
		})
	}
}

func TestCollisionsQuadroDeEventosA03A13AndAbandonmentA18(t *testing.T) {
	lt := mustLoadInterlagos(t)

	// Table-driven test for Baixa (4th), Alta (6th), and Alta with Brakes (5th + brakes, A-13).
	cases := []struct {
		name              string
		causadorGear      int
		useBrake          bool
		targetInitialGear int
		causadorStart     track.HexCoord
		targetPos         track.HexCoord
		wantCausadorStop  track.HexCoord
		wantCausadorWear  engine.WearTracks
		wantTargetWear    engine.WearTracks
		wantHighSpeed     bool
	}{
		{
			name:              "golden #6: collision in low speed (4th gear)",
			causadorGear:      4,
			useBrake:          false,
			targetInitialGear: 3,
			causadorStart:     track.HexCoord{Q: 5, R: -11},
			targetPos:         track.HexCoord{Q: 2, R: -11}, // 3 steps ahead in dir 3
			wantCausadorStop:  track.HexCoord{Q: 3, R: -11}, // stops 2 steps ahead (adjacent to target)
			wantCausadorWear:  engine.WearTracks{Suspension: 1, Tires: 1, Spoiler: 1, Brakes: 1},
			wantTargetWear:    engine.WearTracks{Suspension: 1, Tires: 0, Spoiler: 1, Brakes: 0},
			wantHighSpeed:     false,
		},
		{
			name:              "golden #7: target in 2nd hit by causador in 6th (high speed)",
			causadorGear:      6,
			useBrake:          false,
			targetInitialGear: 2,
			causadorStart:     track.HexCoord{Q: 5, R: -11},
			targetPos:         track.HexCoord{Q: 1, R: -11}, // 4 steps ahead in dir 3
			wantCausadorStop:  track.HexCoord{Q: 2, R: -11},
			wantCausadorWear:  engine.WearTracks{Suspension: 2, Tires: 1, Spoiler: 1, Brakes: 1},
			wantTargetWear:    engine.WearTracks{Suspension: 1, Tires: 0, Spoiler: 2, Brakes: 0},
			wantHighSpeed:     true,
		},
		{
			name:              "A-13: 5th + brakes colliding is STILL high speed (+2 Susp causador, +2 Spoiler target, plus brake wear)",
			causadorGear:      5,
			useBrake:          true,
			targetInitialGear: 2,
			causadorStart:     track.HexCoord{Q: 5, R: -11},
			targetPos:         track.HexCoord{Q: 2, R: -11}, // 3 steps ahead; 5th+brake wants 4 steps -> hits at step 3!
			wantCausadorStop:  track.HexCoord{Q: 3, R: -11},
			wantCausadorWear:  engine.WearTracks{Suspension: 2, Tires: 2, Spoiler: 1, Brakes: 2},
			wantTargetWear:    engine.WearTracks{Suspension: 1, Tires: 0, Spoiler: 2, Brakes: 0},
			wantHighSpeed:     true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := setupRacingState(t, lt, 2, defaultTestSettings())
			st.RestartWindowOpen = false
			p1 := st.ActivePilotID()
			p2 := st.TurnOrder[1]
			c1 := st.CarByPilotID(p1)
			c2 := st.CarByPilotID(p2)

			c1.Q, c1.R, c1.Direction, c1.Gear = tc.causadorStart.Q, tc.causadorStart.R, 3, tc.causadorGear
			c2.Q, c2.R, c2.Direction, c2.Gear = tc.targetPos.Q, tc.targetPos.R, 3, tc.targetInitialGear

			// Verify AvailableActions previews exact collision wearDelta before execution.
			acts := engine.AvailableActions(lt, st, p1)
			var matched *engine.AvailableAction
			for i := range acts {
				a := &acts[i]
				if a.Type == engine.ActionMove && a.Gear != nil && *a.Gear == tc.causadorGear &&
					a.Direction != nil && *a.Direction == 3 && a.UseBrake == tc.useBrake {
					matched = a
					break
				}
			}
			if matched == nil || matched.Outcome != engine.OutcomeCollision || matched.CollisionTargetPilotID != p2 {
				t.Fatalf("expected collision preview against %s, got %+v", p2, matched)
			}
			if matched.WearDelta == nil ||
				matched.WearDelta.Suspension != tc.wantCausadorWear.Suspension ||
				matched.WearDelta.Tires != tc.wantCausadorWear.Tires ||
				matched.WearDelta.Spoiler != tc.wantCausadorWear.Spoiler ||
				matched.WearDelta.Brakes != tc.wantCausadorWear.Brakes {
				t.Fatalf("preview wearDelta mismatch: got %+v want %+v", matched.WearDelta, tc.wantCausadorWear)
			}

			next, evs, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
				Type:      engine.ActionMove,
				Gear:      intPtr(tc.causadorGear),
				Direction: intPtr(3),
				UseBrake:  tc.useBrake,
			}, nil)
			if err != nil {
				t.Fatalf("ApplyAction collision failed: %v", err)
			}

			c1After := next.CarByPilotID(p1)
			c2After := next.CarByPilotID(p2)
			if c1After.Q != tc.wantCausadorStop.Q || c1After.R != tc.wantCausadorStop.R {
				t.Fatalf("causador must stop at %+v, got (%d,%d)", tc.wantCausadorStop, c1After.Q, c1After.R)
			}
			if c1After.Gear != 0 {
				t.Fatalf("causador must drop to PM (0), got %d", c1After.Gear)
			}
			if c2After.Gear != 1 {
				t.Fatalf("target must drop to 1st gear (1), got %d", c2After.Gear)
			}
			if c1After.Wear != tc.wantCausadorWear {
				t.Fatalf("causador wear: got %+v, want %+v", c1After.Wear, tc.wantCausadorWear)
			}
			if c2After.Wear != tc.wantTargetWear {
				t.Fatalf("target wear: got %+v, want %+v", c2After.Wear, tc.wantTargetWear)
			}

			foundCollisionEvt := false
			for _, ev := range evs {
				if ev.Type == "collision" && ev.PilotID == p1 && ev.TargetPilotID == p2 && ev.HighSpeed == tc.wantHighSpeed && !ev.TriggeredRestart {
					foundCollisionEvt = true
				}
			}
			if !foundCollisionEvt {
				t.Fatalf("expected typed collision event (highSpeed=%v), got %+v", tc.wantHighSpeed, evs)
			}
		})
	}

	// Golden #19 & A-18: Suspension 9 + high-speed collision (+2) -> clamp 10 -> Abandono & immediate removal from Pista!
	// Also test Spoiler/Brakes saturation at 4 (>3) WITHOUT causing Abandono.
	t.Run("golden #19 abandonment clamps at 10, removes from track, and spoiler/brakes saturate at 4 without abandonment", func(t *testing.T) {
		st := setupRacingState(t, lt, 3, defaultTestSettings())
		st.RestartWindowOpen = false
		p1, p2, p3 := st.TurnOrder[0], st.TurnOrder[1], st.TurnOrder[2]
		c1, c2, c3 := st.CarByPilotID(p1), st.CarByPilotID(p2), st.CarByPilotID(p3)

		c1.Q, c1.R, c1.Direction, c1.Gear = 5, -11, 3, 2
		c1.Wear = engine.WearTracks{Suspension: 9, Tires: 0, Spoiler: 4, Brakes: 4} // VL = 6 - 4 = 2
		c2.Q, c2.R, c2.Direction, c2.Gear = 3, -11, 3, 2
		c2.Wear = engine.WearTracks{Suspension: 0, Tires: 0, Spoiler: 4, Brakes: 4}
		c3.Q, c3.R, c3.Direction, c3.Gear = 5, -9, 3, 2

		// Verify preview marks causesAbandonment=true for c1.
		acts := engine.AvailableActions(lt, st, p1)
		foundDanger := false
		for _, a := range acts {
			if a.Type == engine.ActionMove && a.Gear != nil && *a.Gear == 2 && !a.UseBrake && a.Direction != nil && *a.Direction == 3 {
				if a.CausesAbandonment {
					foundDanger = true
				}
			}
		}
		if !foundDanger {
			t.Fatal("expected causesAbandonment=true on preview when Susp=9 collides")
		}

		next, evs, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      intPtr(2),
			Direction: intPtr(3),
		}, nil)
		if err != nil {
			t.Fatalf("collision abandon move failed: %v", err)
		}

		c1After := next.CarByPilotID(p1)
		c2After := next.CarByPilotID(p2)
		if c1After.Status != engine.CarStatusAbandoned || c1After.Wear.Suspension != 10 || c1After.AbandonOrder != 1 {
			t.Fatalf("c1 should abandon with Susp=10 AbandonOrder=1, got %+v", c1After)
		}
		if c1After.Wear.Spoiler != 4 || c1After.Wear.Brakes != 4 {
			t.Fatalf("spoiler and brakes must clamp at 4 (>3), got %+v", c1After.Wear)
		}
		// c2 had Spoiler=4 (+1 -> clamp 4) and Brakes=4: MUST NOT abandon!
		if c2After.Status == engine.CarStatusAbandoned || c2After.Wear.Spoiler != 4 || c2After.Wear.Suspension != 1 {
			t.Fatalf("c2 must NOT abandon when Spoiler saturates at 4: %+v", c2After)
		}

		foundAbandonEvt := false
		for _, ev := range evs {
			if ev.Type == "car_abandoned" && ev.PilotID == p1 && ev.Reason == "suspension" && ev.AbandonOrder == 1 {
				foundAbandonEvt = true
			}
		}
		if !foundAbandonEvt {
			t.Fatalf("expected car_abandoned event for %s, got %+v", p1, evs)
		}

		// A-18: Abandoned c1's former hex (4,-11) must NOT block other cars!
		// Place p2 (now active) at (5,-11) moving dir 3 in 2nd gear right through (4,-11) -> (3,-11).
		c2After.Q, c2After.R, c2After.Direction, c2After.Gear = 5, -11, 3, 2
		actsP2 := engine.AvailableActions(lt, next, p2)
		foundClearThrough := false
		for _, a := range actsP2 {
			if a.Type == engine.ActionMove && a.Gear != nil && *a.Gear == 2 && !a.UseBrake && a.Direction != nil && *a.Direction == 3 {
				if a.Outcome == engine.OutcomeTrack && a.Destination != nil && a.Destination.Q == 3 && a.Destination.R == -11 {
					foundClearThrough = true
				}
			}
		}
		if !foundClearThrough {
			t.Fatal("A-18 violated: abandoned car must be removed from track and not block hex (4,-11)")
		}
	})
}

func withInternalBarrier(t *testing.T, base *track.LoadedTrack, a, b track.HexCoord) *track.LoadedTrack {
	t.Helper()
	def := base.Def
	def.Barriers = append(append([]track.UndirectedEdge(nil), base.Def.Barriers...), track.UndirectedEdge{A: a, B: b})
	raw, err := json.Marshal(def)
	if err != nil {
		t.Fatalf("marshal track with barrier: %v", err)
	}
	lt, err := track.Parse(raw)
	if err != nil {
		t.Fatalf("parse track with barrier: %v", err)
	}
	return lt
}

func TestGravelAndBarrierA14A13AndBlockedStayStoppedA16(t *testing.T) {
	lt := mustLoadInterlagos(t)
	ltBarrier := withInternalBarrier(t, lt, track.HexCoord{Q: 5, R: -9}, track.HexCoord{Q: 5, R: -8})

	// 1. Golden #5 + A-13: High-speed gravel (5th + brakes hitting off-track / barrier) -> Alta penalties (+2 Susp, +1 Pneus, +1 Spoiler) + brake wear!
	// 2. Low-speed barrier crossing ((5,-9) -> (5,-8) dir 1 has an internal Muro on ltBarrier!) -> Baixa penalties (+1 Susp, +1 Pneus, +1 Spoiler).
	cases := []struct {
		name          string
		lt            *track.LoadedTrack
		start         track.HexCoord
		dir           int
		gear          int
		useBrake      bool
		wantExitHex   track.HexCoord
		wantWear      engine.WearTracks
		wantHighSpeed bool
	}{
		{
			name:          "low speed crossing Muro (internal barrier (5,-9)->(5,-8) dir 1) -> Baixa penalties",
			lt:            ltBarrier,
			start:         track.HexCoord{Q: 5, R: -9},
			dir:           1, // (5,-9) -> (5,-8) is an internal Muro on ltBarrier!
			gear:          2,
			useBrake:      false,
			wantExitHex:   track.HexCoord{Q: 5, R: -9},
			wantWear:      engine.WearTracks{Suspension: 1, Tires: 1, Spoiler: 1, Brakes: 0},
			wantHighSpeed: false,
		},
		{
			name:          "golden #5 + A-13: 5th + brakes leaving track -> Alta penalties + brake wear",
			lt:            lt,
			start:         track.HexCoord{Q: 5, R: -11},
			dir:           4, // (5,-11) -> (5,-12) is off-track!
			gear:          5,
			useBrake:      true,
			wantExitHex:   track.HexCoord{Q: 5, R: -11},
			wantWear:      engine.WearTracks{Suspension: 2, Tires: 2, Spoiler: 1, Brakes: 1},
			wantHighSpeed: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lt := tc.lt
			st := setupRacingState(t, lt, 1, defaultTestSettings())
			p1 := st.ActivePilotID()
			c1 := st.CarByPilotID(p1)
			c1.Q, c1.R, c1.Direction, c1.Gear = tc.start.Q, tc.start.R, tc.dir, tc.gear

			// Verify preview wearDelta matches!
			acts := engine.AvailableActions(lt, st, p1)
			var matched *engine.AvailableAction
			for i := range acts {
				a := &acts[i]
				if a.Type == engine.ActionMove && a.Gear != nil && *a.Gear == tc.gear &&
					a.Direction != nil && *a.Direction == tc.dir && a.UseBrake == tc.useBrake {
					matched = a
					break
				}
			}
			if matched == nil || matched.Outcome != engine.OutcomeGravel || matched.WearDelta == nil {
				t.Fatalf("expected gravel preview with wearDelta, got %+v", matched)
			}
			if matched.WearDelta.Suspension != tc.wantWear.Suspension ||
				matched.WearDelta.Tires != tc.wantWear.Tires ||
				matched.WearDelta.Spoiler != tc.wantWear.Spoiler ||
				matched.WearDelta.Brakes != tc.wantWear.Brakes {
				t.Fatalf("gravel preview wearDelta mismatch: got %+v want %+v", matched.WearDelta, tc.wantWear)
			}

			next, evs, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
				Type:      engine.ActionMove,
				Gear:      intPtr(tc.gear),
				Direction: intPtr(tc.dir),
				UseBrake:  tc.useBrake,
			}, nil)
			if err != nil {
				t.Fatalf("gravel move failed: %v", err)
			}

			cAfter := next.CarByPilotID(p1)
			if cAfter.Status != engine.CarStatusGravel || cAfter.Gear != 0 {
				t.Fatalf("expected gravel status and PM (0), got status=%s gear=%d", cAfter.Status, cAfter.Gear)
			}
			if cAfter.GravelExitHex == nil || *cAfter.GravelExitHex != tc.wantExitHex {
				t.Fatalf("expected gravelExitHex=%+v, got %+v", tc.wantExitHex, cAfter.GravelExitHex)
			}
			if cAfter.GravelDir == nil || *cAfter.GravelDir != tc.dir {
				t.Fatalf("expected gravelDir=%d, got %v", tc.dir, cAfter.GravelDir)
			}
			if cAfter.Wear != tc.wantWear {
				t.Fatalf("gravel wear mismatch: got %+v want %+v", cAfter.Wear, tc.wantWear)
			}

			foundGravelEvt := false
			for _, ev := range evs {
				if ev.Type == "gravel_trap" && ev.PilotID == p1 && ev.HighSpeed == tc.wantHighSpeed &&
					ev.GravelExitHex != nil && *ev.GravelExitHex == tc.wantExitHex {
					foundGravelEvt = true
				}
			}
			if !foundGravelEvt {
				t.Fatalf("expected gravel_trap event, got %+v", evs)
			}

			// Next turn in gravel: AvailableActions must offer gravel_return to exitHex itself AND free adjacent non-barrier cells!
			retActs := engine.AvailableActions(lt, next, p1)
			if len(retActs) == 0 {
				t.Fatal("expected gravel_return actions on next turn")
			}
			foundSelf := false
			foundAdj := false
			for _, ra := range retActs {
				if ra.Type != engine.ActionGravelReturn {
					t.Fatalf("expected only gravel_return actions when return hexes are free, got %s", ra.Type)
				}
				if ra.Destination == nil || ra.Gear == nil || *ra.Gear != 1 {
					t.Fatalf("gravel_return must be in 1st gear with destination: %+v", ra)
				}
				if *ra.Destination == tc.wantExitHex {
					foundSelf = true
				} else {
					if lt.HasBarrier(tc.wantExitHex, *ra.Destination) {
						t.Fatalf("gravel_return must NEVER cross a Muro: %+v -> %+v", tc.wantExitHex, *ra.Destination)
					}
					foundAdj = true
				}
			}
			if !foundSelf || !foundAdj {
				t.Fatalf("expected both exitHex self-return (%v) and adjacent return (%v)", foundSelf, foundAdj)
			}

			// Execute gravel_return to an adjacent cell!
			var chosenAdj *engine.AvailableAction
			for i := range retActs {
				if *retActs[i].Destination != tc.wantExitHex {
					chosenAdj = &retActs[i]
					break
				}
			}
			afterRet, retEvs, err := engine.ApplyAction(lt, next, p1, engine.ActionInput{
				Type:        engine.ActionGravelReturn,
				ActionID:    chosenAdj.ActionID,
				Destination: chosenAdj.Destination,
			}, nil)
			if err != nil {
				t.Fatalf("gravel_return failed: %v", err)
			}
			cRet := afterRet.CarByPilotID(p1)
			if cRet.Status != engine.CarStatusRacing || cRet.Gear != 1 || cRet.Q != chosenAdj.Destination.Q || cRet.R != chosenAdj.Destination.R {
				t.Fatalf("expected car back racing in 1st at %+v, got %+v", chosenAdj.Destination, cRet)
			}
			if cRet.GravelExitHex != nil || cRet.GravelDir != nil {
				t.Fatalf("gravelExitHex/gravelDir must be cleared after gravel_return")
			}
			foundRetEvt := false
			for _, ev := range retEvs {
				if ev.Type == "gravel_returned" && ev.PilotID == p1 {
					foundRetEvt = true
				}
			}
			if !foundRetEvt {
				t.Fatalf("expected gravel_returned event, got %+v", retEvs)
			}
		})
	}

	// A-16: When gravelExitHex AND all adjacent valid non-barrier track cells are occupied, offer stay_stopped!
	// Pick hex (-9,-2) on Interlagos which has few valid track neighbors! Let's check its neighbors dynamically via lt.CellAt.
	t.Run("A-16 gravel completely blocked offers stay_stopped and keeps car in PM", func(t *testing.T) {
		st := setupRacingState(t, lt, 6, defaultTestSettings())
		p1 := st.ActivePilotID()
		c1 := st.CarByPilotID(p1)

		// Find a track cell with <= 4 valid non-barrier neighbors so our 5 other cars can occupy exitHex + ALL neighbors!
		var corner track.HexCoord
		var neighbors []track.HexCoord
		for _, cell := range lt.Def.Cells {
			if cell.Surface != "track" {
				continue
			}
			h := track.HexCoord{Q: cell.Q, R: cell.R}
			var nbs []track.HexCoord
			for d := 0; d < 6; d++ {
				nh := track.Step(h, d)
				if _, ok := lt.CellAt(nh); ok && !lt.HasBarrier(h, nh) {
					nbs = append(nbs, nh)
				}
			}
			if len(nbs) > 0 && len(nbs) <= 4 {
				corner = h
				neighbors = nbs
				break
			}
		}
		if len(neighbors) == 0 {
			t.Fatal("could not find corner hex with <= 4 neighbors on Interlagos")
		}

		// Put c1 in gravel at corner, and block corner + every valid neighbor with the other 5 cars!
		gd := 4
		c1.Q, c1.R = corner.Q, corner.R
		c1.Status = engine.CarStatusGravel
		c1.Gear = 0
		c1.GravelExitHex = &corner
		c1.GravelDir = &gd

		blockCoords := append([]track.HexCoord{corner}, neighbors...)
		for i, coord := range blockCoords {
			other := st.CarByPilotID(st.TurnOrder[i+1])
			other.Q, other.R = coord.Q, coord.R
			other.Status = engine.CarStatusRacing
		}

		acts := engine.AvailableActions(lt, st, p1)
		if len(acts) != 1 || acts[0].Type != engine.ActionStayStopped {
			t.Fatalf("A-16: expected only stay_stopped when all gravel return cells are occupied, got %+v", acts)
		}

		next, evs, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
			Type: engine.ActionStayStopped,
		}, nil)
		if err != nil {
			t.Fatalf("stay_stopped in blocked gravel failed: %v", err)
		}
		cAfter := next.CarByPilotID(p1)
		if cAfter.Status != engine.CarStatusGravel || cAfter.Gear != 0 {
			t.Fatalf("after stay_stopped car must remain in gravel/PM, got status=%s gear=%d", cAfter.Status, cAfter.Gear)
		}
		foundStayEvt := false
		for _, ev := range evs {
			if ev.Type == "stayed_stopped" && ev.PilotID == p1 {
				foundStayEvt = true
			}
		}
		if !foundStayEvt {
			t.Fatalf("expected stayed_stopped event, got %+v", evs)
		}
	})
}

func TestOilSpinDerrapagemA11AndExitBlockingA16(t *testing.T) {
	lt := mustLoadInterlagos(t)
	oilHex := track.HexCoord{Q: -9, R: 6} // Oil cell on Reta Oposta in Interlagos
	if cell, ok := lt.CellAt(oilHex); !ok || !cell.Oil {
		t.Fatalf("expected oil cell at %+v on Interlagos", oilHex)
	}

	// Golden #4: Crossing over oil mid-move does NOT trigger Derrapagem.
	t.Run("golden #4: passing over oil without stopping does not spin", func(t *testing.T) {
		st := setupRacingState(t, lt, 1, defaultTestSettings())
		p1 := st.ActivePilotID()
		c1 := st.CarByPilotID(p1)
		c1.Q, c1.R, c1.Direction, c1.Gear = -9, 3, 1, 4 // dir 1 (+0,+1): steps (-9,4), (-9,5), (-9,6)[oil], (-9,7)

		next, evs, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      intPtr(4),
			Direction: intPtr(1),
		}, nil)
		if err != nil {
			t.Fatalf("move across oil failed: %v", err)
		}
		cAfter := next.CarByPilotID(p1)
		if cAfter.Status != engine.CarStatusRacing || cAfter.Gear != 4 || cAfter.Q != -9 || cAfter.R != 7 {
			t.Fatalf("crossing oil mid-move must not spin: got %+v", cAfter)
		}
		for _, ev := range evs {
			if ev.Type == "oil_spin" {
				t.Fatalf("unexpected oil_spin event when passing through oil")
			}
		}
	})

	// Golden #3 + A-11: Stopping on oil -> PM, 0 wear, oil_spin -> next turn oil_straighten (any 6 dirs) -> next turn 1st gear exit!
	t.Run("golden #3 + A-11: stop on oil -> PM no wear -> oil_straighten (6 dirs) -> resume in 1st", func(t *testing.T) {
		st := setupRacingState(t, lt, 1, defaultTestSettings())
		p1 := st.ActivePilotID()
		c1 := st.CarByPilotID(p1)
		c1.Q, c1.R, c1.Direction, c1.Gear = -9, 3, 1, 3 // 3 steps dir 1 -> stops on (-9,6)[oil]

		next, evs, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      intPtr(3),
			Direction: intPtr(1),
		}, nil)
		if err != nil {
			t.Fatalf("move onto oil failed: %v", err)
		}
		cSpun := next.CarByPilotID(p1)
		if cSpun.Status != engine.CarStatusOilSpin || cSpun.Gear != 0 || cSpun.Q != -9 || cSpun.R != 6 {
			t.Fatalf("expected oil_spin in PM at (-9,6), got %+v", cSpun)
		}
		if cSpun.Wear != (engine.WearTracks{}) {
			t.Fatalf("A-11: Derrapagem must apply ZERO mechanical wear, got %+v", cSpun.Wear)
		}
		foundOilEvt := false
		for _, ev := range evs {
			if ev.Type == "oil_spin" && ev.PilotID == p1 {
				foundOilEvt = true
			}
		}
		if !foundOilEvt {
			t.Fatalf("expected oil_spin event, got %+v", evs)
		}

		// Turn T+1: AvailableActions MUST offer oil_straighten for all 6 directions (0..5)!
		strActs := engine.AvailableActions(lt, next, p1)
		if len(strActs) != 6 {
			t.Fatalf("expected 6 oil_straighten actions (all 6 directions), got %d: %+v", len(strActs), strActs)
		}
		dirsSeen := map[int]bool{}
		for _, a := range strActs {
			if a.Type != engine.ActionOilStraighten || a.Direction == nil {
				t.Fatalf("expected oil_straighten with direction, got %+v", a)
			}
			dirsSeen[*a.Direction] = true
		}
		if len(dirsSeen) != 6 {
			t.Fatalf("expected all 6 unique directions 0..5, got %v", dirsSeen)
		}

		// Straighten facing direction 4 (180 deg from arrival dir 1!) — must be allowed!
		afterStr, strEvs, err := engine.ApplyAction(lt, next, p1, engine.ActionInput{
			Type:      engine.ActionOilStraighten,
			Direction: intPtr(4),
		}, nil)
		if err != nil {
			t.Fatalf("oil_straighten failed: %v", err)
		}
		cStr := afterStr.CarByPilotID(p1)
		if cStr.Status != engine.CarStatusRacing || cStr.Gear != 0 || cStr.Direction != 4 || cStr.Q != -9 || cStr.R != 6 {
			t.Fatalf("after oil_straighten car must stay on (-9,6) in PM facing dir 4, got %+v", cStr)
		}
		foundStrEvt := false
		for _, ev := range strEvs {
			if ev.Type == "oil_straightened" && ev.PilotID == p1 && ev.Direction != nil && *ev.Direction == 4 {
				foundStrEvt = true
			}
		}
		if !foundStrEvt {
			t.Fatalf("expected oil_straightened event, got %+v", strEvs)
		}

		// Turn T+2: Resumes in 1st gear advancing 1 Casa in dir 4 -> (-9,5)!
		afterExit, _, err := engine.ApplyAction(lt, afterStr, p1, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      intPtr(1),
			Direction: intPtr(4),
		}, nil)
		if err != nil {
			t.Fatalf("resuming in 1st after oil_straighten failed: %v", err)
		}
		cExit := afterExit.CarByPilotID(p1)
		if cExit.Gear != 1 || cExit.Q != -9 || cExit.R != 5 || cExit.Status != engine.CarStatusRacing {
			t.Fatalf("expected car resumed in 1st at (-9,5), got %+v", cExit)
		}
	})

	// A-16: After oil_straighten, if chosen direction becomes occupied -> allow exiting in another free direction (even outside ±60°);
	// if ALL adjacent valid cells are occupied -> stay_stopped in PM!
	t.Run("A-16: oil exit blocked in chosen direction allows other free direction or stay_stopped when completely surrounded", func(t *testing.T) {
		// Find an oil cell on Interlagos with <= 5 valid non-barrier neighbors so our other cars can surround it completely.
		var targetOil track.HexCoord
		var validNbs []struct {
			dir int
			hex track.HexCoord
		}
		for _, cell := range lt.Def.Cells {
			if !cell.Oil {
				continue
			}
			h := track.HexCoord{Q: cell.Q, R: cell.R}
			var nbs []struct {
				dir int
				hex track.HexCoord
			}
			for d := 0; d < 6; d++ {
				nh := track.Step(h, d)
				if _, ok := lt.CellAt(nh); ok && !lt.HasBarrier(h, nh) {
					nbs = append(nbs, struct {
						dir int
						hex track.HexCoord
					}{dir: d, hex: nh})
				}
			}
			if len(nbs) >= 2 && len(nbs) <= 5 {
				targetOil = h
				validNbs = nbs
				break
			}
		}
		if len(validNbs) < 2 {
			t.Fatalf("could not find oil cell with 2..5 valid neighbors on Interlagos")
		}

		st := setupRacingState(t, lt, len(validNbs)+1, defaultTestSettings())
		p1 := st.ActivePilotID()
		c1 := st.CarByPilotID(p1)
		chosenDir := validNbs[0].dir
		c1.Q, c1.R = targetOil.Q, targetOil.R
		c1.Direction = chosenDir
		c1.Gear = 0
		c1.Status = engine.CarStatusRacing

		// Occupy chosenDir and all neighbors EXCEPT the last one!
		for i := 0; i < len(validNbs)-1; i++ {
			other := st.CarByPilotID(st.TurnOrder[i+1])
			other.Q, other.R = validNbs[i].hex.Q, validNbs[i].hex.R
			other.Status = engine.CarStatusRacing
		}
		freeNb := validNbs[len(validNbs)-1]

		actsPartial := engine.AvailableActions(lt, st, p1)
		if len(actsPartial) != 1 || actsPartial[0].Type != engine.ActionMove || *actsPartial[0].Gear != 1 || *actsPartial[0].Direction != freeNb.dir {
			t.Fatalf("A-16 partial oil block: expected only free exit dir %d in 1st, got %+v", freeNb.dir, actsPartial)
		}

		// Now occupy the last neighbor too -> ALL exits blocked -> stay_stopped!
		lastOther := st.CarByPilotID(st.TurnOrder[len(validNbs)])
		lastOther.Q, lastOther.R = freeNb.hex.Q, freeNb.hex.R
		lastOther.Status = engine.CarStatusRacing

		actsAllBlocked := engine.AvailableActions(lt, st, p1)
		if len(actsAllBlocked) != 1 || actsAllBlocked[0].Type != engine.ActionStayStopped {
			t.Fatalf("A-16 full oil block: expected only stay_stopped, got %+v", actsAllBlocked)
		}
		nextStay, stayEvs, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
			Type: engine.ActionStayStopped,
		}, nil)
		if err != nil {
			t.Fatalf("stay_stopped on blocked oil failed: %v", err)
		}
		cStay := nextStay.CarByPilotID(p1)
		if cStay.Gear != 0 || cStay.Q != targetOil.Q || cStay.R != targetOil.R {
			t.Fatalf("expected car to stay on oil in PM, got %+v", cStay)
		}
		foundStayEvt := false
		for _, ev := range stayEvs {
			if ev.Type == "stayed_stopped" && ev.PilotID == p1 && ev.Reason == "oil_blocked" {
				foundStayEvt = true
			}
		}
		if !foundStayEvt {
			t.Fatalf("expected stayed_stopped (oil_blocked) event, got %+v", stayEvs)
		}
	})
}

func TestNovaLargadaA06ReserveCarReincidenciaAndWindowCutoffs(t *testing.T) {
	lt := mustLoadInterlagos(t)

	// Golden #20 & #21: 1st Nova Largada -> ReserveCar consumed -> 2nd Nova Largada by same causador -> Abandono (empty grid slot) -> 3rd collision is normal!
	t.Run("golden #20 and #21: 1st restart, 2nd restart abandonment without reserve car, 3rd collision normal", func(t *testing.T) {
		settings := defaultTestSettings()
		settings.WeatherDeck = engine.WeatherDeckConfig{Sun: 6, Rain: 6}
		rng := engine.NewSeededRNG(202)
		st, _, err := engine.NewRace(lt, defaultPilots(3), settings, rng)
		if err != nil {
			t.Fatalf("NewRace: %v", err)
		}
		p1, p2, p3 := st.TurnOrder[0], st.TurnOrder[1], st.TurnOrder[2]
		// Choose distinct tires to verify they are preserved across Nova Largada!
		st, _, _ = engine.ApplyAction(lt, st, p1, engine.ActionInput{Type: engine.ActionChooseTire, TireType: engine.TireSlick}, rng)
		st, _, _ = engine.ApplyAction(lt, st, p2, engine.ActionInput{Type: engine.ActionChooseTire, TireType: engine.TireRain}, rng)
		st, _, _ = engine.ApplyAction(lt, st, p3, engine.ActionInput{Type: engine.ActionChooseTire, TireType: engine.TireSlick}, rng)

		initialWeather := st.Weather.CurrentWeather
		initialWP := st.Weather.ActiveWeatherPoint

		// Launch all 3 cars
		launchRNG := newScriptedRNG(4, 4, 4, 4, 4, 4)
		for _, pid := range []string{p1, p2, p3} {
			st, _, err = engine.ApplyAction(lt, st, pid, engine.ActionInput{Type: engine.ActionRollLaunch}, launchRNG)
			if err != nil {
				t.Fatalf("initial roll_launch %s: %v", pid, err)
			}
		}

		// Pre-load some wear on p1 and p2 (e.g. from braking earlier on lap 1) to verify Nova Largada zeroes ALL wear tracks!
		c1 := st.CarByPilotID(p1)
		c2 := st.CarByPilotID(p2)
		c3 := st.CarByPilotID(p3)
		c1.Q, c1.R, c1.Direction, c1.Gear = 5, -11, 3, 2
		c1.Wear = engine.WearTracks{Suspension: 1, Tires: 2, Spoiler: 1, Brakes: 1}
		c2.Q, c2.R, c2.Direction, c2.Gear = 3, -11, 3, 2
		c2.Wear = engine.WearTracks{Suspension: 2, Tires: 1, Spoiler: 0, Brakes: 2}
		c3.Q, c3.R, c3.Direction, c3.Gear = 5, -9, 3, 2

		// Preview must indicate TriggersRestart=true and CausesAbandonment=false (p1 has ReserveCar=true)
		acts1 := engine.AvailableActions(lt, st, p1)
		foundRestartPreview := false
		for _, a := range acts1 {
			if a.Type == engine.ActionMove && a.Gear != nil && *a.Gear == 2 && !a.UseBrake && a.Direction != nil && *a.Direction == 3 {
				if a.Outcome == engine.OutcomeCollision && a.TriggersRestart && !a.CausesAbandonment {
					foundRestartPreview = true
				}
			}
		}
		if !foundRestartPreview {
			t.Fatal("expected collision preview to set triggersRestart=true, causesAbandonment=false")
		}

		// Execute 1st colliding move -> triggers Nova Largada #1!
		st, evs1, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      intPtr(2),
			Direction: intPtr(3),
		}, rng)
		if err != nil {
			t.Fatalf("1st restart collision failed: %v", err)
		}

		if st.Phase != engine.PhaseStarting || st.Subphase != engine.SubphaseStartRolls {
			t.Fatalf("expected starting/start_rolls after Nova Largada, got %s/%s", st.Phase, st.Subphase)
		}
		if st.RestartCount != 1 || !st.RestartWindowOpen {
			t.Fatalf("expected restartCount=1 restartWindowOpen=true, got count=%d open=%v", st.RestartCount, st.RestartWindowOpen)
		}
		if st.Weather.CurrentWeather != initialWeather || st.Weather.ActiveWeatherPoint != initialWP {
			t.Fatalf("Nova Largada must preserve weather (%s, WP#%d), got (%s, WP#%d)",
				initialWeather, initialWP, st.Weather.CurrentWeather, st.Weather.ActiveWeatherPoint)
		}

		// Verify all 3 cars returned to original grid slots, PM, zeroed wear, preserved tires, p1 lost ReserveCar!
		wantTires := map[string]engine.TireType{p1: engine.TireSlick, p2: engine.TireRain, p3: engine.TireSlick}
		for _, pid := range []string{p1, p2, p3} {
			c := st.CarByPilotID(pid)
			slot := lt.Derived.GridByPosition[c.GridPosition]
			if c.Q != slot.Q || c.R != slot.R || c.Direction != slot.Direction || c.Gear != 0 || c.Status != engine.CarStatusGrid {
				t.Fatalf("car %s not reset to grid slot %d: %+v", pid, c.GridPosition, c)
			}
			if c.Wear != (engine.WearTracks{}) {
				t.Fatalf("car %s wear not zeroed on Nova Largada: %+v", pid, c.Wear)
			}
			if c.TireType != wantTires[pid] {
				t.Fatalf("car %s tire not preserved: got %s want %s", pid, c.TireType, wantTires[pid])
			}
			if pid == p1 && c.ReserveCar {
				t.Fatal("causador p1 must consume ReserveCar on 1st Nova Largada")
			}
			if pid != p1 && !c.ReserveCar {
				t.Fatalf("non-causador %s must keep ReserveCar", pid)
			}
		}

		foundRestartEvt1 := false
		for _, ev := range evs1 {
			if ev.Type == "restart_triggered" && ev.PilotID == p1 && ev.RestartCount == 1 && !ev.CausadorAbandoned {
				foundRestartEvt1 = true
			}
		}
		if !foundRestartEvt1 {
			t.Fatalf("expected restart_triggered event #1, got %+v", evs1)
		}

		// Repeat 2d6 launch rolls for all 3 cars
		launchRNG2 := newScriptedRNG(4, 4, 4, 4, 4, 4)
		for _, pid := range st.TurnOrder {
			st, _, err = engine.ApplyAction(lt, st, pid, engine.ActionInput{Type: engine.ActionRollLaunch}, launchRNG2)
			if err != nil {
				t.Fatalf("2nd launch roll %s: %v", pid, err)
			}
		}

		// Now p1 (ReserveCar == false!) causes a 2nd collision in the restart window -> Abandono imediato + Nova Largada #2 for p2 & p3!
		st.CarByPilotID(p1).Q, st.CarByPilotID(p1).R, st.CarByPilotID(p1).Direction, st.CarByPilotID(p1).Gear = 5, -11, 3, 2
		st.CarByPilotID(p2).Q, st.CarByPilotID(p2).R, st.CarByPilotID(p2).Direction, st.CarByPilotID(p2).Gear = 3, -11, 3, 2

		// Preview MUST warn CausesAbandonment=true for p1 (no reserve car)!
		acts2 := engine.AvailableActions(lt, st, p1)
		foundNoReserveWarn := false
		for _, a := range acts2 {
			if a.Type == engine.ActionMove && a.Gear != nil && *a.Gear == 2 && !a.UseBrake && a.Direction != nil && *a.Direction == 3 {
				if a.TriggersRestart && a.CausesAbandonment {
					foundNoReserveWarn = true
				}
			}
		}
		if !foundNoReserveWarn {
			t.Fatal("expected preview to set triggersRestart=true and causesAbandonment=true when causador has no ReserveCar")
		}

		st, evs2, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      intPtr(2),
			Direction: intPtr(3),
		}, rng)
		if err != nil {
			t.Fatalf("2nd restart collision failed: %v", err)
		}

		if st.RestartCount != 2 || st.RestartWindowOpen {
			t.Fatalf("expected restartCount=2 restartWindowOpen=false, got count=%d open=%v", st.RestartCount, st.RestartWindowOpen)
		}
		if st.CarByPilotID(p1).Status != engine.CarStatusAbandoned || st.CarByPilotID(p1).AbandonOrder != 1 {
			t.Fatalf("reincidente p1 must abandon immediately: %+v", st.CarByPilotID(p1))
		}
		if len(st.TurnOrder) != 2 || st.TurnOrder[0] != p2 || st.TurnOrder[1] != p3 {
			t.Fatalf("remaining TurnOrder must be [p2, p3] leaving p1 grid slot empty, got %v", st.TurnOrder)
		}
		// Verify p2 & p3 returned to their ORIGINAL grid slots #2 and #3!
		for _, pid := range []string{p2, p3} {
			c := st.CarByPilotID(pid)
			slot := lt.Derived.GridByPosition[c.GridPosition]
			if c.Q != slot.Q || c.R != slot.R || c.Gear != 0 || c.Status != engine.CarStatusGrid {
				t.Fatalf("remaining car %s not reset to original grid slot %d: %+v", pid, c.GridPosition, c)
			}
		}
		foundAbandonNoReserve := false
		foundRestartEvt2 := false
		for _, ev := range evs2 {
			if ev.Type == "car_abandoned" && ev.PilotID == p1 && ev.Reason == "no_reserve_car" {
				foundAbandonNoReserve = true
			}
			if ev.Type == "restart_triggered" && ev.PilotID == p1 && ev.RestartCount == 2 && ev.CausadorAbandoned {
				foundRestartEvt2 = true
			}
		}
		if !foundAbandonNoReserve || !foundRestartEvt2 {
			t.Fatalf("expected car_abandoned(no_reserve_car) + restart_triggered(#2), got %+v", evs2)
		}

		// Launch remaining 2 cars for the 3rd time
		launchRNG3 := newScriptedRNG(4, 4, 4, 4)
		for _, pid := range st.TurnOrder {
			st, _, err = engine.ApplyAction(lt, st, pid, engine.ActionInput{Type: engine.ActionRollLaunch}, launchRNG3)
			if err != nil {
				t.Fatalf("3rd launch roll %s: %v", pid, err)
			}
		}

		// Golden #21: 3rd collision after 2 restarts MUST be a normal collision (no 3rd restart)!
		st.CarByPilotID(p2).Q, st.CarByPilotID(p2).R, st.CarByPilotID(p2).Direction, st.CarByPilotID(p2).Gear = 5, -11, 3, 2
		st.CarByPilotID(p3).Q, st.CarByPilotID(p3).R, st.CarByPilotID(p3).Direction, st.CarByPilotID(p3).Gear = 3, -11, 3, 2
		st, evs3, err := engine.ApplyAction(lt, st, p2, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      intPtr(2),
			Direction: intPtr(3),
		}, rng)
		if err != nil {
			t.Fatalf("3rd collision failed: %v", err)
		}
		if st.Phase != engine.PhaseRacing || st.RestartCount != 2 {
			t.Fatalf("Golden #21: 3rd collision must stay in racing with restartCount=2, got phase=%s count=%d", st.Phase, st.RestartCount)
		}
		if st.CarByPilotID(p2).Wear.Suspension != 1 || st.CarByPilotID(p3).Wear.Suspension != 1 {
			t.Fatalf("Golden #21: normal collision penalties must apply, got p2=%+v p3=%+v", st.CarByPilotID(p2).Wear, st.CarByPilotID(p3).Wear)
		}
		for _, ev := range evs3 {
			if ev.Type == "restart_triggered" {
				t.Fatalf("Golden #21: unexpected 3rd restart_triggered event")
			}
		}
	})

	// Cutoff test: Once ANY started car reaches/passes restartCutoffWeatherPoint (point #5 on Interlagos), RestartWindowOpen closes!
	t.Run("reaching restartCutoffWeatherPoint (point 5) permanently closes Nova Largada window", func(t *testing.T) {
		st := setupRacingState(t, lt, 3, defaultTestSettings())
		p1, p2, p3 := st.TurnOrder[0], st.TurnOrder[1], st.TurnOrder[2]
		if !st.RestartWindowOpen {
			t.Fatal("expected RestartWindowOpen=true right after launch")
		}

		// Move p1 onto a hex of Weather Point #5: (-9,-2) via moving from (-9,-4) in dir 1 (2 steps -> (-9,-3), (-9,-2)[WP5])!
		c1 := st.CarByPilotID(p1)
		c1.Q, c1.R, c1.Direction, c1.Gear = -9, -4, 1, 2
		c1.Started = true
		c2 := st.CarByPilotID(p2)
		c3 := st.CarByPilotID(p3)
		c2.Q, c2.R, c2.Direction, c2.Gear = 5, -11, 3, 2
		c3.Q, c3.R, c3.Direction, c3.Gear = 3, -11, 3, 2

		st, _, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      intPtr(2),
			Direction: intPtr(1),
		}, nil)
		if err != nil {
			t.Fatalf("p1 move to WP5 failed: %v", err)
		}
		if st.RestartWindowOpen {
			t.Fatal("RestartWindowOpen must become false once a started car reaches restartCutoffWeatherPoint (point #5)")
		}

		// Now p2 collides with p3 in 2nd gear -> MUST be normal collision (NOT Nova Largada)!
		st, _, err = engine.ApplyAction(lt, st, p2, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      intPtr(2),
			Direction: intPtr(3),
		}, nil)
		if err != nil {
			t.Fatalf("post-cutoff collision failed: %v", err)
		}
		if st.Phase != engine.PhaseRacing || st.RestartCount != 0 {
			t.Fatalf("collision after cutoff point #5 must NOT trigger Nova Largada: phase=%s count=%d", st.Phase, st.RestartCount)
		}
		if st.CarByPilotID(p2).Wear.Suspension != 1 {
			t.Fatalf("expected normal collision wear after cutoff, got %+v", st.CarByPilotID(p2).Wear)
		}
	})

	// Cutoff test: Any car engaging 5th gear closes Nova Largada window!
	t.Run("engaging 5th gear closes Nova Largada window even before point 5", func(t *testing.T) {
		st := setupRacingState(t, lt, 3, defaultTestSettings())
		p1, p2, p3 := st.TurnOrder[0], st.TurnOrder[1], st.TurnOrder[2]
		c1 := st.CarByPilotID(p1)
		c1.Q, c1.R, c1.Direction, c1.Gear = 5, -11, 3, 4 // shifts up to 5th!
		st.CarByPilotID(p2).Q, st.CarByPilotID(p2).R, st.CarByPilotID(p2).Direction, st.CarByPilotID(p2).Gear = 5, -9, 3, 2
		st.CarByPilotID(p3).Q, st.CarByPilotID(p3).R, st.CarByPilotID(p3).Direction, st.CarByPilotID(p3).Gear = 3, -9, 3, 2

		st, _, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      intPtr(5),
			Direction: intPtr(3),
		}, nil)
		if err != nil {
			t.Fatalf("p1 shift to 5th failed: %v", err)
		}
		if st.RestartWindowOpen {
			t.Fatal("RestartWindowOpen must become false once any car engages 5th gear")
		}
		// Now p2 collides with p3 in 2nd gear -> normal collision!
		st, _, err = engine.ApplyAction(lt, st, p2, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      intPtr(2),
			Direction: intPtr(3),
		}, nil)
		if err != nil {
			t.Fatalf("p2 collision failed: %v", err)
		}
		if st.Phase != engine.PhaseRacing || st.RestartCount != 0 {
			t.Fatalf("collision after 5th gear must NOT restart: phase=%s count=%d", st.Phase, st.RestartCount)
		}
	})

	// Race ends automatically when all cars abandon (A-18).
	t.Run("race finishes when last active car abandons from tire wear", func(t *testing.T) {
		st := setupRacingState(t, lt, 1, defaultTestSettings())
		p1 := st.ActivePilotID()
		c1 := st.CarByPilotID(p1)
		c1.Q, c1.R, c1.Direction, c1.Gear = 5, -11, 3, 2
		c1.Wear.Tires = 6 // deliberate brake adds +1 Tires -> 7 -> Abandono -> race_finished!

		st, evs, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      intPtr(2),
			Direction: intPtr(3),
			UseBrake:  true,
		}, nil)
		if err != nil {
			t.Fatalf("brake abandon move failed: %v", err)
		}
		if st.Phase != engine.PhaseFinished {
			t.Fatalf("expected PhaseFinished when sole car abandons, got %s", st.Phase)
		}
		if st.CarByPilotID(p1).Status != engine.CarStatusAbandoned || st.CarByPilotID(p1).Wear.Tires != 7 {
			t.Fatalf("expected sole car abandoned with Tires=7, got %+v", st.CarByPilotID(p1))
		}
		foundFinish := false
		for _, ev := range evs {
			if ev.Type == "race_finished" {
				foundFinish = true
			}
		}
		if !foundFinish {
			t.Fatalf("expected race_finished event when all cars abandon, got %+v", evs)
		}
	})
}

func TestLaunchCollisionAfterTwoRestartsAppliesFullResolution(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "contracts", "track", "valid", "minimal-oval.json"))
	if err != nil {
		t.Fatalf("read minimal-oval.json: %v", err)
	}
	lt, err := track.Parse(raw)
	if err != nil {
		t.Fatalf("parse minimal-oval.json: %v", err)
	}

	makeStartRollsState := func() *engine.RaceState {
		return &engine.RaceState{
			Phase:             engine.PhaseStarting,
			Subphase:          engine.SubphaseStartRolls,
			Round:             0,
			TurnOrder:         []string{"p1", "p2"},
			ActiveIndex:       0,
			RestartCount:      2,
			RestartWindowOpen: false,
			Settings:          defaultTestSettings(),
			Weather: engine.WeatherState{
				InPlayDeck:         []engine.WeatherType{engine.WeatherSun, engine.WeatherRain, engine.WeatherSun, engine.WeatherRain, engine.WeatherSun, engine.WeatherRain, engine.WeatherSun, engine.WeatherRain, engine.WeatherSun, engine.WeatherRain},
				SunCount:           5,
				RainCount:          5,
				CurrentWeather:     engine.WeatherSun,
				ActiveWeatherPoint: 3,
				TriggerLap:         1,
			},
			Cars: []engine.CarState{
				{
					PilotID: "p1", Name: "Pole", Color: "yellow", GridPosition: 1,
					Q: 4, R: 0, Direction: 0, Gear: 0, Status: engine.CarStatusGrid,
					TireType: engine.TireSlick, ReserveCar: true, MaxSectorReached: -1,
				},
				{
					PilotID: "p2", Name: "P2", Color: "red", GridPosition: 2,
					Q: 3, R: 0, Direction: 0, Gear: 0, Status: engine.CarStatusGrid,
					TireType: engine.TireSlick, ReserveCar: true, MaxSectorReached: -1,
				},
			},
		}
	}

	t.Run("applies causador and target wear, target gear 1, and emits collision event", func(t *testing.T) {
		st := makeStartRollsState()
		// P1 rolls 2+2=4 (<=5 -> stays at (4,0) in PM)
		st, _, err := engine.ApplyAction(lt, st, "p1", engine.ActionInput{Type: engine.ActionRollLaunch}, newScriptedRNG(1, 1))
		if err != nil {
			t.Fatalf("p1 roll_launch: %v", err)
		}
		// P2 rolls 4+3=7 (>5 -> attempts (3,0)->(4,0), collides with P1 after 2 restarts)
		st, evs, err := engine.ApplyAction(lt, st, "p2", engine.ActionInput{Type: engine.ActionRollLaunch}, newScriptedRNG(3, 2))
		if err != nil {
			t.Fatalf("p2 roll_launch: %v", err)
		}

		c1 := st.CarByPilotID("p1")
		c2 := st.CarByPilotID("p2")
		if c2.Q != 3 || c2.R != 0 || c2.Gear != 0 {
			t.Fatalf("causador p2 must stay at (3,0) in PM, got (%d,%d) gear=%d", c2.Q, c2.R, c2.Gear)
		}
		wantCausadorWear := engine.WearTracks{Suspension: 1, Tires: 1, Spoiler: 1, Brakes: 1}
		if c2.Wear != wantCausadorWear {
			t.Fatalf("causador p2 wear: got %+v, want %+v", c2.Wear, wantCausadorWear)
		}
		if c1.Gear != 1 {
			t.Fatalf("victim p1 must shift to 1st gear, got %d", c1.Gear)
		}
		wantTargetWear := engine.WearTracks{Suspension: 1, Tires: 0, Spoiler: 1, Brakes: 0}
		if c1.Wear != wantTargetWear {
			t.Fatalf("victim p1 wear: got %+v, want %+v", c1.Wear, wantTargetWear)
		}

		var collEvt *engine.Event
		for i := range evs {
			if evs[i].Type == "collision" {
				collEvt = &evs[i]
				break
			}
		}
		if collEvt == nil {
			t.Fatalf("expected collision event, got %+v", evs)
		}
		if collEvt.PilotID != "p2" || collEvt.TargetPilotID != "p1" || collEvt.TriggeredRestart || collEvt.HighSpeed {
			t.Fatalf("unexpected collision event fields: %+v", collEvt)
		}
		if collEvt.WearDelta == nil || collEvt.TargetWearDelta == nil {
			t.Fatalf("expected wear deltas on collision event: %+v", collEvt)
		}
		if st.Phase != engine.PhaseRacing || st.Round != 1 || st.ActivePilotID() != "p1" {
			t.Fatalf("expected transition to racing round 1 active=p1, got phase=%s round=%d active=%s", st.Phase, st.Round, st.ActivePilotID())
		}
	})

	t.Run("wear-induced abandonment during launch collision emits car_abandoned and advances cleanly", func(t *testing.T) {
		st := makeStartRollsState()
		// Seed prior wear so collision (+1 Susp) triggers abandonment for victim p1.
		st.Cars[0].Wear.Suspension = 9
		st, _, err := engine.ApplyAction(lt, st, "p1", engine.ActionInput{Type: engine.ActionRollLaunch}, newScriptedRNG(1, 1))
		if err != nil {
			t.Fatalf("p1 roll_launch: %v", err)
		}
		st, evs, err := engine.ApplyAction(lt, st, "p2", engine.ActionInput{Type: engine.ActionRollLaunch}, newScriptedRNG(3, 2))
		if err != nil {
			t.Fatalf("p2 roll_launch: %v", err)
		}
		if st.CarByPilotID("p1").Status != engine.CarStatusAbandoned {
			t.Fatalf("expected p1 abandoned on Suspension=10, got %+v", st.CarByPilotID("p1"))
		}
		foundAbandon := false
		for _, ev := range evs {
			if ev.Type == "car_abandoned" && ev.PilotID == "p1" && ev.Reason == "suspension" {
				foundAbandon = true
			}
		}
		if !foundAbandon {
			t.Fatalf("expected car_abandoned event for p1, got %+v", evs)
		}
		if st.Phase != engine.PhaseRacing || st.ActivePilotID() != "p2" {
			t.Fatalf("expected racing active=p2 after p1 abandoned, got phase=%s active=%s", st.Phase, st.ActivePilotID())
		}
	})
}

func TestApplyManualAbandon(t *testing.T) {
	lt := mustLoadInterlagos(t)

	t.Run("during tire_selection last pilot triggers weather_routine and moves to start_rolls", func(t *testing.T) {
		rng := engine.NewSeededRNG(42)
		st, _, err := engine.NewRace(lt, defaultPilots(2), defaultTestSettings(), rng)
		if err != nil {
			t.Fatalf("NewRace: %v", err)
		}
		first := st.ActivePilotID()
		st, _, err = engine.ApplyAction(lt, st, first, engine.ActionInput{
			Type:     engine.ActionChooseTire,
			TireType: engine.TireSlick,
		}, rng)
		if err != nil {
			t.Fatalf("choose_tire: %v", err)
		}
		second := st.ActivePilotID()
		next, evs, err := engine.ApplyManualAbandon(lt, st, second, rng)
		if err != nil {
			t.Fatalf("ApplyManualAbandon: %v", err)
		}
		if next.Subphase != engine.SubphaseStartRolls || next.ActivePilotID() != first {
			t.Fatalf("expected start_rolls active=%s, got subphase=%s active=%s", first, next.Subphase, next.ActivePilotID())
		}
		if next.CarByPilotID(second).Status != engine.CarStatusAbandoned {
			t.Fatalf("expected %s abandoned", second)
		}
		hasAbandon, hasWeather := false, false
		for _, ev := range evs {
			if ev.Type == "pilot_abandoned" && ev.PilotID == second && ev.Reason == "manual" {
				hasAbandon = true
			}
			if ev.Type == "weather_routine" && ev.Initial {
				hasWeather = true
			}
		}
		if !hasAbandon || !hasWeather {
			t.Fatalf("expected pilot_abandoned + initial weather_routine, got %+v", evs)
		}
	})

	t.Run("during racing active car advances turn and last car finishes race", func(t *testing.T) {
		st := setupRacingState(t, lt, 2, defaultTestSettings())
		p1, p2 := st.TurnOrder[0], st.TurnOrder[1]
		next, evs, err := engine.ApplyManualAbandon(lt, st, p1, engine.NewSeededRNG(7))
		if err != nil {
			t.Fatalf("ApplyManualAbandon p1: %v", err)
		}
		if next.Phase != engine.PhaseRacing || next.ActivePilotID() != p2 {
			t.Fatalf("expected active=%s in racing, got phase=%s active=%s", p2, next.Phase, next.ActivePilotID())
		}
		if len(evs) != 1 || evs[0].Type != "pilot_abandoned" {
			t.Fatalf("expected single pilot_abandoned event, got %+v", evs)
		}

		final, evs2, err := engine.ApplyManualAbandon(lt, next, p2, engine.NewSeededRNG(7))
		if err != nil {
			t.Fatalf("ApplyManualAbandon p2: %v", err)
		}
		if final.Phase != engine.PhaseFinished || final.FinishReason != "all_abandoned" {
			t.Fatalf("expected finished with all_abandoned, got phase=%s reason=%q", final.Phase, final.FinishReason)
		}
		if len(evs2) != 2 || evs2[1].Type != "race_finished" {
			t.Fatalf("expected pilot_abandoned + race_finished, got %+v", evs2)
		}
	})
}

func TestGravelHexStateViewEntryAndCleanup(t *testing.T) {
	lt := mustLoadInterlagos(t)

	t.Run("external Brita sets GravelHex in state, clone, and view and keeps (q,r) at exitHex", func(t *testing.T) {
		st := setupRacingState(t, lt, 1, defaultTestSettings())
		p1 := st.ActivePilotID()
		c1 := st.CarByPilotID(p1)
		c1.Q, c1.R, c1.Direction, c1.Gear = 5, -11, 4, 2 // (5,-11) + dir 4 (0,-1) = (5,-12) off-track

		next, _, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      intPtr(2),
			Direction: intPtr(4),
		}, nil)
		if err != nil {
			t.Fatalf("external gravel move: %v", err)
		}
		wantExit := track.HexCoord{Q: 5, R: -11}
		wantGravel := track.HexCoord{Q: 5, R: -12}

		cg := next.CarByPilotID(p1)
		if cg.Q != wantExit.Q || cg.R != wantExit.R {
			t.Fatalf("expected (q,r) to remain at exitHex %+v, got (%d,%d)", wantExit, cg.Q, cg.R)
		}
		if cg.GravelHex == nil || *cg.GravelHex != wantGravel {
			t.Fatalf("expected GravelHex=%+v, got %+v", wantGravel, cg.GravelHex)
		}

		// Clone deep-copies GravelHex
		cloned := next.Clone()
		*cloned.CarByPilotID(p1).GravelHex = track.HexCoord{Q: 99, R: 99}
		if *next.CarByPilotID(p1).GravelHex != wantGravel {
			t.Fatalf("Clone must deep-copy GravelHex")
		}

		// BuildView projects GravelHex and GravelExitHex independently
		view := engine.BuildView(lt, next)
		cv := view.Cars[0]
		if cv.GravelExitHex == nil || *cv.GravelExitHex != wantExit {
			t.Fatalf("view GravelExitHex mismatch: got %+v want %+v", cv.GravelExitHex, wantExit)
		}
		if cv.GravelHex == nil || *cv.GravelHex != wantGravel {
			t.Fatalf("view GravelHex mismatch: got %+v want %+v", cv.GravelHex, wantGravel)
		}

		// Return clears GravelHex
		afterRet, _, err := engine.ApplyAction(lt, next, p1, engine.ActionInput{
			Type:     engine.ActionGravelReturn,
			ActionID: "gravel-return-self",
		}, nil)
		if err != nil {
			t.Fatalf("gravel_return: %v", err)
		}
		if afterRet.CarByPilotID(p1).GravelHex != nil {
			t.Fatalf("GravelHex must be cleared after gravel_return")
		}
	})

	t.Run("internal Muro keeps GravelHex nil and keeps (q,r) at exitHex", func(t *testing.T) {
		ltBarrier := withInternalBarrier(t, lt, track.HexCoord{Q: 5, R: -9}, track.HexCoord{Q: 5, R: -8})
		st := setupRacingState(t, ltBarrier, 1, defaultTestSettings())
		p1 := st.ActivePilotID()
		c1 := st.CarByPilotID(p1)
		c1.Q, c1.R, c1.Direction, c1.Gear = 5, -9, 1, 2 // (5,-9)->(5,-8) is an internal Muro between playable cells

		next, _, err := engine.ApplyAction(ltBarrier, st, p1, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      intPtr(2),
			Direction: intPtr(1),
		}, nil)
		if err != nil {
			t.Fatalf("internal muro move: %v", err)
		}
		cg := next.CarByPilotID(p1)
		if cg.Q != 5 || cg.R != -9 {
			t.Fatalf("expected (q,r)=(5,-9), got (%d,%d)", cg.Q, cg.R)
		}
		if cg.GravelHex != nil {
			t.Fatalf("expected GravelHex nil on internal Muro hit, got %+v", cg.GravelHex)
		}
		view := engine.BuildView(ltBarrier, next)
		if view.Cars[0].GravelHex != nil {
			t.Fatalf("expected view GravelHex nil on internal Muro hit, got %+v", view.Cars[0].GravelHex)
		}
	})

	t.Run("abandonCar and ApplyManualAbandon clear GravelHex", func(t *testing.T) {
		st := setupRacingState(t, lt, 2, defaultTestSettings())
		p1 := st.ActivePilotID()
		c1 := st.CarByPilotID(p1)
		c1.Q, c1.R, c1.Direction, c1.Gear = 5, -11, 4, 2
		c1.Wear.Suspension = 9 // +1 from low-speed gravel => 10 (Abandono)

		next, _, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      intPtr(2),
			Direction: intPtr(4),
		}, nil)
		if err != nil {
			t.Fatalf("fatal gravel move: %v", err)
		}
		if next.CarByPilotID(p1).Status != engine.CarStatusAbandoned || next.CarByPilotID(p1).GravelHex != nil {
			t.Fatalf("abandonCar must clear GravelHex, got %+v", next.CarByPilotID(p1))
		}

		// Manual abandon while in gravel
		st2 := setupRacingState(t, lt, 2, defaultTestSettings())
		p1b := st2.ActivePilotID()
		c1b := st2.CarByPilotID(p1b)
		c1b.Q, c1b.R, c1b.Direction, c1b.Gear = 5, -11, 4, 2
		inGravel, _, err := engine.ApplyAction(lt, st2, p1b, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      intPtr(2),
			Direction: intPtr(4),
		}, nil)
		if err != nil {
			t.Fatalf("gravel move: %v", err)
		}
		if inGravel.CarByPilotID(p1b).GravelHex == nil {
			t.Fatal("expected GravelHex to be set before manual abandon")
		}
		abandoned, _, err := engine.ApplyManualAbandon(lt, inGravel, p1b, engine.NewSeededRNG(1))
		if err != nil {
			t.Fatalf("ApplyManualAbandon: %v", err)
		}
		if abandoned.CarByPilotID(p1b).GravelHex != nil {
			t.Fatalf("ApplyManualAbandon must clear GravelHex")
		}
	})

	t.Run("executeNovaLargada clears GravelHex on surviving cars", func(t *testing.T) {
		gHex := track.HexCoord{Q: 5, R: -12}
		eHex := track.HexCoord{Q: 5, R: -11}
		gDir := 4
		st3 := setupRacingState(t, lt, 3, defaultTestSettings())
		st3.RestartWindowOpen = true
		q1, q2, q3 := st3.TurnOrder[0], st3.TurnOrder[1], st3.TurnOrder[2]
		a1, a2, a3 := st3.CarByPilotID(q1), st3.CarByPilotID(q2), st3.CarByPilotID(q3)
		a1.Q, a1.R, a1.Direction, a1.Gear = 5, -11, 3, 2
		a3.Q, a3.R, a3.Direction, a3.Gear = 4, -11, 3, 1
		a2.Status = engine.CarStatusGravel
		a2.Gear = 0
		a2.Q, a2.R = eHex.Q, eHex.R
		a2.GravelExitHex = &eHex
		a2.GravelHex = &gHex
		a2.GravelDir = &gDir
		afterRestart, _, err := engine.ApplyAction(lt, st3, q1, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      intPtr(2),
			Direction: intPtr(3),
		}, nil)
		if err != nil {
			t.Fatalf("collision triggering Nova Largada: %v", err)
		}
		if afterRestart.RestartCount != 1 {
			t.Fatalf("expected Nova Largada (restartCount=1), got %d", afterRestart.RestartCount)
		}
		if afterRestart.CarByPilotID(q2).GravelHex != nil {
			t.Fatalf("executeNovaLargada must clear GravelHex on surviving cars")
		}
	})
}

func mustParseSyntheticTrack(t *testing.T, def track.Definition) *track.LoadedTrack {
	t.Helper()
	raw, err := json.Marshal(def)
	if err != nil {
		t.Fatalf("marshal synthetic track: %v", err)
	}
	lt, err := track.Parse(raw)
	if err != nil {
		t.Fatalf("parse synthetic track %s: %v", def.ID, err)
	}
	return lt
}

func sortedHexes(hexes []track.HexCoord) []track.HexCoord {
	cp := append([]track.HexCoord(nil), hexes...)
	sort.Slice(cp, func(i, j int) bool {
		if cp[i].Q != cp[j].Q {
			return cp[i].Q < cp[j].Q
		}
		return cp[i].R < cp[j].R
	})
	return cp
}

func actionDestinations(acts []engine.AvailableAction) []track.HexCoord {
	out := make([]track.HexCoord, 0, len(acts))
	for _, a := range acts {
		if a.Type == engine.ActionGravelReturn && a.Destination != nil {
			out = append(out, *a.Destination)
		}
	}
	return sortedHexes(out)
}

func TestGravelReturnContiguousGeometryAndCoexistence(t *testing.T) {
	// Synthetic U-turn loop: top straight r=0 (0..5), bottom straight r=2 (0..5),
	// separated by a 1-hex Brita strip on r=1 (cells (1,1),(2,1),(3,1),(4,1) are NOT playable).
	// Also includes a second-row shoulder hex (3,-1) above (2,0) & (3,0)? Wait:
	// From (2,0) going dir 4 (0,-1) -> gravelHex (2,-1).
	// Neighbors of (2,-1) are (3,-1), (2,0), (1,0), (1,-1), (2,-2), (3,-2).
	// If (3,-1) is playable, then for exitHex=(2,0) & gravelHex=(2,-1):
	// contiguous intersection = {(1,0), (2,0), (3,-1)} (at most 3 hexes),
	// while (3,0) is adjacent to exitHex=(2,0) but NOT adjacent to gravelHex=(2,-1)!
	makeUTurnTrack := func(t *testing.T, extraCells []track.Cell, extraBarriers []track.UndirectedEdge) *track.LoadedTrack {
		t.Helper()
		cells := []track.Cell{
			{Q: 0, R: 0, Surface: "track"},
			{Q: 1, R: 0, Surface: "track"},
			{Q: 2, R: 0, Surface: "track"},
			{Q: 3, R: 0, Surface: "track"},
			{Q: 4, R: 0, Surface: "track"},
			{Q: 5, R: 0, Surface: "track"},
			{Q: 5, R: 1, Surface: "track"},
			{Q: 5, R: 2, Surface: "track"},
			{Q: 4, R: 2, Surface: "track"},
			{Q: 3, R: 2, Surface: "track"},
			{Q: 2, R: 2, Surface: "track"},
			{Q: 1, R: 2, Surface: "track"},
			{Q: 0, R: 2, Surface: "track"},
			{Q: 0, R: 1, Surface: "track"},
			// Pit lane along r=3 (separate from finish edge (4,0)->(5,0))
			{Q: 2, R: 3, Surface: "pit"},
			{Q: 3, R: 3, Surface: "pit"},
			{Q: 4, R: 3, Surface: "pit"},
		}
		cells = append(cells, extraCells...)
		barriers := []track.UndirectedEdge{
			{A: track.HexCoord{Q: 2, R: 3}, B: track.HexCoord{Q: 3, R: 2}},
			{A: track.HexCoord{Q: 3, R: 3}, B: track.HexCoord{Q: 3, R: 2}},
			{A: track.HexCoord{Q: 3, R: 3}, B: track.HexCoord{Q: 4, R: 2}},
			{A: track.HexCoord{Q: 4, R: 3}, B: track.HexCoord{Q: 4, R: 2}},
		}
		barriers = append(barriers, extraBarriers...)
		def := track.Definition{
			SchemaVersion:             1,
			ID:                        "synthetic-uturn",
			Name:                      "Synthetic U-Turn",
			Version:                   "1.0.0",
			Orientation:               "flat-top",
			DefaultLaps:               3,
			RestartCutoffWeatherPoint: 2,
			Cells:                     cells,
			Barriers:                  barriers,
			FinishEdges:               []track.DirectedEdge{{From: track.HexCoord{Q: 4, R: 0}, To: track.HexCoord{Q: 5, R: 0}}},
			Grid: []track.GridSlot{
				{Position: 1, Q: 4, R: 0, Direction: 0},
				{Position: 2, Q: 3, R: 0, Direction: 0},
				{Position: 3, Q: 2, R: 0, Direction: 0},
				{Position: 4, Q: 1, R: 0, Direction: 0},
				{Position: 5, Q: 0, R: 0, Direction: 0},
				{Position: 6, Q: 0, R: 1, Direction: 5},
			},
			WeatherPoints: []track.WeatherPoint{
				{Number: 1, Hexes: []track.HexCoord{{Q: 5, R: 1}}},
				{Number: 2, Hexes: []track.HexCoord{{Q: 4, R: 2}}},
				{Number: 3, Hexes: []track.HexCoord{{Q: 2, R: 2}}},
				{Number: 4, Hexes: []track.HexCoord{{Q: 0, R: 2}}},
				{Number: 5, Hexes: []track.HexCoord{{Q: 0, R: 0}}},
				{Number: 6, Hexes: []track.HexCoord{{Q: 2, R: 0}}},
			},
		}
		return mustParseSyntheticTrack(t, def)
	}

	t.Run("U-turn separated by 1 hex of Brita cannot jump to opposite leg", func(t *testing.T) {
		lt := makeUTurnTrack(t, nil, nil)
		st := setupRacingState(t, lt, 1, defaultTestSettings())
		p1 := st.ActivePilotID()
		c1 := st.CarByPilotID(p1)
		c1.Q, c1.R, c1.Direction, c1.Gear = 2, 0, 1, 2 // dir 1 -> gravelHex (2,1) between r=0 and r=2

		next, _, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      intPtr(2),
			Direction: intPtr(1),
		}, nil)
		if err != nil {
			t.Fatalf("gravel move: %v", err)
		}
		got := actionDestinations(engine.AvailableActions(lt, next, p1))
		// (2,1) is adjacent to (2,0), (3,0), (2,2), (1,2). Intersection with {(2,0)} U neighbors((2,0)) is ONLY {(2,0), (3,0)}.
		want := sortedHexes([]track.HexCoord{{Q: 2, R: 0}, {Q: 3, R: 0}})
		if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
			t.Fatalf("U-turn return destinations: got %+v, want %+v", got, want)
		}
	})

	t.Run("3-hex contiguous intersection and Muro blocking", func(t *testing.T) {
		// Add playable cell (3,-1) adjacent to (2,0), (3,0), and gravelHex (2,-1).
		ltOpen := makeUTurnTrack(t, []track.Cell{{Q: 3, R: -1, Surface: "track"}}, nil)
		st := setupRacingState(t, ltOpen, 1, defaultTestSettings())
		p1 := st.ActivePilotID()
		c1 := st.CarByPilotID(p1)
		exitHex := track.HexCoord{Q: 2, R: 0}
		gravelHex := track.HexCoord{Q: 2, R: -1}
		gDir := 4
		c1.Q, c1.R, c1.Direction, c1.Gear = exitHex.Q, exitHex.R, gDir, 0
		c1.Status = engine.CarStatusGravel
		c1.GravelExitHex = &exitHex
		c1.GravelHex = &gravelHex
		c1.GravelDir = &gDir

		gotOpen := actionDestinations(engine.AvailableActions(ltOpen, st, p1))
		wantOpen := sortedHexes([]track.HexCoord{{Q: 1, R: 0}, {Q: 2, R: 0}, {Q: 3, R: -1}})
		if len(gotOpen) != len(wantOpen) {
			t.Fatalf("3-hex open destinations: got %+v, want %+v", gotOpen, wantOpen)
		}
		for i := range wantOpen {
			if gotOpen[i] != wantOpen[i] {
				t.Fatalf("3-hex open destinations[%d]: got %+v, want %+v", i, gotOpen, wantOpen)
			}
		}

		// Now add Muro between exitHex (2,0) and (3,-1) — (3,-1) must be blocked!
		ltMuro := makeUTurnTrack(
			t,
			[]track.Cell{{Q: 3, R: -1, Surface: "track"}},
			[]track.UndirectedEdge{{A: track.HexCoord{Q: 2, R: 0}, B: track.HexCoord{Q: 3, R: -1}}},
		)
		gotMuro := actionDestinations(engine.AvailableActions(ltMuro, st, p1))
		wantMuro := sortedHexes([]track.HexCoord{{Q: 1, R: 0}, {Q: 2, R: 0}})
		if len(gotMuro) != len(wantMuro) || gotMuro[0] != wantMuro[0] || gotMuro[1] != wantMuro[1] {
			t.Fatalf("Muro-blocked destinations: got %+v, want %+v", gotMuro, wantMuro)
		}

		// Internal Muro hit (GravelHex == nil) must offer exitHex and ALL free non-barrier neighbors including (3,0)!
		stInternal := st.Clone()
		stInternal.CarByPilotID(p1).GravelHex = nil
		gotInternal := actionDestinations(engine.AvailableActions(ltMuro, stInternal, p1))
		wantInternal := sortedHexes([]track.HexCoord{{Q: 1, R: 0}, {Q: 2, R: 0}, {Q: 3, R: 0}})
		if len(gotInternal) != len(wantInternal) {
			t.Fatalf("internal Muro destinations: got %+v, want %+v", gotInternal, wantInternal)
		}
		for i := range wantInternal {
			if gotInternal[i] != wantInternal[i] {
				t.Fatalf("internal Muro destinations[%d]: got %+v, want %+v", i, gotInternal, wantInternal)
			}
		}

		// A-16 total block when all 3 valid external Brita return hexes are occupied even though (3,0) is free!
		stBlock := setupRacingState(t, ltOpen, 4, defaultTestSettings())
		bp1 := stBlock.TurnOrder[0]
		bc1 := stBlock.CarByPilotID(bp1)
		bc1.Q, bc1.R, bc1.Direction, bc1.Gear = exitHex.Q, exitHex.R, gDir, 0
		bc1.Status = engine.CarStatusGravel
		bc1.GravelExitHex = &exitHex
		bc1.GravelHex = &gravelHex
		bc1.GravelDir = &gDir
		for i, h := range wantOpen {
			other := stBlock.CarByPilotID(stBlock.TurnOrder[i+1])
			other.Q, other.R = h.Q, h.R
			other.Status = engine.CarStatusRacing
		}
		blockActs := engine.AvailableActions(ltOpen, stBlock, bp1)
		if len(blockActs) != 1 || blockActs[0].Type != engine.ActionStayStopped {
			t.Fatalf("A-16: expected stay_stopped when all 3 contiguous hexes are occupied (even with (3,0) free), got %+v", blockActs)
		}
	})

	t.Run("two cars exiting to same gravelHex coexist and do not block exitHex", func(t *testing.T) {
		lt := makeUTurnTrack(t, nil, nil)
		st := setupRacingState(t, lt, 3, defaultTestSettings())
		p1, p2, p3 := st.TurnOrder[0], st.TurnOrder[1], st.TurnOrder[2]
		c1, c2, c3 := st.CarByPilotID(p1), st.CarByPilotID(p2), st.CarByPilotID(p3)
		c1.Q, c1.R, c1.Direction, c1.Gear = 2, 0, 1, 1
		c2.Q, c2.R, c2.Direction, c2.Gear = 1, 0, 0, 2
		c3.Q, c3.R, c3.Direction, c3.Gear = 0, 0, 0, 3

		// p1 exits (2,0) dir 1 -> gravelHex (2,1)
		st, _, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{Type: engine.ActionMove, Gear: intPtr(1), Direction: intPtr(1)}, nil)
		if err != nil {
			t.Fatalf("p1 gravel exit: %v", err)
		}
		// p2 passes onto (2,0) — NOT blocked by p1!
		st, _, err = engine.ApplyAction(lt, st, p2, engine.ActionInput{Type: engine.ActionMove, Gear: intPtr(1), Direction: intPtr(0)}, nil)
		if err != nil {
			t.Fatalf("p2 move onto exitHex (2,0): %v", err)
		}
		if st.CarByPilotID(p2).Q != 2 || st.CarByPilotID(p2).R != 0 || st.CarByPilotID(p2).Status != engine.CarStatusRacing {
			t.Fatalf("p2 should occupy (2,0) cleanly, got %+v", st.CarByPilotID(p2))
		}
		// Simulate p3 passing through (2,0) on its turn while p1 is in gravelHex (2,1)
		st.CarByPilotID(p2).Q, st.CarByPilotID(p2).R = 4, 0
		st.CarByPilotID(p3).Q, st.CarByPilotID(p3).R = 1, 0
		st.CarByPilotID(p3).Direction, st.CarByPilotID(p3).Gear = 0, 2
		st, _, err = engine.ApplyAction(lt, st, p3, engine.ActionInput{Type: engine.ActionMove, Gear: intPtr(2), Direction: intPtr(0)}, nil)
		if err != nil {
			t.Fatalf("p3 passing through exitHex (2,0): %v", err)
		}
		if st.CarByPilotID(p3).Q != 3 || st.CarByPilotID(p3).R != 0 {
			t.Fatalf("p3 should pass cleanly through exitHex (2,0) to (3,0), got (%d,%d)", st.CarByPilotID(p3).Q, st.CarByPilotID(p3).R)
		}
		// Place p2 back at (2,0) facing dir 1 and exit to the SAME gravelHex (2,1)
		st.ActiveIndex = 1
		st.CarByPilotID(p2).Q, st.CarByPilotID(p2).R = 2, 0
		st.CarByPilotID(p2).Direction, st.CarByPilotID(p2).Gear = 1, 1
		st, _, err = engine.ApplyAction(lt, st, p2, engine.ActionInput{Type: engine.ActionMove, Gear: intPtr(1), Direction: intPtr(1)}, nil)
		if err != nil {
			t.Fatalf("p2 second gravel exit into same gravelHex: %v", err)
		}
		wantG := track.HexCoord{Q: 2, R: 1}
		if *st.CarByPilotID(p1).GravelHex != wantG || *st.CarByPilotID(p2).GravelHex != wantG {
			t.Fatalf("both cars should coexist at gravelHex %+v", wantG)
		}
		// p3 can still pass freely through (2,0) while BOTH p1 and p2 are in gravelHex (2,1)
		st.ActiveIndex = 2
		st.CarByPilotID(p3).Q, st.CarByPilotID(p3).R = 1, 0
		st.CarByPilotID(p3).Direction, st.CarByPilotID(p3).Gear = 0, 2
		st, _, err = engine.ApplyAction(lt, st, p3, engine.ActionInput{Type: engine.ActionMove, Gear: intPtr(2), Direction: intPtr(0)}, nil)
		if err != nil {
			t.Fatalf("p3 passing through (2,0) with 2 cars in gravelHex: %v", err)
		}
		if st.CarByPilotID(p3).Q != 3 || st.CarByPilotID(p3).R != 0 {
			t.Fatalf("p3 should pass cleanly through (2,0), got (%d,%d)", st.CarByPilotID(p3).Q, st.CarByPilotID(p3).R)
		}
	})
}

func TestGravelReturnAutoOrientationFinishOilPitAndWeather(t *testing.T) {
	makeTrack := func(t *testing.T, oilAt track.HexCoord, hasOil bool) *track.LoadedTrack {
		t.Helper()
		cells := []track.Cell{
			{Q: 0, R: 0, Surface: "track"},
			{Q: 1, R: 0, Surface: "track"},
			{Q: 2, R: 0, Surface: "track"},
			{Q: 3, R: 0, Surface: "track"},
			{Q: 4, R: 0, Surface: "track"},
			{Q: 5, R: 0, Surface: "track", Oil: hasOil && oilAt == (track.HexCoord{Q: 5, R: 0})},
			{Q: 5, R: 1, Surface: "track"},
			{Q: 5, R: 2, Surface: "track"},
			{Q: 4, R: 2, Surface: "track"},
			{Q: 3, R: 2, Surface: "track"},
			{Q: 2, R: 2, Surface: "track"},
			{Q: 1, R: 2, Surface: "track"},
			{Q: 0, R: 2, Surface: "track"},
			{Q: 0, R: 1, Surface: "track"},
			{Q: 2, R: 3, Surface: "pit"},
			{Q: 3, R: 3, Surface: "pit"},
			{Q: 4, R: 3, Surface: "pit"},
		}
		barriers := []track.UndirectedEdge{
			{A: track.HexCoord{Q: 2, R: 3}, B: track.HexCoord{Q: 3, R: 2}},
			{A: track.HexCoord{Q: 3, R: 3}, B: track.HexCoord{Q: 3, R: 2}},
			{A: track.HexCoord{Q: 3, R: 3}, B: track.HexCoord{Q: 4, R: 2}},
			{A: track.HexCoord{Q: 4, R: 3}, B: track.HexCoord{Q: 4, R: 2}},
		}
		def := track.Definition{
			SchemaVersion:             1,
			ID:                        "synthetic-gravel-rules",
			Name:                      "Synthetic Gravel Rules",
			Version:                   "1.0.0",
			Orientation:               "flat-top",
			DefaultLaps:               3,
			RestartCutoffWeatherPoint: 2,
			Cells:                     cells,
			Barriers:                  barriers,
			FinishEdges:               []track.DirectedEdge{{From: track.HexCoord{Q: 4, R: 0}, To: track.HexCoord{Q: 5, R: 0}}},
			Grid: []track.GridSlot{
				{Position: 1, Q: 4, R: 0, Direction: 0},
				{Position: 2, Q: 3, R: 0, Direction: 0},
				{Position: 3, Q: 2, R: 0, Direction: 0},
				{Position: 4, Q: 1, R: 0, Direction: 0},
				{Position: 5, Q: 0, R: 0, Direction: 0},
				{Position: 6, Q: 0, R: 1, Direction: 5},
			},
			WeatherPoints: []track.WeatherPoint{
				{Number: 1, Hexes: []track.HexCoord{{Q: 5, R: 0}}},
				{Number: 2, Hexes: []track.HexCoord{{Q: 5, R: 2}}},
				{Number: 3, Hexes: []track.HexCoord{{Q: 3, R: 2}}},
				{Number: 4, Hexes: []track.HexCoord{{Q: 1, R: 2}}},
				{Number: 5, Hexes: []track.HexCoord{{Q: 0, R: 1}}},
				{Number: 6, Hexes: []track.HexCoord{{Q: 2, R: 0}}},
			},
		}
		return mustParseSyntheticTrack(t, def)
	}

	findReturnTo := func(acts []engine.AvailableAction, dest track.HexCoord) *engine.AvailableAction {
		for i := range acts {
			if acts[i].Type == engine.ActionGravelReturn && acts[i].Destination != nil && *acts[i].Destination == dest {
				return &acts[i]
			}
		}
		return nil
	}

	t.Run("auto-orientation aligns forward along track (including across finish edge) for both exitHex and neighbor", func(t *testing.T) {
		lt := makeTrack(t, track.HexCoord{}, false)
		settings := defaultTestSettings()
		settings.TotalLaps = 3
		st := setupRacingState(t, lt, 1, settings)
		p1 := st.ActivePilotID()
		c1 := st.CarByPilotID(p1)

		// Put car in gravel at exitHex (4,0) facing dir 3 (backwards / contramão!), gravelHex (4,1)
		exitHex := track.HexCoord{Q: 4, R: 0}
		gravelHex := track.HexCoord{Q: 4, R: 1}
		gDir := 1
		c1.Q, c1.R, c1.Direction, c1.Gear = exitHex.Q, exitHex.R, 3, 0
		c1.Status = engine.CarStatusGravel
		c1.GravelExitHex = &exitHex
		c1.GravelHex = &gravelHex
		c1.GravelDir = &gDir
		c1.Started = true
		c1.Lap = 0
		c1.MaxSectorReached = int(track.Sector2)

		acts := engine.AvailableActions(lt, st, p1)
		selfAct := findReturnTo(acts, exitHex)
		if selfAct == nil {
			t.Fatalf("expected return action to exitHex %+v, got %+v", exitHex, acts)
		}
		// From (4,0), forward is dir 0 across finish edge to (5,0) — NOT backwards dir 3!
		if selfAct.Direction == nil || *selfAct.Direction != 0 {
			t.Fatalf("self return should orient dir 0 (forward across finish edge), got %v", selfAct.Direction)
		}

		// Neighbor (5,0): forward is dir 1 toward (5,1) — NOT dir 3 back across finish edge!
		dest := track.HexCoord{Q: 5, R: 0}
		nbAct := findReturnTo(acts, dest)
		if nbAct == nil {
			t.Fatalf("expected return action to neighbor %+v, got %+v", dest, acts)
		}
		if nbAct.Direction == nil || *nbAct.Direction != 1 {
			t.Fatalf("neighbor (5,0) return should orient dir 1 (toward (5,1)), got %v", nbAct.Direction)
		}
	})

	t.Run("finish line crossing on gravel return: intermediate lap (+1 tire), final lap (0 tire), and fatal tire abandonment", func(t *testing.T) {
		lt := makeTrack(t, track.HexCoord{}, false)
		settings := defaultTestSettings()
		settings.TotalLaps = 3
		exitHex := track.HexCoord{Q: 4, R: 0}
		gravelHex := track.HexCoord{Q: 4, R: 1}
		dest := track.HexCoord{Q: 5, R: 0}
		gDir := 1

		// 1. Intermediate lap
		st := setupRacingState(t, lt, 1, settings)
		p1 := st.ActivePilotID()
		c1 := st.CarByPilotID(p1)
		c1.Q, c1.R, c1.Direction, c1.Gear = exitHex.Q, exitHex.R, 1, 0
		c1.Status = engine.CarStatusGravel
		c1.GravelExitHex = &exitHex
		c1.GravelHex = &gravelHex
		c1.GravelDir = &gDir
		c1.Started = true
		c1.Lap = 0
		c1.MaxSectorReached = int(track.Sector2)
		c1.Wear.Tires = 2

		acts := engine.AvailableActions(lt, st, p1)
		nb := findReturnTo(acts, dest)
		if nb == nil || !nb.CrossesFinish || !nb.CompletesLap || nb.FinishesRace || nb.Outcome != engine.OutcomeFinish {
			t.Fatalf("expected intermediate lap finish preview flags, got %+v", nb)
		}
		if nb.WearDelta == nil || nb.WearDelta.Tires != 1 || nb.CausesAbandonment {
			t.Fatalf("expected +1 tire wear, no abandonment, got %+v", nb)
		}
		afterInt, evsInt, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{Type: engine.ActionGravelReturn, ActionID: nb.ActionID}, engine.NewSeededRNG(2))
		if err != nil {
			t.Fatalf("apply intermediate lap gravel return: %v", err)
		}
		ca := afterInt.CarByPilotID(p1)
		if ca.Lap != 1 || ca.Wear.Tires != 3 || ca.Status != engine.CarStatusRacing || ca.Direction != 1 {
			t.Fatalf("unexpected car after intermediate lap gravel return: %+v", ca)
		}
		hasLap := false
		for _, ev := range evsInt {
			if ev.Type == "lap_completed" && ev.Lap == 1 && ev.TiresWearDelta == 1 && !ev.FinishedRace {
				hasLap = true
			}
		}
		if !hasLap {
			t.Fatalf("expected lap_completed event, got %+v", evsInt)
		}

		// 2. Final lap (Tires=6 must NOT abandon because final lap adds 0 tire wear!)
		stFinal := st.Clone()
		cf := stFinal.CarByPilotID(p1)
		cf.Lap = 2
		cf.Wear.Tires = 6
		nbFinal := findReturnTo(engine.AvailableActions(lt, stFinal, p1), dest)
		if nbFinal == nil || !nbFinal.FinishesRace || nbFinal.WearDelta != nil || nbFinal.CausesAbandonment {
			t.Fatalf("expected final lap finish preview with 0 wear and no abandonment, got %+v", nbFinal)
		}
		afterFinal, _, err := engine.ApplyAction(lt, stFinal, p1, engine.ActionInput{Type: engine.ActionGravelReturn, ActionID: nbFinal.ActionID}, engine.NewSeededRNG(3))
		if err != nil {
			t.Fatalf("apply final lap gravel return: %v", err)
		}
		if afterFinal.Phase != engine.PhaseFinished || afterFinal.CarByPilotID(p1).Status != engine.CarStatusFinished || afterFinal.CarByPilotID(p1).Wear.Tires != 6 {
			t.Fatalf("unexpected final lap state: phase=%s car=%+v", afterFinal.Phase, afterFinal.CarByPilotID(p1))
		}

		// 3. Fatal intermediate lap tire wear (Tires=6, Lap=0, TotalLaps=3 -> +1 Tires => 7 => Abandono!)
		stFatal := st.Clone()
		stFatal.CarByPilotID(p1).Wear.Tires = 6
		nbFatal := findReturnTo(engine.AvailableActions(lt, stFatal, p1), dest)
		if nbFatal == nil || !nbFatal.CausesAbandonment || nbFatal.WearDelta == nil || nbFatal.WearDelta.Tires != 1 {
			t.Fatalf("expected fatal intermediate lap preview (causesAbandonment=true, +1 tire), got %+v", nbFatal)
		}
		afterFatal, evsFatal, err := engine.ApplyAction(lt, stFatal, p1, engine.ActionInput{Type: engine.ActionGravelReturn, ActionID: nbFatal.ActionID}, engine.NewSeededRNG(4))
		if err != nil {
			t.Fatalf("apply fatal intermediate lap gravel return: %v", err)
		}
		if afterFatal.CarByPilotID(p1).Status != engine.CarStatusAbandoned || afterFatal.CarByPilotID(p1).Wear.Tires != 7 {
			t.Fatalf("expected abandoned with Tires=7, got %+v", afterFatal.CarByPilotID(p1))
		}
		hasAbandon := false
		for _, ev := range evsFatal {
			if ev.Type == "car_abandoned" && ev.PilotID == p1 && ev.Reason == "tires" {
				hasAbandon = true
			}
		}
		if !hasAbandon {
			t.Fatalf("expected car_abandoned event for tires, got %+v", evsFatal)
		}

		// 4. First crossing leaving grid (Started=false) -> Started=true, Lap=0, 0 tire wear
		stStart := st.Clone()
		cs := stStart.CarByPilotID(p1)
		cs.Started = false
		cs.Lap = 0
		cs.MaxSectorReached = -1
		cs.Wear.Tires = 0
		nbStart := findReturnTo(engine.AvailableActions(lt, stStart, p1), dest)
		if nbStart == nil || !nbStart.CrossesFinish || nbStart.CompletesLap || nbStart.FinishesRace || nbStart.WearDelta != nil {
			t.Fatalf("expected first crossing preview (crossesFinish=true, completesLap=false, no wear), got %+v", nbStart)
		}
		afterStart, _, err := engine.ApplyAction(lt, stStart, p1, engine.ActionInput{Type: engine.ActionGravelReturn, ActionID: nbStart.ActionID}, engine.NewSeededRNG(5))
		if err != nil {
			t.Fatalf("apply first crossing gravel return: %v", err)
		}
		if !afterStart.CarByPilotID(p1).Started || afterStart.CarByPilotID(p1).Lap != 0 || afterStart.CarByPilotID(p1).Wear.Tires != 0 {
			t.Fatalf("expected started=true lap=0 tires=0, got %+v", afterStart.CarByPilotID(p1))
		}
	})

	t.Run("gravel return onto oil cell triggers oil_spin and onto weather point triggers weather_routine", func(t *testing.T) {
		lt := makeTrack(t, track.HexCoord{Q: 5, R: 0}, true)
		settings := defaultTestSettings()
		settings.TotalLaps = 3
		st := setupRacingState(t, lt, 1, settings)
		p1 := st.ActivePilotID()
		c1 := st.CarByPilotID(p1)
		exitHex := track.HexCoord{Q: 4, R: 0}
		gravelHex := track.HexCoord{Q: 4, R: 1}
		dest := track.HexCoord{Q: 5, R: 0}
		gDir := 1
		c1.Q, c1.R, c1.Direction, c1.Gear = exitHex.Q, exitHex.R, 1, 0
		c1.Status = engine.CarStatusGravel
		c1.GravelExitHex = &exitHex
		c1.GravelHex = &gravelHex
		c1.GravelDir = &gDir
		c1.Started = true
		c1.Lap = 0
		c1.MaxSectorReached = int(track.Sector0)
		// Set active weather point to WP 1 which contains (5,0)!
		st.Weather.ActiveWeatherPoint = 1
		st.Weather.TriggerLap = 1

		nb := findReturnTo(engine.AvailableActions(lt, st, p1), dest)
		if nb == nil {
			t.Fatal("expected gravel return to (5,0)")
		}
		if nb.Outcome != engine.OutcomeOil {
			t.Fatalf("expected OutcomeOil on oil cell, got %s", nb.Outcome)
		}
		if !nb.TriggersWeatherPoint || nb.WeatherPointNumber != 1 {
			t.Fatalf("expected TriggersWeatherPoint=true wp=1, got %v %d", nb.TriggersWeatherPoint, nb.WeatherPointNumber)
		}

		after, evs, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{Type: engine.ActionGravelReturn, ActionID: nb.ActionID}, engine.NewSeededRNG(9))
		if err != nil {
			t.Fatalf("apply gravel return onto oil+WP: %v", err)
		}
		ca := after.CarByPilotID(p1)
		if ca.Status != engine.CarStatusOilSpin || ca.Gear != 0 {
			t.Fatalf("expected oil_spin in PM, got %+v", ca)
		}
		hasOil, hasWP := false, false
		for _, ev := range evs {
			if ev.Type == "oil_spin" {
				hasOil = true
			}
			if ev.Type == "weather_routine" && ev.TriggeredByPilotID == p1 && ev.TriggeredWeatherPoint == 1 {
				hasWP = true
			}
		}
		if !hasOil || !hasWP {
			t.Fatalf("expected oil_spin and weather_routine events, got %+v", evs)
		}
	})

	t.Run("gravel return onto pit cell enters CarStatusPit", func(t *testing.T) {
		lt := makeTrack(t, track.HexCoord{}, false)
		settings := defaultTestSettings()
		st := setupRacingState(t, lt, 1, settings)
		p1 := st.ActivePilotID()
		c1 := st.CarByPilotID(p1)
		// Exit from (2,2) dir 1 -> pit cell (2,3) is a playable cell; instead enter pit from gravel at (2,2) -> gravelHex (1,3)
		// Wait: (1,3) neighbors (2,3)[pit] and (2,2)[track]!
		exitHex := track.HexCoord{Q: 2, R: 2}
		gravelHex := track.HexCoord{Q: 1, R: 3}
		dest := track.HexCoord{Q: 2, R: 3}
		gDir := 2
		c1.Q, c1.R, c1.Direction, c1.Gear = exitHex.Q, exitHex.R, 2, 0
		c1.Status = engine.CarStatusGravel
		c1.GravelExitHex = &exitHex
		c1.GravelHex = &gravelHex
		c1.GravelDir = &gDir
		c1.Started = true

		nb := findReturnTo(engine.AvailableActions(lt, st, p1), dest)
		if nb == nil || nb.Outcome != engine.OutcomeBoxes {
			t.Fatalf("expected OutcomeBoxes returning to pit cell %+v, got %+v", dest, nb)
		}
		after, _, err := engine.ApplyAction(lt, st, p1, engine.ActionInput{Type: engine.ActionGravelReturn, ActionID: nb.ActionID}, engine.NewSeededRNG(1))
		if err != nil {
			t.Fatalf("apply gravel return to pit: %v", err)
		}
		if after.CarByPilotID(p1).Status != engine.CarStatusPit || after.CarByPilotID(p1).Gear != 1 {
			t.Fatalf("expected CarStatusPit gear 1, got %+v", after.CarByPilotID(p1))
		}
	})

	t.Run("multi-lane finish line prefers crossing finish edge over sideways fe.From tie", func(t *testing.T) {
		lt := mustLoadInterlagos(t)
		st := setupRacingState(t, lt, 1, defaultTestSettings())
		p1 := st.ActivePilotID()
		c1 := st.CarByPilotID(p1)

		// On Interlagos, (6,-11) and (5,-10) are both fe.From (progress 1.0) and share dir 2 (-1,+1).
		// Crossing forward from (6,-11) to (5,-11) is dir 3 (-1,0) and is a finish edge.
		exitHex := track.HexCoord{Q: 6, R: -11}
		gravelHex := track.HexCoord{Q: 6, R: -12}
		gDir := 4
		c1.Q, c1.R, c1.Direction, c1.Gear = exitHex.Q, exitHex.R, 2, 0 // sideways preferredDir toward (5,-10)
		c1.Status = engine.CarStatusGravel
		c1.GravelExitHex = &exitHex
		c1.GravelHex = &gravelHex
		c1.GravelDir = &gDir
		c1.Started = true

		selfAct := findReturnTo(engine.AvailableActions(lt, st, p1), exitHex)
		if selfAct == nil || selfAct.Direction == nil {
			t.Fatalf("expected gravel_return to exitHex %+v", exitHex)
		}
		destHex := track.Step(exitHex, *selfAct.Direction)
		if !lt.IsFinishEdge(exitHex, destHex) {
			t.Fatalf("expected auto-orientation from %+v to cross finish edge (got dir %d -> %+v)", exitHex, *selfAct.Direction, destHex)
		}
	})
}
