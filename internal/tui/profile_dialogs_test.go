package tui

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func TestProfileDialogEditorsFollowFormLifetime(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	t.Logf("Model %d bytes, profileDialogs %d bytes", reflect.TypeFor[Model]().Size(), reflect.TypeFor[profileDialogs]().Size())
	checkClosed := func() {
		t.Helper()
		if m.profileDialogs.fields.profileInputs != nil || m.profileDialogs.customization.Widgets != nil {
			t.Fatal("idle model retained subscription editors")
		}
	}
	checkClosed()
	m.openProfileCreate()
	m, _ = update(m, paste("file"), special(tea.KeyHome))
	next, _ := update(m, paste("my-"))
	if m.profileDialogs.fields.source.Value() != "file" || next.profileDialogs.fields.source.Value() != "my-file" {
		t.Fatal("inserting into a source modified the previous frame")
	}
	m, _ = update(next, special(tea.KeyEscape))
	checkClosed()

	m.loadIncremental(t, backend.snapshot.Applied, "rules")
	m, _ = clickTarget(t, m, overrides.FilterID)
	m, _ = update(m, paste("domain"), special(tea.KeyHome))
	next, _ = update(m, paste("a"))
	if m.profileDialogs.customization.Editor.Input(overrides.FilterID).Value() != "domain" ||
		next.profileDialogs.customization.Editor.Input(overrides.FilterID).Value() != "adomain" {
		t.Fatal("editing the rule filter modified the previous frame")
	}
	m.closeCustomization()
	checkClosed()
}
