package network

import (
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	DNSOverrideID = "settings.dnsOverride"
	KeepAliveID   = "settings.tcpKeepAlive"
	CoreEnabledID = "ports.coreEnabled"
	IdleID        = "ports.keepAliveIdle"
	IntervalID    = "ports.keepAliveInterval"
	NameserversID = "ports.nameservers"
	ModePrefix    = "ports.dnsMode."
	IPv6Prefix    = "ports.dnsIPv6."
)

// CoreDraft tracks DNS and keep-alive edits against one installed generation.
type CoreDraft struct {
	generation   string
	original     mihomo.GeneralSettings
	DNS          mihomo.DNSOverride
	savedDNS     mihomo.DNSOverride
	Enabled      bool
	Edit         app.CoreSettingsEdit
	Confirmation *app.CoreRestartConfirmation
}

func (m Editor) coreChoices(prefix string) widget.Segmented {
	options := m.Panel.dnsChoices(prefix, m.Locale)
	options.PointerFocus = m.Panel.PointerFocus
	options.Shape, options.Plain, options.Hovered = m.Shape, m.Rows.Plain, m.Rows.Hover
	return options
}

func (p *Model) dnsChoices(prefix string, locale i18n.Localizer) widget.Segmented {
	options := widget.Segmented{Surface: theme.ModalBackground, Focused: p.Focus, Disabled: !p.Core.Enabled}
	options.Items = []widget.Segment{{ID: prefix, Label: locale.T("dns.inherit")}}
	dns := p.Core.DNS
	if !p.Core.Enabled {
		dns = p.Core.savedDNS
	}
	if prefix == ModePrefix {
		options.Selected = prefix + dns.EnhancedMode
		options.Items = append(options.Items, widget.Segment{ID: prefix + "fake-ip", Label: "Fake-IP"}, widget.Segment{ID: prefix + "redir-host", Label: "Redir-Host"})
	} else {
		options.Selected = prefix + dns.IPv6
		options.Items = append(options.Items, widget.Segment{ID: prefix + "on", Label: locale.T("dashboard.control.on")}, widget.Segment{ID: prefix + "off", Label: locale.T("dashboard.control.off")})
	}
	return options
}

// Tab moves between fields. Arrow keys move within a segmented choice.
// Re-enter each group at its saved choice, even after wrapping on narrow screens.
func (p *Model) dnsTabStop(id string, locale i18n.Localizer) bool {
	for _, prefix := range []string{ModePrefix, IPv6Prefix} {
		if strings.HasPrefix(id, prefix) {
			options := p.dnsChoices(prefix, locale)
			if options.Contains(options.Focused) {
				return id == options.Focused
			}
			return id == options.Selected
		}
	}
	return true
}

func (m Editor) CoreProposal() (app.CoreSettingsEdit, bool) {
	p := m.Panel
	c := p.Core
	edit := app.CoreSettingsEdit{Generation: c.generation}
	if p.Kind == DNSOverrideID {
		next := c.savedDNS
		if c.Enabled {
			area := p.Textarea(NameserversID)
			if area.Err != nil {
				p.Problem = m.Locale.T("access.listTooLong")
				return edit, false
			}
			next = c.DNS
			next.Nameservers = area.Value()
			var err error
			next, err = next.Normalize()
			if err != nil {
				p.Problem, p.Focus, p.Reveal = layout.Clean(m.Locale.Error(err)), NameserversID, true
				return edit, false
			}
		}
		next.Enabled = c.Enabled
		edit.DNS = &next
		return edit, next != c.savedDNS
	}
	k := c.original.KeepAlive()
	k.Enabled = c.Enabled
	if k.Enabled {
		for _, id := range []string{IdleID, IntervalID} {
			input := p.Field(id)
			v := strings.TrimSpace(input.Value())
			if v == "" {
				continue // Clearing a timer retains the saved interval.
			}
			key := "keep-alive-idle"
			if id == IntervalID {
				key = "keep-alive-interval"
			}
			next, err := c.original.With(key, v)
			if err != nil {
				p.Problem, p.Focus, p.Reveal, input.Err = m.Locale.T("keepalive.invalid"), id, true, err
				return edit, false
			}
			if id == IdleID {
				k.Idle = next.KeepAliveIdle
			} else {
				k.Interval = next.KeepAliveInterval
			}
		}
	}
	edit.KeepAlive = &k
	return edit, k != c.original.KeepAlive()
}

func (m Editor) CoreFields(d *modal.Document) {
	p := m.Panel
	c := p.Core
	if p.Kind == KeepAliveID {
		m.ControlSwitch(d, CoreEnabledID, m.Locale.T("keepalive.enable"), c.Enabled)
		d.Blank()
		m.keepAliveInput(d, IdleID, "settings.keepAliveIdle", c.original.KeepAliveIdle)
		d.Blank()
		m.keepAliveInput(d, IntervalID, "settings.keepAliveInterval", c.original.KeepAliveInterval)
		if c.Enabled {
			d.Line(theme.Render(m.Locale.T("keepalive.description"), theme.Muted, theme.ModalBackground, false))
			if p.Focus == IdleID || p.Focus == IntervalID {
				d.FocusedRowEnd = len(d.Lines)
			}
		}
		return
	}
	m.ControlSwitch(d, CoreEnabledID, m.Locale.T("dns.enable"), c.Enabled)
	d.Line(theme.Render(m.Locale.T("dns.description"), theme.Muted, theme.ModalBackground, false))
	if m.TUN {
		d.Line(theme.Render(m.Locale.T("dns.tun"), theme.Warning, theme.ModalBackground, false))
	}
	for _, pair := range [][2]string{{ModePrefix, "dns.mode"}, {IPv6Prefix, "dns.ipv6"}} {
		d.Blank()
		options := m.coreChoices(pair[0])
		label := m.Locale.T(pair[1])
		if room := d.Width - ansi.StringWidth(label) - 2; options.Rows(room) == 1 {
			block := options.Layout(room)
			padded := layout.Pad(label, d.Width-ansi.StringWidth(block.Lines[0]))
			AppendAccessFields(d, 0, layout.Block{Lines: []string{padded}}, block)
		} else {
			d.Line(label)
			AppendAccessFields(d, 0, options.Layout(d.Width))
		}
	}
	d.Blank()
	if c.Enabled {
		label, below := modal.FieldRule(m.Locale.T("dns.upstreams"), m.Locale.T("dns.upstreamRule"), d.Width)
		d.Line(label)
		m.Textarea(d, NameserversID, p.Problem != "" && p.Focus == NameserversID)
		if below != "" {
			d.Line(below)
			if p.Focus == NameserversID {
				d.FocusedRowEnd = len(d.Lines)
			}
		}
		return
	}
	d.Line(m.Locale.T("dns.upstreams"))
	if c.savedDNS.Nameservers == "" {
		d.Line(theme.Render(m.Locale.T("dns.inherit"), theme.Muted, theme.ModalBackground, false))
	} else {
		for upstream := range strings.SplitSeq(c.savedDNS.Nameservers, "\n") {
			d.Line(theme.Render(layout.Clean(upstream), theme.Muted, theme.ModalBackground, false))
		}
	}
}

func (m Editor) keepAliveInput(d *modal.Document, id, key, saved string) {
	label := m.Locale.T(key)
	if !m.Panel.Core.Enabled {
		d.ReviewRow(label, m.Locale.T("settings.seconds", saved))
		return
	}
	p := m.Panel
	v := p.Field(id)
	if p.Focus == id {
		v.Focus()
	} else {
		v.Blur()
	}
	unit := " " + m.Locale.T("keepalive.seconds")
	width := min(16, d.Width-ansi.StringWidth(unit))
	*v = widget.PrepareInput(*v, widget.InputTextWidth(width, 0, false), theme.ModalBackground, v.Err != nil)
	field := widget.Input(*v, widget.InputOptions{
		ID: id, Width: width, Compact: true, Surface: theme.ModalBackground,
		Focused: p.Focus == id, Hovered: m.Rows.Hover == id, Invalid: v.Err != nil,
	})
	available := d.Width - width - ansi.StringWidth(unit)
	if ansi.StringWidth(label)+1 > available {
		d.Line(label)
		label = ""
	}
	AppendAccessFields(d, 0, layout.Block{Lines: []string{layout.Pad(label, available)}}, field, layout.Block{Lines: []string{unit}})
}

func (m Editor) CoreReview(d *modal.Document) {
	edit := m.Panel.Core.Edit
	state := m.Locale.T("dashboard.control.off")
	if k := edit.KeepAlive; k != nil {
		if k.Enabled {
			state = m.Locale.T("dashboard.control.on")
		}
		d.ReviewRow(m.Locale.T(KeepAliveID), state)
		d.ReviewRow(m.Locale.T("settings.keepAliveIdle"), m.Locale.T("settings.seconds", k.Idle))
		d.ReviewRow(m.Locale.T("settings.keepAliveInterval"), m.Locale.T("settings.seconds", k.Interval))
	} else if v := edit.DNS; v != nil {
		if v.Enabled {
			state = m.Locale.T("dashboard.control.on")
		}
		d.ReviewRow(m.Locale.T(DNSOverrideID), state)
		if v.Enabled {
			d.ReviewRow(m.Locale.T("dns.mode"), m.coreChoiceLabel(ModePrefix))
			d.ReviewRow(m.Locale.T("dns.ipv6"), m.coreChoiceLabel(IPv6Prefix))
			upstreams := m.Locale.T("dns.inherit")
			if v.Nameservers != "" {
				upstreams = m.Locale.T("dns.serverCount", strings.Count(v.Nameservers, "\n")+1)
			}
			d.ReviewRow(m.Locale.T("dns.upstreams"), upstreams)
		}
	}
}

func (m Editor) coreChoiceLabel(prefix string) string {
	options := m.coreChoices(prefix)
	for _, option := range options.Items {
		if option.ID == options.Selected {
			return option.Label
		}
	}
	return ""
}

func NewCoreEditor(id string, s app.Snapshot, locale i18n.Localizer) Model {
	p := New()
	p.Open, p.Kind, p.Step, p.Focus, p.ReturnFocus, p.Reveal = true, id, "edit", CoreEnabledID, id, true
	p.Core = &CoreDraft{generation: s.Generation, original: s.CoreSettings}
	if id == DNSOverrideID {
		p.Core.Enabled = s.DNSOverride.Enabled
		p.Core.savedDNS, p.Core.DNS = s.DNSOverride, s.DNSOverride
		area := widget.NewTextarea(s.DNSOverride.Nameservers, "", 3)
		p.Access.Areas = map[string]*textarea.Model{NameserversID: area}
		if area.Err != nil {
			p.Problem = locale.T("access.listTooLong")
		}
	} else {
		k := s.CoreSettings.KeepAlive()
		p.Core.Enabled = k.Enabled
		p.Access.Inputs = make(map[string]*textinput.Model)
		for field, value := range map[string]string{IdleID: k.Idle, IntervalID: k.Interval} {
			v := textinput.New()
			v.SetValue(value)
			v.Placeholder = value
			p.Access.Inputs[field] = &v
		}
	}
	return p
}

func (m Editor) ActivateCoreField(id string) (bool, tea.Cmd) {
	p := m.Panel
	if id == CoreEnabledID {
		p.Core.Enabled = !p.Core.Enabled
	} else if p.Core.Enabled {
		switch {
		case p.Kind == DNSOverrideID && m.coreChoices(ModePrefix).Contains(id):
			p.Core.DNS.EnhancedMode = strings.TrimPrefix(id, ModePrefix)
		case p.Kind == DNSOverrideID && m.coreChoices(IPv6Prefix).Contains(id):
			p.Core.DNS.IPv6 = strings.TrimPrefix(id, IPv6Prefix)
		case p.Textarea(id) != nil:
			p.Focus, p.Reveal = id, true
			return true, p.Textarea(id).Focus()
		case p.Field(id) != nil:
			p.Focus, p.Reveal = id, true
			return true, p.Field(id).Focus()
		default:
			return false, nil
		}
	} else {
		return false, nil
	}
	p.Focus, p.Problem, p.Reveal = id, "", true
	return true, nil
}
