package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/coder/websocket"
)

type serverInfo struct {
	App             string `json:"app"`
	Version         string `json:"version"`
	ProtocolVersion int    `json:"protocolVersion"`
	Port            int    `json:"port"`
	IsLoopback      bool   `json:"isLoopback"`
}

type wsFrame struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	Room    *struct {
		Phase string `json:"phase"`
	} `json:"room"`
}

func main() {
	var (
		binaryPath      = flag.String("binary", "", "Path to the compiled cockpit executable")
		expectedVersion = flag.String("expected-version", "", "Optional expected version string from /api/v1/info")
		timeout         = flag.Duration("timeout", 20*time.Second, "Overall smoke test timeout")
	)
	flag.Parse()

	if strings.TrimSpace(*binaryPath) == "" {
		fmt.Fprintln(os.Stderr, "Uso: go run ./tools/smoketest --binary <caminho-do-executavel> [--expected-version <versao>]")
		os.Exit(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	if err := RunBinarySmoke(ctx, *binaryPath, *expectedVersion); err != nil {
		fmt.Fprintf(os.Stderr, "SMOKE TEST FALHOU: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("SMOKE TEST PASSOU: info, /ws/v1, 6 rotas HTML, favicons, 4 JSON Schemas e encerramento limpo verificados.")
}

// RunBinarySmoke launches the real compiled binary with --no-open on an ephemeral port and temp data dir,
// runs all HTTP/WS smoke assertions, triggers clean shutdown, and verifies exit code 0 within 5s.
func RunBinarySmoke(ctx context.Context, binaryPath, expectedVersion string) error {
	port, err := pickFreePort()
	if err != nil {
		return fmt.Errorf("escolher porta livre: %w", err)
	}
	dataDir, err := os.MkdirTemp("", "cockpit-smoke-*")
	if err != nil {
		return fmt.Errorf("criar diretório temporário: %w", err)
	}
	defer os.RemoveAll(dataDir)

	var stdoutBuf, stderrBuf bytes.Buffer
	cmd := exec.CommandContext(ctx, binaryPath,
		"--no-open",
		"--port", fmt.Sprintf("%d", port),
		"--bind", "127.0.0.1",
		"--data-dir", dataDir,
	)
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("iniciar binário %q: %w", binaryPath, err)
	}

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	ensureKilled := func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}

	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	if err := waitUntilReady(ctx, baseURL, waitCh); err != nil {
		ensureKilled()
		return fmt.Errorf("servidor não ficou pronto: %w\nstdout:\n%s\nstderr:\n%s", err, stdoutBuf.String(), stderrBuf.String())
	}

	if err := VerifyRunningInstance(ctx, baseURL, expectedVersion, true); err != nil {
		ensureKilled()
		return fmt.Errorf("%w\nstdout:\n%s\nstderr:\n%s", err, stdoutBuf.String(), stderrBuf.String())
	}

	select {
	case waitErr := <-waitCh:
		if waitErr != nil {
			return fmt.Errorf("binário encerrou com erro após shutdown: %w\nstdout:\n%s\nstderr:\n%s", waitErr, stdoutBuf.String(), stderrBuf.String())
		}
	case <-time.After(6 * time.Second):
		ensureKilled()
		return fmt.Errorf("binário não encerrou em 6s após POST /api/v1/host/shutdown")
	}
	return nil
}

// VerifyRunningInstance exercises the public HTTP & WebSocket contract on a live Cockpit Digital server.
func VerifyRunningInstance(ctx context.Context, baseURL, expectedVersion string, triggerShutdown bool) error {
	return verifyWithClients(ctx, baseURL, expectedVersion, triggerShutdown, &http.Client{Timeout: 5 * time.Second}, nil)
}

func verifyWithClients(ctx context.Context, baseURL, expectedVersion string, triggerShutdown bool, httpClient *http.Client, wsOpts *websocket.DialOptions) error {
	// 1. GET /api/v1/info
	body, ct, err := httpGet(ctx, httpClient, baseURL+"/api/v1/info")
	if err != nil {
		return fmt.Errorf("GET /api/v1/info: %w", err)
	}
	if !strings.Contains(ct, "application/json") {
		return fmt.Errorf("GET /api/v1/info Content-Type = %q, esperado application/json", ct)
	}
	var info serverInfo
	if err := json.Unmarshal(body, &info); err != nil {
		return fmt.Errorf("decodificar /api/v1/info: %w", err)
	}
	if info.App != "cockpit-digital" {
		return fmt.Errorf("/api/v1/info app = %q, esperado cockpit-digital", info.App)
	}
	if info.ProtocolVersion != 1 {
		return fmt.Errorf("/api/v1/info protocolVersion = %d, esperado 1", info.ProtocolVersion)
	}
	if !info.IsLoopback {
		return fmt.Errorf("/api/v1/info isLoopback = false em requisição local")
	}
	if expectedVersion != "" && info.Version != expectedVersion {
		return fmt.Errorf("/api/v1/info version = %q, esperado %q", info.Version, expectedVersion)
	}

	// 2. Real WebSocket connection to /ws/v1 -> initial snapshot in lobby
	wsURL, err := toWSURL(baseURL, "/ws/v1")
	if err != nil {
		return err
	}
	conn, _, err := websocket.Dial(ctx, wsURL, wsOpts)
	if err != nil {
		return fmt.Errorf("conectar WebSocket %s: %w", wsURL, err)
	}
	defer conn.CloseNow()

	_, rawFrame, err := conn.Read(ctx)
	if err != nil {
		return fmt.Errorf("ler snapshot inicial do /ws/v1: %w", err)
	}
	var snap wsFrame
	if err := json.Unmarshal(rawFrame, &snap); err != nil {
		return fmt.Errorf("decodificar snapshot /ws/v1: %w", err)
	}
	if snap.Type != "snapshot" || snap.Room == nil || snap.Room.Phase != "lobby" {
		return fmt.Errorf("frame inicial /ws/v1 inesperado: %s", string(rawFrame))
	}

	// 3. All 6 official HTML entrypoints
	routes := []string{"/", "/play", "/host", "/about", "/guide", "/create"}
	for _, route := range routes {
		htmlBytes, hct, err := httpGet(ctx, httpClient, baseURL+route)
		if err != nil {
			return fmt.Errorf("GET %s: %w", route, err)
		}
		if !strings.Contains(hct, "text/html") {
			return fmt.Errorf("GET %s Content-Type = %q, esperado text/html", route, hct)
		}
		htmlStr := string(htmlBytes)
		if !strings.Contains(htmlStr, "Cockpit Digital") {
			return fmt.Errorf("GET %s não contém 'Cockpit Digital'", route)
		}
		if !strings.Contains(htmlStr, "/favicon.svg") {
			return fmt.Errorf("GET %s não referencia /favicon.svg", route)
		}
	}

	// 4. Shared favicon assets
	svgBytes, svgCT, err := httpGet(ctx, httpClient, baseURL+"/favicon.svg")
	if err != nil || !strings.Contains(svgCT, "image/svg+xml") || !strings.Contains(string(svgBytes), "<svg") {
		return fmt.Errorf("GET /favicon.svg falhou (ct=%q, err=%v)", svgCT, err)
	}
	icoBytes, _, err := httpGet(ctx, httpClient, baseURL+"/favicon.ico")
	if err != nil || len(icoBytes) < 6 || binary.LittleEndian.Uint16(icoBytes[2:4]) != 1 {
		return fmt.Errorf("GET /favicon.ico inválido (len=%d, err=%v)", len(icoBytes), err)
	}
	pngBytes, _, err := httpGet(ctx, httpClient, baseURL+"/apple-touch-icon.png")
	if err != nil || len(pngBytes) < 8 || string(pngBytes[:4]) != "\x89PNG" {
		return fmt.Errorf("GET /apple-touch-icon.png inválido (len=%d, err=%v)", len(pngBytes), err)
	}

	// 5. All 4 canonical JSON Schemas
	schemas := []string{"track.schema.json", "protocol.schema.json", "ui.schema.json", "save.schema.json"}
	for _, name := range schemas {
		sBytes, _, err := httpGet(ctx, httpClient, baseURL+"/schemas/v1/"+name)
		if err != nil {
			return fmt.Errorf("GET /schemas/v1/%s: %w", name, err)
		}
		var doc map[string]any
		if err := json.Unmarshal(sBytes, &doc); err != nil {
			return fmt.Errorf("JSON inválido em /schemas/v1/%s: %w", name, err)
		}
		if _, ok := doc["$schema"]; !ok {
			return fmt.Errorf("/schemas/v1/%s sem campo $schema", name)
		}
	}

	// 6. Clean shutdown via POST /api/v1/host/shutdown + shutdown frame verification
	if triggerShutdown {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/host/shutdown", nil)
		if err != nil {
			return err
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			return fmt.Errorf("POST /api/v1/host/shutdown: %w", err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK {
			return fmt.Errorf("POST /api/v1/host/shutdown status = %d, esperado 202 ou 200", resp.StatusCode)
		}

		// Read shutdown notification frame on open WS (best-effort within 2s).
		readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		for {
			_, raw, err := conn.Read(readCtx)
			if err != nil {
				break
			}
			var f wsFrame
			if json.Unmarshal(raw, &f) == nil && f.Type == "shutdown" {
				break
			}
		}
	}

	return nil
}

func httpGet(ctx context.Context, client *http.Client, targetURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode != http.StatusOK {
		return data, resp.Header.Get("Content-Type"), fmt.Errorf("status HTTP %d (%s)", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return data, resp.Header.Get("Content-Type"), nil
}

func toWSURL(baseURL, path string) (string, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return "", err
	}
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	u.Path = path
	return u.String(), nil
}

func waitUntilReady(ctx context.Context, baseURL string, waitCh <-chan error) error {
	client := &http.Client{Timeout: 500 * time.Millisecond}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case err := <-waitCh:
			return fmt.Errorf("processo encerrou prematuramente: %v", err)
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/v1/info", nil)
			resp, err := client.Do(req)
			if err == nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					return nil
				}
			}
		}
	}
}

func pickFreePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	addr := ln.Addr().(*net.TCPAddr)
	return addr.Port, nil
}
