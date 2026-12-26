package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

// Exercise the app independently of the TUI, with two real profile generations
// in a temporary home and a simulated controller. No proxy is contacted.
func TestObservedSelectionRejectsSameNamesAfterProfileReload(t *testing.T) {
	a, svc := installedApp(t)
	for i, label := range []string{"one", "two"} {
		path := filepath.Join(t.TempDir(), "sub.yaml")
		write(t, path, []byte(fmt.Sprintf("proxies: [{name: Same, type: socks5, server: 192.0.2.%d, port: 1080}]\nproxy-groups: [{name: Choice, type: select, proxies: [DIRECT, Same]}]\nrules: ['MATCH,Choice']\n", i+10)))
		testutil.NoError(t, addTestSubscription(t.Context(), a, label, path))
	}
	testutil.NoError(t, a.Apply(t.Context(), "one"))
	a.Service = &profileLifecycleService{Services: svc, status: service.Status{State: "active", Active: true, PID: 42, StartTimestampMonotonic: 1234}}
	_, config, _ := a.paths()
	if !bytes.Contains(read(t, config), []byte("192.0.2.10")) {
		t.Fatal("profile A not active")
	}
	original := a.HTTP.Transport
	selected, writes, reloads := "DIRECT", 0, 0
	a.HTTP.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
		switch r.Method + " " + r.URL.Path {
		case "GET /proxies":
			return proxyTestResponse(r, fmt.Sprintf(`{"proxies":{"Choice":{"type":"Selector","now":"%s","all":["DIRECT","Same"]},"Same":{"type":"Socks5"},"DIRECT":{"type":"Direct"}}}`, selected)), nil
		case "PUT /configs":
			if !bytes.Contains(read(t, config), []byte("192.0.2.11")) {
				t.Fatal("expected a reload of B")
			}
			reloads++
			response := proxyTestResponse(r, "")
			response.StatusCode = http.StatusNoContent
			return response, nil
		case "PUT /proxies/Choice":
			var body struct{ Name string }
			testutil.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			selected = body.Name
			writes++
			return proxyTestResponse(r, ""), nil
		default:
			return original.RoundTrip(r)
		}
	})
	snap, err := a.Snapshot(t.Context())
	if err != nil || len(snap.Groups) != 1 || len(snap.Groups[0].All) != 2 {
		t.Fatalf("snapshot failed: %v %s, groups=%d", err, snap.APIError, len(snap.Groups))
	}
	group, node := snap.Groups[0].Name, snap.Groups[0].All[1]
	testutil.NoError(t, a.Apply(t.Context(), "two"))
	_, current, err := a.load()
	if err != nil || current == snap.Generation || reloads != 1 {
		t.Fatal("expected a hot reload", err)
	}
	if err = a.SelectObserved(t.Context(), snap.ProxySelection(group, node)); err == nil || writes != 0 || selected != "DIRECT" {
		t.Fatalf("stale selection reached reloaded service: writes=%d, err=%v", writes, err)
	}
	next, err := a.Snapshot(t.Context())
	if err != nil || next.Source == snap.Source {
		t.Fatal("hot reload did not publish a new source", err)
	}
	if err = a.SelectObserved(t.Context(), next.ProxySelection(group, node)); err != nil || writes != 1 || selected != node {
		t.Fatalf("fresh selection writes=%d, err=%v", writes, err)
	}
}

func TestConfigSourcePinsAllControllerListsAndActions(t *testing.T) {
	a, svc := installedApp(t)
	status := service.Status{Active: true, State: "active", PID: 77, StartTimestampMonotonic: 100}
	a.Service = monitorService{Services: svc, inspect: func(ctx context.Context) (service.Status, error) { return status, ctx.Err() }}
	var reads, writes atomic.Int32
	monitorFixture(t, a, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			writes.Add(1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		reads.Add(1)
		switch r.URL.Path {
		case "/rules":
			fmt.Fprint(w, `{"rules":[]}`)
		case "/providers/rules":
			writeRuleProviders(w, fixtureRuleProvider())
		case "/providers/proxies":
			writeProxyProviders(w, fixtureProxyProvider())
		case "/proxies":
			fmt.Fprint(w, `{"proxies":{}}`)
		case "/configs":
			fmt.Fprint(w, `{"mode":"rule"}`)
		default:
			monitorResponse(w, r, controller.ConnectionSnapshot{})
		}
	})
	ctx := t.Context()
	snap, err := a.Snapshot(ctx)
	testutil.NoError(t, err)
	rules, err := a.Rules(ctx)
	testutil.NoError(t, err)
	r, err := a.RuleProviders(ctx)
	testutil.NoError(t, err)
	p, err := a.ProxyProviders(ctx)
	testutil.NoError(t, err)
	manifest, generation, err := a.load()
	testutil.NoError(t, err)
	want := ConfigSource{Installation: manifest.ID, Generation: generation, PID: 77, Started: 100}
	if rules.State != "ready" || r.State != "ready" || p.State != "ready" || snap.Source != want || rules.Source != want || r.Source != want || p.Source != want {
		t.Fatalf("observations do not agree: %s %s %s", rules.State, r.State, p.State)
	}
	for _, s := range []any{snap, rules, r, p} {
		raw, err := json.Marshal(s)
		if err != nil || bytes.Contains(raw, []byte(`"Source"`)) || bytes.Contains(raw, []byte(manifest.ID)) {
			t.Fatal("runtime source exposed in JSON", err)
		}
	}
	testutil.NoError(t, a.UpdateObservedRuleProvider(ctx, "fixture", r.Source))
	testutil.NoError(t, a.UpdateObservedProxyProvider(ctx, "fixture", p.Source))
	if writes.Load() != 2 {
		t.Fatal("missing current updates")
	}
	reads.Store(0)
	writes.Store(0)
	check := func(source ConfigSource) {
		t.Helper()
		displayed := Snapshot{Source: source}
		for _, err := range []error{
			a.SelectObserved(ctx, displayed.ProxySelection("Choice", "Same")),
			a.UpdateObservedRuleProvider(ctx, "fixture", source),
			a.UpdateObservedProxyProvider(ctx, "fixture", source),
		} {
			if err == nil || strings.Contains(err.Error(), manifest.ID) || strings.Contains(err.Error(), generation) {
				t.Fatal("expected a redacted source mismatch", err)
			}
		}
		if reads.Load() != 0 || writes.Load() != 0 {
			t.Fatalf("stale list reached controller: %d reads, %d writes", reads.Load(), writes.Load())
		}
	}
	check(ConfigSource{})
	wrong := want
	wrong.Installation = "other"
	check(wrong)
	status.StartTimestampMonotonic++
	check(want)
	status.StartTimestampMonotonic--
	switchRuntimeGeneration(t, a)
	check(want)
}

func TestObservedSelectionRechecksProcessAcrossRequests(t *testing.T) {
	for _, phase := range []string{"discovery", "confirmation"} {
		t.Run(phase, func(t *testing.T) {
			a, svc := installedApp(t)
			status := service.Status{State: "active", Active: true, PID: 101, StartTimestampMonotonic: 100}
			a.Service = monitorService{Services: svc, inspect: func(ctx context.Context) (service.Status, error) { return status, ctx.Err() }}
			m, generation, err := a.load()
			testutil.NoError(t, err)
			source := processIdentity(m.ID, status).config(generation)
			puts := 0
			selected := "DIRECT"
			a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodPut {
					puts++
					selected = "REJECT"
					if phase == "confirmation" {
						status.StartTimestampMonotonic++
					}
					return proxyTestResponse(r, ""), nil
				}
				if phase == "discovery" {
					status.StartTimestampMonotonic++
				}
				return proxyTestResponse(r, fmt.Sprintf(`{"proxies":{"Choice":{"type":"Selector","now":"%s","all":["DIRECT","REJECT"]}}}`, selected)), nil
			})}
			displayed := Snapshot{Source: source, Groups: []controller.Group{{Name: "Choice", All: []string{"DIRECT", "REJECT"}}}}
			err = a.SelectObserved(t.Context(), displayed.ProxySelection("Choice", "REJECT"))
			want := 0
			if phase == "confirmation" {
				want = 1
			}
			if err == nil || puts != want {
				t.Fatalf("selection crossed a reused PID: writes=%d, err=%v", puts, err)
			}
		})
	}
}
