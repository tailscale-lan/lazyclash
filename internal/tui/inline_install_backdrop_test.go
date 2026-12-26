package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/prefs"
)

func TestInstallGuideModalBackdrop(t *testing.T) {
	const w, h = 160, 45
	for _, mode := range []string{prefs.ThemeDark, prefs.ThemeLight} {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
			t.Run(mode+"/"+profile.String(), func(t *testing.T) {
				m := freshInstall(t, w, h)
				m.theme, m.colorProfile = mode, profile
				m.layout()
				button := findTarget(t, m, "setup.install")
				title := m.tr("dashboard.setup.coreTitle")
				bx, by := installTextPosition(t, ansi.Strip(m.screen), title)
				before := uv.NewScreenBuffer(w, h)
				uv.NewStyledString(m.View().Content).Draw(before, before.Bounds())

				m.openDownloads()
				m.layout()
				if m.inputLayer() != layerWizard || m.targetVisible(button.ID) {
					t.Fatal("dialog left background controls active")
				}
				covered := uv.NewScreenBuffer(w, h)
				uv.NewStyledString(m.View().Content).Draw(covered, covered.Bounds())
				// The card title remains visible beside the dialog.
				changed := false
				for x := bx; x < bx+ansi.StringWidth(title); x++ {
					a, b := before.CellAt(x, by), covered.CellAt(x, by)
					if a.Content != b.Content {
						t.Fatalf("card title moved at (%d, %d)", x, by)
					}
					changed = changed || !a.Style.Equal(&b.Style)
				}
				if !changed {
					t.Fatal("the text header was not shaded")
				}

				// Both actions use the same primary fill. Only the one
				// underneath the dialog should change.
				x := button.X + button.W - 2
				primary := before.CellAt(x, button.Y).Style.Bg
				fill := covered.CellAt(x, button.Y).Style.Bg
				if fill == primary || fill == covered.CellAt(0, button.Y).Style.Bg {
					t.Fatal("installation button lost its shaded fill")
				}
				save := findTarget(t, m, "save-network")
				if covered.CellAt(save.X+save.W/2, save.Y).Style.Bg != primary {
					t.Fatal("backdrop shading reached the dialog")
				}
			})
		}
	}
}

func TestInstallFormRemainsStaticAcrossMenuAndDialog(t *testing.T) {
	m := freshInstall(t, 133, 36)
	method := findTarget(t, m, "setup.method")
	install := findTarget(t, m, "setup.install")
	m, _ = click(m, method)
	if m.inputLayer() != layerMenu {
		t.Fatal("the menu did not take focus")
	}
	// The button remains visible. A click outside the selector only closes it.
	m, _ = click(m, install)
	if m.inputLayer() != layerPage || m.wizard.InstallRequested || m.busy {
		t.Fatal("the menu let a click through to the install button")
	}
	m, _ = click(m, method)
	m, _ = update(m, special(tea.KeyEnd), special(tea.KeyEnter))
	if m.inputLayer() != layerWizard || m.targetVisible(install.ID) {
		t.Fatal("dialog left the install button active")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.inputLayer() != layerPage || findTarget(t, m, method.ID) != method || findTarget(t, m, install.ID) != install {
		t.Fatal("returning from the dialog moved a form control")
	}
}

func TestInstallFormResizeBehindModal(t *testing.T) {
	m := freshInstall(t, 133, 36)
	m.openDownloads()
	for _, size := range [][2]int{{160, 45}, {40, 16}, {60, 20}, {120, 32}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if m.inputLayer() != layerWizard || m.targetVisible("setup.install") {
			t.Fatalf("resizing to %v exposed background controls or animation", size)
		}
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.inputLayer() != layerPage || !m.targetVisible("setup.install") {
		t.Fatal("dismissal failed to restore the install form")
	}
}
