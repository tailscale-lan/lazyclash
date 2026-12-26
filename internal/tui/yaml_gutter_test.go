package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestWorkspaceYAMLGutterKeepsOnlyRightDivider(t *testing.T) {
	for _, width := range []int{118, 80} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, b := customizationFixtureModel(t)
			m.noColor = false
			m, _ = update(m, tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
			m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 24})
			b.saved.Documents.Rules = "prepend: [] # " + strings.Repeat("界", 70) + "[tail]\n" + strings.Repeat("# note\n", 110)
			m.finishCustomization(t, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
			m, _ = click(m, findTarget(t, m, overrides.RowID(overrides.RulesItem)))
			doc := findTarget(t, m, overrides.DocumentID)
			screen := themeViewCells(m)
			if m.customizationWide() && screen.CellAt(doc.X-2, doc.Y).Content != "│" {
				t.Fatal("removing the document gutter erased the rail divider")
			}
			if screen.CellAt(doc.X, doc.Y).Content != " " {
				t.Fatal("left numbered-gutter rule should become padding")
			}
			expectThemeColor(t, "preview padding blends into the YAML surface", screen.CellAt(doc.X, doc.Y).Style.Bg, theme.YAMLEditorBackground)
			divider := doc.X + m.profileDialogs.customization.Inline.Digits + 2
			if got := screen.CellAt(divider, doc.Y).Content; got != "│" ||
				screen.CellAt(divider-1, doc.Y).Content != "1" ||
				screen.CellAt(divider+1, doc.Y).Content != " " ||
				screen.CellAt(divider+2, doc.Y).Content != "p" {
				t.Fatal("right-aligned number/divider/gap/YAML layout changed:", got)
			}
			expectThemeColor(t, "preview gutter divider", screen.CellAt(divider, doc.Y).Style.Fg, theme.Divider)
			m, _ = click(m, doc)
			screen = themeViewCells(m)
			expectThemeColor(t, "focused gutter number", screen.CellAt(divider-1, doc.Y).Style.Fg, theme.Accent)
			expectThemeColor(t, "focused gutter divider stays quiet", screen.CellAt(divider, doc.Y).Style.Fg, theme.Divider)
			m.profileDialogs.customization.Inline.Viewport.ScrollRight(1000)
			m.layout()
			line := strings.Split(ansi.Strip(m.View().Content), "\n")[doc.Y]
			got := ansi.Cut(line, doc.X, doc.X+doc.W)
			if !strings.HasPrefix(got, "    1│ ") || !strings.Contains(got, "[tail]") {
				t.Fatalf("horizontal scrolling with wide characters moved the gutter or clipped the end: %q", got)
			}
		})
	}
}

func TestYAMLEditorGutterDoesNotMoveTheTextOrCursor(t *testing.T) {
	const width, height = 28, 8
	raw := "key: \"" + strings.Repeat("界", 18) + "\"\nport: 80\n"
	e := document.NewEditor(raw)
	e.SetVirtualCursor(false)
	e.Focus()
	lines := e.Lines(width, height)
	screen := uv.NewScreenBuffer(width, height)
	uv.NewStyledString(strings.Join(lines, "\n")).Draw(screen, screen.Bounds())
	textX := width - e.Width() - document.TextareaInset
	divider := textX - 2
	if screen.CellAt(divider-1, 0).Content != "1" || screen.CellAt(divider, 0).Content != "│" ||
		screen.CellAt(divider+1, 0).Content != " " || screen.CellAt(textX, 0).Content != "k" ||
		screen.CellAt(divider-1, 1).Content != " " || screen.CellAt(divider, 1).Content != "│" {
		t.Fatal("wrong editor gutter on numbered or wrapped rows")
	}
	expectThemeColor(t, "editor gutter divider", screen.CellAt(divider, 0).Style.Fg, theme.Divider)
	if cursor := e.Cursor(); cursor.Position.X != textX || cursor.Position.Y != 0 || e.Value() != raw {
		t.Fatalf("gutter moved Bubbles' native cursor or changed the YAML: %+v", cursor)
	}
}

func TestWorkspaceDiffAndDiagnosticsKeepTheirOwnBorder(t *testing.T) {
	m := openWorkspaceFooterFixture(t, "en", 118, 24)
	for _, tab := range []string{"diff", "diagnostics"} {
		m.profileDialogs.customization.FullDiff = true
		m, _ = clickTarget(t, m, overrides.PreviewPrefix+tab)
		doc := findTarget(t, m, overrides.DocumentID)
		if canvas := themeViewCells(m); canvas.CellAt(doc.X, doc.Y).Content != "│" {
			t.Fatalf("YAML gutter change affected the %s view", tab)
		}
	}
}
