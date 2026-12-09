package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/ebdonato/cockpit-board/internal/assets"
	"github.com/ebdonato/cockpit-board/internal/engine"
	"github.com/ebdonato/cockpit-board/internal/room"
	"github.com/ebdonato/cockpit-board/internal/track"
	"github.com/ebdonato/cockpit-board/internal/uipkg"
)

// Config holds runtime metadata and optional embedded filesystem overrides for Server.
type Config struct {
	Version          string
	Port             int
	ActiveIP         string
	LANURLs          []string
	Offline          bool
	Network          NetworkController
	DataDir          string
	EffectiveDataDir string
	OnShutdown       func(reason string)
	TracksDir        string
	TrackCatalog     *track.Catalog
	UIsDir           string
	UIManager        *uipkg.Manager
	WebDistFS        fs.FS
	SchemasFS        fs.FS
}

// Server wires HTTP API routes, WebSocket streaming, schemas, and embedded MPA assets.
type Server struct {
	room         *room.Room
	catalog      *track.Catalog
	uiManager    *uipkg.Manager
	network      NetworkController
	cfg          Config
	mux          *http.ServeMux
	webFS        fs.FS
	schemasFS    fs.FS
	shutdownOnce sync.Once

	clientsMu sync.RWMutex
	clients   map[*wsClient]struct{}
	unsubRoom func()
}

type uiSlots struct {
	Board      string `json:"board"`
	Controller string `json:"controller"`
}

type serverInfoResponse struct {
	App             string   `json:"app"`
	Version         string   `json:"version"`
	ProtocolVersion int      `json:"protocolVersion"`
	LANURLs         []string `json:"lanUrls"`
	PlayURL         string   `json:"playUrl"`
	ActiveIP        string   `json:"activeIp"`
	Port            int      `json:"port"`
	Offline         bool     `json:"offline"`
	IsLoopback      bool     `json:"isLoopback"`
	UISlots         uiSlots  `json:"uiSlots"`
}

type trackResponse struct {
	TrackHash string          `json:"trackHash"`
	Track     json.RawMessage `json:"track"`
}

type joinRequest struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

type sessionTransferRequest struct {
	TransferToken string `json:"transferToken"`
}

type pilotActionRequest struct {
	ExpectedSeq *int               `json:"expectedSeq"`
	Action      engine.ActionInput `json:"action"`
}

type pilotIntentRequest struct {
	ActionID *string `json:"actionId"`
}

// New constructs a Server connected to the provided Room.
func New(r *room.Room, cfg Config) *Server {
	if cfg.Version == "" {
		cfg.Version = "0.1.0"
	}
	if cfg.Port <= 0 {
		cfg.Port = 8080
	}
	if cfg.LANURLs == nil {
		cfg.LANURLs = []string{}
	}
	webFS := cfg.WebDistFS
	if webFS == nil {
		webFS = assets.WebDistFS()
	}
	schemasFS := cfg.SchemasFS
	if schemasFS == nil {
		schemasFS = assets.SchemasV1FS()
	}

	catalog := cfg.TrackCatalog
	if catalog == nil {
		catalog = track.NewCatalog(r.Track(), cfg.TracksDir)
		catalog.Discover()
	}

	uiManager := cfg.UIManager
	if uiManager == nil {
		uiManager = uipkg.NewManager(cfg.UIsDir)
		uiManager.Discover()
	}

	netCtrl := cfg.Network
	if netCtrl == nil {
		netCtrl = newStaticNetworkController(cfg)
	}

	s := &Server{
		room:      r,
		catalog:   catalog,
		uiManager: uiManager,
		network:   netCtrl,
		cfg:       cfg,
		mux:       http.NewServeMux(),
		webFS:     webFS,
		schemasFS: schemasFS,
		clients:   make(map[*wsClient]struct{}),
	}
	s.registerRoutes()
	s.unsubRoom = r.Subscribe(s.handleRoomNotification)
	return s
}

// Handler returns the root http.Handler for the server.
func (s *Server) Handler() http.Handler {
	return s.mux
}

// Close detaches Room subscriptions and closes active WebSocket clients.
func (s *Server) Close() {
	if s.unsubRoom != nil {
		s.unsubRoom()
	}
	s.clientsMu.Lock()
	for c := range s.clients {
		c.close()
	}
	s.clients = make(map[*wsClient]struct{})
	s.clientsMu.Unlock()
}

func (s *Server) registerRoutes() {
	// Schemas (CORS open)
	s.mux.HandleFunc("/schemas/v1/{name}", withOpenCORS(s.handleSchema))

	// Public API routes (CORS open)
	s.mux.HandleFunc("/api/v1/info", withOpenCORS(s.handleInfo))
	s.mux.HandleFunc("/api/v1/room", withOpenCORS(s.handleRoom))
	s.mux.HandleFunc("/api/v1/track", withOpenCORS(s.handleTrack))
	s.mux.HandleFunc("/api/v1/events", withOpenCORS(s.handleEvents))

	// Pilot session, profile, intent & action routes (CORS open, Bearer auth)
	s.mux.HandleFunc("/api/v1/session/join", withOpenCORS(s.handleSessionJoin))
	s.mux.HandleFunc("/api/v1/session/claim", withOpenCORS(s.handleSessionClaim))
	s.mux.HandleFunc("/api/v1/session/transfer", withOpenCORS(s.handleSessionTransfer))
	s.mux.HandleFunc("/api/v1/session", withOpenCORS(s.handleSessionDelete))
	s.mux.HandleFunc("/api/v1/pilot/profile", withOpenCORS(s.handlePilotProfile))
	s.mux.HandleFunc("/api/v1/pilot/intent", withOpenCORS(s.handlePilotIntent))
	s.mux.HandleFunc("/api/v1/pilot/action", withOpenCORS(s.handlePilotAction))

	// Host routes (strict loopback + Host + Origin guard, NO permissive CORS)
	s.mux.HandleFunc("/api/v1/host/status", withHostGuard(s.handleHostStatus))
	s.mux.HandleFunc("/api/v1/host/settings", withHostGuard(s.handleHostSettings))
	s.mux.HandleFunc("/api/v1/host/start", withHostGuard(s.handleHostStart))
	s.mux.HandleFunc("/api/v1/host/pause", withHostGuard(s.handleHostPause))
	s.mux.HandleFunc("/api/v1/host/resume", withHostGuard(s.handleHostResume))
	s.mux.HandleFunc("/api/v1/host/undo", withHostGuard(s.handleHostUndo))
	s.mux.HandleFunc("/api/v1/host/finish-early", withHostGuard(s.handleHostFinishEarly))
	s.mux.HandleFunc("/api/v1/host/cancel", withHostGuard(s.handleHostCancel))
	s.mux.HandleFunc("/api/v1/host/new-race", withHostGuard(s.handleHostNewRace))
	s.mux.HandleFunc("/api/v1/host/reset", withHostGuard(s.handleHostReset))
	s.mux.HandleFunc("/api/v1/host/pilots/{pilotId}", withHostGuard(s.handleHostPilotDelete))
	s.mux.HandleFunc("/api/v1/host/pilots/{pilotId}/transfer", withHostGuard(s.handleHostPilotTransfer))
	s.mux.HandleFunc("/api/v1/host/pilots/{pilotId}/abandon", withHostGuard(s.handleHostPilotAbandon))
	s.mux.HandleFunc("/api/v1/host/tracks", withHostGuard(s.handleHostTracksList))
	s.mux.HandleFunc("/api/v1/host/tracks/select", withHostGuard(s.handleHostTracksSelect))
	s.mux.HandleFunc("/api/v1/host/tracks/upload", withHostGuard(s.handleHostTracksUpload))
	s.mux.HandleFunc("/api/v1/host/uis", withHostGuard(s.handleHostUIsList))
	s.mux.HandleFunc("/api/v1/host/uis/select", withHostGuard(s.handleHostUIsSelect))
	s.mux.HandleFunc("/api/v1/host/network", withHostGuard(s.handleHostNetworkGet))
	s.mux.HandleFunc("/api/v1/host/network/refresh", withHostGuard(s.handleHostNetworkRefresh))
	s.mux.HandleFunc("/api/v1/host/network/select", withHostGuard(s.handleHostNetworkSelect))
	s.mux.HandleFunc("/api/v1/host/shutdown", withHostGuard(s.handleHostShutdown))
	s.mux.HandleFunc("/api/v1/host/save/export", withHostGuard(s.handleHostSaveExport))
	s.mux.HandleFunc("/api/v1/host/save/load", withHostGuard(s.handleHostSaveLoad))
	s.mux.HandleFunc("/api/v1/host/autosave", withHostGuard(s.handleHostAutosave))
	s.mux.HandleFunc("/api/v1/host/autosave/resume", withHostGuard(s.handleHostAutosaveResume))

	// WebSocket endpoint
	s.mux.HandleFunc("/ws/v1", s.handleWS)

	// Strictly confined static assets for local UI packs
	s.mux.HandleFunc("/uis/{id}/{path...}", s.handleUIPackStatic)

	// Embedded MPA static frontend routes (with dynamic board/controller slot routing)
	s.mux.HandleFunc("/", s.handleWeb)
}

func (s *Server) handleSchema(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	name := path.Base(r.PathValue("name"))
	if !strings.HasSuffix(name, ".schema.json") {
		writeError(w, http.StatusNotFound, "SCHEMA_NOT_FOUND", "Contrato JSON Schema não encontrado.", nil)
		return
	}
	data, err := fs.ReadFile(s.schemasFS, name)
	if err != nil {
		writeError(w, http.StatusNotFound, "SCHEMA_NOT_FOUND", "Contrato JSON Schema não encontrado.", nil)
		return
	}
	w.Header().Set("Content-Type", "application/schema+json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) playURL() string {
	return s.currentNetworkState().PlayURL
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	netState := s.currentNetworkState()
	isLoopback := isLoopbackRemoteAddr(r.RemoteAddr) && isAllowedLoopbackHost(r.Host)

	activeSlots := s.uiManager.ActiveSlots()
	writeJSON(w, http.StatusOK, serverInfoResponse{
		App:             "cockpit-digital",
		Version:         s.cfg.Version,
		ProtocolVersion: room.ProtocolVersion,
		LANURLs:         netState.LANURLs,
		PlayURL:         netState.PlayURL,
		ActiveIP:        netState.ActiveIP,
		Port:            netState.Port,
		Offline:         netState.Offline,
		IsLoopback:      isLoopback,
		UISlots: uiSlots{
			Board:      activeSlots.Board,
			Controller: activeSlots.Controller,
		},
	})
}

func (s *Server) handleRoom(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	writeJSON(w, http.StatusOK, s.room.Snapshot())
}

func (s *Server) handleTrack(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	lt := s.room.Track()
	if lt == nil {
		writeError(w, http.StatusNotFound, "TRACK_NOT_FOUND", "Nenhuma Pista carregada na Sala.", nil)
		return
	}
	writeJSON(w, http.StatusOK, trackResponse{
		TrackHash: lt.Hash,
		Track:     lt.RawJSON,
	})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	sinceSeq := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("sinceSeq")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "INVALID_QUERY", "O parâmetro sinceSeq deve ser um inteiro maior ou igual a zero.", nil)
			return
		}
		sinceSeq = n
	}
	writeJSON(w, http.StatusOK, s.room.EventsSince(sinceSeq))
}

func (s *Server) handleSessionJoin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	var req joinRequest
	if err := decodeStrictJSON(r.Body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Corpo JSON inválido ao entrar na Sala.", nil)
		return
	}
	res, err := s.room.JoinPilot(req.Name, req.Color)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *Server) handleSessionTransfer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	var req sessionTransferRequest
	if err := decodeStrictJSON(r.Body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Corpo JSON inválido ao reivindicar transferência de aparelho.", nil)
		return
	}
	res, err := s.room.ClaimTransfer(req.TransferToken)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePilotProfile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	token := extractBearerToken(r)
	if token == "" {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Cabeçalho Authorization: Bearer <token> obrigatório.", nil)
		return
	}
	var patch room.ProfilePatch
	if err := decodeStrictJSON(r.Body, &patch); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Corpo JSON inválido ao atualizar perfil do Piloto.", nil)
		return
	}
	summary, err := s.room.UpdatePilotProfile(token, patch)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleSessionDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	token := extractBearerToken(r)
	if token == "" {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Cabeçalho Authorization: Bearer <token> obrigatório.", nil)
		return
	}
	if err := s.room.LeavePilot(token); err != nil {
		writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type optionalExpectedSeqBody struct {
	ExpectedSeq *int `json:"expectedSeq,omitempty"`
}

type hostSettingsRequest struct {
	room.SettingsPatch
	ExpectedSeq *int `json:"expectedSeq,omitempty"`
}

func parseOptionalExpectedSeqBody(w http.ResponseWriter, r *http.Request) (*int, bool) {
	if r.Body == nil {
		return nil, true
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 4096))
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Não foi possível ler o corpo da requisição.", nil)
		return nil, false
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, true
	}
	var body optionalExpectedSeqBody
	if err := decodeStrictJSON(strings.NewReader(string(raw)), &body); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Corpo JSON inválido no comando do Anfitrião.", nil)
		return nil, false
	}
	if body.ExpectedSeq != nil && *body.ExpectedSeq < 0 {
		writeError(w, http.StatusBadRequest, "INVALID_EXPECTED_SEQ", "O campo expectedSeq deve ser um inteiro maior ou igual a zero.", nil)
		return nil, false
	}
	return body.ExpectedSeq, true
}

func parseOptionalExpectedSeqQuery(w http.ResponseWriter, r *http.Request) (*int, bool) {
	q := strings.TrimSpace(r.URL.Query().Get("expectedSeq"))
	if q == "" {
		return nil, true
	}
	n, err := strconv.Atoi(q)
	if err != nil || n < 0 {
		writeError(w, http.StatusBadRequest, "INVALID_EXPECTED_SEQ", "O parâmetro expectedSeq deve ser um inteiro maior ou igual a zero.", nil)
		return nil, false
	}
	return &n, true
}

func (s *Server) checkOptionalExpectedSeq(w http.ResponseWriter, expectedSeq *int) bool {
	if expectedSeq == nil {
		return true
	}
	if *expectedSeq < 0 {
		writeError(w, http.StatusBadRequest, "INVALID_EXPECTED_SEQ", "O campo expectedSeq deve ser um inteiro maior ou igual a zero.", nil)
		return false
	}
	if err := s.room.ValidateExpectedSeq(expectedSeq); err != nil {
		writeDomainError(w, err)
		return false
	}
	return true
}

func (s *Server) handleHostSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	var req hostSettingsRequest
	if err := decodeStrictJSON(r.Body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Corpo JSON inválido ao alterar configurações da Sala.", nil)
		return
	}
	if !s.checkOptionalExpectedSeq(w, req.ExpectedSeq) {
		return
	}
	updated, err := s.room.UpdateSettings(req.SettingsPatch)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleHostPilotDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	expectedSeq, ok := parseOptionalExpectedSeqBody(w, r)
	if !ok || !s.checkOptionalExpectedSeq(w, expectedSeq) {
		return
	}
	pilotID := r.PathValue("pilotId")
	if err := s.room.RemovePilot(pilotID); err != nil {
		writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleHostPilotTransfer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	expectedSeq, ok := parseOptionalExpectedSeqBody(w, r)
	if !ok || !s.checkOptionalExpectedSeq(w, expectedSeq) {
		return
	}
	pilotID := r.PathValue("pilotId")
	res, err := s.room.CreateTransferToken(pilotID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	res.URL = s.playURL() + "?transfer=" + res.TransferToken
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleHostPilotAbandon(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	expectedSeq, ok := parseOptionalExpectedSeqBody(w, r)
	if !ok || !s.checkOptionalExpectedSeq(w, expectedSeq) {
		return
	}
	pilotID := r.PathValue("pilotId")
	res, err := s.room.AbandonPilot(pilotID)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleHostFinishEarly(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	expectedSeq, ok := parseOptionalExpectedSeqBody(w, r)
	if !ok || !s.checkOptionalExpectedSeq(w, expectedSeq) {
		return
	}
	res, err := s.room.FinishRaceEarly()
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleHostCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	expectedSeq, ok := parseOptionalExpectedSeqBody(w, r)
	if !ok || !s.checkOptionalExpectedSeq(w, expectedSeq) {
		return
	}
	res, err := s.room.CancelRace()
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleHostNewRace(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	expectedSeq, ok := parseOptionalExpectedSeqBody(w, r)
	if !ok || !s.checkOptionalExpectedSeq(w, expectedSeq) {
		return
	}
	res, err := s.room.NewRaceSameGroup()
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleHostReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	expectedSeq, ok := parseOptionalExpectedSeqBody(w, r)
	if !ok || !s.checkOptionalExpectedSeq(w, expectedSeq) {
		return
	}
	res, err := s.room.ResetRoom()
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleHostStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	expectedSeq, ok := parseOptionalExpectedSeqBody(w, r)
	if !ok || !s.checkOptionalExpectedSeq(w, expectedSeq) {
		return
	}
	snap, err := s.room.StartRace()
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleHostPause(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	expectedSeq, ok := parseOptionalExpectedSeqBody(w, r)
	if !ok || !s.checkOptionalExpectedSeq(w, expectedSeq) {
		return
	}
	snap, err := s.room.PauseRace()
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleHostStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	writeJSON(w, http.StatusOK, s.room.HostExtras())
}

func (s *Server) handleHostUndo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	expectedSeq, ok := parseOptionalExpectedSeqBody(w, r)
	if !ok || !s.checkOptionalExpectedSeq(w, expectedSeq) {
		return
	}
	res, err := s.room.Undo()
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleHostResume(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	expectedSeq, ok := parseOptionalExpectedSeqBody(w, r)
	if !ok || !s.checkOptionalExpectedSeq(w, expectedSeq) {
		return
	}
	snap, err := s.room.ResumeRace()
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handlePilotIntent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	token := extractBearerToken(r)
	if token == "" {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Cabeçalho Authorization: Bearer <token> obrigatório.", nil)
		return
	}
	var req pilotIntentRequest
	if err := decodeStrictJSON(r.Body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Corpo JSON inválido ao atualizar intenção do Piloto.", nil)
		return
	}
	if _, err := s.room.SetPilotIntent(token, req.ActionID); err != nil {
		writeDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePilotAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	token := extractBearerToken(r)
	if token == "" {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Cabeçalho Authorization: Bearer <token> obrigatório.", nil)
		return
	}
	var req pilotActionRequest
	if err := decodeStrictJSON(r.Body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Corpo JSON inválido ao enviar comando do Piloto.", nil)
		return
	}
	if req.ExpectedSeq == nil || *req.ExpectedSeq < 0 {
		writeError(w, http.StatusBadRequest, "MISSING_EXPECTED_SEQ", "O campo expectedSeq é obrigatório em comandos de Piloto.", nil)
		return
	}
	res, err := s.room.ExecutePilotAction(token, *req.ExpectedSeq, req.Action)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

var officialIconContentTypes = map[string]string{
	"/favicon.svg":          "image/svg+xml",
	"/favicon.ico":          "image/x-icon",
	"/apple-touch-icon.png": "image/png",
}

var mpaEntrypoints = map[string]string{
	"/":        "index.html",
	"/play":    "play.html",
	"/play/":   "play.html",
	"/host":    "host.html",
	"/host/":   "host.html",
	"/about":   "about.html",
	"/about/":  "about.html",
	"/guide":   "guide.html",
	"/guide/":  "guide.html",
	"/create":  "create.html",
	"/create/": "create.html",
}

func (s *Server) handleWeb(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Rota da API não encontrada.", nil)
		return
	}
	if hasRawTraversal(r) {
		writeError(w, http.StatusForbidden, "PATH_TRAVERSAL_BLOCKED", "Acesso fora do diretório permitido bloqueado.", nil)
		return
	}

	// Official shared favicons (always available from embedded single-source icons)
	if ct, ok := officialIconContentTypes[r.URL.Path]; ok {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if data, err := fs.ReadFile(assets.WebIconsFS(), name); err == nil {
			w.Header().Set("Content-Type", ct)
			w.Header().Set("Cache-Control", "public, max-age=3600")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
			return
		}
	}

	// Replaceable board slot (/) with safe fallback to official built-in HTML
	if r.URL.Path == "/" {
		if entryPath, _, ok := s.uiManager.ResolveSlotEntry(uipkg.SlotBoard); ok {
			if serveLocalFile(w, r, entryPath, true) {
				return
			}
		}
		s.serveOfficialHTML(w, "index.html", true)
		return
	}

	// Replaceable controller slot (/play, /play/) with safe fallback to official built-in HTML
	if r.URL.Path == "/play" || r.URL.Path == "/play/" {
		if entryPath, _, ok := s.uiManager.ResolveSlotEntry(uipkg.SlotController); ok {
			if serveLocalFile(w, r, entryPath, true) {
				return
			}
		}
		s.serveOfficialHTML(w, "play.html", true)
		return
	}

	// Relative assets under /play/... for active custom controller pack
	if strings.HasPrefix(r.URL.Path, "/play/") {
		rel := strings.TrimPrefix(r.URL.Path, "/play/")
		if resolved, err := s.uiManager.ResolveSlotAsset(uipkg.SlotController, rel); err == nil {
			if serveLocalFile(w, r, resolved, false) {
				return
			}
		} else if errors.Is(err, uipkg.ErrPathTraversal) {
			writeError(w, http.StatusForbidden, "PATH_TRAVERSAL_BLOCKED", "Acesso fora da pasta do pacote de interface bloqueado.", nil)
			return
		}
		http.NotFound(w, r)
		return
	}

	// Always-official MPA entrypoints (/host, /about, /guide, /create) — NEVER replaceable by local packs!
	if target, ok := mpaEntrypoints[r.URL.Path]; ok {
		if r.URL.Path == "/host" || r.URL.Path == "/host/" {
			if status, code, msg, ok := validateHostAccess(r); !ok {
				writeError(w, status, code, msg, nil)
				return
			}
		}
		s.serveOfficialHTML(w, target, false)
		return
	}

	// Serve official embedded static assets FIRST so /host, /about, /guide, /create bundles can NEVER be shadowed.
	cleanPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if cleanPath == "host" || cleanPath == "host.html" || strings.HasPrefix(cleanPath, "host/") || (strings.HasPrefix(cleanPath, "host") && strings.HasSuffix(cleanPath, ".html")) {
		if status, code, msg, ok := validateHostAccess(r); !ok {
			writeError(w, status, code, msg, nil)
			return
		}
	}
	if cleanPath != "" && cleanPath != "." {
		if f, err := s.webFS.Open(cleanPath); err == nil {
			_ = f.Close()
			http.FileServer(http.FS(s.webFS)).ServeHTTP(w, r)
			return
		}

		// Try confined assets for active custom board pack, then active custom controller pack.
		for _, slot := range []uipkg.SlotName{uipkg.SlotBoard, uipkg.SlotController} {
			resolved, err := s.uiManager.ResolveSlotAsset(slot, cleanPath)
			if err == nil {
				if serveLocalFile(w, r, resolved, false) {
					return
				}
			} else if errors.Is(err, uipkg.ErrPathTraversal) {
				writeError(w, http.StatusForbidden, "PATH_TRAVERSAL_BLOCKED", "Acesso fora da pasta do pacote de interface bloqueado.", nil)
				return
			}
		}
	}

	http.NotFound(w, r)
}

func (s *Server) serveOfficialHTML(w http.ResponseWriter, target string, noStore bool) {
	if noStore {
		w.Header().Set("Cache-Control", "no-store")
	}
	if data, err := fs.ReadFile(s.webFS, target); err == nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, "<!doctype html><html lang=\"pt-BR\"><head><meta charset=\"utf-8\"><link rel=\"icon\" type=\"image/svg+xml\" href=\"/favicon.svg\" /><link rel=\"icon\" type=\"image/x-icon\" href=\"/favicon.ico\" sizes=\"any\" /><title>Cockpit Digital</title></head><body><h1>Cockpit Digital</h1><p>Interface web ainda não compilada. Execute <code>bun run build</code> em <code>web/</code> antes de compilar o executável Go.</p></body></html>")
}

func decodeStrictJSON(body io.Reader, dst any) error {
	dec := json.NewDecoder(io.LimitReader(body, 64*1024))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("trailing JSON data")
	}
	return nil
}
