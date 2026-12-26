package controller

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestConfigurationDistinguishesUnreportedDisabledAndActiveMixedPort(t *testing.T) {
	for _, tc := range []struct {
		field   string
		present bool
		port    int
		invalid bool
	}{
		{"", false, 0, false}, {`,"mixed-port":0`, true, 0, false}, {`,"mixed-port":17890`, true, 17890, false}, {`,"mixed-port":65536`, true, 0, true}, {`,"mixed-port":-1`, true, 0, true}, {`,"mixed-port":"7897"`, true, 0, true},
	} {
		t.Run(tc.field, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"mode":"rule","tun":{"enable":false}%s}`, tc.field)
			}))
			defer s.Close()
			cfg, err := (Client{BaseURL: s.URL}).Configuration(t.Context())
			if tc.invalid {
				if err == nil {
					t.Fatal("invalid port accepted")
				}
				return
			}
			if err != nil || (cfg.MixedPort != nil) != tc.present {
				t.Fatal(cfg, err)
			}
			if tc.present && *cfg.MixedPort != tc.port {
				t.Fatal(*cfg.MixedPort)
			}
		})
	}
}

func TestConfigurationReadsReportedLoopbackPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, fields    string
		allowed, denied []string
		invalid         bool
	}{
		{name: "older response"},
		{name: "null deny", fields: `,"allow-lan":false,"bind-address":"*","lan-allowed-ips":["0.0.0.0/0","::/0"],"lan-disallowed-ips":null`, allowed: []string{"0.0.0.0/0", "::/0"}, denied: []string{}},
		{name: "empty allow", fields: `,"lan-allowed-ips":[],"lan-disallowed-ips":["127.0.0.0/8"]`, allowed: []string{}, denied: []string{"127.0.0.0/8"}},
		{name: "invalid deny", fields: `,"lan-disallowed-ips":["unreadable"]`, invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"mode":"rule","tun":{"enable":false}%s}`, tc.fields)
			}))
			defer s.Close()
			cfg, err := (Client{BaseURL: s.URL}).Configuration(t.Context())
			if tc.invalid {
				if err == nil {
					t.Fatal("malformed filter accepted")
				}
				return
			}
			testutil.NoError(t, err)
			if !reflect.DeepEqual(cfg.LANAllowedIPs, tc.allowed) || !reflect.DeepEqual(cfg.LANDisallowedIPs, tc.denied) {
				t.Fatalf("allowed=%#v denied=%#v", cfg.LANAllowedIPs, cfg.LANDisallowedIPs)
			}
			if tc.name == "null deny" && (cfg.AllowLAN == nil || *cfg.AllowLAN || cfg.BindAddress == nil || *cfg.BindAddress != "*") {
				t.Fatal("live listener binding missing")
			}
		})
	}
}
