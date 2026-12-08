package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/ebdonato/cockpit-board/internal/assets"
	"github.com/ebdonato/cockpit-board/internal/room"
	"github.com/ebdonato/cockpit-board/internal/server"
	"github.com/ebdonato/cockpit-board/internal/track"
)

type stubNetworkController struct {
	mu          sync.Mutex
	st          server.NetworkState
	nextRefresh *server.NetworkState
}

func (c *stubNetworkController) Status() server.NetworkState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.st
}

func (c *stubNetworkController) Refresh() (server.NetworkState, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.nextRefresh != nil {
		prev := c.st
		c.st = *c.nextRefresh
		c.nextRefresh = nil
		changed := prev.ActiveIP != c.st.ActiveIP || prev.Offline != c.st.Offline || prev.PlayURL != c.st.PlayURL
		return c.st, changed
	}
	return c.st, false
}

func (c *stubNetworkController) SelectIP(ip string) (server.NetworkState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ip == "invalid" {
		return server.NetworkState{}, errors.New("IPv4 inválido")
	}
	if ip == "" || ip == "auto" {
		c.st.ManualOverride = false
		c.st.ActiveIP = "192.168.1.50"
		c.st.Offline = false
		c.st.PlayURL = "http://192.168.1.50:8080/play"
		c.st.LANURLs = []string{"http://192.168.1.50:8080", "http://10.0.0.15:8080"}
		return c.st, nil
	}
	c.st.ManualOverride = true
	c.st.ActiveIP = ip
	c.st.Offline = false
	c.st.PlayURL = "http://" + ip + ":8080/play"
	c.st.LANURLs = []string{"http://" + ip + ":8080"}
	return c.st, nil
}

func TestHostNetworkEndpointsUpdateInfoAndBroadcastToWebSocket(t *testing.T) {
	lt, err := track.Parse(assets.DefaultTrackJSON())
	if err != nil {
		t.Fatalf("parse default track: %v", err)
	}
	r := room.New(lt, room.RealClock{})
	netCtrl := &stubNetworkController{
		st: server.NetworkState{
			ActiveIP:      "192.168.1.50",
			PlayURL:       "http://192.168.1.50:8080/play",
			LocalPlayURL:  "http://localhost:8080/play",
			LANURLs:       []string{"http://192.168.1.50:8080", "http://10.0.0.15:8080"},
			Port:          8080,
			Offline:       false,
			VPNDetected:   true,
			VPNInterfaces: []string{"wg0"},
			VPNWarning:    "VPN ativa detectada (wg0).",
			Candidates: []server.NetworkCandidate{
				{IP: "192.168.1.50", InterfaceName: "Wi-Fi", Kind: "lan", Score: 125, Recommended: true},
				{IP: "10.0.0.15", InterfaceName: "Ethernet", Kind: "lan", Score: 100},
				{IP: "10.8.0.2", InterfaceName: "wg0", Kind: "vpn", Score: -120},
			},
		},
	}

	srv := server.New(r, server.Config{
		Port:             8080,
		Network:          netCtrl,
		DataDir:          "/app/cockpit",
		EffectiveDataDir: "/users/host/cockpit-digital",
	})
	defer srv.Close()

	// 1. Non-loopback request to /api/v1/host/network MUST be rejected with 403.
	lanReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:8080/api/v1/host/network", nil)
	lanReq.RemoteAddr = "192.168.1.99:55555"
	lanRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(lanRec, lanReq)
	if lanRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for LAN host/network, got %d", lanRec.Code)
	}

	// 2. Localhost GET /api/v1/host/network succeeds with VPN info and effective data dir.
	req := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/v1/host/network", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for localhost host/network, got %d: %s", rec.Code, rec.Body.String())
	}
	var netResp server.HostNetworkResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &netResp); err != nil {
		t.Fatalf("decode network response: %v", err)
	}
	if netResp.ActiveIP != "192.168.1.50" || !netResp.VPNDetected || netResp.EffectiveDataDir != "/users/host/cockpit-digital" {
		t.Fatalf("unexpected network response: %+v", netResp)
	}

	// 3. Connect a WebSocket spectator client over in-memory pipeListener and select another IP.
	pl := newPipeListener()
	httpSrv := &http.Server{Handler: srv.Handler()}
	go func() { _ = httpSrv.Serve(pl) }()
	defer func() {
		_ = httpSrv.Close()
		_ = pl.Close()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wsConn, _, err := websocket.Dial(ctx, "ws://localhost:8080/ws/v1", &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: &http.Transport{DialContext: pl.DialContext}},
	})
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	defer wsConn.Close(websocket.StatusNormalClosure, "")

	// Drain initial snapshot.
	_, _, err = wsConn.Read(ctx)
	if err != nil {
		t.Fatalf("read initial snapshot: %v", err)
	}

	// Select Ethernet 10.0.0.15 via POST /api/v1/host/network/select.
	selReq := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/v1/host/network/select", bytes.NewBufferString(`{"ip":"10.0.0.15"}`))
	selReq.RemoteAddr = "127.0.0.1:54321"
	selRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(selRec, selReq)
	if selRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on network/select, got %d: %s", selRec.Code, selRec.Body.String())
	}

	// WebSocket client must receive real-time network_changed frame.
	_, rawFrame, err := wsConn.Read(ctx)
	if err != nil {
		t.Fatalf("expected network_changed ws frame, err=%v", err)
	}
	var frame struct {
		Type     string   `json:"type"`
		ActiveIP string   `json:"activeIp"`
		PlayURL  string   `json:"playUrl"`
		LANURLs  []string `json:"lanUrls"`
		Offline  bool     `json:"offline"`
	}
	if err := json.Unmarshal(rawFrame, &frame); err != nil {
		t.Fatalf("decode network_changed frame: %v", err)
	}
	if frame.Type != "network_changed" || frame.ActiveIP != "10.0.0.15" || frame.PlayURL != "http://10.0.0.15:8080/play" {
		t.Fatalf("unexpected network_changed frame: %+v", frame)
	}

	// GET /api/v1/info must immediately reflect the newly selected IP.
	infoReq := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/v1/info", nil)
	infoReq.RemoteAddr = "127.0.0.1:54321"
	infoRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(infoRec, infoReq)
	if !strings.Contains(infoRec.Body.String(), `"activeIp":"10.0.0.15"`) {
		t.Errorf("expected /api/v1/info to reflect activeIp 10.0.0.15, got %s", infoRec.Body.String())
	}

	// POST /api/v1/host/network/refresh when IP changes -> broadcasts network_changed.
	netCtrl.mu.Lock()
	netCtrl.nextRefresh = &server.NetworkState{
		ActiveIP:     "",
		PlayURL:      "http://localhost:8080/play",
		LocalPlayURL: "http://localhost:8080/play",
		LANURLs:      []string{},
		Port:         8080,
		Offline:      true,
		IPLost:       true,
		IPLostWarning: "Conexão de rede perdida.",
	}
	netCtrl.mu.Unlock()

	refReq := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/v1/host/network/refresh", nil)
	refReq.RemoteAddr = "127.0.0.1:54321"
	refRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(refRec, refReq)
	if refRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on network/refresh, got %d", refRec.Code)
	}
	_, rawFrame2, err := wsConn.Read(ctx)
	if err != nil {
		t.Fatalf("expected second network_changed frame after refresh, err=%v", err)
	}
	if err := json.Unmarshal(rawFrame2, &frame); err != nil {
		t.Fatalf("decode second network_changed: %v", err)
	}
	if frame.Type != "network_changed" || !frame.Offline || frame.PlayURL != "http://localhost:8080/play" {
		t.Fatalf("expected offline network_changed frame, got %+v", frame)
	}
}

func TestHostShutdownEndpointAndWebSocketGoingAway(t *testing.T) {
	lt, err := track.Parse(assets.DefaultTrackJSON())
	if err != nil {
		t.Fatalf("parse track: %v", err)
	}
	r := room.New(lt, room.RealClock{})

	shutdownCalled := make(chan string, 1)
	srv := server.New(r, server.Config{
		Port: 8080,
		OnShutdown: func(reason string) {
			shutdownCalled <- reason
		},
	})
	defer srv.Close()

	// LAN shutdown attempt must be rejected with 403.
	lanReq := httptest.NewRequest(http.MethodPost, "http://192.168.1.50:8080/api/v1/host/shutdown", nil)
	lanReq.RemoteAddr = "192.168.1.20:55555"
	lanRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(lanRec, lanReq)
	if lanRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for LAN shutdown attempt, got %d", lanRec.Code)
	}

	// Connect WebSocket client via pipeListener.
	pl := newPipeListener()
	httpSrv := &http.Server{Handler: srv.Handler()}
	go func() { _ = httpSrv.Serve(pl) }()
	defer func() {
		_ = httpSrv.Close()
		_ = pl.Close()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wsConn, _, err := websocket.Dial(ctx, "ws://localhost:8080/ws/v1", &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: &http.Transport{DialContext: pl.DialContext}},
	})
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	// Drain initial snapshot.
	if _, _, err := wsConn.Read(ctx); err != nil {
		t.Fatalf("read initial snapshot: %v", err)
	}

	// Localhost POST /api/v1/host/shutdown triggers OnShutdown and returns 202 Accepted.
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/v1/host/shutdown", nil)
	req.RemoteAddr = "127.0.0.1:54321"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted for host shutdown, got %d: %s", rec.Code, rec.Body.String())
	}
	select {
	case <-shutdownCalled:
	case <-time.After(1 * time.Second):
		t.Fatal("expected OnShutdown callback to be invoked")
	}

	// BeginShutdown must send { "type": "shutdown" } frame AND close with 1001 Going Away.
	// Run concurrently because net.Pipe() is unbuffered and requires a concurrent reader.
	doneShut := make(chan struct{})
	go func() {
		defer close(doneShut)
		srv.BeginShutdown("O Anfitrião encerrou o Cockpit Digital.")
	}()

	_, payload, err := wsConn.Read(ctx)
	if err != nil {
		t.Fatalf("expected shutdown JSON frame before close, got err=%v", err)
	}
	var shutFrame struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(payload, &shutFrame); err != nil {
		t.Fatalf("decode shutdown frame: %v", err)
	}
	if shutFrame.Type != "shutdown" || !strings.Contains(shutFrame.Message, "Anfitrião encerrou o Cockpit Digital") {
		t.Fatalf("unexpected shutdown frame: %+v", shutFrame)
	}

	_, _, closeErr := wsConn.Read(ctx)
	if status := websocket.CloseStatus(closeErr); status != websocket.StatusGoingAway {
		t.Fatalf("expected WebSocket close status 1001 Going Away, got %v (err=%v)", status, closeErr)
	}

	select {
	case <-doneShut:
	case <-time.After(2 * time.Second):
		t.Fatal("expected BeginShutdown to complete promptly after client received Going Away")
	}
}
