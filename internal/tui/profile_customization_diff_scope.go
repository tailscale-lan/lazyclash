package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	customizationDiffLocal = "customization.diff-scope.local"
	customizationDiffAll   = "customization.diff-scope.all"
)

// Keep at most one baseline per accepted snapshot. Request identity also
// distinguishes reopened workspaces or two snapshots with the same edit token.
type workspaceLocalDiff struct {
	request *byte
	cancel  context.CancelFunc
	overrides.LocalDiff
}

func (c *customizationEditor) resetWorkspaceLocalDiff() {
	if c.localDiff.cancel != nil {
		c.localDiff.cancel()
	}
	c.localDiff = workspaceLocalDiff{}
}

func workspaceDiffScopeID(id string) bool {
	return id == customizationDiffLocal || id == customizationDiffAll
}

func (m *Model) workspaceDiffScopeControl(short bool) widget.Segmented {
	c := &m.profileDialogs.customization
	selected := customizationDiffLocal
	if c.FullDiff {
		selected = customizationDiffAll
	}
	suffix := ""
	if short {
		suffix = "_short"
	}
	return widget.Segmented{Shape: m.controlShape(), Surface: modalBackground,
		Items: []widget.Segment{
			{ID: customizationDiffLocal, Label: m.tr("customization.workspace.diff_local" + suffix)},
			{ID: customizationDiffAll, Label: m.tr("customization.workspace.diff_all" + suffix)},
		},
		Selected: selected, PointerFocus: m.dialogPointer, Focused: c.Page.Focus, Hovered: m.hover,
		Disabled: m.busy, Plain: m.lowColor(),
	}
}

func (m *Model) loadWorkspaceLocalDiff() tea.Cmd {
	c := &m.profileDialogs.customization
	if m.form != customizationForm || m.busy || m.quitting || !m.overrideView().DiffShown() ||
		c.FullDiff || c.localDiff.request != nil || len(c.Draft.Effective) == 0 {
		return nil
	}
	backend, ok := m.backend.(customizationBackend)
	if !ok {
		return nil
	}
	request, draft := new(byte), c.Draft
	ctx, cancel := context.WithTimeout(m.ctx, 8*time.Second)
	c.localDiff = workspaceLocalDiff{request: request, cancel: cancel}
	return func() tea.Msg {
		defer cancel()
		raw, err := backend.BuildProfileLocalBaseline(ctx, draft)
		return workspaceLocalDiff{request: request, LocalDiff: overrides.LocalDiff{Before: raw, Err: err, Ready: true}}
	}
}

func (m *Model) acceptWorkspaceLocalDiff(msg workspaceLocalDiff) {
	c := &m.profileDialogs.customization
	if msg.request != nil && msg.request == c.localDiff.request {
		c.localDiff = msg
		if !c.FullDiff {
			c.Inline.Stale = true
		}
	}
}
