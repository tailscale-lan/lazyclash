package network

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// A background snapshot can remove the focused action while the modal is
// open. Prefer the matching restore action if the shell still supports it.
func (p *Model) ReconcileFocus(doc modal.Document, buttons []modal.Action) bool {
	if strings.HasPrefix(p.Focus, "notification.close.") || p.Kind != "system" && !(p.Kind == "terminal" && p.Step == "edit" && strings.HasPrefix(p.Focus, "terminal.")) {
		return false
	}
	available := func(id string) bool {
		return slices.ContainsFunc(doc.Targets, func(h layout.Region) bool { return h.ID == id }) ||
			slices.ContainsFunc(buttons, func(b modal.Action) bool { return b.ID == id })
	}
	if available(p.Focus) {
		return false
	}
	switch {
	case p.Focus == "terminal.viewApply" && available("terminal.viewRestore"):
		p.Focus = "terminal.viewRestore"
	case available("terminal.copyRestore"):
		p.Focus = "terminal.copyRestore"
	default:
		p.Focus = "ports.cancel"
	}
	p.Reveal = true
	return true
}

func (m Editor) CopyButton(id string, enabled bool) layout.Block {
	enabled = enabled && !m.Busy
	face := widget.Button(m.Rows.Icons.Glyph(widget.IconCopy), widget.ButtonOptions{
		Kind: widget.ButtonIcon, Compact: true, Surface: theme.ModalBackground, Plain: m.Rows.Plain,
		Focused: m.Panel.PointerFocus.Keyboard(m.Panel.Focus) == id, Hovered: m.Rows.Hover == id, Disabled: !enabled,
	})
	button := layout.Block{Lines: []string{face}}
	if enabled {
		hit := layout.Region{ID: id, W: ansi.StringWidth(face), H: 1}
		tip := "tooltip.copy"
		if id == "terminal.copyCredentialHTTP" || id == "terminal.copyCredentialSOCKS" {
			// The copied address includes credentials not shown in the endpoint.
			tip = CopyHint(id)
		}
		button.Targets = []layout.Region{hit.WithTooltip(tip)}
	}
	return button
}

type TerminalDraft struct {
	MixedPort                       int
	OriginalDefault, DefaultEnabled bool
}

func (t *TerminalDraft) Changed(savedPort int) bool {
	return t.MixedPort != savedPort || t.OriginalDefault != t.DefaultEnabled
}

func (t *TerminalDraft) Preferences() (app.TerminalPreferences, app.TerminalPreferences) {
	return app.TerminalPreferences{DefaultEnabled: t.OriginalDefault},
		app.TerminalPreferences{DefaultEnabled: t.DefaultEnabled}
}

func (p *Model) TerminalProposal() app.RuntimeSettings {
	next := p.Current
	next.MixedPort = p.Terminal.MixedPort
	return next
}

func (p *Model) StagingTerminalPort() bool {
	return p.Kind == "proxy" && p.Parent != nil
}

func (p *Model) StageTerminalPort(port int) bool {
	if !p.StagingTerminalPort() {
		return false
	}
	p.Parent.Terminal.MixedPort, p.Parent.Problem = port, ""
	return true
}
