// Package proxyroute interprets one proxy directory for the overview and
// proxy pages. It never chooses a proxy or submits a delay measurement.
package proxyroute

import (
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

const unavailable = "dashboard.overview.selectionUnavailable"

func Group(s *app.Snapshot, name string) (int, controller.Group, bool) {
	for i := range s.Groups {
		if s.Groups[i].Name == name {
			return i, s.Groups[i], true
		}
	}
	return 0, controller.Group{}, false
}

type member struct {
	group   controller.Group
	leaf    controller.ProxyMember
	unknown bool
}

// A group-specific override takes precedence over the global name. An empty
// override explicitly records ambiguity and must not fall back to a group.
func lookup(s *app.Snapshot, parent, name string) member {
	item, overridden := s.ProxyMembers[parent][name]
	if overridden {
		if item.Proxy.Type == "" {
			return member{unknown: true}
		}
		if item.Provider != "" || !item.Proxy.IsGroup() {
			return member{leaf: item}
		}
	} else {
		item.Proxy = s.Proxies[name]
	}
	if _, g, found := Group(s, name); found {
		return member{group: g}
	}
	// A selected name can be displayed even when optional type metadata
	// is missing. A known group without its directory is not a leaf.
	return member{leaf: item, unknown: item.Proxy.IsGroup()}
}

func Reference(s *app.Snapshot, parent, name string) (controller.Group, bool) {
	g := lookup(s, parent, name).group
	return g, g.Name != ""
}

// Path keeps the controller's raw identities. The renderer escapes the names
// and localizes Issue when the current selection has no single endpoint.
type Path struct {
	Names    []string
	Issue    string
	Endpoint controller.ProxyMember
}

func selectionIssue(g controller.Group) string {
	switch {
	case g.Type == "LoadBalance" || g.Type == "Relay":
		return "proxies.distributed"
	case strings.TrimSpace(layout.Clean(g.Now)) == "":
		return "proxies.no_selection"
	case g.All != nil && !slices.Contains(g.All, g.Now):
		return unavailable
	}
	return ""
}

func Selected(s *app.Snapshot, g controller.Group) Path {
	if issue := selectionIssue(g); issue != "" {
		return Path{Issue: issue}
	}
	return Resolve(s, g.Name, g.Now)
}

func Resolve(s *app.Snapshot, parent, name string) Path {
	var path Path
	seen := map[string]bool{parent: true}
	for name != "" {
		current := lookup(s, parent, name)
		switch {
		case current.unknown:
			path.Issue = unavailable
			return path
		case current.group.Name == "":
			path.Names = append(path.Names, name)
			path.Endpoint = current.leaf
			return path
		case seen[name]:
			path.Issue = "proxies.cycle"
			return path
		}
		seen[name] = true
		path.Names = append(path.Names, name)
		if path.Issue = selectionIssue(current.group); path.Issue != "" {
			return path
		}
		parent, name = name, current.group.Now
	}
	path.Issue = "proxies.no_selection"
	return path
}
