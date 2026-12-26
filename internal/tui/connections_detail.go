package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Only the inspector handles input while it is open. Its viewport scrolls
// independently of the list, which continues to receive runtime observations.
func (m *Model) connectionDetailKey(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc", "left", "h", "q":
		return m.connectionActivate("conn.back")
	case "enter", "space", " ":
		if !k.IsRepeat {
			return m.connectionActivate(m.focus)
		}
	case "tab", "shift+tab":
		if m.focus == "conn.back" && m.targetVisible("conn.close") {
			m.focus = "conn.close"
		} else {
			m.focus = "conn.back"
		}
	case "up", "down", "j", "k", "home", "end", "pgup", "pgdown":
		v := m.connections.DetailViewport
		if v != nil {
			switch k.String() {
			case "home":
				v.GotoTop()
			case "end":
				v.GotoBottom()
			default:
				*v, _ = v.Update(k)
			}
		}
	}
	return nil
}

func (m *Model) connectionDialogMouse(event tea.MouseMsg) tea.Cmd {
	point := event.Mouse()
	_, clicked := event.(tea.MouseClickMsg)
	m.hover = ""
	if m.connections.Detail != nil && !m.connections.DetailBounds.Contains(point.X, point.Y) {
		if clicked && point.Button == tea.MouseLeft {
			return m.connectionActivate("conn.back")
		}
		return nil
	}
	if _, wheel := event.(tea.MouseWheelMsg); wheel {
		if v := m.connections.DetailViewport; m.connections.Detail != nil && v != nil {
			*v, _ = v.Update(event)
		}
		return nil
	}
	for _, hit := range m.targets {
		if hit.Contains(point.X, point.Y) {
			m.hover = hit.ID
			if clicked && point.Button == tea.MouseLeft {
				m.dialogPointer = widget.PointerFocus(hit.ID)
				m.focus = hit.ID
				return m.connectionActivate(hit.ID)
			}
			break
		}
	}
	return nil
}

func (m *Model) connectionInspector(active bool) connections.Inspector {
	view := connections.Inspector{
		State: &m.connections, Locale: m.locale, ObservedAt: m.connectionObservedAt(),
		Active: active, CanClose: m.canCloseDetail(),
		ControlState: widget.ControlState{Icons: m.icons(), Focus: m.focus, Hover: m.hover,
			PointerFocus: m.dialogPointer, Plain: m.lowColor()},
	}
	if m.failure != "" && m.notification.operation.Key == notificationKey("connection.close", m.connections.Detail.ID) {
		view.Failure = m.failure
	}
	return view
}
