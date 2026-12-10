package room

import (
	"fmt"
	"net/http"
	"time"

	"github.com/ebdonato/cockpit-board/internal/engine"
	"github.com/ebdonato/cockpit-board/internal/save"
	"github.com/ebdonato/cockpit-board/internal/track"
)

const (
	ProtocolVersion     = 1
	MaxPilots           = 6
	GracePeriod         = 4 * time.Second
	EventBufferCapacity = 100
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

// ValidCarColors lists the car color ids of the official Equipes in canonical order (Ferraro, Willano, Renoude, Mequiloren, Lutus, Raza, Purple Cow, Maria Chave, Alpino, Jaguatirica, Merelles).
var ValidCarColors = []string{"red", "blue", "yellow", "orange", "black", "white", "purple", "pink", "brown", "green", "gray"}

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

func (RealClock) Now() time.Time                            { return time.Now() }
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

func (s Settings) toEngineSettings() engine.Settings {
	return engine.Settings{
		TotalLaps: s.TotalLaps,
		WeatherDeck: engine.WeatherDeckConfig{
			Sun:  s.WeatherDeck.Sun,
			Rain: s.WeatherDeck.Rain,
		},
		MaxTurnAngleDeg: s.MaxTurnAngleDeg,
		TurnOrder:       engine.TurnOrderMode(s.TurnOrder),
		FinishRule:      engine.FinishRule(s.FinishRule),
	}
}

func fromEngineSettings(s engine.Settings) Settings {
	return Settings{
		TotalLaps: s.TotalLaps,
		WeatherDeck: WeatherDeckConfig{
			Sun:  s.WeatherDeck.Sun,
			Rain: s.WeatherDeck.Rain,
		},
		MaxTurnAngleDeg: s.MaxTurnAngleDeg,
		TurnOrder:       TurnOrderMode(s.TurnOrder),
		FinishRule:      FinishRule(s.FinishRule),
	}
}

// AutosaveStore abstracts atomic local auto-save persistence (ADR-0004).
type AutosaveStore interface {
	Inspect() save.AutosaveStatus
	Status() save.AutosaveStatus
	SaveBytes(data []byte) error
	Load() (*save.DecodedSave, error)
	Discard() (save.AutosaveStatus, error)
}

// SaveLoadResult is returned when loading a *.save.json file or resuming autosave.
type SaveLoadResult struct {
	Room      Snapshot             `json:"room"`
	Integrity save.IntegrityReport `json:"integrity"`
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

// JoinResult is returned when a Piloto joins the Sala or claims a transfer.
type JoinResult struct {
	PilotID string       `json:"pilotId"`
	Token   string       `json:"token"`
	Pilot   PilotSummary `json:"pilot"`
}

// TransferResult is returned when the Anfitrião generates a one-time transfer QR/link for a car.
type TransferResult struct {
	PilotID       string `json:"pilotId"`
	PilotName     string `json:"pilotName"`
	PilotColor    string `json:"pilotColor"`
	TransferToken string `json:"transferToken"`
	URL           string `json:"url"`
}

// ActionResult is returned when a Piloto executes a race command.
type ActionResult struct {
	Seq    int      `json:"seq"`
	Room   Snapshot `json:"room"`
	Events []Event  `json:"events"`
}

// EventTransition records a single seq-advancing transition in the circular event buffer.
type EventTransition struct {
	Seq    int     `json:"seq"`
	Events []Event `json:"events"`
}

// EventsResponse is returned by GET /api/v1/events?sinceSeq=<n> and WS resync frames.
type EventsResponse struct {
	CurrentSeq  int               `json:"currentSeq"`
	OldestSeq   int               `json:"oldestSeq"`
	Truncated   bool              `json:"truncated"`
	Transitions []EventTransition `json:"transitions"`
}

// HostExtras carries host-only metadata on authenticated host WS frames.
type HostExtras struct {
	CanUndo             bool                 `json:"canUndo"`
	UndoDepth           int                  `json:"undoDepth"`
	UndoBlockedByLaunch bool                 `json:"undoBlockedByLaunch,omitempty"`
	Autosave            *save.AutosaveStatus `json:"autosave,omitempty"`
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
// Pointer fields ensure required zero/false values serialize explicitly while non-applicable fields stay omitted.
type Event struct {
	Type               string             `json:"type"`
	PilotID            string             `json:"pilotId,omitempty"`
	TargetPilotID      string             `json:"targetPilotId,omitempty"`
	Name               string             `json:"name,omitempty"`
	Color              string             `json:"color,omitempty"`
	Settings           *Settings          `json:"settings,omitempty"`
	TrackID            string             `json:"trackId,omitempty"`
	TrackName          string             `json:"trackName,omitempty"`
	TrackHash          string             `json:"trackHash,omitempty"`
	GridOrder          []string           `json:"gridOrder,omitempty"`
	SunCount           *int               `json:"sunCount,omitempty"`
	RainCount          *int               `json:"rainCount,omitempty"`
	TireType           engine.TireType    `json:"tireType,omitempty"`
	Weather               engine.WeatherType `json:"weather,omitempty"`
	ActiveWeatherPoint    *int               `json:"activeWeatherPoint,omitempty"`
	TriggerLap            *int               `json:"triggerLap,omitempty"`
	Initial               *bool              `json:"initial,omitempty"`
	TriggeredByPilotID    string             `json:"triggeredByPilotId,omitempty"`
	TriggeredWeatherPoint *int               `json:"triggeredWeatherPoint,omitempty"`
	Dice               []int              `json:"dice,omitempty"`
	Sum                *int               `json:"sum,omitempty"`
	Launched           *bool              `json:"launched,omitempty"`
	Gear               *int               `json:"gear,omitempty"`
	UseBrake           *bool              `json:"useBrake,omitempty"`
	Direction          *int               `json:"direction,omitempty"`
	Steps              *int               `json:"steps,omitempty"`
	From               *track.HexCoord    `json:"from,omitempty"`
	To                 *track.HexCoord    `json:"to,omitempty"`
	Path               *[]track.HexCoord  `json:"path,omitempty"`
	Outcome            engine.Outcome     `json:"outcome,omitempty"`
	CrossedFinish      *bool              `json:"crossedFinish,omitempty"`
	WearDelta          *engine.WearDelta  `json:"wearDelta,omitempty"`
	TargetWearDelta    *engine.WearDelta  `json:"targetWearDelta,omitempty"`
	HighSpeed          *bool              `json:"highSpeed,omitempty"`
	TriggeredRestart   *bool              `json:"triggeredRestart,omitempty"`
	RestartCount       *int               `json:"restartCount,omitempty"`
	CausadorAbandoned  *bool              `json:"causadorAbandoned,omitempty"`
	GravelExitHex      *track.HexCoord    `json:"gravelExitHex,omitempty"`
	GravelDir          *int               `json:"gravelDir,omitempty"`
	AbandonOrder       *int               `json:"abandonOrder,omitempty"`
	Lap                *int               `json:"lap,omitempty"`
	TotalLaps          *int               `json:"totalLaps,omitempty"`
	TiresWearDelta     *int               `json:"tiresWearDelta,omitempty"`
	FinishedRace       *bool              `json:"finishedRace,omitempty"`
	Standings           []engine.Standing `json:"standings,omitempty"`
	Reason              string            `json:"reason,omitempty"`
	Phase               Phase             `json:"phase,omitempty"`
	RevertedSeq           *int               `json:"revertedSeq,omitempty"`
	UndoDepth             *int               `json:"undoDepth,omitempty"`
	RevertedEventsCount   *int               `json:"revertedEventsCount,omitempty"`
	PitAction             string             `json:"pitAction,omitempty"`
	RepairTrack           engine.RepairTrack `json:"repairTrack,omitempty"`
	RepairKind            engine.RepairKind  `json:"repairKind,omitempty"`
	WearBefore            *int               `json:"wearBefore,omitempty"`
	WearAfter             *int               `json:"wearAfter,omitempty"`
	Released              *bool              `json:"released,omitempty"`
}

func fromEngineEvents(src []engine.Event) []Event {
	out := make([]Event, 0, len(src))
	for _, ev := range src {
		e := Event{
			Type:            ev.Type,
			PilotID:         ev.PilotID,
			TargetPilotID:   ev.TargetPilotID,
			GridOrder:       ev.GridOrder,
			TireType:        ev.TireType,
			Weather:         ev.Weather,
			Dice:            ev.Dice,
			Gear:            ev.Gear,
			Direction:       ev.Direction,
			Steps:           ev.Steps,
			From:            ev.From,
			To:              ev.To,
			Outcome:         ev.Outcome,
			WearDelta:       ev.WearDelta,
			TargetWearDelta: ev.TargetWearDelta,
			GravelExitHex:   ev.GravelExitHex,
			GravelDir:       ev.GravelDir,
			Standings:       ev.Standings,
			Reason:          ev.Reason,
			PitAction:       ev.PitAction,
			RepairTrack:     ev.RepairTrack,
			RepairKind:      ev.RepairKind,
			WearBefore:      ev.WearBefore,
			WearAfter:       ev.WearAfter,
			Released:        ev.Released,
		}
		switch ev.Type {
		case "race_started":
			sun, rain := ev.SunCount, ev.RainCount
			e.SunCount = &sun
			e.RainCount = &rain
		case "weather_routine":
			sun, rain := ev.SunCount, ev.RainCount
			wp, tl := ev.ActiveWeatherPoint, ev.TriggerLap
			init := ev.Initial
			e.SunCount = &sun
			e.RainCount = &rain
			e.ActiveWeatherPoint = &wp
			e.TriggerLap = &tl
			e.Initial = &init
			if ev.TriggeredByPilotID != "" {
				e.TriggeredByPilotID = ev.TriggeredByPilotID
			}
			if ev.TriggeredWeatherPoint > 0 {
				twp := ev.TriggeredWeatherPoint
				e.TriggeredWeatherPoint = &twp
			}
		case "launch_rolled":
			sum := ev.Sum
			launched := ev.Launched
			cf := ev.CrossedFinish
			e.Sum = &sum
			e.Launched = &launched
			e.CrossedFinish = &cf
		case "car_moved":
			if ev.UseBrake {
				b := true
				e.UseBrake = &b
			}
			p := ev.Path
			if p == nil {
				p = []track.HexCoord{}
			}
			e.Path = &p
		case "collision":
			hs := ev.HighSpeed
			tr := ev.TriggeredRestart
			e.HighSpeed = &hs
			e.TriggeredRestart = &tr
		case "gravel_trap":
			hs := ev.HighSpeed
			e.HighSpeed = &hs
		case "restart_triggered":
			rc := ev.RestartCount
			ca := ev.CausadorAbandoned
			e.RestartCount = &rc
			e.CausadorAbandoned = &ca
		case "car_abandoned":
			ao := ev.AbandonOrder
			e.AbandonOrder = &ao
		case "lap_completed":
			lap, total, wear := ev.Lap, ev.TotalLaps, ev.TiresWearDelta
			fin := ev.FinishedRace
			e.Lap = &lap
			e.TotalLaps = &total
			e.TiresWearDelta = &wear
			e.FinishedRace = &fin
		}
		out = append(out, e)
	}
	return out
}

// IntentPreview carries authoritative precomputed trajectory & outcome data for the Board.
type IntentPreview struct {
	Type              engine.ActionType  `json:"type"`
	TireType          engine.TireType    `json:"tireType,omitempty"`
	RepairTrack       engine.RepairTrack `json:"repairTrack,omitempty"`
	RepairKind        engine.RepairKind  `json:"repairKind,omitempty"`
	Gear              *int               `json:"gear,omitempty"`
	UseBrake          bool              `json:"useBrake,omitempty"`
	Direction         *int              `json:"direction,omitempty"`
	RelativeAngleDeg  *int              `json:"relativeAngleDeg,omitempty"`
	Steps             *int              `json:"steps,omitempty"`
	From              *track.HexCoord   `json:"from,omitempty"`
	Path              []track.HexCoord  `json:"path,omitempty"`
	Destination       *track.HexCoord   `json:"destination,omitempty"`
	Outcome           engine.Outcome    `json:"outcome,omitempty"`
	CausesAbandonment bool              `json:"causesAbandonment,omitempty"`
	TriggersRestart   bool              `json:"triggersRestart,omitempty"`
	GravelExitTo      *track.HexCoord   `json:"gravelExitTo,omitempty"`
}

// IntentEvent is broadcast outside seq when a pilot selects or clears a draft intent.
type IntentEvent struct {
	Type     string         `json:"type"`
	PilotID  string         `json:"pilotId"`
	ActionID *string        `json:"actionId"`
	Preview  *IntentPreview `json:"preview,omitempty"`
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

// SessionInvalidatedNotification informs WS listeners that one or more pilot tokens were revoked.
type SessionInvalidatedNotification struct {
	Tokens  []string
	Code    string
	Message string
}

// Notification is delivered to Room subscribers (StateUpdate, Presence, Intent, or SessionInvalidated).
type Notification struct {
	StateUpdate        *StateUpdateNotification
	Presence           *PresenceEvent
	Intent             *IntentEvent
	SessionInvalidated *SessionInvalidatedNotification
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

func wrapEngineError(err error) error {
	if err == nil {
		return nil
	}
	if ee, ok := err.(*engine.EngineError); ok {
		return &DomainError{
			HTTPStatus: ee.HTTPStatus,
			Code:       ee.Code,
			Message:    ee.Message,
			Details:    ee.Details,
		}
	}
	return newDomainError(http.StatusInternalServerError, "ENGINE_ERROR", err.Error())
}
