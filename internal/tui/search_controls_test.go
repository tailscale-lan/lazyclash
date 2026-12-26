package tui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestSearchControlsKeepCompactSelectionAndFocusReadableWithoutColor(t *testing.T) {
	m := rulesModel(t, &fakeBackend{})
	m.noColor = false
	baseline := m.rulesView().FilterButtons()
	if len(baseline.Targets) != 3 || ansi.Strip(baseline.Lines[0]) != " Aa ab .*" || widget.SearchControlWidth(baseline) != widget.MatchControlsWidth {
		t.Fatalf("matching options are not a compact three-option group: %+v", baseline)
	}
	for i, hit := range baseline.Targets {
		if hit.X != 3*i || hit.W != 3 {
			t.Fatalf("option %s has a misplaced status cell or label: %+v", hit.ID, hit)
		}
	}
	for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ASCII} {
		m.colorProfile = profile
		for state := range 8 {
			m.rules.CaseSensitive = state&1 != 0
			m.rules.WholeWord = state&2 != 0
			m.rules.Regex = state&4 != 0
			m.focus, m.hover = "rules.case", "rules.word"
			block := m.rulesView().FilterButtons()
			if !reflect.DeepEqual(block.Targets, baseline.Targets) || ansi.StringWidth(block.Lines[0]) != ansi.StringWidth(baseline.Lines[0]) {
				t.Fatalf("selection or color capability moved matching options: profile=%s state=%d", profile, state)
			}
			plain := ansi.Strip(terminalTheme(block.Lines[0], profile))
			focusMarker := "›"
			if profile == colorprofile.ASCII && m.rules.CaseSensitive {
				focusMarker = "+"
			}
			if !strings.HasPrefix(plain, focusMarker) {
				t.Fatalf("keyboard focus lost its independent marker: %q", plain)
			}
			if profile == colorprofile.ASCII {
				for index, label := range []string{"Aa", "ab", ".*"} {
					marker := " "
					if state&(1<<index) != 0 {
						marker = "*"
					}
					if index == 0 {
						marker = focusMarker
					}
					want := marker + label
					if !strings.Contains(plain, want) {
						t.Fatalf("monochrome option lost its selected state: %q lacks %s", plain, want)
					}
				}
			}
		}
	}
	m.busy = true
	if block := m.rulesView().FilterButtons(); len(block.Targets) != 0 || widget.SearchControlWidth(block) != widget.MatchControlsWidth {
		t.Fatal("busy options moved or remained clickable")
	}
}

func TestSearchControlsKeepRuleCountsAndInvalidExpressionVisible(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{18, 24, 34, 60, 120} {
			t.Run(fmt.Sprint(language, "/", width), func(t *testing.T) {
				m := rulesModel(t, &fakeBackend{})
				m.locale = i18n.New(language)
				layout := m.rulesView().SearchBar()
				fieldWidth, _ := layout.SearchGeometry(width)
				fieldRows := widget.InputRows(fieldWidth, widget.MatchControlsWidth)
				wrapped := width < 34
				wantRows := fieldRows
				if wrapped {
					wantRows++
				}
				for _, query := range []string{"", " ", "needle"} {
					m.rules.Search.SetValue(query)
					m.rules.Editing = true
					for _, id := range []string{"rules.search", "rules.case", "rules.word", "rules.regex", "rules.clear"} {
						m.focus, m.hover = id, id
						bar := m.rulesView().Toolbar(width, m.filterToolbarRows(width))
						plain := ansi.Strip(strings.Join(bar.Lines, "\n"))
						want := "3"
						if strings.TrimSpace(query) != "" {
							want = "1 / 3"
						}
						if got := ansi.StringWidth(bar.Lines[0]); got != fieldWidth || len(bar.Lines) != wantRows || m.filterToolbarRows(width) != wantRows {
							t.Fatalf("query or focus moved the search frame or its count row:\n%s", plain)
						}
						if wrapped {
							if got := ansi.Strip(bar.Lines[fieldRows]); got != want {
								t.Fatalf("count below the search = %q, want %q:\n%s", got, want, plain)
							}
						} else if !strings.HasPrefix(ansi.Strip(ansi.Cut(bar.Lines[1], fieldWidth, width)), "  "+want) {
							t.Fatalf("editing or hint %s hid rule counts at width %d:\n%s", id, width, plain)
						}
						for _, line := range bar.Lines {
							if ansi.StringWidth(line) > width {
								t.Fatalf("inline count or option hint exceeded width %d:\n%s", width, plain)
							}
						}
					}
				}
				m.rules.Regex = true
				m.rules.Search.SetValue("[")
				m.focus, m.hover = "rules.case", "rules.word"
				bar := m.rulesView().Toolbar(width, m.filterToolbarRows(width))
				plain := ansi.Strip(strings.Join(bar.Lines, "\n"))
				wantBorder := widget.InputFrame(nil, fieldWidth, theme.Error, theme.Background)[0]
				if bar.Lines[0] != wantBorder || !strings.Contains(plain, m.tr("rules.filtered_count", 0, len(sampleRules()))) || strings.Contains(plain, m.tr("rules.invalid_regex")) {
					t.Fatalf("invalid expression should color the border and retain the count, with its error in the body:\n%s", plain)
				}
			})
		}
	}
}

func TestSearchControlsKeepLogCountsWhileEditingOrInspectingOptions(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{60, 120} {
			t.Run(fmt.Sprint(language, "/", width), func(t *testing.T) {
				m := redesignedLogsModel(160, 45, 12)
				defer m.stopRuntime()
				m.locale = i18n.New(language)
				setLogQuery(&m, "event-001")
				for _, editing := range []bool{false, true} {
					if editing {
						m.logsActivate("logs.search")
					}
					for _, id := range []string{"logs.search", "logs.case", "logs.word", "logs.regex", "logs.level", "logs.reset-search"} {
						m.focus, m.hover = id, id
						bar := m.logs.Toolbar(width, m.filterToolbarRows(width), m.logControls())
						plain := ansi.Strip(strings.Join(bar.Lines, "\n"))
						if !strings.Contains(plain, m.tr("logs.filtered_count", 1, 12)) {
							t.Fatalf("editing=%t or hint %s hid retained-log counts:\n%s", editing, id, plain)
						}
					}
				}
			})
		}
	}
}

func TestSearchControlsLogClearReturnsToInputWithoutChangingCollection(t *testing.T) {
	for _, paused := range []bool{false, true} {
		t.Run(fmt.Sprint("paused=", paused), func(t *testing.T) {
			m := redesignedLogsModel(120, 32, 12)
			defer m.stopRuntime()
			if paused {
				pauseLogFixture(&m)
			}
			setLogQuery(&m, "no matching event")
			setLogLevel(&m, 2)
			logKey(&m, key("v"))
			m.logs.Blur()
			m.focus = "logs.reset-search"
			ctx, generation := m.runtime.ctx, m.runtime.generation
			retained, frozen := m.logs.Reading().Retained, m.logs.Reading().Frozen
			m.logsActivate("logs.reset-search")
			if m.logs.Filters().Query != "" || !m.logs.Editing() || !m.logs.Input().Focused() || m.focus != "logs.search" {
				t.Fatal("clearing search did not return to an editable empty input")
			}
			if !m.runtime.active || ctx.Err() != nil || m.runtime.generation != generation || m.logs.Reading().Paused != paused || m.logs.Reading().Retained != retained || m.logs.Reading().Frozen != frozen || m.logs.Filters().Level != 2 || !m.logs.Reading().SingleLine {
				t.Fatal("clearing search changed collection, pause, entries or other display settings")
			}
		})
	}
}
