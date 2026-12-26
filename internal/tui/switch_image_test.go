package tui

import (
	"image"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestSwitchGraphicsWithoutGlyphs(t *testing.T) {
	const id = "settings.ipv6"
	const support = uv.UnknownApcEvent("\x1b_25a1;s;fmt=vg\x1b\\")
	const absent = uv.UnknownApcEvent("\x1b_25a1;q;cp=e0b6;status=\x1b\\")
	const partial = uv.UnknownOscEvent("\x1b]7771;!;57526\x07")
	kitty := tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 15, CellHeight: 30}
	for _, tc := range []struct {
		name    string
		env     tea.EnvMsg
		replies []tea.Msg
	}{
		{"graphics first", tea.EnvMsg{"TERM=xterm-ghostty"}, []tea.Msg{kitty, support, absent}},
		{"glyphs first", tea.EnvMsg{"TERM=xterm-256color"}, []tea.Msg{partial, kitty}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
			directionCleanup(t, &m)
			m.noColor, m.colorProfile = false, colorprofile.TrueColor
			m.page, m.settings.Tab, m.focus, m.width, m.height = "settings", settings.Network, id, 160, 45
			m.snapshot.CoreSettings.IPv6 = "on"
			m.layout()
			hit := findTarget(t, m, id)
			m, _ = update(m, tc.env)
			for _, reply := range tc.replies {
				m, _ = update(m, reply)
			}
			if got := settingsPaintedTarget(t, m.screen, m.targets, id); !strings.HasSuffix(got, "░░██") {
				t.Fatalf("missing glyphs must still select a safe text fallback, got %q", got)
			}
			check := func(pos float64, hovered bool) {
				t.Helper()
				want := (widget.Switch{}).CapsuleImage(pos, image.Pt(15, 30), colorprofile.TrueColor, false, hovered)
				want.X, want.Y = hit.X+hit.W-4, hit.Y
				for _, img := range m.View().Images {
					if img == want {
						return
					}
				}
				t.Fatalf("missing graphic capsule at position %v", pos)
			}
			check(1, false)
			m, _ = update(m, tea.MouseMotionMsg{X: hit.X + hit.W - 1, Y: hit.Y})
			check(1, true)
			m, _ = update(m, tea.MouseMotionMsg{X: hit.X, Y: hit.Y})
			check(1, false)
			cells := themeViewCells(m)
			bg := cells.CellAt(hit.X+hit.W-5, hit.Y).Style.Bg
			for _, x := range []int{hit.X + hit.W - 4, hit.X + hit.W - 1} {
				if cells.CellAt(x, hit.Y).Style.Bg != bg {
					t.Fatal("pixel background would show through the rounded corners")
				}
			}
			if m.switchFrameInterval() != time.Second/switchImageFPS {
				t.Fatal("missing glyphs changed the graphical frame rate")
			}
			m.animateSwitch(id, true)
			start := m.switchMotion.slides[0].start
			m.syncSwitchMotion()
			m, _ = update(m, switchTick{due: m.switchMotion.due, at: start.Add(switchDuration / 4)})
			check(3.0/16, false)
			m = finishSwitchMotion(t, m)
			m, _ = update(m, tea.ImageSupportMsg{})
			if len(m.View().Images) != 0 || m.switchGlyphs.capsule() {
				t.Fatal("losing graphics must restore the pixel fallback")
			}
			m, _ = update(m, tea.EnvMsg{"TERM=xterm-ghostty", "LAZYCLASH_SWITCH_STYLE=pixel"})
			m, _ = update(m, kitty)
			if len(m.View().Images) != 0 {
				t.Fatal("explicit pixel style must ignore graphics reports")
			}
		})
	}
}

func TestSwitchImageCapabilitiesAndClipping(t *testing.T) {
	pos := .375
	face := (widget.Switch{}).View(widget.SwitchOptions{Capsule: true, Position: &pos})
	makeModel := func() Model {
		m := Model{width: 20, height: 4, colorProfile: colorprofile.ANSI256}
		m, _ = update(m, tea.EnvMsg{"TERM=xterm-256color"})
		m.screen = "\nCaption\n  开关" + face + "\n"
		m.targets = []layout.Region{{ID: "switch", X: 2, Y: 1, W: 16, H: 2, Switch: true}}
		m.switchMotion.slides = []switchSlide{{id: "switch", position: pos}}
		return m
	}
	set := func(m Model, protocol tea.ImageProtocol, height int) Model {
		m, _ = update(m, tea.ImageSupportMsg{Protocol: protocol, CellWidth: 12, CellHeight: height})
		return m
	}
	check := func(m Model, visible bool) {
		t.Helper()
		view := m.View()
		if visible {
			if len(view.Images) != 1 || view.Images[0].X != 8 || view.Images[0].Y != 2 || view.Images[0].Width != 4 || view.Images[0].Height != 1 {
				t.Fatalf("incorrect placement: %v", view.Images)
			}
		} else if len(view.Images) > 0 {
			t.Fatalf("expected text fallback for %+v, got %v", m.switchGraphics, view.Images)
		}
	}
	m := makeModel()
	check(m, false)
	check(set(m, tea.ImageProtocolHalfBlocks, 24), false)
	check(set(m, tea.ImageProtocolITerm2, 24), false)
	check(set(m, tea.ImageProtocolSixel, 24), false)
	check(set(m, tea.ImageProtocolKitty, 24), true)
	m, _ = update(m, tea.ModeReportMsg{Mode: ansi.ModeSynchronizedOutput, Value: ansi.ModeReset})
	check(set(m, tea.ImageProtocolITerm2, 24), true)
	check(set(m, tea.ImageProtocolSixel, 25), false)
	check(set(m, tea.ImageProtocolKitty, 0), false)
	check(set(m, tea.ImageProtocolKitty, 1<<20), false)
	m = set(m, tea.ImageProtocolSixel, 24)
	check(m, true)
	m.height = 3
	check(m, false)
	m = set(m, tea.ImageProtocolKitty, 24)
	check(m, true)
	m.noColor = true
	check(m, false)
	m.noColor = false
	m.colorProfile = colorprofile.ANSI
	check(m, false)
	m.colorProfile = colorprofile.TrueColor
	m.screen = strings.Replace(m.screen, face, layout.Crop(face, 5), 1)
	check(m, false)
	m = makeModel()
	m = set(m, tea.ImageProtocolKitty, 24)
	m.targets[0].Switch = false
	check(m, false)
	m.targets[0].Switch = true
	m.switchGraphics.requested = false
	check(m, false)
}

func TestSwitchFilterRejectsImplausibleMeasurements(t *testing.T) {
	m := Model{width: 80, height: 24}
	for _, msg := range []tea.Msg{uv.CellSizeEvent{Width: 11, Height: 21}, uv.PixelSizeEvent{Width: 880, Height: 504}, tea.WindowSizeMsg{Width: 80, Height: 24}} {
		if filterImageSize(m, msg) != msg {
			t.Fatalf("dropped %v", msg)
		}
	}
	for _, msg := range []tea.Msg{uv.CellSizeEvent{Width: 0, Height: 24}, uv.CellSizeEvent{Width: 1 << 20, Height: 15}, uv.PixelSizeEvent{Width: 800, Height: 1 << 24}} {
		if filterImageSize(m, msg) != nil {
			t.Fatalf("passed invalid size %v", msg)
		}
	}
}
