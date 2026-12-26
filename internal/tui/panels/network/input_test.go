package network

import (
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestPortsInputKeepsLineNavigationInsideAccessPolicy(t *testing.T) {
	p := New()
	p.Kind, p.Step, p.Focus = "rules", "edit", AllowedNetworksID
	p.Controls = []string{AllowedNetworksID, "ports.cancel", "ports.save"}
	area := widget.NewTextarea("192.0.2.0/24", "", 3)
	p.Access.Areas = map[string]*textarea.Model{AllowedNetworksID: area}
	area.Focus()
	locale := i18n.New(i18n.English)
	for _, key := range []rune{tea.KeyEnter, tea.KeyUp, tea.KeyDown} {
		id, _ := p.HandleKey(tea.KeyPressMsg{Code: key}, locale)
		if id != "" || p.Focus != AllowedNetworksID || area.LineCount() != 2 {
			t.Fatalf("key %d escaped multiline editor or submitted the policy", key)
		}
	}
	before := area.Value()
	p.UpdateInput(tea.PasteMsg{Content: strings.Repeat("198.51.100.0/24\n", 9999)}, locale)
	if area.Value() != before || p.Problem != locale.T("access.listTooLong") {
		t.Fatal("oversized paste modified the policy or left no diagnostic")
	}
	p.HandleKey(tea.KeyPressMsg{Code: tea.KeyTab}, locale)
	if p.Focus != "ports.cancel" {
		t.Fatalf("Tab did not reach the safe exit, focus %q", p.Focus)
	}
}

func TestPortsInputZeroBlurAndReverseFocusInOneEvent(t *testing.T) {
	p := New()
	p.Kind, p.Step = "proxy", "edit"
	p.Controls = []string{"ports.mixed", "ports.mixed.clear", "ports.http", "ports.cancel", "ports.save"}
	p.Mixed.SetValue("000")
	p.moveFocus(true)
	if p.Focus != "ports.save" || p.Mixed.Value() != "" || slices.Contains(p.Controls, "ports.mixed.clear") {
		t.Fatal("reverse traversal retained the clear button for a disabled listener")
	}
	p.moveFocus(false)
	p.moveFocus(false)
	if p.Focus != "ports.http" {
		t.Fatalf("focus stopped on a removed control: %q", p.Focus)
	}
}

func TestPortsInputRepeatedEnterCannotSubmitDraftOrReview(t *testing.T) {
	locale := i18n.New(i18n.English)
	p := New()
	p.Kind = "proxy"
	for _, item := range []struct{ step, focus, submit string }{
		{"edit", "ports.mixed", "ports.save"},
		{"review", "ports.apply", "ports.apply"},
	} {
		p.Step, p.Focus = item.step, item.focus
		id, cmd := p.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true}, locale)
		if id != "" || cmd != nil {
			t.Fatalf("%s: repeated enter returned %q", item.step, id)
		}
		id, _ = p.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter}, locale)
		if id != item.submit {
			t.Fatalf("%s: enter returned %q, want %q", item.step, id, item.submit)
		}
	}
}

func TestPortsPointerUsesScreenOrderAndConsumesMenuDismissal(t *testing.T) {
	p := New()
	p.Controls = []string{"ports.cancel", "ports.save"}
	targets := []layout.Region{
		{ID: layout.TooltipPrefix + "note", X: 1, Y: 1, W: 1, H: 1},
		{ID: "ports.save", X: 1, Y: 1, W: 4, H: 1},
		{ID: "ports.cancel", X: 1, Y: 1, W: 6, H: 1},
	}
	for _, tc := range []struct {
		x        int
		hover    string
		activate bool
	}{
		{1, layout.TooltipPrefix + "note", false},
		{2, "ports.save", true},
		{5, "ports.cancel", true},
		{7, "", false},
	} {
		id, activate := p.Pointer(tea.MouseClickMsg{X: tc.x, Y: 1, Button: tea.MouseLeft}, targets)
		if id != tc.hover || activate != tc.activate {
			t.Fatalf("x=%d returned (%q,%t), want (%q,%t)", tc.x, id, activate, tc.hover, tc.activate)
		}
	}
	menu := &p.Access.BindMenu
	menu.Open, menu.Bounds = true, layout.Region{X: 1, Y: 2, W: 6, H: 1}
	id, activate := p.Pointer(tea.MouseClickMsg{X: 2, Y: 1, Button: tea.MouseLeft}, targets)
	if menu.Open || !p.Reveal || id != "" || activate {
		t.Fatal("click outside the menu reached the save button")
	}
}
