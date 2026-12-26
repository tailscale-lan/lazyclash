package app

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProxyDelaySessionSharesDirectoryAndProbeAcrossGroups(t *testing.T) {
	a, _ := runningApp(t)
	var directoryReads, providerReads, probes atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/proxies":
			directoryReads.Add(1)
			return proxyTestResponse(r, delayProxyFixture), nil
		case "/providers/proxies":
			providerReads.Add(1)
			return proxyTestResponse(r, `{"providers":{}}`), nil
		case "/proxies/HK/delay":
			if probes.Add(1) == 1 {
				close(started)
			}
			select {
			case <-release:
				return proxyTestResponse(r, `{"delay":32}`), nil
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		case "/configs":
			return proxyTestResponse(r, `{"mode":"rule"}`), nil
		default:
			return proxyTestResponse(r, `{"version":"v1.19.33"}`), nil
		}
	})}
	directory := delaySessionDirectory(t, a)
	directoryReads.Store(0)
	providerReads.Store(0)
	first, _ := directory.Target("MAIN", "HK")
	second, _ := directory.Target("AUTO", "HK")
	session := a.NewProxyDelaySession(t.Context())
	t.Cleanup(func() { session.Close(); session.Wait() })
	firstID := startDelaySessionRun(t, session, first)
	select {
	case <-started:
	case <-time.After(4 * time.Second):
		t.Fatal("shared probe did not start")
	}
	secondID := startDelaySessionRun(t, session, second)
	session.Cancel(firstID)
	close(release)
	updates := waitDelaySessionRuns(t, session, firstID, secondID)
	if !updates[firstID].Cancelled || updates[secondID].Err != nil || len(updates[secondID].Targets) != 1 || updates[secondID].Targets[0].Result.Delay != 32 {
		t.Fatalf("cancel affected an independent subscriber: %+v", updates)
	}
	if directoryReads.Load() != 1 || providerReads.Load() != 1 || probes.Load() != 1 {
		t.Fatalf("directory=%d providers=%d probes=%d, want one each", directoryReads.Load(), providerReads.Load(), probes.Load())
	}
}

func TestProxyDelaySessionRejectsProviderReplacementDuringProbe(t *testing.T) {
	t.Run("adapter ID", func(t *testing.T) { testProxyDelayProviderReplacement(t, true) })
	t.Run("provider timestamp fallback", func(t *testing.T) { testProxyDelayProviderReplacement(t, false) })
}

func TestProxyDelaySessionRejectsReplacedStaticAdapter(t *testing.T) {
	for _, beforeProbe := range []bool{true, false} {
		name := "after dispatch"
		if beforeProbe {
			name = "before dispatch"
		}
		t.Run(name, func(t *testing.T) {
			a, _ := runningApp(t)
			const directory = `{"proxies":{"MAIN":{"type":"Selector","all":["HK"]},"HK":{"type":"Socks5","id":"original"}}}`
			var probes atomic.Int32
			a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/proxies":
					return proxyTestResponse(r, directory), nil
				case "/providers/proxies":
					return proxyTestResponse(r, `{"providers":{}}`), nil
				case "/proxies/HK":
					if beforeProbe || probes.Load() != 0 {
						return proxyTestResponse(r, `{"type":"Socks5","id":"replacement"}`), nil
					}
					return proxyObservationResponse(r, directory), nil
				case "/proxies/HK/delay":
					probes.Add(1)
					return proxyTestResponse(r, `{"delay":32}`), nil
				case "/configs":
					return proxyTestResponse(r, `{"mode":"rule"}`), nil
				default:
					return proxyTestResponse(r, `{"version":"v1.19.33"}`), nil
				}
			})}
			target, _ := delaySessionDirectory(t, a).Target("MAIN", "HK")
			session := a.NewProxyDelaySession(t.Context())
			t.Cleanup(func() { session.Close(); session.Wait() })
			id := startDelaySessionRun(t, session, target)
			update := waitDelaySessionRuns(t, session, id)[id]
			if len(update.Targets) != 1 || update.Targets[0].State != ProxyDelayCancelled || update.Err != nil {
				t.Fatalf("replaced adapter received a sample: %+v", update)
			}
			if beforeProbe && probes.Load() != 0 || !beforeProbe && probes.Load() != 1 {
				t.Fatalf("unexpected probe count: %d", probes.Load())
			}
		})
	}
}

func TestProxyDelaySessionReportsSharedDirectoryFailureAndCanRetry(t *testing.T) {
	a, _ := runningApp(t)
	var broken atomic.Bool
	var probes atomic.Int32
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/proxies":
			return proxyTestResponse(r, delayProxyFixture), nil
		case "/providers/proxies":
			if broken.Load() {
				return proxyTestResponse(r, `{}`), nil
			}
			return proxyTestResponse(r, `{"providers":{}}`), nil
		case "/proxies/HK/delay", "/proxies/DIRECT/delay":
			probes.Add(1)
			return proxyTestResponse(r, `{"delay":32}`), nil
		case "/configs":
			return proxyTestResponse(r, `{"mode":"rule"}`), nil
		default:
			return proxyTestResponse(r, `{"version":"v1.19.33"}`), nil
		}
	})}
	directory := delaySessionDirectory(t, a)
	first, _ := directory.Target("MAIN", "HK")
	second, _ := directory.Target("MAIN", "DIRECT")
	session := a.NewProxyDelaySession(t.Context())
	t.Cleanup(func() { session.Close(); session.Wait() })
	broken.Store(true)
	id, err := session.Start([]ProxyDelayTarget{first, second}, false)
	testutil.NoError(t, err)
	update := waitDelaySessionRuns(t, session, id)[id]
	if update.Err == nil || update.Completed != 2 || probes.Load() != 0 {
		t.Fatalf("shared discovery failure reported as node results: %+v, probes=%d", update, probes.Load())
	}
	for _, target := range update.Targets {
		if target.State != ProxyDelayCancelled {
			t.Fatalf("directory failure overwrote a node sample: %+v", target)
		}
	}
	broken.Store(false)
	id = startDelaySessionRun(t, session, first)
	update = waitDelaySessionRuns(t, session, id)[id]
	if update.Err != nil || len(update.Targets) != 1 || update.Targets[0].State != ProxyDelaySuccess || probes.Load() != 1 {
		t.Fatalf("retry did not recover: %+v, probes=%d", update, probes.Load())
	}
}

func testProxyDelayProviderReplacement(t *testing.T, useID bool) {
	a, _ := runningApp(t)
	var replaced atomic.Bool
	const before, after = "2026-01-01T00:00:00Z", "2026-01-01T00:00:01Z"
	directory := strings.Replace(providerDelayDirectory, `"vehicleType":"HTTP"`, `"vehicleType":"HTTP","updatedAt":"`+before+`"`, 1)
	if useID {
		directory = strings.Replace(directory, `"name":"remote / node"`, `"name":"remote / node","id":"first"`, 1)
	}
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/proxies":
			return proxyTestResponse(r, providerDelayProxyFixture), nil
		case "/providers/proxies":
			return proxyTestResponse(r, directory), nil
		case "/providers/proxies/remote / source":
			updated := before
			if replaced.Load() {
				updated = after
			}
			return proxyTestResponse(r, `{"name":"remote / source","updatedAt":"`+updated+`"}`), nil
		case "/providers/proxies/remote / source/remote / node":
			id := "first"
			if replaced.Load() {
				id = "second"
			}
			return proxyTestResponse(r, `{"name":"remote / node","type":"Shadowsocks","id":"`+id+`"}`), nil
		case "/providers/proxies/remote / source/remote / node/healthcheck":
			replaced.Store(true)
			return proxyTestResponse(r, `{"delay":41}`), nil
		case "/configs":
			return proxyTestResponse(r, `{"mode":"rule"}`), nil
		default:
			return proxyTestResponse(r, `{"version":"v1.19.33"}`), nil
		}
	})}
	target, ok := delaySessionDirectory(t, a).Target("MAIN", "remote / node")
	if !ok {
		t.Fatal("provider target not resolved")
	}
	session := a.NewProxyDelaySession(t.Context())
	t.Cleanup(func() { session.Close(); session.Wait() })
	id := startDelaySessionRun(t, session, target)
	result := waitDelaySessionRuns(t, session, id)[id]
	if !replaced.Load() || result.Err != nil || len(result.Targets) != 1 || result.Targets[0].State != ProxyDelayCancelled {
		t.Fatalf("same-name replacement received stale result: %+v", result)
	}
}

func TestProxyDelaySessionCancellationDuringPreparationDoesNotProbe(t *testing.T) {
	a, _ := runningApp(t)
	var preparing atomic.Bool
	var probes atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/proxies":
			if preparing.CompareAndSwap(true, false) {
				close(started)
				select {
				case <-release:
				case <-r.Context().Done():
					return nil, r.Context().Err()
				}
			}
			return proxyTestResponse(r, delayProxyFixture), nil
		case "/providers/proxies":
			return proxyTestResponse(r, `{"providers":{}}`), nil
		case "/proxies/HK/delay":
			probes.Add(1)
			return proxyTestResponse(r, `{"delay":32}`), nil
		case "/configs":
			return proxyTestResponse(r, `{"mode":"rule"}`), nil
		default:
			return proxyTestResponse(r, `{"version":"v1.19.33"}`), nil
		}
	})}
	target, _ := delaySessionDirectory(t, a).Target("MAIN", "HK")
	preparing.Store(true)
	session := a.NewProxyDelaySession(t.Context())
	t.Cleanup(func() { session.Close(); session.Wait() })
	cancelled := startDelaySessionRun(t, session, target)
	select {
	case <-started:
	case <-time.After(4 * time.Second):
		t.Fatal("directory request did not start")
	}
	session.Cancel(cancelled)
	replacement := startDelaySessionRun(t, session, target)
	close(release)
	updates := waitDelaySessionRuns(t, session, cancelled, replacement)
	if !updates[cancelled].Cancelled || updates[replacement].Err != nil || probes.Load() != 1 {
		t.Fatalf("only the replacement should probe: %+v, probes=%d", updates, probes.Load())
	}
}

func TestProxyDelaySessionRejectsATargetFromBeforeReload(t *testing.T) {
	a, _ := runningApp(t)
	var probes atomic.Int32
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/proxies":
			return proxyTestResponse(r, delayProxyFixture), nil
		case "/providers/proxies":
			return proxyTestResponse(r, `{"providers":{}}`), nil
		case "/configs":
			return proxyTestResponse(r, `{"mode":"rule"}`), nil
		case "/proxies/HK/delay":
			probes.Add(1)
			return proxyTestResponse(r, `{"delay":32}`), nil
		default:
			return proxyTestResponse(r, `{"version":"v1.19.33"}`), nil
		}
	})}
	old, _ := delaySessionDirectory(t, a).Target("MAIN", "HK")
	finish := a.beginProxyChange(proxyCoreScope)
	finish()
	session := a.NewProxyDelaySession(t.Context())
	t.Cleanup(func() { session.Close(); session.Wait() })
	oldID := startDelaySessionRun(t, session, old)
	oldResult := waitDelaySessionRuns(t, session, oldID)[oldID]
	if oldResult.Err == nil || probes.Load() != 0 {
		t.Fatalf("target from before reload reached control API: %+v, probes=%d", oldResult, probes.Load())
	}
	fresh, _ := delaySessionDirectory(t, a).Target("MAIN", "HK")
	freshID := startDelaySessionRun(t, session, fresh)
	freshResult := waitDelaySessionRuns(t, session, freshID)[freshID]
	if freshResult.Err != nil || probes.Load() != 1 || freshResult.Targets[0].Result.Delay != 32 {
		t.Fatalf("fresh target after reload did not run: %+v, probes=%d", freshResult, probes.Load())
	}
}

func delaySessionDirectory(t *testing.T, a *App) *ProxyDelayDirectory {
	t.Helper()
	snapshot, err := a.Snapshot(t.Context())
	if err != nil || snapshot.APIError != "" || snapshot.Source.Installation == "" {
		t.Fatalf("snapshot without verified proxy data: %s, %v", snapshot.APIError, err)
	}
	return NewProxyDelayDirectory(snapshot)
}

func startDelaySessionRun(t *testing.T, session *ProxyDelayScheduler, target ProxyDelayTarget) ProxyDelayRunID {
	t.Helper()
	if target.Name == "" {
		t.Fatal("test target was not resolved")
	}
	id, err := session.Start([]ProxyDelayTarget{target}, true)
	testutil.NoError(t, err)
	return id
}

func waitDelaySessionRuns(t *testing.T, session *ProxyDelayScheduler, ids ...ProxyDelayRunID) map[ProxyDelayRunID]ProxyDelayRunUpdate {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	completed := make(map[ProxyDelayRunID]ProxyDelayRunUpdate, len(ids))
	for len(completed) < len(ids) {
		select {
		case <-session.Wake():
			for _, item := range session.Updates() {
				if item.Done {
					completed[item.ID] = item
				}
			}
		case <-ctx.Done():
			t.Fatalf("only %d of %d delay runs completed", len(completed), len(ids))
		}
	}
	return completed
}
