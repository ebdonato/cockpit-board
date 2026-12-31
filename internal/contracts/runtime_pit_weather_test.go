package contracts_test

import (
	"encoding/json"
	"testing"

	"github.com/ebdonato/cockpit-board/internal/assets"
	"github.com/ebdonato/cockpit-board/internal/contracts"
	"github.com/ebdonato/cockpit-board/internal/engine"
	"github.com/ebdonato/cockpit-board/internal/room"
	"github.com/ebdonato/cockpit-board/internal/track"
)

func TestRuntimePitStopAndInRaceWeatherValidateAgainstProtocolSchema(t *testing.T) {
	v, err := contracts.NewValidator()
	if err != nil {
		t.Fatalf("NewValidator: %v", err)
	}
	lt, err := track.Parse(assets.DefaultTrackJSON())
	if err != nil {
		t.Fatalf("track.Parse: %v", err)
	}

	// Drive a deterministic room through tire selection, launch, weather routine, and pit actions.
	// Validate every PilotActionResponse and AvailableAction against protocol.schema.json!
	var rngSeed int64 = 1
	for seed := int64(1); seed < 200; seed++ {
		rm := room.NewWithRNG(lt, nil, engine.NewSeededRNG(seed))
		j, err := rm.JoinPilot("Ayrton", "yellow")
		if err != nil {
			t.Fatalf("JoinPilot: %v", err)
		}
		if _, err := rm.StartRace(); err != nil {
			t.Fatalf("StartRace: %v", err)
		}
		s0 := rm.Snapshot()
		r1, err := rm.ExecutePilotAction(j.Token, s0.Seq, engine.ActionInput{
			Type:     engine.ActionChooseTire,
			TireType: engine.TireSlick,
		})
		if err != nil {
			t.Fatalf("choose_tire: %v", err)
		}
		r2, err := rm.ExecutePilotAction(j.Token, r1.Seq, engine.ActionInput{
			Type: engine.ActionRollLaunch,
		})
		if err != nil {
			t.Fatalf("roll_launch: %v", err)
		}
		rs := rm.RaceState()
		if rs != nil && rs.Weather.ActiveWeatherPoint == 6 && rs.Cars[0].Gear == 1 {
			rngSeed = seed
			dir3 := 3
			g2 := 2
			r3, err := rm.ExecutePilotAction(j.Token, r2.Seq, engine.ActionInput{
				Type:      engine.ActionMove,
				Gear:      &g2,
				Direction: &dir3,
			})
			if err != nil {
				t.Fatalf("move crossing WP #6: %v", err)
			}
			raw, err := json.Marshal(r3)
			if err != nil {
				t.Fatalf("marshal PilotActionResponse: %v", err)
			}
			if err := v.ValidateProtocolDef("PilotActionResponse", raw); err != nil {
				t.Fatalf("PilotActionResponse with in-race weather_routine failed schema validation: %v\njson=%s", err, string(raw))
			}

			// Verify AvailableActions also validate cleanly against protocol.schema.json
			for _, act := range rm.AvailableActionsForPilot(j.Token) {
				ab, _ := json.Marshal(act)
				if err := v.ValidateProtocolDef("AvailableAction", ab); err != nil {
					t.Fatalf("AvailableAction failed schema validation: %v\njson=%s", err, string(ab))
				}
			}
			break
		}
	}
	if rngSeed == 0 {
		t.Fatal("failed to find seed for runtime weather_routine contract test")
	}

	// Validate Pit-Stop AvailableActions & GameEvents produced directly by engine.
	st, _, err := engine.NewRace(lt, []engine.PilotInput{{ID: "p1", Name: "Ayrton", Color: "yellow"}}, engine.Settings{
		TotalLaps:       3,
		WeatherDeck:     engine.WeatherDeckConfig{Sun: 6, Rain: 6},
		MaxTurnAngleDeg: 60,
		TurnOrder:       engine.TurnOrderFixed,
		FinishRule:      engine.FinishRuleAllFinish,
	}, engine.NewSeededRNG(5))
	if err != nil {
		t.Fatalf("NewRace: %v", err)
	}
	st, _, _ = engine.ApplyAction(lt, st, "p1", engine.ActionInput{Type: engine.ActionChooseTire, TireType: engine.TireSlick}, engine.NewSeededRNG(5))
	st, _, _ = engine.ApplyAction(lt, st, "p1", engine.ActionInput{Type: engine.ActionRollLaunch}, engine.NewSeededRNG(5))
	st.Phase = engine.PhaseRacing
	st.Subphase = engine.SubphaseNone
	st.Round = 1
	st.ActiveIndex = 0
	c := st.CarByPilotID("p1")
	c.Q, c.R, c.Direction, c.Gear = -4, -4, 3, 0
	c.Status = engine.CarStatusPitStopped
	c.Wear = engine.WearTracks{Suspension: 7, Tires: 4, Spoiler: 4, Brakes: 2}

	for _, act := range engine.AvailableActions(lt, st, "p1") {
		ab, err := json.Marshal(act)
		if err != nil {
			t.Fatalf("marshal pit AvailableAction: %v", err)
		}
		if err := v.ValidateProtocolDef("AvailableAction", ab); err != nil {
			t.Fatalf("pit AvailableAction failed schema validation: %v\njson=%s", err, string(ab))
		}
	}

	// Execute pit_repair, pit_change_tire, pit_request_release and validate all emitted events against GameEvent schema!
	dir3 := 3
	steps := []engine.ActionInput{
		{Type: engine.ActionPitRepair, RepairTrack: engine.RepairTrackSuspension},
		{Type: engine.ActionPitRepair, RepairTrack: engine.RepairTrackTires, TireType: engine.TireRain},
		{Type: engine.ActionPitChangeTire, TireType: engine.TireSlick},
		{Type: engine.ActionPitRequestRelease, Direction: &dir3},
	}
	cur := st
	rng := engine.NewSeededRNG(99)
	for _, cmd := range steps {
		next, evs, err := engine.ApplyAction(lt, cur, "p1", cmd, rng)
		if err != nil {
			t.Fatalf("ApplyAction(%+v): %v", cmd, err)
		}
		for _, ev := range evs {
			eb, err := json.Marshal(ev)
			if err != nil {
				t.Fatalf("marshal event: %v", err)
			}
			if err := v.ValidateProtocolDef("GameEvent", eb); err != nil {
				t.Fatalf("runtime event for %s failed GameEvent schema validation: %v\njson=%s", cmd.Type, err, string(eb))
			}
		}
		cur = next
	}
}
