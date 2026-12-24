package mihomo

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func buildOptions(base string) BuildOptions {
	return BuildOptions{Base: []byte(base), Controller: "127.0.0.1:19090", Secret: "managed-secret", MixedPort: 17890}
}

func builtConfig(t *testing.T, opts BuildOptions) map[string]any {
	t.Helper()
	raw, err := Build(opts)
	testutil.NoError(t, err)
	var cfg map[string]any
	testutil.NoError(t, yaml.Unmarshal(raw, &cfg))
	return cfg
}

func TestBuildPreservesNativeSelectionCaching(t *testing.T) {
	for _, tc := range []struct {
		name, base, override string
		present, enabled     bool
	}{
		{name: "omitted", base: "mode: rule"},
		{name: "disabled", base: "profile: {store-selected: false}", present: true},
		{name: "enabled", base: "profile: {store-selected: true}", present: true, enabled: true},
		{name: "disabled by override", base: "profile: {store-selected: true}", override: "profile: {store-selected: false}", present: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := buildOptions(tc.base)
			opts.Overrides = []byte(tc.override)
			profile := builtConfig(t, opts)["profile"].(map[string]any)
			value, present := profile["store-selected"]
			if present != tc.present || (present && value != tc.enabled) {
				t.Fatalf("store-selected = %v (present %v), want %v (present %v)", value, present, tc.enabled, tc.present)
			}
		})
	}
}

func TestGeoDefaultsFillOnlyMissingProfileFields(t *testing.T) {
	opts := buildOptions("geox-url: {geosite: https://rules.invalid/private}\nrules: ['MATCH,DIRECT']")
	cfg := builtConfig(t, opts)
	urls := cfg["geox-url"].(map[string]any)
	if cfg["geodata-mode"] != false || urls["geosite"] != "https://rules.invalid/private" || len(urls) != 4 {
		t.Fatal("missing cold-start mode, incomplete URL resolution or lost custom source")
	}
	for _, kind := range []string{"mmdb", "geoip", "asn"} {
		if urls[kind] != geodata.DefaultURLs()[kind] {
			t.Fatalf("unexpected %s source", kind)
		}
	}
	opts.Overrides = []byte("geodata-mode: true\ngeox-url: {mmdb: https://rules.invalid/override}")
	cfg = builtConfig(t, opts)
	urls = cfg["geox-url"].(map[string]any)
	if cfg["geodata-mode"] != true || urls["mmdb"] != "https://rules.invalid/override" || urls["geosite"] != "https://rules.invalid/private" {
		t.Fatal("defaults did not follow the profile override")
	}
}

func TestBuildFullProfileSeparatesUserRoutingAndApplicationSettings(t *testing.T) {
	opts := buildOptions(`external-controller: 0.0.0.0:9999
secret: subscription-secret
mixed-port: 9998
mode: direct
proxies:
  - {name: subscription-node, type: socks5, server: example.invalid, port: 1080}
proxy-groups:
  - {name: PROXY, type: select, proxies: [subscription-node, DIRECT]}
rules:
  - DOMAIN-SUFFIX,example.invalid,PROXY
  - MATCH,DIRECT
sniffer: {enable: true, force-dns-mapping: true}
experimental-field: {version: 9}
`)
	baseBefore := bytes.Clone(opts.Base)
	opts.Mode = "global"
	opts.Overrides = []byte(`sniffer: {enable: false}
log-level: debug
external-controller: 0.0.0.0:1234
tun: {stack: system, enable: true}
`)
	opts.Edits.Rules.Prepend = []string{"DOMAIN,private.example.invalid,REJECT", "DOMAIN,private.example.invalid,REJECT"}
	patchBefore := bytes.Clone(opts.Overrides)
	cfg := builtConfig(t, opts)
	if cfg["external-controller"] != opts.Controller || cfg["secret"] != opts.Secret || cfg["mixed-port"] != opts.MixedPort || cfg["mode"] != "global" {
		t.Fatal("application settings did not win over subscription settings")
	}
	if !reflect.DeepEqual(cfg["sniffer"], map[string]any{"enable": false, "force-dns-mapping": true}) {
		t.Fatal("override did not preserve unmentioned nested fields")
	}
	if cfg["experimental-field"].(map[string]any)["version"] != 9 {
		t.Fatal("unknown core configuration was discarded")
	}
	rules, _ := configRules(cfg)
	want := []string{"DOMAIN,private.example.invalid,REJECT", "DOMAIN,private.example.invalid,REJECT", bypassChinaSite, bypassChinaIP, "DOMAIN-SUFFIX,example.invalid,PROXY", bypassChinaResolved, "MATCH,DIRECT"}
	if !reflect.DeepEqual(rules, want) {
		t.Fatalf("rule order or duplicate preservation changed: %v", rules)
	}
	if !bytes.Equal(opts.Base, baseBefore) || !bytes.Equal(opts.Overrides, patchBefore) {
		t.Fatal("build mutated persisted input bytes")
	}
}

func TestBuildOverrideLayersThenEditsThenInstancePolicy(t *testing.T) {
	opts := buildOptions(`proxies: [{name: old, type: direct}]
proxy-groups: [{name: PROXY, type: select, proxies: [old]}]
rules: ["MATCH,PROXY"]
dns: {enable: false, default-nameserver: [127.0.0.3]}
`)
	opts.GlobalOverride = []byte(`rules: ["MATCH,DIRECT"]
dns: {enable: true, nameserver: [127.0.0.1], listen: "0.0.0.0:53"}
mixed-port: 12345
`)
	opts.Overrides = []byte(`proxies: [{name: replacement, type: direct}]
proxy-groups: [{name: PROXY, type: select, proxies: [replacement]}]
rules: ["MATCH,REJECT"]
dns: {nameserver: [127.0.0.2]}
ipv6: false
`)
	opts.Edits.Rules.Prepend = []string{"DOMAIN,local.invalid,DIRECT"}
	raw, report, err := BuildWithReport(opts)
	testutil.NoError(t, err)
	again, err := Build(opts)
	if err != nil || !bytes.Equal(again, raw) {
		t.Fatal("repeated build did not generate identical YAML", err)
	}
	cfg, err := decodeConfig(raw)
	testutil.NoError(t, err)
	dns := cfg["dns"].(map[string]any)
	if !reflect.DeepEqual(dns, map[string]any{
		"enable": true, "default-nameserver": []any{"127.0.0.3"},
		"nameserver": []any{"127.0.0.2"}, "listen": "",
	}) {
		t.Fatalf("unexpected DNS merge: %#v", dns)
	}
	nodes, _ := configEntries(cfg, "proxies")
	if len(nodes) != 1 || nodes[0].(map[string]any)["name"] != "replacement" {
		t.Fatal("override did not replace the entire proxy list")
	}
	rules, _ := configRules(cfg)
	if !reflect.DeepEqual(rules, []string{"DOMAIN,local.invalid,DIRECT", bypassChinaSite, bypassChinaIP, bypassChinaResolved, "MATCH,REJECT"}) {
		t.Fatalf("edits did not follow YAML override: %v", rules)
	}
	if cfg["mixed-port"] != opts.MixedPort || cfg["ipv6"] != true ||
		!reflect.DeepEqual(report.Managed, []string{"dns.listen", "ipv6", "mixed-port"}) {
		t.Fatalf("missing instance precedence or managed-field report: %v", report.Managed)
	}
	if len(report.RuleEditorRows) != 2 || report.RuleEditorRows[1].Source != EditSourceOverlay ||
		report.Rules[0].Source != EditSourceCustom {
		t.Fatal("missing rule provenance")
	}
	opts.Overrides = nil
	opts.Base = []byte("rules: [MATCH]")
	_, report, err = BuildWithReport(opts)
	if err != nil || len(report.RuleEditorRows) != 2 || report.RuleEditorRows[1].Source != EditSourceGlobalOverlay {
		t.Fatal("missing global rule provenance", err)
	}
}

func TestBuildAllowsResolverOverridesWithoutOpeningDNSListener(t *testing.T) {
	opts := buildOptions("rules: [\"MATCH,DIRECT\"]")
	opts.Overrides = []byte("dns: {enable: true, nameserver: [https://dns.example.invalid/dns-query]}")
	cfg := builtConfig(t, opts)
	dns := cfg["dns"].(map[string]any)
	if dns["enable"] != true || dns["listen"] != "" || len(dns["nameserver"].([]any)) != 1 {
		t.Fatal("resolver override did not preserve resolver policy with the managed listener boundary")
	}
}

func TestBuildDetectsReferencesAfterAllInputsAreAssembled(t *testing.T) {
	for _, tc := range []struct {
		name, base, reason string
	}{
		{name: "duplicate-group-node", base: "proxies: [{name: same, type: direct}]\nproxy-groups: [{name: same, type: select, proxies: [DIRECT]}]", reason: "duplicate"},
		{name: "builtin-node", base: "proxies: [{name: DIRECT, type: direct}]", reason: "reserved"},
		{name: "missing-group-target", base: "proxy-groups: [{name: PROXY, type: select, proxies: [missing]}]", reason: "unknown outbound"},
		{name: "missing-provider", base: "proxy-groups: [{name: PROXY, type: select, use: [missing]}]", reason: "unknown proxy provider"},
		{name: "group-cycle", base: "proxy-groups: [{name: one, type: select, proxies: [two]}, {name: two, type: select, proxies: [one]}]", reason: "cycle"},
		{name: "missing-rule-target", base: "rules: [\"DOMAIN,example.invalid,missing\"]", reason: "unknown outbound"},
		{name: "missing-rule-provider", base: "rules: [\"RULE-SET,missing,DIRECT\"]", reason: "unknown rule provider"},
		{name: "node-cycle", base: "proxies: [{name: one, type: direct, dialer-proxy: two}, {name: two, type: direct, dialer-proxy: one}]", reason: "cycle"},
		{name: "node-group-cycle", base: "proxies: [{name: one, type: direct, dialer-proxy: PROXY}]\nproxy-groups: [{name: PROXY, type: select, proxies: [one]}]", reason: "cycle"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Build(buildOptions(tc.base))
			if err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("expected %s, got %v", tc.reason, err)
			}
		})
	}
	// Patches may repair references before the final namespace is validated.
	opts := buildOptions("proxy-groups: [{name: PROXY, type: select, proxies: [new]}]\nrules: [\"MATCH,PROXY\"]")
	opts.Overrides = []byte("proxies: [{name: new, type: direct}]")
	builtConfig(t, opts)
}

func TestBuildProviderReferencesAndExplicitGlobalGroup(t *testing.T) {
	cfg := builtConfig(t, buildOptions(`proxy-providers:
  remote: {type: http, url: https://example.invalid/provider, interval: 3600}
rule-providers:
  custom: {type: inline, behavior: domain, payload: [example.invalid]}
proxy-groups:
  - {name: GLOBAL, type: select, proxies: [DIRECT], use: [remote]}
rules: ["RULE-SET,custom,GLOBAL", "MATCH,DIRECT"]
`))
	if cfg["proxy-providers"] == nil || cfg["rule-providers"] == nil {
		t.Fatal("full-profile providers were lost")
	}
}

func TestValidateSourceIsStructuralAndErrorsWithholdConfigurationValues(t *testing.T) {
	if err := ValidateSource([]byte("proxies: [{name: node, type: direct}]\nproxy-groups: [{name: source, type: select, proxies: [missing]}]\nrules: [\"MATCH,missing\"]")); err != nil {
		t.Fatal("source validation incorrectly requires its unused routing to resolve", err)
	}
	for _, raw := range []string{
		"", "null", "[]", "a: 1\na: 2", "a: 1\n---\na: 2",
		"proxies: {}", "proxy-groups: [private-token]",
		"proxy-providers: {remote: private-token}", "rules: [123]",
		"proxies: [{name: private-token, type: direct}, {name: private-token, type: direct}]",
	} {
		if err := ValidateSource([]byte(raw)); err == nil || strings.Contains(err.Error(), "private-token") {
			t.Fatalf("source accepted or leaked configuration: %v", err)
		}
	}
	opts := buildOptions("rules: [\"MATCH,private-token\"]")
	if _, err := Build(opts); err == nil || strings.Contains(err.Error(), "private-token") {
		t.Fatal("reference error leaked a configuration value", err)
	}
}

func TestBuildPreservesMihomoRegexAndPassRuleSyntax(t *testing.T) {
	// Each input was also accepted by the official v1.19.33 binary with -t.
	// Regex payloads contain commas; rule types are case-insensitive; MATCH can
	// select PASS directly or through a group and continue with later rules.
	for _, tc := range []struct{ name, base string }{
		{name: "domain-regex", base: `rules: ['DOMAIN-REGEX,^api[0-9]{1,3}\.example\.invalid$,DIRECT', 'MATCH,DIRECT']`},
		{name: "process-name-regex", base: `rules: ['PROCESS-NAME-REGEX,^foo(,bar)?$,DIRECT', 'MATCH,DIRECT']`},
		{name: "process-path-regex", base: `rules: ['process-path-regex,^/bin/foo(,bar)?$,DIRECT', 'match,DIRECT']`},
		{name: "lowercase-logic", base: `rules: ['and,((DOMAIN,a.invalid),(NETWORK,TCP)),DIRECT', 'match,DIRECT']`},
		{name: "match-pass", base: `rules: ['MATCH,PASS', 'DOMAIN,a.invalid,DIRECT', 'MATCH,REJECT']`},
		{name: "match-pass-group", base: "proxy-groups: [{name: maybe, type: select, proxies: [PASS,DIRECT]}]\nrules: ['MATCH,maybe', 'MATCH,DIRECT']"},
		{name: "existing-trailing-rule", base: `rules: ['MATCH,DIRECT', 'DOMAIN,a.invalid,REJECT']`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, err := decodeConfig([]byte(tc.base))
			testutil.NoError(t, err)
			opts := buildOptions(tc.base)
			opts.General = DefaultGeneralSettings()
			opts.General.BypassChina = "off"
			after := builtConfig(t, opts)
			if !reflect.DeepEqual(before["rules"], after["rules"]) {
				t.Fatal("builder rewrote core-specific rule syntax")
			}
		})
	}
}

func TestSourceNullContainersRemainEquivalentToOmittedFields(t *testing.T) {
	base := "proxies: null\nproxy-groups: null\nrules: null\nproxy-providers: null\nrule-providers: null\n"
	if err := ValidateSource([]byte(base)); err != nil {
		t.Fatal("valid native empty source containers were rejected", err)
	}
	builtConfig(t, buildOptions(base))
	opts := buildOptions("proxies: []\nrules: ['MATCH,DIRECT']\ndns: {enable: false}")
	opts.Overrides = []byte(base + "dns: null")
	cfg := builtConfig(t, opts)
	for _, key := range []string{"proxies", "proxy-groups", "proxy-providers", "rule-providers", "rules", "dns"} {
		if value, exists := cfg[key]; !exists || value != nil {
			t.Fatalf("%s was deleted or replaced: %v", key, value)
		}
	}
}

func TestValidateSourceRejectsErrorResponsesAndForeignCoreDocuments(t *testing.T) {
	for _, raw := range []string{
		"{}", "error: private-content-token", `{"error":"private-content-token","code":403}`,
		"outbounds: [{type: direct, tag: private-content-token}]",
		"outbounds: null\ndns: {servers: [{tag: private-content-token, type: local}]}",
		"inbounds: []\nmode: rule\nprivate-field: private-content-token",
	} {
		err := ValidateSource([]byte(raw))
		if err == nil || strings.Contains(err.Error(), "private-content-token") {
			t.Fatalf("unrecognized source was accepted or echoed: %v", err)
		}
	}
	for _, raw := range []string{
		"mode: rule", "mode: invalid-native-mode", "rules: []", "rules: null",
		"proxies: []", "proxies: null", "proxy-groups: []", "proxy-providers: {}",
		"rule-providers: null", "dns: {}", "hosts: {}", "sniffer: {}", "profile: {}",
		"rules: []\noutbounds: []\ncustom-extension: preserved",
	} {
		if err := ValidateSource([]byte(raw)); err != nil {
			t.Fatal("valid recognizable source container was rejected", err)
		}
	}
	// User templates may retain unknown extension fields. Applying the instance
	// mode must not mask an invalid mode in the supplied profile.
	cfg := builtConfig(t, buildOptions("custom-extension: preserved"))
	if cfg["custom-extension"] != "preserved" {
		t.Fatal("builder applied source-format restrictions to a template")
	}
	if _, err := Build(buildOptions("mode: invalid-native-mode")); err == nil {
		t.Fatal("invalid profile mode was silently replaced")
	}
	if cfg := builtConfig(t, buildOptions("mode: direct")); cfg["mode"] != DefaultMode {
		t.Fatalf("profile replaced the new instance's mode: %v", cfg["mode"])
	}
}
