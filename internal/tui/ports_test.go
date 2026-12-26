package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func focusedPortsEntry(backend *fakeBackend, width, height int) Model {
	m := ready(backend)
	m.page, m.focus = "settings", "runtime-settings"
	m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: height})
	return m
}

func portsModel(t *testing.T, backend *fakeBackend) Model {
	t.Helper()
	m := focusedPortsEntry(backend, 120, 32)
	m, cmd := clickTarget(t, m, "runtime-settings")
	if !m.network.Open || !m.busy || m.network.Step != "loading" {
		t.Fatal("runtime settings did not load asynchronously")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if m.busy || m.network.Step != "edit" || m.message != "" {
		t.Fatal("runtime settings did not reach the edit form")
	}
	return m
}

func TestSettingsOpensProxyPortEditorWithoutApplying(t *testing.T) {
	reads, writes := 0, 0
	backend := &fakeBackend{snapshot: onboardingDefaultSnapshot()}
	backend.snapshot.MixedPort = 17890
	backend.snapshot.Controller = "http://private-user:private-password@127.0.0.1:19090/private-path?token=private-token#private-fragment"
	backend.getSettings = func(context.Context) (app.RuntimeSettings, error) {
		reads++
		return app.RuntimeSettings{MixedPort: 17890, ControllerPort: 19090}, nil
	}
	backend.applySettings = func(context.Context, app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
		writes++
		return app.RuntimeSettingsResult{}, nil
	}
	m := focusedPortsEntry(backend, 160, 60)
	m, cmd := clickTarget(t, m, "runtime-settings")
	if m.page != "settings" || !m.network.Open || !m.busy || m.network.Step != "loading" || reads != 0 || writes != 0 {
		t.Fatal("settings action did not open the existing settings dialog with an asynchronous read")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if m.busy || m.network.Step != "edit" || reads != 1 || writes != 0 || m.network.Mixed.Value() != "17890" || m.network.Current.ControllerPort != 19090 {
		t.Fatal("settings action applied settings or failed to show the current configured ports")
	}
	plain := ansi.Strip(m.screen)
	for _, address := range []string{"17890", m.tr("access.http"), m.tr("access.redir"), m.tr("access.tproxy")} {
		if !strings.Contains(plain, address) {
			t.Fatalf("network details omitted %s:\n%s", address, plain)
		}
	}
	for _, secret := range []string{"19090", "private-user", "private-password", "private-path", "private-token", "private-fragment"} {
		if strings.Contains(plain, secret) {
			t.Fatalf("network details leaked %s", secret)
		}
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.network.Open || m.page != "settings" || m.focus != "runtime-settings" || writes != 0 {
		t.Fatal("closing unchanged port settings failed to restore its settings entry point")
	}
	for _, secret := range []string{"private-user", "private-password", "private-path", "private-token", "private-fragment"} {
		if strings.Contains(ansi.Strip(m.screen), secret) {
			t.Fatalf("returning from network details exposed %s in Settings", secret)
		}
	}
}

// saveOrdinaryPorts stops after preflight so tests can exercise the pending write.
func saveOrdinaryPorts(t *testing.T, m Model) (Model, tea.Cmd) {
	t.Helper()
	m.network.Mixed.SetValue("18080")
	m.network.Field("ports.http").SetValue("19090")
	m.layout()
	m, cmd := clickTarget(t, m, "ports.save")
	m, cmd = update(m, actionCmd(t, cmd)())
	if !m.busy || m.network.Step != "applying" || cmd == nil {
		t.Fatal("ordinary Save did not start applying the prepared settings")
	}
	return m, cmd
}

// finishDirectSave executes both backend commands and verifies there was no confirmation or success dialog.
func finishDirectSave(t *testing.T, m Model, prepare tea.Cmd) Model {
	t.Helper()
	m, apply := update(m, actionCmd(t, prepare)())
	if !m.busy || m.network.Step != "applying" || apply == nil {
		t.Fatalf("ordinary change stopped at %s: %s", m.network.Step, m.network.Problem)
	}
	m, _ = update(m, actionCmd(t, apply)())
	if m.network.Open || m.busy || !m.network.Applied || m.focus != m.network.ReturnFocus {
		t.Fatal("save did not return to its originating control")
	}
	return m
}

func reviewPorts(t *testing.T, m Model) Model {
	t.Helper()
	// Closing the last standard listener always requires confirmation.
	m.network.Mixed.SetValue("")
	m.network.Field("ports.http").SetValue("")
	m.layout()
	m, cmd := clickTarget(t, m, "ports.save")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.busy || m.network.Step != "review" || m.network.Focus != "ports.back" {
		t.Fatal("closing the last listener did not offer a safe return to editing")
	}
	return m
}

func TestRuntimePortsSaveOnceAndRefreshDashboard(t *testing.T) {
	for _, active := range []bool{false, true} {
		t.Run(fmt.Sprint(active), func(t *testing.T) {
			writes := 0
			b := &fakeBackend{snapshot: app.Snapshot{Installed: true, ConfigReady: true, Service: service.Status{Active: active}}}
			b.applySettings = func(_ context.Context, p app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
				writes++
				if p.Proposed.MixedPort != 18080 || p.Proposed.HTTPPort != 19090 || p.Proposed.ControllerPort != 9097 || p.Active != active {
					t.Fatal("save did not receive the prepared settings")
				}
				b.snapshot.RuntimeSettings = p.Proposed
				b.snapshot.Controller = "127.0.0.1:9097"
				return app.RuntimeSettingsResult{Settings: p.Proposed, HotApplied: active, Changed: true}, nil
			}
			m, cmd := saveOrdinaryPorts(t, portsModel(t, b))
			m, duplicate := update(m, special(tea.KeyEnter))
			if duplicate != nil || writes != 0 {
				t.Fatal("repeated Save started a second write")
			}
			m, _ = update(m, actionCmd(t, cmd)())
			if writes != 1 || m.busy || m.network.Open || !m.network.Applied || m.snapshot.RuntimeSettings.HTTPPort != 19090 ||
				m.snapshot.Controller != "127.0.0.1:9097" || m.page != "settings" || m.focus != "runtime-settings" {
				t.Fatal("save did not return directly to the updated Settings row")
			}
		})
	}
}

func TestRuntimePortsInputOwnsDigitsPasteAndNormalCharacters(t *testing.T) {
	m := portsModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
	m.network.Mixed.SetValue("")
	for _, char := range "1234567q" {
		m, _ = update(m, key(string(char)))
	}
	if m.network.Mixed.Value() != "1234567q" || m.page != "settings" || m.quitting || m.wizard.Open {
		t.Fatal("port input lost printable characters to global shortcuts")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.busy || m.network.ProxyFieldError("ports.mixed") == "" || hasAction(m.targets, "ports.save") {
		t.Fatal("invalid port started a backend task without an input error")
	}
	m.network.Mixed.SetValue("")
	m, _ = update(m, paste("0000000000000001x"))
	if m.network.Mixed.Value() != "0000000000000001x" || m.network.ProxyFieldError("ports.mixed") == "" {
		t.Fatal("invalid pasted port was silently truncated to a valid number")
	}
	m.network.Mixed.SetValue("")
	m, _ = update(m, paste("18080"))
	for steps := 0; m.network.Focus != "ports.http" && steps < len(m.network.Controls); steps++ {
		m, _ = update(m, special(tea.KeyTab))
	}
	if m.network.Focus != "ports.http" || m.network.Mixed.Value() != "18080" {
		t.Fatal("Tab did not reach the HTTP editor while preserving the proxy port")
	}
	m.network.Field("ports.http").SetValue("")
	m, _ = update(m, paste("18080"), special(tea.KeyEnter))
	if m.busy || !strings.Contains(m.network.ProxyFieldError("ports.http"), "must differ") || hasAction(m.targets, "ports.save") {
		t.Fatal("duplicate listener ports were accepted")
	}
}

func TestRuntimePortsResizePreservesDraftAndKeepsActionsAccessible(t *testing.T) {
	m := portsModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
	m.network.Mixed.SetValue("18080")
	m.network.Field("ports.http").SetValue("19090")
	id := m.id
	for _, size := range [][2]int{{160, 45}, {120, 32}, {80, 24}, {60, 20}, {120, 18}, {20, 5}, {120, 32}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if !m.network.Open || m.network.Mixed.Value() != "18080" || m.network.Field("ports.http").Value() != "19090" || m.network.Focus != "ports.mixed" || m.id != id {
			t.Fatal("resize changed a draft, focus or task identity")
		}
		assertCanvas(t, m.View().Content, size[0], size[1])
		assertRegions(t, m.targets, size[0], size[1])
		if size[0] >= 34 && size[1] >= 10 {
			findTarget(t, m, "ports.cancel")
			findTarget(t, m, "ports.save")
			findTarget(t, m, "ports.mixed")
		}
	}
	m = reviewPorts(t, m)
	for _, size := range [][2]int{{120, 32}, {80, 24}, {60, 20}, {120, 18}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		findTarget(t, m, "ports.apply")
		findTarget(t, m, "ports.back")
		assertCanvas(t, m.View().Content, size[0], size[1])
		assertRegions(t, m.targets, size[0], size[1])
	}
}

func TestRuntimePortsCancellationWaitsForApplicationAndRejectsLateMessages(t *testing.T) {
	started := make(chan struct{})
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true}, applySettings: func(ctx context.Context, p app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
		close(started)
		<-ctx.Done()
		return app.RuntimeSettingsResult{}, ctx.Err()
	}}
	m, cmd := saveOrdinaryPorts(t, portsModel(t, b))
	run := actionCmd(t, cmd)
	done := make(chan tea.Msg, 1)
	go func() { done <- run() }()
	<-started
	m, _ = update(m, special(tea.KeyEscape))
	if !m.network.Open || !m.busy || !m.network.Cancelling {
		t.Fatal("cancel discarded the active task before recovery completed")
	}
	select {
	case msg := <-done:
		m, _ = update(m, msg)
	case <-time.After(time.Second):
		t.Fatal("cancellation did not propagate to the application")
	}
	if m.busy || !m.network.Open || m.network.Applied || !strings.Contains(m.network.Problem, "canceled") {
		t.Fatal("canceled task did not reach an explicit result")
	}
	m.network.Focus = "ports.save"
	m, cmd = update(m, special(tea.KeyEnter))
	id := m.id
	m, _ = update(m, networkMsg{id: id - 1, kind: "apply", result: app.RuntimeSettingsResult{Settings: app.RuntimeSettings{MixedPort: 9999}}})
	if !m.busy || m.id != id || m.network.Applied {
		t.Fatal("late application result replaced a newer review task")
	}
	m.cancel()
	_ = cmd
}

func TestRuntimePortsCancellingDisablesRepeatedCancelAction(t *testing.T) {
	m := portsModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
	m.network.Step, m.network.Cancelling, m.busy = "applying", true, true
	cancelCalls := 0
	m.cancel = func() { cancelCalls++ }
	m.layout()
	if hasAction(m.targets, "ports.cancel") || len(m.network.Controls) != 0 {
		t.Fatal("cancellation cleanup retained an executable or tabbable Cancel button")
	}
	if m.activateNetwork("ports.cancel") != nil || cancelCalls != 0 {
		t.Fatal("cancellation cleanup accepted a duplicate Cancel action")
	}
}

func TestRuntimePortsModalKeepsSharedSessionAndDoesNotClickThrough(t *testing.T) {
	m := focusedPortsEntry(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, 120, 32)
	background := findTarget(t, m, "nav.overview")
	m, cmd := clickTarget(t, m, "runtime-settings")
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.runtime.active || m.rulesVisible() {
		t.Fatal("modal interrupted shared monitoring or kept rules polling visible")
	}
	for _, hit := range m.targets {
		if !strings.HasPrefix(hit.ID, "ports.") && !strings.HasPrefix(hit.Tooltip.Owner, "ports.") {
			t.Fatal("background mouse target remained active")
		}
	}
	m, _ = click(m, background)
	if m.page != "settings" || !m.network.Open {
		t.Fatal("click passed through the ports modal")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.network.Open || m.focus != "runtime-settings" {
		t.Fatal("canceling an unconfirmed draft did not return to Settings")
	}
}

func TestRuntimePortsCommittedSuccessDoesNotBecomeFailureWhenRefreshFails(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true}}
	b.applySettings = func(ctx context.Context, p app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
		b.snapshotErr = errors.New("snapshot temporarily unavailable")
		return app.RuntimeSettingsResult{Settings: p.Proposed, Controller: "127.0.0.1:19090", Changed: true}, nil
	}
	m, cmd := saveOrdinaryPorts(t, portsModel(t, b))
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.network.Applied || m.network.Problem != "" || m.network.RefreshError == "" {
		t.Fatal("a dashboard read failure misclassified a committed port change")
	}
	for _, old := range []string{"ports.apply", "ports.save", "ports.back", "ports.retry"} {
		if cmd := m.activateNetwork(old); cmd != nil || m.busy || m.network.Step != "result" || !m.network.Applied {
			t.Fatalf("stale action %s reopened a committed draft", old)
		}
	}
}

func TestRuntimePortsConflictPreservesDraftAndAllowsCorrectionBeforeReview(t *testing.T) {
	checks, applies := 0, 0
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Service: service.Status{Active: true}}}
	b.prepareSettings = func(_ context.Context, settings app.RuntimeSettings) (app.RuntimeSettingsPlan, error) {
		checks++
		if checks == 1 {
			return app.RuntimeSettingsPlan{}, diag.New("diagnostic.settings.portUnavailable", "local %s port %s is unavailable", "tcp", "127.0.0.1:18080")
		}
		return app.RuntimeSettingsPlan{Proposed: settings, Active: true, Changed: true}, nil
	}
	b.applySettings = func(context.Context, app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
		applies++
		return app.RuntimeSettingsResult{}, nil
	}
	m := portsModel(t, b)
	m.network.Mixed.SetValue("18080")
	m.network.Field("ports.http").SetValue("19090")
	m.network.Focus = "ports.http"
	m, cmd := update(m, special(tea.KeyEnter))
	m, _ = update(m, actionCmd(t, cmd)())
	if m.busy || m.message != "" || m.network.Step != "edit" || m.network.Focus != "ports.mixed" || m.network.Mixed.Value() != "18080" || m.network.Field("ports.http").Value() != "19090" || !strings.Contains(m.network.ProxyFieldError("ports.mixed"), "18080") || hasAction(m.targets, "ports.save") {
		t.Fatal("conflict discarded the editable draft or did not expose the error")
	}
	m, _ = update(m, tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl})
	m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m, _ = update(m, paste("18081"))
	m, cmd = update(m, special(tea.KeyEnter))
	m, _ = update(m, actionCmd(t, cmd)())
	if checks != 2 || applies != 0 || m.network.Step != "applying" || m.network.Problem != "" || (m.network.Plan.Proposed.MixedPort != 18081 || m.network.Plan.Proposed.HTTPPort != 19090 || m.network.Plan.Proposed.ControllerPort != 9097) {
		t.Fatal("corrected ports were not reviewed independently before applying")
	}
}

func TestProxyPortConflictDuringApplyReopensOffendingField(t *testing.T) {
	backend := &fakeBackend{snapshot: app.Snapshot{Installed: true}}
	backend.applySettings = func(context.Context, app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
		return app.RuntimeSettingsResult{}, diag.New("diagnostic.settings.portUnavailable", "local %s port %s is unavailable", "tcp", "127.0.0.1:19090")
	}
	m, cmd := saveOrdinaryPorts(t, portsModel(t, backend))
	m, _ = update(m, actionCmd(t, cmd)())
	if m.network.Step != "edit" || m.network.Focus != "ports.http" || m.network.Applied || !strings.Contains(m.network.ProxyFieldError("ports.http"), "19090") || hasAction(m.targets, "ports.save") {
		t.Fatal("late bind conflict did not return to the failed input")
	}
	m, _ = clickTarget(t, m, "ports.mixed.clear")
	if m.network.ProxyFieldError("ports.http") == "" || hasAction(m.targets, "ports.save") {
		t.Fatal("editing an unrelated field cleared the failed port")
	}
	m, _ = clickTarget(t, m, "ports.http.clear")
	if m.network.ProxyFieldError("ports.http") != "" || !hasAction(m.targets, "ports.save") {
		t.Fatal("correcting the failed port did not restore review")
	}
}

func TestProxyPortBindPermissionErrorAppearsAtTheField(t *testing.T) {
	m := portsModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
	m.network.Field("ports.http").SetValue("80")
	m.network.Step = "preparing"
	m.acceptNetwork(networkMsg{id: m.id, kind: "prepare", err: diag.New("diagnostic.settings.portPermission", "binding %s %s is not permitted", "tcp", "127.0.0.1:80")})
	m.layout()
	if m.network.Focus != "ports.http" || m.network.ProxyFieldError("ports.http") == "" || m.network.Problem != "" || hasAction(m.targets, "ports.save") {
		t.Fatal("OS permission error did not identify the low port involved")
	}
}

func TestRuntimePortsShortWindowKeepsValidationAndFocusedFieldsVisible(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, size := range [][2]int{{80, 24}, {60, 18}, {40, 16}} {
			t.Run(fmt.Sprintf("%s/%dx%d", language, size[0], size[1]), func(t *testing.T) {
				m := portsModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
				m.locale = i18n.New(language)
				m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				m.network.Mixed.SetValue("18080")
				m.network.Field("ports.http").SetValue("18080")
				m, _ = update(m, special(tea.KeyEnter))
				if m.network.Focus != "ports.mixed" || m.network.ProxyFieldError("ports.mixed") == "" || m.network.ProxyFieldError("ports.http") == "" || m.busy {
					t.Fatal("duplicate ports did not mark both inputs without submitting")
				}
				for _, focused := range []string{"ports.http", "ports.tproxy", "ports.mixed", "ports.cancel"} {
					for attempts := 0; m.network.Focus != focused && attempts <= len(m.network.Controls); attempts++ {
						m, _ = update(m, special(tea.KeyTab))
					}
					hit := findTarget(t, m, focused)
					if m.network.Field(focused) != nil && (hit.H != 1 || hit.InputWidth < 5) {
						t.Fatalf("focused compact input was clipped: %+v", hit)
					}
					if message := m.network.ProxyFieldError(focused); message != "" {
						lines := strings.Split(ansi.Strip(m.screen), "\n")
						for offset, line := range strings.Split(layout.Wrap(message, m.network.Viewport.Width()), "\n") {
							if row := hit.Y + hit.H + offset; row >= len(lines) || !strings.Contains(lines[row], line) {
								t.Fatalf("focused %s lacks adjacent validation %q:\n%s", focused, line, ansi.Strip(m.screen))
							}
						}
					}
					findTarget(t, m, "ports.cancel")
					if hasAction(m.targets, "ports.save") || slices.Contains(m.network.Controls, "ports.save") {
						t.Fatal("invalid draft kept an active review action")
					}
					assertScreen(t, m, size[0], size[1])
				}
			})
		}
	}
}

func TestRuntimePortsHeightFitsContentAndShowsAllFiveEditorsAt80Columns(t *testing.T) {
	m := portsModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 60})
	if m.network.Viewport.TotalLineCount() > m.network.Viewport.Height() {
		t.Fatal("the dialog kept an unnecessary fixed height in a tall terminal")
	}
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m.locale = i18n.New(language)
		m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
		for _, id := range network.ProxyFields {
			if hit := findTarget(t, m, id); hit.H != 1 || hit.InputWidth < 5 {
				t.Fatalf("%s %s field was clipped on the initial 80x24 form: %+v", language, id, hit)
			}
		}
	}
}

func TestRuntimePortsLongFailureCanBeScrolledWithoutHidingActions(t *testing.T) {
	m := portsModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
	m.network.Mixed.SetValue("18080")
	m, _ = update(m, tea.WindowSizeMsg{Width: 60, Height: 18})
	m.network.Step = "preparing"
	m.acceptNetwork(networkMsg{id: m.id, kind: "prepare", err: errors.New(strings.Repeat("port conflict detail ", 50) + "END-OF-DIAGNOSTIC")})
	m.layout()
	if !strings.Contains(ansi.Strip(m.screen), "port conflict detail") {
		t.Fatal("prepare failure did not immediately expose its explanation")
	}
	for i := 0; i < 30 && !m.network.Viewport.AtBottom(); i++ {
		m, _ = update(m, special(tea.KeyPgDown))
	}
	if !strings.Contains(ansi.Strip(m.screen), "END-OF-DIAGNOSTIC") {
		t.Fatal("long diagnostic was truncated instead of remaining scrollable")
	}
	findTarget(t, m, "ports.cancel")
	findTarget(t, m, "ports.save")
	m.network.Focus, m.network.Reveal = "ports.http", true
	m.layout()
	if hit := findTarget(t, m, "ports.http"); hit.H != 1 || hit.InputWidth < 5 {
		t.Fatal("returning from the diagnostic failed to reveal the full input")
	}
}

func TestRuntimePortsLateResultCannotQuitWhileNewerRollbackIsPending(t *testing.T) {
	started, cleanupAllowed := make(chan struct{}), make(chan struct{})
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true}, applySettings: func(ctx context.Context, p app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
		close(started)
		select {
		case <-ctx.Done():
			return app.RuntimeSettingsResult{}, ctx.Err()
		case <-cleanupAllowed:
			return app.RuntimeSettingsResult{}, errors.New("validated fixture rollback")
		}
	}}
	m, cmd := saveOrdinaryPorts(t, portsModel(t, b))
	run := actionCmd(t, cmd)
	done := make(chan tea.Msg, 1)
	go func() { done <- run() }()
	<-started
	id := m.id
	m, cmd = confirmCtrlCForTest(m)
	if cmd != nil || !m.busy || !m.ctrlQuit.waiting || m.quitting || m.opCtx.Err() != nil {
		t.Fatal("Ctrl+C did not wait for the current task's rollback")
	}
	m, cmd = update(m, networkMsg{id: id - 1, kind: "apply"})
	if cmd != nil || !m.busy || !m.ctrlQuit.waiting || m.quitting || m.network.Applied || m.id != id {
		t.Fatal("late port result escaped a newer task's pending rollback")
	}
	close(cleanupAllowed)
	select {
	case msg := <-done:
		m, cmd = update(m, msg)
	case <-time.After(time.Second):
		t.Fatal("current task did not finish after rollback was released")
	}
	if m.busy || cmd == nil {
		t.Fatal("current task completion did not allow the pending quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("current rollback completion did not request a safe quit")
	}
}

func TestCommittedPortsSurfacePostApplyFailures(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, sample := range []struct {
			name                    string
			endpointErr, refreshErr error
		}{
			{"endpoint", errors.New("endpoint-write-offline"), nil},
			{"snapshot", nil, errors.New("snapshot-read-offline")},
			{"both", errors.New("endpoint-write-offline"), errors.New("snapshot-read-offline")},
			{"complete", nil, nil},
		} {
			t.Run(language+"/"+sample.name, func(t *testing.T) {
				b := &fakeBackend{snapshot: app.Snapshot{Installed: true}}
				b.applySettings = func(_ context.Context, plan app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
					b.snapshotErr = sample.refreshErr
					return app.RuntimeSettingsResult{Settings: plan.Proposed, Controller: "127.0.0.1:19090", Changed: true}, sample.endpointErr
				}
				m := portsModel(t, b)
				m.locale = i18n.New(language)
				m, cmd := saveOrdinaryPorts(t, m)
				m, _ = update(m, actionCmd(t, cmd)())
				screen := ansi.Strip(m.screen)
				if !m.network.Applied || m.network.Current.MixedPort != 18080 || (m.network.Open && !strings.Contains(screen, m.tr("ports.applied"))) || hasAction(m.targets, "ports.retry") {
					t.Fatalf("committed settings incorrectly presented for reapplication: %s", screen)
				}
				if sample.endpointErr == nil && sample.refreshErr == nil {
					if m.network.Open || m.focus != "runtime-settings" {
						t.Fatal("successful save did not return to the origin")
					}
					return
				}
				if len(m.notification.Items) != 1 {
					t.Fatalf("lost post-apply failure: %+v", m.notification.Items)
				}
				n := m.notification.Items[0]
				if n.Kind != "error" || !n.Critical || !strings.Contains(n.Message, m.tr("ports.applied")) {
					t.Fatalf("notification lost the committed outcome: %+v", n)
				}
				// Read the visible dialog columns so a wrapped error can span
				// two lines without including the dashboard behind the dialog.
				width := m.network.Viewport.Width()
				left := (m.width - width) / 2
				var visibleResult strings.Builder
				for _, line := range strings.Split(screen, "\n") {
					visibleResult.WriteString(strings.TrimSpace(ansi.Cut(line, left, left+width)))
				}
				for _, err := range []error{sample.endpointErr, sample.refreshErr} {
					if err != nil && (!strings.Contains(visibleResult.String(), err.Error()) || !strings.Contains(n.Details, err.Error())) {
						t.Fatalf("missing cause %v in result or notification: %s / %+v", err, screen, n)
					}
				}
			})
		}
	}
}

func TestExternalControlEditsSectionsAndReviewsSecretWithoutDisclosure(t *testing.T) {
	var replacement string
	current := app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}
	current.HTTPPort = 8080
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, ConfigReady: true, Service: service.Status{Active: true}, RuntimeSettings: current}}
	b.getSettings = func(context.Context) (app.RuntimeSettings, error) { return current, nil }
	prepared, applied := 0, 0
	b.prepareSettings = func(_ context.Context, next app.RuntimeSettings) (app.RuntimeSettingsPlan, error) {
		prepared++
		if next.NewSecret != replacement || next.ControllerPort != 9098 || next.HTTPSAddress != "[::1]:9443" || next.CertificatePath != "server.crt" || next.PrivateKeyPath != "server.key" || next.RoutingMark != 16 || next.DoHPath != "/dns-query" || next.AllowedOrigins != "https://one.example\nhttps://two.example" || !next.AllowPrivateNetwork || next.HTTPPort != 8080 || next.MixedPort != 7897 {
			t.Fatal("the control editor lost a setting or changed a proxy listener")
		}
		next.NewSecret = ""
		return app.RuntimeSettingsPlan{Current: current, Proposed: next, Active: true, Changed: true, SecretChanged: true, RestartRequired: true}, nil
	}
	b.applySettings = func(_ context.Context, p app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
		applied++
		if !p.SecretChanged || p.Proposed.NewSecret != "" || p.Proposed.ControllerPort != 9098 {
			t.Fatal("apply did not receive the reviewed plan")
		}
		b.snapshot.RuntimeSettings = p.Proposed
		return app.RuntimeSettingsResult{Settings: p.Proposed, Changed: true, Restarted: true}, nil
	}
	m := focusedPortsEntry(b, 120, 60)
	m.focus = "settings.externalControl"
	m.layout()
	m, cmd := clickTarget(t, m, "settings.externalControl")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.network.Kind != "control" || m.network.Focus != network.ControlEnabledID || m.network.Field("ports.secret").Value() != "example-api-key" || hasAction(m.targets, "ports.https") {
		t.Fatal("external control did not open on its base fields")
	}
	m.network.Field("ports.address").SetValue("127.0.0.1:9098")
	m, _ = clickTarget(t, m, network.RandomSecretID)
	first := m.network.Field("ports.secret").Value()
	m, _ = update(m, special(tea.KeyEnter))
	replacement = m.network.Field("ports.secret").Value()
	if len(replacement) != 32 || first == replacement || !strings.Contains(ansi.Strip(m.screen), replacement) || prepared != 0 || applied != 0 {
		t.Fatal("generating an API key should only replace the visible draft")
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 24})
	m, _ = update(m, special(tea.KeyTab))
	m, cmd = update(m, special(tea.KeyEnter))
	if m.network.Focus != "ports.copyControlSecret" || actionCmd(t, cmd)() != tea.SetClipboard(replacement)() {
		t.Fatal("Tab after Random should reach Copy and copy the full new key")
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 60})
	m, _ = clickTarget(t, m, "ports.tlsSection")
	m.network.Field("ports.https").SetValue("[::1]:9443")
	m.network.Field("ports.cert").SetValue("server.crt")
	m.network.Field("ports.key").SetValue("server.key")
	m, _ = clickTarget(t, m, "ports.corsSection")
	m, _ = clickTarget(t, m, "ports.origins")
	m, _ = update(m, paste("https://one.example"), special(tea.KeyEnter), paste("https://two.example"))
	m, _ = update(m, special(tea.KeyTab), special(tea.KeyEnter), special(tea.KeyTab))
	m, _ = update(m, special(tea.KeyEnter))
	m.network.Field("ports.mark").SetValue("0x10")
	m.network.Field("ports.doh").SetValue("/dns-query")
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
	m, cmd = clickTarget(t, m, "ports.save")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.network.Step != "review" || prepared != 1 || applied != 0 {
		t.Fatal("review did not stop before applying")
	}
	doc, buttons, _ := m.networkDocument(150)
	if buttons[len(buttons)-1].Label != m.tr("ports.apply_restart") || m.network.Focus != "ports.back" {
		t.Fatal("external control review needs a restart action and safe initial focus")
	}
	plain := ansi.Strip(strings.Join(doc.Lines, "\n"))
	for _, want := range []string{"127.0.0.1:9097 → 127.0.0.1:9098", m.tr("access.secretChange"), "https://two.example", "[::1]:9443", "0 → 16", m.tr("ports.restart_warning")} {
		if !strings.Contains(plain, want) {
			t.Errorf("review omitted %q", want)
		}
	}
	if strings.Contains(plain, replacement) || strings.Contains(plain, "8080") {
		t.Fatal("review exposed raw credentials or an unrelated proxy field")
	}
	m, _ = clickTarget(t, m, "ports.back")
	if m.network.Field("ports.secret").Value() != replacement || m.network.Textarea("ports.origins").Value() != "https://one.example\nhttps://two.example" {
		t.Fatal("back discarded the draft")
	}
	m, cmd = clickTarget(t, m, "ports.save")
	m, _ = update(m, actionCmd(t, cmd)())
	m, cmd = clickTarget(t, m, "ports.apply")
	m, _ = update(m, actionCmd(t, cmd)())
	if prepared != 2 || applied != 1 || !m.network.Applied || m.snapshot.RuntimeSettings.ControllerPort != 9098 || len(m.network.Access.Inputs) != 0 || strings.Contains(ansi.Strip(m.screen), replacement) {
		t.Fatal("application lost the reviewed result or retained the secret draft")
	}
	if m.network.Open || m.focus != "settings.externalControl" {
		t.Fatal("did not return to the external control row")
	}
}

func TestExternalControlCanDisableHTTPWhileKeepingLocalSocketAndHTTPS(t *testing.T) {
	const socket = "/run/user/1000/lazyclash/control.sock"
	current := app.RuntimeSettings{MixedPort: 7897, ControllerHost: "::1", ControllerPort: 9097}
	current.HTTPSAddress = "[::1]:9443"
	b := &fakeBackend{
		snapshot:    app.Snapshot{Installed: true, Service: service.Status{Active: true}, ControlSocket: socket, RuntimeSettings: current},
		getSettings: func(context.Context) (app.RuntimeSettings, error) { return current, nil },
	}
	m := focusedPortsEntry(b, 120, 60)
	m, cmd := clickTarget(t, m, "settings.externalControl")
	m, _ = update(m, actionCmd(t, cmd)())
	doc, _, _ := m.networkDocument(78)
	body := ansi.Strip(strings.Join(doc.Lines, "\n"))
	if strings.Contains(body, socket) || strings.Contains(body, m.tr("access.controlSocket")) {
		t.Fatal("external control editor exposed the private management socket")
	}
	m.network.Field("ports.address").SetValue("")
	m.layout()
	m, cmd = clickTarget(t, m, "ports.save")
	m, _ = update(m, actionCmd(t, cmd)())
	next := m.network.Plan.Proposed
	if m.network.Step != "review" || next.ControllerHost != "" || next.ControllerPort != 0 || next.HTTPSAddress != current.HTTPSAddress {
		t.Fatalf("disabling HTTP failed or changed HTTPS: %#v", next)
	}
	doc, _, _ = m.networkDocument(78)
	body = ansi.Strip(strings.Join(doc.Lines, "\n"))
	if !strings.Contains(body, "[::1]:9097 → "+m.tr("access.disabled")) {
		t.Fatalf("review omitted the HTTP disable: %s", body)
	}
}

func TestExternalControlCanEnableHTTPFromDisabled(t *testing.T) {
	current := app.RuntimeSettings{MixedPort: 7897}
	b := &fakeBackend{
		snapshot:    app.Snapshot{Installed: true, RuntimeSettings: current},
		getSettings: func(context.Context) (app.RuntimeSettings, error) { return current, nil },
	}
	m := focusedPortsEntry(b, 120, 60)
	if plain := ansi.Strip(m.screen); !strings.Contains(plain, m.tr("settings.externalControl")) || !hasAction(m.targets, settings.ExternalControlToggleID) {
		t.Fatalf("settings did not show the external controller switch: %s", plain)
	}
	m, cmd := clickTarget(t, m, "settings.externalControl")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.network.Field("ports.address") != nil || hasAction(m.targets, "ports.address") {
		t.Fatal("disabled HTTP listener offered an editable address")
	}
	m, _ = update(m, special(tea.KeySpace))
	if !m.network.Access.ControlEnabled || m.network.Field("ports.address").Value() != "127.0.0.1:9090" {
		t.Fatal("enabling unconfigured network listeners did not offer the loopback default")
	}
	m, cmd = clickTarget(t, m, "ports.save")
	m = finishDirectSave(t, m, cmd)
	if next := m.network.Result.Settings; m.network.Open || next.ControllerPort != 9090 || !next.ExternalControlEnabled() {
		t.Fatalf("enabling HTTP did not reach review: %#v", next)
	}
}

func TestExternalControlSwitchRetainsHTTPSOnlyAcrossEdits(t *testing.T) {
	current := app.RuntimeSettings{MixedPort: 7897}
	current.HTTPSAddress, current.CertificatePath, current.PrivateKeyPath = "[::1]:9443", "fixture.crt", "fixture.key"
	current.AllowedOrigins, current.RoutingMark, current.DoHPath = "https://one.example\nhttps://two.example", 16, "/dns-query"
	for _, paused := range []bool{false, true} {
		current.ExternalControlPaused = paused
		b := &fakeBackend{
			snapshot:    app.Snapshot{Installed: true, RuntimeSettings: current},
			getSettings: func(context.Context) (app.RuntimeSettings, error) { return current, nil },
		}
		m := openControlCopyTest(t, b)
		m, _ = update(m, tea.WindowSizeMsg{Width: 48, Height: 22})
		if m.network.Focus != network.ControlEnabledID || m.network.Access.ControlEnabled == paused {
			t.Fatalf("pause %t: first control did not match the saved listener state", paused)
		}
		for _, width := range []int{28, 72} {
			doc, _, _ := m.networkDocument(width)
			body := ansi.Strip(strings.Join(doc.Lines, "\n"))
			for _, summary := range []string{"[::1]:9443", m.tr("access.originCount", 2), m.tr("access.markSummary", "16"), "/dns-query"} {
				if !strings.Contains(body, summary) {
					t.Fatalf("width %d: missing collapsed summary %q", width, summary)
				}
			}
		}
		m, _ = update(m, special(tea.KeyTab))
		first := "ports.address"
		if paused {
			first = "ports.copyControlSecret"
		}
		if m.network.Focus != first {
			t.Fatalf("pause %t: Tab reached %q, want %q", paused, m.network.Focus, first)
		}
		m, _ = update(m, shiftTab())
		if m.network.Focus != network.ControlEnabledID {
			t.Fatal("Shift+Tab did not return to the switch")
		}
		m, _ = clickTarget(t, m, network.ControlEnabledID)
		if m.network.Access.ControlEnabled != paused || m.network.Access.Inputs["ports.address"].Value() != "" {
			t.Fatal("toggling an HTTPS-only configuration added HTTP or kept the prior switch state")
		}
		m, cmd := clickTarget(t, m, "ports.save")
		m = finishDirectSave(t, m, cmd)
		want := current
		want.ExternalControlPaused = !paused
		if m.network.Result.Settings != want {
			t.Fatal("toggling changed settings beyond the network listener switch")
		}
	}
}

func TestExternalControlPauseShowsAndSavesOnlyStoredValues(t *testing.T) {
	current := app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}
	current.HTTPSAddress, current.CertificatePath, current.PrivateKeyPath = "[::1]:9443", "saved.crt", "saved.key"
	current.AllowedOrigins, current.AllowPrivateNetwork = "https://one.example\nhttps://two.example", true
	current.RoutingMark, current.DoHPath = 32, "/saved-doh"
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, RuntimeSettings: current}}
	b.getSettings = func(context.Context) (app.RuntimeSettings, error) { return current, nil }
	m := openControlCopyTest(t, b)
	m, _ = clickTarget(t, m, "ports.address.clear")
	m, _ = update(m, paste("invalid-address"))
	m, _ = clickTarget(t, m, network.RandomSecretID)
	draftSecret := m.network.Field("ports.secret").Value()
	m, _ = clickTarget(t, m, network.ControlEnabledID)
	for _, section := range []string{"ports.tlsSection", "ports.corsSection", "ports.advancedSection"} {
		m.activateNetwork(section)
	}
	for _, width := range []int{28, 72} {
		doc, _, _ := m.networkDocument(width)
		for _, id := range network.ControllerFields[1:] {
			if hasAction(doc.Targets, id) || hasAction(doc.Targets, id+".clear") || m.network.Field(id) != nil || m.network.Textarea(id) != nil {
				t.Fatalf("width %d: paused listener allows editing %s", width, id)
			}
		}
		if hasAction(doc.Targets, network.RandomSecretID) || hasAction(doc.Targets, "ports.copyHTTPControl") || hasAction(doc.Targets, "ports.copyHTTPSControl") {
			t.Fatal("paused listener offered a random key or a live address")
		}
		body := ansi.Strip(strings.Join(doc.Lines, "\n"))
		for _, saved := range []string{"127.0.0.1:9097", "[::1]:9443", "saved.crt", "saved.key", "https://one.example", "https://two.example", "32", "/saved-doh", m.network.Access.SavedSecret} {
			if !strings.Contains(body, saved) {
				t.Fatalf("paused listener omitted a saved value at width %d", width)
			}
		}
		if strings.Contains(body, draftSecret) || strings.Contains(body, "invalid-address") {
			t.Fatal("paused listener displayed an unsaved value")
		}
	}
	m.layout()
	m, cmd := clickTarget(t, m, "ports.copyControlSecret")
	if actionCmd(t, cmd)() != tea.SetClipboard(m.network.Access.SavedSecret)() {
		t.Fatal("copy while paused did not use the saved key")
	}
	m.activateNetwork(network.RandomSecretID)
	m.activateNetwork("ports.address.clear")
	m.activateNetwork("ports.private")
	m, _ = clickTarget(t, m, network.ControlEnabledID)
	if m.network.Field("ports.address").Value() != "invalid-address" || m.network.Field("ports.secret").Value() != draftSecret || !m.network.Access.Private {
		t.Fatal("returning to the enabled draft lost edits or accepted a disabled action")
	}
	m, _ = update(m, special(tea.KeySpace))
	m, cmd = clickTarget(t, m, "ports.save")
	m = finishDirectSave(t, m, cmd)
	want := current
	want.ExternalControlPaused = true
	if m.network.Result.Settings != want {
		t.Fatal("pausing validated or wrote dormant edits")
	}
}

func TestProxyPortEditorCanDisableMixedAndPreservesExternalControl(t *testing.T) {
	s := app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}
	s.AllowLAN, s.HTTPSAddress = true, "127.0.0.1:9443"
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true}, getSettings: func(context.Context) (app.RuntimeSettings, error) { return s, nil }}
	m := portsModel(t, b)
	m.network.Mixed.SetValue("")
	m.network.Field("ports.http").SetValue("8080")
	m.network.Field("ports.socks").SetValue("1080")
	m.network.Field("ports.redir").SetValue("7892")
	m.network.Field("ports.tproxy").SetValue("7893")
	m.layout()
	m, cmd := clickTarget(t, m, "ports.save")
	m = finishDirectSave(t, m, cmd)
	p := m.network.Result.Settings
	if p.MixedPort != 0 || p.HTTPPort != 8080 || p.SOCKSPort != 1080 || p.RedirPort != 7892 || p.TProxyPort != 7893 || !p.AllowLAN || p.ControllerPort != 9097 || p.HTTPSAddress != s.HTTPSAddress {
		t.Fatal("proxy port editing did not isolate its five settings")
	}
}

func TestProxyPortReviewRequiresAnActualValidChange(t *testing.T) {
	m := portsModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
	for _, test := range []struct {
		value   string
		port    int
		invalid bool
	}{
		{"", 0, false}, {"0", 0, false}, {"000", 0, false}, {"1", 1, false}, {"80", 80, false},
		{"65535", 65535, false}, {"65536", 0, true}, {"-1", 0, true}, {"+1", 0, true}, {"3.5", 0, true}, {"port", 0, true},
	} {
		m.network.Field("ports.http").SetValue(test.value)
		m.layout()
		runtimeSettings, reviewable := m.networkEditor().PortProposal()
		wantReview := !test.invalid && test.port != 0
		if reviewable != wantReview || hasAction(m.targets, "ports.save") != wantReview || slices.Contains(m.network.Controls, "ports.save") != wantReview {
			t.Fatalf("input %q: reviewable=%v, controls=%v", test.value, reviewable, m.network.Controls)
		}
		if (m.network.ProxyFieldError("ports.http") != "") != test.invalid || (!test.invalid && runtimeSettings.HTTPPort != test.port) {
			t.Fatalf("input %q: port=%d, field error=%q", test.value, runtimeSettings.HTTPPort, m.network.ProxyFieldError("ports.http"))
		}
		if !wantReview {
			m, _ = update(m, special(tea.KeyEnter))
			if m.busy || m.network.Step != "edit" {
				t.Fatalf("input %q: disabled review submitted by keyboard", test.value)
			}
		}
	}
}

func TestProxyPortZeroNormalizesOnKeyboardAndMouseBlur(t *testing.T) {
	for _, mouse := range []bool{false, true} {
		m := portsModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
		m, _ = clickTarget(t, m, "ports.mixed.clear")
		m, _ = update(m, key("0"))
		if m.network.Mixed.Value() != "0" || !hasAction(m.targets, "ports.save") {
			t.Fatal("zero did not disable the enabled mixed port")
		}
		if mouse {
			m, _ = clickTarget(t, m, "ports.http")
		} else {
			m, _ = update(m, special(tea.KeyTab))
		}
		if m.network.Focus != "ports.http" || m.network.Mixed.Value() != "" || hasAction(m.targets, "ports.mixed.clear") {
			t.Fatalf("mouse=%v: zero field failed to normalize on blur", mouse)
		}
		m, cmd := clickTarget(t, m, "ports.save")
		m, _ = update(m, actionCmd(t, cmd)())
		if m.network.Step != "review" || m.network.Plan.Proposed.MixedPort != 0 {
			t.Fatal("disabled port did not reach review as 0")
		}
	}
}

func TestProxyPortDetectsControllerAddressConflicts(t *testing.T) {
	current := app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}
	current.HTTPSAddress = "192.0.2.10:9443"
	for _, lan := range []bool{false, true} {
		current.AllowLAN = lan
		m := portsModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}, getSettings: func(context.Context) (app.RuntimeSettings, error) { return current, nil }})
		for _, tc := range []struct {
			value    string
			conflict bool
		}{{"9097", true}, {"9443", lan}} {
			m.network.Field("ports.socks").SetValue(tc.value)
			m.layout()
			if got := m.network.ProxyFieldError("ports.socks"); (got != "") != tc.conflict || hasAction(m.targets, "ports.save") == tc.conflict {
				t.Fatalf("LAN=%v SOCKS=%s: error=%q", lan, tc.value, got)
			}
		}
		if !lan {
			m.network.Step = "preparing"
			m.acceptNetwork(networkMsg{id: m.id, kind: "prepare", err: diag.New("diagnostic.settings.portUnavailable", "local %s port %s is unavailable", "tcp", current.HTTPSAddress)})
			m.layout()
			if m.network.Problem == "" || m.network.ProxyFieldError("ports.socks") != "" {
				t.Fatal("an unavailable controller on another address incorrectly marked the SOCKS port")
			}
		}
	}
}

func TestPausedControllerFreesPortsForProxyAndStartConflict(t *testing.T) {
	current := app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9090, ExternalControlPaused: true}
	current.HTTPSAddress = "127.0.0.1:9443"
	m := portsModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}, getSettings: func(context.Context) (app.RuntimeSettings, error) { return current, nil }})
	for _, address := range []string{"9090", "9443"} {
		m.network.Mixed.SetValue(address)
		if _, valid := m.networkEditor().PortProposal(); !valid {
			t.Fatalf("proxy editor rejected paused controller port %s", address)
		}
		if _, valid := m.startPortProposal(); !valid {
			t.Fatalf("start conflict rejected paused controller port %s", address)
		}
	}
}

func TestProxyPortPlatformControlsEditingAndReview(t *testing.T) {
	for _, test := range []struct {
		os      string
		visible int
	}{{"windows", 3}, {"darwin", 4}, {"linux", 5}, {"android", 5}, {"", 5}} {
		t.Run(test.os, func(t *testing.T) {
			current := app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}
			current.CoreOS = test.os
			// Inaccessible stored values must not participate in conflict validation.
			if test.visible < 5 {
				current.TProxyPort = 80
			}
			if test.visible < 4 {
				current.RedirPort = 80
			}
			m := portsModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}, getSettings: func(context.Context) (app.RuntimeSettings, error) { return current, nil }})
			for i, id := range network.ProxyFields {
				visible := i < test.visible
				if (m.network.Field(id) != nil) != visible || slices.Contains(m.network.Controls, id) != visible || hasAction(m.targets, id) != visible {
					t.Fatalf("platform %q incorrectly exposed %s; controls=%v", test.os, id, m.network.Controls)
				}
			}
			m.network.Field("ports.http").SetValue("80")
			m.layout()
			m, cmd := clickTarget(t, m, "ports.save")
			m = finishDirectSave(t, m, cmd)
			want := current
			want.HTTPPort = 80
			if m.network.Result.Settings != want {
				t.Fatal("changing HTTP modified an unrelated runtime setting")
			}
		})
	}
}

func TestAllowLANUpdatesOnlyThatSettingFromTheCurrentInstance(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, ConfigReady: true}}
	current := app.RuntimeSettings{MixedPort: 7897, ControllerPort: 19097}
	current.HTTPPort, current.HTTPSAddress = 8081, "127.0.0.1:9443"
	b.getSettings = func(context.Context) (app.RuntimeSettings, error) { return current, nil }
	writes := 0
	b.applySettings = func(_ context.Context, p app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
		want := current
		want.AllowLAN = true
		if p.Proposed != want || p.Current != current {
			t.Fatal("LAN switch overwrote settings changed after the dashboard snapshot")
		}
		b.snapshot.RuntimeSettings = p.Proposed
		writes++
		return app.RuntimeSettingsResult{Settings: p.Proposed, Changed: true}, nil
	}
	m := focusedPortsEntry(b, 120, 60)
	m, cmd := saveLANToggle(t, m)
	m = finishDirectSave(t, m, cmd)
	if writes != 1 || !m.snapshot.RuntimeSettings.AllowLAN || m.busy {
		t.Fatal("LAN switch did not persist and refresh")
	}
}

func TestControlErrorsRestoreCollapsedSectionAndDraft(t *testing.T) {
	m := focusedPortsEntry(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, 120, 60)
	m, cmd := clickTarget(t, m, "settings.externalControl")
	m, _ = update(m, actionCmd(t, cmd)())
	m.network.Textarea("ports.origins").SetValue("malformed")
	m.network.Step = "preparing"
	m.acceptNetwork(networkMsg{id: m.id, kind: "prepare", err: diag.New("diagnostic.settings.corsOrigin", "CORS requires one valid origin per line")})
	m.layout()
	if !m.network.Access.Sections["ports.corsSection"] || m.network.Focus != "ports.origins" || m.network.Textarea("ports.origins").Value() != "malformed" || m.network.Problem == "" {
		t.Fatal("backend error did not reveal the invalid CORS draft")
	}
	findTarget(t, m, "ports.origins")
}

func TestOrdinarySaveRechecksRiskAfterStalePlan(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Service: service.Status{Active: true}}}
	writes := 0
	b.applySettings = func(_ context.Context, plan app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
		writes++
		if writes == 1 {
			return app.RuntimeSettingsResult{}, diag.New("diagnostic.settings.reviewChanged", "service changed since preflight")
		}
		return app.RuntimeSettingsResult{Changed: true, Settings: plan.Proposed, Restarted: plan.RestartRequired}, nil
	}
	m, cmd := saveOrdinaryPorts(t, portsModel(t, b))
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.network.Open || m.network.Step != "edit" || m.network.Problem == "" || m.network.Mixed.Value() != "18080" {
		t.Fatal("rejected plan lost the draft or the correction")
	}
	current := m.network.Current
	b.prepareSettings = func(_ context.Context, next app.RuntimeSettings) (app.RuntimeSettingsPlan, error) {
		return app.RuntimeSettingsPlan{Current: current, Proposed: next, Active: true, Changed: true, RestartRequired: true}, nil
	}
	m, cmd = clickTarget(t, m, "ports.save")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.network.Focus != "ports.back" || m.network.Step != "review" || writes != 1 {
		t.Fatal("retry auto-applied a newly required restart")
	}
	m, cmd = clickTarget(t, m, "ports.apply")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.network.Open || !m.network.Result.Restarted || writes != 2 {
		t.Fatal("confirmed retry did not apply exactly once")
	}
}
