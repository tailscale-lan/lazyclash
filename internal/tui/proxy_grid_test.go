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

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestProxyGridKeepsUnicodeCardsInsideTheirSlots(t *testing.T) {
	names := []string{
		"English node", strings.Repeat("香港节点", 16), strings.Repeat("🇭🇰 香港🧪", 12),
		strings.Repeat("ＦＵＬＬＷＩＤＴＨ", 8), strings.Repeat("very-long-node-", 10), "短",
	}
	for _, width := range []int{40, 62, 63, 80, 92, 93, 120, 145, 146, 160, 200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, _ := proxiesModel(t, width, 40)
			for _, name := range names {
				proxy := m.snapshot.Proxies["HK 01"]
				proxy.Name = name
				m.snapshot.Proxies[name] = proxy
			}
			m.snapshot.Groups[0].All = append([]string{}, names...)
			m.snapshot.Groups[0].Now = names[1]
			prepareProxyTestDirectory(&m)
			m.focus = "node.0.2"
			m.rememberPageView()
			m.layout()
			bodyWidth := dashboardBodyWidth(m.dashboardOptions())
			grid := m.proxyFrame().Grid(bodyWidth)
			body := proxyTestGrid(t, &m, bodyWidth)
			assertRegions(t, body.Targets, bodyWidth, len(body.Lines))
			for _, line := range body.Lines {
				if ansi.StringWidth(line) > bodyWidth {
					t.Fatalf("Unicode text overflowed the grid: %q", ansi.Strip(line))
				}
			}
			// Six cards fit with edges even in a single column at this height.
			const nameRow, cardRows = 1, 4
			for i := range names {
				card := m.proxyFrame().Node(0, i, grid.CardWidth)
				if len(card.Lines) != cardRows {
					t.Fatalf("node card occupies %d rows, want %d", len(card.Lines), cardRows)
				}
				for _, line := range card.Lines {
					if ansi.StringWidth(line) != grid.CardWidth {
						t.Fatalf("Unicode card changed its slot width: %q", ansi.Strip(line))
					}
				}
				prefix := "  "
				if i == 1 {
					prefix = "▌ "
				}
				if !strings.HasSuffix(ansi.Strip(card.Lines[nameRow]), " 42  ") || !strings.HasPrefix(ansi.Strip(card.Lines[nameRow+1]), prefix+"Shadowsocks") {
					t.Fatal("node name displaced its delay or protocol")
				}
				if i >= 1 && i <= 4 && !strings.Contains(ansi.Strip(card.Lines[nameRow]), "…") {
					t.Fatal("long node name was not truncated within its name slot")
				}
			}
			if m.focus != "node.0.2" || m.snapshot.Groups[0].Now != names[1] {
				t.Fatal("rendering changed focus or the observed selection")
			}
		})
	}
}

func TestProxyGridRetainsSpacingWhenOtherGroupsOpen(t *testing.T) {
	m, _ := proxiesModel(t, 177, 45)
	g := &m.snapshot.Groups[0]
	for len(g.All) < 21 {
		g.All = append(g.All, fmt.Sprintf("edge-%d", len(g.All)))
	}
	for _, count := range []int{21, 16} {
		g.All = g.All[:count]
		prepareProxyTestDirectory(&m)
		for _, expanded := range []bool{false, true, false} {
			m.proxies.Expanded["AUTO"] = expanded
			m.proxies.Expanded["ChatGPT"] = expanded
			m.proxies.Expanded["YouTube"] = expanded
			frame := m.proxyFrame()
			body := proxyTestGrid(t, &m, frame.BodyWidth)
			if len(body.Lines) != (count+3)/4*4 {
				t.Fatalf("%d members, other groups open=%t: got %d lines", count, expanded, len(body.Lines))
			}
		}
	}
}

func TestProxyGridFitsItsCardEdgesToTerminalSizeAndColors(t *testing.T) {
	for _, tc := range []struct {
		width, height int
		profile       colorprofile.Profile
		noColor       bool
		cardRows, gap int
	}{
		{115, 25, colorprofile.TrueColor, false, 2, 1},
		{160, 16, colorprofile.TrueColor, false, 2, 0},
		{160, 17, colorprofile.TrueColor, false, 2, 1},
		{160, 35, colorprofile.TrueColor, false, 2, 1},
		{160, 36, colorprofile.TrueColor, false, 4, 0},
		{160, 40, colorprofile.ANSI256, false, 4, 0},
		{160, 40, colorprofile.ANSI, false, 2, 2},
		{160, 40, colorprofile.ASCII, false, 2, 2},
		{160, 40, colorprofile.TrueColor, true, 2, 2},
		{114, 25, colorprofile.TrueColor, false, 2, 1},
		{114, 40, colorprofile.TrueColor, false, 4, 0},
		{80, 24, colorprofile.TrueColor, false, 2, 1},
		{80, 21, colorprofile.TrueColor, false, 2, 1},
		{80, 24, colorprofile.ASCII, true, 2, 1},
		{80, 16, colorprofile.TrueColor, false, 2, 0},
		{115, 24, colorprofile.TrueColor, false, 2, 1},
	} {
		t.Run(fmt.Sprintf("%dx%d/%v/noColor=%t", tc.width, tc.height, tc.profile, tc.noColor), func(t *testing.T) {
			m, _ := proxiesModel(t, tc.width, tc.height)
			m.colorProfile, m.noColor = tc.profile, tc.noColor
			width := dashboardBodyWidth(m.dashboardOptions())
			grid := m.proxyFrame().Grid(width)
			body := proxyTestGrid(t, &m, width)
			rows := (len(m.snapshot.Groups[0].All) + grid.Columns - 1) / grid.Columns
			stride := tc.cardRows + tc.gap
			if got, want := len(body.Lines), rows*stride-tc.gap; got != want {
				t.Fatalf("%d rows of cards occupy %d lines, want %d", rows, got, want)
			}
			for y, line := range body.Lines {
				plain := ansi.Strip(line)
				position := y % stride
				if tc.cardRows == 4 && position == 0 && !strings.Contains(plain, "▄") ||
					tc.cardRows == 4 && position == 3 && !strings.Contains(plain, "▀") ||
					tc.cardRows == 2 && strings.ContainsAny(plain, "▄▀▗▝") {
					t.Fatalf("unexpected card edge at row %d: %q", y, plain)
				}
				if blank := strings.TrimSpace(plain) == ""; blank != (position >= tc.cardRows) {
					t.Fatalf("unexpected grid spacing at row %d: %q", y, plain)
				}
				if position >= tc.cardRows {
					for _, hit := range body.Targets {
						if hit.Y <= y && y < hit.Y+hit.H {
							t.Fatalf("gap at row %d activates a card: %+v", y, hit)
						}
					}
				}
			}
		})
	}
}

func TestProxyCardsCenterBothTextRowsAndAlignTheSelectedRail(t *testing.T) {
	for _, tc := range []struct {
		name, surface, meta string
		selected, hover     bool
	}{
		{"normal", theme.GridCardBackground, theme.Muted, false, false},
		{"hover", theme.Raised, theme.ProxyNodeEmphasizedMeta, false, true},
		{"selected", theme.ProxyNodeSelectedBackground, theme.ProxyNodeEmphasizedMeta, true, false},
		{"hover on selected", theme.ProxyNodeSelectedBackground, theme.ProxyNodeEmphasizedMeta, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := proxiesModel(t, 150, 40)
			if tc.selected {
				m.snapshot.Groups[0].Now = "HK 01"
			}
			if tc.hover {
				m.hover = "node.0.1"
			}
			card := m.proxyFrame().Node(0, 1, 29)
			screen := uv.NewScreenBuffer(29, 4)
			uv.NewStyledString(strings.Join(card.Lines, "\n")).Draw(screen, screen.Bounds())
			for _, pixel := range []struct {
				x, y                          int
				glyph, foreground, background string
				attrs                         uint8
			}{
				{1, 0, "▄", tc.surface, theme.Background, 0},
				{2, 1, "H", theme.Foreground, tc.surface, uv.AttrBold}, {2, 2, "S", tc.meta, tc.surface, 0},
				{1, 3, "▀", tc.surface, theme.Background, 0},
			} {
				got := screen.CellAt(pixel.x, pixel.y)
				want := uv.Style{Fg: lipgloss.Color(pixel.foreground), Bg: lipgloss.Color(pixel.background), Attrs: pixel.attrs}
				if got == nil || got.Content != pixel.glyph || !got.Style.Equal(&want) {
					t.Fatalf("wrong face at (%d,%d): got %+v, want %q with %+v", pixel.x, pixel.y, got, pixel.glyph, want)
				}
			}
			if !tc.selected {
				for _, y := range []int{0, 3} {
					first, next := screen.CellAt(0, y), screen.CellAt(1, y)
					if first.Content != next.Content || !first.Style.Equal(&next.Style) {
						t.Fatalf("unselected edge has a seam on row %d: %+v", y, first)
					}
				}
				return
			}
			for y, glyph := range []string{"▗", "▌", "▌", "▝"} {
				fg, background := theme.Accent, theme.Background
				if glyph == "▌" {
					fg, background = theme.Background, theme.Accent // the accent fills the right half of the cell
				}
				got := screen.CellAt(0, y)
				if got.Content != glyph || !got.Style.Equal(&uv.Style{Fg: lipgloss.Color(fg), Bg: lipgloss.Color(background)}) {
					t.Fatalf("half-cell rail differs on row %d: %+v", y, got)
				}
			}
		})
	}
}

func TestProxyNetworkDialogClearsCardEdgesWithoutReflow(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	width := dashboardBodyWidth(m.dashboardOptions())
	grid := m.proxyFrame().Grid(width)
	total := m.total
	before := m.proxyFrame().Node(0, 0, grid.CardWidth)
	if len(before.Lines) != 4 || !strings.Contains(m.screen, "▄") || !strings.Contains(m.screen, "▗") {
		t.Fatal("rich grid fixture lost its visible card edges")
	}

	m.openDownloads()
	m.layout()
	card := m.proxyFrame().Node(0, 0, grid.CardWidth)
	if !m.downloads.Open || strings.ContainsAny(m.screen, "▄▀▗▝") {
		t.Fatal("opening network settings left block glyphs in the backdrop")
	}
	if m.total != total || len(card.Lines) != len(before.Lines) || m.proxyFrame().Grid(width) != grid {
		t.Fatal("opening network settings changed the grid geometry")
	}
	for _, y := range []int{0, 3} {
		if ansi.Strip(card.Lines[y]) != strings.Repeat(" ", grid.CardWidth) {
			t.Fatalf("dimmed edge at row %d did not keep its blank cells", y)
		}
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.downloads.Open || !strings.Contains(m.screen, "▄") || !strings.Contains(m.screen, "▗") || m.total != total {
		t.Fatal("closing network settings did not restore the card edges in place")
	}
}

func TestProxyGridResizeKeepsNodeIdentityAndRevealsItsNewRow(t *testing.T) {
	m := proxyHoverModel(t, 48)
	focusControl(&m, "node.0.37")
	selected := m.snapshot.Groups[0].Now
	for _, size := range [][2]int{{200, 40}, {160, 40}, {96, 40}, {80, 24}, {60, 20}, {40, 16}, {100, 40}, {120, 18}, {200, 40}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			if m.focus != "node.0.37" || m.snapshot.Groups[0].Now != selected || m.proxies.ActiveGroup != "PROXY" {
				t.Fatalf("resize lost the focused node or selected another node: focus=%s", m.focus)
			}
			g := dashboardGeometry(m.dashboardOptions())
			hit := findTarget(t, m, m.focus)
			cardHeight := len(m.proxyFrame().Node(0, 37, m.proxyFrame().Grid(g.Width).CardWidth).Lines)
			if hit.H != cardHeight || hit.Y < g.Y || hit.Y+hit.H > g.Y+g.Height || m.scroll < 0 || m.scroll > max(0, m.total-g.Height) {
				t.Fatalf("resize failed to reveal the new card row: hit=%+v scroll=%d", hit, m.scroll)
			}
			assertCanvas(t, m.View().Content, size[0], size[1])
			columns := m.proxyFrame().Grid(g.Width).Columns
			m, _ = update(m, special(tea.KeyDown))
			if want := fmt.Sprintf("node.0.%d", 37+columns); m.focus != want {
				t.Fatalf("Down after resize used the previous column count: got %s want %s", m.focus, want)
			}
			m, _ = update(m, special(tea.KeyUp))
			assertFocus(t, m, "node.0.37")
			if columns > 1 {
				m, _ = update(m, special(tea.KeyLeft))
				assertFocus(t, m, "node.0.36")
				m, _ = update(m, special(tea.KeyRight))
				assertFocus(t, m, "node.0.37")
			}
		})
	}
}
