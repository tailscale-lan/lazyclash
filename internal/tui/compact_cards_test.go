package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func TestCompactProxyGridShowsMoreMembersWithoutLosingActions(t *testing.T) {
	for _, size := range [][2]int{{80, 16}, {60, 16}, {160, 16}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m, _ := proxiesModel(t, size[0], size[1])
			card := m.proxyFrame().Node(0, 0, 50)
			if len(card.Lines) != 2 || !strings.Contains(ansi.Strip(card.Lines[0]), "AUTO") || !strings.Contains(ansi.Strip(card.Lines[1]), "URLTest · HK 02") {
				t.Fatalf("compact node lost its two content rows: %q", ansi.Strip(strings.Join(card.Lines, "\n")))
			}
			for _, hit := range card.Targets {
				if hit.ID == "proxies.delay.0.0" && hit.Y != 0 || hit.ID == "proxies.reference.0.0" && hit.Y != 1 {
					t.Fatalf("compact node action did not follow its content row: %+v", hit)
				}
			}
			assertRegions(t, card.Targets, 50, 2)
			body := proxyTestGrid(t, &m, dashboardBodyWidth(m.dashboardOptions()))
			for _, line := range body.Lines {
				if strings.TrimSpace(ansi.Strip(line)) == "" {
					t.Fatal("compact grid retained an empty padding or separator row")
				}
			}
		})
	}
	m, _ := proxiesModel(t, 80, 24)
	for i := len(m.snapshot.Groups[0].All); i < 27; i++ {
		m.snapshot.Groups[0].All = append(m.snapshot.Groups[0].All, fmt.Sprintf("candidate-%02d", i))
	}
	m.scroll = 0
	m.layout()
	visible := make(map[string]bool)
	for _, hit := range m.targets {
		if strings.HasPrefix(hit.ID, "node.") && hit.H == 2 {
			visible[hit.ID] = true
		}
	}
	if len(visible) != 10 {
		t.Fatalf("80x24 should show ten complete members with row gaps, got %d", len(visible))
	}
}

func TestProxyDirectorySeparatesGroupsWhenHeightAllows(t *testing.T) {
	for _, test := range []struct{ width, height, rows, gap, inset int }{
		{115, 24, 1, 1, 1}, {114, 24, 2, 0, 0}, {80, 24, 2, 0, 0}, {60, 18, 2, 0, 0},
		{114, 25, 2, 0, 0}, {80, 40, 2, 1, 0}, {80, 45, 2, 1, 1}, {157, 27, 1, 1, 1}, {157, 40, 1, 2, 1},
	} {
		m, _ := proxiesModel(t, test.width, test.height)
		setProxyTestGroup(&m, "")
		m.snapshot.Groups = nil
		for i := range 12 {
			m.snapshot.Groups = append(m.snapshot.Groups, controller.Group{Name: fmt.Sprintf("Group %02d", i), Type: "Selector", Now: "DIRECT", All: []string{"DIRECT"}})
		}
		width := dashboardBodyWidth(m.dashboardOptions())
		body, hits := bodyText(m.proxyBlock(width))
		lines := strings.Split(body, "\n")
		n := len(m.snapshot.Groups)
		want := n*test.rows + (n-1)*test.gap + 2*test.inset
		if len(lines) != want {
			t.Fatalf("%dx%d directory has %d rows, want %d", test.width, test.height, len(lines), want)
		}
		last := want - 1 - test.inset
		if strings.TrimSpace(ansi.Strip(lines[last])) == "" {
			t.Fatalf("%dx%d directory ends with a spacer", test.width, test.height)
		}
		assertRegions(t, hits, width, want)
	}
}

func TestNarrowProxyHeaderKeepsTypeAndNodeVisuallySeparate(t *testing.T) {
	m, _ := proxiesModel(t, 22, 24)
	m.snapshot.Groups = []controller.Group{{Name: "Direct", Type: "Selector", Now: "DIRECT"}}
	setProxyTestGroup(&m, "Direct")
	for _, width := range []int{18, 19} {
		header := m.proxyFrame().GroupHeader(0, width, m.proxyFrame().HeaderColumns())
		if got := strings.TrimSpace(ansi.Strip(header.Lines[1])); !strings.HasPrefix(got, "Selector ") || !strings.Contains(got, "DIR") || strings.Contains(ansi.Strip(header.Lines[0]), "DIR") {
			t.Errorf("%d columns: expected type and node side by side, got %q", width, header.Lines)
		}
	}
}

func TestCompactProfilesKeepMetadataStatusAndTitleActions(t *testing.T) {
	for _, size := range [][2]int{{80, 16}, {60, 16}, {160, 16}} {
		m := profilesPreview(false)
		m.width, m.height = size[0], size[1]
		if size[0] == 160 {
			m.snapshot.Profiles = append(m.snapshot.Profiles, "Four", "Five")
		}
		card := m.profileView().Card(0, 60)
		if len(card.Lines) != 4 {
			t.Fatalf("%v: compact profile has %d rows", size, len(card.Lines))
		}
		plain := ansi.Strip(strings.Join(card.Lines, "\n"))
		for _, want := range []string{"Everyday", "subscription.example", "2h ago", m.tr("profiles.refresh_failed")} {
			if !strings.Contains(plain, want) {
				t.Fatalf("%v: compact profile lost %q: %s", size, want, plain)
			}
		}
		for _, hit := range card.Targets {
			if hit.ID != "profile.0" && hit.Y != 0 {
				t.Fatalf("title action did not follow the compact title: %+v", hit)
			}
		}
		assertRegions(t, card.Targets, 60, 4)
	}
	m := profilesPreview(false)
	m.width, m.height, m.focus, m.scroll = 80, 24, "profiles.url", 0
	m.layout()
	complete := 0
	for _, hit := range m.targets {
		if strings.HasPrefix(hit.ID, "profile.") && hit.H == 4 {
			complete++
		}
	}
	if complete < 2 {
		t.Fatalf("80x24 should show two complete profile cards, got %d", complete)
	}
}

func TestProxySpacingIgnoresFooterAndMemberCount(t *testing.T) {
	for _, height := range []int{24, 25} {
		m, _ := proxiesModel(t, 157, height)
		setProxyTestGroup(&m, "")
		m.layout()
		for i, gi := range m.proxyFrame().VisibleGroups() {
			hit := findTarget(t, m, fmt.Sprintf("group.%d", gi))
			if hit.Y != 4+2*i || hit.H != 1 {
				t.Fatalf("157x%d: expected spaced group %d, got %+v", height, gi, hit)
			}
		}
		if m.total > dashboardGeometry(m.dashboardOptions()).Height {
			t.Fatalf("157x%d: group padding introduced a scrollbar", height)
		}
	}
	m, _ := proxiesModel(t, 80, 22)
	m.colorProfile, m.noColor = colorprofile.TrueColor, false
	// The footer and member count must not change the row spacing.
	for _, tc := range []struct {
		hidden          bool
		count, pad, gap int
	}{
		{false, 8, 0, 1}, {true, 8, 0, 1}, {false, 7, 0, 1}, {false, 6, 0, 1},
	} {
		m.keyHints.hidden = tc.hidden
		m.snapshot.Groups[0].All = m.snapshot.Groups[0].All[:tc.count]
		m.layout()
		f := m.proxyFrame()
		body := f.LayoutBody(f.BodyWidth)
		if body.Grid.CardPadding != tc.pad || body.Grid.RowGap != tc.gap {
			t.Fatalf("%+v: wrong grid %+v", tc, body.Grid)
		}
	}
}
