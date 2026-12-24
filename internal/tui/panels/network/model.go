package network

import (
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Model owns one editable network dialog, including its uncommitted plan.
type Model struct {
	Open, Cancelling, Applied bool
	Kind                      string
	StartConflict             *app.StartPortConflict
	StartTerminal             bool
	SaveWarnings              []string
	Core                      *CoreDraft
	Access                    accessDraft
	Terminal                  TerminalDraft
	BypassOriginal            proxy.BypassRules
	SystemBypassChanged       bool
	BypassPending             bool // Allow saving again until the core has the saved list.
	TUN                       TUNDraft
	Step, Focus, ReturnFocus  string
	PointerFocus              widget.PointerFocus
	Controls                  []string
	Mixed                     textinput.Model
	Current                   app.RuntimeSettings
	Plan                      app.RuntimeSettingsPlan
	Result                    app.RuntimeSettingsResult
	Parent                    *Model // Terminal dialog suspended by the proxy-port editor or account picker.
	CopyTarget                *CopyTarget
	PendingLANToggle          *bool
	PendingControlToggle      *bool
	Problem, RefreshError     string
	Viewport                  viewport.Model
	BodyBounds                layout.Region
	Reveal                    bool
}

func (p *Model) ApplyLabelKey() string {
	if p.Core != nil || p.Plan.RestartRequired {
		return "ports.apply_restart"
	}
	return "ports.apply"
}

func New() Model {
	input := textinput.New()
	input.SetVirtualCursor(false)
	input.CharLimit = 16
	widget.StyleInput(&input, theme.InputBackground, false)
	view := viewport.New()
	view.SoftWrap = false
	return Model{Mixed: input, Focus: "ports.mixed", Viewport: view}
}

// The editor uses the current language, terminal dimensions and controls.
// A saved or suspended model does not retain presentation state from an old frame.
type Editor struct {
	Panel     *Model
	Rows      modal.Rows
	Locale    i18n.Localizer
	Height    int
	Shape     widget.Shape
	TUN, Busy bool
}

type TUNDraft struct {
	Original, Enabled bool
}

func (d TUNDraft) Changed() bool {
	return d.Enabled != d.Original
}

// Changed compares pending input to the saved values, including invalid text.
func (p *Model) Changed() bool {
	switch p.Kind {
	case "terminal":
		return p.Terminal.Changed(p.Current.MixedPort)
	case "bypass":
		values, _, err := p.BypassValues()
		return err != nil || values != p.BypassOriginal
	case "tun":
		return p.TUN.Changed()
	case "auth":
		prefixes, err := p.AuthPrefixes()
		return err != nil || p.AuthChanged(prefixes)
	case "lan":
		address := p.Access.Inputs[BindAddressID]
		return address != nil && (address.Value() != p.Current.ConfiguredBindAddress() || p.Access.AllowLAN != p.Current.AllowLAN)
	case "rules":
		allowed, denied := p.Textarea(AllowedNetworksID), p.Textarea(DeniedNetworksID)
		return allowed != nil && allowed.Value() != p.Current.LANAllowedIPs ||
			denied != nil && denied.Value() != p.Current.LANDisallowedIPs
	case "proxy", "control":
		values := accessValues(p.Current)
		values["ports.secret"] = p.Access.SavedSecret
		for id, field := range p.Access.Inputs {
			if field.Value() != values[id] {
				return true
			}
		}
		if p.Kind == "proxy" {
			return p.Access.Inputs != nil && p.Mixed.Value() != optionalPort(p.Current.MixedPort)
		}
		origins := p.Textarea("ports.origins")
		return origins != nil && (origins.Value() != p.Current.AllowedOrigins || p.Access.Private != p.Current.AllowPrivateNetwork ||
			p.Access.ControlEnabled != p.Current.ExternalControlEnabled())
	}
	return false
}
