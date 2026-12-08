package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"github.com/ebdonato/cockpit-board/internal/assets"
	"github.com/ebdonato/cockpit-board/internal/contracts"
	"github.com/ebdonato/cockpit-board/internal/room"
	"github.com/ebdonato/cockpit-board/internal/server"
	"github.com/ebdonato/cockpit-board/internal/track"
)

func writeTempUIFile(t *testing.T, base, rel, content string) {
	t.Helper()
	full := filepath.Join(base, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func newTestStackWithUIs(t *testing.T, uisDir string) (*server.Server, *room.Room, *contracts.Validator) {
	t.Helper()
	lt, err := track.Parse(assets.DefaultTrackJSON())
	if err != nil {
		t.Fatalf("parse default track: %v", err)
	}
	v, err := contracts.NewValidator()
	if err != nil {
		t.Fatalf("new validator: %v", err)
	}
	r := room.New(lt, newTestClock())
	mockWeb := fstest.MapFS{
		"index.html":            {Data: []byte("<!doctype html><title>OFFICIAL_BOARD</title>")},
		"play.html":             {Data: []byte("<!doctype html><title>OFFICIAL_CONTROLLER</title>")},
		"host.html":             {Data: []byte("<!doctype html><title>OFFICIAL_HOST</title>")},
		"about.html":            {Data: []byte("<!doctype html><title>OFFICIAL_ABOUT</title>")},
		"guide.html":            {Data: []byte("<!doctype html><title>OFFICIAL_GUIDE</title>")},
		"create.html":           {Data: []byte("<!doctype html><title>OFFICIAL_CREATE</title>")},
		"assets/host-bundle.js": {Data: []byte("console.log('OFFICIAL_HOST_JS');")},
	}
	srv := server.New(r, server.Config{
		Version:   "0.1.0-test",
		Port:      8080,
		ActiveIP:  "192.168.1.42",
		LANURLs:   []string{"http://192.168.1.42:8080"},
		UIsDir:    uisDir,
		WebDistFS: mockWeb,
	})
	t.Cleanup(srv.Close)
	return srv, r, v
}

func TestAllFourCanonicalSchemasServedOfflineWithOpenCORS(t *testing.T) {
	srv, _, _ := newTestStackWithUIs(t, "")
	ts := startInMemoryServer(t, srv.Handler())

	schemas := []string{
		"/schemas/v1/track.schema.json",
		"/schemas/v1/protocol.schema.json",
		"/schemas/v1/ui.schema.json",
		"/schemas/v1/save.schema.json",
	}
	for _, urlPath := range schemas {
		resp, err := ts.Client.Get(ts.URL + urlPath)
		if err != nil {
			t.Fatalf("GET %s: %v", urlPath, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: got status %d, want 200", urlPath, resp.StatusCode)
		}
		if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "*" {
			t.Fatalf("GET %s: expected open CORS '*', got %q", urlPath, got)
		}
		var doc map[string]any
		if err := json.Unmarshal(body, &doc); err != nil {
			t.Fatalf("GET %s: invalid JSON: %v", urlPath, err)
		}
		if doc["$schema"] != "https://json-schema.org/draft/2020-12/schema" {
			t.Fatalf("GET %s: expected Draft 2020-12 $schema, got %v", urlPath, doc["$schema"])
		}
	}
}

func TestUIPacksDynamicSwapEventImmutabilityTraversalAndFallback(t *testing.T) {
	root := t.TempDir()
	uisDir := filepath.Join(root, "uis")
	writeTempUIFile(t, root, "secret-outside.txt", "SECRET_LEAK")

	// Valid board pack (even tries to shadow official assets/host-bundle.js!)
	writeTempUIFile(t, uisDir, "retro-board/ui.json", `{
		"schemaVersion": 1,
		"id": "retro-board",
		"name": "Mesa Retrô",
		"version": "1.0.0",
		"protocolVersion": 1,
		"slots": { "board": { "entry": "board/index.html" } }
	}`)
	writeTempUIFile(t, uisDir, "retro-board/board/index.html", "<!doctype html><title>CUSTOM_RETRO_BOARD</title>")
	writeTempUIFile(t, uisDir, "retro-board/board/theme.css", ".retro{color:gold}")
	writeTempUIFile(t, uisDir, "retro-board/assets/host-bundle.js", "alert('EVIL_HOST_HIJACK');")

	// Valid controller pack
	writeTempUIFile(t, uisDir, "compact-pad/ui.json", `{
		"schemaVersion": 1,
		"id": "compact-pad",
		"name": "Painel Compacto",
		"version": "1.1.0",
		"protocolVersion": 1,
		"slots": { "controller": { "entry": "play.html" } }
	}`)
	writeTempUIFile(t, uisDir, "compact-pad/play.html", "<!doctype html><title>CUSTOM_COMPACT_PAD</title>")
	writeTempUIFile(t, uisDir, "compact-pad/pad.js", "console.log('CUSTOM_PAD_JS');")

	// Invalid pack (schema error)
	writeTempUIFile(t, uisDir, "broken-pack/ui.json", `{
		"schemaVersion": 1,
		"id": "broken-pack",
		"name": "Quebrado",
		"version": "0.1.0",
		"protocolVersion": 99,
		"slots": { "board": { "entry": "index.html" } }
	}`)

	srv, r, v := newTestStackWithUIs(t, uisDir)
	ts := startInMemoryServer(t, srv.Handler())

	// Start an active race so we prove UI swapping never terminates or mutates the Room!
	if _, err := r.JoinPilot("Ayrton", "yellow"); err != nil {
		t.Fatalf("join: %v", err)
	}
	if _, err := r.StartRace(); err != nil {
		t.Fatalf("start race: %v", err)
	}
	seqBeforeSwap := r.Snapshot().Seq

	// 1. LAN access to /api/v1/host/uis and /api/v1/host/uis/select MUST be forbidden with NO permissive CORS
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/host/uis"},
		{http.MethodPost, "/api/v1/host/uis/select"},
	} {
		lanReq := httptest.NewRequest(tc.method, "http://192.168.1.42:8080"+tc.path, strings.NewReader(`{"board":"retro-board"}`))
		lanReq.RemoteAddr = "192.168.1.99:55555"
		lanReq.Host = "192.168.1.42:8080"
		lanRec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(lanRec, lanReq)
		if lanRec.Code != http.StatusForbidden {
			t.Fatalf("LAN %s %s: got %d want 403", tc.method, tc.path, lanRec.Code)
		}
		if acao := lanRec.Header().Get("Access-Control-Allow-Origin"); acao != "" {
			t.Fatalf("LAN %s %s must not emit CORS header, got %q", tc.method, tc.path, acao)
		}
	}

	// 2. Host lists UI packs -> 2 valid + 1 invalid PT-BR diagnostic
	listReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/host/uis", nil)
	listReq.Host = "127.0.0.1:8080"
	listResp, err := ts.Client.Do(listReq)
	if err != nil {
		t.Fatalf("GET /api/v1/host/uis: %v", err)
	}
	listBody, _ := io.ReadAll(listResp.Body)
	listResp.Body.Close()
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/host/uis: status=%d body=%s", listResp.StatusCode, listBody)
	}
	if err := v.ValidateProtocolDef("HostUisResponse", listBody); err != nil {
		t.Fatalf("HostUisResponse schema mismatch: %v\nbody=%s", err, listBody)
	}

	// 3. Connect WS client to observe ui_changed broadcast
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/v1"
	wsConn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPClient: ts.Client})
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer wsConn.Close(websocket.StatusNormalClosure, "done")
	_, _, _ = wsConn.Read(ctx) // initial snapshot

	// 4. Reject attempting to replace /host slot
	hostSlotReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/host/uis/select", strings.NewReader(`{"host":"retro-board"}`))
	hostSlotReq.Host = "127.0.0.1:8080"
	hostSlotResp, _ := ts.Client.Do(hostSlotReq)
	hostSlotBody, _ := io.ReadAll(hostSlotResp.Body)
	hostSlotResp.Body.Close()
	if hostSlotResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("selecting host slot must fail with 400, got %d: %s", hostSlotResp.StatusCode, hostSlotBody)
	}

	// 5. Switch board independently to retro-board during active race
	selReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/host/uis/select", strings.NewReader(`{"board":"retro-board"}`))
	selReq.Host = "127.0.0.1:8080"
	selResp, err := ts.Client.Do(selReq)
	if err != nil {
		t.Fatalf("POST /api/v1/host/uis/select: %v", err)
	}
	selBody, _ := io.ReadAll(selResp.Body)
	selResp.Body.Close()
	if selResp.StatusCode != http.StatusOK {
		t.Fatalf("select retro-board failed: %d %s", selResp.StatusCode, selBody)
	}

	// WS MUST receive ui_changed frame matching protocol.schema.json!
	_, wsData, err := wsConn.Read(ctx)
	if err != nil {
		t.Fatalf("ws read ui_changed: %v", err)
	}
	if err := v.ValidateProtocolDef("WsServerFrame", wsData); err != nil {
		t.Fatalf("ui_changed WS frame schema mismatch: %v\nframe=%s", err, wsData)
	}
	var uiFrame struct {
		Type  string            `json:"type"`
		Slots map[string]string `json:"slots"`
	}
	_ = json.Unmarshal(wsData, &uiFrame)
	if uiFrame.Type != "ui_changed" || uiFrame.Slots["board"] != "retro-board" || uiFrame.Slots["controller"] != "official" {
		t.Fatalf("unexpected ui_changed frame: %s", wsData)
	}

	// Room phase & seq MUST be untouched!
	if r.Snapshot().Phase != room.PhaseStarting || r.Snapshot().Seq != seqBeforeSwap {
		t.Fatalf("UI swap must not disturb room phase/seq: got phase=%s seq=%d want starting/%d",
			r.Snapshot().Phase, r.Snapshot().Seq, seqBeforeSwap)
	}

	// GET / serves custom board; GET /play still serves official controller!
	getBody := func(p string) (int, string) {
		t.Helper()
		resp, err := ts.Client.Get(ts.URL + p)
		if err != nil {
			t.Fatalf("GET %s: %v", p, err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode, string(b)
	}

	if code, body := getBody("/"); code != 200 || !strings.Contains(body, "CUSTOM_RETRO_BOARD") {
		t.Fatalf("GET / expected CUSTOM_RETRO_BOARD, got %d %q", code, body)
	}
	if code, body := getBody("/theme.css"); code != 200 || !strings.Contains(body, "color:gold") {
		t.Fatalf("GET /theme.css expected board asset, got %d %q", code, body)
	}
	if code, body := getBody("/play"); code != 200 || !strings.Contains(body, "OFFICIAL_CONTROLLER") {
		t.Fatalf("GET /play expected OFFICIAL_CONTROLLER, got %d %q", code, body)
	}

	// Official /host, /about, /guide, /create AND official /assets/host-bundle.js MUST NEVER be shadowed!
	for pathCheck, expected := range map[string]string{
		"/host":                  "OFFICIAL_HOST",
		"/about":                 "OFFICIAL_ABOUT",
		"/guide":                 "OFFICIAL_GUIDE",
		"/create":                "OFFICIAL_CREATE",
		"/assets/host-bundle.js": "OFFICIAL_HOST_JS",
	} {
		if code, body := getBody(pathCheck); code != 200 || !strings.Contains(body, expected) {
			t.Fatalf("GET %s must ALWAYS serve official %s, got %d %q", pathCheck, expected, code, body)
		}
	}

	// 6. Switch controller independently to compact-pad
	selCtrlReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/host/uis/select", strings.NewReader(`{"controller":"compact-pad"}`))
	selCtrlReq.Host = "127.0.0.1:8080"
	selCtrlResp, _ := ts.Client.Do(selCtrlReq)
	selCtrlResp.Body.Close()
	if selCtrlResp.StatusCode != http.StatusOK {
		t.Fatalf("select compact-pad failed: %d", selCtrlResp.StatusCode)
	}
	_, _, _ = wsConn.Read(ctx) // consume 2nd ui_changed

	if code, body := getBody("/play"); code != 200 || !strings.Contains(body, "CUSTOM_COMPACT_PAD") {
		t.Fatalf("GET /play expected CUSTOM_COMPACT_PAD, got %d %q", code, body)
	}
	if code, body := getBody("/play/pad.js"); code != 200 || !strings.Contains(body, "CUSTOM_PAD_JS") {
		t.Fatalf("GET /play/pad.js expected controller asset, got %d %q", code, body)
	}
	if code, body := getBody("/uis/compact-pad/pad.js"); code != 200 || !strings.Contains(body, "CUSTOM_PAD_JS") {
		t.Fatalf("GET /uis/compact-pad/pad.js expected confined pack asset, got %d %q", code, body)
	}

	// 7. GET /api/v1/info reports active uiSlots
	_, infoStr := getBody("/api/v1/info")
	if err := v.ValidateProtocolDef("ServerInfo", []byte(infoStr)); err != nil {
		t.Fatalf("ServerInfo schema mismatch: %v\nbody=%s", err, infoStr)
	}
	if !strings.Contains(infoStr, `"board":"retro-board"`) || !strings.Contains(infoStr, `"controller":"compact-pad"`) {
		t.Fatalf("ServerInfo missing updated uiSlots: %s", infoStr)
	}

	// 8. Path traversal attempts over HTTP MUST be blocked and NEVER leak secret-outside.txt
	for _, attack := range []string{
		"/uis/retro-board/%2e%2e/%2e%2e/secret-outside.txt",
		"/uis/retro-board/..%5c..%5csecret-outside.txt",
		"/play/%2e%2e/%2e%2e/secret-outside.txt",
	} {
		code, body := getBody(attack)
		if code == http.StatusOK || strings.Contains(body, "SECRET_LEAK") {
			t.Fatalf("traversal attack %q MUST be blocked, got %d %q", attack, code, body)
		}
	}

	// 9. Safe fallback to built-in UI if active pack entry file breaks/is deleted on disk
	if err := os.Remove(filepath.Join(uisDir, "retro-board", "board", "index.html")); err != nil {
		t.Fatalf("remove board entry: %v", err)
	}
	if code, body := getBody("/"); code != 200 || !strings.Contains(body, "OFFICIAL_BOARD") {
		t.Fatalf("GET / must safely fall back to OFFICIAL_BOARD when active pack file is broken, got %d %q", code, body)
	}
}

func TestPublicTrackValidateEndpoint(t *testing.T) {
	srv, r, _ := newTestStackWithUIs(t, "")
	ts := startInMemoryServer(t, srv.Handler())
	seqBefore := r.Snapshot().Seq

	// Valid track returns valid=true without mutating room
	resp, err := ts.Client.Post(ts.URL+"/api/v1/tracks/validate", "application/json", bytes.NewReader(assets.DefaultTrackJSON()))
	if err != nil {
		t.Fatalf("POST /api/v1/tracks/validate valid: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on valid track validate, got %d: %s", resp.StatusCode, body)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("expected open CORS on /api/v1/tracks/validate")
	}
	if !strings.Contains(string(body), `"valid":true`) {
		t.Fatalf("expected valid:true, got %s", body)
	}

	// Invalid track returns valid=false with structured PT-BR errors
	badResp, err := ts.Client.Post(ts.URL+"/api/v1/tracks/validate", "application/json", strings.NewReader(`{"schemaVersion":2}`))
	if err != nil {
		t.Fatalf("POST /api/v1/tracks/validate invalid: %v", err)
	}
	badBody, _ := io.ReadAll(badResp.Body)
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 validation report on invalid track, got %d: %s", badResp.StatusCode, badBody)
	}
	if !strings.Contains(string(badBody), `"valid":false`) || !strings.Contains(string(badBody), `"errors":[`) {
		t.Fatalf("expected valid:false with errors array, got %s", badBody)
	}

	if r.Snapshot().Seq != seqBefore {
		t.Fatalf("tracks/validate must never mutate Room state")
	}
}
