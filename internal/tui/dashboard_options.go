package tui

import (
	"cmp"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
)

// Measurement is also used for pointer hit testing, scrolling and focus.
// It must not build the status bar, notifications or traffic chart.
func (m *Model) layoutOptions() dashboardOptions {
	o := dashboardOptions{
		Width: m.width, Height: m.height, Page: m.page, HideKeyHints: m.keyHints.hidden,
		Snapshot: m.snapshot, StateUnavailable: m.page == "profiles" && (!m.snapshotReady || m.snapshotStale),
		InlineInstall: m.page == "overview" && m.inlineInstallVisible(),
	}
	m.configureInstallScreen(&o)
	switch m.page {
	case "rules", "logs", "connections":
		g := dashboardGeometry(o)
		var rows int
		if m.page == "connections" {
			rows = m.connectionView().ToolbarRows(g.Width)
		} else {
			rows = m.filterToolbarRows(g.Width)
		}
		if g.Height >= rows+2 {
			o.BodyTopRows = rows
		}
	case "proxies":
		frame := m.proxyFrameFor(o)
		o.BodyRange, o.BodyTopRows = frame.ShowRange(), frame.FixedRows()
	}
	return o
}

func (m *Model) viewport() frame.Geometry { return dashboardGeometry(m.layoutOptions()) }

func (m *Model) dashboardOptions() dashboardOptions {
	// The page frame draws notifications only while it is the top surface.
	// Above a dialog, renderDialogNotifications places the same entries.
	var items []notice.Item
	if !m.dialogLayerOpen() {
		items = m.layerNotifications()
	}
	o := m.layoutOptions()
	o.settingsTab, o.Locale, o.Busy = m.settings.Tab, m.locale, m.busy
	o.PlainButtons, o.Dim, o.SidebarOpen = m.lowColor(), m.dashboardDimmed(), m.sidebarOpen
	o.Notifications, o.Spinner = items, m.spinner.View()
	o.heldNotice = m.heldNotification()
	o.NotificationStyle = m.notificationStyle()
	o.CapsuleSwitches = m.switchGlyphs.capsule()
	o.PlainSwitches = m.plainSwitch()
	if len(m.switchMotion.slides) > 0 || m.switchGraphics.available() {
		o.switchMotion = &m.switchMotion
	}
	o.KeyHintsPending = m.keyHints.pending
	o.ShowKeyHintsPending = m.keyHints.showPending
	// Suppress the footer without resizing the viewport and recentering the card.
	o.suppressFooter = m.inlineInstallRunning()
	if m.busy {
		o.PendingOperation = m.notification.operation.Key
	}
	o.Now = time.Now()
	if m.settings.Number.ID != "" {
		o.coreNumber = &m.settings.Number
	}
	o.SelectedGroup = cmp.Or(m.overview.Group, m.proxies.ActiveGroup)
	o.LanguagePreference = m.savedLanguage
	o.Theme, o.EffectiveTheme = m.theme, m.effectiveTheme()
	o.Icons = m.icons()
	o.StartPage = m.startPage
	o.EditorCommand = m.editorPreference
	o.EffectiveEditorCommand = m.effectiveEditorCommand()
	o.DownloadMethod = m.downloads.Saved.Method
	o.TrafficHistory, o.TrafficNow = m.runtime.history.Points(), o.Now
	o.overview = m.overview
	if m.page == "overview" && m.overview.ProbesPending() {
		o.probeSpinnerFrame = m.probeSpinner.View()
	}
	o.Monochrome = m.monochrome()
	if m.menu.IsOpen() && m.menu.HasSelect() {
		o.OpenSelect = m.menu.Anchor().ID
	}
	if strings.HasPrefix(o.PendingOperation, "service.") {
		o.CoreAction = strings.TrimPrefix(o.PendingOperation, "service.")
	} else if m.job == "install" && m.wizard.Inline && (m.wizard.Plan.Operation == "install" || !m.snapshot.Installed) {
		o.CoreAction = "install"
		if m.wizard.ReadingStatus() {
			o.StateUnavailable = true
		} else if m.wizard.Installed() {
			o.CoreAction = "finish-install"
		} else if m.wizard.Downloading() && !m.wizard.Cancelling {
			o.CoreAction = "download-core"
		}
	}
	return o
}

func (m *Model) navigationOptions() dashboardOptions {
	o := m.dashboardOptions()
	o.Focus, o.Hover = m.focus, m.hover
	o.pointerFocus = m.pagePointer
	o.StateUnavailable = !m.snapshotReady || m.snapshotStale
	if !m.snapshotReady && (m.page == "overview" || m.page == "settings") {
		o.initialSnapshot = m.initialSnapshotState()
		if o.initialSnapshot.Error {
			o.initialSnapshot.Title = m.tr("dashboard.snapshot.failed")
			o.initialSnapshot.InlineAction = true
		}
	}
	o.Runtime, o.RuntimeReceived, o.RuntimePending = m.runtime.snapshot, m.runtime.received, m.runtime.pending
	return o
}
