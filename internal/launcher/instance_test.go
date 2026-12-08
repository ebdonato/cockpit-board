package launcher_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/ebdonato/cockpit-board/internal/launcher"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type fakeListener struct {
	addr *net.TCPAddr
}

func (f *fakeListener) Accept() (net.Conn, error) { return nil, errors.New("closed") }
func (f *fakeListener) Close() error              { return nil }
func (f *fakeListener) Addr() net.Addr            { return f.addr }

func TestAcquireListenerDetectsExistingCockpitInstanceOnDefault8080(t *testing.T) {
	var attempted []string
	var probedURL string

	listen := func(network, address string) (net.Listener, error) {
		attempted = append(attempted, address)
		return nil, errors.New("address already in use")
	}
	probe := func(ctx context.Context, url string) (*launcher.ProbeResult, error) {
		probedURL = url
		return &launcher.ProbeResult{App: "cockpit-digital", Version: "1.0.0", Port: 8080}, nil
	}

	res, err := launcher.AcquireListener(context.Background(), launcher.Config{Port: 8080, ExplicitPort: false}, listen, probe)
	if err != nil {
		t.Fatalf("expected clean existing-instance result, got err: %v", err)
	}
	if !res.ExistingInstance {
		t.Fatalf("expected ExistingInstance=true, got %+v", res)
	}
	if res.Listener != nil {
		t.Errorf("expected nil listener when existing instance is detected")
	}
	if res.ExistingURL != "http://localhost:8080/" {
		t.Errorf("expected ExistingURL http://localhost:8080/, got %q", res.ExistingURL)
	}
	if probedURL != "http://127.0.0.1:8080/api/v1/info" {
		t.Errorf("expected probe to http://127.0.0.1:8080/api/v1/info, got %q", probedURL)
	}
	if len(attempted) != 1 || attempted[0] != ":8080" {
		t.Errorf("should not attempt fallback ports when existing Cockpit instance confirmed, attempted=%v", attempted)
	}
}

func TestAcquireListenerFallsBack8081To8099AndEphemeralWhenOtherAppOccupies8080(t *testing.T) {
	// Case A: 8080 and 8081 busy by other apps, 8082 free.
	t.Run("fallback to 8082", func(t *testing.T) {
		listen := func(network, address string) (net.Listener, error) {
			if address == ":8080" || address == ":8081" {
				return nil, errors.New("address already in use")
			}
			if address == ":8082" {
				return &fakeListener{addr: &net.TCPAddr{IP: net.IPv4zero, Port: 8082}}, nil
			}
			return nil, fmt.Errorf("unexpected address %s", address)
		}
		probe := func(ctx context.Context, url string) (*launcher.ProbeResult, error) {
			return nil, errors.New("not cockpit")
		}

		res, err := launcher.AcquireListener(context.Background(), launcher.Config{Port: 8080, ExplicitPort: false}, listen, probe)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if res.ExistingInstance || !res.FallbackUsed || res.Port != 8082 || res.Listener == nil {
			t.Fatalf("expected fallback to 8082, got %+v", res)
		}
	})

	// Case B: 8080..8099 all busy -> falls back to :0 (ephemeral port).
	t.Run("fallback to ephemeral :0", func(t *testing.T) {
		var sawEphemeral bool
		listen := func(network, address string) (net.Listener, error) {
			if address == ":0" {
				sawEphemeral = true
				return &fakeListener{addr: &net.TCPAddr{IP: net.IPv4zero, Port: 54321}}, nil
			}
			return nil, errors.New("address already in use")
		}
		probe := func(ctx context.Context, url string) (*launcher.ProbeResult, error) {
			return &launcher.ProbeResult{App: "some-other-service"}, nil
		}

		res, err := launcher.AcquireListener(context.Background(), launcher.Config{Port: 8080, ExplicitPort: false}, listen, probe)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if !sawEphemeral || !res.FallbackUsed || res.Port != 54321 {
			t.Fatalf("expected ephemeral fallback port 54321, got %+v (sawEphemeral=%v)", res, sawEphemeral)
		}
	})
}

func TestAcquireListenerFailsImmediatelyWhenExplicitPortIsBusy(t *testing.T) {
	probed := false
	var attempted []string

	listen := func(network, address string) (net.Listener, error) {
		attempted = append(attempted, address)
		return nil, errors.New("bind: address already in use")
	}
	probe := func(ctx context.Context, url string) (*launcher.ProbeResult, error) {
		probed = true
		return &launcher.ProbeResult{App: "cockpit-digital"}, nil
	}

	_, err := launcher.AcquireListener(context.Background(), launcher.Config{Port: 8080, ExplicitPort: true, Bind: "127.0.0.1"}, listen, probe)
	if err == nil {
		t.Fatalf("expected immediate error when explicit port is occupied")
	}
	if probed {
		t.Errorf("must NOT probe single-instance when explicit port was requested")
	}
	if len(attempted) != 1 || attempted[0] != "127.0.0.1:8080" {
		t.Errorf("must NOT fallback when explicit port was requested, attempted=%v", attempted)
	}
	if !strings.Contains(err.Error(), "8080") {
		t.Errorf("expected PT-BR error mentioning port 8080, got %q", err.Error())
	}
}

func TestHTTPProbeInfoRecognizesCockpitDigitalAndRejectsOtherApps(t *testing.T) {
	cockpitClient := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"app":"cockpit-digital","version":"1.2.3","port":8080}`)),
			}, nil
		}),
	}

	res, err := launcher.HTTPProbeInfoWithClient(context.Background(), cockpitClient, "http://127.0.0.1:8080/api/v1/info")
	if err != nil {
		t.Fatalf("expected valid probe, got err: %v", err)
	}
	if res.App != "cockpit-digital" || res.Version != "1.2.3" {
		t.Fatalf("unexpected probe result: %+v", res)
	}

	otherClient := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"text/html"}},
				Body:       io.NopCloser(strings.NewReader(`<html>not cockpit</html>`)),
			}, nil
		}),
	}

	if _, err := launcher.HTTPProbeInfoWithClient(context.Background(), otherClient, "http://127.0.0.1:8080/api/v1/info"); err == nil {
		t.Errorf("expected non-JSON response to fail probe")
	}
}
