package save

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ebdonato/cockpit-board/internal/contracts"
	"github.com/ebdonato/cockpit-board/internal/engine"
	"github.com/ebdonato/cockpit-board/internal/track"
)

const (
	// SchemaVersion is the canonical *.save.json format version (ADR-0004).
	SchemaVersion = 1
	// MaxFileSizeBytes is the maximum allowed *.save.json upload size (2 MiB).
	MaxFileSizeBytes = 2 << 20
)

// IntegrityStatus reports the informative SHA-256 verification state.
type IntegrityStatus string

const (
	IntegrityValid    IntegrityStatus = "valid"
	IntegrityMissing  IntegrityStatus = "missing"
	IntegrityMismatch IntegrityStatus = "mismatch"
)

// IntegrityBlock is the optional informative SHA-256 block inside *.save.json.
type IntegrityBlock struct {
	Algorithm string `json:"algorithm"`
	Digest    string `json:"digest"`
}

// IntegrityReport describes the outcome of informative SHA-256 verification.
type IntegrityReport struct {
	Status         IntegrityStatus `json:"status"`
	ExpectedDigest string          `json:"expectedDigest,omitempty"`
	ActualDigest   string          `json:"actualDigest"`
	Warning        string          `json:"warning,omitempty"`
}

// ValidationError is a single structured PT-BR save validation diagnostic.
type ValidationError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

// ValidationErrors aggregates one or more save validation failures.
type ValidationErrors struct {
	Errors []ValidationError `json:"errors"`
}

func (e *ValidationErrors) Error() string {
	if len(e.Errors) == 0 {
		return "Arquivo de Partida inválido."
	}
	if len(e.Errors) == 1 {
		return e.Errors[0].Message
	}
	return fmt.Sprintf("Arquivo de Partida inválido (%d erros): %s", len(e.Errors), e.Errors[0].Message)
}

// SavedWeatherState holds canonical weather state without derived sunCount/rainCount.
type SavedWeatherState struct {
	InPlayDeck         []engine.WeatherType `json:"inPlayDeck"`
	CurrentWeather     engine.WeatherType   `json:"currentWeather"`
	ActiveWeatherPoint int                  `json:"activeWeatherPoint"`
	TriggerLap         int                  `json:"triggerLap"`
}

// SavedCarState holds canonical primitive car state without derived fields or tokens.
type SavedCarState struct {
	PilotID          string            `json:"pilotId"`
	Name             string            `json:"name"`
	Color            string            `json:"color"`
	GridPosition     int               `json:"gridPosition"`
	Q                int               `json:"q"`
	R                int               `json:"r"`
	Direction        int               `json:"direction"`
	Gear             int               `json:"gear"`
	Status           engine.CarStatus  `json:"status"`
	TireType         engine.TireType   `json:"tireType"`
	Wear             engine.WearTracks `json:"wear"`
	ReserveCar       bool              `json:"reserveCar"`
	Lap              int               `json:"lap"`
	Started          bool              `json:"started"`
	MaxSectorReached int               `json:"maxSectorReached"`
	GravelExitHex    *track.HexCoord   `json:"gravelExitHex,omitempty"`
	GravelHex        *track.HexCoord   `json:"gravelHex,omitempty"`
	GravelDir        *int              `json:"gravelDir,omitempty"`
	LastLaunchRoll   []int             `json:"lastLaunchRoll,omitempty"`
}

// CanonicalRaceState holds the canonical primitive race snapshot for *.save.json.
type CanonicalRaceState struct {
	Phase             engine.Phase      `json:"phase"`
	Subphase          engine.Subphase   `json:"subphase"`
	Round             int               `json:"round"`
	TurnOrder         []string          `json:"turnOrder"`
	ActiveIndex       int               `json:"activeIndex"`
	RestartCount      int               `json:"restartCount"`
	RestartWindowOpen bool              `json:"restartWindowOpen"`
	Weather           SavedWeatherState `json:"weather"`
	Cars              []SavedCarState   `json:"cars"`
	FinishOrder       []string          `json:"finishOrder"`
	AbandonOrder      []string          `json:"abandonOrder"`
	FinishReason      string            `json:"finishReason,omitempty"`
}

// SaveFile is the top-level portable *.save.json document (ADR-0004).
type SaveFile struct {
	SchemaVersion int                `json:"schemaVersion"`
	SavedAt       string             `json:"savedAt"`
	Settings      engine.Settings    `json:"settings"`
	State         CanonicalRaceState `json:"state"`
	Events        []json.RawMessage  `json:"events"`
	Track         json.RawMessage    `json:"track"`
	Integrity     *IntegrityBlock    `json:"integrity,omitempty"`
}

// DecodedSave contains the validated SaveFile, reconstructed RaceState, embedded LoadedTrack, and IntegrityReport.
type DecodedSave struct {
	Save      SaveFile
	Race      *engine.RaceState
	Track     *track.LoadedTrack
	Integrity IntegrityReport
}

var (
	sharedValidatorOnce sync.Once
	sharedValidator     *contracts.Validator
	sharedValidatorErr  error
)

func getSchemaValidator() (*contracts.Validator, error) {
	sharedValidatorOnce.Do(func() {
		sharedValidator, sharedValidatorErr = contracts.NewValidator()
	})
	return sharedValidator, sharedValidatorErr
}

// ExportFilename formats the official download filename: cockpit-<trackId>-<YYYYMMDD-HHmm>.save.json.
func ExportFilename(trackID string, at time.Time) string {
	safe := sanitizeFilenameSegment(trackID)
	if safe == "" {
		safe = "pista"
	}
	return fmt.Sprintf("cockpit-%s-%s.save.json", safe, at.Format("20060102-1504"))
}

func sanitizeFilenameSegment(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Encode serializes a live or finished race into a portable *.save.json UTF-8 JSON document
// with embedded Track, canonical primitive state (zero derived fields / zero tokens),
// read-only event log, and informative canonical SHA-256 integrity block.
func Encode(lt *track.LoadedTrack, race *engine.RaceState, events []json.RawMessage, savedAt time.Time) ([]byte, error) {
	if lt == nil {
		return nil, fmt.Errorf("nenhuma Pista carregada para exportar o Arquivo de Partida")
	}
	if race == nil {
		return nil, fmt.Errorf("não há corrida ativa ou encerrada para exportar")
	}
	if savedAt.IsZero() {
		savedAt = time.Now().UTC()
	}

	evList := make([]json.RawMessage, 0, len(events))
	for _, ev := range events {
		trimmed := bytes.TrimSpace(ev)
		if len(trimmed) > 0 {
			cp := make([]byte, len(trimmed))
			copy(cp, trimmed)
			evList = append(evList, cp)
		}
	}

	turnOrder := make([]string, len(race.TurnOrder))
	copy(turnOrder, race.TurnOrder)
	finishOrder := make([]string, len(race.FinishOrder))
	copy(finishOrder, race.FinishOrder)
	abandonOrder := make([]string, len(race.AbandonOrder))
	copy(abandonOrder, race.AbandonOrder)
	inPlayDeck := make([]engine.WeatherType, len(race.Weather.InPlayDeck))
	copy(inPlayDeck, race.Weather.InPlayDeck)

	cars := make([]SavedCarState, len(race.Cars))
	for i, c := range race.Cars {
		sc := SavedCarState{
			PilotID:          c.PilotID,
			Name:             c.Name,
			Color:            c.Color,
			GridPosition:     c.GridPosition,
			Q:                c.Q,
			R:                c.R,
			Direction:        c.Direction,
			Gear:             c.Gear,
			Status:           c.Status,
			TireType:         c.TireType,
			Wear:             c.Wear,
			ReserveCar:       c.ReserveCar,
			Lap:              c.Lap,
			Started:          c.Started,
			MaxSectorReached: c.MaxSectorReached,
		}
		if c.GravelExitHex != nil {
			h := *c.GravelExitHex
			sc.GravelExitHex = &h
		}
		if c.GravelHex != nil {
			h := *c.GravelHex
			sc.GravelHex = &h
		}
		if c.GravelDir != nil {
			d := *c.GravelDir
			sc.GravelDir = &d
		}
		if len(c.LastLaunchRoll) == 2 {
			sc.LastLaunchRoll = []int{c.LastLaunchRoll[0], c.LastLaunchRoll[1]}
		}
		cars[i] = sc
	}

	trackRaw := lt.RawJSON
	if len(trackRaw) == 0 {
		var err error
		trackRaw, err = json.Marshal(lt.Def)
		if err != nil {
			return nil, fmt.Errorf("falha ao serializar a Pista embutida: %w", err)
		}
	}

	doc := SaveFile{
		SchemaVersion: SchemaVersion,
		SavedAt:       savedAt.UTC().Format(time.RFC3339),
		Settings:      race.Settings,
		State: CanonicalRaceState{
			Phase:             race.Phase,
			Subphase:          race.Subphase,
			Round:             race.Round,
			TurnOrder:         turnOrder,
			ActiveIndex:       race.ActiveIndex,
			RestartCount:      race.RestartCount,
			RestartWindowOpen: race.RestartWindowOpen,
			Weather: SavedWeatherState{
				InPlayDeck:         inPlayDeck,
				CurrentWeather:     race.Weather.CurrentWeather,
				ActiveWeatherPoint: race.Weather.ActiveWeatherPoint,
				TriggerLap:         race.Weather.TriggerLap,
			},
			Cars:         cars,
			FinishOrder:  finishOrder,
			AbandonOrder: abandonOrder,
			FinishReason: race.FinishReason,
		},
		Events: evList,
		Track:  json.RawMessage(trackRaw),
	}

	unsigned, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("falha ao serializar Arquivo de Partida: %w", err)
	}
	digest, err := ComputeIntegrityDigest(unsigned)
	if err != nil {
		return nil, fmt.Errorf("falha ao calcular checksum SHA-256: %w", err)
	}
	doc.Integrity = &IntegrityBlock{
		Algorithm: "sha256",
		Digest:    digest,
	}

	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("falha ao formatar Arquivo de Partida: %w", err)
	}
	return append(out, '\n'), nil
}

// DecodeAndValidate performs full validation of a *.save.json file:
// 1. File size (<= 2 MiB)
// 2. JSON syntax
// 3. JSON Schema Draft 2020-12 (save.schema.json)
// 4. Embedded Pista structural & topological validation (track.Parse)
// 5. F-1 domain invariants (no overlapping cars, valid cells, legal wear/gear, consistent turn/finish/abandon orders)
// 6. Informative canonical SHA-256 integrity verification (warns on missing/mismatch without blocking valid files)
func DecodeAndValidate(raw []byte) (*DecodedSave, error) {
	if len(raw) > MaxFileSizeBytes {
		return nil, &ValidationErrors{Errors: []ValidationError{{
			Code:    "SAVE_TOO_LARGE",
			Message: "O Arquivo de Partida excede o limite máximo permitido de 2 MB.",
		}}}
	}

	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || !json.Valid(trimmed) {
		return nil, &ValidationErrors{Errors: []ValidationError{{
			Code:    "INVALID_JSON",
			Message: "O Arquivo de Partida não contém JSON válido.",
		}}}
	}

	validator, err := getSchemaValidator()
	if err != nil {
		return nil, fmt.Errorf("falha interna ao carregar validador de contrato: %w", err)
	}
	if err := validator.ValidateSave(trimmed); err != nil {
		return nil, &ValidationErrors{Errors: []ValidationError{{
			Code:    "SCHEMA_VIOLATION",
			Message: fmt.Sprintf("O Arquivo de Partida não respeita o contrato save.schema.json (v1): %v", err),
		}}}
	}

	var doc SaveFile
	if err := json.Unmarshal(trimmed, &doc); err != nil {
		return nil, &ValidationErrors{Errors: []ValidationError{{
			Code:    "INVALID_JSON",
			Message: fmt.Sprintf("Não foi possível decodificar o Arquivo de Partida: %v", err),
		}}}
	}
	if doc.Events == nil {
		doc.Events = []json.RawMessage{}
	}

	// Validate embedded Pista structurally and topologically (ADR-0002 + ADR-0004).
	lt, err := track.Parse(doc.Track)
	if err != nil {
		var tve *track.ValidationReportError
		if errors.As(err, &tve) && len(tve.Errors) > 0 {
			verrs := make([]ValidationError, 0, len(tve.Errors))
			for _, te := range tve.Errors {
				verrs = append(verrs, ValidationError{
					Code:    "EMBEDDED_TRACK_" + te.Code,
					Message: "Pista embutida inválida: " + te.Message,
					Field:   "track",
				})
			}
			return nil, &ValidationErrors{Errors: verrs}
		}
		return nil, &ValidationErrors{Errors: []ValidationError{{
			Code:    "EMBEDDED_TRACK_INVALID",
			Message: fmt.Sprintf("A Pista embutida no Arquivo de Partida é inválida: %v", err),
			Field:   "track",
		}}}
	}

	// Validate F-1 domain invariants.
	if verrs := validateDomainInvariants(&doc, lt); len(verrs) > 0 {
		return nil, &ValidationErrors{Errors: verrs}
	}

	// Compute informative SHA-256 checksum (never blocks valid files!).
	actualDigest, err := ComputeIntegrityDigest(trimmed)
	if err != nil {
		return nil, &ValidationErrors{Errors: []ValidationError{{
			Code:    "INVALID_JSON",
			Message: fmt.Sprintf("Falha ao calcular integridade do Arquivo de Partida: %v", err),
		}}}
	}
	report := IntegrityReport{
		ActualDigest: actualDigest,
	}
	if doc.Integrity == nil || strings.TrimSpace(doc.Integrity.Digest) == "" {
		report.Status = IntegrityMissing
		report.Warning = "Aviso: este Arquivo de Partida não possui bloco de checksum (integrity). Pode ter sido editado manualmente, mas passou em todas as validações."
	} else {
		expected := strings.ToLower(strings.TrimSpace(doc.Integrity.Digest))
		report.ExpectedDigest = expected
		if expected == actualDigest {
			report.Status = IntegrityValid
		} else {
			report.Status = IntegrityMismatch
			report.Warning = "Aviso: o checksum SHA-256 informativo deste Arquivo de Partida diverge do conteúdo (possível edição externa). O arquivo passou em todas as validações e foi carregado."
		}
	}

	raceState := reconstructRaceState(&doc, lt)

	return &DecodedSave{
		Save:      doc,
		Race:      raceState,
		Track:     lt,
		Integrity: report,
	}, nil
}

func resolveGravelExitHex(c SavedCarState) track.HexCoord {
	if c.GravelExitHex != nil {
		return *c.GravelExitHex
	}
	return track.HexCoord{Q: c.Q, R: c.R}
}

func validateDomainInvariants(doc *SaveFile, lt *track.LoadedTrack) []ValidationError {
	var errs []ValidationError
	addErr := func(code, field, msg string) {
		errs = append(errs, ValidationError{Code: code, Field: field, Message: msg})
	}

	// 1. Settings invariants
	if doc.Settings.TotalLaps < 1 || doc.Settings.TotalLaps > 15 {
		addErr("INVALID_SETTINGS", "settings.totalLaps", "O total de voltas deve estar entre 1 e 15.")
	}
	if doc.Settings.WeatherDeck.Sun < 0 || doc.Settings.WeatherDeck.Rain < 0 ||
		doc.Settings.WeatherDeck.Sun+doc.Settings.WeatherDeck.Rain != 12 {
		addErr("INVALID_SETTINGS", "settings.weatherDeck", "O baralho climático deve somar exatamente 12 cartas entre Sol e Chuva.")
	}
	if doc.Settings.MaxTurnAngleDeg != 60 && doc.Settings.MaxTurnAngleDeg != 120 {
		addErr("INVALID_SETTINGS", "settings.maxTurnAngleDeg", "O ângulo máximo de curva deve ser 60° ou 120°.")
	}

	// 2. Phase / subphase invariants
	st := &doc.State
	switch st.Phase {
	case engine.PhaseStarting:
		if st.Subphase != engine.SubphaseTireSelection && st.Subphase != engine.SubphaseStartRolls {
			addErr("INVALID_SUBPHASE", "state.subphase", "Na fase de Largada, a subfase deve ser tire_selection ou start_rolls.")
		}
	case engine.PhaseRacing:
		if st.Subphase != engine.SubphaseNone {
			addErr("INVALID_SUBPHASE", "state.subphase", "Em Corrida, a subfase deve estar vazia.")
		}
	case engine.PhasePaused, engine.PhaseFinished:
		// Both empty and starting subphases are legal (e.g. paused or early-finished during Largada).
	default:
		addErr("INVALID_PHASE", "state.phase", fmt.Sprintf("Fase de corrida inválida: %q.", st.Phase))
	}

	// 3. Weather invariants
	sunInPlay, rainInPlay := 0, 0
	for _, card := range st.Weather.InPlayDeck {
		switch card {
		case engine.WeatherSun:
			sunInPlay++
		case engine.WeatherRain:
			rainInPlay++
		default:
			addErr("INVALID_WEATHER_DECK", "state.weather.inPlayDeck", "Carta climática inválida no baralho em jogo.")
		}
	}
	if len(st.Weather.InPlayDeck) != 10 {
		addErr("INVALID_WEATHER_DECK", "state.weather.inPlayDeck", "O baralho climático em jogo deve conter exatamente 10 cartas.")
	}
	if sunInPlay > doc.Settings.WeatherDeck.Sun || rainInPlay > doc.Settings.WeatherDeck.Rain {
		addErr("INCONSISTENT_WEATHER_DECK", "state.weather.inPlayDeck",
			"As 10 cartas em jogo contêm mais cartas de Sol ou Chuva do que o baralho configurado de 12 cartas.")
	}
	if st.Phase == engine.PhaseRacing || (st.Phase == engine.PhaseStarting && st.Subphase == engine.SubphaseStartRolls) {
		if st.Weather.CurrentWeather != engine.WeatherSun && st.Weather.CurrentWeather != engine.WeatherRain {
			addErr("MISSING_CURRENT_WEATHER", "state.weather.currentWeather",
				"Clima atual obrigatório após a 1ª Rotina Meteorológica.")
		}
		if st.Weather.ActiveWeatherPoint < 1 || st.Weather.ActiveWeatherPoint > 6 {
			addErr("INVALID_WEATHER_POINT", "state.weather.activeWeatherPoint",
				"Ponto Meteorológico ativo deve estar entre 1 e 6 após a 1ª Rotina Meteorológica.")
		}
	}

	// 4. Cars uniqueness, positions, non-overlap, and mechanical wear invariants
	carByID := make(map[string]SavedCarState, len(st.Cars))
	seenColor := make(map[string]string, len(st.Cars))
	seenGrid := make(map[int]string, len(st.Cars))
	occupiedHex := make(map[track.HexCoord]string, len(st.Cars))
	activeCount := 0

	for idx, c := range st.Cars {
		fieldPrefix := fmt.Sprintf("state.cars[%d]", idx)
		if _, dup := carByID[c.PilotID]; dup {
			addErr("DUPLICATE_PILOT_ID", fieldPrefix+".pilotId", fmt.Sprintf("Identificador de Piloto duplicado: %q.", c.PilotID))
		}
		carByID[c.PilotID] = c

		if prev, dup := seenColor[c.Color]; dup {
			addErr("DUPLICATE_CAR_COLOR", fieldPrefix+".color", fmt.Sprintf("Cor %q duplicada entre os Pilotos %s e %s.", c.Color, prev, c.PilotID))
		}
		seenColor[c.Color] = c.PilotID

		if c.GridPosition < 1 || c.GridPosition > len(st.Cars) {
			addErr("INVALID_GRID_POSITION", fieldPrefix+".gridPosition",
				fmt.Sprintf("Posição de grid %d inválida para %d carros (deve estar entre 1 e %d).", c.GridPosition, len(st.Cars), len(st.Cars)))
		} else if prev, dup := seenGrid[c.GridPosition]; dup {
			addErr("DUPLICATE_GRID_POSITION", fieldPrefix+".gridPosition",
				fmt.Sprintf("Posição de grid #%d duplicada entre %s e %s.", c.GridPosition, prev, c.PilotID))
		} else {
			seenGrid[c.GridPosition] = c.PilotID
		}

		if c.Lap < 0 || c.Lap > doc.Settings.TotalLaps {
			addErr("INVALID_LAP", fieldPrefix+".lap",
				fmt.Sprintf("Volta %d de %s está fora do intervalo permitido (0..%d).", c.Lap, c.Name, doc.Settings.TotalLaps))
		}
		if c.MaxSectorReached < -1 || c.MaxSectorReached > 2 {
			addErr("INVALID_SECTOR", fieldPrefix+".maxSectorReached",
				fmt.Sprintf("Setor máximo %d de %s é inválido (deve estar entre -1 e 2).", c.MaxSectorReached, c.Name))
		}

		isActive := c.Status != engine.CarStatusFinished && c.Status != engine.CarStatusAbandoned
		if isActive {
			activeCount++
		}

		// Fatal wear invariant: non-abandoned cars cannot be at Suspension=10 or Tires=7.
		if c.Status != engine.CarStatusAbandoned {
			if c.Wear.Suspension >= 10 {
				addErr("FATAL_WEAR_ACTIVE_CAR", fieldPrefix+".wear.suspension",
					fmt.Sprintf("O carro de %s possui Suspensão=10, mas não está em Abandono.", c.Name))
			}
			if c.Wear.Tires >= 7 {
				addErr("FATAL_WEAR_ACTIVE_CAR", fieldPrefix+".wear.tires",
					fmt.Sprintf("O carro de %s possui Pneus=7, mas não está em Abandono.", c.Name))
			}
		}

		// Tire must be chosen once past tire_selection (for active cars).
		if isActive && st.Subphase != engine.SubphaseTireSelection && st.Phase != engine.PhaseFinished {
			if c.TireType != engine.TireSlick && c.TireType != engine.TireRain {
				addErr("MISSING_TIRE_TYPE", fieldPrefix+".tireType",
					fmt.Sprintf("O carro ativo de %s precisa ter pneu Slick ou Biscoito definido.", c.Name))
			}
		}

		// Position, surface, and non-overlap invariants for active cars on the Pista.
		if isActive {
			pos := track.HexCoord{Q: c.Q, R: c.R}
			cell, exists := lt.CellAt(pos)
			if !exists {
				addErr("CAR_OFF_TRACK", fieldPrefix,
					fmt.Sprintf("O carro ativo de %s está na coordenada (%d, %d), fora das Casas jogáveis da Pista.", c.Name, c.Q, c.R))
			} else {
				// Cars in Brita sit off-track beside their exit hex and do not occupy the on-track hex (A-14).
				if c.Status != engine.CarStatusGravel {
					if prevID, taken := occupiedHex[pos]; taken {
						addErr("OVERLAPPING_CARS", fieldPrefix,
							fmt.Sprintf("Carros sobrepostos na Casa (%d, %d): %s e %s.", c.Q, c.R, prevID, c.PilotID))
					} else {
						occupiedHex[pos] = c.PilotID
					}
				}

				if c.Status != engine.CarStatusGravel && c.GravelHex != nil {
					addErr("INVALID_GRAVEL_HEX", fieldPrefix+".gravelHex",
						fmt.Sprintf("A posição virtual na Brita de %s só pode estar definida quando o status for %q.", c.Name, engine.CarStatusGravel))
				}

				switch c.Status {
				case engine.CarStatusPit, engine.CarStatusPitStopped:
					if cell.Surface != "pit" {
						addErr("INVALID_PIT_POSITION", fieldPrefix,
							fmt.Sprintf("O carro de %s está com status %q, mas a Casa (%d, %d) não pertence aos Boxes.", c.Name, c.Status, c.Q, c.R))
					}
					if c.Status == engine.CarStatusPitStopped && c.Gear != 0 {
						addErr("INVALID_PIT_GEAR", fieldPrefix+".gear",
							fmt.Sprintf("O carro de %s parado em Pit-Stop deve estar em Ponto Morto (marcha 0).", c.Name))
					}
				case engine.CarStatusOilSpin:
					if !cell.Oil {
						addErr("INVALID_OIL_POSITION", fieldPrefix,
							fmt.Sprintf("O carro de %s está em Derrapagem, mas a Casa (%d, %d) não possui Mancha de Óleo.", c.Name, c.Q, c.R))
					}
					if c.Gear != 0 {
						addErr("INVALID_OIL_GEAR", fieldPrefix+".gear",
							fmt.Sprintf("O carro de %s em Derrapagem deve estar em Ponto Morto (marcha 0).", c.Name))
					}
				case engine.CarStatusGravel:
					if c.Gear != 0 {
						addErr("INVALID_GRAVEL_GEAR", fieldPrefix+".gear",
							fmt.Sprintf("O carro de %s na Brita deve estar em Ponto Morto (marcha 0).", c.Name))
					}
					if c.GravelExitHex != nil {
						if _, ok := lt.CellAt(*c.GravelExitHex); !ok {
							addErr("INVALID_GRAVEL_EXIT", fieldPrefix+".gravelExitHex",
								fmt.Sprintf("A Casa de saída da Brita (%d, %d) de %s não existe na Pista.", c.GravelExitHex.Q, c.GravelExitHex.R, c.Name))
						}
					}
					if c.GravelHex != nil {
						exitHex := resolveGravelExitHex(c)
						if _, ok := lt.CellAt(*c.GravelHex); ok {
							addErr("INVALID_GRAVEL_HEX", fieldPrefix+".gravelHex",
								fmt.Sprintf("A posição virtual na Brita (%d, %d) de %s não pode ser uma Casa jogável da Pista.", c.GravelHex.Q, c.GravelHex.R, c.Name))
						}
						if !track.AreAdjacent(exitHex, *c.GravelHex) {
							addErr("INVALID_GRAVEL_HEX", fieldPrefix+".gravelHex",
								fmt.Sprintf("A posição virtual na Brita (%d, %d) de %s deve ser adjacente à Casa de saída (%d, %d).", c.GravelHex.Q, c.GravelHex.R, c.Name, exitHex.Q, exitHex.R))
						}
						if c.GravelDir != nil && *c.GravelHex != track.Step(exitHex, *c.GravelDir) {
							addErr("INVALID_GRAVEL_HEX", fieldPrefix+".gravelHex",
								fmt.Sprintf("A posição virtual na Brita (%d, %d) de %s deve corresponder a Step(exitHex, gravelDir).", c.GravelHex.Q, c.GravelHex.R, c.Name))
						}
					}
				}
			}
		}
	}

	// 5. FinishOrder & AbandonOrder consistency
	finishedSet := make(map[string]struct{}, len(st.FinishOrder))
	for _, id := range st.FinishOrder {
		car, exists := carByID[id]
		if !exists {
			addErr("INVALID_FINISH_ORDER", "state.finishOrder", fmt.Sprintf("Piloto %q em finishOrder não existe na corrida.", id))
			continue
		}
		if _, dup := finishedSet[id]; dup {
			addErr("DUPLICATE_FINISH_ORDER", "state.finishOrder", fmt.Sprintf("Piloto %q duplicado em finishOrder.", id))
			continue
		}
		if car.Status != engine.CarStatusFinished {
			addErr("INCONSISTENT_FINISH_ORDER", "state.finishOrder", fmt.Sprintf("Piloto %q consta em finishOrder, mas seu status é %q.", id, car.Status))
		}
		finishedSet[id] = struct{}{}
	}
	abandonedSet := make(map[string]struct{}, len(st.AbandonOrder))
	for _, id := range st.AbandonOrder {
		car, exists := carByID[id]
		if !exists {
			addErr("INVALID_ABANDON_ORDER", "state.abandonOrder", fmt.Sprintf("Piloto %q em abandonOrder não existe na corrida.", id))
			continue
		}
		if _, dup := abandonedSet[id]; dup {
			addErr("DUPLICATE_ABANDON_ORDER", "state.abandonOrder", fmt.Sprintf("Piloto %q duplicado em abandonOrder.", id))
			continue
		}
		if _, alsoFinished := finishedSet[id]; alsoFinished {
			addErr("CONFLICTING_ORDERS", "state.abandonOrder", fmt.Sprintf("Piloto %q aparece simultaneamente em finishOrder e abandonOrder.", id))
		}
		if car.Status != engine.CarStatusAbandoned {
			addErr("INCONSISTENT_ABANDON_ORDER", "state.abandonOrder", fmt.Sprintf("Piloto %q consta em abandonOrder, mas seu status é %q.", id, car.Status))
		}
		abandonedSet[id] = struct{}{}
	}
	for _, c := range st.Cars {
		if c.Status == engine.CarStatusFinished {
			if _, ok := finishedSet[c.PilotID]; !ok {
				addErr("MISSING_FINISH_ORDER", "state.finishOrder", fmt.Sprintf("O carro finalizado %q está ausente em finishOrder.", c.PilotID))
			}
		}
		if c.Status == engine.CarStatusAbandoned {
			if _, ok := abandonedSet[c.PilotID]; !ok {
				addErr("MISSING_ABANDON_ORDER", "state.abandonOrder", fmt.Sprintf("O carro em Abandono %q está ausente em abandonOrder.", c.PilotID))
			}
		}
	}

	// 6. TurnOrder & ActiveIndex consistency
	turnSeen := make(map[string]struct{}, len(st.TurnOrder))
	for _, id := range st.TurnOrder {
		if _, exists := carByID[id]; !exists {
			addErr("INVALID_TURN_ORDER", "state.turnOrder", fmt.Sprintf("Piloto %q em turnOrder não existe na corrida.", id))
			continue
		}
		if _, dup := turnSeen[id]; dup {
			addErr("DUPLICATE_TURN_ORDER", "state.turnOrder", fmt.Sprintf("Piloto %q duplicado em turnOrder.", id))
		}
		turnSeen[id] = struct{}{}
	}

	if st.Phase != engine.PhaseFinished {
		if activeCount == 0 {
			addErr("NO_ACTIVE_CARS", "state.cars", "Uma corrida não encerrada precisa ter ao menos um carro ativo na Pista.")
		}
		if len(st.TurnOrder) == 0 {
			addErr("EMPTY_TURN_ORDER", "state.turnOrder", "A ordem de turnos (turnOrder) não pode estar vazia em uma corrida em andamento.")
		} else if st.ActiveIndex < 0 || st.ActiveIndex >= len(st.TurnOrder) {
			addErr("INVALID_ACTIVE_INDEX", "state.activeIndex",
				fmt.Sprintf("Índice ativo %d fora dos limites da ordem de turnos (%d).", st.ActiveIndex, len(st.TurnOrder)))
		} else {
			activeID := st.TurnOrder[st.ActiveIndex]
			if car, ok := carByID[activeID]; ok {
				if car.Status == engine.CarStatusFinished || car.Status == engine.CarStatusAbandoned {
					addErr("INACTIVE_TURN_OWNER", "state.activeIndex",
						fmt.Sprintf("O turno ativo aponta para %s, mas este carro já está com status %q.", car.Name, car.Status))
				}
			}
		}
	}

	return errs
}

func reconstructRaceState(doc *SaveFile, lt *track.LoadedTrack) *engine.RaceState {
	st := &doc.State

	finishIdx := make(map[string]int, len(st.FinishOrder))
	for i, id := range st.FinishOrder {
		finishIdx[id] = i + 1
	}
	abandonIdx := make(map[string]int, len(st.AbandonOrder))
	for i, id := range st.AbandonOrder {
		abandonIdx[id] = i + 1
	}

	sunCount, rainCount := 0, 0
	deck := make([]engine.WeatherType, len(st.Weather.InPlayDeck))
	for i, w := range st.Weather.InPlayDeck {
		deck[i] = w
		if w == engine.WeatherSun {
			sunCount++
		} else if w == engine.WeatherRain {
			rainCount++
		}
	}

	cars := make([]engine.CarState, len(st.Cars))
	for i, c := range st.Cars {
		cs := engine.CarState{
			PilotID:          c.PilotID,
			Name:             c.Name,
			Color:            c.Color,
			GridPosition:     c.GridPosition,
			Q:                c.Q,
			R:                c.R,
			Direction:        c.Direction,
			Gear:             c.Gear,
			Status:           c.Status,
			TireType:         c.TireType,
			Wear:             c.Wear,
			ReserveCar:       c.ReserveCar,
			Lap:              c.Lap,
			Started:          c.Started,
			MaxSectorReached: c.MaxSectorReached,
			FinishOrder:      finishIdx[c.PilotID],
			AbandonOrder:     abandonIdx[c.PilotID],
		}
		if c.GravelExitHex != nil {
			h := *c.GravelExitHex
			cs.GravelExitHex = &h
		}
		if c.GravelHex != nil {
			h := *c.GravelHex
			cs.GravelHex = &h
		} else if c.Status == engine.CarStatusGravel && c.GravelDir != nil && lt != nil {
			exitHex := resolveGravelExitHex(c)
			cand := track.Step(exitHex, *c.GravelDir)
			if _, playable := lt.CellAt(cand); !playable {
				cs.GravelHex = &cand
			}
		}
		if c.GravelDir != nil {
			d := *c.GravelDir
			cs.GravelDir = &d
		}
		if len(c.LastLaunchRoll) == 2 {
			cs.LastLaunchRoll = []int{c.LastLaunchRoll[0], c.LastLaunchRoll[1]}
		}
		cars[i] = cs
	}

	turnOrder := make([]string, len(st.TurnOrder))
	copy(turnOrder, st.TurnOrder)
	finishOrder := make([]string, len(st.FinishOrder))
	copy(finishOrder, st.FinishOrder)
	abandonOrder := make([]string, len(st.AbandonOrder))
	copy(abandonOrder, st.AbandonOrder)

	return &engine.RaceState{
		Phase:             st.Phase,
		Subphase:          st.Subphase,
		Round:             st.Round,
		TurnOrder:         turnOrder,
		ActiveIndex:       st.ActiveIndex,
		RestartCount:      st.RestartCount,
		RestartWindowOpen: st.RestartWindowOpen,
		Weather: engine.WeatherState{
			InPlayDeck:         deck,
			SunCount:           sunCount,
			RainCount:          rainCount,
			CurrentWeather:     st.Weather.CurrentWeather,
			ActiveWeatherPoint: st.Weather.ActiveWeatherPoint,
			TriggerLap:         st.Weather.TriggerLap,
		},
		Cars:         cars,
		FinishOrder:  finishOrder,
		AbandonOrder: abandonOrder,
		FinishReason: st.FinishReason,
		Settings:     doc.Settings,
	}
}
