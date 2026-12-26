package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestModalSurfaceUsesPaddingForLowColorOutline(t *testing.T) {
	for _, mode := range []struct {
		name    string
		profile colorprofile.Profile
		noColor bool
		framed  bool
	}{
		{"truecolor", colorprofile.TrueColor, false, false},
		{"256", colorprofile.ANSI256, false, false},
		{"16", colorprofile.ANSI, false, true},
		{"ascii", colorprofile.ASCII, false, true},
		{"NO_COLOR", colorprofile.TrueColor, true, true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			m := Model{width: 19, height: 9, colorProfile: mode.profile, noColor: mode.noColor}
			for _, size := range [][2]int{{11, 5}, {19, 5}, {11, 9}, {19, 9}} {
				w, h := size[0], size[1]
				s := m.newModalSurface(w, h)
				s.Put(2, 1, "按钮")
				hit := s.Screen(layout.Region{ID: "action", X: 2, Y: 1, W: 4, H: 1})
				x, y := (m.width-w)/2, (m.height-h)/2
				if hit != (layout.Region{ID: "action", X: x + 2, Y: y + 1, W: 4, H: 1}) {
					t.Fatalf("wrong screen coordinates at %v: %+v", size, hit)
				}
				view := s.Render(strings.Repeat(strings.Repeat(".", m.width)+"\n", m.height))
				assertCanvas(t, view, m.width, m.height)
				rows := strings.Split(ansi.Strip(view), "\n")
				if got := ansi.Cut(rows[hit.Y], hit.X, hit.X+hit.W); got != "按钮" {
					t.Fatalf("target at %v contains %q", size, got)
				}
				top, bottom := strings.Repeat(" ", w), strings.Repeat(" ", w)
				if mode.framed && (w < m.width || h < m.height) {
					edge := strings.Repeat("─", w-2)
					top, bottom = "┌"+edge+"┐", "└"+edge+"┘"
				}
				if ansi.Cut(rows[y], x, x+w) != top || ansi.Cut(rows[y+h-1], x, x+w) != bottom {
					t.Fatalf("wrong perimeter at %v:\n%s", size, strings.Join(rows, "\n"))
				}
				if y > 0 && rows[y-1] != strings.Repeat(".", m.width) {
					t.Fatalf("modal changed the backdrop at %v", size)
				}
			}
		})
	}
}

func TestModalSurfaceRestoresBackgroundBetweenControls(t *testing.T) {
	m := Model{width: 24, height: 8, colorProfile: colorprofile.TrueColor}
	s := m.newModalSurface(16, 4)
	action := theme.Render("按钮", theme.Foreground, theme.PrimaryButtonBackground, false)
	s.Put(2, 1, action+"  "+action)
	screen := uv.NewScreenBuffer(m.width, m.height)
	uv.NewStyledString(s.Render("")).Draw(screen, screen.Bounds())
	for _, sample := range []struct {
		x    int
		want string
	}{{0, modalBackground}, {2, theme.PrimaryButtonBackground}, {6, modalBackground}, {7, modalBackground}, {8, theme.PrimaryButtonBackground}, {12, modalBackground}} {
		cell := screen.CellAt(s.Bounds.X+sample.x, s.Bounds.Y+1)
		style := cell.Style
		style.Bg = lipgloss.Color(sample.want)
		if !cell.Style.Equal(&style) {
			t.Fatalf("cell at local column %d lost its %s background", sample.x, sample.want)
		}
	}
}

func TestModalBackdropFillsPartialWideCellsAtBothEdges(t *testing.T) {
	m := Model{width: 10, height: 3, form: "source", colorProfile: colorprofile.TrueColor}
	base := theme.Backdrop(strings.Repeat("中文中文中\n", 2) + "中文中文中")
	m.screen = m.newModalSurface(4, 1).Render(base) // Starts and ends halfway through a wide glyph.
	screen := uv.NewScreenBuffer(m.width, m.height)
	uv.NewStyledString(m.View().Content).Draw(screen, screen.Bounds())
	for _, x := range []int{2, 7} {
		cell := screen.CellAt(x, 1)
		style := cell.Style
		style.Bg = lipgloss.Color(theme.BackdropBackground)
		if cell.Content != " " || !cell.Style.Equal(&style) {
			t.Fatalf("column %d exposed a cell outside the modal: %+v", x, cell)
		}
	}
}
