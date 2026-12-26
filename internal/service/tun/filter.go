package tun

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/service/internal/syscmd"
)

// The table name is a random, per-preparation ownership tag. It is never
// derived from a user-provided device, an account name or a configuration.
func (c tunClaim) filterTable() string { return "lc_" + c.Invocation }

func (c tunClaim) guard() string {
	selector := ""
	if c.OwnerUID != 0 {
		selector = "meta skuid " + strconv.Itoa(c.OwnerUID)
	}
	// A user who owns a TUN can also write arbitrary packets to it. Isolate
	// connections before conntrack lookup and permit only replies in this
	// lease's zone. Keep the filter installed until the device is gone.
	return fmt.Sprintf(`create table inet %[1]s
add chain inet %[1]s guard_%[5]s { type filter hook prerouting priority raw; policy accept; }
add rule inet %[1]s guard_%[5]s iifname "%[2]s" ct zone set %[3]d
add chain inet %[1]s outzone { type filter hook output priority raw; policy accept; }
add rule inet %[1]s outzone oifname "%[2]s" %[4]s ct zone set %[3]d
add chain inet %[1]s gateoutput { type filter hook output priority -10; policy accept; }
add rule inet %[1]s gateoutput oifname "%[2]s" %[4]s ct zone %[3]d accept
add rule inet %[1]s gateoutput oifname "%[2]s" drop
add chain inet %[1]s gateinput { type filter hook input priority -10; policy accept; }
add rule inet %[1]s gateinput iifname "%[2]s" ct zone %[3]d ct direction reply ct state established accept
add rule inet %[1]s gateinput iifname "%[2]s" drop
add chain inet %[1]s gateforward { type filter hook forward priority -10; policy accept; }
add rule inet %[1]s gateforward iifname "%[2]s" drop
add rule inet %[1]s gateforward oifname "%[2]s" drop
`, c.filterTable(), c.Resources.Device, c.Zone, selector, c.Instance)
}

func (t Lifecycle) nft(ctx context.Context, input string, args ...string) ([]byte, error) {
	if t.filter != nil {
		return t.filter(ctx, input, args...)
	}
	bin, err := syscmd.LookPath("nft")
	if err != nil {
		return nil, fmt.Errorf("TUN requires nftables: %w", err)
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = []string{"PATH=/usr/sbin:/sbin:/usr/bin:/bin", "LANG=C"}
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("TUN firewall operation failed (%s): %w", strings.Join(args, " "), err)
	}
	return out, nil
}

// Reject other zone assignments, including dynamic maps. A collision would
// let traffic unrelated to this TUN satisfy a reply match.
func usesZone(x any) bool {
	switch v := x.(type) {
	case []any:
		for _, item := range v {
			if usesZone(item) {
				return true
			}
		}
	case map[string]any:
		if ct, ok := v["ct"].(map[string]any); ok && ct["key"] == "zone" {
			return true
		}
		for _, item := range v {
			if usesZone(item) {
				return true
			}
		}
	}
	return false
}

func (t Lifecycle) filterIdentity(ctx context.Context, c tunClaim, checkZones bool) (string, error) {
	out, err := t.nft(ctx, "", "-j", "-n", "list", "ruleset")
	if err != nil {
		return "", err
	}
	var data struct {
		Objects []map[string]map[string]any `json:"nftables"`
	}
	if json.Unmarshal(out, &data) != nil || data.Objects == nil {
		return "", errors.New("cannot inspect TUN firewall")
	}
	h := sha256.New()
	found, tagged := false, false
	for _, item := range data.Objects {
		for kind, obj := range item {
			if obj["family"] == "inet" && ((kind == "table" && obj["name"] == c.filterTable()) || obj["table"] == c.filterTable()) {
				found = true
				// nftables 1.0.6 omits table comments from JSON.
				if kind == "chain" && obj["name"] == "guard_"+c.Instance {
					tagged = true
				}
				if err := json.NewEncoder(h).Encode(item); err != nil {
					return "", err
				}
			} else if checkZones && usesZone(obj) {
				return "", errors.New("TUN conflict: existing firewall uses conntrack zones")
			}
		}
	}
	if !found {
		return "", nil
	}
	if !tagged {
		return "", errors.New("TUN firewall ownership tag is missing or changed")
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func (t Lifecycle) verifyFilter(ctx context.Context, c tunClaim, cleanup bool) (bool, error) {
	identity, err := t.filterIdentity(ctx, c, !cleanup)
	if err != nil {
		return false, err
	}
	if identity == "" && cleanup {
		return false, nil
	}
	// A crash can interrupt readback after the atomic nft batch but before
	// its fingerprint is stored. In that window only, the random table name
	// and independent installation tag identify the just-created guard.
	if cleanup && c.Filter == "" && c.IfIndex == 0 && !c.Ready {
		return true, nil
	}
	if identity == "" || identity != c.Filter {
		return false, errors.New("TUN firewall changed; preserving network resources for administrator inspection")
	}
	return true, nil
}
