package mihomo

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"regexp"
	"slices"
)

// TUNResources reserves a private device, routing table and eleven consecutive
// policy-rule priorities. The Linux network worker owns the entire reservation.
type TUNResources struct {
	Device string `json:"device"`
	Table  int    `json:"table"`
	Rule   int    `json:"rule"`
}

func ManagedTUN(serviceName string) (TUNResources, error) {
	if !regexp.MustCompile(`^lazyclash-[A-Za-z0-9-]+$`).MatchString(serviceName) {
		return TUNResources{}, fmt.Errorf("invalid TUN service name")
	}
	sum := sha256.Sum256([]byte(serviceName))
	return TUNResources{
		Device: fmt.Sprintf("lc%x", sum[:6]),
		Table:  100000 + int(binary.BigEndian.Uint32(sum[:4])%1000000),
		Rule:   10000 + int(binary.BigEndian.Uint32(sum[4:8])%1000)*11,
	}, nil
}

const (
	TUNIPv4      = "198.18.0.1/30"
	TUNIPv6      = "fdfe:dcba:9876::1/126"
	TUNMTU       = 1500
	ipv6Key      = "ipv6"
	dnsEnableKey = "enable"
)

type tunDNSDefault struct {
	key     string
	servers []string
}

var tunDNSDefaults = [...]tunDNSDefault{
	{"nameserver", []string{"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"}},
	{"default-nameserver", []string{"1.1.1.1", "8.8.8.8"}},
}

// A missing or null upstream takes the fallback. An explicit empty sequence
// is a value supplied by the profile and remains available for core validation.
func (d tunDNSDefault) missing(dns map[string]any) bool { return dns[d.key] == nil }

// WithTUN applies the application's managed listener policy.
// Subscription fields never authorize network administration. DNS interception
// stays inside the TUN; this policy does not change the host resolver settings.
func WithTUN(raw []byte, enabled bool, serviceName string) ([]byte, error) {
	cfg, err := decodeConfig(raw)
	if err != nil {
		return nil, err
	}
	if enabled {
		if err := cfg.enableTUN(serviceName); err != nil {
			return nil, err
		}
	} else {
		cfg["tun"] = map[string]any{"enable": false}
	}
	return cfg.encode()
}

func (cfg configDocument) enableTUN(serviceName string) error {
	r, err := ManagedTUN(serviceName)
	if err != nil {
		return err
	}
	cfg[ipv6Key] = true
	cfg["tun"] = map[string]any{
		"enable":                true,
		"device":                r.Device,
		"stack":                 "gvisor",
		"mtu":                   TUNMTU,
		"auto-route":            false,
		"auto-redirect":         false,
		"auto-detect-interface": true,
		"inet4-address":         []string{TUNIPv4},
		"inet6-address":         []string{TUNIPv6},
		"dns-mode":              "disabled",
		"dns-hijack":            []string{"any:53", "tcp://any:53"},
	}
	dns, _ := cfg["dns"].(map[string]any)
	if dns == nil {
		dns = make(map[string]any)
	}
	dns[dnsEnableKey] = true
	dns[dnsListenKey] = ""
	for _, upstream := range tunDNSDefaults {
		if upstream.missing(dns) {
			dns[upstream.key] = slices.Clone(upstream.servers)
		}
	}
	cfg["dns"] = dns
	return nil
}

// WithoutTUN removes host TUN from an already applied configuration. This
// also works when the profile source needed to rebuild it is unavailable.
func WithoutTUN(raw []byte, settings GeneralSettings) ([]byte, error) {
	cfg, err := decodeConfig(raw)
	if err != nil {
		return nil, err
	}
	if err := settings.apply(cfg, settings.fields(false)); err != nil {
		return nil, err
	}
	cfg["tun"] = map[string]any{"enable": false}
	return cfg.encode()
}
