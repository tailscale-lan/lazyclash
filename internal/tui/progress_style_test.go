package tui

import (
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestProgressByUsageAndDownloadCapability(t *testing.T) {
	m := Model{colorProfile: colorprofile.TrueColor, switchGlyphs: switchGlyphs{left: true, right: true}}
	for _, tc := range []struct {
		used  uint64
		color string
	}{{25, theme.Success}, {80, theme.Warning}, {95, theme.Error}, {101, theme.Error}} {
		info := app.ProfileInfo{Quota: &profile.Quota{UsedBytes: tc.used, TotalBytes: 100}}
		usage := profileview.Details(info, time.Now(), i18n.New("en"), 24, profileview.DetailOptions{
			Surface: theme.Panel,
		})[2]
		color, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(lipgloss.Color(tc.color)).Render("━"), "━")
		if !strings.Contains(usage, color+"━") || ansi.StringWidth(usage) != 24 || strings.ContainsAny(usage, "%\ue0b4\ue0b6") {
			t.Fatalf("unexpected usage track at %d%%: %q", tc.used, usage)
		}
	}
	bar := func() widget.Progress { return m.downloadBar(24, theme.Panel, widget.ProgressStrip) }
	if bar().Style != widget.ProgressRounded {
		t.Fatal("capable terminal did not select the rounded bar")
	}
	transfer := core.TransferRow{Fraction: 1, MeterColor: theme.Info}
	staged := transfer.Progress(bar())
	transfer.Ready = true
	if transfer.Progress(bar()) == staged {
		t.Fatal("download completion was mistaken for a committed file")
	}
	m.switchGlyphs.left = false
	if bar().Style != widget.ProgressStrip {
		t.Fatal("missing glyph did not retain existing strip")
	}
	m.switchGlyphs.left = true
	m.colorProfile = colorprofile.ANSI
	if ansi.Strip(bar().ViewAs(.5)) != "━━━━━━━━━━━━────────────" {
		t.Fatal("low-color download should have a visible track")
	}
}
