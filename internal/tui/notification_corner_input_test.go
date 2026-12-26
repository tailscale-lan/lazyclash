package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestRetiredNotificationShortcutLeavesPageAndNoticesAlone(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {40, 24}} {
		m := profileNavigationModel(size[0], size[1])
		m.layout()
		page, focus, scroll, screen := m.page, m.focus, m.scroll, m.screen
		short := tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl}
		m, _ = update(m, short)
		if m.notification.Panel.Open || m.page != page || m.focus != focus || m.scroll != scroll || m.screen != screen {
			t.Fatalf("%v: empty notification shortcut changed the page", size)
		}
		publishNotice(&m, "profile.refresh", "error", "Unavailable")
		m, _ = update(m, short)
		if m.notification.Panel.Open || m.page != page || m.focus != focus || len(m.notification.Items) != 1 {
			t.Fatalf("%v: toggling the collection lost the page focus or the notice", size)
		}
	}
}

func TestNotificationDirectDetailsCollapseAndOutsideClickIsConsumed(t *testing.T) {
	m := noticeModel()
	id := publishNotice(&m, "profile.refresh", "error", "Unavailable")
	m.notification.Items[0].Details = strings.Repeat("Source returned HTTP 503.\n", 30)
	m.layout()
	focus := m.focus
	details := fmt.Sprintf("notification.details.%d", id)
	outside := findTarget(t, m, "nav.settings")
	for _, outsideClick := range []bool{false, true} {
		m, _ = clickTarget(t, m, details)
		if m.notification.Panel.DetailID != id {
			t.Fatal("clicking the card did not open its details")
		}
		if outsideClick {
			m, _ = click(m, outside)
		} else {
			m, _ = update(m, special(tea.KeyEscape))
		}
		if m.notification.Panel.Open || m.focus != focus || m.page != "overview" || len(m.notification.Items) != 1 {
			t.Fatalf("close from card details: outside=%v focus=%q page=%q", outsideClick, m.focus, m.page)
		}
	}
}

func TestEmptyNotificationShortcutKeepsProfileInputDraftAndCursor(t *testing.T) {
	m := profileNavigationModel(40, 24)
	m.activate("profiles.url")
	m.profilesUI.URL.SetValue("draft subscription")
	m.profilesUI.URL.SetCursor(3)
	m.layout()
	m, _ = update(m, tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	if m.notification.Panel.Open || m.page != "profiles" || m.focus != "profiles.url" ||
		!m.profilesUI.URL.Focused() || m.profilesUI.URL.Value() != "draft subscription" || m.profilesUI.URL.Position() != 3 {
		t.Fatal("empty shortcut changed the active input")
	}
}

func TestShortSuccessHasNoHiddenDetailsAction(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {40, 24}} {
		m := profileNavigationModel(size[0], size[1])
		id := publishNotice(&m, "profile.apply", "done", "Saved")
		closeID := fmt.Sprintf("notification.close.%d", id)
		detailsID := fmt.Sprintf("notification.details.%d", id)
		if !hasAction(m.targets, closeID) || hasAction(m.targets, detailsID) || hasAction(m.focusTargets(), detailsID) {
			t.Fatalf("%v: short notification has incorrect targets: %+v", size, m.targets)
		}
		// A stale focused control can no longer open a detail view after a
		// message gets shorter or the terminal expands.
		m.focus = detailsID
		m, _ = update(m, special(tea.KeyEnter))
		if m.notification.Panel.Open || m.focus == detailsID || len(m.notification.Items) != 1 {
			t.Fatalf("%v: the hidden Details action was still reachable", size)
		}
		m.focus = closeID
		m, _ = update(m, special(tea.KeyEnter))
		if m.notification.Panel.Open || len(m.notification.Items) != 0 {
			t.Fatalf("%v: Enter did not dismiss the short notice", size)
		}
	}
}

func TestEscapeOnTruncatedCardDismissesOnlyItsNotice(t *testing.T) {
	m := profileNavigationModel(40, 24)
	older := publishNotice(&m, "first", "done", "Saved")
	// A silent entry does not compete for a card.
	m.notification.Items[0].Silent = true
	clipped := publishNotice(&m, "profile.apply", "done", "Selected subscription “"+strings.Repeat("office ", 80)+"”")
	details := fmt.Sprintf("notification.details.%d", clipped)
	findTarget(t, m, details)
	if !noticeByID(t, m, clipped).Started.IsZero() {
		t.Fatal("truncated toast consumed its display time")
	}
	m.focus = details
	m, _ = update(m, special(tea.KeyEscape))
	if len(m.notification.Items) != 1 || m.notification.Items[0].ID != older || m.notification.Panel.Open {
		t.Fatalf("Esc dismissed a different notification: %+v", m.notification.Items)
	}
}

func TestReadingCardKeepsItsSlotAndOldErrorsReturn(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {40, 24}, {40, 13}} {
		for _, mouse := range []bool{false, true} {
			t.Run(fmt.Sprintf("%dx%d/mouse=%v", size[0], size[1], mouse), func(t *testing.T) {
				m := noticeModel()
				m.width, m.height = size[0], size[1]
				publishNotice(&m, "older", "error", "Older error")
				id := publishNotice(&m, "reading", "done", "Reading")
				control := fmt.Sprintf("notification.close.%d", id)
				slot := findTarget(t, m, control)
				if mouse {
					m, _ = update(m, tea.MouseMotionMsg{X: slot.X - 3, Y: slot.Y})
				} else {
					for range len(m.focusTargets()) + 1 {
						if m.focus == control {
							break
						}
						m, _ = update(m, special(tea.KeyTab))
					}
					if m.focus != control {
						t.Fatal("could not focus the card with Tab")
					}
				}
				for i := range 9 {
					publishNotice(&m, fmt.Sprintf("new-%d", i), "error", fmt.Sprintf("New error %d", i))
					if got := findTarget(t, m, control); got != slot {
						t.Fatalf("the reading slot moved: %+v -> %+v", slot, got)
					}
				}
				if !noticeByID(t, m, id).Started.IsZero() {
					t.Fatal("the notice expired while being read")
				}
				if mouse {
					m, _ = click(m, slot)
				} else {
					m, _ = update(m, special(tea.KeyEnter))
				}
				for i := 8; i >= -1; i-- {
					cards := m.notification.Overlays
					want := "Older error"
					if i >= 0 {
						want = fmt.Sprintf("New error %d", i)
					}
					if len(cards) == 0 || !strings.Contains(cards[0].Content, want) {
						t.Fatalf("missing queued error %q", want)
					}
					m, _ = click(m, findTarget(t, m, fmt.Sprintf("notification.close.%d", cards[0].ItemID)))
				}
				if len(m.notification.Items) != 0 {
					t.Fatal("closing each error left records")
				}
			})
		}
	}
}

func TestNewErrorDoesNotInterruptReadingDetail(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {40, 13}} {
		m := noticeModel()
		m.width, m.height = size[0], size[1]
		id := publishNotice(&m, "first", "error", strings.Repeat("Detailed diagnostic line.\n", 50)+"Last line")
		m, _ = click(m, findTarget(t, m, fmt.Sprintf("notification.details.%d", id)))
		m, _ = update(m, special(tea.KeyEnd))
		bounds, offset := m.notification.Panel.Bounds, m.notification.Panel.Viewport.YOffset()
		publishNotice(&m, "second", "error", "Incoming failure")
		panel := m.notification.Panel
		if panel.DetailID != id || offset == 0 || panel.Viewport.YOffset() != offset || panel.Bounds != bounds {
			t.Fatalf("%v: incoming failure displaced the detail or scroll position", size)
		}
		m, _ = update(m, special(tea.KeyEscape))
		if len(m.notification.Items) != 2 || !strings.Contains(m.notification.Overlays[0].Content, "Incoming failure") {
			t.Fatal("the new error did not surface after leaving details")
		}
	}
}
