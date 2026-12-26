package tui

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Keys identify an operation and resource, never its result text. Hash resources
// so credential-bearing subscription addresses cannot leak into UI identifiers.
func notificationKey(operation, resource string) string {
	return fmt.Sprintf("%s:%x", operation, sha256.Sum256([]byte(resource)))
}

type notificationOperation struct {
	ID                 uint64
	Key, Page, Context string
	Dialog             bool
	Inline             bool
	profileImport      bool // Progress belongs to the import button and saved card.
	standaloneFailure  bool
}

type notificationSource struct {
	id, event        uint64
	message, failure string
	busy             bool
	transient        bool
	informational    bool
	inlineVisible    bool
}

type notificationState struct {
	notice.Queue
	source                    notificationSource
	operation                 notificationOperation
	nextOperation             uint64
	dismissedOperation        uint64
	details                   string
	critical                  bool
	warning                   bool
	retainDialog              bool
	pointerID                 uint64
	layoutWidth, layoutHeight int
	layoutPage                string
	restoreFocus              string
}

func (m *Model) notificationSource() notificationSource {
	return notificationSource{m.id, m.notification.operation.ID, m.message, m.failure, m.busy, m.messageTransient, m.messageInformational, m.page == "overview" && m.inlineInstallVisible()}
}

func (m *Model) feedbackDialogOpen() bool {
	return m.network.Open || m.wizard.Open || m.downloads.Open || m.mirrorGuideFocus != "" || m.form != ""
}

func (m *Model) prepareNotification(key, context string) {
	m.startNotification(notificationOperation{Key: key, Context: context})
}

func (m *Model) startNotification(op notificationOperation) {
	n := &m.notification
	n.nextOperation++
	op.ID, op.Page, op.Dialog = n.nextOperation, m.page, m.feedbackDialogOpen()
	n.operation = op
	key := op.Key
	if m.wizard.Inline && (key == "check-update" || key == "resolve" || key == "prepare" || key == "install") {
		n.operation.Inline = true
	}
	n.details, n.critical, n.warning = "", false, false
	n.retainDialog = false
	for _, item := range n.Items {
		if item.Key == key && item.Critical {
			n.retainDialog = true
			break
		}
	}
}

// Existing notifications survive page changes, later operations and dialogs;
// dialog-owned results are never replayed as global feedback.
func (m *Model) syncNotification() {
	m.discardInactiveScopes()
	n := &m.notification
	source := m.notificationSource()
	if source == n.source {
		return
	}
	n.source = source
	op := n.operation
	index := n.Index(op.ID, op.Key)
	if op.profileImport {
		// The button and card own progress. Only publish the final result,
		// including when another dialog is covering the subscriptions page.
		if source.busy || op.ID == n.dismissedOperation || index >= 0 && n.Items[index].Operation == op.ID {
			return
		}
	}
	// An already published operation must reach its result even after its owner
	// moves back into view. New ordinary feedback belongs to that owner.
	if op.Inline && source.inlineVisible && !n.critical && index < 0 {
		return
	}
	retain := op.profileImport || n.retainDialog || (n.critical && source.failure != "")
	if ((m.feedbackDialogOpen() || n.operation.Dialog) && !retain) || (source.failure == "" && (source.message == "" || (source.transient && index < 0))) || (source.busy && m.job == "refresh" && index < 0) {
		return
	}
	kind, message := "done", source.message
	if source.busy && m.wizard.ReadingStatus() {
		kind = "info"
	} else if source.busy {
		kind = "working"
	} else if source.failure != "" {
		kind, message = "error", source.failure
	} else if n.warning {
		kind = "warning"
	} else if source.informational {
		kind = "info"
	}
	if source.busy && op.ID == n.dismissedOperation && op.ID != 0 {
		return
	}
	if op.Page == "" {
		op.Page = m.page
	}
	item := notice.Item{Operation: op.ID, Key: op.Key, Page: op.Page, Context: op.Context, Message: message, Kind: kind, Critical: n.critical}
	if source.busy && n.retainDialog {
		item.Critical = true
	}
	item.Silent = !item.Critical && !op.profileImport && (kind == "info" && op.Key != settings.GeoID || kind == "done" && !m.announcesSuccess(op))
	if kind == "working" && !item.Critical {
		item.ShowAfter = time.Now().Add(500 * time.Millisecond)
		if index >= 0 && n.Items[index].Kind == "working" {
			item.ShowAfter = n.Items[index].ShowAfter
		}
	}
	if kind == "error" {
		item.StandaloneFailure = op.standaloneFailure
		item.Details = n.details
	}
	switch kind {
	case "done":
		item.Remaining = notice.SuccessDuration
	case "info":
		item.Remaining = 4 * time.Second
	}
	n.Publish(item, index)
}

func (m *Model) syncNotificationTimers(now time.Time) tea.Cmd {
	return m.notification.SyncTimers(now, m.heldNotification(), m.notificationsObscured())
}

func (m *Model) expireNotification(msg notice.Expired) {
	if m.notification.Expired(msg) {
		m.dismissNotificationID(msg.ID)
	}
}

// A locally visible success still resolves the earlier warning or error.
func (m *Model) resolveNotificationIssue(key string) {
	n := &m.notification
	if index := n.Index(0, key); index >= 0 {
		m.dismissNotificationID(n.Items[index].ID)
	}
}

func (m *Model) dismissNotificationID(id uint64) {
	n := &m.notification
	if item, found := n.Remove(id); found {
		if n.Panel.Open && (len(n.Items) == 0 || n.Panel.DetailID == id) {
			m.notificationAction("notification.panel.close")
		}
		if item.Scope == "" && item.Operation == n.operation.ID {
			n.dismissedOperation = item.Operation
			if !m.busy {
				m.message, m.failure = "", ""
				m.messageTransient, m.messageInformational = false, false
			}
			n.source = m.notificationSource()
		}
	}

	if strings.HasPrefix(m.focus, "notification.") && strings.HasSuffix(m.focus, "."+strconv.FormatUint(id, 10)) {
		m.restoreNotificationFocus()
	}
}

func (m *Model) hasNotificationControl(action string) bool {
	match := func(hit layout.Region) bool { return hit.ID == action }
	return slices.ContainsFunc(m.targets, match) || slices.ContainsFunc(m.notification.Targets(), match)
}

func (m *Model) dismissFocusedNotification() {
	if m.hasNotificationControl(m.focus) {
		switch control, rawID, _ := strings.Cut(strings.TrimPrefix(m.focus, "notification."), "."); control {
		case "close", "details", "cancel":
			if id, err := strconv.ParseUint(rawID, 10, 64); err == nil {
				m.dismissNotificationID(id)
				return
			}
		}
	}
	m.restoreNotificationFocus()
}

func (m *Model) restoreNotificationFocus() {
	m.focus = m.notification.restoreFocus
	if m.focus == "" || strings.HasPrefix(m.focus, "notification.") {
		m.focus = "nav." + m.page
	}
	if !m.sidebarOpen && !frame.SidebarVisible(m.width, m.height) && strings.HasPrefix(m.focus, "nav.") {
		m.focus = "menu"
	}
}

func (m *Model) openNotifications(id uint64) {
	n := &m.notification
	for _, item := range n.Items {
		if item.ID == id {
			if !n.Panel.Open && !strings.HasPrefix(m.focus, "notification.") {
				n.restoreFocus = m.focus
			}
			n.Panel.Show(id)
			m.focus, m.hover = "notification.panel", ""
			return
		}
	}
}

func (m *Model) notificationAction(action string) bool {
	if !strings.HasPrefix(action, "notification.") {
		return false
	}
	n := &m.notification
	if strings.HasPrefix(action, "notification.cancel.") {
		id, err := strconv.ParseUint(strings.TrimPrefix(action, "notification.cancel."), 10, 64)
		if err == nil && m.busy {
			for _, item := range n.Items {
				if item.ID == id && item.Operation == n.operation.ID && item.Kind == "working" {
					m.cancelTask(false)
					break
				}
			}
		}
		return true
	}
	switch action {
	case "notification.panel.close":
		n.Panel.Dismiss()
		m.restoreNotificationFocus()
	default:
		for _, prefix := range []string{"notification.close.", "notification.details.", "notification.panel.dismiss."} {
			if !strings.HasPrefix(action, prefix) {
				continue
			}
			id, err := strconv.ParseUint(strings.TrimPrefix(action, prefix), 10, 64)
			if err != nil {
				return true
			}
			if prefix == "notification.close." || prefix == "notification.panel.dismiss." {
				m.dismissNotificationID(id)
			} else if m.hasNotificationControl(action) {
				m.openNotifications(id)
			}
			return true
		}
	}
	return true
}

// The notification layer always sits above the active page or dialog. Only
// the notification panel, menus and the navigation drawer take its place.
func (m *Model) notificationsObscured() bool {
	return m.notification.Panel.Open || m.sidebarOpen || m.menu.IsOpen()
}

// dialogLayerOpen reports a surface that covers the page. Notifications are
// then placed by the dialog strategy instead of the page header strategy.
func (m *Model) dialogLayerOpen() bool {
	return m.dashboardDimmed() || (m.page == "connections" && m.connections.Detail != nil)
}

// layerNotifications lists the entries the current surface may show: global
// entries and the entries scoped to the active dialog.
func (m *Model) layerNotifications() []notice.Item {
	if m.notificationsObscured() {
		return nil
	}
	scope := m.notificationScope()
	var items []notice.Item
	for _, item := range m.notification.Items {
		if item.Scope != "" && item.Scope != scope || m.dialogEmbeds(item) {
			continue
		}
		if !m.dialogLayerOpen() && m.page == "overview" && m.inlineInstallVisible() &&
			item.Operation == m.notification.operation.ID && m.notification.operation.Inline && !item.Critical {
			// The setup card owns its own progress and ordinary results.
			continue
		}
		items = append(items, item)
	}
	return items
}

func (m *Model) heldNotification() *notice.Overlay {
	n := &m.notification
	if m.width != n.layoutWidth || m.height != n.layoutHeight || m.page != n.layoutPage {
		return nil
	}
	for i := range n.Overlays {
		card := &n.Overlays[i]
		if slices.ContainsFunc(card.Targets, func(target layout.Region) bool { return target.ID == m.focus }) {
			return card
		}
	}
	for i := range n.Overlays {
		if n.Overlays[i].ItemID == n.pointerID {
			return &n.Overlays[i]
		}
	}
	return nil
}

func (m *Model) notificationStyle() widget.NotificationStyle {
	if m.lowColor() {
		return widget.NotificationPlain
	}
	return widget.NotificationRail
}
