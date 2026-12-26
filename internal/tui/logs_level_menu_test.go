package tui

import (
	"fmt"
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func TestLogsLevelMenuSelectsCurrentValueAndCommitsLocally(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, size := range [][2]int{{160, 45}, {60, 20}, {40, 16}, {40, 9}} {
			for _, entry := range []string{"keyboard", "mouse"} {
				t.Run(fmt.Sprint(language, "/", size, "/", entry), func(t *testing.T) {
					m := redesignedLogsModel(size[0], size[1], 12)
					defer m.stopRuntime()
					m.locale = i18n.New(language)
					setLogLevel(&m, 2)
					setLogQuery(&m, "event")
					pauseLogFixture(&m)
					m.logs.Append(make([]controller.LogEntry, 5)...)
					frozen := append([]controller.LogEntry(nil), m.logs.Displayed()...)
					ctx, generation := m.runtime.ctx, m.runtime.generation
					m.layout()
					if entry == "mouse" {
						m, _ = clickTarget(t, m, "logs.level")
					} else {
						m, _ = update(m, key("l"))
					}
					if !m.menu.IsOpen() || !m.ownsLogMenu() || len(m.menu.Items()) != 4 || m.menu.SelectedIndex() != 2 || m.logs.Filters().Level != 2 {
						t.Fatal("opening the level selector changed its value or failed to focus the current option")
					}
					for i := range m.menu.Items() {
						if r := m.menu.OptionRegion(i); r.H != 1 || r.W == 0 {
							t.Fatalf("missing level %d on a %dx%d terminal: %+v", i, size[0], size[1], r)
						}
					}
					m, _ = update(m, special(tea.KeyDown))
					if m.menu.SelectedIndex() != 3 || m.logs.Filters().Level != 2 {
						t.Fatal("browsing the level menu applied an unconfirmed value")
					}
					if entry == "mouse" {
						m, _ = update(m, menuMouse(m.menu, m.menu.SelectedIndex(), tea.MouseLeft))
					} else {
						m, _ = update(m, special(tea.KeyEnter))
					}
					if m.menu.IsOpen() || m.ownsLogMenu() || m.logs.Filters().Level != 3 || m.focus != "logs.level" {
						t.Fatal("choosing a level failed to close the menu or restore the trigger focus")
					}
					if !m.logs.Reading().Paused || m.logs.Reading().Browsing || m.logs.Reading().Unread != 5 || !reflect.DeepEqual(m.logs.Displayed(), frozen) || m.logs.Filters().Query != "event" || m.runtime.generation != generation || ctx.Err() != nil || m.logs.Reading().Retained != 17 {
						t.Fatal("choosing a display level changed capture, retained events, search or the paused snapshot")
					}
					assertScreen(t, m, size[0], size[1])
				})
			}
		}
	}
}

func TestLogsLevelMenuOwnsInputAndCancelsWithoutClickThrough(t *testing.T) {
	for _, cancel := range []string{"escape", "tab", "shift+tab", "outside click"} {
		t.Run(cancel, func(t *testing.T) {
			m := redesignedLogsModel(120, 32, 12)
			defer m.stopRuntime()
			setLogLevel(&m, 2)
			setLogQuery(&m, "event")
			pauseLogFixture(&m)
			m.logs.Append(make([]controller.LogEntry, 5)...)
			m.layout()
			clear := findTarget(t, m, "logs.clear")
			ctx, generation := m.runtime.ctx, m.runtime.generation
			frozen := append([]controller.LogEntry(nil), m.logs.Displayed()...)
			m, _ = update(m, key("l"), special(tea.KeyDown))
			for _, msg := range []tea.Msg{key("q"), key("2"), tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}, tea.KeyPressMsg{Code: 'r', Mod: tea.ModAlt}, tea.PasteMsg{Content: "q123"}} {
				m, _ = update(m, msg)
				if !m.menu.IsOpen() || !m.ownsLogMenu() || m.page != "logs" || m.quitting || m.logs.Filters().Query != "event" || m.logs.Filters().Regex || m.logs.Filters().Level != 2 || m.runtime.generation != generation || ctx.Err() != nil {
					t.Fatalf("menu input %T leaked into search, navigation or reconnect", msg)
				}
			}
			wantFocus := "logs.level"
			switch cancel {
			case "escape":
				m, _ = update(m, special(tea.KeyEscape))
			case "tab", "shift+tab":
				tab := special(tea.KeyTab)
				if cancel == "shift+tab" {
					tab.Mod = tea.ModShift
				}
				closed, _ := update(m, special(tea.KeyEscape))
				closed, _ = update(closed, tab)
				wantFocus = closed.focus
				m, _ = update(m, tab)
			case "outside click":
				m, _ = click(m, clear)
			}
			if m.menu.IsOpen() || m.ownsLogMenu() || m.logs.Filters().Level != 2 || m.focus != wantFocus || !m.logs.Reading().Paused || !m.logs.Reading().Browsing || m.logs.Reading().Unread != 5 || m.logs.Reading().Retained != 17 || !reflect.DeepEqual(m.logs.Displayed(), frozen) {
				t.Fatalf("cancel changed the filters or log snapshot, or left focus at %q instead of %q", m.focus, wantFocus)
			}
		})
	}
}

func TestLogsLevelMenuSurvivesCaptureAndTracksResizedTrigger(t *testing.T) {
	m := redesignedLogsModel(160, 45, 12)
	defer m.stopRuntime()
	setLogLevel(&m, 2)
	m.layout()
	ctx, generation := m.runtime.ctx, m.runtime.generation
	m, _ = update(m, key("l"), special(tea.KeyUp))
	for _, size := range [][2]int{{120, 32}, {60, 20}, {40, 16}, {40, 9}, {160, 45}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		event := logSessionEvent(fmt.Sprint("while selecting ", size))
		event.Instance = m.runtime.instance
		before := m.logs.Reading().Retained
		m, _ = update(m, runtimeResultMsg{generation: generation, events: []app.RuntimeEvent{event}})
		if !m.menu.IsOpen() || !m.ownsLogMenu() || m.menu.SelectedIndex() != 1 || m.logs.Filters().Level != 2 || m.logs.Reading().Retained != before+1 || m.runtime.generation != generation || ctx.Err() != nil {
			t.Fatalf("resize or background capture at %v closed the menu, changed its pending choice or replaced capture", size)
		}
		trigger := findTarget(t, m, "logs.level")
		bounds := m.menu.Bounds()
		bottom := dashboardContentBottom(m.dashboardOptions())
		if bounds.W < 1 || bounds.H < 1 || bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > m.width || bounds.Y+bounds.H > bottom {
			t.Fatalf("level menu escaped the content canvas at %v: %+v", size, bounds)
		}
		if bottom-(trigger.Y+trigger.H) >= bounds.H && bounds.Y != trigger.Y+trigger.H {
			t.Fatalf("level menu did not follow its trigger below at %v: trigger=%+v menu=%+v", size, trigger, bounds)
		}
		if bottom-(trigger.Y+trigger.H) < bounds.H && trigger.Y >= bounds.H && bounds.Y+bounds.H > trigger.Y {
			t.Fatalf("level menu did not move above its trigger at %v: trigger=%+v menu=%+v", size, trigger, bounds)
		}
		assertScreen(t, m, size[0], size[1])
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.menu.IsOpen() || m.ownsLogMenu() || m.logs.Filters().Level != 2 || m.focus != "logs.level" {
		t.Fatal("closing after resize committed the pending cursor value or lost trigger focus")
	}
}

func TestLogsLevelMenuClosesWithoutCommitWhenContextChanges(t *testing.T) {
	for _, change := range []string{"busy", "page", "quit"} {
		t.Run(change, func(t *testing.T) {
			m := redesignedLogsModel(120, 32, 12)
			defer m.stopRuntime()
			setLogLevel(&m, 2)
			m.layout()
			m, _ = update(m, key("l"), special(tea.KeyDown))
			switch change {
			case "busy":
				m.busy = true
				m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
			case "page":
				m.navigate("rules")
				m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
			case "quit":
				pending := m.menu.SelectedIndex()
				m = assertCtrlCOnlyWarns(t, m)
				if !m.ownsLogMenu() || m.menu.SelectedIndex() != pending {
					t.Fatal("a first press should preserve the pending log-level selection")
				}
				m, _ = update(m, ctrlC())
			}
			if m.menu.IsOpen() || m.ownsLogMenu() || m.logs.Filters().Level != 2 {
				t.Fatal("a context change left a stale selection menu open or committed its cursor value")
			}
		})
	}
}
