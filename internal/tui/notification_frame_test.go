package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
)

func TestActionableWarningPersistsAfterItsCardBecomesVisible(t *testing.T) {
	for _, size := range [][2]int{{120, 32}, {40, 24}} {
		m := connectionsModel(t, &fakeBackend{})
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m.notification.Items = nil
		m.keyHints.pending, m.keyHints.generation = true, 1
		m, _ = update(m, keyHintsSavedMsg{generation: 1, hidden: m.keyHints.hidden,
			err: errors.New("preference file could not be written and the setting could not be saved")})
		warning := m.notification.Items[0]
		if !hasAction(m.targets, fmt.Sprintf("notification.close.%d", warning.ID)) {
			t.Fatalf("%v: expected the warning and its controls above the fixed search", size)
		}
		clipped := !strings.Contains(ansi.Strip(m.notification.Overlays[0].Content), "could not be saved")
		if hasAction(m.targets, fmt.Sprintf("notification.details.%d", warning.ID)) != clipped {
			t.Fatalf("%v: Details must appear only when the cause is clipped", size)
		}
		if !strings.Contains(ansi.Strip(m.screen), m.tr("notification.warning")) || !warning.Started.IsZero() {
			t.Fatalf("%v: folded warning lost severity or consumed its remaining time", size)
		}
		m, _ = update(m, notice.Expired{ID: warning.ID, Generation: warning.Generation})
		noticeByID(t, m, warning.ID)
		m, _ = update(m, key("1"))
		m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 45})
		if !hasAction(m.targets, fmt.Sprintf("notification.close.%d", warning.ID)) || !noticeByID(t, m, warning.ID).Started.IsZero() {
			t.Fatal("a visible save failure must stay available until dismissed or resolved")
		}
	}
}

func TestConnectionInspectorKeepsGlobalFeedbackAboveIt(t *testing.T) {
	m := connectionsModel(t, &fakeBackend{})
	failure := publishNotice(&m, "independent-operation", "error", "Independent failure")
	m.prepareNotification("settings.saved", "Save")
	m.message, m.failure, m.busy = "Saved", "", false
	m, _ = update(m, tea.KeyReleaseMsg{})
	saved := m.notification.Items[len(m.notification.Items)-1]
	if !saved.Silent || saved.Started.IsZero() {
		t.Fatal("fixture requires a quiet confirmation with an active timer")
	}
	m, _ = update(m, key("x"))
	if m.connections.Detail == nil || len(m.notification.Overlays) == 0 || !strings.Contains(ansi.Strip(m.screen), "Independent failure") {
		t.Fatal("global toast was hidden behind the connection inspector")
	}
	if noticeByID(t, m, saved.ID).Started != saved.Started {
		t.Fatal("the inspector paused or restarted the quiet confirmation")
	}
	m, _ = update(m, notice.Expired{ID: saved.ID, Generation: saved.Generation})
	m, _ = update(m, special(tea.KeyEscape))
	if len(m.notification.Overlays) == 0 || noticeByID(t, m, failure).Kind != "error" || len(m.notification.Items) != 1 {
		t.Fatal("closing the inspector lost the error or replayed the expired confirmation")
	}
}

func TestNotificationEscapeDismissesTheFocusedCard(t *testing.T) {
	m := noticeModel()
	older := publishNotice(&m, "service.start", "error", "Start failed")
	newer := publishNotice(&m, "service.stop", "error", "Stop failed")
	m.focus = fmt.Sprintf("notification.close.%d", older)
	findTarget(t, m, m.focus)
	m.notification.restoreFocus = "nav.overview"
	m, _ = update(m, special(tea.KeyEscape))
	if len(m.notification.Items) != 1 || m.notification.Items[0].ID != newer || m.focus != "nav.overview" {
		t.Fatalf("Escape on older error removed the wrong item or lost focus: %+v, focus=%q", m.notification.Items, m.focus)
	}

}

func TestSmallNotificationPanelOnlyActivatesItsVisibleControl(t *testing.T) {
	items := []notice.Item{{ID: 7, Kind: "working", Message: "Waiting"}}
	for _, size := range [][2]int{{19, 12}, {60, 6}, {2, 1}} {
		for _, detailID := range []uint64{7} {
			var p notice.Panel
			p.Show(detailID)
			locale := i18n.New(i18n.English)
			p.Render(items, 80, 24, notice.View{Locale: locale})
			_, targets := p.Render(items, size[0], size[1], notice.View{Locale: locale})
			if len(targets) != 1 || targets[0].ID != "notification.panel.close" {
				t.Fatalf("%v: expected only the panel close button", size)
			}
			if action := p.Key(key("x")); action != "" {
				t.Fatalf("%v: an invisible notification was dismissed: %q", size, action)
			}
			if action := p.Key(special(tea.KeyEnter)); action != targets[0].ID {
				t.Fatalf("%v: focused button dispatched %q", size, action)
			}
		}
	}
}

func TestFailedProfileUpdateKeepsHeaderRetryClickable(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {120, 32}, {80, 24}, {40, 16}, {20, 7}} {
		m, _ := profileClickModel(t, true, true, false, false)
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		anchor := findTarget(t, m, "profiles.update-all")
		m, cmd := click(m, anchor)
		if !m.busy || cmd == nil {
			t.Fatal("fixture did not start the profile update")
		}
		m, _ = update(m, resultMsg{id: m.id, err: errors.New("Subscription refresh failed"), hasSnapshot: true, snapshot: m.snapshot})
		if len(m.notification.Overlays) == 0 || m.notification.Items[len(m.notification.Items)-1].Kind != "error" || findTarget(t, m, "profiles.update-all") != anchor {
			t.Fatalf("%v: update failure obscured or moved its retry action", size)
		}
		m, cmd = click(m, anchor)
		if !m.busy || cmd == nil {
			t.Fatalf("%v: retry was not actionable", size)
		}
		m = finishProfileJob(t, m, cmd)
		if m.busy || m.failure != "" {
			t.Fatalf("%v: retry did not finish the original operation", size)
		}
	}
}

func TestNamedSuccessRemainsReadableOnCompactProfiles(t *testing.T) {
	for _, text := range []struct{ language, name, result string }{
		{i18n.English, "Office", "Selected subscription “Office”"},
		{i18n.Chinese, "办公", "已选用订阅「办公」"},
	} {
		for _, size := range [][2]int{{40, 24}, {80, 24}, {120, 18}} {
			m, _ := profileClickModel(t, true, false, false, false)
			m.locale = i18n.New(text.language)
			m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			id := publishNotice(&m, "profile.apply", "done", text.result)
			if len(m.notification.Overlays) != 1 || !strings.Contains(ansi.Strip(m.notification.Overlays[0].Content), text.name) {
				t.Fatalf("%s/%v: compact success omitted the selected subscription name: %+v", text.language, size, m.notification.Overlays)
			}
			item := noticeByID(t, m, id)
			if item.Started.IsZero() || item.Remaining != 3*time.Second {
				t.Fatalf("%s/%v: the complete successful selection has no three-second deadline", text.language, size)
			}
			if targets := m.notification.Overlays[0].Targets; len(targets) != 1 || targets[0].ID != fmt.Sprintf("notification.close.%d", id) {
				t.Fatalf("%s/%v: complete selection offered a redundant action: %+v", text.language, size, targets)
			}
			m, _ = update(m, notice.Expired{ID: id, Generation: item.Generation})
			if len(m.notification.Items) != 0 {
				t.Fatal("completed success feedback remained on screen after its deadline")
			}
		}
	}
}

func TestTruncatedNamedSuccessRemainsAvailableUntilRead(t *testing.T) {
	m, _ := profileClickModel(t, true, false, false, false)
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 24})
	name := "Office · " + strings.Repeat("Shared ", 80) + "London"
	message := "Selected subscription “" + name + "”"
	id := publishNotice(&m, "profile.apply", "done", message)
	item := noticeByID(t, m, id)
	details := fmt.Sprintf("notification.details.%d", id)
	if !hasAction(m.targets, details) || !item.Started.IsZero() || strings.Contains(ansi.Strip(m.screen), "London") {
		t.Fatal("a truncated name counted as a complete selection confirmation")
	}
	m, _ = clickTarget(t, m, details)
	m, _ = update(m, special(tea.KeyEnd))
	if m.notification.Panel.DetailID != id || !strings.Contains(ansi.Strip(m.screen), "London") {
		t.Fatal("the complete selection was unavailable from the truncated toast")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.notification.Panel.Open {
		t.Fatal("Escape from a single folded result should return directly to the page")
	}
}

func TestProxyHoverPausesTheCardDisplacedByDelayedProgress(t *testing.T) {
	m := proxyHoverModel(t, 48)
	m.width, m.height = 80, 9
	m.notification.source = m.notificationSource()
	m.notification.Items = []notice.Item{
		{ID: 41, Kind: "done", Message: "Saved", Remaining: 3 * time.Second},
		{ID: 42, Kind: "working", Message: strings.Repeat("Loading updates. ", 24), ShowAfter: time.Now().Add(time.Hour)},
	}
	m.layout()
	m.syncNotificationTimers(time.Now())
	saved := noticeByID(t, m, 41)
	if saved.Started.IsZero() {
		t.Fatal("the visible success should already be counting down")
	}

	m.notification.Items[1].ShowAfter = time.Now().Add(-time.Second)
	hit := findTarget(t, m, "menu")
	m, _ = update(m, tea.MouseMotionMsg{X: hit.X, Y: hit.Y})
	if !hasAction(m.targets, "notification.close.42") || !noticeByID(t, m, 41).Started.IsZero() {
		t.Fatal("the hover frame displayed new progress without pausing the folded success")
	}
	m, _ = update(m, notice.Expired{ID: saved.ID, Generation: saved.Generation})
	noticeByID(t, m, saved.ID)
}
