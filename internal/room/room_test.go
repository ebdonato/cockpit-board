package room_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/ebdonato/cockpit-board/internal/assets"
	"github.com/ebdonato/cockpit-board/internal/room"
	"github.com/ebdonato/cockpit-board/internal/track"
)

type fakeTimer struct {
	clk      *fakeClock
	fireAt   time.Time
	fn       func()
	stopped  bool
	fired    bool
}

func (t *fakeTimer) Stop() bool {
	t.clk.mu.Lock()
	defer t.clk.mu.Unlock()
	if t.stopped || t.fired {
		return false
	}
	t.stopped = true
	return true
}

type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) room.Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	ft := &fakeTimer{clk: c, fireAt: c.now.Add(d), fn: f}
	c.timers = append(c.timers, ft)
	return ft
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	var ready []*fakeTimer
	for _, t := range c.timers {
		if !t.stopped && !t.fired && !t.fireAt.After(c.now) {
			t.fired = true
			ready = append(ready, t)
		}
	}
	c.mu.Unlock()

	for _, t := range ready {
		t.fn()
	}
}

func mustDefaultTrack(t *testing.T) *track.LoadedTrack {
	t.Helper()
	lt, err := track.Parse(assets.DefaultTrackJSON())
	if err != nil {
		t.Fatalf("parse default track: %v", err)
	}
	return lt
}

func TestRoomLobbyLifecyclePilotsColorsAndSettings(t *testing.T) {
	clk := newFakeClock()
	r := room.New(mustDefaultTrack(t), clk)

	snap := r.Snapshot()
	if snap.Phase != room.PhaseLobby || snap.Seq != 0 {
		t.Fatalf("expected lobby seq=0, got phase=%s seq=%d", snap.Phase, snap.Seq)
	}
	if snap.Settings.TotalLaps != 7 || snap.Settings.WeatherDeck.Sun != 6 || snap.Settings.WeatherDeck.Rain != 6 ||
		snap.Settings.MaxTurnAngleDeg != 60 || snap.Settings.TurnOrder != room.TurnOrderFixed || snap.Settings.FinishRule != room.FinishRuleAllFinish {
		t.Fatalf("unexpected default settings: %+v", snap.Settings)
	}

	// Join 1st pilot
	p1, err := r.JoinPilot("  Ayrton  ", "yellow")
	if err != nil {
		t.Fatalf("join p1: %v", err)
	}
	if p1.Pilot.Name != "Ayrton" || p1.Pilot.Color != "yellow" || len(p1.Token) < 32 {
		t.Fatalf("unexpected join result: %+v", p1)
	}

	// Duplicate color rejected
	if _, err := r.JoinPilot("Alain", "yellow"); err == nil {
		t.Fatal("expected duplicate color error")
	}

	// Join remaining 5 colors up to 6 pilots
	colors := []string{"blue", "red", "green", "orange", "white"}
	for i, c := range colors {
		if _, err := r.JoinPilot("Piloto "+c, c); err != nil {
			t.Fatalf("join pilot %d (%s): %v", i+2, c, err)
		}
	}

	// 7th pilot rejected (room full)
	if _, err := r.JoinPilot("Extra", "blue"); err == nil {
		t.Fatal("expected room full error for 7th pilot")
	}

	// Host removes one pilot to free a color
	snap = r.Snapshot()
	if len(snap.Pilots) != 6 {
		t.Fatalf("expected 6 pilots, got %d", len(snap.Pilots))
	}
	if err := r.RemovePilot(snap.Pilots[5].ID); err != nil {
		t.Fatalf("remove pilot: %v", err)
	}

	// Pilot 1 updates name and switches to newly freed white color
	newName := "Senna"
	newColor := "white"
	updated, err := r.UpdatePilotProfile(p1.Token, room.ProfilePatch{Name: &newName, Color: &newColor})
	if err != nil {
		t.Fatalf("update profile: %v", err)
	}
	if updated.Name != "Senna" || updated.Color != "white" {
		t.Fatalf("unexpected updated profile: %+v", updated)
	}

	// Host updates all 5 room settings
	laps := 12
	angle := 120
	order := room.TurnOrderDynamic
	finish := room.FinishRuleFirstCrosses
	deck := &room.WeatherDeckConfig{Sun: 9, Rain: 3}
	st, err := r.UpdateSettings(room.SettingsPatch{
		TotalLaps:       &laps,
		WeatherDeck:     deck,
		MaxTurnAngleDeg: &angle,
		TurnOrder:       &order,
		FinishRule:      &finish,
	})
	if err != nil {
		t.Fatalf("update settings: %v", err)
	}
	if st.TotalLaps != 12 || st.WeatherDeck.Sun != 9 || st.WeatherDeck.Rain != 3 ||
		st.MaxTurnAngleDeg != 120 || st.TurnOrder != room.TurnOrderDynamic || st.FinishRule != room.FinishRuleFirstCrosses {
		t.Fatalf("unexpected settings after update: %+v", st)
	}

	// Invalid weather deck sum != 12 rejected
	badDeck := &room.WeatherDeckConfig{Sun: 7, Rain: 7}
	if _, err := r.UpdateSettings(room.SettingsPatch{WeatherDeck: badDeck}); err == nil {
		t.Fatal("expected error for weather deck sum != 12")
	}

	// Pilot leaves voluntarily
	if err := r.LeavePilot(p1.Token); err != nil {
		t.Fatalf("leave pilot: %v", err)
	}
	if _, ok := r.AuthenticatePilot(p1.Token); ok {
		t.Fatal("expected token to be invalidated after LeavePilot")
	}
}

// Expected PT-BR messages of the Equipe-related DomainErrors.
const (
	msgInvalidEquipe      = "Equipe inválida. Escolha uma das 11 Equipes oficiais."
	msgEquipeTaken        = "A Equipe escolhida já está ocupada por outro Piloto."
	msgProfileOnlyInLobby = "Nome e Equipe só podem ser editados enquanto a Sala estiver no Lobby."
	msgRoomFull           = "A Sala já atingiu o limite máximo de 6 Pilotos."
)

func requireDomainError(t *testing.T, err error, code, msg string) {
	t.Helper()
	var de *room.DomainError
	if !errors.As(err, &de) {
		t.Fatalf("expected DomainError %s, got %v", code, err)
	}
	if de.Code != code || de.Message != msg {
		t.Fatalf("expected %s %q, got %s %q", code, msg, de.Code, de.Message)
	}
}

func TestRoomRejectsInvalidAndTakenEquipeWithEquipeMessages(t *testing.T) {
	r := room.New(mustDefaultTrack(t), newFakeClock())

	_, err := r.JoinPilot("Ayrton", "magenta")
	requireDomainError(t, err, "INVALID_COLOR", msgInvalidEquipe)

	p1, err := r.JoinPilot("Ayrton", "red")
	if err != nil {
		t.Fatalf("join p1: %v", err)
	}
	_, err = r.JoinPilot("Alain", "red")
	requireDomainError(t, err, "COLOR_ALREADY_TAKEN", msgEquipeTaken)

	p2, err := r.JoinPilot("Alain", "blue")
	if err != nil {
		t.Fatalf("join p2: %v", err)
	}
	taken := "red"
	_, err = r.UpdatePilotProfile(p2.Token, room.ProfilePatch{Color: &taken})
	requireDomainError(t, err, "COLOR_ALREADY_TAKEN", msgEquipeTaken)

	invalid := "magenta"
	_, err = r.UpdatePilotProfile(p1.Token, room.ProfilePatch{Color: &invalid})
	requireDomainError(t, err, "INVALID_COLOR", msgInvalidEquipe)

	if _, err := r.StartRace(); err != nil {
		t.Fatalf("start race: %v", err)
	}
	free := "green"
	_, err = r.UpdatePilotProfile(p1.Token, room.ProfilePatch{Color: &free})
	requireDomainError(t, err, "ROOM_NOT_IN_LOBBY", msgProfileOnlyInLobby)
}

func TestRoomAcceptsAllElevenEquipesKeepsExclusivityAndSixPilotCap(t *testing.T) {
	// Canonical order: Ferraro, Willano, Renoude, Mequiloren, Lutus, Raza, Purple Cow, Maria Chave, Alpino, Jaguatirica, Merelles.
	equipes := []string{"red", "blue", "yellow", "orange", "black", "white", "purple", "pink", "brown", "green", "gray"}
	for _, c := range equipes {
		t.Run(c, func(t *testing.T) {
			r := room.New(mustDefaultTrack(t), newFakeClock())
			p, err := r.JoinPilot("Ayrton", c)
			if err != nil {
				t.Fatalf("join with %s: %v", c, err)
			}
			if p.Pilot.Color != c {
				t.Fatalf("expected color %s, got %s", c, p.Pilot.Color)
			}
			_, err = r.JoinPilot("Alain", c)
			requireDomainError(t, err, "COLOR_ALREADY_TAKEN", msgEquipeTaken)
		})
	}

	r := room.New(mustDefaultTrack(t), newFakeClock())
	for i, c := range []string{"black", "purple", "pink", "brown", "red", "blue"} {
		if _, err := r.JoinPilot("Piloto "+c, c); err != nil {
			t.Fatalf("join pilot %d (%s): %v", i+1, c, err)
		}
	}
	_, err := r.JoinPilot("Extra", "green")
	requireDomainError(t, err, "ROOM_FULL", msgRoomFull)

	if err := r.RemovePilot(r.Snapshot().Pilots[5].ID); err != nil {
		t.Fatalf("remove pilot: %v", err)
	}
	p, err := r.JoinPilot("Novo", "green")
	if err != nil {
		t.Fatalf("join after removal: %v", err)
	}
	brown := "brown"
	_, err = r.UpdatePilotProfile(p.Token, room.ProfilePatch{Color: &brown})
	requireDomainError(t, err, "COLOR_ALREADY_TAKEN", msgEquipeTaken)
}

func TestPresenceGracePeriodMultiSocketAndNoSeqIncrement(t *testing.T) {
	clk := newFakeClock()
	r := room.New(mustDefaultTrack(t), clk)

	p1, err := r.JoinPilot("Niki", "red")
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	seqBefore := r.Snapshot().Seq

	var mu sync.Mutex
	var presences []room.PresenceEvent
	unsub := r.Subscribe(func(n room.Notification) {
		if n.Presence != nil {
			mu.Lock()
			presences = append(presences, *n.Presence)
			mu.Unlock()
		}
	})
	defer unsub()

	// Socket 1 connects -> connected=true, seq unchanged
	s1, _, ok := r.ConnectPilotSocket(p1.Token)
	if !ok {
		t.Fatal("expected socket 1 auth to succeed")
	}
	if r.Snapshot().Seq != seqBefore {
		t.Fatalf("presence connect must not increment seq: got %d want %d", r.Snapshot().Seq, seqBefore)
	}
	if !r.Snapshot().Pilots[0].Connected {
		t.Fatal("expected pilot to be connected after socket 1")
	}

	// Socket 2 connects for same pilot
	s2, _, ok := r.ConnectPilotSocket(p1.Token)
	if !ok {
		t.Fatal("expected socket 2 auth to succeed")
	}

	// Socket 1 disconnects -> still connected because socket 2 is open
	r.DisconnectPilotSocket(s1)
	clk.Advance(10 * time.Second)
	if !r.Snapshot().Pilots[0].Connected {
		t.Fatal("pilot must remain connected while socket 2 is open")
	}

	// Socket 2 disconnects -> grace period (~4s) starts; still connected at 3.5s
	r.DisconnectPilotSocket(s2)
	clk.Advance(3500 * time.Millisecond)
	if !r.Snapshot().Pilots[0].Connected {
		t.Fatal("pilot must remain connected inside 4s grace window")
	}

	// Reconnect inside grace window cancels disconnect
	s3, _, ok := r.ConnectPilotSocket(p1.Token)
	if !ok {
		t.Fatal("expected socket 3 auth to succeed")
	}
	clk.Advance(5 * time.Second)
	if !r.Snapshot().Pilots[0].Connected {
		t.Fatal("reconnecting inside grace window must cancel disconnect")
	}

	// Disconnect socket 3 and let full 4s elapse -> becomes disconnected, seq still unchanged
	r.DisconnectPilotSocket(s3)
	clk.Advance(4 * time.Second)
	if r.Snapshot().Pilots[0].Connected {
		t.Fatal("pilot should be disconnected after 4s grace period")
	}
	if r.Snapshot().Seq != seqBefore {
		t.Fatalf("presence disconnect must not increment seq: got %d want %d", r.Snapshot().Seq, seqBefore)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(presences) != 2 || !presences[0].Connected || presences[1].Connected {
		t.Fatalf("expected exactly [true, false] presence events, got %+v", presences)
	}
}

func TestLeavePilotEmitsSessionInvalidatedInLobbyAndRace(t *testing.T) {
	r := room.New(mustDefaultTrack(t), newFakeClock())

	var mu sync.Mutex
	var invalidated []*room.SessionInvalidatedNotification
	r.Subscribe(func(n room.Notification) {
		if n.SessionInvalidated != nil {
			mu.Lock()
			invalidated = append(invalidated, n.SessionInvalidated)
			mu.Unlock()
		}
	})

	// 1. LeavePilot in Lobby emits SessionInvalidated with revoked token
	p1, err := r.JoinPilot("Ayrton", "yellow")
	if err != nil {
		t.Fatalf("join p1: %v", err)
	}
	if err := r.LeavePilot(p1.Token); err != nil {
		t.Fatalf("LeavePilot lobby: %v", err)
	}

	mu.Lock()
	gotLobby := len(invalidated)
	var lobbyTok string
	if gotLobby > 0 && len(invalidated[0].Tokens) > 0 {
		lobbyTok = invalidated[0].Tokens[0]
	}
	mu.Unlock()
	if gotLobby != 1 || lobbyTok != p1.Token {
		t.Fatalf("expected SessionInvalidated for lobby LeavePilot token=%q, got count=%d tok=%q", p1.Token, gotLobby, lobbyTok)
	}

	// 2. LeavePilot outside Lobby (in Starting/Racing) also emits SessionInvalidated
	p2, err := r.JoinPilot("Alain", "red")
	if err != nil {
		t.Fatalf("join p2: %v", err)
	}
	if _, err := r.StartRace(); err != nil {
		t.Fatalf("StartRace: %v", err)
	}
	if err := r.LeavePilot(p2.Token); err != nil {
		t.Fatalf("LeavePilot race: %v", err)
	}

	mu.Lock()
	gotRace := len(invalidated)
	var raceTok string
	if gotRace > 1 && len(invalidated[1].Tokens) > 0 {
		raceTok = invalidated[1].Tokens[0]
	}
	mu.Unlock()
	if gotRace != 2 || raceTok != p2.Token {
		t.Fatalf("expected SessionInvalidated for race LeavePilot token=%q, got count=%d tok=%q", p2.Token, gotRace, raceTok)
	}
}
