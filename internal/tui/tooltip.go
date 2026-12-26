package tui

import (
	"image"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// Each dialog uses the same owner as its Enter handler.
func (m *Model) tooltipFocus() string {
	if p := &m.notification.Panel; p.Open && len(p.Targets) == 1 {
		return p.Targets[0].ID
	}
	if m.mirrorGuideFocus != "" {
		return m.mirrorGuideFocus
	}
	if m.network.Open {
		return m.network.Focus
	}
	if m.wizard.Open || m.downloads.Open {
		return m.wizard.Focus
	}
	switch m.form {
	case "editor-preference", "source", clientPreferenceForm:
		return m.inputFocus
	case clientUpdateForm:
		return m.clientUpdate.focus
	case "profile-delete":
		return m.profileDialogs.deleteFocus
	case "profile-document":
		if e := m.profileDialogs.editor.inline; e != nil {
			return e.focus
		}
	}
	return m.focus
}

const (
	tooltipHoverDelay  = 500 * time.Millisecond
	tooltipSwitchDelay = 150 * time.Millisecond
	tooltipGracePeriod = 300 * time.Millisecond
	tooltipFocusDelay  = 150 * time.Millisecond
)

type tooltipDelayMsg uint64

// Each visit gets a distinct timer, even when Tab returns to the same icon.
type tooltipFocusMsg struct{ id string }

type tooltipState struct {
	anchors      []layout.Region // Visible icons in the current interactive layer.
	offscreen    layout.Region   // Focused icon outside the viewport, in body coordinates.
	pointer      layout.Region   // Its position must still match when the timer fires.
	generation   tooltipDelayMsg
	open         string // Icon ID, for both keyboard and mouse.
	keyboard     bool
	lastHoverID  string
	hoverLeftAt  time.Time
	pendingFocus *tooltipFocusMsg
	bounds       layout.Region
	belowIcon    image.Rectangle // Previous icon when its tooltip was below the row.
}

func tooltipAnchor(targets []layout.Region, id string) layout.Region {
	for _, hit := range targets {
		if hit.ID == id && hit.Tooltip.Text != "" {
			return hit
		}
	}
	return layout.Region{}
}

func (t *tooltipState) focused(focus string) layout.Region {
	if t.offscreen.ID != "" && t.offscreen.Tooltip.Owner == focus {
		return t.offscreen
	}
	if hit := tooltipAnchor(t.anchors, focus); hit.ID != "" {
		return hit
	}
	// A field's own explanation takes precedence over its embedded clear button.
	if hit := tooltipAnchor(t.anchors, layout.TooltipPrefix+focus); hit.ID != "" {
		return hit
	}
	for _, hit := range t.anchors {
		if hit.Tooltip.Owner == focus {
			return hit
		}
	}
	return layout.Region{}
}

// A hint may cover its own button's padding. Keep that part of the
// button interactive, while shielding every other control beneath the hint.
func (t *tooltipState) covers(x, y int) bool {
	point := layout.Region{X: x, Y: y, W: 1, H: 1}
	if t.bounds.W == 0 || !layout.Overlap(t.bounds, point) {
		return false
	}
	hit := tooltipAnchor(t.anchors, t.open)
	return hit.TitleRow == 0 || !hit.Tooltip.TextAnchor.Empty() || !layout.Overlap(hit, point)
}

func (t *tooltipState) dismiss() {
	t.leaveIcon()
	t.belowIcon = image.Rectangle{}
}

// Keyboard navigation can reuse the side of the preceding icon.
func (t *tooltipState) leaveIcon() {
	t.open, t.keyboard, t.pointer, t.bounds = "", false, layout.Region{}, layout.Region{}
	t.lastHoverID, t.hoverLeftAt = "", time.Time{}
	t.pendingFocus = nil
}

func (t *tooltipState) delayFocus(id string) tea.Cmd {
	if !tooltipAnchor(t.anchors, id).Tooltip.OnFocus {
		t.belowIcon = image.Rectangle{}
		return nil
	}
	request := &tooltipFocusMsg{id: id}
	t.pendingFocus = request
	return tea.Tick(tooltipFocusDelay, func(time.Time) tea.Msg { return request })
}

func (t *tooltipState) showFocused(request *tooltipFocusMsg, focus string) bool {
	if request != t.pendingFocus || request.id != focus {
		return false
	}
	t.pendingFocus = nil
	t.open, t.keyboard = request.id, true
	return true
}

// A deliberate hover over a different icon can replace a keyboard tooltip.
// Passing over it briefly leaves the keyboard tooltip open.
func (t *tooltipState) motion(hover string, point image.Point) tea.Cmd {
	hit := tooltipAnchor(t.anchors, hover)
	if !hit.Tooltip.TextAnchor.Empty() && !point.In(hit.TooltipTextRect()) {
		hit = layout.Region{}
	}
	if t.pointer == hit {
		return nil
	}
	t.pointer = hit
	t.generation++
	// Only leaving a visible mouse tooltip starts a new grace period.
	if !t.keyboard && t.open != "" {
		t.lastHoverID, t.hoverLeftAt = t.open, time.Now()
		t.open = ""
	}
	if hit.ID == "" || hit.ID == t.open {
		return nil
	}
	delay := tooltipHoverDelay
	if t.lastHoverID != "" && hit.ID != t.lastHoverID && time.Since(t.hoverLeftAt) <= tooltipGracePeriod {
		delay = tooltipSwitchDelay
	} else {
		t.belowIcon = image.Rectangle{}
	}
	id := t.generation
	return tea.Tick(delay, func(time.Time) tea.Msg { return id })
}

func (t *tooltipState) showAfterDelay(id tooltipDelayMsg) bool {
	if id != t.generation || t.pointer.ID == "" || t.pointer.ID == t.open {
		return false
	}
	t.open, t.keyboard = t.pointer.ID, false
	t.pendingFocus = nil
	return true
}

func (t *tooltipState) key(msg tea.KeyPressMsg, focus string, editing bool) bool {
	switch msg.String() {
	case "esc":
		if t.open == "" && t.pendingFocus == nil {
			return false
		}
	case "?", "？":
		if editing {
			return false
		}
		fallthrough
	case "f1":
		hit := t.focused(focus)
		if hit.ID == "" {
			return false
		}
		if msg.IsRepeat {
			return true
		}
		if t.open != hit.ID {
			t.dismiss()
			t.open, t.keyboard = hit.ID, true
			return true
		}
	default:
		return false
	}
	t.dismiss()
	return true
}

func (t *tooltipState) sync(targets []layout.Region, focus, hover string, locale i18n.Localizer) {
	for _, hit := range targets {
		if hit.Tooltip.MessageKey != "" {
			hit.Tooltip.Text = locale.T(hit.Tooltip.MessageKey)
		}
		if hit.Tooltip.Text != "" {
			if hit.Tooltip.HoverID != "" {
				hit.ID = hit.Tooltip.HoverID
			}
			t.anchors = append(t.anchors, hit)
		}
	}
	// A pinned group header represents the same action as its offscreen original.
	if t.offscreen.ID != "" && tooltipAnchor(t.anchors, t.offscreen.ID).ID != "" {
		t.offscreen = layout.Region{}
	}
	if req := t.pendingFocus; req != nil && (req.id != focus || !tooltipAnchor(t.anchors, focus).Tooltip.OnFocus) {
		t.pendingFocus = nil
	}
	if t.pointer.ID != "" {
		hit := tooltipAnchor(t.anchors, t.pointer.ID)
		if hit.Tooltip.Live {
			t.pointer.Tooltip.Text = hit.Tooltip.Text
		}
		if hover != t.pointer.ID || hit != t.pointer {
			t.pointer = layout.Region{}
		}
	}
	open := tooltipAnchor(t.anchors, t.open)
	if open.ID == "" || t.keyboard && open.Tooltip.Owner != focus && open.ID != focus || !t.keyboard && open.ID != t.pointer.ID {
		t.open, t.keyboard, t.bounds = "", false, layout.Region{}
	}
}
