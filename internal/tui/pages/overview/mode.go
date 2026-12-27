package overview

import (
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/routemode"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const ReapplyModeID = "overview.reapplyMode"

func (o View) ModeControl() (widget.Segmented, string) {
	s := o.Snapshot
	modes := routemode.Control(s, o.Locale)
	modes.Shape, modes.Surface = o.Shape, theme.Panel
	issue := corestatus.ControlIssue(s, o.Locale)
	if issue == "" && s.Service.Active {
		if s.Mode.Error != "" {
			// Only the saved segment can be activated until a live mode is observed.
			saved := modes.Selected
			for i, item := range modes.Items {
				if item.ID == saved {
					modes.Items[i].ID = ReapplyModeID
					modes.Selected = ReapplyModeID
				} else {
					modes.Items[i].Disabled = true
				}
			}
		} else if s.APIError != "" {
			issue = layout.Clean(o.Locale.Diagnostic(s.APIError, s.APIDiagnostic))
		}
	}
	modes.Disabled, modes.Plain, modes.Dim = issue != "" || o.Busy || o.StateUnavailable || !s.Installed, o.Monochrome, o.Dim
	modes.Focused, modes.Hovered, modes.PointerFocus = o.Focus, o.Hover, o.PointerFocus
	return modes, issue
}

func overviewModeCard(o View, width int) cardBlock {
	tr, s := o.Locale.T, o.Snapshot
	inner := overviewInnerWidth(width)
	id := "card.proxies"
	if !s.Installed || o.Busy {
		id = ""
	}
	title := o.Icons.CardTitle(widget.CardRoute, tr("dashboard.overview.route"), inner-headingLinkSpace)
	heading := overviewLinkHeading(o, inner, title, "", id)
	notice := func(value, color string) layout.Block {
		return overviewTextBlock([]string{theme.Render(value, color, theme.Panel, o.Dim)}, inner)
	}
	if o.StateUnavailable {
		return overviewEmptyPanel(o, width, heading, notice(tr("dashboard.overview.selectionUnavailable"), theme.Muted), 1)
	}
	if !s.Installed {
		return overviewEmptyPanel(o, width, heading, notice(tr("dashboard.control.modeAfterInstall"), theme.Muted), 1)
	}

	modes, issue := o.ModeControl()
	observed := routemode.Observed(s)
	bodyHeight := o.overviewPairedBodyHeight(heading)
	var body layout.Block
	if observed == "" && (s.Service.Active || issue != "") {
		body = notice(tr("dashboard.sidebar.savedMode"), theme.Muted)
	}
	body.Append(modes.Layout(inner))
	if issue != "" {
		if bodyHeight > 0 {
			issue = layout.Crop(issue, inner)
		}
		body.Append(notice(issue, theme.Warning))
	}

	var detail layout.Block
	index, canChoose := o.RouteGroup()
	switch {
	case index >= 0:
		detail = overviewGroupSelection(o, s.Groups[index], canChoose, inner)
	case issue != "":
		// The control diagnostic already explains why the selection is missing.
	case modes.Enabled(ReapplyModeID):
		detail = notice(tr("dashboard.overview.retryMode"), theme.Warning)
	case observed == "" && !s.Service.Active:
		detail = notice(tr("dashboard.overview.nextStart"), theme.Muted)
	case observed == "":
		detail = notice(tr("dashboard.overview.modeUnknown"), theme.Muted)
	case observed == "direct":
		detail = notice(tr("dashboard.overview.modeDirect"), theme.Muted)
	case observed == "global" && len(s.Groups) > 0:
		detail = notice(tr("dashboard.overview.selectionUnavailable"), theme.Muted)
	default:
		detail = notice(tr("dashboard.groups.empty"), theme.Muted)
	}
	rows := len(body.Lines) + len(detail.Lines)
	if !o.compactSummary && len(detail.Lines) > 0 && (bodyHeight == 0 || rows < bodyHeight) {
		body.Blank()
	}
	body.Append(detail)
	// Put an odd spare line above the content so a wrapped path grows
	// downwards. The pair supplies bottom padding after the last real hop.
	var centered layout.Block
	for range (bodyHeight - len(body.Lines) + 1) / 2 {
		centered.Blank()
	}
	centered.Append(layout.Center(body, inner, len(body.Lines)))
	return overviewPanel(o, width, heading, centered, nil)
}

// Resolve the same observed group for the card, its picker and its Proxies link.
func (o View) RouteGroup() (index int, canChoose bool) {
	s := o.Snapshot
	if o.StateUnavailable || !s.Installed || !s.Service.Active || s.ServiceError != "" ||
		s.APIError != "" || s.Mode.Error != "" || (s.Mode.Actual != "rule" && s.Mode.Actual != "global") {
		return -1, false
	}
	index = -1
	count := 0
	for i, g := range s.Groups {
		if !g.Listed() || (g.Name == "GLOBAL") != (s.Mode.Actual == "global") {
			continue
		}
		count++
		if index < 0 || g.Name == o.SelectedGroup {
			index = i
		}
	}
	return index, s.Mode.Actual == "rule" && count > 1
}

const RouteGroupID = "overview.routeGroup"

func (o View) RuleGroupSelect() widget.Select {
	index, canChoose := o.RouteGroup()
	if !canChoose {
		return widget.Select{}
	}
	d := widget.Select{Icons: o.Icons, Value: o.Snapshot.Groups[index].Name, Layout: widget.SelectInline}
	for _, group := range o.Snapshot.Groups {
		if group.Listed() && group.Name != "GLOBAL" {
			d.Items = append(d.Items, widget.MenuItem{ID: group.Name, Label: group.Name})
		}
	}
	return d
}
