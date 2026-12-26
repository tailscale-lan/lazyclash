package network

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (p *Model) UpdateInput(msg tea.Msg, locale i18n.Localizer) tea.Cmd {
	if p.Step != "edit" {
		return nil
	}
	if area := p.Textarea(p.Focus); area != nil {
		// Bubbles clamps pasted text to 10,000 lines. Decline the whole
		// paste instead of applying a silently truncated access policy.
		if paste, ok := msg.(tea.PasteMsg); ok && area.LineCount()-strings.Count(area.SelectedText(), "\n")+strings.Count(paste.Content, "\n") > 10000 {
			p.Problem = locale.T("access.listTooLong")
			return nil
		}
		before := area.Value()
		var cmd tea.Cmd
		*area, cmd = area.Update(msg)
		if area.Value() != before {
			p.Problem, p.Reveal = "", true
		}
		return cmd
	}
	input := p.Field(p.Focus)
	if input == nil {
		return nil
	}
	before := input.Value()
	position := input.Position()
	var cmd tea.Cmd
	*input, cmd = input.Update(msg)
	// The wildcard is a complete address. Typing or pasting into it starts
	// a new address, including when Bubbles delivers a clipboard paste.
	if p.Focus == BindAddressID && before == "*" && len(input.Value()) > 1 {
		if position == 0 {
			input.SetValue(strings.TrimSuffix(input.Value(), "*"))
		} else {
			input.SetValue(strings.TrimPrefix(input.Value(), "*"))
		}
		input.CursorEnd()
	}
	if input.Value() != before {
		if p.Focus == BindAddressID {
			p.Access.BindMenu.Dismiss()
		}
		input.Err, p.Problem, p.Plan = nil, "", app.RuntimeSettingsPlan{}
		if p.Focus == p.Access.bindField {
			p.Access.bindField, p.Access.bindMessage = "", ""
		}
		p.Reveal = true
	}
	return cmd
}

func (p *Model) HasFieldTooltips() bool {
	return p.Open && (p.Kind == "proxy" || p.Kind == "control" || p.Kind == "lan") && p.Step == "edit"
}

func (p *Model) EditingText() bool {
	return p.Step == "edit" && (p.Field(p.Focus) != nil || p.Textarea(p.Focus) != nil)
}

func (p *Model) moveFocus(reverse bool) {
	p.NormalizeProxyZero()
	if next := widget.NextFocus(p.Controls, p.Focus, reverse); next != "" {
		p.Focus, p.Reveal = next, true
	}
}

// A field may produce a Bubbles command. A dialog action is dispatched by
// the root, exactly like a click on the corresponding button.
func (p *Model) HandleKey(k tea.KeyPressMsg, locale i18n.Localizer) (string, tea.Cmd) {
	var choices widget.Segmented
	if p.Kind == DNSOverrideID && p.Step == "edit" && p.Core.Enabled {
		for _, prefix := range []string{ModePrefix, IPv6Prefix} {
			if strings.HasPrefix(p.Focus, prefix) {
				choices = p.dnsChoices(prefix, locale)
				break
			}
		}
	}
	key := k.String()
	if choices.Contains(p.Focus) {
		switch key {
		case "left", "right":
			step := 1
			if key == "left" {
				step = -1
			}
			p.Focus, p.Reveal = choices.NextFocus(step), true
			return "", nil
		case "space", " ":
			return p.Focus, nil
		}
	}
	if (p.Focus == ControlEnabledID || p.Focus == AllowLANID || p.Focus == CoreEnabledID) && (key == "enter" || key == "space" || key == " ") {
		return p.Focus, nil
	}
	if p.Kind == "lan" && p.Step == "edit" && p.BindKey(key) {
		return "", nil
	}
	if p.Step == "edit" && p.Textarea(p.Focus) != nil && (key == "enter" || key == "up" || key == "down") {
		return "", p.UpdateInput(k, locale)
	}
	if p.Kind != "" {
		switch key {
		case "down":
			key = "tab"
		case "up":
			key = "shift+tab"
		case "space", " ", "left", "right":
			if IsDisclosure(p.Focus) || p.Focus == "terminal.default" || p.Focus == "ports.private" {
				return p.Focus, nil
			}
		}
	}
	switch key {
	case "esc":
		if p.StartConflict != nil && p.Step == "edit" || p.Step == "review" {
			return "ports.back", nil
		}
		return "ports.cancel", nil
	case "tab", "shift+tab":
		p.moveFocus(key == "shift+tab")
	case "enter":
		if k.IsRepeat {
			return "", nil
		}
		if p.StartConflict != nil && p.Step == "edit" && p.Focus == "ports.mixed" {
			return "ports.start", nil
		}
		if p.Step == "edit" && p.Field(p.Focus) != nil {
			return "ports.save", nil
		}
		return p.Focus, nil
	case "pgup", "pgdown":
		p.Viewport, _ = p.Viewport.Update(k)
	default:
		return "", p.UpdateInput(k, locale)
	}
	return "", nil
}

// Hit order follows the clipped screen regions, not the keyboard order.
// An open address menu consumes outside clicks without activating the page below.
func (p *Model) Pointer(event tea.MouseMsg, targets []layout.Region) (hover string, activate bool) {
	k := event.Mouse()
	menu := &p.Access.BindMenu
	pointer := layout.Region{X: k.X, Y: k.Y, W: 1, H: 1}
	if _, wheel := event.(tea.MouseWheelMsg); wheel {
		vertical := k.Button == tea.MouseWheelUp || k.Button == tea.MouseWheelDown
		if menu.Open && vertical && layout.Overlap(pointer, menu.Bounds) {
			step := 1
			if k.Button == tea.MouseWheelUp {
				step = -1
			}
			menu.move(step)
			p.Reveal = true
		} else {
			p.Viewport, _ = p.Viewport.Update(event)
		}
		return "", false
	}
	_, clicked := event.(tea.MouseClickMsg)
	if menu.Open && clicked && (k.Button == tea.MouseRight || k.Button == tea.MouseLeft && !layout.Overlap(pointer, menu.Bounds)) {
		menu.Dismiss()
		p.Reveal = true
		return "", false
	}
	for _, hit := range targets {
		if !layout.Overlap(pointer, hit) {
			continue
		}
		if menu.Open && !strings.HasPrefix(hit.ID, BindOptionPrefix) {
			return "", false
		}
		return hit.ID, !hit.TooltipOnly() && clicked && k.Button == tea.MouseLeft
	}
	return "", false
}

// If Tab would have reached the zero's clear button, that control disappears
// along with the value. Skip it in this same navigation event.
func (p *Model) NormalizeProxyZero() {
	if p.Kind != "proxy" || p.Step != "edit" {
		return
	}
	if input := p.Field(p.Focus); input != nil {
		raw := strings.TrimSpace(input.Value())
		if raw != "" && strings.Trim(raw, "0") == "" {
			input.SetValue("")
			p.Controls = slices.DeleteFunc(p.Controls, func(id string) bool { return id == p.Focus+".clear" })
		}
	}
}

func IsDisclosure(id string) bool {
	switch id {
	case TerminalBypassSection, SystemBypassSection, AuthBypassID, "ports.tlsSection", "ports.corsSection", "ports.advancedSection":
		return true
	}
	return false
}

// ActivateField handles controls belonging to the editor. Clipboard writes,
// backend requests and dialog changes are handled by the caller.
func (p *Model) ActivateField(id string, animate func(string, bool)) (bool, tea.Cmd) {
	if p.Kind == "auth" && p.activateAuth(id) {
		return true, nil
	}
	if p.Kind == "lan" && p.Access.AllowLAN && p.activateBindControl(id) {
		return true, textinput.Blink
	}
	switch id {
	case AllowLANID:
		p.Access.AllowLAN = !p.Access.AllowLAN
		animate(id, p.Access.AllowLAN)
		p.Access.BindMenu.Dismiss()
		p.Focus, p.Reveal, p.Problem = id, true, ""
		return true, nil
	case RandomSecretID:
		if field := p.Field("ports.secret"); field != nil {
			field.SetValue(app.NewControllerSecret())
			field.CursorStart()
			p.Problem, p.Plan = "", app.RuntimeSettingsPlan{}
			p.Focus, p.Reveal = id, true
		}
		return true, nil
	case ControlEnabledID:
		p.setControlEnabled(!p.Access.ControlEnabled)
		animate(id, p.Access.ControlEnabled)
		p.Focus, p.Reveal, p.Problem = id, true, ""
		return true, nil
	case "ports.tlsSection", "ports.corsSection", "ports.advancedSection":
		p.Access.Sections[id] = !p.Access.Sections[id]
		p.Focus, p.Reveal = id, true
		return true, nil
	case "ports.private":
		if p.Access.ControlEnabled {
			p.Access.Private = !p.Access.Private
			animate(id, p.Access.Private)
			p.Focus, p.Reveal, p.Problem = id, true, ""
		}
		return true, nil
	case "ports.rulesReset":
		p.resetRules()
		return true, nil
	}
	if area := p.Textarea(id); area != nil {
		p.Focus, p.Reveal = id, true
		return true, area.Focus()
	}
	if p.Field(id) != nil {
		p.Focus, p.Reveal = id, true
		return true, textinput.Blink
	}

	return false, nil
}
