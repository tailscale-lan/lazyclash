package tui

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

const (
	customizationForm           = "profile-customization"
	profileGlobalOverrideAction = "profiles.global-override"
	globalOverridePage          = overrides.GlobalPage
)

const (
	customText = "customization.text"
	customAdd  = "customization.add"
)

type customizationBackend interface {
	overrides.Store
	SetProfileOverrideEnabled(context.Context, string, bool) error
	BuildProfileLocalBaseline(context.Context, app.ProfileCustomization) ([]byte, error)
}

type customizationEditor struct {
	overrides.Workspace
	refreshParent bool
	id, origin    string
	viewerTitle   string
	returnFromDoc bool
	localDiff     workspaceLocalDiff
}

type customizationResult struct {
	id        uint64
	operation string
	session   overrides.Session
	global    *app.ProfileDocument
	err       error
	saveOutcome
}

func (c *customizationEditor) start(id, origin string, workspace overrides.Workspace) {
	c.resetWorkspaceLocalDiff()
	*c = customizationEditor{
		Workspace: workspace,
		id:        id, origin: origin,
	}
}

func (m *Model) openProfileCustomization(id, origin string) tea.Cmd {
	return m.openProfileCustomizationPage(id, origin, "hub")
}

func (m *Model) openProfileDiagnostics(id string) tea.Cmd {
	cmd := m.openProfileCustomization(id, "profile-diagnostics")
	if cmd == nil {
		return nil
	}
	c := &m.profileDialogs.customization
	c.PreviewTab = "diagnostics"
	if !m.customizationWide() {
		c.Open("preview", overrides.ListID)
	}
	c.Page.Focus = overrides.PreviewPrefix + c.PreviewTab
	return cmd
}

func (m *Model) openProfileCustomizationPage(id, origin, page string) tea.Cmd {
	backend, ok := m.backend.(customizationBackend)
	if !ok {
		return nil
	}
	m.profilesUI.Blur()
	m.form, m.name = customizationForm, id
	c := &m.profileDialogs.customization
	c.start(id, origin, overrides.NewWorkspace(backend, page, overrides.RowID(0)))
	m.failure = ""
	if page == "hub" {
		c.Page.Focus = overrides.RailPreview
	}
	focus := c.BeginEditor(m.locale)
	if focus != nil {
		return tea.Batch(m.reloadCustomization(), focus)
	}
	return m.reloadCustomization()
}

func (m *Model) openGlobalOverride() tea.Cmd {
	if _, ok := m.backend.(customizationBackend); !ok {
		return nil
	}
	c := &m.profileDialogs.customization
	if m.form == customizationForm && c.WorkspacePage() {

		c.Open(globalOverridePage, overrides.ListID)
	} else {
		m.profilesUI.Blur()
		m.form, m.name = customizationForm, ""
		c.start("", profileGlobalOverrideAction, overrides.NewWorkspace(nil, globalOverridePage, overrides.BackID))
	}
	c.Global, c.refreshParent = nil, false
	c.Page.Focus = overrides.BackID
	m.failure = ""
	return m.reloadCustomization()
}

func (m *Model) runCustomizationJob(operation string, work func(context.Context) customizationResult) tea.Cmd {
	c := &m.profileDialogs.customization
	c.Editor.BlockedDelete = nil
	title, profileID := m.tr("customization.title"), c.id
	if c.Page.Name == globalOverridePage {
		title, profileID = m.tr("customization.global"), ""
	}
	ctx := m.newJob("profile.customization."+operation, m.profileNotification("customization."+operation, title, profileID))
	id, backend := m.id, m.backend
	m.message = m.tr("customization.working")
	if operation == "save" && c.IncrementalPage() {
		m.message = m.incrementalLabel("saving")
	}
	return tea.Batch(func() tea.Msg {
		result := work(ctx)
		result.id, result.operation = id, operation
		if result.err == nil && (operation == "save" || operation == "override") {
			// The write has committed. Neither follow-up read can undo it.
			ctx, cancel := afterActionContext(ctx)
			defer cancel()
			var documentErr error
			if operation == "override" {
				doc, err := backend.GetProfileDocument(ctx, "", app.ProfileOverrides)
				if err == nil {
					result.global = &doc
				}
				documentErr = err
			}
			snapshot, err := backend.Snapshot(ctx)
			if err != nil {
				err = diag.New("diagnostic.refresh_state", "refresh current state: %w", err)
			}
			result.saveOutcome = observedSave(true, snapshot, err)
			result.refreshError = errors.Join(documentErr, err)
		}
		return result
	}, m.spinner.Tick)
}

func (m *Model) acceptCustomization(msg customizationResult) tea.Cmd {
	if m.form != customizationForm || !m.finishJob(msg.id) {
		return nil
	}
	if m.quitting {
		return tea.Quit
	}
	m.message = ""
	c := &m.profileDialogs.customization
	if msg.err != nil {
		if msg.operation == "load" || msg.operation == "reload" {
			if c.Page.Name == globalOverridePage {
				c.Global = nil
			} else if c.Draft.Token != "" {
				// Returning from a saved override supersedes the entire parent
				// preview, including the edit token and any pending local diff.
				c.start(c.id, c.origin, overrides.NewWorkspace(nil, "hub", overrides.CloseID))
			}
			if msg.operation == "reload" {
				m.message = m.tr("profile_editor.saved")
				m.customizationRefreshFailure(errors.Join(msg.refreshError, msg.err))
				return nil
			}
		}
		c.Editor.RejectPreview()
		if !errors.Is(msg.err, context.Canceled) {
			m.failure = m.localizeError(msg.err)
		}
		return nil
	}
	if msg.committed {
		m.reconcileSave(msg.saveOutcome)
	}
	if c.Page.Name == globalOverridePage {
		// A failed document read must not leave the old toggle actionable.
		c.Global = msg.global
	} else {
		c.Session = msg.session
		if msg.operation != "preview" {
			c.resetWorkspaceLocalDiff()
		}
	}
	if msg.operation != "preview" || !c.IncrementalPage() {
		c.Inline.Stale = true
	}
	if msg.operation == "preview" && !c.IncrementalPage() {
		c.Page.Focus = overrides.ListID
	}
	m.resolveNotificationIssue(m.notification.operation.Key)
	if msg.operation == "save" && c.IncrementalPage() {
		m.finishIncrementalSave(msg)
	} else if msg.operation == "save" {
		m.message = m.customizationSaveMessage(msg)
		m.messageInformational = true
	} else if msg.operation == "override" {
		c.refreshParent = true
		m.message = m.tr("customization.saved")
		m.messageInformational = true
	}
	if msg.refreshError != nil {
		if msg.operation == "reload" {
			m.message = m.tr("profile_editor.saved")
		}
		m.customizationRefreshFailure(msg.refreshError)
	}
	if msg.operation == "preview" && c.IncrementalPage() {
		if id := c.AcceptPreview(); id != "" {
			return m.focusIncremental(id)
		}
	}
	return nil
}

func (m *Model) customizationRefreshFailure(err error) {
	if c := &m.profileDialogs.customization; c.Page.Name == globalOverridePage {
		c.Page.Focus = overrides.BackID
	}
	m.failure = m.tr("feedback.refresh_failed", m.message)
	m.notification.details = m.locale.Error(err)
	m.notification.critical = diag.RequiresAttention(err)
	m.notification.operation.standaloneFailure = true
	m.notification.operation.Key = savedProfileObservationKey
}

func (m *Model) updateCustomizationEdits(edits mihomo.ConfigEdits) tea.Cmd {
	c := &m.profileDialogs.customization
	draft := c.Draft
	draft.Edits = edits
	return m.previewCustomization(draft)
}

func (m *Model) previewCustomization(draft app.ProfileCustomization) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.Page.Name == "input" {
		c.Text = textarea.Model{}
		c.BackToList()
	}
	session := c.Session
	return m.runCustomizationJob("preview", func(ctx context.Context) customizationResult {
		next, err := session.Preview(ctx, draft)
		return customizationResult{session: next, err: err}
	})
}

func (m *Model) saveCustomization() tea.Cmd {
	c := &m.profileDialogs.customization
	if m.busy || m.quitting {
		return nil
	}
	if c.IncrementalPage() && c.Editor.HasUnaddedInput() {
		m.failure = m.incrementalLabel("pending_add")
		if c.Editor.Mode == overrides.YAMLMode {
			return m.focusIncremental(overrides.FormTabID)
		}
		if field, _ := m.overrideView().AdditionInput(); field != "" {
			return m.focusIncremental(field)
		}
		return nil
	}
	if !c.CanSave() {
		return nil
	}
	draft := c.Draft
	if c.HasUnstagedYAML() {
		var err error
		draft, err = c.SubmitYAML(false)
		if err != nil {
			m.failure = m.localizeError(err)
			return m.focusIncremental(overrides.YAMLTextID)
		}
	}
	if c.IncrementalPage() {
		m.focusIncremental(overrides.SaveID)
	}
	session := c.Session
	return m.runCustomizationJob("save", func(ctx context.Context) customizationResult {
		next, err := session.Save(ctx, draft)
		return customizationResult{session: next, err: err}
	})
}

func (m *Model) finishIncrementalSave(result customizationResult) {
	label := "customization.editor.saved"
	if result.session.Draft.Reloaded && result.session.Draft.Applied && !result.session.Draft.Pending {
		label = "customization.editor.saved_applied"
	}
	c := &m.profileDialogs.customization
	if c.FinishEditor(true) {

		if result.refreshError == nil {
			m.publishScoped(m.tr(label))
			return
		}
	} else {
		m.closeCustomization()
		// Publish only this terminal result; progress and failures belong to the editor.
		m.notification.operation.Dialog = false
		m.notification.operation.Context = ""
	}
	m.message = m.tr(label)
}

func (m *Model) customizationSaveMessage(result customizationResult) string {
	draft, snapshot := result.session.Draft, result.snapshot
	if !draft.Applied {
		return m.tr("customization.saved_inactive")
	}
	if snapshot != nil && !draft.Pending && snapshot.Applied == draft.ProfileID && snapshot.ServiceError == "" {
		switch {
		case snapshot.Service.Active && snapshot.APIError == "":
			return m.tr("customization.saved_applied")
		case snapshot.Service.State == "inactive" || snapshot.Service.State == "failed":
			return m.tr("customization.saved_for_start")
		}
	}
	return m.tr("customization.saved")
}

func (m *Model) closeCustomization() {
	m.profileDialogs.customization.resetWorkspaceLocalDiff()
	c := m.profileDialogs.customization
	m.profileDialogs.customization = customizationEditor{}
	m.form, m.name, m.failure, m.message = "", "", "", ""
	if c.origin == profileGlobalOverrideAction {
		m.focus = c.origin
	} else {
		m.focusProfileByID(c.id)
	}
}

func (m *Model) customizationBack() tea.Cmd {
	c := &m.profileDialogs.customization
	if m.busy {
		if m.job == "profile.customization.preview" || c.IncrementalPage() && m.job == "profile.customization.save" {
			return nil
		}
		m.cancelTask(false)
		return nil
	}
	if c.IncrementalPage() {
		if c.Editor.Picking {
			_, cmd := m.incrementalClick(overrides.MemberDoneID)
			return cmd
		}
		if c.EditorChanged() {
			c.Confirmation = "discard"
			c.Open("confirm", overrides.BackID)
		} else {
			m.closeIncrementalEditor()
		}
		return nil
	}
	if c.Page.Name == "input" {
		c.Text = textarea.Model{}
	}
	if c.Depth() != 0 {
		leavingGlobal := c.Page.Name == globalOverridePage
		c.Back()
		m.failure = ""
		if leavingGlobal {
			refresh := c.refreshParent
			if doc := c.Global; doc != nil {
				refresh = refresh || doc.OverrideEnabled != c.Draft.GlobalOverrideEnabled || !bytes.Equal(doc.Bytes, c.Draft.GlobalOverride)
			}
			c.Global, c.refreshParent = nil, false
			if refresh {
				return m.reloadCustomization()
			}
		}
		return nil
	}
	m.requestCustomizationClose()
	return nil
}

func (m *Model) requestCustomizationClose() {
	c := &m.profileDialogs.customization
	if c.Dirty {
		c.Confirmation = "discard"
		c.Open("confirm", overrides.BackID)
		return
	}
	m.closeCustomization()
}

func (c *customizationEditor) editableOverrideID() (string, bool) {
	switch c.Page.Name {
	case "profile":
		return c.id, true
	case globalOverridePage:
		return "", c.Global != nil
	default:
		return "", false
	}
}

func (m *Model) changeGlobalCustomizationOverride(remove bool) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.Dirty {
		m.failure = m.tr("customization.finish_draft")
		return nil
	}
	if remove {
		c.Back()
	}
	if c.Page.Name != globalOverridePage || c.Global == nil || len(c.Global.Bytes) == 0 {
		return nil
	}
	if remove {
		c.Page.Focus = overrides.EditID
	}
	backend, documents, global := m.backend.(customizationBackend), m.backend, *c.Global
	return m.runCustomizationJob("override", func(ctx context.Context) customizationResult {
		var err error
		if remove {
			err = documents.SaveProfileDocument(ctx, global, nil)
		} else {
			err = backend.SetProfileOverrideEnabled(ctx, "", !global.OverrideEnabled)
		}
		return customizationResult{err: err}
	})
}

func (m *Model) editCustomizationOverride() tea.Cmd {
	c := &m.profileDialogs.customization
	id, editable := c.editableOverrideID()
	if !editable {
		return nil
	}
	if c.Dirty {
		m.failure = m.tr("customization.finish_draft")
		return nil
	}
	c.Page.Focus = overrides.EditID
	c.returnFromDoc = true
	return m.readProfileEditor(id, app.ProfileOverrides, true)
}

func (m *Model) openCustomizationPreview(title string, source []byte) tea.Cmd {
	c := &m.profileDialogs.customization
	c.viewerTitle = m.tr("customization." + title)
	zoom := c.AggregatePreview(m.customizationWide()) || c.IncrementalPreview()
	x, y := c.Inline.Viewport.XOffset(), c.Inline.Viewport.YOffset()
	m.form = "runtime-config"
	m.message = m.tr("profiles.runtime_loading")
	m.profileDialogs.runtimeConfig = document.Viewer{Viewport: viewport.New(), Expanded: zoom}
	m.profileDialogs.runtimeConfig.Viewport.SetContent(m.message)
	ctx := m.newJob("profile.customization.document")
	request := m.id
	sourceConfig, effective, _, _ := m.overrideView().DiffInputs()
	if title == "diff" && !c.FullDiff {
		c.viewerTitle = m.tr("customization.workspace.diff_local_title")
	}
	empty, ruleLimitNotice := m.tr("customization.no_diff"), m.tr("customization.rule_diff_limit")
	return func() tea.Msg {
		var view document.Viewer
		if title == "diff" {
			diff := document.Compare(sourceConfig, effective)
			compact, replacements := diff.Compact(empty, ruleLimitNotice)
			if err := ctx.Err(); err != nil {
				return runtimeConfigLoadedMsg{request: request, err: err}
			}
			view = document.NewDiffViewer(compact, replacements, diff.Raw(empty, ruleLimitNotice))
		} else {
			view = document.NewViewer(strings.TrimSuffix(layout.CleanMultiline(string(source)), "\n"))
		}
		if zoom {
			view.Expanded = true
			view.Viewport.SetXOffset(x)
			view.Viewport.SetYOffset(y)
		}
		return runtimeConfigLoadedMsg{request, view, ctx.Err()}
	}
}

func (m *Model) customizationBackFromPreview() bool {
	c := &m.profileDialogs.customization
	if c.viewerTitle == "" {
		return false
	}
	c.viewerTitle = ""
	m.form = customizationForm
	return true
}

func (m *Model) customizationBackFromDocument() bool {
	c := &m.profileDialogs.customization
	if !c.returnFromDoc {
		return false
	}
	c.returnFromDoc = false
	m.form, m.name = customizationForm, c.id
	return true
}

func (m *Model) reloadCustomization() tea.Cmd {
	return m.runCustomizationJob("load", m.customizationReader())
}

func (m *Model) refreshCustomizationDocument(snapshotErr error) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.Page.Name == globalOverridePage {
		c.refreshParent = true
	}
	// The document editor has already committed and reconciled its snapshot.
	// Refresh the preview without losing the receipt if either read failed.
	read := m.customizationReader()
	return m.runCustomizationJob("reload", func(ctx context.Context) customizationResult {
		result := read(ctx)
		result.refreshError = snapshotErr
		return result
	})
}

func (m *Model) customizationReader() func(context.Context) customizationResult {
	c := &m.profileDialogs.customization
	id, global, backend, session := c.id, c.Page.Name == globalOverridePage, m.backend, c.Session
	return func(ctx context.Context) customizationResult {
		if global {
			doc, err := backend.GetProfileDocument(ctx, "", app.ProfileOverrides)
			return customizationResult{global: &doc, err: err}
		}
		next, err := session.Load(ctx, id)
		return customizationResult{session: next, err: err}
	}
}
