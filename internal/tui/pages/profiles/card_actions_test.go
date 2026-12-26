package profiles

import (
	"testing"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestProfileCardTooltipsFollowActionsNotGlyphs(t *testing.T) {
	v := View{}
	card := layout.Region{ID: "profile.3", W: 48, H: 5}
	for _, tc := range []struct{ id, tooltip string }{
		{"profiles.refresh.3", "profiles.update"},
		{"profiles.validate.3", ""},
	} {
		controls := v.profileCardControls(3, card.W, tc.id == "profiles.validate.3")
		controls[0].Label = controls[1].Label
		_, widths := v.profileCardActions(controls, theme.Panel)
		hits := v.appendProfileCardTargets(nil, card, controls, widths)
		if len(hits) != 3 || hits[0].ID != tc.id || hits[0].Tooltip.MessageKey != tc.tooltip ||
			hits[1].ID != "profiles.menu.3" || hits[1].Tooltip.MessageKey != "tooltip.profileMenu" ||
			hits[0].X+hits[0].W != hits[1].X || hits[2].ID != card.ID {
			t.Fatalf("%s: duplicate glyph mixed up card actions: %+v", tc.id, hits)
		}
	}
}
