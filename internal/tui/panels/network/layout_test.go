package network

import (
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestPortsLayoutPreservesHitPriorityAcrossKeyboardOrdering(t *testing.T) {
	for _, kind := range []string{"lan", "terminal"} {
		p := New()
		p.Kind, p.Step = kind, "edit"
		hits := []layout.Region{
			{ID: "field.clear", X: 15, Y: 2, W: 2, H: 1},
			{ID: BindOptionPrefix + "all", X: 1, Y: 3, W: 12, H: 1},
			{ID: "field", X: 1, Y: 2, W: 19, H: 1},
			{ID: layout.TooltipPrefix + "field", X: 2, Y: 1, W: 1, H: 1},
			{ID: "top", Y: 0, W: 8, H: 1},
			{ID: "offscreen", Y: 29, W: 8, H: 1},
		}
		original := slices.Clone(hits)
		doc := modal.Document{Targets: hits, Width: 32, Lines: make([]string, 30)}
		dialog := p.LayoutDialog(doc, []modal.Action{{ID: "ports.cancel", Label: "Cancel"}, {ID: "ports.save", Label: "Save"}}, 14, true)
		want := []string{"top", "field", "field.clear", "offscreen", "ports.cancel", "ports.save"}
		if !slices.Equal(p.Controls, want) || !slices.Equal(dialog.doc.Targets, original) {
			t.Fatalf("%s keyboard=%v or pointer order changed", kind, p.Controls)
		}
		id, click := p.Pointer(tea.MouseClickMsg{X: 16, Y: 2, Button: tea.MouseLeft}, dialog.doc.Targets)
		if id != "field.clear" || !click {
			t.Fatalf("clear action obscured by enclosing field on %s", kind)
		}
	}
}

func TestPortsLayoutUsesOneTabStopPerDNSChoice(t *testing.T) {
	p := New()
	p.Kind, p.Step, p.Focus = DNSOverrideID, "edit", ModePrefix+"redir-host"
	p.Core = &CoreDraft{Enabled: true}
	p.Core.DNS.EnhancedMode, p.Core.DNS.IPv6 = "fake-ip", "off"
	doc := modal.Document{Locale: i18n.New(i18n.English)}
	for _, id := range []string{ModePrefix, ModePrefix + "fake-ip", p.Focus, IPv6Prefix, IPv6Prefix + "off", IPv6Prefix + "on", NameserversID} {
		doc.Targets = append(doc.Targets, layout.Region{ID: id})
	}
	p.collectControls(doc, nil)
	if !slices.Equal(p.Controls, []string{ModePrefix + "redir-host", IPv6Prefix + "off", NameserversID}) {
		t.Fatalf("wrong stops %v", p.Controls)
	}
	p.moveFocus(false)
	p.collectControls(doc, nil)
	p.moveFocus(true)
	if p.Focus != ModePrefix+"fake-ip" {
		t.Fatalf("re-entered the group away from the saved choice: %q", p.Focus)
	}
}
