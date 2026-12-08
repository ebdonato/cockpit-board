package launcher_test

import (
	"strings"
	"testing"

	"github.com/ebdonato/cockpit-board/internal/launcher"
)

func mapEnv(m map[string]string) func(string) string {
	return func(k string) string {
		if m == nil {
			return ""
		}
		return m[k]
	}
}

func TestParseConfigDefaults(t *testing.T) {
	cfg, err := launcher.ParseConfig(nil, mapEnv(nil))
	if err != nil {
		t.Fatalf("ParseConfig(nil) error: %v", err)
	}
	if cfg.Port != 8080 {
		t.Errorf("expected default port 8080, got %d", cfg.Port)
	}
	if cfg.ExplicitPort {
		t.Errorf("expected ExplicitPort=false for defaults")
	}
	if cfg.Bind != "" {
		t.Errorf("expected default bind empty string, got %q", cfg.Bind)
	}
	if cfg.AdvertiseIP != "" {
		t.Errorf("expected default advertise-ip empty, got %q", cfg.AdvertiseIP)
	}
	if cfg.NoOpen {
		t.Errorf("expected default NoOpen=false")
	}
	if cfg.DataDir != "" {
		t.Errorf("expected default DataDir empty, got %q", cfg.DataDir)
	}
	if cfg.Verbose {
		t.Errorf("expected default Verbose=false")
	}
	if cfg.ShowVersion || cfg.ShowHelp {
		t.Errorf("expected ShowVersion=false and ShowHelp=false")
	}
}

func TestParseConfigEnvOverridesDefaults(t *testing.T) {
	env := mapEnv(map[string]string{
		"COCKPIT_PORT":         "9090",
		"COCKPIT_BIND":         "127.0.0.1",
		"COCKPIT_ADVERTISE_IP": "192.168.1.42",
		"COCKPIT_NO_OPEN":      "true",
		"COCKPIT_DATA_DIR":     "/tmp/cockpit-data",
		"COCKPIT_VERBOSE":      "1",
	})
	cfg, err := launcher.ParseConfig(nil, env)
	if err != nil {
		t.Fatalf("ParseConfig with env error: %v", err)
	}
	if cfg.Port != 9090 || !cfg.ExplicitPort {
		t.Errorf("expected port=9090 explicit=true, got port=%d explicit=%v", cfg.Port, cfg.ExplicitPort)
	}
	if cfg.Bind != "127.0.0.1" {
		t.Errorf("expected bind=127.0.0.1, got %q", cfg.Bind)
	}
	if cfg.AdvertiseIP != "192.168.1.42" {
		t.Errorf("expected advertise-ip=192.168.1.42, got %q", cfg.AdvertiseIP)
	}
	if !cfg.NoOpen {
		t.Errorf("expected NoOpen=true from COCKPIT_NO_OPEN")
	}
	if cfg.DataDir != "/tmp/cockpit-data" {
		t.Errorf("expected DataDir=/tmp/cockpit-data, got %q", cfg.DataDir)
	}
	if !cfg.Verbose {
		t.Errorf("expected Verbose=true from COCKPIT_VERBOSE")
	}
}

func TestParseConfigCLIFlagsBeatEnv(t *testing.T) {
	env := mapEnv(map[string]string{
		"COCKPIT_PORT":         "9090",
		"COCKPIT_BIND":         "127.0.0.1",
		"COCKPIT_ADVERTISE_IP": "192.168.1.42",
		"COCKPIT_NO_OPEN":      "true",
		"COCKPIT_DATA_DIR":     "/env/data",
		"COCKPIT_VERBOSE":      "true",
	})
	args := []string{
		"--port", "8085",
		"--bind=",
		"--advertise-ip", "10.0.0.7",
		"--no-open=false",
		"--data-dir", "/cli/data",
		"--verbose=false",
	}
	cfg, err := launcher.ParseConfig(args, env)
	if err != nil {
		t.Fatalf("ParseConfig CLI over env error: %v", err)
	}
	if cfg.Port != 8085 || !cfg.ExplicitPort {
		t.Errorf("expected CLI port 8085 explicit=true, got %d (%v)", cfg.Port, cfg.ExplicitPort)
	}
	if cfg.Bind != "" {
		t.Errorf("expected CLI empty bind to override env, got %q", cfg.Bind)
	}
	if cfg.AdvertiseIP != "10.0.0.7" {
		t.Errorf("expected CLI advertise-ip 10.0.0.7, got %q", cfg.AdvertiseIP)
	}
	if cfg.NoOpen {
		t.Errorf("expected CLI --no-open=false to override COCKPIT_NO_OPEN=true")
	}
	if cfg.DataDir != "/cli/data" {
		t.Errorf("expected CLI data-dir /cli/data, got %q", cfg.DataDir)
	}
	if cfg.Verbose {
		t.Errorf("expected CLI --verbose=false to override COCKPIT_VERBOSE=true")
	}
}

func TestParseConfigExplicitDefaultPortSetsExplicitFlag(t *testing.T) {
	cfg, err := launcher.ParseConfig([]string{"--port", "8080"}, mapEnv(nil))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Port != 8080 || !cfg.ExplicitPort {
		t.Fatalf("expected --port 8080 to mark ExplicitPort=true, got %+v", cfg)
	}
}

func TestParseConfigVersionAndHelp(t *testing.T) {
	cfg, err := launcher.ParseConfig([]string{"--version"}, mapEnv(nil))
	if err != nil {
		t.Fatalf("unexpected error for --version: %v", err)
	}
	if !cfg.ShowVersion {
		t.Errorf("expected ShowVersion=true")
	}

	for _, flagArg := range []string{"--help", "-h"} {
		cfg, err := launcher.ParseConfig([]string{flagArg}, mapEnv(nil))
		if err != nil {
			t.Fatalf("unexpected error for %s: %v", flagArg, err)
		}
		if !cfg.ShowHelp {
			t.Errorf("expected ShowHelp=true for %s", flagArg)
		}
	}

	help := launcher.FormatHelp("1.0.0")
	for _, token := range []string{
		"--port", "COCKPIT_PORT",
		"--bind", "COCKPIT_BIND",
		"--advertise-ip", "COCKPIT_ADVERTISE_IP",
		"--no-open", "COCKPIT_NO_OPEN",
		"--data-dir", "COCKPIT_DATA_DIR",
		"--verbose", "COCKPIT_VERBOSE",
		"--version", "--help",
	} {
		if !strings.Contains(help, token) {
			t.Errorf("help text missing %q", token)
		}
	}
}

func TestParseConfigValidationErrorsInPTBR(t *testing.T) {
	cases := []struct {
		name string
		args []string
		env  map[string]string
	}{
		{"invalid env port", nil, map[string]string{"COCKPIT_PORT": "abc"}},
		{"out of range env port", nil, map[string]string{"COCKPIT_PORT": "70000"}},
		{"zero cli port", []string{"--port", "0"}, nil},
		{"invalid advertise ip", []string{"--advertise-ip", "nao-e-ip"}, nil},
		{"ipv6 advertise ip rejected", []string{"--advertise-ip", "fe80::1"}, nil},
		{"invalid env bool no-open", nil, map[string]string{"COCKPIT_NO_OPEN": "talvez"}},
		{"invalid env bool verbose", nil, map[string]string{"COCKPIT_VERBOSE": "2"}},
		{"unknown flag", []string{"--desconhecida"}, nil},
		{"unexpected positional arg", []string{"extra"}, nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := launcher.ParseConfig(tc.args, mapEnv(tc.env)); err == nil {
				t.Errorf("expected validation error for %s, got nil", tc.name)
			}
		})
	}
}
