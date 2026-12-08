package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/ebdonato/cockpit-board/internal/assets"
	"github.com/ebdonato/cockpit-board/internal/contracts"
	"github.com/ebdonato/cockpit-board/internal/room"
	"github.com/ebdonato/cockpit-board/internal/server"
	"github.com/ebdonato/cockpit-board/internal/track"
)

type pipeAddr struct{ s string }

func (a pipeAddr) Network() string { return "tcp" }
func (a pipeAddr) String() string  { return a.s }

type pipeConn struct {
	net.Conn
	local, remote net.Addr
}

func (c pipeConn) LocalAddr() net.Addr  { return c.local }
func (c pipeConn) RemoteAddr() net.Addr { return c.remote }

type pipeListener struct {
	ch     chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newPipeListener() *pipeListener {
	return &pipeListener{
		ch:     make(chan net.Conn, 32),
		closed: make(chan struct{}),
	}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *pipeListener) Addr() net.Addr { return pipeAddr{"127.0.0.1:8080"} }

func (l *pipeListener) DialContext(_ context.Context, _, _ string) (net.Conn, error) {
	select {
	case <-l.closed:
		return nil, net.ErrClosed
	default:
	}
	c1, c2 := net.Pipe()
	clientConn := pipeConn{Conn: c1, local: pipeAddr{"127.0.0.1:50000"}, remote: pipeAddr{"127.0.0.1:8080"}}
	serverConn := pipeConn{Conn: c2, local: pipeAddr{"127.0.0.1:8080"}, remote: pipeAddr{"127.0.0.1:50000"}}
	select {
	case l.ch <- serverConn:
		return clientConn, nil
	case <-l.closed:
		_ = c1.Close()
		_ = c2.Close()
		return nil, net.ErrClosed
	}
}

type inMemoryHTTPServer struct {
	URL    string
	Client *http.Client
	srv    *http.Server
	ln     *pipeListener
}

func startInMemoryServer(t *testing.T, h http.Handler) *inMemoryHTTPServer {
	t.Helper()
	ln := newPipeListener()
	httpSrv := &http.Server{Handler: h}
	go func() { _ = httpSrv.Serve(ln) }()
	client := &http.Client{
		Transport: &http.Transport{
			DialContext: ln.DialContext,
		},
	}
	t.Cleanup(func() {
		client.CloseIdleConnections()
		_ = httpSrv.Close()
		_ = ln.Close()
	})
	return &inMemoryHTTPServer{
		URL:    "http://127.0.0.1:8080",
		Client: client,
		srv:    httpSrv,
		ln:     ln,
	}
}

type testTimer struct {
	clk     *testClock
	fireAt  time.Time
	fn      func()
	stopped bool
	fired   bool
}

func (t *testTimer) Stop() bool {
	t.clk.mu.Lock()
	defer t.clk.mu.Unlock()
	if t.stopped || t.fired {
		return false
	}
	t.stopped = true
	return true
}

type testClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*testTimer
}

func newTestClock() *testClock {
	return &testClock{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) AfterFunc(d time.Duration, f func()) room.Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	ft := &testTimer{clk: c, fireAt: c.now.Add(d), fn: f}
	c.timers = append(c.timers, ft)
	return ft
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	var ready []*testTimer
	for _, t := range c.timers {
		if !t.stopped && !t.fired && !t.fireAt.After(c.now) {
			t.fired = true
			ready = append(ready, t)
		}
	}
	c.mu.Unlock()
	for _, t := range ready {
		t.fn()
	}
}

func newTestStack(t *testing.T) (*server.Server, *room.Room, *testClock, *contracts.Validator) {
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
	r := room.New(lt, clk)
	srv := server.New(r, server.Config{
		Version:  "0.1.0-test",
		Port:     8080,
		ActiveIP: "192.168.1.42",
		LANURLs:  []string{"http://192.168.1.42:8080"},
	})
	t.Cleanup(srv.Close)
	return srv, r, clk, v
}

func TestPublicRoutesAndOpenCORS(t *testing.T) {
	srv, _, _, v := newTestStack(t)
	ts := startInMemoryServer(t, srv.Handler())

	// Preflight OPTIONS on public route
	req, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/v1/room", nil)
	req.Header.Set("Origin", "http://192.168.1.99:3000")
	resp, err := ts.Client.Do(req)
	if err != nil {
		t.Fatalf("options /api/v1/room: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 on OPTIONS, got %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("expected open CORS '*', got %q", got)
	}

	// GET /api/v1/info
	resp, err = ts.Client.Get(ts.URL + "/api/v1/info")
	if err != nil {
		t.Fatalf("get info: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/info status=%d body=%s", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("expected open CORS on /info, got %q", got)
	}
	if err := v.ValidateProtocolDef("ServerInfo", body); err != nil {
		t.Fatalf("ServerInfo schema mismatch: %v\nbody=%s", err, body)
	}

	// GET /api/v1/room
	resp, err = ts.Client.Get(ts.URL + "/api/v1/room")
	if err != nil {
		t.Fatalf("get room: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/room status=%d", resp.StatusCode)
	}
	if err := v.ValidateProtocolDef("RoomSnapshot", body); err != nil {
		t.Fatalf("RoomSnapshot schema mismatch: %v\nbody=%s", err, body)
	}

	// GET /api/v1/track
	resp, err = ts.Client.Get(ts.URL + "/api/v1/track")
	if err != nil {
		t.Fatalf("get track: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/track status=%d", resp.StatusCode)
	}
	if err := v.ValidateProtocolDef("TrackResponse", body); err != nil {
		t.Fatalf("TrackResponse schema mismatch: %v", err)
	}
}

func TestPilotSessionProfileAndErrorEnvelope(t *testing.T) {
	srv, _, _, v := newTestStack(t)
	ts := startInMemoryServer(t, srv.Handler())

	// Join pilot
	joinResp, err := ts.Client.Post(ts.URL+"/api/v1/session/join", "application/json", strings.NewReader(`{"name":"Ayrton","color":"yellow"}`))
	if err != nil {
		t.Fatalf("post join: %v", err)
	}
	joinBody, _ := io.ReadAll(joinResp.Body)
	joinResp.Body.Close()
	if joinResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", joinResp.StatusCode, joinBody)
	}
	if err := v.ValidateProtocolDef("SessionJoinResponse", joinBody); err != nil {
		t.Fatalf("SessionJoinResponse schema mismatch: %v", err)
	}
	var joined room.JoinResult
	_ = json.Unmarshal(joinBody, &joined)

	// Duplicate color fails with schema-valid PT-BR ErrorEnvelope
	dupResp, _ := ts.Client.Post(ts.URL+"/api/v1/session/join", "application/json", strings.NewReader(`{"name":"Alain","color":"yellow"}`))
	dupBody, _ := io.ReadAll(dupResp.Body)
	dupResp.Body.Close()
	if dupResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on duplicate color, got %d", dupResp.StatusCode)
	}
	if err := v.ValidateProtocolDef("ErrorEnvelope", dupBody); err != nil {
		t.Fatalf("ErrorEnvelope schema mismatch: %v\nbody=%s", err, dupBody)
	}

	// PATCH /api/v1/pilot/profile requires Bearer token
	noAuthReq, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/v1/pilot/profile", strings.NewReader(`{"name":"Senna"}`))
	noAuthResp, _ := ts.Client.Do(noAuthReq)
	noAuthResp.Body.Close()
	if noAuthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without Bearer token, got %d", noAuthResp.StatusCode)
	}

	// PATCH with valid Bearer token succeeds
	patchReq, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/v1/pilot/profile", strings.NewReader(`{"name":"Senna","color":"blue"}`))
	patchReq.Header.Set("Authorization", "Bearer "+joined.Token)
	patchReq.Header.Set("Content-Type", "application/json")
	patchResp, _ := ts.Client.Do(patchReq)
	patchBody, _ := io.ReadAll(patchResp.Body)
	patchResp.Body.Close()
	if patchResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on profile patch, got %d: %s", patchResp.StatusCode, patchBody)
	}
	if err := v.ValidateProtocolDef("PilotSummary", patchBody); err != nil {
		t.Fatalf("PilotSummary schema mismatch: %v", err)
	}

	// DELETE /api/v1/session unlinks device
	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/session", nil)
	delReq.Header.Set("Authorization", "Bearer "+joined.Token)
	delResp, _ := ts.Client.Do(delReq)
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 on DELETE /api/v1/session, got %d", delResp.StatusCode)
	}
}

func TestHostLoopbackHostAndOriginGuards(t *testing.T) {
	srv, r, _, v := newTestStack(t)
	h := srv.Handler()

	p, err := r.JoinPilot("Rubens", "green")
	if err != nil {
		t.Fatalf("join pilot: %v", err)
	}

	cases := []struct {
		name       string
		remoteAddr string
		host       string
		origin     string
		wantStatus int
	}{
		{
			name:       "valid ipv4 loopback without origin",
			remoteAddr: "127.0.0.1:51234",
			host:       "localhost:8080",
			origin:     "",
			wantStatus: http.StatusOK,
		},
		{
			name:       "valid ipv6 loopback with localhost origin",
			remoteAddr: "[::1]:51234",
			host:       "[::1]:8080",
			origin:     "http://localhost:5173",
			wantStatus: http.StatusOK,
		},
		{
			name:       "reject LAN non-loopback client",
			remoteAddr: "192.168.1.55:51234",
			host:       "192.168.1.42:8080",
			origin:     "http://192.168.1.42:8080",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "reject spoofed Host header (DNS rebinding)",
			remoteAddr: "127.0.0.1:51234",
			host:       "evil.example:8080",
			origin:     "http://localhost:8080",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "reject external Origin header (CSRF)",
			remoteAddr: "127.0.0.1:51234",
			host:       "localhost:8080",
			origin:     "http://evil.example",
			wantStatus: http.StatusForbidden,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPatch, "http://"+tc.host+"/api/v1/host/settings", bytes.NewBufferString(`{"totalLaps":9}`))
			req.RemoteAddr = tc.remoteAddr
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("got status %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if acao := rec.Header().Get("Access-Control-Allow-Origin"); acao != "" {
				t.Fatalf("host route must NEVER emit Access-Control-Allow-Origin, got %q", acao)
			}
			if tc.wantStatus >= 400 {
				if err := v.ValidateProtocolDef("ErrorEnvelope", rec.Body.Bytes()); err != nil {
					t.Fatalf("host error must conform to ErrorEnvelope: %v", err)
				}
			}
		})
	}

	// Host removes pilot in lobby via loopback
	delReq := httptest.NewRequest(http.MethodDelete, "http://localhost:8080/api/v1/host/pilots/"+p.PilotID, nil)
	delReq.RemoteAddr = "127.0.0.1:51234"
	delReq.Host = "localhost:8080"
	delReq.Header.Set("Origin", "http://localhost:8080")
	delRec := httptest.NewRecorder()
	h.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 removing pilot, got %d: %s", delRec.Code, delRec.Body.String())
	}
	if len(r.Snapshot().Pilots) != 0 {
		t.Fatalf("expected 0 pilots after host removal, got %d", len(r.Snapshot().Pilots))
	}
}

func TestWebSocketAnonymousPilotMultiSocketPresenceAndHostAuth(t *testing.T) {
	srv, r, clk, v := newTestStack(t)
	ts := startInMemoryServer(t, srv.Handler())
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/v1"
	dialOpts := func(hdr http.Header) *websocket.DialOptions {
		return &websocket.DialOptions{
			HTTPClient: ts.Client,
			HTTPHeader: hdr,
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Reject token in query string
	_, resp, err := websocket.Dial(ctx, wsURL+"?token=secret", dialOpts(nil))
	if err == nil {
		t.Fatal("expected websocket dial with ?token= to be rejected")
	}
	if resp != nil && resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for token in query string, got %d", resp.StatusCode)
	}

	// Anonymous spectator receives initial snapshot
	specConn, _, err := websocket.Dial(ctx, wsURL, dialOpts(nil))
	if err != nil {
		t.Fatalf("dial spectator: %v", err)
	}
	defer specConn.Close(websocket.StatusNormalClosure, "done")

	readFrame := func(c *websocket.Conn) map[string]any {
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

	first := readFrame(specConn)
	if first["type"] != "snapshot" {
		t.Fatalf("expected initial snapshot, got %v", first["type"])
	}

	// Join pilot via HTTP, spectator receives state_update
	p, err := r.JoinPilot("Felipe", "red")
	if err != nil {
		t.Fatalf("join pilot: %v", err)
	}
	upd := readFrame(specConn)
	if upd["type"] != "state_update" {
		t.Fatalf("expected state_update after join, got %v", upd["type"])
	}
	seqBeforePresence := r.Snapshot().Seq

	// Pilot connects socket 1 and authenticates via post-connect frame
	pConn1, _, err := websocket.Dial(ctx, wsURL, dialOpts(nil))
	if err != nil {
		t.Fatalf("dial pilot 1: %v", err)
	}
	_ = readFrame(pConn1) // initial anonymous snapshot
	authMsg, _ := json.Marshal(map[string]any{"type": "auth", "token": p.Token})
	if err := pConn1.Write(ctx, websocket.MessageText, authMsg); err != nil {
		t.Fatalf("write pilot auth: %v", err)
	}

	// Spectator receives presence connected=true without seq incrementing
	presOn := readFrame(specConn)
	if presOn["type"] != "presence" || presOn["connected"] != true || presOn["pilotId"] != p.PilotID {
		t.Fatalf("unexpected presence frame: %+v", presOn)
	}
	if r.Snapshot().Seq != seqBeforePresence {
		t.Fatalf("presence must not change seq: got %d want %d", r.Snapshot().Seq, seqBeforePresence)
	}

	// Pilot receives auth_ok
	gotAuthOK := false
	for i := 0; i < 3; i++ {
		f := readFrame(pConn1)
		if f["type"] == "auth_ok" && f["role"] == "pilot" {
			gotAuthOK = true
			break
		}
	}
	if !gotAuthOK {
		t.Fatal("pilot did not receive auth_ok")
	}

	// Close pilot socket 1 -> grace period (~4s) keeps pilot connected until clock advances
	_ = pConn1.Close(websocket.StatusNormalClosure, "bye")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		clk.Advance(4 * time.Second)
		if !r.Snapshot().Pilots[0].Connected {
			break
		}
	}
	presOff := readFrame(specConn)
	if presOff["type"] != "presence" || presOff["connected"] != false {
		t.Fatalf("expected presence connected=false after 4s grace, got %+v", presOff)
	}
	if r.Snapshot().Seq != seqBeforePresence {
		t.Fatalf("presence disconnect must not change seq: got %d want %d", r.Snapshot().Seq, seqBeforePresence)
	}

	// Host auth rejected when Origin is external
	evilConn, _, err := websocket.Dial(ctx, wsURL, dialOpts(http.Header{"Origin": []string{"http://evil.example"}}))
	if err != nil {
		t.Fatalf("dial with evil origin: %v", err)
	}
	defer evilConn.Close(websocket.StatusNormalClosure, "done")
	_ = readFrame(evilConn) // initial snapshot
	_ = evilConn.Write(ctx, websocket.MessageText, []byte(`{"type":"auth","role":"host"}`))
	errFrame := readFrame(evilConn)
	if errFrame["type"] != "error" {
		t.Fatalf("expected error frame for host auth with external Origin, got %+v", errFrame)
	}

	// Host auth succeeds from loopback with localhost Origin
	hostConn, _, err := websocket.Dial(ctx, wsURL, dialOpts(http.Header{"Origin": []string{"http://localhost:8080"}}))
	if err != nil {
		t.Fatalf("dial host: %v", err)
	}
	defer hostConn.Close(websocket.StatusNormalClosure, "done")
	_ = readFrame(hostConn) // initial snapshot
	_ = hostConn.Write(ctx, websocket.MessageText, []byte(`{"type":"auth","role":"host"}`))
	hostAuth := readFrame(hostConn)
	if hostAuth["type"] != "auth_ok" || hostAuth["role"] != "host" {
		t.Fatalf("expected host auth_ok, got %+v", hostAuth)
	}
}

func TestWebSocketMultiSocketSamePilotStaysConnected(t *testing.T) {
	srv, r, clk, _ := newTestStack(t)
	ts := startInMemoryServer(t, srv.Handler())
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/v1"
	opts := &websocket.DialOptions{HTTPClient: ts.Client}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	p, err := r.JoinPilot("Nelson", "white")
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	authMsg, _ := json.Marshal(map[string]any{"type": "auth", "token": p.Token})

	c1, _, err := websocket.Dial(ctx, wsURL, opts)
	if err != nil {
		t.Fatalf("dial c1: %v", err)
	}
	_, _, _ = c1.Read(ctx) // snapshot
	_ = c1.Write(ctx, websocket.MessageText, authMsg)
	_, _, _ = c1.Read(ctx) // auth_ok

	c2, _, err := websocket.Dial(ctx, wsURL, opts)
	if err != nil {
		t.Fatalf("dial c2: %v", err)
	}
	defer c2.Close(websocket.StatusNormalClosure, "done")
	_, _, _ = c2.Read(ctx) // snapshot
	_ = c2.Write(ctx, websocket.MessageText, authMsg)
	_, _, _ = c2.Read(ctx) // auth_ok

	// Close c1 while c2 remains open -> pilot must remain connected even after 10s
	_ = c1.Close(websocket.StatusNormalClosure, "tab closed")
	time.Sleep(30 * time.Millisecond)
	clk.Advance(10 * time.Second)
	if !r.Snapshot().Pilots[0].Connected {
		t.Fatal("pilot must remain connected while a second WebSocket is open for the same token")
	}
}

func TestSchemasAndEmbeddedMPAEntrypoints(t *testing.T) {
	srv, _, _, _ := newTestStack(t)
	ts := startInMemoryServer(t, srv.Handler())

	for _, s := range []string{"/schemas/v1/track.schema.json", "/schemas/v1/protocol.schema.json"} {
		resp, err := ts.Client.Get(ts.URL + s)
		if err != nil {
			t.Fatalf("get %s: %v", s, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d", s, resp.StatusCode)
		}
		if resp.Header.Get("Access-Control-Allow-Origin") != "*" {
			t.Fatalf("expected open CORS on %s", s)
		}
	}

	for _, page := range []string{"/", "/play", "/host", "/about", "/guide", "/create"} {
		resp, err := ts.Client.Get(ts.URL + page)
		if err != nil {
			t.Fatalf("get %s: %v", page, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status=%d", page, resp.StatusCode)
		}
	}
}
