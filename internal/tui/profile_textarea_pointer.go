package tui

import (
	"image"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func (m *Model) profileTextarea(id string) *textarea.Model {
	if editor := m.profileYAMLEditor(id); editor != nil {
		return editor.Model
	}
	if m.profileDialogs.customization.Widgets == nil {
		return nil
	}
	return m.profileDialogs.customization.Editor.Area(id)
}

func (m *Model) profileYAMLEditor(id string) *document.Editor {
	switch id {
	case profileEditorText:
		if editor := m.profileDialogs.editor.inline; editor != nil && editor.area != nil {
			return editor.area
		}
	case overrides.YAMLTextID:
		if m.profileDialogs.customization.Widgets == nil {
			return nil
		}
		if editor := &m.profileDialogs.customization.Editor.YAML; editor.Model != nil {
			return editor
		}
	}
	return nil
}

func (m *Model) profileTextareaOrigin(hit layout.Region) image.Point {
	if hit.ID == profileEditorText {
		return image.Pt(hit.X+document.TextareaInset, hit.Y)
	}
	return m.profileDialogs.customization.Editor.AreaOrigin
}

func (m *Model) endProfileTextareaSelection() {
	if area := m.profileTextarea(m.profileDialogs.textareaSelection); area != nil {
		area.EndSelection()
	}
	m.profileDialogs.textareaSelection = ""
}

func (m *Model) profileTextareaMouse(event tea.MouseMsg) (bool, tea.Cmd) {
	if m.busy || m.quitting {
		return false, nil
	}
	mouse := event.Mouse()
	switch event.(type) {
	case tea.MouseClickMsg:
		m.endProfileTextareaSelection()
		if mouse.Button != tea.MouseLeft || m.notification.Covers(mouse.X, mouse.Y) {
			return false, nil
		}
		for _, hit := range m.targets {
			if mouse.X < hit.X || mouse.X >= hit.X+hit.W || mouse.Y < hit.Y || mouse.Y >= hit.Y+hit.H {
				continue
			}
			if area := m.profileTextarea(hit.ID); area != nil {
				var cmd tea.Cmd
				if hit.ID == profileEditorText {
					cmd = m.focusInlineProfileEditor(hit.ID)
				} else {
					cmd = m.focusIncremental(hit.ID)
					// Keep the clicked row under the pointer if the body was scrolled.
					m.profileDialogs.customization.Editor.FollowFocus = false
				}
				m.profileDialogs.textareaSelection = hit.ID
				m.hover = hit.ID
				origin := m.profileTextareaOrigin(hit)
				area.BeginSelection(mouse.X-origin.X, mouse.Y-origin.Y)
				return true, cmd
			}
		}
	case tea.MouseMotionMsg, tea.MouseReleaseMsg:
		if m.profileDialogs.textareaSelection == "" {
			return false, nil
		}
		if mouse.Button == tea.MouseLeft {
			for _, hit := range m.targets {
				if hit.ID == m.profileDialogs.textareaSelection {
					y := min(max(mouse.Y, hit.Y), hit.Y+hit.H-1)
					origin := m.profileTextareaOrigin(hit)
					m.profileTextarea(hit.ID).ExtendSelection(mouse.X-origin.X, y-origin.Y)
					if _, released := event.(tea.MouseReleaseMsg); released {
						m.endProfileTextareaSelection()
					}
					return true, nil
				}
			}
		}
		m.endProfileTextareaSelection()
	case tea.MouseWheelMsg:
		m.endProfileTextareaSelection()
		delta := 3
		switch mouse.Button {
		case tea.MouseWheelUp:
			delta = -delta
		case tea.MouseWheelDown:
		default:
			return false, nil
		}
		if m.notification.Covers(mouse.X, mouse.Y) {
			return false, nil
		}
		point := layout.Region{X: mouse.X, Y: mouse.Y, W: 1, H: 1}
		for _, hit := range m.targets {
			if editor := m.profileYAMLEditor(hit.ID); editor != nil && layout.Overlap(hit, point) {
				return editor.Scroll(delta), nil
			}
		}
	}
	return false, nil
}
