package launcher

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ebdonato/cockpit-board/internal/save"
)

// PathDeps injects OS path discovery seams for deterministic testing.
type PathDeps struct {
	ExecutablePath func() (string, error)
	EvalSymlinks   func(string) (string, error)
	FallbackDir    func() string
}

// Paths holds the resolved executable-anchored (or --data-dir) runtime directories.
// Empty tracks/ or uis/ directories are never auto-created.
type Paths struct {
	BaseDir           string
	TracksDir         string
	UIsDir            string
	FallbackDir       string
	AnchoredToDataDir bool
}

// ResolvePaths anchors tracks/, uis/, and autosave.save.json to explicitDataDir if set,
// otherwise to the real symlink-resolved directory of the executable (never CWD).
func ResolvePaths(explicitDataDir string, deps PathDeps) (Paths, error) {
	exeFn := deps.ExecutablePath
	if exeFn == nil {
		exeFn = os.Executable
	}
	evalFn := deps.EvalSymlinks
	if evalFn == nil {
		evalFn = filepath.EvalSymlinks
	}
	fallbackFn := deps.FallbackDir
	if fallbackFn == nil {
		fallbackFn = save.DefaultFallbackDir
	}

	var baseDir string
	anchoredToDataDir := false

	if trimmed := strings.TrimSpace(explicitDataDir); trimmed != "" {
		abs, err := filepath.Abs(trimmed)
		if err != nil {
			return Paths{}, fmt.Errorf("não foi possível resolver o caminho de --data-dir (%q): %w", trimmed, err)
		}
		baseDir = filepath.Clean(abs)
		anchoredToDataDir = true
	} else {
		exePath, err := exeFn()
		if err != nil {
			return Paths{}, fmt.Errorf("não foi possível identificar o diretório do executável: %w", err)
		}
		if resolved, err := evalFn(exePath); err == nil && strings.TrimSpace(resolved) != "" {
			exePath = resolved
		}
		baseDir = filepath.Clean(filepath.Dir(exePath))
	}

	fallbackDir := strings.TrimSpace(fallbackFn())
	if fallbackDir != "" {
		fallbackDir = filepath.Clean(fallbackDir)
	}

	return Paths{
		BaseDir:           baseDir,
		TracksDir:         filepath.Join(baseDir, "tracks"),
		UIsDir:            filepath.Join(baseDir, "uis"),
		FallbackDir:       fallbackDir,
		AnchoredToDataDir: anchoredToDataDir,
	}, nil
}

// EffectiveAutosaveDir returns the directory actively used for autosave.save.json,
// reflecting automatic fallback to the OS user data directory when the primary directory is read-only.
func (p Paths) EffectiveAutosaveDir(st save.AutosaveStatus) string {
	if strings.TrimSpace(st.Path) != "" {
		return filepath.Clean(filepath.Dir(st.Path))
	}
	if st.UsingFallbackDir && p.FallbackDir != "" {
		return p.FallbackDir
	}
	return p.BaseDir
}

// EffectiveTracksDir returns tracks/ under the active data directory (falling back to FallbackDir when BaseDir is read-only, US #12).
func (p Paths) EffectiveTracksDir(st save.AutosaveStatus) string {
	return filepath.Join(p.EffectiveAutosaveDir(st), "tracks")
}

// EffectiveUIsDir returns uis/ under the active data directory (falling back to FallbackDir when BaseDir is read-only, US #12).
func (p Paths) EffectiveUIsDir(st save.AutosaveStatus) string {
	return filepath.Join(p.EffectiveAutosaveDir(st), "uis")
}
