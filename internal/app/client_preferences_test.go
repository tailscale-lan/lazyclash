package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestRemoteSubscriptionsInheritClientPreferencesAtFetch(t *testing.T) {
	a, svc := installedApp(t)
	ctx := t.Context()
	var inherited, explicit atomic.Pointer[string]
	var slow atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		value := r.UserAgent()
		if r.URL.Path == "/inherited" {
			inherited.Store(&value)
		} else {
			explicit.Store(&value)
		}
		if slow.Load() {
			<-r.Context().Done()
			return
		}
		_, _ = w.Write([]byte("rules: ['MATCH,DIRECT']\n"))
	}))
	defer server.Close()
	a.HTTP = server.Client()
	if _, err := a.SaveClientSettings(ctx, prefs.ClientEdit{Key: prefs.SubscriptionUserAgent, Value: "Global-One"}); err != nil {
		t.Fatal(err)
	}
	testutil.NoError(t, createTestProfile(ctx, a, ProfileDraft{Name: "inherited", Address: server.URL + "/inherited"}))
	testutil.NoError(t, createTestProfile(ctx, a, ProfileDraft{Name: "explicit", Address: server.URL + "/explicit", UserAgent: "Own/1"}))
	if *inherited.Load() != "Global-One" || *explicit.Load() != "Own/1" {
		t.Fatal("initial User-Agent inheritance incorrect")
	}

	saved := func(name string) ProfileSettings {
		t.Helper()
		r, err := a.GetProfileSettings(ctx, testProfileID(t, a, name))
		testutil.NoError(t, err)
		return r
	}
	original := saved("inherited")
	if original.UserAgent != "" {
		t.Fatal("global default was copied into the profile record")
	}
	local := fixtureFile(t, "profile.yaml", []byte("rules: ['MATCH,DIRECT']\n"))
	if _, err := a.SaveClientSettings(ctx, prefs.ClientEdit{Key: prefs.SubscriptionTimeout, Value: "1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveClientSettings(ctx, prefs.ClientEdit{Key: prefs.SubscriptionUserAgent, Value: "Global-Two"}); err != nil {
		t.Fatal(err)
	}
	if *inherited.Load() != "Global-One" || *explicit.Load() != "Own/1" || svc.active {
		t.Fatal("changing client preferences unexpectedly used the network or started the core")
	}
	if err := createTestProfile(ctx, a, ProfileDraft{Name: "local", Address: local}); err != nil || saved("local").UserAgent != "" {
		t.Fatal("local file used subscription network settings", err)
	}
	if _, err := a.RefreshAllProfiles(ctx); err != nil || *inherited.Load() != "Global-Two" || *explicit.Load() != "Own/1" {
		t.Fatal("refresh did not pick up current defaults", err)
	}
	preFailure := saved("inherited")
	slow.Store(true)
	start := time.Now()
	err := a.Refresh(ctx, "inherited")
	if err == nil || time.Since(start) > 4*time.Second || saved("inherited") != preFailure {
		t.Fatal("configured timeout did not preserve the prior subscription", err)
	}
	slow.Store(false)
	if _, err := a.SaveClientSettings(ctx, prefs.ClientEdit{Key: prefs.SubscriptionUserAgent, Value: ""}); err != nil {
		t.Fatal(err)
	}
	if err := a.Refresh(ctx, "inherited"); err != nil || *inherited.Load() != profile.DefaultSourceUserAgent() {
		t.Fatal("reset did not restore the built-in User-Agent", err)
	}
	values, err := a.ReadPreferences(ctx)
	if err != nil || values.Client.TimeoutSeconds() != 1 {
		t.Fatal("resetting one setting unexpectedly changed another", err)
	}
}

func TestManualProxyDelaySettingsAreRevalidatedAndSharedByBatch(t *testing.T) {
	t.Run("URL", func(t *testing.T) {
		const url = "https://delay.test/check?code=204"
		testManualProxyDelaySetting(t, prefs.ManualDelayEndpoint, url, url, 5*time.Second, http.StatusOK)
	})
	// Stale errors must neither replace a sample nor abort other tests as a
	// controller-wide failure.
	for _, code := range []int{http.StatusOK, http.StatusNotFound, http.StatusUnauthorized} {
		t.Run("timeout/"+http.StatusText(code), func(t *testing.T) {
			testManualProxyDelaySetting(t, prefs.ManualDelayTimeout, "12", controller.DefaultProxyDelayURL, 12*time.Second, code)
		})
	}
}

func testManualProxyDelaySetting(t *testing.T, key prefs.ClientSetting, value, wantURL string, wantTimeout time.Duration, firstStatus int) {
	a, _ := runningApp(t)
	entered, released := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/proxies":
			return proxyTestResponse(r, delayProxyFixture), nil
		case "/providers/proxies":
			return proxyTestResponse(r, `{"providers":{}}`), nil
		case "/configs":
			return proxyTestResponse(r, `{"mode":"rule"}`), nil
		default:
			if strings.HasSuffix(r.URL.Path, "/delay") {
				n := calls.Add(1)
				response := proxyTestResponse(r, `{"delay":31}`)
				if n == 1 {
					if r.URL.Query().Get("timeout") != "5000" {
						t.Error("wrong default delay timeout")
					}
					close(entered)
					select {
					case <-released:
						response.StatusCode = firstStatus
					case <-r.Context().Done():
						return nil, r.Context().Err()
					}
				} else {
					if r.URL.Query().Get("url") != wantURL || r.URL.Query().Get("timeout") != strconv.FormatInt(wantTimeout.Milliseconds(), 10) {
						t.Errorf("batch sent the wrong request: %v", r.URL.Query())
					}
					if deadline, ok := r.Context().Deadline(); !ok || time.Until(deadline) <= wantTimeout {
						t.Error("HTTP deadline did not allow for the configured probe timeout")
					}
				}
				return response, nil
			}
			if observed := proxyObservationResponse(r, delayProxyFixture); observed != nil {
				return observed, nil
			}
			return proxyTestResponse(r, `{"version":"v1.19.33"}`), nil
		}
	})}
	old, _ := delaySessionDirectory(t, a).Target("MAIN", "HK")
	session := a.NewProxyDelaySession(t.Context())
	t.Cleanup(func() { session.Close(); session.Wait() })
	id := startDelaySessionRun(t, session, old)
	select {
	case <-entered:
	case <-time.After(4 * time.Second):
		t.Fatal("manual probe never reached the controller")
	}
	if _, err := a.SaveClientSettings(t.Context(), prefs.ClientEdit{Key: key, Value: value}); err != nil {
		t.Fatal(err)
	}
	close(released)
	first := waitDelaySessionRuns(t, session, id)[id]
	if first.Err != nil || len(first.Targets) != 1 || first.Targets[0].State != ProxyDelayCancelled || first.Targets[0].Result.Delay != 0 {
		t.Fatalf("old measurement was accepted: %+v", first)
	}
	staleID := startDelaySessionRun(t, session, old)
	stale := waitDelaySessionRuns(t, session, staleID)[staleID]
	if len(stale.Targets) != 1 || stale.Targets[0].State != ProxyDelayCancelled || calls.Load() != 1 {
		t.Fatalf("stale target reached controller: %+v", stale)
	}
	fresh := delaySessionDirectory(t, a).Group("MAIN")
	batch := make([]ProxyDelayTarget, 0, 2)
	for _, target := range fresh {
		if target.Name == "HK" || target.Name == "DIRECT" {
			if target.Key().URL != wantURL || target.Key().Timeout != wantTimeout || target.Key().Source != old.Key().Source {
				t.Fatalf("probe settings should change without replacing the core: %+v", target.Key())
			}
			batch = append(batch, target)
		}
	}
	if len(batch) != 2 {
		t.Fatal("missing group targets")
	}
	id, err := session.Start(batch, false)
	testutil.NoError(t, err)
	results := make(map[string]ProxyDelayTargetUpdate)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	done := false
	for !done {
		select {
		case <-session.Wake():
			for _, next := range session.Updates() {
				if next.ID != id {
					continue
				}
				if next.Err != nil {
					t.Fatal(next.Err)
				}
				for _, sample := range next.Targets {
					if sample.State == ProxyDelaySuccess {
						results[sample.Target.Name] = sample
					}
				}
				done = next.Done
			}
		case <-ctx.Done():
			t.Fatal("batch did not finish")
		}
	}
	if len(results) != 2 || calls.Load() != 3 {
		t.Fatalf("batch did not use two fresh targets: %+v", results)
	}
	for _, sample := range results {
		if sample.Result.URL != wantURL || sample.Result.Delay != 31 {
			t.Fatalf("unexpected batch result: %+v", sample)
		}
	}
}

func TestClientSettingsCommitTogether(t *testing.T) {
	a, _ := installedApp(t)
	agent := prefs.ClientEdit{Key: prefs.SubscriptionUserAgent, Value: "Agent/1"}
	timeout := prefs.ClientEdit{Key: prefs.SubscriptionTimeout, Value: "301"}
	if _, err := a.SaveClientSettings(t.Context(), agent, timeout); err == nil {
		t.Fatal("accepted invalid timeout")
	}
	if p, err := a.ReadPreferences(t.Context()); err != nil || p.Client.SubscriptionUserAgent != "" {
		t.Fatal("invalid pair partially saved", err)
	}
	timeout.Value = "60"
	if _, err := a.SaveClientSettings(t.Context(), agent, timeout); err != nil {
		t.Fatal(err)
	}
	if p, err := a.ReadPreferences(t.Context()); err != nil || p.Client.SubscriptionUserAgent != agent.Value || p.Client.TimeoutSeconds() != 60 {
		t.Fatal("pair not persisted", err)
	}
}

func TestHWIDPreferenceAppliesToSubscriptionImportAndRefresh(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	var sent atomic.Pointer[string]
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		value := r.Header.Get("X-HWID")
		sent.Store(&value)
		_, _ = w.Write([]byte("rules: ['MATCH,DIRECT']\n"))
	}))
	defer server.Close()
	a.HTTP = server.Client()
	testutil.NoError(t, createTestProfile(ctx, a, ProfileDraft{Name: "device", Address: server.URL}))
	if *sent.Load() != profile.MachineHWID() {
		t.Fatalf("import sent %q instead of the automatic identifier", *sent.Load())
	}
	for value, want := range map[string]string{"custom-device-1": "custom-device-1", prefs.HWIDOff: ""} {
		_, err := a.SaveClientSettings(ctx, prefs.ClientEdit{Key: prefs.SubscriptionHWID, Value: value})
		testutil.NoError(t, err)
		testutil.NoError(t, a.Refresh(ctx, "device"))
		if *sent.Load() != want {
			t.Fatalf("setting %q sent %q", value, *sent.Load())
		}
	}
}

func TestProfileDownloadTimeoutOverrideAndInheritance(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	var attempts []int
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		deadline, ok := r.Context().Deadline()
		if !ok {
			t.Fatal("subscription request has no deadline")
		}
		attempts = append(attempts, int(time.Until(deadline).Round(time.Second)/time.Second))
		return proxyTestResponse(r, "rules: ['MATCH,DIRECT']"), nil
	})}
	setDefault := func(value string) {
		t.Helper()
		_, err := a.SaveClientSettings(ctx, prefs.ClientEdit{Key: prefs.SubscriptionTimeout, Value: value})
		testutil.NoError(t, err)
	}
	setDefault("11")
	draft := ProfileDraft{Name: "Custom", Address: "https://example.invalid/test", TimeoutSeconds: 45}
	saved, err := a.SaveProfile(ctx, draft)
	testutil.NoError(t, err)
	load := func() ProfileSettings {
		t.Helper()
		got, err := a.GetProfileSettings(ctx, saved.ID)
		testutil.NoError(t, err)
		return got
	}
	testutil.NoError(t, a.Refresh(ctx, saved.ID))
	edited := load()
	edited.TimeoutSeconds = 7
	testutil.NoError(t, a.SaveProfileSettings(ctx, edited))
	_, err = a.RefreshAllProfiles(ctx)
	testutil.NoError(t, err)
	edited = load()
	edited.Address += "-new"
	edited.TimeoutSeconds = 16
	testutil.NoError(t, a.SaveProfileSettings(ctx, edited))
	edited = load()
	edited.TimeoutSeconds = 0
	testutil.NoError(t, a.SaveProfileSettings(ctx, edited))
	testutil.NoError(t, a.Refresh(ctx, saved.ID))
	setDefault("21")
	testutil.NoError(t, a.Refresh(ctx, saved.ID))
	if !slices.Equal(attempts, []int{45, 45, 7, 16, 11, 21}) || load().TimeoutSeconds != 0 {
		t.Fatalf("unexpected download deadlines or persisted default: %v", attempts)
	}
	for _, invalid := range []int{-1, 301} {
		draft.TimeoutSeconds = invalid
		edited = load()
		edited.TimeoutSeconds = invalid
		if _, err := a.SaveProfile(ctx, draft); err == nil || a.SaveProfileSettings(ctx, edited) == nil || len(attempts) != 6 {
			t.Fatal("invalid timeout accepted or sent a request")
		}
	}
}
