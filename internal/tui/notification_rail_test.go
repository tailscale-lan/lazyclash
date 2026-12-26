package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestNotificationRailPreservesWrappedContentAndActions(t *testing.T) {
	for _, kind := range []string{"done", "warning", "error", "working", "info"} {
		item := notice.Item{ID: 12, Kind: kind, Message: "订阅更新完成\n代理组已重新加载", Details: "测试详情"}
		for _, width := range []int{19, 26, 35, 52} {
			for _, compact := range []bool{true, false} {
				o := dashboardOptions{Locale: i18n.New(i18n.Chinese), Busy: true, Spinner: "⠴"}
				plain := notice.Card(item, o.noticeView(), width, 5, compact)
				o.NotificationStyle = widget.NotificationRail
				card := notice.Card(item, o.noticeView(), width, 5, compact)
				if plain.Bounds != card.Bounds || !slices.Equal(plain.Targets, card.Targets) {
					t.Fatalf("rail changed notification targets at %d columns", width)
				}
				body := ansi.Strip(card.Content)
				if strings.ReplaceAll(body, "▎", " ") != ansi.Strip(plain.Content) {
					t.Fatalf("rail covered content for %s at %d columns\n%s", kind, width, body)
				}
				if width < notice.MinWidth {
					if strings.Contains(body, "▎") {
						t.Fatal("rail consumed text without a left inset")
					}
					continue
				}
				screen := uv.NewScreenBuffer(card.Bounds.W, card.Bounds.H)
				uv.NewStyledString(card.Content).Draw(screen, screen.Bounds())
				for y := 0; y < card.Bounds.H; y++ {
					left := screen.CellAt(0, y)
					if left.Content != "▎" {
						t.Fatalf("missing rail at row %d for %s", y, kind)
					}
					expectThemeColor(t, "notification rail", left.Style.Fg, notice.Colors(kind).Signal)
				}
			}
		}
	}
}

func TestNotificationRailUsesColorIndependentlyOfCapsuleFont(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.switchGlyphs = switchGlyphs{}
	if m.dashboardOptions().NotificationStyle != widget.NotificationRail {
		t.Fatal("a rail does not need private-use glyphs")
	}
	m.colorProfile = colorprofile.ANSI
	if m.dashboardOptions().NotificationStyle != widget.NotificationPlain {
		t.Fatal("low color should retain the icon and plain surface")
	}
}
