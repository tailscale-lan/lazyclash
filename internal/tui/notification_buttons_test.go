package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestSingleRowCancelIconUsesDangerHover(t *testing.T) {
	o := dashboardOptions{Busy: true, Locale: i18n.New(i18n.Chinese), Hover: "notification.cancel.7"}
	card := notice.Card(notice.Item{ID: 7, Kind: "working", Message: "Task"}, o.noticeView(), 18, 1, true)
	hit := findTarget(t, Model{targets: card.Targets}, o.Hover)
	screen := uv.NewScreenBuffer(card.Bounds.W, 1)
	uv.NewStyledString(card.Content).Draw(screen, screen.Bounds())
	for x := hit.X; x < hit.X+hit.W; x++ {
		expectThemeColor(t, "cancel surface", screen.CellAt(x, 0).Style.Bg, theme.NoticeSlate)
	}
	icon := screen.CellAt(hit.X+3, 0)
	if icon.Content != "■" {
		t.Fatalf("unexpected cancel icon %q", icon.Content)
	}
	expectThemeColor(t, "cancel icon", icon.Style.Fg, theme.NoticeCancelHover)
}

func TestNotificationSuccessPaintsOneSurfaceThroughItsControls(t *testing.T) {
	for _, compact := range []bool{false, true} {
		item := notice.Item{ID: 7, Kind: "done", Message: "Saved"}
		o := dashboardOptions{Locale: i18n.New(i18n.English), Focus: "notification.close.7"}
		card := notice.Card(item, o.noticeView(), 34, 4, compact)
		screen := uv.NewScreenBuffer(card.Bounds.W, card.Bounds.H)
		uv.NewStyledString(card.Content).Draw(screen, screen.Bounds())
		for y := range card.Bounds.H {
			for x := range card.Bounds.W {
				cell := screen.CellAt(x, y)
				// Compare the actual painted cells, including padding between
				// nested styled spans and the focused close button.
				color := theme.NoticeText
				switch cell.Content {
				case "✓":
					color = theme.NoticeCheck
				case "›":
					color = theme.Focus
				case " ":
					color = "" // Only the surface is visible here.
				}
				want := uv.Style{Fg: cell.Style.Fg, Bg: lipgloss.Color(theme.NoticeSlate)}
				if color != "" {
					want.Fg = lipgloss.Color(color)
				}
				if !cell.Style.Equal(&want) {
					t.Fatalf("compact=%t: cell %d,%d (%q) has style %+v, want %+v", compact, x, y, cell.Content, cell.Style, want)
				}
			}
		}
	}
}

func TestNotificationButtonsKeepTheirBoundsAndMessageWhenFocused(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{16, 20, 32, 54} {
			for _, plain := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%d/plain=%v", language, width, plain), func(t *testing.T) {
					o := dashboardOptions{Locale: i18n.New(language), Busy: true, PlainButtons: plain}
					item := notice.Item{ID: 7, Kind: "working", Message: "Saved.", Details: "Full details"}
					before := notice.Card(item, o.noticeView(), width, 5, width < 54)
					for _, target := range before.Targets {
						o.Focus, o.Hover = target.ID, target.ID
						after := notice.Card(item, o.noticeView(), width, 5, width < 54)
						if after.Bounds != before.Bounds || len(after.Targets) != len(before.Targets) {
							t.Fatal("focusing a toast action changed its geometry")
						}
						for index, hit := range after.Targets {
							if hit != before.Targets[index] {
								t.Fatalf("toast control moved after focus: before=%+v after=%+v", before.Targets[index], hit)
							}
							for _, other := range after.Targets[index+1:] {
								if layout.Overlap(hit, other) {
									t.Fatalf("toast buttons overlap: %+v %+v", hit, other)
								}
							}
							painted := ansi.Strip(ansi.Cut(strings.Split(after.Content, "\n")[hit.Y], hit.X, hit.X+hit.W))
							marker := "  "
							if hit.ID == target.ID {
								marker = " ›"
							}
							face := strings.TrimPrefix(painted, marker)
							if plain && hit.ID == target.ID && strings.ContainsAny(face, "×⋯■") {
								if !strings.HasPrefix(face, "[") || !strings.HasSuffix(face, "]") {
									t.Fatalf("plain icon lacks hover brackets: %q", face)
								}
							} else if !strings.HasSuffix(face, " ") {
								t.Fatalf("missing button padding: %q", face)
							}
							if !strings.HasPrefix(painted, marker) || strings.TrimSpace(face) == "" {
								t.Fatalf("toast button hit lost its marker, label, or padding: %q", painted)
							}
						}
						if !strings.Contains(ansi.Strip(after.Content), item.Message) {
							t.Fatal("toast controls displaced a short complete message")
						}
						assertCanvas(t, after.Content, after.Bounds.W, after.Bounds.H)
						assertRegions(t, after.Targets, after.Bounds.W, after.Bounds.H)
					}
				})
			}
		}
	}
}

func TestNotificationDetailsKeepsItsLabelOnHover(t *testing.T) {
	item := notice.Item{ID: 1, Kind: "done", Message: strings.Repeat("Long message. ", 16)}
	for _, tc := range []struct {
		width     int
		want, tip string
	}{
		{54, "Details", ""},
		{16, "[⋯]", "tooltip.noticeDetails"},
	} {
		o := dashboardOptions{Locale: i18n.New(i18n.English), PlainButtons: true, Hover: "notification.details.1"}
		card := notice.Card(item, o.noticeView(), tc.width, 2, true)
		var face string
		for _, hit := range card.Targets {
			if hit.ID == o.Hover {
				if hit.Tooltip.MessageKey != tc.tip {
					t.Fatalf("details at width %d: tooltip %q, want %q", tc.width, hit.Tooltip.MessageKey, tc.tip)
				}
				row := strings.Split(card.Content, "\n")[hit.Y]
				face = strings.TrimSpace(ansi.Strip(ansi.Cut(row, hit.X, hit.X+hit.W)))
			}
		}
		if face != tc.want {
			t.Fatalf("hovered Details at width %d rendered %q, want %q", tc.width, face, tc.want)
		}
	}
}

func TestNotificationCloseHighlightsOnlyItsButtonOnHover(t *testing.T) {
	for _, kind := range []string{"done", "error", "warning", "info", "working"} {
		for _, size := range [][2]int{{139, 38}, {40, 24}} {
			for _, surface := range []string{"toast", "detail"} {
				t.Run(fmt.Sprintf("%s/%dx%d/%s", kind, size[0], size[1], surface), func(t *testing.T) {
					m := profileNavigationModel(size[0], size[1])
					m.noColor, m.colorProfile = false, colorprofile.TrueColor
					m.notification.source = m.notificationSource()
					m.notification.Publish(notice.Item{Kind: kind, Message: "Test result"}, -1)
					id := m.notification.NextID
					control := fmt.Sprintf("notification.close.%d", id)
					if surface == "detail" {
						m.openNotifications(id)
						control = fmt.Sprintf("notification.panel.dismiss.%d", id)
					}
					m.layout()
					count := len(m.notification.Items)
					m = clickHoveredNotificationControl(t, m, control, "×", notice.Colors(kind).Background)
					if len(m.notification.Items) != count-1 {
						t.Fatal("clicking Close should dismiss one notification")
					}
				})
			}
		}
	}
}

func TestNotificationDetailsAndCancelHover(t *testing.T) {
	for _, width := range []int{139, 40, 24} {
		for _, action := range []string{"details", "cancel"} {
			t.Run(fmt.Sprintf("%d/%s", width, action), func(t *testing.T) {
				m := profileNavigationModel(width, 24)
				m.noColor, m.colorProfile = false, colorprofile.TrueColor
				m.locale = i18n.New(i18n.Chinese)
				if width == 24 {
					m.locale = i18n.New(i18n.English)
				}
				ctx := m.newJob("action")
				t.Cleanup(m.cancel)
				m.notification.source = m.notificationSource()
				m.notification.Publish(notice.Item{Kind: "working", Operation: m.notification.operation.ID,
					Message: strings.Repeat("Waiting for download. ", 160)}, -1)
				id := m.notification.NextID
				control := fmt.Sprintf("notification.%s.%d", action, id)
				m.layout()
				label := strings.Trim(m.tr("notification."+action), "[]")
				if width == 24 && action == "details" {
					label = "⋯"
				}
				m = clickHoveredNotificationControl(t, m, control, label, theme.NoticeSlate)
				if action == "details" && m.notification.Panel.DetailID != id || action == "cancel" && ctx.Err() == nil {
					t.Fatalf("click did not activate %s", control)
				}
			})
		}
	}
}

func clickHoveredNotificationControl(t *testing.T, m Model, control, label, background string) Model {
	t.Helper()
	hit := findTarget(t, m, control)
	before := themeViewCells(m)
	focus, detail := m.focus, m.notification.Panel.DetailID
	m, _ = update(m, tea.MouseMotionMsg{X: hit.X + hit.W - 2, Y: hit.Y})
	if findTarget(t, m, control) != hit || focus != m.focus || detail != m.notification.Panel.DetailID {
		t.Fatal("hover moved the target or keyboard focus")
	}
	hovered := themeViewCells(m)
	m, _ = update(m, tea.MouseMotionMsg{X: 0, Y: m.height - 1})
	away := themeViewCells(m)
	var painted strings.Builder
	icon := label == "×" || label == "⋯"
	for col := hit.X; col < hit.X+hit.W; col++ {
		old, active := before.CellAt(col, hit.Y), hovered.CellAt(col, hit.Y)
		want := old.Style
		if old.Width == 0 {
			continue // Continuation cell of a wide glyph.
		}
		if strings.TrimSpace(old.Content) != "" && old.Content != "›" {
			painted.WriteString(old.Content)
			if !icon {
				want.Attrs |= uv.AttrBold
			}
		}
		if icon && col >= hit.X+2 {
			want.Fg = lipgloss.Color(theme.NoticeIconHover)
		}
		expectThemeColor(t, "notification action background", active.Style.Bg, background)
		if old.Content != active.Content || !active.Style.Equal(&want) || !away.CellAt(col, hit.Y).Style.Equal(&old.Style) {
			t.Fatalf("unexpected hover style at %d,%d for %q: got %+v, want %+v", col, hit.Y, old.Content, active.Style, want)
		}
	}
	if painted.String() != label {
		t.Fatalf("expected %q within %s, got %q", label, control, painted.String())
	}
	m, _ = click(m, hit)
	return m
}
