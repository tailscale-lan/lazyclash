package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) applyInstallChoice(trigger, choice string) tea.Cmd {
	w := &m.wizard
	if !w.Inline || w.Step != core.Source || !m.pageSelectionMenuAvailable("overview") || choice == "" {
		return nil
	}
	control := m.installSelect(trigger)
	if control.Value == choice {
		return nil
	}
	m.blurInlineInput()
	if trigger == "setup.method" {
		w.Focus = "method"
		if choice == "configure" {
			m.openDownloads()
			return nil
		}
		m.selectDownloadMethod(choice)
		w.InstallRequested = false
		if !m.downloads.Changed() {
			m.downloads.Reset()
			if !w.Specific && w.UpdateCheck.LatestVersion == "" {
				return m.checkInstallVersion()
			}
			return nil
		}
		if m.downloads.Route().ValidateForSave() != nil {
			switch choice {
			case download.MethodAccelerated:
				return m.focusInlineAddress("prefix")
			case download.MethodProxy:
				return m.focusInlineAddress("proxy-url")
			}
		}
		return m.saveInlineRoute()
	}
	if choice == "local" {
		return m.beginInlineInstall(true, false)
	}
	var cmd tea.Cmd
	if w.LocalMode {
		w.Specific = choice == "specific"
		cmd = m.wizardActivate("local-mode")
	} else {
		cmd = m.wizardActivate("version-mode")
	}
	m.focus = trigger
	if w.Specific {
		m.focus, w.Focus = "setup.version-input", "version-input"
		w.Version.Focus()
	}
	m.revealContentFocus()
	return cmd
}

func (m *Model) installSelect(id string) widget.Select {
	if id == "setup.method" {
		return m.downloads.Selector(m.locale, m.icons())
	}
	return m.wizard.SourceSelector(m.locale, m.icons())
}

func (m *Model) installSourceForm(width int, inline bool) core.SourceForm {
	f := core.SourceForm{
		Model: &m.wizard, Menu: &m.menu, Locale: m.locale, Width: width, Inline: inline,
		Checking:  m.inlineVersionCtx != nil || m.job == "check-update",
		LocalOnly: m.snapshot.ReleaseDownloadDiagnostic != nil,
		Controls: widget.ControlState{
			Icons: m.icons(), Hover: m.hover, Plain: m.lowColor(),
			Disabled: m.quitting || m.busy && (!inline || m.job != "check-update"),
		},
	}
	if m.wizard.LocalMode {
		f.FileLabelWidth = m.installLabelWidth("dashboard.setup.file")
	}
	if !inline {
		f.Controls.Focus, f.Controls.PointerFocus, f.Controls.Surface = m.wizard.Focus, m.dialogPointer, modalBackground
		f.MethodLabel = m.wizardSourceName(m.downloads.Saved)
		return f
	}
	f.Controls.Focus, f.Controls.PointerFocus, f.Controls.Surface = m.focus, m.pagePointer, theme.Panel
	if !m.wizard.LocalMode {
		f.Method = m.downloads.Selector(m.locale, m.icons())
		switch f.Method.Value {
		case download.MethodAccelerated:
			f.Address = &m.downloads.Prefix
		case download.MethodProxy:
			f.Address = &m.downloads.Proxy
		}
	}
	return f
}
