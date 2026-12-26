package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func targetVisibility(targets []layout.Region, id string) (visible, fragment bool) {
	if isScrollControlID(id) {
		return true, false
	}
	for _, hit := range targets {
		if hit.ID == id {
			if !hit.PointerOnly {
				return true, false
			}
			fragment = true
		}
	}
	return false, fragment
}

func visibleTarget(targets []layout.Region, id string) bool {
	visible, _ := targetVisibility(targets, id)
	return visible
}

func (m *Model) targetVisible(id string) bool { return visibleTarget(m.targets, id) }

func (m *Model) inputVisible(id string) bool { return visibleInput(m.targets, id) }

// A clipped frame can leave a clickable border without an editable text row.
func visibleInput(targets []layout.Region, id string) bool {
	return slices.ContainsFunc(targets, func(hit layout.Region) bool {
		return hit.ID == id && hit.InputWidth > 0
	})
}

// The footer is built before the new targets are installed on the model.
// Use this frame, including the controls removed by notices.
func (o dashboardOptions) visibilityHint(targets []layout.Region, notifications []notice.Overlay, total, height int) string {
	if o.OverlayOwnsKeys || o.SidebarOpen || o.Busy {
		return ""
	}
	if o.Hover != "" {
		if _, fragment := targetVisibility(targets, o.Hover); fragment {
			return "navigation.hints.clickReveal"
		}
	}
	if o.EditingInput {
		if o.coreNumber != nil && !visibleInput(targets, o.coreNumber.ID) {
			return "navigation.hints.dialogBack"
		}
		if !o.InlineInstall && o.Focus != "profiles.url" {
			return ""
		}
	}
	if !visibleTarget(targets, o.Focus) && notice.Covering(notifications, o.Focus) != "" {
		return "navigation.hints.covered"
	}
	if o.Page == "profiles" && (o.Focus == "profiles.add" || o.Focus == "profiles.url.paste") && !visibleInput(targets, "profiles.url") {
		return "navigation.hints.reveal"
	}
	if o.EditingInput && !visibleInput(targets, o.Focus) || clippedPageFocus(o.Focus, targets, total, height) {
		return "navigation.hints.reveal"
	}
	return ""
}

// Keyboard navigation spans the logical document. Activation belongs to the
// painted viewport, including fixed headers and pinned group controls.
func clippedPageFocus(id string, targets []layout.Region, total, height int) bool {
	if id == "" || id == "content" || id == "menu" || strings.HasPrefix(id, "nav.") ||
		strings.HasPrefix(id, "notification.") || strings.HasPrefix(id, "overview.card.") || total <= height {
		return false
	}
	return !visibleTarget(targets, id)
}

func (m *Model) revealBeforeActivation(k tea.KeyPressMsg) bool {
	id := m.focus
	switch {
	case shortcuts.Activate.Matches(k):
	case shortcuts.ReviewConnection.Matches(k):
		if m.page != "connections" || m.connections.ClosedView || m.connections.Selected == "" {
			return false
		}
		id = "connection." + m.connections.Selected
	case shortcuts.TestNode.Matches(k), shortcuts.TestGroup.Matches(k), shortcuts.OpenGroup.Matches(k), shortcuts.Locate.Matches(k):
		if m.page != "proxies" {
			return false
		}
	case k.String() == "m" || k.String() == "shift+f10" || k.String() == "menu":
		if m.page != "profiles" && m.page != "overview" {
			return false
		}
	case shortcuts.RuleTarget.Matches(k):
		if m.page != "rules" || !strings.HasPrefix(id, "rule.") {
			return false
		}
	default:
		return false
	}
	if k.IsRepeat {
		return true
	}
	if m.sidebarOpen || strings.HasPrefix(m.focus, "nav.") || m.focus == "menu" {
		return false
	}
	if m.width < 20 || m.height < 7 {
		return true
	}
	visible, fragment := targetVisibility(m.targets, id)
	return !visible && (m.revealHiddenTarget(id) || fragment)
}

// Context menus and drag handles can hit a card even when a notification
// removed its parent from the frame. Only a visible parent allows activation.
func (m *Model) revealCardFragment(id string) bool {
	if m.targetVisible(id) {
		return false
	}
	m.focus, m.hover = id, ""
	m.blurPageEditors()
	m.revealHiddenTarget(id)
	return true
}

func (m *Model) revealHiddenTarget(id string) bool {
	m.tooltip.dismiss()
	if closeID := notice.Covering(m.notification.Overlays, id); closeID != "" {
		m.notification.restoreFocus = id
		m.focus = closeID
		return true
	}
	g := m.viewport()
	if !clippedPageFocus(id, m.targets, m.total, g.Height) {
		return false
	}
	// A page switch or a resize may have replaced the document since its
	// mouse regions were painted. Only scroll to an actual logical target.
	hit, found := m.contentTarget(id)
	if !found {
		return false
	}
	anchor := hit.Anchor()
	if anchor.Y < m.scroll+g.Height && anchor.Y+anchor.H > m.scroll {
		// A sticky proxy heading can cover a grid cell inside the viewport.
		if m.page != "proxies" || m.scroll == 0 {
			return false
		}
		pinned := m.proxyFrame().LayoutBody(g.Width).PinnedHeader(m.scroll, g.Height)
		if anchor.Y+anchor.H > m.scroll+len(pinned.Lines) {
			return false
		}
	}
	m.focus = id
	m.revealBodyTarget(hit)
	return true
}
