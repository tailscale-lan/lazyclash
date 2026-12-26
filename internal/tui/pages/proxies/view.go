package proxies

import (
	"iter"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/internal/routemode"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const ModeHeaderMinWidth = 50

func (m *Frame) ModeControl() widget.Segmented {
	modes := routemode.Control(m.Snapshot, m.Locale)
	modes.Shape = m.Shape
	modes.Disabled = !m.Ready() || m.Snapshot.Mode.Error != "" || m.Busy || m.Quitting
	modes.Focused, modes.Hovered, modes.PointerFocus = m.Focus, m.Hover, m.PointerFocus
	modes.Dim, modes.Plain = m.Dim, m.Monochrome
	return modes
}

func (m *Frame) ModeToolbar(width int) layout.Block {
	if m.Width < ModeHeaderMinWidth {
		return m.ModeControl().Layout(width)
	}
	return layout.Block{}
}

func (m *Frame) LayoutBody(width int) BodyLayout {
	width = max(1, width)
	body := BodyLayout{Width: width, Grid: m.Grid(width)}
	var b layout.Block
	finish := func() BodyLayout {
		body.appendBlock(b)
		return body
	}
	if m.SearchVisible() && !m.SearchFixed() {
		b = m.SearchBlock(width)
	}
	add := func(value, color string) {
		b.Lines = append(b.Lines, strings.Split(layout.Wrap(theme.Render(layout.Clean(value), color, theme.Background, false), width), "\n")...)
	}
	button := func(id, label string) {
		o := m.buttonOptions(id, theme.Background)
		o.Kind, o.Disabled = widget.ButtonText, m.Busy || m.Quitting
		compact := id == "proxies.back" && m.Narrow()
		if compact {
			label = m.Icons.Glyph(IconBack)
			o.Kind, o.Compact = widget.ButtonIcon, true
		}
		v := widget.Button(layout.Clean(label), o)
		hit := layout.Region{ID: id, Y: len(b.Lines), W: min(width, ansi.StringWidth(v)), H: 1}
		if compact && !o.Disabled {
			hit = hit.WithTooltip("proxies.back")
		}
		b.Targets = append(b.Targets, hit)
		b.Lines = append(b.Lines, layout.Crop(v, width))
	}
	finishEmpty := func(state widget.EmptyStateOptions) BodyLayout {
		height, _ := m.viewport()
		height = max(1, height-len(b.Lines))
		b.Append(m.empty(width, height, state))
		return finish()
	}
	if !m.Ready() {
		if state, ok := m.CoreEmpty, m.HasCoreEmpty; ok {
			return finishEmpty(state)
		}
		detail := m.Locale.Diagnostic(m.Snapshot.APIError, m.Snapshot.APIDiagnostic)
		if !m.Snapshot.Service.Active {
			detail = m.tr("dashboard.status.unknown")
		}
		return finishEmpty(widget.EmptyStateOptions{Title: m.tr("empty.proxies.failed"), Detail: detail, Error: true,
			ActionID: "proxies.retry", ActionLabel: m.tr("empty.retry"), ActionKind: widget.ButtonPrimary, InlineAction: true})
	}
	if m.Snapshot.Mode.Error != "" {
		add(m.Locale.Diagnostic(m.Snapshot.Mode.Error, m.Snapshot.Mode.ErrorDiagnostic), theme.Warning)
	}
	if actual := routemode.Observed(m.Snapshot); actual == "" || actual != m.Snapshot.Mode.Desired {
		saved, running := routemode.Labels(m.Snapshot, m.Locale)
		add(saved+"  "+running, theme.Muted)
	}
	if m.Direct() {
		return finishEmpty(widget.EmptyStateOptions{Title: m.tr("proxies.direct.description")})
	}
	if m.MembersNeedRetry() {
		b.Append(m.empty(width, 4, widget.EmptyStateOptions{
			Title: m.tr("proxies.delay_members_unavailable"), Detail: m.localizeError(m.Snapshot.ProxyMembersDiagnostic),
			Error: true, ActionID: "proxies.retry", ActionLabel: m.tr("empty.retry"), InlineAction: true,
		}))
	}
	body.compactHeader = m.compactMemberHeader(width)
	if !body.compactHeader {
		if len(m.Model.History) > 0 {
			button("proxies.back", m.Icons.Prefix(IconBack)+m.tr("proxies.back"))
		} else if m.MemberGroup() != "" {
			button("proxies.directory", m.tr("proxies.directory"))
		}
	}
	groups := m.VisibleGroups()
	if len(groups) == 0 {
		return finishEmpty(m.EmptyDirectory())
	}
	groupGap, groupInset := m.directorySpacing(len(groups))
	columns := m.HeaderColumns()
	spacer := func(upper, lower string) {
		if m.halfRowHeaders() && upper != lower {
			b.Lines = append(b.Lines, widget.HalfRow(width, upper, lower, theme.Background))
		} else {
			b.Blank()
		}
	}
	previous := theme.Background
	afterGrid := false
	for i, gi := range groups {
		header, surface := m.groupHeader(gi, width, columns)
		gap := groupInset
		if i > 0 {
			gap = groupGap
			if afterGrid && gap == 0 && !body.Grid.fullHeader {
				b.Blank()
			}
		}
		if gap > 0 {
			spacer(previous, surface)
		}
		previous = surface
		afterGrid = m.ExpandedGroup(m.Snapshot.Groups[gi].Name)
		var members []int
		if afterGrid {
			members = m.Members(m.Snapshot.Groups[gi])
		}
		// Mouse coordinates address whole cells. At a two-row pitch assign
		// the shared spacer to the buttons directly above it.
		extendBelow := !m.Narrow() && groupGap == 1 && (!afterGrid || len(members) > 0)
		appendGroupHeader(&b, header, width, surface, body.Grid.fullHeader, extendBelow)
		if afterGrid {
			previous = theme.Background
			if len(members) == 0 {
				if len(groups) == 1 {
					return finishEmpty(m.emptyMembers(gi))
				}
				b.Append(m.empty(width, 3, m.emptyMembers(gi)))
			} else {
				if !body.Grid.fullHeader && body.Grid.RowGap > 0 {
					spacer(surface, theme.Background)
				}
				body.appendBlock(b)
				if m.Narrow() && !body.compactHeader {
					header = layout.Block{} // The separate member page has its own fixed title.
				}
				body.appendGrid(gi, members, header)
				b = layout.Block{}
			}
		}
	}
	if groupInset > 0 {
		spacer(previous, theme.Background)
	}
	return finish()
}

func (m *Frame) groupRows(gi, width int, grid Grid, indices []int, firstRow, endRow int) layout.Block {
	b := layout.Block{}
	for row := firstRow; row < endRow; row++ {
		first := row * grid.Columns
		if row > firstRow {
			for range grid.RowGap {
				b.Blank()
			}
		}
		aboveRows := 2*grid.CardPadding + grid.RowGap
		if row == 0 {
			aboveRows = grid.CardPadding
			if !grid.fullHeader {
				aboveRows += grid.headerGap()
			}
		}
		var cells []layout.Block
		for c := 0; c < grid.Columns && first+c < len(indices); c++ {
			cells = append(cells, m.Node(gi, indices[first+c], grid.CardWidth))
		}
		rowY := len(b.Lines)
		for y := range cells[0].Lines {
			line := theme.Render(strings.Repeat(" ", grid.Indent), theme.Foreground, theme.Background, false)
			for c, cell := range cells {
				if c > 0 {
					line += theme.Render(strings.Repeat(" ", ColumnGap), theme.Foreground, theme.Background, false)
				}
				line += cell.Lines[y]
			}
			b.Lines = append(b.Lines, layout.Crop(line, width))
		}
		for c, cell := range cells {
			for _, hit := range cell.Targets {
				hit.X += grid.Indent + c*(grid.CardWidth+ColumnGap)
				hit.Y += rowY
				if !hit.Tooltip.TextAnchor.Empty() {
					hit.Tooltip.AboveRows = aboveRows
				}
				b.Targets = append(b.Targets, hit)
			}
		}
	}
	if len(indices) == 0 {
		b.Append(m.empty(width, 3, m.emptyMembers(gi)))
	}
	return b
}

func (m *Frame) EmptyDirectory() widget.EmptyStateOptions {
	if m.Query() != "" && m.groupsForMode() > 0 {
		return widget.EmptyStateOptions{Title: m.tr("proxies.search_no_match")}
	}
	if m.Snapshot.Mode.Actual == "global" && len(m.Snapshot.Groups) > 0 {
		return widget.EmptyStateOptions{Title: m.tr("proxies.no_groups_for_mode")}
	}
	if m.Snapshot.Applied != "" {
		return widget.EmptyStateOptions{Title: m.tr("proxies.no_groups")}
	}
	title := m.tr("proxies.no_profiles")
	if profileview.HasSaved(m.Snapshot.Profiles) {
		title = m.tr("dashboard.profile.unselected")
	}
	return widget.EmptyStateOptions{
		Title: title, ActionID: "proxies.profiles", ActionLabel: m.tr("proxies.open_profiles"),
		Disabled: m.SnapshotStale,
	}
}

func (m *Frame) emptyMembers(gi int) widget.EmptyStateOptions {
	state := widget.EmptyStateOptions{Title: m.tr("proxies.empty_group")}
	if len(m.Snapshot.Groups[gi].All) > 0 && m.Query() != "" {
		state.Title = m.tr("proxies.search_no_match")
		if m.SearchGroup() != "" {
			state.Title = m.tr("proxies.search_no_members_match")
		}
	}
	return state
}

// Count the unfiltered directory for the current routing mode. A search cannot
// cause a no-match state when the directory was already empty.
func (m *Frame) groupsForMode() int {
	return len(m.Groups(""))
}

func proxyBodyTextTargets(hits []layout.Region) iter.Seq[layout.Region] {
	return func(yield func(layout.Region) bool) {
		var paddedID string
		for _, hit := range hits {
			if paddedID != "" && hit.ID == paddedID {
				continue
			}
			if strings.HasPrefix(hit.ID, "node.") && hit.H > proxyNodeContentRows {
				paddedID = hit.ID
				hit.Y += (hit.H - proxyNodeContentRows) / 2
				hit.H = proxyNodeContentRows
			}
			if !yield(hit) {
				return
			}
		}
	}
}

// Count unique members in visual order if at least one text row is visible.
// Split hit regions keep each card's inline action independent from selection.
func VisibleRange(locale i18n.Localizer, hits []layout.Region, scroll, height, width int) string {
	if height <= 0 {
		return ""
	}
	seen := make(map[string]int)
	first, last, total, groups := 0, 0, 0, 0
	lastGroup := ""
	for hit := range proxyBodyTextTargets(hits) {
		if !strings.HasPrefix(hit.ID, "node.") {
			continue
		}
		ordinal, exists := seen[hit.ID]
		if !exists {
			group, _, _ := strings.Cut(hit.ID[len("node."):], ".")
			if group != lastGroup {
				groups++
				lastGroup = group
			}
			total++
			ordinal = total
			seen[hit.ID] = ordinal
		}
		if hit.Y < scroll+height && hit.Y+hit.H > scroll {
			if first == 0 || ordinal < first {
				first = ordinal
			}
			last = max(last, ordinal)
		}
	}
	return proxyMemberRange(locale, first, last, total, groups, width)
}

func proxyMemberRange(locale i18n.Localizer, first, last, total, groups, width int) string {
	if first == 0 || first == 1 && last == total {
		return ""
	}
	value := locale.T("proxies.visible_range", first, last, total)
	var label string
	if groups > 1 {
		label = locale.T("proxies.range.expanded", groups, value)
	} else {
		label = locale.T("proxies.range.group", value)
	}
	if ansi.StringWidth(label) <= width {
		return label
	}
	return value
}
