package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestStoppedModePersistsAcrossAppAndProfileChanges(t *testing.T) {
	a, svc := installedApp(t)
	testutil.NoError(t, a.SetMode(t.Context(), "global"))
	if svc.active || len(svc.actions) != 0 {
		t.Fatal("mode change started the stopped service")
	}
	cache := filepath.Join(a.Home, "installation", "runtime", "cache.db")
	write(t, cache, []byte("engine-owned-persistent-cache"))
	profile := fixtureFile(t, "subscription.yaml", []byte("mode: direct\nproxies: []\nrules: [MATCH,DIRECT]\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "saved", profile))
	testutil.NoError(t, a.Apply(t.Context(), "saved"))
	again, err := New(a.Home, a.Name)
	testutil.NoError(t, err)
	again.Service = svc
	snapshot, err := again.Snapshot(t.Context())
	actual := snapshot.Mode
	if err != nil || actual.Desired != "global" || actual.Running || actual.Actual != "" {
		t.Fatalf("mode was not preserved across entry points: %+v %v", actual, err)
	}
	_, config, _ := a.paths()
	if strings.Contains(string(read(t, config)), "store-selected:") {
		t.Fatal("profile switch injected an unspecified selection cache policy")
	}
	if string(read(t, cache)) != "engine-owned-persistent-cache" {
		t.Fatal("profile switch modified the engine-owned cache")
	}
	again.Validate = a.Validate
	testutil.NoError(t, editProfileOverrides(t, again, "saved", []byte("mode: rule")))
	if err := again.SetMode(t.Context(), "inherit"); err == nil {
		t.Fatal("accepted a non-concrete routing mode")
	}
	snapshot, err = again.Snapshot(t.Context())
	actual = snapshot.Mode
	if err != nil || actual.Desired != "global" || len(svc.actions) != 0 {
		t.Fatalf("profile override changed the instance mode: %+v (%v)", actual, err)
	}
}

func runningDirectMode(t *testing.T) (*App, *fakeService, *profileLifecycleService, string) {
	t.Helper()
	a, svc := installedApp(t)
	testutil.NoError(t, a.SetMode(t.Context(), "direct"))
	_, old, err := a.load()
	testutil.NoError(t, err)
	unit := &profileLifecycleService{Services: svc, status: service.Status{Active: true, State: "active", PID: 42, StartTimestampMonotonic: 1234}}
	a.Service = unit
	return a, svc, unit, old
}

func TestReapplySavedModePatchesBeforeReadbackAndCanRetry(t *testing.T) {
	a, svc, unit, old := runningDirectMode(t)
	actual := "global"
	readable := false
	var requests []string
	a.HTTP = &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		switch req.Method + " " + req.URL.Path {
		case "GET /proxies":
			return proxyTestResponse(req, `{"proxies":{}}`), nil
		case "GET /version":
			return proxyTestResponse(req, `{"version":"v1.19.33"}`), nil
		case "PATCH /configs":
			var payload struct{ Mode string }
			testutil.NoError(t, json.NewDecoder(req.Body).Decode(&payload))
			requests = append(requests, "PATCH "+payload.Mode)
			actual = payload.Mode
		case "GET /configs":
			requests = append(requests, "GET")
			if !readable {
				return proxyTestResponse(req, `{}`), nil
			}
		default:
			t.Fatalf("unexpected request %s %s", req.Method, req.URL.Path)
		}
		return proxyTestResponse(req, `{"mode":"`+actual+`","tun":{"enable":false}}`), nil
	})}
	if snapshot, err := a.Snapshot(t.Context()); err != nil || !snapshot.Mode.Running || snapshot.Mode.ErrorDiagnostic == nil || snapshot.Mode.Actual != "" {
		t.Fatalf("expected a running core with an unreadable mode: %+v, %v", snapshot.Mode, err)
	}
	for _, allowReadback := range []bool{false, true} {
		readable = allowReadback
		requests = nil
		err := a.ReapplySavedMode(t.Context())
		if (err == nil) != readable || !slices.Equal(requests, []string{"PATCH direct", "GET"}) {
			t.Fatalf("readable=%v: %v, error=%v", readable, requests, err)
		}
		saved, generation, err := a.load()
		if err != nil || saved.Mode != "direct" || (!readable && generation != old) || len(svc.actions) != 0 {
			t.Fatalf("saved=%q generation=%q service actions=%v error=%v", saved.Mode, generation, svc.actions, err)
		}
		assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
	}
	unit.status = service.Status{State: "inactive"}
	requests = nil
	if err := a.ReapplySavedMode(t.Context()); err == nil || len(requests) != 0 || len(svc.actions) != 0 {
		t.Fatalf("stopped core received reapply: requests=%v actions=%v err=%v", requests, svc.actions, err)
	}
}

func TestModeLiveApplyAndRollback(t *testing.T) {
	for _, tc := range []struct {
		name string
		want []string
	}{
		{"success", []string{"PATCH global", "GET"}},
		{"rejected", []string{"PATCH global", "GET"}},
		{"ignored", []string{"PATCH global", "GET", "GET"}},
		{"readback-failure", []string{"PATCH global", "GET", "GET", "PATCH direct", "GET"}},
		{"restore-rejected", []string{"PATCH global", "GET", "GET", "PATCH direct"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, svc, unit, old := runningDirectMode(t)
			before := unit.status
			ctx := t.Context()
			actual := "direct"
			journal := filepath.Join(a.Home, "apply-pending.json")
			var requests []string
			failRead := tc.name == "readback-failure" || tc.name == "restore-rejected"
			rejectRestore := tc.name == "restore-rejected"
			a.HTTP = &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
				if req.Method == http.MethodGet && req.URL.Path == "/proxies" {
					return proxyTestResponse(req, `{"proxies":{}}`), nil
				}
				if req.URL.Path == "/version" {
					return proxyTestResponse(req, `{"version":"v1.19.33"}`), nil
				}
				if req.URL.Path != "/configs" {
					t.Fatalf("unexpected %s %s", req.Method, req.URL.Path)
				}
				code := http.StatusOK
				switch req.Method {
				case http.MethodGet:
					requests = append(requests, "GET")
					if failRead && actual == "global" {
						code, failRead = http.StatusServiceUnavailable, false
					}
				case http.MethodPatch:
					var payload struct{ Mode string }
					testutil.NoError(t, json.NewDecoder(req.Body).Decode(&payload))
					requests = append(requests, "PATCH "+payload.Mode)
					if tc.name == "rejected" || (payload.Mode == "direct" && rejectRestore) {
						code = http.StatusBadRequest
					} else if tc.name != "ignored" {
						actual = payload.Mode
					}
				default:
					t.Fatalf("unexpected controller method %s", req.Method)
				}
				resp := proxyTestResponse(req, `{"mode":"`+actual+`","tun":{"enable":false}}`)
				resp.StatusCode = code
				return resp, nil
			})}
			err := a.SetMode(ctx, "global")
			m, current, loadErr := a.load()
			if loadErr != nil || unit.status != before || len(svc.actions) != 0 {
				t.Fatalf("mode edit disturbed the running process: actions=%v status=%v err=%v", svc.actions, unit.status, loadErr)
			}
			if !slices.Equal(requests, tc.want) {
				t.Fatalf("controller requests = %v, want %v, error = %v", requests, tc.want, err)
			}
			if tc.name == "success" {
				if err != nil || current == old || m.Mode != "global" || actual != "global" {
					t.Fatalf("mode was not committed: generation=%q saved=%q actual=%q error=%v", current, m.Mode, actual, err)
				}
				testutil.NoError(t, a.SetMode(ctx, "direct"))
				snapshot, err := a.Snapshot(ctx)
				mode := snapshot.Mode
				if err != nil || mode.Error != "" || !mode.Running || mode.Desired != "direct" || mode.Actual != "direct" || len(svc.actions) != 0 {
					t.Fatalf("switching back to direct: %+v actions=%v error=%v", mode, svc.actions, err)
				}
			} else {
				if err == nil || current != old || m.Mode != "direct" {
					t.Fatalf("mode edit did not restore old selection: generation=%q mode=%q error=%v", current, m.Mode, err)
				}
				if rejectRestore {
					_ = read(t, journal)
					rejectRestore = false
					if err := a.locked(ctx, func() error { return nil }); err != nil {
						t.Fatal("retry of reverse mode change failed", err)
					}
				}
				if actual != "direct" || unit.status != before || len(svc.actions) != 0 {
					t.Fatalf("running rollback: actual=%s status=%v actions=%v", actual, unit.status, svc.actions)
				}
			}
			assertMissing(t, journal)
		})
	}
}

func TestLostModePatchReplyFencesOnlyItsRunningProcess(t *testing.T) {
	for _, scenario := range []string{"lost-reply", "canceled", "stop-requested", "process-stopped", "replaced-process", "same-selection-drift", "reapply-saved"} {
		t.Run(scenario, func(t *testing.T) {
			a, svc, unit, old := runningDirectMode(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			original := profileProcess(unit.status)
			requested, actual := "global", "direct"
			if scenario == "same-selection-drift" {
				requested, actual = "direct", "rule"
			}
			journal := filepath.Join(a.Home, "apply-pending.json")
			patches := 0
			svc.actionHook = func(_ context.Context, action string) error {
				_, current, err := a.load()
				if action != "try-restart" || current != old || err != nil || profileProcess(unit.status) != original {
					t.Fatalf("unexpected recovery action=%q generation=%q status=%v err=%v", action, current, unit.status, err)
				}
				unit.status.PID++
				unit.status.StartTimestampMonotonic++
				actual = "direct"
				return nil
			}
			a.HTTP = &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
				switch req.Method + " " + req.URL.Path {
				case "GET /version":
					return proxyTestResponse(req, `{"version":"v1.19.33"}`), nil
				case "GET /configs":
					return proxyTestResponse(req, `{"mode":"`+actual+`","tun":{"enable":false}}`), nil
				case "PATCH /configs":
					patches++
					var payload struct{ Mode string }
					testutil.NoError(t, json.NewDecoder(req.Body).Decode(&payload))
					if patches != 1 {
						if scenario != "replaced-process" || profileProcess(unit.status) == original || patches != 2 || payload.Mode != "direct" {
							t.Fatal("unexpected reverse PATCH after losing the first reply")
						}
						actual = payload.Mode
						return proxyTestResponse(req, ""), nil
					}
					actual = payload.Mode
					var p pending
					if err := json.Unmarshal(read(t, journal), &p); err != nil || p.Reloading == nil || *p.Reloading != original {
						t.Fatalf("request sent without durable process identity: %+v, %v", p.Reloading, err)
					}
					switch scenario {
					case "stop-requested":
						testutil.NoError(t, a.rememberStop())
					case "process-stopped":
						unit.status = service.Status{State: "inactive"}
					case "replaced-process":
						unit.status.StartTimestampMonotonic++
					case "canceled":
						cancel()
						return nil, context.Canceled
					}
					return nil, io.ErrUnexpectedEOF
				default:
					t.Fatalf("unexpected %s %s", req.Method, req.URL.Path)
					return nil, nil
				}
			})}
			var err error
			if scenario == "reapply-saved" {
				err = a.ReapplySavedMode(ctx)
			} else {
				err = a.SetMode(ctx, requested)
			}
			wantPatches := 1
			if scenario == "replaced-process" {
				wantPatches = 2
			}
			if err == nil || patches != wantPatches || scenario == "canceled" && !errors.Is(err, context.Canceled) {
				t.Fatalf("lost PATCH reply: patches=%d error=%v", patches, err)
			}
			if _, current, err := a.load(); err != nil || current != old {
				t.Fatalf("previous generation not restored: %s %v", current, err)
			}
			switch scenario {
			case "stop-requested":
				var p pending
				if err := json.Unmarshal(read(t, journal), &p); err != nil || p.Reloading == nil || *p.Reloading != original {
					t.Fatal("pending request lost before the service stopped", err)
				}
				unit.status = service.Status{State: "inactive"}
				testutil.NoError(t, a.recover(t.Context()))
				fallthrough
			case "process-stopped", "replaced-process":
				if len(svc.actions) != 0 {
					t.Fatalf("interfered with stopped or replacement process: %v", svc.actions)
				}
			default:
				if !slices.Equal(svc.actions, []string{"try-restart"}) || profileProcess(unit.status) == original || actual != "direct" {
					t.Fatalf("did not fence outstanding mode request: %v %v mode=%q", svc.actions, unit.status, actual)
				}
			}
			assertMissing(t, journal)
		})
	}
}

func TestUnsupportedManagerTUNBoundary(t *testing.T) {
	a, svc := installedApp(t)
	before, _ := installationTree(filepath.Join(a.Home, "installation"))
	if err := a.SetTUN(t.Context(), true); err == nil || !strings.Contains(err.Error(), "requires Linux") {
		t.Fatal("TUN enable did not expose its unsupported privilege boundary", err)
	}
	testutil.NoError(t, a.SetTUN(t.Context(), false))
	c := a.serviceCapabilities()
	if c.Scope != "user" || c.TUN.Supported || c.TUN.Reason == "" {
		t.Fatalf("incorrect capability report: %+v", c)
	}
	after, _ := installationTree(filepath.Join(a.Home, "installation"))
	if !maps.Equal(before, after) || len(svc.actions) != 0 {
		t.Fatal("unsupported TUN operation modified the installation or service")
	}
	profile := fixtureFile(t, "tun.yaml", []byte("mixed-port: 7899\ntun: {enable: true, device: foreign}\nrules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "tun", profile))
	testutil.NoError(t, a.Apply(t.Context(), "tun"))
	_, config, _ := a.paths()
	raw := read(t, config)
	if applied, err := mihomo.ReadAppliedConfig(raw, "", mihomo.GeneralSettings{}); err != nil || applied.TUN || strings.Contains(string(raw), "foreign") {
		t.Fatal("applying the profile imported its TUN policy", err)
	}
	if strings.Contains(string(raw), "mixed-port: 7899") || len(svc.actions) != 0 {
		t.Fatal("applying a profile changed the instance port or started the service")
	}
}

func TestTUNOffConfirmsActualState(t *testing.T) {
	a, _ := runningApp(t)
	for _, body := range []string{`{"mode":"rule","tun":{"enable":false}}`, `{"mode":"rule","tun":{"enable":true}}`, `{}`} {
		a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: r}, nil
		})}
		err := a.SetTUN(t.Context(), false)
		if (err == nil) != strings.Contains(body, "false") {
			t.Fatalf("incorrect TUN confirmation: %s %v", body, err)
		}
	}
}

func TestSelectWithSubscriptionSelectionCacheDisabled(t *testing.T) {
	a, svc := installedApp(t)
	path := fixtureFile(t, "subscription.yaml", []byte("profile: {store-selected: false}\nproxy-groups: [{name: Choice, type: select, proxies: [DIRECT, REJECT]}]\nrules: ['MATCH,Choice']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "saved", path))
	testutil.NoError(t, a.Apply(t.Context(), "saved"))
	_, config, _ := a.paths()
	before := read(t, config)
	if !bytes.Contains(before, []byte("store-selected: false")) {
		t.Fatal("applied configuration lost the subscription's explicit cache policy")
	}

	svc.active = true
	selected := "DIRECT"
	var requests []string
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		operation := r.Method + " " + r.URL.Path
		requests = append(requests, operation)
		switch operation {
		case "GET /proxies":
			return proxyTestResponse(r, `{"proxies":{"Choice":{"type":"Selector","now":"`+selected+`","all":["DIRECT","REJECT"]}}}`), nil
		case "PUT /proxies/Choice":
			var payload struct{ Name string }
			testutil.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			selected = payload.Name
			return proxyTestResponse(r, ""), nil
		default:
			t.Fatalf("unexpected controller request %s", operation)
			return nil, nil
		}
	})}
	testutil.NoError(t, a.Select(t.Context(), "Choice", "REJECT"))
	if selected != "REJECT" || !reflect.DeepEqual(requests, []string{"GET /proxies", "PUT /proxies/Choice", "GET /proxies"}) {
		t.Fatalf("selection = %q, controller requests = %v", selected, requests)
	}
	if !bytes.Equal(before, read(t, config)) {
		t.Fatal("selecting a node changed the applied subscription configuration")
	}
}
