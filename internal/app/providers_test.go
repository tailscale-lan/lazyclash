package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func fixtureProxyProvider() controller.ProxyProvider {
	return controller.ProxyProvider{Name: "fixture", Type: "Proxy", VehicleType: "HTTP", ProxyCount: 42, UpdatedAt: time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)}
}

func writeProxyProviders(w http.ResponseWriter, provider controller.ProxyProvider) {
	proxies := make([]map[string]string, provider.ProxyCount)
	for i := range proxies {
		proxies[i] = map[string]string{"name": "private-node-secret"}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"providers": map[string]any{provider.Name: map[string]any{
		"name": provider.Name, "type": provider.Type, "vehicleType": provider.VehicleType, "updatedAt": provider.UpdatedAt, "proxies": proxies,
	}}})
}

func fixtureRuleProvider() controller.RuleProvider {
	return controller.RuleProvider{Name: "fixture", Type: "Rule", VehicleType: "HTTP", Behavior: "Domain", Format: "YamlRule", RuleCount: 42, UpdatedAt: time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)}
}

func writeRuleProviders(w http.ResponseWriter, provider controller.RuleProvider) {
	_ = json.NewEncoder(w).Encode(map[string]any{"providers": map[string]controller.RuleProvider{provider.Name: provider}})
}

// Both provider lists use the same lifecycle, through distinct controller
// endpoints and response formats. Keep nil, empty and populated lists distinct.
type providerEndpoint string

const (
	proxyEndpoint providerEndpoint = "/providers/proxies"
	ruleEndpoint  providerEndpoint = "/providers/rules"
)

type providerRead struct {
	State, Error string
	ObservedAt   time.Time
	Diagnostic   error
	Providers    []providerRecord
}

type providerRecord struct {
	Count     int
	UpdatedAt time.Time
}

func (p providerEndpoint) read(ctx context.Context, a *App) (providerRead, error) {
	if p == proxyEndpoint {
		s, err := a.ProxyProviders(ctx)
		out := providerRead{s.State, s.Error, s.ObservedAt, s.Diagnostic, nil}
		if s.Providers != nil {
			out.Providers = make([]providerRecord, len(s.Providers))
			for i, v := range s.Providers {
				out.Providers[i] = providerRecord{v.ProxyCount, v.UpdatedAt}
			}
		}
		return out, err
	}
	s, err := a.RuleProviders(ctx)
	out := providerRead{s.State, s.Error, s.ObservedAt, s.Diagnostic, nil}
	if s.Providers != nil {
		out.Providers = make([]providerRecord, len(s.Providers))
		for i, v := range s.Providers {
			out.Providers[i] = providerRecord{v.RuleCount, v.UpdatedAt}
		}
	}
	return out, err
}

func (p providerEndpoint) write(w http.ResponseWriter, vehicle string, updates int32) {
	if p == proxyEndpoint {
		v := fixtureProxyProvider()
		v.VehicleType = vehicle
		v.ProxyCount += int(updates)
		v.UpdatedAt = v.UpdatedAt.Add(time.Duration(updates) * time.Second)
		writeProxyProviders(w, v)
		return
	}
	v := fixtureRuleProvider()
	v.VehicleType = vehicle
	if vehicle == "Inline" {
		v.Format = ""
	}
	v.RuleCount += int(updates)
	v.UpdatedAt = v.UpdatedAt.Add(time.Duration(updates) * time.Second)
	writeRuleProviders(w, v)
}

func (p providerEndpoint) update(ctx context.Context, a *App, name string) error {
	if p == proxyEndpoint {
		return a.updateProxyProvider(ctx, name, nil)
	}
	return a.updateRuleProvider(ctx, name, nil)
}

func (p providerEndpoint) updateObserved(ctx context.Context, a *App, source ConfigSource) error {
	if p == proxyEndpoint {
		return a.UpdateObservedProxyProvider(ctx, "fixture", source)
	}
	return a.UpdateObservedRuleProvider(ctx, "fixture", source)
}

func TestProxyProviders(t *testing.T) { proxyEndpoint.testLifecycle(t) }
func TestRuleProviders(t *testing.T)  { ruleEndpoint.testLifecycle(t) }

func (p providerEndpoint) testLifecycle(t *testing.T) {
	t.Run("Unavailable", p.unavailable)
	t.Run("LiveMetadata", p.liveMetadata)
	t.Run("EmptyAndAPIError", p.emptyAndAPIError)
	t.Run("ReadOnly", p.readOnly)
	t.Run("Cancellation", p.cancellation)
	t.Run("ChangedCore", p.changedCore)
	t.Run("PrivateError", p.privateError)
}

func (p providerEndpoint) unavailable(t *testing.T) {
	checkUnavailable(t, func(t *testing.T, a *App, state string) {
		got, err := p.read(t.Context(), a)
		if err != nil || got.State != state || got.Providers != nil || got.ObservedAt.IsZero() {
			t.Fatalf("invalid unavailable provider snapshot: %+v %v", got, err)
		}
		if err := p.update(t.Context(), a, "fixture"); err == nil {
			t.Fatal("unavailable service accepted provider update")
		}

	})
}

func (p providerEndpoint) liveMetadata(t *testing.T) {
	for _, vehicle := range []string{"HTTP", "File"} {
		t.Run(vehicle, func(t *testing.T) {
			a, svc := runningApp(t)
			before, err := installationTree(filepath.Join(a.Home, "installation"))
			testutil.NoError(t, err)
			var updates atomic.Int32
			monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") == "" {
					t.Error("provider request lacked authentication")
				}
				if r.Method == http.MethodPut {
					if r.URL.Path != string(p)+"/fixture" || r.URL.RawQuery != "" {
						t.Errorf("unexpected update endpoint: %s", r.URL.Path)
					}
					updates.Add(1)
					w.WriteHeader(http.StatusNoContent)
					return
				}
				if r.Method != http.MethodGet || r.URL.Path != string(p) {
					t.Errorf("unexpected provider observation: %s %s", r.Method, r.URL.Path)
				}
				p.write(w, vehicle, updates.Load())
			})
			initial, err := p.read(t.Context(), a)
			if err != nil || initial.State != "ready" || len(initial.Providers) != 1 || initial.Providers[0].Count != 42 {
				t.Fatalf("missing live provider metadata: %+v %v", initial, err)
			}
			if err := p.update(t.Context(), a, "fixture"); err != nil || updates.Load() != 1 {
				t.Fatalf("single provider update failed: %v updates=%d", err, updates.Load())
			}
			fresh, err := p.read(t.Context(), a)
			if err != nil || fresh.State != "ready" || len(fresh.Providers) != 1 || fresh.Providers[0].Count != 43 || !fresh.Providers[0].UpdatedAt.After(initial.Providers[0].UpdatedAt) {
				t.Fatalf("old provider metadata substituted for current response: %+v %v", fresh, err)
			}
			after, err := installationTree(filepath.Join(a.Home, "installation"))
			if err != nil || !maps.Equal(before, after) || len(svc.actions) != 0 || svc.installs != 1 || svc.removes != 0 {
				t.Fatalf("provider operation modified managed configuration or service: %v", err)
			}
			if _, err := os.Stat(filepath.Join(a.SettingsDir, "settings.json")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("provider operation persisted observations: %v", err)
			}
		})
	}
}

func (p providerEndpoint) emptyAndAPIError(t *testing.T) {
	a, _ := runningApp(t)
	var phase atomic.Int32
	monitorFixture(t, a, func(w http.ResponseWriter, _ *http.Request) {
		switch phase.Load() {
		case 0:
			p.write(w, "HTTP", 0)
		case 1:
			_, _ = fmt.Fprint(w, `{"providers":{}}`)
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = fmt.Fprint(w, "private-controller-response")
		}
	})
	for value := int32(0); value < 3; value++ {
		phase.Store(value)
		got, err := p.read(t.Context(), a)
		testutil.NoError(t, err)
		switch value {
		case 0:
			if got.State != "ready" || len(got.Providers) != 1 {
				t.Fatalf("provider observation missing: %+v", got)
			}
		case 1:
			if got.State != "ready" || got.Providers == nil || len(got.Providers) != 0 {
				t.Fatalf("empty provider map confused with stale or unavailable result: %+v", got)
			}
		case 2:
			if got.State != "unavailable" || got.Providers != nil || got.Diagnostic == nil || !strings.Contains(got.Error, "503") || strings.Contains(got.Error, "private-") {
				t.Fatalf("failed provider observation exposed old data or private response: %+v", got)
			}
		}
	}
}

func (p providerEndpoint) readOnly(t *testing.T) {
	vehicles := []string{"Inline"}
	if p == proxyEndpoint {
		vehicles = append(vehicles, "Compatible", "Unknown")
	}
	for _, vehicle := range vehicles {
		for _, name := range []string{"", "private-missing-provider", "fixture"} {
			t.Run(vehicle+"/"+name, func(t *testing.T) {
				a, svc := runningApp(t)
				var reads, updates atomic.Int32
				monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
					if r.Method != http.MethodGet {
						updates.Add(1)
						w.WriteHeader(http.StatusNoContent)
						return
					}
					reads.Add(1)
					p.write(w, vehicle, 0)
				})
				err := p.update(t.Context(), a, name)
				if err == nil || strings.Contains(err.Error(), "private-") || updates.Load() != 0 || len(svc.actions) != 0 || (name == "" && reads.Load() != 0) {
					t.Fatalf("missing/inline provider update was accepted or leaked identity: %v reads=%d updates=%d", err, reads.Load(), updates.Load())
				}
			})
		}
	}
}

func (p providerEndpoint) cancellation(t *testing.T) {
	for _, phase := range []string{"read", "discovery", "update"} {
		t.Run(phase, func(t *testing.T) {
			a, svc := runningApp(t)
			started, finished := make(chan struct{}), make(chan struct{})
			monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
				if phase == "update" && r.Method == http.MethodGet {
					p.write(w, "HTTP", 0)
					return
				}
				close(started)
				<-r.Context().Done()
				close(finished)
			})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				if phase == "read" {
					_, err := p.read(ctx, a)
					done <- err
				} else {
					done <- p.update(ctx, a, "fixture")
				}
			}()
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("provider request did not start")
			}
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("provider cancellation lost: %v", err)
				}
				if strings.Contains(err.Error(), "may have taken effect") != (phase == "update") {
					t.Fatalf("wrong cancellation outcome at %s: %v", phase, err)
				}
			case <-time.After(time.Second):
				t.Fatal("provider operation did not cancel promptly")
			}
			select {
			case <-finished:
			case <-time.After(time.Second):
				t.Fatal("cancelled provider request remained open")
			}
			if len(svc.actions) != 0 {
				t.Fatal("cancelling provider operation controlled the service")
			}
		})
	}
}

func (p providerEndpoint) changedCore(t *testing.T) {
	for _, phase := range []string{"read", "discovery", "update"} {
		for _, change := range []string{"process", "reused PID", "installation", "generation", "ownership", "stop"} {
			t.Run(phase+"/"+change, func(t *testing.T) {
				a, svc := runningApp(t)
				var changed atomic.Bool
				if change == "ownership" {
					a.Service = rulesOwnerService{Services: svc, changed: &changed}
				} else if change == "process" || change == "reused PID" {
					a.Service = monitorService{Services: svc, inspect: func(ctx context.Context) (service.Status, error) {
						status := service.Status{Active: true, State: "active", PID: 101}
						withStart := p == proxyEndpoint || change == "reused PID"
						if withStart {
							status.StartTimestampMonotonic = 10
						}
						if changed.Load() {
							if withStart {
								status.StartTimestampMonotonic = 20
							}
							if change == "process" {
								status.PID = 202
							}
						}
						return status, ctx.Err()
					}}
				}
				core, err := a.inspectConfigRuntime(t.Context())
				if err != nil || core.State != "ready" {
					t.Fatal("expected an active fixture", err)
				}
				started, release := make(chan struct{}), make(chan struct{})
				var once sync.Once
				defer once.Do(func() { close(release) })
				var updates atomic.Int32
				monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
					if r.Method == http.MethodPut {
						updates.Add(1)
					}
					if phase != "update" || r.Method == http.MethodPut {
						close(started)
						select {
						case <-release:
						case <-r.Context().Done():
							return
						}
					}
					if r.Method == http.MethodPut {
						w.WriteHeader(http.StatusNoContent)
					} else {
						p.write(w, "HTTP", 0)
					}
				})
				type observation struct {
					snapshot providerRead
					err      error
				}
				done := make(chan observation, 1)
				go func() {
					if phase == "read" {
						snapshot, err := p.read(t.Context(), a)
						done <- observation{snapshot, err}
					} else {
						done <- observation{err: p.updateObserved(t.Context(), a, core.source)}
					}
				}()
				select {
				case <-started:
				case <-time.After(time.Second):
					t.Fatal("provider request did not start")
				}
				ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
				defer cancel()
				pending := a.proxyRevisions()[proxyScope{"provider", "fixture"}]
				if (pending.changes > 0) != (phase == "update" && p == proxyEndpoint) {
					t.Fatalf("unexpected member reservation during %s: %+v", phase, pending)
				}
				var changeErr error
				if change == "stop" {
					changeErr = a.Control(ctx, "stop")
				} else {
					changeErr = a.locked(ctx, func() error {
						if change == "process" || change == "reused PID" || change == "ownership" {
							changed.Store(true)
							return nil
						}
						manifest, old, err := a.load()
						if err != nil {
							return err
						}
						if change == "installation" {
							manifest.ID = "replacement-installation"
							raw, err := json.Marshal(manifest)
							if err != nil {
								return err
							}
							return os.WriteFile(filepath.Join(a.Home, "installation", old, "manifest.json"), raw, 0600)
						}
						_, config, _ := a.paths()
						next, err := a.writeGeneration(filepath.Join(a.Home, "installation"), manifest, read(t, config))
						if err != nil {
							return err
						}
						return store.Switch(filepath.Join(a.Home, "installation", "current"), next, old)
					})
				}
				once.Do(func() { close(release) })
				if changeErr != nil {
					t.Fatalf("slow provider request held application/service lock: %v", changeErr)
				}
				select {
				case got := <-done:
					if phase == "read" {
						if got.err == nil && (got.snapshot.State == "ready" || got.snapshot.Providers != nil) {
							t.Fatalf("stale provider metadata survived %s change: %+v", change, got.snapshot)
						}
					} else if got.err == nil {
						t.Fatalf("stale provider update reported success after %s change", change)
					} else if strings.Contains(got.err.Error(), "may have taken effect") != (phase == "update") {
						t.Fatalf("incorrect write outcome for %s: %v", phase, got.err)
					}
				case <-time.After(time.Second):
					t.Fatal("provider operation did not finish after response release")
				}
				wantUpdates := int32(0)
				if phase == "update" {
					wantUpdates = 1
				}
				if updates.Load() != wantUpdates {
					t.Fatalf("provider PUT reached changed instance after discovery: updates=%d want=%d", updates.Load(), wantUpdates)
				}
				wantActions := []string(nil)
				if change == "stop" {
					wantActions = []string{"stop"}
				}
				if !reflect.DeepEqual(svc.actions, wantActions) {
					t.Fatalf("provider operation unexpectedly controlled the service: %v", svc.actions)
				}
			})
		}
	}
}

func (p providerEndpoint) privateError(t *testing.T) {
	a, svc := runningApp(t)
	monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			p.write(w, "HTTP", 0)
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = fmt.Fprint(w, "private-subscription-url-secret")
	})
	err := p.update(t.Context(), a, "fixture")
	if err == nil || !strings.Contains(err.Error(), "503") || strings.Contains(err.Error(), "private-") || len(svc.actions) != 0 {
		t.Fatalf("update failure accepted or exposed controller error body: %v", err)
	}
}

func TestProviderUpdateReservesMembersDuringFinalCheck(t *testing.T) {
	a, _ := runningApp(t)
	ctx := t.Context()
	checkLock := func(phase string, wantLocked bool) {
		t.Helper()
		unlock, err := store.TryReadLock(ctx, a.Home)
		if err == nil {
			unlock()
		} else if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			t.Fatal(err)
		}
		if (err != nil) != wantLocked {
			t.Fatalf("application lock during %s = %v, want %v", phase, err != nil, wantLocked)
		}
	}
	scope := proxyScope{"provider", "fixture"}
	err := a.updateProvider(ctx, nil, providerUpdate{
		discover: func(controller.Client, context.Context) error {
			checkLock("discovery", false)
			return nil
		},
		beginLocked: func() func() {
			checkLock("reservation", true)
			return a.beginProxyChange(scope)
		},
		send: func(controller.Client, context.Context) error {
			checkLock("PUT", false)
			if a.proxyRevisions()[scope].changes != 1 {
				t.Fatal("member was not reserved before PUT")
			}
			return nil
		},
		runtimeFailure: proxyProviderRuntimeError,
		changed:        errors.New("unexpected runtime change"),
	})
	if got := a.proxyRevisions()[scope]; err != nil || got.changes != 0 || got.version != 2 {
		t.Fatalf("reservation not released: %+v, err=%v", got, err)
	}
}
