package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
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

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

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
	return &pipeListener{ch: make(chan net.Conn, 32), closed: make(chan struct{})}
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

func TestPackagingReadmePTBRCompliance(t *testing.T) {
	readmePath := filepath.Join(repoRoot(t), "packaging", "LEIA-ME.txt")
	raw, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatalf("read packaging/LEIA-ME.txt: %v", err)
	}
	text := string(raw)
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) > 65 {
		t.Errorf("LEIA-ME.txt should be ultra-short (<= 65 lines), got %d lines", len(lines))
	}

	requiredSnippets := []string{
		"Cockpit Digital",
		"Tabuleiro",
		"Painel de Controle",
		"SmartScreen",
		"Mais informações",
		"Executar assim mesmo",
		"Gatekeeper",
		"com.apple.quarantine",
		"chmod +x",
		"SHA256SUMS.txt",
	}
	for _, want := range requiredSnippets {
		if !strings.Contains(text, want) {
			t.Errorf("LEIA-ME.txt missing required guidance %q", want)
		}
	}

	// Ensure glossary discipline (no forbidden English/synonym leaks in PT-BR user prose).
	lower := strings.ToLower(text)
	for _, forbidden := range []string{"jogador", "mapa", "servidor local do host"} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("LEIA-ME.txt contains forbidden glossary term %q", forbidden)
		}
	}
}

func TestSmokeChecksAgainstLiveServerHandler(t *testing.T) {
	lt, err := track.Parse(assets.DefaultTrackJSON())
	if err != nil {
		t.Fatalf("parse default track: %v", err)
	}
	r := room.New(lt, nil)
	shutdownCalled := make(chan string, 1)
	srv := server.New(r, server.Config{
		Version: "1.2.3-smoke",
		Port:    8080,
		OnShutdown: func(reason string) {
			select {
			case shutdownCalled <- reason:
			default:
			}
		},
	})
	defer srv.Close()

	ln := newPipeListener()
	httpSrv := &http.Server{Handler: srv.Handler()}
	go func() { _ = httpSrv.Serve(ln) }()
	client := &http.Client{
		Transport: &http.Transport{DialContext: ln.DialContext},
		Timeout:   5 * time.Second,
	}
	t.Cleanup(func() {
		client.CloseIdleConnections()
		_ = httpSrv.Close()
		_ = ln.Close()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := verifyWithClients(ctx, "http://127.0.0.1:8080", "1.2.3-smoke", true, client, &websocket.DialOptions{HTTPClient: client}); err != nil {
		t.Fatalf("verifyWithClients failed: %v", err)
	}

	select {
	case <-shutdownCalled:
	case <-time.After(2 * time.Second):
		t.Fatalf("expected OnShutdown callback to be invoked by smoke shutdown check")
	}
}
