package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/panels/downloads"
)

func (m *Model) openDownloads() {
	w := &m.wizard
	if m.downloads.Open || m.quitting {
		return
	}
	m.downloads.ResumeVersionCheck = false
	if m.busy {
		switch m.job {
		case "check-update":
			m.downloads.ResumeVersionCheck = (w.Open || w.Inline) && w.Problem == "" && (w.Step == core.Source || w.Step == core.Manage)
		case "resolve", "prepare":
		default:
			return
		}
		m.abortLookup()
	}
	if m.inlineVersionCtx != nil {
		m.stopInlineVersionCheck()
		m.downloads.ResumeVersionCheck = true
	}
	w.InstallRequested = false
	m.downloads.Open = true
	m.downloads.EditingSettings = m.page == "settings" && !w.Open
	m.downloads.ReturnFocus, m.downloads.ReturnProblem, m.downloads.ReturnFailure = w.Focus, w.Problem, w.FailedKind
	m.downloads.Prefix.Placeholder = m.tr("wizard.network.prefix_placeholder")
	if !(w.Inline && w.Step == core.Source && m.page == "overview") {
		m.downloads.Reset()
	}
	w.Focus, w.Scroll, w.Reveal = "method-"+m.downloads.Draft.Method, 0, true
	m.downloads.PreviewURL, w.FailedKind = false, ""
	m.downloadDraftChanged()
}

func (m *Model) focusInlineAddress(id string) tea.Cmd {
	m.wizard.Focus, m.focus = id, "setup."+id
	m.revealContentFocus()
	return m.downloads.Field(id).Focus()
}

func (m *Model) saveInlineRoute() tea.Cmd {
	cmd := m.saveDownloads()
	if m.wizard.Problem != "" {
		m.wizard.FailedKind = "save-network"
		if field := m.downloads.Field(m.wizard.Focus); field != nil {
			m.focus = "setup." + m.wizard.Focus
			m.revealContentFocus()
		}
	}
	return cmd
}

func (m *Model) selectDownloadMethod(method string) {
	w := &m.wizard
	w.Focus = "method-" + method
	if m.downloads.Select(method) {
		m.downloadDraftChanged()
	}
	w.Reveal = true
}

func (m *Model) navigateDownloadTabs(key string) bool {
	methods := m.downloads.Methods()
	index := slices.Index(methods, m.downloads.Draft.Method)
	switch key {
	case "left":
		index = (index - 1 + len(methods)) % len(methods)
	case "right":
		index = (index + 1) % len(methods)
	case "home":
		index = 0
	case "end":
		index = len(methods) - 1
	default:
		return false
	}
	m.selectDownloadMethod(methods[index])
	return true
}

func (m *Model) activateDownloadControl(id string) tea.Cmd {
	w := &m.wizard
	if method, ok := strings.CutPrefix(id, "method-"); ok {
		if slices.Contains(m.downloads.Methods(), method) {
			m.selectDownloadMethod(method)
		}
		return nil
	}
	switch id {
	case networkview.MirrorGuide, networkview.CopyMirrorGuide:
		return m.mirrorGuideAction(id)
	case "url-preview":
		if err := m.downloads.Draft.Validate(); err != nil {
			m.downloadFieldError(err)
		} else {
			m.downloads.PreviewURL = !m.downloads.PreviewURL
			w.Reveal = true
		}
	case "test-details":
		m.downloads.Details = !m.downloads.Details
	case "test":
		if m.job == "network" {
			m.downloadDraftChanged()
			return nil
		}
		return m.probeDownloads()
	case "save-network":
		return m.saveDownloads()
	case "back":
		return m.closeDownloads()
	case "prefix", "proxy-url":
		if input := m.wizardInput(); input != nil {
			return input.Focus()
		}
	}
	return nil
}

func (m *Model) downloadDraftChanged() {
	// The automatic version check uses the saved route. A result from that
	// route must not replace feedback or focus while editing its replacement.
	if m.inlineVersionCtx != nil && m.downloads.Changed() {
		m.stopInlineVersionCheck()
	}
	if m.job == "network" {
		m.abortLookup()
	}
	w := &m.wizard
	m.downloads.ClearChecks()
	w.Problem = ""
}

func (m *Model) downloadFieldError(err error) {
	w := &m.wizard
	w.Problem = m.localizeError(err)
	switch m.downloads.Draft.Method {
	case download.MethodAccelerated:
		w.Focus = "prefix"
	case download.MethodProxy:
		w.Focus = "proxy-url"
	}
	if input := m.wizardInput(); input != nil {
		input.Err = err
		input.Focus()
	}
	w.Reveal = true
}

func (m *Model) saveDownloads() tea.Cmd {
	w := &m.wizard
	cfg := m.downloads.Saved.WithRoute(m.downloads.Draft)
	if err := cfg.ValidateForSave(); err != nil {
		m.downloadFieldError(err)
		return nil
	}
	if m.job == "network" {
		m.downloadDraftChanged()
	}
	w.Problem = ""
	ctx := m.newJob("save-network")
	id, backend := m.id, m.backend
	return tea.Batch(func() tea.Msg {
		err := backend.SaveNetworkPreferences(ctx, cfg)
		return wizardMsg{id: id, kind: "save-network", err: err}
	}, m.spinner.Tick)
}

func (m *Model) closeDownloads() tea.Cmd {
	w := &m.wizard
	if m.job == "network" {
		m.abortLookup()
	}
	m.downloads.Open = false
	m.downloads.Reset()
	w.Problem, w.FailedKind = m.downloads.ReturnProblem, m.downloads.ReturnFailure
	// Closing the editor restores the saved route. Drop any validation error
	// that belonged to the discarded inline address.
	if w.Inline && w.FailedKind == "save-network" {
		w.Problem, w.FailedKind = "", ""
	}
	w.Focus, w.Scroll, w.Reveal = m.downloads.ReturnFocus, 0, true
	if m.page == "settings" && m.focus == "network" {
		m.revealContentFocus()
	}
	// Recheck the version if the dialog interrupted its query or a new route
	// was saved after a lookup failure. Installation still needs its own action.
	if m.downloads.ResumeVersionCheck && !m.quitting {
		m.downloads.ResumeVersionCheck = false
		if w.Step == core.Manage {
			return m.checkCoreUpdate()
		}
		return m.checkInstallVersion()
	}
	return nil
}

func (m *Model) probeDownloads() tea.Cmd {
	w := &m.wizard
	cfg := m.downloads.Saved.WithRoute(m.downloads.Draft)
	if err := cfg.Validate(); err != nil {
		m.downloadFieldError(err)
		return nil
	}
	m.downloadDraftChanged()
	ctx := m.newJob("network")
	selection := m.wizard.Selection()
	r := w.Release
	if r.Asset == "" && w.CachedSelection == selection {
		r = w.CachedRelease
	}
	version, file := m.downloads.Start(ctx, m.backend, m.id, selection, r, cfg, m.locale)
	return tea.Batch(version, m.spinner.Tick, file)
}

func (m *Model) handleDownloadResult(v downloads.Result) tea.Cmd {
	route := &m.downloads
	cmd := route.Accept(m.opCtx, m.backend, v, m.locale)
	if route.Pending <= 0 {
		m.busy = false
		m.job = ""
		if m.cancel != nil {
			m.cancel()
		}
		m.message = m.tr("wizard.network.completed")
	}
	return cmd
}
