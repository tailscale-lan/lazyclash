package connections

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
)

func (v View) Hints(width int) shortcuts.Hints {
	tr := v.Locale.T
	if v.State.Editing {
		return shortcuts.Legend(tr("navigation.connections.searching"))
	}
	if v.State.Confirming {
		action := "cancel"
		if v.Focus == "conn.confirm" {
			action = "confirm"
		}
		return shortcuts.Legend(tr("navigation.connections.confirming", tr("navigation.connections.action."+action)))
	}
	if v.Focus == "conn.close-all" {
		if !v.Disabled && v.State.CanCloseAll(v.Current) {
			return shortcuts.Legend(tr("connections.close_all_hint"))
		}
		return shortcuts.Legend(tr("navigation.connections.controls"))
	}
	if v.Detail != nil {
		var parts shortcuts.Hints
		if v.Focus == "conn.back" {
			parts.Add(shortcuts.Activate, tr("navigation.connections.action.back"))
		} else if v.Focus == "conn.close" && !v.Disabled && v.State.CanCloseDetail(v.Current) {
			parts.Add(shortcuts.Activate, tr("navigation.connections.action.close"))
		}
		parts.Group(tr("navigation.connections.detail"))
		return parts
	}
	var parts shortcuts.Hints
	action := ""
	switch v.Focus {
	case "conn.retry":
		parts.Group(tr("empty.connections.retry_hint"))
	case "conn.search":
		action = "search"
	case "conn.clear":
		action = "clear"
	case "conn.reset-filter":
		parts.Group(tr("empty.clear_filters_hint"))
	case "conn.case", "conn.word", "conn.regex":
		action = strings.TrimPrefix(v.Focus, "conn.")
	case "conn.active":
		action = "active"
	case "conn.closed":
		action = "closed"
	case "conn.clear-history":
		if !v.Disabled && v.State.CanClearHistory() {
			return shortcuts.Legend(tr("navigation.connections.action.clear_history") + " · " + tr("connections.clear_history_scope"))
		}
	case "conn.sort":
		action = "sort"
	case "conn.pause":
		if v.State.Capture.Paused() {
			action = "resume"
		} else if v.Live != nil {
			action = "pause"
		}
	}
	sortTarget := v.Order.Target(width)
	if strings.HasPrefix(v.Focus, "conn.sort.") {
		action = "column"
		if v.Focus == sortTarget {
			action = "reverse"
			if v.Reversed {
				action = "default_sort"
			}
		}
	}
	list := v.State.Rows(v.Source)
	canClose := false
	focused, row := strings.CutPrefix(v.Focus, "connection.")
	if index := v.State.SelectedRow(list); index >= 0 {
		if row && focused == v.Selected {
			action = "details"
		}
		// A paused list can still include a connection that has ended.
		canClose = !v.Closed && Active(v.Current, list.At(index))
	}
	if action != "" {
		parts.Add(shortcuts.Activate, tr("navigation.connections.action."+action))
	}
	parts.Add(shortcuts.Search, tr("navigation.connections.search"))
	if v.Closed {
		parts.Add(shortcuts.ConnectionView, tr("navigation.connections.active"))
	} else {
		parts.Add(shortcuts.ConnectionView, tr("navigation.connections.closed"))
	}
	if len(list) > 0 {
		parts.Group(tr("navigation.connections.browse"))
	}
	if v.CanSort {
		sortHint := tr("navigation.connections.sort")
		if width >= TableMinWidth && sortTarget == "" && (v.Order != ByNewest || v.Reversed) {
			// The selected column can disappear when the terminal is resized.
			sortHint += " (" + v.Order.Label(v.Reversed, v.Locale, v.Icons) + ")"
		}
		parts.Add(shortcuts.Sort, sortHint)
	}
	if v.State.Capture.Paused() {
		parts.Add(shortcuts.PauseConnections, tr("navigation.connections.resume"))
	} else if v.Live != nil {
		parts.Add(shortcuts.PauseConnections, tr("navigation.connections.pause"))
	}
	if canClose {
		parts.Add(shortcuts.ReviewConnection, tr("navigation.connections.review"))
	}
	parts.Group(tr("navigation.connections.controls"))
	return parts
}
