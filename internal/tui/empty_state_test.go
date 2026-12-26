package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestInitialSnapshotOverviewAndSettingsRecoverInPlace(t *testing.T) {
	for _, page := range []string{"overview", "settings"} {
		for _, lang := range []string{i18n.English, i18n.Chinese} {
			t.Run(page+"/"+lang, func(t *testing.T) {
				const reason = "state file is unreadable"
				b := &fakeBackend{snapshotErr: errors.New(reason)}
				m := newTestModel(context.Background(), b, lang)
				m.page, m.width, m.height = page, 40, 24
				directionCleanup(t, &m)
				m.layout()
				content := func() string {
					o := m.navigationOptions()
					width := dashboardBodyWidth(o)
					body, _ := renderOverview(o, width)
					if page == "settings" {
						body, _ = bodyText(o.settingsView().Layout(width).Block)
					}
					return ansi.Strip(body)
				}
				if body := content(); !strings.Contains(body, m.tr("empty.loading")) || strings.Contains(body, m.tr("settings.afterInstall")) || hasAction(m.contentTargets(), "core.install") {
					t.Fatalf("initial read exposed an installation state:\n%s", body)
				}
				m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
				m.notification.Items = nil
				if page == "settings" {
					focusControl(&m, "settings.startPage")
					m, _ = update(m, special(tea.KeyEnter))
					if !m.menu.IsOpen() {
						t.Fatal("general settings did not open after the snapshot failed")
					}
					m, _ = update(m, special(tea.KeyEscape))
					m.newJob("save-start-page")
					m, _ = update(m, choiceSavedMsg{id: m.id, choice: startPageChoice, value: "settings"})
				}
				if body := content(); !strings.Contains(body, reason) || !strings.Contains(body, m.tr("dashboard.snapshot.failed")) {
					t.Fatalf("snapshot diagnosis lost after page interaction:\n%s", body)
				}
				focusControl(&m, "snapshot.retry")
				b.snapshotErr = nil
				b.snapshot = settingsTestSnapshot()
				var cmd tea.Cmd
				if page == "settings" {
					m, cmd = clickTarget(t, m, "snapshot.retry")
				} else {
					m, cmd = update(m, special(tea.KeyEnter))
				}
				if !m.busy || cmd == nil || hasAction(m.contentTargets(), "snapshot.retry") || !strings.Contains(content(), m.tr("empty.loading")) {
					t.Fatal("retry did not enter the reading state")
				}
				m, _ = update(m, actionCmd(t, cmd)())
				if m.page != page || !m.snapshotReady || m.snapshotReadError != nil || hasAction(m.contentTargets(), "snapshot.retry") {
					t.Fatal("successful retry did not restore the original page")
				}
				// A subsequent refresh failure cannot invalidate a previously read snapshot.
				b.snapshotErr = errors.New(reason)
				cmd = m.refresh()
				m, _ = update(m, actionCmd(t, cmd)())
				if !m.snapshotReady || m.snapshotStale || strings.Contains(content(), m.tr("dashboard.snapshot.failed")) {
					t.Fatal("later refresh failure hid the previous snapshot")
				}
			})
		}
	}
}

func TestEmptyStateCentersTextAndItsActionTogether(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, size := range [][2]int{{100, 30}, {76, 16}, {36, 6}, {20, 3}} {
			m := Model{locale: i18n.New(language), focus: "fixture.retry"}
			b := m.emptyState(size[0], size[1], widget.EmptyStateOptions{
				Title: m.tr("empty.read_failed"), Detail: "fixture: 中文诊断",
				ActionID: "fixture.retry", ActionLabel: m.tr("empty.retry"), Error: true,
			})
			if len(b.Lines) != size[1] || len(b.Targets) != 1 {
				t.Fatalf("%s %v lost its viewport or action: %+v", language, size, b)
			}
			first, last := -1, -1
			for y, row := range b.Lines {
				if ansi.StringWidth(row) != size[0] {
					t.Fatalf("%s %v row escaped its viewport: %q", language, size, row)
				}
				plain := ansi.Strip(row)
				if strings.TrimSpace(plain) == "" {
					continue
				}
				if first < 0 {
					first = y
				}
				last = y
				left := len(plain) - len(strings.TrimLeft(plain, " "))
				right := len(plain) - len(strings.TrimRight(plain, " "))
				// The button reserves two leading cells for its focus marker.
				if max(left-right, right-left) > 2 {
					t.Fatalf("%s %v row is not centered: %q", language, size, plain)
				}
			}
			if max(first-(size[1]-1-last), (size[1]-1-last)-first) > 1 {
				t.Fatalf("%s %v block is not vertically centered", language, size)
			}
			hit := b.Targets[0]
			row := ansi.Strip(b.Lines[hit.Y])
			if !strings.Contains(ansi.Cut(row, hit.X, hit.X+hit.W), m.tr("empty.retry")) {
				t.Fatal("centered action no longer matches its hit region")
			}
		}
	}
}

func TestEmptyStateKeepsRecoveryVisibleInShortViewports(t *testing.T) {
	m := Model{locale: i18n.New(i18n.English)}
	for _, height := range []int{1, 2, 3, 4} {
		b := m.emptyState(24, height, widget.EmptyStateOptions{
			Title: "Could not read data", Detail: strings.Repeat("long diagnostic ", 40),
			ActionID: "retry", ActionLabel: "Retry",
		})
		if len(b.Lines) != height || len(b.Targets) != 1 || b.Targets[0].Y >= height {
			t.Fatal("diagnostic pushed the recovery action out of view", height)
		}
	}
	m.busy = true
	if b := m.emptyState(30, 10, widget.EmptyStateOptions{Title: "Unavailable", ActionID: "retry", ActionLabel: "Retry"}); len(b.Targets) != 0 {
		t.Fatal("busy empty state exposed an enabled action")
	}
}

func TestInitialSnapshotFailureIsNotAnEmptyOrLoadingLivePage(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, page := range []string{"rules", "connections", "logs", "proxies"} {
			b := &fakeBackend{snapshotErr: errors.New("fixture initial state read failed")}
			m := ready(b)
			m.locale, m.page, m.width, m.height = i18n.New(language), page, 80, 24
			m.notification.Items = nil
			m.layout()
			if !strings.Contains(ansi.Strip(m.screen), m.tr("empty.read_failed")) || !hasAction(m.targets, "snapshot.retry") {
				t.Fatalf("%s %s hid an initial read failure:\n%s", language, page, ansi.Strip(m.screen))
			}
			if page == "logs" {
				status, _ := m.logs.Status(m.logViewport())
				if status != "" || m.pageHeader().summary != "" || hasAction(m.targets, "logs.retry") || strings.Count(ansi.Strip(m.screen), m.tr("empty.read_failed")) != 1 {
					t.Fatal("initial log read failure advertised an active or connecting stream")
				}
			}
			m.focus = "snapshot.retry"
			if m.contextHelp() != m.controlActionHelp(m.tr("empty.retry")) {
				t.Fatal("snapshot retry advertised an unrelated page action")
			}
			cmd := m.activate("snapshot.retry")
			if cmd == nil || !m.busy {
				t.Fatal("initial read retry did not start the snapshot request")
			}
			if state, _ := m.coreEmptyState(); state.Title != m.tr("empty.loading") || state.ActionID != "" {
				t.Fatal("pending initial retry retained its failure action")
			}
			b.snapshotErr = nil
			b.snapshot = app.Snapshot{Installed: true}
			m, _ = update(m, actionCmd(t, cmd)())
			if !m.snapshotReady || m.activate("snapshot.retry") != nil {
				t.Fatal("snapshot retry failed to recover or stayed enabled after loading")
			}
			m.stopRuntime()
			m.rules.Stop()
			m.stopCoreStatus()
		}
	}
}
