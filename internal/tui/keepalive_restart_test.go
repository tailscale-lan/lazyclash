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
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func (f *fakeBackend) SaveCoreSettings(ctx context.Context, edit app.CoreSettingsEdit, confirmation *app.CoreRestartConfirmation) (*app.CoreRestartConfirmation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if edit.Generation != f.snapshot.Generation {
		return nil, errors.New("the settings changed")
	}
	if edit.DNS != nil {
		f.snapshot.DNSOverride = *edit.DNS
		return nil, nil
	}
	next, err := f.snapshot.CoreSettings.WithKeepAlive(*edit.KeepAlive)
	f.snapshot.CoreSettings = next
	return nil, err
}

type coreEditBackend struct {
	*fakeBackend
	restart           bool
	requests, commits int
	reject            error
}

func (b *coreEditBackend) SaveCoreSettings(ctx context.Context, edit app.CoreSettingsEdit, confirmation *app.CoreRestartConfirmation) (*app.CoreRestartConfirmation, error) {
	b.requests++
	if b.reject != nil {
		return nil, b.reject
	}
	if b.restart && confirmation == nil {
		return &app.CoreRestartConfirmation{}, nil
	}
	result, err := b.fakeBackend.SaveCoreSettings(ctx, edit, confirmation)
	if err == nil {
		b.commits++
	}
	return result, err
}

func coreEditorModel(t *testing.T, id string, restart bool) (Model, *coreEditBackend) {
	t.Helper()
	s := settingsTestSnapshot()
	s.Generation = "settings-editor"
	s.Service.Active = restart
	if restart {
		s.Service.State, s.Service.PID = "active", 4242
	}
	b := &coreEditBackend{fakeBackend: &fakeBackend{snapshot: s}, restart: restart}
	m := ready(b.fakeBackend)
	directionCleanup(t, &m)
	m.backend = b
	m.page, m.settings.Tab, m.focus, m.width, m.height = "settings", settings.Network, id, 160, 45
	m.layout()
	m, _ = clickTarget(t, m, id)
	if !m.network.Open || m.network.Focus != network.CoreEnabledID || m.busy {
		t.Fatal("core editor did not open on its first control")
	}
	return m, b
}

func submitCoreEdit(t *testing.T, m Model, button string) Model {
	t.Helper()
	m, cmd := clickTarget(t, m, button)
	if !m.busy || m.network.Step != "applying" {
		t.Fatal("save did not begin")
	}
	m, _ = update(m, profileJobMessage(t, cmd))
	return m
}

func TestKeepAliveRestartReviewFromSettings(t *testing.T) {
	m, b := coreEditorModel(t, network.KeepAliveID, true)
	if !slices.Equal(m.network.Controls, []string{network.CoreEnabledID, network.IdleID, network.IntervalID, "ports.cancel", "ports.save"}) {
		t.Fatalf("unexpected keyboard order: %v", m.network.Controls)
	}
	for _, v := range []string{"3", "11"} {
		m, _ = update(m, special(tea.KeyTab))
		m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
		m, _ = update(m, tea.PasteMsg{Content: v})
	}
	m = submitCoreEdit(t, m, "ports.save")
	if m.busy || !m.network.Open || m.network.Step != "review" || m.network.Focus != "ports.back" || b.commits != 0 {
		t.Fatal("restart did not wait for explicit confirmation")
	}
	for _, want := range []string{m.tr("settings.keepAliveRestartTitle"), m.tr("settings.seconds", "3"), m.tr("settings.seconds", "11"), m.tr("ports.restart_warning"), m.tr("ports.apply_restart")} {
		if !strings.Contains(ansi.Strip(m.screen), want) {
			t.Fatalf("confirmation lacks %q", want)
		}
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.network.Step != "edit" || m.network.Field(network.IdleID).Value() != "3" || m.network.Field(network.IntervalID).Value() != "11" || b.commits != 0 {
		t.Fatal("return to edit did not preserve timers")
	}
	m = submitCoreEdit(t, m, "ports.save")
	m, _ = update(m, special(tea.KeyEscape))
	if m.network.Step != "edit" || b.commits != 0 {
		t.Fatal("escape did not preserve the draft")
	}
	m = submitCoreEdit(t, m, "ports.save")
	m = submitCoreEdit(t, m, "ports.apply")
	if m.busy || m.network.Open || m.focus != network.KeepAliveID || b.commits != 1 || m.snapshot.CoreSettings.KeepAlive() != (mihomo.KeepAliveSettings{Enabled: true, Idle: "3", Interval: "11"}) {
		t.Fatal("core settings were not committed together once")
	}
}

func TestKeepAliveDisabledAndEmptyFieldsPreserveTimers(t *testing.T) {
	m, b := coreEditorModel(t, network.KeepAliveID, false)
	m.network.Field(network.IdleID).SetValue("17")
	m, _ = update(m, key(" "))
	if m.network.Field(network.IdleID) != nil || hasAction(m.targets, network.IntervalID) || !strings.Contains(ansi.Strip(m.screen), m.tr("settings.seconds", "15")) {
		t.Fatal("disabled fields are not read-only saved timers")
	}
	m, _ = update(m, key(" "))
	if m.network.Field(network.IdleID).Value() != "17" {
		t.Fatal("temporarily disabling the switch lost the draft")
	}
	m.network.Field(network.IdleID).SetValue("")
	m.network.Field(network.IntervalID).SetValue("0")
	m, _ = clickTarget(t, m, "ports.save")
	if m.network.Focus != network.IntervalID || m.network.Problem == "" || m.busy || b.requests != 0 {
		t.Fatal("invalid interval submitted")
	}
	m.network.Field(network.IntervalID).SetValue("009")
	m = submitCoreEdit(t, m, "ports.save")
	if m.network.Open || m.snapshot.CoreSettings.KeepAliveIdle != "15" || m.snapshot.CoreSettings.KeepAliveInterval != "9" || b.commits != 1 {
		t.Fatal("blank idle timer was not preserved")
	}
	m, _ = update(m, special(tea.KeyEnter), special(tea.KeyEnter))
	m = submitCoreEdit(t, m, "ports.save")
	if m.snapshot.CoreSettings.DisableKeepAlive != "on" || m.snapshot.CoreSettings.KeepAliveInterval != "9" || b.commits != 2 {
		t.Fatal("disable did not preserve timer values")
	}
}

func TestDNSOverrideEditor(t *testing.T) {
	m, b := coreEditorModel(t, network.DNSOverrideID, false)
	if hasAction(m.targets, network.NameserversID) || hasAction(m.targets, network.ModePrefix+"fake-ip") {
		t.Fatal("disabled settings exposed controls")
	}
	m, _ = update(m, special(tea.KeyEnter), special(tea.KeyTab), special(tea.KeyRight))
	if m.network.Focus != network.ModePrefix+"fake-ip" || m.network.Core.DNS.EnhancedMode != "" {
		t.Fatal("arrow selected instead of moving focus")
	}
	m, _ = update(m, special(tea.KeyEnter), special(tea.KeyTab))
	if m.network.Focus != network.IPv6Prefix {
		t.Fatalf("Tab did not advance to the IPv6 group: %s", m.network.Focus)
	}
	m, _ = clickTarget(t, m, network.IPv6Prefix+"off")
	m, _ = update(m, special(tea.KeyTab))
	if m.network.Focus != network.NameserversID {
		t.Fatal("Tab did not advance to DNS servers")
	}
	m, _ = update(m, shiftTab())
	if m.network.Focus != network.IPv6Prefix+"off" {
		t.Fatal("Shift+Tab did not focus the chosen IPv6 value")
	}
	m, _ = clickTarget(t, m, network.NameserversID)
	m, _ = update(m, paste("192.0.2.1\ninvalid upstream"))
	m, _ = clickTarget(t, m, "ports.save")
	if m.network.Focus != network.NameserversID || m.network.Problem == "" || b.requests != 0 || m.network.Textarea(network.NameserversID).LineCount() != 2 {
		t.Fatal("invalid DNS draft escaped the dialog")
	}
	const servers = "192.0.2.1\nhttps://dns.example/dns-query#DIRECT"
	m.network.Textarea(network.NameserversID).SetValue(servers)
	b.reject = errors.New("rejected DNS configuration")
	m = submitCoreEdit(t, m, "ports.save")
	if !m.network.Open || m.network.Step != "edit" || m.network.Problem == "" || m.network.Textarea(network.NameserversID).Value() != servers {
		t.Fatal("rejected reload lost the draft")
	}
	b.reject = nil
	m = submitCoreEdit(t, m, "ports.save")
	want := mihomo.DNSOverride{Enabled: true, EnhancedMode: "fake-ip", IPv6: "off", Nameservers: servers}
	if m.network.Open || m.focus != network.DNSOverrideID || b.commits != 1 || m.snapshot.DNSOverride != want || strings.Contains(m.screen, "dns.example") {
		t.Fatal("DNS save did not return to its summary")
	}
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = clickTarget(t, m, network.CoreEnabledID)
	m = submitCoreEdit(t, m, "ports.save")
	want.Enabled = false
	if m.snapshot.DNSOverride != want || b.commits != 2 {
		t.Fatal("disabling DNS lost the saved fields")
	}
	m, _ = update(m, special(tea.KeyEnter), special(tea.KeyEnter))
	if m.network.Textarea(network.NameserversID).Value() != servers {
		t.Fatal("re-enabled editor lost its saved DNS")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.network.Open || m.snapshot.DNSOverride != want || b.commits != 2 {
		t.Fatal("cancel changed DNS")
	}
}

func TestDNSOverrideReviewRequiresExplicitConfirmation(t *testing.T) {
	m, b := coreEditorModel(t, network.DNSOverrideID, true)
	m, _ = update(m, special(tea.KeyEnter))
	m.network.Textarea(network.NameserversID).SetValue("https://example.invalid/private-path")
	m = submitCoreEdit(t, m, "ports.save")
	if m.network.Step != "review" || m.network.Focus != "ports.back" || strings.Contains(m.screen, "private-path") || b.commits != 0 {
		t.Fatal("restart confirmation was unsafe or disclosed a private server path")
	}
	m, _ = update(m, shiftTab())
	if m.network.Focus != "ports.apply" {
		t.Fatal("reverse footer traversal broke")
	}
	m = submitCoreEdit(t, m, "ports.apply")
	if m.network.Open || !m.snapshot.DNSOverride.Enabled || b.commits != 1 {
		t.Fatal("confirmed DNS edit failed")
	}
}

func TestCoreEditorRejectsAReplacedGeneration(t *testing.T) {
	for _, review := range []bool{false, true} {
		m, b := coreEditorModel(t, network.DNSOverrideID, review)
		m, _ = update(m, special(tea.KeyEnter))
		m.network.Textarea(network.NameserversID).SetValue("https://example.invalid/private-path")
		if review {
			m = submitCoreEdit(t, m, "ports.save")
		}
		m.snapshot.Generation = "new-generation"
		m.layout()
		doc, _, _ := m.networkDocument(120)
		if m.network.Focus != "ports.done" || hasAction(m.targets, "ports.apply") || hasAction(m.targets, "ports.save") ||
			strings.Contains(ansi.Strip(m.screen), "private-path") || !slices.Contains(doc.Lines, m.tr("diagnostic.settings.coreEditChanged")) {
			t.Fatal("a previous generation's DNS draft is still actionable or visible")
		}
		m, _ = update(m, special(tea.KeyEnter))
		if m.network.Open || b.commits != 0 {
			t.Fatal("dismissal applied a stale DNS edit")
		}
	}
}

func TestCoreEditorSavedWithRefreshFailure(t *testing.T) {
	m, b := coreEditorModel(t, network.DNSOverrideID, false)
	m, _ = update(m, special(tea.KeyEnter))
	b.snapshotErr = errors.New("unable to refresh")
	m = submitCoreEdit(t, m, "ports.save")
	m.snapshot.Generation = "newly-committed"
	m.layout()
	doc, _, _ := m.networkDocument(120)
	got := ansi.Strip(strings.Join(doc.Lines, "\n"))
	if b.commits != 1 || strings.Contains(got, m.tr("ports.unchanged")) ||
		!strings.Contains(got, m.tr("settings.coreSaved", m.tr(network.DNSOverrideID))) ||
		!strings.Contains(got, m.tr("ports.refresh_failed")) || hasAction(m.targets, "ports.retry") {
		t.Fatal("a committed core setting was misreported or could be submitted twice")
	}
}

func TestCoreEditorDropsFailedDraftBeforeRetryAfterReplacement(t *testing.T) {
	for _, when := range []string{"layout", "dispatch"} {
		t.Run(when, func(t *testing.T) {
			m, b := coreEditorModel(t, network.DNSOverrideID, false)
			m, _ = update(m, special(tea.KeyEnter))
			m.network.Textarea(network.NameserversID).SetValue("https://example.invalid/private-path")
			b.reject, b.snapshotErr = errors.New("commit failed"), errors.New("read failed")
			m = submitCoreEdit(t, m, "ports.save")
			if m.network.Applied || !hasAction(m.targets, "ports.retry") || b.requests != 1 {
				t.Fatal("expected a retryable failed edit")
			}
			m.snapshot.Generation = "replacement"
			if when == "layout" {
				m.layout()
				if hasAction(m.targets, "ports.retry") || strings.Contains(m.screen, "private-path") {
					t.Fatal("stale result still offers retry or exposes the private draft")
				}
			}
			if m.activateNetwork("ports.retry") != nil || m.busy || b.requests != 1 || m.network.Step != "stale" || m.network.Focus != "ports.done" ||
				m.network.Core.Edit.DNS != nil || m.network.Access.Areas != nil {
				t.Fatal("retry kept a superseded DNS draft or scheduled a new write")
			}
		})
	}
}
