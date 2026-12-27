package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/version"
)

func TestGeneralSettingsRowsWithoutTabs(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{24, 40, 80} {
			t.Run(fmt.Sprintf("%s/%d", language, width), func(t *testing.T) {
				o := settings.Options{Locale: i18n.New(language), Snapshot: settingsTestSnapshot()}
				card := settings.Interface(o, width)
				body := ansi.Strip(strings.Join(card.Lines, "\n"))
				for _, id := range []string{"editor.configure", settings.AdvancedID} {
					row := settingsPaintedTarget(t, body, card.Targets, id)
					if !strings.HasSuffix(row, "❯  ") {
						t.Fatalf("%s: detail arrow not at the card inset: %q", id, row)
					}
					if id != "editor.configure" && strings.Join(strings.Fields(row), "") != strings.ReplaceAll(o.Locale.T(id), " ", "")+"❯" {
						t.Fatalf("%s: expected only label and arrow: %q", id, row)
					}
				}
				row := settingsPaintedTarget(t, body, card.Targets, "network")
				want := o.Locale.T("settings.downloadSettings") + " " + o.Locale.T("wizard.method.direct") + " ❯"
				if strings.Join(strings.Fields(row), " ") != want {
					t.Fatalf("download preference = %q, want %q", row, want)
				}
				if len(card.Targets) != 10 || card.Targets[9].ID != settings.AboutID {
					t.Fatalf("expected About after the nine preferences, got %v", card.Targets)
				}
				row = settingsPaintedTarget(t, body, card.Targets, settings.AboutID)
				want = o.Locale.T("about.title") + " " + version.Display() + " ❯"
				if strings.Join(strings.Fields(row), " ") != want {
					t.Fatalf("About row = %q, want %q", row, want)
				}
				for _, id := range []string{"settings.language", "settings.startPage", "settings.theme", "settings.iconStyle", "key-hints.toggle", settings.ScrollbarsID, "editor.configure", "network", settings.AdvancedID} {
					if !hasAction(card.Targets, id) {
						t.Fatalf("missing preference %s", id)
					}
				}
				for _, target := range card.Targets {
					if strings.Contains(target.ID, "Tab.") {
						t.Fatalf("unexpected tab %s", target.ID)
					}
				}
			})
		}
	}
}

func TestAdvancedSettingsOpensCombinedClientPreferences(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
			m.locale = i18n.New(language)
			m.page, m.focus, m.width, m.height = "settings", settings.AdvancedID, 80, 24
			m.layout()
			m, _ = update(m, special(tea.KeyEnter))
			if m.menu.IsOpen() || m.form != clientPreferenceForm || m.clientSetting.id != settings.AdvancedID || len(m.clientSetting.keys) != 5 ||
				m.inputFocus != string(prefs.SubscriptionUserAgent) {
				t.Fatalf("unexpected advanced form: form=%q id=%q fields=%v focus=%q", m.form, m.clientSetting.id, m.clientSetting.keys, m.inputFocus)
			}
			firstField := findTarget(t, m, string(prefs.SubscriptionUserAgent))
			secondField := findTarget(t, m, string(prefs.SubscriptionTimeout))
			checkLabels := func() {
				t.Helper()
				rows := strings.Split(ansi.Strip(m.screen), "\n")
				for _, key := range m.clientSetting.keys {
					id := string(key)
					field := findTarget(t, m, id)
					help := findTarget(t, m, layout.TooltipPrefix+id)
					caption := ansi.Cut(rows[help.Y], 0, help.X)
					if field.X != firstField.X || field.W != firstField.W || field.H != 3 ||
						help.Y != field.Y+1 || help.X+help.W+2 > field.X || !strings.HasSuffix(caption, m.tr(id)+" ") ||
						ansi.Cut(rows[help.Y], help.X, help.X+help.W) != "ⓘ" {
						t.Fatalf("help should follow the label and leave the frames aligned: %+v / %+v, %q", field, help, caption)
					}
				}
			}
			checkLabels()
			m, _ = update(m, special(tea.KeyTab))
			checkLabels()
			if findTarget(t, m, secondField.ID) != secondField || secondField.Y != firstField.Y+firstField.H {
				t.Fatal("focusing the timeout moved the input")
			}
			m, _ = update(m, shiftTab())
			m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
			if m.form != clientPreferenceForm || m.clientSetting.id != settings.AdvancedID {
				t.Fatal("advanced form was lost on resize")
			}
			if field := findTarget(t, m, string(prefs.SubscriptionUserAgent)); field.H != 1 {
				t.Fatalf("narrow advanced fields should collapse to one row: %+v", field)
			}
			for _, key := range []prefs.ClientSetting{prefs.SubscriptionUserAgent, prefs.SubscriptionTimeout, prefs.SubscriptionHWID, prefs.ManualDelayEndpoint} {
				m, _ = update(m, special(tea.KeyEnter))
				if m.inputFocus != string(m.clientPreferenceNextField(string(key))) {
					t.Fatalf("Enter did not advance after %s: focus=%q", key, m.inputFocus)
				}
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.form != "" || m.focus != settings.AdvancedID {
				t.Fatalf("cancel did not restore advanced settings: form=%q focus=%q", m.form, m.focus)
			}
		})
	}
}

func TestAdvancedSettingsCaptionClickAfterResize(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
		m.locale, m.page = i18n.New(language), "settings"
		m.openAdvancedSettings()
		for _, tc := range []struct {
			w, h, rows int
			stacked    bool
		}{{80, 24, 3, false}, {60, 30, 3, true}, {60, 20, 1, true}, {40, 16, 1, true}, {100, 16, 1, false}} {
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.w, Height: tc.h})
			first := findTarget(t, m, string(prefs.SubscriptionUserAgent))
			for _, key := range m.clientSetting.keys {
				id := string(key)
				field := findTarget(t, m, id)
				icon := findTarget(t, m, layout.TooltipPrefix+id)
				label := field.InputLabel.Min
				x, y := field.X+label.X, field.Y+label.Y
				if field.X != first.X || field.W != first.W || field.H != tc.rows ||
					tc.stacked != (x == field.X && y+1 == field.Y) || icon.Y != y {
					t.Fatalf("%s %dx%d: %s caption not aligned with group: %+v / %+v", language, tc.w, tc.h, id, field, icon)
				}
				line := ansi.Strip(strings.Split(m.screen, "\n")[y])
				if ansi.Cut(line, x, icon.X+icon.W) != m.tr(id)+" ⓘ" {
					t.Fatalf("help should follow %q by one cell after resize: %q", m.tr(id), line)
				}
				before := m.inputFocus
				m, _ = click(m, icon)
				if m.inputFocus != before {
					t.Fatal("clicking help moved the input focus")
				}
				m, _ = update(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
				if m.inputFocus != id || m.View().Cursor == nil || findTarget(t, m, id) != field {
					t.Fatalf("%s %dx%d: clicking %q did not focus its editor in place", language, tc.w, tc.h, id)
				}
			}
		}
	}
}

func TestAppSettingsSelectSaveResetAndCancel(t *testing.T) {
	for _, width := range []int{118, 80} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			b := &fakeBackend{snapshot: settingsTestSnapshot()}
			m := ready(b)
			m.page, m.focus, m.width, m.height = "settings", "settings.language", width, 32
			m.layout()
			openAdvanced := func(id string) {
				t.Helper()
				m, _ = clickTarget(t, m, settings.AdvancedID)
				if m.menu.IsOpen() || m.form != clientPreferenceForm || m.clientSetting.id != settings.AdvancedID {
					t.Fatalf("advanced settings form did not open: form=%q menu=%+v", m.form, m.menu)
				}
				pair, ok := clientSettings[id]
				if !ok {
					t.Fatalf("advanced setting %q is unavailable", id)
				}
				m.focusFormInput(string(pair[0]))
			}
			id := settings.SubscriptionsID
			openAdvanced(id)
			if m.form != clientPreferenceForm || m.clientSetting.inputs[1].Placeholder != "45" || m.clientSetting.inputs[1].Value() != "" {
				t.Fatalf("not editing the optional default timeout: %q %q", m.clientSetting.inputs[1].Value(), m.clientSetting.inputs[1].Placeholder)
			}
			m, _ = update(m, paste("Agent/1"), special(tea.KeyEnter))
			if m.inputFocus != string(prefs.SubscriptionTimeout) || m.busy {
				t.Fatal("Enter did not advance to timeout")
			}
			m, _ = update(m, paste("invalid"))
			if cmd := m.saveClientSetting(); m.busy || m.failure == "" {
				t.Fatalf("invalid timeout not stopped in the form: %v", cmd != nil)
			}
			if m.inputFocus != string(prefs.SubscriptionTimeout) || m.clientSetting.inputs[0].Value() != "Agent/1" {
				t.Fatal("invalid timeout lost focus or sibling value")
			}
			m, _ = click(m, findTarget(t, m, string(prefs.SubscriptionTimeout)+".clear"))
			m, _ = update(m, paste("80"))
			cmd := m.saveClientSetting()
			if cmd == nil || !m.busy {
				t.Fatal("valid timeout did not queue a save")
			}
			m, _ = update(m, cmd())
			if m.form != "" || m.focus != settings.AdvancedID || m.snapshot.ClientSettings.TimeoutSeconds() != 80 ||
				b.snapshot.ClientSettings.TimeoutSeconds() != 80 || b.snapshot.ClientSettings.SubscriptionUserAgent != "Agent/1" {
				t.Fatalf("save did not return to its control with committed data: form=%q focus=%q timeout=%d backend=%d ua=%q", m.form, m.focus, m.snapshot.ClientSettings.TimeoutSeconds(), b.snapshot.ClientSettings.TimeoutSeconds(), b.snapshot.ClientSettings.SubscriptionUserAgent)
			}
			openAdvanced(id)
			m.clientSetting.inputs[1].SetValue("")
			m, _ = update(m, m.saveClientSetting()())
			if m.snapshot.ClientSettings.TimeoutSeconds() != 45 || m.snapshot.ClientSettings.SubscriptionTimeoutSeconds != 0 {
				t.Fatal("clear-and-save did not reset the default timeout")
			}
			testTimeout := settings.DelayID
			openAdvanced(testTimeout)
			if m.form != clientPreferenceForm || m.clientSetting.inputs[4].Placeholder != "5" || m.clientSetting.inputs[4].Value() != "" {
				t.Fatal("unexpected manual timeout default")
			}
			m.clientSetting.inputs[4].SetValue("61")
			if m.saveClientSetting(); m.busy || m.failure == "" {
				t.Fatal("invalid manual timeout accepted")
			}
			m.clientSetting.inputs[4].SetValue("12")
			m, _ = update(m, m.saveClientSetting()())
			if m.focus != settings.AdvancedID || m.snapshot.ClientSettings.DelayTimeoutSeconds() != 12 || m.snapshot.ClientSettings.TimeoutSeconds() != 45 {
				t.Fatal("manual timeout affected subscription settings")
			}
			openAdvanced(testTimeout)
			m.clientSetting.inputs[4].SetValue("")
			m, _ = update(m, m.saveClientSetting()())
			if m.snapshot.ClientSettings.DelayTimeoutSeconds() != 5 {
				t.Fatal("failed to restore default timeout")
			}
			delay := settings.DelayID
			openAdvanced(delay)
			m.clientSetting.inputs[3].SetValue("https://example.invalid/test")
			m, _ = update(m, special(tea.KeyEscape))
			if m.form != "" || m.focus != settings.AdvancedID || m.snapshot.ClientSettings.DelayURL() != controller.DefaultProxyDelayURL {
				t.Fatal("Cancel lost the opener or wrote the draft")
			}

		})
	}
}

func TestProxyDelaySamplesFollowChangedAppSettingWithoutLosingLocation(t *testing.T) {
	m, _ := proxiesModel(t, 150, 34)
	m.focus = "node.0.1"
	const target = "https://probe.test/new"
	leaf := m.snapshot.Proxies["HK 01"]
	leaf.History = []controller.ProxyHistory{{Time: time.Now(), Delay: 999}}
	leaf.DelayByURL = map[string]controller.ProxyURLHistory{
		target:                          {History: []controller.ProxyHistory{{Time: time.Now(), Delay: 71}}},
		controller.DefaultProxyDelayURL: {History: []controller.ProxyHistory{{Time: time.Now(), Delay: 37}}},
	}
	m.snapshot.Proxies["HK 01"] = leaf
	setProxyTestMeasurement(t, &m, "PROXY", "HK 01", controller.ProxyDelay{State: "success", Delay: 19, URL: controller.DefaultProxyDelayURL})
	if got := m.proxyFrame().Delay("PROXY", "HK 01").Result.Delay; got != 19 {
		t.Fatalf("fixture expected manual sample, got %d", got)
	}
	m.snapshot.ClientSettings.ManualDelayURL = target
	m.syncProxies()
	if result := m.proxyFrame().Delay("PROXY", "HK 01").Result; result.Delay != 71 || result.URL != target {
		t.Fatalf("wrong URL history after preference change: %+v", result)
	}
	if m.focus != "node.0.1" || m.proxies.ActiveGroup != "PROXY" || len(m.proxies.Latency.Samples) != 0 {
		t.Fatal("URL update lost browsing context or retained inapplicable samples")
	}
	m.snapshot.ClientSettings.ManualDelayURL = "https://probe.test/unused"
	m.syncProxies()
	if result := m.proxyFrame().Delay("PROXY", "HK 01").Result; result.State != "" || result.Delay != 0 {
		t.Fatalf("aggregate core history was incorrectly shown for a different endpoint: %+v", result)
	}
}

func TestClientSettingFocusAndResize(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		for id, keys := range clientSettings {
			m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
			m.locale = i18n.New(lang)
			m.page, m.focus, m.width, m.height = "settings", id, 40, 24
			m.openClientSetting(id)
			m.layout()
			first, second := string(keys[0]), string(keys[1])
			if m.inputFocus != first || m.ctrlCHasDraft() {
				t.Fatal("wrong initial draft or focus")
			}
			save := findTarget(t, m, formSubmitID)
			m, _ = update(m, special(tea.KeyTab))
			if m.inputFocus != second || m.View().Cursor == nil || save != findTarget(t, m, formSubmitID) {
				t.Fatalf("%s/%s: focus or buttons moved unexpectedly", lang, id)
			}
			m, _ = update(m, paste("17"))
			if !m.ctrlCHasDraft() {
				t.Fatal("timeout-only draft not detected")
			}
			m, _ = update(m, tea.WindowSizeMsg{Width: 22, Height: 9})
			m, _ = update(m, paste("99"), special(tea.KeyEnter))
			m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
			if m.inputFocus != second || m.clientSetting.inputs[1].Value() != "17" || m.busy {
				t.Fatal("hidden form consumed input or lost draft")
			}
			for _, want := range []string{second + ".clear", formCancelID, formSubmitID} {
				m, _ = update(m, special(tea.KeyTab))
				if m.inputFocus != want {
					t.Fatalf("focus %s, want %s", m.inputFocus, want)
				}
			}
			m, _ = update(m, shiftTab(), special(tea.KeyEnter))
			if m.form != "" || m.focus != settings.AdvancedID || m.snapshot.ClientSettings != (prefs.ClientSettings{}) {
				t.Fatal("cancel failed to restore the row")
			}
		}
	}
}

func TestPreferenceHelpUsesEditingFocus(t *testing.T) {
	for _, id := range []string{settings.SubscriptionsID, settings.DelayID, "editor.configure"} {
		t.Run(id, func(t *testing.T) {
			m := settingsTooltipModel()
			if _, ok := clientSettings[id]; ok {
				m.focus = id
				m.openClientSetting(id)
				m.layout()
			} else {
				m.focus = id
				m.layout()
				m, _ = update(m, special(tea.KeyEnter))
			}
			first := m.inputFocus
			icon := findTarget(t, m, layout.TooltipPrefix+first)
			save := findTarget(t, m, formSubmitID)
			m, _ = update(m, key("?"))
			if m.textFormInput(first).Value() != "?" || m.tooltip.open != "" {
				t.Fatal("editing intercepted a question mark")
			}
			m, _ = update(m, special(tea.KeyF1))
			if m.tooltip.open != icon.ID || m.tooltip.bounds.W == 0 {
				t.Fatalf("F1 did not open %s", icon.ID)
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.tooltip.open != "" || m.inputFocus != first || m.form == "" {
				t.Fatal("Escape should dismiss only the help")
			}
			m, _ = update(m, tea.MouseMotionMsg{X: icon.X, Y: icon.Y})
			m, _ = update(m, m.tooltip.generation)
			if m.tooltip.open != icon.ID || m.inputFocus != first || save != findTarget(t, m, formSubmitID) {
				t.Fatal("hover did not show help in place")
			}
			m, _ = update(m, special(tea.KeyTab))
			if m.inputFocus != first+".clear" || m.tooltip.open == icon.ID {
				t.Fatal("help should not add a Tab stop")
			}
		})
	}
}

func TestPreferenceRangesStayInHelpAndErrorsStayWithFields(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		for id, keys := range clientSettings {
			m := settingsTooltipModel()
			m.locale = i18n.New(lang)
			m.openClientSetting(id)
			maximum, fallback := 300, 45
			if id == settings.DelayID {
				maximum, fallback = 60, 5
			}
			rule := m.tr("settings.app.timeoutRange", maximum, fallback)
			m.focusFormInput(string(keys[1]))
			for _, size := range [][2]int{{120, 32}, {80, 24}, {40, 16}, {32, 14}, {24, 11}} {
				m.width, m.height = size[0], size[1]
				m.failure = ""
				m.layout()
				assertCanvas(t, m.screen, m.width, m.height)
				second := findTarget(t, m, string(keys[1]))
				help := findTarget(t, m, layout.TooltipPrefix+second.ID)
				if help.Tooltip.Text != rule || strings.Contains(ansi.Strip(m.screen), "1–") {
					t.Fatalf("%s %s %v: ranges belong in the field's help: %q\n%s", lang, id, size, help.Tooltip.Text, ansi.Strip(m.screen))
				}
				for _, key := range keys {
					m.clientSetting.invalid, m.failure = string(key), "Check value"
					m.layout()
					field := findTarget(t, m, string(key))
					feedback := field.Y + field.H
					if !strings.Contains(ansi.Strip(strings.Split(m.screen, "\n")[feedback]), m.failure) || findTarget(t, m, formCancelID).Y <= feedback {
						t.Fatalf("error detached from %s:\n%s", key, ansi.Strip(m.screen))
					}
				}
			}
		}
	}
}

func TestAdvancedSettingsKeepUnitsAndFeedbackVisible(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		m := settingsTooltipModel()
		m.page, m.focus, m.locale = "settings", settings.AdvancedID, i18n.New(lang)
		m.openAdvancedSettings()
		id := string(prefs.SubscriptionTimeout)
		m.focusFormInput(id)
		m.textFormInput(id).SetValue("301")
		m.saveClientSetting()
		if m.clientSetting.invalid != id || m.failure == "" {
			t.Fatal("invalid timeout was accepted")
		}
		for _, size := range [][2]int{{120, 32}, {80, 24}, {40, 16}, {36, 14}, {24, 14}, {120, 14}, {80, 24}} {
			m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			hit := findTarget(t, m, id)
			rows := strings.Split(ansi.Strip(m.screen), "\n")
			value := ansi.Cut(rows[hit.Y+hit.H/2], hit.X, hit.X+hit.W)
			if !strings.Contains(value, "301") || !strings.HasSuffix(value, m.tr("profile_settings.seconds")+" │") {
				t.Fatalf("%s %v: timeout or unit displaced: %q", lang, size, value)
			}
			y := hit.Y + hit.H
			feedback := strings.TrimSpace(ansi.Cut(rows[y], hit.X, hit.X+hit.W))
			if feedback == "" || !strings.HasPrefix(m.failure, strings.TrimSuffix(feedback, "…")) ||
				findTarget(t, m, string(prefs.ManualDelayEndpoint)).Y <= y || findTarget(t, m, formSubmitID).Y <= y {
				t.Fatalf("%s %v: feedback or actions overlapped: %s", lang, size, ansi.Strip(m.screen))
			}
		}
	}
}
