package server_test

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFaviconServedAndLinkedOnAllSixOfficialRoutes(t *testing.T) {
	srv, _, _, _ := newTestStack(t)

	// Verify favicon routes return 200 OK with valid headers and payloads even before web/dist build.
	iconChecks := []struct {
		path       string
		wantCT     string
		validateFn func(t *testing.T, body []byte)
	}{
		{
			path:   "/favicon.svg",
			wantCT: "image/svg+xml",
			validateFn: func(t *testing.T, body []byte) {
				if !strings.Contains(string(body), "<svg") {
					t.Errorf("/favicon.svg body does not contain <svg")
				}
			},
		},
		{
			path:   "/favicon.ico",
			wantCT: "image/x-icon",
			validateFn: func(t *testing.T, body []byte) {
				if len(body) < 6 || binary.LittleEndian.Uint16(body[2:4]) != 1 {
					t.Errorf("/favicon.ico body is not a valid ICO header")
				}
			},
		},
		{
			path:   "/apple-touch-icon.png",
			wantCT: "image/png",
			validateFn: func(t *testing.T, body []byte) {
				if len(body) < 8 || string(body[:4]) != "\x89PNG" {
					t.Errorf("/apple-touch-icon.png body is not a valid PNG")
				}
			},
		},
	}

	for _, tc := range iconChecks {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s status = %d, want 200", tc.path, rec.Code)
			continue
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, tc.wantCT) {
			t.Errorf("GET %s Content-Type = %q, want substring %q", tc.path, ct, tc.wantCT)
		}
		tc.validateFn(t, rec.Body.Bytes())
	}

	// Verify all 6 official routes serve HTML referencing /favicon.svg.
	routes := []string{"/", "/play", "/host", "/about", "/guide", "/create"}
	for _, route := range routes {
		req := httptest.NewRequest(http.MethodGet, route, nil)
		req.Host = "localhost:8080"
		req.RemoteAddr = "127.0.0.1:54321"
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s status = %d, want 200", route, rec.Code)
			continue
		}
		body := rec.Body.String()
		if !strings.Contains(body, `href="/favicon.svg"`) {
			t.Errorf("GET %s HTML missing favicon.svg link", route)
		}
	}
}
