package room

import (
	"fmt"
	"net/http"
	"time"
)

const (
	ProtocolVersion = 1
	MaxPilots       = 6
	GracePeriod     = 4 * time.Second
)

// Phase represents the lifecycle state of the Sala.
type Phase string

const (
	PhaseLobby     Phase = "lobby"
	PhaseStarting  Phase = "starting"
	PhaseRacing    Phase = "racing"
	PhasePaused    Phase = "paused"
	PhaseSeatClaim Phase = "seat_claim"
	PhaseFinished  Phase = "finished"
)

// TurnOrderMode defines how turn order is determined across rounds.
type TurnOrderMode string

const (
	TurnOrderFixed   TurnOrderMode = "fixed"
	TurnOrderDynamic TurnOrderMode = "dynamic"
)

// FinishRule defines when the race ends.
type FinishRule string

const (
	FinishRuleAllFinish    FinishRule = "all_finish"
	FinishRuleFirstCrosses FinishRule = "first_crosses"
)

// ValidCarColors lists the 6 exclusive car colors in canonical order.
var ValidCarColors = []string{"blue", "red", "yellow", "green", "orange", "white"}

func isValidCarColor(c string) bool {
	for _, v := range ValidCarColors {
		if v == c {
			return true
		}
	}
	return false
}

// Timer is the minimal timer contract returned by Clock.AfterFunc.
type Timer interface {
	Stop() bool
}

// Clock abstracts wall time and delayed callbacks for deterministic testing.
type Clock interface {
	Now() time.Time
	AfterFunc(d time.Duration, f func()) Timer
}

// RealClock delegates to the standard library time package.
type RealClock struct{}

func (RealClock) Now() time.Time                         { return time.Now() }
func (RealClock) AfterFunc(d time.Duration, f func()) Timer { return time.AfterFunc(d, f) }

// WeatherDeckConfig defines the 12-card weather deck ratio.
type WeatherDeckConfig struct {
	Sun  int `json:"sun"`
	Rain int `json:"rain"`
}

// Settings holds the 5 official Formula 1 Sala settings.
type Settings struct {
	TotalLaps       int               `json:"totalLaps"`
	WeatherDeck     WeatherDeckConfig `json:"weatherDeck"`
	MaxTurnAngleDeg int               `json:"maxTurnAngleDeg"`
	TurnOrder       TurnOrderMode     `json:"turnOrder"`
	FinishRule      FinishRule        `json:"finishRule"`
}

// DefaultSettings returns the official F-1 default Sala settings.
func DefaultSettings() Settings {
	return Settings{
		TotalLaps:       7,
		WeatherDeck:     WeatherDeckConfig{Sun: 6, Rain: 6},
		MaxTurnAngleDeg: 60,
		TurnOrder:       TurnOrderFixed,
		FinishRule:      FinishRuleAllFinish,
	}
}

// SettingsPatch allows partial or full updates to Settings in Lobby.
type SettingsPatch struct {
	TotalLaps       *int               `json:"totalLaps,omitempty"`
	WeatherDeck     *WeatherDeckConfig `json:"weatherDeck,omitempty"`
	MaxTurnAngleDeg *int               `json:"maxTurnAngleDeg,omitempty"`
	TurnOrder       *TurnOrderMode     `json:"turnOrder,omitempty"`
	FinishRule      *FinishRule        `json:"finishRule,omitempty"`
}

// ProfilePatch allows a Piloto to edit name and/or color in Lobby.
type ProfilePatch struct {
	Name  *string `json:"name,omitempty"`
	Color *string `json:"color,omitempty"`
}

// PilotSummary is the public representation of a Piloto in RoomSnapshot.
type PilotSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color"`
	Connected   bool   `json:"connected"`
	SeatClaimed bool   `json:"seatClaimed"`
}

// PilotView is the authenticated pilot's personal view (`self`).
type PilotView struct {
	PilotID   string `json:"pilotId"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	Connected bool   `json:"connected"`
}

// JoinResult is returned when a Piloto joins the Sala.
type JoinResult struct {
	PilotID string       `json:"pilotId"`
	Token   string       `json:"token"`
	Pilot   PilotSummary `json:"pilot"`
}

// HostExtras carries host-only metadata on authenticated host WS frames.
type HostExtras struct {
	CanUndo   bool `json:"canUndo"`
	UndoDepth int  `json:"undoDepth"`
}

// Snapshot is the full RoomSnapshot matching protocol.schema.json#/$defs/RoomSnapshot.
type Snapshot struct {
	ProtocolVersion int            `json:"protocolVersion"`
	Seq             int            `json:"seq"`
	Phase           Phase          `json:"phase"`
	TrackID         string         `json:"trackId"`
	TrackName       string         `json:"trackName"`
	TrackHash       string         `json:"trackHash"`
	Settings        Settings       `json:"settings"`
	Pilots          []PilotSummary `json:"pilots"`
	Race            any            `json:"race"`
}

// Event is a typed domain event emitted alongside a state_update.
type Event struct {
	Type      string    `json:"type"`
	PilotID   string    `json:"pilotId,omitempty"`
	Name      string    `json:"name,omitempty"`
	Color     string    `json:"color,omitempty"`
	Settings  *Settings `json:"settings,omitempty"`
	TrackID   string    `json:"trackId,omitempty"`
	TrackName string    `json:"trackName,omitempty"`
	TrackHash string    `json:"trackHash,omitempty"`
}

// PresenceEvent is broadcast outside seq when a pilot's connected status changes.
type PresenceEvent struct {
	Type      string `json:"type"`
	PilotID   string `json:"pilotId"`
	Connected bool   `json:"connected"`
}

// StateUpdateNotification carries a seq-advancing room transition.
type StateUpdateNotification struct {
	Seq    int
	Room   Snapshot
	Events []Event
}

// Notification is delivered to Room subscribers (either StateUpdate or Presence).
type Notification struct {
	StateUpdate *StateUpdateNotification
	Presence    *PresenceEvent
}

// DomainError carries HTTP status, machine code (UPPER_SNAKE), and PT-BR user message.
type DomainError struct {
	HTTPStatus int
	Code       string
	Message    string
	Details    any
}

func (e *DomainError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func newDomainError(status int, code, msg string) *DomainError {
	return &DomainError{HTTPStatus: status, Code: code, Message: msg}
}

func errRoomNotInLobby(msg string) *DomainError {
	return newDomainError(http.StatusConflict, "ROOM_NOT_IN_LOBBY", msg)
}
