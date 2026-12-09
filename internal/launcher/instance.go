package launcher

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	// SingleInstanceProbeTimeout caps the GET http://127.0.0.1:8080/api/v1/info probe (~300 ms).
	SingleInstanceProbeTimeout = 300 * time.Millisecond

	fallbackPortMin = 8081
	fallbackPortMax = 8099
)

// ListenFunc abstracts net.Listen for deterministic port binding tests.
type ListenFunc func(network, address string) (net.Listener, error)

// ProbeResult captures the identity returned by /api/v1/info during single-instance detection.
type ProbeResult struct {
	App     string `json:"app"`
	Version string `json:"version"`
	Port    int    `json:"port"`
}

// ProbeInfoFunc probes a running HTTP server on localhost to check if it is Cockpit Digital.
type ProbeInfoFunc func(ctx context.Context, url string) (*ProbeResult, error)

// BindResult reports either a bound TCP listener or a detected existing Cockpit Digital instance.
type BindResult struct {
	Listener         net.Listener
	Port             int
	FallbackUsed     bool
	ExistingInstance bool
	ExistingURL      string
	ExistingVersion  string
}

// AcquireListener binds the TCP listener according to Cockpit Digital port/single-instance rules:
//   - Explicit port (--port / COCKPIT_PORT): fails immediately with a clear PT-BR error if occupied.
//   - Default port 8080: if occupied, probes http://127.0.0.1:8080/api/v1/info (~300 ms);
//     if another Cockpit Digital instance answers, returns ExistingInstance=true without touching disk;
//     otherwise falls back to 8081..8099 and finally :0 (ephemeral port).
func AcquireListener(ctx context.Context, cfg Config, listen ListenFunc, probe ProbeInfoFunc) (BindResult, error) {
	if listen == nil {
		listen = net.Listen
	}
	if probe == nil {
		probe = HTTPProbeInfo
	}

	targetPort := cfg.Port
	if targetPort <= 0 {
		targetPort = DefaultPort
	}

	addr := formatBindAddr(cfg.Bind, targetPort)
	ln, err := listen("tcp", addr)
	if err == nil {
		return BindResult{
			Listener: ln,
			Port:     extractPort(ln, targetPort),
		}, nil
	}

	if cfg.ExplicitPort {
		return BindResult{}, fmt.Errorf(
			"a porta %d (%s) já está em uso ou indisponível: %v. Encerre o aplicativo que usa essa porta ou escolha outra com --port / COCKPIT_PORT",
			targetPort, addr, err,
		)
	}

	// Default port 8080 is busy: probe whether another Cockpit Digital instance is already active.
	probeCtx, cancel := context.WithTimeout(ctx, SingleInstanceProbeTimeout)
	probeURL := fmt.Sprintf("http://127.0.0.1:%d/api/v1/info", targetPort)
	info, probeErr := probe(probeCtx, probeURL)
	cancel()

	if probeErr == nil && info != nil && info.App == "cockpit-digital" {
		existingPort := info.Port
		if existingPort <= 0 {
			existingPort = targetPort
		}
		return BindResult{
			Port:             existingPort,
			ExistingInstance: true,
			ExistingURL:      fmt.Sprintf("http://localhost:%d/", existingPort),
			ExistingVersion:  info.Version,
		}, nil
	}

	// Occupied by another program: fall back automatically to 8081..8099, then :0.
	for p := fallbackPortMin; p <= fallbackPortMax; p++ {
		fbLn, fbErr := listen("tcp", formatBindAddr(cfg.Bind, p))
		if fbErr == nil {
			return BindResult{
				Listener:     fbLn,
				Port:         extractPort(fbLn, p),
				FallbackUsed: true,
			}, nil
		}
	}

	ephLn, ephErr := listen("tcp", formatBindAddr(cfg.Bind, 0))
	if ephErr != nil {
		return BindResult{}, fmt.Errorf(
			"não foi possível abrir uma porta TCP livre (porta padrão %d ocupada e fallback 8081–8099/:0 falhou): %v",
			targetPort, ephErr,
		)
	}

	return BindResult{
		Listener:     ephLn,
		Port:         extractPort(ephLn, 0),
		FallbackUsed: true,
	}, nil
}

// HTTPProbeInfo sends a short-timeout GET request to check whether url serves Cockpit Digital's /api/v1/info.
func HTTPProbeInfo(ctx context.Context, url string) (*ProbeResult, error) {
	return HTTPProbeInfoWithClient(ctx, &http.Client{Timeout: SingleInstanceProbeTimeout}, url)
}

// HTTPProbeInfoWithClient performs the single-instance probe using the supplied http.Client.
func HTTPProbeInfoWithClient(ctx context.Context, client *http.Client, url string) (*ProbeResult, error) {
	if client == nil {
		client = &http.Client{Timeout: SingleInstanceProbeTimeout}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status HTTP inesperado: %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
	if err != nil {
		return nil, err
	}
	var out ProbeResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func formatBindAddr(bind string, port int) string {
	b := strings.TrimSpace(bind)
	if b == "" {
		return fmt.Sprintf(":%d", port)
	}
	return net.JoinHostPort(b, fmt.Sprintf("%d", port))
}

func extractPort(ln net.Listener, fallback int) int {
	if ln == nil {
		return fallback
	}
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok && tcpAddr.Port > 0 {
		return tcpAddr.Port
	}
	return fallback
}
