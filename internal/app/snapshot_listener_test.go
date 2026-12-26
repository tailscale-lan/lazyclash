package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestSnapshotExplicitMixedPortDisableDoesNotWaitForStartup(t *testing.T) {
	for _, started := range []time.Time{time.Now(), {}} {
		s := Snapshot{Service: service.Status{StartedAt: started}, ServiceObservedAt: time.Now()}
		if s.startingWithMixedPort() {
			t.Fatal("a saved zero port must take effect even during startup")
		}
	}
}

func TestSnapshotTerminalPortIssuesRequireLiveEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		probe        error
		want         TerminalPortIssue
	}{
		{"unreported", "", nil, 0},
		{"external binding", `,"mixed-port":18789,"allow-lan":true,"bind-address":"192.0.2.4"`, nil, TerminalBindExcluded},
		{"explicit deny only", `,"mixed-port":18789,"lan-disallowed-ips":["127.0.0.1/32"]`, nil, TerminalAccessDenied},
		{"exclusive allow only", `,"mixed-port":18789,"lan-allowed-ips":["192.0.2.0/24"]`, nil, TerminalAccessDenied},
		{"source denied", `,"mixed-port":18789,"lan-allowed-ips":["0.0.0.0/0"],"lan-disallowed-ips":["127.0.0.1/32"]`, nil, TerminalAccessDenied},
		{"unverified listener", `,"mixed-port":18789`, errors.New("timeout"), TerminalProbeFailed},
		{"authentication challenge", `,"mixed-port":18789`, errTerminalAuthRequired, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := runningApp(t)
			serveConfigReadback(a, `{"mode":"rule","tun":{"enable":false}`+tc.fields+`}`)
			a.ProbeProxy = func(context.Context, int) error { return tc.probe }
			s, err := a.Snapshot(t.Context())
			auth := errors.Is(tc.probe, errTerminalAuthRequired)
			if err != nil || s.TerminalPortIssue != tc.want || (s.TerminalPort > 0) != auth || s.TerminalAuthRequired != auth {
				t.Fatalf("port=%d issue=%v auth=%v err=%v", s.TerminalPort, s.TerminalPortIssue, s.TerminalAuthRequired, err)
			}
		})
	}
}

// Publishing zero cancels active shell requests. Check for the shell
// manager's publication lock without requiring a graphical or TTY login.
func TestSnapshotKeepsProxyIntentDuringListenerStartup(t *testing.T) {
	const empty = `{"proxies":{}}`
	for _, tc := range []struct {
		name         string
		proxies      string
		unknownStart bool
		nextPort     int
	}{
		{"empty proxy map", empty, false, 18789},
		{"proxy map loaded first", `{"proxies":{"DIRECT":{"type":"Direct"}}}`, false, 18789},
		{"proxy API failed", "", false, 18789},
		{"no start timestamp", empty, true, 18789},
		{"still disabled after startup", empty, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cache, err := filepath.EvalSymlinks(t.TempDir())
			testutil.NoError(t, err)
			t.Setenv("SUDO_UID", "")
			t.Setenv("HOME", cache)
			t.Setenv("XDG_CACHE_HOME", cache)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(cache, "config"))
			t.Setenv("XDG_CURRENT_DESKTOP", "")
			manager, err := shellproxy.New()
			testutil.NoError(t, err)
			if manager.StateDir != filepath.Join(cache, "lazyclash", "shell") {
				t.Fatal("expected an isolated shell manager")
			}
			testutil.NoError(t, os.MkdirAll(filepath.Join(manager.StateDir, "sessions"), 0700))
			a, svc := installedApp(t)
			var reads atomic.Int32
			a.Service = monitorService{Services: svc, inspect: func(ctx context.Context) (service.Status, error) {
				status := service.Status{State: "active", Active: true, PID: 123, StartTimestampMonotonic: 42}
				if !tc.unknownStart {
					status.StartedAt = time.Now()
					// Simulate a slow first GET crossing the readiness window.
					if tc.nextPort == 0 && reads.Load() > 0 {
						status.StartedAt = status.StartedAt.Add(-time.Minute)
					}
				}
				return status, ctx.Err()
			}}
			monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/configs":
					port := 0
					if reads.Add(1) > 1 {
						port = tc.nextPort
					}
					fmt.Fprintf(w, `{"mode":"rule","tun":{"enable":false},"mixed-port":%d}`, port)
				case "/proxies":
					if tc.proxies == "" {
						w.WriteHeader(http.StatusServiceUnavailable)
						return
					}
					fmt.Fprint(w, tc.proxies)
				case "/version":
					fmt.Fprint(w, `{"version":"v1.19.33"}`)
				default:
					t.Errorf("unexpected controller path %s", r.URL.Path)
				}
			})
			s, err := a.Snapshot(t.Context())
			if err != nil || s.MixedPort == 0 || s.TerminalPort != 0 || s.TerminalPortIssue != 0 || reads.Load() != 1 {
				t.Fatalf("first snapshot: saved=%d terminal=%d reads=%d err=%v", s.MixedPort, s.TerminalPort, reads.Load(), err)
			}
			if s.Mode.Actual != "rule" || s.TUNActual == nil || *s.TUNActual || (s.APIError != "") != (tc.proxies == "") {
				t.Fatalf("other observations changed: mode=%s TUN=%v API error=%q", s.Mode.Actual, s.TUNActual, s.APIError)
			}
			lock := filepath.Join(manager.StateDir, ".lock")
			if _, err := os.Lstat(lock); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unconfirmed zero reached shell publication: %v", err)
			}
			ready, err := a.Snapshot(t.Context())
			if err != nil || ready.TerminalPort != tc.nextPort || reads.Load() != 2 {
				t.Fatalf("next endpoint: got=%d want=%d err=%v", ready.TerminalPort, tc.nextPort, err)
			}
			if (ready.TerminalPortIssue == TerminalPortDisabled) != (tc.nextPort == 0) {
				t.Fatalf("port %d reported issue %v", tc.nextPort, ready.TerminalPortIssue)
			}
			if _, err := os.Lstat(lock); err != nil {
				t.Fatal("no endpoint publication", err)
			}
		})
	}
}
