package track

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// TrackSummary describes a valid loaded Pista for listing endpoints and UI selectors.
type TrackSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Author      string `json:"author,omitempty"`
	Description string `json:"description,omitempty"`
	Orientation string `json:"orientation"`
	DefaultLaps int    `json:"defaultLaps"`
	CellCount   int    `json:"cellCount"`
	PitCount    int    `json:"pitCount"`
	OilCount    int    `json:"oilCount"`
	Hash        string `json:"hash"`
	Source      string `json:"source"` // "embedded" | "directory" | "upload"
	FileName    string `json:"fileName,omitempty"`
}

// InvalidTrackDiagnostic reports structured PT-BR errors for an invalid *.track.json file in tracks/.
type InvalidTrackDiagnostic struct {
	FileName string            `json:"fileName"`
	Errors   []ValidationError `json:"errors"`
}

type catalogEntry struct {
	loaded  *LoadedTrack
	summary TrackSummary
}

// Catalog manages the embedded default Pista, auto-discovered tracks/*.track.json files, and uploaded Pistas.
type Catalog struct {
	mu          sync.RWMutex
	tracksDir   string
	defaultID   string
	embedded    *catalogEntry
	dirEntries  map[string]*catalogEntry
	uploads     map[string]*catalogEntry
	invalidDirs []InvalidTrackDiagnostic
}

// Summarize builds a TrackSummary for a validated LoadedTrack.
func Summarize(lt *LoadedTrack, source, fileName string) TrackSummary {
	pitCount := 0
	oilCount := 0
	for _, c := range lt.Def.Cells {
		if c.Surface == "pit" {
			pitCount++
		}
		if c.Oil {
			oilCount++
		}
	}
	return TrackSummary{
		ID:          lt.Def.ID,
		Name:        lt.Def.Name,
		Version:     lt.Def.Version,
		Author:      lt.Def.Author,
		Description: lt.Def.Description,
		Orientation: lt.Def.Orientation,
		DefaultLaps: lt.Def.DefaultLaps,
		CellCount:   len(lt.Def.Cells),
		PitCount:    pitCount,
		OilCount:    oilCount,
		Hash:        lt.Hash,
		Source:      source,
		FileName:    fileName,
	}
}

// NewCatalog initializes a track catalog with the embedded default track and optional tracksDir path.
// It never creates tracksDir if absent.
func NewCatalog(defaultTrack *LoadedTrack, tracksDir string) *Catalog {
	c := &Catalog{
		tracksDir:  strings.TrimSpace(tracksDir),
		dirEntries: make(map[string]*catalogEntry),
		uploads:    make(map[string]*catalogEntry),
	}
	if defaultTrack != nil {
		c.defaultID = defaultTrack.Def.ID
		c.embedded = &catalogEntry{
			loaded:  defaultTrack,
			summary: Summarize(defaultTrack, "embedded", ""),
		}
	}
	return c
}

// Discover rescans tracksDir for *.track.json files without crashing on missing directory or invalid files.
func (c *Catalog) Discover() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.dirEntries = make(map[string]*catalogEntry)
	c.invalidDirs = nil

	if c.tracksDir == "" {
		return
	}
	entries, err := os.ReadDir(c.tracksDir)
	if err != nil {
		// Missing or unreadable tracks/ directory must never crash the application.
		return
	}

	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.HasSuffix(strings.ToLower(e.Name()), ".track.json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	for _, name := range names {
		fullPath := filepath.Join(c.tracksDir, name)
		info, err := os.Stat(fullPath)
		if err != nil {
			c.invalidDirs = append(c.invalidDirs, InvalidTrackDiagnostic{
				FileName: name,
				Errors: []ValidationError{{
					Code:    "FILE_READ_ERROR",
					Message: fmt.Sprintf("Não foi possível ler o arquivo de Pista %q: %v", name, err),
					Element: "file",
				}},
			})
			continue
		}
		if info.Size() > MaxFileSizeBytes {
			c.invalidDirs = append(c.invalidDirs, InvalidTrackDiagnostic{
				FileName: name,
				Errors: []ValidationError{{
					Code:    "FILE_TOO_LARGE",
					Message: fmt.Sprintf("O arquivo de Pista %q excede o limite máximo permitido de 1 MB (%d bytes).", name, info.Size()),
					Element: "file",
				}},
			})
			continue
		}
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			c.invalidDirs = append(c.invalidDirs, InvalidTrackDiagnostic{
				FileName: name,
				Errors: []ValidationError{{
					Code:    "FILE_READ_ERROR",
					Message: fmt.Sprintf("Não foi possível ler o arquivo de Pista %q: %v", name, err),
					Element: "file",
				}},
			})
			continue
		}
		loaded, err := Parse(raw)
		if err != nil {
			c.invalidDirs = append(c.invalidDirs, InvalidTrackDiagnostic{
				FileName: name,
				Errors:   extractValidationErrors(err),
			})
			continue
		}
		if loaded.Def.ID == c.defaultID {
			c.invalidDirs = append(c.invalidDirs, InvalidTrackDiagnostic{
				FileName: name,
				Errors: []ValidationError{{
					Code:    "RESERVED_TRACK_ID",
					Message: fmt.Sprintf("O identificador %q é reservado à Pista padrão embutida; escolha outro id em %q.", loaded.Def.ID, name),
					Element: "id",
				}},
			})
			continue
		}
		if prev, dup := c.dirEntries[loaded.Def.ID]; dup {
			c.invalidDirs = append(c.invalidDirs, InvalidTrackDiagnostic{
				FileName: name,
				Errors: []ValidationError{{
					Code:    "DUPLICATE_TRACK_ID",
					Message: fmt.Sprintf("Identificador de Pista %q duplicado (já carregado a partir de %q).", loaded.Def.ID, prev.summary.FileName),
					Element: "id",
				}},
			})
			continue
		}
		c.dirEntries[loaded.Def.ID] = &catalogEntry{
			loaded:  loaded,
			summary: Summarize(loaded, "directory", name),
		}
	}
}

// RegisterUploaded validates raw *.track.json bytes and adds them to the in-memory upload catalog.
func (c *Catalog) RegisterUploaded(raw []byte) (*LoadedTrack, error) {
	loaded, err := Parse(raw)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if loaded.Def.ID == c.defaultID {
		return nil, &ValidationReportError{
			Errors: []ValidationError{{
				Code:    "RESERVED_TRACK_ID",
				Message: fmt.Sprintf("O identificador %q é reservado à Pista padrão embutida; utilize outro id para enviar uma Pista customizada.", loaded.Def.ID),
				Element: "id",
			}},
		}
	}
	c.uploads[loaded.Def.ID] = &catalogEntry{
		loaded:  loaded,
		summary: Summarize(loaded, "upload", ""),
	}
	return loaded, nil
}

// Get retrieves a validated track by ID (checking embedded, uploaded, and discovered tracks).
func (c *Catalog) Get(id string) (*LoadedTrack, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if c.embedded != nil && id == c.defaultID {
		return c.embedded.loaded, true
	}
	if e, ok := c.uploads[id]; ok {
		return e.loaded, true
	}
	if e, ok := c.dirEntries[id]; ok {
		return e.loaded, true
	}
	return nil, false
}

// List returns all valid track summaries (embedded first, then remaining sorted by ID)
// along with any invalid *.track.json diagnostics discovered in tracks/.
func (c *Catalog) List() ([]TrackSummary, []InvalidTrackDiagnostic) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	merged := make(map[string]TrackSummary, len(c.dirEntries)+len(c.uploads))
	for id, e := range c.dirEntries {
		merged[id] = e.summary
	}
	for id, e := range c.uploads {
		merged[id] = e.summary
	}

	var rest []TrackSummary
	for _, s := range merged {
		rest = append(rest, s)
	}
	sort.Slice(rest, func(i, j int) bool {
		return rest[i].ID < rest[j].ID
	})

	summaries := make([]TrackSummary, 0, len(rest)+1)
	if c.embedded != nil {
		summaries = append(summaries, c.embedded.summary)
	}
	summaries = append(summaries, rest...)

	invalid := make([]InvalidTrackDiagnostic, len(c.invalidDirs))
	copy(invalid, c.invalidDirs)
	return summaries, invalid
}

func extractValidationErrors(err error) []ValidationError {
	var report *ValidationReportError
	if errors.As(err, &report) && len(report.Errors) > 0 {
		out := make([]ValidationError, len(report.Errors))
		copy(out, report.Errors)
		return out
	}
	return []ValidationError{{
		Code:    "INVALID_TRACK",
		Message: err.Error(),
		Element: "file",
	}}
}
