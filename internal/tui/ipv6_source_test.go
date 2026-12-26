package tui

import (
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func TestIPv6SettingShowsForcedTUNStateAndRestoresSavedSwitch(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{160, 40} {
			t.Run(lang+"/"+strconv.Itoa(width), func(t *testing.T) {
				m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
				m.locale = i18n.New(lang)
				m.page, m.settings.Tab, m.width, m.height = "settings", settings.Network, width, 45
				m.snapshot.CoreSettings.IPv6 = "off"
				for _, tun := range []bool{false, true, false} {
					m.snapshot.TUN = tun
					m.layout()
					findTarget(t, m, layout.TooltipPrefix+"settings.ipv6")
					if tun {
						if !strings.Contains(ansi.Strip(m.screen), m.tr("settings.tunIPv6On")) || hasAction(m.targets, "settings.ipv6") {
							t.Fatal("forced IPv6 must explain why the switch is unavailable")
						}
					} else if face := settingsPaintedTarget(t, m.screen, m.targets, "settings.ipv6"); !strings.Contains(face, "██░░") {
						t.Fatalf("saved IPv6 switch = %q", face)
					}
				}
			})
		}
	}
}
