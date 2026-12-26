package tun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/testutil"
)

type tunNetwork struct {
	links         []tunLink
	rules, routes map[string][]json.RawMessage
	policy        tunClaim
	mutations     []string
	fail          string
	table, extra  bool
}

func (n *tunNetwork) mutate(op string) error {
	n.mutations = append(n.mutations, op)
	if n.fail != "" && strings.HasPrefix(op, n.fail) {
		n.fail = ""
		return errors.New("injected network error")
	}
	return nil
}

func (n *tunNetwork) open(name string, uid int) (func() error, func(), error) {
	if !n.table || uid != n.policy.CoreUID {
		return nil, nil, errors.New("exposed an unguarded queue or wrong identity")
	}
	if err := n.mutate("open"); err != nil {
		return nil, nil, err
	}
	l := tunLink{Index: 42, Name: name, MTU: 1500, Flags: []string{"LOWER_UP"}}
	l.Info.Kind = "tun"
	n.links = []tunLink{l}
	persistent := false
	return func() error {
			if err := n.mutate("persist"); err != nil {
				return err
			}
			persistent = true
			return nil
		}, func() {
			if !persistent {
				n.links = nil
			}
		}, nil
}

func (n *tunNetwork) filter(_ context.Context, input string, args ...string) ([]byte, error) {
	switch args[0] {
	case "-j":
		objects := []any{}
		if n.table {
			objects = append(objects, map[string]any{"table": map[string]any{"family": "inet", "name": n.policy.filterTable(), "extra": n.extra}},
				map[string]any{"chain": map[string]any{"family": "inet", "table": n.policy.filterTable(), "name": "guard_" + n.policy.Instance}})
		}
		return json.Marshal(map[string]any{"nftables": objects})
	case "-f":
		if !strings.Contains(input, "ct direction reply ct state established") || !strings.Contains(input, "gateforward") {
			return nil, errors.New("missing ingress guard")
		}
		if err := n.mutate("guard"); err != nil {
			return nil, err
		}
		if !strings.Contains(input, "guard_"+n.policy.Instance) {
			return nil, errors.New("missing table tag")
		}
		n.table = true
	case "delete":
		if len(n.links) != 0 {
			return nil, errors.New("released guard before device")
		}
		if err := n.mutate("unguard"); err != nil {
			return nil, err
		}
		n.table = false
	default:
		return nil, errors.New("unknown nft operation")
	}
	return nil, nil
}

func (n *tunNetwork) run(_ context.Context, args ...string) ([]byte, error) {
	if args[0] == "-j" {
		if args[2] == "address" {
			return json.Marshal(n.links)
		}
		if args[1] != "-N" {
			return nil, errors.New("must use numeric tables")
		}
		switch args[3] {
		case "rule":
			return json.Marshal(n.rules[args[2]])
		case "route":
			return json.Marshal(n.routes[args[2]])
		}
	}
	if err := n.mutate(strings.Join(args, " ")); err != nil {
		return nil, err
	}
	if args[0] == "link" {
		if args[1] == "set" {
			n.links[0].Alias = args[5]
		} else {
			if len(n.rules["-4"])+len(n.rules["-6"]) > 0 {
				return nil, errors.New("deleted device before rules")
			}
			n.links = nil
			clear(n.routes)
		}
		return nil, nil
	}
	family := args[0]
	switch args[1] {
	case "address":
		n.links[0].Addresses = append(n.links[0].Addresses, linkAddress{Local: strings.Split(args[3], "/")[0]})
	case "route":
		if args[2] == "delete" {
			delete(n.routes, family)
			return nil, nil
		}
		n.routes[family] = []json.RawMessage{json.RawMessage(fmt.Sprintf(`{"dev":%q,"dst":"default","table":%d}`, n.policy.Resources.Device, n.policy.Resources.Table))}
	case "rule":
		for _, r := range n.policy.policy(family) {
			if !slices.Equal(r.args, args[3:]) {
				continue
			}
			if args[2] == "add" {
				n.rules[family] = append(n.rules[family], r.fingerprint)
				return nil, nil
			}
			for i, rule := range n.rules[family] {
				if string(rule) == string(r.fingerprint) {
					n.rules[family] = slices.Delete(n.rules[family], i, i+1)
					return nil, nil
				}
			}
		}
		return nil, errors.New("non-exact policy operation")
	default:
		return nil, fmt.Errorf("unexpected ip: %v", args)
	}
	return nil, nil
}

func tunFixture(t *testing.T, owner int) (Lifecycle, *tunNetwork) {
	t.Helper()
	core := owner
	if owner == 0 {
		core = 992
	}
	l := Lifecycle{Name: "lazyclash-test", InstanceID: strings.Repeat("a", 24), root: filepath.Join(t.TempDir(), "run"), invocation: strings.Repeat("b", 32), namespace: "net:[1234]", privileged: func() bool { return true }, ownerUID: owner, coreUID: core}
	r, err := mihomo.ManagedTUN(l.Name)
	testutil.NoError(t, err)
	n := &tunNetwork{rules: map[string][]json.RawMessage{}, routes: map[string][]json.RawMessage{}, policy: tunClaim{Resources: r, Invocation: l.invocation, OwnerUID: owner, CoreUID: core}}
	n.policy.Instance = l.InstanceID
	l.run, l.open, l.filter = n.run, n.open, n.filter
	return l, n
}

func TestTUNScopeAndActivationOrder(t *testing.T) {
	for _, uid := range []int{0, 501} {
		t.Run(strconv.Itoa(uid), func(t *testing.T) {
			l, n := tunFixture(t, uid)
			ctx := t.Context()
			testutil.NoError(t, l.Prepare(ctx))
			if err := l.Verify(ctx); err == nil {
				t.Fatal("uncommitted routing reported active")
			}
			if n.mutations[0] != "guard" || len(n.rules) != 0 || len(n.routes) != 0 {
				t.Fatal("routed before commit")
			}
			testutil.NoError(t, l.Prepare(ctx))
			testutil.NoError(t, l.Commit(ctx))
			testutil.NoError(t, l.Commit(ctx))
			c, _, err := l.claim()
			if err != nil || !c.Ready || c.IfIndex != 42 {
				t.Fatalf("invalid ready state: %v", err)
			}
			count := len(n.mutations)
			if err := l.Verify(ctx); err != nil || len(n.mutations) != count {
				t.Fatal("observation changed the active lease", err)
			}
			guard := c.guard()
			if strings.Contains(guard, "meta skuid 501") != (uid != 0) {
				t.Fatal("wrong zone selector")
			}
			for _, family := range families {
				if len(n.routes[family]) != 1 || len(n.rules[family]) < 2 {
					t.Fatal("incomplete dual stack")
				}
				for _, r := range c.policy(family) {
					cmd := strings.Join(r.args, " ")
					if strings.HasSuffix(cmd, " nop") {
						continue
					}
					if !strings.Contains(cmd, "iif lo") || strings.Contains(cmd, "uidrange 501-501") != (uid != 0) {
						t.Fatal(cmd)
					}
				}
				if uid == 0 && !strings.Contains(strings.Join(c.policy(family)[1].args, " "), "uidrange 992-992 goto") {
					t.Fatal("core exemption missing")
				}
			}
			testutil.NoError(t, l.Withdraw(ctx))
			if err := l.Verify(ctx); err == nil {
				t.Fatal("withdrawn routes reported active")
			}
			if len(n.links) != 1 || !n.table || len(n.routes) > 0 || len(n.rules["-4"])+len(n.rules["-6"]) != 0 {
				t.Fatal("withdrawal must keep guarded queue without routing")
			}
			testutil.NoError(t, l.Commit(ctx))
			testutil.NoError(t, l.Cleanup(ctx))
			testutil.NoError(t, l.Cleanup(ctx))
			if n.table || len(n.links) != 0 || n.mutations[len(n.mutations)-1] != "unguard" {
				t.Fatal(n.mutations)
			}
		})
	}
}

func TestTUNPartialFailureRecovery(t *testing.T) {
	for _, op := range []string{"guard", "open", "link set", "-4 address", "-6 address", "persist", "-4 route add", "-6 route add", "-4 rule add", "-6 rule add"} {
		t.Run(op, func(t *testing.T) {
			l, n := tunFixture(t, 501)
			ctx := t.Context()
			n.fail = op
			err := l.Prepare(ctx)
			if err == nil {
				err = l.Commit(ctx)
			}
			if err == nil || n.fail != "" {
				t.Fatal("failure not reached")
			}
			testutil.NoError(t, l.Cleanup(ctx))
			if len(n.links) != 0 || n.table || len(n.routes) != 0 || len(n.rules["-4"])+len(n.rules["-6"]) != 0 {
				t.Fatal(n.mutations)
			}
			if _, _, err := l.claim(); !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
		})
	}
}

func TestTUNExclusiveOwnershipAndCarrier(t *testing.T) {
	l, n := tunFixture(t, 501)
	ctx := t.Context()
	testutil.NoError(t, l.Prepare(ctx))
	other := l
	other.invocation = NewOperation()
	other.ownerUID, other.coreUID = 0, 992
	if other.CheckConflict(ctx) == nil || other.Prepare(ctx) == nil {
		t.Fatal("competing instance took over")
	}
	if err := other.Cleanup(ctx); err != nil || !n.table {
		t.Fatal("competing cleanup removed the owner")
	}
	n.links[0].Flags = nil
	if l.Commit(ctx) == nil || len(n.rules) != 0 {
		t.Fatal("routed without queue")
	}
	testutil.NoError(t, l.Cleanup(ctx))
}

func TestTUNCleanupPreservesForeignResources(t *testing.T) {
	for _, change := range []string{"index", "alias", "filter", "rule", "route", "claim"} {
		t.Run(change, func(t *testing.T) {
			l, n := tunFixture(t, 501)
			ctx := t.Context()
			testutil.NoError(t, l.Prepare(ctx))
			testutil.NoError(t, l.Commit(ctx))
			before := len(n.mutations)
			switch change {
			case "index":
				n.links[0].Index++
			case "alias":
				n.links[0].Alias = "foreign"
			case "filter":
				n.extra = true
			case "rule":
				n.rules["-6"] = append(n.rules["-6"], json.RawMessage(fmt.Sprintf(`{"priority":%d,"table":"main"}`, n.policy.Resources.Rule)))
			case "route":
				n.routes["-4"] = []json.RawMessage{json.RawMessage(fmt.Sprintf(`{"table":%d,"dev":"foreign"}`, n.policy.Resources.Table))}
			case "claim":
				path, _ := l.path()
				testutil.NoError(t, os.WriteFile(path, []byte("{}"), 0600))
			}
			if err := l.Cleanup(ctx); err == nil {
				t.Fatal("failed to report foreign resource")
			}
			if change == "filter" {
				if !n.table || len(n.links) != 0 || len(n.routes) != 0 {
					t.Fatal("must preserve changed filter and remove the unprotected queue")
				}
			} else if len(n.mutations) != before {
				t.Fatal("foreign resource changed")
			}
		})
	}
}

func TestTUNVacancyAndIdentity(t *testing.T) {
	l, n := tunFixture(t, 501)
	ctx := t.Context()
	n.links = []tunLink{{Name: "other", Addresses: []linkAddress{{Local: "198.18.0.2"}}}}
	if l.Prepare(ctx) == nil {
		t.Fatal("accepted address collision")
	}
	n.links[0].Addresses = nil
	n.links[0].Info.Kind = "tun"
	if l.Prepare(ctx) == nil {
		t.Fatal("accepted foreign TUN")
	}
	n.links = nil
	n.rules["-4"] = []json.RawMessage{json.RawMessage(fmt.Sprintf(`{"priority":%d,"table":"main"}`, n.policy.Resources.Rule))}
	if l.Prepare(ctx) == nil || len(n.mutations) != 0 {
		t.Fatal("changed occupied policy range")
	}
	if !usesZone(map[string]any{"expr": []any{map[string]any{"ct": map[string]any{"key": "zone"}}}}) {
		t.Fatal("zone not detected")
	}
	l.ownerUID = 999
	if l.Prepare(ctx) == nil {
		t.Fatal("user may not delegate the device to a different UID")
	}
}

func TestTUNRejectsExternalPolicyReferences(t *testing.T) {
	for _, family := range families {
		l, n := tunFixture(t, 501)
		r := n.policy.Resources
		for _, ref := range []string{
			fmt.Sprintf(`"table":"%d"`, r.Table),
			fmt.Sprintf(`"table":%d`, r.Table),
			fmt.Sprintf(`"goto":%d`, r.Rule+10),
		} {
			rule := json.RawMessage(`{"priority":100,"src":"all",` + ref + `}`)
			n.rules[family] = []json.RawMessage{rule}
			if l.CheckConflict(t.Context()) == nil || l.Prepare(t.Context()) == nil || len(n.mutations) != 0 {
				t.Fatalf("accepted an external reference to the reservation: %s", ref)
			}
			if managed, err := l.rules(t.Context(), family, r, false); err != nil || len(managed) != 0 {
				t.Fatalf("external rule was selected for cleanup: %s", ref)
			}
		}
	}
}

func TestTUNPreflightChecksFirewallWithoutChangingIt(t *testing.T) {
	for _, missing := range []bool{true, false} {
		l, n := tunFixture(t, 501)
		l.filter = func(_ context.Context, input string, args ...string) ([]byte, error) {
			if input != "" || args[0] != "-j" {
				t.Fatal("preflight modified the firewall")
			}
			if missing {
				return nil, os.ErrNotExist
			}
			return []byte(`{"nftables":[{"rule":{"expr":[{"ct":{"key":"zone"}}]}}]}`), nil
		}
		if l.CheckConflict(t.Context()) == nil || l.Prepare(t.Context()) == nil || len(n.mutations) > 0 {
			t.Fatal("unavailable or conflicting firewall accepted")
		}
		if _, _, err := l.claim(); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("refused preflight claimed the network")
		}
	}
}

func TestTUNInterruptedFirewallReadback(t *testing.T) {
	for _, replaced := range []bool{false, true} {
		l, n := tunFixture(t, 501)
		first := true
		l.filter = func(ctx context.Context, input string, args ...string) ([]byte, error) {
			if n.table && first {
				first = false
				return nil, errors.New("interrupted after nft transaction")
			}
			return n.filter(ctx, input, args...)
		}
		if err := l.Prepare(t.Context()); err == nil || !n.table || len(n.links) != 0 {
			t.Fatal("did not interrupt after guard install", err)
		}
		if replaced {
			n.policy.Instance = "changed"
		}
		err := l.Cleanup(t.Context())
		if (err != nil) != replaced || n.table != replaced {
			t.Fatal("interrupted cleanup did not honor the ownership tag", err)
		}
	}
}

func TestExpiredAuthorizationCannotRacePreparation(t *testing.T) {
	l, net := tunFixture(t, 501)
	l.authorized = func() bool { return false }
	if err := l.Prepare(t.Context()); err == nil || len(net.mutations) != 0 {
		t.Fatal("expired grant created network resources", err)
	}
}
