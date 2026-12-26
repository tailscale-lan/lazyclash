package rules

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// View carries the shell state for one frame. The shell owns global focus and
// viewport position, while the model owns the query, selection and expansion.
type View struct {
	*Model
	Locale                   i18n.Localizer
	Controls                 widget.ControlState
	Width, Height, FixedRows int
	Idle, Busy, Quitting     bool
	CoreEmpty                widget.EmptyStateOptions
	HasCoreEmpty             bool
	CanOpenProxy             func(string) bool
}

func (m View) FilterButtons() layout.Block {
	return m.MatchOptions.Buttons(m.Controls, "rules")
}

func (m View) SearchWidth(width int) int {
	return m.SearchBar().InputWidth(width)
}

func (m View) SearchBar() widget.SearchBar {
	var bar widget.SearchBar
	if m.ready(m.Idle) {
		bar.CountWidth = widget.SearchCountWidth(len(m.Snapshot.Rules))
	}
	return bar
}

func (m View) CountLabel() string {
	if !m.ready(m.Idle) {
		return ""
	}
	total := len(m.Snapshot.Rules)
	if strings.TrimSpace(m.Search.Value()) == "" {
		return m.Locale.T("rules.count", total)
	}
	return m.Locale.T("rules.filtered_count", len(m.List(m.Idle).Rows), total)
}

func (m View) compactSearch(width int) bool {
	return width >= 32 && width < 44 && !m.Editing && m.Search.Value() == ""
}

func (m View) Toolbar(width, rows int) layout.Block {
	if m.compactSearch(width) {
		search := m.Controls.CompactSearch("rules.search", m.Locale.T("rules.search_compact"))
		count := layout.Block{Lines: []string{theme.Render(m.CountLabel(), theme.Muted, theme.Background, false)}}
		bar := widget.Join(2, search, m.FilterButtons(), count)
		if m.Busy {
			bar.Targets = nil
		}
		bar.ClipRows(width, 0, rows)
		return bar
	}
	invalid := m.List(m.Idle).MatchErr != nil
	bar := m.SearchBar()
	fieldWidth, _ := bar.SearchGeometry(width)
	input := m.Search
	input.Placeholder = m.Locale.T("rules.search_placeholder")
	search := m.Controls.SearchField(input, "rules.search", "rules.clear", fieldWidth, m.FilterButtons(), invalid)
	b := bar.Render(search, width, m.CountLabel())
	if m.Busy {
		b.Targets = nil
	}
	b.ClipRows(width, 0, rows)
	return b
}

func (m View) Targets(width int) []layout.Region {
	return m.Window(width, 0, 0).Targets
}

// Between the smallest layout and the fixed table, each rule may use one
// or two lines. Cache cumulative heights alongside the current search result.
// Expansion is applied separately so changing focus never rebuilds the index.
type compactRuleRows struct {
	width   int
	locale  i18n.Localizer // Empty conditions have localized display names.
	offsets []int
}

const minInlineRuleWidth = 28

func ruleIndent(numberWidth int) int { return 2 + numberWidth + 2 }

func (m View) inlineRule(r controller.Rule, width, numberWidth int) bool {
	// Allow a space after the condition, " → " and the right margin.
	return width >= minInlineRuleWidth && r.Proxy != "" && (r.Extra == nil || !r.Extra.Disabled) &&
		ansi.StringWidth(m.rulePayload(r))+ansi.StringWidth(r.Type)+ansi.StringWidth(r.Proxy)+ruleIndent(numberWidth)+5 <= width
}

type rulesRowLayout struct {
	width, prefix, rowHeight, count int
	expanded, extraHeight           int
	offsets                         []int
}

func (m View) rulesRowLayout(width, prefix int, list *List) rulesRowLayout {
	layout := rulesRowLayout{width: width, prefix: prefix, rowHeight: 2, count: len(list.Rows), expanded: -1}
	if _, table := TableColumns(width, list.NumberWidth); table {
		layout.rowHeight = 1
	} else if width >= minInlineRuleWidth {
		if m.compact.width != width || m.compact.locale != m.Locale {
			offsets := make([]int, len(list.Rows)+1)
			for i, rule := range list.Rows {
				offsets[i+1] = offsets[i] + 2
				if m.inlineRule(rule, width, list.NumberWidth) {
					offsets[i+1]--
				}
			}
			m.compact = compactRuleRows{width: width, locale: m.Locale, offsets: offsets}
		}
		layout.offsets = m.compact.offsets
	}
	if index, ok := list.Position(m.Expanded); ok {
		height := layout.top(index+1) - layout.top(index)
		layout.expanded = index
		layout.extraHeight = m.RowHeight(list.Rows[index], width, list.NumberWidth) - height
	}
	return layout
}

func (l rulesRowLayout) top(index int) int {
	row := index * l.rowHeight
	if l.offsets != nil {
		row = l.offsets[index]
	}
	if l.expanded >= 0 && index > l.expanded {
		row += l.extraHeight
	}
	return l.prefix + row
}

func (l rulesRowLayout) target(rule controller.Rule, index int) layout.Region {
	row := l.top(index)
	return layout.Region{ID: ID(rule), Y: row, W: l.width, H: l.top(index+1) - row}
}

func (l rulesRowLayout) positionAt(y int) int {
	return sort.Search(l.count, func(i int) bool { return l.top(i+1) > y })
}

func (m View) rulesBodyLeading(width int, list *List) layout.Block {
	var body layout.Block
	// Very short terminals fold the fixed toolbar into the scrollable body.
	if m.FixedRows == 0 {
		body = m.Toolbar(width, m.ToolbarRows(width))
	}
	if len(list.Rows) == 0 {
		state := m.EmptyState()
		available := max(1, m.Height-len(body.Lines))
		if state.Error && state.ActionID == "rules.empty.clear" {
			// Both the error and its action must fit in the scrollable body.
			available = max(2, available)
		}
		body.Append(m.empty(width, available, state))
		return body
	}
	// Keep usable rules and their diagnostic together after a refresh failure.
	detail := ""
	if m.Err != nil {
		detail = layout.Clean(m.Locale.Error(m.Err))
	} else if m.Snapshot.Error != "" {
		detail = m.Locale.Diagnostic(m.Snapshot.Error, m.Snapshot.Diagnostic)
	}
	if detail != "" {
		diagnostic := theme.Render(layout.Clean(detail), theme.Error, theme.Background, false)
		body.Lines = append(body.Lines, strings.Split(layout.Wrap(diagnostic, max(1, width)), "\n")...)
	}
	return body
}

// A window includes only the rows it paints. Zero requests the complete
// logical geometry for keyboard focus, and a negative height exports all rows.
func (m View) Window(width, start, height int) frame.Body {
	list := m.List(m.Idle)
	leading := m.rulesBodyLeading(width, list)
	prefix := len(leading.Lines)
	body := frame.Body{Block: leading, Total: prefix}
	if len(list.Rows) == 0 {
		return body
	}
	rows := m.rulesRowLayout(width, prefix, list)
	body.Total = rows.top(len(list.Rows))
	if height < 0 {
		start, height = 0, body.Total
	} else {
		start = max(0, min(start, max(0, body.Total-height)))
	}
	end := min(body.Total, start+height)
	body.Start = start
	first, last := min(prefix, start), min(prefix, end)
	body.Lines = leading.Lines[first:last:last]
	if height == 0 {
		for index, rule := range list.Rows {
			body.Targets = append(body.Targets, rows.target(rule, index))
		}
		return body
	}

	var links []layout.Region
	for index := rows.positionAt(start); index < len(list.Rows); index++ {
		rule := list.Rows[index]
		target := rows.target(rule, index)
		if target.Y >= end {
			break
		}
		body.Targets = append(body.Targets, target)
		block := m.ruleRowBlock(rule, width, list.NumberWidth, rows.expanded == index)
		block.ClipRows(width, start-target.Y, end-target.Y)
		body.Lines = append(body.Lines, block.Lines...)
		for _, link := range block.Targets {
			link.Y += target.Y
			links = append(links, link)
		}
	}
	// Links take precedence over the containing row for mouse hits.
	body.Targets = append(links, body.Targets...)
	return body
}

func (m View) EmptyState() widget.EmptyStateOptions {
	// Snapshot errors take priority over search, including a ready snapshot
	// whose refresh failed before it returned any rows.
	detail := ""
	if m.Err != nil {
		detail = layout.Clean(m.Locale.Error(m.Err))
	} else if m.Snapshot.Error != "" {
		detail = m.Locale.Diagnostic(m.Snapshot.Error, m.Snapshot.Diagnostic)
	}
	// A confirmed stop invalidates the previous list, but keep a newer
	// failed rules read visible until it is successfully retried.
	if m.HasCoreEmpty && !(m.Idle && detail != "") {
		return m.CoreEmpty
	}
	if detail != "" {
		return widget.EmptyStateOptions{Title: m.Locale.T("empty.rules.failed"), Detail: detail, Error: true,
			ActionID: "rules.retry", ActionLabel: m.Locale.T("rules.retry_label"), ActionKind: widget.ButtonPrimary, InlineAction: true}
	}
	if m.Idle {
		switch m.Snapshot.State {
		case "", "ready", "uninstalled", "stopped":
			return widget.EmptyStateOptions{Title: m.Locale.T("rules.core_idle")}
		}
	}
	if !m.Received {
		return widget.EmptyStateOptions{Title: m.Locale.T("rules.loading"), Detail: m.Locale.T("rules.description")}
	}
	if m.Snapshot.State != "ready" {
		title := m.status()
		if m.Snapshot.State == "unavailable" {
			title = m.Locale.T("empty.rules.failed")
		}
		return widget.EmptyStateOptions{Title: title, Error: true,
			ActionID: "rules.retry", ActionLabel: m.Locale.T("rules.retry_label"), ActionKind: widget.ButtonPrimary, InlineAction: true}
	}
	if m.List(m.Idle).MatchErr != nil {
		return widget.EmptyStateOptions{Title: m.Locale.T("rules.invalid_regex"), Detail: m.Locale.T("empty.rules.invalid_search"), Error: true,
			ActionID: "rules.empty.clear", ActionLabel: m.Locale.T("empty.rules.clear_search")}
	}
	if len(m.Snapshot.Rules) > 0 && strings.TrimSpace(m.Search.Value()) != "" {
		return widget.EmptyStateOptions{Title: m.Locale.T("rules.no_matches")}
	}
	return widget.EmptyStateOptions{Title: m.Locale.T("rules.empty")}
}

// Compare the focused row's rendered text so expansion follows actual clipping,
// including narrow metadata, full-width characters, and optional entry counts.
func (m View) CanExpand(r controller.Rule) bool {
	width, numberWidth := m.Width, m.List(m.Idle).NumberWidth
	collapsed := ansi.Strip(strings.Join(m.ruleRowBlock(r, width, numberWidth, false).Lines, "\n"))
	expanded := ansi.Strip(strings.Join(m.ruleRowBlock(r, width, numberWidth, true).Lines, "\n"))
	return collapsed != expanded
}

func (m View) RowLines(r controller.Rule, width, numberWidth int) []string {
	expanded := m.Expanded != "" && m.Expanded == Identity(r)
	return m.ruleRowBlock(r, width, numberWidth, expanded).Lines
}

// Bubbles textinput owns editing and horizontal scrolling. The dashboard owns
// list scrolling; a small row renderer preserves its shared keyboard/mouse model
// and the core's order without introducing a second list viewport.
func (m View) ruleRowBlock(r controller.Rule, width, numberWidth int, expanded bool) layout.Block {
	index := strconv.Itoa(r.Index)
	id := "rule." + index
	surface, marker := theme.Background, "  "
	if m.Controls.KeyboardFocus() == id {
		marker = widget.IconFocus + " "
		surface = theme.Panel
	}
	if m.Controls.Hover == id {
		surface = theme.HoverBackground
	}
	number := fmt.Sprintf("%*d  ", numberWidth, r.Index+1)
	first := theme.Render(marker, theme.Focus, surface, false) + theme.Render(number, theme.Muted, surface, false)
	var block layout.Block
	if columns, ok := TableColumns(width, numberWidth); ok {
		block = m.ruleTableRows(r, width, numberWidth, columns, surface, first, expanded)
	} else {
		block = m.ruleFlexibleRows(r, width, numberWidth, surface, first, expanded)
	}
	if expanded && r.Size >= 0 {
		indent := ruleIndent(numberWidth)
		count := layout.Wrap(m.Locale.T("rules.entries", r.Size), max(1, width-indent-1))
		for _, line := range strings.Split(count, "\n") {
			block.Lines = append(block.Lines, theme.Render(layout.Pad(strings.Repeat(" ", indent)+line, width), theme.Muted, surface, false))
		}
	}
	return block
}

func (m View) ruleFlexibleRows(r controller.Rule, width, numberWidth int, surface, first string, expanded bool) layout.Block {
	indent := ruleIndent(numberWidth)
	available := max(1, width-indent-1)
	payload, proxy, primaryColor := m.ruleContent(r)
	ruleType := layout.Clean(r.Type)
	if m.inlineRule(r, width, numberWidth) {
		prefix := first + theme.Render(payload+" ", primaryColor, surface, false) + theme.Render(ruleType+" → ", theme.Muted, surface, false)
		block := m.ruleProxyBlock(r, proxy, prefix, width, false, surface)
		block.Lines[0] = theme.Render(layout.Pad(block.Lines[0], width), theme.Foreground, surface, false)
		return block
	}
	payloadLines := []string{layout.Crop(payload, available)}
	if expanded {
		payloadLines = strings.Split(layout.Wrap(payload, available), "\n")
	}
	// Put the target before a wrapped condition so expanding a very
	// long rule cannot push the destination below the viewport.
	metaFirst := len(payloadLines) > 1
	var rows []string
	for i, line := range payloadLines {
		gutter := strings.Repeat(" ", indent)
		if i == 0 && !metaFirst {
			gutter = first
		}
		rows = append(rows, theme.Render(layout.Pad(gutter+theme.Render(line, primaryColor, surface, false), width), theme.Foreground, surface, false))
	}
	metaWidth := available
	if !expanded && r.Extra != nil && r.Extra.Disabled {
		metaWidth -= ansi.StringWidth(m.Locale.T("rules.disabled_suffix"))
	}
	typeWidth := ruleTypeColumnWidth(proxy, metaWidth)
	if expanded {
		typeWidth = max(typeWidth, ansi.StringWidth(ruleType))
	}
	meta := m.ruleProxyBlock(r, proxy, theme.Render(layout.Pad(ruleType, typeWidth)+" → ", theme.Muted, surface, false), available, expanded, surface)
	for i, line := range meta.Lines {
		gutter := strings.Repeat(" ", indent)
		if i == 0 && metaFirst {
			gutter = first
		}
		meta.Lines[i] = theme.Render(layout.Pad(gutter+line, width), theme.Foreground, surface, false)
	}
	for i := range meta.Targets {
		meta.Targets[i].X += indent
	}
	block := layout.Block{Lines: rows}
	if metaFirst {
		meta.Append(block)
		return meta
	}
	block.Append(meta)
	return block
}

func (m View) RowHeight(r controller.Rule, width, numberWidth int) int {
	if m.Expanded != "" && m.Expanded == Identity(r) {
		return len(m.RowLines(r, width, numberWidth))
	}
	if _, table := TableColumns(width, numberWidth); table || m.inlineRule(r, width, numberWidth) {
		return 1
	}
	return 2
}

// Keep the payload flexible while aligning rule types and targets across rows.
// Shorter widths use flexible rows instead of truncating each column.
func TableColumns(width, numberWidth int) ([3]int, bool) {
	available := width - ruleIndent(numberWidth) - 1
	proxy := min(24, max(16, available/4))
	columns := [3]int{available - 20 - proxy - 5, 20, proxy}
	return columns, width >= 80 && columns[0] >= 20
}

func (m View) rulePayload(r controller.Rule) string {
	if r.Payload != "" {
		return r.Payload
	}
	if strings.EqualFold(r.Type, "Match") {
		return m.Locale.T("rules.match_all")
	}
	return m.Locale.T("rules.empty_payload")
}

func (m View) ruleContent(r controller.Rule) (payload, proxy, payloadColor string) {
	payload = layout.Clean(m.rulePayload(r))
	proxy = layout.Clean(r.Proxy)
	if proxy == "" {
		proxy = "--"
	}
	payloadColor = theme.Foreground
	if r.Extra != nil && r.Extra.Disabled {
		payloadColor = theme.Muted
	}
	return payload, proxy, payloadColor
}

func (m View) ruleTableRows(r controller.Rule, width, numberWidth int, columns [3]int, surface, first string, expanded bool) layout.Block {
	payload, proxy, payloadColor := m.ruleContent(r)
	target := m.ruleProxyBlock(r, proxy, "", columns[2], expanded, surface)
	values := []string{theme.Render(payload, payloadColor, surface, false), theme.Render(layout.Clean(r.Type), theme.Muted, surface, false)}
	cells := [3][]string{nil, nil, target.Lines}
	height := len(target.Lines)
	for i, value := range values {
		cells[i] = []string{layout.Crop(value, columns[i])}
		if expanded {
			cells[i] = strings.Split(layout.Wrap(value, columns[i]), "\n")
		}
		height = max(height, len(cells[i]))
	}
	indent := ruleIndent(numberWidth)
	rows := make([]string, 0, height+1)
	for row := range height {
		line := first
		if row > 0 {
			line = theme.Render(strings.Repeat(" ", indent), theme.Muted, surface, false)
		}
		for i, column := range cells {
			value := ""
			if row < len(column) {
				value = column[row]
			}
			line += layout.Pad(value, columns[i])
			if i == 0 {
				line += "  "
			} else if i == 1 {
				separator := "   "
				if row == 0 {
					separator = " → "
				}
				line += theme.Render(separator, theme.Muted, surface, false)
			}
		}
		rows = append(rows, theme.Render(layout.Pad(line, width), theme.Foreground, surface, false))
	}
	for i := range target.Targets {
		target.Targets[i].X += indent + columns[0] + 2 + columns[1] + 3
	}
	return layout.Block{Lines: rows, Targets: target.Targets}
}

// The target name owns its painted cells. Keeping it separate from the type,
// arrow and badge also gives each wrapped fragment its own mouse region.
func (m View) ruleProxyBlock(r controller.Rule, label, prefix string, width int, expanded bool, surface string) layout.Block {
	color := theme.Accent
	switch strings.ToUpper(r.Proxy) {
	case "DIRECT":
		color = theme.Success
	case "REJECT", "REJECT-DROP":
		color = theme.Error
	}
	badge := ""
	if r.Extra != nil && r.Extra.Disabled {
		badge = m.Locale.T("rules.disabled_suffix")
	}
	block := layout.Block{}
	labelWidth := width - ansi.StringWidth(prefix)
	var labels []string
	if expanded {
		if prefix != "" && labelWidth < min(2, ansi.StringWidth(label)) {
			block.Lines = strings.Split(layout.Wrap(prefix, width), "\n")
			prefix, labelWidth = "", width
		}
		labels = strings.Split(ansi.Hardwrap(label, labelWidth, true), "\n")
		for i := range labels {
			labels[i] = layout.Crop(labels[i], labelWidth)
		}
	} else {
		// Reserve space for the disabled marker before clipping the label.
		room := max(0, width-ansi.StringWidth(badge))
		prefix = layout.Crop(prefix, room)
		labels = []string{layout.Crop(label, room-ansi.StringWidth(prefix))}
	}
	x := ansi.StringWidth(prefix)
	linked := m.CanOpenProxy != nil && m.CanOpenProxy(r.Proxy)
	action := ProxyActionPrefix + strconv.Itoa(r.Index)
	for i, line := range labels {
		if i > 0 {
			prefix = strings.Repeat(" ", x)
		}
		if cells := ansi.StringWidth(line); linked && cells > 0 {
			block.Targets = append(block.Targets, layout.Region{ID: action, X: x, Y: len(block.Lines), W: cells, H: 1})
			if m.Controls.Hover == action {
				line = ansi.NewStyle().Underline(true).Styled(line)
			}
		}
		block.Lines = append(block.Lines, prefix+theme.Render(line, color, surface, false))
	}
	last := len(block.Lines) - 1
	remaining := width - ansi.StringWidth(block.Lines[last])
	if expanded && ansi.StringWidth(badge) > remaining {
		block.Lines = append(block.Lines, strings.Split(layout.Wrap(theme.Render(strings.TrimSpace(badge), theme.Warning, surface, false), width), "\n")...)
	} else {
		block.Lines[last] += theme.Render(layout.Crop(badge, remaining), theme.Warning, surface, false)
	}
	return block
}

func ruleTypeColumnWidth(proxy string, available int) int {
	proxyWidth := min(ansi.StringWidth(proxy), max(1, available/2))
	return min(20, max(1, available-proxyWidth-3))
}

func (m View) ToolbarRows(width int) int {
	if m.compactSearch(width) {
		return 1
	}
	return m.SearchBar().Rows(width)
}

func (m View) empty(width, height int, state widget.EmptyStateOptions) layout.Block {
	state.Disabled = state.Disabled || m.Quitting
	action := m.Controls.Button(state.ActionID)
	action.Kind, action.Surface, action.Disabled = widget.ButtonSecondary, state.Surface, m.Busy
	return widget.EmptyState(width, height, state, action)
}

func (m View) FocusValid() bool {
	list := m.List(m.Idle)
	if strings.HasPrefix(m.Controls.Focus, "rule.") {
		_, found := list.Positions[m.Controls.Focus]
		return found
	}
	leading := m.rulesBodyLeading(m.Width, list)
	fixed := m.Toolbar(m.Width, m.FixedRows)
	if _, ok := layout.Find(leading.Targets, m.Controls.Focus); ok {
		return true
	}
	_, ok := layout.Find(fixed.Targets, m.Controls.Focus)
	return ok
}

// Target resolves one row from its stable identity without building all
// the keyboard targets of a long rules list.
func (m View) Target(id string) (layout.Region, bool) {
	list := m.List(m.Idle)
	leading := m.rulesBodyLeading(m.Width, list)
	if index, ok := list.Positions[id]; ok {
		rows := m.rulesRowLayout(m.Width, len(leading.Lines), list)
		return rows.target(list.Rows[index], index), true
	}
	return layout.Find(leading.Targets, id)
}

func (m View) SelectedRegion() (layout.Region, bool) {
	list := m.List(m.Idle)
	index, found := list.Position(m.Selected)
	if !found {
		return layout.Region{}, false
	}
	leading := m.rulesBodyLeading(m.Width, list)
	rows := m.rulesRowLayout(m.Width, len(leading.Lines), list)
	hit := rows.target(list.Rows[index], index)
	hit.H = min(hit.H, max(1, m.Height))
	return hit, true
}

func (m View) status() string {
	if !m.Received {
		return m.Locale.T("rules.loading")
	}
	switch m.Snapshot.State {
	case "ready":
		return m.Locale.T("rules.loaded")
	case "uninstalled":
		return m.Locale.T("runtime.status.not_installed")
	case "stopped":
		return m.Locale.T("runtime.status.stopped")
	case "unsupported":
		return m.Locale.T("rules.unsupported")
	default:
		return m.Locale.T("rules.unavailable")
	}
}
