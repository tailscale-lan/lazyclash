package overview

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/proxyroute"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// The initial group is rendered separately from its selected path.
func overviewRoutePath(s *app.Snapshot, group controller.Group, locale i18n.Localizer) ([]string, bool) {
	path := proxyroute.Selected(s, group)
	for i, name := range path.Names {
		path.Names[i] = layout.Clean(name)
	}
	if path.Issue != "" {
		return append(path.Names, locale.T(path.Issue)), false
	}
	return path.Names, true
}

const RouteMemberID = "overview.routeMember"

// Only the displayed group's immediate choice can be changed here. A nested
// group is a member in its own right, not permission to edit its endpoint.
func canChangeMember(group controller.Group) bool {
	return group.Selectable() && group.Now != "" && slices.Contains(group.All, group.Now) &&
		slices.ContainsFunc(group.All, func(name string) bool { return name != "" && name != group.Now })
}

func (o View) MemberGroup() (controller.Group, bool) {
	if i, _ := o.RouteGroup(); i >= 0 {
		group := o.Snapshot.Groups[i]
		return group, canChangeMember(group)
	}
	return controller.Group{}, false
}

func (o View) routePicker(id, name, tip string, width int, bold bool) (string, layout.Region) {
	picker := widget.Select{Icons: o.Icons, Value: name, Layout: widget.SelectInline}
	opts := o.buttonOptions(id, widget.ButtonText, theme.Panel)
	opts.Compact, opts.Bold, opts.Disabled = id == RouteMemberID, bold, o.Busy
	face, hit := picker.Render(id, opts, o.OpenSelect == id, width)
	if hit.ID != "" && o.Tooltips && o.OpenSelect == "" {
		hit.Tooltip = layout.Tooltip{Owner: id, Text: o.Locale.T(tip), OnFocus: true}
		if o.compactSummary {
			hit.Tooltip.AvoidAbove = 2
		}
	}
	return face, hit
}

func overviewGroupSelection(o View, group controller.Group, canChoose bool, width int) layout.Block {
	var path layout.Block
	name := layout.Clean(group.Name)
	face := theme.Render(layout.Crop(name, width), theme.Foreground, theme.Panel, o.Dim)
	if canChoose {
		var hit layout.Region
		face, hit = o.routePicker(RouteGroupID, name, "navigation.controls.viewGroup", width, false)
		if hit.ID != "" {
			path.Targets = append(path.Targets, hit)
		}
	}

	members, fixed := overviewRoutePath(&o.Snapshot, group, o.Locale)
	var member layout.Region
	var choice string
	if canChangeMember(group) && (fixed || len(members) > 1) {
		choice, member = o.routeMemberChoice(members, fixed, width-2)
	} else {
		choice = overviewChoicePath(o, members, fixed, width)
	}
	arrow := theme.Render("→ ", theme.Muted, theme.Panel, o.Dim)
	if member.ID != "" && o.PointerFocus.Keyboard(o.Focus) == member.ID && o.OpenSelect == "" {
		arrow = theme.Render(widget.IconFocus+" ", theme.Focus, theme.Panel, o.Dim)
	}
	path.Lines = []string{face}
	if ansi.StringWidth(face+" "+arrow+choice) <= width {
		path.Lines[0] += " " + arrow
	} else {
		// Keep the endpoint intact when even the arrow needs its cells.
		if ansi.StringWidth(arrow+choice) > width {
			arrow = ""
		}
		path.Lines = append(path.Lines, arrow)
	}
	row := len(path.Lines) - 1
	member.X, member.Y = ansi.StringWidth(path.Lines[row]), row
	path.Lines[row] += choice
	if o.OpenSelect == RouteGroupID && canChoose {
		// Keep the trigger anchored while its menu covers the selection.
		path.Lines[0] = layout.Pad(face, ansi.StringWidth(path.Lines[0]))
		clear(path.Lines[1:])
	} else {
		if member.ID != "" {
			path.Targets = append(path.Targets, member)
		}
		if fixed && o.Tooltips && !o.Busy && o.OpenSelect == "" {
			o.routeEndpointTip(&path, group, members)
		}
	}
	if canChoose {
		// Balance the leading focus gutter when centering the group.
		path.Lines[0] = layout.Pad(path.Lines[0], min(width, ansi.StringWidth(path.Lines[0])+widget.SelectGutter))
	}
	return path
}

// Budget for the picker first, then shorten deep references before sacrificing
// either the selectable member or the endpoint on a narrow card.
func (o View) routeMemberChoice(members []string, fixed bool, width int) (string, layout.Region) {
	width = max(1, width)
	name := members[0]
	if len(members) == 1 {
		return o.routePicker(RouteMemberID, name, "dashboard.overview.switchMember", width, fixed)
	}
	arrow := theme.Render(" → ", theme.Muted, theme.Panel, o.Dim)
	// Allow the picker half the row when both names are long. A short
	// endpoint leaves the remaining cells available to the picker.
	endWidth := ansi.StringWidth(members[len(members)-1])
	budget := min(width, max(6, width-3-endWidth, (width-3)/2))
	face, hit := o.routePicker(RouteMemberID, name, "dashboard.overview.switchMember", budget, false)
	if room := width - ansi.StringWidth(face+arrow); room >= 2 {
		face += arrow + overviewChoicePath(o, members[1:], fixed, room)
	}
	return face, hit
}

// A read-only endpoint can explain who selected it without becoming a tab stop.
func (o View) routeEndpointTip(path *layout.Block, group controller.Group, members []string) {
	if len(members) > 1 {
		_, group, _ = proxyroute.Group(&o.Snapshot, members[len(members)-2])
	}
	key := ""
	switch group.Type {
	case "URLTest":
		key = "proxies.search_type.url-test"
	case "Fallback":
		key = "proxies.search_type.fallback"
	default:
		return
	}
	y := len(path.Lines) - 1
	line := ansi.Strip(path.Lines[y])
	name := members[len(members)-1]
	if name == "" || !strings.HasSuffix(line, name) {
		return
	}
	tip := layout.Tooltip{Owner: "overview.routeEndpoint", Text: o.Locale.T(key)}
	path.Targets = append(path.Targets, layout.Region{ID: tip.ID(), X: ansi.StringWidth(line) - ansi.StringWidth(name), Y: y, W: ansi.StringWidth(name), H: 1, Tooltip: tip})
}

// Retain the direct member and endpoint when possible. A chain of nested
// groups must not push the picker or the final selection off screen.
func overviewChoicePath(o View, members []string, fixed bool, width int) string {
	last := len(members) - 1
	end := layout.Crop(members[last], width)
	if fixed {
		end = overviewHeading(o, end)
	} else {
		end = theme.Render(end, theme.Muted, theme.Panel, o.Dim)
	}
	if last == 0 {
		return end
	}
	arrow := theme.Render(" → ", theme.Muted, theme.Panel, o.Dim)
	hop := func(name string) string {
		return theme.Render(name, theme.Foreground, theme.Panel, o.Dim) + arrow
	}
	if ansi.StringWidth(strings.Join(members, " → ")) <= width {
		var path strings.Builder
		for _, name := range members[:last] {
			path.WriteString(hop(name))
		}
		return path.String() + end
	}
	short := theme.Render("…", theme.Muted, theme.Panel, o.Dim) + arrow + end
	if last > 1 && ansi.StringWidth(hop(members[0])+short) <= width {
		return hop(members[0]) + short
	}
	if ansi.StringWidth(short) <= width {
		return short
	}
	return end
}
