package tui

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func TestCustomizationDiagnosticsShowSourceAndPolicyWithoutValues(t *testing.T) {
	_, report, err := mihomo.BuildWithReport(mihomo.BuildOptions{
		Base:           []byte("mode: rule\ndns: {nameserver: [https://never-render-upstream.example/dns-query]}"),
		GlobalOverride: []byte("secret: never-render-this\nipv6: false\ndns: {default-nameserver: null}"),
		Overrides:      []byte("dns: {enable: false, nameserver: null}"),
		Secret:         "never-render-that", TUN: true, ServiceName: "lazyclash-test",
	})
	testutil.NoError(t, err)
	for _, width := range []int{80, 132} {
		m, b := customizationFixtureModel(t)
		m.locale = i18n.New(i18n.Chinese)
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 28})
		m.finishCustomization(t, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
		c := &m.profileDialogs.customization
		c.Draft.View = report
		c.Inline.Stale = true
		m.layout()
		m = enterAggregatePreview(t, m)
		m, _ = clickTarget(t, m, overrides.PreviewPrefix+"diagnostics")
		text := ansi.Strip(m.View().Content)
		if strings.Contains(text, "never-render") || strings.Contains(text, "1.1.1.1") || strings.Contains(text, "8.8.8.8") {
			t.Fatal("configuration value leaked into diagnostics")
		}
		for _, want := range []string{
			"dns.enable · 订阅覆写 → TUN 强制开启", "ipv6 · 全局覆写 → TUN 强制开启",
			"dns.nameserver · 订阅覆写 → TUN 补充默认值", "dns.default-nameserver · 全局覆写 → TUN 补充默认值",
			"secret · 全局覆写 → 客户端设置",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("width %d: missing %q in diagnostics: %s", width, want, text)
			}
		}
		m.locale = i18n.New(i18n.English)
		if english := m.overrideView().Diagnostics(); !strings.Contains(english, "dns.default-nameserver · Global YAML → TUN default") ||
			!strings.Contains(english, "dns.enable · Profile YAML → Required by TUN") {
			t.Fatal("English diagnostics lost the distinction between a default and a forced setting")
		}
	}
}
