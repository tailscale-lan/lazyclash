package tui

import (
	"context"
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
)

const savedProfileObservationKey = "profile.save-observation"

func (m *Model) profileDisplayName(id string) string {
	return profileview.Name(&m.snapshot, id, m.locale)
}

func (m *Model) importingProfile() bool {
	return m.busy && m.notification.operation.profileImport
}

func (m *Model) beginProfileImport(draft app.ProfileDraft, operation string) tea.Cmd {
	locale, backend := m.locale, m.backend
	title := m.tr("profiles.import_title")
	if operation == "profile.create" {
		title = m.tr("profiles.create_title")
	}
	key := notificationKey(operation, draft.Address)
	m.resolveNotificationIssue(key)
	return m.beginAction(m.tr("profiles.importing"), func(ctx context.Context) resultMsg {
		saved, err := backend.SaveProfile(ctx, draft)
		if err != nil {
			return resultMsg{err: err}
		}
		return resultMsg{savedProfile: &saved, success: locale.T("feedback.profile_created", profile.DisplayName(saved.Name, saved.ID))}
	}, notificationOperation{Key: key, Context: title, profileImport: true})
}

// Show the committed card as soon as the snapshot is available for validation.
// A later full snapshot reconciles library order and changes from other sessions.
func (m *Model) finishProfileSave(saved app.ProfileSaveResult, canceled bool) tea.Cmd {
	if !slices.Contains(m.snapshot.Profiles, saved.ID) {
		m.snapshot.Profiles = append(m.snapshot.Profiles, saved.ID)
	}
	index := slices.IndexFunc(m.snapshot.ProfileDetails, func(info app.ProfileInfo) bool { return info.ID == saved.ID })
	if index < 0 {
		m.snapshot.ProfileDetails = append(m.snapshot.ProfileDetails, saved.ProfileInfo)
	} else {
		m.snapshot.ProfileDetails = slices.Clone(m.snapshot.ProfileDetails)
		m.snapshot.ProfileDetails[index] = saved.ProfileInfo
	}
	unvalidated := m.snapshot.UnvalidatedProfiles
	index, found := slices.BinarySearch(unvalidated, saved.ID)
	if saved.Validated && found {
		m.snapshot.UnvalidatedProfiles = slices.Delete(slices.Clone(unvalidated), index, index+1)
	} else if !saved.Validated && !found {
		m.snapshot.UnvalidatedProfiles = slices.Insert(slices.Clone(unvalidated), index, saved.ID)
	}
	if m.quitting {
		return nil
	}
	if canceled {
		if saved.AutoActivate {
			m.message += "\n" + m.tr("profiles.activation_canceled")
		} else {
			m.message += "\n" + m.tr("profiles.validation_canceled")
		}
		// Reconcile the committed receipt before publishing the cancellation result.
		summary := m.message
		m.notification.operation.Key = savedProfileObservationKey
		return m.beginAction(m.tr("model.canceling"), func(context.Context) resultMsg {
			return resultMsg{success: summary}
		}, m.notification.operation)
	}
	// Keep the import's notification and associate retries with the saved
	// profile now that it has an ID. Each phase still has its own cancellable job.
	action, success := "profile.validate", "profiles.imported"
	if saved.AutoActivate {
		action, success = "profile.apply", "profiles.imported_selected"
	}
	m.notification.operation.Key = notificationKey(action, saved.ID)
	backend := m.backend
	done := m.tr(success, profile.DisplayName(saved.Name, saved.ID))
	return m.beginAction(m.tr("profiles.validation_running"), func(ctx context.Context) resultMsg {
		result := resultMsg{completedImport: &saved, err: backend.CompleteProfileImport(ctx, saved)}
		if result.err == nil {
			result.success = done
		}
		return result
	}, m.notification.operation)
}

func (m *Model) beginProfileValidation(id string) tea.Cmd {
	name := m.profileDisplayName(id)
	backend := m.backend
	return m.begin(m.tr("profiles.validating", name), m.tr("profiles.validated", name), func(ctx context.Context) error {
		return backend.ValidateSavedProfile(ctx, id)
	}, m.profileNotification("validate", m.tr("profiles.validation"), id))
}

func (m *Model) checkingProfile(id string) bool {
	op := m.notification.operation.Key
	return m.busy && (op == notificationKey("profile.validate", id) || op == notificationKey("profile.apply", id))
}

// Keep the saved outcome visible when the second phase fails. The card and
// the notice use the same safe, localized cause from the checked snapshot.
func (m *Model) finishImportFailure(result resultMsg) {
	saved := result.completedImport
	if saved == nil || result.err == nil {
		return
	}
	name := profile.DisplayName(saved.Name, saved.ID)
	savedMessage := m.tr("feedback.profile_created", name)
	if result.actionSucceeded {
		m.failure = m.tr("feedback.refresh_failed", savedMessage)
		m.notification.operation.standaloneFailure = true
		return
	}
	if m.messageInformational {
		m.message = savedMessage + "\n" + m.message
		return
	}
	if info := profileview.Find(&result.snapshot, saved.ID); info != nil && info.ValidationFailure.Code != "" {
		// A stale receipt or a separate recovery error can coincide with an old
		// card failure. Only replace wrappers for this check's own diagnostic.
		for cause := result.err; cause != nil; cause = errors.Unwrap(cause) {
			if d, ok := cause.(*diag.Error); ok && (d.Code == "diagnostic.profile.build" || d.Code == "diagnostic.profile.validate") {
				m.failure = m.tr("profiles.import_validation_failed", name) + "\n" + profileview.FailureReason(m.locale, info.ValidationFailure)
				m.notification.details = ""
				m.notification.operation.standaloneFailure = true
				return
			}
		}
	}
	if !saved.AutoActivate {
		m.failure = savedMessage + "\n" + m.failure
	}
}

// The saved selection and a running core are distinct observations. A
// successful commit alone cannot establish which profile is now in use.
func (m *Model) finishProfileSelection(result resultMsg) {
	key := m.notification.operation.Key
	if !strings.HasPrefix(key, "profile.apply:") || !result.hasSnapshot || m.notification.critical || m.messageInformational {
		return
	}
	s := result.snapshot
	noProfile := s.Applied == "" || s.Applied == "default"
	targetConfirmed := key == notificationKey("profile.apply", s.Applied)
	name := profileview.Name(&s, s.Applied, m.locale)
	current := m.tr("feedback.current", name)
	if noProfile {
		current = m.tr("profiles.none_selected")
	}
	running := s.Service.Active && s.Service.State == "active"
	stopped := !s.Service.Active && s.Service.State == "inactive"
	runtimeKnown := s.Installed && s.ServiceError == "" && (stopped || running && s.APIError == "")
	if result.err != nil {
		if !targetConfirmed && s.Applied == result.previousProfile && runtimeKnown {
			// Preserve the concrete failure in Details when its text does not fit a card.
			withReason := current + "\n" + m.failure
			if ansi.StringWidth(withReason) <= 200 {
				m.failure = withReason
			} else {
				m.failure = m.tr("feedback.switch_failed", current)
			}
		}
		return
	}
	if !result.actionSucceeded {
		return
	}
	if !targetConfirmed {
		m.failure = m.tr("feedback.selection_changed", current)
		return
	}
	if !runtimeKnown {
		m.failure = m.tr("feedback.runtime_unconfirmed", result.success)
		switch {
		case s.ServiceError != "":
			m.notification.details = m.locale.Diagnostic(s.ServiceError, s.ServiceDiagnostic)
		case s.Service.Active && s.APIError != "":
			m.notification.details = m.locale.Diagnostic(s.APIError, s.APIDiagnostic)
		}
		return
	}
	m.message = m.tr("feedback.selected", name)
	if result.completedImport != nil {
		m.message = m.tr("profiles.imported_selected", name)
		if stopped {
			m.message += "\n" + m.tr("feedback.next_start")
		}
	}
}

func (m *Model) finishProfileInput(v resultMsg) {
	if m.profilesUI.Importing {
		if v.savedProfile != nil {
			m.profilesUI.URL.Reset()
		}
		m.profilesUI.Importing = false
	}
	if m.form == "profile-document" && v.actionSucceeded {
		m.closeProfileEditor()
		m.notification.operation.Dialog = false
	}
	if m.profileFieldsForm() && m.profileDialogs.fields.submitting {
		m.profileDialogs.fields.submitting = false
		if v.actionSucceeded {
			if m.form == "profile-create" {
				m.notification.operation.Dialog = false
			}
			m.closeProfileCreate()
		} else if m.form == "profile-create" {
			m.profileDialogs.fields.resultOperation = m.notification.operation.ID
		} else if issue, ok := errors.AsType[*diag.Error](v.err); ok {
			switch issue.Code {
			case "diagnostic.profile.emptyName":
				m.profileCreateSetField(profileCreateName)
				m.profileDialogs.fields.invalid = m.focus
			case "diagnostic.source.invalidUserAgent":
				if !m.profileSourceReadOnly(profileCreateUserAgent) && m.profileDialogs.fields.remoteSource() {
					m.profileCreateSetField(profileCreateUserAgent)
					m.profileDialogs.fields.invalid = m.focus
				}
			}
		}
	}
}
