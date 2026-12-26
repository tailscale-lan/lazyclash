package mihomo

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Inspect the emitted mapping, not a Go map that would lose its priority order.
func checkDNSPolicy(t *testing.T, raw []byte, field string, want ...string) {
	t.Helper()
	var config struct{ DNS map[string]yaml.Node }
	testutil.NoError(t, yaml.Unmarshal(raw, &config))
	policy := config.DNS[field]
	if policy.Kind != yaml.MappingNode {
		t.Fatalf("dns.%s is not a mapping", field)
	}
	var got []string
	for i := 0; i < len(policy.Content); i += 2 {
		got = append(got, policy.Content[i].Value)
	}
	if !slices.Equal(got, want) {
		t.Errorf("dns.%s keys = %v, want %v", field, got, want)
	}
}

func TestDNSPolicyOrderSurvivesConfigRewrites(t *testing.T) {
	const source = `mode: rule
tls: {certificate: /runtime/cert.pem}
dns:
  nameserver-policy:
    rule-set:z: [192.0.2.10, 192.0.2.11]
    rule-set:a: 192.0.2.20
  proxy-server-nameserver-policy: {z.example: 192.0.2.30, a.example: [192.0.2.40]}
`
	opts := buildOptions(source)
	for _, tc := range []struct {
		name    string
		rewrite func() ([]byte, error)
	}{
		{"build", func() ([]byte, error) { return Build(opts) }},
		{"build with TUN", func() ([]byte, error) {
			tun := opts
			tun.TUN, tun.ServiceName = true, "lazyclash-test"
			return Build(tun)
		}},
		{"mode", func() ([]byte, error) { return WithMode(opts.Base, "global") }},
		{"general", func() ([]byte, error) { return WithGeneralSettings(opts.Base, DefaultGeneralSettings(), false) }},
		{"listeners", func() ([]byte, error) { return EffectiveListeners(opts) }},
		{"enable TUN", func() ([]byte, error) { return WithTUN(opts.Base, true, "lazyclash-test") }},
		{"disable TUN", func() ([]byte, error) { return WithTUN(opts.Base, false, "") }},
		{"without TUN", func() ([]byte, error) { return WithoutTUN(opts.Base, DefaultGeneralSettings()) }},
		{"validation paths", func() ([]byte, error) {
			out, _, err := ValidationConfig(opts.Base, "/runtime")
			return out, err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := tc.rewrite()
			testutil.NoError(t, err)
			checkDNSPolicy(t, out, "nameserver-policy", "rule-set:z", "rule-set:a")
			checkDNSPolicy(t, out, "proxy-server-nameserver-policy", "z.example", "a.example")
		})
	}
}

func TestDNSPolicyLayerOrderAndValues(t *testing.T) {
	opts := buildOptions(`dns:
  nameserver-policy: {z: [old, unused], a: kept}
  proxy-server-nameserver-policy: {y: first, b: second}
`)
	opts.GlobalOverride = []byte(`dns:
  nameserver-policy: {m: global, z: [new], c: added}
  proxy-server-nameserver-policy: {x: third, y: replaced}
`)
	opts.Overrides = []byte(`dns:
  nameserver-policy: {v: local, m: replaced, d: last}
  proxy-server-nameserver-policy: {w: fourth, a: fifth}
`)
	out, err := Build(opts)
	testutil.NoError(t, err)
	preview, _, err := BuildWithReport(opts)
	if err != nil || !bytes.Equal(out, preview) {
		t.Fatalf("preview and build disagree: %v", err)
	}
	checkDNSPolicy(t, out, "nameserver-policy", "z", "a", "m", "c", "v", "d")
	checkDNSPolicy(t, out, "proxy-server-nameserver-policy", "y", "b", "x", "w", "a")
	var actual struct {
		DNS struct {
			Policy map[string]any `yaml:"nameserver-policy"`
		}
	}
	testutil.NoError(t, yaml.Unmarshal(out, &actual))
	want := map[string]any{"z": []any{"new"}, "a": "kept", "m": "replaced", "c": "added", "v": "local", "d": "last"}
	if !reflect.DeepEqual(actual.DNS.Policy, want) {
		t.Fatalf("merged policy = %#v, want %#v", actual.DNS.Policy, want)
	}
}

func TestDNSPolicyResetAndAliases(t *testing.T) {
	for _, reset := range []string{"dns: null", "dns: {nameserver-policy: null}", "dns: {nameserver-policy: []}"} {
		opts := buildOptions("dns: {nameserver-policy: {a: old, b: old}}")
		opts.GlobalOverride = []byte(reset)
		opts.Overrides = []byte("dns: {nameserver-policy: {z: new, a: new}}")
		out, err := Build(opts)
		testutil.NoError(t, err)
		checkDNSPolicy(t, out, "nameserver-policy", "z", "a")
	}
	opts := buildOptions(`upstream: &upstream [192.0.2.1]
policy: &policy
  z: *upstream
  a: *upstream
defaults: &defaults
  nameserver-policy: *policy
  proxy-server-nameserver-policy: {<<: *policy, m: 192.0.2.2}
<<: {dns: {<<: *defaults}}
`)
	opts.Overrides = []byte(`custom: &custom {x: [192.0.2.3], b: 192.0.2.4}
dns: {nameserver-policy: *custom}
`)
	out, err := Build(opts)
	testutil.NoError(t, err)
	checkDNSPolicy(t, out, "nameserver-policy", "z", "a", "x", "b")
	checkDNSPolicy(t, out, "proxy-server-nameserver-policy", "z", "a", "m")
}

func TestDNSPolicyInvalidLayerRedactsValues(t *testing.T) {
	for _, bad := range []string{
		"dns: {nameserver-policy: {z: private-value, z: duplicate}}",
		"dns: {nameserver-policy: &loop {z: private-value, <<: *loop}}",
	} {
		opts := buildOptions(bad)
		if _, err := Build(opts); err == nil || strings.Contains(err.Error(), "private-value") {
			t.Fatalf("invalid policy accepted or value exposed: %v", err)
		}
		if err := CheckOverride(opts.Base); err == nil || strings.Contains(err.Error(), "private-value") {
			t.Fatalf("invalid override accepted or value exposed: %v", err)
		}
	}
}

func TestDNSPolicyRejectsCollidingEncodedKeys(t *testing.T) {
	// Both keys become 127 in the serialized mapping. yaml.v3 rejects
	// duplicate scalar keys even when they have different tags.
	opts := buildOptions("dns: {nameserver-policy: {0x7f: private-value}}")
	opts.Overrides = []byte("dns: {nameserver-policy: {'127': other}}")
	if out, err := Build(opts); err == nil || len(out) != 0 || strings.Contains(err.Error(), "private-value") {
		t.Fatalf("ambiguous policy accepted or value exposed: %v", err)
	}
	raw := []byte("dns: {nameserver-policy: {0x7f: private-value, '127': other}}")
	if out, err := WithMode(raw, "direct"); err == nil || len(out) != 0 || strings.Contains(err.Error(), "private-value") {
		t.Fatalf("ambiguous rewrite accepted or value exposed: %v", err)
	}
}

func TestDNSPolicyMergeSequenceAndLiteralKeys(t *testing.T) {
	opts := buildOptions(`first: &first {z: first, a: original}
second: &second {z: ignored, y: second}
dns:
  nameserver-policy:
    before: head
    <<: [*first, *second]
    a: explicit
    after: tail
  proxy-server-nameserver-policy:
    'z.example': 'on'
    '<<': 'null'
    123: [192.0.2.3]
`)
	out, err := Build(opts)
	testutil.NoError(t, err)
	checkDNSPolicy(t, out, "nameserver-policy", "before", "z", "a", "y", "after")
	checkDNSPolicy(t, out, "proxy-server-nameserver-policy", "z.example", "<<", "123")
	var parsed struct {
		DNS struct {
			Policy map[string]string `yaml:"nameserver-policy"`
			Proxy  map[any]any       `yaml:"proxy-server-nameserver-policy"`
		}
	}
	testutil.NoError(t, yaml.Unmarshal(out, &parsed))
	if p := parsed.DNS.Policy; p["z"] != "first" || p["a"] != "explicit" || p["y"] != "second" {
		t.Fatalf("incorrect YAML merge precedence: %v", p)
	}
	if p := parsed.DNS.Proxy; p["z.example"] != "on" || p["<<"] != "null" || p[123] == nil {
		t.Fatalf("key or scalar type changed: %v", p)
	}
}
