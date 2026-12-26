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
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func newInstallTestModel(t *testing.T) Model {
	t.Helper()
	t.Setenv("NO_COLOR", "")
	return newTestModel(t.Context(), &fakeBackend{}, "en")
}

func freshInstall(t *testing.T, width, height int) Model {
	t.Helper()
	m := newInstallTestModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: height})
	m, _ = update(m, tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	m, cmd := update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	if m.arrival.phase != arrivalCard || m.inlineVersionCtx == nil || m.targetVisible("setup.install") {
		t.Fatalf("expected a stationary card with a pending lookup at %dx%d: %+v", width, height, m.arrival)
	}
	if !strings.Contains(ansi.Strip(m.View().Content), m.tr("dashboard.setup.checking")) {
		t.Fatalf("the first card hid its pending lookup:\n%s", ansi.Strip(m.View().Content))
	}
	m, _ = update(m, inlineOperationMsg(t, cmd))
	return m
}

func TestInstallArrivalStartupOrder(t *testing.T) {
	for _, order := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		m := newInstallTestModel(t)
		events := []tea.Msg{tea.WindowSizeMsg{Width: 120, Height: 32}, tea.ColorProfileMsg{Profile: colorprofile.TrueColor}, m.snapshotCmd(m.id, m.opCtx, true)()}
		for i, event := range order {
			m, _ = update(m, events[event])
			view := ansi.Strip(m.View().Content)
			for _, label := range []string{"Install Mihomo core", "Checking version…", "Download and install"} {
				if strings.Contains(view, label) != m.snapshotReady {
					t.Fatalf("%v: wrong visibility for %q at event %d:\n%s", order, label, i, view)
				}
			}
			if m.targetVisible("setup.install") || m.snapshotReady && !m.targetVisible("setup.version") {
				t.Fatalf("pending check offered download or blocked source selection: %v", order)
			}
		}
		if m.arrival.phase != arrivalCard || m.busy {
			t.Fatalf("wrong startup state after %v: %+v", order, m.arrival)
		}
		m.stopInlineVersionCheck()
	}
}

func TestInstallArrivalFirstFrameIsStaticAndInteractive(t *testing.T) {
	for _, size := range [][2]int{{60, 20}, {80, 24}, {95, 32}, {96, 30}, {96, 31}, {111, 31}, {112, 31}, {112, 38}, {120, 18}, {120, 32}, {160, 45}, {160, 54}, {239, 54}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			w, h := size[0], size[1]
			m := freshInstall(t, w, h)
			if !m.dashboardOptions().installOnly || m.targetVisible("menu") || m.targetVisible("nav.overview") ||
				m.arrivalScreen() != m.screen || m.View().Cursor != nil || m.focus != "setup.install" {
				t.Fatal("the first ready frame is not the interactive install card")
			}
			assertScreen(t, m, w, h)
			view := ansi.Strip(m.View().Content)
			for _, label := range []string{"Install Mihomo core", m.tr("dashboard.setup.sourceHelp"), m.tr("dashboard.setup.manualStart"), "v1.19.33", "Download and install", "Enter Install"} {
				if !strings.Contains(view, label) {
					t.Fatalf("missing %q on the first frame:\n%s", label, view)
				}
			}
			card := m.inlineInstallCard(m.navigationOptions(), w)
			panel := card.Panel
			if panel.X != (w-panel.W)/2 || panel.Y != (h-1-panel.H)/2 {
				t.Fatalf("unbalanced setup page: %+v", panel)
			}
			right := panel.X + panel.W
			if w >= 112 && h >= 31 {
				if panel.W < w*3/4 || panel.H != 17 {
					t.Fatalf("unexpected compact setup dimensions: %+v", panel)
				}
				var sideRow int
				right, sideRow = installTextPosition(t, view, m.tr("dashboard.setup.environment"))
				if sideRow != card.StatusRow {
					t.Fatalf("misaligned setup headings: left %d, right %d", card.StatusRow, sideRow)
				}
			}
			if strings.Contains(view, logo) || strings.Contains(view, "First start") || card.Chart.W != 0 {
				t.Fatalf("incorrect text header or premature chart: %s", view)
			}
			for _, id := range []string{"setup.version", "setup.method", "setup.install"} {
				region := findTarget(t, m, id)
				key, ok := m.contentTarget(id)
				if !ok || key != region || region.Y < panel.Y || region.Y >= panel.Y+panel.H ||
					region.X < panel.X+2 || region.X+region.W > right-2 {
					t.Fatalf("%s not aligned with form: pointer %+v, keyboard %+v", id, region, key)
				}
			}
			before, action := m.screen, findTarget(t, m, "setup.install")
			m.layout()
			if m.screen != before || findTarget(t, m, action.ID) != action || m.focus != action.ID {
				t.Fatal("the first-run page retained an animation or moved the primary action")
			}
			for _, id := range []string{"setup.version", "setup.method", "setup.install"} {
				m, _ = update(m, special(tea.KeyTab))
				assertFocus(t, m, id)
			}
			m, _ = update(m, shiftTab())
			assertFocus(t, m, "setup.method")
		})
	}
}

func checkInstallGlobalHints(t *testing.T, m *Model, visible bool) {
	t.Helper()
	footer := ansi.Strip(m.screen[strings.LastIndexByte(m.screen, '\n')+1:])
	if !visible && !m.keyHints.hidden && strings.TrimSpace(footer) != "" {
		t.Fatalf("unexpected installation footer %q", footer)
	}
	if strings.Contains(footer, m.tr("dashboard.footer.quit")) != visible ||
		strings.Contains(footer, "Ctrl+T") != visible {
		t.Fatalf("expected quit and Ctrl+T hints visible=%v, got %q", visible, footer)
	}
}

func TestInstallTransferPreservesFooterPreference(t *testing.T) {
	for _, width := range []int{48, 80, 120} {
		for _, hidden := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/hidden=%v", width, hidden), func(t *testing.T) {
				m := freshInstall(t, width, 24)
				m.keyHints.hidden = hidden
				m.layout()
				m.wizard.Plan = app.InstallPlan{Release: testRelease(), Operation: "install"}
				_ = m.runCoreInstall()
				defer m.cancel()
				p := download.Progress{Stage: "download", Downloaded: 20, Total: 100}
				m, _ = update(m, nextProgressMsg{progressMsg: progressMsg{id: m.id, progress: p, transfers: m.wizard.Transfers.Observe(p, time.Now())}})
				checkInstallGlobalHints(t, &m, false)
				m, _ = update(m, ctrlT())
				if m.keyHints.hidden != hidden || m.keyHints.pending || m.job != "install" {
					t.Fatal("Ctrl+T changed the footer preference during installation")
				}
				checkInstallGlobalHints(t, &m, false)
				x, y := installTextPosition(t, ansi.Strip(m.screen), "Esc")
				m, _ = update(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
				if !m.wizard.Cancelling || !errors.Is(m.opCtx.Err(), context.Canceled) {
					t.Fatal("clicking Esc did not cancel the download")
				}
				checkInstallGlobalHints(t, &m, false)
				m, _ = update(m, wizardMsg{id: m.id, kind: "install", err: context.Canceled})
				if m.keyHints.hidden != hidden {
					t.Fatal("cancellation changed the saved footer preference")
				}
				if hidden || width >= 80 {
					checkInstallGlobalHints(t, &m, !hidden)
				}
			})
		}
	}
}

func TestInstallArrivalKeepsFloatingPanelThroughInstallation(t *testing.T) {
	for _, size := range [][2]int{{96, 31}, {112, 31}, {120, 32}, {160, 45}, {239, 54}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m := freshInstall(t, size[0], size[1])
			checkInstallGlobalHints(t, &m, true)
			panel := m.inlineInstallCard(m.navigationOptions(), m.width).Panel
			button := findTarget(t, m, "setup.install")
			right := button.X + button.W
			check := func(stage string) {
				t.Helper()
				card := m.inlineInstallCard(m.navigationOptions(), m.width)
				if card.Panel != panel || m.scroll != 0 {
					t.Fatalf("%s moved the card: got %+v, want %+v", stage, card.Panel, panel)
				}
				if c := card.Clock; c.Label != "" {
					x, y := installTextPosition(t, ansi.Strip(m.screen), c.Label)
					wantRow := card.StatusRow
					if m.job == "install" {
						cancel := findTarget(t, m, "setup.cancel")
						wantRow = cancel.Y
						if x <= cancel.X+cancel.W {
							t.Fatalf("%s clock overlaps cancel: %+v, %+v", stage, c, cancel)
						}
					}
					if x != c.X || y != c.Y || y != wantRow || x+ansi.StringWidth(c.Label) != right {
						t.Fatalf("%s detached the elapsed time: (%d,%d), logical %+v", stage, x, y, c)
					}
				}
			}
			m, _ = update(m, tea.MouseClickMsg{X: panel.X - 1, Y: button.Y, Button: tea.MouseLeft})
			if m.busy || m.menu.IsOpen() {
				t.Fatal("the gutter activated a form control")
			}
			m, cmd := click(m, button)
			for _, stage := range []string{"resolve", "prepare"} {
				check(stage)
				// A long status may occupy two lines in the form column.
				var form []string
				for _, line := range strings.Split(ansi.Strip(m.screen), "\n") {
					form = append(form, strings.TrimSpace(layout.Slice(line, panel.X, right)))
				}
				if m.job != stage || !strings.Contains(strings.Join(form, " "), m.message) {
					t.Fatalf("missing %s progress message %q: %q", stage, m.message, form)
				}
				m, cmd = update(m, inlineOperationMsg(t, cmd))
			}
			defer m.cancel()
			for _, stage := range []string{"download", "verify", "geodata"} {
				p := download.Progress{Stage: stage, Detail: "geoip.metadb", Total: 100, Downloaded: 25}
				m, _ = update(m, nextProgressMsg{progressMsg: progressMsg{id: m.id, progress: p, transfers: m.wizard.Transfers.Observe(p, time.Now())}})
				check(stage)
				checkInstallGlobalHints(t, &m, false)
			}
			s := onboardingDefaultSnapshot()
			m, _ = update(m, wizardMsg{id: m.id, kind: "install", hasSnapshot: true, snapshot: s,
				result: app.InstallResult{InstalledVersion: s.Version, GeoData: &app.GeoPreparation{Prepared: app.DefaultGeoFiles()}}})
			check("result")
			checkInstallGlobalHints(t, &m, true)
			m, _ = clickTarget(t, m, "setup.geo-details")
			expanded := m.inlineInstallCard(m.navigationOptions(), m.width)
			if !expanded.Floating() || !strings.Contains(m.screen, "GeoSite.dat") {
				t.Fatal("file disclosure lost the panel or restored decoration")
			}
			m, _ = clickTarget(t, m, "setup.geo-details")
			check("collapsed result")
		})
	}
}

func TestInstallArrivalFallsBackForLongDiagnostic(t *testing.T) {
	m := freshInstall(t, 120, 32)
	m.wizard.Problem = strings.Repeat("Long diagnostic. ", 60)
	m.wizard.FailedKind = "prepare"
	m.layout()
	card := m.inlineInstallCard(m.navigationOptions(), m.width)
	if card.Panel.W != m.width || !m.targetVisible("setup.resolve") {
		t.Fatalf("long error did not reclaim the width for recovery: %+v", card.Panel)
	}
}

func TestInstallArrivalFirstInput(t *testing.T) {
	for _, returning := range []bool{false, true} {
		for _, event := range []string{"enter", "space", "mouse", "escape", "resize", "blur"} {
			t.Run(fmt.Sprintf("%t/%s", returning, event), func(t *testing.T) {
				t.Setenv("NO_COLOR", "")
				b := &fakeBackend{}
				b.snapshot.GuideDismissed, b.prefs.GuideDismissed = returning, returning
				m := newTestModel(t.Context(), b, "en")
				m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32}, tea.ColorProfileMsg{Profile: colorprofile.ANSI256})
				m, cmd := update(m, m.snapshotCmd(m.id, m.opCtx, true)())
				m, _ = update(m, inlineOperationMsg(t, cmd))
				hit := findTarget(t, m, "setup.install")
				if m.arrival.phase != arrivalCard || m.busy || m.wizard.InstallRequested || m.targetVisible("nav.overview") {
					t.Fatal("the first card should offer installation without starting it")
				}
				switch event {
				case "enter":
					m, _ = update(m, special(tea.KeyEnter))
				case "space":
					m, _ = update(m, special(tea.KeySpace))
				case "mouse":
					m, _ = update(m, tea.MouseMotionMsg{X: hit.X, Y: hit.Y})
					if m.hover != hit.ID {
						t.Fatal("initial hover missed the install button")
					}
					m, _ = click(m, hit)
				case "resize", "blur", "escape":
					if event == "resize" {
						m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 45})
					} else if event == "blur" {
						m, _ = update(m, tea.BlurMsg{}, tea.FocusMsg{})
					}
					m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
					if m.busy || m.wizard.InstallRequested || !m.targetVisible("setup.install") {
						t.Fatal("a repeated key started the installation")
					}
					m, _ = update(m, special(tea.KeyEscape))
					if m.arrival.phase != arrivalOff || m.focus != "nav.overview" || !m.targetVisible(m.focus) {
						t.Fatalf("Esc did not return to navigation: %s", m.focus)
					}
					m, _ = update(m, key("3"), key("1"))
					if m.dashboardOptions().installOnly {
						t.Fatal("re-entering overview replayed setup")
					}
					return
				}
				defer m.cancel()
				if !m.busy || !m.wizard.InstallRequested || m.job != "resolve" {
					t.Fatalf("first action did not resolve the selected version: %s", m.job)
				}
			})
		}
	}
}

func TestInstallArrivalCancelDuringDownload(t *testing.T) {
	for _, action := range []string{"click", "quit-click", "quit-escape"} {
		t.Run(action, func(t *testing.T) {
			m := freshInstall(t, 183, 47)
			m.wizard.Plan = app.InstallPlan{Release: testRelease(), Operation: "install"}
			_ = m.runCoreInstall()
			defer m.cancel()
			ctx := m.opCtx
			p := download.Progress{Stage: "download", Downloaded: 8, Total: 100}
			m, _ = update(m, nextProgressMsg{progressMsg: progressMsg{id: m.id, progress: p, transfers: m.wizard.Transfers.Observe(p, time.Now())}})
			clock := m.inlineInstallCard(m.navigationOptions(), m.width).Clock
			m, _ = update(m, tea.MouseClickMsg{X: clock.X, Y: clock.Y, Button: tea.MouseLeft})
			if ctx.Err() != nil || m.wizard.Cancelling {
				t.Fatal("clicking elapsed time cancelled the installation")
			}
			exiting := action != "click"
			if exiting {
				m, _ = confirmCtrlCForTest(m)
				if !strings.Contains(ansi.Strip(m.View().Content), "Esc "+m.wizard.CancelLabel(m.locale)) {
					t.Fatal("waiting for exit hid the cancel shortcut")
				}
				m, _ = update(m, tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft})
				if !m.ctrlQuit.waiting || ctx.Err() != nil {
					t.Fatal("confirmed quit should wait without accepting unrelated actions")
				}
			}
			if action == "quit-escape" {
				m, _ = update(m, special(tea.KeyEscape))
			} else {
				x, y := installTextPosition(t, ansi.Strip(m.View().Content), m.wizard.CancelLabel(m.locale))
				m, _ = update(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			}
			if !errors.Is(ctx.Err(), context.Canceled) || !m.wizard.Cancelling || !m.busy || m.quitting {
				t.Fatal("cancel must stop the download and wait for cleanup")
			}
			if got := m.inlineInstallCard(m.navigationOptions(), m.width).Clock; got.Y != clock.Y || got.Label == "" {
				t.Fatalf("clock moved during cancellation: %+v to %+v", clock, got)
			}
			if m.targetVisible("setup.cancel") || !strings.Contains(ansi.Strip(m.View().Content), m.tr("wizard.cancelling_progress")) {
				t.Fatal("cancel did not replace the active control with cleanup feedback")
			}
			m, cmd := update(m, wizardMsg{id: m.id, kind: "install", err: context.Canceled})
			if exiting {
				expectQuit(t, cmd)
			} else if m.quitting || !m.wizard.InstallCancelled {
				t.Fatal("ordinary cancel should return to the install form")
			} else {
				checkInstallGlobalHints(t, &m, true)
			}
		})
	}
}

func TestInstallArrivalGeoDataKeepsCancelInPlace(t *testing.T) {
	for _, size := range [][2]int{{120, 16}, {120, 32}, {160, 45}, {239, 54}} {
		m := freshInstall(t, size[0], size[1])
		m.wizard.Plan = app.InstallPlan{Release: testRelease(), Operation: "install"}
		_ = m.runCoreInstall()
		defer m.cancel()
		progress := func(stage string) {
			p := download.Progress{Stage: stage, Detail: "geoip.metadb", Downloaded: 20, Total: 100}
			m, _ = update(m, nextProgressMsg{progressMsg: progressMsg{id: m.id, progress: p, transfers: m.wizard.Transfers.Observe(p, time.Now())}})
		}
		progress("verify")
		cancel := findTarget(t, m, "setup.cancel")
		progress("geodata")
		if m.arrival.phase != arrivalCard ||
			findTarget(t, m, "setup.cancel").Y != cancel.Y || !strings.Contains(m.screen, "ASN.mmdb") {
			t.Fatalf("GeoData displaced the controls or restored decoration at %v", size)
		}
	}
}

func TestInstallArrivalHandoff(t *testing.T) {
	for _, action := range []string{"import", "paste", "start", "done", "small"} {
		t.Run(action, func(t *testing.T) {
			m := freshInstall(t, 120, 32)
			m.wizard.Step, m.focus = core.Installing, "content"
			s := onboardingDefaultSnapshot()
			m, _ = update(m, wizardMsg{id: m.id, kind: "install", hasSnapshot: true, snapshot: s, result: app.InstallResult{InstalledVersion: s.Version}})
			if !m.dashboardOptions().installOnly || m.focus != "setup.start" || m.arrival.phase != arrivalCard {
				t.Fatal("the result revealed navigation prematurely")
			}
			switch action {
			case "small":
				m, _ = update(m, tea.WindowSizeMsg{Width: 65, Height: 15})
			case "import", "paste":
				m, _ = update(m, shiftTab())
			}
			if action == "done" || action == "small" {
				m, _ = update(m, special(tea.KeyEscape))
			} else {
				m, _ = update(m, special(tea.KeyEnter))
			}
			if action == "done" || action == "small" {
				if m.arrival.phase != arrivalOff {
					t.Fatal("already visible navigation slid in again")
				}
				return
			}
			if m.arrival.phase != arrivalOff || m.dashboardOptions().installOnly {
				t.Fatalf("navigation did not return immediately: %v", m.arrival)
			}
			if action == "start" {
				defer m.cancel()
				if !m.startingInstalledCore() {
					t.Fatal("start was not requested")
				}
			} else if m.page != "profiles" || !m.profilesUI.Editing || m.View().Cursor == nil {
				t.Fatal("did not immediately open the subscription input")
			}
			assertCanvas(t, m.View().Content, m.width, m.height)
			if action == "paste" {
				const path = "/tmp/onboarding.yaml"
				m, _ = update(m, tea.PasteMsg{Content: path})
				if m.profilesUI.URL.Value() != path || m.View().Cursor == nil {
					t.Fatal("paste or cursor lost during handoff")
				}
			}
			if m.arrival.phase != arrivalOff || !m.targetVisible("nav."+m.page) || m.arrivalScreen() != m.screen {
				t.Fatal("transition did not settle on the destination")
			}
		})
	}
}

func TestInstallArrivalLookupErrorAndRetryAreImmediate(t *testing.T) {
	m := newInstallTestModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32}, tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	m, _ = update(m, inlineVersionMsg{ctx: m.inlineVersionCtx, err: errors.New("offline")})
	if !m.targetVisible("setup.resolve") || m.targetVisible("setup.install") {
		t.Fatal("failed check did not expose retry in place")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.inlineVersionCtx == nil || m.wizard.InstallRequested {
		t.Fatal("retry did not start an independent check")
	}
	m.stopInlineVersionCheck()
}

func TestInstallArrivalBypass(t *testing.T) {
	for _, reason := range []string{"installed", "saved", "has-run", "profile", "small", "unsupported", "failure", "late"} {
		t.Run(reason, func(t *testing.T) {
			t.Setenv("NO_COLOR", "")
			b := &fakeBackend{}
			size := tea.WindowSizeMsg{Width: 120, Height: 32}
			color := tea.ColorProfileMsg{Profile: colorprofile.TrueColor}
			switch reason {
			case "installed":
				b.snapshot.Installed = true
			case "saved":
				b.snapshot.Profiles = []string{"saved"}
			case "has-run":
				b.snapshot.HasRun = true
			case "profile":
				color.Profile = colorprofile.ANSI
			case "small":
				size.Width = 40
			case "unsupported":
				b.snapshot.Service.State = "unsupported"
			case "failure":
				b.snapshotErr = errors.New("unreadable")
			}
			m := newTestModel(t.Context(), b, "en")
			m, _ = update(m, color)
			m, _ = update(m, size)
			if reason == "late" {
				m, _ = update(m, key("3"))
			}
			m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
			if m.arrival.phase != arrivalOff || m.dashboardOptions().installOnly {
				t.Fatalf("unexpected arrival state: %+v", m.arrival)
			}
			m.stopInlineVersionCheck()
		})
	}
}

// Even a short text-only viewport must expose the choices before the
// release check finishes. A blocked Enter must never queue a download.
func TestInstallArrivalShortAndLowColor(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	for _, lang := range []string{"zh-Hans", "en"} {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI, colorprofile.ASCII} {
			for _, width := range []int{38, 40, 46, 51, 60, 72, 80} {
				t.Run(fmt.Sprintf("%s/%v/%dx16", lang, profile, width), func(t *testing.T) {
					m := newTestModel(t.Context(), &fakeBackend{}, lang)
					m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 16}, tea.ColorProfileMsg{Profile: profile})
					m, cmd := update(m, m.snapshotCmd(m.id, m.opCtx, true)())
					before := ansi.Strip(m.View().Content)
					for _, key := range []string{"dashboard.setup.coreTitle", "dashboard.setup.sourceHelp", "dashboard.setup.manualStart", "dashboard.setup.checking", "wizard.download_install"} {
						if !strings.Contains(before, m.tr(key)) {
							t.Fatalf("clipped %s:\n%s", key, before)
						}
					}
					if m.targetVisible("setup.install") || !m.targetVisible("setup.version") || !m.targetVisible("setup.method") {
						t.Fatalf("incorrect targets during the initial check:\n%s", before)
					}
					x, y := installTextPosition(t, before, m.tr("wizard.download_install"))
					m, _ = update(m, special(tea.KeyEnter), tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
					m, _ = update(m, inlineOperationMsg(t, cmd))
					after := ansi.Strip(m.View().Content)
					if m.wizard.InstallRequested || m.busy || !m.targetVisible("setup.install") || !strings.Contains(after, "v1.19.33") {
						t.Fatalf("lookup completion did not leave a ready button:\n%s", after)
					}
					if x2, y2 := installTextPosition(t, after, m.tr("wizard.download_install")); y2 != y || x2 != x {
						t.Fatalf("lookup moved the install button from (%d,%d) to (%d,%d)", x, y, x2, y2)
					}
				})
			}
		}
	}
}
