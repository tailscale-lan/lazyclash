package tui

import (
	"context"
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func TestBackgroundInstallPhasesShareOneNotification(t *testing.T) {
	for _, returnToOverview := range []bool{false, true} {
		b := &fakeBackend{}
		m := ready(b)
		m, _ = update(m, tea.WindowSizeMsg{Width: 140, Height: 40})
		m, cmd := activateWizard(m, "install")
		m, _ = update(m, key("7"))
		if len(m.notification.Items) != 1 {
			t.Fatalf("leaving the installing page lost its operation: %+v", m.notification.Items)
		}
		id := m.notification.Items[0].ID
		origin := m.notification.operation
		for _, phase := range []string{"resolve", "prepare", "install"} {
			if m.job != phase || m.notification.operation.ID != origin.ID || len(m.notification.Items) != 1 || noticeByID(t, m, id).Kind != "working" {
				t.Fatalf("phase %s lost its installation identity: %+v", phase, m.notification.Items)
			}
			if phase == "install" {
				b.snapshot = onboardingDefaultSnapshot()
				if returnToOverview {
					m, _ = update(m, key("1"))
				}
			}
			m, cmd = update(m, inlineOperationMsg(t, cmd))
		}
		result := noticeByID(t, m, id)
		if m.busy || m.wizard.Step != core.Result || len(m.notification.Items) != 1 || result.Kind != "done" || result.Page != "overview" || result.Key != "install" {
			t.Fatalf("completed installation retained a working phase or lost its source: %+v", m.notification.Items)
		}
	}
}

func TestInlineVersionLookupKeepsFeedbackOnOverview(t *testing.T) {
	m := newTestModel(t.Context(), &fakeBackend{}, "en")
	m, cmd := update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	m, _ = update(m, tea.WindowSizeMsg{Width: 140, Height: 40})
	pending := m.inlineVersionCtx
	m, _ = update(m, key("4"), key("v"))
	if !m.connections.ClosedView || m.inlineVersionCtx != pending {
		t.Fatal("install version lookup prevented browsing connection history")
	}
	m, _ = update(m, key("7"))
	if m.busy || m.inlineVersionCtx == nil || len(m.notification.Items) != 0 {
		t.Fatalf("version check leaked feedback on the other page: %+v", m.notification.Items)
	}
	m, _ = clickTarget(t, m, "network")
	if !m.downloads.Open || pending.Err() == nil {
		t.Fatal("opening download settings did not interrupt the previous route's lookup")
	}
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if m.wizard.Problem != "" || m.busy || !m.downloads.Open || len(m.notification.Items) != 0 {
		t.Fatal("an aborted lookup wrote feedback in the open download settings")
	}
	m, _ = update(m, special(tea.KeyEscape))
	pending = m.inlineVersionCtx
	if m.downloads.Open || m.page != "settings" || m.focus != "network" || pending == nil {
		t.Fatal("closing download settings did not restore its focus and restart the lookup")
	}
	m, cmd = update(m, key("q"))
	if !m.quitting || pending.Err() == nil || cmd == nil {
		t.Fatal("quitting did not cancel the pending background lookup")
	}
}

func TestFailedInlineVersionLookupPreservesForegroundRefresh(t *testing.T) {
	m := newTestModel(t.Context(), &fakeBackend{}, "en")
	m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	pending := m.inlineVersionCtx
	m, _ = update(m, key("4"))
	refresh := m.refresh()
	job, request, focus, message := m.id, m.opCtx, m.focus, m.message
	m, _ = update(m, inlineVersionMsg{ctx: pending, err: errors.New("version lookup failed")})
	if !m.busy || m.job != "refresh" || m.id != job || request.Err() != nil ||
		m.page != "connections" || m.focus != focus || m.message != message || m.failure != "" {
		t.Fatal("the completed background lookup disturbed the active page or its refresh")
	}
	m, _ = update(m, inlineOperationMsg(t, refresh))
	m, _ = update(m, key("1"))
	if m.wizard.Problem != "version lookup failed" || !hasAction(m.contentTargets(), "setup.resolve") {
		t.Fatal("the install card lost the background failure and its retry action")
	}
}

func TestInitialSnapshotRetrySettlesBeforeOnboardingStarts(t *testing.T) {
	b := &fakeBackend{snapshotErr: errors.New("snapshot unavailable")}
	m := newTestModel(t.Context(), b, "en")
	m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	if len(m.notification.Items) != 1 || m.notification.Items[0].Key != "refresh" {
		t.Fatalf("startup failure has no refresh identity: %+v", m.notification.Items)
	}
	id := m.notification.Items[0].ID
	b.snapshotErr = nil
	cmd := m.refresh()
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if m.busy || m.inlineVersionCtx == nil || noticeByID(t, m, id).Kind != "done" {
		t.Fatalf("starting automatic setup left the resolved failure active: %+v", m.notification.Items)
	}
}

func TestSuccessfulProfileSettingsRetryResolvesCriticalFailure(t *testing.T) {
	original := app.ProfileSettings{ID: "profile", Name: "Original"}
	b := &fakeBackend{snapshot: app.Snapshot{Profiles: []string{original.ID}, ProfileDetails: profileFixtures(original.ID)},
		getProfileSettings: func(context.Context, string) (app.ProfileSettings, error) { return original, nil }}
	attempts := 0
	b.saveProfileSettings = func(_ context.Context, _ app.ProfileSettings) error {
		attempts++
		if attempts == 1 {
			b.snapshotErr = errors.New("snapshot offline")
			return errors.New("save failed")
		}
		b.snapshotErr = nil
		return nil
	}
	m := openSettingsForTest(t, profileInteractionsModel(b, 120, 32), original.ID)
	m.profileDialogs.fields.name.SetValue("New name")
	m.profileCreateSetField(profileCreateSave)
	m, cmd := update(m, special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if m.form != "profile-settings" || len(m.notification.Items) != 1 || !m.notification.Items[0].Critical {
		t.Fatalf("lost critical failure before retry: %+v", m.notification.Items)
	}
	id := m.notification.Items[0].ID
	m, cmd = update(m, special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if attempts != 2 || m.form != "" || len(m.notification.Items) != 1 || noticeByID(t, m, id).Kind != "done" {
		t.Fatalf("successful retry did not settle the original failure: %+v", m.notification.Items)
	}
}

func TestProfileReadFailuresResolveOnlyForTheirResource(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Profiles: []string{"one", "two"}, ProfileDetails: profileFixtures("one", "two")}}
	readErr := errors.New("unavailable")
	b.getProfileSettings = func(_ context.Context, id string) (app.ProfileSettings, error) {
		return app.ProfileSettings{ID: id, Name: id}, readErr
	}
	b.getDocument = func(_ context.Context, id string, kind app.ProfileDocumentKind) (app.ProfileDocument, error) {
		return app.ProfileDocument{ID: id, Kind: kind}, readErr
	}
	m := profileInteractionsModel(b, 120, 32)
	read := func(id string, kind app.ProfileDocumentKind) {
		var cmd tea.Cmd
		if kind == "" {
			cmd = m.openProfileSettings(id)
		} else {
			cmd = m.openProfileEditor(id, kind)
		}
		m, _ = update(m, cmd())
	}
	read("one", "")
	read("two", "")
	read("one", app.ProfileConfiguration)
	read("two", app.ProfileConfiguration)
	read("two", app.ProfileOverrides)
	if len(m.notification.Items) != 5 {
		t.Fatalf("distinct read failures overwrote each other: %+v", m.notification.Items)
	}
	otherSettings, otherDocument, otherKind := m.notification.Items[1].ID, m.notification.Items[2].ID, m.notification.Items[4].ID
	readErr = nil
	read("one", "")
	m.closeProfileCreate()
	read("two", app.ProfileConfiguration)
	t.Cleanup(m.profileDialogs.editor.cleanup)
	if len(m.notification.Items) != 3 {
		t.Fatalf("successful retries left their old failures: %+v", m.notification.Items)
	}
	for _, id := range []uint64{otherSettings, otherDocument, otherKind} {
		if noticeByID(t, m, id).Kind != "error" {
			t.Fatal("successful read resolved an unrelated error")
		}
	}
}
