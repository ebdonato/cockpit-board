package track_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/ebdonato/cockpit-board/internal/assets"
	"github.com/ebdonato/cockpit-board/internal/track"
)

func TestLoadDefaultTrackProducesValidDefinitionDerivedBFSAndHash(t *testing.T) {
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
	if loaded.Def.RestartCutoffWeatherPoint != 5 {
		t.Errorf("got restartCutoffWeatherPoint %d, want 5", loaded.Def.RestartCutoffWeatherPoint)
	}
	if len(loaded.Hash) != 64 {
		t.Errorf("expected 64-char sha256 hex trackHash, got %q (len %d)", loaded.Hash, len(loaded.Hash))
	}
	if len(loaded.Def.Cells) != 242 {
		t.Errorf("got %d cells, want 242", len(loaded.Def.Cells))
	}

	// Deterministic hash across repeated parses
	loaded2, err := track.Parse(assets.DefaultTrackJSON())
	if err != nil {
		t.Fatalf("second track.Parse failed: %v", err)
	}
	if loaded.Hash != loaded2.Hash {
		t.Errorf("non-deterministic hash: %q != %q", loaded.Hash, loaded2.Hash)
	}

	// Every cell must have a derived progress in [0, 1] and valid sector S0/S1/S2
	if len(loaded.Derived.Progress) != len(loaded.Def.Cells) {
		t.Fatalf("got progress for %d cells, want %d", len(loaded.Derived.Progress), len(loaded.Def.Cells))
	}
	sectorCounts := map[track.Sector]int{}
	for _, c := range loaded.Def.Cells {
		hc := track.HexCoord{Q: c.Q, R: c.R}
		p, ok := loaded.ProgressOf(hc)
		if !ok {
			t.Fatalf("missing progress for cell %v", hc)
		}
		if p < 0 || p > 1 || math.IsNaN(p) {
			t.Errorf("cell %v has out-of-range progress %v", hc, p)
		}
		sec, ok := loaded.SectorOf(hc)
		if !ok {
			t.Fatalf("missing sector for cell %v", hc)
		}
		sectorCounts[sec]++
	}
	for _, sec := range []track.Sector{track.Sector0, track.Sector1, track.Sector2} {
		if sectorCounts[sec] == 0 {
			t.Errorf("expected non-empty sector %d", sec)
		}
	}

	// Finish edges: to -> progress 0, from -> progress 1
	for _, fe := range loaded.Def.FinishEdges {
		if p, _ := loaded.ProgressOf(fe.To); p != 0 {
			t.Errorf("finishEdge.to %v got progress %v, want 0", fe.To, p)
		}
		if p, _ := loaded.ProgressOf(fe.From); p != 1 {
			t.Errorf("finishEdge.from %v got progress %v, want 1", fe.From, p)
		}
	}

	// Grid 1..6 must be strictly ordered in approach zone matching physical Interlagos board (P1 > P2 > P3 > P4 > P5 > P6 >= 0.5)
	prevProg := 2.0
	for pos := 1; pos <= 6; pos++ {
		slot, ok := loaded.Derived.GridByPosition[pos]
		if !ok {
			t.Fatalf("missing grid position %d", pos)
		}
		p, ok := loaded.ProgressOf(track.HexCoord{Q: slot.Q, R: slot.R})
		if !ok || p < 0.5 {
			t.Errorf("grid pos %d (%d,%d) progress = %v, want >= 0.5", pos, slot.Q, slot.R, p)
		}
		if p >= prevProg {
			t.Errorf("grid pos %d progress (%v) should be strictly less than pos %d (%v)", pos, p, pos-1, prevProg)
		}
		prevProg = p
	}

	// Weather points in Interlagos follow order 6 -> 5 -> 4 -> 3 -> 2 -> 1 along the lap
	order := []int{6, 5, 4, 3, 2, 1}
	prevTh := -1.0
	for _, wpNum := range order {
		th, ok := loaded.WeatherThreshold(wpNum)
		if !ok {
			t.Fatalf("missing weather threshold for point #%d", wpNum)
		}
		if th <= prevTh {
			t.Errorf("weather point #%d threshold %v should be > previous threshold %v (order 6->5->4->3->2->1)", wpNum, th, prevTh)
		}
		prevTh = th
	}
	if loaded.Derived.MinLapLength < 6 {
		t.Errorf("MinLapLength = %d, want >= 6", loaded.Derived.MinLapLength)
	}
}

func TestParseRejectsOversizedFileWithStructuredPTBRError(t *testing.T) {
	oversized := bytes.Repeat([]byte(" "), track.MaxFileSizeBytes+1)
	_, err := track.Parse(oversized)
	if err == nil {
		t.Fatal("expected error for oversized track file, got nil")
	}
	var report *track.ValidationReportError
	if !errors.As(err, &report) {
		t.Fatalf("expected *track.ValidationReportError, got %T (%v)", err, err)
	}
	if len(report.Errors) == 0 || report.Errors[0].Code != "FILE_TOO_LARGE" {
		t.Errorf("expected FILE_TOO_LARGE error code, got %+v", report.Errors)
	}
}

func TestParseRejectsInvalidSchemaWithStructuredPTBRError(t *testing.T) {
	_, err := track.Parse([]byte(`{"schemaVersion": 99}`))
	if err == nil {
		t.Fatal("expected error for invalid track JSON, got nil")
	}
	var report *track.ValidationReportError
	if !errors.As(err, &report) {
		t.Fatalf("expected *track.ValidationReportError, got %T (%v)", err, err)
	}
	if len(report.Errors) == 0 || report.Errors[0].Code != "SCHEMA_VALIDATION_FAILED" {
		t.Errorf("expected SCHEMA_VALIDATION_FAILED, got %+v", report.Errors)
	}
}

// makeValidSyntheticTrack constructs a small, 100% topologically valid rectangular hex circuit
// with a 2-lane main straight, contiguous parallel Boxes with entry/exit, barriers, complete finishEdges cut,
// 6 grid slots in the approach zone, and 6 weather points.
func makeValidSyntheticTrack() track.Definition {
	// Ring perimeter around an inner Brita hole:
	// Top straight (r=0, q=0..7) going direction 0 (+1,0): (0,0)->(7,0)
	// Right turn: (7,1), (7,2), (6,3), (5,4)
	// Bottom straight (r=4, q=4..0) going left: (4,4),(3,4),(2,4),(1,4),(0,4)
	// Left turn: (-1,4), (-1,3), (-1,2), (-1,1) -> connects to (0,0) and (0,1)!
	// Parallel Boxes along top straight: r=-1, q=2..6 (pit cells), with barrier separating (3,-1),(4,-1),(5,-1) from r=0,
	// leaving open edges at entry (2,-1)--(2,0),(1,0) and exit (6,-1)--(6,0),(7,0)!
	// Wait: let's trace racing direction:
	// Suppose finishEdges cuts between q=4 and q=5:
	//   (4,0) -> (5,0) [asphalt]
	//   (4,-1) -> (5,-1) [pit]
	// Wait: in hex axial coords, (4,0) is adjacent to (5,-1) (direction 5: +1,-1)!
	// Let's also put barrier between (4,0) and (5,-1), and between (4,0)-(4,-1), (5,0)-(5,-1), (3,0)-(4,-1)
	// so there is NO diagonal leak across the pit wall!
	cells := []track.Cell{
		// Top straight (track), q=0..7, r=0
		{Q: 0, R: 0, Surface: "track"},
		{Q: 1, R: 0, Surface: "track"},
		{Q: 2, R: 0, Surface: "track"},
		{Q: 3, R: 0, Surface: "track"},
		{Q: 4, R: 0, Surface: "track"},
		{Q: 5, R: 0, Surface: "track"},
		{Q: 6, R: 0, Surface: "track"},
		{Q: 7, R: 0, Surface: "track"},
		// Right side going down-left
		{Q: 7, R: 1, Surface: "track"},
		{Q: 7, R: 2, Surface: "track"},
		{Q: 6, R: 3, Surface: "track"},
		{Q: 5, R: 4, Surface: "track"},
		// Bottom straight going left
		{Q: 4, R: 4, Surface: "track"},
		{Q: 3, R: 4, Surface: "track", Oil: true},
		{Q: 2, R: 4, Surface: "track"},
		{Q: 1, R: 4, Surface: "track"},
		{Q: 0, R: 4, Surface: "track"},
		// Left side going up-right back to (0,0)
		{Q: -1, R: 4, Surface: "track"},
		{Q: -1, R: 3, Surface: "track"},
		{Q: -1, R: 2, Surface: "track"},
		{Q: -1, R: 1, Surface: "track"},
		// Parallel Boxes (pit) above top straight: r=-1, q=2..6
		{Q: 2, R: -1, Surface: "pit"},
		{Q: 3, R: -1, Surface: "pit"},
		{Q: 4, R: -1, Surface: "pit"},
		{Q: 5, R: -1, Surface: "pit"},
		{Q: 6, R: -1, Surface: "pit"},
	}

	// Pit wall barriers separating middle pit cells (3,-1),(4,-1),(5,-1) from track row r=0:
	// Note adjacencies between r=-1 and r=0: (q,-1) is adjacent to (q,0) [dir 1] and (q-1,0) [dir 2].
	barriers := []track.UndirectedEdge{
		{A: track.HexCoord{Q: 3, R: -1}, B: track.HexCoord{Q: 2, R: 0}},
		{A: track.HexCoord{Q: 3, R: -1}, B: track.HexCoord{Q: 3, R: 0}},
		{A: track.HexCoord{Q: 4, R: -1}, B: track.HexCoord{Q: 3, R: 0}},
		{A: track.HexCoord{Q: 4, R: -1}, B: track.HexCoord{Q: 4, R: 0}},
		{A: track.HexCoord{Q: 5, R: -1}, B: track.HexCoord{Q: 4, R: 0}},
		{A: track.HexCoord{Q: 5, R: -1}, B: track.HexCoord{Q: 5, R: 0}},
	}

	// Finish edges cutting BOTH main straight and parallel Boxes at q=4 -> q=5:
	finishEdges := []track.DirectedEdge{
		{From: track.HexCoord{Q: 4, R: 0}, To: track.HexCoord{Q: 5, R: 0}},
		{From: track.HexCoord{Q: 4, R: -1}, To: track.HexCoord{Q: 5, R: -1}},
	}

	// Grid 1..6 on approach zone (progress >= 0.5, not in finishEdges.to):
	// Going clockwise: (5,0)->(6,0)->(7,0)->(7,1)->(7,2)->(6,3)->(5,4)->(4,4)->(3,4)->(2,4)->(1,4)->(0,4)->(-1,4)->(-1,3)->(-1,2)->(-1,1)->(0,0)->(1,0)->(2,0)->(3,0)->(4,0)
	// Approach zone has (-1,2), (-1,1), (0,0), (1,0), (2,0), (3,0), (4,0) -> all progress >= 0.5!
	grid := []track.GridSlot{
		{Position: 1, Q: 4, R: 0, Direction: 0},
		{Position: 2, Q: 3, R: 0, Direction: 0},
		{Position: 3, Q: 2, R: 0, Direction: 0},
		{Position: 4, Q: 1, R: 0, Direction: 0},
		{Position: 5, Q: 0, R: 0, Direction: 0},
		{Position: 6, Q: -1, R: 1, Direction: 5}, // (-1,1) + (1,-1) = (0,0)
	}

	weatherPoints := []track.WeatherPoint{
		{Number: 1, Hexes: []track.HexCoord{{Q: 6, R: 0}}},
		{Number: 2, Hexes: []track.HexCoord{{Q: 7, R: 2}}},
		{Number: 3, Hexes: []track.HexCoord{{Q: 4, R: 4}}},
		{Number: 4, Hexes: []track.HexCoord{{Q: 1, R: 4}}},
		{Number: 5, Hexes: []track.HexCoord{{Q: -1, R: 3}}},
		{Number: 6, Hexes: []track.HexCoord{{Q: 1, R: 0}}},
	}

	return track.Definition{
		SchemaVersion:             1,
		ID:                        "synthetic-circuit",
		Name:                      "Circuito Sintético",
		Version:                   "1.0.0",
		Orientation:               "flat-top",
		DefaultLaps:               5,
		RestartCutoffWeatherPoint: 2,
		Cells:                     cells,
		Barriers:                  barriers,
		FinishEdges:               finishEdges,
		Grid:                      grid,
		WeatherPoints:             weatherPoints,
	}
}

func mustMarshalTrack(t *testing.T, def track.Definition) []byte {
	t.Helper()
	b, err := json.Marshal(def)
	if err != nil {
		t.Fatalf("json.Marshal track: %v", err)
	}
	return b
}

func assertHasValidationCode(t *testing.T, err error, wantCode string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected validation error with code %q, got nil", wantCode)
	}
	var report *track.ValidationReportError
	if !errors.As(err, &report) {
		t.Fatalf("expected *track.ValidationReportError, got %T (%v)", err, err)
	}
	for _, ve := range report.Errors {
		if ve.Code == wantCode {
			if ve.Message == "" {
				t.Errorf("validation error %q has empty PT-BR message", wantCode)
			}
			return
		}
	}
	t.Errorf("expected error code %q in report, got: %+v", wantCode, report.Errors)
}

func TestTopologicalValidationInvariants(t *testing.T) {
	// Baseline synthetic track MUST pass completely
	base := makeValidSyntheticTrack()
	if _, err := track.Parse(mustMarshalTrack(t, base)); err != nil {
		t.Fatalf("baseline synthetic track should be valid, got: %v", err)
	}

	t.Run("duplicate cell", func(t *testing.T) {
		def := makeValidSyntheticTrack()
		def.Cells = append(def.Cells, track.Cell{Q: 0, R: 0, Surface: "track"})
		_, err := track.Parse(mustMarshalTrack(t, def))
		assertHasValidationCode(t, err, "DUPLICATE_CELL")
	})

	t.Run("barrier on non-adjacent cells", func(t *testing.T) {
		def := makeValidSyntheticTrack()
		def.Barriers = append(def.Barriers, track.UndirectedEdge{
			A: track.HexCoord{Q: 0, R: 0},
			B: track.HexCoord{Q: 2, R: 0},
		})
		_, err := track.Parse(mustMarshalTrack(t, def))
		assertHasValidationCode(t, err, "BARRIER_NOT_ADJACENT")
	})

	t.Run("barrier overlapping finishEdge", func(t *testing.T) {
		def := makeValidSyntheticTrack()
		def.Barriers = append(def.Barriers, track.UndirectedEdge{
			A: track.HexCoord{Q: 4, R: 0},
			B: track.HexCoord{Q: 5, R: 0},
		})
		_, err := track.Parse(mustMarshalTrack(t, def))
		assertHasValidationCode(t, err, "BARRIER_ON_FINISH_EDGE")
	})

	t.Run("finishEdges from and to overlap", func(t *testing.T) {
		def := makeValidSyntheticTrack()
		def.FinishEdges = append(def.FinishEdges, track.DirectedEdge{
			From: track.HexCoord{Q: 5, R: 0},
			To:   track.HexCoord{Q: 6, R: 0},
		})
		_, err := track.Parse(mustMarshalTrack(t, def))
		assertHasValidationCode(t, err, "FINISH_EDGES_OVERLAP")
	})

	t.Run("incomplete cut bypassing via Boxes", func(t *testing.T) {
		def := makeValidSyntheticTrack()
		// Remove the pit finishEdge so cars can bypass Linha de Chegada through Boxes!
		def.FinishEdges = def.FinishEdges[:1]
		_, err := track.Parse(mustMarshalTrack(t, def))
		assertHasValidationCode(t, err, "FINISH_EDGES_INCOMPLETE_CUT")
	})

	t.Run("incomplete cut missing one lane on multi-lane straight", func(t *testing.T) {
		def := makeValidSyntheticTrack()
		// Add a second asphalt lane below (4,0)->(5,0) without cutting it
		def.Cells = append(def.Cells,
			track.Cell{Q: 4, R: 1, Surface: "track"},
			track.Cell{Q: 5, R: 1, Surface: "track"},
		)
		_, err := track.Parse(mustMarshalTrack(t, def))
		assertHasValidationCode(t, err, "FINISH_EDGES_INCOMPLETE_CUT")
	})

	t.Run("grid slot on finishEdges.to", func(t *testing.T) {
		def := makeValidSyntheticTrack()
		def.Grid[0] = track.GridSlot{Position: 1, Q: 5, R: 0, Direction: 0}
		_, err := track.Parse(mustMarshalTrack(t, def))
		assertHasValidationCode(t, err, "GRID_ON_FINISH_TO")
	})

	t.Run("grid slot outside approach zone (progress < 0.5)", func(t *testing.T) {
		def := makeValidSyntheticTrack()
		def.Grid[5] = track.GridSlot{Position: 6, Q: 6, R: 0, Direction: 0}
		_, err := track.Parse(mustMarshalTrack(t, def))
		assertHasValidationCode(t, err, "GRID_NOT_IN_APPROACH_ZONE")
	})

	t.Run("grid first step lands in Brita", func(t *testing.T) {
		def := makeValidSyntheticTrack()
		// (0,0) facing direction 4 (0,-1) steps into (0,-1) which is Brita!
		def.Grid[4] = track.GridSlot{Position: 5, Q: 0, R: 0, Direction: 4}
		_, err := track.Parse(mustMarshalTrack(t, def))
		assertHasValidationCode(t, err, "GRID_FIRST_STEP_GRAVEL")
	})

	t.Run("grid first step hits barrier into Brita", func(t *testing.T) {
		def := makeValidSyntheticTrack()
		// (3,0) facing direction 4 (0,-1) hits barrier with (3,-1)
		def.Grid[1] = track.GridSlot{Position: 2, Q: 3, R: 0, Direction: 4}
		_, err := track.Parse(mustMarshalTrack(t, def))
		assertHasValidationCode(t, err, "GRID_FIRST_STEP_GRAVEL")
	})

	t.Run("grid slot on pit cell", func(t *testing.T) {
		def := makeValidSyntheticTrack()
		def.Grid[0] = track.GridSlot{Position: 1, Q: 3, R: -1, Direction: 0}
		_, err := track.Parse(mustMarshalTrack(t, def))
		assertHasValidationCode(t, err, "GRID_CELL_NOT_TRACK")
	})

	t.Run("duplicate grid position", func(t *testing.T) {
		def := makeValidSyntheticTrack()
		def.Grid[5].Position = 1
		_, err := track.Parse(mustMarshalTrack(t, def))
		assertHasValidationCode(t, err, "INVALID_GRID_POSITIONS")
	})

	t.Run("weather point on pit cell", func(t *testing.T) {
		def := makeValidSyntheticTrack()
		def.WeatherPoints[0].Hexes = []track.HexCoord{{Q: 3, R: -1}}
		_, err := track.Parse(mustMarshalTrack(t, def))
		assertHasValidationCode(t, err, "WEATHER_POINT_NOT_TRACK")
	})

	t.Run("duplicate weather point number", func(t *testing.T) {
		def := makeValidSyntheticTrack()
		def.WeatherPoints[5].Number = 1
		_, err := track.Parse(mustMarshalTrack(t, def))
		assertHasValidationCode(t, err, "INVALID_WEATHER_POINT_NUMBERS")
	})

	t.Run("pit not contiguous", func(t *testing.T) {
		def := makeValidSyntheticTrack()
		// Add a disconnected pit cell on the bottom straight
		def.Cells = append(def.Cells, track.Cell{Q: 2, R: 5, Surface: "pit"})
		_, err := track.Parse(mustMarshalTrack(t, def))
		assertHasValidationCode(t, err, "PIT_NOT_CONTIGUOUS")
	})

	t.Run("pit with fewer than 2 open edges to asphalt", func(t *testing.T) {
		def := makeValidSyntheticTrack()
		// Close all pit-to-track edges except one by adding barriers at both ends
		def.Barriers = append(def.Barriers,
			track.UndirectedEdge{A: track.HexCoord{Q: 2, R: -1}, B: track.HexCoord{Q: 1, R: 0}},
			track.UndirectedEdge{A: track.HexCoord{Q: 2, R: -1}, B: track.HexCoord{Q: 2, R: 0}},
			track.UndirectedEdge{A: track.HexCoord{Q: 6, R: -1}, B: track.HexCoord{Q: 5, R: 0}},
		)
		// Only (6,-1)--(6,0) remains open (1 open edge < 2)
		_, err := track.Parse(mustMarshalTrack(t, def))
		assertHasValidationCode(t, err, "PIT_INSUFFICIENT_OPEN_EDGES")
	})

	t.Run("disconnected track island", func(t *testing.T) {
		def := makeValidSyntheticTrack()
		def.Cells = append(def.Cells, track.Cell{Q: 20, R: 20, Surface: "track"})
		_, err := track.Parse(mustMarshalTrack(t, def))
		assertHasValidationCode(t, err, "TRACK_DISCONNECTED")
	})

	t.Run("minimum lap shorter than 6 Casas", func(t *testing.T) {
		// 5-cell tiny ring around nothing + 1 pit cell = 6 cells total, lap = 4 or 5 < 6
		def := track.Definition{
			SchemaVersion:             1,
			ID:                        "tiny-loop",
			Name:                      "Anel Curto",
			Version:                   "1.0.0",
			Orientation:               "flat-top",
			DefaultLaps:               3,
			RestartCutoffWeatherPoint: 1,
			Cells: []track.Cell{
				{Q: 0, R: 0, Surface: "track"},
				{Q: 1, R: 0, Surface: "track"},
				{Q: 1, R: 1, Surface: "track"},
				{Q: 0, R: 1, Surface: "track"},
				{Q: -1, R: 1, Surface: "track"},
				{Q: 0, R: -1, Surface: "pit"},
			},
			Barriers: []track.UndirectedEdge{
				{A: track.HexCoord{Q: 0, R: 0}, B: track.HexCoord{Q: 0, R: 1}},
			},
			FinishEdges: []track.DirectedEdge{
				{From: track.HexCoord{Q: 0, R: 0}, To: track.HexCoord{Q: 1, R: 0}},
				{From: track.HexCoord{Q: 0, R: -1}, To: track.HexCoord{Q: 1, R: 0}},
			},
			Grid: []track.GridSlot{
				{Position: 1, Q: 0, R: 0, Direction: 0},
				{Position: 2, Q: -1, R: 1, Direction: 5},
				{Position: 3, Q: 0, R: 1, Direction: 3},
				{Position: 4, Q: 1, R: 1, Direction: 3},
				{Position: 5, Q: 1, R: 0, Direction: 1},
				{Position: 6, Q: 0, R: -1, Direction: 0},
			},
			WeatherPoints: []track.WeatherPoint{
				{Number: 1, Hexes: []track.HexCoord{{Q: 0, R: 0}}},
				{Number: 2, Hexes: []track.HexCoord{{Q: 1, R: 0}}},
				{Number: 3, Hexes: []track.HexCoord{{Q: 1, R: 1}}},
				{Number: 4, Hexes: []track.HexCoord{{Q: 0, R: 1}}},
				{Number: 5, Hexes: []track.HexCoord{{Q: -1, R: 1}}},
				{Number: 6, Hexes: []track.HexCoord{{Q: 0, R: 0}}},
			},
		}
		_, err := track.Parse(mustMarshalTrack(t, def))
		assertHasValidationCode(t, err, "LAP_TOO_SHORT")
	})
}

func TestAllValidContractFixturesPassFullTopologicalValidation(t *testing.T) {
	validDir := filepath.Join("..", "..", "testdata", "contracts", "track", "valid")
	entries, err := os.ReadDir(validDir)
	if err != nil {
		t.Fatalf("read valid fixtures: %v", err)
	}
	for _, e := range entries {
		t.Run(e.Name(), func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(validDir, e.Name()))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			loaded, err := track.Parse(raw)
			if err != nil {
				t.Fatalf("valid fixture %s failed full track.Parse: %v", e.Name(), err)
			}
			if loaded.Derived.MinLapLength < track.MinLapCells {
				t.Errorf("fixture %s MinLapLength = %d, want >= %d", e.Name(), loaded.Derived.MinLapLength, track.MinLapCells)
			}
		})
	}
}
