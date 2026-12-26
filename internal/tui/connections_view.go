package tui

import (
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) connectionNow() time.Time {
	return m.connections.Capture.DisplayTime(m.connectionObservedAt())
}

func (m *Model) connectionObservedAt() time.Time {
	if observed := m.runtime.observed[app.RuntimeConnections]; !observed.IsZero() {
		return observed
	}
	if !m.runtime.snapshot.ObservedAt.IsZero() {
		return m.runtime.snapshot.ObservedAt
	}
	return time.Now()
}

func (m *Model) connectionBodyPrefix(width int, hasRows bool) layout.Block {
	var body layout.Block
	if m.layoutOptions().BodyTopRows == 0 {
		body = m.connectionView().Toolbar(width, m.connectionView().ToolbarRows(width))
	}
	if !hasRows {
		height := max(2, m.viewport().Height-len(body.Lines))
		body.Append(m.emptyState(width, height, m.connectionsEmptyState()))
		return body
	}
	for _, diagnostic := range []struct {
		message string
		err     error
	}{{m.runtime.snapshot.Error, m.runtime.snapshot.Diagnostic}, {m.runtime.snapshot.ConnectionsError, m.runtime.snapshot.ConnectionsDiagnostic}} {
		if !m.connections.ClosedView && diagnostic.message != "" {
			message := m.locale.Diagnostic(diagnostic.message, diagnostic.err)
			line := theme.Render(layout.Clean(message), theme.Error, theme.Background, false)
			body.Lines = append(body.Lines, strings.Split(layout.Wrap(line, max(1, width)), "\n")...)
		}
	}
	return body
}

func (m *Model) connectionTargets(width int) []layout.Region {
	list := m.filteredConnections()
	body := m.connectionBodyPrefix(width, len(list) > 0)
	m.connectionListView().AppendTargets(&body, list, width)
	return body.Targets
}

func (m *Model) connectionWindow(width, height int) frame.Body {
	list := m.filteredConnections()
	body := m.connectionBodyPrefix(width, len(list) > 0)
	return m.connectionListView().Window(body, list, width, height, m.scroll)
}

func (m *Model) connectionFocusValid() bool {
	list := m.filteredConnections()
	if key, ok := strings.CutPrefix(m.focus, "connection."); ok {
		return list.Index(key, m.connections.SelectedIndex, m.connections.ClosedView) >= 0
	}
	g := m.viewport()
	leading := m.connectionBodyPrefix(g.Width, len(list) > 0)
	for _, target := range append(leading.Targets, m.fixedContentTargets()...) {
		if target.ID == m.focus {
			return true
		}
	}
	return false
}

func (m *Model) connectionsEmptyState() widget.EmptyStateOptions {
	state := widget.EmptyStateOptions{Title: m.tr("connections.empty")}
	if m.connections.ClosedView {
		state.Title = m.tr("connections.closed_empty")
	}
	if strings.TrimSpace(m.connections.Search.Value()) != "" {
		if m.connections.FilterInvalid() {
			return widget.EmptyStateOptions{Title: m.tr("connections.invalid_regex"), Error: true,
				ActionID: "conn.reset-filter", ActionLabel: m.tr("empty.clear_filters")}
		}
		if total, _ := m.connectionView().TotalCount(); total > 0 {
			state = widget.EmptyStateOptions{Title: m.tr("connections.no_matches"),
				ActionID: "conn.reset-filter", ActionLabel: m.tr("empty.clear_filters")}
		}
	}
	if m.connections.ClosedView {
		return state
	}
	if core, ok := m.coreEmptyState(); ok {
		return core
	}
	for _, diagnostic := range []struct {
		message string
		err     error
	}{{m.runtime.snapshot.Error, m.runtime.snapshot.Diagnostic}, {m.runtime.snapshot.ConnectionsError, m.runtime.snapshot.ConnectionsDiagnostic}} {
		if diagnostic.message != "" {
			return widget.EmptyStateOptions{Title: m.tr("empty.read_failed"), Detail: m.locale.Diagnostic(diagnostic.message, diagnostic.err),
				ActionID: "conn.retry", ActionLabel: m.tr("empty.retry"), ActionKind: widget.ButtonPrimary, InlineAction: true, Error: true, Disabled: m.runtime.pending}
		}
	}
	if m.connectionSnapshot() == nil {
		state.Title = m.tr("connections.loading")
		if m.runtime.received && (m.runtime.snapshot.State == "unavailable" || m.runtime.snapshot.State == "unsupported") {
			state.Title, state.Error = m.tr("empty.read_failed"), true
			state.Detail = m.tr("connections.unavailable_hint")
			state.ActionID, state.ActionLabel, state.Disabled = "conn.retry", m.tr("empty.retry"), m.runtime.pending
			state.ActionKind, state.InlineAction = widget.ButtonPrimary, true
		}
		return state
	}
	return state
}
