package mihomo

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"reflect"
	"slices"
	"testing"
)

func TestBuildOwnershipFollowsTUNWithoutChangingDefaults(t *testing.T) {
	for _, tc := range []struct {
		name, base, global, local string
		input                     EditSource
		wantDNS                   any
	}{
		{"absent", "mode: rule", "", "", "", false},
		{"source", "dns: {enable: false}", "", "", EditSourceBase, false},
		{"global", "dns: {enable: false}", "dns: {enable: true}", "dns: {ipv6: false}", EditSourceGlobalOverlay, true},
		{"profile", "mode: rule", "dns: {enable: true}", "dns: {enable: false}", EditSourceOverlay, false},
		{"explicit null", "mode: rule", "", "dns: {enable: null}", EditSourceOverlay, nil},
		{"cleared parent", "mode: rule", "dns: {enable: true, listen: ''}", "dns: null", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := buildOptions(tc.base)
			opts.GlobalOverride, opts.Overrides = []byte(tc.global), []byte(tc.local)
			opts.ServiceName = "lazyclash-test"
			opts.General = DefaultGeneralSettings()
			opts.General.IPv6 = "off"
			for _, tun := range []bool{false, true, false} {
				opts.TUN = tun
				raw, report, err := BuildWithReport(opts)
				testutil.NoError(t, err)
				if plain, err := Build(opts); err != nil || !bytes.Equal(raw, plain) {
					t.Fatalf("preview diverged from deployment: %v", err)
				}
				cfg, err := decodeConfig(raw)
				testutil.NoError(t, err)
				dns, _ := cfg["dns"].(map[string]any)
				wantDNS, owner, ipv6Owner := tc.wantDNS, tc.input, EditSourceSettings
				if tun {
					wantDNS, owner, ipv6Owner = true, EditSourceTUN, EditSourceTUN
				}
				if dns["enable"] != wantDNS || cfg["ipv6"] != tun || cfg["tcp-concurrent"] != false {
					t.Fatalf("unexpected settings or TUN values with TUN=%v", tun)
				}
				if report.Ownership["dns.enable"] != (FieldOwnership{tc.input, owner}) || report.Ownership["ipv6"].Effective != ipv6Owner {
					t.Fatalf("incorrect provenance with TUN=%v: %v", tun, report.Ownership)
				}
				var want []string
				if tun && (tc.input == EditSourceOverlay || tc.input == EditSourceGlobalOverlay) {
					want = []string{"dns.enable"}
				}
				if !slices.Equal(report.Managed, want) {
					t.Fatalf("TUN=%v: managed paths %v, want %v", tun, report.Managed, want)
				}
			}
		})
	}
}

func TestBuildOwnershipUsesLastAuthoredLayerEvenForInvalidDrafts(t *testing.T) {
	opts := buildOptions("mode: rule\nprofile: {store-selected: true}")
	opts.GlobalOverride = []byte("dns: {listen: ''}\nsecret: example\nipv6: false\ntls: {private-key: example}\n")
	opts.Overrides = []byte("ipv6: true\nprofile: {store-fake-ip: null}\ntcp-concurrent: true\n")
	for _, invalid := range []bool{false, true} {
		if invalid {
			opts.Edits.Rules.Prepend = []string{"MATCH,missing"}
		}
		raw, report, err := BuildWithReport(opts)
		if (err != nil) != invalid {
			t.Fatalf("invalid=%v: unexpected result: %v", invalid, err)
		}
		want := []string{"dns.listen", "ipv6", "profile.store-fake-ip", "secret", "tcp-concurrent", "tls.private-key"}
		if !slices.Equal(report.Managed, want) {
			t.Fatalf("managed paths %v, want %v", report.Managed, want)
		}
		for _, path := range want {
			input := EditSourceGlobalOverlay
			if path == "ipv6" || path == "profile.store-fake-ip" || path == "tcp-concurrent" {
				input = EditSourceOverlay
			}
			if report.Ownership[path] != (FieldOwnership{input, EditSourceSettings}) {
				t.Errorf("unexpected policy for %s: %v", path, report.Ownership[path])
			}
		}
		if !invalid {
			cfg, err := decodeConfig(raw)
			if err != nil || cfg["tcp-concurrent"] != false || cfg["ipv6"] != true || cfg["secret"] != opts.Secret {
				t.Fatalf("instance settings lost: %v", err)
			}
		}
	}
}

func TestBuildOwnershipTracksTUNResolverDefaults(t *testing.T) {
	for key, defaults := range map[string][]any{
		"nameserver":         {"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"},
		"default-nameserver": {"1.1.1.1", "8.8.8.8"},
	} {
		path := "dns." + key
		field := func(value string) string { return "dns: {" + key + ": " + value + "}" }
		for _, tc := range []struct {
			name, base, global, local string
			input                     EditSource
			value                     any
		}{
			{"absent", "mode: rule", "", "", "", nil},
			{"source null", field("null"), "", "", EditSourceBase, nil},
			{"global null", field("[192.0.2.1]"), field("null"), "dns: {ipv6: false}", EditSourceGlobalOverlay, nil},
			{"profile null", "mode: rule", field("[192.0.2.1]"), field("null"), EditSourceOverlay, nil},
			{"cleared parent", field("[192.0.2.1]"), field("null"), "dns: null", "", nil},
			{"empty list", "mode: rule", field("null"), field("[]"), EditSourceOverlay, []any{}},
			{"supplied", "mode: rule", field("[192.0.2.1]"), "", EditSourceGlobalOverlay, []any{"192.0.2.1"}},
		} {
			t.Run(key+"/"+tc.name, func(t *testing.T) {
				opts := buildOptions(tc.base)
				opts.GlobalOverride, opts.Overrides = []byte(tc.global), []byte(tc.local)
				opts.ServiceName = "lazyclash-test"
				for _, tun := range []bool{false, true, false} {
					opts.TUN = tun
					raw, report, err := BuildWithReport(opts)
					testutil.NoError(t, err)
					if plain, err := Build(opts); err != nil || !bytes.Equal(plain, raw) {
						t.Fatalf("TUN=%v: preview diverged from deployment: %v", tun, err)
					}
					cfg, err := decodeConfig(raw)
					testutil.NoError(t, err)
					dns, _ := cfg["dns"].(map[string]any)
					want, owner := tc.value, tc.input
					if want == nil && tun {
						want, owner = defaults, EditSourceTUNDefault
					}
					if !reflect.DeepEqual(dns[key], want) {
						t.Fatalf("TUN=%v: upstream selection changed", tun)
					}
					if got, ok := report.Ownership[path]; !ok || got != (FieldOwnership{Input: tc.input, Effective: owner}) {
						t.Fatalf("TUN=%v: incorrect ownership for %s: %+v", tun, path, got)
					}
					managed := owner == EditSourceTUNDefault && (tc.input == EditSourceGlobalOverlay || tc.input == EditSourceOverlay)
					if slices.Contains(report.Managed, path) != managed {
						t.Fatalf("TUN=%v: wrong overridden fields: %v", tun, report.Managed)
					}
				}
			})
		}
	}
}

func TestBuildOwnershipAppliesInstanceDNSBeforeTUNDefaults(t *testing.T) {
	opts := buildOptions("dns: {nameserver: [192.0.2.1]}")
	opts.GlobalOverride = []byte("dns: {default-nameserver: null}")
	opts.Overrides = []byte("dns: {nameserver: null}")
	opts.ServiceName, opts.TUN = "lazyclash-test", true
	opts.DNSOverride = DNSOverride{Enabled: true, Nameservers: "192.0.2.2"}
	for _, invalid := range []bool{false, true} {
		if invalid {
			opts.Edits.Rules.Prepend = []string{"MATCH,missing"}
		}
		raw, report, err := BuildWithReport(opts)
		if (err != nil) != invalid {
			t.Fatalf("invalid=%v: unexpected result: %v", invalid, err)
		}
		if report.Ownership["dns.nameserver"] != (FieldOwnership{Input: EditSourceOverlay, Effective: EditSourceSettings}) ||
			report.Ownership["dns.default-nameserver"] != (FieldOwnership{Input: EditSourceGlobalOverlay, Effective: EditSourceTUNDefault}) ||
			!slices.Equal(report.Managed, []string{"dns.default-nameserver", "dns.nameserver"}) ||
			report.Ownership["dns.enable"].Effective != EditSourceTUN {
			t.Fatalf("invalid=%v: wrong instance or TUN resolver ownership", invalid)
		}
		if !invalid {
			cfg, err := decodeConfig(raw)
			testutil.NoError(t, err)
			dns := cfg["dns"].(map[string]any)
			if !reflect.DeepEqual(dns["nameserver"], []any{"192.0.2.2"}) ||
				!reflect.DeepEqual(dns["default-nameserver"], []any{"1.1.1.1", "8.8.8.8"}) {
				t.Fatal("TUN changed the configured upstream or missed the bootstrap default")
			}
		}
	}
}
