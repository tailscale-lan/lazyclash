package tui

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type proxyNodeDelayFixture struct {
	*proxiesPTYBackend
	calls   []struct{ group, node string }
	release chan struct{}
}

func (b *proxyNodeDelayFixture) NewProxyDelaySession(ctx context.Context) *app.ProxyDelayScheduler {
	b.release = make(chan struct{})
	return app.NewProxyDelayScheduler(ctx, func(ctx context.Context, target app.ProxyDelayTarget) (controller.ProxyDelay, error) {
		select {
		case <-ctx.Done():
			return controller.ProxyDelay{}, ctx.Err()
		case <-b.release:
		}
		b.mu.Lock()
		b.calls = append(b.calls, struct{ group, node string }{target.Group, target.Name})
		b.mu.Unlock()
		return controller.ProxyDelay{State: "success", Delay: 57, Time: time.Now(), URL: controller.DefaultProxyDelayURL}, nil
	})
}

func completeProxyNodeFixture(t *testing.T, m *Model, backend *proxyNodeDelayFixture) {
	t.Helper()
	close(backend.release)
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	session := m.proxies.Latency.Session
	for len(m.proxies.Latency.Runs) > 0 {
		select {
		case <-session.Wake():
			next, _ := update(*m, proxies.DelayWake{Session: session, Wait: m.proxies.Latency.Wait})
			*m = next
		case <-timer.C:
			t.Fatal("node measurement did not publish its completion")
		}
	}
}

func proxyNodeTestResult(t *testing.T, m *Model, group, node string, delay int) app.ProxyDelayRunUpdate {
	t.Helper()
	target := proxyTestTarget(t, m, group, node)
	id := m.proxies.Latency.Interactive[target.Key()]
	if id == 0 {
		t.Fatalf("no pending single-node test for %s/%s", group, node)
	}
	event := proxyTestResult(t, m, group, node, id, delay)
	event.Total, event.Completed, event.Done = 1, 1, true
	return event
}

func TestProxiesNodeTestShortcutUsesFocusedCard(t *testing.T) {
	for _, tc := range []struct{ focus, node string }{
		{"node.0.1", "HK 01"},
		{"proxies.delay.0.1", "HK 01"},
		{"node.0.0", "AUTO"},
	} {
		t.Run(tc.focus, func(t *testing.T) {
			m, original := proxiesModel(t, 160, 50)
			backend := &proxyNodeDelayFixture{proxiesPTYBackend: original}
			m.backend = backend
			m.focus = tc.focus
			selected := m.snapshot.Groups[0].Now
			m, cmd := update(m, key("t"))
			defer m.proxies.StopTests()
			if cmd == nil || m.proxyFrame().GroupTesting("PROXY") || len(m.proxies.Latency.Interactive) != 1 || m.proxyFrame().NodeTestState("PROXY", tc.node) == "" {
				t.Fatal("t did not start exactly one measurement for the focused node")
			}
			completeProxyNodeFixture(t, &m, backend)
			if len(backend.calls) != 1 || backend.calls[0].group != "PROXY" || backend.calls[0].node != tc.node ||
				backend.selections != 0 || m.snapshot.Groups[0].Now != selected || m.focus != tc.focus {
				t.Fatalf("t did not preserve focus and selection: calls=%+v selections=%d selected=%s focus=%s", backend.calls, backend.selections, m.snapshot.Groups[0].Now, m.focus)
			}
		})
	}
}

func TestProxiesNodeTestShortcutWithoutTestableFocusDoesNothing(t *testing.T) {
	m, _ := proxiesModel(t, 160, 50)
	for _, focus := range []string{"group.0", fmt.Sprintf("node.0.%d", slices.Index(m.snapshot.Groups[0].All, "REJECT"))} {
		m.focus = focus
		var cmd tea.Cmd
		m, cmd = update(m, key("t"))
		if cmd != nil || len(m.proxies.Latency.Runs) != 0 {
			t.Fatalf("t started a test at focus %s", focus)
		}
	}
}

func TestProxiesNodeDelayClickTestsOnlyItsNodeWithoutSelecting(t *testing.T) {
	for _, tc := range []struct{ group, node string }{{"PROXY", "HK 01"}, {"AUTO", "HK 01"}, {"PROXY", "DIRECT"}} {
		group, node := tc.group, tc.node
		t.Run(group+"/"+node, func(t *testing.T) {
			m, original := proxiesModel(t, 160, 50)
			backend := &proxyNodeDelayFixture{proxiesPTYBackend: original}
			m.backend = backend
			setProxyTestGroup(&m, group)
			gi, selected, _ := m.proxyFrame().Group(group)
			ni := slices.Index(selected.All, node)
			m.focus = fmt.Sprintf("group.%d", gi)
			moveProxyFrame(&m, func(frame *proxies.Frame) { frame.Sort("delay") })
			beforeOrder := m.proxyFrame().Members(selected)
			m.layout()
			beforeExpansion := maps.Clone(m.proxies.Expanded)
			id := fmt.Sprintf("proxies.delay.%d.%d", gi, ni)
			if !hasAction(m.contentTargets(), id) {
				t.Fatalf("keyboard navigation omits delay action %s for %s", id, node)
			}
			m, cmd := clickTarget(t, m, id)
			if cmd == nil || m.busy || m.proxyFrame().GroupTesting(group) || m.proxies.PendingNode != "" || backend.selections != 0 || m.focus != id || !reflect.DeepEqual(m.proxies.Expanded, beforeExpansion) {
				t.Fatalf("delay click selected a node or changed the group: focus=%s pending=%s expanded=%+v", m.focus, m.proxies.PendingNode, m.proxies.Expanded)
			}
			defer m.proxies.StopTests()
			if len(m.proxies.Latency.Interactive) != 1 || m.proxyFrame().NodeTestState(group, node) == "" {
				t.Fatal("delay click did not start exactly one node measurement")
			}
			completeProxyNodeFixture(t, &m, backend)
			if len(backend.calls) != 1 || backend.calls[0].group != group || backend.calls[0].node != node || backend.selections != 0 {
				t.Fatalf("delay click called another backend operation: calls=%+v selections=%d", backend.calls, backend.selections)
			}
			if result := m.proxyFrame().Delay(group, node).Result; result.State != "success" || result.Delay != 57 || m.proxyFrame().NodeTestState(group, node) != "" {
				t.Fatalf("single-node completion did not update its result: %+v", result)
			}
			_, observed, _ := m.proxyFrame().Group(group)
			if observed.Now != selected.Now || m.focus != id || !reflect.DeepEqual(m.proxyFrame().Members(observed), beforeOrder) || !reflect.DeepEqual(m.proxies.Expanded, beforeExpansion) {
				t.Fatalf("single-node completion moved the selection, order or location: group=%+v focus=%s", observed, m.focus)
			}
		})
	}
}

func TestProxiesNodeDelayRightAlignsValuesAndFollowsTheirWidth(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, state := range []string{"untested", "success", "timeout", "failed", "testing", "queued"} {
			t.Run(language+"/"+state, func(t *testing.T) {
				m, _ := proxiesModel(t, 160, 40)
				m.locale = i18n.New(language)
				proxy := m.snapshot.Proxies["HK 01"]
				proxy.DelayByURL = nil
				m.snapshot.Proxies["HK 01"] = proxy
				expected := widget.IconTest
				switch state {
				case "success", "timeout", "failed":
					setProxyTestMeasurement(t, &m, "PROXY", "HK 01", controller.ProxyDelay{State: state, Delay: 57})
					if state == "success" {
						expected = "57"
					} else if state == "timeout" {
						expected = m.tr("proxies.timeout")
					} else {
						expected = m.tr("proxies.test_failed")
					}
				case "testing":
					setProxyTestPending(t, &m, "PROXY", "HK 01", app.ProxyDelayRunning)
					expected = m.probeSpinner.View()
				case "queued":
					setProxyTestPending(t, &m, "PROXY", "HK 01", app.ProxyDelayQueued)
					expected = proxies.IconDelayQueued
				}
				defer m.proxies.StopTests()
				for _, width := range []int{14, 29, 50, 72} {
					card := m.proxyFrame().Node(0, 1, width)
					var action layout.Region
					for _, hit := range card.Targets {
						if hit.ID == "proxies.delay.0.1" {
							action = hit
						}
					}
					label := layout.Crop(expected, (width-4)/2)
					wantX := width - 2 - ansi.StringWidth(label)
					if action.Y != 0 || action.H != 2 || action.X != min(wantX, width-5) || action.X+action.W != width {
						t.Fatalf("delay action does not match its label at width %d: label=%q action=%+v", width, label, action)
					}
					if state == "untested" && action.Tooltip.MessageKey != "proxies.untested" {
						t.Fatalf("untested action lost its explanation: %+v", action)
					}
					line := ansi.Strip(card.Lines[1])
					if got := ansi.Cut(line, wantX, width); got != label+"  " || ansi.StringWidth(line) != width {
						t.Fatalf("delay lost its position at width %d: got %q, label=%q", width, got, label)
					}
					if got := ansi.Cut(line, wantX-1, wantX); got != " " {
						t.Fatalf("delay touches the name at width %d: %q", width, line)
					}
				}
			})
		}
	}
}

func TestProxyReferenceActionsKeepEqualCardInsets(t *testing.T) {
	m, _ := proxiesModel(t, 160, 45)
	for _, ms := range []int{0, 7, 237, 2746} {
		if ms > 0 {
			setProxyTestMeasurement(t, &m, "PROXY", "AUTO", controller.ProxyDelay{State: "success", Delay: ms})
		}
		for _, icons := range []widget.Icons{widget.BasicIcons, widget.NerdIcons} {
			frame := m.proxyFrame()
			frame.Icons = icons
			card := frame.Node(0, 0, 38)
			label := icons.Glyph(widget.IconTest)
			if ms > 0 {
				label = fmt.Sprint(ms)
			}
			name, meta := ansi.Strip(card.Lines[1]), ansi.Strip(card.Lines[2])
			if !strings.HasPrefix(name, "▌ AUTO") || !strings.HasSuffix(name, " "+label+"  ") ||
				!strings.HasSuffix(meta, " "+icons.Glyph(proxies.IconEnterGroup)+"  ") {
				t.Fatalf("unequal insets for %q: %q / %q", label, name, meta)
			}
		}
	}
}

func TestProxiesNodeDelayTimeoutDoesNotUnderlineOnHoverOrFocus(t *testing.T) {
	underline := regexp.MustCompile("\x1b\\[4(?:;4)*m")
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, state := range []string{"success", "timeout", "failed"} {
			for _, interaction := range []string{"none", "hover", "focus"} {
				t.Run(language+"/"+state+"/"+interaction, func(t *testing.T) {
					m, _ := proxiesModel(t, 160, 40)
					m.locale = i18n.New(language)
					setProxyTestMeasurement(t, &m, "PROXY", "HK 01", controller.ProxyDelay{State: state, Delay: 355})
					if interaction == "hover" {
						m.hover = "proxies.delay.0.1"
					} else if interaction == "focus" {
						m.focus = "proxies.delay.0.1"
					}
					for _, width := range []int{18, 36, 50} {
						card := m.proxyFrame().Node(0, 1, width)
						wantUnderline := false
						if got := underline.MatchString(card.Lines[1]); got != wantUnderline {
							t.Fatalf("delay underline changed incorrectly: width=%d state=%s interaction=%s underline=%t line=%q", width, state, interaction, got, card.Lines[1])
						}
					}
					label, color, _ := m.proxyFrame().DelayLabel("PROXY", "HK 01")
					if state == "timeout" && (label != m.tr("proxies.timeout") || color != theme.Error) {
						t.Fatalf("timeout text or color changed: label=%q color=%s", label, color)
					}
				})
			}
		}
	}
}

func TestProxiesNodeDisabledDelayAreaIsInert(t *testing.T) {
	for _, state := range []string{"reject", "unsupported", "busy", "quitting", "unavailable"} {
		t.Run(state, func(t *testing.T) {
			m, backend := proxiesModel(t, 160, 40)
			ni := 1
			switch state {
			case "reject":
				ni = slices.Index(m.snapshot.Groups[0].All, "REJECT")
			case "unsupported":
				m.backend = backend.fakeBackend
			case "busy":
				m.busy = true
			case "quitting":
				m.quitting = true
			case "unavailable":
				m.snapshot.Service.Active = false
			}
			const width = 50
			card := m.proxyFrame().Node(0, ni, width)
			label, _, _ := m.proxyFrame().DelayLabel("PROXY", m.snapshot.Groups[0].All[ni])
			if state == "reject" {
				label = "—"
			}
			labelX := min(width-5, width-2-ansi.StringWidth(label))
			title := card.Targets[0].Anchor().Y
			for x := labelX - 1; x < width; x++ {
				hitID := ""
				for _, hit := range card.Targets {
					if hit.Y <= title && hit.Y+hit.H > title && hit.X <= x && hit.X+hit.W > x {
						hitID = hit.ID
					}
				}
				want := ""
				if x < labelX {
					want = fmt.Sprintf("node.0.%d", ni)
				}
				if hitID != want {
					t.Fatalf("disabled delay cell %d routed to %q, want %q", x, hitID, want)
				}
			}
			if cmd := commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestNode("PROXY", m.snapshot.Groups[0].All[ni]) }); cmd != nil || len(m.proxies.Latency.Runs) != 0 {
				t.Fatal("disabled delay slot started a measurement")
			}
		})
	}
}

func TestProxiesNodeDelayRepeatedClicksReusePendingRequest(t *testing.T) {
	m, original := proxiesModel(t, 160, 40)
	backend := &proxyNodeDelayFixture{proxiesPTYBackend: original}
	m.backend = backend
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestNode("PROXY", "HK 01") })
	first := proxyNodeTestResult(t, &m, "PROXY", "HK 01", 57)
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestNode("PROXY", "HK 01") })
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestNode("AUTO", "HK 01") })
	if len(m.proxies.Latency.Interactive) != 1 || proxyNodeTestResult(t, &m, "PROXY", "HK 01", 57).ID != first.ID {
		t.Fatal("repeated clicks duplicated or replaced the pending request")
	}
	completeProxyNodeFixture(t, &m, backend)
	if len(backend.calls) != 1 || m.proxyFrame().Delay("AUTO", "HK 01").Result.Delay != 57 {
		t.Fatal("the measured leaf did not update both groups")
	}
	backend.release = make(chan struct{})
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestNode("PROXY", "HK 01") })
	second := proxyNodeTestResult(t, &m, "PROXY", "HK 01", 89)
	if second.ID <= first.ID {
		t.Fatal("a completed node could not start a new measurement")
	}
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{first}) })
	if m.proxyFrame().NodeTestState("PROXY", "HK 01") == "" || m.proxyFrame().Delay("PROXY", "HK 01").Result.Delay != 57 {
		t.Fatal("the previous request completed or overwrote the newer one")
	}
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{second}) })
	if m.proxyFrame().NodeTestState("PROXY", "HK 01") != "" || m.proxyFrame().Delay("PROXY", "HK 01").Result.Delay != 89 {
		t.Fatal("the newest request did not publish its measurement")
	}
}

func TestProxiesNodeDelayGroupCancelPreservesIndependentInterest(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestNode("AUTO", "HK 02") })
	defer m.proxies.StopTests()
	m.focus = "group.0"
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestGroup() })
	if m.proxyFrame().NodeTestState("PROXY", "HK 02") == "" || !m.proxyFrame().GroupTesting("PROXY") {
		t.Fatal("the groups did not display their shared node's request")
	}
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestGroup() })
	if m.proxyFrame().GroupTesting("PROXY") || m.proxyFrame().NodeTestState("AUTO", "HK 02") == "" {
		t.Fatal("canceling the group also canceled an independent node test")
	}
	other := proxyNodeTestResult(t, &m, "AUTO", "HK 02", 57)
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{other}) })
	if m.proxyFrame().Delay("PROXY", "HK 02").Result.Delay != 57 {
		t.Fatal("the independent request did not update the shared node")
	}
}

func TestProxiesNodeDelayChangedGroupPathStartsFreshSingleRequest(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestGroup() })
	defer m.proxies.StopTests()
	obsolete := proxyTestResult(t, &m, "PROXY", "AUTO", m.proxies.Latency.Groups["PROXY"].ID, 777)
	m.snapshot.Groups[1].Now = "HK 01"
	prepareProxyTestDirectory(&m)
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestNode("PROXY", "AUTO") })
	current := proxyNodeTestResult(t, &m, "PROXY", "AUTO", 57)
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd {
		return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{current, obsolete})
	})
	if label, _, _ := m.proxyFrame().DelayLabel("PROXY", "AUTO"); label != "57" {
		t.Fatalf("an old group result replaced the new path's measurement: %q", label)
	}
}

func TestProxiesNodeDelayLateResultsCannotSurviveInvalidation(t *testing.T) {
	for _, change := range []string{"source", "mode", "path", "member", "page", "quit"} {
		t.Run(change, func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 40)
			commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestNode("PROXY", "AUTO") })
			late := proxyNodeTestResult(t, &m, "PROXY", "AUTO", 777)
			switch change {
			case "source":
				m.snapshot.Generation += "-new"
			case "mode":
				m.snapshot.Mode.Actual = "global"
			case "path":
				m.snapshot.Groups[1].Now = "HK 01"
			case "member":
				m.snapshot.Groups[0].All = m.snapshot.Groups[0].All[1:]
			case "page":
				m.page = "overview"
			case "quit":
				m.quitting = true
			}
			prepareProxyTestDirectory(&m)
			commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{late}) })
			if m.proxyFrame().Delay("PROXY", "AUTO").Result.Delay == 777 || m.proxyFrame().NodeTestState("PROXY", "AUTO") != "" {
				t.Fatalf("%s change accepted an obsolete node measurement", change)
			}
		})
	}
}

func TestProxiesDelaySurvivesNodeSelectionUntilObservedRouteChanges(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	m.focus = "group.2"
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestGroup() })
	defer m.proxies.StopTests()
	direct := m.proxyFrame().NodeTestState("ChatGPT", "JP 01")
	if direct == "" || !m.proxyFrame().GroupTesting("ChatGPT") {
		t.Fatal("fixture did not start a group test")
	}
	proxy := m.snapshot.Groups[0]
	if m.selectProxyMember(proxy, "HK 01") == nil || !m.busy {
		t.Fatal("node selection was blocked by latency work")
	}
	m.syncProxies()
	if m.proxyFrame().NodeTestState("ChatGPT", "JP 01") == "" || !m.proxyFrame().GroupTesting("ChatGPT") {
		t.Fatal("selection canceled unrelated measurements")
	}
	m.snapshot.Groups[0].Now = "HK 01"
	prepareProxyTestDirectory(&m)
	if m.proxyFrame().NodeTestState("ChatGPT", "PROXY") != "" || m.proxyFrame().NodeTestState("ChatGPT", "JP 01") == "" {
		t.Fatal("new selection did not invalidate exactly the old reference path")
	}
}

func TestProxiesDelayReleasesWakeWaiterAfterLeavingPage(t *testing.T) {
	m, original := proxiesModel(t, 160, 40)
	backend := &proxyNodeDelayFixture{proxiesPTYBackend: original}
	m.backend = backend
	cmd := commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestNode("PROXY", "HK 01") })
	if cmd == nil {
		t.Fatal("starting a probe did not schedule its waiter")
	}
	defer m.proxies.CloseTests()
	oldWait := m.proxies.Latency.Wait

	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	m.navigate("connections")
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("the waiter stayed blocked after leaving the page")
	}
	m.navigate("proxies")
	if commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestNode("PROXY", "HK 02") }) == nil {
		t.Fatal("returning to the page did not start a new waiter")
	}
	current := m.proxies.Latency.Wait
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd {
		return frame.AcceptDelay(proxies.DelayWake{Session: m.proxies.Latency.Session, Wait: oldWait})
	})
	if m.proxies.Latency.Wait != current {
		t.Fatal("an earlier wake replaced the new waiter")
	}
}

func TestProxiesDelayReportsCompletedResultsCoalescedWithCancel(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	m.snapshot.Groups[0].All = []string{"HK 01", "HK 02"}
	prepareProxyTestDirectory(&m)
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestGroup() })
	defer m.proxies.StopTests()
	group := m.proxies.Latency.Groups["PROXY"]
	completed := proxyTestResult(t, &m, "PROXY", "HK 01", group.ID, 57)
	retired := proxyTestResult(t, &m, "PROXY", "HK 02", group.ID, 0)
	retired.Targets[0].State = app.ProxyDelayCancelled
	completed.Total, completed.Completed = 2, 2
	completed.Done, completed.Cancelled = true, true
	completed.Targets = append(completed.Targets, retired.Targets...)
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd {
		return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{completed})
	})

	group = m.proxies.Latency.Groups["PROXY"]
	if !group.Canceled || group.Completed != 1 || m.proxyFrame().Delay("PROXY", "HK 01").Result.Delay != 57 {
		t.Fatalf("cancellation lost the coalesced completion: group=%+v", group)
	}
}

func TestProxiesDelayRefreshesDirectoryWhenWorkerRejectsObsoleteTarget(t *testing.T) {
	for _, busy := range []bool{false, true} {
		t.Run(fmt.Sprintf("foreground=%t", busy), func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 40)
			commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestNode("PROXY", "AUTO") })
			defer m.proxies.StopTests()
			m.busy = busy

			rejected := proxyNodeTestResult(t, &m, "PROXY", "AUTO", 0)
			rejected.Targets[0].State = app.ProxyDelayCancelled
			rejected.Targets[0].Err = fmt.Errorf("the prepared proxy target is obsolete")

			cmd := commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd {
				return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{rejected})
			})
			if busy {
				if cmd != nil || m.statusCancel != nil || !m.runtime.refreshNeeded {
					t.Fatal("foreground work did not defer the directory refresh")
				}
				m.busy = false
				cmd = m.syncRuntime()
			}
			if cmd == nil || m.statusCancel == nil || m.proxyFrame().NodeTestState("PROXY", "AUTO") != "" {
				t.Fatal("obsolete route was not cleared and scheduled for refresh")
			}
			defer m.stopCoreStatus()
			if len(m.notification.Items) != 0 {
				t.Fatal("obsolete route was reported as a probe failure")
			}
		})
	}
}

func TestProxiesDelayRequestErrorHasLocalizedLabel(t *testing.T) {
	for language, want := range map[string]string{i18n.English: "Request failed", i18n.Chinese: "请求失败"} {
		t.Run(language, func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 40)
			m.locale = i18n.New(language)
			commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestNode("PROXY", "HK 01") })
			defer m.proxies.StopTests()
			rejected := proxyNodeTestResult(t, &m, "PROXY", "HK 01", 0)
			rejected.Targets[0].State = app.ProxyDelayError
			commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd {
				return frame.ApplyDelayUpdates([]app.ProxyDelayRunUpdate{rejected})
			})
			label, _, _ := m.proxyFrame().DelayLabel("PROXY", "HK 01")
			if label != want {
				t.Fatalf("expected %q, got %q", want, label)
			}
		})
	}
}

func TestObservedHotReloadSuspendsProxyDelayUntilDirectoryRefresh(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	m.snapshot.Generation = "observed-one"
	prepareProxyTestDirectory(&m)
	commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestGroup() })
	defer m.proxies.StopTests()
	next := m.snapshot
	at := time.Now()
	event := app.RuntimeEvent{Source: app.RuntimeStatus, Instance: 1, ObservedAt: at,
		Snapshot: app.RuntimeSnapshot{State: "ready", Service: m.snapshot.Service,
			Generation: "observed-two", RunningVersion: m.snapshot.RunningVersion}}
	if !m.acceptRuntimeEvent(event) {
		t.Fatal("same-process hot reload did not request a new directory")
	}
	m.syncProxies()
	if m.proxyFrame().GroupTesting("PROXY") || m.proxyFrame().Testable("PROXY", "HK 01") || commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestGroup() }) != nil {
		t.Fatal("hot reload reused a directory from the previous generation")
	}
	next.Generation = "observed-two"
	next.ServiceObservedAt = at
	m.adoptSnapshot(next)
	m.syncProxies()
	if !m.proxyFrame().Testable("PROXY", "HK 01") {
		t.Fatal("fresh directory did not restore latency actions")
	}
}

func TestProxiesPartialDelayDirectoryRetriesInPlace(t *testing.T) {
	for _, input := range []string{"keyboard", "mouse"} {
		t.Run(input, func(t *testing.T) {
			m, backend := proxiesModel(t, 40, 16)
			m.locale = i18n.New(i18n.Chinese)
			setProxyTestMeasurement(t, &m, "PROXY", "HK 01", controller.ProxyDelay{State: "success", Delay: 57})
			if commandProxyFrame(&m, func(frame *proxies.Frame) tea.Cmd { return frame.TestNode("PROXY", "HK 02") }) == nil {
				t.Fatal("fixture did not start a probe under the complete directory")
			}
			partial := m.snapshot
			partial.ProxyMembersDiagnostic = fmt.Errorf("fixture provider metadata unavailable")
			partial.ProxyMembers = nil
			m.adoptSnapshot(partial)
			m.syncProxies()
			m.focus = "content"
			m.layout()

			hit := findTarget(t, m, "proxies.retry")
			screen := ansi.Strip(m.screen)
			if !strings.Contains(screen, m.tr("proxies.delay_members_unavailable")) ||
				!strings.Contains(screen, "fixture provider") || !hasAction(m.contentTargets(), "node.0.1") ||
				hasAction(m.contentTargets(), "proxies.test.0") || m.proxyFrame().Delay("PROXY", "HK 01").Result.State != "" ||
				len(m.proxies.Latency.Samples) != 1 || len(m.proxies.Latency.Runs) != 0 {
				t.Fatalf("partial directory did not preserve browsing and hide unverified data: %s", screen)
			}
			var cmd tea.Cmd
			if input == "mouse" {
				m, cmd = click(m, hit)
			} else {
				for range len(m.focusTargets()) {
					m, _ = update(m, special(tea.KeyTab))
					if m.focus == hit.ID {
						break
					}
				}
				if m.focus != hit.ID || !strings.Contains(m.proxyFrame().Hints().String(), m.tr("empty.retry")) {
					t.Fatal("failed to focus the directory retry")
				}
				m, cmd = update(m, special(tea.KeyEnter))
			}
			if !m.busy || hasAction(m.contentTargets(), hit.ID) {
				t.Fatal("retry did not start or remained available while reading")
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if m.page != "proxies" || m.busy || hasAction(m.contentTargets(), hit.ID) ||
				!hasAction(m.contentTargets(), "proxies.test.0") || m.proxyFrame().Delay("PROXY", "HK 01").Result.Delay != 57 ||
				!m.proxyFrame().ExpandedGroup("PROXY") || backend.selections != 0 {
				t.Fatal("same-target recovery did not restore the last result and browsing state")
			}
		})
	}
}

func TestProxiesPartialDelayDirectoryStillAllowsNodeSelection(t *testing.T) {
	m, backend := proxiesModel(t, 160, 40)
	m.snapshot.ProxyMembersDiagnostic = fmt.Errorf("fixture provider metadata unavailable")
	prepareProxyTestDirectory(&m)
	m.layout()
	m, cmd := clickTarget(t, m, "node.0.1")
	if !m.busy || m.proxies.PendingNode != "HK 01" {
		t.Fatal("a latency directory error blocked selector activation")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if backend.selections != 1 || m.snapshot.Groups[0].Now != "HK 01" {
		t.Fatal("selector activation did not reach the controller")
	}
}

func TestProxiesPartialDelayDirectoryDoesNotRetainReplacedTargetsOnRecovery(t *testing.T) {
	for _, change := range []string{"replacement", "empty"} {
		t.Run(change, func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 40)
			const group, node = "PROXY", "HK 01"
			proxy := m.snapshot.Proxies[node]
			proxy.ID = "first-object"
			m.snapshot.ProxyMembers = controller.ProxyMembers{
				group: {node: {Provider: "source", Proxy: proxy}},
			}
			prepareProxyTestDirectory(&m)
			setProxyTestMeasurement(t, &m, group, node, controller.ProxyDelay{State: "success", Delay: 57})
			next := m.snapshot
			partial := m.snapshot
			partial.ProxyMembersDiagnostic = fmt.Errorf("fixture provider metadata unavailable")
			partial.ProxyMembers = nil
			m.adoptSnapshot(partial)
			m.syncProxies()
			if len(m.proxies.Latency.Samples) != 1 || m.proxyFrame().Testable(group, node) {
				t.Fatal("incomplete snapshot pruned the sample or enabled an unverified target")
			}
			switch change {
			case "replacement":
				proxy.ID = "second-object"
				next.ProxyMembers = controller.ProxyMembers{
					group: {node: {Provider: "source", Proxy: proxy}},
				}
			case "empty":
				next.Groups, next.Proxies, next.ProxyMembers = nil, nil, nil
			}
			m.adoptSnapshot(next)
			m.syncProxies()
			if !m.proxies.Latency.Directory.Complete() || len(m.proxies.Latency.Samples) != 0 ||
				m.proxyFrame().Delay(group, node).Result.Delay == 57 || m.proxyFrame().Testable(group, node) != (change == "replacement") {
				t.Fatal("authoritative directory reused an absent or replaced adapter's measurement")
			}
		})
	}
}

func TestProxiesPartialDelayRetryOnlyAppearsWithBrowsableGroups(t *testing.T) {
	for _, tc := range []struct {
		mode                 string
		hasGroups, wantRetry bool
	}{
		{"rule", true, true},
		{"global", true, true},
		{"direct", true, false},
		{"", true, false},
		{"rule", false, false},
	} {
		t.Run(fmt.Sprintf("%s/groups=%t", tc.mode, tc.hasGroups), func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 40)
			m.snapshot.Mode.Actual = tc.mode
			m.snapshot.ProxyMembersDiagnostic = fmt.Errorf("fixture metadata error")
			if !tc.hasGroups {
				m.snapshot.Groups = nil
			}
			prepareProxyTestDirectory(&m)
			_, hits := bodyText(m.proxyBlock(95))
			if hasAction(hits, "proxies.retry") != tc.wantRetry {
				t.Fatalf("unexpected retry availability: %v", tc.wantRetry)
			}
		})
	}
}

func TestProxiesNodeDelayFocusFollowsNodeIdentityAndOwnsItsCard(t *testing.T) {
	m, _ := proxiesModel(t, 160, 50)
	m.focus = "proxies.delay.0.1"
	m.layout()
	card := m.proxyFrame().Node(0, 1, 50)
	if !strings.HasPrefix(ansi.Strip(card.Lines[1]), " ›HK 01") || m.snapshot.Groups[0].Now != "AUTO" {
		t.Fatal("focusing the delay lost its card focus or changed selection")
	}
	m.snapshot.Groups[0], m.snapshot.Groups[2] = m.snapshot.Groups[2], m.snapshot.Groups[0]
	m.snapshot.Groups[2].All[1], m.snapshot.Groups[2].All[2] = m.snapshot.Groups[2].All[2], m.snapshot.Groups[2].All[1]
	m.layout()
	if m.focus != "proxies.delay.2.2" || !hasAction(m.targets, m.focus) || m.pageViews["proxies"].group != "PROXY" || m.pageViews["proxies"].node != "HK 01" {
		t.Fatalf("delay focus followed a stale group or member index: focus=%s state=%+v", m.focus, m.pageViews["proxies"])
	}
	m.busy = true
	m.layout()
	if m.focus != "node.2.2" || !hasAction(m.targets, m.focus) {
		t.Fatalf("a disabled delay action lost its card fallback: focus=%s", m.focus)
	}
}

func TestProxiesNodeDelaySharesItsCardsTabStopAndEnterAction(t *testing.T) {
	m, backend := proxiesModel(t, 160, 40)
	m.focus = "node.0.1"
	m.layout()
	before := len(m.focusTargets())
	m.focus = "proxies.delay.0.1"
	m.layout()
	stops, delayStops := m.focusTargets(), 0
	for _, stop := range stops {
		if strings.HasPrefix(stop.ID, "proxies.delay.") {
			delayStops++
			if stop.ID != m.focus {
				t.Fatalf("a different card's delay gained a Tab stop: %+v", stop)
			}
		}
	}
	if len(stops) != before || delayStops != 1 {
		t.Fatalf("delay added per-node Tab stops: before=%d after=%d delayStops=%d", before, len(stops), delayStops)
	}
	m, cmd := update(m, special(tea.KeyEnter))
	defer m.proxies.StopTests()
	if cmd == nil || m.proxyFrame().NodeTestState("PROXY", "HK 01") == "" || m.busy || backend.selections != 0 || m.snapshot.Groups[0].Now != "AUTO" {
		t.Fatal("Enter on a focused delay selected its node or failed to test it")
	}
}
