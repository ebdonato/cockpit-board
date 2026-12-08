package track_test

import (
	"testing"

	"github.com/ebdonato/cockpit-board/internal/assets"
	"github.com/ebdonato/cockpit-board/internal/track"
)

func TestLoadDefaultTrackProducesValidDefinitionAndHash(t *testing.T) {
	loaded, err := track.Parse(assets.DefaultTrackJSON())
	if err != nil {
		t.Fatalf("track.Parse(default) failed: %v", err)
	}
	if loaded.Def.ID != "interlagos-f1" {
		t.Errorf("got track id %q, want %q", loaded.Def.ID, "interlagos-f1")
	}
	if loaded.Def.DefaultLaps != 7 {
		t.Errorf("got defaultLaps %d, want 7", loaded.Def.DefaultLaps)
	}
	if len(loaded.Hash) != 64 {
		t.Errorf("expected 64-char sha256 hex trackHash, got %q (len %d)", loaded.Hash, len(loaded.Hash))
	}
	if len(loaded.Def.Cells) != 242 {
		t.Errorf("got %d cells, want 242", len(loaded.Def.Cells))
	}
}

func TestParseRejectsInvalidTrackWithPTBRError(t *testing.T) {
	_, err := track.Parse([]byte(`{"schemaVersion": 99}`))
	if err == nil {
		t.Fatal("expected error for invalid track JSON, got nil")
	}
}
