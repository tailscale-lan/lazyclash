package tui

import "github.com/nelvko/lazyclash/internal/tui/internal/notice"

// notificationScope identifies the dialog instance that currently owns
// scoped notifications. Scoped feedback, such as a confirmed save inside a
// customization preview, belongs to that view alone: it is drawn above it
// and discarded when the view closes or changes, never replayed elsewhere.
func (m *Model) notificationScope() string {
	if m.form == customizationForm && !m.busy && !m.quitting {
		return "customization:" + m.profileDialogs.customization.Page.Name
	}
	return ""
}

// publishScoped shows a short success above the active dialog. A newer
// result in the same scope replaces the previous one.
func (m *Model) publishScoped(message string) {
	scope := m.notificationScope()
	if scope == "" {
		return
	}
	n := &m.notification
	index := -1
	for i, item := range n.Items {
		if item.Scope == scope {
			index = i
			break
		}
	}
	op := n.operation
	n.Publish(notice.Item{
		Operation: op.ID, Key: op.Key, Page: op.Page, Message: message, Kind: "done",
		Scope: scope, Remaining: notice.SuccessDuration,
	}, index)
}

// dialogEmbeds reports an entry the active dialog draws inside its own
// layout, next to the controls that retry it. The layer does not repeat it.
func (m *Model) dialogEmbeds(item notice.Item) bool {
	if !m.profileFieldsForm() {
		return false
	}
	notice := m.profileCreateNotice()
	return notice != nil && notice.ID == item.ID
}

// discardScope ends the active scope, for example when its dialog is
// replaced by a resize notice and can no longer show the result.
func (m *Model) discardScope() {
	scope := m.notificationScope()
	if scope == "" {
		return
	}
	for i := len(m.notification.Items) - 1; i >= 0; i-- {
		if item := m.notification.Items[i]; item.Scope == scope {
			m.dismissNotificationID(item.ID)
		}
	}
}

func (m *Model) discardInactiveScopes() {
	scope := m.notificationScope()
	for i := len(m.notification.Items) - 1; i >= 0; i-- {
		if item := m.notification.Items[i]; item.Scope != "" && item.Scope != scope {
			m.dismissNotificationID(item.ID)
		}
	}
}
