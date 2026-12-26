package connections

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// View ties the toolbar and its hints to the same visible list. Current is
// independently verified and remains live while Source is paused.
type View struct {
	ListView
	State            *Model
	Current          *controller.ConnectionSnapshot
	Shape            widget.Shape
	Monochrome, Idle bool
}

// Six digits cover even the smallest valid records in a full controller
// response. Reserve the same space for both views, including an empty search.
const (
	countDigits = 6
	RatioWidth  = 2*countDigits + len("/")
)

func (v View) Tabs() widget.Segmented {
	active := "--"
	if snapshot := v.Live; snapshot != nil {
		active = strconv.Itoa(len(snapshot.Connections))
	}
	closed := strconv.Itoa(len(v.Archive))
	control := widget.Segmented{
		Shape: v.Shape, MinCountWidth: countDigits,
		Items: []widget.Segment{
			{ID: "conn.active", Label: v.Locale.T("connections.tab_active"), Count: active},
			{ID: "conn.closed", Label: v.Locale.T("connections.tab_closed"), Count: closed},
		},
		Selected: "conn.active", PointerFocus: v.PointerFocus, Focused: v.Focus, Hovered: v.Hover, Disabled: v.Disabled,
		Dim: v.Dim, Plain: v.Monochrome,
	}
	if v.Closed {
		control.Selected = "conn.closed"
	}
	return control
}

func (v View) SearchBar(width int) (widget.SearchBar, bool) {
	control := v.Tabs()
	bar := widget.SearchBar{CountWidth: RatioWidth, Stacked: width < TableMinWidth}
	if !bar.Stacked {
		// Keep the full search field, the result count and both two-cell gaps.
		control.Reserve = widget.MaxInputWidth + bar.CountWidth + 4
	} else if !v.Idle || len(v.Archive) > 0 {
		bar.Functions = v.sortControl()
		control.Reserve = widget.SearchControlWidth(bar.Functions) + 2
	}
	var counted bool
	bar.Scope, counted = control.LayoutWithCount(width)
	if len(bar.Functions.Lines) > 0 {
		// Share the sort row only if the widest ratio fits. A live count
		// gaining a digit must not push the list under the pointer.
		room := width - widget.SearchControlWidth(bar.Functions)
		if room < widget.SearchControlWidth(bar.Scope) && room > bar.CountWidth {
			bar.CountWidth = 0
		}
	}
	return bar, counted
}

func (v View) TotalCount() (int, bool) {
	if v.Closed {
		return len(v.Archive), true
	}
	if snapshot := v.Live; snapshot != nil {
		return len(snapshot.Connections), true
	}
	return 0, false
}

func (v View) SearchCount(scopeHasTotal bool) string {
	total, available := v.TotalCount()
	if !available {
		return ""
	}
	if strings.TrimSpace(v.State.Search.Value()) == "" {
		if scopeHasTotal {
			return ""
		}
		return strconv.Itoa(total)
	}
	count := fmt.Sprintf("%d / %d", len(v.State.Rows(v.Source)), total)
	if len(count) > RatioWidth {
		return strings.ReplaceAll(count, " ", "")
	}
	return count
}

// Matching controls belong to the input; scope and sort remain outside its
// frame and move together above the search on narrow terminals.
func (v View) FilterBar(width int) layout.Block {
	bar, counted := v.SearchBar(width)
	fieldWidth, _ := bar.SearchGeometry(width)
	input := v.State.Search
	input.Placeholder = v.Locale.T("connections.search_placeholder")
	controls := v.ControlState
	search := controls.SearchField(input, "conn.search", "conn.clear", fieldWidth,
		v.State.Buttons(controls, "conn"), v.State.FilterInvalid())
	count := v.SearchCount(counted)
	if bar.CountWidth == 0 && count != "" {
		bar.Functions.Lines[0] = layout.Pair(bar.Functions.Lines[0], theme.Render(count, theme.Muted, theme.Background, false), width)
	}
	return bar.Render(search, width, count)
}

func (v View) Status() (string, string) {
	if v.State.Capture.Paused() && (v.Closed || v.Live != nil) {
		return v.Locale.T("connections.paused") + " " + v.ObservedAt.Local().Format("15:04:05"), theme.Warning
	}
	return "", theme.Muted
}

// Collapse only an idle, unfiltered editor. Tab can still move from an open
// editor through all three matching options even when the query is empty.
func (v View) compactSearch(width int) bool {
	if width >= 44 || v.State.Editing || v.State.Search.Value() != "" || v.State.MatchOptions != (widget.MatchOptions{}) {
		return false
	}
	switch v.Focus {
	case "conn.search", "conn.case", "conn.word", "conn.regex":
		return false
	}
	return true
}

func (v View) compactToolbar(width int) layout.Block {
	bar, counted := v.Tabs().LayoutWithCount(width)
	if !counted {
		if total := v.SearchCount(false); total != "" && len(total) <= width {
			bar.Lines = append(bar.Lines, theme.Render(total, theme.Muted, theme.Background, false))
		}
	}
	search := v.ControlState.CompactSearch("conn.search", v.Locale.T("navigation.connections.search"))
	if !v.Idle || len(v.Archive) > 0 {
		sort := v.sortControl()
		if widget.SearchControlWidth(sort)+widget.SearchControlWidth(search) <= width {
			search = widget.Join(0, sort, search)
		} else {
			bar.Append(sort)
		}
	}
	bar.Append(search)
	return bar
}

func (v View) sortControl() layout.Block {
	o := v.ControlState.Button("conn.sort")
	o.Kind, o.Selectable = widget.ButtonText, true
	o.Disabled = v.Disabled || !v.CanSort
	o.Compact, o.AlignLeft = true, true
	o.Width = SortLabelWidth(v.Locale)
	value := widget.Button(v.Order.Label(v.Reversed, v.Locale, v.Icons), o)
	b := layout.Block{Lines: []string{value}}
	if !o.Disabled {
		b.Targets = []layout.Region{{ID: "conn.sort", W: ansi.StringWidth(value), H: 1}}
	}
	return b
}

func (v View) ToolbarRows(width int) int {
	var rows int
	if v.compactSearch(width) {
		rows = len(v.compactToolbar(width).Lines)
	} else {
		bar, _ := v.SearchBar(width)
		rows = bar.Rows(width) + 1
	}
	if status, _ := v.Status(); status != "" {
		rows++
	}
	return rows
}

func (v View) SearchWidth(width int) int {
	bar, _ := v.SearchBar(width)
	return bar.InputWidth(width)
}

func (v View) Toolbar(width, rows int) layout.Block {
	compact := v.compactSearch(width)
	var b layout.Block
	if compact {
		b = v.compactToolbar(width)
	} else {
		b = v.FilterBar(width)
	}
	status, color := v.Status()
	if status != "" {
		b.Lines = append(b.Lines, theme.Render(layout.Crop(status, width), color, theme.Background, false))
	}
	if width >= TableMinWidth {
		b.Append(v.ListView.Table(nil, width))
	} else if !compact {
		b.Lines = append(b.Lines, theme.Render(strings.Repeat("─", width), theme.Divider, theme.Background, false))
	}
	b.ClipRows(width, 0, rows)
	return b
}
