package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/panels/downloads"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestIconSidebarColumns(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{160, 80, 20, 19, 16, 13, 12} {
			o := dashboardOptions{Width: width, Height: 45, Locale: i18n.New(lang), Page: "profiles", Focus: "nav.connections", SidebarOpen: width < 100}
			base := drawSidebar(make([]string, o.Height), o, o.SidebarOpen)
			o.Icons = widget.NerdIcons
			rows := make([]string, o.Height)
			hits := drawSidebar(rows, o, o.SidebarOpen)
			column := -1
			for _, page := range prefs.StartPages() {
				id := "nav." + page
				before := findTarget(t, Model{targets: base}, id)
				after := findTarget(t, Model{targets: hits}, id)
				if before != after {
					t.Fatalf("%s navigation target moved: %+v -> %+v", page, before, after)
				}
				line := ansi.Strip(ansi.Cut(rows[after.Y+after.H/2], after.X, after.X+after.W))
				icon := o.Icons.Page(page, page == o.Page)
				if icon == "" {
					t.Fatalf("missing navigation icon for %s", page)
				}
				if (lang == i18n.English && width < 20) || width < 13 {
					if strings.Contains(line, icon) {
						t.Fatalf("narrow sidebar kept an icon at the expense of the title: %q", line)
					}
					if width-6 >= ansi.StringWidth(pageTitle(page, o.Locale)) && !strings.Contains(line, pageTitle(page, o.Locale)) {
						t.Fatalf("narrow sidebar dropped a title that fits: %q", line)
					}
					continue
				}
				at := strings.Index(line, icon+"  "+pageTitle(page, o.Locale))
				if at < 0 {
					t.Fatalf("unpaired icon or title for %s: %q", page, line)
				}
				x := ansi.StringWidth(line[:at])
				if column != -1 && column != x {
					t.Fatalf("misaligned %s: %d, want %d", page, x, column)
				}
				column = x
				if strings.Contains(line, widget.IconFocus) != (o.Focus == id) {
					t.Fatalf("incorrect focus marker: %q", line)
				}
			}
		}
	}
}

func TestIconActionsPreserveHitTargets(t *testing.T) {
	check := func(m *Model, ids ...string) {
		t.Helper()
		m.iconStyle = prefs.IconsBasic
		m.layout()
		before := make(map[string]layout.Region)
		for _, id := range ids {
			before[id] = findTarget(t, *m, id)
		}
		m.iconStyle = prefs.IconsNerd
		m.layout()
		for _, id := range ids {
			if hit := findTarget(t, *m, id); hit != before[id] {
				t.Errorf("%s moved at %dx%d: %+v -> %+v", id, m.width, m.height, before[id], hit)
			}
		}
		if !strings.Contains(m.screen, m.icons().Glyph(widget.IconTest)) || strings.Contains(m.screen, widget.IconTest) {
			t.Errorf("test icon not replaced on %s", m.page)
		}
		assertCanvas(t, m.screen, m.width, m.height)
	}
	for _, width := range []int{40, 80, 120, 160} {
		m, _ := proxiesModel(t, width, 40)
		for _, icon := range []string{widget.IconSort, widget.IconSortName, widget.IconSortDelay} {
			check(&m, "proxies.test.0", "proxies.locate.0", "proxies.sort.0")
			hit := findTarget(t, m, "proxies.sort.0").Anchor()
			row := strings.Split(m.screen, "\n")[hit.Y]
			face := ansi.Strip(ansi.Cut(row, hit.X, hit.X+hit.W))
			if want := "  " + m.icons().Glyph(icon) + "  "; face != want {
				t.Errorf("width %d: sort button for %q showed %q, want %q", width, icon, face, want)
			}
			m, _ = update(m, key("s"))
		}
	}
	m, _ := overviewWebsiteDragModel(t, 1)
	defer m.overview.Stop()
	m.overview.AcceptIP(m.syncIPInfo(false)().(overview.IPResult))
	m.width, m.height = 160, 48
	check(&m, "website.add", "website.all", "ip.refresh", overview.WebsiteActionID(m.overview.Sites()[0]))
}

func TestIconInstallDisclosureSpacing(t *testing.T) {
	m := Model{iconStyle: prefs.IconsNerd, locale: i18n.New(i18n.Chinese)}
	m.downloads.File.Status = downloads.Passed
	for _, open := range []bool{false, true} {
		m.downloads.Details, m.wizard.Details = open, open
		prefix := m.icons().Glyph(widget.DisclosureIcon(open)) + "  "
		d := modal.Document{Width: 40, Locale: m.locale, Icons: m.icons()}
		m.downloads.ShowChecks(&d, m.wizard.Focus)
		if !strings.Contains(ansi.Strip(d.Lines[0]), prefix+m.tr("wizard.network.tests_passed")) {
			t.Fatalf("download test disclosure: %q", d.Lines[0])
		}
		m.width, m.height = 100, 32
		m.wizard.Step = core.Result
		m.wizard.Plan.Operation = "install"
		m.wizard.Result.GeoData = &app.GeoPreparation{Prepared: app.DefaultGeoFiles()}
		body, _ := m.inlineInstallBody(80)
		if !strings.Contains(ansi.Strip(body), prefix+"GeoData "+m.tr("dashboard.setup.geoReady", 4, 4)) {
			t.Fatalf("GeoData disclosure: %q", body)
		}
	}
}

func TestIconProfileGripKeepsTitleAndActionsInPlace(t *testing.T) {
	var basicName, basicAction layout.Region
	for _, style := range []string{prefs.IconsBasic, prefs.IconsNerd} {
		m := profilesPreview(false)
		defer m.cancel()
		m.iconStyle = style
		m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
		name := findTarget(t, m, profiles.DragPrefix+"1")
		action := findTarget(t, m, "profiles.menu.1")
		if style == prefs.IconsBasic {
			basicName, basicAction = name, action
		} else if name.X != basicName.X || name.W != basicName.W || action.X != basicAction.X || action.W != basicAction.W {
			t.Fatalf("Nerd icon mode moved the subscription title or actions: basic name=%+v action=%+v, nerd name=%+v action=%+v", basicName, basicAction, name, action)
		}
		m, _ = update(m, tea.MouseMotionMsg{X: name.X, Y: name.Y})
		grip := findTarget(t, m, profiles.GripPrefix+"1")
		line := strings.Split(ansi.Strip(m.screen), "\n")[grip.Y]
		want := "⠿ "
		if style == prefs.IconsNerd {
			want = m.icons().Glyph(widget.IconGrip) + " "
		}
		got := ansi.Cut(line, grip.X, name.X)
		if grip.X+grip.W != name.X || got != want ||
			findTarget(t, m, name.ID) != name || findTarget(t, m, action.ID) != action {
			t.Fatalf("%s grip displaced title or actions: %+v, %+v, got %q want %q line %q", style, grip, name, got, want, line)
		}
		for x := grip.X; x < name.X; x++ {
			m, _ = update(m, tea.MouseMotionMsg{X: x, Y: name.Y})
			if m.hover != grip.ID {
				t.Fatalf("%s grip lost hover at %d", style, x)
			}
		}
	}
}

func TestIconSingleProfileCardKeepsTitleInsetOnNarrowWidths(t *testing.T) {
	for _, width := range []int{24, 40, 55} {
		var basicPrefix string
		var basicAction layout.Region
		for _, style := range []string{prefs.IconsBasic, prefs.IconsNerd} {
			m := profilesPreview(false)
			m.snapshot.Profiles = m.snapshot.Profiles[:1]
			m.iconStyle = style
			view := m.profileView()
			card := view.Card(0, width)
			line := ansi.Strip(card.Lines[int(view.Grid(view.BodyWidth).Card(0).TitleRow)-1])
			at := strings.Index(line, "Everyday")
			if at < 0 {
				t.Fatalf("%s/%d single profile title was clipped: %q", style, width, line)
			}
			prefix := line[:at]
			var action layout.Region
			for _, hit := range card.Targets {
				if hit.ID == "profiles.menu.0" {
					action = hit
					break
				}
			}
			if style == prefs.IconsBasic {
				basicPrefix, basicAction = prefix, action
			} else if prefix != basicPrefix || action != basicAction {
				t.Fatalf("%s/%d single profile title or action moved: basic=%q/%+v nerd=%q/%+v", style, width, basicPrefix, basicAction, prefix, action)
			}
			m.cancel()
		}
	}
}

func TestIconProxyNodeTitleKeepsItsInset(t *testing.T) {
	for _, width := range []int{24, 40, 50} {
		var basicPrefix string
		for _, style := range []string{prefs.IconsBasic, prefs.IconsNerd} {
			m, _ := proxiesModel(t, width, 40)
			m.iconStyle = style
			m.layout()
			frame := m.proxyFrame()
			card := frame.Node(0, 0, width)
			line := ansi.Strip(card.Lines[frame.CardPadding()])
			name := "AUTO"
			at := strings.Index(line, name)
			if at < 0 {
				t.Fatalf("%s/%d proxy card lost its node name: %q", style, width, line)
			}
			prefix := line[:at]
			if style == prefs.IconsBasic {
				basicPrefix = prefix
			} else if prefix != basicPrefix {
				t.Fatalf("Nerd Fonts moved the proxy node title at width %d: basic=%q nerd=%q", width, basicPrefix, prefix)
			}
			m.stopRuntime()
		}
	}
}

func TestIconSubscriptionToolbarOmitsActionGlyphs(t *testing.T) {
	m := profilesPreview(false)
	defer m.cancel()
	m.iconStyle = prefs.IconsNerd
	m.width, m.height = 120, 32
	m.profilesUI.URL.SetValue("/tmp/profile.yaml")
	m.layout()
	for _, target := range []struct {
		id, label string
	}{
		{"profiles.add", m.tr("profiles.add")},
		{"profiles.create", m.tr("profiles.create")},
	} {
		hit := findTarget(t, m, target.id)
		line := strings.Split(m.screen, "\n")[hit.Y]
		face := ansi.Strip(ansi.Cut(line, hit.X, hit.X+hit.W))
		if !strings.Contains(face, target.label) {
			t.Fatalf("subscription toolbar lost %q: %q", target.label, face)
		}
		for _, icon := range []string{widget.IconPaste, widget.IconAdd} {
			if strings.Contains(face, m.icons().Glyph(icon)) {
				t.Fatalf("subscription toolbar still shows %q: %q", icon, face)
			}
		}
	}
}

func TestIconNotificationBodyAndCloseTarget(t *testing.T) {
	item := notice.Item{ID: 1, Kind: "done", Message: "First\nSecond"}
	for _, icons := range []widget.Icons{widget.BasicIcons, widget.NerdIcons} {
		o := dashboardOptions{Icons: icons, Locale: i18n.New(i18n.English)}
		prefix := "✓ "
		if icons == widget.NerdIcons {
			prefix = icons.Glyph(widget.IconCheck) + "  "
		}
		check := func(content string, bounds, close layout.Region) {
			t.Helper()
			lines := strings.Split(ansi.Strip(content), "\n")
			y := close.Y - bounds.Y
			first, rest := lines[y], lines[y+1]
			at := strings.Index(first, prefix+"First")
			if at < 0 || strings.Index(rest, "Second") != ansi.StringWidth(first[:at]+prefix) {
				t.Fatalf("misaligned notification, nerd=%v: %q", icons, lines)
			}
			x := close.X - bounds.X
			if strings.TrimSpace(ansi.Cut(first, x, x+close.W)) != icons.Glyph(widget.IconClose) {
				t.Fatalf("misplaced close target %+v on %q", close, first)
			}
		}
		for _, compact := range []bool{false, true} {
			card := notice.Card(item, o.noticeView(), 26, 4, compact)
			check(card.Content, card.Bounds, card.Targets[0])
		}
		var panel notice.Panel
		panel.Show(item.ID)
		content, hits := panel.Render([]notice.Item{item}, 80, 24, o.noticeView())
		check(content, panel.Bounds, hits[0])
	}
}

func TestIconEditorKeepsLiteralText(t *testing.T) {
	const original = "# ⚡︎ ⧉ ✦ ＋ × ⍈ ‹ ›"
	m, editor, _, _, _ := editableYAMLFixture(t, true)
	editor(m).MoveToEnd()
	m, _ = update(m, tea.PasteMsg{Content: original + "\n"})
	m.iconStyle = prefs.IconsNerd
	m.layout()
	if !strings.Contains(editor(m).Value(), original) || !strings.Contains(ansi.Strip(m.screen), original) {
		t.Fatal("user-authored YAML changed during rendering")
	}
	for _, glyph := range []string{widget.IconPaste, widget.IconFormat, widget.IconZoom} {
		if !strings.Contains(m.screen, m.icons().Glyph(glyph)) {
			t.Fatalf("unconverted editor tool %q", glyph)
		}
	}
}
