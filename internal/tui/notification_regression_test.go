package tui

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func TestNotificationNavigationAndLocalControlsDoNotReplayPreviousFailure(t *testing.T) {
	m := noticeModel()
	m.snapshot.Profiles = []string{"work"}
	id := publishNotice(&m, "service.start", "error", "service failed")
	for _, action := range []string{"nav.profiles", "profile.0", "profiles.close", "profiles.url"} {
		m.activate(action)
		m, _ = update(m, tea.KeyReleaseMsg{})
		if len(m.notification.Items) != 1 || m.notification.Items[0].ID != id || m.notification.Items[0].Page != "overview" {
			t.Fatalf("local action %s replayed previous failure as another operation", action)
		}
	}
}

func TestSuccessfulRefreshRetryResolvesOriginalFailure(t *testing.T) {
	m := noticeModel()
	m.focus = "content"
	m, _ = update(m, key("g"))
	m, _ = update(m, resultMsg{id: m.id, transient: true, err: errors.New("state temporarily unavailable")})
	if len(m.notification.Items) != 1 {
		t.Fatal("failed refresh did not provide feedback")
	}
	id := m.notification.Items[0].ID
	m, _ = update(m, key("g"))
	m, _ = update(m, resultMsg{id: m.id, transient: true, success: "State refreshed", hasSnapshot: true, snapshot: m.snapshot})
	if len(m.notification.Items) != 1 || m.notification.Items[0].ID != id || m.notification.Items[0].Kind != "done" {
		t.Fatal("successful refresh retry left its original failure unresolved")
	}
}

func TestWizardMissingPostOperationSnapshotDoesNotPresentPreviousRuntimeAsKnown(t *testing.T) {
	m := ready(&fakeBackend{snapshot: app.Snapshot{
		Installed: true, ConfigReady: true,
		Service: service.Status{Active: true, State: "active"},
	}})
	m.openWizard(false)
	m.newJob("install")
	m, _ = update(m, wizardMsg{id: m.id, kind: "install", err: diag.New("diagnostic.wizard_refresh", "refresh dashboard: %w", errors.New("unavailable"))})
	if m.snapshot.ServiceError == "" || m.snapshot.Service.State != "unknown" {
		t.Fatal("wizard retained a known runtime state after its final observation failed")
	}
}

func TestPortsMissingPostOperationSnapshotDoesNotPresentPreviousRuntimeAsKnown(t *testing.T) {
	m := ready(&fakeBackend{snapshot: app.Snapshot{
		Installed: true, ConfigReady: true,
		Service: service.Status{Active: true, State: "active"},
	}})
	m.network = network.New()
	m.network.Open = true
	m.newJob("ports-apply")
	m, _ = update(m, networkMsg{id: m.id, kind: "apply", saveOutcome: saveOutcome{committed: true, refreshError: errors.New("unavailable")}})
	if m.snapshot.ServiceError == "" || m.snapshot.Service.State != "unknown" {
		t.Fatal("ports result retained a known runtime state after its final observation failed")
	}
}

func TestConnectionClosePreflightFailureDoesNotOverwriteUnrelatedOperation(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{closeConnection: func(context.Context, string, time.Time) error {
		return errors.New("connection is no longer active")
	}})
	id := publishNotice(&m, "service.start", "error", "service failed")
	m, _ = update(m, key("x"))
	m, cmd := clickTarget(t, m, "conn.close")
	m, _ = update(m, actionCmd(t, cmd)())
	if len(m.notification.Items) != 2 || noticeByID(t, m, id).Message != "service failed" {
		t.Fatal("close preflight failure overwrote an unrelated operation notification")
	}
}

func TestCriticalWizardFailureSurvivesDialogAndRetryUpdatesOriginal(t *testing.T) {
	fresh := app.Snapshot{Installed: true, ConfigReady: true, Service: service.Status{Active: true, State: "active"}}
	m := ready(&fakeBackend{snapshot: fresh})
	m.openWizard(false)
	m.newJob("install")
	m, _ = update(m, wizardMsg{id: m.id, kind: "install", err: diag.New("diagnostic.recovery.serviceFailed", "service recovery failed")})
	if len(m.notification.Items) != 1 || !m.notification.Items[0].Critical || m.notification.Items[0].Kind != "error" {
		t.Fatal("critical installation failure was discarded as dialog-only feedback")
	}
	id := m.notification.Items[0].ID
	m, _ = update(m, special(tea.KeyEscape))
	if m.wizard.Open || len(m.notification.Items) != 1 || noticeByID(t, m, id).Kind != "error" {
		t.Fatal("closing installation dialog discarded its unresolved critical failure")
	}
	m.openWizard(false)
	m.newJob("install")
	m.message = "Retrying installation"
	m.syncNotification()
	if len(m.notification.Items) != 1 || noticeByID(t, m, id).Kind != "working" {
		t.Fatal("same installation retry created another notification")
	}
	m, _ = update(m, wizardMsg{id: m.id, kind: "install", hasSnapshot: true, snapshot: fresh})
	item := noticeByID(t, m, id)
	if len(m.notification.Items) != 1 || item.Kind != "done" || item.Critical || m.snapshot.ServiceError != "" || m.snapshot.Service.State != "active" {
		t.Fatal("successful retry did not update its original failure and recover known page state")
	}
	if item.Started.IsZero() {
		t.Fatal("retry success waited behind the installation result dialog")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if noticeByID(t, m, id).Started != item.Started {
		t.Fatal("closing the dialog restarted the success clock")
	}
}

func TestCriticalPortsFailureSurvivesDialogWithoutChangingCommittedOutcome(t *testing.T) {
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true, ConfigReady: true, Service: service.Status{Active: true, State: "active"}}})
	m.width, m.height, m.focus = 120, 32, "runtime-settings"
	m.network = network.New()
	m.network.Open, m.network.ReturnFocus = true, "runtime-settings"
	m.newJob("ports-apply")
	m, _ = update(m, networkMsg{id: m.id, kind: "apply", saveOutcome: saveOutcome{committed: true, refreshError: errors.New("final observation unavailable")}})
	if !m.network.Applied || len(m.notification.Items) != 1 || !m.notification.Items[0].Critical {
		t.Fatal("refresh failure changed the committed port result or lost its uncertainty notification")
	}
	id := m.notification.Items[0].ID
	m.closeNetwork()
	m, _ = update(m, tea.KeyReleaseMsg{})
	if m.network.Open || noticeByID(t, m, id).Kind != "error" || m.snapshot.Service.State != "unknown" {
		t.Fatal("closing port result cleared the unresolved state uncertainty")
	}
}

func TestNotificationExpirationDoesNotMoveFocusFromAnotherItem(t *testing.T) {
	m := noticeModel()
	one := publishNotice(&m, "first", "done", "Saved")
	two := publishNotice(&m, "second", "error", "Retry failed")
	m.focus = fmt.Sprintf("notification.close.%d", two)
	m.notification.restoreFocus = "nav.overview"
	first := noticeByID(t, m, one)
	m, _ = update(m, notice.Expired{ID: one, Generation: first.Generation})
	if m.focus != fmt.Sprintf("notification.close.%d", two) {
		t.Fatal("another notification's expiration moved keyboard focus away from the selected control")
	}
}
