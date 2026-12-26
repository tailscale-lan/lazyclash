package tui

import (
	"net"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) activationCommand(d *modal.Document, command string) {
	// Preserve spaces inside quoted paths, including at a soft line break.
	for line := range strings.SplitSeq(ansi.Hardwrap(layout.Clean(command), d.Width, true), "\n") {
		d.Lines = append(d.Lines, theme.Render(line, theme.Info, modalBackground, false))
	}
	m.appendInlineCopy(d, "terminal.copyActivation")
}

func (m *Model) appendInlineCopy(d *modal.Document, id string) {
	button := m.networkEditor().CopyButton(id, true)
	face := button.Lines[0]
	x := ansi.StringWidth(d.Lines[len(d.Lines)-1])
	if x+ansi.StringWidth(face) > d.Width {
		d.Blank()
		x = 0
	}
	y := len(d.Lines) - 1
	d.Lines[y] += face
	for _, hit := range button.Targets {
		hit.X, hit.Y = x, y
		d.Targets = append(d.Targets, hit)
	}
}

// Reuse the proxy editor, but only stage its mixed port. The terminal
// dialog owns the baseline and the single preflight/apply transaction.
func (m *Model) openTerminalPorts() {
	if !m.network.Open || m.network.Kind != "terminal" || m.network.Step != "edit" ||
		m.quitting || !m.snapshot.Installed || !m.navigationOptions().networkView().CanConfigure() {
		return
	}
	parent := m.network
	parent.Focus, parent.Reveal = "terminal.ports", true
	p := network.New()
	p.Open, p.Kind, p.Step, p.Reveal = true, "proxy", "edit", true
	p.Parent, p.Current = &parent, parent.TerminalProposal()
	m.network = p
	m.networkEditor().InitAccess()
}

func (m *Model) terminalPortLabel(port int) string {
	if port == 0 {
		return m.tr("access.disabled")
	}
	return strconv.Itoa(port)
}

func (m *Model) terminalPortChange(d *modal.Document) {
	p := &m.network
	if p.Current.MixedPort != p.Terminal.MixedPort {
		d.Value(m.tr("access.mixed"), m.tr("ports.portChange", m.terminalPortLabel(p.Current.MixedPort), m.terminalPortLabel(p.Terminal.MixedPort)))
	}
}

func (m *Model) terminalReview(d *modal.Document) {
	t := &m.network.Terminal
	m.terminalPortChange(d)
	if t.OriginalDefault != t.DefaultEnabled {
		d.Value(m.tr("network.terminalConfig.default"), m.terminalDefaultLabel(t.DefaultEnabled))
	}
}

func (m *Model) terminalEndpoint(d *modal.Document) {
	// Never present a configured or staged listener as a live address.
	port := m.manualProxy().Port
	view := m.navigationOptions().networkView()
	if !view.HasAutomaticTerminal() {
		if port > 0 {
			d.Blank()
		}
		m.manualAddressControls(d)
		m.manualViewControls(d)
	} else if port > 0 {
		d.Value(m.tr("ports.proxy_address"), net.JoinHostPort(proxy.Host, strconv.Itoa(port)))
	} else if !networkview.TerminalAuthMismatch(m.snapshot) {
		d.Value(m.tr("ports.proxy_address"), m.tr(view.ManualStatusKey()))
	}
	if saved := m.network.Current.MixedPort; saved != m.network.Terminal.MixedPort {
		m.terminalPortChange(d)
	} else if port == 0 || saved != port {
		d.Value(m.tr("network.terminalConfig.savedPort"), m.terminalPortLabel(saved))
	}
	if m.snapshot.Installed && view.CanConfigure() {
		d.Blank()
		m.modalRows().Choice(d, "terminal.ports", m.tr("settings.proxyPorts"), m.network.Focus, "", " "+m.icons().Slot(widget.IconDetail))
	}
}

func (m *Model) terminalConfigFields(d *modal.Document) {
	status := m.snapshot.TerminalProxy
	if status.Shell != "" {
		d.Value(m.tr("network.terminalConfig.shell"), status.Shell)
	}
	view := m.navigationOptions().networkView()
	issue := view.TerminalIssue()
	state := status.State
	if state == "" {
		state = "unsupported"
	}
	switch {
	case view.StateUnavailable:
		d.Value(m.tr("network.terminalConfig.state"), m.tr("dashboard.status.unknown"))
	case networkview.TerminalAuthMismatch(m.snapshot):
		d.Value(m.tr("network.terminalConfig.state"), m.tr("dashboard.network.error"))
		d.Line(theme.Render(m.tr("network.terminalConfig.authMismatch"), theme.Error, modalBackground, false))
		d.Line(m.tr("network.terminalConfig.checkConfig"))
	case issue.Reason != "":
		d.Value(m.tr("network.terminalConfig.state"), m.tr(issue.Reason))
		if issue.Help != "" {
			d.Line(m.tr(issue.Help))
		}
	case state == "unsupported":
		d.Value(m.tr("network.terminalConfig.state"), m.tr(view.ManualStatusKey()))
	case status.RevisionOnly:
		label := m.terminalDefaultLabel(status.Desired)
		d.Value(m.tr("network.terminalConfig.state"), m.tr("terminal.state.unchanged", label))
	default:
		d.Value(m.tr("network.terminalConfig.state"), m.tr("terminal.state."+state))
	}
	if m.snapshot.TerminalAuthRequired && m.snapshot.RuntimeSettings.ProxyUserCount > 0 && state != "unsupported" {
		d.Line(m.tr("network.terminalConfig.authHelp"))
	}
	if detail := view.TerminalDiagnostic(); detail != "" {
		d.Line(layout.Clean(detail))
	}
	if command := networkview.ActivationCommand(status); command != "" {
		d.Blank()
		m.activationCommand(d, command)
		d.Hint(m.tr("terminal.activation"))
		d.Blank()
	}
	p := &m.network
	if m.canUpdateTerminalIntegration() {
		d.Control("terminal.updateIntegration", m.tr("dashboard.network.updateIntegration"), p.Focus, widget.ButtonModalSecondary)
	}
	m.terminalEndpoint(d)
	d.Blank()
	m.networkEditor().ControlSwitch(d, "terminal.default", m.tr("network.terminalConfig.default"), p.Terminal.DefaultEnabled)
	d.Hint(m.tr("network.terminalConfig.defaultHelp"))
}
