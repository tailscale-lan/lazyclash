package tui

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestMistReadableMetadataAndStatusText(t *testing.T) {
	pairs := []struct {
		name, ink, surface string
	}{
		{"sidebar labels", theme.Muted, theme.SidebarBackground},
		{"modal descriptions", theme.Muted, modalBackground},
		{"selected protocol", theme.Muted, theme.ProxyNodeSelectedBackground},
		{"hovered protocol", theme.Muted, theme.ButtonHoverBackground},
		{"selected fast delay", theme.Success, theme.ProxyNodeSelectedBackground},
		{"selected slow delay", theme.Warning, theme.ProxyNodeSelectedBackground},
		{"selected failed test", theme.Error, theme.ProxyNodeSelectedBackground},
		{"selected test in progress", theme.ProxyNodeEmphasizedBlue, theme.ProxyNodeSelectedBackground},
		{"website slow delay", theme.WebsiteSlowLatency, theme.HoverBackground},
		{"button link hover", theme.ButtonAccentHoverForeground, theme.Panel},
		{"hovered modal secondary button", theme.Foreground, theme.ModalButtonSecondaryHoverBackground},
		{"notification success", theme.NoticeCheck, theme.NoticeSlate},
		{"notification warning", theme.NoticeWarning, theme.NoticeSlate},
		{"notification error", theme.NoticeErrorMark, theme.NoticeErrorFill},
	}
	m := Model{width: len(pairs), height: 1, theme: prefs.ThemeLight}
	for _, pair := range pairs {
		m.screen += theme.Render("X", pair.ink, pair.surface, false)
	}
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI} {
		m.colorProfile = profile
		cells := themeViewCells(m)
		for i, pair := range pairs {
			s := cells.CellAt(i, 0).Style
			if ratio := terminalContrast(s.Fg, s.Bg); ratio < 4.5 {
				t.Errorf("%s %s contrast %.2f:1, want at least 4.5:1", profile, pair.name, ratio)
			}
		}
	}
}

func TestAuthDialogSecondaryActionsUseSoftThemeColors(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	m := openProxyAuthFixture(t, &fakeBackend{snapshot: settingsTestSnapshot()}, 120, 32)
	for _, tc := range []struct {
		theme, face, ink string
		indexedFace      ansi.IndexedColor
	}{
		{prefs.ThemeDark, "#4e5b67", theme.Foreground, 240},
		{prefs.ThemeLight, "#bac6cf", theme.MistBody, 250},
	} {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
			t.Run(tc.theme+"/"+profile.String(), func(t *testing.T) {
				m.theme, m.colorProfile = tc.theme, profile
				m.layout()
				cells := themeViewCells(m)
				for _, id := range []string{network.AuthAddID, "ports.cancel"} {
					hit := findTarget(t, m, id)
					style := cells.CellAt(hit.X+3, hit.Y).Style
					if style.Fg == nil || style.Bg == nil {
						t.Fatalf("%s is missing its label or background color", id)
					}
					if profile == colorprofile.TrueColor {
						expectThemeColor(t, id+" background", style.Bg, tc.face)
						expectThemeColor(t, id+" label", style.Fg, tc.ink)
					} else if style.Bg != tc.indexedFace {
						t.Errorf("%s background = %v, want index %d", id, style.Bg, tc.indexedFace)
					}
					if ratio := terminalContrast(style.Fg, style.Bg); ratio < 4.5 {
						t.Errorf("%s label contrast = %.2f:1", id, ratio)
					}
				}
			})
		}
	}
}

func TestMistInstallPathUsesReadableStateSurfaces(t *testing.T) {
	states := []struct {
		name, hover, value, ink, surface string
		busy                             bool
	}{
		{name: "idle", ink: theme.Muted, surface: theme.Raised},
		{name: "hover", hover: "setup.local", ink: theme.Muted, surface: theme.ButtonSecondaryHoverBackground},
		{name: "entered path", hover: "setup.local", value: "/opt/mihomo", ink: theme.Foreground, surface: theme.ButtonSecondaryHoverBackground},
		{name: "disabled under pointer", hover: "setup.local", busy: true, ink: theme.Muted, surface: theme.Panel},
	}
	for _, state := range states {
		for _, preference := range []string{prefs.ThemeLight, prefs.ThemeAuto} {
			for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI} {
				t.Run(fmt.Sprintf("%s/%s/%s", state.name, preference, profile), func(t *testing.T) {
					m := Model{width: 48, theme: preference, terminalLight: true, colorProfile: profile, hover: state.hover, busy: state.busy}
					form := m.installSourceForm(m.width, true)
					input := core.New().Local
					label := input.Placeholder
					if state.value != "" {
						input.SetValue(state.value)
						label = state.value
					}
					field := form.Field("local", input, m.width)
					m.screen, m.height = strings.Join(field.Lines, "\n"), len(field.Lines)
					cells := themeViewCells(m)
					for row, line := range field.Lines {
						before, _, found := strings.Cut(ansi.Strip(line), label)
						if !found {
							continue
						}
						style := cells.CellAt(ansi.StringWidth(before), row).Style
						if want := theme.ForegroundForProfile(lipgloss.Color(state.ink), profile, true); rgba(style.Fg) != rgba(want) {
							t.Errorf("path foreground = %v, want %v", style.Fg, want)
						}
						if want := theme.ForegroundForProfile(lipgloss.Color(state.surface), profile, true); rgba(style.Bg) != rgba(want) {
							t.Errorf("path background = %v, want %v", style.Bg, want)
						}
						if ratio := terminalContrast(style.Fg, style.Bg); ratio < 4.5 {
							t.Errorf("path contrast %.2f:1, want at least 4.5:1", ratio)
						}
						return
					}
					t.Fatalf("local path field did not show %q", label)
				})
			}
		}
	}
}

func TestMistLinkHoverKeepsDistinctReadableInk(t *testing.T) {
	options := widget.ButtonOptions{Kind: widget.ButtonText, Surface: theme.Panel}
	idle := widget.Button("Link", options)
	options.Hovered = true
	hover := widget.Button("Link", options)
	column := strings.Index(ansi.Strip(idle), "Link")
	m := Model{width: ansi.StringWidth(idle), height: 2, theme: prefs.ThemeLight, screen: idle + "\n" + hover}
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI} {
		m.colorProfile = profile
		cells := themeViewCells(m)
		before, after := cells.CellAt(column, 0).Style, cells.CellAt(column, 1).Style
		if rgba(before.Fg) == rgba(after.Fg) || rgba(before.Bg) != rgba(after.Bg) || terminalContrast(after.Fg, after.Bg) < 4.5 {
			t.Errorf("%s link hover lacks a distinct readable foreground: %+v -> %+v", profile, before, after)
		}
	}
}

func TestConnectionFocusInkInBothLayouts(t *testing.T) {
	for _, width := range []int{80, 160} {
		for _, preference := range []string{prefs.ThemeLight, prefs.ThemeDark} {
			for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI} {
				t.Run(fmt.Sprintf("%d/%s/%s", width, preference, profile), func(t *testing.T) {
					m := connectionsModel(t, &fakeBackend{})
					m.width, m.height, m.theme, m.colorProfile, m.noColor = width, 40, preference, profile, false
					m.focus, m.connections.Selected = "connection.first", "first"
					m.layout()
					target := findTarget(t, m, m.focus)
					cells := themeViewCells(m)
					arrow, host := cells.CellAt(target.X, target.Y), cells.CellAt(target.X+2, target.Y)
					if arrow.Content != "›" || host.Content != "o" {
						t.Fatalf("expected a focus marker and one.example.invalid, got %q %q", arrow.Content, host.Content)
					}
					light := preference == prefs.ThemeLight
					hostInk := theme.Focus
					if light {
						hostInk = theme.Foreground
					}
					for _, cell := range []struct {
						name, ink string
						x         int
					}{{"arrow", theme.Focus, target.X}, {"hostname", hostInk, target.X + 2}} {
						style := cells.CellAt(cell.x, target.Y).Style
						want := theme.ForegroundForProfile(lipgloss.Color(cell.ink), profile, light)
						if rgba(style.Fg) != rgba(want) {
							t.Errorf("%s foreground %v, want %v", cell.name, style.Fg, want)
						}
						if light && terminalContrast(style.Fg, style.Bg) < 4.5 {
							t.Errorf("%s lacks contrast on focused row: %+v", cell.name, style)
						}
					}
				})
			}
		}
	}
}
