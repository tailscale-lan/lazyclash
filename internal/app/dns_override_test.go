package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func dnsEdit(t *testing.T, a *App, dns mihomo.DNSOverride) CoreSettingsEdit {
	t.Helper()
	_, generation, err := a.load()
	testutil.NoError(t, err)
	return CoreSettingsEdit{Generation: generation, DNS: &dns}
}

func saveDNS(t *testing.T, a *App, dns mihomo.DNSOverride) {
	t.Helper()
	if confirmation, err := a.SaveCoreSettings(t.Context(), dnsEdit(t, a, dns), nil); err != nil || confirmation != nil {
		t.Fatalf("unexpected DNS restart or save error: %v", err)
	}
}

func TestInstanceDNSOverrideSurvivesRefreshAndReleasesInheritedFields(t *testing.T) {
	a, svc := installedApp(t)
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "first.yaml")
	source := []byte("dns: {enable: false, nameserver: [192.0.2.1]}\nrules: ['MATCH,DIRECT']\n")
	write(t, path, source)
	testutil.NoError(t, addTestSubscription(ctx, a, "one", path))
	testutil.NoError(t, editProfileOverrides(t, a, "", []byte("dns: {ipv6: true, enhanced-mode: redir-host}")))
	testutil.NoError(t, editProfileOverrides(t, a, "one", []byte("dns: {nameserver: [192.0.2.2]}")))
	const resolver = "https://resolver.invalid/private-user-path"
	d := mihomo.DNSOverride{Enabled: true, EnhancedMode: "fake-ip", IPv6: "off", Nameservers: resolver}
	saveDNS(t, a, d)
	reopened, err := New(a.Home, a.Name)
	testutil.NoError(t, err)
	reopened.Service, reopened.Validate = svc, a.Validate
	snap, err := reopened.Snapshot(ctx)
	if err != nil || snap.DNSOverride != d || snap.ProfileEditNotices != 3 {
		t.Fatalf("lost saved settings or override notices (%d): %v", snap.ProfileEditNotices, err)
	}
	if len(snap.ProfileDetails) != 1 || snap.ProfileDetails[0].EditNotices != 3 || !snap.ProfileDetails[0].Validated {
		t.Fatal("subscription summary lost the instance DNS conflicts")
	}
	raw, err := json.Marshal(snap)
	if err != nil || bytes.Contains(raw, []byte("private-user-path")) {
		t.Fatal("status JSON included a private upstream")
	}
	assert := func(enable bool, mode string, v6 bool, server string) {
		t.Helper()
		dns := appliedConfigFields(t, reopened)["dns"].(map[string]any)
		if dns["enable"] != enable || dns["listen"] != "" || dns["enhanced-mode"] != mode || dns["ipv6"] != v6 ||
			!reflect.DeepEqual(dns["nameserver"], []any{server}) {
			t.Fatal("unexpected effective DNS configuration")
		}
	}
	assert(true, "fake-ip", false, resolver)
	if !bytes.Equal(read(t, savedSourcePath(t, a, "one")), source) {
		t.Fatal("overwrote original subscription")
	}
	d.Nameservers, d.IPv6 = "", ""
	saveDNS(t, reopened, d)
	assert(true, "fake-ip", true, "192.0.2.2")
	second := fixtureFile(t, "second.yaml", []byte("dns: {enable: true, nameserver: [192.0.2.3]}\n"))
	testutil.NoError(t, addTestSubscription(ctx, reopened, "two", second))
	testutil.NoError(t, reopened.Apply(ctx, "two"))
	assert(true, "fake-ip", true, "192.0.2.3")
	write(t, second, []byte("dns: {enable: false, nameserver: [192.0.2.4]}\n"))
	testutil.NoError(t, reopened.Refresh(ctx, "two"))
	assert(true, "fake-ip", true, "192.0.2.4")
	saveDNS(t, reopened, mihomo.DNSOverride{})
	assert(false, "redir-host", true, "192.0.2.4")
	snap, err = reopened.Snapshot(ctx)
	if err != nil || snap.DNSOverride.Enabled || snap.DNSOverride.EnhancedMode != "fake-ip" || snap.ProfileEditNotices != 0 {
		t.Fatalf("disabled override lost saved values or retained diagnostics: %v", err)
	}
	profiles, err := reopened.ListProfiles(ctx)
	if err != nil || len(profiles) != 2 {
		t.Fatal("missing profile summary", err)
	}
	for _, info := range profiles {
		if !info.Validated || info.EditNotices != 0 {
			t.Fatal("profile still reports conflicts from the inactive DNS override")
		}
	}
}

func TestInstanceDNSOverrideUsesPinnedInputAndRollsBack(t *testing.T) {
	a, svc := installedApp(t)
	ctx := t.Context()
	path := fixtureFile(t, "source.yaml", []byte("dns: {enable: false, nameserver: [192.0.2.7]}\nrules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, addTestSubscription(ctx, a, "saved", path))
	lib, oldIndex, err := a.library().Load()
	testutil.NoError(t, err)
	id := testProfileID(t, a, "saved")
	pending := "dns: {enable: true, nameserver: [192.0.2.8]}\nrules: ['MATCH,REJECT']\n"
	entry := lib.Profiles[id]
	entry.Spec.Revision, entry.Spec.Source = digest([]byte(pending)), pending
	lib.Profiles[id] = entry
	testutil.NoError(t, a.library().Save(lib, oldIndex))
	svc.active = true
	puts := 0
	onProfileReload(t, a, func() int {
		puts++
		if puts == 1 {
			return http.StatusBadRequest
		}
		return http.StatusNoContent
	})
	edit := dnsEdit(t, a, mihomo.DNSOverride{Enabled: true, Nameservers: "192.0.2.9"})
	if _, err := a.SaveCoreSettings(ctx, edit, nil); err == nil {
		t.Fatal("a rejected reload succeeded")
	}
	if m, current, err := a.load(); err != nil || current != edit.Generation || m.DNSOverride.Enabled || puts != 2 {
		t.Fatal("rejected edit did not roll back the generation and reload the previous DNS settings", err)
	}
	saveDNS(t, a, *edit.DNS)
	saveDNS(t, a, *edit.DNS)
	if _, err := a.SaveCoreSettings(ctx, edit, nil); err == nil {
		t.Fatal("stale editor was able to write settings")
	}
	saveDNS(t, a, mihomo.DNSOverride{})
	applied := appliedConfigFields(t, a)
	dns := applied["dns"].(map[string]any)
	if dns["enable"] != false || !reflect.DeepEqual(dns["nameserver"], []any{"192.0.2.7"}) ||
		!reflect.DeepEqual(applied["rules"], []any{"MATCH,DIRECT"}) || puts != 4 || len(svc.actions) != 0 {
		t.Fatalf("used pending inputs or applied twice, reloads=%d actions=%v", puts, svc.actions)
	}
}

func TestDNSOverrideFailureAndMetadataOnlySave(t *testing.T) {
	a, svc := installedApp(t)
	ctx := t.Context()
	testutil.NoError(t, editProfileOverrides(t, a, "", []byte("dns: {enable: true, nameserver: [192.0.2.1]}")))
	rejected := errors.New("core rejected configuration")
	a.Validate = func(context.Context, string, string, string) error { return rejected }
	svc.active = true
	saveDNS(t, a, mihomo.DNSOverride{Enabled: true})
	edit := dnsEdit(t, a, mihomo.DNSOverride{Enabled: true, Nameservers: "192.0.2.2"})
	if _, err := a.SaveCoreSettings(ctx, edit, nil); !errors.Is(err, rejected) {
		t.Fatalf("validation error = %v", err)
	}
	if m, generation, err := a.load(); err != nil || generation != edit.Generation || !m.DNSOverride.Enabled ||
		m.DNSOverride.Nameservers != "" || m.EditNotices != 1 || len(svc.actions) > 0 {
		t.Fatalf("metadata lost or failed candidate published: %v", err)
	}
}

func TestKeepAliveDialogPublishesOneConfirmedEdit(t *testing.T) {
	a, svc := runningApp(t)
	edit := keepAliveEdit(t, a, "keep-alive-idle", "3")
	edit.KeepAlive.Interval = "11"
	confirmation, err := a.SaveCoreSettings(t.Context(), edit, nil)
	if err != nil || confirmation == nil || len(svc.actions) != 0 {
		t.Fatal("edit did not wait for confirmation", err)
	}
	if _, err := a.SaveCoreSettings(t.Context(), edit, confirmation); err != nil {
		t.Fatal(err)
	}
	m, _, err := a.load()
	if err != nil || m.CoreSettings.KeepAlive() != *edit.KeepAlive || !slices.Equal(svc.actions, []string{"restart"}) {
		t.Fatalf("settings were not committed together: %v %v", svc.actions, err)
	}
}

func TestDNSOverrideAndTUNRefreshManagedFields(t *testing.T) {
	a, svc := installedApp(t)
	attachTUN(t, a, svc)
	ctx := t.Context()
	addFixtureProfile(t, a, "one")
	testutil.NoError(t, a.Apply(ctx, "one"))
	testutil.NoError(t, editProfileOverrides(t, a, "", []byte("dns: {enable: false}")))
	check := func(enabled bool, notices int) {
		t.Helper()
		snap, err := a.Snapshot(ctx)
		if err != nil || snap.ProfileEditNotices != notices || len(snap.ProfileDetails) != 1 ||
			snap.ProfileDetails[0].EditNotices != notices || !snap.ProfileDetails[0].Validated {
			t.Fatalf("expected %d managed fields after DNS/TUN change: %v", notices, err)
		}
		if dns := appliedConfigFields(t, a)["dns"].(map[string]any); dns["enable"] != enabled || dns["listen"] != "" {
			t.Fatalf("expected private DNS with enable=%t", enabled)
		}
	}
	check(false, 0)
	testutil.NoError(t, a.SetTUN(ctx, true))
	check(true, 1)
	saveDNS(t, a, mihomo.DNSOverride{Enabled: true, Nameservers: "192.0.2.9"})
	check(true, 1)
	saveDNS(t, a, mihomo.DNSOverride{})
	check(true, 1)
	testutil.NoError(t, a.SetTUN(ctx, false))
	check(false, 0)
}

func TestDNSRevertIgnoresCachedFailureForPublishedProfile(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	addFixtureProfile(t, a, "current")
	id := testProfileID(t, a, "current")
	validate := a.Validate
	a.Validate = func(context.Context, string, string, string) error { return errors.New("transient validation failure") }
	if err := a.ValidateSavedProfile(ctx, id); err == nil {
		t.Fatal("expected the temporary validation failure")
	}
	a.Validate = validate
	saveDNS(t, a, mihomo.DNSOverride{Enabled: true, Nameservers: "192.0.2.53"})
	saveDNS(t, a, mihomo.DNSOverride{})
	snap, err := a.Snapshot(ctx)
	if err != nil || len(snap.ProfileDetails) != 1 || !snap.ProfileDetails[0].Validated ||
		snap.ProfileDetails[0].ValidationFailure.Code != "" || len(snap.UnvalidatedProfiles) != 0 {
		t.Fatal("the deployed profile inherited an old cached failure after reverting DNS", err)
	}
}

func TestDNSAndTUNPreserveAccessSettings(t *testing.T) {
	a, svc := installedApp(t)
	attachTUN(t, a, svc)
	ctx := t.Context()
	current, err := a.GetRuntimeSettings(ctx)
	testutil.NoError(t, err)
	ports := availableSettings(t)
	ports.ExternalControlPaused = true
	ports.LANAllowedIPs = "192.0.2.0/24"
	plan, err := a.PrepareRuntimeSettingsEdit(ctx, current, ports)
	testutil.NoError(t, err)
	applyFixtureSettings(t, ctx, a, plan)
	auth, err := a.GetProxyAuth(ctx)
	testutil.NoError(t, err)
	plan, err = a.PrepareProxyAuth(ctx, auth, []ProxyAuthUser{{Username: "client", Password: "test-only"}})
	testutil.NoError(t, err)
	applyFixtureSettings(t, ctx, a, plan)
	before := appliedConfigFields(t, a)
	check := func() {
		t.Helper()
		after := appliedConfigFields(t, a)
		for _, key := range []string{"authentication", "lan-allowed-ips", "external-controller", "secret", "mixed-port"} {
			if !reflect.DeepEqual(before[key], after[key]) {
				t.Fatalf("DNS/TUN modified %s", key)
			}
		}
		saved, err := a.GetRuntimeSettings(ctx)
		if err != nil || !saved.ExternalControlPaused || saved.ControllerPort != ports.ControllerPort ||
			saved.LANAllowedIPs != ports.LANAllowedIPs || saved.ProxyUserCount != 1 {
			t.Fatal("lost paused control API, source restrictions or proxy accounts", err)
		}
	}
	check()
	saveDNS(t, a, mihomo.DNSOverride{Enabled: true, Nameservers: "192.0.2.53"})
	check()
	testutil.NoError(t, a.SetTUN(ctx, true))
	check()
	testutil.NoError(t, a.SetTUN(ctx, false))
	check()
	saveDNS(t, a, mihomo.DNSOverride{})
	check()
	if !reflect.DeepEqual(before["dns"], appliedConfigFields(t, a)["dns"]) {
		t.Fatal("DNS did not recover the complete original policy")
	}
}
