package room

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/ebdonato/cockpit-board/internal/engine"
	"github.com/ebdonato/cockpit-board/internal/save"
)

// SetAutosave attaches an AutosaveStore for automatic atomic persistence on race transitions.
func (r *Room) SetAutosave(store AutosaveStore) {
	r.mu.Lock()
	r.autosave = store
	r.mu.Unlock()
}

// AutosaveStatus returns the current local auto-save status (available, corrupt, degraded).
func (r *Room) AutosaveStatus() save.AutosaveStatus {
	r.mu.Lock()
	store := r.autosave
	r.mu.Unlock()
	if store == nil {
		return save.AutosaveStatus{}
	}
	return store.Status()
}

// ExportSave encodes the current active or finished race into a portable *.save.json file
// without interrupting or mutating the Sala.
func (r *Room) ExportSave() ([]byte, string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.race == nil || r.phase == PhaseLobby {
		return nil, "", newDomainError(http.StatusConflict, "NO_ACTIVE_RACE", "Não há corrida ativa ou encerrada para exportar o Arquivo de Partida.")
	}
	if r.loadedTrack == nil {
		return nil, "", newDomainError(http.StatusConflict, "TRACK_NOT_FOUND", "Nenhuma Pista carregada na Sala.")
	}
	return r.encodeCurrentSaveLocked()
}

func (r *Room) encodeCurrentSaveLocked() ([]byte, string, error) {
	if r.race == nil || r.loadedTrack == nil {
		return nil, "", nil
	}
	rawEvents := make([]json.RawMessage, 0, len(r.raceEventLog))
	for _, ev := range r.raceEventLog {
		b, err := json.Marshal(ev)
		if err != nil {
			continue
		}
		rawEvents = append(rawEvents, json.RawMessage(b))
	}
	now := r.clk.Now()
	data, err := save.Encode(r.loadedTrack, r.race, rawEvents, now)
	if err != nil {
		return nil, "", newDomainError(http.StatusInternalServerError, "SAVE_ENCODE_ERROR", fmt.Sprintf("Não foi possível gerar o Arquivo de Partida: %v", err))
	}
	return data, save.ExportFilename(r.loadedTrack.Def.ID, now), nil
}

func (r *Room) prepareAutosaveLocked() (AutosaveStore, []byte, bool) {
	if r.autosave == nil {
		return nil, nil, false
	}
	if r.race == nil || r.phase == PhaseLobby || r.phase == PhaseFinished {
		return r.autosave, nil, true // clear autosave
	}
	data, _, err := r.encodeCurrentSaveLocked()
	if err != nil || len(data) == 0 {
		return nil, nil, false
	}
	return r.autosave, data, false
}

func (r *Room) flushAutosave(store AutosaveStore, data []byte, shouldClear bool) {
	if store == nil {
		return
	}
	r.autosaveMu.Lock()
	defer r.autosaveMu.Unlock()
	if shouldClear {
		_, _ = store.Discard()
		return
	}
	if len(data) > 0 {
		_ = store.SaveBytes(data)
	}
}

// FlushAutosave synchronously writes the latest atomic autosave.save.json if a race is active,
// or waits for any in-flight autosave disk operation to finish without discarding an existing
// recoverable autosave in the Lobby.
func (r *Room) FlushAutosave() {
	r.mu.Lock()
	store := r.autosave
	if store == nil {
		r.mu.Unlock()
		return
	}
	if r.race == nil || r.phase == PhaseLobby || r.phase == PhaseFinished {
		r.mu.Unlock()
		r.autosaveMu.Lock()
		r.autosaveMu.Unlock()
		return
	}
	asStore, asBytes, _ := r.prepareAutosaveLocked()
	r.mu.Unlock()
	if asStore != nil && len(asBytes) > 0 {
		r.flushAutosave(asStore, asBytes, false)
	}
}

// LoadSave validates and loads an uploaded *.save.json file.
// On validation failure, the active Room is left completely untouched.
func (r *Room) LoadSave(raw []byte) (SaveLoadResult, error) {
	decoded, err := save.DecodeAndValidate(raw)
	if err != nil {
		return SaveLoadResult{}, wrapSaveError(err)
	}
	return r.applyDecodedSave(decoded), nil
}

// ResumeAutosave loads autosave.save.json into the Sala (entering Retomada de Assentos).
func (r *Room) ResumeAutosave() (SaveLoadResult, error) {
	r.mu.Lock()
	store := r.autosave
	r.mu.Unlock()
	if store == nil {
		return SaveLoadResult{}, newDomainError(http.StatusNotFound, "AUTOSAVE_NOT_FOUND", "Nenhum auto-save local disponível para retomada.")
	}
	decoded, err := store.Load()
	if err != nil {
		var verrs *save.ValidationErrors
		if errors.As(err, &verrs) {
			return SaveLoadResult{}, wrapSaveError(err)
		}
		return SaveLoadResult{}, newDomainError(http.StatusNotFound, "AUTOSAVE_NOT_FOUND", err.Error())
	}
	return r.applyDecodedSave(decoded), nil
}

// DiscardAutosave removes autosave.save.json (valid or corrupt) and returns updated status.
func (r *Room) DiscardAutosave() (save.AutosaveStatus, error) {
	r.mu.Lock()
	store := r.autosave
	r.mu.Unlock()
	if store == nil {
		return save.AutosaveStatus{}, nil
	}
	r.autosaveMu.Lock()
	st, err := store.Discard()
	r.autosaveMu.Unlock()
	if err != nil {
		return st, newDomainError(http.StatusInternalServerError, "AUTOSAVE_DISCARD_ERROR", err.Error())
	}
	return st, nil
}

func (r *Room) applyDecodedSave(decoded *save.DecodedSave) SaveLoadResult {
	r.mu.Lock()

	// Revoke all previous pilot sessions and cancel timers.
	revokedTokens := make([]string, 0, len(r.pilots))
	for _, p := range r.pilots {
		r.cancelDisconnectTimerLocked(p)
		if p.token != "" {
			revokedTokens = append(revokedTokens, p.token)
		}
	}
	clearedIntents := r.clearAllIntentsLocked()

	r.tokenIndex = make(map[string]*pilotRecord)
	r.transferTokens = make(map[string]string)
	r.socketOwner = make(map[string]string)
	r.undoStack = nil
	r.undoBlockedByLaunchRoll = false

	r.loadedTrack = decoded.Track
	r.settings = fromEngineSettings(decoded.Race.Settings)
	r.race = decoded.Race.Clone()

	// Reconstruct pilots from saved cars with all seats unclaimed (tokens are never persisted).
	r.pilots = make([]*pilotRecord, 0, len(decoded.Race.Cars))
	for _, c := range decoded.Race.Cars {
		r.pilots = append(r.pilots, &pilotRecord{
			id:          c.PilotID,
			name:        c.Name,
			color:       c.Color,
			token:       "",
			connected:   false,
			seatClaimed: false,
			sockets:     make(map[string]struct{}),
		})
		if strings.HasPrefix(c.PilotID, "pilot-") {
			if n, err := strconv.ParseUint(strings.TrimPrefix(c.PilotID, "pilot-"), 10, 64); err == nil && n >= r.nextPilotNum {
				r.nextPilotNum = n
			}
		}
	}

	// Restore read-only race event log from save file.
	r.raceEventLog = make([]Event, 0, len(decoded.Save.Events))
	for _, rawEv := range decoded.Save.Events {
		var ev Event
		if err := json.Unmarshal(rawEv, &ev); err == nil && ev.Type != "" {
			r.raceEventLog = append(r.raceEventLog, ev)
		}
	}

	if decoded.Race.Phase == engine.PhaseFinished {
		r.phase = PhaseFinished
		r.pausedFromPhase = ""
	} else {
		r.phase = PhaseSeatClaim
		if decoded.Race.Subphase != engine.SubphaseNone {
			r.pausedFromPhase = PhaseStarting
		} else {
			r.pausedFromPhase = PhaseRacing
		}
		r.race.Phase = engine.PhasePaused
	}

	r.seq++
	events := []Event{{
		Type:      "save_loaded",
		Phase:     r.phase,
		TrackID:   r.loadedTrack.Def.ID,
		TrackName: r.loadedTrack.Def.Name,
	}}
	r.recordTransitionLocked(events)
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	asStore, asBytes, asClear := r.prepareAutosaveLocked()
	r.mu.Unlock()

	r.flushAutosave(asStore, asBytes, asClear)

	if len(revokedTokens) > 0 {
		msg := "Um Arquivo de Partida foi carregado pelo Anfitrião. Reivindique seu carro na Retomada de Assentos."
		if snap.Phase == PhaseFinished {
			msg = "Uma corrida encerrada foi carregada pelo Anfitrião em modo somente leitura."
		}
		dispatch(subs, Notification{
			SessionInvalidated: &SessionInvalidatedNotification{
				Tokens:  revokedTokens,
				Code:    "SAVE_LOADED",
				Message: msg,
			},
		})
	}
	for _, intentEvt := range clearedIntents {
		ie := intentEvt
		dispatch(subs, Notification{Intent: &ie})
	}
	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: events,
		},
	})

	return SaveLoadResult{
		Room:      snap,
		Integrity: decoded.Integrity,
	}
}

// ClaimSeat lets a Piloto claim an unclaimed active car during PhaseSeatClaim (Retomada de Assentos).
// Finished and abandoned cars are informative only and cannot be claimed.
func (r *Room) ClaimSeat(pilotID string) (JoinResult, error) {
	pilotID = strings.TrimSpace(pilotID)
	if pilotID == "" {
		return JoinResult{}, newDomainError(http.StatusBadRequest, "INVALID_REQUEST", "Informe o identificador do Piloto para reivindicar o assento.")
	}
	newToken, err := randomHexToken(32)
	if err != nil {
		return JoinResult{}, newDomainError(http.StatusInternalServerError, "INTERNAL_ERROR", "Não foi possível gerar o token de sessão do Piloto.")
	}

	r.mu.Lock()
	if r.phase != PhaseSeatClaim || r.race == nil {
		r.mu.Unlock()
		return JoinResult{}, newDomainError(http.StatusConflict, "NOT_IN_SEAT_CLAIM", "A Sala não está em Retomada de Assentos no momento.")
	}

	var p *pilotRecord
	for _, cand := range r.pilots {
		if cand.id == pilotID {
			p = cand
			break
		}
	}
	car := r.race.CarByPilotID(pilotID)
	if p == nil || car == nil {
		r.mu.Unlock()
		return JoinResult{}, newDomainError(http.StatusNotFound, "PILOT_NOT_FOUND", "Piloto não encontrado nesta partida salva.")
	}
	if car.Status == engine.CarStatusFinished || car.Status == engine.CarStatusAbandoned {
		r.mu.Unlock()
		return JoinResult{}, newDomainError(http.StatusConflict, "SEAT_NOT_ACTIVE", "Carros finalizados ou em Abandono são apenas informativos e não precisam ser reivindicados.")
	}
	if p.seatClaimed {
		r.mu.Unlock()
		return JoinResult{}, newDomainError(http.StatusConflict, "SEAT_ALREADY_CLAIMED", "Este assento já foi reivindicado por outro aparelho.")
	}

	if p.token != "" {
		delete(r.tokenIndex, p.token)
	}
	p.token = newToken
	p.seatClaimed = true
	r.tokenIndex[newToken] = p

	r.seq++
	events := []Event{{Type: "seat_claimed", PilotID: p.id}}
	r.recordTransitionLocked(events)
	summary := p.summary()
	snap := r.snapshotLocked()
	subs := r.copySubsLocked()
	r.mu.Unlock()

	dispatch(subs, Notification{
		StateUpdate: &StateUpdateNotification{
			Seq:    snap.Seq,
			Room:   snap,
			Events: events,
		},
	})

	return JoinResult{
		PilotID: summary.ID,
		Token:   newToken,
		Pilot:   summary,
	}, nil
}

func wrapSaveError(err error) error {
	var verrs *save.ValidationErrors
	if errors.As(err, &verrs) && len(verrs.Errors) > 0 {
		status := http.StatusBadRequest
		code := "INVALID_SAVE_FILE"
		if verrs.Errors[0].Code == "SAVE_TOO_LARGE" {
			status = http.StatusRequestEntityTooLarge
			code = "SAVE_TOO_LARGE"
		}
		return &DomainError{
			HTTPStatus: status,
			Code:       code,
			Message:    verrs.Error(),
			Details:    map[string]any{"errors": verrs.Errors},
		}
	}
	return newDomainError(http.StatusBadRequest, "INVALID_SAVE_FILE", fmt.Sprintf("Arquivo de Partida inválido: %v", err))
}
