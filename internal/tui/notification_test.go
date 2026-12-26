package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func noticeModel() Model {
	m := ready(&fakeBackend{})
	m.width, m.height, m.focus = 160, 45, "nav.overview"
	return m
}

func publishNotice(m *Model, operation, kind, message string) uint64 {
	m.prepareNotification(operation, "Update")
	m.message, m.failure, m.messageTransient, m.messageInformational = message, "", false, kind == "info"
	m.busy, m.job = kind == "working", "action"
	if kind == "error" {
		m.failure = message
	}
	m.syncNotification()
	// These fixtures exercise visible-card timing and interaction independently
	// of the arrival policy covered by notification_policy_test.go.
	item := &m.notification.Items[len(m.notification.Items)-1]
	item.Silent, item.ShowAfter = false, time.Time{}
	m.layout()
	m.syncNotificationTimers(time.Now())
	return m.notification.Items[len(m.notification.Items)-1].ID
}

func noticeByID(t *testing.T, m Model, id uint64) notice.Item {
	t.Helper()
	for _, item := range m.notification.Items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("notification %d disappeared", id)
	return notice.Item{}
}

func TestNotificationBodyShowsResultAndOnlyAddsContextToFailures(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		locale := i18n.New(language)
		item := notice.Item{Page: "profiles", Context: "Refresh Office", Message: "Result"}
		for kind, want := range map[string]string{
			"done": "Result", "info": "Result", "working": "⠋ Result",
			"warning": locale.T("notification.message", locale.T("notification.warning"), "Result"),
			"error":   locale.T("notification.message", "Refresh Office", "Result"),
		} {
			item.Kind = kind
			if got := notice.Body(item, locale, "⠋"); got != want {
				t.Errorf("%s/%s: got %q, want %q", language, kind, got, want)
			}
		}
	}
}

func TestNotificationDetailsRequireAdditionalText(t *testing.T) {
	item := notice.Item{Context: "Refresh Office", Message: "Current subscription: Office\ntimeout"}
	for _, duplicate := range []string{"", "  ", item.Message, "\x1b[31mtimeout\x1b[0m\n"} {
		item.Details = duplicate
		if extra := notice.Extra(item); extra != "" {
			t.Errorf("offered details that repeat the message: %q", extra)
		}
	}
	item.Details = "\x1b[31mRetry later\x1b[0m"
	if extra := notice.Extra(item); extra != "Retry later" {
		t.Errorf("lost diagnostic: %q", extra)
	}
}

func TestLongNotificationKeepsCommittedResultAlongsideDiagnostic(t *testing.T) {
	m := noticeModel()
	m.prepareNotification("profile.apply", "Switch profile")
	m.failure = "Saved " + strings.Repeat("订阅", 60) + " · Runtime state unknown"
	m.notification.details = "Service inspection failed"
	m.syncNotification()
	item := m.notification.Items[0]
	if item.Message != m.failure || item.Details != m.notification.details {
		t.Fatalf("long notification lost the committed result or its diagnostic: %+v", item)
	}
}

func TestNotificationRoutineRefreshAndUnsubmittedInputAreQuiet(t *testing.T) {
	m := noticeModel()
	m, _ = update(m, key("g"))
	if len(m.notification.Items) != 0 {
		t.Fatal("routine refresh generated progress notification")
	}
	m, _ = update(m, resultMsg{id: m.id, transient: true, success: "State refreshed"})
	if len(m.notification.Items) != 0 {
		t.Fatal("routine refresh generated result notification")
	}
	m.locale = i18n.New(i18n.Chinese)
	m.openForm()
	m, _ = update(m, special(tea.KeyEscape))
	if m.form != "" || len(m.notification.Items) != 0 {
		t.Fatal("closing an unsubmitted form generated a notification")
	}
}

func TestNotificationProgressResultAndRetryPreserveIdentity(t *testing.T) {
	m := noticeModel()
	m.begin("Updating", "Saved", func(context.Context) error { return nil }, notificationOperation{Key: "profile.refresh:work", Context: "Work profile"})
	m.syncNotification()
	id := m.notification.Items[0].ID
	m, _ = update(m, resultMsg{id: m.id, err: errors.New("connection failed"), hasSnapshot: true, snapshot: m.snapshot})
	if len(m.notification.Items) != 1 || noticeByID(t, m, id).Kind != "error" {
		t.Fatal("result created another notification for the same operation")
	}
	m.begin("Retrying", "Saved", func(context.Context) error { return nil }, notificationOperation{Key: "profile.refresh:work", Context: "Work profile"})
	m.syncNotification()
	if len(m.notification.Items) != 1 || noticeByID(t, m, id).Kind != "working" {
		t.Fatal("retry did not replace its own failed operation")
	}
	m, _ = update(m, resultMsg{id: m.id, success: "Saved", hasSnapshot: true, snapshot: m.snapshot})
	item := noticeByID(t, m, id)
	if item.Kind != "done" || item.Remaining != 3*time.Second || item.Started.IsZero() {
		t.Fatal("retry success did not start a fresh visible success deadline")
	}
}

func TestNotificationIndependentFailuresAreNotMergedAndSurviveNavigation(t *testing.T) {
	m := noticeModel()
	one := publishNotice(&m, "profile.refresh:work", "error", "connection failed")
	two := publishNotice(&m, "service.start", "error", "connection failed")
	publishNotice(&m, "language.save", "done", "Saved")
	m.navigate("profiles")
	m.layout()
	if len(m.notification.Items) != 3 || one == two || noticeByID(t, m, one).Page != "overview" || noticeByID(t, m, two).Page != "overview" {
		t.Fatal("independent failures were merged, overwritten or lost their origin")
	}
	for _, id := range []uint64{one, two} {
		item := noticeByID(t, m, id)
		m.expireNotification(notice.Expired{ID: id, Generation: item.Generation})
		noticeByID(t, m, id)
	}
}

func TestNotificationTimersArePerItemAndIgnoreOldResults(t *testing.T) {
	m := noticeModel()
	one := publishNotice(&m, "first", "done", "Saved")
	old := noticeByID(t, m, one)
	two := publishNotice(&m, "second", "done", "Saved")
	m.expireNotification(notice.Expired{ID: one, Generation: old.Generation})
	if len(m.notification.Items) != 1 || m.notification.Items[0].ID != two {
		t.Fatal("one expiration cleared an independent notification")
	}
	previous := noticeByID(t, m, two)
	m.message = "Saved again"
	m.syncNotification()
	m.syncNotificationTimers(time.Now())
	m.expireNotification(notice.Expired{ID: two, Generation: previous.Generation})
	if noticeByID(t, m, two).Message != "Saved again" {
		t.Fatal("old timer cleared the operation's newer result")
	}
}

func TestQueuedNotificationResumesClockWhenSlotClears(t *testing.T) {
	m := noticeModel()
	m.width, m.height = 40, 7
	m.focus = "menu"
	one := publishNotice(&m, "first", "done", "First saved")
	two := publishNotice(&m, "second", "done", "Second saved")
	old := noticeByID(t, m, one)
	if !old.Started.IsZero() || old.Remaining <= 0 || noticeByID(t, m, two).Started.IsZero() {
		t.Fatalf("overflow consumed hidden notification time: %+v", m.notification.Items)
	}
	m.expireNotification(notice.Expired{ID: one, Generation: old.Generation})
	noticeByID(t, m, one)
	m.dismissNotificationID(two)
	m.layout()
	m.syncNotificationTimers(time.Now())
	if noticeByID(t, m, one).Started.IsZero() {
		t.Fatal("revealed overflow item did not begin its display clock")
	}
}

func TestNotificationDialogsHidePreviousItemsWithoutReplayingValidation(t *testing.T) {
	m := noticeModel()
	m.snapshot.Installed = true
	id := publishNotice(&m, "previous", "error", "previous failure")
	m.openForm()
	m.prepareNotification("dialog", "Import")
	m, _ = update(m, special(tea.KeyEnter))
	if m.form == "" || m.failure == "" || len(m.notification.Items) != 1 || len(notificationLayout(m.dashboardOptions())) != 0 {
		t.Fatal("dialog validation leaked into global notification collection")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.form != "" || len(m.notification.Items) != 1 || noticeByID(t, m, id).Message != "previous failure" {
		t.Fatal("closing dialog removed earlier failure or replayed validation")
	}
	for _, item := range m.notification.Items {
		if item.Message == m.tr("model.value_required") {
			t.Fatal("dialog validation replayed after closing")
		}
	}
}

func TestNotificationEscapeRespectsSearchAndMenu(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	id := publishNotice(&m, "close.connection", "error", "close failed")
	m, _ = update(m, key("/"), special(tea.KeyEscape))
	if m.connections.Editing {
		t.Fatal("Esc did not leave search")
	}
	noticeByID(t, m, id)
	m.width, m.height, m.sidebarOpen, m.focus = 60, 20, true, "nav.connections"
	m, _ = update(m, special(tea.KeyEscape))
	if m.sidebarOpen {
		t.Fatal("Esc did not close navigation menu")
	}
	noticeByID(t, m, id)
}

func TestNotificationCloseWorksWithMouseAndTabWithoutCancelingTask(t *testing.T) {
	for _, mouse := range []bool{false, true} {
		m := noticeModel()
		m.begin("Updating", "Saved", func(context.Context) error { return nil }, notificationOperation{Key: "work", Context: "Update"})
		m.syncNotification()
		m.notification.Items[0].ShowAfter = time.Time{}
		m.layout()
		id := m.notification.Items[0].ID
		action := fmt.Sprintf("notification.close.%d", id)
		if mouse {
			m, _ = clickTarget(t, m, action)
		} else {
			for range len(m.focusTargets()) + 1 {
				if m.focus == action {
					break
				}
				m, _ = update(m, special(tea.KeyTab))
			}
			if m.focus != action {
				t.Fatal("working notification close is not keyboard reachable")
			}
			m, _ = update(m, special(tea.KeyEnter))
		}
		if len(m.notification.Items) != 0 || !m.busy || m.opCtx.Err() != nil {
			t.Fatal("closing progress canceled the task or left its card visible")
		}
	}
}

func TestNotificationCanvasRetainsGeometryAndNoClickThrough(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {120, 32}, {100, 20}, {80, 24}, {60, 20}, {20, 7}, {10, 4}, {1, 1}} {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ASCII} {
			m := noticeModel()
			m.width, m.height, m.colorProfile = size[0], size[1], profile
			m.layout()
			before, total := dashboardGeometry(m.dashboardOptions()), m.total
			publishNotice(&m, "failure", "error", strings.Repeat("无法保存配置/长路径/", 30))
			view := m.View().Content
			assertCanvas(t, view, size[0], size[1])
			assertRegions(t, m.targets, size[0], size[1])
			if profile == colorprofile.ASCII && strings.Contains(view, "\x1b") {
				t.Fatal("NO_COLOR notification retained styling")
			}
			if dashboardGeometry(m.dashboardOptions()) != before || m.total != total {
				t.Fatal("notification changed body geometry")
			}
			for _, overlay := range m.notification.Overlays {
				for _, target := range m.targets {
					if !strings.HasPrefix(target.ID, "notification.") && layout.Overlap(target, overlay.Bounds) {
						t.Fatalf("covered control receives clicks: %+v", target)
					}
				}
			}
		}
	}
}
