package tun

import (
	"encoding/json"
	"net/netip"
	"strconv"

	"github.com/nelvko/lazyclash/internal/mihomo"
)

var (
	subnet4 = netip.MustParsePrefix(mihomo.TUNIPv4)
	subnet6 = netip.MustParsePrefix(mihomo.TUNIPv6)
)

func reservedAddress(raw string) bool {
	addr, err := netip.ParseAddr(raw)
	return err == nil && (subnet4.Contains(addr) || subnet6.Contains(addr))
}

// Keep the exact deletion selector and the ip -j fingerprint together. A crash
// after any individual netlink operation must leave an identifiable subset.
type policyRule struct {
	args        []string
	fingerprint json.RawMessage
}

func (c tunClaim) policy(family string) []policyRule {
	var rules []policyRule
	r := c.Resources
	add := func(offset int, source string, uid, table int) {
		priority := r.Rule + offset
		args := []string{"priority", strconv.Itoa(priority)}
		match := map[string]any{"priority": priority, "src": "all"}
		if offset == 10 {
			args = append(args, "nop")
			match["nop"] = true
		} else {
			// The kernel maps locally originated lookups to iif lo. Forwarded
			// packets must never be steered into an unprivileged TUN queue.
			args = append(args, "iif", "lo")
			match["iif"] = "lo"
			if source != "" {
				prefix := netip.MustParsePrefix(source)
				args = append(args, "from", source)
				match["src"] = prefix.Addr().String()
				if prefix.Bits() < prefix.Addr().BitLen() {
					match["srclen"] = prefix.Bits()
				}
			}
			if uid != 0 {
				id := strconv.Itoa(uid)
				args = append(args, "uidrange", id+"-"+id)
				match["uid_start"], match["uid_end"] = uid, uid
			}
			if table == 0 {
				args = append(args, "goto", strconv.Itoa(r.Rule+10))
				match["goto"] = r.Rule + 10
			} else {
				args = append(args, "lookup", strconv.Itoa(table))
				match["table"] = table
			}
		}
		raw, _ := json.Marshal(match)
		rules = append(rules, policyRule{args, raw})
	}

	// Install jump targets and exceptions before any catch-all. New route
	// lookups need a source, established proxy connections already have one.
	if family == "-6" || c.OwnerUID == 0 {
		add(10, "", 0, 0)
	}
	if c.OwnerUID == 0 {
		// The dedicated proxy identity must follow the original policy, even
		// when there is no default route in main.
		add(0, "", c.CoreUID, 0)
	}
	if family == "-4" {
		add(1, subnet4.Masked().String(), c.OwnerUID, r.Table)
		add(2, "0.0.0.0/32", c.OwnerUID, r.Table)
	} else {
		add(1, subnet6.Masked().String(), c.OwnerUID, r.Table)
		add(2, "::/1", c.OwnerUID, 0)
		add(3, "8000::/1", c.OwnerUID, 0)
		add(4, "", c.OwnerUID, r.Table)
	}
	return rules
}

func (c tunClaim) expectedRules(family string) []json.RawMessage {
	var result []json.RawMessage
	for _, rule := range c.policy(family) {
		result = append(result, rule.fingerprint)
	}
	return result
}
