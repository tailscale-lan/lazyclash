package app

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/testutil"
	"gopkg.in/yaml.v3"
)

func diffConfigMap(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil || doc == nil {
		t.Fatal("invalid preview configuration", err)
	}
	return doc
}

func TestSubscriptionDiffUsesSameSourceGlobalAndAppSettings(t *testing.T) {
	a, svc, path := customRulesApp(t, true)
	ctx := t.Context()
	id := testProfileID(t, a, "saved")
	testutil.NoError(t, editProfileOverrides(t, a, "", []byte("dns: {enable: true, nameserver: [192.0.2.11]}\nlog-level: warning\n")))
	testutil.NoError(t, editProfileOverrides(t, a, "saved", []byte("hosts: {local.example.invalid: 192.0.2.6}\nallow-lan: true\n")))
	draft, err := a.GetProfileCustomization(ctx, id)
	testutil.NoError(t, err)
	draft.Edits.Rules.Prepend = []string{"DOMAIN,local.example.invalid,LOCAL"}
	draft.Edits.Proxies = []mihomo.OutboundEdit{{
		Name: "new-node", Action: mihomo.OutboundAdd,
		Fields: map[string]any{"type": "socks5", "server": "127.0.0.1", "port": 1080},
	}}
	draft.Edits.Groups = []mihomo.OutboundEdit{{
		Name: "LOCAL", Action: mihomo.OutboundAdd,
		Fields: map[string]any{"type": "select", "proxies": []any{"new-node", "DIRECT"}},
	}}
	saved, err := a.SaveProfileCustomization(ctx, draft)
	testutil.NoError(t, err)
	if saved.localDiffRecipe == nil {
		t.Fatal("local recipe was not captured with the final config")
	}
	index := filepath.Join(a.Home, "profiles.json")
	indexBefore := read(t, index)
	_, targetBefore, err := a.load()
	testutil.NoError(t, err)
	runtimeBefore, err := a.ReadRuntimeConfig(ctx)
	testutil.NoError(t, err)
	actionsBefore := len(svc.actions)
	baseline, err := a.BuildProfileLocalBaseline(ctx, saved)
	testutil.NoError(t, err)
	base, final := diffConfigMap(t, baseline), diffConfigMap(t, saved.Effective)
	var changes []string
	for k, value := range base {
		if !reflect.DeepEqual(final[k], value) {
			changes = append(changes, k)
		}
	}
	for k := range final {
		if _, exists := base[k]; !exists {
			changes = append(changes, k)
		}
	}
	slices.Sort(changes)
	if !slices.Equal(changes, []string{"hosts", "proxies", "proxy-groups", "rules"}) {
		t.Fatalf("wrong layers in the scoped diff: %v", changes)
	}
	if !reflect.DeepEqual(base["dns"].(map[string]any)["nameserver"], []any{"192.0.2.11"}) ||
		base["mixed-port"] == nil || base["geox-url"] == nil || base["log-level"] == nil || final["allow-lan"] != base["allow-lan"] {
		t.Fatal("base lost the global override or managed settings")
	}
	_, targetAfter, err := a.load()
	runtimeAfter, readErr := a.ReadRuntimeConfig(ctx)
	if err != nil || readErr != nil || targetBefore != targetAfter || len(svc.actions) != actionsBefore ||
		!bytes.Equal(runtimeBefore, runtimeAfter) || !bytes.Equal(indexBefore, read(t, index)) {
		t.Fatal("preview changed installation, service or index")
	}

	// Force source and global recipe changes after holding the old snapshot.
	write(t, path, []byte("rules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, a.Refresh(ctx, "saved"))
	testutil.NoError(t, editProfileOverrides(t, a, "", []byte("dns: {enable: true, nameserver: [192.0.2.12]}\n")))
	testutil.NoError(t, a.SetCoreSetting(ctx, "log-level", "debug"))
	fresh, err := a.GetProfileCustomization(ctx, id)
	testutil.NoError(t, err)
	freshBaseline, err := a.BuildProfileLocalBaseline(ctx, fresh)
	if err != nil || bytes.Equal(freshBaseline, baseline) ||
		diffConfigMap(t, freshBaseline)["log-level"] != "debug" ||
		diffConfigMap(t, baseline)["log-level"] == "debug" {
		t.Fatal("new inputs did not change newly captured baseline", err)
	}
	captured, err := a.BuildProfileLocalBaseline(ctx, saved)
	if err != nil || !bytes.Equal(captured, baseline) {
		t.Fatal("baseline silently consulted the newer profile or settings", err)
	}
}

func TestSubscriptionDiffWithoutLocalEditsReturnsEqualPreview(t *testing.T) {
	a, _, _ := customRulesApp(t, false)
	ctx := t.Context()
	id := testProfileID(t, a, "saved")
	testutil.NoError(t, editProfileOverrides(t, a, "saved", []byte("hosts: {local.example.invalid: 192.0.2.6}\n")))
	testutil.NoError(t, a.SetProfileOverrideEnabled(ctx, id, false))
	snapshot, err := a.GetProfileCustomization(ctx, id)
	if err != nil || snapshot.BuildError != nil || !snapshot.HasProfileOverride || snapshot.ProfileOverrideEnabled ||
		snapshot.localDiffRecipe != nil {
		t.Fatal("a disabled document should not require a baseline build", err, snapshot.BuildError)
	}
	without, err := a.BuildProfileLocalBaseline(ctx, snapshot)
	if err != nil || !bytes.Equal(without, snapshot.Effective) || len(without) == 0 ||
		bytes.Contains(without, []byte("local.example.invalid")) {
		t.Fatal("no effective local changes should compare identical previews", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := a.BuildProfileLocalBaseline(cancelled, snapshot); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled baseline request did not honor its context", err)
	}
}

func TestSubscriptionDiffReportsUnbuildableBaselineWithoutChangingFullPreview(t *testing.T) {
	a, svc, path := customRulesApp(t, true)
	ctx := t.Context()
	id := testProfileID(t, a, "saved")
	// The local YAML makes the new upstream rule reference valid.
	testutil.NoError(t, editProfileOverrides(t, a, "saved", []byte("proxy-groups: [{name: ROUTE, type: select, proxies: [DIRECT]}, {name: FIXED, type: select, proxies: [DIRECT]}]\n")))
	write(t, path, []byte("rules: ['MATCH,FIXED']\n"))
	testutil.NoError(t, a.Refresh(ctx, "saved"))
	draft, err := a.GetProfileCustomization(ctx, id)
	if err != nil || draft.BuildError != nil || len(draft.Source) == 0 || len(draft.Effective) == 0 {
		t.Fatal("valid final preview was not available", err)
	}
	actions := len(svc.actions)
	index := filepath.Join(a.Home, "profiles.json")
	raw := read(t, index)
	baseline, err := a.BuildProfileLocalBaseline(ctx, draft)
	if err == nil || baseline != nil || len(svc.actions) != actions || !bytes.Equal(raw, read(t, index)) ||
		!bytes.Contains(draft.Effective, []byte("name: FIXED")) {
		t.Fatal("failed local baseline modified the full preview or saved inputs", err)
	}
}
