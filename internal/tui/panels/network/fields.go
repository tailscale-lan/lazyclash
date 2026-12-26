package network

import (
	"cmp"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m Editor) accessInputBlock(id string, width int, compact bool) layout.Block {
	p := m.Panel
	input := p.Field(id)
	if p.Focus == id {
		input.Focus()
	} else {
		input.Blur()
	}
	options := widget.InputOptions{
		ID: id, Icons: m.Rows.Icons, ClearID: id + ".clear", Width: width, Compact: compact, Surface: theme.ModalBackground,
		Focused: p.Focus == id, Hovered: m.Rows.Hover == id, Invalid: input.Err != nil,
		ClearFocused: p.Focus == id+".clear", ClearHovered: m.Rows.Hover == id+".clear",
	}
	if p.Kind == "proxy" {
		options.ClearGlyph = widget.IconClose
	}
	trailingWidth := 0
	if id == BindAddressID && len(p.Access.BindMenu.items) > 0 {
		arrow := m.Rows.Icons.SelectGlyph(widget.SelectIcon(p.Access.BindMenu.Open))
		trigger := widget.Button(arrow, widget.ButtonOptions{
			Kind: widget.ButtonIcon, TextColor: theme.Accent, IconHoverColor: theme.ButtonAccentHoverForeground,
			Focused: p.PointerFocus.Keyboard(p.Focus) == BindMenuID, Hovered: m.Rows.Hover == BindMenuID,
			Compact: true, Surface: theme.ModalBackground, Plain: m.Rows.Plain,
		})
		trailingWidth = ansi.StringWidth(trigger)
		options.Trailing = layout.Block{
			Lines:   []string{trigger},
			Targets: []layout.Region{layout.Region{ID: BindMenuID, W: trailingWidth, H: 1}.WithTooltip("access.bindChoose")},
		}
	}
	*input = widget.PrepareInput(*input, widget.InputTextWidth(width, trailingWidth, true), theme.ModalBackground, input.Err != nil)
	return widget.Input(*input, options)
}

func (m Editor) accessFieldBlock(id, label string, width int) layout.Block {
	field := m.accessFieldLabel(id, label, width)
	field.Append(m.accessInputBlock(id, width, false))
	return field
}

var ControllerYAMLKeys = map[string]string{
	"ports.address": "external-controller", "ports.secret": "secret", "ports.https": "external-controller-tls",
	"ports.cert": "tls.certificate", "ports.key": "tls.private-key",
	"ports.origins": "external-controller-cors.allow-origins", "ports.private": "external-controller-cors.allow-private-network",
	"ports.mark": "external-controller-routing-mark", "ports.doh": "external-doh-server",
}

func (m Editor) accessFieldTip(id string) layout.Tooltip {
	help := ControllerYAMLKeys[id]
	if id == ControlEnabledID {
		help = m.Locale.T("access.controlEnabled.tooltip")
	}
	if id == AllowLANID {
		help = m.Locale.T("access.allowLAN.tooltip")
	}
	return layout.Tooltip{Owner: id, Text: help, HasConfigKey: id == AllowLANID}
}

func (m Editor) accessFieldLabel(id, label string, width int) layout.Block {
	tip := m.accessFieldTip(id)
	if tip.Text == "" {
		return layout.Block{Lines: strings.Split(layout.Wrap(theme.Render(label, theme.Foreground, theme.ModalBackground, false), width), "\n")}
	}
	return m.Rows.Icons.TooltipLabel(tip, label, theme.ModalBackground, width, m.Rows.Hover, false, true)
}

func AppendAccessFields(d *modal.Document, gap int, fields ...layout.Block) {
	row := widget.Join(gap, fields...)
	for _, hit := range row.Targets {
		hit.Y += len(d.Lines)
		d.Targets = append(d.Targets, hit)
	}
	d.Lines = append(d.Lines, row.Lines...)
}

func (m Editor) AccessFields(d *modal.Document) {
	switch m.Panel.Kind {
	case "lan", "rules":
		m.drawNetworkAccess(d)
	case "auth":
		m.proxyAuthEdit(d)
	case "proxy":
		d.Line(theme.Render(m.Locale.T("access.proxyHint"), theme.Muted, theme.ModalBackground, false))
		d.Blank()
		fields := m.Panel.visibleProxyFields()
		framed := d.Width >= 48 && m.Height >= 36
		if m.Panel.StagingTerminalPort() {
			// Keep all saved listeners in conflict checks; only expose the mixed port.
			m.accessPortGroup(d, m.Locale.T("access.standard"), fields[:1], framed)
			d.Blank()
			d.Line(theme.Render(m.Locale.T("network.terminalConfig.stageHint"), theme.Muted, theme.ModalBackground, false))
			return
		}
		m.accessPortGroup(d, m.Locale.T("access.standard"), fields[:3], framed)
		if len(fields) > 3 {
			d.Blank()
			if framed {
				d.Blank()
			}
			m.accessPortGroup(d, m.Locale.T("access.transparent"), fields[3:], framed)
		}
		if m.Height >= 22 {
			d.Blank()
		}
	case "control":
		m.accessControlFields(d)
	}
}

func (m Editor) proxyPortTooltip(id string) layout.Tooltip {
	key := AccessKey(id) + ".tooltip"
	switch id {
	case "ports.mixed", "ports.socks":
	case "ports.redir", "ports.tproxy":
		if !m.Panel.proxyPortPlatformKnown() {
			key += ".unknownPlatform"
		}
	default:
		return layout.Tooltip{}
	}
	return layout.Tooltip{Owner: id, Text: m.Locale.T(key)}
}

func (m Editor) accessPortGroup(d *modal.Document, title string, ids []string, framed bool) {
	line := theme.Render(lipgloss.NewStyle().Bold(true).Render(title), theme.Accent, theme.ModalBackground, false)
	if n := d.Width - ansi.StringWidth(title); n > 2 {
		line += theme.Render("  "+strings.Repeat("─", n-2), theme.Divider, theme.ModalBackground, false)
	}
	d.Lines = append(d.Lines, layout.Crop(line, d.Width))
	if m.Height >= 22 {
		d.Blank()
	}
	const gap = 1
	inputWidth := min(15, d.Width/2-1)
	if framed {
		inputWidth = 18
	}
	captionWidth := d.Width - inputWidth - gap
	original := accessValues(m.Panel.Current)
	for i, id := range ids {
		label := m.Locale.T(AccessKey(id))
		if framed {
			label = "  " + label
		}
		var caption layout.Block
		if tip := m.proxyPortTooltip(id); tip.Text != "" {
			caption = m.Rows.Icons.TooltipLabel(tip, label, theme.ModalBackground, captionWidth, m.Rows.Hover, false, true)
		} else {
			caption.Lines = strings.Split(layout.Wrap(label, captionWidth), "\n")
		}
		caption.Lines[0] = layout.Pad(caption.Lines[0], captionWidth)
		var aligned layout.Block
		if framed {
			aligned.Blank() // Align the label and tooltip with the value inside the frame.
		}
		aligned.Append(caption)
		AppendAccessFields(d, gap, aligned, m.accessInputBlock(id, inputWidth, !framed))
		if message := m.Panel.ProxyFieldError(id); message != "" {
			d.Lines = append(d.Lines, strings.Split(lipgloss.NewStyle().Width(d.Width).Align(lipgloss.Right).Foreground(lipgloss.Color(theme.Error)).Render(message), "\n")...)
		} else if next := strings.TrimSpace(m.Panel.Field(id).Value()); next != original[id] {
			showPort := func(port string) string {
				if port == "" || port == "0" {
					return m.Locale.T("access.disabled")
				}
				return port
			}
			if from, to := showPort(original[id]), showPort(next); from != to {
				d.Line(theme.Render(from+" → "+to, theme.Muted, theme.ModalBackground, false))
			}
		}
		if id == strings.TrimSuffix(m.Panel.Focus, ".clear") {
			d.FocusedRowEnd = len(d.Lines)
		}
		if !framed && m.Height >= 26 && i+1 < len(ids) {
			d.Blank()
		}
	}
}

func (m Editor) ControlSwitch(d *modal.Document, id, label string, on bool) {
	row := m.Rows.Switch(id, label, d.Width, widget.Switch{On: on}, d.Pointer.Keyboard(m.Panel.Focus), m.accessFieldTip(id))
	AppendAccessFields(d, 0, row)
}

func (m Editor) accessControlFields(d *modal.Document) {
	p := m.Panel
	d.Disabled = func(id string) bool {
		return id == "ports.save" && !p.controlDraftChanged()
	}
	private := p.Access.Private
	var saved map[string]string
	if !p.Access.ControlEnabled {
		saved = accessValues(p.Current)
		saved["ports.secret"] = p.Access.SavedSecret
		private = p.Current.AllowPrivateNetwork
		saved["ports.private"] = m.Locale.T("dashboard.control.off")
		if private {
			saved["ports.private"] = m.Locale.T("dashboard.control.on")
		}
	}
	value := func(id string) string {
		if input := p.Field(id); input != nil {
			return input.Value()
		}
		if area := p.Textarea(id); area != nil {
			return area.Value()
		}
		return saved[id]
	}
	field := func(id string, width int) layout.Block {
		label := m.Locale.T(AccessKey(id))
		if p.Access.ControlEnabled {
			return m.accessFieldBlock(id, label, width)
		}
		block := m.accessFieldLabel(id, label, width)
		display := cmp.Or(saved[id], m.Locale.T("access.unset"))
		for line := range strings.SplitSeq(display, "\n") {
			block.Lines = append(block.Lines, strings.Split(layout.Wrap(theme.Render(layout.Clean(line), theme.Muted, theme.ModalBackground, false), width), "\n")...)
		}
		return block
	}
	copyField := func(id, copyID string) {
		if p.Access.ControlEnabled {
			m.accessControlCopyField(d, id, copyID)
			return
		}
		AppendAccessFields(d, 0, field(id, d.Width))
		if p.CanCopyAccessValue(copyID) {
			AppendAccessFields(d, 0, m.accessCopyButton(copyID))
		}
	}
	pair := func(left, right string) {
		const gap = 2
		if d.Width >= 58 {
			width := (d.Width - gap) / 2
			AppendAccessFields(d, gap, field(left, width), field(right, d.Width-width-gap))
		} else {
			AppendAccessFields(d, 0, field(left, d.Width))
			AppendAccessFields(d, 0, field(right, d.Width))
		}
	}
	section := func(id, summary string) bool {
		d.Blank()
		expanded := p.Access.Sections[id]
		if expanded {
			summary = ""
		}
		m.Rows.Disclosure(d, id, m.Locale.T(AccessKey(id)), summary, expanded, m.Panel.Focus)
		return expanded
	}
	m.ControlSwitch(d, ControlEnabledID, m.Locale.T(AccessKey(ControlEnabledID)), p.Access.ControlEnabled)
	if !p.Access.ControlEnabled {
		d.Line(theme.Render(m.Locale.T("access.controlReadOnly"), theme.Muted, theme.ModalBackground, false))
	}
	d.Blank()
	copyField("ports.address", "ports.copyHTTPControl")
	copyField("ports.secret", "ports.copyControlSecret")
	if section("ports.tlsSection", cmp.Or(strings.TrimSpace(value("ports.https")), m.Locale.T("access.unset"))) {
		copyField("ports.https", "ports.copyHTTPSControl")
		AppendAccessFields(d, 0, field("ports.cert", d.Width))
		AppendAccessFields(d, 0, field("ports.key", d.Width))
	}
	origins := 0
	allOrigins := false
	for line := range strings.SplitSeq(value("ports.origins"), "\n") {
		if origin := strings.TrimSpace(line); origin != "" {
			origins++
			allOrigins = allOrigins || origin == "*"
		}
	}
	cors := m.Locale.T("access.originCount", origins)
	if allOrigins {
		cors = "*"
	} else if origins == 1 {
		cors = m.Locale.T("access.oneOrigin")
	}
	if private {
		cors += " · " + m.Locale.T("access.private")
	}
	if section("ports.corsSection", cors) {
		if p.Access.ControlEnabled {
			AppendAccessFields(d, 0, m.accessFieldLabel("ports.origins", m.Locale.T("access.origins"), d.Width))
			m.Textarea(d, "ports.origins", false)
			m.ControlSwitch(d, "ports.private", m.Locale.T("access.private"), p.Access.Private)
		} else {
			AppendAccessFields(d, 0, field("ports.origins", d.Width))
			AppendAccessFields(d, 0, field("ports.private", d.Width))
		}
	}
	var advanced []string
	if mark := strings.TrimSpace(value("ports.mark")); mark != "" && mark != "0" {
		advanced = append(advanced, m.Locale.T("access.markSummary", mark))
	}
	if path := strings.TrimSpace(value("ports.doh")); path != "" {
		advanced = append(advanced, "DoH "+path)
	}
	if section("ports.advancedSection", cmp.Or(strings.Join(advanced, " · "), m.Locale.T("access.unset"))) {
		pair("ports.mark", "ports.doh")
		d.Line(theme.Render(m.Locale.T("access.localHint"), theme.Muted, theme.ModalBackground, false))
	}
}

func (m Editor) accessControlCopyField(d *modal.Document, fieldID, copyID string) {
	AppendAccessFields(d, 0, m.accessFieldLabel(fieldID, m.Locale.T(AccessKey(fieldID)), d.Width))
	action := m.accessCopyButton(copyID)
	const gap = 1
	var keyWidth int
	if fieldID == "ports.secret" {
		keyWidth = ansi.StringWidth(m.Panel.Field(fieldID).Value())
		random := m.TextAction(RandomSecretID, m.Locale.T("access.random"), theme.Accent, !m.Busy)
		action = widget.Join(gap, random, action)
	}
	inputWidth := d.Width - gap - ansi.StringWidth(action.Lines[0])
	// Keep the actions below the key if they would clip its current value.
	if inputWidth >= 24 && widget.InputTextWidth(inputWidth, 0, true) >= keyWidth {
		var centered layout.Block
		centered.Blank()
		centered.Append(action)
		AppendAccessFields(d, gap, m.accessInputBlock(fieldID, inputWidth, false), centered)
	} else {
		AppendAccessFields(d, 0, m.accessInputBlock(fieldID, d.Width, false))
		AppendAccessFields(d, 0, action)
	}
}

func (m Editor) accessCopyButton(id string) layout.Block {
	return m.CopyButton(id, m.Panel.CanCopyAccessValue(id))
}

func (m Editor) TextAction(id, label, color string, enabled bool) layout.Block {
	kind := widget.ButtonText
	if color == theme.ButtonDangerForeground {
		kind = widget.ButtonFlatLabel // Keep the removal warning red on hover.
	}
	button := widget.Button(label, widget.ButtonOptions{
		Kind: kind, TextColor: color, Surface: theme.ModalBackground, Compact: true, Plain: m.Rows.Plain,
		Focused: m.Panel.PointerFocus.Keyboard(m.Panel.Focus) == id, Hovered: m.Rows.Hover == id, Disabled: !enabled,
	})
	action := layout.Block{Lines: []string{button}}
	if enabled {
		action.Targets = []layout.Region{{ID: id, W: ansi.StringWidth(button), H: 1}}
	}
	return action
}

func (p *Model) Textarea(id string) *textarea.Model {
	if p.Kind == "bypass" && (id == TerminalBypassField && !p.Access.Sections[TerminalBypassSection] ||
		id == SystemBypassField && !p.Access.Sections[SystemBypassSection]) {
		return nil
	}
	if p.Kind == "control" && !p.Access.ControlEnabled || p.Core != nil && !p.Core.Enabled {
		return nil
	}
	if id == SkipAuthPrefixesID && !p.Access.Auth.hasValidAccount() {
		return nil
	}
	return p.Access.Areas[id]
}

func (m Editor) Textarea(d *modal.Document, id string, invalid bool) {
	p := m.Panel
	v := p.Textarea(id)
	edge := widget.InputBorder(p.Focus == id, m.Rows.Hover == id, invalid)
	if p.Focus == id {
		v.Focus()
	} else {
		v.Blur()
	}
	lines := widget.ModalTextarea(v, d.Width, v.Height()+2, edge)
	d.Targets = append(d.Targets, layout.Region{ID: id, Y: len(d.Lines), W: d.Width, H: len(lines)})
	d.Lines = append(d.Lines, lines...)
}
