package server

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/ebdonato/cockpit-board/internal/engine"
	"github.com/ebdonato/cockpit-board/internal/room"
)

type wsClientFrame struct {
	Type     string `json:"type"`
	Token    string `json:"token,omitempty"`
	Role     string `json:"role,omitempty"`
	SinceSeq *int   `json:"sinceSeq,omitempty"`
}

type wsResyncFrame struct {
	Type        string                 `json:"type"`
	CurrentSeq  int                    `json:"currentSeq"`
	OldestSeq   int                    `json:"oldestSeq"`
	Truncated   bool                   `json:"truncated"`
	Transitions []room.EventTransition `json:"transitions"`
	Room        *room.Snapshot         `json:"room,omitempty"`
}

type wsSnapshotFrame struct {
	Type             string                   `json:"type"`
	Room             room.Snapshot            `json:"room"`
	Self             *room.PilotView          `json:"self,omitempty"`
	AvailableActions []engine.AvailableAction `json:"availableActions,omitempty"`
	Host             *room.HostExtras         `json:"host,omitempty"`
}

type wsStateUpdateFrame struct {
	Type             string                   `json:"type"`
	Seq              int                      `json:"seq"`
	Room             room.Snapshot            `json:"room"`
	Events           []room.Event             `json:"events"`
	Self             *room.PilotView          `json:"self,omitempty"`
	AvailableActions []engine.AvailableAction `json:"availableActions,omitempty"`
	Host             *room.HostExtras         `json:"host,omitempty"`
}

type wsAuthOKFrame struct {
	Type    string `json:"type"`
	Role    string `json:"role"`
	PilotID string `json:"pilotId,omitempty"`
}

type wsErrorFrame struct {
	Type  string      `json:"type"`
	Error errorDetail `json:"error"`
}

type wsPongFrame struct {
	Type string `json:"type"`
}

type wsShutdownFrame struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type wsClient struct {
	conn         *websocket.Conn
	send         chan []byte
	shutdownCh   chan []byte
	shutdownDone chan struct{}
	done         chan struct{}
	closeOnce    sync.Once

	mu           sync.Mutex
	role         string // "spectator", "pilot", "host"
	pilotToken   string
	pilotID      string
	roomSocketID string
	canBeHost    bool
	goingAway    bool
}

func newWSClient(conn *websocket.Conn, canBeHost bool) *wsClient {
	return &wsClient{
		conn:         conn,
		send:         make(chan []byte, 64),
		shutdownCh:   make(chan []byte, 1),
		shutdownDone: make(chan struct{}),
		done:         make(chan struct{}),
		role:         "spectator",
		canBeHost:    canBeHost,
	}
}

func (c *wsClient) triggerShutdown(payload []byte) {
	select {
	case c.shutdownCh <- payload:
	default:
	}
}

func (c *wsClient) enqueue(data []byte) {
	select {
	case c.send <- data:
	case <-c.done:
	default:
		// Drop slow client connection to avoid blocking broadcasts.
		c.close()
	}
}

func (c *wsClient) close() {
	c.closeOnce.Do(func() {
		close(c.done)
	})
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has("token") {
		writeError(w, http.StatusBadRequest, "TOKEN_IN_QUERY_FORBIDDEN",
			"Nunca envie o token de autenticação na query string do WebSocket; envie a mensagem auth após conectar.", nil)
		return
	}

	_, _, _, canBeHost := validateHostAccess(r)

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true, // LAN & external CORS clients allowed; host upgrade strictly verified via canBeHost.
	})
	if err != nil {
		return
	}

	client := newWSClient(conn, canBeHost)
	s.registerClient(client)

	defer func() {
		s.unregisterClient(client)
		client.mu.Lock()
		sockID := client.roomSocketID
		client.roomSocketID = ""
		alreadyGoingAway := client.goingAway
		client.mu.Unlock()
		if sockID != "" {
			s.room.DisconnectPilotSocket(sockID)
		}
		client.close()
		if !alreadyGoingAway {
			_ = conn.Close(websocket.StatusNormalClosure, "")
		}
	}()

	// Send initial anonymous snapshot immediately.
	s.sendSnapshotToClient(client)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Writer goroutine
	go func() {
		defer close(client.shutdownDone)
		defer cancel()
		for {
			select {
			case shutMsg := <-client.shutdownCh:
				writeCtx, writeCancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
				_ = conn.Write(writeCtx, websocket.MessageText, shutMsg)
				writeCancel()
				client.mu.Lock()
				client.goingAway = true
				client.mu.Unlock()
				_ = conn.Close(websocket.StatusGoingAway, DefaultShutdownMessage)
				return
			case msg := <-client.send:
				writeCtx, writeCancel := context.WithTimeout(ctx, 5*time.Second)
				err := conn.Write(writeCtx, websocket.MessageText, msg)
				writeCancel()
				if err != nil {
					return
				}
			case <-client.done:
				return
			case <-ctx.Done():
				return
			}
		}
	}()

	// Reader loop
	for {
		_, payload, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var frame wsClientFrame
		if err := json.Unmarshal(payload, &frame); err != nil {
			s.sendWSError(client, "INVALID_WS_FRAME", "Mensagem WebSocket inválida.")
			continue
		}
		switch frame.Type {
		case "ping":
			raw, _ := json.Marshal(wsPongFrame{Type: "pong"})
			client.enqueue(raw)
		case "auth":
			s.handleWSAuth(client, frame)
		case "resync":
			s.handleWSResync(client, frame)
		default:
			s.sendWSError(client, "UNSUPPORTED_WS_FRAME", "Tipo de mensagem WebSocket não suportado.")
		}
	}
}

func (s *Server) handleWSAuth(client *wsClient, frame wsClientFrame) {
	if frame.Role == "host" && frame.Token == "" {
		if !client.canBeHost {
			s.sendWSError(client, "HOST_LOOPBACK_ONLY", "Autenticação de Anfitrião no WebSocket é permitida apenas em localhost.")
			return
		}
		client.mu.Lock()
		prevSock := client.roomSocketID
		client.roomSocketID = ""
		client.pilotToken = ""
		client.pilotID = ""
		client.role = "host"
		client.mu.Unlock()
		if prevSock != "" {
			s.room.DisconnectPilotSocket(prevSock)
		}
		raw, _ := json.Marshal(wsAuthOKFrame{Type: "auth_ok", Role: "host"})
		client.enqueue(raw)
		s.sendSnapshotToClient(client)
		return
	}

	if frame.Token != "" && frame.Role == "" {
		sockID, view, ok := s.room.ConnectPilotSocket(frame.Token)
		if !ok {
			s.sendWSError(client, "UNAUTHORIZED", "Token de Piloto inválido ou expirado.")
			return
		}
		client.mu.Lock()
		prevSock := client.roomSocketID
		client.role = "pilot"
		client.pilotToken = frame.Token
		client.pilotID = view.PilotID
		client.roomSocketID = sockID
		client.mu.Unlock()
		if prevSock != "" {
			s.room.DisconnectPilotSocket(prevSock)
		}
		raw, _ := json.Marshal(wsAuthOKFrame{Type: "auth_ok", Role: "pilot", PilotID: view.PilotID})
		client.enqueue(raw)
		s.sendSnapshotToClient(client)
		return
	}

	s.sendWSError(client, "INVALID_AUTH_FRAME", "Mensagem de autenticação inválida. Informe token de Piloto ou role host.")
}

func (s *Server) handleWSResync(client *wsClient, frame wsClientFrame) {
	if frame.SinceSeq == nil || *frame.SinceSeq < 0 {
		s.sendWSError(client, "INVALID_WS_FRAME", "O campo sinceSeq deve ser um inteiro maior ou igual a zero.")
		return
	}
	res := s.room.EventsSince(*frame.SinceSeq)
	out := wsResyncFrame{
		Type:        "resync",
		CurrentSeq:  res.CurrentSeq,
		OldestSeq:   res.OldestSeq,
		Truncated:   res.Truncated,
		Transitions: res.Transitions,
	}
	if res.Truncated {
		snap := s.room.Snapshot()
		out.Room = &snap
	}
	raw, _ := json.Marshal(out)
	client.enqueue(raw)
}

func (s *Server) sendWSError(client *wsClient, code, message string) {
	raw, _ := json.Marshal(wsErrorFrame{
		Type:  "error",
		Error: errorDetail{Code: code, Message: message},
	})
	client.enqueue(raw)
}

func (s *Server) sendSnapshotToClient(client *wsClient) {
	snap := s.room.Snapshot()
	frame := wsSnapshotFrame{
		Type: "snapshot",
		Room: snap,
	}
	s.attachRoleFields(client, &frame.Self, &frame.AvailableActions, &frame.Host)
	raw, _ := json.Marshal(frame)
	client.enqueue(raw)
}

func (s *Server) attachRoleFields(client *wsClient, selfOut **room.PilotView, actionsOut *[]engine.AvailableAction, hostOut **room.HostExtras) {
	client.mu.Lock()
	role := client.role
	token := client.pilotToken
	client.mu.Unlock()

	switch role {
	case "pilot":
		if view, ok := s.room.AuthenticatePilot(token); ok {
			*selfOut = &view
			acts := s.room.AvailableActionsForPilotID(view.PilotID)
			if acts == nil {
				acts = []engine.AvailableAction{}
			}
			*actionsOut = acts
		} else {
			// Token was invalidated (e.g. removed by host or unlinked).
			client.mu.Lock()
			client.role = "spectator"
			client.pilotToken = ""
			client.pilotID = ""
			client.roomSocketID = ""
			client.mu.Unlock()
		}
	case "host":
		extras := s.room.HostExtras()
		*hostOut = &extras
	}
}

func (s *Server) registerClient(c *wsClient) {
	s.clientsMu.Lock()
	s.clients[c] = struct{}{}
	s.clientsMu.Unlock()
}

func (s *Server) unregisterClient(c *wsClient) {
	s.clientsMu.Lock()
	delete(s.clients, c)
	s.clientsMu.Unlock()
}

// BeginShutdown broadcasts { "type": "shutdown", "message": ... } to all connected WebSocket clients
// and closes every connection cleanly with status 1001 Going Away, waiting briefly for frames to flush.
func (s *Server) BeginShutdown(message string) {
	if message == "" {
		message = DefaultShutdownMessage
	}
	payload, err := json.Marshal(wsShutdownFrame{
		Type:    "shutdown",
		Message: message,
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
		c.triggerShutdown(payload)
	}

	deadline := time.NewTimer(1500 * time.Millisecond)
	defer deadline.Stop()
	for _, c := range clients {
		select {
		case <-c.shutdownDone:
		case <-deadline.C:
			return
		}
	}
}

func (s *Server) handleRoomNotification(n room.Notification) {
	s.clientsMu.RLock()
	clients := make([]*wsClient, 0, len(s.clients))
	for c := range s.clients {
		clients = append(clients, c)
	}
	s.clientsMu.RUnlock()

	if n.SessionInvalidated != nil {
		revoked := make(map[string]struct{}, len(n.SessionInvalidated.Tokens))
		for _, tok := range n.SessionInvalidated.Tokens {
			if tok != "" {
				revoked[tok] = struct{}{}
			}
		}
		for _, c := range clients {
			c.mu.Lock()
			matched := c.role == "pilot" && c.pilotToken != ""
			if matched {
				_, matched = revoked[c.pilotToken]
			}
			if matched {
				c.role = "spectator"
				c.pilotToken = ""
				c.pilotID = ""
				c.roomSocketID = ""
			}
			c.mu.Unlock()
			if matched {
				s.sendWSError(c, n.SessionInvalidated.Code, n.SessionInvalidated.Message)
			}
		}
		return
	}

	if n.Presence != nil {
		raw, _ := json.Marshal(n.Presence)
		for _, c := range clients {
			c.enqueue(raw)
		}
		return
	}

	if n.Intent != nil {
		raw, _ := json.Marshal(n.Intent)
		for _, c := range clients {
			c.enqueue(raw)
		}
		return
	}

	if n.StateUpdate != nil {
		events := n.StateUpdate.Events
		if events == nil {
			events = []room.Event{}
		}
		for _, c := range clients {
			frame := wsStateUpdateFrame{
				Type:   "state_update",
				Seq:    n.StateUpdate.Seq,
				Room:   n.StateUpdate.Room,
				Events: events,
			}
			s.attachRoleFields(c, &frame.Self, &frame.AvailableActions, &frame.Host)
			raw, _ := json.Marshal(frame)
			c.enqueue(raw)
		}
	}
}
