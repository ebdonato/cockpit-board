package track_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ebdonato/cockpit-board/internal/assets"
	"github.com/ebdonato/cockpit-board/internal/track"
)

func TestCatalogMissingTracksDirReturnsDefaultWithoutCreatingDir(t *testing.T) {
	defTrack, err := track.Parse(assets.DefaultTrackJSON())
	if err != nil {
		t.Fatalf("parse default: %v", err)
	}
	missingDir := filepath.Join(t.TempDir(), "tracks-does-not-exist")
	cat := track.NewCatalog(defTrack, missingDir)
	cat.Discover()

	if _, err := os.Stat(missingDir); !os.IsNotExist(err) {
		t.Fatalf("Discover() must not create missing tracks dir, stat err=%v", err)
	}

	summaries, invalid := cat.List()
	if len(summaries) != 1 || summaries[0].ID != "interlagos-f1" || summaries[0].Source != "embedded" {
		t.Errorf("got summaries %+v, want only embedded interlagos-f1", summaries)
	}
	if len(invalid) != 0 {
		t.Errorf("expected 0 invalid tracks, got %+v", invalid)
	}
}

func TestCatalogDiscoversValidAndReportsInvalidTracksInDirectory(t *testing.T) {
	defTrack, err := track.Parse(assets.DefaultTrackJSON())
	if err != nil {
		t.Fatalf("parse default: %v", err)
	}

	dir := t.TempDir()
	// Copy valid monza-pointy.json as monza.track.json
	monzaRaw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "contracts", "track", "valid", "monza-pointy.json"))
	if err != nil {
		t.Fatalf("read monza fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "monza.track.json"), monzaRaw, 0o600); err != nil {
		t.Fatalf("write monza: %v", err)
	}
	// Write an invalid track file (invalid JSON) and a topologically broken track file
	if err := os.WriteFile(filepath.Join(dir, "quebrada.track.json"), []byte(`{not valid json`), 0o600); err != nil {
		t.Fatalf("write invalid json: %v", err)
	}
	badTopo := makeValidSyntheticTrack()
	badTopo.ID = "bad-topo"
	badTopo.FinishEdges = badTopo.FinishEdges[:1] // missing pit finishEdge!
	if err := os.WriteFile(filepath.Join(dir, "corte-incompleto.track.json"), mustMarshalTrack(t, badTopo), 0o600); err != nil {
		t.Fatalf("write bad topo: %v", err)
	}
	// Write a non-track file that should be ignored
	if err := os.WriteFile(filepath.Join(dir, "LEIA-ME.txt"), []byte("ignore me"), 0o600); err != nil {
		t.Fatalf("write readme: %v", err)
	}

	cat := track.NewCatalog(defTrack, dir)
	cat.Discover()

	summaries, invalid := cat.List()
	if len(summaries) != 2 {
		t.Fatalf("got %d valid tracks (%+v), want 2 (interlagos + monza)", len(summaries), summaries)
	}
	if _, ok := cat.Get("monza-pointy-custom"); !ok {
		t.Errorf("expected monza-pointy-custom to be retrievable via Get")
	}
	if len(invalid) != 2 {
		t.Fatalf("got %d invalid diagnostics (%+v), want 2", len(invalid), invalid)
	}
	foundIncomplete := false
	for _, d := range invalid {
		if d.FileName == "corte-incompleto.track.json" {
			for _, ve := range d.Errors {
				if ve.Code == "FINISH_EDGES_INCOMPLETE_CUT" {
					foundIncomplete = true
				}
			}
		}
	}
	if !foundIncomplete {
		t.Errorf("expected FINISH_EDGES_INCOMPLETE_CUT diagnostic for corte-incompleto.track.json, got %+v", invalid)
	}
}

func TestCatalogRegisterUploadedValidatesAndStoresTrack(t *testing.T) {
	defTrack, err := track.Parse(assets.DefaultTrackJSON())
	if err != nil {
		t.Fatalf("parse default: %v", err)
	}
	cat := track.NewCatalog(defTrack, "")

	monacoRaw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "contracts", "track", "valid", "monaco-palette.json"))
	if err != nil {
		t.Fatalf("read monaco fixture: %v", err)
	}
	loaded, err := cat.RegisterUploaded(monacoRaw)
	if err != nil {
		t.Fatalf("RegisterUploaded(monaco) failed: %v", err)
	}
	if loaded.Def.ID != "monaco-street-custom" {
		t.Errorf("got id %q, want monaco-street-custom", loaded.Def.ID)
	}
	got, ok := cat.Get("monaco-street-custom")
	if !ok || got.Hash != loaded.Hash {
		t.Errorf("uploaded track not found in catalog")
	}

	// Uploading invalid track returns ValidationReportError without disturbing catalog
	_, err = cat.RegisterUploaded([]byte(`{"schemaVersion": 2}`))
	var report *track.ValidationReportError
	if !errors.As(err, &report) {
		t.Fatalf("expected *track.ValidationReportError, got %T (%v)", err, err)
	}

	// Cannot overwrite embedded default track id
	dupDefault := makeValidSyntheticTrack()
	dupDefault.ID = "interlagos-f1"
	_, err = cat.RegisterUploaded(mustMarshalTrack(t, dupDefault))
	assertHasValidationCode(t, err, "RESERVED_TRACK_ID")
}
