package launcher

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ebdonato/cockpit-board/internal/assets"
	"github.com/ebdonato/cockpit-board/internal/room"
	"github.com/ebdonato/cockpit-board/internal/save"
	"github.com/ebdonato/cockpit-board/internal/server"
	"github.com/ebdonato/cockpit-board/internal/track"
)

const (
	defaultShutdownTimeout     = 5 * time.Second
	defaultOfflinePollInterval = 5 * time.Second
)

// Deps injects external OS/network/browser/signal seams for Run.
type Deps struct {
	Version             string
	Getenv              func(string) string
	Stdout              io.Writer
	Stderr              io.Writer
	Stdin               io.Reader
	ExecutablePath      func() (string, error)
	EvalSymlinks        func(string) (string, error)
	FallbackDir         func() string
	Interfaces          InterfaceProvider
	Listen              ListenFunc
	ProbeInfo           ProbeInfoFunc
	OpenBrowser         BrowserOpener
	Signals             <-chan os.Signal
	ShutdownTimeout     time.Duration
	OfflinePollInterval time.Duration
	PauseOnFatal        func() bool
	ForceExit           func(code int)
}

type networkAdapter struct {
	nm *NetworkManager
}

func (a *networkAdapter) Status() server.NetworkState {
	return toServerNetworkState(a.nm.Status())
}

func (a *networkAdapter) Refresh() (server.NetworkState, bool) {
	st, changed := a.nm.Refresh()
	return toServerNetworkState(st), changed
}

func (a *networkAdapter) SelectIP(ip string) (server.NetworkState, error) {
	st, err := a.nm.SelectIP(ip)
	if err != nil {
		return server.NetworkState{}, err
	}
	return toServerNetworkState(st), nil
}

func toServerNetworkState(st NetworkStatus) server.NetworkState {
	cands := make([]server.NetworkCandidate, len(st.Candidates))
	for i, c := range st.Candidates {
		cands[i] = server.NetworkCandidate{
			IP:            c.IP,
			InterfaceName: c.InterfaceName,
			Kind:          c.Kind,
			Score:         c.Score,
			Recommended:   c.Recommended,
		}
	}
	return server.NetworkState{
		ActiveIP:       st.ActiveIP,
		PlayURL:        st.PlayURL,
		LocalPlayURL:   st.LocalPlayURL,
		LANURLs:        st.LANURLs,
		Port:           st.Port,
		Offline:        st.Offline,
		ManualOverride: st.ManualOverride,
		IPLost:         st.IPLost,
		IPLostWarning:  st.IPLostWarning,
		VPNDetected:    st.VPNDetected,
		VPNInterfaces:  st.VPNInterfaces,
		VPNWarning:     st.VPNWarning,
		Candidates:     cands,
	}
}

// Run executes the complete Cockpit Digital CLI/server lifecycle and returns the process exit code.
func Run(ctx context.Context, args []string, deps Deps) int {
	if deps.Version == "" {
		deps.Version = "0.1.0"
	}
	if deps.Getenv == nil {
		deps.Getenv = os.Getenv
	}
	if deps.Stdout == nil {
		deps.Stdout = os.Stdout
	}
	if deps.Stderr == nil {
		deps.Stderr = os.Stderr
	}
	if deps.Stdin == nil {
		deps.Stdin = os.Stdin
	}
	if deps.OpenBrowser == nil {
		deps.OpenBrowser = OpenDefaultBrowser
	}
	if deps.ShutdownTimeout <= 0 {
		deps.ShutdownTimeout = defaultShutdownTimeout
	}
	if deps.OfflinePollInterval <= 0 {
		deps.OfflinePollInterval = defaultOfflinePollInterval
	}
	if deps.PauseOnFatal == nil {
		deps.PauseOnFatal = DefaultPauseOnFatal
	}
	if deps.ForceExit == nil {
		deps.ForceExit = os.Exit
	}

	failFatal := func(format string, a ...any) int {
		fmt.Fprintf(deps.Stderr, "Erro: "+format+"\n", a...)
		if deps.PauseOnFatal() {
			fmt.Fprint(deps.Stderr, "\nPressione Enter para fechar...")
			scanner := bufio.NewScanner(deps.Stdin)
			_ = scanner.Scan()
		}
		return 1
	}

	cfg, err := ParseConfig(args, deps.Getenv)
	if err != nil {
		return failFatal("%v", err)
	}
	if cfg.ShowHelp {
		fmt.Fprint(deps.Stdout, FormatHelp(deps.Version))
		return 0
	}
	if cfg.ShowVersion {
		fmt.Fprintf(deps.Stdout, "Cockpit Digital v%s\n", deps.Version)
		return 0
	}

	// Acquire port BEFORE touching autosave.save.json so a second accidental double-click
	// never interferes with an active Cockpit Digital instance on port 8080.
	bindRes, err := AcquireListener(ctx, cfg, deps.Listen, deps.ProbeInfo)
	if err != nil {
		return failFatal("%v", err)
	}
	if bindRes.ExistingInstance {
		fmt.Fprintf(deps.Stdout, "Cockpit Digital já está em execução em %s.\n", bindRes.ExistingURL)
		if !cfg.NoOpen {
			fmt.Fprintln(deps.Stdout, "Abrindo a instância ativa no navegador...")
			if openErr := deps.OpenBrowser(bindRes.ExistingURL); openErr != nil && cfg.Verbose {
				fmt.Fprintf(deps.Stderr, "[verbose] Não foi possível abrir o navegador automaticamente: %v\n", openErr)
			}
		}
		return 0
	}
	ln := bindRes.Listener

	paths, err := ResolvePaths(cfg.DataDir, PathDeps{
		ExecutablePath: deps.ExecutablePath,
		EvalSymlinks:   deps.EvalSymlinks,
		FallbackDir:    deps.FallbackDir,
	})
	if err != nil {
		_ = ln.Close()
		return failFatal("%v", err)
	}

	loadedTrack, err := track.Parse(assets.DefaultTrackJSON())
	if err != nil {
		_ = ln.Close()
		return failFatal("falha ao carregar a Pista padrão embutida: %v", err)
	}

	r := room.New(loadedTrack, room.RealClock{})
	autosaveStore := save.NewAutosaveStore(paths.BaseDir, paths.FallbackDir)
	asStatus := autosaveStore.Inspect()
	r.SetAutosave(autosaveStore)
	effectiveDir := paths.EffectiveAutosaveDir(asStatus)
	effectiveTracksDir := paths.EffectiveTracksDir(asStatus)
	effectiveUIsDir := paths.EffectiveUIsDir(asStatus)

	netMgr := NewNetworkManager(bindRes.Port, cfg.AdvertiseIP, deps.Interfaces)
	netStatus := netMgr.Status()

	apiShutdownCh := make(chan string, 1)
	var shutdownReqOnce sync.Once
	requestShutdown := func(reason string) {
		shutdownReqOnce.Do(func() {
			apiShutdownCh <- reason
		})
	}

	srv := server.New(r, server.Config{
		Version:          deps.Version,
		Port:             bindRes.Port,
		ActiveIP:         netStatus.ActiveIP,
		LANURLs:          netStatus.LANURLs,
		Offline:          netStatus.Offline,
		Network:          &networkAdapter{nm: netMgr},
		DataDir:          paths.BaseDir,
		EffectiveDataDir: effectiveDir,
		OnShutdown:       requestShutdown,
		TracksDir:        effectiveTracksDir,
		UIsDir:           effectiveUIsDir,
	})
	defer srv.Close()

	var handler http.Handler = srv.Handler()
	if cfg.Verbose {
		handler = verboseLoggingMiddleware(handler, deps.Stdout)
	}

	httpSrv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	printStartupBanner(deps.Stdout, deps.Stderr, deps.Version, bindRes, netStatus, paths, effectiveDir, asStatus, cfg.Verbose)

	var sigCh <-chan os.Signal
	var ownedSigCh chan os.Signal
	if deps.Signals != nil {
		sigCh = deps.Signals
	} else {
		ownedSigCh = make(chan os.Signal, 2)
		signal.Notify(ownedSigCh, os.Interrupt, syscall.SIGTERM)
		defer signal.Stop(ownedSigCh)
		sigCh = ownedSigCh
	}

	serveErrCh := make(chan error, 1)
	go func() {
		if serveErr := httpSrv.Serve(ln); serveErr != nil && serveErr != http.ErrServerClosed {
			serveErrCh <- serveErr
		}
		close(serveErrCh)
	}()

	// Open browser AFTER listener is bound and Serve goroutine is active; never abort on headless failure.
	localURL := fmt.Sprintf("http://localhost:%d/", bindRes.Port)
	if !cfg.NoOpen {
		if openErr := deps.OpenBrowser(localURL); openErr != nil && cfg.Verbose {
			fmt.Fprintf(deps.Stderr, "[verbose] Abertura automática do navegador ignorada (ambiente sem GUI ou erro): %v\n", openErr)
		}
	}

	// Lightweight periodic check while offline so LAN recovery updates the QR code automatically.
	stopPoll := make(chan struct{})
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		ticker := time.NewTicker(deps.OfflinePollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopPoll:
				return
			case <-ticker.C:
				cur := netMgr.Status()
				if !cur.Offline {
					continue
				}
				next, changed := netMgr.Refresh()
				if changed {
					srv.BroadcastNetworkChanged(toServerNetworkState(next))
					if cfg.Verbose {
						fmt.Fprintf(deps.Stdout, "[verbose] Rede local detectada automaticamente: %s\n", next.PlayURL)
					}
				}
			}
		}
	}()

	shutdownMessage := server.DefaultShutdownMessage
	select {
	case serveErr := <-serveErrCh:
		close(stopPoll)
		<-pollDone
		if serveErr != nil {
			return failFatal("erro no servidor HTTP: %v", serveErr)
		}
		return 0
	case <-ctx.Done():
	case sig := <-sigCh:
		if cfg.Verbose {
			fmt.Fprintf(deps.Stdout, "\n[verbose] Sinal recebido (%v); iniciando encerramento limpo...\n", sig)
		}
	case msg := <-apiShutdownCh:
		if strings.TrimSpace(msg) != "" {
			shutdownMessage = msg
		}
	}

	close(stopPoll)
	<-pollDone

	fmt.Fprintln(deps.Stdout, "\nEncerrando o Cockpit Digital com segurança... (pressione Ctrl+C novamente para forçar)")

	// Second Ctrl+C / SIGTERM forces immediate exit.
	forceWatchDone := make(chan struct{})
	go func() {
		select {
		case <-sigCh:
			fmt.Fprintln(deps.Stderr, "\nEncerramento forçado pelo usuário.")
			deps.ForceExit(1)
		case <-forceWatchDone:
		}
	}()
	defer close(forceWatchDone)

	// 1. Flush any pending atomic autosave.save.json synchronously.
	r.FlushAutosave()

	// 2. Broadcast { "type": "shutdown" } + close 1001 Going Away on all WebSockets.
	srv.BeginShutdown(shutdownMessage)

	// 3. Gracefully shut down the HTTP server within bounded timeout (default 5s).
	shutCtx, cancel := context.WithTimeout(context.Background(), deps.ShutdownTimeout)
	defer cancel()
	if err := httpSrv.Shutdown(shutCtx); err != nil && cfg.Verbose {
		fmt.Fprintf(deps.Stderr, "[verbose] Timeout ao encerrar conexões HTTP restantes: %v\n", err)
	}

	return 0
}

func printStartupBanner(
	stdout, stderr io.Writer,
	version string,
	bindRes BindResult,
	netStatus NetworkStatus,
	paths Paths,
	effectiveDir string,
	asStatus save.AutosaveStatus,
	verbose bool,
) {
	fmt.Fprintf(stdout, "Cockpit Digital v%s — Modo Fórmula 1\n", version)
	if bindRes.FallbackUsed {
		fmt.Fprintf(stdout, "Aviso: porta padrão %d ocupada por outro aplicativo; usando porta %d.\n", DefaultPort, bindRes.Port)
	}
	fmt.Fprintf(stdout, "Tabuleiro (Anfitrião):    http://localhost:%d/\n", bindRes.Port)
	fmt.Fprintf(stdout, "Painel do Anfitrião:      http://localhost:%d/host\n", bindRes.Port)
	if !netStatus.Offline && netStatus.ActiveIP != "" {
		fmt.Fprintf(stdout, "Painel de Controle (LAN): %s\n", netStatus.PlayURL)
		if netStatus.VPNDetected {
			fmt.Fprintf(stdout, "Aviso de rede: %s\n", netStatus.VPNWarning)
		}
	} else {
		fmt.Fprintf(stdout, "Modo offline — nenhuma interface de rede local IPv4 ativa.\n")
		fmt.Fprintf(stdout, "Painel de Controle local: %s\n", netStatus.LocalPlayURL)
	}

	if asStatus.UsingFallbackDir {
		fmt.Fprintf(stdout, "Diretório de dados (fallback do SO): %s (pasta do executável somente leitura: %s)\n", effectiveDir, paths.BaseDir)
	} else {
		fmt.Fprintf(stdout, "Diretório de dados: %s\n", effectiveDir)
	}

	if asStatus.StorageDegraded {
		fmt.Fprintf(stderr, "Aviso: %s\n", asStatus.StorageWarning)
	} else if asStatus.Corrupt {
		fmt.Fprintf(stderr, "Aviso: %s (iniciando normalmente no Lobby; você pode descartá-lo na tela do Anfitrião).\n", asStatus.CorruptError)
	} else if asStatus.Available && asStatus.Summary != nil {
		fmt.Fprintf(stdout, "Auto-save detectado (%s — Volta %d/%d). Use o Tabuleiro ou /host para retomar.\n",
			asStatus.Summary.TrackName, asStatus.Summary.LeaderLap, asStatus.Summary.TotalLaps)
	}

	if verbose {
		fmt.Fprintf(stdout, "[verbose] tracks/: %s | uis/: %s | candidatos IPv4: %d\n", paths.EffectiveTracksDir(asStatus), paths.EffectiveUIsDir(asStatus), len(netStatus.Candidates))
	}
	fmt.Fprintln(stdout, "Pressione Ctrl+C para encerrar a Sala com segurança.")
}

func verboseLoggingMiddleware(next http.Handler, out io.Writer) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		fmt.Fprintf(out, "[verbose] %s %s (%s) em %s\n", r.Method, r.URL.Path, r.RemoteAddr, time.Since(start).Round(time.Millisecond))
	})
}
