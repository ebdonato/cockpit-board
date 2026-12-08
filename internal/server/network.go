package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// DefaultShutdownMessage is the canonical PT-BR message sent to all screens during graceful shutdown.
const DefaultShutdownMessage = "O Anfitrião encerrou o Cockpit Digital."

// NetworkCandidate describes a detected private IPv4 candidate for LAN QR selection.
type NetworkCandidate struct {
	IP            string `json:"ip"`
	InterfaceName string `json:"interfaceName"`
	Kind          string `json:"kind"` // "lan" | "vpn" | "virtual"
	Score         int    `json:"score"`
	Recommended   bool   `json:"recommended"`
}

// NetworkState holds live LAN IPv4 selection, offline state, and VPN/lost-IP diagnostics.
type NetworkState struct {
	ActiveIP       string             `json:"activeIp"`
	PlayURL        string             `json:"playUrl"`
	LocalPlayURL   string             `json:"localPlayUrl"`
	LANURLs        []string           `json:"lanUrls"`
	Port           int                `json:"port"`
	Offline        bool               `json:"offline"`
	ManualOverride bool               `json:"manualOverride"`
	IPLost         bool               `json:"ipLost"`
	IPLostWarning  string             `json:"ipLostWarning,omitempty"`
	VPNDetected    bool               `json:"vpnDetected"`
	VPNInterfaces  []string           `json:"vpnInterfaces"`
	VPNWarning     string             `json:"vpnWarning,omitempty"`
	Candidates     []NetworkCandidate `json:"candidates"`
}

// NetworkController is the injectable seam for live LAN discovery and IP selection.
type NetworkController interface {
	Status() NetworkState
	Refresh() (NetworkState, bool)
	SelectIP(ip string) (NetworkState, error)
}

// HostNetworkResponse is returned by GET/POST /api/v1/host/network*.
type HostNetworkResponse struct {
	ActiveIP         string             `json:"activeIp"`
	PlayURL          string             `json:"playUrl"`
	LocalPlayURL     string             `json:"localPlayUrl"`
	LANURLs          []string           `json:"lanUrls"`
	Port             int                `json:"port"`
	Offline          bool               `json:"offline"`
	ManualOverride   bool               `json:"manualOverride"`
	IPLost           bool               `json:"ipLost"`
	IPLostWarning    string             `json:"ipLostWarning,omitempty"`
	VPNDetected      bool               `json:"vpnDetected"`
	VPNInterfaces    []string           `json:"vpnInterfaces"`
	VPNWarning       string             `json:"vpnWarning,omitempty"`
	Candidates       []NetworkCandidate `json:"candidates"`
	DataDir          string             `json:"dataDir,omitempty"`
	EffectiveDataDir string             `json:"effectiveDataDir,omitempty"`
	UsingFallbackDir bool               `json:"usingFallbackDir"`
	StorageDegraded  bool               `json:"storageDegraded"`
	StorageWarning   string             `json:"storageWarning,omitempty"`
}

type hostNetworkSelectRequest struct {
	IP   string `json:"ip"`
	Auto bool   `json:"auto"`
}

type hostShutdownResponse struct {
	ShuttingDown bool   `json:"shuttingDown"`
	Message      string `json:"message"`
}

type wsNetworkChangedFrame struct {
	Type     string   `json:"type"`
	ActiveIP string   `json:"activeIp"`
	PlayURL  string   `json:"playUrl"`
	LANURLs  []string `json:"lanUrls"`
	Offline  bool     `json:"offline"`
}

type staticNetworkController struct {
	state NetworkState
}

func newStaticNetworkController(cfg Config) *staticNetworkController {
	lanURLs := append([]string{}, cfg.LANURLs...)
	if lanURLs == nil {
		lanURLs = []string{}
	}
	localPlay := fmt.Sprintf("http://localhost:%d/play", cfg.Port)
	playURL := localPlay
	if !cfg.Offline && len(lanURLs) > 0 {
		playURL = strings.TrimRight(lanURLs[0], "/") + "/play"
	} else if !cfg.Offline && strings.TrimSpace(cfg.ActiveIP) != "" {
		playURL = fmt.Sprintf("http://%s:%d/play", strings.TrimSpace(cfg.ActiveIP), cfg.Port)
	}
	var cands []NetworkCandidate
	if strings.TrimSpace(cfg.ActiveIP) != "" {
		cands = append(cands, NetworkCandidate{
			IP:            strings.TrimSpace(cfg.ActiveIP),
			InterfaceName: "LAN",
			Kind:          "lan",
			Score:         100,
			Recommended:   true,
		})
	} else {
		cands = []NetworkCandidate{}
	}
	return &staticNetworkController{
		state: NetworkState{
			ActiveIP:      strings.TrimSpace(cfg.ActiveIP),
			PlayURL:       playURL,
			LocalPlayURL:  localPlay,
			LANURLs:       lanURLs,
			Port:          cfg.Port,
			Offline:       cfg.Offline,
			VPNInterfaces: []string{},
			Candidates:    cands,
		},
	}
}

func (c *staticNetworkController) Status() NetworkState { return c.state }

func (c *staticNetworkController) Refresh() (NetworkState, bool) { return c.state, false }

func (c *staticNetworkController) SelectIP(_ string) (NetworkState, error) {
	return c.state, nil
}

func (s *Server) currentNetworkState() NetworkState {
	st := s.network.Status()
	if st.LANURLs == nil {
		st.LANURLs = []string{}
	}
	if st.VPNInterfaces == nil {
		st.VPNInterfaces = []string{}
	}
	if st.Candidates == nil {
		st.Candidates = []NetworkCandidate{}
	}
	if st.Port <= 0 {
		st.Port = s.cfg.Port
	}
	if st.LocalPlayURL == "" {
		st.LocalPlayURL = fmt.Sprintf("http://localhost:%d/play", st.Port)
	}
	if st.PlayURL == "" {
		if !st.Offline && len(st.LANURLs) > 0 {
			st.PlayURL = strings.TrimRight(st.LANURLs[0], "/") + "/play"
		} else {
			st.PlayURL = st.LocalPlayURL
		}
	}
	return st
}

func (s *Server) buildHostNetworkResponse(st NetworkState) HostNetworkResponse {
	as := s.room.AutosaveStatus()
	effectiveDir := s.cfg.EffectiveDataDir
	if effectiveDir == "" {
		effectiveDir = s.cfg.DataDir
	}
	return HostNetworkResponse{
		ActiveIP:         st.ActiveIP,
		PlayURL:          st.PlayURL,
		LocalPlayURL:     st.LocalPlayURL,
		LANURLs:          st.LANURLs,
		Port:             st.Port,
		Offline:          st.Offline,
		ManualOverride:   st.ManualOverride,
		IPLost:           st.IPLost,
		IPLostWarning:    st.IPLostWarning,
		VPNDetected:      st.VPNDetected,
		VPNInterfaces:    st.VPNInterfaces,
		VPNWarning:       st.VPNWarning,
		Candidates:       st.Candidates,
		DataDir:          s.cfg.DataDir,
		EffectiveDataDir: effectiveDir,
		UsingFallbackDir: as.UsingFallbackDir,
		StorageDegraded:  as.StorageDegraded,
		StorageWarning:   as.StorageWarning,
	}
}

// BroadcastNetworkChanged notifies all connected WebSocket clients (Tabuleiro & /host)
// so the QR code and LAN URL update in real time without restarting the Sala.
func (s *Server) BroadcastNetworkChanged(st NetworkState) {
	if st.LANURLs == nil {
		st.LANURLs = []string{}
	}
	playURL := st.PlayURL
	if playURL == "" {
		playURL = s.playURL()
	}
	raw, err := json.Marshal(wsNetworkChangedFrame{
		Type:     "network_changed",
		ActiveIP: st.ActiveIP,
		PlayURL:  playURL,
		LANURLs:  st.LANURLs,
		Offline:  st.Offline,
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

func (s *Server) handleHostNetworkGet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	st := s.currentNetworkState()
	writeJSON(w, http.StatusOK, s.buildHostNetworkResponse(st))
}

func (s *Server) handleHostNetworkRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	st, changed := s.network.Refresh()
	if st.LANURLs == nil {
		st.LANURLs = []string{}
	}
	if st.VPNInterfaces == nil {
		st.VPNInterfaces = []string{}
	}
	if st.Candidates == nil {
		st.Candidates = []NetworkCandidate{}
	}
	if changed {
		s.BroadcastNetworkChanged(st)
	}
	writeJSON(w, http.StatusOK, s.buildHostNetworkResponse(st))
}

func (s *Server) handleHostNetworkSelect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	var req hostNetworkSelectRequest
	if err := decodeStrictJSON(r.Body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Corpo JSON inválido ao selecionar IP da LAN.", nil)
		return
	}
	target := strings.TrimSpace(req.IP)
	if req.Auto {
		target = ""
	}
	st, err := s.network.SelectIP(target)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_IP", err.Error(), nil)
		return
	}
	if st.LANURLs == nil {
		st.LANURLs = []string{}
	}
	if st.VPNInterfaces == nil {
		st.VPNInterfaces = []string{}
	}
	if st.Candidates == nil {
		st.Candidates = []NetworkCandidate{}
	}
	s.BroadcastNetworkChanged(st)
	writeJSON(w, http.StatusOK, s.buildHostNetworkResponse(st))
}

func (s *Server) handleHostShutdown(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	s.shutdownOnce.Do(func() {
		if s.cfg.OnShutdown != nil {
			go s.cfg.OnShutdown(DefaultShutdownMessage)
		}
	})
	writeJSON(w, http.StatusAccepted, hostShutdownResponse{
		ShuttingDown: true,
		Message:      DefaultShutdownMessage,
	})
}
