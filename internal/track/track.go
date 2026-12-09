package track

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/ebdonato/cockpit-board/internal/contracts"
)

const (
	// MaxFileSizeBytes is the maximum permitted *.track.json file size (1 MiB).
	MaxFileSizeBytes = 1 << 20
	// MaxCells is the maximum permitted number of playable Casas in a Pista.
	MaxCells = 2000
	// MinLapCells is the minimum number of Casas in a complete lap.
	MinLapCells = 6
)

// AxialDirs defines the 6 canonical clockwise axial direction vectors (ADR-0002).
var AxialDirs = [6]HexCoord{
	{Q: 1, R: 0},  // 0
	{Q: 0, R: 1},  // 1
	{Q: -1, R: 1}, // 2
	{Q: -1, R: 0}, // 3
	{Q: 0, R: -1}, // 4
	{Q: 1, R: -1}, // 5
}

// HexCoord represents an integer axial coordinate (q, r) per ADR-0002.
type HexCoord struct {
	Q int `json:"q"`
	R int `json:"r"`
}

// Step moves 1 Casa in the canonical direction dir (0..5).
func Step(h HexCoord, dir int) HexCoord {
	d := AxialDirs[((dir%6)+6)%6]
	return HexCoord{Q: h.Q + d.Q, R: h.R + d.R}
}

// DirBetween returns the canonical direction (0..5) from a to adjacent hex b, or -1 if not adjacent.
func DirBetween(a, b HexCoord) int {
	dq := b.Q - a.Q
	dr := b.R - a.R
	for i, d := range AxialDirs {
		if d.Q == dq && d.R == dr {
			return i
		}
	}
	return -1
}

// AreAdjacent reports whether a and b are neighboring hexagons.
func AreAdjacent(a, b HexCoord) bool {
	return DirBetween(a, b) >= 0
}

// EdgeKey is a canonical undirected key for an edge between two hexes.
type EdgeKey struct {
	A HexCoord
	B HexCoord
}

// NewEdgeKey returns a canonical undirected EdgeKey with A <= B lexicographically.
func NewEdgeKey(a, b HexCoord) EdgeKey {
	if b.Q < a.Q || (b.Q == a.Q && b.R < a.R) {
		return EdgeKey{A: b, B: a}
	}
	return EdgeKey{A: a, B: b}
}

// Sector represents one of the 3 anti-reverse lap sectors (S0, S1, S2).
type Sector int

const (
	Sector0 Sector = 0
	Sector1 Sector = 1
	Sector2 Sector = 2
)

// SectorForProgress partitions [0, 1] into S0: [0, 1/3), S1: [1/3, 2/3), S2: [2/3, 1].
func SectorForProgress(p float64) Sector {
	if p < 1.0/3.0 {
		return Sector0
	}
	if p < 2.0/3.0 {
		return Sector1
	}
	return Sector2
}

// Cell represents a playable hexagonal Casa on the Pista.
type Cell struct {
	Q       int    `json:"q"`
	R       int    `json:"r"`
	Surface string `json:"surface"`
	Oil     bool   `json:"oil,omitempty"`
}

// UndirectedEdge represents a Muro between two adjacent Casas.
type UndirectedEdge struct {
	A HexCoord `json:"a"`
	B HexCoord `json:"b"`
}

// DirectedEdge represents a segment of the Linha de Chegada.
type DirectedEdge struct {
	From HexCoord `json:"from"`
	To   HexCoord `json:"to"`
}

// GridSlot represents one of the 6 starting grid positions.
type GridSlot struct {
	Position  int `json:"position"`
	Q         int `json:"q"`
	R         int `json:"r"`
	Direction int `json:"direction"`
}

// WeatherPoint represents a numbered Ponto Meteorológico (1..6).
type WeatherPoint struct {
	Number int        `json:"number"`
	Hexes  []HexCoord `json:"hexes"`
}

// VisualPalette holds optional custom colors for procedural board rendering.
type VisualPalette struct {
	Background string `json:"background,omitempty"`
	Gravel     string `json:"gravel,omitempty"`
	Asphalt    string `json:"asphalt,omitempty"`
	Pit        string `json:"pit,omitempty"`
}

// VisualLabel anchors a text label to a hex coordinate.
type VisualLabel struct {
	Text string   `json:"text"`
	Pos  HexCoord `json:"pos"`
}

// WeatherPointBadge anchors a weather point badge to a hex coordinate.
type WeatherPointBadge struct {
	Number   int      `json:"number"`
	BadgePos HexCoord `json:"badgePos"`
}

// Visual holds optional rendering hints ignored by the Diretor de Prova.
type Visual struct {
	DisplayRotationDeg *float64            `json:"displayRotationDeg,omitempty"`
	Palette            *VisualPalette      `json:"palette,omitempty"`
	Labels             []VisualLabel       `json:"labels,omitempty"`
	WeatherPointBadges []WeatherPointBadge `json:"weatherPointBadges,omitempty"`
}

// Definition is the canonical Go representation of a *.track.json file (schemaVersion: 1).
type Definition struct {
	SchemaVersion             int              `json:"schemaVersion"`
	ID                        string           `json:"id"`
	Name                      string           `json:"name"`
	Version                   string           `json:"version"`
	Author                    string           `json:"author,omitempty"`
	Description               string           `json:"description,omitempty"`
	Orientation               string           `json:"orientation"`
	DefaultLaps               int              `json:"defaultLaps"`
	RestartCutoffWeatherPoint int              `json:"restartCutoffWeatherPoint"`
	Cells                     []Cell           `json:"cells"`
	Barriers                  []UndirectedEdge `json:"barriers"`
	FinishEdges               []DirectedEdge   `json:"finishEdges"`
	Grid                      []GridSlot       `json:"grid"`
	WeatherPoints             []WeatherPoint   `json:"weatherPoints"`
	Visual                    *Visual          `json:"visual,omitempty"`
}

// Derived holds all deterministic BFS indices and precomputed lookup tables for a validated Pista.
type Derived struct {
	Progress            map[HexCoord]float64
	Sectors             map[HexCoord]Sector
	WeatherThresholds   map[int]float64
	MinLapLength        int
	CellIndex           map[HexCoord]Cell
	BarrierSet          map[EdgeKey]struct{}
	FinishEdgeSet       map[DirectedEdge]struct{}
	FinishUndirectedSet map[EdgeKey]struct{}
	WeatherPointByCell  map[HexCoord]int
	GridByPosition      map[int]GridSlot
}

// ValidationError is a structured PT-BR diagnostic for a Pista validation failure.
type ValidationError struct {
	Code    string    `json:"code"`
	Message string    `json:"message"`
	Coord   *HexCoord `json:"coord,omitempty"`
	Element string    `json:"element,omitempty"`
}

// ValidationReportError aggregates all validation failures found when parsing a Pista.
type ValidationReportError struct {
	Errors []ValidationError `json:"errors"`
}

func (e *ValidationReportError) Error() string {
	if len(e.Errors) == 0 {
		return "arquivo de Pista inválido"
	}
	parts := make([]string, 0, len(e.Errors))
	for _, ve := range e.Errors {
		if ve.Coord != nil {
			parts = append(parts, fmt.Sprintf("[%s] (%d,%d): %s", ve.Code, ve.Coord.Q, ve.Coord.R, ve.Message))
		} else if ve.Element != "" {
			parts = append(parts, fmt.Sprintf("[%s] %s: %s", ve.Code, ve.Element, ve.Message))
		} else {
			parts = append(parts, fmt.Sprintf("[%s]: %s", ve.Code, ve.Message))
		}
	}
	return fmt.Sprintf("Pista inválida (%d erro(s)): %s", len(e.Errors), strings.Join(parts, "; "))
}

// LoadedTrack bundles a validated track definition with its SHA-256 hash, raw JSON, and derived BFS data.
type LoadedTrack struct {
	Def     Definition
	Hash    string
	RawJSON json.RawMessage
	Derived Derived
}

// CellAt returns the playable Casa at coordinate h, or false if h is Brita.
func (lt *LoadedTrack) CellAt(h HexCoord) (Cell, bool) {
	c, ok := lt.Derived.CellIndex[h]
	return c, ok
}

// HasBarrier reports whether there is a Muro between a and b.
func (lt *LoadedTrack) HasBarrier(a, b HexCoord) bool {
	_, ok := lt.Derived.BarrierSet[NewEdgeKey(a, b)]
	return ok
}

// IsFinishEdge reports whether crossing from -> to crosses the Linha de Chegada positively.
func (lt *LoadedTrack) IsFinishEdge(from, to HexCoord) bool {
	_, ok := lt.Derived.FinishEdgeSet[DirectedEdge{From: from, To: to}]
	return ok
}

// ProgressOf returns the deterministic BFS progress in [0, 1] for coordinate h.
func (lt *LoadedTrack) ProgressOf(h HexCoord) (float64, bool) {
	p, ok := lt.Derived.Progress[h]
	return p, ok
}

// SectorOf returns the anti-reverse sector (S0, S1, S2) for coordinate h.
func (lt *LoadedTrack) SectorOf(h HexCoord) (Sector, bool) {
	s, ok := lt.Derived.Sectors[h]
	return s, ok
}

// WeatherThreshold returns min(progress) for the numbered Ponto Meteorológico (1..6).
func (lt *LoadedTrack) WeatherThreshold(num int) (float64, bool) {
	p, ok := lt.Derived.WeatherThresholds[num]
	return p, ok
}

var (
	validatorOnce sync.Once
	sharedVal     *contracts.Validator
	sharedValErr  error
)

func getValidator() (*contracts.Validator, error) {
	validatorOnce.Do(func() {
		sharedVal, sharedValErr = contracts.NewValidator()
	})
	return sharedVal, sharedValErr
}

// Parse validates raw *.track.json bytes against size limits, JSON Schema Draft 2020-12,
// and all topological/BFS invariants, returning a LoadedTrack or a *ValidationReportError in PT-BR.
func Parse(raw []byte) (*LoadedTrack, error) {
	if len(raw) > MaxFileSizeBytes {
		return nil, &ValidationReportError{
			Errors: []ValidationError{{
				Code:    "FILE_TOO_LARGE",
				Message: fmt.Sprintf("O arquivo de Pista excede o limite máximo permitido de 1 MB (%d bytes).", len(raw)),
				Element: "file",
			}},
		}
	}

	v, err := getValidator()
	if err != nil {
		return nil, fmt.Errorf("erro interno ao inicializar validador de Pista: %w", err)
	}

	var syntaxCheck any
	if err := json.Unmarshal(raw, &syntaxCheck); err != nil {
		return nil, &ValidationReportError{
			Errors: []ValidationError{{
				Code:    "INVALID_JSON",
				Message: fmt.Sprintf("JSON inválido no arquivo de Pista: %v", err),
				Element: "file",
			}},
		}
	}

	if err := v.ValidateTrack(raw); err != nil {
		return nil, &ValidationReportError{
			Errors: formatSchemaErrors(err),
		}
	}

	var def Definition
	if err := json.Unmarshal(raw, &def); err != nil {
		return nil, &ValidationReportError{
			Errors: []ValidationError{{
				Code:    "INVALID_JSON",
				Message: fmt.Sprintf("Falha ao decodificar a estrutura da Pista: %v", err),
				Element: "file",
			}},
		}
	}

	derived, errs := validateAndDerive(&def)
	if len(errs) > 0 {
		return nil, &ValidationReportError{Errors: errs}
	}

	canonical, err := json.Marshal(def)
	if err != nil {
		return nil, fmt.Errorf("falha ao normalizar Pista: %w", err)
	}
	sum := sha256.Sum256(canonical)
	return &LoadedTrack{
		Def:     def,
		Hash:    hex.EncodeToString(sum[:]),
		RawJSON: json.RawMessage(canonical),
		Derived: derived,
	}, nil
}
