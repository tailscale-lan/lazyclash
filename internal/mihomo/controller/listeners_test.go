package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestPatchListenersConfirmsEveryManagedFieldFromCore(t *testing.T) {
	opts := mihomo.ListenerOptions{HTTPPort: 7891, AllowLAN: true, BindAddress: "[::1]"}
	access := mihomo.AccessRules{LANAllowedIPs: mihomo.DefaultLANAllowedIPs}
	var fields map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/configs" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		if r.Method == http.MethodPatch {
			if err := json.NewDecoder(r.Body).Decode(&fields); err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_ = json.NewEncoder(w).Encode(fields)
	}))
	defer server.Close()
	c := Client{BaseURL: server.URL}
	if replied, err := c.PatchListeners(t.Context(), opts, 0, access); err != nil || !replied {
		t.Fatalf("patch: replied=%v, err=%v", replied, err)
	}
	if len(fields) != 10 || string(fields["mixed-port"]) != "0" || string(fields["port"]) != "7891" || string(fields["skip-auth-prefixes"]) != "[]" {
		t.Fatalf("incomplete listener update: %v", fields)
	}
	fields["lan-allowed-ips"] = json.RawMessage(`["::/0","0.0.0.0/0"]`)
	fields["lan-disallowed-ips"] = json.RawMessage("null")
	testutil.NoError(t, c.ConfirmListeners(t.Context(), opts, 0, access))
	for key, invalid := range map[string]string{
		"socks-port": "", "allow-lan": "null", "bind-address": `"*"`, "lan-disallowed-ips": "",
		"lan-allowed-ips": `["bad"]`, "skip-auth-prefixes": `["0.0.0.0/0"]`,
	} {
		original := fields[key]
		if invalid == "" {
			delete(fields, key)
		} else {
			fields[key] = json.RawMessage(invalid)
		}
		err := c.ConfirmListeners(t.Context(), opts, 0, access)
		if err == nil || !strings.Contains(err.Error(), key) {
			t.Fatalf("unconfirmed %s: %v", key, err)
		}
		fields[key] = original
	}
}

func TestPatchListenersReportsLostReply(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_ = conn.Close()
	}))
	defer server.Close()
	c := Client{BaseURL: server.URL}
	if replied, err := c.PatchListeners(t.Context(), mihomo.ListenerOptions{}, 0, mihomo.AccessRules{}); replied || err == nil {
		t.Fatalf("lost PATCH reply: replied=%v, err=%v", replied, err)
	}
}
