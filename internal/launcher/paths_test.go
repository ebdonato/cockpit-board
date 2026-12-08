package launcher_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ebdonato/cockpit-board/internal/launcher"
	"github.com/ebdonato/cockpit-board/internal/save"
)

func TestResolvePathsAnchorsToResolvedExecutableNotCWD(t *testing.T) {
	realBinDir := t.TempDir()
	symlinkDir := t.TempDir()
	otherCWD := t.TempDir()

	realExe := filepath.Join(realBinDir, "cockpit.exe")
	symlinkExe := filepath.Join(symlinkDir, "cockpit-link.exe")

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(otherCWD); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	fallbackDir := filepath.Join(t.TempDir(), "user-config", "cockpit-digital")

	paths, err := launcher.ResolvePaths("", launcher.PathDeps{
		ExecutablePath: func() (string, error) { return symlinkExe, nil },
		EvalSymlinks: func(p string) (string, error) {
			if p == symlinkExe {
				return realExe, nil
			}
			return p, nil
		},
		FallbackDir: func() string { return fallbackDir },
	})
	if err != nil {
		t.Fatalf("ResolvePaths failed: %v", err)
	}

	if paths.BaseDir != realBinDir {
		t.Errorf("expected BaseDir=%q (resolved exe dir), got %q", realBinDir, paths.BaseDir)
	}
	if paths.TracksDir != filepath.Join(realBinDir, "tracks") {
		t.Errorf("expected TracksDir=%q, got %q", filepath.Join(realBinDir, "tracks"), paths.TracksDir)
	}
	if paths.UIsDir != filepath.Join(realBinDir, "uis") {
		t.Errorf("expected UIsDir=%q, got %q", filepath.Join(realBinDir, "uis"), paths.UIsDir)
	}
	if paths.FallbackDir != fallbackDir {
		t.Errorf("expected FallbackDir=%q, got %q", fallbackDir, paths.FallbackDir)
	}
	if paths.AnchoredToDataDir {
		t.Errorf("expected AnchoredToDataDir=false when --data-dir is empty")
	}

	// Must NEVER create empty tracks/ or uis/ directories automatically.
	if _, err := os.Stat(paths.TracksDir); !os.IsNotExist(err) {
		t.Errorf("expected tracks/ NOT to be auto-created, stat err=%v", err)
	}
	if _, err := os.Stat(paths.UIsDir); !os.IsNotExist(err) {
		t.Errorf("expected uis/ NOT to be auto-created, stat err=%v", err)
	}
}

func TestResolvePathsHonorsExplicitDataDirAndReadOnlyFallback(t *testing.T) {
	explicitDir := filepath.Join(t.TempDir(), "custom-data")
	fallbackDir := filepath.Join(t.TempDir(), "fallback-user-data")

	paths, err := launcher.ResolvePaths(explicitDir, launcher.PathDeps{
		ExecutablePath: func() (string, error) { return "/should/not/be/used/cockpit", nil },
		FallbackDir:    func() string { return fallbackDir },
	})
	if err != nil {
		t.Fatalf("ResolvePaths explicit failed: %v", err)
	}
	if paths.BaseDir != explicitDir {
		t.Errorf("expected BaseDir=%q, got %q", explicitDir, paths.BaseDir)
	}
	if !paths.AnchoredToDataDir {
		t.Errorf("expected AnchoredToDataDir=true")
	}

	// Simulate an unwritable primaryDir by pointing it at a regular file path (works cleanly on Windows & POSIX).
	blockingFile := filepath.Join(t.TempDir(), "readonly-blocker")
	if err := os.WriteFile(blockingFile, []byte("x"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	store := save.NewAutosaveStore(blockingFile, fallbackDir)
	st := store.Inspect()
	if !st.UsingFallbackDir {
		t.Errorf("expected UsingFallbackDir=true when primary dir is unwritable, got %+v", st)
	}
	if st.StorageDegraded {
		t.Errorf("expected StorageDegraded=false when fallback dir is writable, got %+v", st)
	}
	if effective := paths.EffectiveAutosaveDir(st); effective != fallbackDir {
		t.Errorf("expected EffectiveAutosaveDir=%q, got %q", fallbackDir, effective)
	}
}
