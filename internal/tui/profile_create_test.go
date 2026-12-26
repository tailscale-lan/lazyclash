package tui

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func TestProfileCreateKeyboardReachesActionsWithoutEditingHiddenInput(t *testing.T) {
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}})
	m.openProfileCreate()
	if m.focus != "profile-create.source" || !m.profileDialogs.fields.source.Focused() {
		t.Fatalf("initial focus = %s, want editable source", m.focus)
	}
	for _, want := range []int{profileCreateUserAgent, profileCreateCancel, profileCreateSave, profileCreateName, profileCreateDescription, profileCreateSource, profileCreateUserAgent, profileCreateCancel} {
		m, _ = update(m, special(tea.KeyTab))
		if m.profileDialogs.fields.field != want || m.focus != profileCreateFieldID(want) {
			t.Fatalf("Tab focus = %s, want %s", m.focus, profileCreateFieldID(want))
		}
	}
	for _, want := range []int{profileCreateUserAgent, profileCreateSource, profileCreateDescription} {
		m, _ = update(m, shiftTab())
		if m.profileDialogs.fields.field != want {
			t.Fatalf("Shift+Tab focus = %s, want %s", m.focus, profileCreateFieldID(want))
		}
	}
	m.profileCreateSetField(profileCreateCancel)
	if m.profileCreateActive() != nil {
		t.Fatal("Cancel still has an active editor")
	}
	m, _ = update(m, paste("must not enter the name"))
	if m.profileDialogs.fields.name.Value() != "" {
		t.Fatal("button focus forwarded pasted text into an unfocused input")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.form != "" || m.busy {
		t.Fatal("Enter on Cancel submitted or left the form open")
	}
}

func TestProfileCreateKeepsUserAgentDraftWhenSourceChanges(t *testing.T) {
	for _, submitRemote := range []bool{true, false} {
		var got app.ProfileDraft
		m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}, createProfile: func(_ context.Context, draft app.ProfileDraft) error {
			got = draft
			return nil
		}})
		m.openProfileCreate()
		m, _ = update(m, special(tea.KeyTab))
		const agent = "ExampleClient/1.0"
		m, _ = update(m, tea.PasteMsg{Content: agent})
		m, _ = update(m, shiftTab(), paste("/tmp/example.yaml"), special(tea.KeyTab))
		if m.profileDialogs.fields.field != profileCreateCancel || hasAction(m.targets, "profile-create.user-agent") {
			t.Fatal("local file kept the User-Agent control")
		}
		m, _ = update(m, shiftTab())
		want := ""
		if submitRemote {
			m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
			m, _ = update(m, paste("https://example.invalid/config.yaml"), special(tea.KeyTab))
			if m.profileDialogs.fields.field != profileCreateUserAgent || m.profileDialogs.fields.userAgent.Value() != agent {
				t.Fatal("returning to a remote URL lost the User-Agent draft")
			}
			m, _ = update(m, shiftTab())
			want = agent
		}
		m, cmd := update(m, special(tea.KeyEnter))
		m = finishProfileJob(t, m, cmd)
		if m.form != "" || got.Address == "" || got.UserAgent != want {
			t.Fatalf("saved User-Agent = %q, want %q for %q", got.UserAgent, want, got.Address)
		}
	}
}

func TestProfileCreateValidationFocusesSource(t *testing.T) {
	for _, address := range []string{"", "https://", "~unknown/profile.yaml"} {
		m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}})
		m.openProfileCreate()
		m.profileDialogs.fields.source.SetValue(address)
		m.profileDialogs.fields.name.SetValue("My profile")
		m.profileCreateSetField(profileCreateDescription)
		m, _ = update(m, special(tea.KeyEnter))
		if m.profileDialogs.fields.field != profileCreateSave {
			t.Fatal("Enter on Description did not focus Create")
		}
		m, _ = clickTarget(t, m, "profile-create.save")
		if m.failure == "" || m.busy || m.focus != "profile-create.source" || !m.profileDialogs.fields.source.Focused() ||
			m.profileDialogs.fields.source.Value() != address || m.profileDialogs.fields.name.Value() != "My profile" {
			t.Fatalf("validation for %q failed to restore the editable draft", address)
		}
	}
}

func TestProfileCreateSubmitsSourceAndMetadataTogether(t *testing.T) {
	var got app.ProfileDraft
	m := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}, createProfile: func(_ context.Context, draft app.ProfileDraft) error {
		got = draft
		return nil
	}}, 60, 20)
	m.openProfileCreate()
	m.profileDialogs.fields.source.SetValue("https://example.invalid/feed")
	m.profileDialogs.fields.userAgent.SetValue("Fixture/1.0")
	m.profileDialogs.fields.name.SetValue("Work")
	m.profileDialogs.fields.description.SetValue("Test profile")
	m.layout()
	m, cmd := clickTarget(t, m, "profile-create.save")
	m = finishProfileJob(t, m, cmd)
	want := app.ProfileDraft{Address: "https://example.invalid/feed", UserAgent: "Fixture/1.0", Name: "Work", Description: "Test profile"}
	if got != want {
		t.Fatalf("submitted profile draft = %+v, want %+v", got, want)
	}
}

func TestProfileCreateSubmitsOnlyOnceAndFreezesDraftUntilResult(t *testing.T) {
	calls := 0
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}, createProfile: func(context.Context, app.ProfileDraft) error {
		calls++
		return nil
	}})
	m.openProfileCreate()
	m.profileDialogs.fields.source.SetValue("https://example.invalid/profile.yaml")
	m.profileCreateSetField(profileCreateSource)
	m, cmd := update(m, special(tea.KeyEnter))
	id, address := m.id, m.profileDialogs.fields.source.Value()
	for _, key := range []tea.KeyPressMsg{special(tea.KeyEnter), special(tea.KeyTab), {Code: 'x', Text: "x"}} {
		m, _ = update(m, key)
	}
	m, _ = update(m, paste("other input"))
	m.profileCreateMouse("profile-create.name")
	if extra := m.profileCreateMouse("profile-create.save"); extra != nil {
		t.Fatal("Save submitted a second job while creating")
	}
	m.profileCreateMouse("profile-create.cancel")
	if m.id != id || m.profileDialogs.fields.source.Value() != address || m.profileDialogs.fields.field != profileCreateSource || m.form == "" {
		t.Fatal("busy input edited, canceled or replaced the in-flight creation")
	}
	m = finishProfileJob(t, m, cmd)
	if calls != 1 || m.form != "" || m.busy {
		t.Fatalf("creation calls = %d, form = %q, busy = %v", calls, m.form, m.busy)
	}
}

func TestProfileCreateEscapeCancelsWorkAndKeepsDraftForRetry(t *testing.T) {
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}, createProfile: func(ctx context.Context, _ app.ProfileDraft) error {
		return ctx.Err()
	}})
	m.openProfileCreate()
	m.profileDialogs.fields.source.SetValue("https://example.invalid/profile.yaml")
	m.profileCreateSetField(profileCreateSource)
	m, cmd := update(m, special(tea.KeyEnter))
	m, _ = update(m, special(tea.KeyEsc))
	if !m.busy || m.opCtx.Err() == nil || m.form == "" {
		t.Fatal("Escape did not wait for safe cancellation")
	}
	m = finishProfileJob(t, m, cmd)
	if m.busy || m.profileDialogs.fields.submitting || m.form != "profile-create" || m.profileDialogs.fields.source.Value() == "" {
		t.Fatal("canceled creation lost its draft or remained busy")
	}
}

func TestProfileCreateClosesCommittedDraftWhenStateRefreshFails(t *testing.T) {
	calls := 0
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true}, saveProfile: func(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error) {
		calls++
		return app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "work", Name: "Work"}, AutoActivate: true}, nil
	}}
	m := ready(b)
	m.openProfileCreate()
	m.profileDialogs.fields.source.SetValue("https://example.invalid/profile.yaml")
	m.profileCreateSetField(profileCreateSource)
	b.snapshotErr = errors.New("state read unavailable")
	m, cmd := update(m, special(tea.KeyEnter))
	m, cmd = update(m, profileJobResult(t, cmd))
	m = finishProfileJob(t, m, cmd)
	if calls != 1 || m.form != "" || m.profileDialogs.fields.profileInputs != nil {
		t.Fatal("committed creation remained ready to be submitted again")
	}
	if len(m.notification.Items) != 1 || m.notification.Items[0].Kind != "error" ||
		m.notification.Items[0].Message != m.tr("feedback.refresh_failed", m.tr("feedback.profile_created", "Work")) ||
		!strings.Contains(m.notification.Items[0].Details, "state read unavailable") {
		t.Fatalf("notification omitted the creation outcome or observation error: %+v", m.notification.Items)
	}
	if !m.snapshotStale || len(profileview.IDs(m.snapshot.Profiles)) != 1 || profileview.IDs(m.snapshot.Profiles)[0] != "work" {
		t.Fatalf("failed observation lost the committed card: %q, %q", m.message, m.failure)
	}
}

func TestProfileCreateCompletesLocalFileWithoutSubmitting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "配置 with spaces.yaml")
	testutil.NoError(t, os.WriteFile(path, []byte("rules: ['MATCH,DIRECT']\n"), 0600))
	var got app.ProfileDraft
	calls := 0
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}, createProfile: func(_ context.Context, draft app.ProfileDraft) error {
		calls++
		got = draft
		return nil
	}})
	m.openProfileCreate()
	m.profileDialogs.fields.description.SetValue("local route")
	m.profileDialogs.fields.source.SetValue(filepath.Join(dir, "配"))
	m.profileCreateSetField(profileCreateSource)
	request := m.paths.Request(m.profileDialogs.fields.source.Value())
	m, _ = update(m, request())
	m, _ = update(m, special(tea.KeyTab))
	if m.profileDialogs.fields.source.Value() != path || m.profileDialogs.fields.field != profileCreateSource || m.busy || calls != 0 {
		t.Fatal("Tab did not complete the local path without creating a profile")
	}
	// A completed file is also an exact match in the next asynchronous listing.
	// Tab must now reach the next field instead of repeating the same match.
	matches := profiles.ReadPathMatches(m.profileDialogs.fields.source.Value())
	matches.Generation = m.paths.Generation
	m, _ = update(m, matches)
	m, _ = update(m, special(tea.KeyTab))
	if m.profileDialogs.fields.field != profileCreateCancel || m.busy || calls != 0 {
		t.Fatal("Tab on an already completed file did not reach the footer")
	}
	m, _ = update(m, special(tea.KeyTab))
	if m.profileDialogs.fields.field != profileCreateSave || m.busy || calls != 0 {
		t.Fatal("Tab did not focus Create without submitting")
	}
	m, cmd := update(m, special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if calls != 1 || got.Address != path || got.Name != "" || got.Description != "local route" {
		t.Fatalf("local metadata or automatic naming intent was lost: %+v", got)
	}
}

func TestProfileCreateResizeKeepsActionsAndErrorsVisible(t *testing.T) {
	for _, size := range [][2]int{{120, 30}, {80, 24}, {60, 20}, {40, 16}, {40, 14}} {
		m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}})
		m.width, m.height = size[0], size[1]
		m.openProfileCreate()
		m.profileCreateSetField(profileCreateSource)
		m.failure = "Test failure"
		m.paths.Active = true
		m.paths.Matches = []profiles.PathMatch{{Label: "candidate-a"}, {Label: "candidate-b"}, {Label: "candidate-c"}, {Label: "candidate-d"}}
		m.layout()
		view := m.View().Content
		assertCanvas(t, view, size[0], size[1])
		if !strings.Contains(ansi.Strip(view), "Test failure") {
			t.Fatalf("error hidden at %dx%d:\n%s", size[0], size[1], ansi.Strip(view))
		}
		rows := strings.Split(ansi.Strip(view), "\n")
		for id, label := range map[string]string{"profile-create.save": "Create", "profile-create.cancel": "Cancel"} {
			target := findTarget(t, m, id)
			visible := ansi.Cut(rows[target.Y], target.X, target.X+target.W)
			if !strings.Contains(visible, label) {
				t.Fatalf("%s target covers %q at %dx%d", id, visible, size[0], size[1])
			}
		}
	}
}
