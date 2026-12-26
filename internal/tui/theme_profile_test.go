package tui

import (
	"image/color"
	"math"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestMarianaTerminalProfilesPreserveContentAndAttributes(t *testing.T) {
	content := "> Install · 已选择\nFailure: proxy unavailable\nnormal text 38;2;1;2;3"
	screen := ansi.NewStyle().Bold().ForegroundColor(lipgloss.Color(theme.Foreground)).BackgroundColor(lipgloss.Color(theme.Panel)).String() + content + ansi.ResetStyle
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI, colorprofile.ASCII, colorprofile.NoTTY} {
		t.Run(profile.String(), func(t *testing.T) {
			actual := terminalTheme(screen, profile)
			if ansi.Strip(actual) != content {
				t.Fatalf("terminal adaptation changed text: %q", actual)
			}
			if profile == colorprofile.TrueColor && actual != screen {
				t.Fatal("true color output was changed")
			}
			if profile >= colorprofile.ANSI && !strings.Contains(actual, "\x1b[1;") {
				t.Fatal("lost non-color bold attribute")
			}
			if profile < colorprofile.ANSI && strings.Contains(actual, "\x1b") {
				t.Fatal("uncolored output retained styling")
			}
			if profile == colorprofile.ANSI256 && (!strings.Contains(actual, "48;5;235") || strings.Contains(actual, "48;5;17m")) {
				t.Fatal("panel did not use neutral gray fallback")
			}
			if profile == colorprofile.ANSI && (!strings.Contains(actual, ";40m") || strings.Contains(actual, ";48;")) {
				t.Fatal("ANSI16 surface did not use basic black")
			}
		})
	}
}

func TestMarianaTerminalProfilePreservesSubparametersAndUnderlineColor(t *testing.T) {
	screen := "\x1b[4:3;58:2::133:179:224;48:2::38:45:52mFocused\x1b[m"
	actual := terminalTheme(screen, colorprofile.ANSI256)
	if !strings.Contains(actual, "4:3;58;5;110;48;5;235m") || ansi.Strip(actual) != "Focused" {
		t.Fatalf("lost SGR meaning: %q", actual)
	}
}

func TestXtermColorHint(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  []string
		want string
	}{
		{"Termius", []string{"TERM=xterm-256color", "TERM_PROGRAM=Termius"}, "truecolor"},
		{"empty hint", []string{"TERM=xterm-256color", "TERM_PROGRAM=Termius", "COLORTERM="}, "truecolor"},
		{"anonymous xterm", []string{"TERM=xterm-256color"}, "truecolor"},
		{"anonymous SSH", []string{"TERM=xterm-256color", "SSH_TTY=/dev/pts/2"}, "truecolor"},
		{"Otty without hint", []string{"TERM=xterm-256color", "TERM_PROGRAM=Otty"}, "truecolor"},
		{"Ghostty with generic TERM", []string{"TERM=xterm-256color", "TERM_PROGRAM=ghostty"}, "truecolor"},
		{"anonymous explicit indexed", []string{"TERM=xterm-256color", "COLORTERM=256color"}, "256color"},
		{"other terminal", []string{"TERM=xterm-256color", "TERM_PROGRAM=Apple_Terminal"}, ""},
		{"ANSI terminal", []string{"TERM=xterm-color"}, ""},
		{"tmux TERM over SSH", []string{"TERM=tmux-256color", "SSH_TTY=/dev/pts/2"}, ""},
		{"existing hint", []string{"TERM=xterm-256color", "TERM_PROGRAM=Termius", "COLORTERM=256color"}, "256color"},
		{"no color", []string{"TERM=xterm-256color", "TERM_PROGRAM=Termius", "NO_COLOR=1"}, ""},
		{"dumb", []string{"TERM=dumb", "TERM_PROGRAM=Termius"}, ""},
		{"inside tmux", []string{"TERM=xterm-256color", "TERM_PROGRAM=Termius", "TMUX=/tmp/tmux/default,1,0"}, ""},
		{"inside screen", []string{"TERM=xterm-256color", "TERM_PROGRAM=Termius", "STY=123.session"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := theme.ColorEnvironment(tc.env).Getenv("COLORTERM"); got != tc.want {
				t.Errorf("COLORTERM = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestNoColorCannotBeOverriddenByCapabilityResponse(t *testing.T) {
	for _, value := range []string{"1", "true", "yes", "false", "0", "please"} {
		profile := theme.Profile([]string{"TERM=xterm-256color", "NO_COLOR=" + value}, colorprofile.TrueColor)
		if profile != colorprofile.ASCII {
			t.Fatalf("NO_COLOR=%s did not disable color", value)
		}
		if terminalColor(lipgloss.Color(theme.Background), profile) != nil {
			t.Fatal("uncolored View still changes terminal background")
		}
	}
	if theme.Profile([]string{"NO_COLOR="}, colorprofile.TrueColor) != colorprofile.TrueColor {
		t.Fatal("empty NO_COLOR unexpectedly disabled color")
	}
}

func TestMarianaTrueColorAnd256Contrast(t *testing.T) {
	for _, pair := range []struct {
		name, foreground, background string
	}{
		{"body", theme.Foreground, theme.Background},
		{"modal body", theme.Foreground, modalBackground},
		{"muted on modal", theme.Muted, modalBackground},
		{"selection", theme.SelectionForeground, theme.SelectionBackground},
		{"button", theme.PrimaryButtonForeground, theme.PrimaryButtonBackground},
		{"secondary button", theme.Foreground, theme.ButtonSecondaryBackground},
		{"secondary button hover", theme.Foreground, theme.ButtonSecondaryHoverBackground},
		{"modal secondary button hover", theme.Foreground, theme.ModalButtonSecondaryHoverBackground},
		{"button hover", theme.Foreground, theme.ButtonHoverBackground},
		{"button selected", theme.Foreground, theme.ButtonSelectedBackground},
		{"button selected hover", theme.Foreground, theme.ButtonSelectedHoverBackground},
		{"ordinary node metadata and icons", theme.Muted, theme.GridCardBackground},
		{"ordinary node active spinner", theme.ProxyNodeEmphasizedBlue, theme.GridCardBackground},
		{"selected node metadata", theme.ProxyNodeEmphasizedMeta, theme.ProxyNodeSelectedBackground},
		{"selected node switching and active spinner", theme.ProxyNodeEmphasizedBlue, theme.ProxyNodeSelectedBackground},
		{"selected node error", theme.ProxyNodeEmphasizedError, theme.ProxyNodeSelectedBackground},
		{"hovered node error", theme.ProxyNodeEmphasizedError, theme.Raised},
		{"hovered node switching and active spinner", theme.ProxyNodeEmphasizedBlue, theme.Raised},
		{"selected node fast delay", theme.ProxyNodeEmphasizedFast, theme.ProxyNodeSelectedBackground},
		{"selected node slow delay", theme.ProxyNodeEmphasizedSlow, theme.ProxyNodeSelectedBackground},
		{"hovered node metadata", theme.ProxyNodeEmphasizedMeta, theme.Raised},
		{"hovered node fast delay", theme.ProxyNodeEmphasizedFast, theme.Raised},
		{"hovered node slow delay", theme.ProxyNodeEmphasizedSlow, theme.Raised},
		{"hovered website slow delay", theme.WebsiteSlowLatency, theme.HoverBackground},
		{"routing tab idle", theme.Muted, theme.Panel},
		{"routing tab selected", theme.Accent, theme.Panel},
		{"button primary hover", theme.PrimaryButtonForeground, theme.ButtonPrimaryHoverBackground},
		{"button danger", theme.ButtonDangerForeground, theme.Raised},
		{"button modal danger", theme.ButtonDangerForeground, theme.Panel},
		{"button danger hover", theme.ButtonDangerForeground, theme.ButtonDangerHoverBackground},
		{"button danger confirm", theme.PrimaryButtonForeground, theme.Error},
		{"button danger confirm hover", theme.PrimaryButtonForeground, theme.ButtonDangerForeground},
		{"error", theme.Error, theme.InputBackground},
		{"focus", theme.Focus, theme.Raised},
		{"accent", theme.Accent, theme.Raised},
		{"notification body", theme.NoticeText, theme.NoticeSlate},
		{"notification check", theme.NoticeCheck, theme.NoticeSlate},
		{"notification warning", theme.NoticeWarning, theme.NoticeSlate},
		{"notification failure", theme.NoticeErrorText, theme.NoticeErrorFill},
		{"notification failure mark", theme.NoticeErrorMark, theme.NoticeErrorFill},
		{"notification icon hover", theme.NoticeIconHover, theme.NoticeSlate},
		{"notification error icon hover", theme.NoticeIconHover, theme.NoticeErrorFill},
		{"notification cancel hover", theme.NoticeCancelHover, theme.NoticeSlate},
	} {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
			t.Run(profile.String()+"/"+pair.name, func(t *testing.T) {
				foreground := terminalColor(lipgloss.Color(pair.foreground), profile)
				background := terminalColor(lipgloss.Color(pair.background), profile)
				if ratio := terminalContrast(foreground, background); ratio < 4.5 {
					t.Fatalf("contrast %.2f:1 is below 4.5:1", ratio)
				}
			})
		}
	}
}

func TestProxyNodeActionIconsContrastOnSelectedCards(t *testing.T) {
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
		background := terminalColor(lipgloss.Color(theme.ProxyNodeSelectedBackground), profile)
		for _, foreground := range []string{theme.Muted, theme.Accent} {
			if ratio := terminalContrast(terminalColor(lipgloss.Color(foreground), profile), background); ratio < 3 {
				t.Errorf("%s selected node icon %s contrast is %.2f:1, want at least 3:1", profile, foreground, ratio)
			}
		}
	}
}

func TestButtonTerminalFallbacksKeepHoverAndSelectionDistinct(t *testing.T) {
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
		colors := []string{theme.ButtonSecondaryBackground, theme.ButtonSecondaryHoverBackground, theme.ButtonSelectedBackground, theme.ButtonSelectedHoverBackground}
		seen := map[color.Color]bool{}
		for _, value := range colors {
			c := terminalColor(lipgloss.Color(value), profile)
			if seen[c] {
				t.Fatalf("%s collapsed distinct button states at %s", profile, value)
			}
			seen[c] = true
		}
	}
}

func TestMarianaModelProfileAndResizeKeepWizardTaskAndFocus(t *testing.T) {
	for _, noColor := range []bool{false, true} {
		name, env := "colored", ""
		if noColor {
			name, env = "NO_COLOR", "please"
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv("NO_COLOR", env)
			m := ready(&fakeBackend{})
			m.openManagementWizard(false)
			m.wizard.Step = core.Source
			m.wizard.Specific = true
			m.wizard.Version.SetValue("v1.19.33")
			m.wizard.Focus = "version-input"
			ctx := m.newJob("resolve")
			defer m.cancel()
			id := m.id
			for _, size := range [][2]int{{160, 45}, {120, 32}, {80, 24}, {60, 20}, {120, 18}} {
				m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				for _, profile := range []colorprofile.Profile{colorprofile.ANSI256, colorprofile.ANSI, colorprofile.ASCII, colorprofile.TrueColor} {
					m, _ = update(m, tea.ColorProfileMsg{Profile: profile})
					view := m.View()
					if !m.wizard.Open || m.wizard.Step != core.Source || !m.wizard.Specific || m.wizard.Version.Value() != "v1.19.33" || m.wizard.Focus != "version-input" {
						t.Fatal("profile/resize changed wizard selection or focus")
					}
					if m.id != id || m.job != "resolve" || !m.busy || ctx.Err() != nil {
						t.Fatal("profile/resize changed the asynchronous task")
					}
					if view.BackgroundColor != nil || view.ForegroundColor != nil {
						t.Fatal("model view changes terminal default colors through OSC10/11")
					}
					if noColor || profile == colorprofile.ASCII {
						if strings.Contains(view.Content, "\x1b") {
							t.Fatal("uncolored model view retained terminal colors")
						}
					}
					assertCanvas(t, view.Content, size[0], size[1])
					assertRegions(t, m.targets, size[0], size[1])
				}
			}
			m.abortLookup()
			before := m.wizard.Focus
			m, _ = update(m, special(tea.KeyTab))
			if m.wizard.Focus == before || !strings.Contains(ansi.Strip(m.View().Content), "›") {
				t.Fatal("keyboard focus is not operable and visible after terminal changes")
			}
		})
	}
}

func terminalContrast(a, b color.Color) float64 {
	luminance := func(c color.Color) float64 {
		r, g, b, _ := c.RGBA()
		linear := func(v uint32) float64 {
			f := float64(v) / 65535
			if f <= 0.04045 {
				return f / 12.92
			}
			return math.Pow((f+0.055)/1.055, 2.4)
		}
		return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
	}
	l1, l2 := luminance(a), luminance(b)
	return (math.Max(l1, l2) + 0.05) / (math.Min(l1, l2) + 0.05)
}
