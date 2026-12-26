package widget

import "testing"

func TestNextFocusFollowsAvailableButtons(t *testing.T) {
	for _, width := range []int{80, 14} {
		footer := FooterButtons(width,
			ButtonSpec{ID: "cancel", Label: "Cancel"},
			ButtonSpec{ID: "test", Label: "Test"},
			ButtonSpec{ID: "retry", Label: "Retry", Options: ButtonOptions{Disabled: true}},
			ButtonSpec{ID: "save", Label: "Save"},
		)
		var order []string
		for _, target := range footer.Targets {
			order = append(order, target.ID)
		}
		for _, tc := range []struct{ current, forward, reverse string }{
			{"cancel", "test", "save"},
			{"test", "save", "cancel"},
			{"save", "cancel", "test"},
			{"retry", "cancel", "save"},
			{"", "cancel", "save"},
		} {
			if next, prev := NextFocus(order, tc.current, false), NextFocus(order, tc.current, true); next != tc.forward || prev != tc.reverse {
				t.Errorf("width %d from %q: next %q, previous %q", width, tc.current, next, prev)
			}
		}
	}
}

func TestNextFocusHandlesEmptyOrShrinkingGroup(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		if NextFocus(nil, "old", reverse) != "" || NextFocusIndex(0, 0, reverse) != -1 {
			t.Fatal("empty group retained focus")
		}
		if NextFocus([]string{"back"}, "back", reverse) != "back" || NextFocusIndex(3, 1, reverse) != 0 {
			t.Fatal("single remaining action was skipped")
		}
	}
}
