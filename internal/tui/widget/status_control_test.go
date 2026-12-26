package widget

import (
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestStatusControlUsesLocalizedFacesAndTerminalCells(t *testing.T) {
	for _, tc := range []struct {
		control      StatusControl
		label, color string
	}{
		{StatusControl{}, "○ 已关闭", theme.Muted},
		{StatusControl{Toggle: Switch{On: true}}, "● 已开启", theme.Success},
		{StatusControl{Toggle: Switch{On: true}, OnLabel: "\x1b[31mCore\a核心\x1b[0m\n e\u0301 🇨🇳 👩‍💻"}, "● Core 核心 e\u0301 🇨🇳 👩‍💻", theme.Success},
		{StatusControl{Toggle: Switch{Disabled: true}, OffLabel: "Stopped"}, "○ Stopped", theme.Muted},
		{StatusControl{Toggle: Switch{Pending: true, On: true}, Message: "Stopping…"}, "◌ Stopping…", theme.Accent},
		{StatusControl{Toggle: Switch{Disabled: true}, Message: "Unknown", Color: theme.Warning}, "Unknown", theme.Warning},
	} {
		label, ink := tc.control.StatusFace()
		if label != tc.label || ink != tc.color {
			t.Fatalf("status face: %q %s, want %q %s", label, ink, tc.label, tc.color)
		}
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI, colorprofile.ASCII} {
			for _, focused := range []bool{false, true} {
				o := ButtonOptions{Kind: ButtonText, Surface: theme.Panel, TextColor: ink, Plain: profile == colorprofile.ASCII, Focused: focused, Disabled: !tc.control.Toggle.Enabled()}
				view := theme.Adapt(Button(label, o), profile, false)
				if !strings.Contains(ansi.Strip(view), tc.label) || ansi.StringWidth(view) != 4+ansi.StringWidth(tc.label) || strings.Contains(view, "\x1b[31mCore") {
					t.Fatalf("profile=%v focus=%t: %q", profile, focused, view)
				}
				if strings.Contains(ansi.Strip(view), IconFocus) != (focused && tc.control.Toggle.Enabled()) {
					t.Fatalf("unexpected focus: %q", view)
				}
				for _, width := range []int{1, 2, 4, 6, 9, 18, 32} {
					if painted := layout.Pad(view, width); ansi.StringWidth(painted) != width || strings.ContainsAny(ansi.Strip(painted), "\r\t\n") {
						t.Fatalf("%q exceeds %d terminal cells", painted, width)
					}
				}
			}
		}
	}
}

func TestStatusControlWaitingDoesNotBlockReversal(t *testing.T) {
	status := StatusControl{Toggle: Switch{On: true}, Waiting: true, Message: "Waiting"}
	if label, _ := status.StatusFace(); label != "◌ Waiting" || status.Label() != "Waiting" {
		t.Fatalf("status %q, label %q", label, status.Label())
	}
	if on, ok := status.Toggle.Intent(); !ok || on {
		t.Fatal("waiting for observation must not prevent turning off a saved request")
	}
	status.Toggle.Pending = true
	if _, ok := status.Toggle.Intent(); ok {
		t.Fatal("in-flight operation allowed duplicate submission")
	}
}

func TestStatusControlNerdIconsCoverCoreExceptions(t *testing.T) {
	for _, tc := range []struct {
		control StatusControl
		icon    string
		label   string
	}{
		{StatusControl{Icons: NerdIcons, Toggle: Switch{On: true}}, IconOn, "已开启"},
		{StatusControl{Icons: NerdIcons, Toggle: Switch{Pending: true}, Message: "等待"}, IconWaiting, "等待"},
		{StatusControl{Icons: NerdIcons, MessageIcon: IconAlert, Message: "内核启动失败", Color: theme.Error}, IconAlert, "内核启动失败"},
		{StatusControl{Icons: NerdIcons, MessageIcon: IconUnavailable, Message: "状态未知", Color: theme.Warning}, IconUnavailable, "状态未知"},
	} {
		got, _ := tc.control.StatusFace()
		want := NerdIcons.Prefix(tc.icon) + tc.label
		if got != want {
			t.Fatalf("Nerd status = %q, want %q", got, want)
		}
		if strings.Contains(got, tc.icon) || strings.Contains(got, "!") || strings.Contains(got, "?") {
			t.Fatalf("status retained a basic exception marker: %q", got)
		}
	}
}

func TestStatusMessageDoesNotChooseItsOwnIcon(t *testing.T) {
	for _, icons := range []Icons{BasicIcons, NerdIcons} {
		s := StatusControl{Icons: icons, Message: "? untranslated text"}
		if face, _ := s.StatusFace(); face != s.Message || s.Label() != s.Message {
			t.Fatalf("status punctuation was interpreted as an icon: %q", face)
		}
	}
}
