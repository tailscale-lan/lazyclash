package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestNotificationLayoutSizesAndAlignsNewestCards(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.English), Width: 120, Height: 32, Page: "overview"}
	for i, message := range []string{"Old result", "Saved", "Selected subscription “Office network”"} {
		o.Notifications = append(o.Notifications, notice.Item{ID: uint64(i + 1), Kind: "done", Message: message})
	}
	layers := notificationLayout(o)
	if len(layers) != 3 || layers[0].ItemID != 3 || layers[1].ItemID != 2 || layers[2].ItemID != 1 {
		t.Fatalf("expected three cards ordered by recency: %+v", layers)
	}
	edge := o.Width - 3
	for _, layer := range layers {
		if layer.Bounds.X+layer.Bounds.W != edge {
			t.Fatalf("card or overflow label left its right anchor: %+v", layer.Bounds)
		}
	}
	if layers[1].Bounds.W != 26 || layers[0].Bounds.W <= layers[1].Bounds.W || layers[0].Bounds.W > notice.MaxWidth {
		t.Fatalf("the card width did not follow its content: %+v / %+v", layers[0].Bounds, layers[1].Bounds)
	}
	for index := range layers[:2] {
		item := o.Notifications[2-index]
		rows := strings.Split(ansi.Strip(layers[index].Content), "\n")
		if len(rows) != 3 || strings.TrimSpace(rows[0]+rows[2]) != "" ||
			!strings.Contains(rows[1], "✓ "+item.Message) || !strings.Contains(rows[1], "×") {
			t.Fatalf("expected a borderless card with padded result and close control: %q", rows)
		}
	}
	if layers[0].Bounds.Y != 1 || layers[1].Bounds.Y != layers[0].Bounds.Y+layers[0].Bounds.H+1 {
		t.Fatalf("expected one free row above the stack and between its cards: %+v / %+v", layers[0].Bounds, layers[1].Bounds)
	}

}

func TestProxyTestToastKeepsCountsVisibleAndStyled(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.Chinese)}
	name := strings.Repeat("代理组", 30)
	counts := "1 超时 · 2 失败"
	item := notice.Item{
		ID: 8, Kind: "info", GroupTestIssues: true, Message: "\x1b[31m" + name + "\x1b[0m\n" + counts,
	}
	for _, size := range []struct{ width, height int }{{52, 5}, {29, 2}, {29, 1}} {
		card := notice.Card(item, o.noticeView(), size.width, size.height, size.height < 3)
		assertCanvas(t, card.Content, card.Bounds.W, card.Bounds.H)
		assertRegions(t, card.Targets, card.Bounds.W, card.Bounds.H)
		plain := ansi.Strip(card.Content)
		if !strings.Contains(plain, counts) || strings.Contains(plain, "成功") || strings.Contains(card.Content, "\x1b[31m") || len(card.IDs) != 1 {
			t.Fatalf("%+v: unexpected group result: %s", size, plain)
		}
		headingRow := card.Targets[0].Y
		rows := strings.Split(plain, "\n")
		screen := uv.NewScreenBuffer(card.Bounds.W, card.Bounds.H)
		uv.NewStyledString(card.Content).Draw(screen, screen.Bounds())
		markerX := strings.Index(rows[headingRow], "!")
		if markerX < 0 {
			t.Fatalf("missing issue marker: %s", plain)
		}
		marker := screen.CellAt(markerX, headingRow)
		expectThemeColor(t, "issue marker", marker.Style.Fg, theme.NoticeErrorMark)
		expectThemeColor(t, "toast surface", marker.Style.Bg, theme.NoticeSlate)
		countsRow := headingRow
		if size.height > 1 {
			if !strings.Contains(rows[headingRow], "代理组") || !strings.Contains(rows[headingRow], "…") {
				t.Fatalf("long group name did not fit on title row: %s", plain)
			}
			expectThemeColor(t, "group title", screen.CellAt(markerX+2, headingRow).Style.Fg, theme.NoticeText)
			countsRow++
		}
		start := strings.Index(rows[countsRow], counts)
		if start < 0 {
			t.Fatalf("missing issue counts on row %d: %s", countsRow, plain)
		}
		expectThemeColor(t, "issue counts", screen.CellAt(start, countsRow).Style.Fg, theme.NoticeErrorMark)
	}
}

func TestNotificationLayoutKeepsSubscriptionInputAccessible(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {120, 32}, {80, 24}, {60, 20}, {120, 18}, {20, 7}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			o := dashboardOptions{Locale: i18n.New(i18n.English), Width: size[0], Height: size[1], Page: "profiles", Body: frame.Body{Block: layout.Block{Lines: strings.Split(strings.Repeat("body\n", 50), "\n")}}}
			g := dashboardGeometry(o)
			o.Body.Targets = []layout.Region{{ID: "profiles.url", W: g.Width, H: 3}}
			for id := uint64(1); id <= 3; id++ {
				o.Notifications = append(o.Notifications, notice.Item{ID: id, Page: "profiles", Kind: "error", Message: "Save failed. Check the connection and retry.", Details: "technical detail"})
			}
			layers := notificationLayout(o)
			if len(layers) == 0 {
				t.Fatal("notifications became inaccessible")
			}
			input := layout.Region{X: g.X, Y: g.Y, W: g.Width, H: 3}
			for _, layer := range layers {
				if layout.Overlap(layer.Bounds, input) {
					t.Fatalf("notification covered input: %+v", layer.Bounds)
				}
				assertRegions(t, append([]layout.Region{layer.Bounds}, layer.Targets...), o.Width, o.Height)
				for _, line := range strings.Split(layer.Content, "\n") {
					if ansi.StringWidth(line) != layer.Bounds.W {
						t.Fatalf("notification row width does not match bounds: %q", ansi.Strip(line))
					}
				}
			}
		})
	}
}

func TestNotificationDetailsMatchWhatTheCardCanDisplay(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.Chinese), PlainButtons: true}
	for _, shape := range []struct {
		width   int
		compact bool
	}{{54, false}, {36, true}} {
		for _, tt := range []struct {
			message, extra   string
			details, clipped bool
		}{
			{"已选用订阅「工作」", "", false, false},
			{"已选用订阅「工作」", " 已选用订阅「工作」 ", false, false},
			{"已选用订阅「工作」", "详细说明", false, false},
			{strings.Repeat("长订阅名", 100), "", true, true},
			{"一行\n二行", "", false, false},
		} {
			item := notice.Item{ID: 5, Page: "profiles", Context: "使用配置", Message: tt.message, Details: tt.extra, Kind: "done"}
			card := notice.Card(item, o.noticeView(), shape.width, 6, shape.compact)
			assertCanvas(t, card.Content, card.Bounds.W, card.Bounds.H)
			assertRegions(t, card.Targets, card.Bounds.W, card.Bounds.H)
			plain := ansi.Strip(card.Content)
			if hasAction(card.Targets, "notification.details.5") != tt.details || (len(card.IDs) == 0) != tt.clipped {
				t.Fatalf("%v/%q: unexpected controls or visibility: %+v", shape, tt.message, card)
			}
			if strings.Contains(plain, "…") != tt.clipped || strings.Contains(plain, item.Context) || strings.Contains(plain, o.Locale.T("notification.done")) {
				t.Fatalf("%v/%q: unexpected title or clipping: %s", shape, tt.message, plain)
			}
			for _, target := range card.Targets {
				row := strings.Split(plain, "\n")[target.Y]
				cells := strings.TrimSpace(layout.Slice(row, target.X, target.X+target.W))
				want := "×"
				if target.ID == "notification.details.5" {
					want = "详情"
				}
				if cells != want || target.ID == "notification.close.5" && !strings.Contains(row, string([]rune(tt.message)[0])) {
					t.Fatalf("%v/%q: control %q occupied %q on row %q", shape, tt.message, target.ID, cells, row)
				}
			}
		}
	}
}

func TestOversizedNotificationKeepsDetailAndCloseTargetsWhileTruncated(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.English), Width: 60, Height: 20, Page: "profiles", Body: frame.Body{Block: layout.Block{Lines: strings.Split(strings.Repeat("body\n", 50), "\n")}}}
	g := dashboardGeometry(o)
	o.Body.Targets = []layout.Region{{ID: "profiles.url", W: g.Width, H: 3}}
	o.Notifications = []notice.Item{{ID: 8, Kind: "error", Page: "profiles", Message: strings.Repeat("Complete user explanation. ", 40), Details: "full technical details"}}
	layers := notificationLayout(o)
	if len(layers) != 1 || len(layers[0].IDs) != 0 || !hasAction(layers[0].Targets, "notification.details.8") || !hasAction(layers[0].Targets, "notification.close.8") || !strings.Contains(ansi.Strip(layers[0].Content), "…") {
		t.Fatal("truncated notification lost its ellipsis, details or close action", layers)
	}
}

func TestNotificationHeaderRetainsTitleAndShowsShortCompleteMessage(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {120, 32}, {100, 24}, {80, 24}, {40, 24}, {60, 20}, {120, 18}} {
		for _, language := range []string{i18n.English, i18n.Chinese} {
			o := dashboardOptions{Locale: i18n.New(language), Width: size[0], Height: size[1], Page: "profiles", Body: frame.Body{Block: layout.Block{Lines: strings.Split(strings.Repeat("body\n", 50), "\n")}}}
			g := dashboardGeometry(o)
			o.Body.Targets = []layout.Region{{ID: "profiles.url", W: g.Width, H: 3}}
			o.Notifications = []notice.Item{{ID: 1, Page: "profiles", Context: "switch profile", Kind: "done", Message: "Saved"}}
			layers := notificationLayout(o)
			if len(layers) != 1 || len(layers[0].IDs) != 1 || len(layers[0].Targets) != 1 || layers[0].Targets[0].ID != "notification.close.1" {
				t.Fatalf("%v/%s: a complete success should show only the close control: %+v", size, language, layers)
			}
			if o.Width >= 100 && o.Height >= 24 {
				bounds := layers[0].Bounds
				if bounds.Y != 1 || bounds.Y+bounds.H > g.Y {
					t.Fatalf("%v: wide success should fit in the header with a top margin: %+v", size, bounds)
				}
			}
			without := o
			without.Notifications = nil
			base, _, _ := renderDashboard(without)
			screen, _, _ := renderDashboard(o)
			// With no header actions the last nonblank cell of the title
			// row includes the core state when the sidebar is folded.
			title := strings.TrimRight(ansi.Strip(strings.Split(base, "\n")[g.HeaderY]), " ")
			if !strings.HasPrefix(ansi.Strip(strings.Split(screen, "\n")[g.HeaderY]), title) {
				t.Fatalf("%v/%s: notification covered page title or core state", size, language)
			}
			plain := strings.Join(strings.Fields(strings.ReplaceAll(ansi.Strip(layers[0].Content), "│", " ")), " ")
			if !strings.Contains(plain, o.Notifications[0].Message) || strings.Contains(plain, o.Notifications[0].Context) || strings.Contains(plain, o.Locale.T("notification.done")) {
				t.Fatalf("%v/%s: explanation shortened: %s", size, language, plain)
			}
		}
	}
}

func TestOneRowWorkingNotificationKeepsItsMessageAndCancelAction(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.English), Width: 120, Height: 18, Page: "connections", Busy: true,
		Notifications: []notice.Item{{ID: 1, Kind: "working", Message: "Refreshing subscription"}}}
	o.Body.Targets = []layout.Region{{ID: "conn.search", W: dashboardGeometry(o).Width, H: 1}}
	layers := notificationLayout(o)
	if len(layers) != 1 || !hasAction(layers[0].Targets, "notification.cancel.1") || !strings.Contains(ansi.Strip(layers[0].Content), "Refreshing subscription") {
		t.Fatalf("folded task lost its progress or the entry to its controls: %+v", layers)
	}
}

func TestCompactNotificationKeepsOperationContext(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {60, 20}, {120, 18}} {
		o := dashboardOptions{Locale: i18n.New(i18n.English), Width: size[0], Height: size[1], Page: "overview", Notifications: []notice.Item{{ID: 1, Page: "overview", Context: "Stop service", Kind: "error", Message: "Stop failed. Please retry.", Details: "technical details"}}}
		layers := notificationLayout(o)
		if len(layers) != 1 || !strings.Contains(ansi.Strip(layers[0].Content), "Stop service") {
			t.Fatalf("%v: compact notification lost operation context: %+v", size, layers)
		}
	}
}

func TestSolidNotificationBesideFoldedSidebarTitle(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.English), Width: 100, Height: 24, Page: "connections"}
	base, _, _ := renderDashboard(o)
	titleY := dashboardGeometry(o).HeaderY
	title := strings.TrimRight(ansi.Strip(strings.Split(base, "\n")[titleY]), " ")
	o.Notifications = []notice.Item{{ID: 1, Kind: "error", Message: "Connection failed."}}
	layers := notificationLayout(o)
	if len(layers) != 1 || layers[0].Bounds.H != 3 || strings.ContainsAny(ansi.Strip(layers[0].Content), "╭╮╰╯│─") {
		t.Fatal("a wide page with free body space should use a padded solid card")
	}
	screen, _, _ := renderDashboard(o)
	if !strings.HasPrefix(ansi.Strip(strings.Split(screen, "\n")[titleY]), title) {
		t.Fatal("wide card covered the menu, logo, page title or core status")
	}
}

func TestNotificationPanelKeepsFullMessagesAndScrollableTechnicalDetails(t *testing.T) {
	items := []notice.Item{
		{ID: 1, Page: "profiles", Kind: "error", Message: "First explanation.", Details: strings.Repeat("Technical paragraph\n", 80) + "last-detail-marker"},
		{ID: 2, Page: "settings", Kind: "done", Message: "Second complete explanation."},
	}
	var panel notice.Panel
	panel.Show(1)
	panel.Render(items, 80, 24, notice.View{Locale: i18n.New(i18n.English)})
	panel.Key(special(tea.KeyEnd))
	screen, _ := panel.Render(items, 80, 24, notice.View{Locale: i18n.New(i18n.English)})
	if !strings.Contains(ansi.Strip(screen), "last-detail-marker") {
		t.Fatal("long diagnostic could not be read to its end")
	}
	if action := panel.Key(key("x")); action != "notification.panel.dismiss.1" {
		t.Fatal("detail view cannot close the specified notification", action)
	}
	if action := panel.Key(special(tea.KeyEscape)); action != "notification.panel.close" {
		t.Fatal("detail Escape did not return to the page", action)
	}
}

func TestNotificationPanelReflowsControlsAndCollapsesOnOutsideClick(t *testing.T) {
	items := []notice.Item{{ID: 1, Page: "profiles", Kind: "error", Message: "Retry saving."}}
	for _, size := range [][2]int{{120, 32}, {60, 20}, {20, 7}, {10, 4}, {1, 1}} {
		var panel notice.Panel
		panel.Show(1)
		screen, targets := panel.Render(items, size[0], size[1], notice.View{Locale: i18n.New(i18n.English)})
		assertCanvas(t, screen, panel.Bounds.W, panel.Bounds.H)
		assertRegions(t, targets, size[0], size[1])
		if action := panel.Mouse(tea.MouseClickMsg{X: -1, Y: -1, Button: tea.MouseLeft}); action != "notification.panel.close" {
			t.Fatal("outside click activated a notification action", action)
		}
		for _, target := range targets {
			if action := panel.Mouse(tea.MouseClickMsg{X: target.X, Y: target.Y, Button: tea.MouseLeft}); action != target.ID {
				t.Fatalf("mouse target %q returned %q", target.ID, action)
			}
		}
	}
}
