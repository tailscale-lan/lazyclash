package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func TestAccessEditorsReviewNewAnonymousLANExposure(t *testing.T) {
	for _, tc := range []struct {
		name, entry, authLabel string
		initial                func(*app.RuntimeSettings)
		edit                   func(*testing.T, Model) Model
	}{
		{"remove last account", "settings.proxyAuth", "access.lanNoAccounts",
			func(s *app.RuntimeSettings) { s.ProxyUserCount = 1 },
			func(t *testing.T, m Model) Model {
				m, _ = click(m, findTarget(t, m, network.AuthRowID("remove", 0)))
				return m
			}},
		{"exempt all clients", "settings.proxyAuth", "access.lanAuthBypassed",
			func(s *app.RuntimeSettings) { s.ProxyUserCount = 1 },
			func(t *testing.T, m Model) Model {
				m, _ = clickTarget(t, m, network.AuthBypassID)
				m.network.Textarea(network.SkipAuthPrefixesID).SetValue(mihomo.DefaultLANAllowedIPs)
				return m
			}},
		{"restore unrestricted ACL", "settings.accessRules", "access.lanNoAccounts",
			func(s *app.RuntimeSettings) { s.LANAllowedIPs = "192.0.2.0/24" },
			func(t *testing.T, m Model) Model {
				m, _ = clickTarget(t, m, "ports.rulesReset")
				return m
			}},
		{"bind all interfaces", "settings.allowLAN", "access.lanNoAccounts",
			func(s *app.RuntimeSettings) { s.BindAddress = "127.0.0.1" },
			func(t *testing.T, m Model) Model {
				m, _ = clickTarget(t, m, network.BindAllID)
				return m
			}},
		{"add first HTTP listener", "runtime-settings", "access.lanNoAccounts",
			func(s *app.RuntimeSettings) { s.MixedPort, s.RedirPort = 0, 17892 },
			func(_ *testing.T, m Model) Model {
				m.network.Field("ports.http").SetValue("18080")
				return m
			}},
	} {
		for _, language := range []string{i18n.English, i18n.Chinese} {
			t.Run(tc.name+"/"+language, func(t *testing.T) {
				current := app.RuntimeSettings{MixedPort: 17897, ControllerPort: 19097}
				current.AllowLAN, current.LANAllowedIPs = true, mihomo.DefaultLANAllowedIPs
				tc.initial(&current)
				b := &fakeBackend{snapshot: settingsTestSnapshot()}
				b.snapshot.RuntimeSettings = current
				b.getSettings = func(context.Context) (app.RuntimeSettings, error) { return current, nil }
				b.getProxyAuth = func(context.Context) (app.ProxyAuthSettings, error) {
					return app.ProxyAuthSettings{Usernames: []string{"client"}}, nil
				}
				writes := 0
				var saved app.RuntimeSettings
				b.applySettings = func(_ context.Context, plan app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
					writes++
					saved = plan.Proposed
					return app.RuntimeSettingsResult{Changed: true, Settings: saved}, nil
				}
				m := focusedPortsEntry(b, 160, 45)
				directionCleanup(t, &m)
				m.locale = i18n.New(language)
				m.layout()
				openEditor := func() {
					t.Helper()
					var cmd tea.Cmd
					m, cmd = clickTarget(t, m, tc.entry)
					m, _ = update(m, actionCmd(t, cmd)())
					m = tc.edit(t, m)
					m.layout()
				}
				review := func() {
					t.Helper()
					var cmd tea.Cmd
					m, cmd = clickTarget(t, m, "ports.save")
					m, _ = update(m, actionCmd(t, cmd)())
					if !m.network.Open || m.network.Step != "review" || m.network.Focus != "ports.back" || writes != 0 {
						t.Fatalf("expected existing review to focus Cancel before writing: step=%q focus=%q writes=%d", m.network.Step, m.network.Focus, writes)
					}
				}

				openEditor()
				review()
				m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 24})
				assertScreen(t, m, 40, 24)
				previous := findTarget(t, m, "ports.back")
				for _, id := range []string{"ports.apply"} {
					hit := findTarget(t, m, id)
					if hit.Y < previous.Y || hit.Y == previous.Y && hit.X < previous.X+previous.W {
						t.Fatalf("review action %s precedes %s", id, previous.ID)
					}
					m, _ = update(m, special(tea.KeyTab))
					if m.network.Focus != id {
						t.Fatalf("Tab focused %q instead of %q", m.network.Focus, id)
					}
					previous = hit
				}
				// Include each rendered viewport position. Long translated rows
				// may wrap inside the review or initially appear below its fold.
				var visible strings.Builder
				for y := 0; y <= m.network.Viewport.TotalLineCount(); y++ {
					m.network.Viewport.SetYOffset(y)
					m.layout()
					for _, line := range strings.Split(ansi.Strip(m.network.Viewport.View()), "\n") {
						visible.WriteString(strings.Join(strings.Fields(line), ""))
					}
				}
				for _, key := range []string{"access.lanListenAddress", "access.lanAllSources", "access.lanAuth", tc.authLabel} {
					if !strings.Contains(visible.String(), strings.Join(strings.Fields(m.tr(key)), "")) {
						t.Fatalf("40-column review omitted %q: %s", m.tr(key), visible.String())
					}
				}
				if !strings.Contains(visible.String(), "0.0.0.0/0") || !strings.Contains(visible.String(), "::/0") {
					t.Fatal("review did not show the IPv4 and IPv6 reach")
				}

				m, _ = clickTarget(t, m, "ports.back")
				if m.network.Step != "edit" || writes != 0 {
					t.Fatal("Back discarded the editor or submitted a change")
				}
				m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 45})
				review()
				m, _ = update(m, special(tea.KeyEnter))
				if !m.network.Open || m.network.Step != "edit" || m.busy || writes != 0 {
					t.Fatal("default Enter applied a dangerous edit")
				}
				review()
				proposal := m.network.Plan.Proposed
				m, cmd := clickTarget(t, m, "ports.apply")
				m, _ = update(m, actionCmd(t, cmd)())
				if m.network.Open || !m.network.Applied || writes != 1 || saved != proposal {
					t.Fatal("explicit Apply did not write the reviewed change once")
				}
			})
		}
	}
}

func TestAccessReviewOmitsUnchangedOrNarrowerExposure(t *testing.T) {
	open := app.RuntimeSettings{MixedPort: 17897, ControllerPort: 19097}
	open.AllowLAN, open.LANAllowedIPs = true, mihomo.DefaultLANAllowedIPs
	for _, tc := range []struct {
		name, kind string
		edit       func(*app.RuntimeSettings)
	}{
		{"limit source ACL", "rules", func(s *app.RuntimeSettings) { s.LANAllowedIPs = "192.0.2.0/24" }},
		{"add source denylist", "rules", func(s *app.RuntimeSettings) { s.LANDisallowedIPs = "192.0.2.10/32" }},
		{"bind one interface", "lan", func(s *app.RuntimeSettings) { s.BindAddress = "192.0.2.8" }},
		{"change existing port", "proxy", func(s *app.RuntimeSettings) { s.MixedPort++ }},
		{"change external control port", "control", func(s *app.RuntimeSettings) { s.ControllerPort++ }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := open
			tc.edit(&next)
			m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
			m.network = network.New()
			m.network.Open, m.network.Kind, m.network.Step, m.network.Current = true, tc.kind, "preparing", open
			m.network.Access.Generation = m.snapshot.Generation
			m.acceptNetwork(networkMsg{id: m.id, kind: "prepare", plan: app.RuntimeSettingsPlan{Changed: true, Current: open, Proposed: next}})
			doc, _, _ := m.networkDocument(85)
			if m.network.Step != "applying" || strings.Contains(ansi.Strip(strings.Join(doc.Lines, " ")), m.tr("access.lanNoAccounts")) {
				t.Fatal("nonexpanding change got the anonymous LAN warning")
			}
		})
	}
}

func TestEnablingLANWithAllClientsExemptReviewsEffectiveAuthentication(t *testing.T) {
	current := app.RuntimeSettings{MixedPort: 17897, ControllerPort: 19097, ProxyUserCount: 2}
	current.LANAllowedIPs = mihomo.DefaultLANAllowedIPs
	current.SkipAuthPrefixes = "0.0.0.0/1\n128.0.0.0/1\n::/0"
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	b.snapshot.RuntimeSettings = current
	b.getSettings = func(context.Context) (app.RuntimeSettings, error) { return current, nil }
	m := focusedPortsEntry(b, 160, 45)
	m = reviewLANToggle(t, m)
	if !m.network.Open || m.network.Step != "review" || m.network.Focus != "ports.back" {
		t.Fatal("saved accounts masked an authentication exception covering both families")
	}
	doc, _, _ := m.networkDocument(80)
	body := ansi.Strip(strings.Join(doc.Lines, " "))
	if !strings.Contains(body, m.tr("access.lanAuthBypassed")) || strings.Contains(body, m.tr("access.lanNoAccounts")) {
		t.Fatal("confirmation did not distinguish exempt clients from an empty account list")
	}
}

func TestCancelledOrdinarySaveCannotApplyLatePreparation(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true}}
	b.applySettings = func(context.Context, app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
		t.Fatal("cancelled Save wrote settings")
		return app.RuntimeSettingsResult{}, nil
	}
	m := portsModel(t, b)
	m.network.Mixed.SetValue("18443")
	m.layout()
	m, cmd := clickTarget(t, m, "ports.save")
	late := actionCmd(t, cmd)()
	m, _ = update(m, special(tea.KeyEscape))
	m, cmd = update(m, late)
	if m.network.Open || m.busy || cmd != nil || m.focus != "runtime-settings" {
		t.Fatal("a late successful check advanced the cancelled Save")
	}
}
