package launcher

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
)

// DefaultPort is the canonical default TCP port for Cockpit Digital.
const DefaultPort = 8080

// Config holds the resolved startup options with precedence: CLI flag > COCKPIT_* env > default.
type Config struct {
	Port         int
	ExplicitPort bool
	Bind         string
	AdvertiseIP  string
	NoOpen       bool
	DataDir      string
	Verbose      bool
	ShowVersion  bool
	ShowHelp     bool
}

// ParseConfig parses CLI args and COCKPIT_* environment variables with strict precedence:
// CLI flag > COCKPIT_* env > default.
func ParseConfig(args []string, getenv func(string) string) (Config, error) {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}

	cfg := Config{
		Port: DefaultPort,
	}

	// 1. Apply COCKPIT_* environment variables over defaults.
	if raw := strings.TrimSpace(getenv("COCKPIT_PORT")); raw != "" {
		p, err := parsePort(raw)
		if err != nil {
			return Config{}, fmt.Errorf("valor inválido em COCKPIT_PORT=%q: %w", raw, err)
		}
		cfg.Port = p
		cfg.ExplicitPort = true
	}

	if raw := strings.TrimSpace(getenv("COCKPIT_BIND")); raw != "" {
		cfg.Bind = raw
	}

	if raw := strings.TrimSpace(getenv("COCKPIT_ADVERTISE_IP")); raw != "" {
		ip, err := parseIPv4(raw)
		if err != nil {
			return Config{}, fmt.Errorf("valor inválido em COCKPIT_ADVERTISE_IP=%q: %w", raw, err)
		}
		cfg.AdvertiseIP = ip
	}

	if raw := strings.TrimSpace(getenv("COCKPIT_NO_OPEN")); raw != "" {
		b, err := parseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("valor inválido em COCKPIT_NO_OPEN=%q: %w", raw, err)
		}
		cfg.NoOpen = b
	}

	if raw := strings.TrimSpace(getenv("COCKPIT_DATA_DIR")); raw != "" {
		cfg.DataDir = raw
	}

	if raw := strings.TrimSpace(getenv("COCKPIT_VERBOSE")); raw != "" {
		b, err := parseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("valor inválido em COCKPIT_VERBOSE=%q: %w", raw, err)
		}
		cfg.Verbose = b
	}

	// 2. Parse CLI flags (override env and defaults).
	fs := flag.NewFlagSet("cockpit", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	portVal := cfg.Port
	bindVal := cfg.Bind
	advIPVal := cfg.AdvertiseIP
	noOpenVal := cfg.NoOpen
	dataDirVal := cfg.DataDir
	verboseVal := cfg.Verbose
	showVersion := false
	showHelp := false

	fs.IntVar(&portVal, "port", cfg.Port, "")
	fs.StringVar(&bindVal, "bind", cfg.Bind, "")
	fs.StringVar(&advIPVal, "advertise-ip", cfg.AdvertiseIP, "")
	fs.BoolVar(&noOpenVal, "no-open", cfg.NoOpen, "")
	fs.StringVar(&dataDirVal, "data-dir", cfg.DataDir, "")
	fs.BoolVar(&verboseVal, "verbose", cfg.Verbose, "")
	fs.BoolVar(&showVersion, "version", false, "")
	fs.BoolVar(&showHelp, "help", false, "")
	fs.BoolVar(&showHelp, "h", false, "")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			cfg.ShowHelp = true
			return cfg, nil
		}
		return Config{}, fmt.Errorf("parâmetro de linha de comando inválido: %v. Use --help para ver as opções disponíveis", err)
	}

	if fs.NArg() > 0 {
		return Config{}, fmt.Errorf("argumento posicional inesperado: %q. Use --help para ver as opções disponíveis", fs.Arg(0))
	}

	if showHelp {
		cfg.ShowHelp = true
		return cfg, nil
	}
	if showVersion {
		cfg.ShowVersion = true
		return cfg, nil
	}

	visited := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) {
		visited[f.Name] = true
	})

	if visited["port"] {
		if portVal < 1 || portVal > 65535 {
			return Config{}, fmt.Errorf("porta inválida em --port=%d: informe um número inteiro entre 1 e 65535", portVal)
		}
		cfg.Port = portVal
		cfg.ExplicitPort = true
	}

	if visited["bind"] {
		cfg.Bind = strings.TrimSpace(bindVal)
	}

	if visited["advertise-ip"] {
		raw := strings.TrimSpace(advIPVal)
		if raw == "" {
			cfg.AdvertiseIP = ""
		} else {
			ip, err := parseIPv4(raw)
			if err != nil {
				return Config{}, fmt.Errorf("valor inválido em --advertise-ip=%q: %w", raw, err)
			}
			cfg.AdvertiseIP = ip
		}
	}

	if visited["no-open"] {
		cfg.NoOpen = noOpenVal
	}

	if visited["data-dir"] {
		cfg.DataDir = strings.TrimSpace(dataDirVal)
	}

	if visited["verbose"] {
		cfg.Verbose = verboseVal
	}

	return cfg, nil
}

// FormatHelp returns the PT-BR CLI help text documenting flags, COCKPIT_* env vars, defaults, and precedence.
func FormatHelp(version string) string {
	if strings.TrimSpace(version) == "" {
		version = "0.1.0"
	}
	return fmt.Sprintf(`Cockpit Digital v%s — Modo Fórmula 1

Uso:
  cockpit [opções]

Precedência:
  flag CLI > variável de ambiente COCKPIT_* > valor padrão

Opções:
  --port <número>        Porta TCP do servidor local (env: COCKPIT_PORT, padrão: 8080)
  --bind <endereço>      Endereço de escuta TCP (env: COCKPIT_BIND, padrão: "" = todas as interfaces)
  --advertise-ip <ipv4>  IPv4 anunciado no QR code da LAN (env: COCKPIT_ADVERTISE_IP, padrão: automático)
  --no-open              Não abre o navegador automaticamente (env: COCKPIT_NO_OPEN, padrão: false)
  --data-dir <caminho>   Diretório base para tracks/, uis/ e autosave.save.json (env: COCKPIT_DATA_DIR, padrão: pasta do executável)
  --verbose              Exibe logs detalhados no terminal (env: COCKPIT_VERBOSE, padrão: false)
  --version              Exibe a versão do Cockpit Digital e encerra
  --help, -h             Exibe esta mensagem de ajuda e encerra
`, version)
}

func parsePort(raw string) (int, error) {
	p, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || p < 1 || p > 65535 {
		return 0, fmt.Errorf("informe uma porta TCP válida entre 1 e 65535")
	}
	return p, nil
}

func parseIPv4(raw string) (string, error) {
	ip := net.ParseIP(strings.TrimSpace(raw))
	if ip == nil {
		return "", fmt.Errorf("informe um endereço IPv4 válido (ex.: 192.168.1.50)")
	}
	ip4 := ip.To4()
	if ip4 == nil {
		return "", fmt.Errorf("apenas endereços IPv4 numéricos são suportados para o QR code da LAN")
	}
	return ip4.String(), nil
}

func parseBool(raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on", "sim":
		return true, nil
	case "0", "false", "no", "off", "nao", "não":
		return false, nil
	default:
		return false, fmt.Errorf("informe true/false ou 1/0")
	}
}
