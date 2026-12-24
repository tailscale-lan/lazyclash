package mihomo

import "slices"

// Mainland China rules use the GEO files every installation already prepares.
// The first IP rule only sees literal addresses, so subscription domain rules
// never trigger an early DNS lookup. The second one resolves domains that are
// about to reach the catch-all rule.
const (
	bypassChinaSite     = "GEOSITE,cn,DIRECT"
	bypassChinaIP       = "GEOIP,CN,DIRECT,no-resolve"
	bypassChinaResolved = "GEOIP,CN,DIRECT"
)

// applyBypassChina routes mainland China directly. The first custom rules were
// placed by the user on purpose and keep their priority. A configuration that
// has no outbound besides the built-in ones is already direct.
func applyBypassChina(cfg map[string]any, custom int) error {
	if !hasOutbounds(cfg) {
		return nil
	}
	rules, err := configRules(cfg)
	if err != nil {
		return err
	}
	custom = min(custom, len(rules))
	match := slices.IndexFunc(rules[custom:], func(rule string) bool {
		kind, _, target := RuleFields(rule)
		return kind == "MATCH" && target != "PASS" && target != "PASS-RULE"
	})
	entries := make([]any, 0, len(rules)+3)
	for i, rule := range rules {
		if i == custom {
			entries = append(entries, bypassChinaSite, bypassChinaIP)
		}
		if match >= 0 && i == custom+match {
			entries = append(entries, bypassChinaResolved)
		}
		entries = append(entries, rule)
	}
	if custom == len(rules) {
		entries = append(entries, bypassChinaSite, bypassChinaIP)
	}
	cfg["rules"] = entries
	return nil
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
