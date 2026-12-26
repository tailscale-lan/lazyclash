package mihomo

import "testing"

func TestAllowsAllSources(t *testing.T) {
	for _, tc := range []struct {
		name, allow, deny string
		want              bool
	}{
		{"defaults", DefaultLANAllowedIPs, "", true},
		{"redundant networks", "2001:db8::/32\n::/0\n192.0.2.0/24\n0.0.0.0/0\n::/0", "", true},
		{"split and nested networks", "128.0.0.0/1\nc000::/2\n0.0.0.0/2\n::/1\n64.0.0.0/2\n8000::/2\n198.51.100.0/24", "", true},
		{"only IPv4", "0.0.0.0/0", "", false},
		{"only IPv6", "::/0", "", false},
		{"empty allow", "", "", false},
		{"hole in IPv6", "0.0.0.0/0\n::/1\nc000::/2", "", false},
		{"hole in IPv4", "0.0.0.0/1\n192.0.0.0/2\n::/0", "", false},
		{"IPv6 exception", DefaultLANAllowedIPs, "2001:db8::1/128", false},
		{"IPv4 exception", DefaultLANAllowedIPs, "192.0.2.0/24", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rules := AccessRules{LANAllowedIPs: tc.allow, LANDisallowedIPs: tc.deny}
			if got := rules.AllowsAllSources(); got != tc.want {
				t.Fatalf("AllowsAllSources = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDeniesAllSources(t *testing.T) {
	for _, tc := range []struct {
		allow, deny string
		blocked     bool
	}{
		{"", "", true},
		{DefaultLANAllowedIPs, "0.0.0.0/0", false},
		{DefaultLANAllowedIPs, "0.0.0.0/1\n128.0.0.0/1\n::/0", true},
		{"192.0.2.0/24", "192.0.2.128/25\n192.0.2.0/25", true},
		{"192.0.2.0/24\n::1/128", "192.0.2.0/24", false},
		{"192.0.2.7/32\n2001:db8::1/128", "192.0.2.0/24\n2001:db8::/48", true},
		{"192.0.2.0/24", "192.0.2.0/25", false},
	} {
		rules := AccessRules{LANAllowedIPs: tc.allow, LANDisallowedIPs: tc.deny}
		if got := rules.DeniesAllSources(); got != tc.blocked {
			t.Errorf("allow %q deny %q: blocked=%t, want %t", tc.allow, tc.deny, got, tc.blocked)
		}
	}
}
