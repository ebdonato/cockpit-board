package launcher_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/ebdonato/cockpit-board/internal/launcher"
	"github.com/ebdonato/cockpit-board/internal/save"
)

type runnerPipeAddr struct{ s string }

func (a runnerPipeAddr) Network() string { return "tcp" }
func (a runnerPipeAddr) String() string  { return a.s }

type runnerPipeConn struct {
	net.Conn
	local, remote net.Addr
}

func (c runnerPipeConn) LocalAddr() net.Addr  { return c.local }
func (c runnerPipeConn) RemoteAddr() net.Addr { return c.remote }

type runnerPipeListener struct {
	port   int
	ch     chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newRunnerPipeListener(port int) *runnerPipeListener {
	return &runnerPipeListener{
		port:   port,
		ch:     make(chan net.Conn, 32),
		closed: make(chan struct{}),
	}
}

func (l *runnerPipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *runnerPipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *runnerPipeListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: l.port}
}

func (l *runnerPipeListener) DialContext(_ context.Context, _, _ string) (net.Conn, error) {
	select {
	case <-l.closed:
		return nil, net.ErrClosed
	default:
	}
	c1, c2 := net.Pipe()
	serverAddr := runnerPipeAddr{s: l.Addr().String()}
	clientAddr := runnerPipeAddr{s: "127.0.0.1:50000"}
	select {
	case l.ch <- runnerPipeConn{Conn: c2, local: serverAddr, remote: clientAddr}:
		return runnerPipeConn{Conn: c1, local: clientAddr, remote: serverAddr}, nil
	case <-l.closed:
		_ = c1.Close()
		_ = c2.Close()
		return nil, net.ErrClosed
	}
}

func TestRunnerSingleInstanceOpensExistingAndExitsZeroWithoutTouchingAutosave(t *testing.T) {
	dataDir := t.TempDir()
	autosavePath := filepath.Join(dataDir, save.AutosaveFilename)
	sentinel := []byte(`{"sentinel":"do-not-touch"}`)
	if err := os.WriteFile(autosavePath, sentinel, 0o644); err != nil {
		t.Fatalf("write sentinel autosave: %v", err)
	}

	var stdout, stderr bytes.Buffer
	var openedURLs []string

	code := launcher.Run(context.Background(), []string{"--data-dir", dataDir}, launcher.Deps{
		Version: "1.0.0",
		Getenv:  mapEnv(nil),
		Stdout:  &stdout,
		Stderr:  &stderr,
		Listen: func(network, address string) (net.Listener, error) {
			return nil, errors.New("address already in use")
		},
		ProbeInfo: func(ctx context.Context, url string) (*launcher.ProbeResult, error) {
			return &launcher.ProbeResult{App: "cockpit-digital", Version: "1.0.0", Port: 8080}, nil
		},
		OpenBrowser: func(url string) error {
			openedURLs = append(openedURLs, url)
			return nil
		},
	})

	if code != 0 {
		t.Fatalf("expected exit code 0 for single-instance handoff, got %d (stderr: %s)", code, stderr.String())
	}
	if len(openedURLs) != 1 || openedURLs[0] != "http://localhost:8080/" {
		t.Errorf("expected browser opened on existing http://localhost:8080/, got %v", openedURLs)
	}
	if !strings.Contains(stdout.String(), "Cockpit Digital") || !strings.Contains(stdout.String(), "8080") {
		t.Errorf("expected PT-BR notice in stdout, got %q", stdout.String())
	}
	gotAutosave, err := os.ReadFile(autosavePath)
	if err != nil || string(gotAutosave) != string(sentinel) {
		t.Errorf("single-instance exit MUST NOT modify autosave.save.json, got %q (err=%v)", string(gotAutosave), err)
	}
}

func TestRunnerSingleInstanceRespectsNoOpenFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	opened := false
	code := launcher.Run(context.Background(), []string{"--no-open"}, launcher.Deps{
		Version: "1.0.0",
		Getenv:  mapEnv(nil),
		Stdout:  &stdout,
		Stderr:  &stderr,
		Listen: func(network, address string) (net.Listener, error) {
			return nil, errors.New("address already in use")
		},
		ProbeInfo: func(ctx context.Context, url string) (*launcher.ProbeResult, error) {
			return &launcher.ProbeResult{App: "cockpit-digital", Version: "1.0.0", Port: 8080}, nil
		},
		OpenBrowser: func(url string) error {
			opened = true
			return nil
		},
	})
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	if opened {
		t.Errorf("expected --no-open to suppress browser open on existing instance")
	}
}

func TestRunnerFatalErrorPausesInNonInteractiveDoubleClickMode(t *testing.T) {
	var stdout, stderr bytes.Buffer
	stdin := strings.NewReader("\n")

	code := launcher.Run(context.Background(), []string{"--port", "8080"}, launcher.Deps{
		Version: "1.0.0",
		Getenv:  mapEnv(nil),
		Stdout:  &stdout,
		Stderr:  &stderr,
		Stdin:   stdin,
		Listen: func(network, address string) (net.Listener, error) {
			return nil, errors.New("bind failed")
		},
		PauseOnFatal: func() bool { return true },
	})

	if code == 0 {
		t.Fatalf("expected non-zero exit code when explicit port fails")
	}
	if !strings.Contains(stderr.String(), "Pressione Enter para fechar...") {
		t.Errorf("expected non-interactive pause prompt in stderr, got %q", stderr.String())
	}
}

func TestRunnerEndToEndStartupHeadlessOfflineRecoveryAndGracefulShutdownWithAutosave(t *testing.T) {
	dataDir := t.TempDir()
	fallbackDir := filepath.Join(t.TempDir(), "fallback")
	pl := newRunnerPipeListener(8081)

	var mu sync.Mutex
	currentIfaces := []launcher.NetInterface{
		makeIface("lo", net.FlagUp|net.FlagLoopback, "127.0.0.1"),
	}
	var openedURL string
	browserReady := make(chan struct{}, 1)
	var stdout, stderr bytes.Buffer
	sigCh := make(chan os.Signal, 2)

	done := make(chan int, 1)
	go func() {
		code := launcher.Run(context.Background(), []string{"--data-dir", dataDir}, launcher.Deps{
			Version:             "1.0.0",
			Getenv:              mapEnv(nil),
			Stdout:              &stdout,
			Stderr:              &stderr,
			FallbackDir:         func() string { return fallbackDir },
			OfflinePollInterval: 30 * time.Millisecond,
			ShutdownTimeout:     3 * time.Second,
			Signals:             sigCh,
			Interfaces: func() ([]launcher.NetInterface, error) {
				mu.Lock()
				defer mu.Unlock()
				return append([]launcher.NetInterface(nil), currentIfaces...), nil
			},
			Listen: func(network, address string) (net.Listener, error) {
				if address == ":8080" {
					return nil, errors.New("occupied by another app")
				}
				if address == ":8081" {
					return pl, nil
				}
				return nil, errors.New("unexpected listen addr " + address)
			},
			ProbeInfo: func(ctx context.Context, url string) (*launcher.ProbeResult, error) {
				return nil, errors.New("not cockpit")
			},
			OpenBrowser: func(url string) error {
				mu.Lock()
				openedURL = url
				mu.Unlock()
				select {
				case browserReady <- struct{}{}:
				default:
				}
				// Simulate headless error — server MUST NOT abort!
				return errors.New("no display available")
			},
		})
		done <- code
	}()

	// Wait until browser open hook fired (guarantees listener is active).
	select {
	case <-browserReady:
	case <-time.After(3 * time.Second):
		t.Fatalf("server failed to start in time; stderr=%s stdout=%s", stderr.String(), stdout.String())
	}

	mu.Lock()
	gotURL := openedURL
	mu.Unlock()
	if gotURL != "http://localhost:8081/" {
		t.Errorf("expected browser open on fallback http://localhost:8081/, got %q", gotURL)
	}

	httpClient := &http.Client{
		Transport: &http.Transport{DialContext: pl.DialContext},
		Timeout:   3 * time.Second,
	}

	// 1. Verify /api/v1/info reports offline mode initially and fallback port 8081.
	resp, err := httpClient.Get("http://localhost:8081/api/v1/info")
	if err != nil {
		t.Fatalf("GET /api/v1/info: %v", err)
	}
	infoRaw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(infoRaw), `"offline":true`) || !strings.Contains(string(infoRaw), `"port":8081`) {
		t.Fatalf("expected offline=true and port=8081 in info, got %s", string(infoRaw))
	}

	// 2. Connect a WebSocket client and verify offline periodic poller recovers when Wi-Fi appears!
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wsConn, _, err := websocket.Dial(ctx, "ws://localhost:8081/ws/v1", &websocket.DialOptions{
		HTTPClient: httpClient,
	})
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	// Drain initial snapshot.
	if _, _, err := wsConn.Read(ctx); err != nil {
		t.Fatalf("ws initial snapshot: %v", err)
	}

	// Bring Wi-Fi online; periodic offline poller should broadcast network_changed!
	mu.Lock()
	currentIfaces = append(currentIfaces, makeIface("Wi-Fi", net.FlagUp|net.FlagBroadcast, "192.168.1.77"))
	mu.Unlock()

	_, netFrameRaw, err := wsConn.Read(ctx)
	if err != nil {
		t.Fatalf("expected network_changed after offline recovery: %v", err)
	}
	if !strings.Contains(string(netFrameRaw), `"type":"network_changed"`) || !strings.Contains(string(netFrameRaw), `"192.168.1.77"`) {
		t.Fatalf("expected network_changed with 192.168.1.77, got %s", string(netFrameRaw))
	}

	// 3. Join a pilot and start a race so an active race exists for autosave flush on shutdown.
	joinResp, err := httpClient.Post("http://localhost:8081/api/v1/session/join", "application/json", strings.NewReader(`{"name":"Senna","color":"yellow"}`))
	if err != nil || joinResp.StatusCode != http.StatusCreated {
		t.Fatalf("join pilot failed: err=%v resp=%v", err, joinResp)
	}
	_ = joinResp.Body.Close()
	// Drain state_update for pilot_joined.
	_, _, _ = wsConn.Read(ctx)

	startResp, err := httpClient.Post("http://localhost:8081/api/v1/host/start", "application/json", nil)
	if err != nil || startResp.StatusCode != http.StatusOK {
		t.Fatalf("host start failed: err=%v resp=%v", err, startResp)
	}
	_ = startResp.Body.Close()
	// Drain state_update for race_started.
	_, _, _ = wsConn.Read(ctx)

	// 4. Trigger graceful shutdown via SIGTERM (or POST /api/v1/host/shutdown).
	sigCh <- syscall.SIGTERM

	// Connected WS client MUST receive { "type": "shutdown" } and close 1001 Going Away!
	var gotShutdownFrame bool
	var closeStatus websocket.StatusCode
	for i := 0; i < 5; i++ {
		_, raw, rerr := wsConn.Read(ctx)
		if rerr != nil {
			closeStatus = websocket.CloseStatus(rerr)
			break
		}
		var env struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &env) == nil && env.Type == "shutdown" {
			gotShutdownFrame = true
		}
	}
	if !gotShutdownFrame {
		t.Errorf("expected WebSocket shutdown frame on graceful shutdown")
	}
	if closeStatus != websocket.StatusGoingAway {
		t.Errorf("expected WebSocket close status 1001 Going Away, got %v", closeStatus)
	}

	// Runner must exit cleanly with code 0 within timeout.
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("expected clean exit code 0, got %d (stderr=%s)", code, stderr.String())
		}
	case <-time.After(4 * time.Second):
		t.Fatal("graceful shutdown did not complete within timeout")
	}

	// Verify autosave.save.json exists and is valid after shutdown!
	asBytes, err := os.ReadFile(filepath.Join(dataDir, save.AutosaveFilename))
	if err != nil {
		t.Fatalf("expected autosave.save.json flushed on graceful shutdown: %v", err)
	}
	if _, err := save.DecodeAndValidate(asBytes); err != nil {
		t.Fatalf("flushed autosave.save.json failed validation: %v", err)
	}

	// Verify clean PT-BR banner mentioned fallback port and data dir.
	banner := stdout.String()
	if !strings.Contains(banner, "8081") || !strings.Contains(banner, dataDir) {
		t.Errorf("expected banner to mention fallback port 8081 and effective data dir %q, got:\n%s", dataDir, banner)
	}
}

func TestRunnerHostShutdownEndpointAndReadOnlyFallbackSurfaceEffectiveDir(t *testing.T) {
	// Create a regular file as primary dataDir to force read-only fallback cleanly across OSes.
	primaryBlocker := filepath.Join(t.TempDir(), "readonly-root")
	if err := os.WriteFile(primaryBlocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	fallbackDir := filepath.Join(t.TempDir(), "user-fallback-dir")
	// Populate custom track and UI pack inside fallbackDir/tracks and fallbackDir/uis (US #12).
	fallbackTracksDir := filepath.Join(fallbackDir, "tracks")
	if err := os.MkdirAll(fallbackTracksDir, 0o755); err != nil {
		t.Fatalf("mkdir fallback tracks: %v", err)
	}
	minimalOvalRaw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "contracts", "track", "valid", "minimal-oval.json"))
	if err != nil {
		t.Fatalf("read minimal-oval.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(fallbackTracksDir, "minimal-oval.track.json"), minimalOvalRaw, 0o644); err != nil {
		t.Fatalf("write fallback track: %v", err)
	}
	fallbackUIDir := filepath.Join(fallbackDir, "uis", "fallback-theme")
	if err := os.MkdirAll(fallbackUIDir, 0o755); err != nil {
		t.Fatalf("mkdir fallback ui: %v", err)
	}
	uiManifest := `{"schemaVersion":1,"id":"fallback-theme","name":"Tema Fallback","version":"1.0.0","protocolVersion":1,"slots":{"board":{"entry":"board.html"}}}`
	if err := os.WriteFile(filepath.Join(fallbackUIDir, "ui.json"), []byte(uiManifest), 0o644); err != nil {
		t.Fatalf("write fallback ui.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(fallbackUIDir, "board.html"), []byte("<!doctype html><html><body>Fallback Board</body></html>"), 0o644); err != nil {
		t.Fatalf("write fallback board.html: %v", err)
	}
	pl := newRunnerPipeListener(8080)

	ready := make(chan struct{}, 1)
	var stdout, stderr bytes.Buffer
	done := make(chan int, 1)

	go func() {
		code := launcher.Run(context.Background(), []string{"--data-dir", primaryBlocker}, launcher.Deps{
			Version:     "1.0.0",
			Getenv:      mapEnv(nil),
			Stdout:      &stdout,
			Stderr:      &stderr,
			FallbackDir: func() string { return fallbackDir },
			Interfaces: func() ([]launcher.NetInterface, error) {
				return []launcher.NetInterface{
					makeIface("Wi-Fi", net.FlagUp|net.FlagBroadcast, "192.168.1.50"),
				}, nil
			},
			Listen: func(network, address string) (net.Listener, error) {
				return pl, nil
			},
			OpenBrowser: func(url string) error {
				select {
				case ready <- struct{}{}:
				default:
				}
				return nil
			},
		})
		done <- code
	}()

	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatalf("server did not start: stderr=%s", stderr.String())
	}

	httpClient := &http.Client{
		Transport: &http.Transport{DialContext: pl.DialContext},
		Timeout:   3 * time.Second,
	}

	// Verify /api/v1/host/network surfaces fallback effectiveDataDir and usingFallbackDir=true.
	netResp, err := httpClient.Get("http://localhost:8080/api/v1/host/network")
	if err != nil {
		t.Fatalf("GET /api/v1/host/network: %v", err)
	}
	netBody, _ := io.ReadAll(netResp.Body)
	_ = netResp.Body.Close()
	if netResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", netResp.StatusCode, string(netBody))
	}
	var parsed struct {
		EffectiveDataDir string `json:"effectiveDataDir"`
		UsingFallbackDir bool   `json:"usingFallbackDir"`
		ActiveIP         string `json:"activeIp"`
	}
	if err := json.Unmarshal(netBody, &parsed); err != nil {
		t.Fatalf("decode host/network: %v", err)
	}
	if !parsed.UsingFallbackDir || parsed.EffectiveDataDir != fallbackDir || parsed.ActiveIP != "192.168.1.50" {
		t.Fatalf("unexpected fallback network response: %+v", parsed)
	}

	// Verify custom track in fallbackDir/tracks/ is discovered via GET /api/v1/host/tracks (US #12).
	tracksResp, err := httpClient.Get("http://localhost:8080/api/v1/host/tracks")
	if err != nil {
		t.Fatalf("GET /api/v1/host/tracks: %v", err)
	}
	tracksBody, _ := io.ReadAll(tracksResp.Body)
	_ = tracksResp.Body.Close()
	if tracksResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on host/tracks, got %d: %s", tracksResp.StatusCode, string(tracksBody))
	}
	if !strings.Contains(string(tracksBody), `"oval-teste"`) {
		t.Fatalf("expected fallback track oval-teste to be discovered, got: %s", string(tracksBody))
	}

	// Verify custom UI pack in fallbackDir/uis/ is discovered via GET /api/v1/host/uis (US #12).
	uisResp, err := httpClient.Get("http://localhost:8080/api/v1/host/uis")
	if err != nil {
		t.Fatalf("GET /api/v1/host/uis: %v", err)
	}
	uisBody, _ := io.ReadAll(uisResp.Body)
	_ = uisResp.Body.Close()
	if uisResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on host/uis, got %d: %s", uisResp.StatusCode, string(uisBody))
	}
	if !strings.Contains(string(uisBody), `"fallback-theme"`) {
		t.Fatalf("expected fallback UI pack fallback-theme to be discovered, got: %s", string(uisBody))
	}

	// Trigger graceful shutdown via POST /api/v1/host/shutdown.
	shutResp, err := httpClient.Post("http://localhost:8080/api/v1/host/shutdown", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /api/v1/host/shutdown: %v", err)
	}
	_ = shutResp.Body.Close()
	if shutResp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted, got %d", shutResp.StatusCode)
	}

	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("expected exit 0 after host shutdown, got %d", code)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("shutdown via /api/v1/host/shutdown timed out")
	}

	if !strings.Contains(stdout.String(), fallbackDir) {
		t.Errorf("expected startup banner to show effective fallback data dir %q, got:\n%s", fallbackDir, stdout.String())
	}
}
