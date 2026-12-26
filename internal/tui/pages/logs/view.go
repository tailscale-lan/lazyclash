package logs

import (
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/i18n"

	"charm.land/bubbles/v2/viewport"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type Controls struct {
	widget.ControlState
	Locale          i18n.Localizer
	LevelOpen, Busy bool
}

type ViewOptions struct {
	Controls
	Width, Height                  int
	ToolbarPinned                  bool
	CoreIdle                       bool
	CoreState, CoreLabel           string
	CoreEmpty                      widget.EmptyStateOptions
	ServiceFailure, RuntimeFailure string
	StreamAvailable                bool
}

func (m *Model) levelControl(width int, controls Controls) layout.Block {
	o := controls.Button(LevelID)
	o.Disabled = controls.Disabled
	picker := m.LevelSelect(controls.Locale)
	picker.Icons = controls.Icons
	value, hit := picker.Render(LevelID, o, controls.LevelOpen, width)
	b := layout.Block{Lines: []string{value}}
	if !o.Disabled {
		b.Targets = []layout.Region{hit}
	}
	return b
}

func (m *Model) Count(locale i18n.Localizer) string {
	entries, _ := m.displayEntries()
	if len(entries) == 0 || !m.filterActive() {
		return strconv.Itoa(len(entries))
	}
	return locale.T("logs.filtered_count", m.matchedCount(), len(entries))
}

func (m *Model) countLabel(locale i18n.Localizer, room int) string {
	count := m.Count(locale)
	if !m.filterActive() {
		if label := locale.T("logs.recent_count", count); ansi.StringWidth(label) <= room {
			return label
		}
	}
	return layout.Crop(count, room)
}

func (m *Model) searchBar(width int, controls Controls) widget.SearchBar {
	// Reserve the longest possible label so counters do not move the editor.
	recent := controls.Locale.T("logs.recent_count", strconv.Itoa(RetainedLimit))
	bar := widget.SearchBar{Scope: m.levelControl(width, controls),
		CountWidth: max(widget.SearchCountWidth(RetainedLimit), ansi.StringWidth(recent))}
	if _, offset := bar.SearchGeometry(width); offset == 0 {
		// The level selector already has a dedicated row. Put the count
		// there, leaving the entire next row available to the search field.
		bar.Stacked, bar.CountWidth = true, 0
	}
	return bar
}

// Keep an empty editor open through Tab navigation to the matching options.
func (m *Model) compactSearch(width int, controls Controls) bool {
	if width >= 44 || m.editing || m.search.Value() != "" || m.matchOptions() != (widget.MatchOptions{}) {
		return false
	}
	switch controls.Focus {
	case "logs.search", "logs.case", "logs.word", "logs.regex":
		return false
	}
	return true
}

func (m *Model) scopeWithCount(scope layout.Block, width int, locale i18n.Localizer) layout.Block {
	room := max(0, width-widget.SearchControlWidth(scope)-1)
	count := layout.Pad(m.countLabel(locale, room), room)
	return widget.Join(1, scope, layout.Block{Lines: []string{theme.Render(count, theme.Muted, theme.Background, false)}})
}

func (m *Model) ResizeInput(width int, controls Controls) {
	widget.ResizeInput(&m.search, m.searchBar(width, controls).InputWidth(width))
}

func (m *Model) ToolbarRows(width int, controls Controls) int {
	if m.compactSearch(width, controls) {
		return 1
	}
	return m.searchBar(width, controls).Rows(width)
}

func (m *Model) Toolbar(width, rows int, controls Controls) layout.Block {
	width = max(1, width)
	var b layout.Block
	if m.compactSearch(width, controls) {
		label := controls.Locale.T("navigation.logs.search")
		if width < 32 {
			label = "/"
		}
		search := controls.CompactSearch("logs.search", label)
		scope := m.scopeWithCount(m.levelControl(width, controls), width-widget.SearchControlWidth(search), controls.Locale)
		b = widget.Join(0, scope, search)
	} else {
		bar := m.searchBar(width, controls)
		fieldWidth, _ := bar.SearchGeometry(width)
		_, err := m.matcher()
		input := m.search
		input.Placeholder = controls.Locale.T("logs.placeholder")
		buttons := m.matchOptions().Buttons(controls.ControlState, "logs")
		search := controls.SearchField(input, "logs.search", "logs.reset-search", fieldWidth, buttons, err != nil)
		count := ""
		if bar.Stacked {
			bar.Scope = m.scopeWithCount(bar.Scope, width, controls.Locale)
		} else {
			count = m.countLabel(controls.Locale, bar.CountWidth)
		}
		b = bar.Render(search, width, count)
	}
	if controls.Busy {
		b.Targets = nil
	}
	b.ClipRows(width, 0, rows)
	return b
}

func (m *Model) prefix(v ViewOptions) layout.Block {
	var b layout.Block
	if !v.ToolbarPinned {
		b = m.Toolbar(v.Width, m.ToolbarRows(v.Width, v.Controls), v.Controls)
	}
	entries, _ := m.displayEntries()
	if len(entries) == 0 || v.CoreIdle {
		return b
	}
	if detail := m.failure(v); detail != "" {
		value := v.Locale.T("logs.unavailable", detail)
		lines := strings.Split(layout.Wrap(theme.Render(value, theme.Error, theme.Background, false), max(1, v.Width)), "\n")
		b.Lines = append(b.Lines, lines[:min(2, len(lines))]...)
	}
	return b
}

func (m *Model) failure(v ViewOptions) string {
	if v.ServiceFailure != "" {
		return v.ServiceFailure
	}
	if m.err != nil {
		return layout.Clean(v.Locale.Error(m.err))
	}
	return v.RuntimeFailure
}

func (m *Model) capacity(v ViewOptions) int {
	status, _ := m.Status(v)
	return logViewportRows(v.Height-len(m.prefix(v).Lines), status != "" || m.canJumpToLatest())
}

func logViewportRows(available int, hasFooter bool) int {
	if hasFooter {
		available--
	}
	return max(1, available)
}

// Only a pinned toolbar guarantees room for the footer. If a service or
// connection notice takes its place, keep the pause status in the header.
func (m *Model) NeedsPauseSummary(coreState string, toolbarPinned bool) bool {
	key, _ := m.feedNotice()
	return m.paused && len(m.frozen) > 0 && (!toolbarPinned || coreState != "" || key != "")
}

func (m *Model) feedNotice() (string, string) {
	if m.reconnecting {
		return "logs.reconnecting", theme.Warning
	}
	if !m.recoveryUntil.IsZero() {
		return "logs.recovered", theme.Info
	}
	return "", ""
}

func (m *Model) Status(v ViewOptions) (string, string) {
	entries, _ := m.displayEntries()
	if len(entries) == 0 {
		// Initial reads, failures and handshakes occupy the empty viewport.
		// A recent recovery can still need a separate notice.
		if !m.recoveryUntil.IsZero() && m.live {
			return v.Locale.T("logs.recovered"), theme.Info
		}
		return "", ""
	}
	if v.CoreState != "" {
		return v.CoreLabel + " · " + v.Locale.T("logs.ended"), theme.Muted
	}
	if key, color := m.feedNotice(); key != "" {
		return v.Locale.T(key), color
	}
	if m.paused {
		return v.Locale.T("logs.display_paused"), theme.Warning
	}
	if !m.live {
		return v.Locale.T("logs.opening"), theme.Muted
	}
	if m.holding {
		return v.Locale.T("logs.browsing"), theme.Info
	}
	return v.Locale.T("logs.capturing"), theme.Info
}

func (m *Model) View(v ViewOptions) layout.Block {
	width := max(1, v.Width)
	doc := m.documentAtWidth(width)
	b := m.prefix(v)
	height := v.Height
	status, color := m.Status(v)
	// Keep the input and external controls together before spending a row
	// on the footer. A tiny terminal still needs one row for log content.
	hasFooter := status != "" || m.canJumpToLatest()
	prefixLimit := logViewportRows(height, hasFooter) - 1
	if !v.ToolbarPinned {
		controlsRows := m.ToolbarRows(width, v.Controls)
		prefixLimit = max(prefixLimit, min(controlsRows, max(0, height-1)))
	}
	if len(b.Lines) > prefixLimit {
		b.ClipRows(width, 0, prefixLimit)
	}
	capacity := logViewportRows(height-len(b.Lines), hasFooter)
	var view viewport.Model
	if len(doc.lines) == 0 {
		options := m.EmptyState(v)
		button := v.Button(options.ActionID)
		button.Disabled = v.Disabled
		empty := widget.EmptyState(width, capacity, options, button)
		for _, target := range empty.Targets {
			target.Y += len(b.Lines)
			b.Targets = append(b.Targets, target)
		}
		view = logViewportContent(empty.Lines, width)
		view.SetHeight(capacity)
		view.SetYOffset(view.TotalLineCount())
	} else {
		view = m.viewportFor(doc, width, capacity)
	}
	b.Targets = append(b.Targets, layout.Region{ID: "logs.list", Y: len(b.Lines), W: width, H: capacity})
	b.Lines = append(b.Lines, strings.Split(view.View(), "\n")...)
	if hasFooter && len(b.Lines) < height {
		b.Append(m.footer(v, width, status, color))
	}
	return b
}

func (m *Model) footer(v ViewOptions, width int, status, color string) layout.Block {
	if !m.canJumpToLatest() {
		return layout.Block{Lines: []string{theme.Render(layout.Pad(status, width), color, theme.Background, false)}}
	}
	arrow := v.Icons.Glyph(widget.IconScrollDown)
	label := v.Locale.T("logs.latest") + " " + arrow
	o := v.Button("logs.latest")
	o.Kind, o.Disabled, o.Compact = widget.ButtonSecondary, v.Busy, width < 60
	if width < 34 {
		label, o.Kind = arrow, widget.ButtonIcon
	}
	if m.unread > 0 {
		if status != "" {
			status += " · "
		}
		status += v.Locale.T("logs.new_count", m.unread)
	}
	room := width - ansi.StringWidth(status) - 1
	button := layout.Crop(widget.ButtonWithin(room, label, o), width)
	buttonWidth := ansi.StringWidth(button)
	x := width - buttonWidth
	line := theme.Render(layout.Pad(status, max(0, x-1)), color, theme.Background, false)
	if x > 0 {
		line += theme.Render(" ", theme.Foreground, theme.Background, false)
	}
	b := layout.Block{Lines: []string{line + button}}
	if !o.Disabled {
		hit := layout.Region{ID: "logs.latest", X: x, W: buttonWidth, H: 1}
		if width < 34 {
			hit = hit.WithTooltip("tooltip.latestLogs")
		}
		b.Targets = []layout.Region{hit}
	}
	return b
}

func (m *Model) EmptyState(v ViewOptions) widget.EmptyStateOptions {
	entries, _ := m.displayEntries()
	idle := v.CoreIdle
	if len(entries) == 0 {
		if core := v.CoreEmpty; core.Title != "" {
			if core.ActionID != "snapshot.retry" {
				// Install and Start already belong to the log header. A
				// failed status read can still be retried from the body.
				core.ActionID, core.ActionLabel = "", ""
			}
			return core
		}
	}
	if _, err := m.matcher(); err != nil {
		return widget.EmptyStateOptions{Title: v.Locale.T("logs.invalid_regex"), Error: true,
			ActionID: "logs.reset-filters", ActionLabel: v.Locale.T("empty.clear_filters")}
	}
	if len(entries) > 0 && m.filterActive() {
		return widget.EmptyStateOptions{Title: v.Locale.T("logs.no_matches"), ActionID: "logs.reset-filters", ActionLabel: v.Locale.T("empty.clear_filters")}
	}
	if idle {
		return widget.EmptyStateOptions{Title: v.Locale.T("logs.core_idle")}
	}
	detail := m.failure(v)
	if m.reconnecting {
		return widget.EmptyStateOptions{Title: v.Locale.T("logs.reconnecting"), Detail: detail, Error: detail != ""}
	}
	if detail != "" {
		return widget.EmptyStateOptions{Title: v.Locale.T("empty.read_failed"), Detail: detail, Error: true}
	}
	if m.paused {
		return widget.EmptyStateOptions{Title: v.Locale.T("logs.display_paused")}
	}
	if !m.live {
		return widget.EmptyStateOptions{Title: v.Locale.T("logs.opening")}
	}
	return widget.EmptyStateOptions{Title: v.Locale.T("logs.waiting")}
}
