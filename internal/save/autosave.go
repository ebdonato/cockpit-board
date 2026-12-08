package save

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ebdonato/cockpit-board/internal/engine"
)

// AutosaveFilename is the canonical local auto-save file name (ADR-0004).
const AutosaveFilename = "autosave.save.json"

// AutosaveSummary describes a valid recoverable autosave for the Lobby banner.
type AutosaveSummary struct {
	TrackID          string          `json:"trackId"`
	TrackName        string          `json:"trackName"`
	SavedAt          string          `json:"savedAt"`
	Phase            engine.Phase    `json:"phase"`
	Round            int             `json:"round"`
	LeaderLap        int             `json:"leaderLap"`
	TotalLaps        int             `json:"totalLaps"`
	PilotCount       int             `json:"pilotCount"`
	ActivePilotCount int             `json:"activePilotCount"`
	IntegrityStatus  IntegrityStatus `json:"integrityStatus"`
	IntegrityWarning string          `json:"integrityWarning,omitempty"`
}

// AutosaveStatus represents the current auto-save recovery and storage state.
type AutosaveStatus struct {
	Available        bool             `json:"available"`
	Corrupt          bool             `json:"corrupt"`
	StorageDegraded  bool             `json:"storageDegraded"`
	StorageWarning   string           `json:"storageWarning,omitempty"`
	UsingFallbackDir bool             `json:"usingFallbackDir"`
	Path             string           `json:"path,omitempty"`
	CorruptError     string           `json:"corruptError,omitempty"`
	Summary          *AutosaveSummary `json:"summary,omitempty"`
}

// DefaultFallbackDir returns the OS user config directory fallback for Cockpit Digital.
func DefaultFallbackDir() string {
	base, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(base) == "" {
		return ""
	}
	return filepath.Join(base, "cockpit-digital")
}

// AutosaveStore manages atomic temp+Sync+rename persistence of autosave.save.json
// with automatic fallback from a read-only primary directory to a user data directory.
type AutosaveStore struct {
	mu               sync.Mutex
	activeDir        string
	targetPath       string
	usingFallbackDir bool
	storageDegraded  bool
	storageWarning   string
	status           AutosaveStatus
}

// NewAutosaveStore resolves a writable directory (primaryDir, falling back to fallbackDir)
// without crashing if both directories are unwritable (entering degraded mode cleanly).
func NewAutosaveStore(primaryDir, fallbackDir string) *AutosaveStore {
	s := &AutosaveStore{}

	if dir := strings.TrimSpace(primaryDir); dir != "" && probeDirWritable(dir) == nil {
		s.activeDir = dir
		s.targetPath = filepath.Join(dir, AutosaveFilename)
		s.usingFallbackDir = false
	} else if fb := strings.TrimSpace(fallbackDir); fb != "" && probeDirWritable(fb) == nil {
		s.activeDir = fb
		s.targetPath = filepath.Join(fb, AutosaveFilename)
		s.usingFallbackDir = true
	} else {
		s.storageDegraded = true
		s.storageWarning = "Diretório de dados somente leitura: o auto-save local está temporariamente desativado nesta execução."
	}

	s.status = AutosaveStatus{
		StorageDegraded:  s.storageDegraded,
		StorageWarning:   s.storageWarning,
		UsingFallbackDir: s.usingFallbackDir,
		Path:             s.targetPath,
	}
	return s
}

// Status returns the last known AutosaveStatus.
func (s *AutosaveStore) Status() AutosaveStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneAutosaveStatus(s.status)
}

// Inspect checks disk for an existing autosave.save.json and validates it without crashing on corruption.
func (s *AutosaveStore) Inspect() AutosaveStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.inspectLocked()
}

func (s *AutosaveStore) inspectLocked() AutosaveStatus {
	st := AutosaveStatus{
		StorageDegraded:  s.storageDegraded,
		StorageWarning:   s.storageWarning,
		UsingFallbackDir: s.usingFallbackDir,
		Path:             s.targetPath,
	}

	if s.targetPath == "" {
		s.status = st
		return cloneAutosaveStatus(st)
	}

	raw, err := os.ReadFile(s.targetPath)
	if err != nil {
		if os.IsNotExist(err) {
			s.status = st
			return cloneAutosaveStatus(st)
		}
		st.Corrupt = true
		st.CorruptError = fmt.Sprintf("Não foi possível ler autosave.save.json: %v", err)
		s.status = st
		return cloneAutosaveStatus(st)
	}

	decoded, err := DecodeAndValidate(raw)
	if err != nil {
		st.Corrupt = true
		st.CorruptError = fmt.Sprintf("O arquivo autosave.save.json está corrompido ou inválido: %s", err.Error())
		s.status = st
		return cloneAutosaveStatus(st)
	}

	// Finished races are not interrupted races; clean up stale finished autosave silently.
	if decoded.Race.Phase == engine.PhaseFinished {
		_ = os.Remove(s.targetPath)
		s.status = st
		return cloneAutosaveStatus(st)
	}

	st.Available = true
	st.Summary = buildAutosaveSummary(decoded)
	s.status = st
	return cloneAutosaveStatus(st)
}

// SaveBytes writes data atomically to autosave.save.json via temp file + Sync + rename.
func (s *AutosaveStore) SaveBytes(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.storageDegraded || s.activeDir == "" || s.targetPath == "" {
		return fmt.Errorf("auto-save indisponível: %s", s.storageWarning)
	}

	if err := writeFileAtomic(s.activeDir, s.targetPath, data); err != nil {
		return err
	}

	// Update cached status without failing if decode already succeeded during encode.
	if decoded, err := DecodeAndValidate(data); err == nil && decoded.Race.Phase != engine.PhaseFinished {
		s.status = AutosaveStatus{
			Available:        true,
			Corrupt:          false,
			StorageDegraded:  s.storageDegraded,
			StorageWarning:   s.storageWarning,
			UsingFallbackDir: s.usingFallbackDir,
			Path:             s.targetPath,
			Summary:          buildAutosaveSummary(decoded),
		}
	}
	return nil
}

// Load reads and fully validates the current autosave.save.json file.
func (s *AutosaveStore) Load() (*DecodedSave, error) {
	s.mu.Lock()
	target := s.targetPath
	s.mu.Unlock()

	if target == "" {
		return nil, fmt.Errorf("nenhum arquivo de auto-save disponível")
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("nenhum arquivo de auto-save disponível para retomada")
		}
		return nil, fmt.Errorf("não foi possível ler autosave.save.json: %w", err)
	}
	return DecodeAndValidate(raw)
}

// Discard removes autosave.save.json (valid or corrupt) and refreshes status.
func (s *AutosaveStore) Discard() (AutosaveStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.targetPath != "" {
		if err := os.Remove(s.targetPath); err != nil && !os.IsNotExist(err) {
			return cloneAutosaveStatus(s.status), fmt.Errorf("não foi possível remover autosave.save.json: %w", err)
		}
	}
	s.status = AutosaveStatus{
		Available:        false,
		Corrupt:          false,
		StorageDegraded:  s.storageDegraded,
		StorageWarning:   s.storageWarning,
		UsingFallbackDir: s.usingFallbackDir,
		Path:             s.targetPath,
	}
	return cloneAutosaveStatus(s.status), nil
}

func buildAutosaveSummary(decoded *DecodedSave) *AutosaveSummary {
	active := 0
	leaderLap := 0
	for _, c := range decoded.Race.Cars {
		if c.Status != engine.CarStatusFinished && c.Status != engine.CarStatusAbandoned {
			active++
		}
		if c.Lap > leaderLap {
			leaderLap = c.Lap
		}
	}
	return &AutosaveSummary{
		TrackID:          decoded.Track.Def.ID,
		TrackName:        decoded.Track.Def.Name,
		SavedAt:          decoded.Save.SavedAt,
		Phase:            decoded.Race.Phase,
		Round:            decoded.Race.Round,
		LeaderLap:        leaderLap,
		TotalLaps:        decoded.Race.Settings.TotalLaps,
		PilotCount:       len(decoded.Race.Cars),
		ActivePilotCount: active,
		IntegrityStatus:  decoded.Integrity.Status,
		IntegrityWarning: decoded.Integrity.Warning,
	}
}

func cloneAutosaveStatus(st AutosaveStatus) AutosaveStatus {
	cp := st
	if st.Summary != nil {
		sm := *st.Summary
		cp.Summary = &sm
	}
	return cp
}

func probeDirWritable(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".cockpit-probe-*.tmp")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return nil
}

func writeFileAtomic(dir, targetPath string, data []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("não foi possível criar diretório de auto-save: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".autosave-*.tmp")
	if err != nil {
		return fmt.Errorf("não foi possível criar arquivo temporário de auto-save: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("falha ao gravar arquivo temporário de auto-save: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("falha ao sincronizar arquivo temporário de auto-save: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("falha ao fechar arquivo temporário de auto-save: %w", err)
	}

	var renameErr error
	for attempt := 0; attempt < 3; attempt++ {
		renameErr = os.Rename(tmpPath, targetPath)
		if renameErr == nil {
			cleanup = false
			return nil
		}
		time.Sleep(15 * time.Millisecond)
	}
	return fmt.Errorf("falha ao substituir autosave.save.json atomicamente: %w", renameErr)
}
