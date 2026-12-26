package overview

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestWebsiteCardShowsPerSiteResultAndActions(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		sites := prefs.DefaultWebsites()
		sites[2].Name = "状态页面"
		o := View{Model: Model{websites: sites}, Locale: i18n.New(language), Tooltips: true, Snapshot: app.Snapshot{
			Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"},
		}}
		o.websiteTests.rows = map[string]websiteTestRow{
			sites[0].URL: {result: netprobe.WebsiteResult{StatusCode: 200, Duration: 123 * time.Millisecond}},
			sites[1].URL: {result: netprobe.WebsiteResult{StatusCode: 403, Duration: 37 * time.Millisecond}},
			sites[2].URL: {err: context.DeadlineExceeded},
			sites[3].URL: {result: netprobe.WebsiteResult{StatusCode: 200, Duration: 26 * time.Millisecond}},
		}
		o.Hover = "website.all"
		if strings.Contains(o.WebsiteHelp(), o.Locale.T("dashboard.website.all")) {
			t.Fatal("the footer should not repeat the batch tooltip")
		}
		o.Hover = ""
		for _, width := range []int{72, 64, 52, 44, 24, 16} {
			card := overviewWebsiteCard(o, width)
			view := strings.Join(card.Lines, "\n")
			assertCanvas(t, view, width, len(card.Lines))
			assertRegions(t, card.Targets, width, len(card.Lines))
			if !hasAction(card.Targets, "website.all") || !hasAction(card.Targets, "website.add") {
				t.Fatalf("width %d: missing card actions", width)
			}
			if strings.Count(view, "⚡︎") != 1 || strings.Count(view, "＋") != 1 || strings.Contains(view, "⠿") {
				t.Fatalf("width %d: incorrect header or site-name glyphs", width)
			}
			var add, all layout.Region
			for _, hit := range card.Targets {
				switch hit.ID {
				case "website.add":
					add = hit
				case "website.all":
					all = hit
				}
			}
			if all.Tooltip.Owner != all.ID || !all.Tooltip.OnFocus || all.Tooltip.MessageKey != "dashboard.website.all" {
				t.Fatalf("width %d: missing test-all tooltip on the action: %+v", width, all)
			}
			if add.Y != all.Y || add.X+add.W != all.X || all.X+all.W != width-2 || add.W != 5 {
				t.Fatalf("width %d: misplaced header controls: add %+v, test all %+v", width, add, all)
			}
			batch := ansi.Strip(ansi.Cut(card.Lines[all.Y], all.X, all.X+all.W))
			if strings.TrimSpace(batch) != widget.IconTest || strings.Contains(view, o.Locale.T("dashboard.website.all")) {
				t.Fatalf("width %d: wrong batch action %q", width, batch)
			}
			if hasAction(card.Targets, "website.viewAll") {
				t.Fatalf("width %d: default sites should not need the full list", width)
			}
			cols := WebsitePreviewColumns(width-4, len(sites), o.Icons)
			for i, want := range []string{"123 ms", "37 ms", o.Locale.T("dashboard.website.timeout"), "26 ms"} {
				site := sites[i]
				name := findTarget(t, card.Targets, WebsiteDragID(site))
				hit := findTarget(t, card.Targets, WebsiteActionID(site))
				label := ansi.Strip(ansi.Cut(card.Lines[name.Y], name.X, name.X+name.W))
				if name.X < 4 || hit.X+hit.W > width-2 || layout.Overlap(name, hit) ||
					hasAction(overviewFocusRegions(nil, card.Targets), name.ID) {
					t.Fatalf("width %d: misplaced name %q at %+v, result %+v", width, label, name, hit)
				}
				if width >= 44 && label != site.Name {
					t.Fatalf("width %d: truncated %q to %q", width, site.Name, label)
				}
				delta := 1
				if cols >= len(sites) {
					delta = 2
				}
				if hit.Y != name.Y+delta || hit.X+hit.W/2 < name.X || hit.X+hit.W/2 >= name.X+name.W {
					t.Fatalf("width %d: reading %+v is not below name %+v", width, hit, name)
				}
				if got := ansi.Strip(ansi.Cut(card.Lines[hit.Y], hit.X, hit.X+hit.W)); got != want {
					t.Fatalf("%s width %d: %s displays %q, want %q", language, width, site.Name, got, want)
				}
			}
		}

		o.websiteTests.rows[sites[0].URL] = websiteTestRow{err: errors.New("private diagnostic")}
		o.websiteTests.rows[sites[1].URL] = websiteTestRow{result: netprobe.WebsiteResult{StatusCode: 503, Duration: 260 * time.Microsecond}}
		delete(o.websiteTests.rows, sites[2].URL)
		card := overviewWebsiteCard(o, 70)
		view := ansi.Strip(strings.Join(card.Lines, "\n"))
		for i, want := range []string{o.Locale.T("dashboard.status.failed"), "1 ms", widget.IconTest} {
			hit := findTarget(t, card.Targets, WebsiteActionID(sites[i]))
			if got := ansi.Strip(ansi.Cut(card.Lines[hit.Y], hit.X, hit.X+hit.W)); got != want {
				t.Fatalf("site %s displays %q, want %q", sites[i].Name, got, want)
			}
		}
		if strings.Contains(view, "private diagnostic") || strings.Contains(view, "503") {
			t.Fatal("website row exposed a diagnostic or HTTP status")
		}
		o.websiteTests.rows[sites[0].URL] = websiteTestRow{result: netprobe.WebsiteResult{StatusCode: 302, Duration: 8 * time.Millisecond}}
		card = overviewWebsiteCard(o, 70)
		redirect := findTarget(t, card.Targets, WebsiteActionID(sites[0]))
		if got := ansi.Strip(ansi.Cut(card.Lines[redirect.Y], redirect.X, redirect.X+redirect.W)); got != "8 ms" {
			t.Fatalf("redirect displayed %q", got)
		}
		o.Snapshot.Service.Active = false
		o.Snapshot.Service.State = "inactive"
		card = overviewWebsiteCard(o, 70)
		view = ansi.Strip(strings.Join(card.Lines, "\n"))
		if len(card.Targets) != 1+2*len(sites) || !hasAction(card.Targets, "website.add") || strings.Contains(view, " ms") || strings.Count(view, o.Locale.T("dashboard.website.afterStart")) != 1 {
			t.Fatalf("stopped proxy showed the wrong results or actions: %s", view)
		}
		for _, site := range sites {
			if !hasAction(card.Targets, WebsiteDragID(site)) || !hasAction(card.Targets, WebsiteActionID(site)) {
				t.Fatalf("stopped proxy lost the name or menu keyboard stop for %v", site)
			}
		}
	}
}

func TestWebsiteHeaderActionsKeepIndependentHoverAndKeyboardStyles(t *testing.T) {
	const width = 60
	o := View{
		Locale: i18n.New(i18n.English), Model: Model{websites: prefs.DefaultWebsites()}, Hover: "website.all", Focus: "website.add",
		Snapshot: app.Snapshot{Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"}},
	}
	header := overviewWebsiteHeading(o, width)
	add := findTarget(t, header.Targets, "website.add")
	all := findTarget(t, header.Targets, "website.all")
	if add.W != 5 || all.W != 5 || add.X+add.W != all.X || add.Y != all.Y {
		t.Fatalf("unaligned website header controls: add %+v, test all %+v", add, all)
	}
	screen := uv.NewScreenBuffer(width, len(header.Lines))
	uv.NewStyledString(strings.Join(header.Lines, "\n")).Draw(screen, screen.Bounds())
	for _, action := range []struct {
		hit          layout.Region
		label, color string
	}{
		{add, "＋", theme.Muted}, {all, widget.IconTest, theme.Accent},
	} {
		glyph := screen.CellAt(action.hit.X+2, action.hit.Y)
		if glyph.Content != action.label {
			t.Fatalf("%s glyph is off center: %q", action.hit.ID, glyph.Content)
		}
		expectThemeColor(t, action.hit.ID+" foreground", glyph.Style.Fg, action.color)
		expectThemeColor(t, action.hit.ID+" background", glyph.Style.Bg, theme.Panel)
	}
	marker := screen.CellAt(add.X, add.Y)
	if marker.Content != widget.IconFocus || screen.CellAt(all.X, all.Y).Content != " " {
		t.Fatal("mouse hover moved or duplicated the keyboard focus marker")
	}
	expectThemeColor(t, "focus marker", marker.Style.Fg, theme.Focus)

	o.websiteTests.rows = map[string]websiteTestRow{o.websites[0].URL: {queued: true, batch: true}}
	for _, focused := range []string{all.ID, add.ID} {
		o.Focus = focused
		active := overviewWebsiteHeading(o, width)
		screen := uv.NewScreenBuffer(width, len(active.Lines))
		uv.NewStyledString(strings.Join(active.Lines, "\n")).Draw(screen, screen.Bounds())
		glyph := screen.CellAt(all.X+2, all.Y)
		if glyph.Content != spinner.MiniDot.Frames[0] {
			t.Fatalf("focus %s moved the spinner out of the original icon cell: %q", focused, glyph.Content)
		}
		expectThemeColor(t, "batch spinner foreground", glyph.Style.Fg, theme.ProxyNodeEmphasizedBlue)
		expectThemeColor(t, "batch spinner background", glyph.Style.Bg, theme.Panel)
		paddingColor := theme.Disabled
		if focused == all.ID {
			paddingColor = theme.Muted
		}
		expectThemeColor(t, "batch spinner padding", screen.CellAt(all.X+3, all.Y).Style.Fg, paddingColor)
		hit := add
		if focused == all.ID {
			hit = all
		}
		marker := screen.CellAt(hit.X, hit.Y)
		if marker.Content != widget.IconFocus {
			t.Fatalf("focus %s lost its marker during the batch", focused)
		}
		expectThemeColor(t, "batch focus marker", marker.Style.Fg, theme.Focus)
	}
}

func TestWebsiteCardCentersReadingsUnderTheirNames(t *testing.T) {
	sites := prefs.DefaultWebsites()
	for _, tc := range []struct {
		name                  string
		width, count, columns int
	}{
		{"three sites in a wide pair", 150, 3, 3},
		{"four sites in a wide pair", 150, 4, 2},
		{"three sites in a narrow pair", 100, 3, 3},
		{"three sites in a standalone card", 80, 3, 3},
		{"single site below a wrapped header", 24, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := View{Model: Model{websites: sites[:tc.count], ipInfo: ipState{info: netprobe.IPInfo{IP: "203.0.113.7", ISP: strings.Repeat("Example Network ", 4)}}}, Locale: i18n.New(i18n.English),
				Snapshot: app.Snapshot{Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"}},
			}
			layout := o.Page(tc.width)
			card := findTarget(t, layout.Cards, "overview.card.dashboard.website.title")
			controls := layout.Targets
			header := findTarget(t, controls, "website.all")
			if want := card.Y + len(overviewWebsiteHeading(o, overviewInnerWidth(card.W)).Lines); header.Y != want {
				t.Fatalf("header action moved to line %d, want %d", header.Y, want)
			}
			bodyStart, bodyEnd := header.Y+2, card.Y+card.H-1
			first := findTarget(t, controls, WebsiteDragID(sites[0]))
			last := findTarget(t, controls, WebsiteActionID(o.websites[tc.count-1]))
			above, below := first.Y-bodyStart, bodyEnd-(last.Y+1)
			if above < 0 || below < 0 || above-below > 1 || below-above > 1 {
				t.Fatalf("website rows have %d lines above and %d below", above, below)
			}
			for i, site := range o.websites {
				name := findTarget(t, controls, WebsiteDragID(site))
				result := findTarget(t, controls, WebsiteActionID(site))
				delta := 1
				if tc.columns >= tc.count {
					delta = 2
				}
				if name.Y != first.Y+3*(i/tc.columns) || result.Y != name.Y+delta ||
					result.X < name.X || result.X >= name.X+name.W {
					t.Fatalf("unexpected website positions: name %+v, result %+v", name, result)
				}
				nameText := ansi.Strip(ansi.Cut(layout.Lines[name.Y], name.X, name.X+name.W))
				resultText := strings.TrimSpace(ansi.Strip(ansi.Cut(layout.Lines[result.Y], result.X, result.X+result.W)))
				if nameText != site.Name || resultText != widget.IconTest {
					t.Fatalf("%s hit regions contain %q and %q", site.Name, nameText, resultText)
				}
			}
		})
	}
}

func TestWebsitePreviewColumnBoundary(t *testing.T) {
	sites := prefs.DefaultWebsites()
	for i := len(sites) + 1; i <= 7; i++ {
		sites = append(sites, prefs.Website{Name: fmt.Sprintf("Site %d", i), URL: fmt.Sprintf("https://%d.example/", i)})
	}
	for _, tc := range []struct{ inner, total, visible, columns, firstY int }{
		{39, 5, 4, 2, 3},
		{40, 3, 3, 3, 4},
		{40, 4, 4, 2, 3},
		{40, 6, 6, 3, 3},
		{51, 5, 5, 3, 3},
		{50, 6, 6, 3, 3},
		{51, 7, 6, 3, 3},
	} {
		o := View{Model: Model{websites: sites[:tc.total]}, Locale: i18n.New(i18n.English), overviewCardHeight: 9,
			Snapshot: app.Snapshot{Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"}}}
		o.Focus = WebsiteActionID(sites[2])
		o.websiteTests.rows = map[string]websiteTestRow{sites[2].URL: {err: context.DeadlineExceeded}}
		card := overviewWebsiteCard(o, tc.inner+4)
		if len(card.Lines) != 9 || hasAction(card.Targets, "website.viewAll") != (tc.total > tc.visible) {
			t.Fatalf("%+v: wrong preview height or overflow action", tc)
		}
		for i, site := range o.websites {
			if i >= tc.visible {
				if hasAction(card.Targets, WebsiteActionID(site)) || hasAction(card.Targets, WebsiteDragID(site)) {
					t.Fatalf("%+v: hidden site %d is still interactive", tc, i)
				}
				continue
			}
			name := findTarget(t, card.Targets, WebsiteDragID(site))
			value := findTarget(t, card.Targets, WebsiteActionID(site))
			col := i % tc.columns
			space := tc.inner - 2*(tc.columns-1)
			left := 2 + col*2 + col*space/tc.columns
			right := 2 + col*2 + (col+1)*space/tc.columns
			delta := 1
			if tc.visible == tc.columns {
				delta = 2
			}
			if name.X < left+2 || name.X+name.W > right || name.W != ansi.StringWidth(site.Name) ||
				value.X != left+(right-left-value.W)/2 ||
				name.Y != tc.firstY+3*(i/tc.columns) || value.Y != name.Y+delta {
				t.Fatalf("%+v: %s name %+v and reading %+v misplaced", tc, site.Name, name, value)
			}
		}
	}
}

func TestWebsiteLongNameAndOfflineNoticeKeepRowsStable(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		sites := prefs.DefaultWebsites()
		sites[0].Name = strings.Repeat("👩‍💻 服务状态 ", 6)
		o := View{Model: Model{websites: sites}, Locale: i18n.New(language), Tooltips: true, overviewCardHeight: 9,
			Snapshot: app.Snapshot{Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"}}}
		o.Focus = WebsiteActionID(sites[0])
		online := overviewWebsiteCard(o, 44)
		name := findTarget(t, online.Targets, WebsiteDragID(sites[0]))
		value := findTarget(t, online.Targets, o.Focus)
		label := ansi.Strip(ansi.Cut(online.Lines[name.Y], name.X, name.X+name.W))
		if !strings.HasSuffix(label, "…") || name.Tooltip.Text != sites[0].Name || value.Y != name.Y+1 {
			t.Fatalf("%s: expected a shortened label and a full-name tooltip, got %q, %+v", language, label, name)
		}
		o.Snapshot.Service = service.Status{State: "inactive"}
		offline := overviewWebsiteCard(o, 44)
		notice := ansi.Strip(offline.Lines[2])
		message := o.Locale.T("dashboard.website.afterStart")
		if len(offline.Lines) != 9 || strings.TrimSpace(notice) != message ||
			strings.Index(notice, message) != (44-ansi.StringWidth(message))/2 {
			t.Fatalf("%s: offline notice was not centered between the title and sites: %q", language, notice)
		}
		for _, site := range sites {
			name := findTarget(t, online.Targets, WebsiteDragID(site))
			offlineAction := findTarget(t, offline.Targets, WebsiteActionID(site))
			if !layout.Overlap(name, offlineAction) {
				t.Fatalf("stopping the core moved %s", site.Name)
			}
		}
	}
}

func TestWebsiteResultIsOnlyKeyboardActionAndNeverOverlapsName(t *testing.T) {
	site := prefs.Website{Name: "X", URL: "https://example.org/"}
	other := prefs.Website{Name: "Y", URL: "https://other.example/"}
	o := View{Locale: i18n.New(i18n.English), Snapshot: app.Snapshot{
		Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"},
	}}
	for _, width := range []int{6, 24} {
		o.websites, o.Focus, o.Hover = []prefs.Website{site}, "", WebsiteDragID(site)
		cell := o.websiteCell(site, width, theme.Panel, 0)
		if len(cell.Targets) != 2 || cell.Targets[0].ID != WebsiteDragID(site) || cell.Targets[1].ID != WebsiteActionID(site) || cell.Targets[1].Y != len(cell.Lines)-1 ||
			strings.Contains(ansi.Strip(cell.Lines[0]), "⠿") {
			t.Fatalf("width %d: a lone site name must have a separate context-menu target: %+v", width, cell)
		}
		o.websites = []prefs.Website{site, other}
		o.Focus, o.Hover = WebsiteActionID(site), ""
		cell = o.websiteCell(site, width, theme.Panel, 0)
		name, result := cell.Targets[0], cell.Targets[1]
		line := ansi.Strip(cell.Lines[result.Y])
		label := ansi.Strip(ansi.Cut(line, result.X, result.X+result.W))
		if name.ID != WebsiteDragID(site) || result.ID != o.Focus || layout.Overlap(name, result) || strings.Contains(cell.Lines[0], "⠿") ||
			!strings.Contains(ansi.Cut(line, 0, result.X), widget.IconFocus) || label != widget.IconTest || result.W != ansi.StringWidth(widget.IconTest) {
			t.Fatalf("width %d: name and focused test faces mismatch: %+v", width, cell)
		}
		if stops := overviewFocusRegions(nil, cell.Targets); len(stops) != 1 || stops[0].ID != o.Focus {
			t.Fatalf("width %d: website had extra keyboard stops: %+v", width, stops)
		}
		if width == 24 && (name.W >= width || result.W >= width) {
			t.Fatal("unused cell space was made interactive")
		}
		o.Focus = ""
		idle := o.websiteCell(site, width, theme.Panel, 0)
		o.Hover = result.ID
		hovered := o.websiteCell(site, width, theme.Panel, 0)
		if ansi.Strip(hovered.Lines[0]) != ansi.Strip(idle.Lines[0]) || ansi.Strip(hovered.Lines[result.Y]) != ansi.Strip(idle.Lines[result.Y]) ||
			!slices.Equal(hovered.Targets, idle.Targets) {
			t.Fatal("hovering a result changed the site's text, focus marker or targets")
		}
	}
}

func TestWebsiteResultHoverPreservesSemanticColors(t *testing.T) {
	site := prefs.DefaultWebsites()[0]
	id := WebsiteActionID(site)
	for _, state := range []struct {
		name, label, color, frame string
		testIcon                  bool
		row                       websiteTestRow
	}{
		{name: "unmeasured", label: widget.IconTest, color: theme.Muted, testIcon: true},
		{name: "fast", label: "499 ms", color: theme.Success, row: websiteTestRow{result: netprobe.WebsiteResult{StatusCode: 200, Duration: 500*time.Millisecond - time.Nanosecond}}},
		{name: "slow threshold", label: "500 ms", color: theme.WebsiteSlowLatency, row: websiteTestRow{result: netprobe.WebsiteResult{StatusCode: 200, Duration: 500 * time.Millisecond}}},
		{name: "slow", label: "501 ms", color: theme.WebsiteSlowLatency, row: websiteTestRow{result: netprobe.WebsiteResult{StatusCode: 403, Duration: 501 * time.Millisecond}}},
		{name: "four digits", label: "1123 ms", color: theme.WebsiteSlowLatency, row: websiteTestRow{result: netprobe.WebsiteResult{StatusCode: 200, Duration: 1123 * time.Millisecond}}},
		{name: "timeout", label: "超时", color: theme.Error, row: websiteTestRow{err: context.DeadlineExceeded}},
		{name: "failed", label: "失败", color: theme.Error, row: websiteTestRow{err: errors.New("proxy authentication required")}},
		{name: "queued", label: spinner.MiniDot.Frames[0], color: theme.Muted, row: websiteTestRow{queued: true}},
		{name: "same glyph while active", frame: widget.IconTest, label: widget.IconTest, color: theme.ProxyNodeEmphasizedBlue, row: websiteTestRow{cancel: func() {}}},
		{name: "active", label: spinner.MiniDot.Frames[0], color: theme.ProxyNodeEmphasizedBlue, row: websiteTestRow{cancel: func() {}}},
	} {
		for _, interaction := range []struct{ name, hover, focus string }{
			{"idle", "", ""}, {"hover", id, ""}, {"focus", "", id}, {"focus and hover", id, id},
		} {
			t.Run(state.name+"/"+interaction.name, func(t *testing.T) {
				o := View{Locale: i18n.New(i18n.Chinese), Focus: interaction.focus, Hover: interaction.hover,
					Snapshot: app.Snapshot{Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"}}}
				o.websiteTests.rows = map[string]websiteTestRow{site.URL: state.row}
				o.probeSpinnerFrame = state.frame
				const width = 24
				cell := o.websiteCell(site, width, theme.Panel, 0)
				hit := findTarget(t, cell.Targets, id)
				line := cell.Lines[hit.Y]
				if state.row.pending() {
					o.Busy = true
					if busy := o.websiteCell(site, width, theme.Panel, 0); busy.Lines[hit.Y] != line || len(busy.Targets) != 0 {
						t.Fatal("a separate operation should preserve the pending status and block interaction")
					}
				}
				plain := ansi.Strip(line)
				if wantFocus := interaction.focus == id; strings.Contains(plain, widget.IconFocus) != wantFocus ||
					ansi.Strip(ansi.Cut(line, hit.X, hit.X+hit.W)) != state.label || hit.W != ansi.StringWidth(state.label) {
					t.Fatalf("wrong result text, focus marker or hit area: %q %+v", plain, hit)
				}
				if hit.X+hit.W != width {
					t.Fatalf("result is not right aligned: %q %+v", plain, hit)
				}
				screen := uv.NewScreenBuffer(width, 1)
				uv.NewStyledString(line).Draw(screen, screen.Bounds())
				if interaction.focus == id {
					const focusX = 16
					marker := screen.CellAt(focusX, 0)
					if marker.Content != widget.IconFocus || focusX >= hit.X {
						t.Fatalf("focus marker must stay at column %d, to the left of the status: %q", focusX, plain)
					}
					expectThemeColor(t, "focus marker", marker.Style.Fg, theme.Focus)
				}
				wantColor := state.color
				if (hit.Tooltip.MessageKey == "tooltip.testLatency") != state.testIcon {
					t.Fatalf("unexpected test tooltip for %s: %+v", state.name, hit.Tooltip)
				}
				if state.testIcon && interaction.hover == id {
					wantColor = theme.Accent
				}
				for x := 0; x < screen.Width(); x++ {
					cell := screen.CellAt(x, 0)
					if cell.Content == "" {
						continue // Second terminal cell of a wide glyph.
					}
					expectThemeColor(t, "face background", cell.Style.Bg, theme.Panel)
					if hit.X <= x && x < hit.X+hit.W {
						expectThemeColor(t, "result foreground", cell.Style.Fg, wantColor)
					}
					wantBold := hit.X <= x && x < hit.X+hit.W && interaction.hover == id && !state.testIcon && !state.row.pending()
					if (cell.Style.Attrs&uv.AttrBold != 0) != wantBold {
						t.Fatalf("unexpected result weight at column %d", x)
					}
					if cell.Style.Underline != uv.UnderlineNone {
						t.Fatalf("unexpected underline at column %d", x)
					}
				}
			})
		}
	}
}

func TestWebsiteNameHoverExtendsItsMouseTargetToTheGrip(t *testing.T) {
	sites := prefs.DefaultWebsites()
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ASCII} {
		o := View{Model: Model{websites: sites}, Locale: i18n.New(i18n.Chinese), Monochrome: profile == colorprofile.ASCII,
			Snapshot: app.Snapshot{Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"}}}
		idle := o.websiteCell(sites[0], 24, theme.Panel, 0)
		name, result := idle.Targets[0], idle.Targets[1]
		o.Hover = name.ID
		hovered := o.websiteCell(sites[0], 24, theme.Panel, 0)
		hit := findTarget(t, hovered.Targets, name.ID)
		line := theme.Adapt(hovered.Lines[0], profile, false)
		if hit.X != name.X-2 || hit.X+hit.W != name.X+name.W || hit.Y != name.Y || hit.H != name.H ||
			ansi.Strip(ansi.Cut(line, hit.X, hit.X+hit.W)) != "⠿ "+sites[0].Name {
			t.Fatalf("%v: visible grip, space and name must share one mouse target: %+v", profile, hit)
		}
		if profile == colorprofile.TrueColor && !strings.Contains(line, theme.Render("⠿", theme.Muted, theme.Panel, false)) {
			t.Fatal("the idle hover grip should use the muted color")
		}
		screen := uv.NewScreenBuffer(24, 2)
		uv.NewStyledString(theme.Adapt(idle.Lines[0], profile, false)+"\n"+line).Draw(screen, screen.Bounds())
		for x := name.X; x < name.X+name.W; x++ {
			if screen.CellAt(x, 0).Style.Attrs&uv.AttrBold != 0 {
				t.Fatalf("%v: idle site name is bold at column %d", profile, x)
			}
			if !screen.CellAt(x, 0).Equal(screen.CellAt(x, 1)) {
				t.Fatalf("%v: hovering changed the site name at column %d", profile, x)
			}
		}
		for x := result.X; x < result.X+result.W; x++ {
			if !screen.CellAt(x, 0).Equal(screen.CellAt(x, 1)) {
				t.Fatalf("%v: hovering the name changed the result at column %d", profile, x)
			}
		}
		if len(hovered.Targets) != len(idle.Targets) || !slices.Contains(hovered.Targets, result) ||
			!slices.Equal(overviewFocusRegions(nil, hovered.Targets), overviewFocusRegions(nil, idle.Targets)) {
			t.Fatal("hovering the name changed its keyboard stop or test result")
		}
		o.Busy = true
		busy := o.websiteCell(sites[0], 24, theme.Panel, 0)
		if strings.Contains(busy.Lines[0], "⠿") || hasAction(busy.Targets, name.ID) {
			t.Fatal("a busy card offered drag interaction")
		}
	}
}

func TestWebsiteGripNeedsRoomForItsSpacer(t *testing.T) {
	sites := prefs.DefaultWebsites()
	for _, width := range []int{3, 4, 5} {
		o := View{Model: Model{websites: sites}}
		name := WebsiteDragID(sites[0])
		idle := o.websiteCell(sites[0], width, theme.Panel, 0)
		o.Hover = name
		hovered := o.websiteCell(sites[0], width, theme.Panel, 0)
		if width < 5 {
			if !slices.Equal(hovered.Lines, idle.Lines) || !slices.Equal(hovered.Targets, idle.Targets) {
				t.Fatalf("width %d: showing the grip without a spacer changed the name or its target", width)
			}
			continue
		}
		if label := ansi.Strip(hovered.Lines[0]); !strings.HasPrefix(label, "⠿ ") {
			t.Fatalf("width %d: grip and spacer missing from %q", width, label)
		}
	}
}

func TestWebsiteColumnsReserveTheGripWithoutMovingTheName(t *testing.T) {
	sites := prefs.DefaultWebsites()
	sites[0].Name = "Cloudflare"
	for _, tc := range []struct {
		icons         widget.Icons
		preview, list int
	}{
		{widget.BasicIcons, 40, 50}, {widget.NerdIcons, 40, 50},
	} {
		o := View{Model: Model{websites: sites}, Icons: tc.icons, Locale: i18n.New(i18n.English),
			Snapshot: app.Snapshot{Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"}}}
		if WebsiteCapacity(tc.preview-1, tc.icons) != 4 || WebsiteCapacity(tc.preview, tc.icons) != 6 ||
			WebsiteListColumns(tc.list-1, 6, tc.icons) != 1 || WebsiteListColumns(tc.list, 6, tc.icons) != 2 {
			t.Fatalf("incorrect column breakpoints for nerd=%v", tc.icons)
		}
		for row, width := range []int{(tc.list - 2) / 2, (tc.preview - 4) / 3} {
			o.Hover = ""
			idle := o.websiteCell(sites[0], width, theme.Panel, row)
			name, result := idle.Targets[0], idle.Targets[1]
			o.Hover = name.ID
			hovered := o.websiteCell(sites[0], width, theme.Panel, row)
			hit := findTarget(t, hovered.Targets, name.ID)
			if got := hit.Tooltip.TextAnchor.Dx(); got != ansi.StringWidth(tc.icons.Slot(widget.IconGrip)) {
				t.Fatalf("grip tooltip width %d, nerd=%v", got, tc.icons)
			}
			wantGrip := layout.Pad(tc.icons.Slot(widget.IconGrip), tc.icons.DragGripWidth())
			if label := ansi.Strip(ansi.Cut(hovered.Lines[0], hit.X, hit.X+hit.W)); label != wantGrip+sites[0].Name ||
				hit.X+hit.W != name.X+name.W || !slices.Contains(hovered.Targets, result) {
				t.Fatalf("width %d: name or result displaced by grip: %q, %+v", width, label, hit)
			}
		}
	}
}

func TestWebsiteDragPreviewAndKeyboardManagementShareOfflineNames(t *testing.T) {
	sites := prefs.DefaultWebsites()
	o := View{Locale: i18n.New(i18n.English), Model: Model{websites: sites}}
	neutral := overviewWebsiteCard(o, 48)
	o.websiteDrag.source, o.websiteDrag.neighbor = sites[0], sites[1]
	for _, after := range []bool{false, true} {
		o.websiteDrag.after = after
		card := overviewWebsiteCard(o, 48)
		screen := uv.NewScreenBuffer(48, len(card.Lines))
		uv.NewStyledString(strings.Join(card.Lines, "\n")).Draw(screen, screen.Bounds())
		for i, site := range sites {
			name := findTarget(t, neutral.Targets, WebsiteDragID(site))
			manage := findTarget(t, card.Targets, WebsiteActionID(site))
			got := ansi.Strip(ansi.Cut(card.Lines[name.Y], name.X, name.X+name.W))
			if got != site.Name || manage.Y != name.Y || !layout.Overlap(manage, name) {
				t.Fatalf("offline name lost its management action: %q, %+v", got, manage)
			}
			style := screen.CellAt(name.X, name.Y).Style
			if bold := style.Attrs&uv.AttrBold != 0; bold != (site == o.websiteDrag.source) {
				t.Fatalf("drag preview for %s: bold=%t", site.Name, bold)
			}
			if (style.Underline != uv.UnderlineNone) != (i == 1) {
				t.Fatalf("incorrect drag emphasis for %s", site.Name)
			}
		}
	}
}

func TestWebsiteDragMarkersPointIntoTheTargetWithoutMovingControls(t *testing.T) {
	defaults := prefs.DefaultWebsites()
	sites := []prefs.Website{
		{Name: strings.Repeat("长站名", 10), URL: "https://long.example/"},
		{Name: "gpt", URL: "https://gpt.example/"}, defaults[2],
		defaults[0], defaults[1], {Name: "京东", URL: "https://jd.example/"},
	}
	for _, tc := range []struct {
		name            string
		width, from, to int
		direction       string
	}{
		{"pressed name", 72, 2, 2, ""},
		{"right toward Google", 54, 3, 4, "→"},
		{"left toward GitHub", 54, 4, 3, "←"},
		{"left toward clipped Chinese name", 54, 1, 0, "←"},
		{"down to next row", 72, 1, 4, "↓"},
		{"up to previous row", 72, 4, 1, "↑"},
		{"down and left to Google", 72, 2, 4, "↙"},
		{"down and right to Google", 72, 0, 4, "↘"},
		{"up and left to clipped Chinese name", 72, 4, 0, "↖"},
		{"up and right to Cloudflare", 72, 4, 2, "↗"},
		{"up past a compact result", 10, 1, 0, "↑"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := View{Locale: i18n.New(i18n.Chinese), Model: Model{websites: sites},
				Snapshot: app.Snapshot{Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"}}}
			idle := overviewWebsiteCard(o, tc.width)
			source, target := sites[tc.from], sites[tc.to]
			o.Hover = WebsiteDragID(sites[1])
			o.websiteDrag = websiteDrag{source: source, neighbor: target, direction: tc.direction}
			card := overviewWebsiteCard(o, tc.width)
			view := strings.Join(card.Lines, "\n")
			assertCanvas(t, view, tc.width, len(idle.Lines))
			assertRegions(t, card.Targets, tc.width, len(card.Lines))
			for _, hit := range idle.Targets {
				wantHit := hit
				if hit.ID == WebsiteDragID(source) {
					wantHit.X -= 2
					wantHit.W += 2
				}
				if !slices.Contains(card.Targets, wantHit) {
					t.Fatalf("dragging misplaced an existing control: %+v", wantHit)
				}
				got := ansi.Strip(ansi.Cut(card.Lines[hit.Y], hit.X, hit.X+hit.W))
				want := ansi.Strip(ansi.Cut(idle.Lines[hit.Y], hit.X, hit.X+hit.W))
				if got != want {
					t.Fatalf("%s now displays %q, want %q", hit.ID, got, want)
				}
			}
			m := card.Targets
			wantGrips := 0
			if hasAction(card.Targets, WebsiteDragID(source)) {
				wantGrips = 1
				name := findTarget(t, m, WebsiteDragID(source))
				if grip := ansi.Strip(ansi.Cut(card.Lines[name.Y], name.X, name.X+2)); grip != "⠿ " {
					t.Fatalf("source grip = %q", grip)
				}
			}
			if strings.Count(view, "⠿") != wantGrips {
				t.Fatal("only the visible drag source should show a grip")
			}
			if tc.direction == "" {
				if strings.ContainsAny(view, "←→↑↓↖↗↙↘") || len(card.Targets) != len(idle.Targets) {
					t.Fatal("stationary press added an arrow or a drop target")
				}
				return
			}
			name := findTarget(t, m, WebsiteDragID(target))
			dropID := websiteDropPrefix + target.URL
			if hasAction(overviewFocusRegions(nil, card.Targets), dropID) || strings.Count(view, tc.direction) != 1 {
				t.Fatalf("expected one visible %s and no keyboard stop for it", tc.direction)
			}
			var arrow layout.Region
			for y, line := range card.Lines {
				if before, _, ok := strings.Cut(ansi.Strip(line), tc.direction); ok {
					arrow = layout.Region{X: ansi.StringWidth(before), Y: y, W: 1, H: 1}
					break
				}
			}
			if !slices.ContainsFunc(card.Targets, func(hit layout.Region) bool {
				return hit.ID == dropID && layout.Overlap(hit, arrow)
			}) {
				t.Fatalf("%s at %+v did not accept drops onto %s", tc.direction, arrow, target.Name)
			}
			wantY := name.Y
			switch tc.direction {
			case "↓", "↘", "↙":
				wantY = name.Y - 1
			case "↑", "↗", "↖":
				for _, result := range idle.Targets {
					if result.ID == WebsiteActionID(target) {
						wantY = max(wantY, result.Y+result.H)
					}
				}
			}
			var minX, maxX int
			switch tc.direction {
			case "→":
				minX, maxX = name.X-2, name.X-2
			case "←":
				minX, maxX = name.X+name.W+1, name.X+name.W+1
			case "↘", "↗":
				minX, maxX = name.X-1, name.X-1
			case "↙", "↖":
				minX, maxX = name.X+name.W, name.X+name.W
			case "↓", "↑":
				minX, maxX = name.X, name.X+name.W-1
			}
			if arrow.Y != wantY || arrow.X < minX || arrow.X > maxX {
				t.Fatalf("%s at (%d,%d), want x between %d and %d on row %d facing %s",
					tc.direction, arrow.X, arrow.Y, minX, maxX, wantY, target.Name)
			}
		})
	}
}

func TestStandaloneWebsitePreviewFitsVisibleRows(t *testing.T) {
	o := View{Snapshot: app.Snapshot{Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"}}}
	for i := range 12 {
		o.websites = append(o.websites, prefs.Website{Name: fmt.Sprintf("Site %d", i), URL: fmt.Sprintf("https://example.test/%d", i)})
	}
	sites := o.websites
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		for _, width := range []int{16, 24, 40, 44, 53, 54, 55, 72} {
			o.Locale = i18n.New(lang)
			inner := overviewInnerWidth(width)
			capacity := WebsiteCapacity(inner, o.Icons)
			for n := 0; n <= len(sites); n++ {
				columns := WebsitePreviewColumns(inner, n, o.Icons)
				o.websites = sites[:n]
				card := overviewWebsiteCard(o, width)
				rows := (min(n, capacity) + columns - 1) / columns
				bodyHeight := rows*3 - 1
				if rows == 1 {
					bodyHeight = 3
				}
				if n == 0 {
					bodyHeight = strings.Count(layout.Wrap(o.Locale.T("dashboard.website.empty"), inner), "\n") + 1
				}
				height := len(overviewWebsiteHeading(o, inner).Lines) + 3 + bodyHeight
				if len(card.Lines) != height || hasAction(card.Targets, "website.viewAll") != (n > capacity) {
					t.Fatalf("%s width %d count %d: want %d lines and overflow only above %d sites", lang, width, n, height, capacity)
				}
				for i, site := range o.websites {
					if hasAction(card.Targets, WebsiteActionID(site)) != (i < capacity) {
						t.Fatalf("wrong visibility for site %d", i)
					}
				}
			}
		}
	}
}
