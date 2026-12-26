package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func TestOnlySettingsSummarizesSavedMixedPort(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m := Model{locale: i18n.New(language), network: network.New(), snapshot: app.Snapshot{
			Installed: true, MixedPort: 7897, RuntimeSettings: app.RuntimeSettings{MixedPort: 7897},
			Controller: "http://private-user:private-password@127.0.0.1:9097/private-path?token=private-token#private-fragment",
		}}
		m.network.Current = app.RuntimeSettings{MixedPort: 18080, ControllerPort: 19090}
		m.network.Mixed.SetValue("18888")
		for _, width := range []int{40, 100} {
			o := m.dashboardOptions()
			o.Snapshot = m.snapshot
			for name, card := range map[string]layout.Block{
				"overview": overviewFrame(o).Card("overview.card.dashboard.overview.network", width), "settings": settings.Mihomo(o.settingsView(), width).Block,
			} {
				t.Run(fmt.Sprintf("%s/%s/%d", language, name, width), func(t *testing.T) {
					plain := ansi.Strip(strings.Join(card.Lines, "\n"))
					label := "7897 ❯"
					if name == "settings" && strings.Count(plain, label) != 1 {
						t.Fatalf("saved mixed port must occupy one summary row: %s", plain)
					}
					for _, hidden := range []string{"18080", "18888", "private-user", "private-password", "private-path", "private-token", "private-fragment"} {
						if strings.Contains(plain, hidden) {
							t.Fatalf("summary exposed a draft or credential %q: %s", hidden, plain)
						}
					}
					if name == "overview" && (strings.Contains(plain, "7897") || hasAction(card.Targets, "runtime-settings")) {
						t.Fatal("overview exposed a standalone port setting")
					}
					if name == "settings" && (!hasAction(card.Targets, "runtime-settings") || !hasAction(card.Targets, "settings.externalControl") || strings.Contains(plain, "9097")) {
						t.Fatal("settings lost its dedicated modal entries or exposed the control address")
					}
					assertCanvas(t, strings.Join(card.Lines, "\n"), width, len(card.Lines))
					assertRegions(t, card.Targets, width, len(card.Lines))
				})
			}
		}
	}
}

func TestProxyPortSummaryPrefersMixedThenHTTPThenSOCKS(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.Chinese), Snapshot: settingsTestSnapshot()}
	for _, tc := range []struct {
		mixed, http, socks, redirect, tproxy int
		coreOS, summary                      string
	}{
		{0, 0, 0, 0, 0, "", "已停用"},
		{-1, 65536, 0, 0, 0, "", "已停用"},
		{7897, 8080, 8081, 7892, 7893, "linux", "7897"},
		{0, 8080, 8081, 7892, 7893, "linux", "8080"},
		{0, 0, 8081, 7892, 7893, "linux", "8081"},
		{0, 0, 0, 7892, 7893, "linux", "Redirect 7892"},
		{0, 0, 0, 0, 7893, "linux", "TProxy 7893"},
		{0, 0, 0, 0, 7893, "darwin", "已停用"},
	} {
		runtimeSettings := &o.Snapshot.RuntimeSettings
		runtimeSettings.MixedPort, runtimeSettings.HTTPPort, runtimeSettings.SOCKSPort = tc.mixed, tc.http, tc.socks
		runtimeSettings.CoreOS, runtimeSettings.RedirPort, runtimeSettings.TProxyPort = tc.coreOS, tc.redirect, tc.tproxy
		card := settings.Mihomo(o.settingsView(), 60)
		row := settingsPaintedTarget(t, strings.Join(card.Lines, "\n"), card.Targets, "runtime-settings")
		want := o.Locale.T("settings.proxyPorts") + " " + tc.summary + " ❯"
		if strings.Join(strings.Fields(row), " ") != want {
			t.Fatalf("got %q, want %q", row, want)
		}
	}
}

func TestControlSummaryUsesSavedActiveProtocolsAtEachWidth(t *testing.T) {
	o := dashboardOptions{Locale: i18n.New(i18n.Chinese), Snapshot: settingsTestSnapshot()}
	runtimeSettings := &o.Snapshot.RuntimeSettings
	runtimeSettings.ControllerPort, runtimeSettings.HTTPSAddress = 9090, "[::1]:9443"
	runtimeSettings.AllowedOrigins, runtimeSettings.DoHPath = "https://panel.example", "/dns-query"
	for _, tc := range []struct {
		width  int
		paused bool
	}{
		{120, false},
		{40, false},
		{120, true},
	} {
		runtimeSettings.ExternalControlPaused = tc.paused
		card := settings.Mihomo(o.settingsView(), tc.width)
		if !hasAction(card.Targets, "settings.externalControl") || !hasAction(card.Targets, settings.ExternalControlToggleID) {
			t.Fatalf("width %d, paused %t: external control lost gear or switch", tc.width, tc.paused)
		}
		toggle := findTarget(t, Model{targets: card.Targets}, settings.ExternalControlToggleID)
		if !toggle.Switch || strings.Contains(ansi.Strip(strings.Join(card.Lines, "\n")), "panel.example") || strings.Contains(ansi.Strip(strings.Join(card.Lines, "\n")), "9443") {
			t.Fatalf("width %d, paused %t: external control row exposed listener details or lost switch", tc.width, tc.paused)
		}
	}
}
