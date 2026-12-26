package tui

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func searchFieldModel(t *testing.T, page string, width, height int) (Model, string) {
	t.Helper()
	var m Model
	id := page + ".search"
	switch page {
	case "connections":
		m = connectionsModel(t, &fakeBackend{})
		id = "conn.search"
	case "rules":
		m = rulesModel(t, &fakeBackend{})
	case "logs":
		m = logsModel()
	default:
		t.Fatalf("unknown search page %q", page)
	}
	m.width, m.height = width, height
	m.layout()
	return m, id
}

func pageSearchInput(m *Model) *textinput.Model {
	switch m.page {
	case "connections":
		return &m.connections.Search
	case "rules":
		return &m.rules.Search
	case "logs":
		input := m.logs.Input()
		return &input
	}
	panic("page has no search input")
}

func activateSearchOption(t *testing.T, m Model, id string, button tea.KeyPressMsg) Model {
	t.Helper()
	for range m.focusTargets() {
		if m.focus == id {
			break
		}
		m, _ = update(m, special(tea.KeyTab))
	}
	assertFocus(t, m, id)
	m, _ = update(m, button)
	if m.focus != id || pageSearchInput(&m).Focused() {
		t.Fatalf("activating %s lost button focus", id)
	}
	return m
}

func TestSearchFieldsLeaveAltMatchingShortcutsUnbound(t *testing.T) {
	for _, tc := range []struct {
		page    string
		enabled func(Model) bool
	}{
		{"connections", func(m Model) bool {
			return m.connections.CaseSensitive || m.connections.WholeWord || m.connections.Regex
		}},
		{"rules", func(m Model) bool { return m.rules.CaseSensitive || m.rules.WholeWord || m.rules.Regex }},
		{"logs", func(m Model) bool {
			return m.logs.Filters().CaseSensitive || m.logs.Filters().WholeWord || m.logs.Filters().Regex
		}},
	} {
		t.Run(tc.page, func(t *testing.T) {
			m, _ := searchFieldModel(t, tc.page, 80, 24)
			m, _ = update(m, key("/"), paste("example"))
			for _, editing := range []bool{true, false} {
				if !editing {
					m, _ = update(m, special(tea.KeyEnter))
				}
				focus := m.focus
				for _, code := range "cwr" {
					m, _ = update(m, tea.KeyPressMsg{Code: code, Mod: tea.ModAlt})
					input := pageSearchInput(&m)
					if tc.enabled(m) || m.focus != focus || input.Focused() != editing || input.Value() != "example" {
						t.Fatalf("Alt+%c changed a matching option, focus or query (editing=%t)", code, editing)
					}
				}
			}
		})
	}
}

func TestSearchFieldPaddingClicksFocusInput(t *testing.T) {
	for _, page := range []string{"connections", "rules", "logs"} {
		for _, size := range [][2]int{{160, 45}, {80, 24}, {40, 16}} {
			t.Run(fmt.Sprint(page, "/", size), func(t *testing.T) {
				m, id := searchFieldModel(t, page, size[0], size[1])
				for _, edge := range []int{0, 2} {
					field := findTarget(t, m, id)
					if size[0] == 40 {
						if field.H != 1 {
							t.Fatalf("expected a compact search action: %+v", field)
						}
						m, _ = click(m, field)
						field = findTarget(t, m, id)
					}
					if field.H != 3 {
						t.Fatalf("search field should occupy three rows: %+v", field)
					}
					m, _ = update(m, tea.MouseClickMsg{X: field.X + field.W/2, Y: field.Y + edge, Button: tea.MouseLeft})
					if m.focus != id || !pageSearchInput(&m).Focused() {
						t.Fatalf("frame row %d did not focus its input: focus=%s", edge, m.focus)
					}
					m, _ = update(m, special(tea.KeyEscape))
				}
				assertScreen(t, m, size[0], size[1])
			})
		}
	}
}

func TestSearchFieldLogsShortWindowRetainsVisibleTargets(t *testing.T) {
	for _, size := range [][2]int{{40, 9}, {60, 8}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			width, height := size[0], size[1]
			m, id := searchFieldModel(t, "logs", width, height)
			if width == 40 {
				entry := findTarget(t, m, id)
				if entry.H != 1 {
					t.Fatalf("short window did not start with a compact search control: %+v", entry)
				}
				m, _ = click(m, entry)
			}
			if m.dashboardOptions().BodyTopRows != 0 {
				t.Fatal("fixture did not use the short-window toolbar fallback")
			}
			field := findTarget(t, m, id)
			if field.H != 3 {
				t.Fatalf("visible search frame was clipped: %+v", field)
			}
			m, _ = click(m, field)
			if !m.logs.Editing() || !m.logs.Input().Focused() {
				t.Fatal("visible short-window search field did not accept a click")
			}
			m, _ = update(m, special(tea.KeyEscape))
			m, _ = clickTarget(t, m, "logs.level")
			if !m.menu.IsOpen() {
				t.Fatal("visible short-window level control did not open its menu")
			}
			m, _ = update(m, special(tea.KeyDown), special(tea.KeyEnter))
			if m.logs.Filters().Level != 1 {
				t.Fatal("visible short-window filter control did not accept a click")
			}
			assertScreen(t, m, width, height)
		})
	}
}

func TestSearchFieldUnicodeQueryRetainsCursorAcrossResize(t *testing.T) {
	query := strings.Repeat("中文-query-", 20) + "VISIBLE-TAIL"
	for _, page := range []string{"connections", "rules", "logs"} {
		for _, language := range []string{i18n.English, i18n.Chinese} {
			t.Run(page+"/"+language, func(t *testing.T) {
				m, id := searchFieldModel(t, page, 160, 45)
				m.locale = i18n.New(language)
				m, _ = clickTarget(t, m, id)
				m, _ = update(m, tea.PasteMsg{Content: query})
				for _, size := range [][2]int{{120, 32}, {80, 24}, {60, 20}, {40, 16}, {5, 2}, {160, 45}} {
					m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					input := pageSearchInput(&m)
					if input.Value() != query || input.Position() != len([]rune(query)) {
						t.Fatalf("resize to %v lost query or cursor: value=%q position=%d", size, input.Value(), input.Position())
					}
					if size[0] >= 40 && !strings.Contains(ansi.Strip(m.screen), "BLE-TAIL") {
						t.Fatalf("resize to %v hid the current query tail:\n%s", size, ansi.Strip(m.screen))
					}
					assertScreen(t, m, size[0], size[1])
				}
			})
		}
	}
}

func TestSearchFieldFixedControlsAlignWithFrame(t *testing.T) {
	for _, page := range []string{"connections", "rules", "logs"} {
		for _, width := range []int{160, 60} {
			t.Run(fmt.Sprint(page, "/", width), func(t *testing.T) {
				m, id := searchFieldModel(t, page, width, 32)
				switch page {
				case "connections":
					m.runtime.snapshot.Connections.Connections = nil
					for index := range 50 {
						m.runtime.snapshot.Connections.Connections = append(m.runtime.snapshot.Connections.Connections, fixtureConnection(fmt.Sprintf("row-%02d", index), "example.invalid", index))
					}
					m.reconcileConnections()
				case "rules":
					m = longRedesignedRules(t, width, 32)
				case "logs":
					m = redesignedLogsModel(width, 32, 50)
					defer m.stopRuntime()
				}
				m.layout()
				field := findTarget(t, m, id)
				controlID := map[string]string{"connections": "conn.sort", "rules": "rules.case", "logs": "logs.level"}[page]
				if page == "connections" && width == 160 {
					controlID = "conn.sort.destination"
				}
				control := findTarget(t, m, controlID)
				if page == "connections" {
					if width == 160 && control.Y < field.Y+field.H || width == 60 && control.Y >= field.Y {
						t.Fatalf("table sort should be below search and compact sort above: field=%+v control=%+v", field, control)
					}
				} else if page == "logs" {
					if field.InputWidth != widget.InputTextWidth(field.W, widget.MatchControlsWidth, true) {
						t.Fatalf("logs input width does not match its search options: %+v", field)
					}
					if control.Y == field.Y+1 {
						if control.X+control.W > field.X {
							t.Fatalf("log scope overlaps the search frame: field=%+v control=%+v", field, control)
						}
					} else if control.Y+control.H > field.Y {
						t.Fatalf("narrow log scope did not move above search: field=%+v control=%+v", field, control)
					}
				} else if control.Y == field.Y+1 {
					if control.X < field.X+2+field.InputWidth || control.X+control.W > field.X+field.W-1 {
						t.Fatalf("inline controls left the frame or overlapped text: field=%+v control=%+v", field, control)
					}
				} else if control.Y < field.Y+field.H {
					t.Fatalf("narrow controls overlap the search frame: field=%+v control=%+v", field, control)
				}

				if page == "logs" {
					m.applyLogs(m.logs.Scroll(-20, m.logViewport()))
				} else {
					m.scroll = 20
				}
				m.layout()
				if page == "logs" && !m.logs.Reading().Browsing || page != "logs" && m.scroll == 0 {
					t.Fatal("fixture did not scroll its list")
				}
				if got := findTarget(t, m, controlID); got != control {
					t.Fatalf("body scrolling moved %s: before=%+v after=%+v", controlID, control, got)
				}
				if got := findTarget(t, m, id); got != field {
					t.Fatalf("body scrolling moved the fixed frame: before=%+v after=%+v", field, got)
				}
			})
		}
	}
}

func TestSearchFieldLogOptionsKeepGeometryAcrossChoices(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m := logsModel()
		m.locale = i18n.New(language)
		setLogQuery(&m, "example")
		// Include both sides of the inline/stacked boundary in either language.
		for width := 24; width <= 85; width++ {
			baseline := logBar(m, width)
			for level := range 4 {
				setLogLevel(&m, level)
				bar := logBar(m, width)
				if len(bar.Lines) != len(baseline.Lines) || len(bar.Targets) != len(baseline.Targets) {
					t.Fatalf("%s width=%d level=%d changed toolbar layout", language, width, level)
				}
				for i, target := range bar.Targets {
					if target != baseline.Targets[i] {
						t.Fatalf("%s width=%d level=%d moved %s: got %+v; want %+v", language, width, level, target.ID, target, baseline.Targets[i])
					}
				}
				for _, line := range bar.Lines {
					if ansi.StringWidth(line) > width {
						t.Fatalf("%s width=%d level=%d overflowed the toolbar", language, width, level)
					}
				}
			}
		}
	}
}

func TestSearchFieldOutlineKeepsSurfaceAndPlaceholderReadable(t *testing.T) {
	m, id := searchFieldModel(t, "rules", 120, 32)
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	input := m.rules.Search
	input.Placeholder = "筛选条件"
	render := func() layout.Block {
		return m.searchControls().SearchField(input, id, searchClearID(id), 40, layout.Block{}, false)
	}
	input.Blur()
	m.focus, m.hover = "content", ""
	blurred := render()
	input.Focus()
	m.focus = id
	focused := render()
	for _, field := range []layout.Block{blurred, focused} {
		if len(field.Lines) != 3 || ansi.Strip(field.Lines[0]) != "╭"+strings.Repeat("─", 38)+"╮" || ansi.Strip(field.Lines[2]) != "╰"+strings.Repeat("─", 38)+"╯" {
			t.Fatal("search field lost its rounded outline")
		}
		if !strings.HasPrefix(ansi.Strip(field.Lines[1]), "│ 筛选条件") || strings.Contains(strings.Join(field.Lines, ""), "\x00") {
			t.Fatal("search prompt or virtual cursor covered the placeholder")
		}
	}
	if blurred.Lines[0] == focused.Lines[0] {
		t.Fatal("focus did not distinguish the input outline")
	}
	m.noColor = true
	plain := render()
	if !strings.HasPrefix(ansi.Strip(plain.Lines[0]), "╭") || !strings.Contains(ansi.Strip(plain.Lines[1]), "筛选条件") {
		t.Fatal("uncolored input lost its boundary or readable placeholder")
	}
}

func TestSearchFieldClearClickReturnsToEditableInput(t *testing.T) {
	for _, page := range []string{"connections", "rules", "logs", "providers"} {
		for _, language := range []string{i18n.English, i18n.Chinese} {
			t.Run(page+"/"+language, func(t *testing.T) {
				m, id := cursorSearchModel(t, page)
				m.locale = i18n.New(language)
				clearID := searchClearID(id)
				if page == "providers" {
					clearID = "providers.clear"
				}
				if hasAction(m.targets, clearID) {
					t.Fatal("empty input exposed an inactive clear action")
				}
				m, _ = clickTarget(t, m, id)
				m, _ = update(m, paste("needle"))
				field, clear := findTarget(t, m, id), findTarget(t, m, clearID)
				if clear.Y != field.Y+1 || clear.X != field.X+field.InputWidth+3 || clear.W != 2 {
					t.Fatalf("clear action no longer follows the editor: field=%+v clear=%+v", field, clear)
				}
				m, _ = click(m, clear)
				var input *textinput.Model
				if page == "providers" {
					value, _ := m.providers.Input()
					input = &value
				} else {
					input = pageSearchInput(&m)
				}
				if input.Value() != "" || !input.Focused() || m.focus != id || m.View().Cursor == nil || hasAction(m.targets, clearID) {
					t.Fatal("clear click lost editable focus, kept text, or retained an inactive target")
				}
				if got := findTarget(t, m, id); got != field {
					t.Fatalf("clear changed input geometry: before=%+v after=%+v", field, got)
				}
			})
		}
	}
}

func TestSearchFieldPageFooterKeepsSearchShortcut(t *testing.T) {
	for _, page := range []string{"connections", "rules", "logs"} {
		for _, language := range []string{i18n.English, i18n.Chinese} {
			for _, size := range [][2]int{{160, 45}, {80, 24}, {60, 20}, {40, 16}} {
				t.Run(fmt.Sprint(page, "/", language, "/", size), func(t *testing.T) {
					m, _ := searchFieldModel(t, page, size[0], size[1])
					m.locale, m.focus = i18n.New(language), "content"
					m.layout()
					want := "/ Search"
					if language == i18n.Chinese {
						want = "/ 搜索"
					}
					footer := ansi.Strip(strings.Split(m.View().Content, "\n")[size[1]-1])
					if size[0] >= 60 && !strings.Contains(footer, m.tr("dashboard.footer.hideHints")) || strings.Contains(footer, "…") {
						t.Fatalf("footer lost its toggle or cut a shortcut mid-item: %q", footer)
					}
					if !strings.Contains(footer, want) {
						t.Fatal("removing the input prefix hid the page's search shortcut")
					}
				})
			}
		}
	}
}

func TestSearchFieldKeepsClearAndTrailingOptionsStableAcrossColorAndFocus(t *testing.T) {
	for _, width := range []int{40, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m, id := searchFieldModel(t, "rules", width, 32)
			m.colorProfile = colorprofile.TrueColor
			m.rules.CaseSensitive, m.rules.WholeWord = true, true
			m.layout()
			controls := func() [4]layout.Region {
				return [4]layout.Region{findTarget(t, m, id), findTarget(t, m, "rules.case"), findTarget(t, m, "rules.word"), findTarget(t, m, "rules.regex")}
			}
			idle := controls()
			m.rules.Editing = true
			m.layout()
			editor := controls()
			frame, caseTarget := editor[0], editor[1]
			for _, noColor := range []bool{false, true} {
				for _, value := range []string{"", "needle"} {
					for _, focus := range []string{id, "rules.case", "rules.clear"} {
						m.noColor = noColor
						m.focus, m.hover = focus, "rules.word"
						m.rules.Search.SetValue(value)
						m.rules.Editing = focus == id
						if m.rules.Editing {
							m.rules.Search.Focus()
						} else {
							m.rules.Search.Blur()
						}
						m.layout()
						expect := editor
						if !m.rules.Editing && value == "" {
							expect = idle
						}
						if controls() != expect {
							t.Fatalf("noColor=%t value=%q focus=%s moved the editor or matching controls", noColor, value, focus)
						}
						if value == "" {
							if hasAction(m.targets, "rules.clear") {
								t.Fatal("empty search exposed a clear action")
							}
							continue
						}
						clear := findTarget(t, m, "rules.clear")
						if clear.X != frame.X+frame.InputWidth+3 || clear.W != 2 || caseTarget.X != clear.X+clear.W+2 {
							t.Fatalf("clear and separator no longer precede matching options: case=%+v clear=%+v frame=%+v", caseTarget, clear, frame)
						}
						view := m.View().Content
						if noColor && strings.Contains(view, "\x1b") {
							t.Fatal("NO_COLOR search retained style escapes")
						}
						rows := strings.Split(view, "\n")
						if got := ansi.Strip(ansi.Cut(rows[frame.Y+1], clear.X+1, clear.X+4)); got != "x │" {
							t.Fatalf("search clear icon and separator have an incorrect order: %q", got)
						}
					}
				}
			}
		})
	}
}
