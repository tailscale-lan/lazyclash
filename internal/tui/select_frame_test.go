package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestSettingsSelectKeepsSquareFieldAndProtectsPreviousControl(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.page, m.focus, m.width, m.height = "settings", "settings.startPage", 120, 24
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.switchGlyphs = switchGlyphs{left: true, right: true}
	m.layout()
	hit := findTarget(t, m, m.focus)
	field := func(y int) string {
		line := strings.Split(m.View().Content, "\n")[y]
		return ansi.Strip(ansi.Cut(line, hit.X, hit.X+hit.W))
	}
	prev, face := field(hit.Y-1), field(hit.Y)
	if !strings.Contains(prev, widget.IconSelectClosed) || strings.ContainsAny(prev+face, "\ue0b6\ue0b4") || !strings.HasSuffix(face, widget.IconSelectClosed) {
		t.Fatalf("expected adjacent rectangular fields, got %q / %q", prev, face)
	}
	screen := themeViewCells(m)
	label := screen.CellAt(hit.X+widget.SelectGutter+1, hit.Y)
	arrow := screen.CellAt(hit.X+hit.W-1, hit.Y)
	expectThemeColor(t, "select arrow", arrow.Style.Fg, theme.Accent)
	if label.Style.Bg == nil || arrow.Style.Bg == nil || rgba(arrow.Style.Bg) != rgba(label.Style.Bg) {
		t.Fatal("arrow and value should share a single field background")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if !m.menu.IsOpen() || !strings.HasPrefix(field(hit.Y), "╭") || !strings.HasPrefix(field(hit.Y+1), "├") || field(hit.Y-1) != prev {
		t.Fatalf("joined select covered another control\n%s", ansi.Strip(m.View().Content))
	}
	for x := hit.X + 1; x < hit.X+hit.W-1; x++ {
		cell := themeViewCells(m).CellAt(x, hit.Y)
		if cell.Width > 0 {
			expectThemeColor(t, "expanded select background", cell.Style.Bg, theme.Raised)
		}
	}
	m, _ = update(m, special(tea.KeyEsc))
	if m.menu.IsOpen() || field(hit.Y) != face {
		t.Fatalf("cancel did not restore the original trigger %q", field(hit.Y))
	}
	m.switchGlyphs = switchGlyphs{}
	m.layout()
	if findTarget(t, m, m.focus) != hit || field(hit.Y) != face || field(hit.Y-1) != prev {
		t.Fatalf("glyph detection changed the select %q", field(hit.Y))
	}
}

func TestSettingsSelectColumnsAlignByGroup(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		for _, width := range []int{22, 26, 40, 56, 120} {
			o := dashboardOptions{Locale: i18n.New(language), LanguagePreference: language, Snapshot: settingsTestSnapshot(), settingsTab: settings.Resources}.settingsView()
			check := func(card settings.Card, ids ...string) {
				t.Helper()
				group := Model{targets: card.Targets}
				first := findTarget(t, group, ids[0])
				want := 0
				for _, id := range ids {
					want = max(want, o.Select(id).CompactWidth())
				}
				if width >= 40 && first.W != want {
					t.Fatalf("%s/%d %s: group width %d, want %d", language, width, ids[0], first.W, want)
				}
				for _, id := range ids {
					hit := findTarget(t, group, id)
					text := ansi.Strip(ansi.Cut(card.Lines[hit.Y], hit.X, hit.X+hit.W))
					if hit.X != first.X || hit.W != first.W || hit.X+hit.W != width-2 ||
						!strings.HasPrefix(text, "   "+o.Select(id).Label()) || !strings.HasSuffix(text, "▾") {
						t.Fatalf("%s/%d %s should line up with %s: %q at %+v vs %+v", language, width, id, ids[0], text, hit, first)
					}
				}
			}
			check(settings.Interface(o, width), "settings.language", "settings.startPage", "settings.theme", "settings.iconStyle")
			card := settings.Mihomo(o, width)
			check(card, "settings.logLevel", "settings.findProcessMode")
			if width >= 40 {
				check(card, "settings.geodataLoader")
			}
		}
	}
}

func TestSettingsSelectHoverSkipsOnlyRenderedGutter(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.Chinese)}
	for _, tc := range []struct {
		width int
		inset uint8
	}{{8, 0}, {9, widget.SelectGutter}} {
		card := settings.Interface(o.settingsView(), tc.width)
		hit := findTarget(t, Model{targets: card.Targets}, "settings.language")
		if hit.HoverInset != tc.inset {
			t.Fatalf("card width %d: hover inset = %d, want %d", tc.width, hit.HoverInset, tc.inset)
		}
	}
}

func TestSettingsSelectHoverHighlightsRowAndKeepsKeyboardFocus(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.page, m.focus, m.width, m.height = "settings", "settings.language", 120, 32
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.layout()
	lang, other := findTarget(t, m, m.focus), findTarget(t, m, "settings.theme")
	check := func(hit layout.Region, row, field string) {
		t.Helper()
		cells := themeViewCells(m)
		expectThemeColor(t, "label gap", cells.CellAt(hit.X-1, hit.Y).Style.Bg, row)
		expectThemeColor(t, "focus marker", cells.CellAt(hit.X, hit.Y).Style.Bg, row)
		for x := hit.X + widget.SelectGutter; x < hit.X+hit.W; x++ {
			cell := cells.CellAt(x, hit.Y)
			if cell.Width > 0 {
				expectThemeColor(t, hit.ID, cell.Style.Bg, field)
			}
		}
	}
	check(lang, theme.SettingsRowHighlight, theme.Raised)
	check(other, theme.Panel, theme.Raised)
	m, _ = update(m, tea.MouseMotionMsg{X: lang.X + lang.W - 1, Y: lang.Y})
	check(lang, theme.SettingsRowHighlight, theme.ButtonHoverBackground)
	m, _ = update(m, tea.MouseMotionMsg{X: other.X + 4, Y: other.Y})
	check(other, theme.SettingsRowHover, theme.ButtonHoverBackground)
	expectThemeColor(t, "arrow", themeViewCells(m).CellAt(other.X+other.W-1, other.Y).Style.Fg, theme.SelectEmphasis)
	check(lang, theme.SettingsRowHighlight, theme.Raised)
	if m.focus != lang.ID || findTarget(t, m, other.ID) != other {
		t.Fatal("hover changed the focus or hit region")
	}
	m, _ = update(m, tea.MouseMotionMsg{X: other.X - 1, Y: other.Y})
	check(other, theme.Panel, theme.Raised)
	check(lang, theme.SettingsRowHighlight, theme.Raised)
}
