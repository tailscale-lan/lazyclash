package mihomo

import (
	"maps"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/nelvko/lazyclash/internal/diag"
)

// DNSOverride is an instance preference, not a copy of a profile's DNS block.
// Empty fields inherit the merged YAML. Nameservers are one per line so options
// such as #proxy&h3=true and the order of the entries survive a round trip.
type DNSOverride struct {
	Enabled      bool   `json:"enabled"`
	EnhancedMode string `json:"enhanced_mode,omitempty"`
	IPv6         string `json:"ipv6,omitempty"`
	Nameservers  string `json:"nameservers,omitempty"`
}

// Normalize validates the editable fields without disclosing upstream URLs
// in diagnostics. The installed core checks protocol-specific options.
func (d DNSOverride) Normalize() (DNSOverride, error) {
	if (d.EnhancedMode != "" && d.EnhancedMode != "fake-ip" && d.EnhancedMode != "redir-host") ||
		(d.IPv6 != "" && d.IPv6 != "on" && d.IPv6 != "off") {
		return d, invalidGeneralSetting()
	}
	var servers []string
	line := 0
	for raw := range strings.SplitSeq(d.Nameservers, "\n") {
		line++
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if !validNameserver(s) {
			return d, diag.New("diagnostic.settings.nameserver", "Check the DNS server on line %d. Enter one address per line.", line)
		}
		servers = append(servers, s)
	}
	d.Nameservers = strings.Join(servers, "\n")
	return d, nil
}

func validNameserver(s string) bool {
	if strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return false
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return true
	}
	if !strings.Contains(s, "://") {
		s = "udp://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" && u.Scheme != "system" && u.Scheme != "dhcp" {
		return false
	}
	if u.Port() != "" {
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || port == 0 {
			return false
		}
	}
	return !strings.Contains(u.Host, ",") && !strings.HasSuffix(u.Host, ":")
}

func (d DNSOverride) fields() (map[string]any, error) {
	d, err := d.Normalize()
	if err != nil || !d.Enabled {
		return nil, err
	}
	fields := map[string]any{dnsEnableKey: true}
	if d.EnhancedMode != "" {
		fields["enhanced-mode"] = d.EnhancedMode
	}
	if d.IPv6 != "" {
		fields[ipv6Key] = d.IPv6 == "on"
	}
	if d.Nameservers != "" {
		fields["nameserver"] = strings.Split(d.Nameservers, "\n")
	}
	return fields, nil
}

func (cfg configDocument) applyDNSOverride(fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	dns, ok := cfg["dns"].(map[string]any)
	if !ok {
		if cfg["dns"] != nil {
			return diag.New("diagnostic.config.dnsMapping", "invalid Mihomo DNS configuration: expected a mapping")
		}
		dns = make(map[string]any)
		cfg["dns"] = dns
	}
	maps.Copy(dns, fields)
	return nil
}
