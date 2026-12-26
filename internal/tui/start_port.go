package tui

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Consume an actionable start conflict in the originating view only. A failed
// readback or a newer service observation must not offer to change a live port.
func (m *Model) handleStartPortResult(v resultMsg, cancelled bool) bool {
	op := &m.notification.operation
	if op.Key != "service.start" && op.Key != "terminal-proxy" {
		return false
	}
	if m.network.Open && m.network.StartConflict != nil && m.network.Step == "starting" {
		m.closeNetwork()
		op.Dialog = false
	}
	var conflict *app.StartPortConflict
	if cancelled || m.quitting || !errors.As(v.err, &conflict) || !v.hasSnapshot || !m.canChooseStartPort() ||
		op.Page != m.page || m.feedbackDialogOpen() || m.menu.IsOpen() || m.notification.Panel.Open {
		return false
	}
	p := network.New()
	p.Open, p.Kind, p.Step = true, "startPort", "choose"
	p.StartConflict, p.ReturnFocus = conflict, m.focus
	p.StartTerminal = op.Key == "terminal-proxy"
	p.Focus = "ports.cancel"
	p.Current = m.snapshot.RuntimeSettings
	m.network = p
	if w := m.completedInstall; w != nil && w.StartRequest == v.id {
		w.StartRequest, w.StartError = 0, ""
	}
	// The dialog now owns this decision. A working toast from the preceding
	// Start attempt must not outlive it.
	if i := m.notification.Index(op.ID, op.Key); i >= 0 && m.notification.Items[i].Kind == "working" {
		m.dismissNotificationID(m.notification.Items[i].ID)
	}
	m.message, m.failure = "", ""
	return true
}

func (m *Model) canChooseStartPort() bool {
	control, _ := corestatus.Control(m.snapshot, m.locale, "", false, false)
	return m.snapshotReady && !m.snapshotStale && control.Toggle.Enabled() && !control.Toggle.On
}

func (m *Model) reconcileStartPort() {
	if m.network.Open && m.network.StartConflict != nil && !m.busy && !m.canChooseStartPort() {
		m.closeNetwork()
	}
}

func (m *Model) startPortDocument(d *modal.Document) []modal.Action {
	p := &m.network
	buttons := []modal.Action{{ID: "ports.cancel", Label: m.tr("ports.cancel")}}
	switch p.Step {
	case "starting":
		d.Line(m.spinner.View() + " " + m.message)
	case "edit":
		d.Field("ports.mixed", m.tr("network.terminalConfig.port"), "1–65535", &p.Mixed, p.Focus, widget.IconClear)
		d.Blank()
		buttons = []modal.Action{{ID: "ports.back", Label: m.tr("ports.back")}, {ID: "ports.start", Label: m.networkEditor().StartPortLabel()}}
	case "choose":
		d.Line(theme.Render(m.localizeError(p.StartConflict.Err), theme.Warning, modalBackground, false))
		d.Blank()
		buttons = append(buttons, modal.Action{ID: "ports.manual", Label: m.tr("ports.startConflict.manual")})
		if port := p.StartConflict.SuggestedPort; port != 0 {
			d.Pair(m.tr("ports.startConflict.suggested"), strconv.Itoa(port))
			d.Line(m.tr("ports.startConflict.persist"))
			buttons = append(buttons, modal.Action{ID: "ports.start", Label: m.networkEditor().StartPortLabel()})
		} else {
			d.Line(m.tr("ports.startConflict.noCandidate"))
		}
	}
	return buttons
}

func (m *Model) startPortProposal() (app.RuntimeSettings, bool) {
	p := &m.network
	mixed, err := strconv.Atoi(strings.TrimSpace(p.Mixed.Value()))
	if err != nil || mixed < 1 || mixed > 65535 {
		return m.network.InvalidPortField("ports.mixed", m.tr("ports.validation.range", m.tr("ports.proxy_port")))
	}
	s := p.Current
	s.MixedPort = mixed
	endpoints := s.ListenerEndpoints()
	for i, ep := range endpoints {
		for _, other := range endpoints[:i] {
			if ep.Conflicts(other) {
				return m.network.InvalidPortField("ports.mixed", m.tr("ports.validation.distinct"))
			}
		}
	}
	p.Mixed.Err = nil
	return s, true
}

func (m *Model) startPortAction(id string) tea.Cmd {
	p := &m.network
	if p.StartConflict == nil || m.busy || m.quitting {
		return nil
	}
	switch id {
	case "ports.cancel":
		m.closeNetwork()
	case "ports.back":
		if p.Step == "edit" {
			p.Step, p.Focus, p.Problem = "choose", "ports.manual", ""
			p.Viewport.GotoTop()
		}
	case "ports.manual":
		if p.Step == "choose" {
			p.Step, p.Focus, p.Problem, p.Reveal = "edit", "ports.mixed", "", true
			if p.Mixed.Value() == "" && p.StartConflict.SuggestedPort != 0 {
				p.Mixed.SetValue(strconv.Itoa(p.StartConflict.SuggestedPort))
			}
			p.Mixed.Err = nil
			return p.Mixed.Focus()
		}
	case "ports.mixed":
		if p.Step == "edit" {
			p.Focus, p.Reveal = id, true
			return textinput.Blink
		}
	case "ports.start":
		conflict := p.StartConflict
		port := conflict.SuggestedPort
		if p.Step == "edit" {
			settings, valid := m.startPortProposal()
			if !valid {
				return nil
			}
			port = settings.MixedPort
		} else if p.Step != "choose" || port == 0 {
			return nil
		}
		backend := m.backend
		p.Step, p.Focus, p.Problem = "starting", "ports.cancel", ""
		if p.StartTerminal {
			// Never restart a core stopped by another client after this retry.
			return m.startTerminalProxy(conflict, port)
		}
		cmd := m.beginServiceCommand("start", func(ctx context.Context) error {
			return backend.StartWithPort(ctx, conflict, port)
		})
		if m.completedInstall != nil {
			m.completedInstall.StartRequest = m.id
			m.notification.operation.Inline = true
		}
		return cmd
	}
	return nil
}
