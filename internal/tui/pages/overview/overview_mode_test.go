package overview

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestOverviewGroupSelectionShowsObservedRoute(t *testing.T) {
	global := controller.Group{Name: "GLOBAL", Type: "Selector", Now: "global-only"}
	auto := controller.Group{Name: "自动", Type: "URLTest", Now: "香港"}
	work := controller.Group{Name: "Work", Type: "Selector", Now: auto.Name}
	o := View{Locale: i18n.New(i18n.Chinese), Snapshot: settingsTestSnapshot()}
	o.Snapshot.Mode.Actual, o.Snapshot.Service.Active = "rule", true
	for _, tc := range []struct {
		name             string
		groups           []controller.Group
		group, selection string
	}{
		{"first group is automatic", []controller.Group{global, auto, work}, "自动 ▾", "香港"},
		{"first group references another group", []controller.Group{global, work, auto}, "Work ▾", "自动 → 香港"},
		{"automatic group", []controller.Group{global, auto}, "自动", "香港"},
		{"only GLOBAL", []controller.Group{global}, "", o.Locale.T("dashboard.groups.empty")},
		{"empty choice", []controller.Group{{Name: "Work", Type: "Selector"}}, "Work", o.Locale.T("proxies.no_selection")},
		{"load balance", []controller.Group{{Name: "Work", Type: "LoadBalance", Now: "misleading-member"}}, "Work", o.Locale.T("proxies.distributed")},
		{"relay", []controller.Group{{Name: "Work", Type: "Relay", Now: "misleading-member"}}, "Work", o.Locale.T("proxies.distributed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o.Snapshot.Groups = tc.groups
			card := overviewModeCard(o, 80)
			body := ansi.Strip(strings.Join(card.Lines, "\n"))
			if !strings.Contains(body, tc.selection) || strings.Contains(body, "global-only") || strings.Contains(body, "misleading-member") {
				t.Fatalf("unexpected group selection, wanted %q:\n%s", tc.selection, body)
			}
			picker := strings.HasSuffix(tc.group, " ▾")
			if hasAction(card.Targets, RouteGroupID) != picker || strings.Contains(body, "▾") != picker {
				t.Fatalf("only multiple rule groups should have a picker:\n%s", body)
			}
			if tc.group == "" {
				if strings.Contains(body, "→") {
					t.Fatal("empty directory retained a route")
				}
				return
			}
			want := tc.group + " → " + tc.selection
			if got := strings.TrimSpace(ansi.Strip(card.Lines[5])); got != want {
				t.Fatalf("route = %q, want %q", got, want)
			}
		})
	}
}

func TestOverviewGroupSelectionKeepsBothNamesOnNarrowCards(t *testing.T) {
	o := View{Locale: i18n.New(i18n.Chinese), Snapshot: settingsTestSnapshot()}
	o.Snapshot.Mode.Actual, o.Snapshot.Service.Active = "rule", true
	group := controller.Group{Name: "策略组" + strings.Repeat("组", 12), Type: "Selector", Now: "节点" + strings.Repeat("选", 15)}
	o.Snapshot.Groups = []controller.Group{group}
	for _, width := range []int{24, 25, 38, 80} {
		card := overviewModeCard(o, width)
		body := ansi.Strip(strings.Join(card.Lines, "\n"))
		assertCanvas(t, body, width, len(card.Lines))
		for _, name := range []string{group.Name, group.Now} {
			value := layout.Crop(name, width-4)
			if !strings.Contains(body, value) {
				t.Fatalf("width %d lost the name %q:\n%s", width, value, body)
			}
		}
	}
}

func TestOverviewGroupTriggerKeepsItsPosition(t *testing.T) {
	o := View{Locale: i18n.New(i18n.Chinese), Snapshot: settingsTestSnapshot(), SelectedGroup: "工作"}
	o.Snapshot.Mode.Actual, o.Snapshot.Service.Active = "rule", true
	o.Snapshot.Groups = []controller.Group{
		{Name: "工作", Type: "Selector", Now: "自动选择"},
		{Name: "自动选择", Type: "URLTest", Now: "新加坡 02"},
	}
	for _, compact := range []bool{false, true} {
		o.compactSummary = compact
		for _, width := range []int{19, 20, 39, 40, 80} {
			o.Focus, o.Hover, o.OpenSelect = "", "", ""
			card := overviewModeCard(o, width)
			trigger := findTarget(t, card.Targets, RouteGroupID)
			if trigger.SelectRight {
				t.Fatalf("width %d: inline picker should open around its trigger: %+v", width, trigger)
			}
			for _, state := range []string{"focus", "hover", "expanded"} {
				o.Focus, o.Hover, o.OpenSelect = "", "", ""
				want := "工作 ▾"
				switch state {
				case "focus":
					o.Focus, want = RouteGroupID, "› 工作 ▾"
				case "hover":
					o.Hover = RouteGroupID
				case "expanded":
					o.OpenSelect, want = RouteGroupID, "工作 ▴"
				}
				active := overviewModeCard(o, width)
				if len(active.Lines) != len(card.Lines) || !slices.Contains(active.Targets, trigger) {
					t.Fatalf("width %d: %s moved the group picker", width, state)
				}
				got := ansi.Strip(ansi.Cut(active.Lines[trigger.Y], trigger.X, trigger.X+trigger.W))
				if strings.TrimSpace(got) != want {
					t.Fatalf("width %d: %s hit covers %q, want %q", width, state, got, want)
				}
				plain := ansi.Strip(strings.Join(active.Lines, "\n"))
				if strings.Contains(plain, "新加坡") != (state != "expanded") || state == "expanded" && strings.Contains(plain, "→") {
					t.Fatalf("width %d: %s has wrong selection visibility: %s", width, state, plain)
				}
			}
		}
	}
}

func TestOverviewPairedRouteKeepsModesGroupAndEndpoint(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := View{Locale: i18n.New(lang), Snapshot: settingsTestSnapshot(), Height: 32, overviewCardHeight: 9}
		o.Snapshot.Service.Active, o.Snapshot.Service.State = true, "active"
		o.Snapshot.Mode.Desired, o.Snapshot.Mode.Actual = "global", "rule"
		o.Snapshot.Groups = nil
		groups := []string{"Selected Policy", "Primary European Outbound", "Regional Transit Selector",
			"Continental Distribution Pool", "Relay Preference Group", "Primary Regional Provider",
			"Preferred Gateway Group", "Final outbound"}
		for i := range len(groups) - 1 {
			o.Snapshot.Groups = append(o.Snapshot.Groups, controller.Group{Name: groups[i], Now: groups[i+1], Type: "Selector"})
		}
		card := overviewModeCard(o, 44)
		plain := ansi.Strip(strings.Join(card.Lines, "\n"))
		if len(card.Lines) > 9 || !strings.Contains(plain, "…") || !strings.Contains(plain, "Final outbound") {
			t.Fatalf("%s: compact route lost its endpoint:\n%s", lang, plain)
		}
		for _, mode := range []string{"rule", "global", "direct"} {
			if hit := findTarget(t, card.Targets, "mode."+mode); hit.H != 1 || hit.Y != 4 {
				t.Fatalf("%s: expected a single-row mode segment: %+v", lang, hit)
			}
		}
		group := findTarget(t, card.Targets, RouteGroupID)
		if value := ansi.Strip(ansi.Cut(card.Lines[group.Y], group.X, group.X+group.W)); !strings.Contains(value, "Selected Policy ▾") {
			t.Fatalf("%s: group selector covers %q", lang, value)
		}
		o.Snapshot.APIError = "management API error " + strings.Repeat("diagnostic ", 12) + "last detail"
		card = overviewModeCard(o, 44)
		plain = ansi.Strip(strings.Join(card.Lines, "\n"))
		if len(card.Lines) > 9 || !strings.Contains(plain, "management API error") || !strings.Contains(plain, "…") ||
			hasAction(card.Targets, RouteGroupID) {
			t.Fatalf("%s: invalid summary for failed observation:\n%s", lang, plain)
		}
		o.overviewCardHeight = 0
		plain = ansi.Strip(strings.Join(overviewModeCard(o, 44).Lines, "\n"))
		if !strings.Contains(plain, "last detail") {
			t.Fatalf("%s: standalone card lost diagnostic detail:\n%s", lang, plain)
		}
	}
}

func TestOverviewReapplyModeRequiresRunningCoreAndModeReadError(t *testing.T) {
	o := View{Snapshot: settingsTestSnapshot()}
	o.Snapshot.Service.Active, o.Snapshot.Service.State = true, "active"
	o.Snapshot.Mode = app.ModeStatus{Desired: "global", Running: true, Error: "Mode read failed"}
	for _, tc := range []struct {
		name string
		edit func(*View)
		want bool
	}{
		{"read failed", func(*View) {}, true},
		{"multiple API reads failed", func(o *View) { o.Snapshot.APIError = "unavailable" }, true},
		{"mode not yet observed", func(o *View) { o.Snapshot.Mode.Error = "" }, false},
		{"observed drift", func(o *View) { o.Snapshot.Mode.Error, o.Snapshot.Mode.Actual = "", "direct" }, false},
		{"other API read failed", func(o *View) { o.Snapshot.Mode.Error, o.Snapshot.APIError = "", "proxy list unavailable" }, false},
		{"stopped", func(o *View) { o.Snapshot.Service.Active = false }, false},
		{"transition", func(o *View) { o.Snapshot.Service.State = "reloading" }, false},
		{"service error", func(o *View) { o.Snapshot.ServiceError = "unavailable" }, false},
		{"unsupported", func(o *View) { o.Snapshot.Capabilities.Runtime.Supported = false }, false},
		{"invalid saved mode", func(o *View) { o.Snapshot.Mode.Desired = "" }, false},
		{"stale", func(o *View) { o.StateUnavailable = true }, false},
		{"busy", func(o *View) { o.Busy = true }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := o
			tc.edit(&state)
			card := overviewModeCard(state, 44)
			if got := hasAction(card.Targets, ReapplyModeID); got != tc.want {
				t.Fatalf("reapply target=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestOverviewModeReadFailureExplainsTheSavedSelection(t *testing.T) {
	o := View{Snapshot: settingsTestSnapshot(), Monochrome: true}
	o.Snapshot.Service.Active, o.Snapshot.Service.State = true, "active"
	o.Snapshot.Mode = app.ModeStatus{Desired: "direct", Actual: "global", Running: true, Error: "Mode read failed"}
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o.Locale = i18n.New(lang)
		for _, width := range []int{20, 40, 72} {
			card := overviewModeCard(o, width)
			if len(card.Targets) != 2 || card.Targets[0].ID != "card.proxies" || card.Targets[1].ID != ReapplyModeID {
				t.Fatalf("%s/%d: unexpected route actions %+v", lang, width, card.Targets)
			}
			body := strings.Join(card.Lines[card.Targets[0].Y+1:], "\n")
			// Ignore wrapping but keep the selected marker attached to its label.
			join := func(s string) string { return strings.Join(strings.Fields(ansi.Strip(s)), "") }
			tr := o.Locale.T
			want := tr("dashboard.sidebar.savedMode") + tr("dashboard.mode.rule") + tr("dashboard.mode.global") +
				"*" + tr("dashboard.mode.direct") + tr("dashboard.overview.retryMode")
			if join(body) != join(want) {
				t.Fatalf("%s/%d: card body = %q, want %q", lang, width, join(body), join(want))
			}
		}
	}
}

func TestOverviewRouteCentersModesAndPathWithoutCaptions(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := compactOverviewFixture()
		o.Locale, o.Monochrome, o.overviewCardHeight = i18n.New(lang), true, 9
		for _, width := range []int{44, 45, 66} {
			card := overviewModeCard(o, width)
			first := findTarget(t, card.Targets, "mode.rule")
			last := findTarget(t, card.Targets, "mode.direct")
			group := findTarget(t, card.Targets, RouteGroupID)
			if first.Y != 4 || last.Y != first.Y || group.Y != 6 {
				t.Fatalf("%s/%d: unexpected mode and path positions: %+v", lang, width, card.Targets)
			}
			mode := ansi.Strip(card.Lines[first.Y])
			if strings.TrimSpace(ansi.Cut(mode, 0, first.X)+ansi.Cut(mode, last.X+last.W, width)) != "" {
				t.Fatalf("unexpected mode caption %q", mode)
			}
			route := ansi.Strip(card.Lines[group.Y])
			if strings.TrimSpace(route) != "Work ▾ → Berlin" {
				t.Fatalf("unexpected group path %q", route)
			}
			left := len(route) - len(strings.TrimLeft(route, " "))
			right := len(route) - len(strings.TrimRight(route, " "))
			if max(left-right, right-left) > 1 {
				t.Fatalf("%s/%d: unbalanced path margins %d and %d in %q", lang, width, left, right, route)
			}
		}
	}
}

func TestOverviewWrappedRouteKeepsControlsInPlaceAndRevealsOnlyContent(t *testing.T) {
	o := compactOverviewFixture()
	const width = 90
	short := o.Page(width)
	mode := findTarget(t, short.Targets, "mode.rule")
	trigger := findTarget(t, short.Targets, RouteGroupID)
	if end, ok := o.RouteEnd(width); !ok || end.Y != trigger.Y {
		t.Fatalf("short route should end on the trigger row, got %+v", end)
	}
	o.Snapshot.Groups[0].Now = strings.Repeat("a", 36)
	long := o.Page(width)
	if mode != findTarget(t, long.Targets, "mode.rule") || trigger.Y != findTarget(t, long.Targets, RouteGroupID).Y {
		t.Fatal("wrapping the selection shifted the mode or picker row")
	}
	end, ok := o.RouteEnd(width)
	if !ok || end.Y != trigger.Y+1 || !strings.Contains(ansi.Strip(long.Lines[end.Y]), o.Snapshot.Groups[0].Now) {
		t.Fatalf("wrapped route should reveal the endpoint row, got %+v", end)
	}
}

func TestOverviewModeExplainsPresetsOnlyWhenNeeded(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := compactOverviewFixture()
		o.Locale, o.Monochrome, o.overviewCardHeight = i18n.New(lang), true, 9
		for _, tc := range []struct {
			active            bool
			actual, key, mode string
		}{
			{true, "rule", "", "rule"},
			{false, "rule", "dashboard.overview.nextStart", "direct"},
			{true, "", "dashboard.sidebar.savedMode", "direct"},
		} {
			o.Snapshot.Service.Active, o.Snapshot.Mode.Actual = tc.active, tc.actual
			card := overviewModeCard(o, 44)
			text := ansi.Strip(strings.Join(card.Lines, "\n"))
			for _, key := range []string{"dashboard.overview.nextStart", "dashboard.sidebar.savedMode"} {
				if strings.Contains(text, o.Locale.T(key)) != (key == tc.key) {
					t.Fatalf("%s: unexpected preset notice for %s:\n%s", lang, tc.key, text)
				}
			}
			if !strings.Contains(strings.ReplaceAll(text, " ", ""), "*"+o.Locale.T("dashboard.mode."+tc.mode)) ||
				len(card.Lines) > 9 || hasAction(card.Targets, RouteGroupID) != (tc.active && tc.actual == "rule") {
				t.Fatalf("invalid card for %s:\n%s", tc.key, text)
			}
		}
	}
}
