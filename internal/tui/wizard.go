package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) wizardKey(k tea.KeyPressMsg) tea.Cmd {
	key := k.String()
	w := &m.wizard
	if m.job == "save-network" {
		return nil
	}
	if key == "esc" {
		w.InstallRequested = false
		if m.job == "install" {
			m.cancelTask(false)
			return nil
		}
		return m.wizardActivate("back")
	}
	if key == "tab" || key == "shift+tab" {
		if next := widget.NextFocus(w.Controls, w.Focus, key == "shift+tab"); next != "" {
			w.Focus, w.Reveal = next, true
		}
		return textinput.Blink
	}
	if m.wizardInput() != nil {
		if key == "enter" {
			if k.IsRepeat {
				return nil
			}
			if w.Replacing && !m.downloads.Open {
				return m.wizardActivate("install")
			}
			return m.wizardActivate(w.Focus)
		}
		return m.updateWizardInput(k)
	}

	if m.downloads.Open && strings.HasPrefix(w.Focus, "method-") && m.navigateDownloadTabs(key) {
		return nil
	}
	if w.Focus == core.SourceID && (key == "up" || key == "down") {
		m.openReplacementSourceMenu()
		return nil
	}
	switch key {
	case "enter", "space", " ":
		if k.IsRepeat {
			return nil
		}
		// Body controls remain in the tab order while scrolled out of view.
		if !m.targetVisible(w.Focus) && slices.Contains(w.Controls, w.Focus) {
			w.Reveal = true
			return nil
		}
		return m.wizardActivate(w.Focus)
	case "left", "right", "up", "down":
		switch key {
		case "up":
			w.Scroll = max(0, w.Scroll-1)
		case "down":
			w.Scroll++
		}
	case "pgup":
		w.Scroll = max(0, w.Scroll-max(1, m.height-10))
	case "pgdown":
		w.Scroll += max(1, m.height-10)
	case "home":
		w.Scroll = 0
	case "end":
		w.Scroll = 10000
	}
	return nil
}

// updateWizardInput handles printable keys, bracketed paste and cursor events
// through the same Bubbles v2 model, preserving draft invalidation semantics.
func (m *Model) updateWizardInput(msg tea.Msg) tea.Cmd {
	if m.job == "save-network" || m.job == "install" || m.busy && m.wizard.Replacing && !m.downloads.Open {
		return nil
	}
	input := m.wizardInput()
	if input == nil {
		return nil
	}
	previous := input.Value()
	if !input.Focused() {
		input.Focus()
	}
	var cmd tea.Cmd
	*input, cmd = input.Update(msg)
	if previous != input.Value() {
		w := &m.wizard
		if m.downloads.Open || w.Focus == "prefix" || w.Focus == "proxy-url" {
			switch w.Focus {
			case "prefix":
				m.downloads.Draft.Prefix = input.Value()
			case "proxy-url":
				m.downloads.Draft.ProxyURL = input.Value()
			}
			m.downloadDraftChanged()
			if !m.downloads.Open && w.FailedKind == "save-network" {
				w.FailedKind = ""
			}
		} else {
			w.InstallRequested = false
			if m.busy {
				m.abortLookup()
			}
			w.Release = release.Info{}
			w.Plan = app.InstallPlan{}
			w.Reinstall = false
			w.Problem, w.FailedKind = "", ""
		}
	}
	return cmd
}

func (m *Model) wizardInput() *textinput.Model {
	w := &m.wizard
	if m.downloads.Open {
		return m.downloads.Field(w.Focus)
	}
	if w.Inline {
		return m.inlineField("setup." + w.Focus)
	}
	if w.Step != core.Source {
		return nil
	}
	switch w.Focus {
	case "version-input":
		return &w.Version
	case "local":
		return &w.Local
	}
	return nil
}
func (m *Model) wizardActivate(id string) tea.Cmd {
	if m.wizard.Step == core.Remove && !m.downloads.Open {
		return m.coreRemovalAction(id)
	}
	if handled, cmd := m.clearInputField(id); handled {
		return cmd
	}
	if m.wizardControlDisabled(id) {
		return nil
	}
	w := &m.wizard
	if m.job == "install" {
		if id == "cancel" {
			m.cancelTask(false)
		} else if id == "details" {
			w.Details = !w.Details
		}
		return nil
	}
	if m.downloads.Open {
		return m.activateDownloadControl(id)
	}
	switch id {
	case "remove-core":
		if w.Open && w.Step == core.Manage && !m.busy && m.coreRemovalIssue() == "" {
			w.RemovalTarget = core.RemovalTarget{Settings: m.snapshot.RuntimeSettings, ServiceName: m.snapshot.ServiceName, Scope: m.snapshot.Capabilities.Scope}
			w.Step, w.Focus, w.Scroll, w.Reveal = core.Remove, "cancel", 0, true
		}
	case "manual-install":
		if !w.Open || w.Step != core.Manage || m.busy {
			return nil
		}
		return m.beginCoreReplacement(false)
	case core.SourceID:
		m.openReplacementSourceMenu()
	case "check-update":
		return m.checkCoreUpdate()
	case "upgrade":
		if w.Open && w.Step == core.Manage && !m.busy && m.wizard.UpgradeAvailable() {
			w.Upgrading = true
			return m.runCoreInstall(notificationOperation{Key: "upgrade", Context: m.tr("core_update.title")})
		}
	case "network":
		m.openDownloads()
	case "back", "cancel":
		w.InstallRequested = false
		focus := "install"
		if m.busy {
			if m.job == "check-update" && w.Step == core.Manage {
				m.abortLookup()
				w.Focus, w.Reveal = "check-update", true
				return nil
			}
			m.abortLookup()
		}
		switch {
		case id == "back" && w.Step == core.Confirm:
			w.Step = core.Source
			w.Reinstall = false
			w.Plan = app.InstallPlan{}
		case id == "back" && w.Step == core.Source && m.snapshot.Installed:
			w.Step = core.Manage
			w.Replacing = false
			w.Problem, w.FailedKind = "", ""
			focus = "manual-install"
		case id == "back" && w.Step == core.Installing:
			return nil
		default:
			w.Open = false
			m.revealContentFocus()
			return nil
		}
		w.Scroll, w.Focus, w.Reveal = 0, focus, true
	case "local-mode":
		m.stopInlineVersionCheck()
		if m.busy {
			m.abortLookup()
		}
		w.InstallRequested = false
		w.LocalMode = !w.LocalMode
		w.Problem, w.FailedKind = "", ""
		w.Release = release.Info{}
		w.Plan = app.InstallPlan{}
		if w.LocalMode {
			w.Focus = "local"
			w.Local.Focus()
		} else {
			w.Focus = "install"
			if !w.Specific {
				return m.checkInstallVersion()
			}
		}
		w.Reveal = true
	case "version-mode":
		m.stopInlineVersionCheck()
		if m.busy {
			m.abortLookup()
		}
		w.Specific = !w.Specific
		w.InstallRequested = false
		w.CachedRelease = release.Info{}
		w.CachedSelection = ""
		w.Release = release.Info{}
		w.Plan = app.InstallPlan{}
		w.Problem, w.FailedKind = "", ""
		if w.Specific {
			w.Focus = "version-input"
		} else {
			return m.checkInstallVersion()
		}
		w.Reveal = true
	case "version-input", "local":
		return textinput.Blink
	case "resolve", "retry":
		if m.busy {
			return nil
		}
		if w.Upgrading {
			return m.checkCoreUpdate()
		}
		if w.Inline {
			return m.retryInlineInstall()
		}
		if w.Step == core.Result {
			w.Step = core.Source
			w.Problem = ""
			return m.requestInstall()
		}
		if !w.LocalMode && !w.Specific {
			return m.checkInstallVersion()
		}
		return m.resolveVersion()
	case "reinstall":
		if m.busy || w.Step != core.Confirm || w.Plan.ExistingVersion == "" || w.Plan.ExistingVersion != w.Plan.Release.Version {
			return nil
		}
		w.Reinstall = !w.Reinstall
		w.InstallRequested = false
		return m.preparePlan()
	case "install":
		if !m.busy {
			if w.Step == core.Confirm {
				return m.installCore()
			}
			return m.requestInstall()
		}
	case "details":
		w.Details = !w.Details
	case "done":
		w.Open = false
		if w.Upgrading || w.Replacing {
			m.revealContentFocus()
		} else {
			m.navigate("overview")
		}

	case "import":
		w.Open = false
		m.navigate("profiles")
		return m.openForm()
	}
	return nil
}
func (m *Model) openManagementWizard(local bool) tea.Cmd {
	m.wizard.Inline = false
	m.wizard.Open = true
	m.downloads.Open = false
	m.wizard.Replacing = false
	m.wizard.Step = core.Manage
	m.wizard.Problem = ""
	m.wizard.FailedKind = ""
	m.wizard.FailedStage = ""
	m.wizard.LocalMode = local
	m.wizard.Specific = false
	m.wizard.Reinstall = false
	m.wizard.InstallRequested = false
	m.wizard.Release = release.Info{}
	m.wizard.Plan = app.InstallPlan{}
	m.wizard.Upgrading, m.wizard.UpgradeCancelled = false, false
	m.wizard.UpgradeCheck = app.CoreUpdateCheck{}
	m.wizard.UpdateCheck = app.CoreUpdateCheck{}
	m.wizard.RefreshError = ""
	m.wizard.Cancelling = false
	m.wizard.Scroll = 0
	m.wizard.Focus = "check-update"
	if !m.snapshot.Installed || local {
		m.wizard.Step = core.Source
		m.wizard.Focus = "install"
	}
	if local {
		m.wizard.Focus = "local"
		m.wizard.Local.Focus()
	}
	m.failure = ""
	m.wizard.Reveal = true
	if local {
		if m.snapshot.Installed {
			return m.beginCoreReplacement(true)
		}
		return textinput.Blink
	}
	if !m.snapshot.Installed {
		return m.checkInstallVersion()
	}
	return nil
}
