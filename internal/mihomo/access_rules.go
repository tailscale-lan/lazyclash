package mihomo

import (
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
	"gopkg.in/yaml.v3"
)

const DefaultLANAllowedIPs = "0.0.0.0/0\n::/0"

// AccessRules contains the effective, normalized source networks shown to the user.
// A blank allow list denies every source, while an absent Mihomo key allows both IP families.
type AccessRules struct {
	LANAllowedIPs    string `json:"lan_allowed_ips"`
	LANDisallowedIPs string `json:"lan_disallowed_ips"`
	SkipAuthPrefixes string `json:"skip_auth_prefixes"`
}

// AllowsAllSources reports whether the source-address policy admits every
// IPv4 and IPv6 address. Authentication and listener bindings are separate.
func (r AccessRules) AllowsAllSources() bool {
	return strings.TrimSpace(r.LANDisallowedIPs) == "" && coversAllSources(r.LANAllowedIPs)
}

// SkipsAuthForAllSources reports whether the exceptions cover both IP families.
func (r AccessRules) SkipsAuthForAllSources() bool {
	return coversAllSources(r.SkipAuthPrefixes)
}

// DeniesAllSources accounts for deny rules taking precedence over every allowed network.
func (r AccessRules) DeniesAllSources() bool {
	if strings.TrimSpace(r.LANAllowedIPs) == "" {
		return true
	}
	blocked := mergedSourcePrefixes(r.LANDisallowedIPs)
	for raw := range strings.FieldsSeq(r.LANAllowedIPs) {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			return false
		}
		addr := prefix.Masked().Addr()
		i, exact := slices.BinarySearchFunc(blocked, addr, func(p netip.Prefix, a netip.Addr) int {
			return p.Addr().Compare(a)
		})
		if !exact {
			i--
		}
		if i < 0 || blocked[i].Bits() > prefix.Bits() || !blocked[i].Contains(addr) {
			return false
		}
	}
	return true
}

func coversAllSources(networks string) bool {
	covered := mergedSourcePrefixes(networks)
	return len(covered) == 2 && covered[0].Bits() == 0 && covered[1].Bits() == 0
}

func mergedSourcePrefixes(networks string) []netip.Prefix {
	var allowed []netip.Prefix
	for raw := range strings.FieldsSeq(networks) {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			return nil
		}
		allowed = append(allowed, prefix.Masked())
	}
	slices.SortFunc(allowed, netip.Prefix.Compare)

	// Numeric order places containing prefixes before their children and
	// siblings next to each other. Merge complete sibling pairs up to /0.
	covered := allowed[:0]
	for _, prefix := range allowed {
		if n := len(covered); n > 0 && covered[n-1].Contains(prefix.Addr()) {
			continue
		}
		for len(covered) > 0 && prefix.Bits() > 0 {
			last := covered[len(covered)-1]
			parent := netip.PrefixFrom(prefix.Addr(), prefix.Bits()-1).Masked()
			if last.Bits() != prefix.Bits() || !parent.Contains(last.Addr()) {
				break
			}
			covered = covered[:len(covered)-1]
			prefix = parent
		}
		covered = append(covered, prefix)
	}
	return covered
}

// SetPrefixes writes the instance's complete access policy, including intentionally empty lists.
func (r AccessRules) SetPrefixes(cfg map[string]any) {
	cfg["lan-allowed-ips"] = prefixLines(r.LANAllowedIPs)
	cfg["lan-disallowed-ips"] = prefixLines(r.LANDisallowedIPs)
	cfg["skip-auth-prefixes"] = prefixLines(r.SkipAuthPrefixes)
}

func prefixLines(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, "\n")
}

// NormalizePrefixes accepts one source IP or CIDR per line, returning a sorted set.
func NormalizePrefixes(text string) (string, error) {
	var prefixes []string
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(line)
		if err != nil {
			ip, ipErr := netip.ParseAddr(line)
			if ipErr != nil || ip.Zone() != "" {
				return "", diag.New("diagnostic.settings.invalidPrefix", "line %d: enter an IPv4/IPv6 address or CIDR network", i+1)
			}
			prefix = netip.PrefixFrom(ip, ip.BitLen())
		}
		prefixes = append(prefixes, prefix.Masked().String())
	}
	slices.Sort(prefixes)
	return strings.Join(slices.Compact(prefixes), "\n"), nil
}

// ConfigProxyAccess reads the deployed accounts and source networks in one pass.
func ConfigProxyAccess(raw []byte) ([]string, AccessRules, error) {
	return configProxyAccess(func(v any) error { return yaml.Unmarshal(raw, v) })
}

func configProxyAccess(decode func(any) error) ([]string, AccessRules, error) {
	var cfg struct {
		Authentication []string `yaml:"authentication"`
		Allowed        []string `yaml:"lan-allowed-ips"`
		Denied         []string `yaml:"lan-disallowed-ips"`
		Skip           []string `yaml:"skip-auth-prefixes"`
	}
	cfg.Allowed = prefixLines(DefaultLANAllowedIPs)
	if err := decode(&cfg); err != nil {
		return nil, AccessRules{}, diag.New("diagnostic.settings.coreOption", "invalid Mihomo general setting or value")
	}
	var rules AccessRules
	for field, list := range map[*string][]string{&rules.LANAllowedIPs: cfg.Allowed, &rules.LANDisallowedIPs: cfg.Denied, &rules.SkipAuthPrefixes: cfg.Skip} {
		value, err := NormalizePrefixes(strings.Join(list, "\n"))
		if err != nil {
			return nil, AccessRules{}, err
		}
		*field = value
	}
	return effectiveProxyUsers(cfg.Authentication), rules, nil
}

func effectiveProxyUsers(entries []string) []string {
	users := make([]string, 0, len(entries))
	positions := make(map[string]int, len(entries))
	for _, entry := range entries {
		name, _, ok := strings.Cut(entry, ":")
		if !ok {
			continue
		}
		if pos, exists := positions[name]; exists {
			users[pos] = entry
		} else {
			positions[name] = len(users)
			users = append(users, entry)
		}
	}
	return users
}

// FirstProxyUser is the client identity used for automatic local proxy connections.
func FirstProxyUser(users []string) *url.Userinfo {
	if len(users) == 0 {
		return nil
	}
	name, password, ok := strings.Cut(users[0], ":")
	if !ok {
		return nil
	}
	return url.UserPassword(name, password)
}
