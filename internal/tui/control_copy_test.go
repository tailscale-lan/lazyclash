package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func openControlCopyTest(t *testing.T, b *fakeBackend) Model {
	t.Helper()
	m := focusedPortsEntry(b, 120, 45)
	m, cmd := clickTarget(t, m, "settings.externalControl")
	m, _ = update(m, actionCmd(t, cmd)())
	return m
}

func requireCopyNotification(t *testing.T, m Model, message string) notice.Item {
	t.Helper()
	index := m.notification.copyNotificationIndex()
	if index < 0 {
		t.Fatal("missing copy notification")
	}
	item := m.notification.Items[index]
	if item.Kind != "done" || item.Message != message || item.Details != "" {
		t.Fatal("copy notification should report only the clipboard request")
	}
	for _, card := range m.notification.Overlays {
		if card.ItemID == item.ID && slices.Contains(card.IDs, item.ID) {
			return item
		}
	}
	t.Fatalf("%dx%d: copy notification was not fully visible (%d cards)", m.width, m.height, len(m.notification.Overlays))
	return notice.Item{}
}

func TestExternalControlCopiesOnlyTheRequestedSavedAddress(t *testing.T) {
	saved := app.RuntimeSettings{ControllerPort: 9097}
	saved.HTTPSAddress = "[::1]:9443"
	const secret = "private-copy-test-value"
	var reads []string
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true},
		getSettings: func(context.Context) (app.RuntimeSettings, error) { return saved, nil },
		getControlAddress: func(_ context.Context, original app.RuntimeSettings, https bool) (string, error) {
			if original != saved {
				t.Fatal("address lookup used an edited draft")
			}
			if https {
				reads = append(reads, "https")
				return "https://[::1]:9443", nil
			}
			reads = append(reads, "http")
			return "http://127.0.0.1:9097", nil
		},
		getControlSecret: func(_ context.Context, original app.RuntimeSettings) (string, error) {
			if original != saved {
				t.Fatal("secret lookup used an edited draft")
			}

			return secret, nil
		},
	}
	m := openControlCopyTest(t, b)
	m.activateNetwork("ports.tlsSection")
	// Keep an unrelated, unsubmitted edit throughout all three copy operations.
	m.network.Field("ports.cert").SetValue("draft.crt")
	for _, tc := range []struct{ action, read, value string }{
		{"ports.copyHTTPControl", "http", "http://127.0.0.1:9097"},
		{"ports.copyHTTPSControl", "https", "https://[::1]:9443"},
	} {
		m.network.Focus = tc.action
		m.layout()
		if len(reads) != 0 {
			t.Fatal("focusing a copy button read a saved value")
		}
		cmd := m.networkKey(special(tea.KeyEnter))
		if cmd == nil {
			t.Fatal("no clipboard request")
		}
		reply := cmd().(controlCopyMsg)
		m, cmd = update(m, reply)
		if actionCmd(t, cmd)() != tea.SetClipboard(tc.value)() || len(reads) != 1 || reads[0] != tc.read {
			t.Fatalf("%s did not copy the requested value", tc.action)
		}
		requireCopyNotification(t, m, m.tr("notification.copyRequested"))
		if m.network.Field("ports.cert").Value() != "draft.crt" ||
			strings.Contains(m.message+m.failure+m.network.Problem, secret) {
			t.Fatal("copy feedback exposed a credential or discarded the draft")
		}
		reads = nil
	}
}

func TestExternalControlDropsFailedCancelledAndStaleCopies(t *testing.T) {
	const secret = "private-failure-fixture"
	for _, reason := range []string{"read error", "cancel", "generation", "new request", "closed"} {
		t.Run(reason, func(t *testing.T) {
			b := &fakeBackend{snapshot: app.Snapshot{Installed: true}, getControlAddress: func(context.Context, app.RuntimeSettings, bool) (string, error) {
				if reason == "read error" {
					return secret, errors.New(secret)
				}
				return secret, nil
			}}
			m := openControlCopyTest(t, b)
			request := m.activateNetwork("ports.copyHTTPControl")
			reply := request().(controlCopyMsg)
			switch reason {
			case "cancel":
				m.networkKey(special(tea.KeyEscape))
			case "generation":
				m.snapshot.Generation += "-new"
			case "new request":
				m.newJob("ports-load")
			case "closed":
				m.network.Open = false
			}
			if cmd := m.acceptControlCopy(reply); cmd != nil || m.notification.copyNotificationIndex() >= 0 {
				t.Fatal("invalid clipboard write or receipt")
			}
			m.layout()
			if strings.Contains(m.screen+m.network.Problem+m.message+m.failure, secret) {
				t.Fatal("credential escaped through error feedback")
			}
			if reason == "read error" && m.network.Problem != m.tr("access.controlCopyFailed") {
				t.Fatal("missing copy failure feedback")
			}
		})
	}
}

func TestCredentialEditorDisplaysAndCopiesCurrentField(t *testing.T) {
	const stored, replacement = "demo:stored@value", "demo:changed@value"
	for _, kind := range []string{"control", "auth"} {
		t.Run(kind, func(t *testing.T) {
			b := &fakeBackend{snapshot: settingsTestSnapshot()}
			reads := 0
			b.getControlSecret = func(context.Context, app.RuntimeSettings) (string, error) {
				reads++
				return stored, nil
			}
			b.getAuthEditor = func(context.Context, app.RuntimeSettings, string) (app.ProxyAuthSettings, map[string]string, error) {
				reads++
				return app.ProxyAuthSettings{Usernames: []string{"desktop", "tablet"}}, map[string]string{"desktop": "first-password", "tablet": stored}, nil
			}
			field, copyID := "ports.secret", "ports.copyControlSecret"
			var m Model
			if kind == "control" {
				m = openControlCopyTest(t, b)
				if _, changed := m.networkEditor().AccessProposal(); changed {
					t.Fatal("opening the editor changed the saved key")
				}
			} else {
				m = openProxyAuthFixture(t, b, 160, 45)
				field, copyID = network.AuthRowID("password", 1), network.AuthRowID("copy", 1)
				if !strings.Contains(m.screen, "first-password") || m.network.AuthChanged("") {
					t.Fatal("opening the editor changed an account or omitted its saved password")
				}
			}
			if reads != 1 || m.network.Field(field).Value() != stored || !strings.Contains(m.screen, stored) {
				t.Fatal("saved credential was not loaded and shown at entry")
			}
			copyButton, cancel := findTarget(t, m, copyID), findTarget(t, m, "ports.cancel")
			m, cmd := click(m, copyButton)
			if actionCmd(t, cmd)() != tea.SetClipboard(stored)() {
				t.Fatal("copy did not use the saved value in the field")
			}
			message := m.tr("notification.copyRequested")
			first := requireCopyNotification(t, m, message)
			if first.Started.IsZero() || findTarget(t, m, copyID) != copyButton || findTarget(t, m, "ports.cancel") != cancel {
				t.Fatal("the visible toast should start its timer without moving the dialog actions")
			}
			m, _ = clickTarget(t, m, field+".clear")
			m, _ = update(m, tea.PasteMsg{Content: replacement})
			m, cmd = clickTarget(t, m, copyID)
			if reads != 1 || actionCmd(t, cmd)() != tea.SetClipboard(replacement)() || !strings.Contains(ansi.Strip(m.screen), replacement) {
				t.Fatalf("copy did not use the visible edit: reads=%d, cmd=%t, visible=%t, correct input=%t", reads, cmd != nil, strings.Contains(ansi.Strip(m.screen), replacement), m.network.Field(field).Value() == replacement)
			}
			m, _ = update(m, notice.Expired{ID: first.ID, Generation: first.Generation})
			second := requireCopyNotification(t, m, message)
			if second.ID != first.ID || second.Generation == first.Generation {
				t.Fatal("a repeated copy should renew the same toast")
			}
			m, _ = update(m, notice.Expired{ID: second.ID, Generation: second.Generation})
			if strings.Contains(m.screen, message) || m.notification.copyNotificationIndex() >= 0 || findTarget(t, m, copyID) != copyButton || findTarget(t, m, "ports.cancel") != cancel {
				t.Fatal("the toast should expire while the editor stays open")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.network.Open || m.network.Access.Inputs != nil || m.network.Access.Auth.Rows != nil || strings.Contains(m.screen, replacement) {
				t.Fatal("closing the editor retained credentials")
			}
		})
	}
}

func TestCredentialEditorDropsStaleLoad(t *testing.T) {
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	m := focusedPortsEntry(b, 120, 45)
	m, cmd := clickTarget(t, m, "settings.externalControl")
	reply := actionCmd(t, cmd)()
	m.snapshot.Generation += "-new"
	m, _ = update(m, reply)
	if m.network.Step != "load-error" || strings.Contains(m.screen, "example-api-key") {
		t.Fatal("stale credentials reached the editor")
	}
}

func TestCredentialEditorDropsFailedDraftWhenGenerationChanges(t *testing.T) {
	for _, kind := range []string{"control", "auth"} {
		t.Run(kind, func(t *testing.T) {
			b := &fakeBackend{snapshot: settingsTestSnapshot()}
			var m Model
			if kind == "control" {
				m = openControlCopyTest(t, b)
			} else {
				m = openProxyAuthFixture(t, b, 160, 45)
			}
			m.network.RecordApply(app.RuntimeSettingsResult{}, false)
			m.snapshot.Generation += ".replacement"
			m.layout()
			if m.network.Step != "load-error" || m.network.Access.Inputs != nil || m.network.Access.Auth.Rows != nil || m.network.Access.SavedSecret != "" {
				t.Fatal("stale credentials survived on the failed result screen")
			}
			if cmd := m.activateNetwork("ports.retry"); cmd == nil || m.network.Step != "loading" || m.job != "ports-load" {
				t.Fatal("retry must reload the new generation before allowing an edit")
			}
			m.cancel()
		})
	}
}
