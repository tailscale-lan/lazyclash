package tui

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestChineseTUNSettingsShowScopeWithSharedTitle(t *testing.T) {
	for _, tc := range []struct{ scope, label string }{{"uid", "仅当前用户"}, {"host", "整台主机"}} {
		b := hostTUNBackend()
		b.snapshot.Capabilities.TUNScope = tc.scope
		if tc.scope == "uid" {
			b.snapshot.Capabilities.Scope = "user"
		}
		m := ready(b)
		defer m.stopRuntime()
		m.locale, m.page, m.focus = i18n.New(i18n.Chinese), "settings", "network.tunDetails"
		m.width, m.height = 160, 45
		m.activate(m.focus)
		for _, size := range [][2]int{{160, 45}, {80, 24}, {40, 16}} {
			m.width, m.height = size[0], size[1]
			m.layout()
			text := ansi.Strip(m.screen)
			if !strings.Contains(text, "虚拟网卡设置") || !strings.Contains(text, tc.label) {
				t.Fatalf("%s at %v missing title or scope:\n%s", tc.scope, size, text)
			}
		}
	}
}

func TestNetworkTUNDetailsDoNotDuplicatePolicySwitch(t *testing.T) {
	m := ready(hostTUNBackend())
	defer m.stopRuntime()
	m.width, m.height, m.page, m.focus = 120, 32, "settings", "network.tunDetails"
	m.activate(m.focus)
	m.layout()
	if !m.network.Open || hasAction(m.targets, "tun.policy") || hasAction(m.targets, "tun.save") {
		t.Fatalf("TUN details still expose a duplicate policy control: %+v", m.targets)
	}
	plain := ansi.Strip(m.screen)
	if !strings.Contains(plain, m.tr("network.tunConfig.hostTitle")) || !strings.Contains(plain, m.tr("network.tunConfig.policy")) {
		t.Fatal("TUN details lost the scope or saved policy summary")
	}
	m, _ = update(m, key("esc"))
	if m.network.Open || m.focus != "network.tunDetails" {
		t.Fatal("closing TUN details lost the originating control")
	}
}

func TestNetworkTUNDetailsIgnoreRemovedPolicyActions(t *testing.T) {
	m := ready(hostTUNBackend())
	defer m.stopRuntime()
	m.openNetwork("tun")
	if cmd := m.networkTUNActivate("tun.policy"); cmd != nil || m.networkTUNActivate("tun.save") != nil || m.busy || !m.network.Open {
		t.Fatal("TUN details still accepted removed policy controls")
	}
}

func TestNetworkTUNShowsObservedStateWithoutEditingPolicy(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		t.Run(lang, func(t *testing.T) {
			b := hostTUNBackend()
			m := ready(b)
			defer m.stopRuntime()
			m.locale = i18n.New(lang)
			m.page, m.focus = "settings", "network.tunDetails"
			m.snapshot.TUN, m.snapshot.Service.Active, m.snapshot.Service.State = true, true, "active"
			actual := false
			m.openNetwork("tun")
			for _, observation := range []struct {
				apiError, state string
				actual          *bool
			}{
				{"", "dashboard.control.off", &actual},
				{"failed to read proxies", "dashboard.control.off", &actual},
				{"", "dashboard.status.unknown", nil},
			} {
				m.snapshot.APIError, m.snapshot.TUNActual = observation.apiError, observation.actual
				d, _, _ := m.networkTUNDocument(76)
				plain := ansi.Strip(strings.Join(d.Lines, "\n"))
				if !strings.Contains(plain, layout.Pair(m.tr("network.tunConfig.runtime"), m.tr(observation.state), 76)) ||
					!strings.Contains(plain, m.tr("network.tunConfig.policy")) || hasAction(d.Targets, "tun.policy") || hasAction(d.Targets, "tun.save") {
					t.Fatalf("form confused the observed and saved states:\n%s", plain)
				}
			}
			m.snapshot.TUNError, m.snapshot.TUNDiagnostic = fs.ErrPermission.Error(), fs.ErrPermission
			d, _, _ := m.networkTUNDocument(96)
			text := ansi.Strip(strings.Join(d.Lines, "\n"))
			if !strings.Contains(text, m.tr("network.tunConfig.routeDenied")) ||
				!strings.Contains(text, layout.Pair(m.tr("network.tunConfig.runtime"), m.tr("dashboard.status.unknown"), 96)) {
				t.Fatalf("missing routing reason: %s", text)
			}
			m.snapshot.Capabilities.TUN.Supported = false
			m.snapshot.Capabilities.Scope = "user"
			d, buttons, subtitle := m.networkTUNDocument(76)
			if subtitle != m.tr("tun.user_scope") {
				t.Fatalf("unavailable user TUN has the wrong scope: %s", subtitle)
			}
			if len(d.Targets) != 0 || len(buttons) != 1 || buttons[0].ID != "ports.cancel" {
				t.Fatal("ordinary user service exposed TUN configuration controls")
			}
		})
	}
}
