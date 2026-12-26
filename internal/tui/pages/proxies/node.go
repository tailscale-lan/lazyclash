package proxies

import (
	"fmt"
	"image"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Frame) DelayLabel(group, node string) (label, foreground string, testIcon bool) {
	return m.delayLabel(m.Testable(group, node), m.NodeTestState(group, node), m.Delay(group, node))
}

// CachedDelayLabel returns existing measurements only. A read-only picker
// never offers a test action, nor needs to resolve testability for every row.
func (m *Frame) CachedDelayLabel(group, node string) string {
	if m.Model.Latency.Obsolete {
		return ""
	}
	sample := m.Delay(group, node)
	if sample.Result.State == "" {
		return ""
	}
	label, _, _ := m.delayLabel(true, "", sample)
	return label
}

func (m *Frame) delayLabel(testable bool, state string, sample Measurement) (label, foreground string, testIcon bool) {
	if !testable {
		return "—", theme.Muted, false
	}
	switch state {
	case "testing", "queued":
		label, foreground := IconDelayQueued, theme.Muted
		if state == "testing" {
			label, foreground = m.Spinner, theme.ProxyNodeEmphasizedBlue
		}
		if sample.Last.Delay > 0 {
			label += " " + strconv.Itoa(sample.Last.Delay)
		}
		return label, foreground, false
	}
	r := sample.Result
	switch r.State {
	case "success":
		return strconv.Itoa(r.Delay), delayValueColor(r.Delay), false
	case "timeout":
		return m.tr("proxies.timeout"), theme.Error, false
	case "failed":
		return m.tr("proxies.test_failed"), theme.Error, false
	case "error":
		return m.tr("proxies.test_error"), theme.Warning, false
	default:
		return m.Icons.Glyph(widget.IconTest), theme.Muted, true
	}
}

func delayValueColor(ms int) string {
	if ms >= widget.SlowLatencyMS {
		return theme.Warning
	}
	return theme.Success
}

func proxyNodeForeground(foreground string, emphasized bool) string {
	if emphasized {
		switch foreground {
		case theme.Muted:
			return theme.ProxyNodeEmphasizedMeta
		case theme.ProxyCurrentMember:
			return theme.Foreground
		case theme.Accent:
			return theme.ProxyNodeEmphasizedBlue
		case theme.Error:
			return theme.ProxyNodeEmphasizedError
		case theme.Success:
			return theme.ProxyNodeEmphasizedFast
		case theme.Warning:
			return theme.ProxyNodeEmphasizedSlow
		}
	}
	return foreground
}

func (m *Frame) delayHistoryTooltip(history widget.LatencyHistory) string {
	return history.Tooltip(m.tr("tooltip.latencyHistory"), m.tr("proxies.timeout"), m.tr("proxies.test_failed"), m.Monochrome, func(ms int) string {
		color := theme.Error
		if ms > 0 {
			color = delayValueColor(ms)
		}
		return proxyNodeForeground(color, m.Theme == prefs.ThemeDark)
	})
}

type nodeLayout struct {
	history                        widget.LatencyHistory
	card, delay, reference         layout.Region
	delayLabel, delayColor         string
	referenceLabel                 string
	nameWidth, metaWidth           int
	delayEnabled, referenceEnabled bool
	testIcon, delayPending         bool
}

const NodeInset = 2 // The rail and keyboard focus marker occupy the left inset.

func (m *Frame) layoutNode(gi, ni, width, padding int) nodeLayout {
	const gap = 1
	group := m.Snapshot.Groups[gi]
	node := group.All[ni]
	rightPad := min(NodeInset, max(0, width-NodeInset))
	right := width - rightPad
	contentWidth := max(0, right-NodeInset)
	nodeLayout := nodeLayout{
		card:      layout.Region{ID: fmt.Sprintf("node.%d.%d", gi, ni), W: width, H: CardHeight(padding), TitleRow: uint8(padding + 1)},
		nameWidth: contentWidth, metaWidth: contentWidth,
	}
	if contentWidth < 2 {
		return nodeLayout
	}

	// Both rows end at the same inset. Keep the last five cells clickable
	// even for a single digit, without overlapping the name or metadata.
	layoutAction := func(label string) (padded string, textWidth, hitX int) {
		const actionWidth = 5
		label = layout.Crop(label, contentWidth/2)
		labelX := right - ansi.StringWidth(label)
		hitX = max(NodeInset, min(labelX, width-actionWidth))
		textEnd := min(labelX-gap, hitX)
		return strings.Repeat(" ", labelX-textEnd) + label, textEnd - NodeInset, hitX
	}

	testable := m.Testable(group.Name, node)
	sample := m.Delay(group.Name, node)
	state := m.NodeTestState(group.Name, node)
	nodeLayout.delayPending = state != ""
	value, color, testIcon := m.delayLabel(testable, state, sample)
	switching := m.Busy && m.Model.PendingGroup == group.Name && m.Model.PendingNode == node
	if switching {
		value, color, testIcon = m.tr("proxies.switching"), theme.Accent, false
	}
	nodeLayout.testIcon = testIcon && ansi.StringWidth(value) <= contentWidth/2
	nodeLayout.delayColor = color
	half := padding + 1
	var start int
	nodeLayout.delayLabel, nodeLayout.nameWidth, start = layoutAction(value)
	nodeLayout.delay = layout.Region{
		ID: fmt.Sprintf("proxies.delay.%d.%d", gi, ni), X: start, W: width - start,
		H: half, TitleRow: uint8(half),
	}
	if nodeLayout.testIcon {
		nodeLayout.delay = nodeLayout.delay.WithTooltip("proxies.untested")
		nodeLayout.delay.Tooltip.Owner = nodeLayout.card.ID
	} else if state == "" && sample.History.Len() >= 2 {
		nodeLayout.history = sample.History
	}
	nodeLayout.card.W = nodeLayout.delay.X

	ready := m.Ready() && !m.Busy && !m.Quitting
	delaySupported := m.DelayBackend != nil
	nodeLayout.delayEnabled = ready && delaySupported && testable
	if m.canBrowseReference(group.Name, node) {
		nodeLayout.referenceLabel, nodeLayout.metaWidth, start = layoutAction(m.Icons.Glyph(IconEnterGroup))
		nodeLayout.reference = layout.Region{
			ID: fmt.Sprintf("proxies.reference.%d.%d", gi, ni), X: start, Y: half,
			W: width - start, H: half, TitleRow: 1,
		}
		nodeLayout.reference = nodeLayout.reference.WithTooltip("tooltip.openGroup")
		nodeLayout.referenceEnabled = ready
		nodeLayout.card.W = min(nodeLayout.card.W, nodeLayout.reference.X)
	}
	return nodeLayout
}

func (m *Frame) Node(gi, ni, width int) layout.Block {
	padding := m.CardPadding()
	g := m.Snapshot.Groups[gi]
	node := g.All[ni]
	nodeLayout := m.layoutNode(gi, ni, width, padding)
	id := nodeLayout.card.ID
	if nodeLayout.delayEnabled && nodeLayout.history.Len() > 0 {
		nodeLayout.delay.Tooltip = layout.Tooltip{Owner: id, Text: m.delayHistoryTooltip(nodeLayout.history)}
	}
	selected := g.Now == node && g.Type != "LoadBalance" && g.Type != "Relay"
	hovered := m.Hover == id
	dark := m.Theme == prefs.ThemeDark
	surface := theme.GridCardBackground
	if selected {
		surface = theme.ProxyNodeSelectedBackground
	} else if hovered {
		surface = theme.Raised
		if !dark {
			surface = theme.ButtonHoverBackground
		}
	}
	emphasized := dark && (selected || hovered)
	focused := CardFocus(m.PointerFocus.Keyboard(m.Focus)) == id
	prefix := proxyFocusMarker(focused)
	rail, railColor, railSurface := " ", theme.Accent, surface
	if selected {
		rail = "▌"
		if padding > 0 {
			// Paint the inner half against the card while retaining the plain-text marker.
			railColor, railSurface = theme.Background, theme.Accent
		}
	}
	edge := theme.Render(rail, railColor, railSurface, false)
	actionIcon := func(target layout.Region, label string, enabled bool, color string) string {
		if enabled && m.Hover == target.ID {
			color = theme.Accent
		}
		return theme.Render(layout.Pad(label, target.W), color, surface, false)
	}
	delayColor := proxyNodeForeground(nodeLayout.delayColor, emphasized)
	if !nodeLayout.testIcon && nodeLayout.delayEnabled && !nodeLayout.delayPending && m.Hover == nodeLayout.delay.ID && !m.Plain && !m.Dim {
		nodeLayout.delayLabel = lipgloss.NewStyle().Bold(true).Render(nodeLayout.delayLabel)
	}
	name, nameWidth := layout.Clean(node), nodeLayout.nameWidth
	if nameWidth > 0 && ansi.StringWidth(name) > nameWidth {
		nodeLayout.card.Tooltip = layout.Tooltip{
			Owner: id, Text: name,
			TextAnchor: image.Rect(NodeInset, padding, NodeInset+nameWidth, padding+1),
		}
	}
	nameLabel := lipgloss.NewStyle().Bold(true).Render(layout.Crop(name, nameWidth))
	line := edge + theme.Render(prefix, theme.Focus, surface, false) + theme.Render(layout.Pad(nameLabel, nameWidth), theme.Foreground, surface, false)
	if nodeLayout.testIcon {
		line += actionIcon(nodeLayout.delay, nodeLayout.delayLabel, nodeLayout.delayEnabled, theme.Muted)
	} else if nodeLayout.delayLabel != "" {
		line += theme.Render(nodeLayout.delayLabel, delayColor, surface, false)
	}
	metaColor := proxyNodeForeground(theme.Muted, emphasized)
	metadata, currentMember := m.NodeMeta(g.Name, node)
	label := layout.Clean(metadata)
	if currentMember != "" {
		label += theme.Render(layout.Clean(currentMember), proxyNodeForeground(theme.ProxyCurrentMember, emphasized), surface, false)
	}
	meta := edge + theme.Render(" "+layout.Pad(label, nodeLayout.metaWidth), metaColor, surface, false)
	if nodeLayout.reference.W > 0 {
		arrowColor := theme.Muted
		if nodeLayout.referenceEnabled && m.PointerFocus.Keyboard(m.Focus) == id {
			arrowColor = theme.Foreground
		}
		meta += actionIcon(nodeLayout.reference, nodeLayout.referenceLabel, nodeLayout.referenceEnabled, arrowColor)
	}
	b := layout.Block{Lines: make([]string, CardHeight(padding))}
	b.Lines[padding] = theme.Render(layout.Pad(line, width), theme.Foreground, surface, false)
	b.Lines[padding+1] = theme.Render(layout.Pad(meta, width), theme.Foreground, surface, false)
	if padding > 0 {
		b.Lines[0], b.Lines[len(b.Lines)-1] = proxyCardEdges(width, surface, selected, m.Dim)
	}
	// Keep the primary region first for keyboard navigation. The remaining
	// cells select the card, except for the two inline actions.
	b.Targets = append(b.Targets, nodeLayout.card)
	// The lower right remains selectable on ordinary nodes. An unavailable
	// action keeps its own cells inert instead of falling through to selection.
	half := padding + 1
	addAction := func(action layout.Region, y int, enabled bool) {
		end := width
		if action.W > 0 {
			end = action.X
		}
		if x := nodeLayout.card.W; x < end {
			b.Targets = append(b.Targets, layout.Region{ID: id, X: x, Y: y, W: end - x, H: half, PointerOnly: true})
		}
		if enabled {
			b.Targets = append(b.Targets, action)
		}
	}
	addAction(nodeLayout.delay, 0, nodeLayout.delayEnabled)
	addAction(nodeLayout.reference, half, nodeLayout.referenceEnabled)
	return b
}

func proxyCardEdges(width int, surface string, selected, dimmed bool) (top, bottom string) {
	if dimmed {
		// The monochrome backdrop would turn the shaped edges into solid text.
		blank := strings.Repeat(" ", width)
		return blank, blank
	}
	// Mirror the face and its half-width rail around the two text rows.
	if selected && width > 0 {
		top = theme.Render("▗", theme.Accent, theme.Background, false)
		bottom = theme.Render("▝", theme.Accent, theme.Background, false)
		width--
	}
	top += theme.Render(strings.Repeat("▄", width), surface, theme.Background, false)
	bottom += theme.Render(strings.Repeat("▀", width), surface, theme.Background, false)
	return top, bottom
}
