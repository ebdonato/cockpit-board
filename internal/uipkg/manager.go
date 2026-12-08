package uipkg

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/ebdonato/cockpit-board/internal/contracts"
)

const (
	// OfficialID identifies the official embedded built-in interface.
	OfficialID = "official"

	// ManifestFileName is the canonical manifest filename inside uis/<slug>/.
	ManifestFileName = "ui.json"

	// MaxManifestSizeBytes caps ui.json size at 128 KiB.
	MaxManifestSizeBytes = 128 * 1024
)

// SlotName identifies a replaceable UI slot. /host is intentionally never a slot.
type SlotName string

const (
	SlotBoard      SlotName = "board"
	SlotController SlotName = "controller"
)

var (
	ErrPathTraversal    = errors.New("acesso fora da pasta do pacote de interface bloqueado")
	ErrFileNotFound     = errors.New("arquivo não encontrado no pacote de interface")
	ErrPackNotFound     = errors.New("pacote de interface não encontrado")
	ErrSlotNotSupported = errors.New("o pacote de interface selecionado não declara suporte a este slot")
)

// ActiveSlots holds the currently active UI pack IDs (or "official") for board and controller.
type ActiveSlots struct {
	Board      string `json:"board"`
	Controller string `json:"controller"`
}

// SlotSpec declares the entry HTML file for a replaceable UI slot.
type SlotSpec struct {
	Entry string `json:"entry"`
}

// SlotsManifest holds optional board and/or controller slot declarations.
type SlotsManifest struct {
	Board      *SlotSpec `json:"board,omitempty"`
	Controller *SlotSpec `json:"controller,omitempty"`
}

// Manifest models uis/<slug>/ui.json (schemaVersion: 1).
type Manifest struct {
	SchemaVersion   int           `json:"schemaVersion"`
	ID              string        `json:"id"`
	Name            string        `json:"name"`
	Version         string        `json:"version"`
	ProtocolVersion int           `json:"protocolVersion"`
	Author          string        `json:"author,omitempty"`
	Description     string        `json:"description,omitempty"`
	Slots           SlotsManifest `json:"slots"`
}

// PackSummary describes a validated local UI pack for Host listing endpoints.
type PackSummary struct {
	ID              string `json:"id"`
	Slug            string `json:"slug"`
	Name            string `json:"name"`
	Version         string `json:"version"`
	ProtocolVersion int    `json:"protocolVersion"`
	Author          string `json:"author,omitempty"`
	Description     string `json:"description,omitempty"`
	HasBoard        bool   `json:"hasBoard"`
	HasController   bool   `json:"hasController"`
	Source          string `json:"source"` // "directory"
}

// ValidationError reports a single structured PT-BR error for a UI pack manifest or entry file.
type ValidationError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

// InvalidPackDiagnostic reports PT-BR diagnostics for an invalid folder discovered in uis/.
type InvalidPackDiagnostic struct {
	Slug     string            `json:"slug"`
	FileName string            `json:"fileName"`
	Errors   []ValidationError `json:"errors"`
}

type discoveredPack struct {
	slug     string
	rootDir  string // canonical resolved absolute path to uis/<slug>
	manifest Manifest
	summary  PackSummary
}

var (
	schemaValOnce sync.Once
	schemaVal     *contracts.Validator
	schemaValErr  error
)

func getSchemaValidator() (*contracts.Validator, error) {
	schemaValOnce.Do(func() {
		schemaVal, schemaValErr = contracts.NewValidator()
	})
	return schemaVal, schemaValErr
}

// Manager discovers, validates, confines, and switches local UI packs under uis/<slug>/ui.json.
type Manager struct {
	mu           sync.RWMutex
	uisDir       string
	packs        map[string]*discoveredPack // keyed by manifest.ID
	invalidPacks []InvalidPackDiagnostic
	active       ActiveSlots
}

// NewManager creates a UI pack Manager pointing at uisDir. It never creates uisDir if absent.
func NewManager(uisDir string) *Manager {
	return &Manager{
		uisDir: strings.TrimSpace(uisDir),
		packs:  make(map[string]*discoveredPack),
		active: ActiveSlots{
			Board:      OfficialID,
			Controller: OfficialID,
		},
	}
}

// Discover rescans uis/<slug>/ui.json without creating missing directories or crashing on invalid packs.
// If a currently active pack disappeared or became invalid, its slot safely falls back to "official".
func (m *Manager) Discover() {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.packs = make(map[string]*discoveredPack)
	m.invalidPacks = nil

	if m.uisDir == "" {
		m.reconcileActiveSlotsLocked()
		return
	}

	entries, err := os.ReadDir(m.uisDir)
	if err != nil {
		// Missing or unreadable uis/ directory must never crash the application.
		m.reconcileActiveSlotsLocked()
		return
	}

	validator, valErr := getSchemaValidator()

	var slugs []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		slugs = append(slugs, e.Name())
	}
	sort.Strings(slugs)

	for _, slug := range slugs {
		packDir := filepath.Join(m.uisDir, slug)
		manifestDisplay := path.Join("uis", slug, ManifestFileName)

		realRoot, err := canonicalDir(packDir)
		if err != nil {
			m.invalidPacks = append(m.invalidPacks, InvalidPackDiagnostic{
				Slug:     slug,
				FileName: manifestDisplay,
				Errors: []ValidationError{{
					Code:    "PACK_DIR_UNREADABLE",
					Message: fmt.Sprintf("Não foi possível acessar a pasta do pacote %q: %v", slug, err),
				}},
			})
			continue
		}

		manifestPath, err := resolveConfinedFile(realRoot, ManifestFileName)
		if err != nil {
			code := "MANIFEST_NOT_FOUND"
			msg := fmt.Sprintf("A pasta %q não contém o manifesto obrigatório %q.", path.Join("uis", slug), ManifestFileName)
			if errors.Is(err, ErrPathTraversal) {
				code = "PATH_TRAVERSAL_BLOCKED"
				msg = fmt.Sprintf("O manifesto %q aponta para fora da pasta do pacote e foi bloqueado.", manifestDisplay)
			}
			m.invalidPacks = append(m.invalidPacks, InvalidPackDiagnostic{
				Slug:     slug,
				FileName: manifestDisplay,
				Errors:   []ValidationError{{Code: code, Message: msg, Field: "ui.json"}},
			})
			continue
		}

		info, err := os.Stat(manifestPath)
		if err != nil {
			m.invalidPacks = append(m.invalidPacks, InvalidPackDiagnostic{
				Slug:     slug,
				FileName: manifestDisplay,
				Errors: []ValidationError{{
					Code:    "FILE_READ_ERROR",
					Message: fmt.Sprintf("Não foi possível ler o manifesto %q: %v", manifestDisplay, err),
				}},
			})
			continue
		}
		if info.Size() > MaxManifestSizeBytes {
			m.invalidPacks = append(m.invalidPacks, InvalidPackDiagnostic{
				Slug:     slug,
				FileName: manifestDisplay,
				Errors: []ValidationError{{
					Code:    "MANIFEST_TOO_LARGE",
					Message: fmt.Sprintf("O manifesto %q excede o limite máximo de 128 KB (%d bytes).", manifestDisplay, info.Size()),
				}},
			})
			continue
		}

		raw, err := os.ReadFile(manifestPath)
		if err != nil {
			m.invalidPacks = append(m.invalidPacks, InvalidPackDiagnostic{
				Slug:     slug,
				FileName: manifestDisplay,
				Errors: []ValidationError{{
					Code:    "FILE_READ_ERROR",
					Message: fmt.Sprintf("Não foi possível ler o manifesto %q: %v", manifestDisplay, err),
				}},
			})
			continue
		}

		if valErr != nil {
			m.invalidPacks = append(m.invalidPacks, InvalidPackDiagnostic{
				Slug:     slug,
				FileName: manifestDisplay,
				Errors: []ValidationError{{
					Code:    "VALIDATOR_INIT_ERROR",
					Message: fmt.Sprintf("Erro interno ao carregar o contrato ui.schema.json: %v", valErr),
				}},
			})
			continue
		}

		if err := validator.ValidateUIManifest(raw); err != nil {
			m.invalidPacks = append(m.invalidPacks, InvalidPackDiagnostic{
				Slug:     slug,
				FileName: manifestDisplay,
				Errors: []ValidationError{{
					Code:    "INVALID_SCHEMA",
					Message: fmt.Sprintf("Manifesto %q não atende ao contrato ui.schema.json (schemaVersion: 1): %v", manifestDisplay, err),
				}},
			})
			continue
		}

		var manifest Manifest
		if err := json.Unmarshal(raw, &manifest); err != nil {
			m.invalidPacks = append(m.invalidPacks, InvalidPackDiagnostic{
				Slug:     slug,
				FileName: manifestDisplay,
				Errors: []ValidationError{{
					Code:    "INVALID_JSON",
					Message: fmt.Sprintf("JSON inválido em %q: %v", manifestDisplay, err),
				}},
			})
			continue
		}

		if manifest.ID == OfficialID {
			m.invalidPacks = append(m.invalidPacks, InvalidPackDiagnostic{
				Slug:     slug,
				FileName: manifestDisplay,
				Errors: []ValidationError{{
					Code:    "RESERVED_UI_ID",
					Message: fmt.Sprintf("O identificador %q é reservado à interface oficial embutida.", OfficialID),
					Field:   "id",
				}},
			})
			continue
		}

		if prev, dup := m.packs[manifest.ID]; dup {
			m.invalidPacks = append(m.invalidPacks, InvalidPackDiagnostic{
				Slug:     slug,
				FileName: manifestDisplay,
				Errors: []ValidationError{{
					Code:    "DUPLICATE_UI_ID",
					Message: fmt.Sprintf("Identificador de pacote %q duplicado (já carregado da pasta %q).", manifest.ID, prev.slug),
					Field:   "id",
				}},
			})
			continue
		}

		var entryErrs []ValidationError
		if manifest.Slots.Board != nil {
			if _, err := resolveConfinedFile(realRoot, manifest.Slots.Board.Entry); err != nil {
				entryErrs = append(entryErrs, classifyEntryError("slots.board.entry", manifest.Slots.Board.Entry, err))
			}
		}
		if manifest.Slots.Controller != nil {
			if _, err := resolveConfinedFile(realRoot, manifest.Slots.Controller.Entry); err != nil {
				entryErrs = append(entryErrs, classifyEntryError("slots.controller.entry", manifest.Slots.Controller.Entry, err))
			}
		}
		if len(entryErrs) > 0 {
			m.invalidPacks = append(m.invalidPacks, InvalidPackDiagnostic{
				Slug:     slug,
				FileName: manifestDisplay,
				Errors:   entryErrs,
			})
			continue
		}

		m.packs[manifest.ID] = &discoveredPack{
			slug:     slug,
			rootDir:  realRoot,
			manifest: manifest,
			summary: PackSummary{
				ID:              manifest.ID,
				Slug:            slug,
				Name:            manifest.Name,
				Version:         manifest.Version,
				ProtocolVersion: manifest.ProtocolVersion,
				Author:          manifest.Author,
				Description:     manifest.Description,
				HasBoard:        manifest.Slots.Board != nil,
				HasController:   manifest.Slots.Controller != nil,
				Source:          "directory",
			},
		}
	}

	m.reconcileActiveSlotsLocked()
}

func (m *Manager) reconcileActiveSlotsLocked() {
	if m.active.Board != OfficialID {
		p, ok := m.packs[m.active.Board]
		if !ok || p.manifest.Slots.Board == nil {
			m.active.Board = OfficialID
		}
	}
	if m.active.Controller != OfficialID {
		p, ok := m.packs[m.active.Controller]
		if !ok || p.manifest.Slots.Controller == nil {
			m.active.Controller = OfficialID
		}
	}
}

// ActiveSlots returns a snapshot of the active board and controller slot IDs.
func (m *Manager) ActiveSlots() ActiveSlots {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.active
}

// List returns all valid discovered packs (sorted by ID) and all invalid pack diagnostics.
func (m *Manager) List() ([]PackSummary, []InvalidPackDiagnostic) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	packs := make([]PackSummary, 0, len(m.packs))
	for _, p := range m.packs {
		packs = append(packs, p.summary)
	}
	sort.Slice(packs, func(i, j int) bool {
		return packs[i].ID < packs[j].ID
	})

	invalid := make([]InvalidPackDiagnostic, len(m.invalidPacks))
	copy(invalid, m.invalidPacks)
	return packs, invalid
}

// Select updates board and/or controller active slots independently.
// Passing nil for a slot preserves its current selection.
func (m *Manager) Select(boardID, controllerID *string) (ActiveSlots, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	next := m.active

	if boardID != nil {
		id := strings.TrimSpace(*boardID)
		if id == "" || id == OfficialID {
			next.Board = OfficialID
		} else {
			p, ok := m.packs[id]
			if !ok {
				return m.active, fmt.Errorf("%w: %q", ErrPackNotFound, id)
			}
			if p.manifest.Slots.Board == nil {
				return m.active, fmt.Errorf("%w (Tabuleiro / board): %q", ErrSlotNotSupported, id)
			}
			next.Board = id
		}
	}

	if controllerID != nil {
		id := strings.TrimSpace(*controllerID)
		if id == "" || id == OfficialID {
			next.Controller = OfficialID
		} else {
			p, ok := m.packs[id]
			if !ok {
				return m.active, fmt.Errorf("%w: %q", ErrPackNotFound, id)
			}
			if p.manifest.Slots.Controller == nil {
				return m.active, fmt.Errorf("%w (Painel de Controle / controller): %q", ErrSlotNotSupported, id)
			}
			next.Controller = id
		}
	}

	m.active = next
	return m.active, nil
}

// ResolveSlotEntry returns the strictly confined entry HTML file path for the active custom pack in slot.
// Returns ok=false if the slot uses the official built-in UI or if the pack entry is unavailable/unsafe,
// signaling callers to safely fall back to the built-in official HTML.
func (m *Manager) ResolveSlotEntry(slot SlotName) (string, string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var packID string
	switch slot {
	case SlotBoard:
		packID = m.active.Board
	case SlotController:
		packID = m.active.Controller
	default:
		return "", "", false
	}
	if packID == "" || packID == OfficialID {
		return "", OfficialID, false
	}

	p, ok := m.packs[packID]
	if !ok {
		return "", OfficialID, false
	}
	var spec *SlotSpec
	if slot == SlotBoard {
		spec = p.manifest.Slots.Board
	} else {
		spec = p.manifest.Slots.Controller
	}
	if spec == nil {
		return "", OfficialID, false
	}

	resolved, err := resolveConfinedFile(p.rootDir, spec.Entry)
	if err != nil {
		return "", OfficialID, false
	}
	return resolved, packID, true
}

// ResolvePackFile resolves relPath strictly confined inside packID's directory.
func (m *Manager) ResolvePackFile(packID, relPath string) (string, error) {
	m.mu.RLock()
	p, ok := m.packs[packID]
	m.mu.RUnlock()
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrPackNotFound, packID)
	}
	return resolveConfinedFile(p.rootDir, relPath)
}

// ResolveSlotAsset resolves relPath strictly confined inside the active custom pack for slot.
// It checks relative to the slot's entry HTML directory first, then relative to the pack root.
func (m *Manager) ResolveSlotAsset(slot SlotName, relPath string) (string, error) {
	m.mu.RLock()
	var packID string
	if slot == SlotBoard {
		packID = m.active.Board
	} else if slot == SlotController {
		packID = m.active.Controller
	}
	p := m.packs[packID]
	m.mu.RUnlock()

	if packID == "" || packID == OfficialID || p == nil {
		return "", ErrFileNotFound
	}

	if err := validateRelativePathSyntax(relPath); err != nil {
		return "", err
	}

	var entryRel string
	if slot == SlotBoard && p.manifest.Slots.Board != nil {
		entryRel = p.manifest.Slots.Board.Entry
	} else if slot == SlotController && p.manifest.Slots.Controller != nil {
		entryRel = p.manifest.Slots.Controller.Entry
	}

	entryDir := path.Dir(entryRel)
	if entryDir != "" && entryDir != "." {
		candidate := path.Join(entryDir, relPath)
		resolved, err := resolveConfinedFile(p.rootDir, candidate)
		if err == nil {
			return resolved, nil
		}
		if errors.Is(err, ErrPathTraversal) {
			return "", err
		}
	}

	return resolveConfinedFile(p.rootDir, relPath)
}

func classifyEntryError(field, entry string, err error) ValidationError {
	if errors.Is(err, ErrPathTraversal) {
		return ValidationError{
			Code:    "PATH_TRAVERSAL_BLOCKED",
			Message: fmt.Sprintf("O arquivo de entrada %q aponta para fora da pasta do pacote e foi bloqueado.", entry),
			Field:   field,
		}
	}
	return ValidationError{
		Code:    "ENTRY_NOT_FOUND",
		Message: fmt.Sprintf("O arquivo de entrada declarado %q não foi encontrado na pasta do pacote.", entry),
		Field:   field,
	}
}

func canonicalDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	realPath, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(realPath)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("não é um diretório")
	}
	return realPath, nil
}

func validateRelativePathSyntax(relPath string) error {
	if relPath == "" {
		return ErrPathTraversal
	}
	if strings.ContainsRune(relPath, '\x00') || strings.ContainsRune(relPath, '\\') {
		return ErrPathTraversal
	}
	if strings.HasPrefix(relPath, "/") || filepath.IsAbs(relPath) || filepath.VolumeName(relPath) != "" {
		return ErrPathTraversal
	}
	for _, seg := range strings.Split(relPath, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return ErrPathTraversal
		}
	}
	return nil
}

func resolveConfinedFile(realRoot, relPath string) (string, error) {
	if err := validateRelativePathSyntax(relPath); err != nil {
		return "", err
	}

	cleaned := strings.TrimPrefix(path.Clean("/"+relPath), "/")
	if cleaned == "" || cleaned == "." {
		return "", ErrPathTraversal
	}

	candidate := filepath.Join(realRoot, filepath.FromSlash(cleaned))
	realTarget, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", ErrFileNotFound
		}
		return "", err
	}

	rel, err := filepath.Rel(realRoot, realTarget)
	if err != nil {
		return "", ErrPathTraversal
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", ErrPathTraversal
	}

	info, err := os.Stat(realTarget)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", ErrFileNotFound
		}
		return "", err
	}
	if info.IsDir() || !info.Mode().IsRegular() {
		return "", ErrFileNotFound
	}
	return realTarget, nil
}
