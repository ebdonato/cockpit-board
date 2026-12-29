package engine

import (
	"fmt"
	"net/http"

	"github.com/ebdonato/cockpit-board/internal/track"
)

// Phase represents the race lifecycle phase inside the Diretor de Prova.
type Phase string

const (
	PhaseStarting Phase = "starting"
	PhaseRacing   Phase = "racing"
	PhasePaused   Phase = "paused"
	PhaseFinished Phase = "finished"
)

// Subphase identifies the active sub-step during PhaseStarting.
type Subphase string

const (
	SubphaseNone          Subphase = ""
	SubphaseTireSelection Subphase = "tire_selection"
	SubphaseStartRolls    Subphase = "start_rolls"
)

// TurnOrderMode defines how turn order advances across rounds (A-04).
type TurnOrderMode string

const (
	TurnOrderFixed   TurnOrderMode = "fixed"
	TurnOrderDynamic TurnOrderMode = "dynamic"
)

// FinishRule defines when the race concludes.
type FinishRule string

const (
	FinishRuleAllFinish    FinishRule = "all_finish"
	FinishRuleFirstCrosses FinishRule = "first_crosses"
)

// WeatherType represents the current weather condition (Sol or Chuva).
type WeatherType string

const (
	WeatherNone WeatherType = ""
	WeatherSun  WeatherType = "sun"
	WeatherRain WeatherType = "rain"
)

// TireType represents the tire compound (Slick or Biscoito/Rain).
type TireType string

const (
	TireNone  TireType = ""
	TireSlick TireType = "slick"
	TireRain  TireType = "rain"
)

// CarStatus identifies the operational status of a car on the Pista.
type CarStatus string

const (
	CarStatusGrid       CarStatus = "grid"
	CarStatusRacing     CarStatus = "racing"
	CarStatusOilSpin    CarStatus = "oil_spin"
	CarStatusGravel     CarStatus = "gravel"
	CarStatusPit        CarStatus = "pit"
	CarStatusPitStopped CarStatus = "pit_stopped"
	CarStatusFinished   CarStatus = "finished"
	CarStatusAbandoned  CarStatus = "abandoned"
)

// RepairTrack identifies one of the 4 mechanical wear tracks repairable in Pit-Stop.
type RepairTrack string

const (
	RepairTrackNone       RepairTrack = ""
	RepairTrackSuspension RepairTrack = "suspension"
	RepairTrackTires      RepairTrack = "tires"
	RepairTrackSpoiler    RepairTrack = "spoiler"
	RepairTrackBrakes     RepairTrack = "brakes"
)

// RepairKind distinguishes 1-turn fast repairs from 2-turn slow repairs (A-09).
type RepairKind string

const (
	RepairKindNone RepairKind = ""
	RepairKindFast RepairKind = "fast"
	RepairKindSlow RepairKind = "slow"
)

// ActionType enumerates all pilot command types in protocol v1.
type ActionType string

const (
	ActionChooseTire        ActionType = "choose_tire"
	ActionRollLaunch        ActionType = "roll_launch"
	ActionMove              ActionType = "move"
	ActionOilStraighten     ActionType = "oil_straighten"
	ActionGravelReturn      ActionType = "gravel_return"
	ActionPitRepair         ActionType = "pit_repair"
	ActionPitChangeTire     ActionType = "pit_change_tire"
	ActionPitRequestRelease ActionType = "pit_request_release"
	ActionStayStopped       ActionType = "stay_stopped"
)

// Outcome represents the predicted or actual outcome of a movement action.
type Outcome string

const (
	OutcomeTrack     Outcome = "track"
	OutcomeBoxes     Outcome = "boxes"
	OutcomeOil       Outcome = "oil"
	OutcomeGravel    Outcome = "gravel"
	OutcomeCollision Outcome = "collision"
	OutcomeFinish    Outcome = "finish"
)

// WeatherDeckConfig defines the 12-card weather deck ratio.
type WeatherDeckConfig struct {
	Sun  int `json:"sun"`
	Rain int `json:"rain"`
}

// Settings holds the 5 official Formula 1 race settings.
type Settings struct {
	TotalLaps       int               `json:"totalLaps"`
	WeatherDeck     WeatherDeckConfig `json:"weatherDeck"`
	MaxTurnAngleDeg int               `json:"maxTurnAngleDeg"`
	TurnOrder       TurnOrderMode     `json:"turnOrder"`
	FinishRule      FinishRule        `json:"finishRule"`
}

// PilotInput describes a pilot entering the race from the Lobby.
type PilotInput struct {
	ID    string
	Name  string
	Color string
}

// WearTracks holds the 4 canonical F-1 mechanical wear tracks.
// Spoiler and Brakes saturate at 4 (representing ">3").
type WearTracks struct {
	Suspension int `json:"suspension"` // 0..10 (10 = Abandono)
	Tires      int `json:"tires"`      // 0..7 (7 = Abandono)
	Spoiler    int `json:"spoiler"`    // 0..4 (4 = ">3")
	Brakes     int `json:"brakes"`     // 0..4 (4 = ">3")
}

// WearDelta describes predicted or applied wear increments for an action.
type WearDelta struct {
	Suspension int `json:"suspension,omitempty"`
	Tires      int `json:"tires,omitempty"`
	Spoiler    int `json:"spoiler,omitempty"`
	Brakes     int `json:"brakes,omitempty"`
}

// IsZero reports whether no wear track changes.
func (w WearDelta) IsZero() bool {
	return w.Suspension == 0 && w.Tires == 0 && w.Spoiler == 0 && w.Brakes == 0
}

// WeatherState holds canonical weather deck & active Ponto Meteorológico state.
// The 2 discarded cards from A-01 are never stored in WeatherState.
type WeatherState struct {
	InPlayDeck         []WeatherType `json:"inPlayDeck"`
	SunCount           int           `json:"sunCount"`
	RainCount          int           `json:"rainCount"`
	CurrentWeather     WeatherType   `json:"currentWeather"`
	ActiveWeatherPoint int           `json:"activeWeatherPoint"`
	TriggerLap         int           `json:"triggerLap"`
}

// CarState holds the canonical primitive state for a single F-1 car.
// Derived fields (VL, LimiterGear, Progress, Position) are computed via BuildView.
type CarState struct {
	PilotID          string          `json:"pilotId"`
	Name             string          `json:"name"`
	Color            string          `json:"color"`
	GridPosition     int             `json:"gridPosition"`
	Q                int             `json:"q"`
	R                int             `json:"r"`
	Direction        int             `json:"direction"`
	Gear             int             `json:"gear"`
	Status           CarStatus       `json:"status"`
	TireType         TireType        `json:"tireType"`
	Wear             WearTracks      `json:"wear"`
	ReserveCar       bool            `json:"reserveCar"`
	Lap              int             `json:"lap"`
	Started          bool            `json:"started"`
	MaxSectorReached int             `json:"maxSectorReached"`
	LastLaunchRoll   []int           `json:"lastLaunchRoll,omitempty"`
	GravelExitHex    *track.HexCoord `json:"gravelExitHex,omitempty"`
	GravelHex        *track.HexCoord `json:"gravelHex,omitempty"`
	GravelDir        *int            `json:"gravelDir,omitempty"`
	FinishOrder      int             `json:"finishOrder,omitempty"`
	AbandonOrder     int             `json:"abandonOrder,omitempty"`
}

// RaceState is the pure canonical state of an active or finished F-1 race.
// Designed for immutable deep-copy (Undo stack in #20) and portable saves (#21).
type RaceState struct {
	Phase             Phase        `json:"phase"`
	Subphase          Subphase     `json:"subphase"`
	Round             int          `json:"round"`
	TurnOrder         []string     `json:"turnOrder"`
	ActiveIndex       int          `json:"activeIndex"`
	RestartCount      int          `json:"restartCount"`
	RestartWindowOpen bool         `json:"restartWindowOpen"`
	Weather           WeatherState `json:"weather"`
	Cars              []CarState   `json:"cars"`
	FinishOrder       []string     `json:"finishOrder"`
	AbandonOrder      []string     `json:"abandonOrder"`
	FinishReason      string       `json:"finishReason,omitempty"`
	Settings          Settings     `json:"settings"`
}

// Clone produces a deep copy of RaceState with no shared mutable slices or pointers.
func (s *RaceState) Clone() *RaceState {
	if s == nil {
		return nil
	}
	cp := *s
	cp.TurnOrder = append([]string(nil), s.TurnOrder...)
	cp.FinishOrder = append([]string(nil), s.FinishOrder...)
	cp.AbandonOrder = append([]string(nil), s.AbandonOrder...)
	cp.Weather.InPlayDeck = append([]WeatherType(nil), s.Weather.InPlayDeck...)
	cp.Cars = make([]CarState, len(s.Cars))
	for i, c := range s.Cars {
		cc := c
		if len(c.LastLaunchRoll) > 0 {
			cc.LastLaunchRoll = append([]int(nil), c.LastLaunchRoll...)
		}
		if c.GravelExitHex != nil {
			h := *c.GravelExitHex
			cc.GravelExitHex = &h
		}
		if c.GravelHex != nil {
			h := *c.GravelHex
			cc.GravelHex = &h
		}
		if c.GravelDir != nil {
			d := *c.GravelDir
			cc.GravelDir = &d
		}
		cp.Cars[i] = cc
	}
	return &cp
}

// ActivePilotID returns the pilotID whose turn it currently is, or "" if finished/none.
func (s *RaceState) ActivePilotID() string {
	if s == nil || s.Phase == PhaseFinished || s.Phase == PhasePaused {
		return ""
	}
	if s.ActiveIndex < 0 || s.ActiveIndex >= len(s.TurnOrder) {
		return ""
	}
	return s.TurnOrder[s.ActiveIndex]
}

// CarByPilotID finds a pointer to the car for pilotID inside RaceState.
func (s *RaceState) CarByPilotID(pilotID string) *CarState {
	for i := range s.Cars {
		if s.Cars[i].PilotID == pilotID {
			return &s.Cars[i]
		}
	}
	return nil
}

// ActionInput is the command submitted by a Piloto to ApplyAction.
type ActionInput struct {
	Type        ActionType      `json:"type"`
	ActionID    string          `json:"actionId,omitempty"`
	TireType    TireType        `json:"tireType,omitempty"`
	RepairTrack RepairTrack     `json:"repairTrack,omitempty"`
	Gear        *int            `json:"gear,omitempty"`
	Direction   *int            `json:"direction,omitempty"`
	UseBrake    bool            `json:"useBrake,omitempty"`
	Destination *track.HexCoord `json:"destination,omitempty"`
}

// AvailableAction is a precomputed legal action delivered to the active Piloto.
type AvailableAction struct {
	ActionID               string           `json:"actionId"`
	Type                   ActionType       `json:"type"`
	TireType               TireType         `json:"tireType,omitempty"`
	RepairTrack            RepairTrack      `json:"repairTrack,omitempty"`
	RepairKind             RepairKind       `json:"repairKind,omitempty"`
	RepairTargetValue      *int             `json:"repairTargetValue,omitempty"`
	PitExitBlocked         bool             `json:"pitExitBlocked,omitempty"`
	Gear                   *int             `json:"gear,omitempty"`
	UseBrake               bool             `json:"useBrake,omitempty"`
	Direction              *int             `json:"direction,omitempty"`
	RelativeAngleDeg       *int             `json:"relativeAngleDeg,omitempty"`
	Steps                  *int             `json:"steps,omitempty"`
	From                   *track.HexCoord  `json:"from,omitempty"`
	Path                   []track.HexCoord `json:"path,omitempty"`
	Destination            *track.HexCoord  `json:"destination,omitempty"`
	Outcome                Outcome          `json:"outcome,omitempty"`
	CrossesFinish          bool             `json:"crossesFinish,omitempty"`
	CompletesLap           bool             `json:"completesLap,omitempty"`
	FinishesRace           bool             `json:"finishesRace,omitempty"`
	TriggersWeatherPoint   bool             `json:"triggersWeatherPoint,omitempty"`
	WeatherPointNumber     int              `json:"weatherPointNumber,omitempty"`
	WearDelta              *WearDelta       `json:"wearDelta,omitempty"`
	CausesAbandonment      bool             `json:"causesAbandonment,omitempty"`
	TriggersRestart        bool             `json:"triggersRestart,omitempty"`
	GravelExitTo           *track.HexCoord  `json:"gravelExitTo,omitempty"`
	CollisionTargetPilotID string           `json:"collisionTargetPilotId,omitempty"`
}

// Standing represents a single ranked entry in the official A-15 classification.
type Standing struct {
	Position     int       `json:"position"`
	PilotID      string    `json:"pilotId"`
	Name         string    `json:"name"`
	Color        string    `json:"color"`
	GridPosition int       `json:"gridPosition"`
	Lap          int       `json:"lap"`
	Status       CarStatus `json:"status"`
	FinishOrder  int       `json:"finishOrder,omitempty"`
	AbandonOrder int       `json:"abandonOrder,omitempty"`
}

// Event represents a typed domain event emitted by the Diretor de Prova.
type Event struct {
	Type               string           `json:"type"`
	PilotID            string           `json:"pilotId,omitempty"`
	TargetPilotID      string           `json:"targetPilotId,omitempty"`
	GridOrder          []string         `json:"gridOrder,omitempty"`
	SunCount           int              `json:"sunCount,omitempty"`
	RainCount          int              `json:"rainCount,omitempty"`
	TireType           TireType         `json:"tireType,omitempty"`
	Weather               WeatherType      `json:"weather,omitempty"`
	ActiveWeatherPoint    int              `json:"activeWeatherPoint,omitempty"`
	TriggerLap            int              `json:"triggerLap,omitempty"`
	Initial               bool             `json:"initial,omitempty"`
	TriggeredByPilotID    string           `json:"triggeredByPilotId,omitempty"`
	TriggeredWeatherPoint int              `json:"triggeredWeatherPoint,omitempty"`
	Dice               []int            `json:"dice,omitempty"`
	Sum                int              `json:"sum,omitempty"`
	Launched           bool             `json:"launched,omitempty"`
	Gear               *int             `json:"gear,omitempty"`
	UseBrake           bool             `json:"useBrake,omitempty"`
	Direction          *int             `json:"direction,omitempty"`
	Steps              *int             `json:"steps,omitempty"`
	From               *track.HexCoord  `json:"from,omitempty"`
	To                 *track.HexCoord  `json:"to,omitempty"`
	Path               []track.HexCoord `json:"path,omitempty"`
	Outcome            Outcome          `json:"outcome,omitempty"`
	CrossedFinish      bool             `json:"crossedFinish,omitempty"`
	WearDelta          *WearDelta       `json:"wearDelta,omitempty"`
	TargetWearDelta    *WearDelta       `json:"targetWearDelta,omitempty"`
	HighSpeed          bool             `json:"highSpeed,omitempty"`
	TriggeredRestart   bool             `json:"triggeredRestart,omitempty"`
	RestartCount       int              `json:"restartCount,omitempty"`
	CausadorAbandoned  bool             `json:"causadorAbandoned,omitempty"`
	GravelExitHex      *track.HexCoord  `json:"gravelExitHex,omitempty"`
	GravelDir          *int             `json:"gravelDir,omitempty"`
	AbandonOrder       int              `json:"abandonOrder,omitempty"`
	Lap                int              `json:"lap,omitempty"`
	TotalLaps          int              `json:"totalLaps,omitempty"`
	TiresWearDelta     int              `json:"tiresWearDelta,omitempty"`
	FinishedRace       bool             `json:"finishedRace,omitempty"`
	Standings             []Standing       `json:"standings,omitempty"`
	Reason                string           `json:"reason,omitempty"`
	PitAction             string           `json:"pitAction,omitempty"`
	RepairTrack           RepairTrack      `json:"repairTrack,omitempty"`
	RepairKind            RepairKind       `json:"repairKind,omitempty"`
	WearBefore            *int             `json:"wearBefore,omitempty"`
	WearAfter             *int             `json:"wearAfter,omitempty"`
	Released              *bool            `json:"released,omitempty"`
}

// WeatherView is the public weather projection included in RaceView.
type WeatherView struct {
	SunCount           int         `json:"sunCount"`
	RainCount          int         `json:"rainCount"`
	SunPct             int         `json:"sunPct"`
	RainPct            int         `json:"rainPct"`
	CurrentWeather     WeatherType `json:"currentWeather"`
	ActiveWeatherPoint int         `json:"activeWeatherPoint"`
	TriggerLap         int         `json:"triggerLap"`
}

// CarView is the public car projection with derived VL, LimiterGear, Progress, and Position.
type CarView struct {
	PilotID        string          `json:"pilotId"`
	Name           string          `json:"name"`
	Color          string          `json:"color"`
	GridPosition   int             `json:"gridPosition"`
	Position       int             `json:"position"`
	Q              int             `json:"q"`
	R              int             `json:"r"`
	Direction      int             `json:"direction"`
	Gear           int             `json:"gear"`
	VL             int             `json:"vl"`
	LimiterGear    *int            `json:"limiterGear"`
	TireMismatch   bool            `json:"tireMismatch"`
	Status         CarStatus       `json:"status"`
	TireType       TireType        `json:"tireType"`
	Wear           WearTracks      `json:"wear"`
	ReserveCar     bool            `json:"reserveCar"`
	Lap            int             `json:"lap"`
	Started        bool            `json:"started"`
	Progress       float64         `json:"progress"`
	LastLaunchRoll []int           `json:"lastLaunchRoll,omitempty"`
	GravelExitHex  *track.HexCoord `json:"gravelExitHex,omitempty"`
	GravelHex      *track.HexCoord `json:"gravelHex,omitempty"`
	GravelDir      *int            `json:"gravelDir,omitempty"`
	FinishOrder    int             `json:"finishOrder,omitempty"`
	AbandonOrder   int             `json:"abandonOrder,omitempty"`
}

// RaceView is the full public snapshot of the race attached to RoomSnapshot.race.
type RaceView struct {
	Phase             Phase       `json:"phase"`
	Subphase          Subphase    `json:"subphase"`
	Round             int         `json:"round"`
	TurnOrder         []string    `json:"turnOrder"`
	ActiveIndex       int         `json:"activeIndex"`
	ActivePilotID     string      `json:"activePilotId"`
	LeaderLap         int         `json:"leaderLap"`
	RestartCount      int         `json:"restartCount"`
	RestartWindowOpen bool        `json:"restartWindowOpen"`
	Weather           WeatherView `json:"weather"`
	Cars              []CarView   `json:"cars"`
	Standings         []Standing  `json:"standings"`
	FinishReason      string      `json:"finishReason,omitempty"`
}

// EngineError carries a structured HTTP status, UPPER_SNAKE code, and PT-BR message.
type EngineError struct {
	HTTPStatus int
	Code       string
	Message    string
	Details    any
}

func (e *EngineError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func errBadRequest(code, msg string) *EngineError {
	return &EngineError{HTTPStatus: http.StatusBadRequest, Code: code, Message: msg}
}

func errConflict(code, msg string) *EngineError {
	return &EngineError{HTTPStatus: http.StatusConflict, Code: code, Message: msg}
}
