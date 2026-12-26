package tui

import (
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestArrowPairsByControl(t *testing.T) {
	for _, tc := range []struct {
		name         string
		icon         func(bool) string
		closed, open string
	}{
		{"proxy group", proxies.GroupArrow, "⌄", "⌃"},
		{"select menu", widget.SelectIcon, "▾", "▴"},
		{"nested settings and details", widget.DisclosureIcon, "▸", "▾"},
	} {
		if closed, open := tc.icon(false), tc.icon(true); closed != tc.closed || open != tc.open {
			t.Errorf("%s arrows = %q/%q, want %q/%q", tc.name, closed, open, tc.closed, tc.open)
		}
		for _, icon := range []string{tc.icon(false), tc.icon(true)} {
			if ansi.StringWidth(icon) != 1 || ansi.StringWidthWc(icon) != 1 {
				t.Errorf("%s arrow %q must fit its single-cell slot", tc.name, icon)
			}
		}
	}
}

func TestTUIIconsOccupyOneCell(t *testing.T) {
	for _, icon := range []string{
		widget.IconFocus, widget.IconRefresh, widget.IconMore, widget.IconCopy, widget.IconPaste,
		widget.IconPause, widget.IconResume,
		widget.IconScrollUp, widget.IconScrollDown, widget.IconScrollBoth,
		proxies.IconBack, proxies.IconEnterGroup, proxies.IconLocate, proxies.IconSortDefault,
		profileRuntimeIcon, widget.IconUndo,
	} {
		if width := ansi.StringWidth(icon); width != 1 {
			t.Errorf("%q occupies %d grapheme cells, want 1", icon, width)
		}
		if width := ansi.StringWidthWc(icon); width != 1 {
			t.Errorf("%q occupies %d wcwidth cells, want 1", icon, width)
		}
	}
}
