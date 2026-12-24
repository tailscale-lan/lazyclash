package mihomo

import (
	"net/netip"
	"slices"
	"strings"
)

// The bypass list yields these rules. The first IP rule only sees literal
// addresses, so subscription domain rules never trigger an early DNS lookup.
// The last one resolves domains that are about to reach the catch-all rule.
const (
	bypassChinaSite     = "GEOSITE,cn,DIRECT"
	bypassChinaIP       = "GEOIP,CN,DIRECT,no-resolve"
	bypassChinaResolved = "GEOIP,CN,DIRECT"
)

// bypassRules converts the shared bypass list for traffic that never reads
// NO_PROXY or the desktop list, such as TUN. Explicit destinations put cheap
// domain checks before networks. GEO entries are placed separately.
func bypassRules(list string) (explicit, china []any, resolved bool) {
	var networks []any
	for entry := range strings.SplitSeq(list, ",") {
		prefix, err := netip.ParsePrefix(entry)
		if addr, addrErr := netip.ParseAddr(entry); addrErr == nil {
			prefix, err = netip.PrefixFrom(addr, addr.BitLen()), nil
		}
		switch {
		case entry == "":
		case entry == "geosite:cn":
			china = append([]any{bypassChinaSite}, china...)
		case entry == "geoip:cn":
			china, resolved = append(china, bypassChinaIP), true
		case err != nil:
			domain := strings.TrimPrefix(strings.TrimPrefix(entry, "*"), ".")
			explicit = append(explicit, "DOMAIN-SUFFIX,"+domain+",DIRECT")
		case prefix.Addr().Is4():
			networks = append(networks, "IP-CIDR,"+prefix.String()+",DIRECT,no-resolve")
		default:
			networks = append(networks, "IP-CIDR6,"+prefix.String()+",DIRECT,no-resolve")
		}
	}
	return append(explicit, networks...), china, resolved
}

// applyBypass orders generated rules from specific to general:
//  1. destinations the user listed, before everything else;
//  2. the profile's own prepended rules;
//  3. leading subscription rules that block or connect directly, such as ads;
//  4. mainland China, before the first rule that may use a node;
//  5. the remaining rules, with a resolved China check before the catch-all.
//
// A configuration without outbounds is already direct.
func applyBypass(cfg map[string]any, custom int, list string) error {
	explicit, china, resolved := bypassRules(list)
	if len(explicit)+len(china) == 0 || !hasOutbounds(cfg) {
		return nil
	}
	rules, err := configRules(cfg)
	if err != nil {
		return err
	}
	custom = min(custom, len(rules))
	catchAll := func(rule string) bool {
		kind, _, target := RuleFields(rule)
		return kind == "MATCH" && target != "PASS" && target != "PASS-RULE"
	}
	builtin := builtinTargets(cfg)
	at := custom
	for at < len(rules) && !catchAll(rules[at]) {
		kind, _, target := RuleFields(rules[at])
		if kind == "SUB-RULE" || !builtin[target] {
			break
		}
		at++
	}
	match := slices.IndexFunc(rules[custom:], catchAll)
	entries := explicit
	for i, rule := range rules {
		if i == at {
			entries = append(entries, china...)
		}
		if resolved && match >= 0 && i == custom+match {
			entries = append(entries, bypassChinaResolved)
		}
		entries = append(entries, rule)
	}
	if at == len(rules) {
		entries = append(entries, china...)
	}
	cfg["rules"] = entries
	return nil
}

// builtinTargets includes groups that can only block or connect directly,
// such as an ad blocking group that offers REJECT and DIRECT.
func builtinTargets(cfg map[string]any) map[string]bool {
	targets := map[string]bool{"DIRECT": true, "REJECT": true, "REJECT-DROP": true}
	groups, _ := configEntries(cfg, "proxy-groups")
	for _, entry := range groups {
		group, _ := entry.(map[string]any)
		name, _ := group["name"].(string)
		members, _ := group["proxies"].([]any)
		only := len(members) > 0
		for _, member := range members {
			switch member {
			case "DIRECT", "REJECT", "REJECT-DROP":
			default:
				only = false
			}
		}
		for _, key := range []string{"use", "include-all", "include-all-proxies", "include-all-providers"} {
			if value, set := group[key]; set && value != false {
				only = false
			}
		}
		if only && name != "" {
			targets[name] = true
		}
	}
	return targets
}

func hasOutbounds(cfg map[string]any) bool {
	for _, key := range []string{"proxies", "proxy-groups"} {
		if entries, _ := configEntries(cfg, key); len(entries) > 0 {
			return true
		}
	}
	providers, _ := cfg["proxy-providers"].(map[string]any)
	return len(providers) > 0
}
