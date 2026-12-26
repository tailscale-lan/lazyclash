package network

import (
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

func TestSettingsSaveWarningsUseThePreparedImpact(t *testing.T) {
	current := app.RuntimeSettings{MixedPort: 7897, ProxyUserCount: 1}
	current.LANAllowedIPs = mihomo.DefaultLANAllowedIPs
	for _, tc := range []struct {
		name string
		edit func(*app.RuntimeSettingsPlan)
		want []string
	}{
		{"additional account", func(p *app.RuntimeSettingsPlan) { p.Proposed.ProxyUserCount++ }, nil},
		{"changed password", func(p *app.RuntimeSettingsPlan) {}, nil},
		{"first user", func(p *app.RuntimeSettingsPlan) { p.Current.ProxyUserCount = 0 }, []string{"ports.requireAuth"}},
		{"last user and LAN exposure", func(p *app.RuntimeSettingsPlan) {
			p.Current.AllowLAN = true
			p.Proposed.AllowLAN = true
			p.Proposed.ProxyUserCount = 0
		}, []string{"ports.openLAN", "ports.lastUser"}},
		{"all clients exempt", func(p *app.RuntimeSettingsPlan) { p.Proposed.SkipAuthPrefixes = mihomo.DefaultLANAllowedIPs }, []string{"ports.bypassAuth"}},
		{"all sources denied", func(p *app.RuntimeSettingsPlan) { p.Proposed.LANAllowedIPs = "" }, []string{"ports.denyAllSources"}},
		{"covered allowlist", func(p *app.RuntimeSettingsPlan) { p.Proposed.LANDisallowedIPs = mihomo.DefaultLANAllowedIPs }, []string{"ports.denyAllSources"}},
		{"already blocked", func(p *app.RuntimeSettingsPlan) {
			p.Current.LANAllowedIPs = ""
			p.Proposed.LANDisallowedIPs = mihomo.DefaultLANAllowedIPs
		}, nil},
		{"last standard listener", func(p *app.RuntimeSettingsPlan) { p.Proposed.MixedPort = 0; p.Proposed.RedirPort = 7892 }, []string{"ports.lastListener"}},
		{"paused controller address", func(p *app.RuntimeSettingsPlan) {
			p.Proposed.ExternalControlPaused = true
			p.Proposed.ControllerPort = 9092
		}, nil},
		{"rotated key with core stopped", func(p *app.RuntimeSettingsPlan) { p.Active = false; p.SecretChanged = true }, []string{"ports.replaceKey"}},
		{"key and required restart", func(p *app.RuntimeSettingsPlan) { p.RestartRequired = true; p.SecretChanged = true }, []string{"ports.restart_warning", "ports.replaceKey"}},
		{"no new listener on wildcard", func(p *app.RuntimeSettingsPlan) {
			p.Current.MixedPort = 0
			p.Proposed.MixedPort = 0
			p.Current.ProxyUserCount = 0
			p.Proposed.ProxyUserCount = 0
			p.Proposed.AllowLAN = true
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := app.RuntimeSettingsPlan{Current: current, Proposed: current, Active: true, Changed: true}
			tc.edit(&plan)
			if got := warningLabels(plan); !slices.Equal(got, tc.want) {
				t.Fatalf("warnings %v, want %v", got, tc.want)
			}
		})
	}
}
