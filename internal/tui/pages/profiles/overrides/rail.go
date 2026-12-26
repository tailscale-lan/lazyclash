package overrides

import (
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	BackID        = "customization.back"
	PreviewPrefix = "customization.preview."
	RailPrefix    = "customization.rail."
	RailPreview   = "customization.rail-preview"
)

const (
	GlobalItem = iota
	ProfileItem
	RulesItem
	ProxiesItem
	GroupsItem
)

const (
	previewItem = -1 - iota
	profileHeading
	globalDivider
)

// Keep display, hit testing and keyboard navigation in the same order.
// Headings and separators are not focus targets.
var railRows = [...]int{
	previewItem, profileHeading, ProfileItem,
	RulesItem, ProxiesItem, GroupsItem,
	globalDivider, GlobalItem,
}

func RailID(home bool, row int) string {
	switch row {
	case previewItem:
		if home {
			return RailPreview
		}
		return BackID
	case profileHeading, globalDivider:
		return ""
	default:
		if home {
			return RowID(row)
		}
		return RailPrefix + strconv.Itoa(row)
	}
}

var PreviewTabs = [...]string{"source", "effective", "diff", "diagnostics"}

// Use the same concise type in the rail, a narrow detail, and the expanded
// document. The editor's action title remains separate.
func incrementalTitle(kind string) string {
	if kind == "groups" {
		return "workspace.proxy_groups"
	}
	return kind
}

var railPages = [...]string{GlobalPage, "profile", "rules", "proxies", "groups"}

func (w *Workspace) RailIDs(wide bool) []string {
	if !w.RailVisible(wide) {
		return nil
	}
	ids := make([]string, 0, len(railPages)+1)
	for _, row := range railRows {
		if id := RailID(w.Page.Name == "hub", row); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func (w *Workspace) SyncRailFocus() {
	if index, ok := RowIndex(w.Page.Focus); ok {
		w.Page.Selected = index
	}
}

// SelectRail keeps a single list parent while navigating between siblings.
func (w *Workspace) SelectRail(index int, wide, follow bool) bool {
	if w.Draft.Token == "" || index <= GlobalItem || index >= len(railPages) || w.Page.Name != "hub" && w.Depth() != 1 {
		return false
	}
	changed := w.selectDetail(index, railPages[index], RowID(index), BackID)
	if wide && (follow || w.IncrementalPreview()) {
		w.Page.Focus = RailID(false, index)
	}
	return changed
}

// MoveRail navigates the preview tabs or the active list. Wide layouts
// reveal local panes immediately. Global edits always need activation.
func (w *Workspace) MoveRail(key string, wide bool) bool {
	delta := 0
	switch key {
	case "up", "k", "left", "h":
		delta = -1
	case "down", "j", "right", "l":
		delta = 1
	case "home":
		delta = -len(railRows)
	case "end":
		delta = len(railRows)
	default:
		return false
	}
	if tab, ok := strings.CutPrefix(w.Page.Focus, PreviewPrefix); ok {
		i := max(0, slices.Index(PreviewTabs[:], tab))
		w.Page.Focus = PreviewPrefix + PreviewTabs[min(max(0, i+delta), len(PreviewTabs)-1)]
		return true
	}
	ids := w.RailIDs(wide)
	i := slices.Index(ids, w.Page.Focus)
	if i < 0 {
		return false
	}
	next := min(max(0, i+delta), len(ids)-1)
	if wide && i != next && next != len(ids)-1 {
		if next > 0 {
			// The preview is followed by the four local panes, in page order.
			w.SelectRail(next, true, true)
			return true
		}
		w.Back()
		w.Page.Focus = RailPreview
		return true
	}
	w.Page.Focus = ids[next]
	if w.Page.Name == "hub" {
		w.SyncRailFocus()
	}
	return true
}

func (v View) railLabel(index int, bg string, width int) string {
	label, note := "", ""
	fits := func(left, right string) bool { return ansi.StringWidth(left)+ansi.StringWidth(right)+1 <= width }
	switch index {
	case previewItem:
		label = v.Locale.T("customization.workspace.preview")
		if n := v.diagnosticCount(); n > 0 {
			if badge := strconv.Itoa(n); fits(label, badge) {
				note = theme.Render(badge, theme.Warning, bg, false)
			}
		}
	case GlobalItem, ProfileItem:
		global := index == GlobalItem
		_, present, enabled := v.Override(global)
		text := v.localStatus(present, enabled)
		if global {
			label = v.Locale.T("customization.global_menu")
			if present {
				text = v.OverrideStatus(true, enabled)
			}
			if !fits(label, text) {
				label = v.Locale.T("customization.scope.global")
			}
		} else {
			label = v.Locale.T("customization.workspace.profile_yaml")
			if !fits(label, text) {
				label = "YAML"
			}
		}
		ink := theme.Muted
		if enabled {
			ink = theme.Success
		}
		note = theme.Render(layout.Crop(text, max(0, width)), ink, bg, false)
	default:
		label = v.Locale.T("customization." + incrementalTitle(railPages[index]))
		note = v.OperationNote(v.Saved.Counts[index-RulesItem], label, bg, width)
	}
	return layout.Pair(label, note, width)
}

func (v View) OverrideStatus(present, enabled bool) string {
	if !present {
		return v.Locale.T("customization.absent")
	}
	if enabled {
		return v.Locale.T("customization.enabled")
	}
	return v.Locale.T("customization.disabled")
}

func (v View) localStatus(present, enabled bool) string {
	if !present {
		return v.Locale.T("customization.workspace.unset")
	}
	if !enabled {
		return v.Locale.T("customization.disabled")
	}
	return v.Locale.T("customization.workspace.configured")
}

func (v View) Rail(width, height int) layout.Block {
	c := v.Workspace
	if !c.RailVisible(v.Wide) || height < 1 {
		return layout.Block{}
	}
	rows := modal.Rows{Icons: v.Icons, Hover: v.Hover, Plain: v.Plain, Inactive: v.Disabled}
	home := c.Page.Name == "hub"
	// Only spread the list if every item, heading and both outer edges fit.
	// The scroll offset always counts entries, never decorative spacers.
	spaced := height >= 2*len(railRows)+1
	var rail layout.Block
	var highlights []widget.RowArea
	tile := func(index int) {
		id := RailID(home, index)
		selected := c.AggregatePreview(v.Wide)
		if index != previewItem {
			action := railPages[index]
			selected = c.Page.Name == action || c.PreviewKind() == action
		}
		focus := v.KeyboardFocus()
		bg, icon := rows.Surface(id, focus), " "
		if selected {
			bg = theme.ModalRowSelected
		}
		if focus == id {
			icon = widget.IconFocus
		} else if selected && v.Plain {
			icon = "*"
		}
		marker := theme.Render(icon, theme.Focus, bg, false)
		indent := 0
		if index >= ProfileItem && width >= 30 {
			indent = 2
		}
		var detail string
		if index == GlobalItem {
			detail = v.Icons.Slot(widget.IconDetail)
		}
		titleWidth := width - 4 - indent - ansi.StringWidth(detail)
		body := " " + marker + strings.Repeat(" ", 1+indent) + v.railLabel(index, bg, titleWidth)
		if detail != "" {
			body += " " + theme.Render(detail, theme.Muted, bg, false)
		}
		hit := layout.Region{ID: id, Y: len(rail.Lines), W: width, H: 1}
		rail.Lines = append(rail.Lines, theme.Render(layout.Pad(body, width), theme.Foreground, bg, false))
		if spaced && !v.Plain && bg != theme.ModalBackground {
			highlights = append(highlights, widget.RowArea{Region: hit, Surface: bg})
		}
		if !v.Disabled {
			rail.Targets = append(rail.Targets, hit)
		}
	}
	for i, item := range railRows {
		if id := RailID(home, item); id != "" && id == c.Page.Focus {
			c.railTop = min(max(c.railTop, i-height+1), i)
			break
		}
	}
	c.railTop = min(max(0, c.railTop), max(0, len(railRows)-height))
	if spaced {
		rail.Blank()
	}
	for _, item := range railRows[c.railTop:min(len(railRows), c.railTop+height)] {
		switch item {
		case profileHeading:
			heading := layout.Crop("   "+v.Locale.T("customization.scope.profile"), width)
			text := lipgloss.NewStyle().Bold(true).Render(heading)
			rail.Lines = append(rail.Lines, theme.Render(text, theme.Accent, theme.ModalBackground, false))
		case globalDivider:
			rail.Lines = append(rail.Lines, theme.Render("  "+strings.Repeat("─", max(0, width-4)), theme.Divider, theme.ModalBackground, false))
		default:
			tile(item)
		}
		if spaced {
			rail.Blank()
		}
	}
	widget.ExtendHighlights(rail.Lines, highlights, theme.ModalBackground)
	return rail
}

// The entire note fits or none of it does. Numeric signs keep the meaning
// visible without color, and the marks share the row's ordinary background.
func (v View) OperationNote(count Count, label, background string, width int) string {
	available := width - ansi.StringWidth(label) - 1
	if count.Unavailable {
		text := v.Locale.T("customization.workspace.count_unavailable")
		if available < 1 {
			return ""
		}
		if ansi.StringWidth(text) > available {
			text = "!"
		}
		return theme.Render(text, theme.Muted, background, false)
	}
	var parts []string
	if count.Added != 0 {
		parts = append(parts, theme.Render("+"+strconv.Itoa(count.Added), theme.Success, background, false))
	}
	if count.Removed != 0 {
		parts = append(parts, theme.Render("−"+strconv.Itoa(count.Removed), theme.Error, background, false))
	}
	note := strings.Join(parts, " ")
	if ansi.StringWidth(note) > available {
		return ""
	}
	return note
}
