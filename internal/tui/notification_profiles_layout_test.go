package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestSubscriptionToolbarLeavesRoomForUpdateNotifications(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {139, 38}, {120, 32}, {80, 24}, {40, 24}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m := profileNavigationModel(size[0], size[1])
			m.locale = i18n.New(i18n.Chinese)
			m.profilesUI.URL.SetValue("https://example.test/feed")
			for _, item := range []notice.Item{
				{ID: 1, Page: "profiles", Kind: "working", Message: "正在更新配置…"},
				{ID: 1, Page: "profiles", Kind: "error", Context: "全部更新", StandaloneFailure: true, Message: "2 项失败", Details: "MarukoMihomo (1)：订阅下载失败\nMarukoMihomo：订阅下载失败"},
			} {
				m.busy = item.Kind == "working"
				m.notification.Items = []notice.Item{item}
				m.layout()
				if len(m.notification.Overlays) != 1 {
					t.Fatalf("expected one %s notification", item.Kind)
				}
				card := m.notification.Overlays[0]
				if m.busy && size[0] == 139 && card.Bounds.Y != 1 {
					t.Errorf("the progress card beside the address field begins on row %d, want 1", card.Bounds.Y)
				}
				if !m.busy && (size[0] == 139 || size[0] == 40) {
					field, create := findTarget(t, m, "profiles.url"), findTarget(t, m, "profiles.create")
					if wantY := max(field.Y+field.H, create.Y+create.H); card.Bounds.Y != wantY {
						t.Errorf("the report should begin directly below the toolbar on row %d, got %d", wantY, card.Bounds.Y)
					}
				}
				rows := strings.Split(ansi.Strip(card.Content), "\n")
				if len(card.IDs) != 1 || hasAction(card.Targets, "notification.details.1") ||
					strings.TrimSpace(rows[0]+rows[len(rows)-1]) != "" {
					t.Errorf("%s should show its full text and vertical padding, got %+v:\n%s", item.Kind, card.Bounds, strings.Join(rows, "\n"))
				}
				if !hasAction(card.Targets, "notification.close.1") || hasAction(card.Targets, "notification.cancel.1") != m.busy {
					t.Errorf("%s has incorrect controls: %+v", item.Kind, card.Targets)
				}
				if !m.busy {
					text := strings.Join(strings.Fields(strings.ReplaceAll(strings.Join(rows, ""), "×", "")), "")
					if !strings.Contains(text, "2项失败") || strings.Count(text, "订阅下载失败") != 2 {
						t.Errorf("incomplete update report: %s", text)
					}
					for _, id := range []string{"profiles.update-all", "profiles.url", "profiles.url.paste", "profiles.url.clear", "profiles.add", "profiles.create"} {
						findTarget(t, m, id)
					}
				}
			}
		})
	}
}

func TestShortSubscriptionNoticeStaysAboveToolbarWithTopMargin(t *testing.T) {
	m := profileNavigationModel(80, 24)
	m.locale = i18n.New(i18n.Chinese)
	m.notification.Items = []notice.Item{{ID: 1, Kind: "done", Message: "已更新"}}
	m.layout()
	cards := m.notification.Overlays
	if len(cards) != 1 || cards[0].Bounds.Y != 1 || len(cards[0].IDs) != 1 {
		t.Fatalf("a short confirmation belongs in the header with one row of margin: %+v", cards)
	}
}

func TestSubscriptionNoticePrefersCompleteTextWhenOnlyTwoRowsFit(t *testing.T) {
	o := dashboardOptions{Page: "profiles", Width: 90, Height: 9, Locale: i18n.New(i18n.English),
		Notifications: []notice.Item{{ID: 1, Kind: "error", Message: "Refresh failed", Details: "Connection timed out"}}}
	g := dashboardGeometry(o)
	// Two rows above the toolbar, one below it and none beside it.
	o.Body.Targets = []layout.Region{{ID: "profiles.url", W: g.Width, H: dashboardContentBottom(o) - g.Y - 1}}
	cards := notificationLayout(o)
	if len(cards) != 1 || cards[0].Bounds.Y != 0 || cards[0].Bounds.H != 2 || len(cards[0].IDs) != 1 ||
		!strings.Contains(ansi.Strip(cards[0].Content), "Connection timed out") {
		t.Fatalf("the two-line report was folded despite fitting above the toolbar: %+v", cards)
	}
}

func TestSubscriptionUpdateKeepsPaddingAfterScrollingPastToolbar(t *testing.T) {
	m := profileNavigationModel(40, 24)
	m, _ = update(m, special(tea.KeyEnd))
	if m.scroll == 0 || hasAction(m.targets, "profiles.url") {
		t.Fatal("End should scroll the address field out of the viewport")
	}
	m, cmd := clickTarget(t, m, "profiles.update-all")
	if !m.busy || cmd == nil || hasAction(m.targets, "profiles.url") || len(m.notification.Items) != 1 {
		t.Fatal("the header should start Update all from the scrolled page")
	}
	t.Cleanup(m.cancel)
	m.notification.Items[0].ShowAfter = time.Time{}
	m.layout()
	if len(m.notification.Overlays) != 1 {
		t.Fatal("expected the active update to show one progress card")
	}
	card := m.notification.Overlays[0]
	rows := strings.Split(ansi.Strip(card.Content), "\n")
	if len(rows) != 4 || strings.TrimSpace(rows[0]+rows[len(rows)-1]) != "" ||
		!hasAction(card.Targets, "notification.cancel.1") || !hasAction(card.Targets, "notification.close.1") {
		t.Fatalf("missing padding or actions on the scrolled progress card:\n%s", strings.Join(rows, "\n"))
	}
	g := dashboardGeometry(m.dashboardOptions())
	header := ansi.Strip(strings.Split(m.screen, "\n")[g.HeaderY])
	if !strings.Contains(header, pageTitle("profiles", m.locale)) {
		t.Fatalf("the progress card covered the page title: %q", header)
	}
}
