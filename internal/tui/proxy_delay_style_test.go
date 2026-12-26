package tui

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestProxiesLatencyResultColors(t *testing.T) {
	m, _ := proxiesModel(t, 160, 40)
	for _, tc := range []struct {
		state string
		delay int
		color string
	}{
		{"success", 42, theme.Success}, {"success", 149, theme.Success}, {"success", 150, theme.Warning},
		{"timeout", 0, theme.Error}, {"failed", 0, theme.Error},
	} {
		setProxyTestMeasurement(t, &m, "PROXY", "HK 01", controller.ProxyDelay{State: tc.state, Delay: tc.delay})
		if _, color, _ := m.proxyFrame().DelayLabel("PROXY", "HK 01"); color != tc.color {
			t.Errorf("state=%s delay=%d color=%s, want %s", tc.state, tc.delay, color, tc.color)
		}
	}
}

func TestProxiesDelayInteractionStylePreservesStateAndGeometry(t *testing.T) {
	states := []struct {
		name, result string
		delay        int
		emphasized   string
		icon         bool
	}{
		{name: "untested", emphasized: theme.ProxyNodeEmphasizedMeta, icon: true},
		{name: "fast", result: "success", delay: 149, emphasized: theme.ProxyNodeEmphasizedFast},
		{name: "slow", result: "success", delay: 150, emphasized: theme.ProxyNodeEmphasizedSlow},
		{name: "timeout", result: "timeout", emphasized: theme.ProxyNodeEmphasizedError},
		{name: "failed", result: "failed", emphasized: theme.ProxyNodeEmphasizedError},
		{name: "testing", emphasized: theme.ProxyNodeEmphasizedBlue, icon: true},
		{name: "queued", emphasized: theme.ProxyNodeEmphasizedMeta, icon: true},
	}
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, state := range states {
			for _, selected := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/selected=%t", language, state.name, selected), func(t *testing.T) {
					m, _ := proxiesModel(t, 160, 40)
					m.locale = i18n.New(language)
					proxy := m.snapshot.Proxies["HK 01"]
					proxy.DelayByURL = nil
					m.snapshot.Proxies["HK 01"] = proxy
					if selected {
						m.snapshot.Groups[0].Now = "HK 01"
					}
					switch {
					case state.result != "":
						setProxyTestMeasurement(t, &m, "PROXY", "HK 01", controller.ProxyDelay{State: state.result, Delay: state.delay})
					case state.name == "testing":
						setProxyTestPending(t, &m, "PROXY", "HK 01", app.ProxyDelayRunning)
					case state.name == "queued":
						setProxyTestPending(t, &m, "PROXY", "HK 01", app.ProxyDelayQueued)
					}
					defer m.proxies.StopTests()
					label, foreground, _ := m.proxyFrame().DelayLabel("PROXY", "HK 01")
					if state.icon {
						wantForeground := theme.Muted
						if state.name == "testing" {
							wantForeground = theme.ProxyNodeEmphasizedBlue
						}
						if foreground != wantForeground {
							t.Fatalf("delay icon uses foreground %s, want %s", foreground, wantForeground)
						}
					}
					const width = 50
					wantX := width - 2 - ansi.StringWidth(label)
					for _, interaction := range []string{"none", "card-hover", "delay-hover", "delay-focus"} {
						t.Run(interaction, func(t *testing.T) {
							current := m
							switch interaction {
							case "card-hover":
								current.hover = "node.0.1"
							case "delay-hover":
								current.hover = "proxies.delay.0.1"
							case "delay-focus":
								current.focus = "proxies.delay.0.1"
							}
							card := current.proxyFrame().Node(0, 1, width)
							var slot layout.Region
							for _, target := range card.Targets {
								if target.ID == "proxies.delay.0.1" {
									slot = target
								}
							}
							if slot.X != min(wantX, width-5) || slot.Anchor().Y != 1 || slot.X+slot.W != width || slot.H != 2 {
								t.Fatalf("delay styling moved its action: %+v", slot)
							}
							line := card.Lines[1]
							if strings.Contains(line, "\x1b[4m") {
								t.Fatalf("delay state gained an underline: %q", line)
							}
							surface := theme.GridCardBackground
							if selected {
								surface = theme.ProxyNodeSelectedBackground
							} else if interaction == "card-hover" {
								surface = theme.Raised
							}
							metaColor, delayColor := theme.Muted, foreground
							if surface != theme.GridCardBackground {
								metaColor, delayColor = theme.ProxyNodeEmphasizedMeta, state.emphasized
							}
							if state.name == "untested" {
								delayColor = theme.Muted
								if interaction == "delay-hover" {
									delayColor = theme.Accent
								}
							}
							metaRow := uv.NewScreenBuffer(width, 1)
							uv.NewStyledString(card.Lines[2]).Draw(metaRow, metaRow.Bounds())
							first := metaRow.CellAt(2, 0)
							wantMeta := uv.Style{Fg: lipgloss.Color(metaColor), Bg: lipgloss.Color(surface)}
							if first == nil || first.Content != "S" || !first.Style.Equal(&wantMeta) {
								t.Fatalf("Shadowsocks protocol label: got %+v, want style %+v", first, wantMeta)
							}
							plain := ansi.Strip(line)
							if ansi.StringWidth(plain) != width || ansi.Cut(plain, wantX-1, width) != " "+label+"  " {
								t.Fatalf("delay styling changed card geometry or outside padding: %q", line)
							}
							valueRow := uv.NewScreenBuffer(width, 1)
							uv.NewStyledString(line).Draw(valueRow, valueRow.Bounds())
							value := valueRow.CellAt(wantX, 0)
							expectThemeColor(t, "delay foreground", value.Style.Fg, delayColor)
							expectThemeColor(t, "delay background", value.Style.Bg, surface)
							if bold := value.Style.Attrs&uv.AttrBold != 0; bold != (interaction == "delay-hover" && !state.icon) {
								t.Fatalf("wrong emphasis for %s under %s", state.name, interaction)
							}
							expectThemeColor(t, "delay padding", valueRow.CellAt(width-1, 0).Style.Bg, surface)
							expectThemeColor(t, "outside delay button", valueRow.CellAt(slot.X-1, 0).Style.Bg, surface)
							focusCell := valueRow.CellAt(1, 0)
							if (focusCell.Content == widget.IconFocus) != (interaction == "delay-focus") {
								t.Fatalf("delay interaction %s painted the wrong focus marker: %q", interaction, focusCell.Content)
							}
							if interaction == "delay-focus" {
								expectThemeColor(t, "delay focus marker", focusCell.Style.Fg, theme.Focus)
							}
						})
					}
				})
			}
		}
	}
}
