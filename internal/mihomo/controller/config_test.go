package controller

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestModeRequiresObservedAPIState(t *testing.T) {
	for _, scenario := range []string{"success", "ignored-patch", "patch-failure", "invalid-state"} {
		t.Run(scenario, func(t *testing.T) {
			mode := "rule"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/configs" {
					t.Errorf("unexpected path: %s", r.URL.Path)
				}
				if r.Method == http.MethodPatch {
					var payload map[string]string
					if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload) != 1 || payload["mode"] != "direct" {
						t.Errorf("unexpected PATCH payload: %v %v", payload, err)
					}
					if scenario == "patch-failure" {
						w.WriteHeader(500)
						return
					}
					if scenario != "ignored-patch" {
						mode = payload["mode"]
					}
					w.WriteHeader(204)
					return
				}
				if scenario == "invalid-state" {
					_, _ = w.Write([]byte(`{"mode":"direct"}`))
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"mode": mode, "tun": map[string]bool{"enable": false}})
			}))
			defer server.Close()
			_, err := (Client{BaseURL: server.URL}).SetMode(t.Context(), "direct")
			if (err == nil) != (scenario == "success") {
				t.Fatalf("incorrect confirmation result: %v", err)
			}
		})
	}
}

func TestSelectionRequiresObservedAPIState(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			w.WriteHeader(204)
			return
		}
		_, _ = w.Write([]byte(`{"proxies":{"PROXY":{"type":"Selector","now":"DIRECT","all":["DIRECT","REJECT"]}}}`))
	}))
	defer server.Close()
	if err := (Client{BaseURL: server.URL}).Select(t.Context(), "PROXY", "REJECT"); err == nil {
		t.Fatal("accepted unchanged observed selection")
	}
}

func TestSelectionSeparatesRejectionFromLostConfirmation(t *testing.T) {
	for _, phase := range []string{"before", "rejected", "lost reply", "confirmation"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			writes := 0
			client := Client{BaseURL: "http://127.0.0.1:9090", HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				response := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"proxies":{"Choice":{"type":"Selector","all":["DIRECT","REJECT"],"now":"DIRECT"}}}`))}
				if r.Method == http.MethodPut {
					writes++
					switch phase {
					case "lost reply":
						cancel()
						return nil, ctx.Err()
					case "rejected":
						response.StatusCode = http.StatusBadRequest
					}
				} else if writes > 0 {
					cancel()
					return nil, ctx.Err()
				}
				return response, nil
			})}}
			prepared, err := client.PrepareSelection(ctx, "Choice", "REJECT")
			testutil.NoError(t, err)
			if phase == "before" {
				cancel()
			}
			err = prepared.Apply(ctx)
			if err == nil {
				t.Fatal("expected a failed or unconfirmed request")
			}
			wantAttention := phase == "lost reply" || phase == "confirmation"
			if diag.RequiresAttention(err) != wantAttention || (phase == "before") != diag.CancellationOnly(err) {
				t.Fatalf("wrong outcome after %d PUT requests: %v", writes, err)
			}
			if phase == "before" && writes != 0 || phase != "before" && writes != 1 || (phase != "rejected") != errors.Is(err, context.Canceled) {
				t.Fatalf("unexpected write count or lost cause: PUT=%d err=%v", writes, err)
			}
		})
	}
}
