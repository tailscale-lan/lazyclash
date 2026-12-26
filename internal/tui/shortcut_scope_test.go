package tui

import (
	"errors"
	"testing"
	"time"

	bubbleskey "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func TestShortcutBindingsFollowActivePageAndLayer(t *testing.T) {
	check := func(m *Model, want bool, msgs ...tea.KeyPressMsg) {
		t.Helper()
		hints := m.contextHints()
		for _, k := range msgs {
			if bubbleskey.Matches(k, hints...) != want {
				t.Fatalf("%s/%s: expected key %q present=%v in %q", m.page, m.focus, k.String(), want, hints.String())
			}
		}
	}
	m := connectionsModel(t, &fakeBackend{})
	check(&m, true, key("p"), key("/"), key("s"), key("v"), key("x"), special(tea.KeyEnter))
	m, _ = update(m, key("/"))
	check(&m, false, key("p"), key("/"), key("s"), key("v"), key("x"))
	check(&m, true, special(tea.KeyEnter), special(tea.KeyEscape))
	m.sidebarOpen = true
	if got := m.contextHelp(); got != m.tr("navigation.drawer") {
		t.Fatalf("drawer left editor hints behind: %s", got)
	}
	m.notification.Panel.Open = true
	if got := m.contextHelp(); got != m.tr("notification.hints.detail") {
		t.Fatalf("notification inherited drawer hints: %s", got)
	}
	m, _ = proxiesModel(t, 120, 32)
	check(&m, true, key("T"), tea.KeyPressMsg{Code: 't', Mod: tea.ModShift})
	check(&m, false, key("t"))
	m.focus = "node.0.1"
	check(&m, true, key("t"), key("T"))
	m = rulesModel(t, &fakeBackend{})
	m.snapshot.Mode.Actual = "rule"
	m.snapshot.Groups = []controller.Group{{Name: "PROXY", Type: "Selector"}}
	m.focus = "rule.0"
	check(&m, true, special(tea.KeyRight), key("/"))
	m.focus = "rule.1"
	check(&m, false, special(tea.KeyRight))
	m.focus = "rules.providers"
	if m.pageHeader().enabled(m.focus) {
		check(&m, true, key("c"), special(tea.KeyEnter))
		m, _ = update(m, key("c"))
		if m.page != "connections" {
			t.Fatal("the rule source hint did not lead to actual connections")
		}
	}
	m = runtimeModel(t, &fakeBackend{})
	m.page, m.focus = "logs", "logs.list"
	m.runtime.active = true
	m.logs.Connected(time.Unix(1, 0))
	reconnect := tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}
	check(&m, false, reconnect)
	check(&m, true, key("/"), key("f"))
	m.logs.StartReconnect(errors.New("stream interrupted"))
	check(&m, true, reconnect)
}

func TestHoldingRefreshDoesNotCancelAnActiveRead(t *testing.T) {
	for _, page := range []string{"logs", "rules"} {
		m := emptyStreamModel(t, "en", page)
		m.enterContent()
		m.layout()
		k := tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}
		m, _ = update(m, k)
		rules, stream := m.rules.Generation, m.runtime.generation
		k.IsRepeat = true
		m, _ = update(m, k)
		if rules != m.rules.Generation || stream != m.runtime.generation {
			t.Fatalf("holding Ctrl+R on %s restarted the request", page)
		}
		m, _ = update(m, key("/"))
		m, _ = update(m, tea.KeyPressMsg{Code: 'g', Text: "g", IsRepeat: true})
		if input, _, editing := m.activeInputField(); !editing || input.Value() != "g" {
			t.Fatalf("refresh shortcut intercepted text input on %s", page)
		}
	}
}

func TestFooterOrderingDoesNotMutatePageBindings(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	o := m.dashboardOptions()
	o.Hints = m.contextHints()
	before := o.Hints.String()
	o.Width = 40
	dashboardKeyHints(o)
	if after := o.Hints.String(); before != after {
		t.Fatalf("footer rearranged the page hints: %q -> %q", before, after)
	}
}
