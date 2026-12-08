package server

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/ebdonato/cockpit-board/internal/room"
	"github.com/ebdonato/cockpit-board/internal/track"
)

// maxTrackUploadHTTPBytes caps the HTTP request body (multipart wrapper overhead around the 1 MiB track file).
const maxTrackUploadHTTPBytes = 2 << 20

type publicTracksListResponse struct {
	ActiveTrackID string               `json:"activeTrackId"`
	Tracks        []track.TrackSummary `json:"tracks"`
}

type hostTracksListResponse struct {
	ActiveTrackID string                         `json:"activeTrackId"`
	Tracks        []track.TrackSummary           `json:"tracks"`
	InvalidTracks []track.InvalidTrackDiagnostic `json:"invalidTracks"`
}

type hostTrackSelectRequest struct {
	TrackID string `json:"trackId"`
}

type hostTrackUploadResponse struct {
	Track track.TrackSummary `json:"track"`
	Room  room.Snapshot      `json:"room"`
}

type trackValidateResponse struct {
	Valid  bool                    `json:"valid"`
	Track  *track.TrackSummary     `json:"track,omitempty"`
	Errors []track.ValidationError `json:"errors,omitempty"`
}

func (s *Server) activeTrackID() string {
	if lt := s.room.Track(); lt != nil {
		return lt.Def.ID
	}
	return ""
}

func (s *Server) handleTracksList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	summaries, _ := s.catalog.List()
	writeJSON(w, http.StatusOK, publicTracksListResponse{
		ActiveTrackID: s.activeTrackID(),
		Tracks:        summaries,
	})
}

func (s *Server) handleTrackByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	lt, ok := s.catalog.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "TRACK_NOT_FOUND", "Pista não encontrada no catálogo.", nil)
		return
	}
	writeJSON(w, http.StatusOK, trackResponse{
		TrackHash: lt.Hash,
		Track:     lt.RawJSON,
	})
}

func (s *Server) handleHostTracksList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	s.catalog.Discover()
	summaries, invalid := s.catalog.List()
	if invalid == nil {
		invalid = []track.InvalidTrackDiagnostic{}
	}
	writeJSON(w, http.StatusOK, hostTracksListResponse{
		ActiveTrackID: s.activeTrackID(),
		Tracks:        summaries,
		InvalidTracks: invalid,
	})
}

func (s *Server) handleHostTracksSelect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	var req hostTrackSelectRequest
	if err := decodeStrictJSON(r.Body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "Corpo JSON inválido ao selecionar a Pista.", nil)
		return
	}
	req.TrackID = strings.TrimSpace(req.TrackID)
	if req.TrackID == "" {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "Informe o identificador da Pista (trackId).", nil)
		return
	}
	lt, ok := s.catalog.Get(req.TrackID)
	if !ok {
		s.catalog.Discover()
		lt, ok = s.catalog.Get(req.TrackID)
	}
	if !ok {
		writeError(w, http.StatusNotFound, "TRACK_NOT_FOUND", "Pista não encontrada no catálogo do Anfitrião.", nil)
		return
	}
	snap, err := s.room.SelectTrack(lt)
	if err != nil {
		writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleHostTracksUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}

	raw, err := readUploadedTrackBytes(w, r)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE",
				"O envio excedeu o limite máximo permitido para arquivo de Pista (1 MB).", nil)
			return
		}
		writeError(w, http.StatusBadRequest, "INVALID_UPLOAD", err.Error(), nil)
		return
	}

	if len(raw) > track.MaxFileSizeBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE",
			"O arquivo de Pista excede o limite máximo permitido de 1 MB.",
			map[string]any{
				"errors": []track.ValidationError{{
					Code:    "FILE_TOO_LARGE",
					Message: "O arquivo de Pista excede o limite máximo permitido de 1 MB.",
					Element: "file",
				}},
			})
		return
	}

	loaded, err := s.catalog.RegisterUploaded(raw)
	if err != nil {
		var report *track.ValidationReportError
		if errors.As(err, &report) {
			status := http.StatusBadRequest
			code := "INVALID_TRACK"
			if len(report.Errors) == 1 && report.Errors[0].Code == "FILE_TOO_LARGE" {
				status = http.StatusRequestEntityTooLarge
				code = "FILE_TOO_LARGE"
			}
			writeError(w, status, code, "A Pista enviada contém erros de validação e foi rejeitada.", map[string]any{
				"errors": report.Errors,
			})
			return
		}
		writeError(w, http.StatusBadRequest, "INVALID_TRACK", "Não foi possível validar o arquivo de Pista enviado.", nil)
		return
	}

	snap := s.room.Snapshot()
	if snap.Phase == room.PhaseLobby {
		updated, err := s.room.SelectTrack(loaded)
		if err == nil {
			snap = updated
		}
	}

	writeJSON(w, http.StatusCreated, hostTrackUploadResponse{
		Track: track.Summarize(loaded, "upload", ""),
		Room:  snap,
	})
}

func (s *Server) handleTracksValidate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Método HTTP não permitido nesta rota.", nil)
		return
	}
	raw, err := readUploadedTrackBytes(w, r)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE",
				"O envio excedeu o limite máximo permitido para arquivo de Pista (1 MB).", nil)
			return
		}
		writeError(w, http.StatusBadRequest, "INVALID_UPLOAD", err.Error(), nil)
		return
	}
	if len(raw) > track.MaxFileSizeBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE",
			"O arquivo de Pista excede o limite máximo permitido de 1 MB.", nil)
		return
	}
	loaded, err := track.Parse(raw)
	if err != nil {
		var report *track.ValidationReportError
		if errors.As(err, &report) {
			writeJSON(w, http.StatusOK, trackValidateResponse{
				Valid:  false,
				Errors: report.Errors,
			})
			return
		}
		writeJSON(w, http.StatusOK, trackValidateResponse{
			Valid: false,
			Errors: []track.ValidationError{{
				Code:    "INVALID_TRACK",
				Message: err.Error(),
				Element: "file",
			}},
		})
		return
	}
	summary := track.Summarize(loaded, "upload", "")
	writeJSON(w, http.StatusOK, trackValidateResponse{
		Valid: true,
		Track: &summary,
	})
}

func readUploadedTrackBytes(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxTrackUploadHTTPBytes)
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(maxTrackUploadHTTPBytes); err != nil {
			return nil, err
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		for _, field := range []string{"file", "track"} {
			f, _, err := r.FormFile(field)
			if err == nil {
				defer func() { _ = f.Close() }()
				return io.ReadAll(io.LimitReader(f, track.MaxFileSizeBytes+1))
			}
		}
		return nil, errors.New("Envie o arquivo *.track.json no campo \"file\" ou \"track\" do formulário.")
	}
	return io.ReadAll(io.LimitReader(r.Body, track.MaxFileSizeBytes+1))
}
