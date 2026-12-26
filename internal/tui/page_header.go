package tui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	"github.com/nelvko/lazyclash/internal/tui/panels/providers"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const profileRuntimeIcon = widget.IconConfig

type headerAction struct {
	id, label, compact string
	enabled            bool
}

type pageHeader struct {
	coreStatusInBody bool
	summary          string
	compactSummary   string
	titleAction      headerAction
	modes            widget.Segmented
	actions          []headerAction
}

func (h pageHeader) owns(id string) bool {
	if id == "" {
		return false
	}
	if h.titleAction.id == id {
		return true
	}
	if h.modes.Contains(id) {
		return true
	}
	for _, action := range h.actions {
		if action.id == id {
			return true
		}
	}
	return false
}

func (h pageHeader) enabled(id string) bool {
	if id == "" {
		return false
	}
	if h.titleAction.id == id {
		return h.titleAction.enabled
	}
	if h.modes.Contains(id) {
		return !h.modes.Disabled
	}
	for _, action := range h.actions {
		if action.id == id {
			return action.enabled
		}
	}
	return false
}

func (m *Model) pageHeader() pageHeader {
	tr := m.tr
	h := pageHeader{}
	switch m.page {
	case "settings":
		return m.settingsPageHeader()
	case "proxies":
		frame := m.proxyFrame()
		if m.width >= proxies.ModeHeaderMinWidth {
			h.modes = frame.ModeControl()
		}
		if frame.CanCollapseAll() {
			h.titleAction = headerAction{id: "proxies.collapse_all", label: tr("proxies.collapse_all"), enabled: !m.quitting}
		}
		icon := m.icons().Glyph(widget.IconCollection)
		h.actions = append(h.actions, headerAction{"proxies.providers", icon + " " + tr("providers.title.proxies"), icon, m.canOpenProviders(providers.Proxies)})
		if label := m.returnRuleLabel(); label != "" {
			back := m.icons().Prefix(widget.IconReturn)
			compact := back + "#" + strconv.Itoa(m.ruleOrigin.number)
			h.actions = append(h.actions, headerAction{returnRuleID, back + label, compact, !m.quitting})
		}
	case "profiles":
		if m.snapshot.ConfigReady {
			h.actions = append(h.actions, headerAction{"profiles.runtime", tr("profiles.runtime_title"), m.icons().Glyph(profileRuntimeIcon), !m.quitting})
		}
		if profileview.HasSaved(m.snapshot.Profiles) && !m.profilesNeedCore() {
			h.actions = append(h.actions, headerAction{"profiles.update-all", tr("tooltip.updateProfiles"), m.icons().Glyph(widget.IconRefresh), true})
		}
		if _, ok := m.backend.(customizationBackend); ok && m.snapshotReady {
			h.actions = append(h.actions, headerAction{profileGlobalOverrideAction, tr("customization.global_menu"), tr("customization.scope.global"), !m.quitting})
		}
	case "connections":
		h.summary, h.compactSummary = m.connectionTotals(false), m.connectionTotals(true)
		pause, compact := tr("connections.pause"), m.icons().Glyph(widget.IconPause)
		if m.connections.Capture.Paused() {
			pause, compact = tr("connections.resume"), m.icons().Glyph(widget.IconResume)
		}
		bulk := headerAction{"conn.close-all", tr("connections.close_all"), m.icons().Glyph(widget.IconClose), !m.connections.Confirming && m.canCloseAllConnections()}
		if m.connections.ClosedView {
			count := m.connections.Capture.ArchiveCount()
			bulk = headerAction{"conn.clear-history", tr("connections.clear_history", count), tr("connections.clear_history_short", count), m.canClearConnectionHistory()}
		} else if m.width >= 40 {
			bulk.compact = bulk.label
		}
		if m.width >= 40 && m.width < 95 {
			compact = pause
		}
		h.actions = []headerAction{{"conn.pause", pause, compact, m.canPauseConnections()}, bulk}
	case "rules":
		icon := m.icons().Glyph(widget.IconCollection)
		h.actions = []headerAction{{"rules.providers", icon + " " + tr("providers.title.rules"), icon, m.canOpenProviders(providers.Rules)}}
	case "logs":
		follow, compact := tr("logs.pause_display"), m.icons().Glyph(widget.IconPause)
		if m.logs.Reading().Paused {
			follow, compact = tr("logs.resume_display"), m.icons().Glyph(widget.IconResume)
		}
		h.actions = []headerAction{{"logs.clear", tr("logs.clear"), m.icons().Glyph(widget.IconClose), m.logs.CanClear()}, {"logs.follow", follow, compact, m.logs.CanPause(m.logStreamAvailable())}}
		if id, label := m.corePageAction(); id != "" {
			icon := m.icons().Glyph(widget.IconResume)
			if id == "card.install" {
				icon = m.icons().Glyph(widget.IconScrollDown)
			}
			h.actions = append(h.actions, headerAction{id, label, icon, !m.quitting})
		}
	}
	return h
}

func renderPageTitleAction(o dashboardOptions) string {
	action := o.Header.titleAction
	if action.id == "" {
		return ""
	}
	options := o.secondaryButton(action.id, theme.Background)
	options.Kind, options.Compact, options.Disabled = widget.ButtonText, true, !action.enabled || o.Busy
	return widget.Button(action.label, options)
}

func headerButton(o dashboardOptions, action headerAction, label string, minWidth int) widget.ButtonSpec {
	options := o.secondaryButton(action.id, theme.Background)
	options.Disabled = !action.enabled || o.Busy && !savingSettingsSwitch(o.Page, o.PendingOperation)
	options.Width = minWidth
	switch action.id {
	case "profiles.runtime", "profiles.update-all":
		label = action.compact
		options.Kind = widget.ButtonIcon
		options.Bold = true
		options.Width = 3
		if o.Width < 36 && o.Header.owns(profileGlobalOverrideAction) {
			options.Kind, options.Width = widget.ButtonInlineIcon, 0
		}
	case profileGlobalOverrideAction:
		options.Kind, options.Compact, options.TextColor = widget.ButtonText, true, theme.Muted
		label = action.label
		// Reserve room for both one-cell header icons with face padding.
		// Keep this label and its right edge stable whether they are present or not.
		if ansi.StringWidth(label)+3+2*3 > o.Width-4 {
			label = action.compact
		}
	case "card.install", "core.start":
		options.Kind = widget.ButtonPrimary
		if label == action.compact {
			options.Kind = widget.ButtonIcon
			if action.id == "core.start" {
				options.IconHoverColor = theme.Success
			}
		}
	case "conn.pause", "logs.clear", "logs.follow":
		options.Kind = widget.ButtonSubtle
		if label == action.compact && label != action.label {
			options.Kind = widget.ButtonIcon
			if action.id == "logs.clear" {
				options.IconHoverColor = theme.Error
			}
		}
	case "proxies.providers", "rules.providers", "settings.returnOverview", "network.returnOverview", returnRuleID, settingsSectionsID:
		// The shortest headers can also reduce a link or section picker to one symbol.
		if ansi.StringWidth(label) == 1 {
			options.Kind = widget.ButtonIcon
			if action.id == "proxies.providers" || action.id == "rules.providers" {
				// Keep a visible boundary in low-color terminals while retaining
				// the flat icon treatment in color terminals.
				options.Selectable = true
			}
		}
	case "conn.close-all":
		options.Kind = widget.ButtonDanger
		if label == action.compact && label != action.label {
			options.Kind, options.IconHoverColor = widget.ButtonIcon, theme.Error
		}
	}
	return widget.ButtonSpec{ID: action.id, Label: label, Options: options}
}

func renderHeaderButtons(available int, buttons []widget.ButtonSpec) ([]string, int) {
	values := make([]string, len(buttons))
	total := 0
	for i, b := range widget.FitButtons(available, buttons...) {
		values[i] = widget.Button(b.Label, b.Options)
		total += ansi.StringWidth(values[i])
	}
	return values, total
}

func (action headerAction) target(x, y, width int, compact bool) layout.Region {
	hit := layout.Region{ID: action.id, X: x, Y: y, W: width, H: 1}
	if action.id == "logs.clear" {
		hit = hit.WithTooltip("logs.clear_hint")
		hit.Tooltip.OnFocus = compact
	} else if action.id == profileGlobalOverrideAction {
		hit = hit.WithTooltip("customization.scope.global_description")
		hit.Tooltip.OnFocus = false
	} else if compact || action.id == "profiles.runtime" || action.id == "profiles.update-all" {
		hit.Tooltip = layout.Tooltip{Owner: hit.ID, Text: action.label, OnFocus: true}
	}
	return hit
}

// On small terminals actions get their own header row. They remain outside the
// scrolling body, with compact labels when the full labels do not fit.
func renderPageHeader(o dashboardOptions, g frame.Geometry, titleX, titleWidth int) (string, int, int, []layout.Region) {
	h := o.Header
	if len(h.modes.Items) > 0 && g.HeaderWidth > 0 {
		return renderProxyModeHeader(o, g, titleX+titleWidth+2)
	}
	y, left := g.HeaderY, titleX+titleWidth+2
	if o.Width < 70 && o.Page != "overview" {
		y, left = g.HeaderY+1, g.HeaderX
	}
	right := g.HeaderX + g.HeaderWidth
	available := max(0, right-left)
	// Keep the neighboring action in place even when translated labels
	// for Pause and Resume occupy different numbers of cells.
	pauseWidth := 0
	if h.owns("conn.pause") {
		pauseWidth = max(ansi.StringWidth(o.Locale.T("connections.pause")), ansi.StringWidth(o.Locale.T("connections.resume")))
	} else if h.owns("logs.follow") {
		pauseWidth = max(ansi.StringWidth(o.Locale.T("logs.pause_display")), ansi.StringWidth(o.Locale.T("logs.resume_display")))
	}
	squeeze := false
	compactLabels := false
	buttons := func(compact bool) ([]string, int) {
		compactLabels = compact
		row := make([]widget.ButtonSpec, 0, len(h.actions))
		for _, action := range h.actions {
			label := action.label
			if compact {
				label = action.compact
			}
			if squeeze && ansi.StringWidth(label) > 1 {
				label = string([]rune(label)[0])
			}
			minWidth := 0
			if !compact && (action.id == "conn.pause" || action.id == "logs.follow") {
				minWidth = pauseWidth
			}
			row = append(row, headerButton(o, action, label, minWidth))
		}
		room := available
		if h.summary != "" {
			room -= ansi.StringWidth(h.summary) + 2
		}
		if compact {
			room = 0
		}
		return renderHeaderButtons(room, row)
	}
	values, width := buttons(false)
	if width > available {
		values, width = buttons(true)
	}
	if width > available {
		squeeze = true
		values, width = buttons(true)
	}
	for width > available && len(h.actions) > 1 {
		h.actions = h.actions[1:]
		values, width = buttons(true)
	}
	if h.compactSummary != "" && ansi.StringWidth(h.summary)+width+2 > available {
		h.summary = h.compactSummary
		if ansi.StringWidth(h.summary)+width+2 > available {
			values, width = buttons(true)
		}
	}
	var hits []layout.Region
	x := max(left, right-width)
	for i, action := range h.actions {
		w := ansi.StringWidth(values[i])
		if action.enabled && !o.Busy {
			hits = append(hits, action.target(x, y, w, compactLabels))
		}
		x += w
	}
	value := strings.Join(values, "")
	if h.summary != "" {
		summaryWidth := available - width
		if width > 0 {
			summaryWidth -= 2
		}
		if summaryWidth >= ansi.StringWidth(h.summary) {
			prefix := theme.Render(h.summary, theme.Muted, theme.Background, o.Dim)
			if width > 0 {
				prefix += theme.Render("  ", theme.Foreground, theme.Background, o.Dim)
			}
			value = prefix + value
		}
	}
	return value, max(left, right-ansi.StringWidth(value)), y, hits
}

// Align the mode choices and provider action at the right, with a fixed gap
// between the two groups. Smaller terminals use a dedicated header row.
func renderProxyModeHeader(o dashboardOptions, g frame.Geometry, left int) (string, int, int, []layout.Region) {
	h := o.Header
	const gap = 4
	compactProvider := func(action headerAction) bool {
		// Keep the three mode segments readable on medium-width headers. The
		// collection action still shows its collection icon, while the label returns
		// when the header has room for the full action.
		return g.HeaderWidth < 90 && (action.id == "proxies.providers" || action.id == "rules.providers")
	}
	// Protect the title, inline status and full action labels before padding
	// either group. The two cells in left already cover the status gaps.
	statusWidth := 0
	if !g.Sidebar && !h.coreStatusInBody {
		full, _, _ := headerCoreState(o)
		statusWidth = ansi.StringWidth(full)
	}
	h.modes.Reserve = left - g.HeaderX + statusWidth + gap
	for _, action := range h.actions {
		label := action.label
		if compactProvider(action) {
			label = action.compact
		}
		h.modes.Reserve += headerButton(o, action, label, 0).Width()
	}
	modes := h.modes.Layout(g.HeaderWidth)
	compactLabels := false
	modeWidth := ansi.StringWidth(modes.Lines[0])
	y, right := g.HeaderY, g.HeaderX+g.HeaderWidth
	renderActions := func(compact bool) ([]string, int) {
		compactLabels = compact
		row := make([]widget.ButtonSpec, 0, len(h.actions))
		for _, action := range h.actions {
			label := action.label
			if compact || compactProvider(action) {
				label = action.compact
			}
			row = append(row, headerButton(o, action, label, 0))
		}
		room := right - left - statusWidth - modeWidth - gap
		if compact {
			room = 0
		}
		return renderHeaderButtons(room, row)
	}
	actions, actionWidth := renderActions(false)
	if g.HeaderHeight == g.HeaderY+1 && modeWidth+gap+actionWidth > right-left {
		// A short header has no spare action row. Compact the labels before
		// wrapping, so the controls cannot land on its separator or body.
		actions, actionWidth = renderActions(true)
	}
	if modeWidth+gap+actionWidth > right-left {
		y, left = g.HeaderY+1, g.HeaderX
	}
	if modeWidth+gap+actionWidth > right-left {
		actions, actionWidth = renderActions(true)
	}
	left = max(left, right-modeWidth-gap-actionWidth)
	hits := modes.Targets
	for i := range hits {
		hits[i].X += left
		hits[i].Y += y
	}
	x := left + modeWidth + gap
	for i, action := range h.actions {
		w := ansi.StringWidth(actions[i])
		if action.enabled && !o.Busy {
			hits = append(hits, action.target(x, y, w, compactLabels))
		}
		x += w
	}
	modes.Lines[0] += theme.Render(strings.Repeat(" ", gap), theme.Foreground, theme.Background, o.Dim) + strings.Join(actions, "")
	return strings.Join(modes.Lines, "\n"), left, y, hits
}
