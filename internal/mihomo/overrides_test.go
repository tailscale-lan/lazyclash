package mihomo

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"reflect"
	"strings"
	"testing"
)

func TestYAMLDeepMerge(t *testing.T) {
	for _, tc := range []struct {
		name, original, override, want string
	}{
		{"scalar", "value: true", "value: false", "value: false"},
		{"type replacement", "value: [first]", "value: {first: 1}", "value: {first: 1}"},
		{"list replacement", "value: [first, second]", "value: [third]", "value: [third]"},
		{"empty list", "value: [first]", "value: []", "value: []"},
		{"explicit null", "value: {field: 1}", "value: null", "value: null"},
		{"nested additions", "value: {child: {a: 1}}", "value: {child: {b: 2}, flag: true}", "value: {child: {a: 1, b: 2}, flag: true}"},
		{"empty mapping", "value: {a: 1}", "value: {}", "value: {a: 1}"},
		{"empty mapping replaces scalar", "value: true", "value: {}", "value: {}"},
		{"omitted mapping field", "value: {a: 1, b: 2}", "value: {a: 3}", "value: {a: 3, b: 2}"},
		{"mixed keys", "value: {1: one, key: value}", "value: {key: new, other: extra}", "value: {1: one, key: new, other: extra}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original, err := decodeConfig([]byte(tc.original))
			testutil.NoError(t, err)
			override, err := decodeOverride([]byte(tc.override))
			testutil.NoError(t, err)
			want, err := decodeConfig([]byte(tc.want))
			testutil.NoError(t, err)
			mergeMapping(original, override)
			if !reflect.DeepEqual(original, want) {
				t.Fatalf("merged = %#v, want %#v", original, want)
			}
		})
	}
}

func TestYAMLMergeDoesNotMutateSource(t *testing.T) {
	src := map[string]any{"list": []any{map[string]any{"field": "original"}}}
	dst := map[string]any{}
	mergeMapping(dst, src)
	dst["list"].([]any)[0].(map[string]any)["field"] = "mutated"
	if src["list"].([]any)[0].(map[string]any)["field"] != "original" {
		t.Fatal("merge shares sequence items with the original layer")
	}
}

func TestYAMLOverrideSyntax(t *testing.T) {
	for _, raw := range []string{"", "# draft\n", "{}", "dns: {enable: !!bool true}", "template: &dns {enable: true}\ndns: {<<: *dns, listen: ''}"} {
		if err := CheckOverride([]byte(raw)); err != nil {
			t.Fatalf("valid standard override rejected: %q: %v", raw, err)
		}
	}
	for _, raw := range []string{
		"null", "[]", "dns: {field: [", "dns: 1\ndns: 2", "dns: {a: 1, a: 2}",
		"{}\n---\n{}", "dns: !replace {enable: true}", "extension: !<tag:example.com,2026:thing> private-token",
		"set: {secret: private-token}", "prepend-rules: []", "append-rules: []",
	} {
		if err := CheckOverride([]byte(raw)); err == nil || strings.Contains(err.Error(), "private-token") {
			t.Fatalf("invalid override accepted or leaked private values: %v", err)
		}
	}
	for _, layer := range []string{"global", "profile"} {
		opts := buildOptions("mode: rule")
		raw := []byte("dns: {a: 1, a: 2}")
		if layer == "global" {
			opts.GlobalOverride = raw
		} else {
			opts.Overrides = raw
		}
		if _, err := Build(opts); err == nil || !strings.Contains(err.Error(), layer+" YAML override") {
			t.Fatalf("missing %s layer diagnostic: %v", layer, err)
		}
	}
}
