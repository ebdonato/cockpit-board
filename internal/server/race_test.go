package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/ebdonato/cockpit-board/internal/assets"
	"github.com/ebdonato/cockpit-board/internal/contracts"
	"github.com/ebdonato/cockpit-board/internal/engine"
	"github.com/ebdonato/cockpit-board/internal/room"
	"github.com/ebdonato/cockpit-board/internal/server"
	"github.com/ebdonato/cockpit-board/internal/track"
)

func newDeterministicTestStack(t *testing.T, seed int64) (*server.Server, *room.Room, *contracts.Validator) {
	t.Helper()
	lt, err := track.Parse(assets.DefaultTrackJSON())
	if err != nil {
		t.Fatalf("parse default track: %v", err)
	}
	v, err := contracts.NewValidator()
	if err != nil {
		t.Fatalf("new validator: %v", err)
	}
	clk := newTestClock()
	r := room.NewWithRNG(lt, clk, engine.NewSeededRNG(seed))
	srv := server.New(r, server.Config{
		Version:  "0.1.0-test",
		Port:     8080,
		ActiveIP: "192.168.1.42",
		LANURLs:  []string{"http://192.168.1.42:8080"},
	})
	t.Cleanup(srv.Close)
	return srv, r, v
}

func TestHostStartLoopbackGuardAndPilotCount(t *testing.T) {
	srv, _, v := newDeterministicTestStack(t, 42)
	h := srv.Handler()

	// LAN client cannot start race
	lanReq := httptest.NewRequest(http.MethodPost, "http://192.168.1.42:8080/api/v1/host/start", nil)
	lanReq.RemoteAddr = "192.168.1.99:55000"
	lanReq.Host = "192.168.1.42:8080"
	lanRec := httptest.NewRecorder()
	h.ServeHTTP(lanRec, lanReq)
	if lanRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for LAN host/start, got %d", lanRec.Code)
	}

	// Localhost with 0 pilots returns 400/409 ErrorEnvelope
	zeroReq := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/v1/host/start", nil)
	zeroReq.RemoteAddr = "127.0.0.1:55000"
	zeroReq.Host = "localhost:8080"
	zeroRec := httptest.NewRecorder()
	h.ServeHTTP(zeroRec, zeroReq)
	if zeroRec.Code != http.StatusConflict && zeroRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400/409 starting with 0 pilots, got %d: %s", zeroRec.Code, zeroRec.Body.String())
	}
	if err := v.ValidateProtocolDef("ErrorEnvelope", zeroRec.Body.Bytes()); err != nil {
		t.Fatalf("invalid ErrorEnvelope: %v", err)
	}
}

func TestFullRaceStartExpectedSeq409AndLiveIntentOutsideSeq(t *testing.T) {
	srv, r, v := newDeterministicTestStack(t, 77)
	ts := startInMemoryServer(t, srv.Handler())
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/v1"
	dialOpts := &websocket.DialOptions{HTTPClient: ts.Client}

	// Join 2 pilots
	p1, err := r.JoinPilot("Ayrton", "yellow")
	if err != nil {
		t.Fatalf("join p1: %v", err)
	}
	p2, err := r.JoinPilot("Alain", "red")
	if err != nil {
		t.Fatalf("join p2: %v", err)
	}
	tokenByPilot := map[string]string{
		p1.PilotID: p1.Token,
		p2.PilotID: p2.Token,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Connect spectator (Board) WS
	boardWS, _, err := websocket.Dial(ctx, wsURL, dialOpts)
	if err != nil {
		t.Fatalf("dial board ws: %v", err)
	}
	defer boardWS.Close(websocket.StatusNormalClosure, "done")

	readValidated := func(c *websocket.Conn) map[string]any {
		t.Helper()
		_, data, err := c.Read(ctx)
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

	readUntilType := func(c *websocket.Conn, want string) map[string]any {
		t.Helper()
		for i := 0; i < 8; i++ {
			f := readValidated(c)
			if f["type"] == want {
				return f
			}
		}
		t.Fatalf("did not receive frame of type %q within 8 messages", want)
		return nil
	}

	_ = readUntilType(boardWS, "snapshot") // initial lobby snapshot

	// Connect p1 WS and authenticate
	p1WS, _, err := websocket.Dial(ctx, wsURL, dialOpts)
	if err != nil {
		t.Fatalf("dial p1 ws: %v", err)
	}
	defer p1WS.Close(websocket.StatusNormalClosure, "done")
	_ = readUntilType(p1WS, "snapshot")
	auth1, _ := json.Marshal(map[string]any{"type": "auth", "token": p1.Token})
	_ = p1WS.Write(ctx, websocket.MessageText, auth1)
	_ = readUntilType(p1WS, "auth_ok")
	_ = readUntilType(p1WS, "snapshot") // authed snapshot
	_ = readUntilType(boardWS, "presence")

	// Start race via POST /api/v1/host/start (localhost)
	startReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/host/start", nil)
	startReq.Host = "127.0.0.1:8080"
	startResp, err := ts.Client.Do(startReq)
	if err != nil {
		t.Fatalf("post host/start: %v", err)
	}
	startBody, _ := io.ReadAll(startResp.Body)
	startResp.Body.Close()
	if startResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on host/start, got %d: %s", startResp.StatusCode, startBody)
	}
	if err := v.ValidateProtocolDef("RoomSnapshot", startBody); err != nil {
		t.Fatalf("start RoomSnapshot schema mismatch: %v\nbody=%s", err, startBody)
	}

	// Board and p1 both receive state_update with phase=starting
	startFrame := readUntilType(boardWS, "state_update")
	if startFrame["type"] != "state_update" {
		t.Fatalf("expected state_update after start, got %v", startFrame["type"])
	}
	p1StartFrame := readUntilType(p1WS, "state_update")
	if p1StartFrame["type"] != "state_update" {
		t.Fatalf("expected p1 state_update after start, got %v", p1StartFrame["type"])
	}

	postAction := func(pilotID string, expectedSeq int, action map[string]any) (int, []byte) {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{
			"expectedSeq": expectedSeq,
			"action":      action,
		})
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/pilot/action", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+tokenByPilot[pilotID])
		req.Header.Set("Content-Type", "application/json")
		resp, err := ts.Client.Do(req)
		if err != nil {
			t.Fatalf("post pilot/action: %v", err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode, b
	}

	// Helper to get active pilot & current seq
	snap := r.Snapshot()
	raceView := snap.Race.(*engine.RaceView)
	firstPilot := raceView.ActivePilotID
	secondPilot := raceView.TurnOrder[1]

	// Stale expectedSeq MUST return 409 Conflict with STALE_STATE!
	staleCode, staleBody := postAction(firstPilot, snap.Seq-1, map[string]any{
		"type":     "choose_tire",
		"tireType": "slick",
	})
	if staleCode != http.StatusConflict {
		t.Fatalf("expected 409 STALE_STATE for stale expectedSeq, got %d: %s", staleCode, staleBody)
	}
	if err := v.ValidateProtocolDef("ErrorEnvelope", staleBody); err != nil {
		t.Fatalf("409 ErrorEnvelope schema mismatch: %v", err)
	}
	if !strings.Contains(string(staleBody), "STALE_STATE") {
		t.Fatalf("expected STALE_STATE code in body: %s", staleBody)
	}

	// Both pilots choose tires
	code, body := postAction(firstPilot, snap.Seq, map[string]any{"type": "choose_tire", "tireType": "slick"})
	if code != http.StatusOK {
		t.Fatalf("first choose_tire failed: %d %s", code, body)
	}
	_ = readUntilType(boardWS, "state_update")
	_ = readUntilType(p1WS, "state_update")

	snap = r.Snapshot()
	code, body = postAction(secondPilot, snap.Seq, map[string]any{"type": "choose_tire", "tireType": "rain"})
	if code != http.StatusOK {
		t.Fatalf("second choose_tire failed: %d %s", code, body)
	}
	_ = readUntilType(boardWS, "state_update")
	_ = readUntilType(p1WS, "state_update")

	// Both pilots roll 2d6 launch
	for _, pid := range []string{firstPilot, secondPilot} {
		snap = r.Snapshot()
		code, body = postAction(pid, snap.Seq, map[string]any{"type": "roll_launch"})
		if code != http.StatusOK {
			t.Fatalf("roll_launch for %s failed: %d %s", pid, code, body)
		}
		_ = readUntilType(boardWS, "state_update")
		_ = readUntilType(p1WS, "state_update")
	}

	// Now in PhaseRacing!
	snap = r.Snapshot()
	if snap.Phase != room.PhaseRacing {
		t.Fatalf("expected racing phase after launch rolls, got %s", snap.Phase)
	}
	raceView = snap.Race.(*engine.RaceView)
	activePilot := raceView.ActivePilotID
	actions := r.AvailableActionsForPilot(tokenByPilot[activePilot])
	if len(actions) == 0 {
		t.Fatalf("expected legal availableActions for active pilot %s", activePilot)
	}
	chosen := actions[0]
	seqBeforeIntent := snap.Seq

	// Publish live intent via PUT /api/v1/pilot/intent -> MUST NOT increment seq!
	intentBody, _ := json.Marshal(map[string]any{"actionId": chosen.ActionID})
	intentReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/pilot/intent", bytes.NewReader(intentBody))
	intentReq.Header.Set("Authorization", "Bearer "+tokenByPilot[activePilot])
	intentReq.Header.Set("Content-Type", "application/json")
	intentResp, err := ts.Client.Do(intentReq)
	if err != nil {
		t.Fatalf("put pilot/intent: %v", err)
	}
	intentResp.Body.Close()
	if intentResp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 on PUT /api/v1/pilot/intent, got %d", intentResp.StatusCode)
	}

	// Board receives intent frame with live preview and seq unchanged!
	intentFrame := readUntilType(boardWS, "intent")
	if intentFrame["pilotId"] != activePilot || intentFrame["actionId"] != chosen.ActionID {
		t.Fatalf("unexpected intent frame: %+v", intentFrame)
	}
	if intentFrame["preview"] == nil {
		t.Fatalf("expected live preview object on intent frame, got nil")
	}
	if r.Snapshot().Seq != seqBeforeIntent {
		t.Fatalf("PUT /api/v1/pilot/intent must NOT increment seq: got %d want %d", r.Snapshot().Seq, seqBeforeIntent)
	}

	// Clear intent via { "actionId": null } -> broadcasts cleared intent without incrementing seq!
	clearReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/pilot/intent", strings.NewReader(`{"actionId":null}`))
	clearReq.Header.Set("Authorization", "Bearer "+tokenByPilot[activePilot])
	clearReq.Header.Set("Content-Type", "application/json")
	clearResp, err := ts.Client.Do(clearReq)
	if err != nil {
		t.Fatalf("put clear intent: %v", err)
	}
	clearResp.Body.Close()
	if clearResp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 clearing intent, got %d", clearResp.StatusCode)
	}
	clearFrame := readUntilType(boardWS, "intent")
	if clearFrame["actionId"] != nil {
		t.Fatalf("expected null actionId on cleared intent, got %+v", clearFrame)
	}
	if r.Snapshot().Seq != seqBeforeIntent {
		t.Fatalf("clearing intent must NOT increment seq: got %d want %d", r.Snapshot().Seq, seqBeforeIntent)
	}

	// Execute the chosen move with current seq -> succeeds and increments seq!
	code, body = postAction(activePilot, seqBeforeIntent, map[string]any{
		"type":      "move",
		"gear":      *chosen.Gear,
		"direction": *chosen.Direction,
		"useBrake":  chosen.UseBrake,
	})
	if code != http.StatusOK {
		t.Fatalf("move action failed: %d %s", code, body)
	}
	if err := v.ValidateProtocolDef("PilotActionResponse", body); err != nil {
		t.Fatalf("PilotActionResponse schema mismatch: %v\nbody=%s", err, body)
	}
	if r.Snapshot().Seq != seqBeforeIntent+1 {
		t.Fatalf("expected seq to increment by 1 after move")
	}
}
