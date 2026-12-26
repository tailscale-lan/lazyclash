package tui

import (
	"slices"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) networkDocument(width int) (modal.Document, []modal.Action, string) {
	p := &m.network
	if p.Kind == "tun" {
		return m.networkTUNDocument(width)
	}
	d := modal.Document{Icons: m.icons(), Pointer: m.network.PointerFocus, Locale: m.locale, Width: width, Hover: m.hover, Plain: m.lowColor(), Busy: m.busy}
	if p.StartConflict != nil {
		buttons := m.startPortDocument(&d)
		return d, buttons, ""
	}
	if p.Kind == "bypass" {
		if p.Step == "result" {
			buttons := m.bypassResult(&d)
			return d, buttons, ""
		}
		buttons := m.bypassDocument(&d)
		return d, buttons, ""
	}
	if p.Kind == "system" {
		buttons := m.systemProxyDocument(&d)
		return d, buttons, ""
	}
	buttons := []modal.Action{{ID: "ports.cancel", Label: m.tr("ports.cancel")}}
	if p.Kind == "copyProxy" {
		m.proxyCopyAccounts(&d)
		return d, buttons, ""
	}
	subtitle := m.tr("ports.edit")
	switch p.Step {
	case "loading":
		subtitle = m.tr("ports.loading")
		d.Line(m.spinner.View() + m.tr("ports.loading_current"))
	case "preparing":
		subtitle = m.tr("ports.checking")
		d.Label(m.tr("ports.checking_title"))
		d.Line(m.spinner.View() + m.tr("ports.checking_detail"))
	case "edit":
		if p.Core != nil {
			m.networkEditor().CoreFields(&d)
		} else if p.EditingAccess() {
			if p.Kind == "proxy" {
				_, reviewable := m.networkEditor().PortProposal()
				d.Disabled = func(id string) bool { return id == "ports.save" && !reviewable }
			}
			m.networkEditor().AccessFields(&d)
			if p.Kind == "rules" {
				buttons = append(buttons, modal.Action{ID: "ports.rulesReset", Label: m.tr("access.rulesReset")})
			}
		} else {
			m.terminalConfigFields(&d)
			subtitle = ""
			d.Disabled = func(id string) bool {
				return id == "ports.save" && !p.Terminal.Changed(p.Current.MixedPort)
			}
		}
		buttons = append(buttons, modal.Action{ID: "ports.save", Label: m.networkEditor().SaveLabel()})
	case "review":
		subtitle = m.tr("ports.confirmSave")
		for _, key := range p.SaveWarnings {
			d.Line(theme.Render(m.tr(key), theme.Warning, modalBackground, false))
		}
		if p.Core == nil && !p.Plan.Active {
			d.Line(m.tr("ports.stopped_boundary"))
		}
		d.Blank()
		if slices.Contains(p.SaveWarnings, "ports.openLAN") {
			m.networkEditor().ReviewLANExposure(&d)
			d.Blank()
		}
		d.Label(m.tr("ports.reviewed"))
		if p.Core != nil {
			m.networkEditor().CoreReview(&d)
		} else if p.EditingAccess() {
			m.networkEditor().AccessReview(&d)
		} else if p.Kind == "terminal" {
			m.terminalReview(&d)
		}
		buttons = []modal.Action{{ID: "ports.back", Label: m.tr("ports.back_edit")}, {ID: "ports.apply", Label: m.tr(p.ApplyLabelKey())}}
	case "applying":
		subtitle = m.tr("ports.applying")
		d.Label(m.tr("ports.applying_title"))
		if p.Cancelling {
			d.Line(theme.Render(m.tr("ports.restoring"), theme.Warning, modalBackground, false))
		} else {
			d.Line(m.spinner.View() + m.tr("ports.updating"))
		}
		d.Line(m.tr("ports.cancel_boundary"))
	case "stale":
		subtitle = m.tr("ports.unavailable")
		buttons = []modal.Action{{ID: "ports.done", Label: m.tr("ports.done")}}
		d.Line(m.tr("diagnostic.settings.coreEditChanged"))
	case "result":
		subtitle = m.tr("ports.result")
		buttons = []modal.Action{{ID: "ports.done", Label: m.tr("ports.done")}}
		if p.Applied && p.Core != nil {
			d.Line(theme.Render(m.tr("settings.coreSaved", m.tr(p.Kind)), theme.Success, modalBackground, false))
		} else if p.Applied {
			d.Line(theme.Render(m.tr("ports.applied"), theme.Success, modalBackground, false))
			switch {
			case p.Result.Restarted:
				d.Line(m.tr("ports.restarted"))
			case p.Result.HotApplied:
				d.Line(m.tr("ports.hot_applied"))
			case p.Kind == "terminal" && p.Terminal.OriginalDefault != p.Terminal.DefaultEnabled:
				d.Value(m.tr("network.terminalConfig.default"), m.terminalDefaultLabel(p.Terminal.DefaultEnabled))
			case p.Kind == "control" && p.Result.Changed && p.Result.Settings.ExternalControlPaused:
				d.Line(m.tr("access.pausedChanges"))
			case p.Result.Changed:
				d.Line(m.tr("ports.stopped"))
			default:
				d.Line(m.tr("ports.unchanged"))
			}
		} else {
			d.Line(theme.Render(m.tr("ports.incomplete"), theme.Error, modalBackground, false))
			d.Line(m.tr("ports.retry_boundary"))
			buttons = append(buttons, modal.Action{ID: "ports.retry", Label: m.tr("ports.retry")})
		}
		if p.RefreshError != "" {
			d.Line(theme.Render(p.RefreshError, theme.Warning, modalBackground, false))
		}
	case "load-error":
		subtitle = m.tr("ports.unavailable")
		d.Line(m.tr("ports.settings_unavailable"))
		buttons = append(buttons, modal.Action{ID: "ports.retry", Label: m.tr("ports.retry")})
	}
	if p.Cancelling && p.Step != "applying" {
		d.Line(theme.Render(m.tr("ports.cancelling"), theme.Warning, modalBackground, false))
	}
	return d, buttons, subtitle
}

func (m *Model) renderNetwork(base string) (string, []layout.Region) {
	if m.network.CopyTarget != nil && !m.currentCopyTarget(m.network.CopyTarget, m.network.Parent) {
		m.network = *m.network.Parent
	}
	p := &m.network
	if p.HasPendingDraft() {
		p.InvalidateStaleDraft(m.snapshot.Installed, m.snapshot.Generation, m.locale)
	}
	p.ResetBounds()
	w, h := m.width, m.modalHeight()
	floating := p.Kind != "" || m.canFloatDocument()
	if p.Kind != "" {
		w, h = p.DialogWidth(w, networkview.ActivationCommand(m.snapshot.TerminalProxy), m.icons()), m.height-2
	} else if floating {
		w, h = min(78, w-12), h-4
	}
	if w < 20 || h < 10 {
		p.SuspendLayout()
		label := m.resizeDialogMessage()
		if m.busy {
			label = m.tr("ports.loading_message")
			if p.Cancelling {
				label = m.tr("model.canceling")
			}
		}
		if p.Kind == "" {
			return m.renderModalNotice(label)
		}
		label = layout.Crop(label, max(1, m.width-2))
		surface := m.newModalSurface(ansi.StringWidth(label), 1)
		surface.Put(0, 0, label)
		return surface.Render(base), nil
	}
	inset := p.DialogInset(w)
	inner := w - 2*inset
	doc, buttons, subtitle := m.networkDocument(inner)
	if !m.busy && p.ReconcileFocus(doc, buttons) {
		doc, buttons, subtitle = m.networkDocument(inner)
	}
	doc.Busy = m.busy
	dialog := p.LayoutDialog(doc, buttons, h, floating)
	surface := m.newModalSurface(w, dialog.Height)
	hits, offscreen := p.DrawDialog(surface, dialog, inset, subtitle, m.modalRows(), m.navigationOptions().networkView().TUNSettingsTitleKey())
	if offscreen.Tooltip.Owner != "" {
		m.tooltip.offscreen = offscreen
	}
	return surface.Render(base), hits
}

func (m *Model) networkEditor() network.Editor {
	return network.Editor{
		Panel: &m.network, Rows: m.modalRows(), Locale: m.locale,
		Height: m.height, Shape: m.controlShape(), TUN: m.snapshot.TUN, Busy: m.busy,
	}
}
