package proxies

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestLatencyHistoryFollowsTargetAndIgnoresSharedOrStaleUpdates(t *testing.T) {
	model := New()
	f := Frame{Model: &model, Page: "proxies", SnapshotReady: true}
	f.Snapshot.Installed, f.Snapshot.Service.Active = true, true
	now := time.Unix(180, 0)
	url := f.Snapshot.ClientSettings.DelayURL()
	f.Snapshot.Groups = []controller.Group{{Name: "MAIN", All: []string{"HK"}}}
	f.Snapshot.Proxies = map[string]controller.Proxy{"HK": {Name: "HK", Type: "Socks5",
		History: []controller.ProxyHistory{{Delay: 370}, {Delay: 150}},
		DelayByURL: map[string]controller.ProxyURLHistory{
			url:                     {History: []controller.ProxyHistory{{Delay: 61, Time: now.Add(-time.Second)}, {Time: now}}},
			"https://other.invalid": {History: []controller.ProxyHistory{{Delay: 220}, {Delay: 330}}},
		}}}
	f.SyncDelayDirectory()
	target, ok := f.DelayTarget("MAIN", "HK")
	if !ok {
		t.Fatal("fixture not testable")
	}
	expect := func(want string) {
		t.Helper()
		sample := f.Delay("MAIN", "HK")
		if got := sample.History.Tooltip("ms", "timeout", "failed", true, nil); got != "ms\n"+want {
			t.Fatalf("unexpected probe history %q, want %q", got, want)
		}
	}
	apply := func(id app.ProxyDelayRunID, state app.ProxyDelayState, ms, seconds int) {
		f.ApplyDelayTarget(id, app.ProxyDelayTargetUpdate{Target: target, State: state, Result: controller.ProxyDelay{Time: now.Add(time.Duration(seconds) * time.Second), URL: url, Delay: ms}})
	}
	expect("61  failed")
	apply(1, app.ProxyDelaySuccess, 185, 1)
	apply(2, app.ProxyDelaySuccess, 185, 1)
	apply(3, app.ProxyDelaySuccess, 24, 0)
	apply(4, app.ProxyDelayCancelled, 0, 2)
	apply(5, app.ProxyDelayError, 0, 3)
	expect("61  failed  185")
	apply(6, app.ProxyDelayTimeout, 0, 4)
	apply(7, app.ProxyDelayFailed, 0, 5)
	apply(8, app.ProxyDelaySuccess, 41, 6)
	expect("61  failed  185  timeout  failed  41")
	f.Locale = i18n.New(i18n.Chinese)
	if tip := ansi.Strip(f.delayHistoryTooltip(f.Delay("MAIN", "HK").History)); tip != "延迟历史（ms）\n61  失败  185  超时  失败  41" {
		t.Fatalf("history conflated timeouts with failures or included duplicate tests: %q", tip)
	}
	if got := f.Delay("MAIN", "HK"); got.Last.Delay != 41 || got.Result.Delay != 41 {
		t.Fatalf("wrong current result %+v", got)
	}
	f.Snapshot.ClientSettings.ManualDelayTimeoutSeconds = 12
	f.SyncDelayDirectory()
	expect("61  failed")
	proxy := f.Snapshot.Proxies["HK"]
	proxy.Type, proxy.All = "Selector", []string{"other"}
	f.Snapshot.Proxies["HK"] = proxy
	expect("")
}

func TestNodeCardShowsOnlyLatestDelayAndKeepsHistory(t *testing.T) {
	model := New()
	f := Frame{Model: &model, Page: "proxies", SnapshotReady: true, Height: 32, DelayBackend: &app.App{}, Locale: i18n.New(i18n.English)}
	f.Snapshot.Installed, f.Snapshot.Service.Active = true, true
	name := "香港 01"
	f.Snapshot.Groups = []controller.Group{{Name: "MAIN", Now: name, All: []string{name}}}
	f.Snapshot.Proxies = map[string]controller.Proxy{name: {Name: name, Type: "Socks5", DelayByURL: map[string]controller.ProxyURLHistory{
		f.Snapshot.ClientSettings.DelayURL(): {History: []controller.ProxyHistory{{Delay: 5}, {Delay: 0}, {Delay: 36}, {Delay: 76}}},
	}}}
	f.SyncDelayDirectory()
	for _, width := range []int{17, 22, 38, 52} {
		n := f.layoutNode(0, 0, width, f.CardPadding())
		card := f.Node(0, 0, width)
		hit, ok := layout.Find(card.Targets, n.delay.ID)
		if !ok || ansi.Strip(hit.Tooltip.Text) != "Latency history (ms)\n5  Failed  36  76" {
			t.Fatalf("missing history on the real %d-cell delay target: %+v", width, hit)
		}
		row := ansi.Strip(card.Lines[f.CardPadding()])
		if !strings.HasPrefix(row, "▌ "+name+" ") || strings.Contains(row, "✓") || ansi.StringWidth(row) != width {
			t.Fatalf("damaged selected name %q", row)
		}
		if got := strings.TrimSpace(strings.TrimPrefix(row, "▌ "+name)); got != "76" {
			t.Fatalf("expected just the latest delay at width %d, got %q", width, got)
		}
		if got := f.Delay("MAIN", name).History.Len(); got != 4 {
			t.Fatalf("rendering changed delay history length to %d", got)
		}
		f.Plain = true
		plain := f.layoutNode(0, 0, width, f.CardPadding())
		if plain.delay.X != n.delay.X || n.delay.X != width-5 || plain.delay.Anchor().Y != f.CardPadding() {
			t.Fatalf("readout moved at %d cells", width)
		}
		f.Plain = false
	}
}

func TestDelayHistoryTooltipKeepsEightLatestResults(t *testing.T) {
	f := Frame{Locale: i18n.New(i18n.English), Monochrome: true}
	var history widget.LatencyHistory
	history.Add(99)
	history.AddTimeout()
	for _, ms := range []int{42, 38, 51, 46} {
		history.Add(ms)
	}
	history.AddTimeout()
	for _, ms := range []int{39, 45, 41} {
		history.Add(ms)
	}
	if got := f.delayHistoryTooltip(history); got != "Latency history (ms)\n42  38  51  46  Timeout  39  45  41" {
		t.Fatalf("unexpected rolling history: %q", got)
	}
}
