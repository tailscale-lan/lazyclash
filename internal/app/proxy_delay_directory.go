package app

import (
	"encoding/json"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/prefs"
)

// ProxyDelaySource ties a proxy directory to the process and configuration that
// supplied it. Revision advances on in-process reloads, including rollbacks.
type ProxyDelaySource struct {
	ConfigSource
	Revision uint64
}

type ProxyDelayKey struct {
	Source                ProxyDelaySource
	Name, Provider, Route string
	prefs.DelaySettings
}

type ProxyDelayTarget struct {
	Group, Name string
	key         ProxyDelayKey
	path        []proxyDelayHop
	submittedAt time.Time
}

func (t ProxyDelayTarget) Key() ProxyDelayKey { return t.key }

type proxyDelayHop struct {
	proxyMemberIdentity
	Now, Dialer       string
	Reference         bool
	SelectionRevision uint64
}

// ProxyDelayDirectory resolves route identities once per authoritative snapshot.
// Group preserves the order of the controller's direct members.
type ProxyDelayDirectory struct {
	groups map[string][]ProxyDelayTarget
	rows   map[string]map[string]ProxyDelayTarget
	keys   map[ProxyDelayKey]bool
}

func NewProxyDelayDirectory(snapshot Snapshot) *ProxyDelayDirectory {
	d := &ProxyDelayDirectory{}
	revisions := snapshot.proxyRevisions
	source := proxyDelaySource(snapshot.Source, revisions)
	settings := snapshot.ClientSettings.DelaySettings()
	if snapshot.ProxyMembersDiagnostic != nil || snapshot.proxyDelayPartial || revisions[proxyCoreScope].changes > 0 ||
		source.Installation != "" && (source.Generation != snapshot.Generation || source.PID != snapshot.Service.PID || source.Started != snapshot.Service.StartTimestampMonotonic) {
		return d
	}
	d.groups = make(map[string][]ProxyDelayTarget, len(snapshot.Groups))
	d.rows = make(map[string]map[string]ProxyDelayTarget, len(snapshot.Groups))
	d.keys = make(map[ProxyDelayKey]bool)
	groups := make(map[string]controller.Group, len(snapshot.Groups))
	members := make(map[string]map[string]bool, len(snapshot.Groups))
	for _, group := range snapshot.Groups {
		groups[group.Name] = group
		members[group.Name] = make(map[string]bool, len(group.All))
		for _, name := range group.All {
			members[group.Name][name] = true
		}
	}
	for _, group := range snapshot.Groups {
		rows := make(map[string]ProxyDelayTarget, len(group.All))
		for _, name := range group.All {
			if _, exists := rows[name]; exists {
				continue
			}
			path, ok := proxyDelayPath(snapshot, groups, members, group.Name, name)
			if !ok {
				continue
			}
			encoded, _ := json.Marshal(path)
			key := ProxyDelayKey{Source: source, Name: name, Provider: path[0].Provider, Route: string(encoded),
				DelaySettings: settings}
			target := ProxyDelayTarget{Group: group.Name, Name: name, key: key, path: path}
			rows[name], d.keys[key] = target, true
			d.groups[group.Name] = append(d.groups[group.Name], target)
		}
		d.rows[group.Name] = rows
	}
	return d
}

func proxyDelayPath(snapshot Snapshot, groups map[string]controller.Group, members map[string]map[string]bool, group, name string) ([]proxyDelayHop, bool) {
	var path []proxyDelayHop
	for name != "" {
		member, exists := snapshot.ProxyMembers.Lookup(snapshot.Proxies, group, name)
		reference, isGroup := groups[name]
		isGroup = isGroup && member.Provider == ""
		// The directory carries group records even if display metadata is absent.
		if !exists || (!controller.ProxyTypeSupportsDelay(member.Proxy.Type) && (len(path) == 0 || !isGroup)) {
			return nil, false
		}
		for _, hop := range path {
			if hop.Name == name && hop.Provider == member.Provider {
				return nil, false
			}
		}
		provider := snapshot.proxyRevisions[proxyScope{"provider", member.Provider}]
		selection := snapshot.proxyRevisions[proxyScope{"selection", name}]
		if provider.changes > 0 || isGroup && selection.changes > 0 {
			return nil, false
		}
		hop := proxyDelayHop{proxyMemberIdentity: memberIdentity(name, member, provider.version),
			Reference: isGroup, Dialer: member.Proxy.DialerProxy}
		if isGroup {
			hop.SelectionRevision = selection.version
			hop.Now = reference.Now
		}
		path = append(path, hop)
		if isGroup {
			if !controller.ProxyTypeSupportsDelay(member.Proxy.Type) {
				// A named dialer can itself distribute traffic. The outer adapter
				// remains testable, but the core does not report a selected hop.
				return path, path[len(path)-2].Dialer == name
			}
			if !members[name][reference.Now] || reference.Now == "" {
				return nil, false
			}
			group, name = name, reference.Now
			continue
		}
		group, name = "", member.Proxy.DialerProxy
	}
	return path, len(path) > 0
}

func (d *ProxyDelayDirectory) Target(group, node string) (ProxyDelayTarget, bool) {
	target, ok := d.rows[group][node]
	return target, ok
}

// Group returns a read-only view of the testable direct members.
func (d *ProxyDelayDirectory) Group(name string) []ProxyDelayTarget { return d.groups[name] }

func (d *ProxyDelayDirectory) Contains(key ProxyDelayKey) bool { return d.keys[key] }

// Complete reports whether missing targets can be treated as removed.
func (d *ProxyDelayDirectory) Complete() bool { return d.keys != nil }
