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
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func bypassConfigModel(t *testing.T, b *fakeBackend) Model {
	t.Helper()
	m := ready(b)
	m.page, m.focus = "settings", "network.bypassDetails"
	m.activate(m.focus)
	m.layout()
	if !m.network.Open || m.network.Kind != "bypass" || m.network.Focus != network.BypassField {
		t.Fatal("shared rules did not open for editing")
	}
	return m
}

func TestBypassSectionSummaries(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		b := hostTUNBackend()
		b.snapshot.BypassRules = proxy.BypassRules{TerminalBypass: "old.test", SystemBypass: "old.test"}
		m := bypassConfigModel(t, b)
		m.locale = i18n.New(lang)
		m.network.Textarea(network.BypassField).SetValue("shared.test")
		for _, field := range []string{network.TerminalBypassField, network.SystemBypassField} {
			m.network.Access.Areas[field].SetValue("")
		}
		check := func(id, want string) {
			t.Helper()
			doc, _, _ := m.networkDocument(68)
			for _, hit := range doc.Targets {
				if hit.ID == id {
					if line := ansi.Strip(doc.Lines[hit.Y]); !strings.Contains(line, want) {
						t.Fatalf("%s: expected %q in %q", id, want, line)
					}
					return
				}
			}
			t.Fatalf("missing %s", id)
		}
		for section, field := range map[string]string{network.TerminalBypassSection: network.TerminalBypassField, network.SystemBypassSection: network.SystemBypassField} {
			check(section, m.tr("bypass.none"))
			m.activateNetwork(section)
			check(section, m.tr("bypass.none"))
			m.network.Textarea(field).SetValue("one.test\ntwo.test")
			check(section, m.tr("bypass.count", 2))
			m.network.Textarea(field).SetValue("https://invalid.test")
			check(section, m.tr("bypass.invalid"))
			m.network.Textarea(field).SetValue("")
			m.activateNetwork(section)
			check(section, m.tr("bypass.none"))
		}
		m.stopRuntime()
	}
}

func TestBypassRulesFoldedDraftAndSave(t *testing.T) {
	for _, size := range [][2]int{{40, 16}, {80, 24}, {120, 32}} {
		b := hostTUNBackend()
		b.snapshot.Capabilities.SystemProxy.Supported = false
		b.snapshot.BypassRules.TerminalBypass, b.snapshot.BypassRules.SystemBypass = "old.test", "old.test"
		m := bypassConfigModel(t, b)
		m.locale = i18n.New(i18n.Chinese)
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if m.ctrlCHasDraft() || hasAction(m.targets, "ports.save") || m.network.Textarea(network.TerminalBypassField) != nil || m.network.Textarea(network.SystemBypassField) != nil ||
			!slices.Contains(m.network.Controls, network.TerminalBypassSection) || !slices.Contains(m.network.Controls, network.SystemBypassSection) {
			t.Fatalf("wrong initial controls %v", m.network.Controls)
		}
		m, _ = update(m, paste("*.Corp.test, shared.test"), special(tea.KeyTab))
		if m.network.Focus != "bypass.lan" {
			t.Fatal(m.network.Focus)
		}
		m, _ = update(m, special(tea.KeyEnter))
		m.activateNetwork("bypass.lan")
		if strings.Count(m.network.Textarea(network.BypassField).Value(), "10.0.0.0/8") != 1 {
			t.Fatal("LAN additions were not idempotent")
		}
		m.activateNetwork(network.TerminalBypassSection)
		m.network.Textarea(network.TerminalBypassField).SetValue("https://bad")
		m.activateNetwork(network.TerminalBypassSection)
		m.layout()
		if hasAction(m.targets, "ports.save") || m.prepareNetwork() != nil || m.network.Focus != network.TerminalBypassField || m.network.Textarea(network.TerminalBypassField) == nil {
			t.Fatal("folded validation failed")
		}
		m.network.Textarea(network.TerminalBypassField).SetValue("build.test")
		m.activateNetwork(network.SystemBypassSection)
		m.network.Textarea(network.SystemBypassField).SetValue("office.test")
		m.activateNetwork(network.TerminalBypassSection)
		if m.network.Textarea(network.SystemBypassField) == nil || !m.ctrlCHasDraft() {
			t.Fatal("sections are not independent")
		}
		m.activateNetwork(network.SystemBypassSection)
		m, _ = update(m, actionCmd(t, m.activateNetwork("ports.save"))())
		shared := "shared.test," + proxy.PrivateNetworks
		if m.network.Open || m.focus != "network.bypassDetails" || b.snapshot.TerminalBypass.Custom != ".corp.test,"+shared+",build.test" || b.snapshot.SystemProxy.Bypass.Custom != "*.corp.test,"+shared+",office.test" {
			t.Fatalf("incorrect merged lists %+v %v", b.snapshot.BypassRules, m.network.Open)
		}
		m.activate(m.focus)
		if m.network.Textarea(network.TerminalBypassField) != nil || m.network.Textarea(network.SystemBypassField) != nil || m.ctrlCHasDraft() {
			t.Fatal("reopen failed")
		}
		m.network.Textarea(network.BypassField).SetValue("discard.test")
		m, _ = update(m, special(tea.KeyEscape))
		if m.network.Open || b.snapshot.BypassRules.CommonBypass != "*.corp.test,"+shared {
			t.Fatal("cancelled rules saved")
		}
		m.stopRuntime()
	}
}

func TestTerminalOnlyRulesDoNotRequireDesktopReadback(t *testing.T) {
	b := hostTUNBackend()
	b.snapshot.Capabilities.SystemProxy.Supported = true
	b.snapshot.SystemProxy.State = "error"
	b.snapshot.BypassRules.TerminalBypass = "old.test"
	m := bypassConfigModel(t, b)
	defer m.stopRuntime()
	m.activateNetwork(network.TerminalBypassSection)
	m.network.Textarea(network.TerminalBypassField).SetValue("*")
	m.activateNetwork(network.TerminalBypassSection)
	m, _ = update(m, actionCmd(t, m.activateNetwork("ports.save"))())
	if m.network.Open || m.message != m.tr("bypass.saved") || b.snapshot.TerminalBypass.Custom != "*" || b.snapshot.SystemProxy.Bypass.Custom != "" {
		t.Fatal("terminal-only save depended on the desktop or changed desktop rules")
	}
}

type bypassSaveBackend struct {
	*fakeBackend
	writeErr, syncErr error
	writes            int
}

func (b *bypassSaveBackend) SaveBypassRules(ctx context.Context, original, custom proxy.BypassRules) error {
	b.writes++
	if b.writeErr != nil {
		return b.writeErr
	}
	if err := b.fakeBackend.SaveBypassRules(ctx, original, custom); err != nil {
		return err
	}
	if b.syncErr != nil {
		return diag.New("bypass.sync", "Rules saved. Synchronization failed: %w", b.syncErr)
	}
	return nil
}

func bypassSaveModel(t *testing.T) (Model, *bypassSaveBackend) {
	t.Helper()
	b := &bypassSaveBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.BypassRules.SystemBypass = "old.test"
	b.snapshot.Capabilities.SystemProxy.Supported = true
	b.snapshot.SystemProxy = app.SystemProxyStatus{State: "off", CanEnable: true, Bypass: app.BypassPreview{Custom: "old.test"}}
	m := ready(b.fakeBackend)
	m.backend, m.width, m.height, m.page, m.focus = b, 40, 16, "settings", "network.bypassDetails"
	m.activate(m.focus)
	m.activateNetwork(network.SystemBypassSection)
	m.network.Access.Areas[network.SystemBypassField].SetValue("NEW.test, new.test")
	m.layout()
	return m, b
}

func TestSystemBypassWriteFailurePreservesDraft(t *testing.T) {
	for _, readFailure := range []bool{false, true} {
		m, b := bypassSaveModel(t)
		b.writeErr = errors.New("disk full")
		if readFailure {
			b.snapshotErr = errors.New("read failed")
		}
		m, _ = update(m, actionCmd(t, m.activateNetwork("ports.save"))())
		if readFailure {
			if m.network.Applied || m.network.RefreshError == "" || !m.snapshotStale || !strings.Contains(m.network.Problem, "disk full") {
				t.Fatalf("read failure obscured the failed write: %s, %s", m.network.Problem, m.network.RefreshError)
			}
			b.snapshotErr = nil
			m, _ = update(m, actionCmd(t, m.activateNetwork("bypass.refresh"))())
		}
		if m.network.Step != "edit" || m.network.Applied || m.network.BypassOriginal.SystemBypass != "old.test" ||
			m.network.Access.Areas[network.SystemBypassField].Value() != "NEW.test, new.test" || m.network.Problem != m.tr("bypass.writeFailed", "disk full") || b.writes != 1 {
			t.Fatal("failed write lost the original list, draft, or actionable error")
		}
		b.writeErr = nil
		m, _ = update(m, actionCmd(t, m.activateNetwork("ports.save"))())
		if m.network.Open || b.writes != 2 || b.snapshot.SystemProxy.Bypass.Custom != "new.test" || m.message != m.tr("bypass.pending") {
			t.Fatalf("retry did not save the corrected draft: %q", m.message)
		}
		m.stopRuntime()
	}
}

func TestSystemBypassSavedWithIncompleteStatus(t *testing.T) {
	for _, tc := range []struct {
		name             string
		syncErr, readErr bool
	}{
		{"sync", true, false}, {"read", false, true}, {"both", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b := bypassSaveModel(t)
			defer m.stopRuntime()
			if tc.syncErr {
				b.syncErr = errors.New("desktop refused")
			}
			if tc.readErr {
				b.snapshotErr = errors.New("read failed")
			}
			m, _ = update(m, actionCmd(t, m.activateNetwork("ports.save"))())
			if !m.network.Open || m.network.Step != "result" || !m.network.Applied || m.network.BypassOriginal.SystemBypass != "new.test" || m.network.Changed() ||
				m.snapshotStale != tc.readErr || strings.Contains(m.network.Problem, "desktop refused") != tc.syncErr || strings.Contains(m.network.RefreshError, "read failed") != tc.readErr {
				t.Fatalf("incorrect save outcome: %s, %s, %s", m.network.Step, m.network.Problem, m.network.RefreshError)
			}
			doc, _, _ := m.networkDocument(80)
			body := ansi.Strip(strings.Join(doc.Lines, "\n"))
			status := "bypass.pending"
			if tc.readErr {
				status = "bypass.saved"
			}
			if !strings.Contains(body, m.tr(status)) || m.network.Focus != "ports.cancel" || !slices.Equal(m.network.Controls, []string{"ports.cancel", "bypass.refresh"}) ||
				m.activateNetwork("system.enable") != nil || m.activateNetwork("ports.save") != nil || m.activateNetwork("ports.retry") != nil || m.network.Step != "result" {
				t.Fatalf("unexpected result actions or status: %v %q", m.network.Controls, body)
			}
			m, _ = update(m, special(tea.KeyTab))
			if m.network.Focus != "bypass.refresh" {
				t.Fatal("refresh was not reachable by Tab")
			}
			var cmd tea.Cmd
			m, cmd = update(m, special(tea.KeyEnter))
			m, _ = update(m, actionCmd(t, cmd)())
			if tc.readErr {
				if !m.network.Open || !m.snapshotStale || b.writes != 1 || m.network.BypassOriginal.SystemBypass != "new.test" {
					t.Fatal("a second read failure lost the saved state")
				}
				b.snapshotErr = nil
				b.snapshot.SystemProxy.State = "on"
				b.snapshot.SystemProxy.Bypass.Current = proxy.MergeBypass(proxy.Bypass, "new.test")
				m, cmd = clickTarget(t, m, "bypass.refresh")
				m, _ = update(m, actionCmd(t, cmd)())
			}
			want := "bypass.pending"
			if tc.readErr {
				want = "bypass.confirmed"
			}
			if m.network.Open || m.snapshotStale || m.network.Problem != "" || m.snapshot.SystemProxy.Bypass.Custom != "new.test" || b.writes != 1 || m.message != m.tr(want) {
				t.Fatalf("refresh did not recover without repeating the save: %d writes, message %q", b.writes, m.message)
			}
		})
	}
}

func TestSystemBypassRefreshKeepsSavedBaselineWhenPreferencesChange(t *testing.T) {
	m, b := bypassSaveModel(t)
	defer m.stopRuntime()
	m.locale = i18n.New(i18n.Chinese)
	b.snapshot.SystemProxy.State = "on"
	b.snapshot.SystemProxy.Bypass.Current = proxy.MergeBypass(proxy.Bypass, "old.test")
	m, _ = update(m, actionCmd(t, m.activateNetwork("ports.save"))())
	if !m.network.Open || m.bypassStatus() != m.tr("bypass.pending") || !m.targetVisible("bypass.refresh") {
		t.Fatal("old desktop list was reported as applied or could not be refreshed")
	}
	b.snapshot.BypassRules.SystemBypass = "external.test"
	b.snapshot.SystemProxy.Bypass.Custom = "external.test"
	b.snapshot.SystemProxy.Bypass.Current = proxy.MergeBypass(proxy.Bypass, "external.test")
	m, _ = update(m, actionCmd(t, m.activateNetwork("bypass.refresh"))())
	if !m.network.Open || m.network.BypassOriginal.SystemBypass != "new.test" || m.network.RefreshError != m.tr("bypass.stale") ||
		m.bypassStatus() != m.tr("bypass.saved") || b.writes != 1 {
		t.Fatal("an external change was mistaken for confirmation of the saved list")
	}
	m.activateNetwork("ports.cancel")
	m.openNetwork("bypass")
	if m.network.BypassOriginal.SystemBypass != "external.test" || m.network.Changed() {
		t.Fatal("reopening the editor did not use the latest external preference")
	}
}

func TestBypassPreviewCondensesOnlyCompleteMatches(t *testing.T) {
	b := hostTUNBackend()
	b.snapshot.Capabilities.SystemProxy.Supported = true
	b.snapshot.BypassRules = proxy.BypassRules{TerminalBypass: "old.test", SystemBypass: "old.test"}
	m := bypassConfigModel(t, b)
	defer m.stopRuntime()
	for _, field := range []string{network.TerminalBypassField, network.SystemBypassField} {
		m.network.Access.Areas[field].SetValue("")
	}
	m.locale = i18n.New(i18n.Chinese)
	m.height = 45
	view := func() string {
		doc, _, _ := m.networkDocument(68)
		return ansi.Strip(strings.Join(doc.Lines, "\n"))
	}
	m.snapshot.TerminalBypass.Current = proxy.Bypass
	m.activateNetwork(network.TerminalBypassSection)
	s := view()
	if strings.Count(s, "localhost") != 1 || !strings.Contains(s, m.tr("bypass.defaultsOnly")) || !strings.Contains(s, m.tr("bypass.matches")) ||
		strings.Contains(s, m.tr("bypass.inherited")) || strings.Contains(s, m.tr("bypass.terminalTiming")) {
		t.Fatalf("repeated default entries or missing comparison:\n%s", s)
	}
	m.network.Textarea(network.TerminalBypassField).SetValue("build.example")
	s = view()
	if !strings.Contains(s, "build.example") || !strings.Contains(s, m.tr("bypass.terminalTiming")) || strings.Contains(s, m.tr("bypass.matches")) {
		t.Fatalf("draft change did not restore comparison:\n%s", s)
	}
	m.network.Textarea(network.TerminalBypassField).SetValue("")
	m.snapshot.TerminalBypass.Hidden = true
	s = view()
	if strings.Contains(s, m.tr("bypass.matches")) || !strings.Contains(s, m.tr("bypass.hidden")) {
		t.Fatalf("partial observation reported a match:\n%s", s)
	}
	m.activateNetwork(network.TerminalBypassSection)
	m.activateNetwork(network.SystemBypassSection)
	m.snapshot.SystemProxy.Bypass = app.BypassPreview{Current: proxy.Bypass, Reversed: true}
	s = view()
	if strings.Contains(s, m.tr("bypass.matches")) || !strings.Contains(s, m.tr("bypass.reversed")) {
		t.Fatalf("reversed rules reported a match:\n%s", s)
	}
	m.snapshot.SystemProxy.Bypass = app.BypassPreview{Inherited: "corp.example", Current: "old.example"}
	s = view()
	if !strings.Contains(s, m.tr("bypass.inherited")) || !strings.Contains(s, "old.example") || !strings.Contains(s, "corp.example") {
		t.Fatalf("missing inherited or current entries:\n%s", s)
	}
}

func TestBypassAddActionsTrackLayout(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		for _, size := range [][2]int{{40, 16}, {80, 24}, {160, 45}} {
			m := bypassConfigModel(t, hostTUNBackend())
			m.locale = i18n.New(lang)
			m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			m, _ = update(m, special(tea.KeyTab), special(tea.KeyTab))
			hit := findTarget(t, m, "bypass.china")
			line := ansi.Strip(strings.Split(m.screen, "\n")[hit.Y])
			if !strings.Contains(ansi.Cut(line, hit.X, hit.X+hit.W), m.tr("bypass.china")) || m.network.Focus != "bypass.china" {
				t.Fatalf("%s/%v: misplaced China action %q", lang, size, line)
			}
			m, _ = click(m, hit)
			m.activateNetwork("bypass.china") // A second activation adds nothing.
			if value := m.network.Textarea(network.BypassField).Value(); value != strings.ReplaceAll(proxy.ChinaBypass, ",", "\n") {
				t.Fatalf("%s/%v: China entries are %q", lang, size, value)
			}
			m.network.Focus = "bypass.lan"
			m.network.Reveal = true
			m.layout()
			hit = findTarget(t, m, "bypass.lan")
			line = ansi.Strip(strings.Split(m.screen, "\n")[hit.Y])
			if !strings.Contains(ansi.Cut(line, hit.X, hit.X+hit.W), m.tr("bypass.lan")) {
				t.Fatalf("%s/%v: misplaced LAN action %q", lang, size, line)
			}
			m, _ = click(m, hit)
			if !strings.Contains(m.network.Textarea(network.BypassField).Value(), "192.168.0.0/16") {
				t.Fatalf("%s/%v: click missed the new location", lang, size)
			}
			m.stopRuntime()
		}
	}
}

func TestTerminalBypassWarningIncludesInheritedWildcard(t *testing.T) {
	b := hostTUNBackend()
	b.snapshot.BypassRules.TerminalBypass = "work.test"
	b.snapshot.TerminalBypass = app.BypassPreview{Inherited: "localhost,*", Current: "*", Custom: "work.test"}
	m := bypassConfigModel(t, b)
	defer m.stopRuntime()
	m.activateNetwork(network.TerminalBypassSection)
	doc, _, _ := m.networkDocument(100)
	if !strings.Contains(ansi.Strip(strings.Join(doc.Lines, "\n")), m.tr("bypass.all")) {
		t.Fatal("inherited wildcard did not warn about direct connections")
	}
}

func TestSpecificBypassAppearsOnlyWithSavedEntries(t *testing.T) {
	b := hostTUNBackend()
	m := bypassConfigModel(t, b)
	sections := func() (terminal, system bool) {
		m.layout()
		return slices.Contains(m.network.Controls, network.TerminalBypassSection), slices.Contains(m.network.Controls, network.SystemBypassSection)
	}
	if terminal, system := sections(); terminal || system {
		t.Fatal("empty specific rules are still offered")
	}
	m.closeNetwork()
	m.snapshot.BypassRules.SystemBypass = "old.test"
	b.snapshot.BypassRules.SystemBypass = "old.test"
	m.activate("network.bypassDetails")
	if terminal, system := sections(); terminal || !system {
		t.Fatal("saved entries cannot be reviewed")
	}
	m.activateNetwork(network.SystemBypassSection)
	m.network.Textarea(network.SystemBypassField).SetValue("")
	if _, system := sections(); !system {
		t.Fatal("clearing the draft hid it before saving")
	}
	m, _ = update(m, actionCmd(t, m.activateNetwork("ports.save"))())
	m.activate("network.bypassDetails")
	if _, system := sections(); system || m.network.BypassOriginal.SystemBypass != "" {
		t.Fatal("cleared entries are still offered")
	}
	m.stopRuntime()
}
