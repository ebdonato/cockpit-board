package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ebdonato/cockpit-board/internal/assets"
	"github.com/ebdonato/cockpit-board/internal/room"
	"github.com/ebdonato/cockpit-board/internal/save"
	"github.com/ebdonato/cockpit-board/internal/server"
	"github.com/ebdonato/cockpit-board/internal/track"
)

var version = "0.1.0"

func main() {
	defaultPort := 8080
	if envPort := strings.TrimSpace(os.Getenv("COCKPIT_PORT")); envPort != "" {
		if p, err := strconv.Atoi(envPort); err == nil && p > 0 && p <= 65535 {
			defaultPort = p
		}
	}

	port := flag.Int("port", defaultPort, "Porta TCP para o servidor local (padrão: 8080)")
	bind := flag.String("bind", os.Getenv("COCKPIT_BIND"), "Endereço de escuta (padrão: todas as interfaces)")
	advertiseIP := flag.String("advertise-ip", os.Getenv("COCKPIT_ADVERTISE_IP"), "Endereço IPv4 da LAN anunciado no QR code")
	showVersion := flag.Bool("version", false, "Exibe a versão do Cockpit Digital e encerra")
	flag.Parse()

	if *showVersion {
		fmt.Printf("Cockpit Digital v%s\n", version)
		return
	}

	loadedTrack, err := track.Parse(assets.DefaultTrackJSON())
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro ao carregar a Pista padrão embutida: %v\n", err)
		os.Exit(1)
	}

	activeIP := strings.TrimSpace(*advertiseIP)
	lanIPs := detectPrivateIPv4s()
	if activeIP == "" && len(lanIPs) > 0 {
		activeIP = lanIPs[0]
	}

	offline := activeIP == ""
	var lanURLs []string
	if activeIP != "" {
		lanURLs = append(lanURLs, fmt.Sprintf("http://%s:%d", activeIP, *port))
		for _, ip := range lanIPs {
			if ip != activeIP {
				lanURLs = append(lanURLs, fmt.Sprintf("http://%s:%d", ip, *port))
			}
		}
	}

	dataDir := resolveExecutableSubdir("")
	tracksDir := resolveExecutableSubdir("tracks")
	uisDir := resolveExecutableSubdir("uis")
	r := room.New(loadedTrack, room.RealClock{})
	autosaveStore := save.NewAutosaveStore(dataDir, save.DefaultFallbackDir())
	asStatus := autosaveStore.Inspect()
	r.SetAutosave(autosaveStore)
	if asStatus.StorageDegraded {
		fmt.Fprintf(os.Stderr, "Aviso: %s\n", asStatus.StorageWarning)
	} else if asStatus.Corrupt {
		fmt.Fprintf(os.Stderr, "Aviso: %s (iniciando normalmente no Lobby; você pode descartá-lo na tela do Anfitrião).\n", asStatus.CorruptError)
	} else if asStatus.Available && asStatus.Summary != nil {
		fmt.Printf("Auto-save detectado (%s — Volta %d/%d). Use o Tabuleiro ou /host para retomar.\n",
			asStatus.Summary.TrackName, asStatus.Summary.LeaderLap, asStatus.Summary.TotalLaps)
	}
	srv := server.New(r, server.Config{
		Version:   version,
		Port:      *port,
		ActiveIP:  activeIP,
		LANURLs:   lanURLs,
		Offline:   offline,
		TracksDir: tracksDir,
		UIsDir:    uisDir,
	})
	defer srv.Close()

	addr := fmt.Sprintf("%s:%d", strings.TrimSpace(*bind), *port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Não foi possível iniciar o servidor em %s: %v\n", addr, err)
		os.Exit(1)
	}

	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	fmt.Printf("Cockpit Digital v%s — Modo Fórmula 1\n", version)
	fmt.Printf("Tabuleiro (Anfitrião): http://localhost:%d/\n", *port)
	if !offline {
		fmt.Printf("Painel de Controle (LAN): http://%s:%d/play\n", activeIP, *port)
	} else {
		fmt.Printf("Modo offline — Painel de Controle local: http://localhost:%d/play\n", *port)
	}
	fmt.Println("Pressione Ctrl+C para encerrar a Sala.")

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			fmt.Fprintf(os.Stderr, "Erro no servidor HTTP: %v\n", err)
			os.Exit(1)
		}
	case <-sigCh:
		fmt.Println("\nEncerrando a Sala...")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
	}
}

func resolveExecutableSubdir(sub string) string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Join(filepath.Dir(exe), sub)
}

func detectPrivateIPv4s() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || ip4.IsLinkLocalUnicast() || !ip4.IsPrivate() {
				continue
			}
			out = append(out, ip4.String())
		}
	}
	return out
}
