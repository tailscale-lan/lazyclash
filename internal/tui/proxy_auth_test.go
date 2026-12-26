package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func openProxyAuthFixture(t *testing.T, b *fakeBackend, width, height int) Model {
	t.Helper()
	m := focusedPortsEntry(b, width, height)
	m.focus = "settings.proxyAuth"
	// Enter through the focused setting, including the single-column viewport.
	m.revealContentFocus()
	m.layout()
	m, cmd := update(m, special(tea.KeyEnter))
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.network.Open || m.network.Kind != "auth" || m.network.Step != "edit" {
		t.Fatal("settings did not open the account editor")
	}
	return m
}

func TestProxyAuthLayoutKeepsFieldsAndRemoveWithTheirAccount(t *testing.T) {
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	b.getProxyAuth = func(context.Context) (app.ProxyAuthSettings, error) {
		return app.ProxyAuthSettings{Usernames: []string{"desktop", "tablet"}}, nil
	}
	m := openProxyAuthFixture(t, b, 160, 45)
	for _, width := range []int{72, 30} {
		doc, _, _ := m.networkDocument(width)
		previousBottom := 0
		for i := range 2 {
			hits := Model{targets: doc.Targets}
			name := findTarget(t, hits, network.AuthRowID("username", i))
			password := findTarget(t, hits, network.AuthRowID("password", i))
			copyButton := findTarget(t, hits, network.AuthRowID("copy", i))
			remove := findTarget(t, hits, network.AuthRowID("remove", i))
			if name.H != 3 || password.H != 3 || name.Y <= previousBottom {
				t.Fatalf("width %d: account %d frames overlap or lack borders", width, i)
			}
			if width == 72 {
				if name.Y != password.Y || password.X <= name.X+name.W || copyButton.X <= password.X+password.W || copyButton.Y != password.Y+1 {
					t.Fatalf("wide form lost its side-by-side fields and password copy action: %v %v %v", name, password, copyButton)
				}
			} else if name.X != password.X || password.Y <= name.Y+name.H || copyButton.Y < password.Y+password.H {
				t.Fatalf("narrow form lost its stacked fields or trailing actions: %v %v %v", name, password, copyButton)
			}
			if copyButton.W != 4 || copyButton.Tooltip.MessageKey != "tooltip.copy" || !copyButton.Tooltip.OnFocus {
				t.Fatalf("width %d: missing password copy icon or explanation", width)
			}
			if remove.Y != copyButton.Y || remove.X != copyButton.X+copyButton.W+1 {
				t.Fatalf("width %d: Copy and Remove should have one cell between their targets", width)
			}
			previousBottom = max(password.Y+password.H-1, remove.Y)
		}
		assertRegions(t, doc.Targets, width, len(doc.Lines))
	}
	for _, size := range [][2]int{{160, 45}, {40, 16}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m.network.Focus, m.network.Reveal = network.AuthRowID("password", 0), true
		m.layout()
		for _, action := range []string{"copy", "remove"} {
			m, _ = update(m, special(tea.KeyTab))
			if want := network.AuthRowID(action, 0); m.network.Focus != want || !hasAction(m.targets, want) {
				t.Fatalf("%v: Tab from the password should reveal %s in reading order", size, action)
			}
			if action == "copy" {
				m = finishFocusTooltip(t, m)
				if m.tooltip.open != m.network.Focus || tooltipAnchor(m.tooltip.anchors, m.network.Focus).Tooltip.Text != m.tr("tooltip.copy") {
					t.Fatalf("%v: keyboard focus did not identify the password copy action", size)
				}
			}
		}
		m, _ = update(m, shiftTab())
		if m.network.Focus != network.AuthRowID("copy", 0) {
			t.Fatalf("%v: Shift+Tab from Remove should return to Copy", size)
		}
	}
}

func TestProxyAuthModalReviewsAccountChangesAndPreservesPasswords(t *testing.T) {
	const newPassword = "example:secret with spaces"
	saved := app.ProxyAuthSettings{Usernames: []string{"alice", "bob", "charlie"}}
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	b.getProxyAuth = func(context.Context) (app.ProxyAuthSettings, error) { return saved, nil }
	var users []app.ProxyAuthUser
	b.prepareProxyAuth = func(_ context.Context, original app.ProxyAuthSettings, proposed []app.ProxyAuthUser, _ string) (app.RuntimeSettingsPlan, error) {
		if !slices.Equal(original.Usernames, saved.Usernames) {
			t.Fatal("preflight lost the original account list")
		}
		users = slices.Clone(proposed)
		return app.RuntimeSettingsPlan{Changed: true, Active: true, RestartRequired: true}, nil
	}
	applies := 0
	b.applySettings = func(context.Context, app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
		applies++
		return app.RuntimeSettingsResult{Changed: true, HotApplied: true}, nil
	}
	m := openProxyAuthFixture(t, b, 120, 38)
	m.network.Field(network.AuthRowID("username", 0)).SetValue("alice-work")
	m.network.Field(network.AuthRowID("password", 1)).SetValue(newPassword)
	m, _ = click(m, findTarget(t, m, network.AuthRowID("remove", 2)))
	m, _ = clickTarget(t, m, network.AuthAddID)
	m, _ = update(m, paste("dana"), special(tea.KeyTab))
	m, _ = update(m, tea.PasteMsg{Content: newPassword})
	if m.network.Focus != network.AuthRowID("password", 2) || !strings.Contains(ansi.Strip(m.screen), newPassword) {
		t.Fatal("new account password was not visible in its focused field")
	}
	for attempt := 0; attempt < 2; attempt++ {
		var cmd tea.Cmd
		m, cmd = clickTarget(t, m, "ports.save")
		m, _ = update(m, actionCmd(t, cmd)())
		want := []app.ProxyAuthUser{
			{OriginalUsername: "alice", Username: "alice-work"}, {OriginalUsername: "bob", Username: "bob", Password: newPassword}, {Username: "dana", Password: newPassword},
		}
		if !slices.Equal(users, want) || applies != 0 || m.network.Step != "review" || m.network.Focus != "ports.back" {
			t.Fatal("review did not keep the multi-user proposal separate from apply")
		}
		doc, _, _ := m.networkDocument(74)
		review := strings.Join(strings.Fields(ansi.Strip(strings.Join(doc.Lines, " "))), " ")
		for _, label := range []string{"access.authRenamed", "access.authPasswordChanged", "access.authAdded", "access.authRemoved", "access.authManagedHint"} {
			if !strings.Contains(review, m.tr(label)) {
				t.Fatalf("review omitted %s", label)
			}
		}
		if strings.Contains(review, newPassword) || strings.Contains(m.screen, newPassword) {
			t.Fatal("review exposed the password")
		}
		if attempt == 0 {
			m, _ = clickTarget(t, m, "ports.back")
		}
	}
	m, cmd := clickTarget(t, m, "ports.apply")
	m, _ = update(m, actionCmd(t, cmd)())
	if applies != 1 || !m.network.Applied || len(m.network.Access.Auth.Rows) != 0 || strings.Contains(m.screen, newPassword) {
		t.Fatal("apply failed to clear the credential draft")
	}
	if m.network.Open || m.focus != "settings.proxyAuth" {
		t.Fatal("did not return to the authentication row")
	}
}

func TestProxyAuthNarrowModalRevealsInvalidAccountAndDiscardsDraft(t *testing.T) {
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	want := []string{"one", "two", "three", "four", "five", "six"}
	b.getProxyAuth = func(context.Context) (app.ProxyAuthSettings, error) {
		return app.ProxyAuthSettings{Usernames: want}, nil
	}
	b.prepareProxyAuth = func(context.Context, app.ProxyAuthSettings, []app.ProxyAuthUser, string) (app.RuntimeSettingsPlan, error) {
		t.Fatal("invalid draft reached the backend")
		return app.RuntimeSettingsPlan{}, nil
	}
	m := openProxyAuthFixture(t, b, 40, 24)
	last := network.AuthRowID("username", len(want)-1)
	m.network.Field(last).SetValue(want[0])
	m.layout()
	m, _ = clickTarget(t, m, "ports.save")
	if m.network.Focus != last || !hasAction(m.targets, last) || m.network.Problem != m.tr("access.authDuplicate") || m.busy {
		t.Fatal("duplicate account did not reveal and focus its field on the narrow viewport")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.network.Open || len(m.network.Access.Auth.Rows) != 0 || m.focus != "settings.proxyAuth" {
		t.Fatal("cancelling retained an account draft or lost the setting focus")
	}
}

func TestProxyAuthBypassEditsIndependentlyAtBothWidths(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {40, 24}} {
		saved := app.ProxyAuthSettings{Usernames: []string{"desktop"}, SkipAuthPrefixes: "10.0.0.0/8"}
		b := &fakeBackend{snapshot: settingsTestSnapshot()}
		b.getProxyAuth = func(context.Context) (app.ProxyAuthSettings, error) { return saved, nil }
		const proposed = "192.168.1.5/32\nfd00::/64"
		calls := 0
		b.prepareProxyAuth = func(_ context.Context, _ app.ProxyAuthSettings, users []app.ProxyAuthUser, prefixes string) (app.RuntimeSettingsPlan, error) {
			calls++
			if prefixes != proposed || !slices.Equal(users, []app.ProxyAuthUser{{OriginalUsername: "desktop", Username: "desktop"}}) {
				t.Fatal("prefix-only edit changed credentials or lost normalized prefixes")
			}
			return app.RuntimeSettingsPlan{Changed: true}, nil
		}
		m := openProxyAuthFixture(t, b, size[0], size[1])
		if hasAction(m.targets, "ports.save") || slices.Contains(m.network.Controls, network.SkipAuthPrefixesID) {
			t.Fatal("unchanged form was reviewable or the collapsed field received focus")
		}
		m.network.Focus, m.network.Reveal = network.AuthBypassID, true
		m.layout()
		m, _ = update(m, special(tea.KeyEnter), special(tea.KeyTab))
		if m.network.Focus != network.SkipAuthPrefixesID || !hasAction(m.targets, network.SkipAuthPrefixesID) {
			t.Fatal("expanded exception list is unreachable")
		}
		area := m.network.Textarea(network.SkipAuthPrefixesID)
		area.SetValue("")
		m, _ = update(m, paste("not a prefix"))
		if hasAction(m.targets, "ports.save") || m.prepareNetwork() != nil {
			t.Fatal("invalid exception reached review")
		}
		area.SetValue("")
		m, _ = update(m, paste("fd00::12/64\n192.168.1.5\n192.168.1.5/32"))
		m, cmd := clickTarget(t, m, "ports.save")
		m = finishDirectSave(t, m, cmd)
		if calls != 1 || m.network.Access.Areas != nil {
			t.Fatal("saving the limited exemption list retained the credential draft")
		}
	}
}

func TestCopyDisplayedProxyAddressWithoutAccounts(t *testing.T) {
	for _, tc := range []struct {
		bind, address, notice string
	}{
		{"", "http://127.0.0.1:7897", "notification.copyRequested"},
		{"*", "http://<LAN IP>:7897", "access.copyTemplateRequested"},
	} {
		b := &fakeBackend{snapshot: settingsTestSnapshot()}
		saved := &b.snapshot.RuntimeSettings
		saved.AllowLAN, saved.BindAddress = tc.bind != "", tc.bind
		m := focusedPortsEntry(b, 120, 45)
		focusControl(&m, "settings.copyProxyAddress")
		hit := findTarget(t, m, m.focus)
		if hit.W != 4 || !hit.Tooltip.OnFocus || hit.Tooltip.Text != m.tr("tooltip.copy") {
			t.Fatal("plain address has the wrong copy hint")
		}
		m, cmd := click(m, hit)
		if actionCmd(t, cmd)() != tea.SetClipboard(m.locale.ProxyAddress(tc.address))() || m.network.Open {
			t.Fatal("clicking Copy should copy the displayed address directly")
		}
		requireCopyNotification(t, m, m.tr(tc.notice))
		m.snapshot.RuntimeSettings.MixedPort = 0
		m.layout()
		if hasAction(m.targets, "settings.copyProxyAddress") || m.copyProxyAddress() != nil {
			t.Fatal("copy offered without a proxy address")
		}
	}
}

func TestProxyAddressClipboardSelectsOnlyOnExplicitRequest(t *testing.T) {
	for _, names := range [][]string{{"desktop"}, {"desktop", "tablet"}} {
		for _, size := range [][2]int{{160, 45}, {40, 24}} {
			b := &fakeBackend{snapshot: settingsTestSnapshot()}
			b.snapshot.RuntimeSettings.ProxyUserCount = len(names)
			b.snapshot.RuntimeSettings.MixedPort = 7897
			b.getProxyAuth = func(context.Context) (app.ProxyAuthSettings, error) {
				return app.ProxyAuthSettings{Usernames: names}, nil
			}
			const credential = "private-copy-fixture"
			chosen := names[len(names)-1]
			address := "http://" + chosen + ":" + credential + "@<LAN IP>:7897"
			reads := 0
			b.getProxyAddress = func(_ context.Context, original app.ProxyAuthSettings, user string) (string, error) {
				reads++
				if !slices.Equal(original.Usernames, names) || user != chosen {
					t.Fatal("unexpected clipboard account")
				}
				return address, nil
			}
			m := focusedPortsEntry(b, size[0], size[1])
			focusControl(&m, "settings.copyProxyAddress")
			if reads != 0 || strings.Contains(m.screen, credential) {
				t.Fatal("render accessed a credential")
			}
			copyButton := findTarget(t, m, "settings.copyProxyAddress")
			m, _ = update(m, tea.MouseMotionMsg{X: copyButton.X, Y: copyButton.Y})
			m, _ = update(m, m.tooltip.generation)
			if m.tooltip.open != copyButton.ID || m.tooltip.bounds.W == 0 || copyButton.W != 4 || !copyButton.Tooltip.OnFocus || copyButton.Tooltip.Text != m.tr("settings.copyProxyAddress") || reads != 0 {
				t.Fatal("hover must explain that credentials will be copied before accessing them")
			}
			m, _ = update(m, special(tea.KeyEscape), special(tea.KeyF1))
			if m.tooltip.open != copyButton.ID || m.keyHints.generation != 0 || reads != 0 {
				t.Fatal("focused copy control lost its contextual help")
			}
			m, _ = update(m, special(tea.KeyEscape))
			cmd := m.copyProxyAddress()
			if cmd == nil {
				t.Fatal("copy action unavailable")
			}
			reply := cmd().(proxyCopyMsg)
			write := m.acceptProxyCopy(reply)
			if len(names) > 1 {
				m.layout()
				if reads != 0 || write != nil || !m.network.Open || !strings.Contains(ansi.Strip(m.screen), "tablet") || !hasAction(m.targets, network.CopyAccountID(1)) {
					t.Fatal("multiple accounts must be offered before reading a credential")
				}
				m, _ = update(m, special(tea.KeyTab))
				cmd = m.activateNetwork(m.network.Focus)
				if cmd == nil {
					t.Fatal("selecting an account did not request a copy")
				}
				reply = cmd().(proxyCopyMsg)
				write = m.acceptProxyCopy(reply)
			}
			m.layout()
			if m.network.Open || reads != 1 || write == nil || write() != tea.SetClipboard(m.locale.ProxyAddress(address))() || strings.Contains(m.screen, credential) {
				t.Fatal("copy did not isolate the selected credential or report the wildcard host")
			}
			requireCopyNotification(t, m, m.tr("access.copyTemplateRequested"))
			cmd = m.copyProxyAddress()
			stale := cmd().(proxyCopyMsg)
			m.abortLookup()
			if m.acceptProxyCopy(stale) != nil || m.network.Open {
				t.Fatal("stale copy produced a write or reopened the picker")
			}
		}
	}
}

func TestProxyAuthExceptionsFollowDraftCredentials(t *testing.T) {
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	m := openProxyAuthFixture(t, b, 160, 45)
	if m.network.Focus != network.AuthRowID("username", 0) || hasAction(m.targets, "ports.save") {
		t.Fatal("empty form should open on the first username")
	}
	m, _ = clickTarget(t, m, network.AuthBypassID)
	check := func(want bool) {
		t.Helper()
		if hasAction(m.targets, network.SkipAuthPrefixesID) != want || slices.Contains(m.network.Controls, network.SkipAuthPrefixesID) != want ||
			(m.network.Textarea(network.SkipAuthPrefixesID) != nil) != want {
			t.Fatalf("exception editor availability should be %t", want)
		}
	}
	edit := func(id, value string) {
		t.Helper()
		if m.network.Field(id).Value() != "" {
			id += ".clear"
		}
		m, _ = clickTarget(t, m, id)
		m, _ = update(m, tea.PasteMsg{Content: value})
	}
	check(false)
	m, _ = update(m, special(tea.KeyTab))
	if m.network.Focus != "ports.cancel" {
		t.Fatalf("Tab from read-only exceptions reached %s", m.network.Focus)
	}
	m, _ = update(m, shiftTab())
	if m.network.Focus != network.AuthBypassID {
		t.Fatal("Shift+Tab should return to the disclosure")
	}
	edit(network.AuthRowID("username", 0), "desktop")
	check(false)
	edit(network.AuthRowID("password", 0), "fixture-pass")
	check(true)
	edit(network.AuthRowID("username", 0), "invalid:name")
	check(false)
	edit(network.AuthRowID("username", 0), "desktop")
	m, _ = clickTarget(t, m, network.AuthAddID)
	edit(network.AuthRowID("username", 1), "tablet")
	check(true) // An incomplete second row leaves the first account valid.
	m, _ = clickTarget(t, m, "ports.save")
	if m.busy || m.network.Focus != network.AuthRowID("password", 1) {
		t.Fatal("saving should still validate the incomplete account")
	}
	edit(network.AuthRowID("password", 1), "fixture-pass")
	edit(network.AuthRowID("username", 1), "desktop")
	check(false)
	m, _ = click(m, findTarget(t, m, network.AuthRowID("remove", 1)))
	check(true)
	m, _ = click(m, findTarget(t, m, network.AuthRowID("remove", 0)))
	check(false)
}

func TestRemovingLastAccountKeepsSavedExceptions(t *testing.T) {
	const saved = "127.0.0.0/8\n::1/128"
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	b.getProxyAuth = func(context.Context) (app.ProxyAuthSettings, error) {
		return app.ProxyAuthSettings{Usernames: []string{"desktop"}, SkipAuthPrefixes: saved}, nil
	}
	b.prepareProxyAuth = func(_ context.Context, _ app.ProxyAuthSettings, users []app.ProxyAuthUser, prefixes string) (app.RuntimeSettingsPlan, error) {
		if len(users) != 0 || prefixes != saved {
			t.Fatal("removing the last account changed the saved exemption list")
		}
		current := b.snapshot.RuntimeSettings
		current.ProxyUserCount, current.SkipAuthPrefixes = 1, saved
		next := current
		next.ProxyUserCount = 0
		return app.RuntimeSettingsPlan{Current: current, Proposed: next, Changed: true}, nil
	}
	m := openProxyAuthFixture(t, b, 160, 45)
	m, _ = clickTarget(t, m, network.AuthBypassID)
	m, _ = update(m, special(tea.KeyTab), paste("invalid-range"))
	if hasAction(m.targets, "ports.save") {
		t.Fatal("an active invalid exemption list was reviewable")
	}
	m, _ = click(m, findTarget(t, m, network.AuthRowID("password", 0)+".clear"))
	if m.network.Textarea(network.SkipAuthPrefixesID) != nil || !strings.Contains(m.screen, m.tr("access.authBypassReadOnly")) {
		t.Fatal("clearing the saved user's password left the list editable")
	}
	m, _ = update(m, paste("fixture-password"))
	if !strings.Contains(m.network.Textarea(network.SkipAuthPrefixesID).Value(), "invalid-range") {
		t.Fatal("restoring the account lost the unsaved exemption draft")
	}
	m, _ = click(m, findTarget(t, m, network.AuthRowID("remove", 0)))
	for _, size := range [][2]int{{40, 24}, {160, 45}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		doc, _, _ := m.networkDocument(m.network.Viewport.Width())
		body := ansi.Strip(strings.Join(doc.Lines, "\n"))
		if hasAction(doc.Targets, network.SkipAuthPrefixesID) || strings.Contains(body, "invalid-range") || !strings.Contains(body, "127.0.0.0/8") || !strings.Contains(body, "::1/128") {
			t.Fatalf("%v: removing the last account should show the saved networks read-only", size)
		}
	}
	m, cmd := clickTarget(t, m, "ports.save")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.network.Focus != "ports.back" || !strings.Contains(m.screen, m.tr("ports.lastUser")) || strings.Contains(m.screen, m.tr("access.authPrefixRemoved")) {
		t.Fatal("review should describe the account removal")
	}
	m, cmd = clickTarget(t, m, "ports.apply")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.network.Open || m.focus != "settings.proxyAuth" || m.network.Result.Settings.SkipAuthPrefixes != saved {
		t.Fatal("saving the account removal did not preserve the stored networks")
	}
}
