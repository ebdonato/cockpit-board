package server

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/ebdonato/cockpit-board/internal/room"
)

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

type errorEnvelope struct {
	Error errorDetail `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string, details any) {
	writeJSON(w, status, errorEnvelope{
		Error: errorDetail{
			Code:    code,
			Message: message,
			Details: details,
		},
	})
}

func writeDomainError(w http.ResponseWriter, err error) {
	var de *room.DomainError
	if errors.As(err, &de) {
		writeError(w, de.HTTPStatus, de.Code, de.Message, de.Details)
		return
	}
	writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Erro interno inesperado no servidor.", nil)
}

func withOpenCORS(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next(w, r)
	}
}

func extractBearerToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) < 8 || !strings.EqualFold(auth[:7], "Bearer ") {
		return ""
	}
	return strings.TrimSpace(auth[7:])
}

func isLoopbackRemoteAddr(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func isAllowedLoopbackHost(hostHeader string) bool {
	h := strings.TrimSpace(hostHeader)
	if h == "" {
		return false
	}
	host := h
	if parsedHost, _, err := net.SplitHostPort(h); err == nil {
		host = parsedHost
	} else {
		host = strings.Trim(h, "[]")
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func isAllowedLoopbackOrigin(origin string) bool {
	if strings.TrimSpace(origin) == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if !strings.EqualFold(u.Scheme, "http") {
		return false
	}
	if u.User != nil || u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return isAllowedLoopbackHost(u.Host)
}

func validateHostAccess(r *http.Request) (int, string, string, bool) {
	if !isLoopbackRemoteAddr(r.RemoteAddr) {
		return http.StatusForbidden, "HOST_LOOPBACK_ONLY", "Comandos do Anfitrião são permitidos apenas no computador local (localhost).", false
	}
	if !isAllowedLoopbackHost(r.Host) {
		return http.StatusForbidden, "INVALID_HOST_HEADER", "Cabeçalho Host inválido para comandos do Anfitrião.", false
	}
	if !isAllowedLoopbackOrigin(r.Header.Get("Origin")) {
		return http.StatusForbidden, "INVALID_ORIGIN", "Origem não autorizada para comandos do Anfitrião.", false
	}
	return 0, "", "", true
}

func withHostGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Explicitly never emit permissive CORS headers on /api/v1/host/*
		if status, code, msg, ok := validateHostAccess(r); !ok {
			writeError(w, status, code, msg, nil)
			return
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		next(w, r)
	}
}
