package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestSearchFrameKeepsCursorAndClearAcrossGlyphCapabilities(t *testing.T) {
	for _, page := range []string{"connections", "rules", "logs", "providers"} {
		t.Run(page, func(t *testing.T) {
			m, id := cursorSearchModel(t, page)
			m.noColor, m.colorProfile = false, colorprofile.TrueColor
			m.switchGlyphs = switchGlyphs{left: true, right: true}
			m.layout()
			m, _ = clickTarget(t, m, id)
			m, _ = update(m, paste("中文A"), special(tea.KeyLeft))
			assertSearchCursorCell(t, m, "A")
			hit := findTarget(t, m, id)
			line := func() string {
				row := strings.Split(m.View().Content, "\n")[hit.Y+1]
				return ansi.Strip(ansi.Cut(row, hit.X, hit.X+hit.W))
			}
			framed := line()
			if !strings.HasPrefix(framed, "│ 中文A") || !strings.HasSuffix(framed, " │") {
				t.Fatalf("missing search frame or wrong text inset %q", framed)
			}
			clearID := searchClearID(id)
			if page == "providers" {
				clearID = "providers.clear"
			}
			clear := findTarget(t, m, clearID)
			m.switchGlyphs = switchGlyphs{}
			m.layout()
			if findTarget(t, m, id) != hit || findTarget(t, m, clearID) != clear || line() != framed {
				t.Fatalf("glyph detection changed search targets or text %q", line())
			}
			m.switchGlyphs = switchGlyphs{left: true, right: true}
			m.layout()
			m, _ = click(m, clear)
			if hasAction(m.targets, clearID) || m.focus != id || m.View().Cursor == nil {
				t.Fatal("clear did not restore the editor")
			}
		})
	}
}

func TestSearchFrameInvalidQueryKeepsActionStyles(t *testing.T) {
	const width = 44
	input := widget.NewSearchInput("搜索", 100, theme.Background)
	input.SetValue("[")
	state := widget.ControlState{Focus: "rules.search"}
	options := widget.MatchOptions{Regex: true}
	field := state.SearchField(input, "rules.search", "rules.clear", width, options.Buttons(state, "rules"), true)
	cells := uv.NewScreenBuffer(width, 1)
	uv.NewStyledString(field.Lines[1]).Draw(cells, cells.Bounds())
	query := cells.CellAt(2, 0)
	if query.Content != "[" || query.Style.Underline != uv.UnderlineNone {
		t.Fatal("validation should leave the query text unchanged")
	}
	for _, x := range []int{0, width - 1} {
		cell := cells.CellAt(x, 0)
		if cell.Content != "│" {
			t.Fatal("invalid search lost its border")
		}
		expectThemeColor(t, "invalid expression border", cell.Style.Fg, theme.Error)
	}
	expectThemeColor(t, "invalid expression surface", query.Style.Bg, theme.Background)
	for _, target := range field.Targets {
		if target.ID == "rules.search" {
			continue
		}
		cell := cells.CellAt(target.X+1, 0)
		if got, want := cell.Style.Underline != uv.UnderlineNone, target.ID == "rules.word"; got != want {
			t.Fatalf("invalid expression changed underline of %s", target.ID)
		}
	}
}
