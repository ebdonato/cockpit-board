package save_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ebdonato/cockpit-board/internal/engine"
	"github.com/ebdonato/cockpit-board/internal/save"
)

func makeActiveSaveBytes(t *testing.T) []byte {
	t.Helper()
	lt := loadMinimalOvalTrack(t)
	st, _, err := engine.NewRace(lt, []engine.PilotInput{
		{ID: "pilot-1", Name: "Ayrton", Color: "yellow"},
		{ID: "pilot-2", Name: "Alain", Color: "red"},
	}, engine.Settings{
		TotalLaps:       5,
		WeatherDeck:     engine.WeatherDeckConfig{Sun: 6, Rain: 6},
		MaxTurnAngleDeg: 60,
		TurnOrder:       engine.TurnOrderFixed,
		FinishRule:      engine.FinishRuleAllFinish,
	}, engine.NewSeededRNG(7))
	if err != nil {
		t.Fatalf("NewRace failed: %v", err)
	}
	raw, err := save.Encode(lt, st, nil, time.Date(2026, 12, 8, 20, 15, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	return raw
}

func TestAutosaveAtomicWriteInspectLoadAndDiscard(t *testing.T) {
	primary := t.TempDir()
	fallback := t.TempDir()
	store := save.NewAutosaveStore(primary, fallback)

	st0 := store.Inspect()
	if st0.Available || st0.Corrupt || st0.StorageDegraded || st0.UsingFallbackDir {
		t.Fatalf("expected clean initial autosave status, got %+v", st0)
	}

	raw := makeActiveSaveBytes(t)
	if err := store.SaveBytes(raw); err != nil {
		t.Fatalf("SaveBytes failed: %v", err)
	}

	// Verify autosave.save.json exists and no temporary files remain in directory.
	entries, err := os.ReadDir(primary)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != save.AutosaveFilename {
		t.Fatalf("expected only %s in dir, got %v", save.AutosaveFilename, entries)
	}

	// Simulate fresh restart inspecting existing autosave.
	restarted := save.NewAutosaveStore(primary, fallback)
	st1 := restarted.Inspect()
	if !st1.Available || st1.Corrupt || st1.Summary == nil {
		t.Fatalf("expected available autosave with summary on boot, got %+v", st1)
	}
	if st1.Summary.TrackID != "oval-teste" || st1.Summary.PilotCount != 2 || st1.Summary.ActivePilotCount != 2 {
		t.Fatalf("unexpected autosave summary: %+v", st1.Summary)
	}

	decoded, err := restarted.Load()
	if err != nil {
		t.Fatalf("Load autosave failed: %v", err)
	}
	if decoded.Track.Def.ID != "oval-teste" || len(decoded.Race.Cars) != 2 {
		t.Fatalf("unexpected decoded autosave: track=%s cars=%d", decoded.Track.Def.ID, len(decoded.Race.Cars))
	}

	// Discard removes file and clears status.
	st2, err := restarted.Discard()
	if err != nil {
		t.Fatalf("Discard failed: %v", err)
	}
	if st2.Available || st2.Corrupt {
		t.Fatalf("expected cleared autosave status after Discard, got %+v", st2)
	}
	if _, err := os.Stat(filepath.Join(primary, save.AutosaveFilename)); !os.IsNotExist(err) {
		t.Fatalf("expected autosave file removed, stat err=%v", err)
	}
}

func TestAutosaveReadOnlyPrimaryFallsBackToFallbackDir(t *testing.T) {
	base := t.TempDir()
	// Create a regular file where primaryDir points so creating files inside primaryDir fails on all OSes.
	blockingFile := filepath.Join(base, "readonly-marker")
	if err := os.WriteFile(blockingFile, []byte("x"), 0o644); err != nil {
		t.Fatalf("create blocking file: %v", err)
	}
	unwritablePrimary := filepath.Join(blockingFile, "cannot-write")
	fallback := filepath.Join(base, "user-data")

	store := save.NewAutosaveStore(unwritablePrimary, fallback)
	st := store.Inspect()
	if !st.UsingFallbackDir || st.StorageDegraded {
		t.Fatalf("expected fallback dir active without degraded mode, got %+v", st)
	}

	raw := makeActiveSaveBytes(t)
	if err := store.SaveBytes(raw); err != nil {
		t.Fatalf("SaveBytes to fallback dir failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fallback, save.AutosaveFilename)); err != nil {
		t.Fatalf("expected autosave in fallback dir, err=%v", err)
	}
}

func TestAutosaveDegradedModeWhenBothDirsUnwritable(t *testing.T) {
	base := t.TempDir()
	blocker := filepath.Join(base, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("create blocker: %v", err)
	}
	store := save.NewAutosaveStore(filepath.Join(blocker, "p"), filepath.Join(blocker, "f"))
	st := store.Inspect()
	if !st.StorageDegraded || st.StorageWarning == "" {
		t.Fatalf("expected StorageDegraded with PT-BR warning, got %+v", st)
	}
}

func TestAutosaveCorruptFileOnBootDoesNotCrashAndCanBeDiscarded(t *testing.T) {
	primary := t.TempDir()
	corruptPath := filepath.Join(primary, save.AutosaveFilename)
	if err := os.WriteFile(corruptPath, []byte(`{"broken": true`), 0o644); err != nil {
		t.Fatalf("write corrupt autosave: %v", err)
	}

	store := save.NewAutosaveStore(primary, t.TempDir())
	st := store.Inspect()
	if st.Available {
		t.Fatalf("corrupt autosave must not be marked available: %+v", st)
	}
	if !st.Corrupt || !strings.Contains(strings.ToLower(st.CorruptError), "json") {
		t.Fatalf("expected Corrupt=true with clear PT-BR error, got %+v", st)
	}

	after, err := store.Discard()
	if err != nil {
		t.Fatalf("Discard corrupt autosave failed: %v", err)
	}
	if after.Corrupt || after.Available {
		t.Fatalf("expected clean status after discarding corrupt autosave, got %+v", after)
	}
}
