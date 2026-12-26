package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func TestGroupPathAgreesAcrossOverviewAndProxies(t *testing.T) {
	for _, tc := range []struct {
		name, issue, endpoint string
		override              *controller.ProxyMember
		kind                  string
		stale                 bool
	}{
		{name: "global reference", endpoint: "destination"},
		{name: "provider shadows group", endpoint: "Shared", override: &controller.ProxyMember{Provider: "sub", Proxy: controller.Proxy{Type: "Trojan"}}},
		{name: "unresolved source", issue: "dashboard.overview.selectionUnavailable", override: &controller.ProxyMember{}},
		{name: "no fixed member", kind: "LoadBalance", issue: "proxies.distributed"},
		{name: "nested stale member", stale: true, issue: "dashboard.overview.selectionUnavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := proxiesModel(t, 160, 45)
			m.snapshot.Groups = []controller.Group{
				{Name: "First", Type: "Selector", Now: "Shared", All: []string{"Shared"}},
				{Name: "Shared", Type: tc.kind, Now: "destination", All: []string{"destination"}},
			}
			if tc.stale {
				m.snapshot.Groups[1].All = []string{"another"}
			}
			if tc.override != nil {
				m.snapshot.ProxyMembers = controller.ProxyMembers{"First": {"Shared": *tc.override}}
			}
			group := m.snapshot.Groups[0]
			frame := m.proxyFrame()
			_, linked := frame.Reference("First", "Shared")
			want := tc.endpoint
			if tc.issue != "" {
				want = m.tr(tc.issue)
			}
			if summary, fixed := frame.GroupSummary(group); summary != want || fixed != (tc.issue == "") || linked != (tc.override == nil) {
				t.Fatalf("summary=%q, fixed=%v, linked=%v; want %q", summary, fixed, linked, want)
			}
			m.navigate("overview")
			m.layout()
			screen := ansi.Strip(m.screen)
			const source = "First ▾ → "
			if tc.override == nil {
				want = "Shared → " + want
			}
			row := ""
			for line := range strings.SplitSeq(screen, "\n") {
				if _, after, ok := strings.Cut(line, source); ok {
					row = strings.TrimSpace(strings.TrimRight(after, " \t│┃↑↓↕"))
				}
			}
			if row != want || strings.Contains(screen, "→ destination") != (tc.endpoint == "destination") {
				t.Fatalf("overview disagrees with proxy selection %q:\n%s", want, screen)
			}
		})
	}
}
