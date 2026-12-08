package track

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/ebdonato/cockpit-board/internal/contracts"
)

// HexCoord represents an integer axial coordinate (q, r) per ADR-0002.
type HexCoord struct {
	Q int `json:"q"`
	R int `json:"r"`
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

// LoadedTrack bundles a validated track definition with its SHA-256 hash and raw JSON.
type LoadedTrack struct {
	Def     Definition
	Hash    string
	RawJSON json.RawMessage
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

// Parse validates raw *.track.json bytes against the JSON Schema and returns a LoadedTrack.
func Parse(raw []byte) (*LoadedTrack, error) {
	v, err := getValidator()
	if err != nil {
		return nil, fmt.Errorf("erro interno ao inicializar validador de Pista: %w", err)
	}
	if err := v.ValidateTrack(raw); err != nil {
		return nil, fmt.Errorf("arquivo de Pista inválido segundo o contrato JSON Schema: %w", err)
	}
	var def Definition
	if err := json.Unmarshal(raw, &def); err != nil {
		return nil, fmt.Errorf("falha ao decodificar JSON da Pista: %w", err)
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
	}, nil
}
