package tui

import (
	"context"
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) bypassPreview(scope proxy.BypassScope) app.BypassPreview {
	if scope == proxy.SystemBypass {
		return m.snapshot.SystemProxy.Bypass
	}
	return m.snapshot.TerminalBypass
}

func (m *Model) bypassDocument(d *modal.Document) []modal.Action {
	p := &m.network
	if p.Step == "load-error" {
		d.Line(m.tr("access.listTooLong"))
		return []modal.Action{{ID: "ports.cancel", Label: m.tr("profiles.close")}}
	}
	rules, invalid, err := p.BypassValues()
	d.Disabled = func(id string) bool {
		return id == "ports.save" && (err != nil || rules == p.BypassOriginal && !p.BypassPending)
	}
	field := func(scope proxy.BypassScope, id string) {
		height := 3
		if m.height < network.BypassFullHeight {
			height = 2
		}
		if area := p.Textarea(id); area.Height() != height {
			area.SetHeight(height)
		}
		m.networkEditor().Textarea(d, id, invalid == scope)
		if invalid == scope {
			d.Line(theme.Render(m.localizeError(err), theme.Error, modalBackground, false))
			if p.Focus == id {
				d.FocusedRowEnd = len(d.Lines)
			}
		}
	}
	d.Label(m.tr(network.BypassField))
	d.Hint(m.tr("bypass.help.common"))
	field(proxy.CommonBypass, network.BypassField)
	m.bypassDefaults(d)
	d.Blank()
	// The shared rules cover both lists. Older specific entries stay editable
	// until they are cleared, because they are still applied.
	specific := func(scope proxy.BypassScope, section, id, value string) {
		if !p.HasSpecificBypass(section) {
			return
		}
		summary := m.tr("bypass.none")
		if invalid == scope {
			summary = m.tr("bypass.invalid")
		} else if count := proxy.BypassCount(value); count > 0 {
			summary = m.tr("bypass.count", count)
		}
		expanded := p.Access.Sections[section]
		m.modalRows().Disclosure(d, section, m.tr(section), summary, expanded, m.network.Focus)
		if expanded {
			d.Hint(m.tr("bypass.help." + string(scope)))
			field(scope, id)
			m.bypassDetails(d, scope, rules.For(scope), err == nil)
			if p.Focus == section || p.Focus == id {
				d.FocusedRowEnd = len(d.Lines)
			}
		}
	}
	specific(proxy.TerminalBypass, network.TerminalBypassSection, network.TerminalBypassField, rules.TerminalBypass)
	specific(proxy.SystemBypass, network.SystemBypassSection, network.SystemBypassField, rules.SystemBypass)
	return []modal.Action{{ID: "ports.cancel", Label: m.tr("ports.cancel")}, {ID: "ports.save", Label: m.tr("profile_settings.save")}}
}

func (m *Model) bypassDefaults(d *modal.Document) {
	label := m.tr("bypass.defaults")
	defaults := strings.ReplaceAll(proxy.Bypass, ",", ", ")
	action := widget.Join(2,
		m.networkEditor().TextAction("bypass.lan", m.tr("bypass.lan"), theme.Accent, !m.busy),
		m.networkEditor().TextAction("bypass.china", m.tr("bypass.china"), theme.Accent, !m.busy))
	info := theme.Render(label, theme.Muted, modalBackground, false) + "  " + defaults
	gap := d.Width - ansi.StringWidth(info) - ansi.StringWidth(action.Lines[0])
	if gap >= 2 {
		network.AppendAccessFields(d, gap, layout.Block{Lines: []string{info}}, action)
		return
	}
	if ansi.StringWidth(action.Lines[0]) <= d.Width {
		network.AppendAccessFields(d, 0, action)
	} else {
		for _, id := range []string{"bypass.lan", "bypass.china"} {
			d.Control(id, m.tr(id), m.network.Focus, widget.ButtonModalSecondary)
		}
	}
	d.Blank()
	d.Value(label, defaults)
}

func (m *Model) bypassDetails(d *modal.Document, scope proxy.BypassScope, value string, valid bool) {
	preview := m.bypassPreview(scope)
	available := scope != proxy.SystemBypass || m.snapshot.Capabilities.SystemProxy.Supported
	row := func(label, value string) {
		if d.Width < 48 || m.height < network.BypassFullHeight {
			d.Value(label, value)
			return
		}
		d.PreferGap()
		d.ReviewRow(label, value)
	}
	show := func(key, list string) {
		switch list {
		case "":
			list = m.tr("bypass.none")
		case proxy.Bypass:
			if !preview.Hidden && !preview.Reversed {
				list = m.tr("bypass.defaultsOnly")
			}
		}
		label := m.tr(key)
		value := strings.ReplaceAll(list, ",", ", ")
		if key == "bypass.reversed" {
			// Keep the exception direction together above the destinations.
			d.PreferGap()
			d.Hint(label)
			d.Line(layout.Clean(value))
			return
		}
		row(label, value)
	}
	if m.height >= network.BypassFullHeight {
		d.Blank()
	}
	if available && preview.Inherited != "" {
		show("bypass.inherited", preview.Inherited)
	}
	matches := false
	if valid {
		effective := preview.Effective(scope, value)
		show("bypass.effective", effective)
		// Partial observations and reverse exception lists cannot confirm a match.
		matches = !preview.Hidden && !preview.Reversed && preview.Current == effective
		if effective == "*" {
			d.Line(theme.Render(m.tr("bypass.all"), theme.Warning, modalBackground, false))
		}
	}
	if available {
		key := "bypass.current." + string(scope)
		switch {
		case preview.Reversed:
			show("bypass.reversed", preview.Current)
		case matches:
			row(m.tr(key), m.tr("bypass.matches"))
		default:
			show(key, preview.Current)
		}
	} else {
		d.Hint(m.tr("bypass.offline"))
	}
	if preview.Hidden {
		d.Line(m.tr("bypass.hidden"))
	}
	if scope == proxy.TerminalBypass && !matches {
		key := "bypass.terminalTiming"
		if shellproxy.ManualShell(m.snapshot.TerminalProxy.Shell) {
			key = "bypass.manualTiming"
		}
		if m.height >= network.BypassFullHeight {
			d.Blank()
		}
		d.Hint(m.tr(key))
	}
}

func (m *Model) bypassAction(id string) tea.Cmd {
	p := &m.network
	if id == "bypass.refresh" && p.Open && p.Kind == "bypass" && p.Step == "result" && !m.quitting {
		ctx := m.newJob("ports-bypass-refresh")
		jobID, backend, applied := m.id, m.backend, p.Applied
		return tea.Batch(func() tea.Msg {
			// A user-requested retry remains cancellable and never repeats the write.
			read, cancel := context.WithTimeout(ctx, stateRefreshTimeout)
			defer cancel()
			snapshot, err := backend.Snapshot(read)
			return networkMsg{id: jobID, kind: "bypass-refresh", saveOutcome: observedSave(applied, snapshot, err)}
		}, m.spinner.Tick)
	}
	if !p.Open || p.Kind != "bypass" || p.Step != "edit" {
		return nil
	}
	if area := p.Textarea(id); area != nil {
		p.Focus, p.Reveal = id, true
		return area.Focus()
	}
	switch id {
	case network.TerminalBypassSection, network.SystemBypassSection:
		if !p.HasSpecificBypass(id) {
			return nil
		}
		p.Access.Sections[id] = !p.Access.Sections[id]
		p.Focus, p.Reveal = id, true
	case "bypass.lan", "bypass.china":
		entries := proxy.PrivateNetworks
		if id == "bypass.china" {
			entries = proxy.ChinaBypass
		}
		field := p.Textarea(network.BypassField)
		// Preserve the draft, including invalid text that still needs correction.
		existing := strings.Split(proxy.MergeBypass(field.Value()), ",")
		var missing []string
		for _, entry := range strings.Split(entries, ",") {
			if !slices.Contains(existing, entry) {
				missing = append(missing, entry)
			}
		}
		if len(missing) > 0 {
			lines := strings.TrimSpace(field.Value())
			if lines != "" {
				lines += "\n"
			}
			field.SetValue(lines + strings.Join(missing, "\n"))
			p.Problem = ""
		}
	}
	return nil
}

func (m *Model) saveBypass() tea.Cmd {
	p := &m.network
	if p.Step != "edit" {
		return nil
	}
	value, invalid, err := p.BypassValues()
	if err != nil {
		p.Focus, p.Reveal = network.BypassField, true
		switch invalid {
		case proxy.TerminalBypass:
			p.Focus, p.Access.Sections[network.TerminalBypassSection] = network.TerminalBypassField, true
		case proxy.SystemBypass:
			p.Focus, p.Access.Sections[network.SystemBypassSection] = network.SystemBypassField, true
		}
		return nil
	}
	original, backend := p.BypassOriginal, m.backend
	if value == original && !p.BypassPending {
		return nil
	}
	p.SystemBypassChanged = value.For(proxy.SystemBypass) != original.For(proxy.SystemBypass)
	ctx := m.newJob("ports-bypass")
	jobID := m.id
	return tea.Batch(func() tea.Msg {
		err := backend.SaveBypassRules(ctx, original, value)
		// Shell and desktop synchronization runs after the preference commit.
		issue, ok := errors.AsType[*diag.Error](err)
		committed := err == nil || ok && issue.Code == "bypass.sync"
		return networkMsg{id: jobID, kind: "bypass", savedBypass: value, err: err,
			saveOutcome: observeSave(ctx, backend, committed)}
	}, m.spinner.Tick)
}

func (m *Model) acceptBypass(msg networkMsg) {
	p := &m.network
	p.Applied = msg.committed
	if msg.kind == "bypass" {
		if p.Applied {
			p.BypassOriginal = msg.savedBypass
		}
		p.Problem = m.localizeError(msg.err)
		if !p.Applied {
			p.Problem = m.tr("bypass.writeFailed", p.Problem)
		}
	}
	p.RefreshError = ""
	if msg.snapshot == nil {
		p.RefreshError = m.tr("bypass.refreshFailed", m.localizeError(msg.refreshError))
	} else if !p.Applied {
		p.Step, p.Focus = "edit", network.BypassField
		return
	} else if msg.snapshot.BypassRules != p.BypassOriginal {
		p.RefreshError = m.tr("bypass.stale")
	} else if desktop := msg.snapshot.SystemProxy; msg.err == nil && (!p.SystemBypassChanged || desktop.State != "error" && (desktop.State != "on" || desktop.BypassApplied())) {
		p.Problem = ""
		m.message = m.bypassStatus()
		m.closeNetwork()
		return
	}
	p.Step, p.Focus = "result", "ports.cancel"
	p.Viewport.GotoTop()
}

func (m *Model) bypassStatus() string {
	if !m.network.SystemBypassChanged || m.snapshotStale || m.network.RefreshError != "" {
		return m.tr("bypass.saved")
	}
	if m.snapshot.SystemProxy.BypassApplied() {
		return m.tr("bypass.confirmed")
	}
	return m.tr("bypass.pending")
}

func (m *Model) bypassResult(d *modal.Document) []modal.Action {
	p := &m.network
	if p.Applied {
		d.Line(m.bypassStatus())
	}
	if p.RefreshError != "" {
		d.Line(theme.Render(p.RefreshError, theme.Warning, modalBackground, false))
	} else if p.SystemBypassChanged && m.snapshot.Capabilities.SystemProxy.Supported {
		m.systemProxyReadback(d)
	}
	return []modal.Action{{ID: "ports.cancel", Label: m.tr("profiles.close")}, {ID: "bypass.refresh", Label: m.tr("bypass.refresh")}}
}
