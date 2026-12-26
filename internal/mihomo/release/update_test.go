package release

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

func TestLatestVersionUsesSelectedTextRouteWithoutReleaseAPI(t *testing.T) {
	for _, test := range []struct{ name, body, want string }{
		{"release", string(checksumFixture("v1.19.35-rain.2")), "v1.19.35-rain.2"},
		{"crlf", strings.ReplaceAll(string(checksumFixture("v1.19.35-rain.12")), "\n", "\r\n"), "v1.19.35-rain.12"},
	} {
		t.Run(test.name, func(t *testing.T) {
			requests := 0
			resolver := Resolver{HTTP: &http.Client{Transport: downloadTransportFunc(func(r *http.Request) (*http.Response, error) {
				requests++
				if r.URL.String() != "https://accelerator.invalid/"+stableVersionURL {
					t.Errorf("version query used %s", r.URL.String())
				}
				deadline, ok := r.Context().Deadline()
				if !ok || time.Until(deadline) > 30*time.Second {
					t.Error("version query lacks bounded deadline")
				}
				return fixtureResponse(r, 200, "application/octet-stream", []byte(test.body)), nil
			})}}
			cfg := download.Config{Method: download.MethodAccelerated, Prefix: "https://accelerator.invalid/"}
			got, err := resolver.LatestVersion(t.Context(), mihomo.ChannelStable, cfg)
			if err != nil || got != test.want || requests != 1 {
				t.Fatalf("version=%q err=%v requests=%d", got, err, requests)
			}
		})
	}
}

func TestLatestVersionRejectsInvalidResponsesWithoutRetainingBody(t *testing.T) {
	valid := string(checksumFixture("v1.19.35-rain.2"))
	for _, test := range []struct {
		name, media, body string
		status            int
	}{
		{"empty", "text/plain", " \r\n", 200},
		{"html", "text/plain", "<html>private-token</html>", 200},
		{"html-media", "text/html", valid, 200},
		{"json-media", "application/problem+json", valid, 200},
		{"error-text", "text/plain", "NotFound", 200},
		{"bare-version", "text/plain", "v1.19.35-rain.2", 200},
		{"conflicting", "text/plain", valid + string(checksumFixture("v1.19.35-rain.3")), 200},
		{"official-build", "text/plain", string(checksumFixture("v1.19.35")), 200},
		{"candidate", "text/plain", string(checksumFixture("v1.19.35-rain.3-rc.1")), 200},
		{"path", "text/plain", strings.ReplaceAll(valid, "rain.2", "rain.2/../private-token"), 200},
		{"long-body", "text/plain", valid + strings.Repeat("v", 64<<10), 200},
		{"http-error", "text/html", "private-token", 503},
		{"no-content", "text/plain", "", 204},
	} {
		t.Run(test.name, func(t *testing.T) {
			resolver := Resolver{HTTP: &http.Client{Transport: downloadTransportFunc(func(r *http.Request) (*http.Response, error) {
				return fixtureResponse(r, test.status, test.media, []byte(test.body)), nil
			})}}
			if _, err := resolver.LatestVersion(t.Context(), mihomo.ChannelStable, download.Config{}); err == nil || strings.Contains(err.Error(), "private-token") {
				t.Fatalf("invalid response accepted or exposed: %v", err)
			}
		})
	}
}

func TestLatestVersionBoundsReading(t *testing.T) {
	consumed := 0
	resolver := Resolver{HTTP: &http.Client{Transport: downloadTransportFunc(func(r *http.Request) (*http.Response, error) {
		response := fixtureResponse(r, 200, "text/plain", nil)
		response.Body = &limitedProbeBody{Reader: *bytes.NewReader(bytes.Repeat([]byte("x"), 100000)), read: &consumed}
		return response, nil
	})}}
	if _, err := resolver.LatestVersion(t.Context(), mihomo.ChannelStable, download.Config{}); err == nil || consumed != 64<<10+1 {
		t.Fatalf("response unbounded: read=%d err=%v", consumed, err)
	}
}

func TestLatestVersionTimeoutCancellationAndUnknownChannel(t *testing.T) {
	resolver := Resolver{HTTP: &http.Client{Transport: downloadTransportFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if _, err := resolver.LatestVersion(ctx, mihomo.ChannelStable, download.Config{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout lost: %v", err)
	}
	ctx, cancel = context.WithCancel(t.Context())
	cancel()
	if _, err := resolver.LatestVersion(ctx, mihomo.ChannelStable, download.Config{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
	for _, channel := range []mihomo.Channel{mihomo.ChannelAlpha, mihomo.ChannelUnknown} {
		if _, err := resolver.LatestVersion(t.Context(), channel, download.Config{}); err == nil || errors.Is(err, context.Canceled) {
			t.Fatalf("channel %q accepted", channel)
		}
	}
}
