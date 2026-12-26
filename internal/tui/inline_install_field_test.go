package tui

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestInstallFieldsPaintOneRowThroughPaddingAndClearAction(t *testing.T) {
	const width = 27
	source := widget.Select{Items: []widget.MenuItem{{ID: "stable", Label: "Stable · v1.19.34"}}, Value: "stable", Layout: widget.SelectField}
	field, hit := source.Render("setup.version", widget.ButtonOptions{}, false, width)
	if hit.W != width || hit.H != 1 || !strings.HasSuffix(ansi.Strip(field), "▾") {
		t.Fatalf("source field does not fill its column: %q %+v", field, hit)
	}
	input := textinput.New()
	input.SetValue("/tmp/mihomo")
	editor := widget.Input(input, widget.InputOptions{ID: "setup.local", ClearID: "setup.local.clear", FieldFace: true, Width: width, Focused: true})
	if len(editor.Lines) != 1 || len(editor.Targets) != 2 || editor.Targets[0].Y != 0 || editor.Targets[1].H != 1 || editor.Targets[1].InputWidth != widget.InputTextWidth(width, 0, true) {
		t.Fatalf("single-line input lost its clear action or editing geometry: %+v", editor.Targets)
	}
	invalid := widget.Input(input, widget.InputOptions{ID: "setup.local", FieldFace: true, Width: width, Focused: true, Invalid: true})
	focused, _ := source.Render("setup.version", widget.ButtonOptions{Focused: true}, false, width)
	for _, tc := range []struct{ line, edge, leading string }{{field, "", " "}, {focused, "", "›"}, {editor.Lines[0], "", "›"}, {invalid.Lines[0], theme.Error, "›"}} {
		screen := uv.NewScreenBuffer(width, 1)
		uv.NewStyledString(tc.line).Draw(screen, screen.Bounds())
		if screen.CellAt(0, 0).Content != tc.leading || ansi.StringWidth(tc.line) != width {
			t.Fatalf("unexpected marker or field width: %q", ansi.Strip(tc.line))
		}
		for x := 0; x < width; x++ {
			style := screen.CellAt(x, 0).Style
			expectThemeColor(t, "field fill", style.Bg, theme.Raised)
			if tc.edge == "" {
				if style.Underline != uv.UnderlineNone {
					t.Fatalf("dropdown cell %d has an underline", x)
				}
				continue
			}
			if style.Underline != uv.UnderlineSingle {
				t.Fatalf("missing lower edge at cell %d in %q", x, ansi.Strip(tc.line))
			}
			expectThemeColor(t, "lower edge", style.UnderlineColor, tc.edge)
		}
	}
	uncolored, _ := source.Render("setup.version", widget.ButtonOptions{Plain: true, Focused: true}, true, width)
	if s := ansi.Strip(uncolored); s[0] != '[' || !strings.HasSuffix(s, "▴]") {
		t.Fatalf("expanded plain selector lost its boundaries or chevron: %q", ansi.Strip(uncolored))
	}
	plain := widget.Input(input, widget.InputOptions{ID: "setup.local", ClearID: "setup.local.clear", FieldFace: true, Width: width, Focused: true, Plain: true})
	if s := ansi.Strip(plain.Lines[0]); !strings.HasPrefix(s, "[›/tmp/mihomo") || !strings.HasSuffix(s, "]") || plain.Targets[0] != editor.Targets[0] {
		t.Fatalf("focused plain input lost its brackets or moved the clear action: %q", s)
	}
	_, hit = source.Render("setup.version", widget.ButtonOptions{Disabled: true}, false, width)
	if hit.ID != "" {
		t.Fatal("disabled selector accepts input")
	}
}

func TestInstallSelectOpensFromEitherEdgeAndAlignsWithField(t *testing.T) {
	for _, edge := range []string{"left", "right"} {
		m := ready(&fakeBackend{})
		m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 28})
		field := findTarget(t, m, "setup.version")
		x := field.X
		if edge == "right" {
			x += field.W - 1
		}
		m, _ = update(m, tea.MouseClickMsg{X: x, Y: field.Y, Button: tea.MouseLeft})
		if !m.menu.SelectOpen(field.ID) || m.menu.Bounds().X != field.X {
			t.Fatalf("%s edge of %+v did not open a flush popup: %+v", edge, field, m.menu.Bounds())
		}
	}
}
