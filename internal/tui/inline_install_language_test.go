package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func TestInstallLanguageDuringLookup(t *testing.T) {
	for _, returning := range []bool{false, true} {
		t.Run(fmt.Sprint("returning=", returning), func(t *testing.T) {
			t.Setenv("NO_COLOR", "")
			t.Setenv("LC_ALL", "C")
			b := &fakeBackend{prefs: prefs.Values{GuideDismissed: returning, HideKeyHints: true}}
			m := newTestModel(t.Context(), b)
			m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
			m, _ = update(m, tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
			m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
			lookup := m.inlineVersionCtx
			if lookup == nil || m.arrival.phase != arrivalCard {
				t.Fatal("expected a pending version check and a stationary card")
			}
			m, cmd := update(m, key("l"))
			if m.arrival.phase != arrivalCard || m.job != "language" || m.locale.Language() != i18n.English {
				t.Fatal("L should immediately start saving the preference")
			}
			id := m.id
			m, _ = update(m, key("l"), special(tea.KeyEnter))
			if m.id != id || m.wizard.InstallRequested || m.inlineVersionCtx != lookup || lookup.Err() != nil {
				t.Fatal("input during a save started work or canceled the lookup")
			}
			release := inlineVersionMsg{ctx: lookup, check: app.CoreUpdateCheck{LatestVersion: "v1.19.33"}}
			if returning {
				m, _ = update(m, release)
			}
			m, _ = update(m, languageSaveResult(t, cmd))
			if !returning {
				if m.inlineVersionCtx != lookup || !strings.Contains(m.screen, m.tr("dashboard.setup.checking")) {
					t.Fatal("language switch restarted or hid the pending version check")
				}
				m, _ = update(m, release)
			}
			if b.prefs.Language != i18n.Chinese || m.busy || m.focus != "setup.install" || m.wizard.InstallRequested ||
				m.arrival.phase != arrivalCard || m.targetVisible("nav.overview") || !m.targetVisible("setup.install") ||
				!strings.Contains(m.screen, "下载并安装") || !strings.Contains(m.screen, "v1.19.33") {
				t.Fatalf("language and release did not settle independently\n%s", ansi.Strip(m.screen))
			}
			checkInstallLanguageFooter(t, m, "")
			if got := newTestModel(t.Context(), b).locale.Language(); got != i18n.Chinese {
				t.Fatalf("restart used %s", got)
			}
		})
	}
}

func TestInstallLanguageAfterLookupFailure(t *testing.T) {
	m := newInstallTestModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 45})
	m, _ = update(m, tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	m, _ = update(m, inlineVersionMsg{ctx: m.inlineVersionCtx, err: errors.New("offline")})
	checkRetry := func(destination string) {
		t.Helper()
		checkInstallLanguageFooter(t, m, destination)
		retry := findTarget(t, m, "setup.resolve")
		panel := m.inlineInstallCard(m.navigationOptions(), m.width).Panel
		if dashboardGeometry(m.dashboardOptions()).Y != 0 ||
			retry.Y+retry.H != panel.Y+panel.H-2 || m.focus != retry.ID || m.inlineVersionCtx != nil {
			t.Fatal("the retry form should keep its focus and the visible form until an explicit retry")
		}
	}
	checkRetry(i18n.ChineseName)
	m, cmd := update(m, tea.KeyPressMsg{Code: 'l', Mod: tea.ModShift})
	m, _ = update(m, languageSaveResult(t, cmd))
	checkRetry(i18n.EnglishName)
}

func checkInstallLanguageFooter(t *testing.T, m Model, destination string) {
	t.Helper()
	plain := ansi.Strip(m.screen)
	if destination == "" {
		if m.targetVisible(frame.InstallLanguageID) || strings.Contains(plain, "F2") ||
			strings.Contains(plain, i18n.EnglishName) || strings.Contains(plain, i18n.ChineseName) {
			t.Fatalf("hidden hint leaked into the page\n%s", plain)
		}
		return
	}
	target := findTarget(t, m, frame.InstallLanguageID)
	rows := strings.Split(plain, "\n")
	label := "L " + destination
	if m.inlineInputActive() {
		if strings.Contains(plain, label) {
			t.Fatal("the editor should not advertise its text as a shortcut")
		}
		label = destination
	}
	rest := strings.Replace(plain, label, "", 1)
	if target.Y != m.height-1 || target.H != 1 || ansi.Cut(rows[target.Y], target.X, target.X+target.W) != label ||
		strings.Contains(rest, "F2") || strings.Contains(rest, i18n.EnglishName) || strings.Contains(rest, i18n.ChineseName) ||
		hasAction(m.focusTargets(), frame.InstallLanguageID) {
		t.Fatalf("expected a single clickable %q in the footer outside the form's Tab order, got %+v\n%s", label, target, plain)
	}
}

func TestInstallLanguagePointerAndKeyboard(t *testing.T) {
	for _, size := range [][2]int{{46, 19}, {53, 20}, {54, 20}, {60, 20}, {80, 24}, {120, 32}, {239, 54}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m := freshInstall(t, size[0], size[1])
			checkInstallLanguageFooter(t, m, i18n.ChineseName)
			button := findTarget(t, m, frame.InstallLanguageID)
			panel := m.inlineInstallCard(m.navigationOptions(), m.width).Panel
			action := findTarget(t, m, "setup.install")
			m, cmd := click(m, button)
			if m.targetVisible(frame.InstallLanguageID) {
				t.Fatal("another language change is possible during a save")
			}
			m, _ = update(m, languageSaveResult(t, cmd))
			checkInstallLanguageFooter(t, m, i18n.EnglishName)
			if !strings.Contains(ansi.Strip(m.screen), "下载并安装") || m.focus != "setup.install" || m.wizard.InstallRequested || m.busy {
				t.Fatalf("click failed to change the launch language in place\n%s", ansi.Strip(m.screen))
			}
			if button.X != findTarget(t, m, frame.InstallLanguageID).X || panel != m.inlineInstallCard(m.navigationOptions(), m.width).Panel || action != findTarget(t, m, "setup.install") {
				t.Fatal("switching languages moved the controls or the panel")
			}
			m, _ = update(m, tea.KeyPressMsg{Code: 'l', IsRepeat: true})
			if m.busy {
				t.Fatal("holding L started a second save")
			}
			m, cmd = update(m, key("L"))
			m, _ = update(m, languageSaveResult(t, cmd))
			if m.locale.Language() != i18n.English || m.focus != "setup.install" || button != findTarget(t, m, frame.InstallLanguageID) {
				t.Fatal("L did not restore English at the original position")
			}
		})
	}
}

func TestInstallLanguageHiddenFooter(t *testing.T) {
	m := freshInstall(t, 120, 32)
	checkInstallLanguageFooter(t, m, i18n.ChineseName)
	m, cmd := update(m, ctrlT())
	m = finishKeyHintsSave(t, m, cmd)
	checkInstallLanguageFooter(t, m, "")
	m, _ = update(m, tea.WindowSizeMsg{Width: 46, Height: 19})
	checkInstallLanguageFooter(t, m, "")
	m, cmd = update(m, key("l"))
	m, _ = update(m, languageSaveResult(t, cmd))
	if !m.keyHints.hidden || m.locale.Language() != i18n.Chinese || m.wizard.InstallRequested || m.focus != "setup.install" {
		t.Fatal("L should still work with a hidden footer and preserve focus")
	}
	checkInstallLanguageFooter(t, m, "")
	m, cmd = update(m, ctrlT())
	m = finishKeyHintsSave(t, m, cmd)
	checkInstallLanguageFooter(t, m, i18n.EnglishName)
}

func TestInstallLanguageFooterOnlyShowsAvailableShortcuts(t *testing.T) {
	m := freshInstall(t, 80, 24)
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		m.locale = i18n.New(lang)
		m.layout()
		_, destination := m.alternateLanguage()
		for _, press := range []string{"s", "S", "z", "Z"} {
			m, _ = update(m, key(press))
			checkInstallLanguageFooter(t, m, destination)
			rows := strings.Split(ansi.Strip(m.screen), "\n")
			last := rows[m.height-1]
			if m.busy || m.locale.Language() != lang ||
				strings.Contains(last, "S ") || strings.Contains(last, "Z ") || m.focus != "setup.install" {
				t.Fatalf("retired scene controls still active: %s", last)
			}
		}
	}
}

func TestInstallLanguageYieldsToNavigation(t *testing.T) {
	m := freshInstall(t, 120, 32)
	m, _ = update(m, special(tea.KeyF2))
	if m.busy || m.focus != "setup.install" {
		t.Fatal("the retired function key is still bound")
	}
	m, _ = update(m, special(tea.KeyEscape))
	assertFocus(t, m, "nav.overview")
	checkInstallLanguageFooter(t, m, "")
	m, _ = update(m, key("l"))
	if m.busy || !m.inlineInstallFocused() || m.locale.Language() != i18n.English {
		t.Fatal("l must enter the form without switching language or sky")
	}
	checkInstallLanguageFooter(t, m, i18n.ChineseName)
}

func TestInstallLanguageFooterYieldsToMenu(t *testing.T) {
	m := freshInstall(t, 80, 24)
	hit := findTarget(t, m, frame.InstallLanguageID)
	m, _ = update(m, tea.MouseMotionMsg{X: hit.X, Y: hit.Y})
	if m.hover != frame.InstallLanguageID || m.focus != "setup.install" {
		t.Fatal("hovering the footer should highlight L without focusing it")
	}
	checkInstallLanguageFooter(t, m, i18n.ChineseName)
	m, _ = clickTarget(t, m, "setup.method")
	if !m.menu.IsOpen() {
		t.Fatal("expected an open method menu")
	}
	checkInstallLanguageFooter(t, m, "")
	m, _ = update(m, key("l"))
	if m.busy || !m.menu.IsOpen() {
		t.Fatal("L escaped the open selection menu")
	}
	m, _ = update(m, special(tea.KeyEscape))
	checkInstallLanguageFooter(t, m, i18n.ChineseName)
}

func TestInstallLanguageKeepsLocalEditor(t *testing.T) {
	m := freshInstall(t, 68, 20)
	m.beginInlineInstall(true, false)
	const path = "/tmp/mihomo"
	m.wizard.Local.SetValue(path)
	m.wizard.Local.SetCursor(5)
	m.layout()
	button := findTarget(t, m, frame.InstallLanguageID)
	field := findTarget(t, m, "setup.local")
	checkEditor := func(language string) {
		t.Helper()
		if m.locale.Language() != language || m.focus != "setup.local" || !m.wizard.Local.Focused() ||
			m.wizard.Local.Value() != path || m.wizard.Local.Position() != 5 ||
			button.X != findTarget(t, m, frame.InstallLanguageID).X || field != findTarget(t, m, "setup.local") {
			t.Fatalf("language change disturbed the local file editor\n%s", ansi.Strip(m.screen))
		}
	}
	checkInstallLanguageFooter(t, m, i18n.ChineseName)
	m, cmd := click(m, button)
	m, _ = update(m, languageSaveResult(t, cmd))
	checkInstallLanguageFooter(t, m, i18n.EnglishName)
	checkEditor(i18n.Chinese)
	m, cmd = clickTarget(t, m, frame.InstallLanguageID)
	m, _ = update(m, languageSaveResult(t, cmd))
	checkEditor(i18n.English)
	const letters = "lLsSzZ"
	for _, r := range letters {
		m, _ = update(m, key(string(r)))
	}
	if m.wizard.Local.Value() != "/tmp/"+letters+"mihomo" || m.busy {
		t.Fatal("shortcut letters must edit the path")
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 32, Height: 12})
	m, _ = update(m, key("l"))
	if m.busy || m.locale.Language() != i18n.English {
		t.Fatal("shrinking an editor temporarily enabled language switching")
	}
}

func TestInstallLanguageFailureKeepsDraft(t *testing.T) {
	b := &fakeBackend{saveLanguage: func(context.Context, string) error { return errors.New("disk full") }}
	m := ready(b)
	m.noColor, m.width, m.height = true, 80, 24
	m.wizard.Specific, m.focus = true, "setup.version-input"
	m.wizard.Version.SetValue("v1.19.32")
	m.wizard.Version.Focus()
	m.layout()
	m, cmd := clickTarget(t, m, frame.InstallLanguageID)
	m, _ = update(m, languageSaveResult(t, cmd))
	checkInstallLanguageFooter(t, m, i18n.ChineseName)
	if !strings.Contains(m.failure, "disk full") || m.languageOverride != i18n.English || m.locale.Language() != i18n.English ||
		m.focus != "setup.version-input" || m.wizard.Version.Value() != "v1.19.32" || !m.wizard.Version.Focused() {
		t.Fatalf("failed preference save changed the editor or the language\n%s", ansi.Strip(m.screen))
	}
}

func TestInstallLanguageOnlyBeforeFirstInstall(t *testing.T) {
	m := readyInstallGuide()
	for _, step := range []core.Step{core.Installing, core.Result, core.Confirm, core.Source} {
		m.wizard.Step, m.snapshot.HasRun = step, step == core.Source
		m.layout()
		id := m.id
		m, _ = update(m, key("l"))
		checkInstallLanguageFooter(t, m, "")
		if m.id != id {
			t.Fatalf("language shortcut leaked into %s", step)
		}
	}
}
