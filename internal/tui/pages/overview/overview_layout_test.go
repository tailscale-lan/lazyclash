package overview

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestOverviewPairedLayoutAlignsBothEdgesAndKeepsActionOwnership(t *testing.T) {
	snapshot := app.Snapshot{
		Installed: true, ConfigReady: true, HasRun: true, MixedPort: 7890,
		Version: "v1.19.33", RunningVersion: "v1.19.33",
		Service:      service.Status{Active: true, State: "active", PID: 456},
		Mode:         app.ModeStatus{Desired: "rule", Actual: "rule", Running: true},
		Groups:       []controller.Group{{Name: "PROXY", Type: "Selector", Now: "DIRECT"}},
		Capabilities: app.Capabilities{Scope: "system", Runtime: app.Capability{Supported: true}, TUN: app.Capability{Supported: true}},
	}
	commonOwners := map[string]string{
		"core.manage": "dashboard.control.core", "core.toggle": "dashboard.control.core",
		"mode.rule": "dashboard.control.routingMode", "mode.global": "dashboard.control.routingMode", "mode.direct": "dashboard.control.routingMode", "card.proxies": "dashboard.control.routingMode",
		"card.profiles": "dashboard.profile.title", "tun.toggle": "dashboard.overview.network", "network.configure": "dashboard.overview.network",
		"ip.refresh":  "dashboard.overview.ipInfo",
		"website.all": "dashboard.website.title", "website.add": "dashboard.website.title",
	}
	renders := map[string]func(View, int) cardBlock{
		"dashboard.control.core": overviewCoreCard, "dashboard.traffic.title": overviewTrafficCard,
		"dashboard.control.routingMode": overviewModeCard, "dashboard.profile.title": overviewProfileCard,
		"dashboard.overview.network": overviewNetworkCard, "dashboard.website.title": overviewWebsiteCard,
		"dashboard.overview.ipInfo": overviewIPCard,
	}
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{16, 40, 72, 89, 90, 91, 112, 180} {
			for _, height := range []int{19, 20, 45} {
				t.Run(fmt.Sprintf("%s/%dx%d", language, width, height), func(t *testing.T) {
					o := View{Model: Model{websites: prefs.DefaultWebsites()}, Locale: i18n.New(language), Snapshot: snapshot, Runtime: liveRuntime(), RuntimeReceived: true, Height: height}
					body := o.Page(width)
					assertCanvas(t, strings.Join(body.Lines, "\n"), width, len(body.Lines))
					assertRegions(t, body.Targets, width, len(body.Lines))
					assertRegions(t, body.Cards, width, len(body.Lines))
					cards := make(map[string]layout.Region)
					for index, card := range body.Cards {
						if _, found := cards[card.ID]; found {
							t.Fatalf("duplicate card %s", card.ID)
						}
						cards[card.ID] = card
						render := renders[strings.TrimPrefix(card.ID, "overview.card.")]
						fixedHeight := width >= 90 && index >= 2 && index <= 5
						if render == nil || !fixedHeight && card.H < len(render(o, card.W).Lines) {
							t.Fatalf("card %s clipped its required contents", card.ID)
						}
						for _, other := range body.Cards[index+1:] {
							if layout.Overlap(card, other) {
								t.Fatalf("card frames overlap: %+v / %+v", card, other)
							}
						}
						for row := 0; row < card.H; row++ {
							cells := ansi.Strip(ansi.Cut(body.Lines[card.Y+row], card.X, card.X+card.W))
							if !strings.HasPrefix(cells, " ") || !strings.HasSuffix(cells, " ") || (row == 0 || row == card.H-1) && strings.TrimSpace(cells) != "" {
								t.Fatalf("normal card perimeter is not blank: %+v row %d / %q", card, row, cells)
							}
						}
					}
					if len(cards) != 7 {
						t.Fatalf("got %d cards, want seven", len(cards))
					}
					if width >= 90 {
						y := 0
						for first := 0; first < 6; first += 2 {
							left, right := body.Cards[first], body.Cards[first+1]
							wantHeight := max(len(renders[strings.TrimPrefix(left.ID, "overview.card.")](o, left.W).Lines),
								len(renders[strings.TrimPrefix(right.ID, "overview.card.")](o, right.W).Lines))
							if first == 2 || first == 4 {
								wantHeight = 9
							}
							if left.X != 0 || right.X != left.W+2 || width-left.W-right.W-2 != width%2 || left.W != right.W || left.H != right.H || left.H != wantHeight || left.Y != y || right.Y != y {
								t.Fatalf("paired cards lost equal dimensions or aligned edges: %+v / %+v at y=%d", left, right, y)
							}
							if y > 0 && body.Lines[y-1] != "" {
								t.Fatal("paired cards lost their full-width page gutter")
							}
							y += max(left.H, right.H) + 1
						}
						traffic := cards["overview.card.dashboard.traffic.title"]
						if traffic.X != 0 || traffic.W != width || traffic.Y != y || traffic.Y+traffic.H != len(body.Lines) {
							t.Fatalf("full-width traffic card lost its row: %+v at y=%d", traffic, y)
						}
					} else {
						y := 0
						for _, card := range body.Cards {
							if card.X != 0 || card.W != width || card.Y != y {
								t.Fatalf("compact layout lost content order or natural spacing: %+v at y=%d", card, y)
							}
							if y > 0 && body.Lines[y-1] != "" {
								t.Fatal("stacked cards lost their page gutter")
							}
							y += card.H + 1
						}
					}
					owners := maps.Clone(commonOwners)
					capacity := WebsiteCapacity(overviewInnerWidth(cards["overview.card.dashboard.website.title"].W), o.Icons)
					for _, site := range o.websites[:min(capacity, len(o.websites))] {
						owners[WebsiteDragID(site)] = "dashboard.website.title"
						owners[WebsiteActionID(site)] = "dashboard.website.title"
					}
					if capacity < len(o.websites) {
						owners["website.viewAll"] = "dashboard.website.title"
					}
					for id, owner := range owners {
						found := false
						for _, target := range body.Targets {
							if target.ID != id {
								continue
							}
							found = true
							card := cards["overview.card."+owner]
							if clipped, ok := layout.Clip(target, card.X, card.Y, card.W, card.H); !ok || clipped != target {
								t.Fatalf("action %s left its semantic card: %+v / %+v", id, target, card)
							}
							if strings.TrimSpace(ansi.Strip(ansi.Cut(body.Lines[target.Y], target.X, target.X+target.W))) == "" {
								t.Fatalf("action %s has no rendered label", id)
							}
						}
						if !found {
							t.Fatalf("missing action %s", id)
						}
					}
				})
			}
		}
	}
}

func TestOverviewMiddleRowsKeepTheirPairedHeight(t *testing.T) {
	base := View{Locale: i18n.New(i18n.Chinese), Model: Model{websites: prefs.DefaultWebsites()}, Snapshot: app.Snapshot{
		Installed: true, MixedPort: 7890, Service: service.Status{Active: true, State: "active"},
		Mode: app.ModeStatus{Desired: "rule", Actual: "rule"},
	}}
	base.Snapshot.TerminalProxy.State = "on"
	shortIP := netprobe.IPInfo{IP: "192.0.2.1", Country: "Japan", City: "Tokyo", ISP: "Example", ASN: "AS64500"}
	checkRows := func(t *testing.T, o View, width int) PageLayout {
		t.Helper()
		layout := o.Page(width)
		if len(layout.Cards) != 7 {
			t.Fatalf("got %d overview cards", len(layout.Cards))
		}
		for _, c := range layout.Cards[2:6] {
			if c.H != 9 {
				t.Errorf("width %d: %s height %d, want 9", width, c.ID, c.H)
			}
		}
		return layout
	}
	for _, width := range []int{90, 135, 180} {
		o := base
		checkRows(t, o, width)
		o.ipInfo.info = shortIP
		layout := checkRows(t, o, width)
		if hasAction(layout.Targets, "route.page") || hasAction(layout.Targets, "ip.page") {
			t.Fatal("short routing and IP details should fit on one page")
		}
	}
	t.Run("network activation keeps a single switch", func(t *testing.T) {
		o := base
		o.Snapshot.Capabilities.TUN.Supported = true
		o.Snapshot.Capabilities.SystemProxy.Supported = true
		o.Snapshot.TerminalProxy.State = "pending"
		o.Snapshot.TerminalProxy.Pending, o.Snapshot.TerminalProxy.Desired = true, true
		o.Snapshot.TerminalProxy.ActivationCommand = "source shell-hook"
		layout := checkRows(t, o, 90)
		card := layout.Cards[2]
		hit := findTarget(t, layout.Targets, "terminal.toggle")
		if hit.Y <= card.Y || hit.Y >= card.Y+card.H-1 || !hit.Switch || hasAction(layout.Targets, "terminal.activation") {
			t.Fatalf("pending activation should keep the terminal switch on its row: %+v", hit)
		}
	})
	t.Run("long route and IP details keep the traffic chart in place", func(t *testing.T) {
		for _, lang := range []string{i18n.Chinese, i18n.English} {
			o := base
			o.Locale = i18n.New(lang)
			trafficY := checkRows(t, o, 90).Cards[6].Y
			for i := range 8 {
				o.Snapshot.Groups = append(o.Snapshot.Groups, controller.Group{
					Name: fmt.Sprintf("Selected group %02d", i), Now: fmt.Sprintf("Selected group %02d", i+1), Type: "Selector",
				})
			}
			o.Snapshot.Mode.Desired = "direct"
			o.ipInfo.info = netprobe.IPInfo{IP: "2001:db8:1020:3040:5060:7080:90ab:cdef",
				Country: "United Kingdom", Region: "Northern Ireland", City: "Belfast",
				ISP: strings.Repeat("Example Network ", 5), ASN: "AS64500"}
			layout := checkRows(t, o, 90)
			if layout.Cards[6].Y != trafficY || !hasAction(layout.Targets, RouteGroupID) {
				t.Fatal("long content moved the traffic chart or hid the route group selector")
			}
			for _, action := range layout.Targets {
				if strings.HasSuffix(action.ID, ".page") {
					t.Fatalf("unexpected paging control %q", action.ID)
				}
			}
			single := o.Page(layout.Cards[3].W)
			route := single.Cards[3]
			body := ansi.Strip(strings.Join(single.Lines[route.Y:route.Y+route.H], "\n"))
			if route.H != 8 || !strings.Contains(body, "Selected group 00 ▾") || !strings.Contains(body, "… → Selected group 08") || single.Cards[5].H <= 9 {
				t.Fatalf("expected a bounded route summary and full IP details:\n%s", body)
			}
		}
	})
	t.Run("single column uses content height", func(t *testing.T) {
		o := base
		layout := o.Page(89)
		if network, sites, ip := layout.Cards[2].H, layout.Cards[4].H, layout.Cards[5].H; network != 9 || sites != 9 || ip != 5 {
			t.Fatalf("single-column heights: network %d, websites %d, waiting IP %d", network, sites, ip)
		}
		for len(o.websites) <= WebsiteCapacity(overviewInnerWidth(89), o.Icons) {
			i := len(o.websites)
			o.websites = append(o.websites, prefs.Website{Name: fmt.Sprintf("Site %d", i), URL: fmt.Sprintf("https://example.test/%d", i)})
		}
		layout = o.Page(89)
		if layout.Cards[4].H != 9 || !hasAction(layout.Targets, "website.viewAll") || hasAction(layout.Targets, WebsiteActionID(o.websites[len(o.websites)-1])) {
			t.Fatal("single-column overflow failed to show a two-row grid with View all")
		}
	})
}

func TestOverviewCoreShowsVersionDetailsOnMismatch(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			locale := i18n.New(language)
			o := View{Locale: locale, Snapshot: app.Snapshot{
				Installed: true, Version: "v1.19.33", RunningVersion: "v1.19.33",
				Service: service.Status{Active: true, State: "active", PID: 456},
				Desired: app.DesiredState{Known: true, Running: true},
			}}
			core := func() string { return ansi.Strip(strings.Join(overviewCoreCard(o, 100).Lines, "\n")) }
			if value := core(); strings.Contains(value, "v1.19.33") || strings.Contains(value, "456") || strings.Contains(value, locale.T("dashboard.kernel.desired", locale.T("dashboard.status.running"))) {
				t.Fatalf("normal core card retained diagnostic fields: %s", value)
			}
			o.Snapshot.Version = "v1.20.0"
			if value := core(); !strings.Contains(value, locale.T("dashboard.kernel.installed", "v1.20.0")) || !strings.Contains(value, locale.T("dashboard.kernel.running", "v1.19.33")) || !strings.Contains(value, locale.T("dashboard.core.restartVersion")) {
				t.Fatalf("version mismatch lost explicit installed/running distinction: %s", value)
			}
		})
	}
}

func TestOverviewNetworkMovesAddressesToDetailsAndKeepsControllerMetadataSafe(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			locale := i18n.New(language)
			o := View{Locale: locale, Snapshot: app.Snapshot{
				Installed: true, MixedPort: 17890, Controller: "http://private-user:private-password@127.0.0.1:19090/private-path?token=private-token#private-fragment",
			}}
			card := func() string { return ansi.Strip(strings.Join(overviewNetworkCard(o, 100).Lines, "\n")) }
			o.Snapshot.TerminalProxy.State = "off"
			if value := card(); strings.Contains(value, "127.0.0.1:") || !hasAction(overviewNetworkCard(o, 100).Targets, "network.configure") {
				t.Fatalf("network overview retained detail addresses or lost its settings entry: %s", value)
			}
			for _, secret := range []string{"private-user", "private-password", "private-path", "private-token", "private-fragment"} {
				if strings.Contains(card(), secret) {
					t.Fatalf("controller metadata leaked %s", secret)
				}
			}
			for _, invalid := range []int{0, -1, 65536} {
				o.Snapshot.MixedPort = invalid
				if value := card(); strings.Contains(value, "127.0.0.1:") {
					t.Fatalf("network summary exposed a default, stale or detail-only address: %s", value)
				}
			}
			o.Snapshot.Installed, o.Snapshot.MixedPort = false, 17890
			if value := card(); strings.Contains(value, "127.0.0.1:") || len(overviewNetworkCard(o, 100).Targets) != 0 {
				t.Fatal("uninstalled network card exposed stale addresses or actions")
			}
		})
	}
}

func TestOverviewNetworkSummarizesHostTUNWithOneStatus(t *testing.T) {
	on, off := true, false
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, tc := range []struct {
			name, service, label            string
			policy                          bool
			actual                          *bool
			apiError, serviceError, pending bool
		}{
			{name: "confirmed on", service: "active", label: "dashboard.network.on", policy: true, actual: &on},
			{name: "confirmed off", service: "active", label: "dashboard.network.off", actual: &off},
			{name: "enable not applied", service: "active", label: "tun.notApplied", policy: true, actual: &off},
			{name: "disable not applied", service: "active", label: "tun.notApplied", actual: &on},
			{name: "no observation", service: "active", label: "dashboard.status.unknown", policy: true},
			{name: "version unavailable", service: "active", label: "dashboard.network.on", policy: true, actual: &on, apiError: true},
			{name: "proxies unavailable", service: "active", label: "dashboard.network.off", actual: &off, apiError: true},
			{name: "unrelated API error with drift", service: "active", label: "tun.notApplied", policy: true, actual: &off, apiError: true},
			{name: "all API requests failed", service: "active", label: "dashboard.status.unknown", policy: true, apiError: true},
			{name: "service error", service: "active", label: "dashboard.status.unknown", policy: true, actual: &on, serviceError: true},
			{name: "start will enable", service: "inactive", label: "tun.onNextStart", policy: true},
			{name: "stopped and off", service: "inactive", label: "dashboard.network.off"},
			{name: "applying with drift", service: "active", label: "dashboard.network.updating", policy: true, actual: &off, pending: true},
			{name: "applying without observation", service: "active", label: "dashboard.network.updating", policy: true, pending: true},
		} {
			t.Run(language+"/"+tc.name, func(t *testing.T) {
				o := View{Locale: i18n.New(language), Snapshot: hostTUNSnapshot()}
				o.Snapshot.Service = service.Status{Active: tc.service == "active", State: tc.service}
				o.Snapshot.TUN, o.Snapshot.TUNActual = tc.policy, tc.actual
				if tc.apiError {
					o.Snapshot.APIError = "Controller unavailable"
				}
				if tc.serviceError {
					o.Snapshot.ServiceError = "Manager unavailable"
				}
				if tc.pending {
					o.PendingOperation = "tun"
				}

				card := overviewNetworkCard(o, 100)
				y := findAuxiliaryLine(card.Lines, o.network().TUNLabel())
				if y < 0 {
					t.Fatal("missing TUN row")
				}
				control, _ := o.Switch("tun.toggle")
				track := widget.Switch{On: tc.policy, Disabled: !control.Enabled(), Pending: control.Pending}
				slider := strings.TrimRight(ansi.Strip(track.View(o.switchOptions("tun.toggle", ""))), " ")
				line := strings.TrimRight(ansi.Strip(card.Lines[y]), " ")
				if !strings.HasSuffix(line, slider) {
					t.Fatalf("expected a TUN switch on every row: %q", line)
				}
				prefix := strings.TrimSpace(strings.TrimSuffix(line, slider))
				statusShown := strings.Contains(prefix, o.Locale.T(tc.label))
				if !strings.Contains(prefix, o.network().TUNLabel()) || statusShown != tc.pending {
					t.Fatalf("network row leaked the state text %q: %q", o.Locale.T(tc.label), prefix)
				}

				if tc.label == "tun.notApplied" {
					if _, ok := control.Intent(); ok || hasAction(card.Targets, "tun.toggle") || hasAction(card.Targets, "tun.details") {
						t.Fatal("drift must leave the switch unavailable until reviewed in settings")
					}
				} else if !tc.pending && !tc.serviceError {
					intent, ok := control.Intent()
					if !ok || intent == tc.policy || !hasAction(card.Targets, "tun.toggle") {
						t.Fatalf("cannot reverse saved TUN policy %t through its switch", tc.policy)
					}
				}
			})
		}
	}
}

func TestOverviewModeUsesActualModeAndDoesNotExposeStaleNodeSelection(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, state := range []struct {
			name, desired, actual, serviceError, apiError, modeError, want string
			missingGlobal, noGroups, unsupported, stopped, unreadable      bool
		}{
			{name: "rule", desired: "rule", actual: "rule", want: "proxy-node"},
			{name: "global ignores stale group selection", desired: "global", actual: "global", want: "global-node"},
			{name: "saved direct does not hide actual rule", desired: "direct", actual: "rule", want: "proxy-node"},
			{name: "actual direct hides old node", desired: "rule", actual: "direct"},
			{name: "missing global does not use rule proxy", desired: "global", actual: "global", missingGlobal: true},
			{name: "global with empty group list", desired: "global", actual: "global", noGroups: true},
			{name: "unknown mode", desired: "rule"},
			{name: "service unavailable", desired: "rule", actual: "rule", serviceError: "fixture service unavailable"},
			{name: "API unavailable", desired: "rule", actual: "rule", apiError: "fixture API unavailable"},
			{name: "mode unavailable", desired: "rule", actual: "rule", modeError: "fixture mode unavailable"},
			{name: "stopped service with stale groups", desired: "rule", actual: "rule", stopped: true},
			{name: "unreadable snapshot with stale groups", desired: "rule", actual: "rule", unreadable: true},
			{name: "readable mode with unavailable runtime controls", desired: "rule", actual: "rule", unsupported: true, want: "proxy-node"},
		} {
			t.Run(language+"/"+state.name, func(t *testing.T) {
				o := View{Locale: i18n.New(language), SelectedGroup: "PROXY", StateUnavailable: state.unreadable, Snapshot: app.Snapshot{
					Installed: true, Service: service.Status{Active: !state.stopped},
					Mode:         app.ModeStatus{Desired: state.desired, Actual: state.actual, Running: true, Error: state.modeError},
					ServiceError: state.serviceError, APIError: state.apiError,
					Groups:       []controller.Group{{Name: "PROXY", Type: "Selector", Now: "proxy-node"}, {Name: "GLOBAL", Type: "Selector", Now: "global-node"}},
					Capabilities: app.Capabilities{Scope: "user", Runtime: app.Capability{Supported: !state.unsupported}},
				}}
				if state.missingGlobal {
					o.Snapshot.Groups = o.Snapshot.Groups[:1]
				} else if state.noGroups {
					o.Snapshot.Groups = nil
				}
				block := overviewModeCard(o, 72)
				plain := ansi.Strip(strings.Join(block.Lines, "\n"))
				for _, node := range []string{"proxy-node", "global-node"} {
					if strings.Contains(plain, node) != (node == state.want) {
						t.Fatalf("mode card exposed or hid an unrelated node %q:\n%s", node, plain)
					}
				}
				if state.actual == "direct" && (!strings.Contains(plain, o.Locale.T("dashboard.overview.modeDirect")) || hasAction(block.Targets, RouteGroupID)) {
					t.Fatal("confirmed Direct should explain that traffic connects directly and hide group selection")
				}
				if state.noGroups && !strings.Contains(plain, o.Locale.T("dashboard.groups.empty")) {
					t.Fatal("empty global directory should show the no-groups message")
				}
				if (state.missingGlobal || state.unreadable) && !strings.Contains(plain, o.Locale.T("dashboard.overview.selectionUnavailable")) {
					t.Fatal("missing group selection should be reported as unavailable")
				}
				if state.unsupported && hasAction(block.Targets, "mode.global") {
					t.Fatal("control availability was confused with a valid observed mode")
				}
			})
		}
	}
}

func TestBusyOverviewHidesHeadingLinks(t *testing.T) {
	o := compactOverviewFixture()
	o.Busy = true
	for i, id := range []string{"core.manage", "card.profiles", "network.configure", "card.proxies"} {
		o.Focus, o.Hover = id, id
		card := o.renderCard(i, 64)
		if hasAction(card.Targets, id) || strings.ContainsAny(ansi.Strip(card.Lines[1]), "›❯") {
			t.Fatalf("busy card retained %s: %s", id, ansi.Strip(card.Lines[1]))
		}
	}
}
