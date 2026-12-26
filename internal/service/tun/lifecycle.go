package tun

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"slices"
	"strconv"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/store"
)

// Lifecycle is private to the privileged worker. It takes only verified
// identities. The worker never opens files in the core installation.
type Lifecycle struct {
	Name, InstanceID  string
	ownerUID, coreUID int
	grant, invocation string
	root, namespace   string
	privileged        func() bool
	authorized        func() bool
	run               func(context.Context, ...string) ([]byte, error)
	filter            func(context.Context, string, ...string) ([]byte, error)
	open              func(string, int) (func() error, func(), error)
}

var families = [...]string{"-4", "-6"}

func (t Lifecycle) CheckConflict(ctx context.Context) error {
	unlock, err := t.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	c, _, err := t.claim()
	if err == nil {
		if t.ownsInstallation(c) {
			return nil
		}
		return conflict(c)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	r, _ := mihomo.ManagedTUN(t.Name)
	return t.checkAvailable(ctx, r)
}

// Refuse a missing firewall or conflicting zone assignment even when the
// core is stopped. Repeat this check under the lock at actual activation.
func (t Lifecycle) checkAvailable(ctx context.Context, r mihomo.TUNResources) error {
	if err := t.vacant(ctx, r); err != nil {
		return err
	}
	tag := tunClaim{Invocation: t.invocation, Instance: t.InstanceID}
	id, err := t.filterIdentity(ctx, tag, true)
	if err != nil {
		return err
	}
	if id != "" {
		return errors.New("TUN firewall table is occupied")
	}
	return nil
}

func conflict(c tunClaim) error {
	return fmt.Errorf("TUN conflict: %s (UID %d) already owns this network namespace", c.Service, c.OwnerUID)
}

// Each successful step is either self-releasing (the initial TUN fd), or
// identifiable from the preceding durable record. No traffic is steered yet.
func (t Lifecycle) Prepare(ctx context.Context) error {
	unlock, err := t.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	if t.authorized != nil && !t.authorized() {
		return errors.New("user TUN grant changed before activation")
	}
	c, _, err := t.claim()
	if err == nil {
		if t.owns(c) && c.IfIndex != 0 {
			return nil
		}
		return conflict(c)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	r, _ := mihomo.ManagedTUN(t.Name)
	if err := t.checkAvailable(ctx, r); err != nil {
		return err
	}
	zone, err := rand.Int(rand.Reader, big.NewInt(65535-1024))
	if err != nil {
		return err
	}
	c = tunClaim{Service: t.Name, Instance: t.InstanceID, OwnerUID: t.ownerUID, CoreUID: t.coreUID, Grant: t.grant,
		Resources: r, Invocation: t.invocation, Alias: "lazyclash:" + t.InstanceID + ":" + t.invocation, Zone: 1024 + int(zone.Int64())}
	if err := t.save(c, nil); err != nil {
		return err
	}
	if _, err := t.nft(ctx, c.guard(), "-f", "-"); err != nil {
		return err
	}
	c.Filter, err = t.filterIdentity(ctx, c, true)
	if err != nil {
		return err
	}
	if c.Filter == "" {
		return errors.New("TUN firewall was not installed")
	}
	if err := t.update(c); err != nil {
		return err
	}
	open := t.open
	if open == nil {
		open = openDevice
	}
	persist, closeDevice, err := open(r.Device, c.CoreUID)
	if err != nil {
		return err
	}
	defer closeDevice()
	for _, args := range [][]string{
		{"link", "set", "dev", r.Device, "alias", c.Alias, "mtu", strconv.Itoa(mihomo.TUNMTU), "up"},
		{"-4", "address", "add", mihomo.TUNIPv4, "dev", r.Device, "noprefixroute"},
		{"-6", "address", "add", mihomo.TUNIPv6, "dev", r.Device, "nodad", "noprefixroute"},
	} {
		if _, err := t.command(ctx, args...); err != nil {
			return err
		}
	}
	link, err := t.ownedLink(ctx, c)
	if err != nil {
		return err
	}
	if link == nil {
		return errors.New("new TUN device disappeared")
	}
	c.IfIndex = link.Index
	if err := t.update(c); err != nil {
		return err
	}
	return persist()
}

// All callers hold the namespace lock.
func (t Lifecycle) update(c tunClaim) error {
	before, old, err := t.claim()
	if err != nil {
		return err
	}
	if !t.owns(before) || !t.owns(c) || !c.valid() {
		return errors.New("TUN ownership changed")
	}
	return t.save(c, old)
}

func (t Lifecycle) ownedLink(ctx context.Context, c tunClaim) (*tunLink, error) {
	links, err := t.links(ctx)
	if err != nil {
		return nil, err
	}
	for _, link := range links {
		if link.Name != c.Resources.Device && link.Index != c.IfIndex && link.Alias != c.Alias {
			continue
		}
		if link.Name != c.Resources.Device || link.Info.Kind != "tun" || link.Alias != c.Alias || link.Index <= 0 || c.IfIndex != 0 && link.Index != c.IfIndex {
			return nil, errors.New("TUN interface identity changed; preserving network resources")
		}
		return &link, nil
	}
	return nil, nil
}

func (t Lifecycle) attached(ctx context.Context, c tunClaim) error {
	link, err := t.ownedLink(ctx, c)
	if err != nil {
		return err
	}
	if link == nil || c.IfIndex == 0 || !slices.Contains(link.Flags, "LOWER_UP") || link.MTU != mihomo.TUNMTU {
		return errors.New("Mihomo did not attach to the managed TUN device")
	}
	for _, addr := range []string{subnet4.Addr().String(), subnet6.Addr().String()} {
		if !slices.ContainsFunc(link.Addresses, func(a linkAddress) bool { return a.Local == addr }) {
			return errors.New("managed TUN address changed")
		}
	}
	_, err = t.verifyFilter(ctx, c, false)
	return err
}

// Commit requires both listener readiness (checked by the application via its
// authenticated controller) and a live device queue. Install both routes
// before allowing any policy lookup into the reserved table.
func (t Lifecycle) Commit(ctx context.Context) error {
	return t.routesReady(ctx, true)
}

// Verify only observes. A status request must never recreate a route, even
// while a different client is withdrawing or recovering an activation.
func (t Lifecycle) Verify(ctx context.Context) error {
	return t.routesReady(ctx, false)
}

func (t Lifecycle) routesReady(ctx context.Context, publish bool) error {
	unlock, err := t.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	c, _, err := t.claim()
	if err != nil {
		return err
	}
	if !t.owns(c) {
		return conflict(c)
	}
	if !publish && !c.Ready {
		return errors.New("TUN routing is not active")
	}
	if err := t.attached(ctx, c); err != nil {
		return err
	}
	if !c.Ready {
		for _, family := range families {
			if _, err := t.command(ctx, family, "route", "add", "table", strconv.Itoa(c.Resources.Table), "default", "dev", c.Resources.Device); err != nil {
				return err
			}
		}
		for _, family := range families {
			for _, rule := range c.policy(family) {
				if _, err := t.command(ctx, append([]string{family, "rule", "add"}, rule.args...)...); err != nil {
					return err
				}
			}
		}
	}
	if err := t.inspectPolicy(ctx, &c, true); err != nil {
		return err
	}
	if c.Ready {
		return nil
	}
	c.Ready = true
	return t.update(c)
}

func (t Lifecycle) inspectPolicy(ctx context.Context, c *tunClaim, complete bool) error {
	for _, family := range families {
		rules, err := t.rules(ctx, family, c.Resources, complete)
		if err != nil {
			return err
		}
		expected := c.expectedRules(family)
		if !rulesSubset(rules, expected) || complete && len(rules) != len(expected) {
			return errors.New("managed TUN policy rules changed; refusing to alter unrecognized rules")
		}
		routes, err := t.routes(ctx, family, c.Resources)
		if err != nil {
			return err
		}
		record := &c.Routes4
		if family == "-6" {
			record = &c.Routes6
		}
		if len(routes) > 1 || complete && len(routes) != 1 || c.Ready && !rulesSubset(routes, *record) {
			return errors.New("managed TUN routing table changed; preserving network resources")
		}
		for _, raw := range routes {
			var route struct {
				Device  string `json:"dev"`
				Dest    string `json:"dst"`
				Gateway string `json:"gateway"`
			}
			if json.Unmarshal(raw, &route) != nil || route.Device != c.Resources.Device || route.Dest != "default" || route.Gateway != "" {
				return errors.New("TUN routing table contains foreign routes")
			}
		}
		*record = routes
	}
	return nil
}

func (t Lifecycle) Cleanup(ctx context.Context) error {
	unlock, err := t.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	c, old, err := t.claim()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !t.owns(c) {
		return nil
	}
	link, err := t.ownedLink(ctx, c)
	if err != nil {
		return err
	}
	// If a firewall reload altered only our guard, still remove the
	// verified queue. Leave the modified table and the ownership record
	// for inspection rather than exposing an unprotected user queue.
	filter, filterErr := t.verifyFilter(ctx, c, true)
	if err := t.inspectPolicy(ctx, &c, false); err != nil {
		return err
	}
	if err := t.removeRules(ctx, c); err != nil {
		return err
	}
	// Deleting the verified link atomically removes its connected and private
	// routes. Never flush a whole table or delete a rule by priority alone.
	if link != nil {
		if _, err := t.command(ctx, "link", "delete", "dev", link.Name); err != nil {
			return err
		}
	}
	if filterErr != nil {
		return filterErr
	}
	if filter {
		if _, err := t.nft(ctx, "", "delete", "table", "inet", c.filterTable()); err != nil {
			return err
		}
	}
	path, _ := t.path()
	return store.Remove(path, old)
}

func (t Lifecycle) removeRules(ctx context.Context, c tunClaim) error {
	for _, family := range families {
		rules, err := t.rules(ctx, family, c.Resources, false)
		if err != nil {
			return err
		}
		for _, rule := range slices.Backward(c.policy(family)) {
			if !rulesSubset([]json.RawMessage{rule.fingerprint}, rules) {
				continue
			}
			if _, err := t.command(ctx, append([]string{family, "rule", "delete"}, rule.args...)...); err != nil {
				return err
			}
		}
	}
	return nil
}

// Withdraw first stops steering new traffic. Keep the queue and guard until
// Mihomo has detached, so a failed controller call can restore the old policy.
func (t Lifecycle) Withdraw(ctx context.Context) error {
	unlock, err := t.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	c, _, err := t.claim()
	if err != nil {
		return err
	}
	if !t.owns(c) {
		return conflict(c)
	}
	if _, err := t.ownedLink(ctx, c); err != nil {
		return err
	}
	if err := t.inspectPolicy(ctx, &c, false); err != nil {
		return err
	}
	if err := t.removeRules(ctx, c); err != nil {
		return err
	}
	for _, family := range families {
		if family == "-4" && len(c.Routes4) == 0 || family == "-6" && len(c.Routes6) == 0 {
			continue
		}
		if _, err := t.command(ctx, family, "route", "delete", "table", strconv.Itoa(c.Resources.Table), "default", "dev", c.Resources.Device); err != nil {
			return err
		}
	}
	c.Ready = false
	c.Routes4, c.Routes6 = nil, nil
	return t.update(c)
}
