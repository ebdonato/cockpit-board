package server_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ebdonato/cockpit-board/internal/assets"
	"github.com/ebdonato/cockpit-board/internal/room"
	"github.com/ebdonato/cockpit-board/internal/server"
	"github.com/ebdonato/cockpit-board/internal/track"
)

func newServerWithTracksDir(t *testing.T, tracksDir string) (*server.Server, *room.Room) {
	t.Helper()
	lt, err := track.Parse(assets.DefaultTrackJSON())
	if err != nil {
		t.Fatalf("parse default track: %v", err)
	}
	r := room.New(lt, newTestClock())
	srv := server.New(r, server.Config{
		Version:   "0.1.0-test",
		Port:      8080,
		ActiveIP:  "192.168.1.25",
		LANURLs:   []string{"http://192.168.1.25:8080"},
		TracksDir: tracksDir,
	})
	t.Cleanup(srv.Close)
	return srv, r
}

func TestHostTracksDiscoverySelectAndPublicRoutes(t *testing.T) {
	dir := t.TempDir()
	monzaRaw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "contracts", "track", "valid", "monza-pointy.json"))
	if err != nil {
		t.Fatalf("read monza fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "monza.track.json"), monzaRaw, 0o600); err != nil {
		t.Fatalf("write monza: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "quebrada.track.json"), []byte(`{"schemaVersion": 99}`), 0o600); err != nil {
		t.Fatalf("write invalid track: %v", err)
	}

	srv, rm := newServerWithTracksDir(t, dir)

	// 1. Host lists tracks -> sees embedded interlagos + discovered monza + invalid diagnostic
	req := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/v1/host/tracks", nil)
	req.RemoteAddr = "127.0.0.1:50100"
	req.Host = "localhost:8080"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/host/tracks got %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("host route must not emit permissive CORS, got %q", got)
	}

	var hostList struct {
		ActiveTrackID string                         `json:"activeTrackId"`
		Tracks        []track.TrackSummary           `json:"tracks"`
		InvalidTracks []track.InvalidTrackDiagnostic `json:"invalidTracks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &hostList); err != nil {
		t.Fatalf("decode host tracks: %v", err)
	}
	if hostList.ActiveTrackID != "interlagos-f1" {
		t.Errorf("activeTrackId = %q, want interlagos-f1", hostList.ActiveTrackID)
	}
	if len(hostList.Tracks) != 2 {
		t.Fatalf("got %d valid tracks, want 2", len(hostList.Tracks))
	}
	if len(hostList.InvalidTracks) != 1 || hostList.InvalidTracks[0].FileName != "quebrada.track.json" {
		t.Errorf("expected invalid diagnostic for quebrada.track.json, got %+v", hostList.InvalidTracks)
	}

	// 2. LAN client is blocked from /api/v1/host/tracks
	lanReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.25:8080/api/v1/host/tracks", nil)
	lanReq.RemoteAddr = "192.168.1.99:50100"
	lanReq.Host = "192.168.1.25:8080"
	lanRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(lanRec, lanReq)
	if lanRec.Code != http.StatusForbidden {
		t.Fatalf("LAN GET /api/v1/host/tracks got %d, want 403", lanRec.Code)
	}

	// 3. Public GET /api/v1/tracks & GET /api/v1/tracks/{id} work with open CORS
	pubReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.25:8080/api/v1/tracks", nil)
	pubReq.RemoteAddr = "192.168.1.99:50101"
	pubRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(pubRec, pubReq)
	if pubRec.Code != http.StatusOK || pubRec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("GET /api/v1/tracks got %d, CORS=%q", pubRec.Code, pubRec.Header().Get("Access-Control-Allow-Origin"))
	}

	getByIDReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.25:8080/api/v1/tracks/monza-pointy-custom", nil)
	getByIDRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(getByIDRec, getByIDReq)
	if getByIDRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/tracks/monza-pointy-custom got %d: %s", getByIDRec.Code, getByIDRec.Body.String())
	}

	notFoundReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.25:8080/api/v1/tracks/inexistente", nil)
	notFoundRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(notFoundRec, notFoundReq)
	if notFoundRec.Code != http.StatusNotFound {
		t.Fatalf("GET unknown track got %d, want 404", notFoundRec.Code)
	}

	// 4. Host selects Monza in Lobby -> room snapshot & GET /api/v1/track update
	selReq := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/v1/host/tracks/select", bytes.NewBufferString(`{"trackId":"monza-pointy-custom"}`))
	selReq.RemoteAddr = "127.0.0.1:50102"
	selReq.Host = "localhost:8080"
	selRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(selRec, selReq)
	if selRec.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/host/tracks/select got %d: %s", selRec.Code, selRec.Body.String())
	}
	var snap room.Snapshot
	if err := json.Unmarshal(selRec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if snap.TrackID != "monza-pointy-custom" || snap.Seq == 0 {
		t.Errorf("expected trackId=monza-pointy-custom and seq>0, got %+v", snap)
	}

	// GET /api/v1/track now returns monza geometry and matching trackHash
	trReq := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/v1/track", nil)
	trRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(trRec, trReq)
	var trResp struct {
		TrackHash string           `json:"trackHash"`
		Track     track.Definition `json:"track"`
	}
	if err := json.Unmarshal(trRec.Body.Bytes(), &trResp); err != nil {
		t.Fatalf("decode /api/v1/track: %v", err)
	}
	if trResp.Track.ID != "monza-pointy-custom" || trResp.TrackHash != snap.TrackHash {
		t.Errorf("GET /api/v1/track mismatch: id=%q hash=%q vs snap hash=%q", trResp.Track.ID, trResp.TrackHash, snap.TrackHash)
	}

	// 5. Cannot switch tracks once race has started
	rm.SetPhase(room.PhaseRacing)
	selReq2 := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/v1/host/tracks/select", bytes.NewBufferString(`{"trackId":"interlagos-f1"}`))
	selReq2.RemoteAddr = "127.0.0.1:50103"
	selReq2.Host = "localhost:8080"
	selRec2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(selRec2, selReq2)
	if selRec2.Code != http.StatusConflict {
		t.Fatalf("select outside Lobby got %d, want 409", selRec2.Code)
	}
}

func TestHostTrackUploadJSONMultipartAndValidationErrors(t *testing.T) {
	srv, _ := newServerWithTracksDir(t, t.TempDir())

	monacoRaw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "contracts", "track", "valid", "monaco-palette.json"))
	if err != nil {
		t.Fatalf("read monaco fixture: %v", err)
	}

	// 1. Raw JSON upload activates valid track in Lobby
	req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/v1/host/tracks/upload", bytes.NewReader(monacoRaw))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:50200"
	req.Host = "localhost:8080"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST upload raw JSON got %d: %s", rec.Code, rec.Body.String())
	}
	var upResp struct {
		Track track.TrackSummary `json:"track"`
		Room  room.Snapshot      `json:"room"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &upResp); err != nil {
		t.Fatalf("decode upload response: %v", err)
	}
	if upResp.Track.ID != "monaco-street-custom" || upResp.Room.TrackID != "monaco-street-custom" {
		t.Errorf("unexpected upload response: %+v", upResp)
	}

	// 2. Multipart file upload works too
	monzaRaw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "contracts", "track", "valid", "monza-pointy.json"))
	if err != nil {
		t.Fatalf("read monza fixture: %v", err)
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "monza.track.json")
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	_, _ = fw.Write(monzaRaw)
	_ = mw.Close()

	mpReq := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/v1/host/tracks/upload", &body)
	mpReq.Header.Set("Content-Type", mw.FormDataContentType())
	mpReq.RemoteAddr = "127.0.0.1:50201"
	mpReq.Host = "localhost:8080"
	mpRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(mpRec, mpReq)
	if mpRec.Code != http.StatusCreated {
		t.Fatalf("POST upload multipart got %d: %s", mpRec.Code, mpRec.Body.String())
	}

	// 3. Invalid track upload returns 400 with structured PT-BR validation errors
	badReq := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/v1/host/tracks/upload", bytes.NewBufferString(`{"schemaVersion": 99}`))
	badReq.Header.Set("Content-Type", "application/json")
	badReq.RemoteAddr = "127.0.0.1:50202"
	badReq.Host = "localhost:8080"
	badRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid upload got %d, want 400: %s", badRec.Code, badRec.Body.String())
	}
	var errEnv struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Details struct {
				Errors []track.ValidationError `json:"errors"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(badRec.Body.Bytes(), &errEnv); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}
	if errEnv.Error.Code != "INVALID_TRACK" || len(errEnv.Error.Details.Errors) == 0 {
		t.Errorf("expected INVALID_TRACK with detailed errors, got %+v", errEnv)
	}

	// 4. Oversized track (> 1 MiB) rejected with 413 FILE_TOO_LARGE
	bigReq := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/v1/host/tracks/upload", bytes.NewReader(bytes.Repeat([]byte(" "), track.MaxFileSizeBytes+64)))
	bigReq.Header.Set("Content-Type", "application/json")
	bigReq.RemoteAddr = "127.0.0.1:50203"
	bigReq.Host = "localhost:8080"
	bigRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(bigRec, bigReq)
	if bigRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized upload got %d, want 413: %s", bigRec.Code, bigRec.Body.String())
	}

	// 5. LAN upload blocked by host guard
	lanReq := httptest.NewRequest(http.MethodPost, "http://192.168.1.25:8080/api/v1/host/tracks/upload", bytes.NewReader(monacoRaw))
	lanReq.RemoteAddr = "192.168.1.88:50204"
	lanReq.Host = "192.168.1.25:8080"
	lanRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(lanRec, lanReq)
	if lanRec.Code != http.StatusForbidden {
		t.Fatalf("LAN upload got %d, want 403", lanRec.Code)
	}
}
