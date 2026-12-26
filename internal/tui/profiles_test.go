package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
)

type profileBackend struct {
	*fakeBackend
	applied int
}

func (b *profileBackend) Apply(context.Context, string) error {
	b.applied++
	return nil
}

func profileJobMessage(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	if cmd == nil {
		t.Fatal("missing profile command")
	}
	msg := cmd()
	// Update may batch an operation together with runtime or notification
	// subscriptions. Run the operation through those wrappers before updating
	// the model; a BatchMsg itself does not execute any backend work.
	for {
		nested, ok := msg.(tea.BatchMsg)
		if !ok {
			break
		}
		if len(nested) == 0 {
			t.Fatal("empty nested operation batch")
		}
		msg = nested[0]()
	}
	return msg
}

func profileJobResult(t *testing.T, cmd tea.Cmd) resultMsg {
	t.Helper()
	msg := profileJobMessage(t, cmd)
	result, ok := msg.(resultMsg)
	if !ok {
		t.Fatalf("profile operation produced %T instead of a result", msg)
	}
	return result
}

func finishProfileJob(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	result := profileJobResult(t, cmd)
	m, cmd = update(m, result)
	if result.savedProfile != nil && m.busy {
		m, _ = update(m, profileJobResult(t, cmd))
	}
	return m
}

func TestProfileSourceInputScrollsLongPathOnOneLine(t *testing.T) {
	for _, width := range []int{160, 80, 60, 40} {
		m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}})
		m.width, m.height = width, 24
		m.page = "profiles"
		m.activate("add")
		m.input.SetValue("/tmp/" + strings.Repeat("long-directory/", 20) + "config-visible.yaml")
		m.layout()
		view := ansi.Strip(m.View().Content)
		if !strings.Contains(view, "config-visible.yaml") {
			t.Fatalf("width %d wrapped or hid the path tail:\n%s", width, view)
		}
		assertCanvas(t, m.View().Content, width, 24)
	}
}

func TestProfileCreateFormSubmitsRemoteMetadataAndClosesOnSuccess(t *testing.T) {
	var got app.ProfileDraft
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true}, createProfile: func(_ context.Context, draft app.ProfileDraft) error {
		got = draft
		return nil
	}}
	m := ready(b)
	m.page = "profiles"
	m.activate("profiles.create")
	if m.form != "profile-create" {
		t.Fatal("new profile action did not open the dedicated form")
	}
	for _, size := range [][2]int{{120, 30}, {80, 24}, {60, 20}, {40, 16}} {
		m.width, m.height = size[0], size[1]
		m.layout()
		assertCanvas(t, m.View().Content, size[0], size[1])
	}
	m.profileDialogs.fields.name.SetValue("Travel")
	m.profileDialogs.fields.description.SetValue("personal route")
	m.profileDialogs.fields.source.SetValue("https://example.com/profile.yaml")
	m.profileDialogs.fields.field = profileCreateSource
	m.profileDialogs.fields.source.Focus()
	m, cmd := update(m, special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if got.Name != "Travel" || got.Description != "personal route" || got.Address != "https://example.com/profile.yaml" {
		t.Fatalf("unexpected profile draft: %+v", got)
	}
	if m.form != "" {
		t.Fatal("successful profile creation left the form open")
	}
}

func TestProfileToolbarKeepsSourceForRetryAndClearsItAfterSuccess(t *testing.T) {
	const source = "/tmp/example.yaml"
	var drafts []app.ProfileDraft
	m := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}, createProfile: func(_ context.Context, draft app.ProfileDraft) error {
		drafts = append(drafts, draft)
		if len(drafts) == 1 {
			return errors.New("read failed")
		}
		return nil
	}}, 80, 24)
	m.activate("profiles.url")
	m, _ = update(m, tea.PasteMsg{Content: source})
	for attempt := 1; attempt <= 2; attempt++ {
		var cmd tea.Cmd
		m, cmd = clickTarget(t, m, "profiles.add")
		m = finishProfileJob(t, m, cmd)
		if attempt == 1 && m.profilesUI.URL.Value() != source {
			t.Fatal("failed import lost the source")
		}
	}
	if m.profilesUI.URL.Value() != "" {
		t.Fatal("successful import left a stale source")
	}
	if len(drafts) != 2 || drafts[0].Address != source || drafts[0] != drafts[1] {
		t.Fatalf("unexpected submitted drafts: %+v", drafts)
	}
}

func TestFirstImportShowsSavedCardBeforeActivation(t *testing.T) {
	for _, form := range []bool{false, true} {
		saved := app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "first", Name: "Work", Description: "Example"}, AutoActivate: true}
		b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Applied: "default"}, saveProfile: func(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error) {
			return saved, nil
		}}
		calls := 0
		b.completeImport = func(_ context.Context, got app.ProfileSaveResult) error {
			calls++
			if got != saved {
				t.Fatal("activation lost the saved profile receipt")
			}
			b.snapshot.Applied, b.snapshot.Profiles = saved.ID, []string{saved.ID}
			b.snapshot.ProfileDetails = []app.ProfileInfo{saved.ProfileInfo}
			b.snapshot.Service = service.Status{State: "inactive"}
			return nil
		}
		m := ready(b)
		m.page = "profiles"
		var cmd tea.Cmd
		if form {
			m.openProfileCreate()
			m.profileDialogs.fields.source.SetValue("/tmp/work.yaml")
			cmd = m.submitProfileCreate()
		} else {
			m.profilesUI.URL.SetValue("/tmp/work.yaml")
			cmd = m.beginProfileURLImport()
		}
		importOperation := m.notification.operation.ID
		m.syncNotification()
		buttons := m.profileView().Toolbar(80)
		if form {
			buttons = m.profileFormFooter(48)
		}
		if len(m.notification.Items) != 0 || !strings.Contains(ansi.Strip(strings.Join(buttons.Lines, "\n")), m.tr("profiles.importing")) {
			t.Fatalf("form=%t: download status missing from its button or leaked into notifications", form)
		}
		result := profileJobResult(t, cmd)
		oldGeneration := m.statusGeneration
		m, cmd = update(m, result)
		if calls != 0 || !m.busy || m.form != "" || m.profilesUI.URL.Value() != "" ||
			len(m.snapshot.ProfileDetails) != 1 || m.snapshot.ProfileDetails[0] != saved.ProfileInfo || m.snapshot.Applied != "default" {
			t.Fatalf("form=%t: saved card missing or activation shown prematurely", form)
		}
		items := m.notification.Items
		if len(items) != 0 || !m.checkingProfile(saved.ID) {
			t.Fatalf("form=%t: activation should show status only on the card: %+v", form, items)
		}
		// Late arrivals from the save or an earlier full read cannot remove the card or restart activation.
		m, _ = update(m, result)
		m, _ = update(m, coreStatusMsg{generation: oldGeneration, snapshot: b.snapshot})
		if len(m.snapshot.ProfileDetails) != 1 || m.snapshot.Profiles[0] != saved.ID {
			t.Fatal("late result changed the saved card")
		}
		m = finishProfileJob(t, m, cmd)
		want := m.tr("profiles.imported_selected", saved.Name) + "\n" + m.tr("feedback.next_start")
		if calls != 1 || m.busy || len(m.notification.Items) != 1 || m.notification.Items[0].Operation != importOperation || m.notification.Items[0].Kind != "done" || m.message != want {
			t.Fatalf("form=%t: first activation feedback = %q, notifications = %+v", form, m.message, m.notification.Items)
		}
	}
}

func TestAdditionalImportPublishesOnlyItsFinalResult(t *testing.T) {
	for _, reject := range []bool{false, true} {
		saved := app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "travel-id", Name: "Travel"}}
		b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Applied: "office"},
			saveProfile: func(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error) { return saved, nil }}
		b.completeImport = func(context.Context, app.ProfileSaveResult) error {
			info := saved.ProfileInfo
			info.Validated = !reject
			if reject {
				info.ValidationFailure = profile.ValidationFailure{Code: "diagnostic.config.validationRule", Entry: 2}
			}
			b.snapshot.ProfileDetails = []app.ProfileInfo{info}
			if reject {
				cause := diag.New(info.ValidationFailure.Code, "Mihomo could not parse rule %d", 2)
				return diag.New("diagnostic.profile.validate", "profile %s failed core validation: %w", info.ID, cause)
			}
			return nil
		}
		m := ready(b)
		m.profilesUI.URL.SetValue("/tmp/travel.yaml")
		cmd := m.beginProfileURLImport()
		m.syncNotification()
		if len(m.notification.Items) != 0 {
			t.Fatal("download published a progress notification")
		}
		m, cmd = update(m, profileJobResult(t, cmd))
		if len(m.notification.Items) != 0 || !m.checkingProfile(saved.ID) {
			t.Fatalf("validation did not stay on the saved card: %+v", m.notification.Items)
		}
		m = finishProfileJob(t, m, cmd)
		kind, message := "done", m.tr("profiles.imported", saved.Name)
		if reject {
			kind = "error"
			message = m.tr("profiles.import_validation_failed", saved.Name) + "\n" + m.tr("diagnostic.config.validationRule", 2)
		}
		items := m.notification.Items
		if len(items) != 1 || items[0].Kind != kind || items[0].Message != message || items[0].Details != "" {
			t.Fatalf("reject=%t: unexpected import notices: %+v", reject, items)
		}
	}
}

func TestCommittedImportCancellationKeepsSnapshotWithoutCheckingOrSwitching(t *testing.T) {
	for _, first := range []bool{false, true} {
		saved := app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "saved", Name: "Work"}, AutoActivate: first}
		b := &fakeBackend{snapshot: app.Snapshot{Installed: true}, saveProfile: func(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error) {
			return saved, nil
		}}
		m := ready(b)
		m.profilesUI.URL.SetValue("/tmp/work.yaml")
		cmd := m.beginProfileURLImport()
		result := profileJobResult(t, cmd)
		m.cancelTask(false) // The write has committed but its message has not yet arrived.
		m, cmd = update(m, result)
		m, _ = update(m, result)
		if len(m.notification.Items) != 0 {
			t.Fatal("canceled import published a result before reconciling the saved snapshot")
		}
		b.snapshot = m.snapshot
		m = finishProfileJob(t, m, cmd)
		want := m.tr("feedback.profile_created", saved.Name)
		if first {
			want += "\n" + m.tr("profiles.activation_canceled")
		} else {
			want += "\n" + m.tr("profiles.validation_canceled")
		}
		if m.busy || len(m.snapshot.Profiles) != 1 || m.snapshot.Profiles[0] != saved.ID || m.profilesUI.URL.Value() != "" ||
			len(m.notification.Items) != 1 || m.notification.Items[0].Message != want {
			t.Fatalf("first=%t: lost saved outcome or started activation", first)
		}
	}
}

func TestRetrySavedProfileFromCardAndMenu(t *testing.T) {
	for _, entry := range []string{"card", "menu"} {
		t.Run(entry, func(t *testing.T) {
			m, b := profileClickModel(t, true, false, false, false)
			info := &b.snapshot.ProfileDetails[1]
			info.Validated = false
			info.ValidationFailure = profile.ValidationFailure{Code: "diagnostic.config.validationGeoSite"}
			m.adoptSnapshot(b.snapshot)
			b.refresh = func(context.Context, string) error {
				t.Fatal("retry requested the source")
				return nil
			}
			var checked string
			b.validateSaved = func(ctx context.Context, id string) error {
				checked = id
				info.Validated, info.ValidationFailure = true, profile.ValidationFailure{}
				return ctx.Err()
			}
			m.layout()
			var cmd tea.Cmd
			if entry == "menu" {
				m = profileMenuRightClick(t, m, "profile.0")
				m, cmd = chooseProfileMenuItem(t, m, "validate")
			} else {
				m.focus = "profiles.validate.0"
				m, cmd = update(m, special(tea.KeyEnter))
			}
			m = finishProfileJob(t, m, cmd)
			if checked != info.ID || !profileview.Info(&m.snapshot, info.ID).Validated || len(b.calls) != 0 {
				t.Fatalf("retry checked %q, selected %v, profile %+v", checked, b.calls, profileview.Info(&m.snapshot, info.ID))
			}
		})
	}
}

func TestCanceledImportPublishesOneResultAfterReadingTheSavedProfile(t *testing.T) {
	saved := app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "work", Name: "New name", Origin: "new.example"}}
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Profiles: []string{saved.ID}, ProfileDetails: profileFixtures(saved.ID)},
		saveProfile: func(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error) { return saved, nil }}
	m := ready(b)
	m.page = "profiles"
	m.openProfileCreate()
	m.profileDialogs.fields.source.SetValue("/tmp/work.yaml")
	cmd := m.submitProfileCreate()
	b.snapshotErr = errors.New("snapshot read interrupted")
	result := profileJobResult(t, cmd)
	m.cancelTask(false)
	m, cmd = update(m, result)
	if !m.busy || m.form != "" || len(m.snapshot.Profiles) != 1 || len(m.snapshot.ProfileDetails) != 1 ||
		m.snapshot.ProfileDetails[0] != saved.ProfileInfo || len(m.snapshot.UnvalidatedProfiles) != 1 || m.snapshot.UnvalidatedProfiles[0] != saved.ID {
		t.Fatal("the saved receipt did not immediately replace the obsolete card")
	}
	if len(m.notification.Items) != 0 {
		t.Fatalf("premature cancellation result: %+v", m.notification.Items)
	}
	failedRead := profileJobMessage(t, cmd)
	m, _ = update(m, failedRead)
	if m.busy || !m.snapshotStale || len(m.notification.Items) != 1 || !strings.Contains(m.notification.Items[0].Message, m.tr("feedback.profile_created", saved.Name)) ||
		m.notification.Items[0].Kind != "error" || !m.notification.Items[0].Critical || !strings.Contains(m.notification.Items[0].Details, b.snapshotErr.Error()) {
		t.Fatalf("save and subsequent observation failure = %+v; stale = %v", m.notification.Items, m.snapshotStale)
	}
	b.snapshotErr = nil
	b.snapshot.ProfileDetails[0] = saved.ProfileInfo
	cmd = m.refreshCoreStatus()
	m, _ = update(m, profileJobMessage(t, cmd))
	m, _ = update(m, failedRead)
	if m.snapshotStale || len(m.notification.Items) != 0 || m.snapshot.ProfileDetails[0] != saved.ProfileInfo {
		t.Fatal("recovered observation did not clear its own error or was overwritten by its stale predecessor")
	}
}

func TestFailedFirstActivationKeepsSavedProfileAvailable(t *testing.T) {
	saved := app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "first", Name: "Work"}, AutoActivate: true}
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Applied: "default"}, saveProfile: func(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error) {
		return saved, nil
	}}
	b.completeImport = func(ctx context.Context, _ app.ProfileSaveResult) error {
		b.snapshot.Profiles = []string{saved.ID}
		b.snapshot.ProfileDetails = []app.ProfileInfo{saved.ProfileInfo}
		return diag.New("diagnostic.profile.firstImportNotApplied", "subscription %s was saved, but automatic selection could not be confirmed: %w", saved.Name, ctx.Err())
	}
	m := ready(b)
	m.page = "profiles"
	m.profilesUI.URL.SetValue("/tmp/work.yaml")
	cmd := m.beginProfileURLImport()
	m, cmd = update(m, profileJobResult(t, cmd))
	m.cancelTask(false)
	m = finishProfileJob(t, m, cmd)
	if m.busy || m.snapshot.Applied != "default" || len(profileview.IDs(m.snapshot.Profiles)) != 1 || profileview.IDs(m.snapshot.Profiles)[0] != saved.ID ||
		!m.notification.critical || !strings.Contains(m.failure, "subscription Work was saved, but automatic selection could not be confirmed") || len(m.notification.Items) != 1 || m.notification.Items[0].Kind != "error" {
		t.Fatalf("saved import or actionable activation failure was hidden: %q, %+v", m.failure, m.notification.Items)
	}
	failedID := m.notification.Items[0].ID
	b.snapshot.Applied = saved.ID
	b.snapshot.Service.State = "inactive"
	cmd = m.applyProfile(saved.ID)
	m = finishProfileJob(t, m, cmd)
	if len(m.notification.Items) != 1 || m.notification.Items[0].ID != failedID || m.notification.Items[0].Kind != "done" ||
		m.message != m.tr("feedback.selected", saved.Name) || m.failure != "" {
		t.Fatalf("manual Use did not replace the activation failure: %+v", m.notification.Items)
	}
}

func TestFirstImportFeedbackObservesAConcurrentSelection(t *testing.T) {
	saved := app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "first", Name: "Work"}, AutoActivate: true}
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true}, saveProfile: func(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error) {
		return saved, nil
	}}
	b.completeImport = func(context.Context, app.ProfileSaveResult) error {
		b.snapshot.Applied = "other"
		b.snapshot.ProfileDetails = []app.ProfileInfo{{ID: "other", Name: "Other"}}
		return nil
	}
	m := ready(b)
	m.page = "profiles"
	m.profilesUI.URL.SetValue("/tmp/work.yaml")
	cmd := m.beginProfileURLImport()
	m, cmd = update(m, profileJobResult(t, cmd))
	m = finishProfileJob(t, m, cmd)
	if want := m.tr("feedback.selection_changed", m.tr("feedback.current", "Other")); m.failure != want || m.profilesUI.URL.Value() != "" {
		t.Fatalf("concurrent selection: failure = %q, source = %q", m.failure, m.profilesUI.URL.Value())
	}
}

func TestProfileCreateFormRetainsDraftAfterFailure(t *testing.T) {
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}, createProfile: func(context.Context, app.ProfileDraft) error {
		return diag.New("diagnostic.source.http", "subscription download failed (HTTP %d)", 503)
	}})
	m.page = "profiles"
	m.activate("profiles.create")
	m.profileDialogs.fields.name.SetValue("Travel")
	m.profileDialogs.fields.source.SetValue("https://example.com/profile.yaml")
	m.profileDialogs.fields.field = profileCreateSource
	m.profileDialogs.fields.source.Focus()
	m, cmd := update(m, special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if m.form != "profile-create" || m.profileDialogs.fields.name.Value() != "Travel" || m.profileDialogs.fields.source.Value() == "" {
		t.Fatal("failed creation discarded the editable draft")
	}
	if len(m.notification.Items) != 1 || m.notification.Items[0].Kind != "error" || !strings.Contains(m.notification.Items[0].Message, "HTTP 503") {
		t.Fatalf("missing download failure in the form: %+v", m.notification.Items)
	}
	m.width, m.height = 100, 30
	m.layout()
	if view := ansi.Strip(m.screen); strings.Count(view, "HTTP 503") != 1 || strings.Count(view, "×") != 1 {
		t.Fatal("expected a single download failure in the form", view)
	}
	m.profileCreateSetField(profileCreateCancel)
	m, _ = update(m, shiftTab())
	if !strings.HasPrefix(m.focus, "notification.close.") {
		t.Fatal("cannot focus the download result from the form", m.focus)
	}
	m, _ = update(m, special(tea.KeyEnter))
	if len(m.notification.Items) != 0 || m.form != "profile-create" || m.profileDialogs.fields.name.Value() != "Travel" {
		t.Fatal("dismissing the error lost the draft")
	}
}

func TestProfileCreateFormButtonsUseModalHitTargets(t *testing.T) {
	called := false
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}, createProfile: func(context.Context, app.ProfileDraft) error {
		called = true
		return nil
	}})
	m.page = "profiles"
	m.width, m.height = 120, 30
	m.activate("profiles.create")
	m.profileDialogs.fields.source.SetValue("https://example.com/profile.yaml")
	m.layout()
	m, cmd := clickTarget(t, m, "profile-create.save")
	m = finishProfileJob(t, m, cmd)
	if !called || m.form != "" {
		t.Fatal("modal Save target did not submit and close the form")
	}
}

func TestProfileDeletionRequiresConfirmation(t *testing.T) {
	var deletedName string
	b := &fakeBackend{
		snapshot:      app.Snapshot{Profiles: []string{"work"}, ProfileDetails: profileFixtures("default", "work")},
		deleteProfile: func(_ context.Context, name string) error { deletedName = name; return nil },
	}
	backend := &profileBackend{fakeBackend: b}
	m := ready(b)
	m.backend = backend
	m.page = "profiles"
	m.activate("profile.delete.0")
	if m.form != "profile-delete" || m.busy || deletedName != "" {
		t.Fatal("recipe deletion skipped confirmation")
	}
	m.profileDeleteSetFocus("profile-delete.confirm")
	cmd := m.formKey(special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if deletedName != "work" || backend.applied != 0 {
		t.Fatal("recipe deletion did not call the shared use case")
	}
}

func TestProfilePageShowsFailedUpdateAndAccurateActionRows(t *testing.T) {
	m := ready(&fakeBackend{snapshot: app.Snapshot{
		Installed: true, Profiles: []string{"work"}, Applied: "work", ProfilePending: true,
		ProfileDetails: []app.ProfileInfo{{ID: "default", Name: "default", Validated: true}, {ID: "work", Name: "work", Validated: true, Pending: true}},
	}})
	m.page = "profiles"
	body, _ := m.pageBody(150)
	plain := ansi.Strip(body)
	for _, text := range []string{m.tr("profiles.url_placeholder"), "⎘", m.tr("profiles.add"), m.tr("profiles.create"), m.tr("profiles.refresh_failed")} {
		if !strings.Contains(plain, text) {
			t.Fatalf("missing %q in profiles page", text)
		}
	}
	for _, width := range []int{18, 25, 40} {
		body, hits := m.pageBody(width)
		rows := strings.Split(body, "\n")
		for _, hit := range hits {
			if hit.Y < 0 || hit.H < 1 || hit.Y+hit.H > len(rows) || hit.X < 0 || hit.X+hit.W > width || ansi.StringWidth(rows[hit.Y]) > width {
				t.Fatalf("invalid action row at width %d: %+v", width, hit)
			}
		}
	}
}

func TestDeletingLastSavedProfileShowsEmptyLibrary(t *testing.T) {
	m, b := profileClickModel(t, true, true, false, false)
	b.deleteProfile = func(_ context.Context, id string) error {
		if id != "p-stable-profile-id" {
			t.Fatalf("deleted unexpected profile %q", id)
		}
		b.snapshot.Profiles = []string{"default"}
		b.snapshot.ProfileDetails = b.snapshot.ProfileDetails[:1]
		return nil
	}
	m = profileMenuRightClick(t, m, "profile.0")
	m, _ = chooseProfileMenuItem(t, m, "delete")
	m, cmd := clickTarget(t, m, "profile-delete.confirm")
	m = finishProfileJob(t, m, cmd)
	if !strings.Contains(ansi.Strip(m.View().Content), m.tr("empty.profiles.none")) || hasAction(m.targets, "profile.0") ||
		m.snapshot.Applied != "default" || !m.snapshot.Service.Active || len(b.calls) != 0 {
		t.Fatal("deleting the last saved profile should leave an empty library and preserve the running default")
	}
}
