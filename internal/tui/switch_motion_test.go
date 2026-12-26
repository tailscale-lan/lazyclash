package tui

import (
	"context"
	"errors"
	"image"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func finishSwitchMotion(t *testing.T, m Model) Model {
	t.Helper()
	if !m.switchMotion.due.IsZero() {
		var cmd tea.Cmd
		m, cmd = update(m, switchTick{due: m.switchMotion.due, at: time.Now().Add(switchDuration)})
		if cmd != nil || !m.switchMotion.due.IsZero() || len(m.switchMotion.slides) != 0 {
			t.Fatal("completed slide kept a timer running")
		}
	}
	return m
}

func TestSwitchMotionFollowsReadback(t *testing.T) {
	const id = "settings.ipv6"
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	b.snapshot.CoreSettings.IPv6 = "off"
	b.setCoreSetting = func(_ context.Context, _, value string) error {
		b.snapshot.CoreSettings.IPv6 = value
		return errors.New("error after publication")
	}
	m := ready(b)
	directionCleanup(t, &m)
	m.page, m.settings.Tab, m.focus, m.width, m.height = "settings", settings.Network, id, 160, 45
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m, _ = update(m, tea.EnvMsg{"LAZYCLASH_SWITCH_STYLE=capsule"})
	m, _ = update(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 15, CellHeight: 30})
	m.layout()
	hit := findTarget(t, m, id)
	checkImage := func(pos float64) {
		t.Helper()
		want := (widget.Switch{}).CapsuleImage(pos, image.Pt(15, 30), colorprofile.TrueColor, false, false)
		want.X, want.Y = hit.X+hit.W-4, hit.Y
		for _, img := range m.View().Images {
			if img == want {
				return
			}
		}
		t.Fatalf("missing switch frame at %.3f in %v", pos, m.View().Images)
	}
	check := func(want string) {
		t.Helper()
		got := settingsPaintedTarget(t, m.screen, m.targets, id)
		if !strings.HasSuffix(got, want) || findTarget(t, m, id) != hit {
			t.Fatalf("switch moved its hit area or showed %q, want %q", got, want)
		}
	}
	const left, right = "\ue0b6", "\ue0b4"
	check(left + right + " " + right)
	checkImage(0)
	m, save := click(m, hit)
	checkImage(0)
	if !m.busy || !m.switchMotion.due.IsZero() || m.snapshot.CoreSettings.IPv6 != "off" {
		t.Fatal("switch moved before the result")
	}
	result := profileJobResult(t, save)
	stale := result
	stale.id--
	m, _ = update(m, stale)
	if !m.busy || !m.switchMotion.due.IsZero() {
		t.Fatal("stale save started a slide")
	}
	m, cmd := update(m, result)
	if cmd == nil || m.switchMotion.due.IsZero() || m.snapshot.CoreSettings.IPv6 != "on" || m.failure == "" {
		t.Fatal("missing transition for a confirmed write with a subsequent error")
	}
	check(left + right + " " + right)
	const duration = 180 * time.Millisecond
	start := m.switchMotion.slides[0].start
	// At 18 ms the center has moved within the first cell, but both text halves
	// still occupy the first two columns.
	before := m.screen
	m, _ = update(m, switchTick{due: m.switchMotion.due, at: start.Add(duration / 10)})
	check(left + right + " " + right)
	checkImage(1.0 / 32)
	if m.screen == before {
		t.Fatal("capsule colors did not advance")
	}
	for _, sample := range []struct {
		at  time.Duration
		pos float64
	}{
		{duration / 4, 3.0 / 16},
		{duration / 2, .5},
		{3 * duration / 4, 13.0 / 16},
		{9 * duration / 10, 31.0 / 32},
	} {
		at := start.Add(sample.at)
		m, cmd = update(m, switchTick{due: m.switchMotion.due, at: at})
		if cmd == nil || m.busy || m.focus != id {
			t.Fatalf("slide at %v blocked interaction or stopped early", sample.at)
		}
		checkImage(sample.pos)
		if sample.pos == .5 {
			check(left + left + right + right)
		}
	}
	m, cmd = update(m, switchTick{due: m.switchMotion.due, at: start.Add(duration - time.Millisecond)})
	if cmd == nil {
		t.Fatalf("switch stopped before %v", duration)
	}
	m, cmd = update(m, switchTick{due: m.switchMotion.due, at: start.Add(duration)})
	if cmd != nil || !m.switchMotion.due.IsZero() {
		t.Fatalf("switch kept ticking after %v", duration)
	}
	check(left + " " + left + right)
	checkImage(1)
}

func TestSwitchFrameIntervalFollowsGraphicsSupport(t *testing.T) {
	m := Model{}
	m, _ = update(m, tea.EnvMsg{"TERM=xterm-256color"})
	if interval := m.switchFrameInterval(); interval != 18*time.Millisecond {
		t.Fatalf("text capsule interval = %v", interval)
	}
	m.switchGraphics.caps = tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 15, CellHeight: 30}
	if interval := m.switchFrameInterval(); interval >= time.Second/60 || interval < time.Second/120 {
		t.Fatalf("graphic capsule interval = %v", interval)
	}
	m, _ = update(m, tea.EnvMsg{"TERM=xterm-256color", "LAZYCLASH_SWITCH_STYLE=pixel"})
	if interval := m.switchFrameInterval(); interval != time.Second/60 {
		t.Fatalf("pixel switch interval = %v", interval)
	}
}

func TestSwitchMotionReversesFromVisiblePositionAfterReadback(t *testing.T) {
	const id = "settings.ipv6"
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	b.snapshot.CoreSettings.IPv6 = "off"
	b.setCoreSetting = func(_ context.Context, _, value string) error {
		b.snapshot.CoreSettings.IPv6 = value
		return nil
	}
	m := ready(b)
	directionCleanup(t, &m)
	m.page, m.settings.Tab, m.focus, m.width, m.height = "settings", settings.Network, id, 160, 45
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.layout()
	hit := findTarget(t, m, id)
	m, first := click(m, hit)
	m = finishProfileJob(t, m, first)
	m, _ = update(m, switchTick{due: m.switchMotion.due, at: m.switchMotion.slides[0].start.Add(switchDuration / 4)})
	before := m.screen
	from := *m.switchMotion.position(id)
	m, reverse := click(m, hit)
	if !m.busy || m.targetVisible(id) || m.screen != before {
		t.Fatal("reversing the switch interrupted the thumb before readback")
	}
	m = finishProfileJob(t, m, reverse)
	if m.screen != before || m.snapshot.CoreSettings.IPv6 != "off" || m.switchMotion.due.IsZero() {
		t.Fatal("reverse slide jumped to the endpoint on readback")
	}
	m, _ = update(m, switchTick{due: m.switchMotion.due, at: m.switchMotion.slides[0].start.Add(switchDuration / 2)})
	if pos := m.switchMotion.position(id); pos == nil || *pos != from/2 {
		t.Fatal("reverse slide lost the fractional starting position")
	}
	m = finishSwitchMotion(t, m)
	if findTarget(t, m, id) != hit {
		t.Fatal("reversing moved the hit area")
	}
}

func TestSwitchMotionContinuesDuringAnotherSave(t *testing.T) {
	const first, second = "settings.ipv6", "settings.tcpConcurrent"
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	b.snapshot.CoreSettings.IPv6 = "on"
	m := ready(b)
	directionCleanup(t, &m)
	m.page, m.settings.Tab, m.focus, m.width, m.height = "settings", settings.Network, first, 160, 45
	m.noColor, m.colorProfile, m.switchGlyphs = false, colorprofile.ANSI256, switchGlyphs{}
	m.animateSwitch(first, true)
	m.layout()
	m.syncSwitchMotion()
	hit := findTarget(t, m, first)
	start := m.switchMotion.slides[0].start
	m, _ = update(m, switchTick{due: m.switchMotion.due, at: start.Add(switchDuration / 2)})
	due := m.switchMotion.due
	m, _ = clickTarget(t, m, second)
	if !m.busy || m.targetVisible(first) || m.switchMotion.due != due || !strings.Contains(ansi.Strip(m.screen), "░██░") {
		t.Fatal("another save interrupted the visible slide or exposed its control")
	}
	job := m.id
	m, _ = click(m, hit)
	if m.id != job || m.focus != second {
		t.Fatal("an animating switch received input during another save")
	}
	covered := m
	covered.openNotifications(covered.notification.Items[0].ID)
	covered.layout()
	if covered.syncSwitchMotion() != nil || !covered.switchMotion.due.IsZero() {
		t.Fatal("the notification panel left an animation running underneath it")
	}
	m, _ = click(m, findTarget(t, m, settings.Resources.ID()))
	if m.settings.Tab != settings.Resources || !m.switchMotion.due.IsZero() {
		t.Fatal("leaving the pane did not stop the now hidden slide")
	}
}

func TestSwitchMotionDraftReversesAndStopsOnClose(t *testing.T) {
	m, b := coreEditorModel(t, network.DNSOverrideID, false)
	m.noColor, m.colorProfile, m.switchGlyphs = false, colorprofile.ANSI256, switchGlyphs{}
	m, _ = update(m, special(tea.KeySpace))
	if !m.network.Core.Enabled || m.switchMotion.due.IsZero() {
		t.Fatal("draft did not start sliding immediately")
	}
	start := m.switchMotion.slides[0].start
	m, _ = update(m, switchTick{due: m.switchMotion.due, at: start.Add(switchDuration / 2)})
	check := func(want string) {
		t.Helper()
		got := settingsPaintedTarget(t, m.screen, m.targets, network.CoreEnabledID)
		if !strings.Contains(got, want) {
			t.Fatalf("draft switch = %q, want %q", got, want)
		}
	}
	check("░██░")
	m, _ = clickTarget(t, m, network.CoreEnabledID)
	if m.network.Core.Enabled || b.requests != 0 || m.switchMotion.due.IsZero() {
		t.Fatal("reversing the draft did not take effect immediately")
	}
	check("░██░")
	start = m.switchMotion.slides[0].start
	m, _ = update(m, switchTick{due: m.switchMotion.due, at: start.Add(switchDuration / 2)})
	check("▌█▌░")
	stale := switchTick{due: m.switchMotion.due, at: start.Add(switchDuration)}
	m, _ = update(m, special(tea.KeyEsc))
	if m.network.Open || !m.switchMotion.due.IsZero() || len(m.switchMotion.slides) != 0 {
		t.Fatal("dialog left a slide behind")
	}
	m, _ = update(m, special(tea.KeyEnter), special(tea.KeyEnter))
	due, screen := m.switchMotion.due, m.screen
	m, cmd := update(m, stale)
	if due.IsZero() || m.switchMotion.due != due || cmd != nil || screen != m.screen {
		t.Fatal("old frame interrupted the new dialog")
	}
}

func TestSwitchMotionRespectsNewerObservation(t *testing.T) {
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	b.autostart = func(_ context.Context, enabled bool) error {
		b.snapshot.Service.Enabled, b.snapshot.Service.EnableState = enabled, "enabled"
		b.snapshot.ServiceObservedAt = time.Now()
		return nil
	}
	m := ready(b)
	directionCleanup(t, &m)
	m.page, m.focus, m.width, m.height = "settings", settings.AutostartID, 160, 45
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.layout()
	m, cmd := update(m, special(tea.KeyEnter))
	result := profileJobResult(t, cmd)
	m.runtime.observed = map[app.RuntimeSource]time.Time{app.RuntimeStatus: result.snapshot.ServiceObservedAt.Add(time.Second)}
	m.runtime.snapshot.Service = m.snapshot.Service
	m, _ = update(m, result)
	if m.snapshot.Service.Enabled || !m.switchMotion.due.IsZero() {
		t.Fatal("raw save overrode a newer service observation")
	}

	m.runtime.observed = nil
	m, cmd = update(m, special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if !m.snapshot.Service.Enabled || m.switchMotion.due.IsZero() {
		t.Fatal("expected slide to the newly observed autostart state")
	}
	m, _ = update(m, switchTick{due: m.switchMotion.due, at: m.switchMotion.slides[0].start.Add(switchDuration / 2)})
	newer := settingsTestSnapshot()
	newer.ServiceObservedAt = m.snapshot.ServiceObservedAt.Add(time.Second)
	m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: newer})
	if m.snapshot.Service.Enabled || !m.switchMotion.due.IsZero() || !strings.HasSuffix(settingsPaintedTarget(t, m.screen, m.targets, settings.AutostartID), "██░░") {
		t.Fatal("unfinished animation masked the latest service observation")
	}
}

func TestSwitchMotionKeyHintsOnlyAfterCurrentSave(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.page, m.focus, m.width, m.height = "settings", "key-hints.toggle", 30, 35
	m.locale = i18n.New(i18n.Chinese)
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.layout()
	m, _ = update(m, ctrlT())
	m, _ = update(m, keyHintsSavedMsg{generation: m.keyHints.generation - 1, hidden: true})
	if !m.keyHints.pending || !m.switchMotion.due.IsZero() {
		t.Fatal("stale preference result moved the switch")
	}
	m, _ = update(m, keyHintsSavedMsg{generation: m.keyHints.generation, hidden: true})
	pos := m.switchMotion.position("key-hints.toggle")
	if !m.keyHints.hidden || pos == nil || *pos != 1 || m.switchMotion.due.IsZero() {
		t.Fatal("key hints did not start sliding from on to off")
	}
	// The shorter switch stays to the right of the narrow drawer, so its rail
	// remains visible and the animation keeps its timer.
	hit := findTarget(t, m, "key-hints.toggle")
	m, _ = update(m, switchTick{due: m.switchMotion.due, at: m.switchMotion.slides[0].start.Add(switchDuration / 2)})
	row := func() string { return strings.Split(ansi.Strip(m.screen), "\n")[hit.Y] }
	if !strings.Contains(row(), "░██░") {
		t.Fatalf("preference slide skipped its middle frame: %q", row())
	}
	m, _ = clickTarget(t, m, "menu")
	if !m.sidebarOpen || m.switchMotion.due.IsZero() || !strings.Contains(row(), "░██░") {
		t.Fatalf("drawer interrupted the preference slide: due=%v row=%q", m.switchMotion.due, row())
	}
}

func TestSwitchMotionSkipsPlainAndBlurredViews(t *testing.T) {
	m, _ := coreEditorModel(t, network.DNSOverrideID, false)
	m.noColor, m.colorProfile = true, colorprofile.TrueColor
	m, _ = update(m, special(tea.KeyEnter))
	if !m.network.Core.Enabled || !m.switchMotion.due.IsZero() {
		t.Fatal("NO_COLOR did not apply the new state immediately")
	}
	m.noColor, m.colorProfile = false, colorprofile.ANSI
	m, _ = update(m, special(tea.KeyEnter))
	if m.network.Core.Enabled || !m.switchMotion.due.IsZero() {
		t.Fatal("ANSI16 did not apply the new state immediately")
	}
	m.colorProfile = colorprofile.TrueColor
	m, _ = update(m, special(tea.KeyEnter))
	if m.switchMotion.due.IsZero() {
		t.Fatal("true color did not animate")
	}
	m, _ = update(m, tea.BlurMsg{})
	if !m.switchMotion.due.IsZero() || !strings.Contains(settingsPaintedTarget(t, m.screen, m.targets, network.CoreEnabledID), "░░██") {
		t.Fatal("blur did not settle the slide")
	}
}

func TestSwitchMotionDraftsShareOneTimer(t *testing.T) {
	current := app.RuntimeSettings{MixedPort: 7897}
	m := openControlCopyTest(t, &fakeBackend{
		snapshot:    app.Snapshot{Installed: true, RuntimeSettings: current},
		getSettings: func(context.Context) (app.RuntimeSettings, error) { return current, nil },
	})
	directionCleanup(t, &m)
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m, _ = clickTarget(t, m, network.ControlEnabledID)
	due := m.switchMotion.due
	m, _ = clickTarget(t, m, "ports.corsSection")
	m, _ = clickTarget(t, m, "ports.private")
	if due.IsZero() || m.switchMotion.due != due || len(m.switchMotion.slides) != 2 || m.syncSwitchMotion() != nil {
		t.Fatal("draft controls did not use one frame timer")
	}
	m, _ = clickTarget(t, m, "ports.corsSection")
	if m.switchMotion.due != due || m.switchMotion.position("ports.private") != nil || m.switchMotion.position(network.ControlEnabledID) == nil {
		t.Fatal("collapsing one field interrupted the visible switch")
	}
	m = finishSwitchMotion(t, m)
	if !m.network.Access.ControlEnabled || !m.network.Access.Private {
		t.Fatal("animating or hiding a switch altered its draft")
	}
}
