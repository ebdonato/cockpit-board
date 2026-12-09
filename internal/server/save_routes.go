package server

import (
	"fmt"
	"io"
	"net/http"

	"github.com/ebdonato/cockpit-board/internal/save"
)

type sessionClaimRequest struct {
	PilotID string `json:"pilotId"`
}

func (s *Server) handleSessionClaim(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	var req sessionClaimRequest
	if err := decodeStrictJSON(r.Body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Corpo JSON inválido ao reivindicar assento.", nil)
		return
	}
	res, err := s.room.ClaimSeat(req.PilotID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleHostSaveExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	data, filename, err := s.room.ExportSave()
	if err != nil {
		writeDomainError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleHostSaveLoad(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	expectedSeq, ok := parseOptionalExpectedSeqQuery(w, r)
	if !ok || !s.checkOptionalExpectedSeq(w, expectedSeq) {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, save.MaxFileSizeBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "READ_ERROR", "Não foi possível ler o Arquivo de Partida enviado.", nil)
		return
	}
	if len(raw) > save.MaxFileSizeBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "SAVE_TOO_LARGE", "O Arquivo de Partida excede o limite máximo permitido de 2 MB.", nil)
		return
	}
	res, err := s.room.LoadSave(raw)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleHostAutosave(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.room.AutosaveStatus())
	case http.MethodDelete:
		expectedSeq, ok := parseOptionalExpectedSeqBody(w, r)
		if !ok || !s.checkOptionalExpectedSeq(w, expectedSeq) {
			return
		}
		st, err := s.room.DiscardAutosave()
		if err != nil {
			writeDomainError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, st)
	default:
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
	}
}

func (s *Server) handleHostAutosaveResume(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	expectedSeq, ok := parseOptionalExpectedSeqBody(w, r)
	if !ok || !s.checkOptionalExpectedSeq(w, expectedSeq) {
		return
	}
	res, err := s.room.ResumeAutosave()
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
