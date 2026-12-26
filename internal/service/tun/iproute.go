package tun

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"slices"
	"strconv"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service/internal/syscmd"
)

type tunLink struct {
	Index int      `json:"ifindex"`
	Flags []string `json:"flags"`
	MTU   int      `json:"mtu"`
	Name  string   `json:"ifname"`
	Alias string   `json:"ifalias"`
	Info  struct {
		Kind string `json:"info_kind"`
	} `json:"linkinfo"`
	Addresses []linkAddress `json:"addr_info"`
}

type linkAddress struct {
	Family string `json:"family"`
	Local  string `json:"local"`
	Scope  string `json:"scope"`
}

func (t Lifecycle) command(ctx context.Context, args ...string) ([]byte, error) {
	if t.run != nil {
		return t.run(ctx, args...)
	}
	ip, err := syscmd.LookPath("ip")
	if err != nil {
		return nil, fmt.Errorf("TUN requires iproute2: %w", err)
	}
	cmd := exec.CommandContext(ctx, ip, args...)
	cmd.Env = []string{"PATH=/usr/sbin:/sbin:/usr/bin:/bin", "LANG=C"}
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ip %s: %w", args, err)
	}
	return out, nil
}

func (t Lifecycle) links(ctx context.Context) ([]tunLink, error) {
	raw, err := t.command(ctx, "-j", "-d", "address", "show")
	if err != nil {
		return nil, err
	}
	var out []tunLink
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("invalid network link inspection")
	}
	return out, nil
}

func tableNumber(value any) (int, bool) {
	switch value := value.(type) {
	case float64:
		return int(value), value == float64(int(value))
	case string:
		switch value {
		case "main":
			return 254, true
		case "local":
			return 255, true
		case "default":
			return 253, true
		}
		n, err := strconv.Atoi(value)
		return n, err == nil
	}
	return 0, false
}

func normalizeRule(entry map[string]any) {
	delete(entry, "iif_detached")
	delete(entry, "oif_detached")
	if table, ok := tableNumber(entry["table"]); ok {
		entry["table"] = table
	}
	for _, flag := range []string{"not", "nop"} {
		if _, present := entry[flag]; present {
			entry[flag] = true
		}
	}
}

func (t Lifecycle) rules(ctx context.Context, family string, r mihomo.TUNResources, checkReferences bool) ([]json.RawMessage, error) {
	// Numeric output also identifies tables named in the host's rt_tables.
	raw, err := t.command(ctx, "-j", "-N", family, "rule", "show")
	if err != nil {
		return nil, err
	}
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil {
		return nil, fmt.Errorf("invalid policy rule inspection")
	}
	var out []json.RawMessage
	for _, raw := range entries {
		var entry map[string]any
		if json.Unmarshal(raw, &entry) != nil {
			return nil, fmt.Errorf("invalid policy rule entry")
		}
		priority, ok := entry["priority"].(float64)
		if ok && int(priority) >= r.Rule && int(priority) <= r.Rule+10 {
			normalizeRule(entry)
			canonical, _ := json.Marshal(entry)
			out = append(out, canonical)
		} else if checkReferences {
			// A rule at an unrelated priority can already point at our empty
			// table or jump into the reserved range. Publishing would silently
			// change its behavior. Such rules never belong in the deletion set.
			table, _ := tableNumber(entry["table"])
			jump, _ := entry["goto"].(float64)
			if table == r.Table || int(jump) >= r.Rule && int(jump) <= r.Rule+10 {
				return nil, fmt.Errorf("TUN conflict: existing policy references routing table %d or priorities %d-%d", r.Table, r.Rule, r.Rule+10)
			}
		}
	}
	return out, nil
}

func (t Lifecycle) routes(ctx context.Context, family string, r mihomo.TUNResources) ([]json.RawMessage, error) {
	raw, err := t.command(ctx, "-j", "-N", family, "route", "show", "table", "all")
	if err != nil {
		return nil, err
	}
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil {
		return nil, fmt.Errorf("invalid routing table inspection")
	}
	var out []json.RawMessage
	for _, raw := range entries {
		var entry map[string]any
		if json.Unmarshal(raw, &entry) != nil {
			return nil, fmt.Errorf("invalid routing table entry")
		}
		table, ok := tableNumber(entry["table"])
		if ok && table == r.Table {
			// A disappearing queue changes linkdown, not route ownership.
			if flags, ok := entry["flags"].([]any); ok {
				entry["flags"] = slices.DeleteFunc(flags, func(v any) bool { return v == "linkdown" })
			}
			canonical, _ := json.Marshal(entry)
			out = append(out, canonical)
		}
	}
	return out, nil
}

func (t Lifecycle) vacant(ctx context.Context, r mihomo.TUNResources) error {
	links, err := t.links(ctx)
	if err != nil {
		return err
	}
	for _, link := range links {
		for _, addr := range link.Addresses {
			if reservedAddress(addr.Local) {
				return fmt.Errorf("TUN conflict: %s uses a managed TUN address range", link.Name)
			}
		}
		if link.Info.Kind == "tun" || link.Name == r.Device {
			return fmt.Errorf("TUN conflict: network interface %s already exists; an administrator must stop its owner before enabling TUN", link.Name)
		}
	}
	for _, family := range []string{"-4", "-6"} {
		rules, err := t.rules(ctx, family, r, true)
		if err != nil {
			return err
		}
		routes, err := t.routes(ctx, family, r)
		if err != nil {
			return err
		}
		if len(rules) != 0 || len(routes) != 0 {
			return fmt.Errorf("TUN conflict: routing table %d or rule priorities %d-%d are occupied", r.Table, r.Rule, r.Rule+10)
		}
	}
	return nil
}

func rulesSubset(current, recorded []json.RawMessage) bool {
	available := make([]string, len(recorded))
	for i := range recorded {
		available[i] = string(recorded[i])
	}
	for _, rule := range current {
		index := slices.Index(available, string(rule))
		if index < 0 {
			return false
		}
		available = slices.Delete(available, index, index+1)
	}
	return true
}
