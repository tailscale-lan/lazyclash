package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// The notification layer is drawn last, above the page or the active dialog.
// The page frame places cards around its header and inputs and gives them
// keyboard focus. Dialogs keep their own layout and focus order, so cards
// above a dialog are placed beside or above it and accept pointer input
// before the dialog does. Timed cards keep counting down while visible, so a
// result never waits behind a dialog and reappears after it closes.

type noticeArea struct {
	area    layout.Region
	compact bool
}

// dialogNotificationAreas lists where cards may go above a dialog, in order
// of preference: above it at full width, beside it, and finally over its
// top-right corner. The first two never cover the dialog.
func (m *Model) dialogNotificationAreas() []noticeArea {
	right := m.width - 2
	height := m.modalHeight()
	d := m.dialogBounds
	if d.W == 0 || d.H == 0 {
		d = layout.Region{W: m.width, H: height}
	}
	stack := max(3, height/3)
	full := min(notice.MaxWidth, right)
	var areas []noticeArea
	if d.Y >= 3 {
		// Keep the usual one-row margin above the stack when it still leaves
		// room for a padded card.
		top := min(1, d.Y-3)
		areas = append(areas, noticeArea{layout.Region{X: right - full, Y: top, W: full, H: min(stack, d.Y-top)}, false})
	}
	if gap := right - (d.X + d.W) - 1; gap >= notice.MinWidth {
		w := min(notice.MaxWidth, gap)
		areas = append(areas, noticeArea{layout.Region{X: right - w, Y: 1, W: w, H: min(stack, height-1)}, false})
	}
	if d.Y > 0 && d.Y < 3 {
		areas = append(areas, noticeArea{layout.Region{X: right - full, Y: 0, W: full, H: d.Y}, true})
	}
	return append(areas, noticeArea{layout.Region{X: right - full, Y: 0, W: full, H: min(3, stack)}, true})
}

// Cards never cover a dialog's text fields or its focused control. Other
// controls beneath a card are unreachable by pointer until it is dismissed.
func (m *Model) dialogNotificationAvoid() []layout.Region {
	focus := m.tooltipFocus()
	var avoid []layout.Region
	for _, target := range m.targets {
		if target.InputWidth > 0 || focus != "" && target.ID == focus {
			avoid = append(avoid, target)
		}
	}
	return avoid
}

func (m *Model) renderDialogNotifications(o dashboardOptions) []notice.Overlay {
	if m.width < 20 || m.height < 7 {
		return nil
	}
	o.Notifications = m.layerNotifications()
	items, _, _ := notice.Ordered(o.noticeView())
	if len(items) == 0 {
		return nil
	}
	o.Notifications, o.Dim, o.SidebarOpen = items, false, false
	// Dialog focus never rests on a card; only the pointer can highlight it.
	o.Focus, o.Hover = "", m.hover
	o.heldNotice = m.heldNotification()
	avoid := m.dialogNotificationAvoid()
	areas := m.dialogNotificationAreas()
	cards := notice.Anchored(o.noticeView(), areas[0].area.X+areas[0].area.W, avoid, avoid)
	for _, candidate := range areas {
		if len(cards) > 0 {
			break
		}
		// Prefer the first area that shows anything. Waiting entries keep
		// their remaining time until a card leaves.
		cards = notice.Place(o.noticeView(), candidate.area, candidate.compact, avoid)
	}
	for _, card := range cards {
		m.screen = layout.Overlay(m.screen, card.Content, card.Bounds.X, card.Bounds.Y, m.width, m.height)
	}
	return cards
}

// dialogLayer reports an input owner drawn above the page.
func dialogLayer(layer inputLayer) bool {
	switch layer {
	case layerNetwork, layerWizard, layerMirrorGuide, layerForm, layerProviders, layerConnection:
		return true
	}
	return false
}

// A card above a dialog owns every cell it covers, including padding. The
// dialog never receives a hover, click or wheel event through it.
func (m *Model) notificationCardMouse(event tea.MouseMsg, card *notice.Overlay) {
	k := event.Mouse()
	m.hover = ""
	point := layout.Region{X: k.X, Y: k.Y, W: 1, H: 1}
	pressed := ""
	for _, target := range card.Targets {
		if layout.Overlap(point, target) {
			// The focus gutter accepts the click without hover feedback.
			pressed = target.ID
			if k.X >= target.X+int(target.HoverInset) {
				m.hover = target.ID
			}
			break
		}
	}
	if _, click := event.(tea.MouseClickMsg); click && k.Button == tea.MouseLeft && pressed != "" {
		m.notificationAction(pressed)
	}
}

func (m *Model) notificationContextHelp() string {
	action := "details"
	switch {
	case strings.HasPrefix(m.focus, "notification.close."):
		action = "dismiss"
	case strings.HasPrefix(m.focus, "notification.cancel."):
		action = "cancel"
	}
	return m.tr("notification.hints."+action) + " · " + m.tr("notification.hints.controls")
}
