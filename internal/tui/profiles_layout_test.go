package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestSubscriptionInputAlignsWithRulesSearch(t *testing.T) {
	for _, size := range [][2]int{{160, 40}, {80, 24}, {60, 18}} {
		m := profileNavigationModel(size[0], size[1])
		field := findTarget(t, m, "profiles.url")
		rules, id := searchFieldModel(t, "rules", size[0], size[1])
		search := findTarget(t, rules, id)
		if field.Y != search.Y {
			t.Errorf("%v: subscription input starts at row %d, rules search at %d", size, field.Y, search.Y)
		}
	}
}

func TestProfileCardsKeepBoundedMetadataAndAlignedStatus(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{12, 16, 28, 55} {
			t.Run(fmt.Sprintf("%s/%d", language, width), func(t *testing.T) {
				m := profilesPreview(false)
				m.width, m.height = 160, 40
				m.colorProfile, m.noColor = colorprofile.TrueColor, false
				m.locale = i18n.New(language)
				m.snapshot.ProfileDetails[1].Origin = strings.Repeat("long-source.", 12) + "example"
				for index := range profileview.IDs(m.snapshot.Profiles) {
					card := m.profileView().Card(index, width)
					if len(card.Lines) != 6 {
						t.Fatalf("card %d should have five rows and a decorative lower edge, got %d rows", index, len(card.Lines))
					}
					for row, line := range card.Lines {
						if ansi.StringWidth(line) != width {
							t.Fatalf("card %d row %d exceeds its column: %q", index, row, ansi.Strip(line))
						}
					}
					plain := ansi.Strip(strings.Join(card.Lines, "\n"))
					if strings.Contains(plain, m.tr("profiles.kind")) {
						t.Fatalf("card retains detail-only metadata: %s", plain)
					}
					for _, target := range card.Targets {
						if target.X+target.W > width || target.Y+target.H > len(card.Lines)-1 {
							t.Fatalf("card control left its painted bounds: %+v", target)
						}
					}
				}
			})
		}
	}
}

func TestFailedProfileCardWrapsReasonAndKeepsRetryInsideItsRow(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{22, 106} {
			t.Run(fmt.Sprintf("%s/%d", language, width), func(t *testing.T) {
				m := profilesPreview(false)
				m.locale = i18n.New(language)
				info := profileview.Find(&m.snapshot, "Home")
				info.Validated = false
				info.ValidationFailure = profile.ValidationFailure{Code: "diagnostic.config.ruleOutbound", Entry: 2}
				grid := m.profileView().Grid(width)
				body := m.profileView().Paint(grid, 0, grid.Total)
				card := grid.Card(1)
				nav := m.profileView().Targets(width)
				for _, target := range body.Targets {
					switch target.ID {
					case "profiles.menu.0", "profiles.menu.1", "profiles.refresh.0", "profiles.validate.1":
						if !slices.Contains(nav, target) {
							t.Fatalf("navigation and painted card disagree for %+v", target)
						}
					}
				}
				var reason string
				for _, line := range body.Lines[card.Y+grid.CardHeight : card.Y+card.H] {
					segment := ansi.Cut(ansi.Strip(line), card.X, card.X+card.W)
					reason += strings.Join(strings.Fields(segment), "")
				}
				want := strings.Join(strings.Fields(m.tr(info.ValidationFailure.Code, 2)), "")
				if reason != want {
					t.Fatalf("card lost part of the reason: got %q, want %q", reason, want)
				}
				next := grid.Card(2)
				if next.Y <= card.Y+card.H {
					t.Fatalf("next row overlaps error details: card %+v, next %+v", card, next)
				}
				for _, targets := range [][]layout.Region{body.Targets, nav} {
					found := false
					for _, target := range targets {
						if target.ID == "profiles.validate.1" {
							found = target.X >= card.X && target.X+target.W <= card.X+card.W && target.Y == card.Anchor().Y
						}
						if target.ID == "profiles.refresh.1" {
							t.Fatal("failed card still offers a source refresh in the retry slot")
						}
					}
					if !found {
						t.Fatalf("retry target missing from failed card %+v", card)
					}
				}
			})
		}
	}
}

func TestProfileCardActionIconsKeepIndependentHoverAndFocus(t *testing.T) {
	for _, size := range [][2]int{{160, 40}, {80, 24}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m := profilesPreview(false)
			m.width, m.height, m.theme = size[0], size[1], prefs.ThemeDark
			m.focus = "profiles.url"
			m.layout()
			refresh := findTarget(t, m, "profiles.refresh.0")
			menu := findTarget(t, m, "profiles.menu.0")
			card := findTarget(t, m, "profile.0")
			if refresh.W != 4 || menu.W != 4 || refresh.X+refresh.W != menu.X || refresh.Y != menu.Y ||
				menu.X+menu.W != card.X+card.W-2 {
				t.Fatalf("card action slots moved: refresh %+v, menu %+v", refresh, menu)
			}

			check := func(background, refreshColor, menuColor string, focused layout.Region) {
				t.Helper()
				screen := themeViewCells(m)
				for _, action := range []struct {
					hit          layout.Region
					label, color string
				}{{refresh, "↻", refreshColor}, {menu, "⋯", menuColor}} {
					hit := action.hit
					cell := screen.CellAt(hit.X+2, hit.Y)
					if cell.Content != action.label || findTarget(t, m, hit.ID) != hit {
						t.Fatalf("symbol or hit region moved for %s: %q", hit.ID, cell.Content)
					}
					expectThemeColor(t, hit.ID+" foreground", cell.Style.Fg, action.color)
					expectThemeColor(t, hit.ID+" background", cell.Style.Bg, background)
					marker := screen.CellAt(hit.X, hit.Y)
					expectThemeColor(t, hit.ID+" focus gutter", marker.Style.Bg, background)
					if (marker.Content == widget.IconFocus) != (hit == focused) {
						t.Fatalf("wrong keyboard focus marker for %s: %q", hit.ID, marker.Content)
					}
					if hit == focused {
						expectThemeColor(t, "keyboard focus", marker.Style.Fg, theme.Focus)
					}
				}
			}
			check(theme.GridCardBackground, theme.Muted, theme.Muted, layout.Region{})
			m.focus = menu.ID
			m.layout()
			m, _ = update(m, tea.MouseMotionMsg{X: refresh.X + 2, Y: refresh.Y})
			check(theme.Raised, theme.Accent, theme.Muted, menu)
			m.focus = refresh.ID
			m.layout()
			m, _ = update(m, tea.MouseMotionMsg{X: menu.X + 2, Y: menu.Y})
			check(theme.Raised, theme.Muted, theme.Accent, refresh)
		})
	}
}

func TestProfileCardOriginAndAgeAlignBelowTitleAndActions(t *testing.T) {
	m := profilesPreview(false)
	m.width, m.height = 160, 40
	info := &m.snapshot.ProfileDetails[2]
	info.Kind, info.Origin = "remote", "subscription.example"
	info.UpdatedAt = time.Now().Add(-32 * 24 * time.Hour)
	for _, size := range []struct{ width, inset int }{{55, 3}, {32, 3}, {16, 2}} {
		row := ansi.Strip(m.profileView().Card(1, size.width).Lines[2])
		if !strings.HasSuffix(row, "32d ago  ") || !strings.HasPrefix(row, strings.Repeat(" ", size.inset)+"sub") || strings.Contains(row, "Updated") {
			t.Fatalf("width %d misplaced origin or age: %q", size.width, row)
		}
	}
	info.Description = strings.Repeat("出差备用", 12)
	for _, width := range []int{32, 55} {
		card := m.profileView().Card(1, width)
		row := ansi.Strip(card.Lines[2])
		if ansi.StringWidth(row) != width || !strings.HasPrefix(row, "   出差备用") ||
			!strings.Contains(row, "…") || !strings.HasSuffix(row, "32d ago  ") || strings.Contains(row, info.Origin) {
			t.Fatalf("description displaced the age or changed the card layout at %d: %q", width, row)
		}
	}
	info.Description = " "
	info.UpdatedAt = time.Time{}
	if row := ansi.Strip(m.profileView().Card(1, 55).Lines[2]); strings.TrimSpace(row) != info.Origin {
		t.Fatalf("missing timestamp produced metadata %q", row)
	}
}

func TestProfileGridEndsEachCardAtItsQuotaBar(t *testing.T) {
	for _, size := range []struct{ width, height, columns, titleRow int }{
		{160, 40, 2, 1}, {160, 24, 2, 1}, {80, 25, 1, 1}, {80, 24, 1, 0},
	} {
		t.Run(fmt.Sprintf("%dx%d", size.width, size.height), func(t *testing.T) {
			m := profilesPreview(false)
			m.width, m.height, m.focus = size.width, size.height, "profiles.url"
			m.colorProfile, m.noColor = colorprofile.TrueColor, false
			info := &m.snapshot.ProfileDetails[1]
			info.Pending, m.snapshot.ProfilePending = false, false
			info.Quota = &profile.Quota{TotalBytes: 100}
			m.snapshot.ProfileDetails[2].Validated = false
			m.layout()

			first := findTarget(t, m, "profile.0")
			field := findTarget(t, m, "profiles.url")
			if first.X != field.X || first.H != 4+size.titleRow {
				t.Fatalf("card and input geometry: card=%+v field=%+v", first, field)
			}
			if size.columns == 2 {
				neighbor := findTarget(t, m, "profile.1")
				if first.Y != neighbor.Y || first.H != neighbor.H || first.W == field.W {
					t.Fatalf("wide grid should align card rows independently of the input width: %+v %+v %+v", first, neighbor, field)
				}
			}
			rows := strings.Split(ansi.Strip(m.screen), "\n")
			if size.titleRow == 1 && ansi.Cut(rows[first.Y], first.X, first.X+first.W) != "▖"+strings.Repeat("▄", first.W-1) {
				t.Fatal("top padding should paint the half-height selection stripe and card surface")
			}
			title := ansi.Cut(rows[first.Y+size.titleRow], first.X, first.X+first.W)
			if !strings.HasPrefix(title, "▌  "+info.Name) {
				t.Fatalf("misplaced title: %q", title)
			}
			pending := m.profileView().Card(1, first.W)
			if !strings.Contains(ansi.Strip(pending.Lines[3]), m.tr("profiles.validation_pending")) ||
				size.titleRow == 1 && strings.TrimSpace(ansi.Strip(pending.Lines[4])) != "" {
				t.Fatalf("standalone validation status misplaced: %q", ansi.Strip(strings.Join(pending.Lines, "\n")))
			}
			bottom := first.Y + first.H - 1
			bar := ansi.Cut(rows[bottom], first.X, first.X+first.W)
			if want := "▌  " + strings.Repeat("─", first.W-5) + "  "; bar != want {
				t.Fatalf("quota bar missing from the last card row or misaligned with content: %q", bar)
			}
			nextRow := findTarget(t, m, fmt.Sprintf("profile.%d", size.columns))
			if nextRow.X != first.X || nextRow.Y != bottom+2 {
				t.Fatalf("expected one gutter row between cards: %+v %+v", first, nextRow)
			}
			x := first.X + first.W/2
			m, _ = update(m, tea.MouseClickMsg{X: x, Y: bottom + 1, Button: tea.MouseRight})
			if m.menu.IsOpen() {
				t.Fatal("right-click in the row gap opened a card menu")
			}
			m, _ = update(m, tea.MouseClickMsg{X: x, Y: bottom, Button: tea.MouseRight})
			if !m.menu.IsOpen() || m.profileDialogs.menuProfile != info.ID {
				t.Fatal("right-click on the progress bar did not open its card menu")
			}
		})
	}
}

func TestProfileCardHalfEdgesUsePageAndCurrentCardColors(t *testing.T) {
	for _, palette := range []string{prefs.ThemeDark, prefs.ThemeLight} {
		t.Run(palette, func(t *testing.T) {
			m := profilesPreview(false)
			m.width, m.height, m.focus, m.hover = 160, 40, "profiles.url", "profiles.menu.1"
			m.theme, m.colorProfile, m.noColor = palette, colorprofile.TrueColor, false
			m.layout()
			screen := themeViewCells(m)
			first := findTarget(t, m, "profile.0")
			gutter := screen.CellAt(first.X+first.W, first.Y)
			for _, id := range []string{"profile.0", "profile.1"} {
				card := findTarget(t, m, id)
				inside := screen.CellAt(card.X+card.W-1, card.Y+1)
				for y, want := range map[int]string{card.Y: "▄", card.Y + card.H: "▀"} {
					edge := screen.CellAt(card.X+card.W-1, y)
					if edge.Content != want || edge.Style.Fg == nil || edge.Style.Fg != inside.Style.Bg ||
						edge.Style.Bg == nil || edge.Style.Bg != gutter.Style.Bg || edge.Style.Fg == edge.Style.Bg {
						t.Fatalf("%s: edge should join the page and card colors: edge %+v card %+v gutter %+v", id, edge, inside, gutter)
					}
				}
			}
			body := screen.CellAt(first.X, first.Y+1)
			for y, want := range map[int]string{first.Y: "▖", first.Y + first.H: "▘"} {
				marker := screen.CellAt(first.X, y)
				if marker.Content != want || body.Content != "▌" || marker.Style.Fg != body.Style.Fg || marker.Style.Bg != gutter.Style.Bg {
					t.Fatalf("selection stripe does not follow the half-height edge: edge %+v body %+v", marker, body)
				}
			}
			// Decoration still occupies the same card hit row.
			m, _ = update(m, tea.MouseClickMsg{X: first.X + 4, Y: first.Y, Button: tea.MouseRight})
			if !m.menu.IsOpen() || m.profileDialogs.menuProfile != m.snapshot.Applied {
				t.Fatal("right-click on the top half-cell row no longer targets the card")
			}
		})
	}
}

func TestProfileCardHalfEdgesFallBackWithoutSurfaceContrast(t *testing.T) {
	m := profilesPreview(false)
	m.width, m.height = 160, 40
	for _, tc := range []struct {
		profile      colorprofile.Profile
		noColor, dim bool
	}{
		{profile: colorprofile.ANSI},
		{profile: colorprofile.TrueColor, noColor: true},
		{profile: colorprofile.TrueColor, dim: true},
	} {
		m.colorProfile, m.noColor = tc.profile, tc.noColor
		view := m.profileView()
		view.Dim = tc.dim
		lines := view.Card(0, 52).Lines
		if len(lines) != 5 || ansi.Strip(lines[0]) != "▌"+strings.Repeat(" ", 51) {
			t.Fatalf("decorative blocks would show without contrasting surfaces: %q", lines)
		}
	}
}

func TestProfileCardShowsUsedFractionAndOptionalExpiry(t *testing.T) {
	m := profilesPreview(false)
	m.width, m.height = 160, 40
	info := &m.snapshot.ProfileDetails[1]
	info.Pending, m.snapshot.ProfilePending = false, false
	date := time.Now().AddDate(1, 0, 0)
	dateText := date.Format("2006-01-02")
	for _, tc := range []struct {
		used, total   uint64
		expire        int64
		want, expiry  string
		filled, empty int
	}{
		{25, 100, date.Unix(), "25 B / 100 B", dateText, 13, 38},
		{100, 100, 0, "100 B / 100 B", "", 51, 0},
		{101, 100, 0, "101 B / 100 B", "", 51, 0},
		{0, 100, 0, "0 B / 100 B", "", 0, 51},
		{0, 0, date.Unix(), "", "Expires " + dateText, 0, 0},
		{0, 0, 0, "", "", 0, 0},
	} {
		info.Quota = &profile.Quota{UsedBytes: tc.used, TotalBytes: tc.total, ExpiresAt: tc.expire}
		card := m.profileView().Card(0, 56)
		row, bar := ansi.Strip(card.Lines[3]), ansi.Strip(card.Lines[4])
		// Strip only the fixed selection marker and layout whitespace; this
		// catches stale date labels and unexpected text in the empty state.
		content := strings.Fields(strings.TrimPrefix(row, "▌"))
		if strings.Join(content, " ") != strings.TrimSpace(tc.want+" "+tc.expiry) ||
			strings.Count(bar, "━") != tc.filled || strings.Count(bar, "─") != tc.empty ||
			strings.Trim(bar, "▌━─ ") != "" {
			t.Fatalf("card misrepresents %+v: %q / %q", tc, row, bar)
		}
	}
	info.Pending = true
	info.Quota = &profile.Quota{TotalBytes: 100, UsedBytes: 25, ExpiresAt: date.Unix()}
	for _, lang := range []struct{ id, usage, expiry string }{
		{i18n.English, "Used / total", "Expiry date"},
		{i18n.Chinese, "已用流量 / 总量", "到期日期"},
	} {
		m.locale = i18n.New(lang.id)
		for _, width := range []int{25, 31, 44} {
			card := m.profileView().Card(0, width)
			content := strings.Fields(strings.TrimPrefix(ansi.Strip(card.Lines[3]), "▌"))
			want := "25 B / 100 B"
			if width >= 31 {
				want += " " + dateText
			}
			if row := strings.Join(content, " "); row != want {
				t.Errorf("%s at width %d: got quota row %q, want %q", lang.id, width, row, want)
			}
			if !strings.Contains(ansi.Strip(card.Lines[4]), m.tr("profiles.refresh_failed")) {
				t.Errorf("%s at width %d: missing pending status", lang.id, width)
			}
		}
		if p := ansi.Strip(strings.Join(m.profileSettingsMetadata(*info, 72).Lines, "\n")); !strings.Contains(p, lang.expiry) || !strings.Contains(p, dateText) || !strings.Contains(p, lang.usage) || !strings.Contains(p, "25 B / 100 B") {
			t.Fatal("detail lost quota metadata", p)
		}
	}
}

func TestSubscriptionQuotaTrackUsesFullWidthAndWarnsAtThresholds(t *testing.T) {
	const width = 36
	for _, tc := range []struct {
		used  uint64
		color string
	}{
		{79, theme.Success}, {80, theme.Warning}, {94, theme.Warning}, {95, theme.Error}, {105, theme.Error},
	} {
		info := app.ProfileInfo{Quota: &profile.Quota{UsedBytes: tc.used, TotalBytes: 100}}
		rows := profileview.Details(info, time.Now(), i18n.New(i18n.English), width, profileview.DetailOptions{Surface: theme.Panel})
		track := widget.Progress{Width: width, FullColor: tc.color, EmptyColor: theme.Border, Surface: theme.Panel}
		if rows[2] != track.ViewAs(float64(tc.used)/100) || !strings.Contains(ansi.Strip(rows[1]), fmt.Sprintf("%d B / 100 B", tc.used)) {
			t.Fatalf("usage %d should retain its raw value and full-width track in %s", tc.used, tc.color)
		}
	}
}

func TestProfileSettingsMetadataFitsWideAndNarrowForms(t *testing.T) {
	updated := time.Date(2025, 10, 30, 17, 6, 3, 0, time.Local)
	info := app.ProfileInfo{UpdatedAt: updated, Quota: &profile.Quota{
		UsedBytes: 50, TotalBytes: 100, ExpiresAt: updated.AddDate(1, 0, 0).Unix(),
	}}
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m := profilesPreview(false)
		m.locale = i18n.New(language)
		for _, width := range []int{72, 38, 22} {
			block := m.profileSettingsMetadata(info, width)
			actual := strings.Join(strings.Fields(ansi.Strip(strings.Join(block.Lines, " "))), " ")
			for _, want := range []string{m.tr("profiles.used"), "50 B / 100 B", m.tr("profiles.expires"), "2026-10-30"} {
				if !strings.Contains(actual, want) {
					t.Fatalf("%s at %d cells lost %q in metadata: %q", language, width, want, actual)
				}
			}
			for _, line := range block.Lines {
				if ansi.StringWidth(line) > width {
					t.Fatalf("%s: metadata exceeded %d cells: %q", language, width, ansi.Strip(line))
				}
			}
			if width == 72 && len(block.Lines) != 1 {
				t.Fatalf("%s: metadata should fit in one row: %q", language, actual)
			}
		}
		if lines := m.profileSettingsMetadata(app.ProfileInfo{}, 72).Lines; len(lines) != 0 {
			t.Fatalf("empty metadata rendered %q", lines)
		}
	}
}

func TestProfileCardExpiryUsesExactInstantAndLocalizedExpiredLabel(t *testing.T) {
	expiry := time.Date(2030, 1, 2, 23, 5, 0, 0, time.Local)
	for _, language := range []struct{ name, expired string }{
		{i18n.English, "Expired"},
		{i18n.Chinese, "已过期"},
	} {
		locale := i18n.New(language.name)
		for _, tc := range []struct {
			name      string
			expiresAt int64
			now       time.Time
			want      string
		}{
			{"unknown", 0, expiry, ""},
			{"before", expiry.Unix(), expiry.Add(-time.Second), "2030-01-02"},
			{"at", expiry.Unix(), expiry, language.expired},
			{"after", expiry.Unix(), expiry.Add(time.Second), language.expired},
		} {
			if got := profileview.Expiry(tc.expiresAt, tc.now, locale); got != tc.want {
				t.Errorf("%s/%s: got %q, want %q", language.name, tc.name, got, tc.want)
			}
		}
	}
}

func TestIdleProfilesRedrawAtExpiryAndCancelOnExit(t *testing.T) {
	m := profilesPreview(false)
	m.snapshot.Installed = false
	now := time.Now().Unix()
	first := &m.snapshot.ProfileDetails[1]
	first.Quota = &profile.Quota{ExpiresAt: now + 2}
	m.snapshot.ProfileDetails[2].Quota = &profile.Quota{ExpiresAt: now + 60}

	wake := m.syncProfileExpiry(nil, "overview")
	if wake == nil || m.profileDialogs.expiryAt != first.Quota.ExpiresAt || m.syncProfileExpiry(coreStatusMsg{}, "profiles") != nil {
		t.Fatal("an idle page must schedule one wakeup for the earliest expiry")
	}
	msg := wake()
	if _, ok := msg.(profileExpiredMsg); !ok {
		t.Fatal("expiry did not wake the page")
	}
	updated, _ := m.Update(msg)
	m = updated.(Model)
	if !strings.Contains(ansi.Strip(m.screen), "Expired") || m.profileDialogs.expiryAt != now+60 {
		t.Fatal("idle page missed the expiry or failed to schedule the next one")
	}
	m.page = "overview"
	if m.syncProfileExpiry(nil, "profiles") != nil || m.profileDialogs.cancelExpiry != nil {
		t.Fatal("leaving Profiles retained the expiry timer")
	}
}

func TestOverviewSchedulesExpiryOnlyForAppliedSubscription(t *testing.T) {
	m := profilesPreview(false)
	m.page = "overview"
	now := time.Now().Unix()
	m.snapshot.ProfileDetails[1].Quota = &profile.Quota{ExpiresAt: now + 60}
	m.snapshot.ProfileDetails[2].Quota = &profile.Quota{ExpiresAt: now + 30}

	if cmd := m.syncProfileExpiry(nil, "profiles"); cmd == nil || m.profileDialogs.expiryAt != now+60 {
		t.Fatalf("overview scheduled expiry %d, want applied subscription at %d", m.profileDialogs.expiryAt, now+60)
	}
	m.snapshot.Applied = m.snapshot.ProfileDetails[2].ID
	if cmd := m.syncProfileExpiry(resultMsg{}, "overview"); cmd == nil || m.profileDialogs.expiryAt != now+30 {
		t.Fatalf("newly selected subscription expiry was not scheduled: %d", m.profileDialogs.expiryAt)
	}
	m.snapshot.Applied = ""
	if cmd := m.syncProfileExpiry(resultMsg{}, "overview"); cmd != nil || m.profileDialogs.cancelExpiry != nil {
		t.Fatal("empty subscription card retained an expiry timer")
	}
}

func TestExpiredProfileCardKeepsActualDateInDetails(t *testing.T) {
	expiry := time.Date(2001, 3, 4, 12, 0, 0, 0, time.Local)
	for _, language := range []struct{ name, expired, label string }{
		{i18n.English, "Expired", "Expiry date"},
		{i18n.Chinese, "已过期", "到期日期"},
	} {
		m := profilesPreview(false)
		m.locale = i18n.New(language.name)
		info := &m.snapshot.ProfileDetails[1]
		info.Quota = &profile.Quota{ExpiresAt: expiry.Unix()}
		card := ansi.Strip(strings.Join(m.profileView().Card(0, 56).Lines, "\n"))
		if !strings.Contains(card, language.expired) || strings.Contains(card, "2001-03-04") {
			t.Errorf("%s card lost expired status: %s", language.name, card)
		}
		detail := ansi.Strip(strings.Join(m.profileSettingsMetadata(*info, 72).Lines, "\n"))
		if !strings.Contains(detail, language.label) || !strings.Contains(detail, "2001-03-04") {
			t.Errorf("%s details lost actual expiry date: %s", language.name, detail)
		}
	}
}

func TestProfileCardSelectionSpansEveryRowWithOrWithoutFocus(t *testing.T) {
	m := profilesPreview(false)
	m.colorProfile, m.noColor = colorprofile.TrueColor, false
	for _, size := range []struct{ width, height, titleRow int }{{160, 40, 1}, {80, 24, 0}} {
		m.width, m.height = size.width, size.height
		for _, width := range []int{1, 12, 16, 32, 55} {
			for _, tc := range []struct {
				index       int
				focus, edge string
			}{
				{0, "profiles.url", "▌"},
				{0, "profile.0", "▌"},
				{0, "profiles.menu.0", "▌"},
				{1, "profiles.url", " "},
				{1, "profile.1", " "},
			} {
				m.focus = tc.focus
				card := m.profileView().Card(tc.index, width)
				for y, row := range card.Lines {
					line := ansi.Strip(row)
					edge := tc.edge
					if y == 0 && size.titleRow > 0 {
						edge = "▄"
						if tc.edge == "▌" {
							edge = "▖"
						}
					} else if y == len(card.Lines)-1 && size.titleRow > 0 {
						edge = "▀"
						if tc.edge == "▌" {
							edge = "▘"
						}
					}
					if !strings.HasPrefix(line, edge) || ansi.StringWidth(line) != width || strings.Contains(line, "IN USE") {
						t.Fatalf("incorrect left edge at %v/%d: %q", size, width, line)
					}
					wantFocus := y == size.titleRow && width > 1 && tc.focus == fmt.Sprintf("profile.%d", tc.index)
					if strings.Contains(ansi.Cut(line, 1, 3), widget.IconFocus) != wantFocus || strings.Contains(line, "‹") {
						t.Fatalf("wrong name focus at %v/%d for %s: %q", size, width, tc.focus, line)
					}
				}
			}
		}
	}
}

func TestProfileCardsLocalizeSourceType(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m := profilesPreview(false)
		m.locale = i18n.New(language)
		card := ansi.Strip(strings.Join(m.profileView().Card(1, 55).Lines, "\n"))
		if !strings.Contains(card, m.tr("profiles.create_local")) {
			t.Fatalf("local source label did not follow %s: %s", language, card)
		}
	}
}

func TestProfilesGridListsOnlySavedProfiles(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m := ready(&fakeBackend{snapshot: app.Snapshot{
			Installed: true,
			Profiles:  []string{"work"},
			ProfileDetails: []app.ProfileInfo{
				{ID: "work", Name: "Work subscription", Validated: true},
			},
		}})
		m.locale, m.page, m.focus = i18n.New(language), "profiles", "profiles.url"
		body, targets := bodyText(m.profileBlock(112))
		view := ansi.Strip(body)
		if !hasAction(targets, "profile.0") || hasAction(targets, "profile.1") ||
			strings.Count(view, "Work subscription") != 1 || strings.Contains(view, m.tr("profiles.none_selected")) ||
			strings.Contains(view, "▌") || strings.Contains(view, m.tr("empty.profiles.none")) {
			t.Fatalf("unexpected grid without a selected profile: %s", view)
		}
		for _, tc := range []struct{ focus, prefix string }{{"profiles.url", "  "}, {"profile.0", " ›"}} {
			m.focus = tc.focus
			card := m.profileView().Card(0, 55)
			title := ansi.Strip(card.Lines[int(m.profileView().Grid(55).Card(0).TitleRow)-1])
			if !strings.HasPrefix(title, tc.prefix+"Work subscription") || strings.Contains(title, "⠿") {
				t.Fatalf("wrong focus or grip for the only subscription: %q", title)
			}
		}
	}
}

func TestProfileGridFitsPaddingAfterWarningsAndToolbar(t *testing.T) {
	m := profilesPreview(false)
	t.Cleanup(m.cancel)
	m.width, m.height = 80, 24
	m.colorProfile, m.noColor = colorprofile.TrueColor, false
	for _, language := range []string{i18n.Chinese, i18n.English} {
		m.locale = i18n.New(language)
		v := m.profileView()
		v.ViewportHeight = 1
		warning := &v.Snapshot.ProfileDetails[2]
		warning.Validated = false
		warning.ValidationFailure = profile.ValidationFailure{Code: "diagnostic.config.ruleOutbound", Entry: 2}
		compact := v.Grid(54)
		if compact.Card(1).H <= 4 {
			t.Fatal("fixture needs a wrapped diagnostic")
		}
		rows := compact.RowCount()
		for _, space := range []int{0, rows - 1, rows, rows + 1} {
			v.ViewportHeight = compact.Total + space
			grid := v.Grid(54)
			want, total := 4, compact.Total
			if space >= rows {
				want, total = 5, compact.Total+space
			}
			if grid.CardHeight != want || grid.Total != total {
				t.Fatalf("available %d: card height %d, total %d", v.ViewportHeight, grid.CardHeight, grid.Total)
			}
			card := grid.Card(1)
			bottom := card.Y + card.H
			gap := v.Paint(grid, bottom, bottom+1)
			if len(gap.Targets) != 0 || strings.Contains(strings.Join(gap.Lines, ""), "▀") != (space > rows) {
				t.Fatalf("unexpected gutter after wrapped diagnostic with %d extra rows: %+v", space, gap)
			}
			hit, ok := v.Target(54, "profiles.validate.1")
			if !ok || hit.Y != grid.Card(1).Anchor().Y || !slices.Contains(v.Paint(grid, 0, grid.Total).Targets, hit) {
				t.Fatalf("misplaced retry control: %+v", hit)
			}
		}
	}
}
