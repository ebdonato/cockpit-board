package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/ebdonato/cockpit-board/internal/uipkg"
)

type hostUIsListResponse struct {
	Slots        uipkg.ActiveSlots             `json:"slots"`
	Packs        []uipkg.PackSummary           `json:"packs"`
	InvalidPacks []uipkg.InvalidPackDiagnostic `json:"invalidPacks"`
}

type hostUISelectRequest struct {
	Board      *string `json:"board"`
	Controller *string `json:"controller"`
}

type hostUISelectResponse struct {
	Slots uipkg.ActiveSlots `json:"slots"`
}

type wsUIChangedFrame struct {
	Type  string            `json:"type"`
	Slots uipkg.ActiveSlots `json:"slots"`
}

func (s *Server) handleHostUIsList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	s.uiManager.Discover()
	packs, invalid := s.uiManager.List()
	if packs == nil {
		packs = []uipkg.PackSummary{}
	}
	if invalid == nil {
		invalid = []uipkg.InvalidPackDiagnostic{}
	}
	writeJSON(w, http.StatusOK, hostUIsListResponse{
		Slots:        s.uiManager.ActiveSlots(),
		Packs:        packs,
		InvalidPacks: invalid,
	})
}

func (s *Server) handleHostUIsSelect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	var req hostUISelectRequest
	if err := decodeStrictJSON(r.Body, &req); err != nil {
		msg := "Corpo JSON inválido ao selecionar pacote de interface. Apenas os slots \"board\" e \"controller\" podem ser alterados; /host é sempre oficial."
		writeError(w, http.StatusBadRequest, "INVALID_JSON", msg, nil)
		return
	}
	if req.Board == nil && req.Controller == nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "Informe ao menos um slot (\"board\" ou \"controller\") para alterar a interface.", nil)
		return
	}

	// Ensure newly added local packs are visible before selection.
	s.uiManager.Discover()

	slots, err := s.uiManager.Select(req.Board, req.Controller)
	if err != nil {
		switch {
		case errors.Is(err, uipkg.ErrPackNotFound):
			writeError(w, http.StatusNotFound, "UI_PACK_NOT_FOUND", "Pacote de interface não encontrado na pasta uis/.", nil)
		case errors.Is(err, uipkg.ErrSlotNotSupported):
			writeError(w, http.StatusBadRequest, "UI_SLOT_NOT_SUPPORTED", "O pacote de interface escolhido não declara suporte ao slot solicitado.", nil)
		default:
			writeError(w, http.StatusBadRequest, "INVALID_UI_SELECTION", err.Error(), nil)
		}
		return
	}

	s.broadcastUIChanged(slots)
	writeJSON(w, http.StatusOK, hostUISelectResponse{Slots: slots})
}

func (s *Server) broadcastUIChanged(slots uipkg.ActiveSlots) {
	raw, err := json.Marshal(wsUIChangedFrame{
		Type:  "ui_changed",
		Slots: slots,
	})
	if err != nil {
		return
	}
	s.clientsMu.RLock()
	clients := make([]*wsClient, 0, len(s.clients))
	for c := range s.clients {
		clients = append(clients, c)
	}
	s.clientsMu.RUnlock()

	for _, c := range clients {
		c.enqueue(raw)
	}
}

func (s *Server) handleUIPackStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	if hasRawTraversal(r) {
		writeError(w, http.StatusForbidden, "PATH_TRAVERSAL_BLOCKED", "Acesso fora da pasta do pacote de interface bloqueado.", nil)
		return
	}
	packID := strings.TrimSpace(r.PathValue("id"))
	relPath := r.PathValue("path")
	if packID == "" || packID == uipkg.OfficialID {
		http.NotFound(w, r)
		return
	}

	resolved, err := s.uiManager.ResolvePackFile(packID, relPath)
	if err != nil {
		if errors.Is(err, uipkg.ErrPathTraversal) {
			writeError(w, http.StatusForbidden, "PATH_TRAVERSAL_BLOCKED", "Acesso fora da pasta do pacote de interface bloqueado.", nil)
			return
		}
		http.NotFound(w, r)
		return
	}
	serveLocalFile(w, r, resolved, false)
}

func serveLocalFile(w http.ResponseWriter, r *http.Request, filePath string, noStore bool) bool {
	info, err := os.Stat(filePath)
	if err != nil || info.IsDir() || !info.Mode().IsRegular() {
		return false
	}
	if noStore {
		w.Header().Set("Cache-Control", "no-store")
	}
	http.ServeFile(w, r, filePath)
	return true
}

func hasRawTraversal(r *http.Request) bool {
	raw := strings.ToLower(r.URL.EscapedPath())
	if strings.Contains(raw, "%2e%2e") || strings.Contains(raw, "%5c") || strings.Contains(raw, "\\") || strings.Contains(raw, "%00") {
		return true
	}
	for _, seg := range strings.Split(r.URL.Path, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}
