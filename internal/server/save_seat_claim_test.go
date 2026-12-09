package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/ebdonato/cockpit-board/internal/assets"
	"github.com/ebdonato/cockpit-board/internal/engine"
	"github.com/ebdonato/cockpit-board/internal/room"
	"github.com/ebdonato/cockpit-board/internal/save"
	"github.com/ebdonato/cockpit-board/internal/server"
	"github.com/ebdonato/cockpit-board/internal/track"
)

type fixedTestClock struct {
	now time.Time
}

func (c *fixedTestClock) Now() time.Time                                { return c.now }
func (c *fixedTestClock) AfterFunc(d time.Duration, f func()) room.Timer { return time.AfterFunc(d, f) }

func setupRaceServerWithAutosave(t *testing.T, primaryDir string, seed int64) (*inMemoryHTTPServer, *server.Server, *room.Room, *save.AutosaveStore) {
	t.Helper()
	lt, err := track.Parse(assets.DefaultTrackJSON())
	if err != nil {
		t.Fatalf("parse embedded track: %v", err)
	}
	r := room.NewWithRNG(lt, &fixedTestClock{now: time.Date(2026, 12, 8, 21, 15, 0, 0, time.UTC)}, engine.NewSeededRNG(seed))
	store := save.NewAutosaveStore(primaryDir, t.TempDir())
	store.Inspect()
	r.SetAutosave(store)

	srv := server.New(r, server.Config{
		Version:  "0.1.0-test",
		Port:     8080,
		ActiveIP: "192.168.1.50",
		LANURLs:  []string{"http://192.168.1.50:8080"},
	})
	ts := startInMemoryServer(t, srv.Handler())
	t.Cleanup(func() {
		srv.Close()
	})
	return ts, srv, r, store
}

func TestSaveExportAllPhasesUndoTruncationAndAutosaveLifecycle(t *testing.T) {
	autosaveDir := t.TempDir()
	ts, _, r, _ := setupRaceServerWithAutosave(t, autosaveDir, 101)

	// Export in Lobby must be rejected (409 NO_ACTIVE_RACE).
	resp, err := ts.Client.Get(ts.URL + "/api/v1/host/save/export")
	if err != nil {
		t.Fatalf("GET export in lobby: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 exporting in Lobby, got %d", resp.StatusCode)
	}

	// Join 2 pilots and start race.
	p1, err := r.JoinPilot("Ayrton", "yellow")
	if err != nil {
		t.Fatalf("join p1: %v", err)
	}
	p2, err := r.JoinPilot("Alain", "red")
	if err != nil {
		t.Fatalf("join p2: %v", err)
	}
	snap, err := r.StartRace()
	if err != nil {
		t.Fatalf("StartRace: %v", err)
	}

	// Autosave should already exist in starting phase!
	autosavePath := filepath.Join(autosaveDir, save.AutosaveFilename)
	if _, err := os.Stat(autosavePath); err != nil {
		t.Fatalf("expected autosave.save.json after StartRace, err=%v", err)
	}

	// Export in starting phase without interrupting Sala.
	resp, err = ts.Client.Get(ts.URL + "/api/v1/host/save/export")
	if err != nil {
		t.Fatalf("GET export in starting: %v", err)
	}
	var startingBytes bytes.Buffer
	_, _ = startingBytes.ReadFrom(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 export in starting, got %d: %s", resp.StatusCode, startingBytes.String())
	}
	cd := resp.Header.Get("Content-Disposition")
	if !strings.Contains(cd, "cockpit-interlagos-f1-20261208-2115.save.json") {
		t.Fatalf("unexpected Content-Disposition: %q", cd)
	}
	if r.Snapshot().Phase != room.PhaseStarting {
		t.Fatalf("export must not interrupt active Sala phase")
	}

	// Execute 1st pilot tire choice, then Undo -> events[] in export & autosave MUST be truncated!
	firstID := r.RaceState().ActivePilotID()
	firstTok := p1.Token
	if firstID == p2.PilotID {
		firstTok = p2.Token
	}
	if _, err := r.ExecutePilotAction(firstTok, snap.Seq, engine.ActionInput{
		Type:     engine.ActionChooseTire,
		TireType: engine.TireSlick,
	}); err != nil {
		t.Fatalf("choose_tire 1: %v", err)
	}

	// Verify tire_chosen is in autosave before Undo.
	rawBeforeUndo, err := os.ReadFile(autosavePath)
	if err != nil {
		t.Fatalf("read autosave before undo: %v", err)
	}
	decBeforeUndo, err := save.DecodeAndValidate(rawBeforeUndo)
	if err != nil {
		t.Fatalf("decode autosave before undo: %v", err)
	}
	if len(decBeforeUndo.Save.Events) != 2 {
		t.Fatalf("expected 2 events (race_started + tire_chosen) before Undo, got %d", len(decBeforeUndo.Save.Events))
	}

	// Undo!
	if _, err := r.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}

	// Both autosave and manual export must now have truncated events[] (length 1: only race_started).
	rawAfterUndo, err := os.ReadFile(autosavePath)
	if err != nil {
		t.Fatalf("read autosave after undo: %v", err)
	}
	decAfterUndo, err := save.DecodeAndValidate(rawAfterUndo)
	if err != nil {
		t.Fatalf("decode autosave after undo: %v", err)
	}
	if len(decAfterUndo.Save.Events) != 1 {
		t.Fatalf("expected events[] truncated to 1 after Undo, got %d", len(decAfterUndo.Save.Events))
	}

	// Finish early -> autosave must be cleared, and manual export in Finished phase still works!
	if _, err := r.FinishRaceEarly(); err != nil {
		t.Fatalf("FinishRaceEarly: %v", err)
	}
	if _, err := os.Stat(autosavePath); !os.IsNotExist(err) {
		t.Fatalf("expected autosave cleared on FinishRaceEarly, stat err=%v", err)
	}

	respFin, err := ts.Client.Get(ts.URL + "/api/v1/host/save/export")
	if err != nil {
		t.Fatalf("GET export in finished: %v", err)
	}
	var finBuf bytes.Buffer
	_, _ = finBuf.ReadFrom(respFin.Body)
	_ = respFin.Body.Close()
	if respFin.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 export in finished phase, got %d", respFin.StatusCode)
	}
	decFin, err := save.DecodeAndValidate(finBuf.Bytes())
	if err != nil || decFin.Race.Phase != engine.PhaseFinished {
		t.Fatalf("expected valid finished save export, err=%v phase=%v", err, decFin)
	}
}

func TestLoadSaveSeatClaimRaceHostControlsAndResumeFlow(t *testing.T) {
	autosaveDir := t.TempDir()
	ts, _, r, _ := setupRaceServerWithAutosave(t, autosaveDir, 202)

	// Start an existing lobby with a connected pilot WS so we can verify automatic transition on save load!
	oldPilot, err := r.JoinPilot("Visitante", "green")
	if err != nil {
		t.Fatalf("join oldPilot: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/v1"
	wsConn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPClient: ts.Client})
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer func() { _ = wsConn.CloseNow() }()

	// Drain initial snapshot and authenticate oldPilot.
	_, _, _ = wsConn.Read(ctx)
	authFrame, _ := json.Marshal(map[string]string{"type": "auth", "token": oldPilot.Token})
	if err := wsConn.Write(ctx, websocket.MessageText, authFrame); err != nil {
		t.Fatalf("ws auth: %v", err)
	}
	_, _, _ = wsConn.Read(ctx) // auth_ok
	_, _, _ = wsConn.Read(ctx) // snapshot

	// 1. Failed load (corrupt JSON) MUST return 400 and NEVER mutate the active Room!
	seqBefore := r.Snapshot().Seq
	badResp, err := ts.Client.Post(ts.URL+"/api/v1/host/save/load", "application/json", strings.NewReader(`{"bad": true`))
	if err != nil {
		t.Fatalf("POST invalid save: %v", err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for corrupt save, got %d", badResp.StatusCode)
	}
	if r.Snapshot().Seq != seqBefore || r.Snapshot().Phase != room.PhaseLobby {
		t.Fatalf("failed save load corrupted active room!")
	}

	// 2. Build a portable save with a CUSTOM embedded track (minimal-oval) + 3 cars (2 active, 1 abandoned)
	//    and intentionally tamper with integrity digest to verify discreet warning without blocking!
	ovalRaw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "contracts", "track", "valid", "minimal-oval.json"))
	if err != nil {
		t.Fatalf("read minimal-oval: %v", err)
	}
	ovalTrack, err := track.Parse(ovalRaw)
	if err != nil {
		t.Fatalf("parse minimal-oval: %v", err)
	}
	savedState := &engine.RaceState{
		Phase:             engine.PhaseRacing,
		Subphase:          engine.SubphaseNone,
		Round:             3,
		TurnOrder:         []string{"pilot-1", "pilot-2"},
		ActiveIndex:       0,
		RestartCount:      0,
		RestartWindowOpen: false,
		Settings: engine.Settings{
			TotalLaps:       5,
			WeatherDeck:     engine.WeatherDeckConfig{Sun: 6, Rain: 6},
			MaxTurnAngleDeg: 60,
			TurnOrder:       engine.TurnOrderFixed,
			FinishRule:      engine.FinishRuleAllFinish,
		},
		Weather: engine.WeatherState{
			InPlayDeck: []engine.WeatherType{
				engine.WeatherSun, engine.WeatherRain, engine.WeatherSun, engine.WeatherSun, engine.WeatherRain,
				engine.WeatherSun, engine.WeatherRain, engine.WeatherRain, engine.WeatherSun, engine.WeatherRain,
			},
			SunCount:           5,
			RainCount:          5,
			CurrentWeather:     engine.WeatherSun,
			ActiveWeatherPoint: 2,
			TriggerLap:         1,
		},
		Cars: []engine.CarState{
			{
				PilotID: "pilot-1", Name: "Ayrton", Color: "yellow", GridPosition: 1,
				Q: 6, R: 0, Direction: 0, Gear: 2, Status: engine.CarStatusRacing,
				TireType: engine.TireSlick, Wear: engine.WearTracks{Suspension: 1, Tires: 1, Spoiler: 0, Brakes: 0},
				ReserveCar: true, Lap: 1, Started: true, MaxSectorReached: 0,
			},
			{
				PilotID: "pilot-2", Name: "Alain", Color: "red", GridPosition: 2,
				Q: 5, R: 0, Direction: 0, Gear: 1, Status: engine.CarStatusRacing,
				TireType: engine.TireSlick, Wear: engine.WearTracks{Suspension: 0, Tires: 0, Spoiler: 0, Brakes: 0},
				ReserveCar: true, Lap: 1, Started: true, MaxSectorReached: 0,
			},
			{
				PilotID: "pilot-3", Name: "Nelson", Color: "blue", GridPosition: 3,
				Q: 4, R: 0, Direction: 0, Gear: 0, Status: engine.CarStatusAbandoned,
				TireType: engine.TireRain, Wear: engine.WearTracks{Suspension: 10, Tires: 2, Spoiler: 1, Brakes: 0},
				ReserveCar: false, Lap: 0, Started: true, MaxSectorReached: 0, AbandonOrder: 1,
			},
		},
		FinishOrder:  []string{},
		AbandonOrder: []string{"pilot-3"},
	}
	saveBytes, err := save.Encode(ovalTrack, savedState, nil, time.Date(2026, 12, 8, 21, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("encode save: %v", err)
	}
	tamperedSave := strings.Replace(string(saveBytes), `"Ayrton"`, `"Senna"`, 1)

	loadResp, err := ts.Client.Post(ts.URL+"/api/v1/host/save/load", "application/json", strings.NewReader(tamperedSave))
	if err != nil {
		t.Fatalf("POST load save: %v", err)
	}
	var loadBody struct {
		Room      room.Snapshot        `json:"room"`
		Integrity save.IntegrityReport `json:"integrity"`
	}
	if err := json.NewDecoder(loadResp.Body).Decode(&loadBody); err != nil {
		t.Fatalf("decode load response: %v", err)
	}
	_ = loadResp.Body.Close()

	if loadResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 loading valid save with mismatched integrity, got %d", loadResp.StatusCode)
	}
	if loadBody.Integrity.Status != save.IntegrityMismatch || loadBody.Integrity.Warning == "" {
		t.Fatalf("expected mismatch integrity warning, got %+v", loadBody.Integrity)
	}
	if loadBody.Room.Phase != room.PhaseSeatClaim || loadBody.Room.TrackID != "oval-teste" {
		t.Fatalf("expected seat_claim phase with embedded custom track oval-teste, got phase=%s track=%s", loadBody.Room.Phase, loadBody.Room.TrackID)
	}

	// Verify old connected pilot WS received SAVE_LOADED invalidation and seat_claim state_update!
	gotInvalidated := false
	gotSeatClaim := false
	for i := 0; i < 4 && (!gotInvalidated || !gotSeatClaim); i++ {
		_, data, err := wsConn.Read(ctx)
		if err != nil {
			t.Fatalf("ws read after save load: %v", err)
		}
		var frame map[string]any
		_ = json.Unmarshal(data, &frame)
		if frame["type"] == "error" {
			errObj := frame["error"].(map[string]any)
			if errObj["code"] == "SAVE_LOADED" {
				gotInvalidated = true
			}
		}
		if frame["type"] == "state_update" {
			rmObj := frame["room"].(map[string]any)
			if rmObj["phase"] == "seat_claim" {
				gotSeatClaim = true
			}
		}
	}
	if !gotInvalidated || !gotSeatClaim {
		t.Fatalf("expected WS SAVE_LOADED=%v and seat_claim=%v", gotInvalidated, gotSeatClaim)
	}

	// Verify GET /api/v1/track now serves the embedded custom track!
	trkResp, err := ts.Client.Get(ts.URL + "/api/v1/track")
	if err != nil {
		t.Fatalf("GET /api/v1/track: %v", err)
	}
	var trkPayload struct {
		TrackHash string `json:"trackHash"`
	}
	_ = json.NewDecoder(trkResp.Body).Decode(&trkPayload)
	_ = trkResp.Body.Close()
	if trkPayload.TrackHash != ovalTrack.Hash {
		t.Fatalf("expected embedded custom track hash %s, got %s", ovalTrack.Hash, trkPayload.TrackHash)
	}

	// 3. Resume must fail (409) while active seats are unclaimed!
	resBlocked, _ := ts.Client.Post(ts.URL+"/api/v1/host/resume", "application/json", nil)
	_ = resBlocked.Body.Close()
	if resBlocked.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 resuming with unclaimed active seats, got %d", resBlocked.StatusCode)
	}

	// 4. Claiming abandoned car pilot-3 must fail (409 SEAT_NOT_ACTIVE) and have open CORS.
	claimAband, _ := ts.Client.Post(ts.URL+"/api/v1/session/claim", "application/json", strings.NewReader(`{"pilotId":"pilot-3"}`))
	_ = claimAband.Body.Close()
	if claimAband.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 claiming abandoned seat, got %d", claimAband.StatusCode)
	}
	if claimAband.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("expected open CORS on /api/v1/session/claim")
	}

	// 5. Concurrent double-claim race on pilot-1 -> exactly 1 succeeds (200), 1 gets 409!
	var wg sync.WaitGroup
	statuses := make([]int, 2)
	tokens := make([]string, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			resp, err := ts.Client.Post(ts.URL+"/api/v1/session/claim", "application/json", strings.NewReader(`{"pilotId":"pilot-1"}`))
			if err != nil {
				return
			}
			defer resp.Body.Close()
			statuses[idx] = resp.StatusCode
			if resp.StatusCode == http.StatusOK {
				var jr room.JoinResult
				_ = json.NewDecoder(resp.Body).Decode(&jr)
				tokens[idx] = jr.Token
			}
		}(i)
	}
	wg.Wait()
	okCount, conflictCount := 0, 0
	var p1Token string
	for i, st := range statuses {
		if st == http.StatusOK {
			okCount++
			p1Token = tokens[i]
		} else if st == http.StatusConflict {
			conflictCount++
		}
	}
	if okCount != 1 || conflictCount != 1 || p1Token == "" {
		t.Fatalf("expected exactly 1 OK and 1 Conflict on double-claim race, got statuses=%v", statuses)
	}

	// 6. Host releases pilot-1 seat (taken by mistake) via DELETE /api/v1/host/pilots/pilot-1, then re-claim works!
	reqRel, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/host/pilots/pilot-1", nil)
	relResp, err := ts.Client.Do(reqRel)
	if err != nil {
		t.Fatalf("DELETE release seat: %v", err)
	}
	_ = relResp.Body.Close()
	if relResp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 releasing seat in seat_claim, got %d", relResp.StatusCode)
	}

	// Re-claim pilot-1 cleanly.
	claim1Resp, _ := ts.Client.Post(ts.URL+"/api/v1/session/claim", "application/json", strings.NewReader(`{"pilotId":"pilot-1"}`))
	var p1Claim room.JoinResult
	_ = json.NewDecoder(claim1Resp.Body).Decode(&p1Claim)
	_ = claim1Resp.Body.Close()
	if claim1Resp.StatusCode != http.StatusOK || p1Claim.Token == "" {
		t.Fatalf("expected 200 re-claiming released seat, got %d", claim1Resp.StatusCode)
	}

	// 7. Host declares manual Abandono for pilot-2 during seat_claim (so only pilot-1 remains active!).
	abandResp, _ := ts.Client.Post(ts.URL+"/api/v1/host/pilots/pilot-2/abandon", "application/json", nil)
	_ = abandResp.Body.Close()
	if abandResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 abandoning pilot-2 in seat_claim, got %d", abandResp.StatusCode)
	}

	// 8. Now all active cars (just pilot-1; pilot-2 & pilot-3 are abandoned) are claimed -> Resume succeeds!
	resOK, err := ts.Client.Post(ts.URL+"/api/v1/host/resume", "application/json", nil)
	if err != nil {
		t.Fatalf("POST resume: %v", err)
	}
	var resumedSnap room.Snapshot
	_ = json.NewDecoder(resOK.Body).Decode(&resumedSnap)
	_ = resOK.Body.Close()
	if resOK.StatusCode != http.StatusOK || resumedSnap.Phase != room.PhaseRacing {
		t.Fatalf("expected 200 and racing phase after resume, got status=%d phase=%s", resOK.StatusCode, resumedSnap.Phase)
	}

	// 9. Verify pilot-1 can immediately execute their saved turn!
	acts := r.AvailableActionsForPilot(p1Claim.Token)
	if len(acts) == 0 {
		t.Fatalf("expected legal actions for pilot-1 immediately after resuming saved race")
	}
	act := acts[0]
	if _, err := r.ExecutePilotAction(p1Claim.Token, resumedSnap.Seq, engine.ActionInput{
		Type:      act.Type,
		ActionID:  act.ActionID,
		Gear:      act.Gear,
		Direction: act.Direction,
		UseBrake:  act.UseBrake,
	}); err != nil {
		t.Fatalf("ExecutePilotAction after resume failed: %v", err)
	}
}

func TestFinishedSaveOpensDirectlyReadOnlyAndBootAutosaveRecovery(t *testing.T) {
	autosaveDir := t.TempDir()

	// Seed a valid autosave file on disk BEFORE booting server (simulating crash recovery).
	ovalRaw, _ := os.ReadFile(filepath.Join("..", "..", "testdata", "contracts", "track", "valid", "minimal-oval.json"))
	ovalTrack, _ := track.Parse(ovalRaw)
	st, _, _ := engine.NewRace(ovalTrack, []engine.PilotInput{
		{ID: "pilot-1", Name: "Ayrton", Color: "yellow"},
	}, engine.Settings{
		TotalLaps:       3,
		WeatherDeck:     engine.WeatherDeckConfig{Sun: 6, Rain: 6},
		MaxTurnAngleDeg: 60,
		TurnOrder:       engine.TurnOrderFixed,
		FinishRule:      engine.FinishRuleAllFinish,
	}, engine.NewSeededRNG(9))
	activeSaveBytes, _ := save.Encode(ovalTrack, st, nil, time.Date(2026, 12, 8, 21, 10, 0, 0, time.UTC))
	if err := os.WriteFile(filepath.Join(autosaveDir, save.AutosaveFilename), activeSaveBytes, 0o644); err != nil {
		t.Fatalf("seed autosave: %v", err)
	}

	ts, srv, _, _ := setupRaceServerWithAutosave(t, autosaveDir, 303)

	// GET /api/v1/host/autosave reports available=true and emits NO permissive CORS!
	resp, err := ts.Client.Get(ts.URL + "/api/v1/host/autosave")
	if err != nil {
		t.Fatalf("GET autosave: %v", err)
	}
	var status save.AutosaveStatus
	_ = json.NewDecoder(resp.Body).Decode(&status)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !status.Available || status.Summary == nil {
		t.Fatalf("expected available autosave on boot, got status=%d body=%+v", resp.StatusCode, status)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("host autosave route must NEVER emit permissive CORS")
	}

	// Non-loopback host access must be blocked with 403!
	lanReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.50:8080/api/v1/host/autosave", nil)
	lanReq.RemoteAddr = "192.168.1.99:55555"
	lanRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(lanRec, lanReq)
	if lanRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for LAN access to /api/v1/host/autosave, got %d", lanRec.Code)
	}

	// POST /api/v1/host/autosave/resume loads into seat_claim!
	resResp, err := ts.Client.Post(ts.URL+"/api/v1/host/autosave/resume", "application/json", nil)
	if err != nil {
		t.Fatalf("POST autosave resume: %v", err)
	}
	var loadBody struct {
		Room room.Snapshot `json:"room"`
	}
	_ = json.NewDecoder(resResp.Body).Decode(&loadBody)
	_ = resResp.Body.Close()
	if resResp.StatusCode != http.StatusOK || loadBody.Room.Phase != room.PhaseSeatClaim {
		t.Fatalf("expected 200 seat_claim on autosave resume, got %d phase=%s", resResp.StatusCode, loadBody.Room.Phase)
	}

	// Load a finished save fixture -> opens directly in finished phase (NO seat_claim)!
	finRaw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "contracts", "save", "valid", "finished-empty-events.save.json"))
	if err != nil {
		t.Fatalf("read finished fixture: %v", err)
	}
	finResp, err := ts.Client.Post(ts.URL+"/api/v1/host/save/load", "application/json", bytes.NewReader(finRaw))
	if err != nil {
		t.Fatalf("POST finished save: %v", err)
	}
	var finBody struct {
		Room room.Snapshot `json:"room"`
	}
	_ = json.NewDecoder(finResp.Body).Decode(&finBody)
	_ = finResp.Body.Close()
	if finResp.StatusCode != http.StatusOK || finBody.Room.Phase != room.PhaseFinished {
		t.Fatalf("expected finished save to open directly in finished phase, got status=%d phase=%s", finResp.StatusCode, finBody.Room.Phase)
	}
}

func TestCorruptAutosaveBootAndDiscardAndOversizedSaveRejected(t *testing.T) {
	autosaveDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(autosaveDir, save.AutosaveFilename), []byte(`{corrupt`), 0o644); err != nil {
		t.Fatalf("write corrupt autosave: %v", err)
	}

	ts, _, r, _ := setupRaceServerWithAutosave(t, autosaveDir, 404)
	if r.Snapshot().Phase != room.PhaseLobby {
		t.Fatalf("expected normal Lobby boot on corrupt autosave, got %s", r.Snapshot().Phase)
	}

	// GET /api/v1/host/autosave reports corrupt=true with PT-BR message.
	resp, err := ts.Client.Get(ts.URL + "/api/v1/host/autosave")
	if err != nil {
		t.Fatalf("GET autosave: %v", err)
	}
	var st save.AutosaveStatus
	_ = json.NewDecoder(resp.Body).Decode(&st)
	_ = resp.Body.Close()
	if !st.Corrupt || st.Available || st.CorruptError == "" {
		t.Fatalf("expected corrupt=true available=false, got %+v", st)
	}

	// DELETE /api/v1/host/autosave discards corrupt file cleanly.
	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/host/autosave", nil)
	delResp, err := ts.Client.Do(delReq)
	if err != nil {
		t.Fatalf("DELETE autosave: %v", err)
	}
	var after save.AutosaveStatus
	_ = json.NewDecoder(delResp.Body).Decode(&after)
	_ = delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK || after.Corrupt || after.Available {
		t.Fatalf("expected clean autosave status after discard, got status=%d body=%+v", delResp.StatusCode, after)
	}

	// Upload > 2MB returns 413 SAVE_TOO_LARGE and leaves Room untouched.
	big := bytes.Repeat([]byte("a"), save.MaxFileSizeBytes+10)
	bigResp, err := ts.Client.Post(ts.URL+"/api/v1/host/save/load", "application/json", bytes.NewReader(big))
	if err != nil {
		t.Fatalf("POST oversized save: %v", err)
	}
	_ = bigResp.Body.Close()
	if bigResp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for >2MB save, got %d", bigResp.StatusCode)
	}
}
