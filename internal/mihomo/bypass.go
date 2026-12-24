package mihomo

import (
	"net/netip"
	"slices"
	"strings"
)

// GEO entries in the bypass list yield these rules. The IP rule resolves
// domains, so it belongs after every rule that can decide without DNS.
const (
	bypassChinaSite = "GEOSITE,cn,DIRECT"
	bypassChinaIP   = "GEOIP,CN,DIRECT"
)

// bypassRules converts the shared bypass list for traffic that never reads
// NO_PROXY or the desktop list, such as TUN. Explicit destinations put cheap
// domain checks before networks. GEO entries are placed separately.
func bypassRules(list string) (explicit []any, site, ip bool) {
	var networks []any
	for entry := range strings.SplitSeq(list, ",") {
		prefix, err := netip.ParsePrefix(entry)
		if addr, addrErr := netip.ParseAddr(entry); addrErr == nil {
			prefix, err = netip.PrefixFrom(addr, addr.BitLen()), nil
		}
		switch {
		case entry == "":
		case entry == "geosite:cn":
			site = true
		case entry == "geoip:cn":
			ip = true
		case err != nil:
			domain := strings.TrimPrefix(strings.TrimPrefix(entry, "*"), ".")
			explicit = append(explicit, "DOMAIN-SUFFIX,"+domain+",DIRECT")
		case prefix.Addr().Is4():
			networks = append(networks, "IP-CIDR,"+prefix.String()+",DIRECT,no-resolve")
		default:
			networks = append(networks, "IP-CIDR6,"+prefix.String()+",DIRECT,no-resolve")
		}
	}
	return append(explicit, networks...), site, ip
}

func isChinaRule(rule, kind string) bool {
	actual, payload, _ := RuleFields(rule)
	return actual == kind && strings.EqualFold(strings.TrimSpace(payload), "cn")
}

func resolvesChinaIP(rule string) bool {
	return isChinaRule(rule, "GEOIP") && !strings.Contains(strings.ToLower(rule), "no-resolve")
}

// applyBypass orders generated rules from specific to general:
//  1. destinations the user listed, before everything else;
//  2. the profile's own prepended rules;
//  3. leading subscription rules that block or connect directly, such as ads;
//  4. mainland China domains, before the first rule that may use a node;
//  5. the remaining rules;
//  6. mainland China IPs, in place of the subscription's own rule for them or
//     right before the catch-all.
//
// Subscription rules that these shadow are omitted, so each appears once.
// A configuration without outbounds is already direct.
func applyBypass(cfg map[string]any, custom int, list string) error {
	explicit, site, ip := bypassRules(list)
	if len(explicit) == 0 && !site && !ip || !hasOutbounds(cfg) {
		return nil
	}
	rules, err := configRules(cfg)
	if err != nil {
		return err
	}
	custom = min(custom, len(rules))
	own, rest := rules[:custom], rules[custom:]
	// A prepended rule for the same destinations has already decided.
	site = site && !slices.ContainsFunc(own, func(rule string) bool { return isChinaRule(rule, "GEOSITE") })
	ip = ip && !slices.ContainsFunc(own, resolvesChinaIP)
	catchAll := func(rule string) bool {
		kind, _, target := RuleFields(rule)
		return kind == "MATCH" && target != "PASS" && target != "PASS-RULE"
	}
	position := func(stop func(string) bool) int {
		if at := slices.IndexFunc(rest, stop); at >= 0 {
			return at
		}
		return len(rest)
	}
	builtin := builtinTargets(cfg)
	siteAt := position(func(rule string) bool {
		kind, _, target := RuleFields(rule)
		return kind == "SUB-RULE" || !builtin[target] || isChinaRule(rule, "GEOSITE") || catchAll(rule)
	})
	ipAt := position(func(rule string) bool { return resolvesChinaIP(rule) || catchAll(rule) })

	entries := explicit
	for _, rule := range own {
		entries = append(entries, rule)
	}
	for i := range len(rest) + 1 {
		if site && i == siteAt {
			entries = append(entries, bypassChinaSite)
		}
		if ip && i == ipAt {
			entries = append(entries, bypassChinaIP)
		}
		if i == len(rest) || site && i >= siteAt && isChinaRule(rest[i], "GEOSITE") || ip && i >= ipAt && isChinaRule(rest[i], "GEOIP") {
			continue
		}
		entries = append(entries, rest[i])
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
