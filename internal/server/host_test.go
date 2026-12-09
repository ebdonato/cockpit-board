package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/ebdonato/cockpit-board/internal/engine"
	"github.com/ebdonato/cockpit-board/internal/room"
)

func TestEventsCircularBuffer100AndWSResync(t *testing.T) {
	srv, r, v := newDeterministicTestStack(t, 11)
	ts := startInMemoryServer(t, srv.Handler())
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/v1"
	dialOpts := &websocket.DialOptions{HTTPClient: ts.Client}

	// Generate 115 seq-advancing transitions via settings updates in Lobby.
	for i := 0; i < 115; i++ {
		laps := (i % 15) + 1
		if _, err := r.UpdateSettings(room.SettingsPatch{TotalLaps: &laps}); err != nil {
			t.Fatalf("update settings %d: %v", i, err)
		}
	}

	// GET /api/v1/events?sinceSeq=0 -> truncated=true, returns last 100 transitions (seq 16..115).
	resp, err := ts.Client.Get(ts.URL + "/api/v1/events?sinceSeq=0")
	if err != nil {
		t.Fatalf("GET /api/v1/events: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on GET /api/v1/events, got %d: %s", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("expected open CORS '*' on /api/v1/events, got %q", got)
	}
	if err := v.ValidateProtocolDef("EventsResponse", body); err != nil {
		t.Fatalf("EventsResponse schema mismatch: %v\nbody=%s", err, body)
	}
	var evResp room.EventsResponse
	if err := json.Unmarshal(body, &evResp); err != nil {
		t.Fatalf("unmarshal EventsResponse: %v", err)
	}
	if evResp.CurrentSeq != 115 {
		t.Fatalf("expected currentSeq=115, got %d", evResp.CurrentSeq)
	}
	if evResp.OldestSeq != 16 {
		t.Fatalf("expected oldestSeq=16 (last 100 of 115), got %d", evResp.OldestSeq)
	}
	if !evResp.Truncated {
		t.Fatalf("expected truncated=true when sinceSeq=0 and oldestSeq=16")
	}
	if len(evResp.Transitions) != 100 {
		t.Fatalf("expected 100 buffered transitions, got %d", len(evResp.Transitions))
	}
	if evResp.Transitions[0].Seq != 16 || evResp.Transitions[99].Seq != 115 {
		t.Fatalf("unexpected transition seq bounds: first=%d last=%d", evResp.Transitions[0].Seq, evResp.Transitions[99].Seq)
	}

	// GET /api/v1/events?sinceSeq=112 -> truncated=false, returns seq 113, 114, 115.
	resp, err = ts.Client.Get(ts.URL + "/api/v1/events?sinceSeq=112")
	if err != nil {
		t.Fatalf("GET /api/v1/events?sinceSeq=112: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, body)
	}
	if err := v.ValidateProtocolDef("EventsResponse", body); err != nil {
		t.Fatalf("EventsResponse schema mismatch: %v", err)
	}
	var recent room.EventsResponse
	_ = json.Unmarshal(body, &recent)
	if recent.Truncated {
		t.Fatalf("expected truncated=false for sinceSeq=112")
	}
	if len(recent.Transitions) != 3 || recent.Transitions[0].Seq != 113 || recent.Transitions[2].Seq != 115 {
		t.Fatalf("expected transitions 113..115, got %+v", recent.Transitions)
	}

	// Invalid negative sinceSeq -> 400 ErrorEnvelope
	badResp, err := ts.Client.Get(ts.URL + "/api/v1/events?sinceSeq=-5")
	if err != nil {
		t.Fatalf("GET invalid sinceSeq: %v", err)
	}
	badBody, _ := io.ReadAll(badResp.Body)
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on negative sinceSeq, got %d: %s", badResp.StatusCode, badBody)
	}
	if err := v.ValidateProtocolDef("ErrorEnvelope", badBody); err != nil {
		t.Fatalf("ErrorEnvelope schema mismatch: %v", err)
	}

	// WebSocket resync frame
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, wsURL, dialOpts)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "done")
	_, _, _ = conn.Read(ctx) // initial snapshot

	// Non-truncated WS resync
	_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"resync","sinceSeq":113}`))
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("ws read resync: %v", err)
	}
	if err := v.ValidateProtocolDef("WsServerFrame", data); err != nil {
		t.Fatalf("WsServerFrame resync mismatch: %v\nframe=%s", err, data)
	}
	var resyncFrame map[string]any
	_ = json.Unmarshal(data, &resyncFrame)
	if resyncFrame["type"] != "resync" || resyncFrame["truncated"] != false {
		t.Fatalf("unexpected resync frame: %s", data)
	}
	transitions := resyncFrame["transitions"].([]any)
	if len(transitions) != 2 {
		t.Fatalf("expected 2 missed transitions (114, 115), got %d (%s)", len(transitions), data)
	}

	// Truncated WS resync includes full room snapshot for recovery!
	_ = conn.Write(ctx, websocket.MessageText, []byte(fmt.Sprintf(`{"type":"resync","sinceSeq":%d}`, 2)))
	_, data, err = conn.Read(ctx)
	if err != nil {
		t.Fatalf("ws read truncated resync: %v", err)
	}
	if err := v.ValidateProtocolDef("WsServerFrame", data); err != nil {
		t.Fatalf("WsServerFrame truncated resync mismatch: %v\nframe=%s", err, data)
	}
	resyncFrame = nil
	_ = json.Unmarshal(data, &resyncFrame)
	if resyncFrame["type"] != "resync" || resyncFrame["truncated"] != true || resyncFrame["room"] == nil {
		t.Fatalf("expected truncated=true and room snapshot on truncated resync, got: %s", data)
	}
}

func doHostPost(t *testing.T, ts *inMemoryHTTPServer, path string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+path, nil)
	if err != nil {
		t.Fatalf("new request %s: %v", path, err)
	}
	req.Host = "127.0.0.1:8080"
	resp, err := ts.Client.Do(req)
	if err != nil {
		t.Fatalf("do POST %s: %v", path, err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp.StatusCode, b
}

func advanceToRacing(t *testing.T, r *room.Room, tokens map[string]string) {
	t.Helper()
	if _, err := r.StartRace(); err != nil {
		t.Fatalf("StartRace: %v", err)
	}
	// Choose tires in turn order
	for i := 0; i < len(tokens); i++ {
		snap := r.Snapshot()
		rv := snap.Race.(*engine.RaceView)
		pid := rv.ActivePilotID
		if _, err := r.ExecutePilotAction(tokens[pid], snap.Seq, engine.ActionInput{
			Type:     engine.ActionChooseTire,
			TireType: engine.TireSlick,
		}); err != nil {
			t.Fatalf("choose_tire %s: %v", pid, err)
		}
	}
	// Roll launch 2d6 in turn order
	for i := 0; i < len(tokens); i++ {
		snap := r.Snapshot()
		rv := snap.Race.(*engine.RaceView)
		pid := rv.ActivePilotID
		if _, err := r.ExecutePilotAction(tokens[pid], snap.Seq, engine.ActionInput{
			Type: engine.ActionRollLaunch,
		}); err != nil {
			t.Fatalf("roll_launch %s: %v", pid, err)
		}
	}
	if r.Snapshot().Phase != room.PhaseRacing {
		t.Fatalf("expected PhaseRacing after start rolls, got %s", r.Snapshot().Phase)
	}
}

func TestHostPauseAndResumeBlocksPilotCommands(t *testing.T) {
	srv, r, v := newDeterministicTestStack(t, 22)
	ts := startInMemoryServer(t, srv.Handler())

	// LAN cannot pause or resume
	for _, p := range []string{"/api/v1/host/pause", "/api/v1/host/resume"} {
		req := httptest.NewRequest(http.MethodPost, "http://192.168.1.42:8080"+p, nil)
		req.RemoteAddr = "192.168.1.99:55000"
		req.Host = "192.168.1.42:8080"
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for LAN POST %s, got %d", p, rec.Code)
		}
	}

	// Pause in Lobby -> 409 ErrorEnvelope
	code, body := doHostPost(t, ts, "/api/v1/host/pause")
	if code != http.StatusConflict {
		t.Fatalf("expected 409 pausing in lobby, got %d: %s", code, body)
	}
	if err := v.ValidateProtocolDef("ErrorEnvelope", body); err != nil {
		t.Fatalf("invalid ErrorEnvelope: %v", err)
	}

	// Join 2 pilots and start race (PhaseStarting)
	p1, _ := r.JoinPilot("Ayrton", "yellow")
	p2, _ := r.JoinPilot("Alain", "red")
	tokens := map[string]string{p1.PilotID: p1.Token, p2.PilotID: p2.Token}
	if _, err := r.StartRace(); err != nil {
		t.Fatalf("StartRace: %v", err)
	}

	// Pause during starting
	code, body = doHostPost(t, ts, "/api/v1/host/pause")
	if code != http.StatusOK {
		t.Fatalf("expected 200 on host/pause during starting, got %d: %s", code, body)
	}
	if err := v.ValidateProtocolDef("RoomSnapshot", body); err != nil {
		t.Fatalf("RoomSnapshot schema mismatch after pause: %v", err)
	}
	snap := r.Snapshot()
	if snap.Phase != room.PhasePaused {
		t.Fatalf("expected PhasePaused, got %s", snap.Phase)
	}

	// Active pilot commands are blocked while paused & availableActions is empty
	if acts := r.AvailableActionsForPilot(p1.Token); len(acts) != 0 {
		t.Fatalf("expected 0 availableActions while paused, got %d", len(acts))
	}
	payload, _ := json.Marshal(map[string]any{
		"expectedSeq": snap.Seq,
		"action":      map[string]any{"type": "choose_tire", "tireType": "slick"},
	})
	actReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/pilot/action", bytes.NewReader(payload))
	actReq.Header.Set("Authorization", "Bearer "+p1.Token)
	actReq.Header.Set("Content-Type", "application/json")
	actResp, _ := ts.Client.Do(actReq)
	actBody, _ := io.ReadAll(actResp.Body)
	actResp.Body.Close()
	if actResp.StatusCode != http.StatusConflict || !strings.Contains(string(actBody), "RACE_PAUSED") {
		t.Fatalf("expected 409 RACE_PAUSED, got %d: %s", actResp.StatusCode, actBody)
	}

	// Resume restores PhaseStarting
	code, body = doHostPost(t, ts, "/api/v1/host/resume")
	if code != http.StatusOK {
		t.Fatalf("expected 200 on host/resume, got %d: %s", code, body)
	}
	if r.Snapshot().Phase != room.PhaseStarting {
		t.Fatalf("expected resume to restore PhaseStarting, got %s", r.Snapshot().Phase)
	}

	// Complete start into PhaseRacing
	for _, pid := range r.Snapshot().Race.(*engine.RaceView).TurnOrder {
		s := r.Snapshot()
		if _, err := r.ExecutePilotAction(tokens[pid], s.Seq, engine.ActionInput{Type: engine.ActionChooseTire, TireType: engine.TireSlick}); err != nil {
			t.Fatalf("choose_tire: %v", err)
		}
	}
	for _, pid := range r.Snapshot().Race.(*engine.RaceView).TurnOrder {
		s := r.Snapshot()
		if _, err := r.ExecutePilotAction(tokens[pid], s.Seq, engine.ActionInput{Type: engine.ActionRollLaunch}); err != nil {
			t.Fatalf("roll_launch: %v", err)
		}
	}

	// Set intent then Pause -> intent cleared and setting intent while paused returns 409 RACE_PAUSED
	activePID := r.Snapshot().Race.(*engine.RaceView).ActivePilotID
	acts := r.AvailableActionsForPilot(tokens[activePID])
	if len(acts) == 0 {
		t.Fatal("expected available actions in racing")
	}
	if _, err := r.SetPilotIntent(tokens[activePID], &acts[0].ActionID); err != nil {
		t.Fatalf("set intent before pause: %v", err)
	}
	code, _ = doHostPost(t, ts, "/api/v1/host/pause")
	if code != http.StatusOK {
		t.Fatalf("expected 200 pausing in racing, got %d", code)
	}
	intentReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/pilot/intent", strings.NewReader(fmt.Sprintf(`{"actionId":%q}`, acts[0].ActionID)))
	intentReq.Header.Set("Authorization", "Bearer "+tokens[activePID])
	intentReq.Header.Set("Content-Type", "application/json")
	intentResp, _ := ts.Client.Do(intentReq)
	intentResp.Body.Close()
	if intentResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 setting intent while paused, got %d", intentResp.StatusCode)
	}

	// Resume restores PhaseRacing and pilot can act cleanly
	code, _ = doHostPost(t, ts, "/api/v1/host/resume")
	if code != http.StatusOK || r.Snapshot().Phase != room.PhaseRacing {
		t.Fatalf("expected PhaseRacing after resume, code=%d phase=%s", code, r.Snapshot().Phase)
	}
}

func TestHostUndoStackLaunch2d6BlockWeatherRevertAndEventTruncation(t *testing.T) {
	srv, r, v := newDeterministicTestStack(t, 33)
	ts := startInMemoryServer(t, srv.Handler())
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/v1"
	dialOpts := &websocket.DialOptions{
		HTTPClient: ts.Client,
		HTTPHeader: http.Header{"Origin": []string{"http://localhost:8080"}},
	}

	p1, _ := r.JoinPilot("Ayrton", "yellow")
	p2, _ := r.JoinPilot("Alain", "red")
	tokens := map[string]string{p1.PilotID: p1.Token, p2.PilotID: p2.Token}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hostWS, _, err := websocket.Dial(ctx, wsURL, dialOpts)
	if err != nil {
		t.Fatalf("dial host ws: %v", err)
	}
	defer hostWS.Close(websocket.StatusNormalClosure, "done")
	_, _, _ = hostWS.Read(ctx) // anonymous snapshot
	_ = hostWS.Write(ctx, websocket.MessageText, []byte(`{"type":"auth","role":"host"}`))
	_, _, _ = hostWS.Read(ctx) // auth_ok
	_, _, _ = hostWS.Read(ctx) // host snapshot

	readNextStateUpdate := func() map[string]any {
		t.Helper()
		for i := 0; i < 10; i++ {
			_, data, err := hostWS.Read(ctx)
			if err != nil {
				t.Fatalf("hostWS read: %v", err)
			}
			if err := v.ValidateProtocolDef("WsServerFrame", data); err != nil {
				t.Fatalf("WsServerFrame schema mismatch: %v\nframe=%s", err, data)
			}
			var m map[string]any
			_ = json.Unmarshal(data, &m)
			if m["type"] == "state_update" {
				return m
			}
		}
		t.Fatal("did not receive state_update")
		return nil
	}

	if _, err := r.StartRace(); err != nil {
		t.Fatalf("StartRace: %v", err)
	}
	_ = readNextStateUpdate()
	if ex := r.HostExtras(); ex.CanUndo || ex.UndoDepth != 0 {
		t.Fatalf("expected empty undo stack right after StartRace, got %+v", ex)
	}

	// Pilot 1 chooses tire -> depth 1
	snap := r.Snapshot()
	rv := snap.Race.(*engine.RaceView)
	firstPID := rv.ActivePilotID
	secondPID := rv.TurnOrder[1]
	if _, err := r.ExecutePilotAction(tokens[firstPID], snap.Seq, engine.ActionInput{
		Type: engine.ActionChooseTire, TireType: engine.TireSlick,
	}); err != nil {
		t.Fatalf("p1 choose_tire: %v", err)
	}
	_ = readNextStateUpdate()
	logLenAfterP1Tire := len(r.RaceEventLog())

	// Pilot 2 chooses tire -> triggers 1st Weather Routine!
	snap = r.Snapshot()
	if _, err := r.ExecutePilotAction(tokens[secondPID], snap.Seq, engine.ActionInput{
		Type: engine.ActionChooseTire, TireType: engine.TireRain,
	}); err != nil {
		t.Fatalf("p2 choose_tire: %v", err)
	}
	upd := readNextStateUpdate()
	hostObj := upd["host"].(map[string]any)
	if hostObj["canUndo"] != true || int(hostObj["undoDepth"].(float64)) != 2 {
		t.Fatalf("expected host canUndo=true undoDepth=2, got %+v", hostObj)
	}
	rv = r.Snapshot().Race.(*engine.RaceView)
	if rv.Subphase != engine.SubphaseStartRolls || rv.Weather.CurrentWeather == engine.WeatherNone {
		t.Fatalf("expected weather routine executed and subphase=start_rolls, got %+v", rv)
	}
	if len(r.RaceEventLog()) <= logLenAfterP1Tire {
		t.Fatalf("expected RaceEventLog to grow after p2 tire + weather routine")
	}

	// Host Undo reverts Pilot 2's tire choice AND the triggered Weather Routine AND truncates RaceEventLog!
	code, body := doHostPost(t, ts, "/api/v1/host/undo")
	if code != http.StatusOK {
		t.Fatalf("expected 200 on host/undo, got %d: %s", code, body)
	}
	if err := v.ValidateProtocolDef("PilotActionResponse", body); err != nil {
		t.Fatalf("undo response schema mismatch: %v\nbody=%s", err, body)
	}
	undoUpd := readNextStateUpdate()
	undoEvents := undoUpd["events"].([]any)
	if len(undoEvents) != 1 || undoEvents[0].(map[string]any)["type"] != "undo_applied" {
		t.Fatalf("expected undo_applied event, got %+v", undoEvents)
	}
	rv = r.Snapshot().Race.(*engine.RaceView)
	if rv.Subphase != engine.SubphaseTireSelection || rv.Weather.CurrentWeather != engine.WeatherNone || rv.Weather.ActiveWeatherPoint != 0 {
		t.Fatalf("expected weather routine to be completely reverted, got subphase=%s weather=%+v", rv.Subphase, rv.Weather)
	}
	if len(r.RaceEventLog()) != logLenAfterP1Tire {
		t.Fatalf("expected RaceEventLog truncated to %d, got %d", logLenAfterP1Tire, len(r.RaceEventLog()))
	}

	// Re-apply p2 tire choice, then p1 rolls 2d6 launch!
	snap = r.Snapshot()
	if _, err := r.ExecutePilotAction(tokens[secondPID], snap.Seq, engine.ActionInput{
		Type: engine.ActionChooseTire, TireType: engine.TireRain,
	}); err != nil {
		t.Fatalf("p2 choose_tire retry: %v", err)
	}
	_ = readNextStateUpdate()

	snap = r.Snapshot()
	if _, err := r.ExecutePilotAction(tokens[firstPID], snap.Seq, engine.ActionInput{
		Type: engine.ActionRollLaunch,
	}); err != nil {
		t.Fatalf("p1 roll_launch: %v", err)
	}
	_ = readNextStateUpdate()

	// Undo MUST be explicitly blocked after revealed 2d6 launch roll!
	if ex := r.HostExtras(); ex.CanUndo || ex.UndoDepth != 0 || !ex.UndoBlockedByLaunch {
		t.Fatalf("expected undo blocked after 2d6 launch roll, got %+v", ex)
	}
	code, body = doHostPost(t, ts, "/api/v1/host/undo")
	if code != http.StatusConflict || !strings.Contains(string(body), "UNDO_BLOCKED_LAUNCH_ROLL") {
		t.Fatalf("expected 409 UNDO_BLOCKED_LAUNCH_ROLL after 2d6, got %d: %s", code, body)
	}
	if err := v.ValidateProtocolDef("ErrorEnvelope", body); err != nil {
		t.Fatalf("invalid ErrorEnvelope on blocked undo: %v", err)
	}

	// p2 rolls launch -> enters PhaseRacing
	snap = r.Snapshot()
	if _, err := r.ExecutePilotAction(tokens[secondPID], snap.Seq, engine.ActionInput{
		Type: engine.ActionRollLaunch,
	}); err != nil {
		t.Fatalf("p2 roll_launch: %v", err)
	}
	_ = readNextStateUpdate()

	// Record positions right after launch, then execute 2 racing moves
	preMoveState := r.RaceState()
	preMoveLogLen := len(r.RaceEventLog())
	for step := 0; step < 2; step++ {
		s := r.Snapshot()
		active := s.Race.(*engine.RaceView).ActivePilotID
		acts := r.AvailableActionsForPilot(tokens[active])
		if len(acts) == 0 {
			t.Fatalf("step %d: expected move actions for %s", step, active)
		}
		if _, err := r.ExecutePilotAction(tokens[active], s.Seq, engine.ActionInput{
			Type:      engine.ActionMove,
			Gear:      acts[0].Gear,
			Direction: acts[0].Direction,
			UseBrake:  acts[0].UseBrake,
		}); err != nil {
			t.Fatalf("step %d move: %v", step, err)
		}
		_ = readNextStateUpdate()
	}

	// GET /api/v1/host/status reports canUndo=true, undoDepth=2
	statusReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/host/status", nil)
	statusReq.Host = "127.0.0.1:8080"
	statusResp, err := ts.Client.Do(statusReq)
	if err != nil {
		t.Fatalf("GET /api/v1/host/status: %v", err)
	}
	statusBody, _ := io.ReadAll(statusResp.Body)
	statusResp.Body.Close()
	if statusResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on host/status, got %d: %s", statusResp.StatusCode, statusBody)
	}
	if err := v.ValidateProtocolDef("HostExtras", statusBody); err != nil {
		t.Fatalf("HostExtras schema mismatch: %v", err)
	}
	var extras room.HostExtras
	_ = json.Unmarshal(statusBody, &extras)
	if !extras.CanUndo || extras.UndoDepth != 2 {
		t.Fatalf("expected canUndo=true undoDepth=2, got %+v", extras)
	}

	// Undo both moves step-by-step -> returns to exact preMoveState & preMoveLogLen
	for i := 0; i < 2; i++ {
		code, body = doHostPost(t, ts, "/api/v1/host/undo")
		if code != http.StatusOK {
			t.Fatalf("undo %d failed: %d %s", i, code, body)
		}
		_ = readNextStateUpdate()
	}
	restored := r.RaceState()
	for i := range preMoveState.Cars {
		if restored.Cars[i].Q != preMoveState.Cars[i].Q || restored.Cars[i].R != preMoveState.Cars[i].R || restored.Cars[i].Gear != preMoveState.Cars[i].Gear {
			t.Fatalf("car %s not restored after 2 undos: got (%d,%d g=%d) want (%d,%d g=%d)",
				restored.Cars[i].PilotID, restored.Cars[i].Q, restored.Cars[i].R, restored.Cars[i].Gear,
				preMoveState.Cars[i].Q, preMoveState.Cars[i].R, preMoveState.Cars[i].Gear)
		}
	}
	if len(r.RaceEventLog()) != preMoveLogLen {
		t.Fatalf("expected RaceEventLog len %d after undoing 2 moves, got %d", preMoveLogLen, len(r.RaceEventLog()))
	}

	// Trying to undo a 3rd time MUST hit the 2d6 barrier and NOT revert launch rolls!
	code, body = doHostPost(t, ts, "/api/v1/host/undo")
	if code != http.StatusConflict || !strings.Contains(string(body), "UNDO_BLOCKED_LAUNCH_ROLL") {
		t.Fatalf("expected 3rd undo to hit 2d6 barrier, got %d: %s", code, body)
	}
}

func TestHostTransferTokenSingleUseAndOldSessionInvalidation(t *testing.T) {
	srv, r, v := newDeterministicTestStack(t, 44)
	ts := startInMemoryServer(t, srv.Handler())
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/v1"
	dialOpts := &websocket.DialOptions{HTTPClient: ts.Client}

	p1, _ := r.JoinPilot("Ayrton", "yellow")
	p2, _ := r.JoinPilot("Alain", "red")
	tokens := map[string]string{p1.PilotID: p1.Token, p2.PilotID: p2.Token}
	advanceToRacing(t, r, tokens)

	// LAN cannot generate transfer token
	lanReq := httptest.NewRequest(http.MethodPost, "http://192.168.1.42:8080/api/v1/host/pilots/"+p1.PilotID+"/transfer", nil)
	lanReq.RemoteAddr = "192.168.1.99:55000"
	lanReq.Host = "192.168.1.42:8080"
	lanRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(lanRec, lanReq)
	if lanRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for LAN transfer request, got %d", lanRec.Code)
	}

	// Connect old phone WS for p1
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	oldWS, _, err := websocket.Dial(ctx, wsURL, dialOpts)
	if err != nil {
		t.Fatalf("dial old p1 ws: %v", err)
	}
	defer oldWS.Close(websocket.StatusNormalClosure, "done")
	_, _, _ = oldWS.Read(ctx) // snapshot
	authBytes, _ := json.Marshal(map[string]any{"type": "auth", "token": p1.Token})
	_ = oldWS.Write(ctx, websocket.MessageText, authBytes)
	_, _, _ = oldWS.Read(ctx) // auth_ok
	_, _, _ = oldWS.Read(ctx) // authed snapshot

	preTransferCar := r.RaceState().CarByPilotID(p1.PilotID)

	// Host generates one-time transfer token for p1
	code, body := doHostPost(t, ts, "/api/v1/host/pilots/"+p1.PilotID+"/transfer")
	if code != http.StatusOK {
		t.Fatalf("expected 200 generating transfer token, got %d: %s", code, body)
	}
	if err := v.ValidateProtocolDef("HostTransferResponse", body); err != nil {
		t.Fatalf("HostTransferResponse schema mismatch: %v\nbody=%s", err, body)
	}
	var tr room.TransferResult
	_ = json.Unmarshal(body, &tr)
	if tr.PilotID != p1.PilotID || tr.TransferToken == "" || !strings.Contains(tr.URL, "/play?transfer="+tr.TransferToken) {
		t.Fatalf("unexpected transfer response: %+v", tr)
	}

	// Old phone WS immediately receives error frame notifying session invalidation
	gotInvalidated := false
	for i := 0; i < 6; i++ {
		_, data, err := oldWS.Read(ctx)
		if err != nil {
			t.Fatalf("read oldWS: %v", err)
		}
		if err := v.ValidateProtocolDef("WsServerFrame", data); err != nil {
			t.Fatalf("WsServerFrame mismatch: %v\nframe=%s", err, data)
		}
		var f map[string]any
		_ = json.Unmarshal(data, &f)
		if f["type"] == "error" {
			errObj := f["error"].(map[string]any)
			if errObj["code"] == "SESSION_TRANSFERRED" {
				gotInvalidated = true
				break
			}
		}
	}
	if !gotInvalidated {
		t.Fatal("expected old phone WS to receive SESSION_TRANSFERRED error immediately")
	}

	// Old token immediately fails HTTP requests with 401
	snap := r.Snapshot()
	oldPayload, _ := json.Marshal(map[string]any{
		"expectedSeq": snap.Seq,
		"action":      map[string]any{"type": "stay_stopped"},
	})
	oldReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/pilot/action", bytes.NewReader(oldPayload))
	oldReq.Header.Set("Authorization", "Bearer "+p1.Token)
	oldReq.Header.Set("Content-Type", "application/json")
	oldResp, _ := ts.Client.Do(oldReq)
	oldResp.Body.Close()
	if oldResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalidated old token, got %d", oldResp.StatusCode)
	}

	// New phone consumes one-time transfer token via POST /api/v1/session/transfer (CORS open)
	claimPayload, _ := json.Marshal(map[string]any{"transferToken": tr.TransferToken})
	claimResp, err := ts.Client.Post(ts.URL+"/api/v1/session/transfer", "application/json", bytes.NewReader(claimPayload))
	if err != nil {
		t.Fatalf("POST /api/v1/session/transfer: %v", err)
	}
	claimBody, _ := io.ReadAll(claimResp.Body)
	claimResp.Body.Close()
	if claimResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 claiming transfer, got %d: %s", claimResp.StatusCode, claimBody)
	}
	if got := claimResp.Header.Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("expected open CORS '*' on /api/v1/session/transfer, got %q", got)
	}
	if err := v.ValidateProtocolDef("SessionJoinResponse", claimBody); err != nil {
		t.Fatalf("SessionJoinResponse schema mismatch on transfer: %v\nbody=%s", err, claimBody)
	}
	var claimed room.JoinResult
	_ = json.Unmarshal(claimBody, &claimed)
	if claimed.PilotID != p1.PilotID || claimed.Token == "" || claimed.Token == p1.Token {
		t.Fatalf("expected rotated token for same pilotId, got %+v", claimed)
	}

	// Reusing the transfer token a second time MUST fail (single-use)!
	reuseResp, _ := ts.Client.Post(ts.URL+"/api/v1/session/transfer", "application/json", bytes.NewReader(claimPayload))
	reuseBody, _ := io.ReadAll(reuseResp.Body)
	reuseResp.Body.Close()
	if reuseResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on reused transfer token, got %d: %s", reuseResp.StatusCode, reuseBody)
	}
	if err := v.ValidateProtocolDef("ErrorEnvelope", reuseBody); err != nil {
		t.Fatalf("invalid ErrorEnvelope on reused transfer: %v", err)
	}

	// Car state preserved intact and new token works for racing actions!
	postTransferCar := r.RaceState().CarByPilotID(p1.PilotID)
	if postTransferCar.Q != preTransferCar.Q || postTransferCar.R != preTransferCar.R || postTransferCar.Gear != preTransferCar.Gear || postTransferCar.TireType != preTransferCar.TireType {
		t.Fatalf("car state changed during transfer: before=%+v after=%+v", preTransferCar, postTransferCar)
	}
	if _, ok := r.AuthenticatePilot(claimed.Token); !ok {
		t.Fatal("expected new token to authenticate pilot cleanly")
	}
}

func TestHostAbandonFinishEarlyCancelNewRaceAndReset(t *testing.T) {
	srv, r, v := newDeterministicTestStack(t, 55)
	ts := startInMemoryServer(t, srv.Handler())
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/v1"
	dialOpts := &websocket.DialOptions{HTTPClient: ts.Client}

	p1, _ := r.JoinPilot("Ayrton", "yellow")
	p2, _ := r.JoinPilot("Alain", "red")
	p3, _ := r.JoinPilot("Nelson", "blue")
	tokens := map[string]string{p1.PilotID: p1.Token, p2.PilotID: p2.Token, p3.PilotID: p3.Token}
	advanceToRacing(t, r, tokens)

	// Connect p1 WS so we can also verify ROOM_RESET invalidation later
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p1WS, _, err := websocket.Dial(ctx, wsURL, dialOpts)
	if err != nil {
		t.Fatalf("dial p1 ws: %v", err)
	}
	defer p1WS.Close(websocket.StatusNormalClosure, "done")
	_, _, _ = p1WS.Read(ctx)
	authBytes, _ := json.Marshal(map[string]any{"type": "auth", "token": p1.Token})
	_ = p1WS.Write(ctx, websocket.MessageText, authBytes)
	_, _, _ = p1WS.Read(ctx) // auth_ok
	_, _, _ = p1WS.Read(ctx) // authed snapshot

	// 1. Declare manual abandonment on active pilot -> car removed, turn advances cleanly!
	rv := r.Snapshot().Race.(*engine.RaceView)
	firstAbandon := rv.ActivePilotID
	code, body := doHostPost(t, ts, "/api/v1/host/pilots/"+firstAbandon+"/abandon")
	if code != http.StatusOK {
		t.Fatalf("expected 200 abandoning %s, got %d: %s", firstAbandon, code, body)
	}
	if err := v.ValidateProtocolDef("PilotActionResponse", body); err != nil {
		t.Fatalf("abandon response schema mismatch: %v\nbody=%s", err, body)
	}
	rv = r.Snapshot().Race.(*engine.RaceView)
	if rv.ActivePilotID == firstAbandon || rv.ActivePilotID == "" {
		t.Fatalf("expected turn to advance past abandoned pilot %s, got %q", firstAbandon, rv.ActivePilotID)
	}

	// 2. Declare manual abandonment on second pilot -> reverse elimination order!
	secondAbandon := rv.ActivePilotID
	code, body = doHostPost(t, ts, "/api/v1/host/pilots/"+secondAbandon+"/abandon")
	if code != http.StatusOK {
		t.Fatalf("expected 200 abandoning %s, got %d: %s", secondAbandon, code, body)
	}
	rv = r.Snapshot().Race.(*engine.RaceView)
	// Standings: P1 = active car, P2 = secondAbandon (eliminated later), P3 = firstAbandon (eliminated first)!
	if len(rv.Standings) != 3 {
		t.Fatalf("expected 3 standings, got %d", len(rv.Standings))
	}
	if rv.Standings[1].PilotID != secondAbandon || rv.Standings[2].PilotID != firstAbandon {
		t.Fatalf("expected reverse elimination order [active, %s, %s], got %+v", secondAbandon, firstAbandon, rv.Standings)
	}

	// 3. Finish race early -> phase=finished, A-15 standings preserved!
	code, body = doHostPost(t, ts, "/api/v1/host/finish-early")
	if code != http.StatusOK {
		t.Fatalf("expected 200 on finish-early, got %d: %s", code, body)
	}
	if err := v.ValidateProtocolDef("PilotActionResponse", body); err != nil {
		t.Fatalf("finish-early schema mismatch: %v\nbody=%s", err, body)
	}
	snap := r.Snapshot()
	if snap.Phase != room.PhaseFinished {
		t.Fatalf("expected PhaseFinished after finish-early, got %s", snap.Phase)
	}
	rv = snap.Race.(*engine.RaceView)
	if rv.FinishReason != "host_early_finish" {
		t.Fatalf("expected finishReason=host_early_finish, got %q", rv.FinishReason)
	}

	// 4. New Race (Same Group) -> returns to Lobby preserving names, colors, AND tokens!
	code, body = doHostPost(t, ts, "/api/v1/host/new-race")
	if code != http.StatusOK {
		t.Fatalf("expected 200 on new-race, got %d: %s", code, body)
	}
	if err := v.ValidateProtocolDef("PilotActionResponse", body); err != nil {
		t.Fatalf("new-race schema mismatch: %v\nbody=%s", err, body)
	}
	snap = r.Snapshot()
	if snap.Phase != room.PhaseLobby || snap.Race != nil || len(snap.Pilots) != 3 {
		t.Fatalf("expected lobby with 3 preserved pilots and nil race, got phase=%s pilots=%d race=%v", snap.Phase, len(snap.Pilots), snap.Race)
	}
	for pid, tok := range tokens {
		if _, ok := r.AuthenticatePilot(tok); !ok {
			t.Fatalf("expected token for %s to remain valid after new-race", pid)
		}
	}

	// 5. Start a new race, then Cancel back to Lobby without standings (preserving pilots)
	if _, err := r.StartRace(); err != nil {
		t.Fatalf("StartRace #2: %v", err)
	}
	code, body = doHostPost(t, ts, "/api/v1/host/cancel")
	if code != http.StatusOK {
		t.Fatalf("expected 200 on host/cancel, got %d: %s", code, body)
	}
	if err := v.ValidateProtocolDef("PilotActionResponse", body); err != nil {
		t.Fatalf("cancel schema mismatch: %v\nbody=%s", err, body)
	}
	snap = r.Snapshot()
	if snap.Phase != room.PhaseLobby || snap.Race != nil || len(snap.Pilots) != 3 {
		t.Fatalf("expected lobby with 3 preserved pilots after cancel, got phase=%s pilots=%d", snap.Phase, len(snap.Pilots))
	}

	// 6. Reset Room -> clears all seats and invalidates all old tokens!
	code, body = doHostPost(t, ts, "/api/v1/host/reset")
	if code != http.StatusOK {
		t.Fatalf("expected 200 on host/reset, got %d: %s", code, body)
	}
	if err := v.ValidateProtocolDef("PilotActionResponse", body); err != nil {
		t.Fatalf("reset schema mismatch: %v\nbody=%s", err, body)
	}
	snap = r.Snapshot()
	if snap.Phase != room.PhaseLobby || len(snap.Pilots) != 0 {
		t.Fatalf("expected empty lobby after reset, got phase=%s pilots=%d", snap.Phase, len(snap.Pilots))
	}
	for pid, tok := range tokens {
		if _, ok := r.AuthenticatePilot(tok); ok {
			t.Fatalf("expected token for %s to be invalidated after reset", pid)
		}
	}
}

func TestAllHostRoutesRejectLANBadHostAndBadOrigin(t *testing.T) {
	srv, _, v := newDeterministicTestStack(t, 66)
	h := srv.Handler()

	routes := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/host/status"},
		{http.MethodPatch, "/api/v1/host/settings"},
		{http.MethodPost, "/api/v1/host/start"},
		{http.MethodPost, "/api/v1/host/pause"},
		{http.MethodPost, "/api/v1/host/resume"},
		{http.MethodPost, "/api/v1/host/undo"},
		{http.MethodPost, "/api/v1/host/finish-early"},
		{http.MethodPost, "/api/v1/host/cancel"},
		{http.MethodPost, "/api/v1/host/new-race"},
		{http.MethodPost, "/api/v1/host/reset"},
		{http.MethodDelete, "/api/v1/host/pilots/pilot-1"},
		{http.MethodPost, "/api/v1/host/pilots/pilot-1/transfer"},
		{http.MethodPost, "/api/v1/host/pilots/pilot-1/abandon"},
		{http.MethodGet, "/api/v1/host/tracks"},
		{http.MethodPost, "/api/v1/host/tracks/select"},
		{http.MethodPost, "/api/v1/host/tracks/upload"},
		{http.MethodGet, "/host"},
		{http.MethodGet, "/host/"},
		{http.MethodGet, "/host.html"},
	}

	vectors := []struct {
		name   string
		remote string
		host   string
		origin string
	}{
		{"LAN", "192.168.1.50:55555", "192.168.1.42:8080", "http://192.168.1.42:8080"},
		{"BadHost", "127.0.0.1:55555", "evil.example:8080", "http://localhost:8080"},
		{"BadOrigin", "127.0.0.1:55555", "localhost:8080", "http://evil.example"},
	}

	for _, rt := range routes {
		for _, vec := range vectors {
			t.Run(rt.method+"_"+rt.path+"_"+vec.name, func(t *testing.T) {
				req := httptest.NewRequest(rt.method, "http://"+vec.host+rt.path, nil)
				req.RemoteAddr = vec.remote
				req.Host = vec.host
				req.Header.Set("Origin", vec.origin)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if rec.Code != http.StatusForbidden {
					t.Fatalf("expected 403, got %d (body=%s)", rec.Code, rec.Body.String())
				}
				if acao := rec.Header().Get("Access-Control-Allow-Origin"); acao != "" {
					t.Fatalf("host route leaked Access-Control-Allow-Origin=%q", acao)
				}
				if err := v.ValidateProtocolDef("ErrorEnvelope", rec.Body.Bytes()); err != nil {
					t.Fatalf("invalid ErrorEnvelope: %v", err)
				}
			})
		}
	}
}

func TestHostCommandsOptionalExpectedSeq(t *testing.T) {
	srv, r, v := newDeterministicTestStack(t, 77)
	ts := startInMemoryServer(t, srv.Handler())

	doHostJSON := func(method, path, body string) (int, []byte) {
		t.Helper()
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req, err := http.NewRequest(method, ts.URL+path, reader)
		if err != nil {
			t.Fatalf("new req %s %s: %v", method, path, err)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := ts.Client.Do(req)
		if err != nil {
			t.Fatalf("do %s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}

	assertStale := func(label string, code int, body []byte) {
		t.Helper()
		if code != http.StatusConflict {
			t.Fatalf("%s: expected 409 Conflict, got %d: %s", label, code, body)
		}
		if err := v.ValidateProtocolDef("ErrorEnvelope", body); err != nil {
			t.Fatalf("%s: invalid ErrorEnvelope: %v", label, err)
		}
		if !strings.Contains(string(body), `"STALE_STATE"`) {
			t.Fatalf("%s: expected STALE_STATE code, got %s", label, body)
		}
	}

	// Join 2 pilots so seq > 0.
	p1, err := r.JoinPilot("Ayrton", "yellow")
	if err != nil {
		t.Fatalf("join p1: %v", err)
	}
	p2, err := r.JoinPilot("Alain", "red")
	if err != nil {
		t.Fatalf("join p2: %v", err)
	}

	curSeq := r.Snapshot().Seq
	staleBody := fmt.Sprintf(`{"expectedSeq":%d}`, curSeq+99)
	matchBody := fmt.Sprintf(`{"expectedSeq":%d}`, curSeq)

	// 1. PATCH /api/v1/host/settings: stale -> 409, matching -> 200, omitted -> 200
	code, body := doHostJSON(http.MethodPatch, "/api/v1/host/settings", fmt.Sprintf(`{"totalLaps":5,"expectedSeq":%d}`, curSeq+99))
	assertStale("settings stale", code, body)

	code, body = doHostJSON(http.MethodPatch, "/api/v1/host/settings", fmt.Sprintf(`{"totalLaps":5,"expectedSeq":%d}`, curSeq))
	if code != http.StatusOK {
		t.Fatalf("settings matching expectedSeq: expected 200, got %d: %s", code, body)
	}

	// 2. POST /api/v1/host/tracks/select: stale -> 409, matching -> 200
	curSeq = r.Snapshot().Seq
	code, body = doHostJSON(http.MethodPost, "/api/v1/host/tracks/select", fmt.Sprintf(`{"trackId":"interlagos-f1","expectedSeq":%d}`, curSeq+50))
	assertStale("tracks/select stale", code, body)

	code, body = doHostJSON(http.MethodPost, "/api/v1/host/tracks/select", fmt.Sprintf(`{"trackId":"interlagos-f1","expectedSeq":%d}`, curSeq))
	if code != http.StatusOK {
		t.Fatalf("tracks/select matching expectedSeq: expected 200, got %d: %s", code, body)
	}

	// 3. Stale expectedSeq on Lobby/upload/autosave/pilot host routes
	curSeq = r.Snapshot().Seq
	staleBody = fmt.Sprintf(`{"expectedSeq":%d}`, curSeq+99)
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/v1/host/start", staleBody},
		{http.MethodDelete, "/api/v1/host/pilots/" + p2.PilotID, staleBody},
		{http.MethodPost, "/api/v1/host/pilots/" + p1.PilotID + "/transfer", staleBody},
		{http.MethodPost, "/api/v1/host/reset", staleBody},
		{http.MethodPost, "/api/v1/host/autosave/resume", staleBody},
		{http.MethodDelete, "/api/v1/host/autosave", staleBody},
		{http.MethodPost, fmt.Sprintf("/api/v1/host/save/load?expectedSeq=%d", curSeq+99), `{}`},
		{http.MethodPost, fmt.Sprintf("/api/v1/host/tracks/upload?expectedSeq=%d", curSeq+99), `{}`},
	} {
		code, body = doHostJSON(tc.method, tc.path, tc.body)
		assertStale(tc.method+" "+tc.path, code, body)
	}

	// 4. Start with matching expectedSeq -> 200
	matchBody = fmt.Sprintf(`{"expectedSeq":%d}`, r.Snapshot().Seq)
	code, body = doHostJSON(http.MethodPost, "/api/v1/host/start", matchBody)
	if code != http.StatusOK {
		t.Fatalf("start matching expectedSeq: expected 200, got %d: %s", code, body)
	}

	// 5. Active-race host commands with stale expectedSeq -> 409 STALE_STATE
	curSeq = r.Snapshot().Seq
	staleBody = fmt.Sprintf(`{"expectedSeq":%d}`, curSeq+99)
	for _, path := range []string{
		"/api/v1/host/pause",
		"/api/v1/host/resume",
		"/api/v1/host/undo",
		"/api/v1/host/finish-early",
		"/api/v1/host/cancel",
		"/api/v1/host/new-race",
		"/api/v1/host/pilots/" + p2.PilotID + "/abandon",
	} {
		code, body = doHostJSON(http.MethodPost, path, staleBody)
		assertStale("POST "+path, code, body)
	}

	// 6. Pause with matching expectedSeq -> 200, resume rejects unknown {"force":true} with 400, resume with matching expectedSeq -> 200
	code, body = doHostJSON(http.MethodPost, "/api/v1/host/pause", fmt.Sprintf(`{"expectedSeq":%d}`, r.Snapshot().Seq))
	if code != http.StatusOK {
		t.Fatalf("pause matching expectedSeq: expected 200, got %d: %s", code, body)
	}
	code, body = doHostJSON(http.MethodPost, "/api/v1/host/resume", `{"force":true}`)
	if code != http.StatusBadRequest {
		t.Fatalf("resume with removed force field: expected 400, got %d: %s", code, body)
	}
	code, body = doHostJSON(http.MethodPost, "/api/v1/host/resume", fmt.Sprintf(`{"expectedSeq":%d}`, r.Snapshot().Seq))
	if code != http.StatusOK {
		t.Fatalf("resume matching expectedSeq: expected 200, got %d: %s", code, body)
	}
}
