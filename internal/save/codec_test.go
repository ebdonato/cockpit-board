package save_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ebdonato/cockpit-board/internal/assets"
	"github.com/ebdonato/cockpit-board/internal/engine"
	"github.com/ebdonato/cockpit-board/internal/save"
	"github.com/ebdonato/cockpit-board/internal/track"
)

func loadMinimalOvalTrack(t *testing.T) *track.LoadedTrack {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "contracts", "track", "valid", "minimal-oval.json"))
	if err != nil {
		t.Fatalf("read minimal-oval.json: %v", err)
	}
	lt, err := track.Parse(raw)
	if err != nil {
		t.Fatalf("parse minimal-oval.json: %v", err)
	}
	return lt
}

func loadInterlagosTrack(t *testing.T) *track.LoadedTrack {
	t.Helper()
	lt, err := track.Parse(assets.DefaultTrackJSON())
	if err != nil {
		t.Fatalf("parse embedded interlagos: %v", err)
	}
	return lt
}

func TestEncodeAndDecodeRoundTripAcrossAllPhases(t *testing.T) {
	lt := loadMinimalOvalTrack(t)
	now := time.Date(2026, 12, 8, 19, 30, 0, 0, time.UTC)

	gravelExit := track.HexCoord{Q: 7, R: 1}
	gravelDir := 1
	oilHex := track.HexCoord{Q: 3, R: 4}
	pitHex := track.HexCoord{Q: 3, R: -1}

	baseDeck := []engine.WeatherType{
		engine.WeatherSun, engine.WeatherRain, engine.WeatherSun, engine.WeatherSun, engine.WeatherRain,
		engine.WeatherSun, engine.WeatherRain, engine.WeatherRain, engine.WeatherSun, engine.WeatherRain,
	}
	baseSettings := engine.Settings{
		TotalLaps:       5,
		WeatherDeck:     engine.WeatherDeckConfig{Sun: 6, Rain: 6},
		MaxTurnAngleDeg: 60,
		TurnOrder:       engine.TurnOrderFixed,
		FinishRule:      engine.FinishRuleAllFinish,
	}

	cases := []struct {
		name   string
		state  *engine.RaceState
		events []json.RawMessage
	}{
		{
			name: "starting-tire-selection",
			state: &engine.RaceState{
				Phase:             engine.PhaseStarting,
				Subphase:          engine.SubphaseTireSelection,
				Round:             0,
				TurnOrder:         []string{"pilot-1", "pilot-2"},
				ActiveIndex:       1,
				RestartCount:      0,
				RestartWindowOpen: true,
				Settings:          baseSettings,
				Weather: engine.WeatherState{
					InPlayDeck:         baseDeck,
					SunCount:           5,
					RainCount:          5,
					CurrentWeather:     engine.WeatherNone,
					ActiveWeatherPoint: 0,
					TriggerLap:         0,
				},
				Cars: []engine.CarState{
					{
						PilotID: "pilot-1", Name: "Ayrton", Color: "yellow", GridPosition: 1,
						Q: 4, R: 0, Direction: 0, Gear: 0, Status: engine.CarStatusGrid,
						TireType: engine.TireSlick, ReserveCar: true, MaxSectorReached: -1,
					},
					{
						PilotID: "pilot-2", Name: "Alain", Color: "red", GridPosition: 2,
						Q: 3, R: 0, Direction: 0, Gear: 0, Status: engine.CarStatusGrid,
						TireType: engine.TireNone, ReserveCar: true, MaxSectorReached: -1,
					},
				},
				FinishOrder:  []string{},
				AbandonOrder: []string{},
			},
			events: []json.RawMessage{
				json.RawMessage(`{"type":"race_started","gridOrder":["pilot-1","pilot-2"],"sunCount":5,"rainCount":5}`),
				json.RawMessage(`{"type":"tire_chosen","pilotId":"pilot-1","tireType":"slick"}`),
			},
		},
		{
			name: "starting-start-rolls-nova-largada",
			state: &engine.RaceState{
				Phase:             engine.PhaseStarting,
				Subphase:          engine.SubphaseStartRolls,
				Round:             0,
				TurnOrder:         []string{"pilot-1", "pilot-2"},
				ActiveIndex:       0,
				RestartCount:      1,
				RestartWindowOpen: true,
				Settings:          baseSettings,
				Weather: engine.WeatherState{
					InPlayDeck:         baseDeck,
					SunCount:           5,
					RainCount:          5,
					CurrentWeather:     engine.WeatherRain,
					ActiveWeatherPoint: 3,
					TriggerLap:         1,
				},
				Cars: []engine.CarState{
					{
						PilotID: "pilot-1", Name: "Ayrton", Color: "yellow", GridPosition: 1,
						Q: 4, R: 0, Direction: 0, Gear: 0, Status: engine.CarStatusGrid,
						TireType: engine.TireRain, ReserveCar: false, MaxSectorReached: -1,
					},
					{
						PilotID: "pilot-2", Name: "Alain", Color: "red", GridPosition: 2,
						Q: 3, R: 0, Direction: 0, Gear: 0, Status: engine.CarStatusGrid,
						TireType: engine.TireSlick, ReserveCar: true, MaxSectorReached: -1,
					},
				},
				FinishOrder:  []string{},
				AbandonOrder: []string{},
			},
			events: nil,
		},
		{
			name: "racing-oil-gravel-pit-stopped",
			state: &engine.RaceState{
				Phase:             engine.PhaseRacing,
				Subphase:          engine.SubphaseNone,
				Round:             4,
				TurnOrder:         []string{"pilot-1", "pilot-2", "pilot-3", "pilot-4"},
				ActiveIndex:       2,
				RestartCount:      0,
				RestartWindowOpen: false,
				Settings:          baseSettings,
				Weather: engine.WeatherState{
					InPlayDeck:         baseDeck,
					SunCount:           5,
					RainCount:          5,
					CurrentWeather:     engine.WeatherSun,
					ActiveWeatherPoint: 4,
					TriggerLap:         2,
				},
				Cars: []engine.CarState{
					{
						PilotID: "pilot-1", Name: "Ayrton", Color: "yellow", GridPosition: 1,
						Q: oilHex.Q, R: oilHex.R, Direction: 3, Gear: 0, Status: engine.CarStatusOilSpin,
						TireType: engine.TireSlick, Wear: engine.WearTracks{Suspension: 2, Tires: 3, Spoiler: 1, Brakes: 0},
						ReserveCar: true, Lap: 1, Started: true, MaxSectorReached: 1, LastLaunchRoll: []int{5, 2},
					},
					{
						PilotID: "pilot-2", Name: "Alain", Color: "red", GridPosition: 2,
						Q: gravelExit.Q, R: gravelExit.R, Direction: 1, Gear: 0, Status: engine.CarStatusGravel,
						TireType: engine.TireSlick, Wear: engine.WearTracks{Suspension: 4, Tires: 2, Spoiler: 3, Brakes: 1},
						ReserveCar: true, Lap: 1, Started: true, MaxSectorReached: 0,
						GravelExitHex: &gravelExit, GravelDir: &gravelDir,
					},
					{
						PilotID: "pilot-3", Name: "Nelson", Color: "blue", GridPosition: 3,
						Q: pitHex.Q, R: pitHex.R, Direction: 0, Gear: 0, Status: engine.CarStatusPitStopped,
						TireType: engine.TireRain, Wear: engine.WearTracks{Suspension: 5, Tires: 6, Spoiler: 4, Brakes: 4},
						ReserveCar: true, Lap: 1, Started: true, MaxSectorReached: 2,
					},
					{
						PilotID: "pilot-4", Name: "Emerson", Color: "green", GridPosition: 4,
						Q: 6, R: 0, Direction: 0, Gear: 3, Status: engine.CarStatusRacing,
						TireType: engine.TireSlick, Wear: engine.WearTracks{Suspension: 0, Tires: 1, Spoiler: 0, Brakes: 0},
						ReserveCar: true, Lap: 2, Started: true, MaxSectorReached: 0,
					},
				},
				FinishOrder:  []string{},
				AbandonOrder: []string{},
			},
			events: []json.RawMessage{
				json.RawMessage(`{"type":"oil_spin","pilotId":"pilot-1","to":{"q":3,"r":4}}`),
			},
		},
		{
			name: "paused-mid-race",
			state: &engine.RaceState{
				Phase:             engine.PhasePaused,
				Subphase:          engine.SubphaseNone,
				Round:             2,
				TurnOrder:         []string{"pilot-1"},
				ActiveIndex:       0,
				RestartCount:      0,
				RestartWindowOpen: false,
				Settings:          baseSettings,
				Weather: engine.WeatherState{
					InPlayDeck:         baseDeck,
					SunCount:           5,
					RainCount:          5,
					CurrentWeather:     engine.WeatherSun,
					ActiveWeatherPoint: 2,
					TriggerLap:         1,
				},
				Cars: []engine.CarState{
					{
						PilotID: "pilot-1", Name: "Ayrton", Color: "yellow", GridPosition: 1,
						Q: 6, R: 0, Direction: 0, Gear: 2, Status: engine.CarStatusRacing,
						TireType: engine.TireSlick, ReserveCar: true, Lap: 0, Started: true, MaxSectorReached: 0,
					},
				},
				FinishOrder:  []string{},
				AbandonOrder: []string{},
			},
			events: []json.RawMessage{},
		},
		{
			name: "paused-with-new-equipes",
			state: &engine.RaceState{
				Phase:       engine.PhasePaused,
				Subphase:    engine.SubphaseNone,
				Round:       2,
				TurnOrder:   []string{"pilot-1", "pilot-2", "pilot-3", "pilot-4", "pilot-5"},
				ActiveIndex: 0,
				Settings:    baseSettings,
				Weather: engine.WeatherState{
					InPlayDeck:         baseDeck,
					SunCount:           5,
					RainCount:          5,
					CurrentWeather:     engine.WeatherSun,
					ActiveWeatherPoint: 2,
					TriggerLap:         1,
				},
				Cars: []engine.CarState{
					{
						PilotID: "pilot-1", Name: "Jim", Color: "black", GridPosition: 1,
						Q: 6, R: 0, Direction: 0, Gear: 2, Status: engine.CarStatusRacing,
						TireType: engine.TireSlick, ReserveCar: true, Lap: 0, Started: true, MaxSectorReached: 0,
					},
					{
						PilotID: "pilot-2", Name: "Graham", Color: "purple", GridPosition: 2,
						Q: 5, R: 0, Direction: 0, Gear: 2, Status: engine.CarStatusRacing,
						TireType: engine.TireSlick, ReserveCar: true, Lap: 0, Started: true, MaxSectorReached: 0,
					},
					{
						PilotID: "pilot-3", Name: "Jackie", Color: "pink", GridPosition: 3,
						Q: 4, R: 0, Direction: 0, Gear: 2, Status: engine.CarStatusRacing,
						TireType: engine.TireSlick, ReserveCar: true, Lap: 0, Started: true, MaxSectorReached: 0,
					},
					{
						PilotID: "pilot-4", Name: "Jochen", Color: "brown", GridPosition: 4,
						Q: 3, R: 0, Direction: 0, Gear: 2, Status: engine.CarStatusRacing,
						TireType: engine.TireSlick, ReserveCar: true, Lap: 0, Started: true, MaxSectorReached: 0,
					},
					{
						PilotID: "pilot-5", Name: "Juan", Color: "gray", GridPosition: 5,
						Q: 2, R: 0, Direction: 0, Gear: 2, Status: engine.CarStatusRacing,
						TireType: engine.TireSlick, ReserveCar: true, Lap: 0, Started: true, MaxSectorReached: 0,
					},
				},
				FinishOrder:  []string{},
				AbandonOrder: []string{},
			},
			events: []json.RawMessage{},
		},
		{
			name: "finished-with-finish-and-abandon-order",
			state: &engine.RaceState{
				Phase:             engine.PhaseFinished,
				Subphase:          engine.SubphaseNone,
				Round:             18,
				TurnOrder:         []string{},
				ActiveIndex:       0,
				RestartCount:      0,
				RestartWindowOpen: false,
				FinishReason:      "all_finish",
				Settings:          baseSettings,
				Weather: engine.WeatherState{
					InPlayDeck:         baseDeck,
					SunCount:           5,
					RainCount:          5,
					CurrentWeather:     engine.WeatherRain,
					ActiveWeatherPoint: 5,
					TriggerLap:         5,
				},
				Cars: []engine.CarState{
					{
						PilotID: "pilot-1", Name: "Ayrton", Color: "yellow", GridPosition: 1,
						Q: 5, R: 0, Direction: 0, Gear: 4, Status: engine.CarStatusFinished,
						TireType: engine.TireRain, Wear: engine.WearTracks{Suspension: 2, Tires: 4, Spoiler: 1, Brakes: 1},
						ReserveCar: true, Lap: 5, Started: true, MaxSectorReached: 0, FinishOrder: 1,
					},
					{
						PilotID: "pilot-2", Name: "Alain", Color: "red", GridPosition: 2,
						Q: 2, R: 4, Direction: 3, Gear: 0, Status: engine.CarStatusAbandoned,
						TireType: engine.TireSlick, Wear: engine.WearTracks{Suspension: 10, Tires: 3, Spoiler: 2, Brakes: 1},
						ReserveCar: false, Lap: 3, Started: true, MaxSectorReached: 1, AbandonOrder: 1,
					},
				},
				FinishOrder:  []string{"pilot-1"},
				AbandonOrder: []string{"pilot-2"},
			},
			events: []json.RawMessage{},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := save.Encode(lt, tc.state, tc.events, now)
			if err != nil {
				t.Fatalf("Encode failed: %v", err)
			}

			// Verify zero derived fields and zero session tokens in serialized state JSON.
			var envelope map[string]json.RawMessage
			if err := json.Unmarshal(raw, &envelope); err != nil {
				t.Fatalf("unmarshal encoded save: %v", err)
			}
			stateJSON := string(envelope["state"])
			for _, forbidden := range []string{`"vl"`, `"limiterGear"`, `"progress"`, `"sunCount"`, `"rainCount"`, `"token"`} {
				if strings.Contains(stateJSON, forbidden) {
					t.Errorf("encoded save state must not serialize derived/secret key %s", forbidden)
				}
			}

			decoded, err := save.DecodeAndValidate(raw)
			if err != nil {
				t.Fatalf("DecodeAndValidate failed: %v", err)
			}
			if decoded.Integrity.Status != save.IntegrityValid {
				t.Fatalf("expected IntegrityValid, got %+v", decoded.Integrity)
			}
			if decoded.Integrity.Warning != "" {
				t.Fatalf("expected empty integrity warning on valid save, got %q", decoded.Integrity.Warning)
			}
			if decoded.Track.Def.ID != lt.Def.ID || decoded.Track.Hash != lt.Hash {
				t.Fatalf("embedded track mismatch: got %s/%s, want %s/%s", decoded.Track.Def.ID, decoded.Track.Hash, lt.Def.ID, lt.Hash)
			}
			if !reflect.DeepEqual(decoded.Race, tc.state) {
				t.Fatalf("round-trip RaceState mismatch:\n got: %+v\nwant: %+v", decoded.Race, tc.state)
			}

			// Derived view & legal actions must be identical before and after round-trip.
			viewBefore := engine.BuildView(lt, tc.state)
			viewAfter := engine.BuildView(decoded.Track, decoded.Race)
			if !reflect.DeepEqual(viewAfter, viewBefore) {
				t.Fatalf("BuildView mismatch after round-trip")
			}
			if activeID := tc.state.ActivePilotID(); activeID != "" {
				actBefore := engine.AvailableActions(lt, tc.state, activeID)
				actAfter := engine.AvailableActions(decoded.Track, decoded.Race, activeID)
				if !reflect.DeepEqual(actAfter, actBefore) {
					t.Fatalf("AvailableActions mismatch after round-trip")
				}
			}
		})
	}
}

func TestIntegrityInformativeMissingAndMismatchDoNotBlockLoad(t *testing.T) {
	lt := loadInterlagosTrack(t)
	rng := engine.NewSeededRNG(42)
	st, _, err := engine.NewRace(lt, []engine.PilotInput{
		{ID: "pilot-1", Name: "Ayrton", Color: "yellow"},
		{ID: "pilot-2", Name: "Alain", Color: "red"},
	}, engine.Settings{
		TotalLaps:       7,
		WeatherDeck:     engine.WeatherDeckConfig{Sun: 6, Rain: 6},
		MaxTurnAngleDeg: 60,
		TurnOrder:       engine.TurnOrderFixed,
		FinishRule:      engine.FinishRuleAllFinish,
	}, rng)
	if err != nil {
		t.Fatalf("NewRace failed: %v", err)
	}

	raw, err := save.Encode(lt, st, nil, time.Date(2026, 12, 8, 19, 45, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}

	// 1. Missing integrity block -> loads with IntegrityMissing + PT-BR warning.
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	delete(obj, "integrity")
	noInteg, _ := json.Marshal(obj)
	decMissing, err := save.DecodeAndValidate(noInteg)
	if err != nil {
		t.Fatalf("valid save without integrity should load cleanly, got: %v", err)
	}
	if decMissing.Integrity.Status != save.IntegrityMissing || decMissing.Integrity.Warning == "" {
		t.Fatalf("expected IntegrityMissing with PT-BR warning, got %+v", decMissing.Integrity)
	}

	// 2. Modified pilot name without recalculating digest -> loads with IntegrityMismatch + PT-BR warning.
	tampered := strings.Replace(string(raw), `"Ayrton"`, `"Senna"`, 1)
	decMismatch, err := save.DecodeAndValidate([]byte(tampered))
	if err != nil {
		t.Fatalf("valid save with mismatched integrity should still load cleanly, got: %v", err)
	}
	if decMismatch.Integrity.Status != save.IntegrityMismatch || decMismatch.Integrity.Warning == "" {
		t.Fatalf("expected IntegrityMismatch with PT-BR warning, got %+v", decMismatch.Integrity)
	}
	if decMismatch.Race.CarByPilotID("pilot-1").Name != "Senna" {
		t.Fatalf("expected edited name to be loaded, got %q", decMismatch.Race.CarByPilotID("pilot-1").Name)
	}
}

func TestDecodeAndValidateRejectsCorruptAndIllegalDomainStates(t *testing.T) {
	lt := loadMinimalOvalTrack(t)
	now := time.Date(2026, 12, 8, 20, 0, 0, 0, time.UTC)

	validBase := func() *engine.RaceState {
		return &engine.RaceState{
			Phase:             engine.PhaseRacing,
			Subphase:          engine.SubphaseNone,
			Round:             1,
			TurnOrder:         []string{"pilot-1", "pilot-2"},
			ActiveIndex:       0,
			RestartCount:      0,
			RestartWindowOpen: false,
			Settings: engine.Settings{
				TotalLaps:       7,
				WeatherDeck:     engine.WeatherDeckConfig{Sun: 6, Rain: 6},
				MaxTurnAngleDeg: 60,
				TurnOrder:       engine.TurnOrderFixed,
				FinishRule:      engine.FinishRuleAllFinish,
			},
			Weather: engine.WeatherState{
				InPlayDeck: []engine.WeatherType{
					engine.WeatherSun, engine.WeatherRain, engine.WeatherSun, engine.WeatherSun, engine.WeatherRain,
					engine.WeatherSun, engine.WeatherRain, engine.WeatherRain, engine.WeatherSun, engine.WeatherRain,
				},
				SunCount:           5,
				RainCount:          5,
				CurrentWeather:     engine.WeatherSun,
				ActiveWeatherPoint: 1,
				TriggerLap:         1,
			},
			Cars: []engine.CarState{
				{
					PilotID: "pilot-1", Name: "Ayrton", Color: "yellow", GridPosition: 1,
					Q: 6, R: 0, Direction: 0, Gear: 2, Status: engine.CarStatusRacing,
					TireType: engine.TireSlick, ReserveCar: true, Lap: 0, Started: true, MaxSectorReached: 0,
				},
				{
					PilotID: "pilot-2", Name: "Alain", Color: "red", GridPosition: 2,
					Q: 5, R: 0, Direction: 0, Gear: 1, Status: engine.CarStatusRacing,
					TireType: engine.TireSlick, ReserveCar: true, Lap: 0, Started: true, MaxSectorReached: 0,
				},
			},
			FinishOrder:  []string{},
			AbandonOrder: []string{},
		}
	}

	t.Run("oversized-over-2mb", func(t *testing.T) {
		big := make([]byte, save.MaxFileSizeBytes+1)
		if _, err := save.DecodeAndValidate(big); err == nil {
			t.Fatal("expected error for > 2MB save payload")
		}
	})

	t.Run("malformed-json", func(t *testing.T) {
		if _, err := save.DecodeAndValidate([]byte(`{not valid json`)); err == nil {
			t.Fatal("expected error for malformed JSON")
		}
	})

	t.Run("overlapping-cars", func(t *testing.T) {
		st := validBase()
		st.Cars[1].Q = st.Cars[0].Q
		st.Cars[1].R = st.Cars[0].R
		raw, _ := save.Encode(lt, st, nil, now)
		if _, err := save.DecodeAndValidate(raw); err == nil {
			t.Fatal("expected OVERLAPPING_CARS error")
		}
	})

	t.Run("car-off-track", func(t *testing.T) {
		st := validBase()
		st.Cars[0].Q = 999
		st.Cars[0].R = 999
		raw, _ := save.Encode(lt, st, nil, now)
		if _, err := save.DecodeAndValidate(raw); err == nil {
			t.Fatal("expected CAR_OFF_TRACK error")
		}
	})

	t.Run("pit-stopped-on-asphalt", func(t *testing.T) {
		st := validBase()
		st.Cars[0].Status = engine.CarStatusPitStopped
		st.Cars[0].Gear = 0
		raw, _ := save.Encode(lt, st, nil, now)
		if _, err := save.DecodeAndValidate(raw); err == nil {
			t.Fatal("expected error for pit_stopped car on asphalt")
		}
	})

	t.Run("active-car-with-fatal-suspension-wear", func(t *testing.T) {
		st := validBase()
		st.Cars[0].Wear.Suspension = 10
		raw, _ := save.Encode(lt, st, nil, now)
		if _, err := save.DecodeAndValidate(raw); err == nil {
			t.Fatal("expected error for non-abandoned car with Suspension=10")
		}
	})

	t.Run("active-index-points-to-abandoned-car", func(t *testing.T) {
		st := validBase()
		st.Cars[0].Status = engine.CarStatusAbandoned
		st.Cars[0].Gear = 0
		st.AbandonOrder = []string{"pilot-1"}
		st.ActiveIndex = 0 // points to abandoned pilot-1!
		raw, _ := save.Encode(lt, st, nil, now)
		if _, err := save.DecodeAndValidate(raw); err == nil {
			t.Fatal("expected error when activeIndex points to abandoned car")
		}
	})

	t.Run("invalid-embedded-track-topology", func(t *testing.T) {
		st := validBase()
		raw, _ := save.Encode(lt, st, nil, now)
		// Break finishEdges by placing a barrier on finishEdge (4,0)-(5,0)
		var doc map[string]any
		_ = json.Unmarshal(raw, &doc)
		trk := doc["track"].(map[string]any)
		barriers := trk["barriers"].([]any)
		barriers = append(barriers, map[string]any{
			"a": map[string]any{"q": 4, "r": 0},
			"b": map[string]any{"q": 5, "r": 0},
		})
		trk["barriers"] = barriers
		broken, _ := json.Marshal(doc)
		if _, err := save.DecodeAndValidate(broken); err == nil {
			t.Fatal("expected error for invalid embedded track topology")
		}
	})
}

func TestDecodeAllowsRacingCarSharingHexWithGravelCar(t *testing.T) {
	lt := loadMinimalOvalTrack(t)
	now := time.Date(2026, 12, 8, 19, 30, 0, 0, time.UTC)

	exitHex := track.HexCoord{Q: 7, R: 1}
	exitDir := 1
	st := &engine.RaceState{
		Phase:             engine.PhaseRacing,
		Subphase:          engine.SubphaseNone,
		Round:             2,
		TurnOrder:         []string{"pilot-1", "pilot-2"},
		ActiveIndex:       0,
		RestartCount:      0,
		RestartWindowOpen: false,
		Settings: engine.Settings{
			TotalLaps:       5,
			WeatherDeck:     engine.WeatherDeckConfig{Sun: 6, Rain: 6},
			MaxTurnAngleDeg: 60,
			TurnOrder:       engine.TurnOrderFixed,
			FinishRule:      engine.FinishRuleAllFinish,
		},
		Weather: engine.WeatherState{
			InPlayDeck: []engine.WeatherType{
				engine.WeatherSun, engine.WeatherRain, engine.WeatherSun, engine.WeatherSun, engine.WeatherRain,
				engine.WeatherSun, engine.WeatherRain, engine.WeatherRain, engine.WeatherSun, engine.WeatherRain,
			},
			SunCount:           5,
			RainCount:          5,
			CurrentWeather:     engine.WeatherSun,
			ActiveWeatherPoint: 3,
			TriggerLap:         1,
		},
		Cars: []engine.CarState{
			{
				PilotID: "pilot-1", Name: "Ayrton", Color: "yellow", GridPosition: 1,
				Q: exitHex.Q, R: exitHex.R, Direction: 1, Gear: 2, Status: engine.CarStatusRacing,
				TireType: engine.TireSlick, ReserveCar: true, Started: true, MaxSectorReached: 0,
			},
			{
				PilotID: "pilot-2", Name: "Alain", Color: "red", GridPosition: 2,
				Q: exitHex.Q, R: exitHex.R, Direction: 1, Gear: 0, Status: engine.CarStatusGravel,
				GravelExitHex: &exitHex, GravelDir: &exitDir,
				TireType: engine.TireSlick, ReserveCar: true, Started: true, MaxSectorReached: 0,
			},
		},
		FinishOrder:  []string{},
		AbandonOrder: []string{},
	}

	raw, err := save.Encode(lt, st, nil, now)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	res, err := save.DecodeAndValidate(raw)
	if err != nil {
		t.Fatalf("expected valid save when racing car shares (q,r) with gravel car, got error: %v", err)
	}
	if len(res.Race.Cars) != 2 || res.Race.Cars[1].Status != engine.CarStatusGravel {
		t.Fatalf("unexpected decoded state: %+v", res.Race.Cars)
	}
}

func TestExportFilenameConvention(t *testing.T) {
	ts := time.Date(2026, 12, 8, 19, 5, 0, 0, time.UTC)
	got := save.ExportFilename("interlagos-f1", ts)
	want := "cockpit-interlagos-f1-20261208-1905.save.json"
	if got != want {
		t.Fatalf("ExportFilename: got %q, want %q", got, want)
	}
}

func TestGravelHexRoundTripBackwardCompatAndValidation(t *testing.T) {
	lt := loadMinimalOvalTrack(t)
	now := time.Date(2026, 12, 29, 19, 0, 0, 0, time.UTC)

	makeGravelState := func(exitHex track.HexCoord, gravelHex *track.HexCoord, gravelDir int) *engine.RaceState {
		return &engine.RaceState{
			Phase:             engine.PhaseRacing,
			Subphase:          engine.SubphaseNone,
			Round:             2,
			TurnOrder:         []string{"pilot-1"},
			ActiveIndex:       0,
			RestartCount:      0,
			RestartWindowOpen: false,
			Settings: engine.Settings{
				TotalLaps:       5,
				WeatherDeck:     engine.WeatherDeckConfig{Sun: 6, Rain: 6},
				MaxTurnAngleDeg: 60,
				TurnOrder:       engine.TurnOrderFixed,
				FinishRule:      engine.FinishRuleAllFinish,
			},
			Weather: engine.WeatherState{
				InPlayDeck: []engine.WeatherType{
					engine.WeatherSun, engine.WeatherRain, engine.WeatherSun, engine.WeatherSun, engine.WeatherRain,
					engine.WeatherSun, engine.WeatherRain, engine.WeatherRain, engine.WeatherSun, engine.WeatherRain,
				},
				SunCount:           5,
				RainCount:          5,
				CurrentWeather:     engine.WeatherSun,
				ActiveWeatherPoint: 3,
				TriggerLap:         1,
			},
			Cars: []engine.CarState{
				{
					PilotID: "pilot-1", Name: "Ayrton", Color: "yellow", GridPosition: 1,
					Q: exitHex.Q, R: exitHex.R, Direction: gravelDir, Gear: 0, Status: engine.CarStatusGravel,
					TireType: engine.TireSlick, ReserveCar: true, Started: true, MaxSectorReached: 0,
					GravelExitHex: &exitHex, GravelHex: gravelHex, GravelDir: &gravelDir,
				},
			},
			FinishOrder:  []string{},
			AbandonOrder: []string{},
		}
	}

	t.Run("round-trip preserves gravelHex for external Brita and omits it for internal Muro", func(t *testing.T) {
		exitHex := track.HexCoord{Q: 7, R: 1}
		gDir := 0 // (7,1)+(1,0)=(8,1) off-track
		gHex := track.Step(exitHex, gDir)
		rawExt, err := save.Encode(lt, makeGravelState(exitHex, &gHex, gDir), nil, now)
		if err != nil {
			t.Fatalf("Encode external: %v", err)
		}
		if !strings.Contains(string(rawExt), `"gravelHex"`) {
			t.Fatalf("expected serialized save to contain gravelHex for external Brita")
		}
		decExt, err := save.DecodeAndValidate(rawExt)
		if err != nil {
			t.Fatalf("Decode external: %v", err)
		}
		got := decExt.Race.Cars[0].GravelHex
		if got == nil || *got != gHex {
			t.Fatalf("expected round-tripped GravelHex=%+v, got %+v", gHex, got)
		}

		// Internal Muro hit (GravelHex == nil)
		exitMuro := track.HexCoord{Q: 3, R: 0}
		dirMuro := 4 // (3,0)+(0,-1)=(3,-1) is playable pit cell behind barrier
		rawMuro, err := save.Encode(lt, makeGravelState(exitMuro, nil, dirMuro), nil, now)
		if err != nil {
			t.Fatalf("Encode internal muro: %v", err)
		}
		if strings.Contains(string(rawMuro), `"gravelHex"`) {
			t.Fatalf("expected serialized save to omit gravelHex for internal Muro hit")
		}
		decMuro, err := save.DecodeAndValidate(rawMuro)
		if err != nil {
			t.Fatalf("Decode internal muro: %v", err)
		}
		if decMuro.Race.Cars[0].GravelHex != nil {
			t.Fatalf("expected nil GravelHex for internal Muro hit, got %+v", decMuro.Race.Cars[0].GravelHex)
		}
	})

	t.Run("legacy save without gravelHex derives it for external Brita and keeps nil for internal Muro", func(t *testing.T) {
		exitHex := track.HexCoord{Q: 7, R: 1}
		gDir := 0 // (8,1) is off-track!
		wantGravel := track.Step(exitHex, gDir)
		rawLegacyExt, err := save.Encode(lt, makeGravelState(exitHex, nil, gDir), nil, now)
		if err != nil {
			t.Fatalf("Encode legacy external: %v", err)
		}
		decExt, err := save.DecodeAndValidate(rawLegacyExt)
		if err != nil {
			t.Fatalf("Decode legacy external: %v", err)
		}
		if decExt.Integrity.Status != save.IntegrityValid {
			t.Fatalf("legacy external save must pass integrity, got %+v", decExt.Integrity)
		}
		if decExt.Race.Cars[0].GravelHex == nil || *decExt.Race.Cars[0].GravelHex != wantGravel {
			t.Fatalf("expected derived GravelHex=%+v, got %+v", wantGravel, decExt.Race.Cars[0].GravelHex)
		}

		// Legacy internal Muro (step is playable pit cell (3,-1))
		exitMuro := track.HexCoord{Q: 3, R: 0}
		dirMuro := 4
		rawLegacyMuro, err := save.Encode(lt, makeGravelState(exitMuro, nil, dirMuro), nil, now)
		if err != nil {
			t.Fatalf("Encode legacy muro: %v", err)
		}
		decMuro, err := save.DecodeAndValidate(rawLegacyMuro)
		if err != nil {
			t.Fatalf("Decode legacy muro: %v", err)
		}
		if decMuro.Race.Cars[0].GravelHex != nil {
			t.Fatalf("expected derived GravelHex=nil for legacy internal Muro, got %+v", decMuro.Race.Cars[0].GravelHex)
		}
	})

	t.Run("validation rejects playable or non-adjacent gravelHex with INVALID_GRAVEL_HEX", func(t *testing.T) {
		exitHex := track.HexCoord{Q: 7, R: 1}
		gDir := 0

		// Playable cell (7,0) is adjacent to (7,1) but playable -> invalid!
		playableHex := track.HexCoord{Q: 7, R: 0}
		rawPlayable, err := save.Encode(lt, makeGravelState(exitHex, &playableHex, gDir), nil, now)
		if err != nil {
			t.Fatalf("Encode playable gravelHex: %v", err)
		}
		if _, err := save.DecodeAndValidate(rawPlayable); err == nil {
			t.Fatal("expected INVALID_GRAVEL_HEX for playable gravelHex")
		} else {
			verrs, ok := err.(*save.ValidationErrors)
			if !ok || len(verrs.Errors) == 0 || verrs.Errors[0].Code != "INVALID_GRAVEL_HEX" {
				t.Fatalf("expected INVALID_GRAVEL_HEX error, got %v", err)
			}
		}

		// Non-adjacent off-track cell (9,1) -> invalid!
		farHex := track.HexCoord{Q: 9, R: 1}
		rawFar, err := save.Encode(lt, makeGravelState(exitHex, &farHex, gDir), nil, now)
		if err != nil {
			t.Fatalf("Encode non-adjacent gravelHex: %v", err)
		}
		if _, err := save.DecodeAndValidate(rawFar); err == nil {
			t.Fatal("expected INVALID_GRAVEL_HEX for non-adjacent gravelHex")
		} else {
			verrs, ok := err.(*save.ValidationErrors)
			if !ok || len(verrs.Errors) == 0 || verrs.Errors[0].Code != "INVALID_GRAVEL_HEX" {
				t.Fatalf("expected INVALID_GRAVEL_HEX error, got %v", err)
			}
		}

		// gravelHex present when status != gravel -> invalid!
		stRacingWithGravelHex := makeGravelState(exitHex, &farHex, gDir)
		stRacingWithGravelHex.Cars[0].Status = engine.CarStatusRacing
		stRacingWithGravelHex.Cars[0].Gear = 2
		stRacingWithGravelHex.Cars[0].GravelExitHex = nil
		stRacingWithGravelHex.Cars[0].GravelDir = nil
		// Adjacent off-track hex (8,1) so only status mismatch triggers rejection.
		adjOffTrack := track.Step(exitHex, gDir)
		stRacingWithGravelHex.Cars[0].GravelHex = &adjOffTrack
		rawNonGravel, err := save.Encode(lt, stRacingWithGravelHex, nil, now)
		if err != nil {
			t.Fatalf("Encode non-gravel car with gravelHex: %v", err)
		}
		if _, err := save.DecodeAndValidate(rawNonGravel); err == nil {
			t.Fatal("expected INVALID_GRAVEL_HEX for non-gravel car with gravelHex")
		} else {
			verrs, ok := err.(*save.ValidationErrors)
			if !ok || len(verrs.Errors) == 0 || verrs.Errors[0].Code != "INVALID_GRAVEL_HEX" {
				t.Fatalf("expected INVALID_GRAVEL_HEX error for non-gravel car, got %v", err)
			}
		}

		// gravelHex does not match Step(exitHex, gravelDir) -> invalid!
		// On minimal oval, (7,1) has off-track neighbors in dir 0 (8,1) and dir 1 (7,2).
		wrongDirHex := track.Step(exitHex, 1)
		rawDirMismatch, err := save.Encode(lt, makeGravelState(exitHex, &wrongDirHex, 0), nil, now)
		if err != nil {
			t.Fatalf("Encode mismatched gravelHex/gravelDir: %v", err)
		}
		if _, err := save.DecodeAndValidate(rawDirMismatch); err == nil {
			t.Fatal("expected INVALID_GRAVEL_HEX when gravelHex != Step(exitHex, gravelDir)")
		} else {
			verrs, ok := err.(*save.ValidationErrors)
			if !ok || len(verrs.Errors) == 0 || verrs.Errors[0].Code != "INVALID_GRAVEL_HEX" {
				t.Fatalf("expected INVALID_GRAVEL_HEX error for dir mismatch, got %v", err)
			}
		}
	})
}
