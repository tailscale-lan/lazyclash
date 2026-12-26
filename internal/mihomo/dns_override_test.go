package mihomo

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestDNSOverrideInheritsUnselectedFieldsAndPreservesPolicyOrder(t *testing.T) {
	opts := buildOptions(`dns:
  enable: false
  nameserver: [192.0.2.1]
  fallback: [192.0.2.2]
  nameserver-policy: {z: 192.0.2.3, a: 192.0.2.4}
  proxy-server-nameserver-policy: {y: 192.0.2.5, b: 192.0.2.6}
`)
	opts.GlobalOverride = []byte("dns: {enhanced-mode: redir-host, ipv6: true}\n")
	opts.Overrides = []byte("dns: {enable: false, nameserver: [192.0.2.7], listen: ':53'}\n")
	opts.ServiceName = "lazyclash-test"
	opts.DNSOverride = DNSOverride{Enabled: true, EnhancedMode: "fake-ip", Nameservers: " 192.0.2.8 \r\n \nhttps://resolver.example/dns-query#DIRECT"}
	for _, tun := range []bool{false, true} {
		opts.TUN = tun
		raw, report, err := BuildWithReport(opts)
		testutil.NoError(t, err)
		if plain, err := Build(opts); err != nil || !bytes.Equal(plain, raw) {
			t.Fatalf("preview and deployment diverged: %v", err)
		}
		checkDNSPolicy(t, raw, "nameserver-policy", "z", "a")
		checkDNSPolicy(t, raw, "proxy-server-nameserver-policy", "y", "b")
		cfg, err := decodeConfig(raw)
		testutil.NoError(t, err)
		dns := cfg["dns"].(map[string]any)
		if dns["enable"] != true || dns["listen"] != "" || dns["ipv6"] != true || dns["enhanced-mode"] != "fake-ip" ||
			!reflect.DeepEqual(dns["nameserver"], []any{"192.0.2.8", "https://resolver.example/dns-query#DIRECT"}) ||
			!reflect.DeepEqual(dns["fallback"], []any{"192.0.2.2"}) {
			t.Fatal("the resolver overrides replaced inherited fields or exposed a listener")
		}
		owner := EditSourceSettings
		if tun {
			owner = EditSourceTUN
		}
		if !slices.Equal(report.Managed, []string{"dns.enable", "dns.enhanced-mode", "dns.listen", "dns.nameserver"}) ||
			report.Ownership["dns.enable"] != (FieldOwnership{EditSourceOverlay, owner}) ||
			report.Ownership["dns.ipv6"].Effective != EditSourceGlobalOverlay ||
			report.Ownership["dns.nameserver"] != (FieldOwnership{EditSourceOverlay, EditSourceSettings}) {
			t.Fatalf("incorrect resolver ownership with TUN=%v: %v", tun, report.Ownership)
		}
	}
	opts.TUN = false
	opts.DNSOverride = DNSOverride{Enabled: true, IPv6: "off"}
	dns := builtConfig(t, opts)["dns"].(map[string]any)
	if dns["ipv6"] != false || dns["enhanced-mode"] != "redir-host" || !reflect.DeepEqual(dns["nameserver"], []any{"192.0.2.7"}) {
		t.Fatal("omitted resolver options did not inherit the merged profile")
	}
	opts.DNSOverride.Enabled = false
	dns = builtConfig(t, opts)["dns"].(map[string]any)
	if dns["enable"] != false || dns["ipv6"] != true || dns["listen"] != "" {
		t.Fatal("inactive DNS options changed the merged configuration")
	}
}

func TestDNSOverrideValidation(t *testing.T) {
	for _, source := range []string{"mode: rule", "dns: null"} {
		opts := buildOptions(source)
		opts.DNSOverride = DNSOverride{Enabled: true, EnhancedMode: "redir-host", IPv6: "on"}
		dns := builtConfig(t, opts)["dns"].(map[string]any)
		if dns["enable"] != true || dns["listen"] != "" || dns["ipv6"] != true || dns["enhanced-mode"] != "redir-host" {
			t.Error("new resolver did not use the selected settings")
		}
	}
	opts := buildOptions("dns: invalid")
	opts.DNSOverride.Enabled = true
	if _, err := Build(opts); err == nil {
		t.Error("a non-mapping dns field was silently replaced")
	}
	opts.Base = []byte(DefaultProfile)
	for _, d := range []DNSOverride{
		{EnhancedMode: "unknown"}, {IPv6: "auto"}, {Nameservers: "192.0.2.1\nsecret argument"},
		{Nameservers: "https://\n"}, {Nameservers: "tcp://resolver:65536"},
		{Nameservers: "192.0.2.1,192.0.2.2"}, {Nameservers: "tls://secret\x00"},
	} {
		d.Enabled = true
		opts.DNSOverride = d
		if _, err := Build(opts); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("invalid setting accepted or disclosed: %v", err)
		}
	}
	const servers = "system\n2001:db8::1\n[2001:db8::1]:53\ntls://resolver.example:853#My Proxy&h3=true\ndhcp://eth0"
	d, err := (DNSOverride{Enabled: true, Nameservers: servers}).Normalize()
	if err != nil || d.Nameservers != servers {
		t.Fatalf("valid upstream entry was lost: %v", err)
	}
}
