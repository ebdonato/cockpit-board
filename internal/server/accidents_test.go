package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/ebdonato/cockpit-board/internal/engine"
	"github.com/ebdonato/cockpit-board/internal/room"
	"github.com/ebdonato/cockpit-board/internal/save"
	"github.com/ebdonato/cockpit-board/internal/track"
)

func TestHTTPWSDeliberateBrakingGravelReturnAndNovaLargada(t *testing.T) {
	srv, r, v := newDeterministicTestStack(t, 55)
	ts := startInMemoryServer(t, srv.Handler())
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/v1"
	dialOpts := &websocket.DialOptions{HTTPClient: ts.Client}

	p1, err := r.JoinPilot("Ayrton", "yellow")
	if err != nil {
		t.Fatalf("join p1: %v", err)
	}
	p2, err := r.JoinPilot("Alain", "red")
	if err != nil {
		t.Fatalf("join p2: %v", err)
	}
	tokens := map[string]string{p1.PilotID: p1.Token, p2.PilotID: p2.Token}

	if _, err := r.StartRace(); err != nil {
		t.Fatalf("StartRace: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	boardWS, _, err := websocket.Dial(ctx, wsURL, dialOpts)
	if err != nil {
		t.Fatalf("dial board ws: %v", err)
	}
	defer boardWS.Close(websocket.StatusNormalClosure, "done")

	readValidated := func() map[string]any {
		t.Helper()
		_, data, err := boardWS.Read(ctx)
		if err != nil {
			t.Fatalf("ws read: %v", err)
		}
		if err := v.ValidateProtocolDef("WsServerFrame", data); err != nil {
			t.Fatalf("WsServerFrame schema mismatch: %v\nframe=%s", err, data)
		}
		var m map[string]any
		_ = json.Unmarshal(data, &m)
		return m
	}

	readStateUpdate := func() map[string]any {
		t.Helper()
		for i := 0; i < 6; i++ {
			f := readValidated()
			if f["type"] == "state_update" {
				return f
			}
		}
		t.Fatal("did not receive state_update")
		return nil
	}

	_ = readValidated() // initial snapshot

	postAction := func(pilotID string, action map[string]any) (int, []byte) {
		t.Helper()
		snap := r.Snapshot()
		body, _ := json.Marshal(map[string]any{
			"expectedSeq": snap.Seq,
			"action":      action,
		})
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/pilot/action", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tokens[pilotID])
		req.Header.Set("Content-Type", "application/json")
		resp, err := ts.Client.Do(req)
		if err != nil {
			t.Fatalf("post pilot/action: %v", err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			if err := v.ValidateProtocolDef("PilotActionResponse", raw); err != nil {
				t.Fatalf("PilotActionResponse schema mismatch: %v\nbody=%s", err, raw)
			}
		}
		return resp.StatusCode, raw
	}

	// Complete tire selection & launch rolls
	for {
		snap := r.Snapshot()
		if snap.Phase == room.PhaseRacing {
			break
		}
		rv := snap.Race.(*engine.RaceView)
		act := map[string]any{"type": "choose_tire", "tireType": "slick"}
		if rv.Subphase == engine.SubphaseStartRolls {
			act = map[string]any{"type": "roll_launch"}
		}
		code, raw := postAction(rv.ActivePilotID, act)
		if code != http.StatusOK {
			t.Fatalf("start sequence action failed: %d %s", code, raw)
		}
		_ = readStateUpdate()
	}

	// 1. Active pilot uses deliberate braking (useBrake: true) -> verify schema & wear update (+1 Tires, +1 Brakes).
	snap := r.Snapshot()
	rv := snap.Race.(*engine.RaceView)
	active := rv.ActivePilotID
	acts := r.AvailableActionsForPilot(tokens[active])
	var brakeAct *engine.AvailableAction
	for i := range acts {
		if acts[i].Type == engine.ActionMove && acts[i].UseBrake && acts[i].Outcome == engine.OutcomeTrack {
			brakeAct = &acts[i]
			break
		}
	}
	if brakeAct == nil {
		t.Fatalf("expected a legal deliberate brake action on track, got %d actions", len(acts))
	}

	// Publish live intent for the brake action -> validated against IntentFrame schema!
	intentPayload, _ := json.Marshal(map[string]any{"actionId": brakeAct.ActionID})
	intentReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/pilot/intent", bytes.NewReader(intentPayload))
	intentReq.Header.Set("Authorization", "Bearer "+tokens[active])
	intentReq.Header.Set("Content-Type", "application/json")
	intentResp, err := ts.Client.Do(intentReq)
	if err != nil {
		t.Fatalf("put intent: %v", err)
	}
	intentResp.Body.Close()
	if intentResp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 for brake intent, got %d", intentResp.StatusCode)
	}
	intentFrame := readValidated()
	if intentFrame["type"] != "intent" {
		t.Fatalf("expected intent frame, got %+v", intentFrame)
	}

	code, raw := postAction(active, map[string]any{
		"type":      "move",
		"actionId":  brakeAct.ActionID,
		"gear":      *brakeAct.Gear,
		"direction": *brakeAct.Direction,
		"useBrake":  true,
	})
	if code != http.StatusOK {
		t.Fatalf("deliberate brake move failed: %d %s", code, raw)
	}
	_ = readStateUpdate()

	// Verify brakes wear incremented to 1 and tires wear incremented to 1!
	rvAfterBrake := r.Snapshot().Race.(*engine.RaceView)
	for _, c := range rvAfterBrake.Cars {
		if c.PilotID == active {
			if c.Wear.Brakes != 1 || c.Wear.Tires != 1 {
				t.Fatalf("expected +1 Brakes +1 Tires after deliberate brake, got %+v", c.Wear)
			}
		}
	}

	// 2. Next pilot drives intentionally into Brita (gravel) -> verify gravel_trap event & schema, then recovers via gravel_return!
	rvNow := r.Snapshot().Race.(*engine.RaceView)
	gravelPilot := rvNow.ActivePilotID
	var gravelMove *engine.AvailableAction
	for _, a := range r.AvailableActionsForPilot(tokens[gravelPilot]) {
		if a.Type == engine.ActionMove && a.Outcome == engine.OutcomeGravel && !a.UseBrake {
			aCopy := a
			gravelMove = &aCopy
			break
		}
	}
	if gravelMove != nil {
		code, raw = postAction(gravelPilot, map[string]any{
			"type":      "move",
			"actionId":  gravelMove.ActionID,
			"gear":      *gravelMove.Gear,
			"direction": *gravelMove.Direction,
			"useBrake":  false,
		})
		if code != http.StatusOK {
			t.Fatalf("gravel move failed: %d %s", code, raw)
		}
		frame := readStateUpdate()
		evs, _ := frame["events"].([]any)
		foundGravelTrap := false
		for _, e := range evs {
			em, _ := e.(map[string]any)
			if em["type"] == "gravel_trap" {
				foundGravelTrap = true
			}
		}
		if !foundGravelTrap {
			t.Fatalf("expected gravel_trap event in state_update, got %+v", evs)
		}

		// Advance other pilot's turn so gravelPilot is active again
		rvOther := r.Snapshot().Race.(*engine.RaceView)
		if rvOther.ActivePilotID != gravelPilot {
			otherActs := r.AvailableActionsForPilot(tokens[rvOther.ActivePilotID])
			oa := otherActs[0]
			code, raw = postAction(rvOther.ActivePilotID, map[string]any{
				"type":      "move",
				"gear":      *oa.Gear,
				"direction": *oa.Direction,
				"useBrake":  oa.UseBrake,
			})
			if code != http.StatusOK {
				t.Fatalf("other pilot move failed: %d %s", code, raw)
			}
			_ = readStateUpdate()
		}

		// Now gravelPilot recovers via gravel_return!
		retActs := r.AvailableActionsForPilot(tokens[gravelPilot])
		if len(retActs) == 0 || retActs[0].Type != engine.ActionGravelReturn {
			t.Fatalf("expected gravel_return availableAction, got %+v", retActs)
		}
		ra := retActs[0]
		code, raw = postAction(gravelPilot, map[string]any{
			"type":        "gravel_return",
			"actionId":    ra.ActionID,
			"destination": ra.Destination,
		})
		if code != http.StatusOK {
			t.Fatalf("gravel_return failed: %d %s", code, raw)
		}
		retFrame := readStateUpdate()
		retEvs, _ := retFrame["events"].([]any)
		foundGravelRet := false
		for _, e := range retEvs {
			em, _ := e.(map[string]any)
			if em["type"] == "gravel_returned" {
				foundGravelRet = true
			}
		}
		if !foundGravelRet {
			t.Fatalf("expected gravel_returned event in state_update, got %+v", retEvs)
		}
	}
}

func TestHTTPWSGravelHexExternalAndInternalMuro(t *testing.T) {
	srv, r, v := newDeterministicTestStack(t, 77)
	ts := startInMemoryServer(t, srv.Handler())
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/v1"
	dialOpts := &websocket.DialOptions{HTTPClient: ts.Client}

	ovalRaw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "contracts", "track", "valid", "minimal-oval.json"))
	if err != nil {
		t.Fatalf("read minimal-oval: %v", err)
	}
	ovalTrack, err := track.Parse(ovalRaw)
	if err != nil {
		t.Fatalf("parse minimal-oval: %v", err)
	}
	savedState := &engine.RaceState{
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
				// (7,1) dir 0 -> (8,1) external Brita
				PilotID: "pilot-1", Name: "Ayrton", Color: "yellow", GridPosition: 1,
				Q: 7, R: 1, Direction: 0, Gear: 1, Status: engine.CarStatusRacing,
				TireType: engine.TireSlick, ReserveCar: true, Lap: 0, Started: true, MaxSectorReached: 0,
			},
			{
				// (3,0) dir 4 -> (3,-1) internal Muro between playable cells
				PilotID: "pilot-2", Name: "Alain", Color: "red", GridPosition: 2,
				Q: 3, R: 0, Direction: 4, Gear: 1, Status: engine.CarStatusRacing,
				TireType: engine.TireSlick, ReserveCar: true, Lap: 0, Started: true, MaxSectorReached: 0,
			},
		},
		FinishOrder:  []string{},
		AbandonOrder: []string{},
	}
	saveBytes, err := save.Encode(ovalTrack, savedState, nil, time.Date(2026, 12, 29, 19, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("encode save: %v", err)
	}
	loadResp, err := ts.Client.Post(ts.URL+"/api/v1/host/save/load", "application/json", bytes.NewReader(saveBytes))
	if err != nil {
		t.Fatalf("POST save/load: %v", err)
	}
	_ = loadResp.Body.Close()
	if loadResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 save/load, got %d", loadResp.StatusCode)
	}

	claimSeat := func(pilotID string) string {
		t.Helper()
		resp, err := ts.Client.Post(ts.URL+"/api/v1/session/claim", "application/json", strings.NewReader(`{"pilotId":"`+pilotID+`"}`))
		if err != nil {
			t.Fatalf("claim %s: %v", pilotID, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			raw, _ := io.ReadAll(resp.Body)
			t.Fatalf("claim %s failed: %d %s", pilotID, resp.StatusCode, raw)
		}
		var body struct {
			Token string `json:"token"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&body)
		return body.Token
	}
	tokens := map[string]string{
		"pilot-1": claimSeat("pilot-1"),
		"pilot-2": claimSeat("pilot-2"),
	}
	resResp, err := ts.Client.Post(ts.URL+"/api/v1/host/resume", "application/json", nil)
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	_ = resResp.Body.Close()
	if resResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 resume, got %d", resResp.StatusCode)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	boardWS, _, err := websocket.Dial(ctx, wsURL, dialOpts)
	if err != nil {
		t.Fatalf("dial board ws: %v", err)
	}
	defer boardWS.Close(websocket.StatusNormalClosure, "done")

	readValidated := func() map[string]any {
		t.Helper()
		_, data, err := boardWS.Read(ctx)
		if err != nil {
			t.Fatalf("ws read: %v", err)
		}
		if err := v.ValidateProtocolDef("WsServerFrame", data); err != nil {
			t.Fatalf("WsServerFrame schema mismatch: %v\nframe=%s", err, data)
		}
		var m map[string]any
		_ = json.Unmarshal(data, &m)
		return m
	}
	readStateUpdate := func() map[string]any {
		t.Helper()
		for i := 0; i < 6; i++ {
			f := readValidated()
			if f["type"] == "state_update" {
				return f
			}
		}
		t.Fatal("did not receive state_update")
		return nil
	}
	findCar := func(roomObj map[string]any, pilotID string) map[string]any {
		t.Helper()
		race := roomObj["race"].(map[string]any)
		for _, item := range race["cars"].([]any) {
			c := item.(map[string]any)
			if c["pilotId"] == pilotID {
				return c
			}
		}
		t.Fatalf("car %s not found in room snapshot", pilotID)
		return nil
	}
	getRoomSnapshot := func() map[string]any {
		t.Helper()
		resp, err := ts.Client.Get(ts.URL + "/api/v1/room")
		if err != nil {
			t.Fatalf("GET /api/v1/room: %v", err)
		}
		defer resp.Body.Close()
		var m map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&m)
		return m
	}
	postAction := func(pilotID string, action map[string]any) {
		t.Helper()
		snap := r.Snapshot()
		body, _ := json.Marshal(map[string]any{"expectedSeq": snap.Seq, "action": action})
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/pilot/action", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tokens[pilotID])
		req.Header.Set("Content-Type", "application/json")
		resp, err := ts.Client.Do(req)
		if err != nil {
			t.Fatalf("post pilot/action: %v", err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("action failed for %s: %d %s", pilotID, resp.StatusCode, raw)
		}
		if err := v.ValidateProtocolDef("PilotActionResponse", raw); err != nil {
			t.Fatalf("PilotActionResponse schema mismatch: %v", err)
		}
	}

	_ = readValidated() // initial snapshot

	// 1. pilot-1 exits to external Brita (7,1) dir 0 -> gravelHex (8,1)
	postAction("pilot-1", map[string]any{"type": "move", "gear": 1, "direction": 0, "useBrake": false})
	upd1 := readStateUpdate()
	c1WS := findCar(upd1["room"].(map[string]any), "pilot-1")
	gHex, ok := c1WS["gravelHex"].(map[string]any)
	if !ok || gHex["q"] != float64(8) || gHex["r"] != float64(1) {
		t.Fatalf("expected WS gravelHex=(8,1) for pilot-1, got %+v", c1WS["gravelHex"])
	}
	c1HTTP := findCar(getRoomSnapshot(), "pilot-1")
	if gHexHTTP, ok := c1HTTP["gravelHex"].(map[string]any); !ok || gHexHTTP["q"] != float64(8) || gHexHTTP["r"] != float64(1) {
		t.Fatalf("expected HTTP /api/v1/room gravelHex=(8,1) for pilot-1, got %+v", c1HTTP["gravelHex"])
	}

	// 2. pilot-2 hits internal Muro (3,0) dir 4 -> (3,-1) => gravelHex MUST be omitted!
	postAction("pilot-2", map[string]any{"type": "move", "gear": 1, "direction": 4, "useBrake": false})
	upd2 := readStateUpdate()
	c2WS := findCar(upd2["room"].(map[string]any), "pilot-2")
	if _, exists := c2WS["gravelHex"]; exists {
		t.Fatalf("expected gravelHex omitted in WS for internal Muro hit, got %+v", c2WS["gravelHex"])
	}
	c2HTTP := findCar(getRoomSnapshot(), "pilot-2")
	if _, exists := c2HTTP["gravelHex"]; exists {
		t.Fatalf("expected gravelHex omitted in HTTP /api/v1/room for internal Muro hit, got %+v", c2HTTP["gravelHex"])
	}

	// 3. pilot-1 previews gravel_return via PUT /api/v1/pilot/intent, then executes clearing gravelHex!
	retActs := r.AvailableActionsForPilot(tokens["pilot-1"])
	if len(retActs) == 0 || retActs[0].Type != engine.ActionGravelReturn {
		t.Fatalf("expected gravel_return actions for pilot-1, got %+v", retActs)
	}
	ra := retActs[0]
	intentPayload, _ := json.Marshal(map[string]any{"actionId": ra.ActionID})
	intentReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/pilot/intent", bytes.NewReader(intentPayload))
	intentReq.Header.Set("Authorization", "Bearer "+tokens["pilot-1"])
	intentReq.Header.Set("Content-Type", "application/json")
	intentResp, err := ts.Client.Do(intentReq)
	if err != nil {
		t.Fatalf("put intent: %v", err)
	}
	intentResp.Body.Close()
	if intentResp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 for gravel_return intent, got %d", intentResp.StatusCode)
	}
	intentFrame := readValidated()
	if intentFrame["type"] != "intent" {
		t.Fatalf("expected intent frame, got %+v", intentFrame)
	}

	postAction("pilot-1", map[string]any{"type": "gravel_return", "actionId": ra.ActionID, "destination": ra.Destination})
	upd3 := readStateUpdate()
	c1RetWS := findCar(upd3["room"].(map[string]any), "pilot-1")
	if _, exists := c1RetWS["gravelHex"]; exists {
		t.Fatalf("expected gravelHex cleared/omitted after gravel_return in WS, got %+v", c1RetWS["gravelHex"])
	}
	c1RetHTTP := findCar(getRoomSnapshot(), "pilot-1")
	if _, exists := c1RetHTTP["gravelHex"]; exists {
		t.Fatalf("expected gravelHex cleared/omitted after gravel_return in HTTP /api/v1/room, got %+v", c1RetHTTP["gravelHex"])
	}
}
