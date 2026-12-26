package tui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func readyInstallGuide() Model {
	m := ready(&fakeBackend{})
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.width, m.height, m.focus = 80, 24, "setup.install"
	m.layout()
	return m
}

func TestInstallGuideResponsiveLayoutAndFallback(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		for _, size := range [][2]int{{48, 16}, {60, 20}, {80, 24}, {120, 18}, {120, 32}, {160, 45}} {
			t.Run(fmt.Sprintf("%s/%dx%d", lang, size[0], size[1]), func(t *testing.T) {
				m := readyInstallGuide()
				m.locale = i18n.New(lang)
				m.width, m.height = size[0], size[1]
				for _, p := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI, colorprofile.ASCII} {
					m.colorProfile = p
					m.layout()
					view := ansi.Strip(m.View().Content)
					if strings.Contains(view, "▀") ||
						strings.Contains(view, "(-.-)") {
						t.Fatalf("%v: installation retained decorative controls at %dx%d", p, size[0], size[1])
					}
					for _, id := range []string{"setup.version", "setup.method", "setup.install"} {
						click := findTarget(t, m, id)
						logical, ok := m.contentTarget(id)
						g := dashboardGeometry(m.navigationOptions())
						if !ok || logical.X+g.X != click.X || logical.Y+g.Y != click.Y || m.scroll != 0 {
							t.Fatalf("%v %s: keyboard and mouse disagree: %+v / %+v", p, id, logical, click)
						}
					}
				}
			})
		}
	}
}

func TestInstallGuideUsesTheViewportAfterResize(t *testing.T) {
	m := readyInstallGuide()
	for _, size := range [][2]int{{120, 32}, {239, 54}, {160, 45}, {240, 25}, {96, 56}, {136, 45}, {137, 37}, {137, 38}, {120, 32}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, hidden := range []bool{false, true} {
			m.keyHints.hidden = hidden
			m.layout()
			opts := m.navigationOptions()
			g := dashboardGeometry(opts)
			card := m.inlineInstallCard(opts, g.Width)
			if m.scroll != 0 {
				t.Fatalf("%v (hints hidden=%v): resize started an animation or hid controls", size, hidden)
			}
			// The sidebar consumes 25 columns including its margins. Hiding
			// the keyboard hints gives the body one more row at the boundary.
			wide := size[0] >= 137 && (size[1] >= 38 || size[1] == 37 && hidden)
			if card.Floating() != wide || strings.Contains(m.screen, m.tr("dashboard.setup.environment")) != wide {
				t.Fatalf("%v (hints hidden=%v): unexpected overview layout: %+v", size, hidden, card.Panel)
			}
			if wide {
				if !g.Sidebar || card.Panel.X != (g.Width-card.Panel.W)/2 || card.Panel.Y != (g.Height-card.Panel.H)/3 {
					t.Fatalf("%v: misplaced two-column panel %+v in %+v", size, card.Panel, g)
				}
			} else if width := card.Panel.W - 2*core.PanelInset(card.Panel.W); width > 120 || width < min(119, g.Width-4) {
				t.Fatalf("%v: controls span %d columns", size, width)
			}
			for _, id := range []string{"setup.version", "setup.method", "setup.install"} {
				hit := findTarget(t, m, id)
				key, ok := m.contentTarget(id)
				if !ok || hit.X != key.X+g.X || hit.Y != key.Y+g.Y || hit.Y < g.Y+card.Panel.Y {
					t.Fatalf("%v: misplaced %s target %+v, logical %+v", size, id, hit, key)
				}
			}
		}
	}
}

func TestInstallGuideSidebarKeepsActionsInForm(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		t.Run(lang, func(t *testing.T) {
			m := freshInstall(t, 177, 43)
			m.locale = i18n.New(lang)
			m.downloads.Saved = download.Config{Method: download.MethodAccelerated, Prefix: "https://mirror.example/"}
			m.downloads.Reset()
			m, _ = update(m, special(tea.KeyEscape), key("3"), key("1"))
			screen := ansi.Strip(m.screen)
			if !m.targetVisible("nav.overview") || strings.Count(screen, logo) != 1 {
				t.Fatalf("returning to overview lost the sidebar or repeated its wordmark:\n%s", screen)
			}
			left, _ := installTextPosition(t, screen, m.tr("dashboard.setup.coreTitle"))
			side, _ := installTextPosition(t, screen, m.tr("dashboard.setup.environment"))
			profileX, _ := installTextPosition(t, screen, m.tr("dashboard.setup.profilesTitle"))
			if side <= m.width/2 || side != profileX {
				t.Fatalf("misaligned overview guidance:\n%s", screen)
			}
			for _, id := range []string{"setup.version", "setup.method", "setup.prefix", "setup.install"} {
				hit := findTarget(t, m, id)
				if hit.X < left || hit.X+hit.W > side {
					t.Fatalf("%s escaped the form: %+v", id, hit)
				}
			}
			button := findTarget(t, m, "setup.install")
			if button.Y <= findTarget(t, m, "setup.prefix").Y {
				t.Fatal("the install button should follow the acceleration URL")
			}
			noteX, noteY := installTextPosition(t, screen, m.tr("dashboard.setup.manualStart"))
			if noteX != left || noteY != button.Y {
				t.Fatalf("startup note is not aligned with the install button:\n%s", screen)
			}
			m.snapshot.Profiles = []string{"default", "saved"}
			m.layout()
			screen = ansi.Strip(m.screen)
			if strings.Contains(screen, "✓ ") ||
				!strings.Contains(screen, m.tr("dashboard.setup.savedHint")) || strings.Contains(screen, m.tr("dashboard.setup.profilesTitle")) {
				t.Fatalf("saved profile did not replace import guidance:\n%s", screen)
			}
			m, _ = click(m, button)
			defer m.cancel()
			if !m.wizard.InstallRequested || m.job != "resolve" {
				t.Fatalf("clicking the visible action did not start resolution: %s", m.job)
			}
		})
	}
}

func TestInstallGuideControlsRespectEditorsAndNoColor(t *testing.T) {
	m := readyInstallGuide()
	m.width = 120
	m.layout()
	if strings.Contains(ansi.Strip(m.screen), "Z Pet cat") || !strings.Contains(m.contextHelp(), m.tr("dashboard.setup.installHint")) {
		t.Fatalf("unexpected setup hints: %s", m.contextHelp())
	}
	m.wizard.Specific, m.focus = true, "setup.version-input"
	m.wizard.Version.Focus()
	m.layout()
	if strings.Contains(m.contextHelp(), "Z Pet cat") {
		t.Fatal("input hints still suggest a cat gesture")
	}
	for _, k := range "lLsSzZ" {
		m, _ = update(m, key(string(k)))
	}
	if m.wizard.Version.Value() != "lLsSzZ" {
		t.Fatal("the scene intercepted editor text")
	}
	m.noColor = true
	m.layout()
	if strings.Contains(m.View().Content, "▀") {
		t.Fatal("NO_COLOR should suppress the scene even with an RGB terminal")
	}
}

func TestInstallGuideFollowsTransfer(t *testing.T) {
	m := readyInstallGuide()
	m, _ = update(m, key("Z"))
	m.wizard.Plan = app.InstallPlan{Release: testRelease(), Operation: "install"}
	_ = m.runCoreInstall()
	defer m.cancel()
	now := time.Now()
	progress := func(stage string) {
		t.Helper()
		p := download.Progress{Stage: stage, Total: 1024, Downloaded: 512, BytesPerSecond: 128}
		if stage == "geodata" {
			p.Detail = "geoip.metadb"
		}
		m, _ = update(m, nextProgressMsg{progressMsg: progressMsg{id: m.id, progress: p, transfers: m.wizard.Transfers.Observe(p, now)}})
	}
	progress("download")
	if strings.Contains(m.screen, "▀") {
		t.Fatal("unexpected artwork during download")
	}
	if !strings.Contains(ansi.Strip(m.screen), "Download speed") {
		t.Fatal("download is missing the speed chart")
	}
	m, _ = update(m, special(tea.KeyTab))
	assertFocus(t, m, "setup.cancel")
	for _, k := range []string{"d", "D"} {
		m, _ = update(m, key(k))
		assertFocus(t, m, "setup.cancel")
		if !strings.Contains(ansi.Strip(m.screen), "Download speed") || strings.Contains(m.screen, "geoip.metadb") {
			t.Fatal("an unbound key changed the download card")
		}
	}
	for _, tc := range []struct{ stage, title string }{
		{"download", "Downloading Mihomo"},
		{"extract", "Extracting and checking archive"},
		{"done", "Installing Mihomo"},
		{"verify", "Checking executable"},
		{"deploy", "Installing Mihomo"},
		{"geodata", "Downloading GeoData"},
	} {
		progress(tc.stage)
		view := ansi.Strip(m.screen)
		if !strings.Contains(view, tc.title) || strings.Contains(view, "First start") || strings.Contains(view, "Installation complete") {
			t.Fatalf("unexpected heading during %s:\n%s", tc.stage, view)
		}
	}
}

func TestInstallGuideSeparatesGeoDataTracksWithoutMovingActions(t *testing.T) {
	strip := regexp.MustCompile("[━─]+")
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		for _, size := range [][2]int{{50, 20}, {60, 20}, {80, 24}, {120, 18}, {120, 28}, {120, 32}, {160, 45}, {239, 54}} {
			t.Run(fmt.Sprintf("%s/%dx%d", lang, size[0], size[1]), func(t *testing.T) {
				m := readyInstallGuide()
				m.locale = i18n.New(lang)
				m.width, m.height = size[0], size[1]
				m.switchGlyphs = switchGlyphs{left: true, right: true}
				m.wizard.Plan = app.InstallPlan{Release: testRelease(), Operation: "install"}
				_ = m.runCoreInstall()
				defer m.cancel()
				send := func(p download.Progress) {
					m, _ = update(m, nextProgressMsg{progressMsg: progressMsg{id: m.id, progress: p, transfers: m.wizard.Transfers.Observe(p, time.Now())}})
				}
				send(download.Progress{Stage: "download", Total: 100, Downloaded: 50})
				opts := m.navigationOptions()
				initial := m.inlineInstallCard(opts, dashboardGeometry(opts).Width)
				checkCard := func(stage string) {
					t.Helper()
					opts := m.navigationOptions()
					card := m.inlineInstallCard(opts, dashboardGeometry(opts).Width)
					if card.Panel != initial.Panel || stage != "installed" && card.Clock.Y != initial.Clock.Y || strings.Contains(m.screen, "▀") {
						t.Fatalf("%s moved the panel or clock or restored a decoration at %v:\n%s", stage, size, ansi.Strip(m.screen))
					}
				}
				send(download.Progress{Stage: "verify"})
				checkCard("verify")
				report := func(status download.FileStatus) int {
					t.Helper()
					send(download.Progress{Stage: "geodata", Detail: "geoip.metadb", Total: 100, Downloaded: 50, BytesPerSecond: 128, FileStatus: status})
					checkCard("GeoData")
					view := ansi.Strip(m.screen)
					downloaded := 0
					if status == download.FileStaged {
						downloaded++
					}
					if !strings.Contains(view, m.tr("dashboard.setup.geoDownloaded", downloaded, 4)) ||
						!strings.Contains(view, m.tr("dashboard.setup.geoDownload")) || !strings.Contains(view, m.tr("dashboard.sidebar.installed")) {
						t.Fatalf("missing installation status or GeoData count\n%s", view)
					}
					_, first := installTextPosition(t, view, "geoip.metadb")
					_, last := installTextPosition(t, view, "ASN.mmdb")
					lines := strings.Split(view, "\n")
					bars := strip.FindAllString(strings.Join(lines[first:last+1], "\n"), -1)
					span := 3
					if initial.Floating() && size[0] >= 112 {
						span = 6
					}
					if !m.targetVisible("setup.cancel") || len(bars) != 4 || last-first != span {
						t.Fatalf("expected four evenly spaced file rows and a cancel button\n%s", view)
					}
					if status == "" && !strings.Contains(lines[first], "/s") {
						t.Fatalf("missing file rate: %s", lines[first])
					}
					for _, bar := range bars[1:] {
						if ansi.StringWidth(bar) != ansi.StringWidth(bars[0]) {
							t.Fatalf("unequal track widths: %q", bars)
						}
					}
					return ansi.StringWidth(bars[0])
				}
				width := report("")
				cancel := findTarget(t, m, "setup.cancel")
				if report(download.FileStaged) != width || findTarget(t, m, "setup.cancel") != cancel {
					t.Fatal("staging changed the width or moved an action")
				}
				m.wizard.Transfers.Stopped = time.Now()
				m.layout()
				checkCard("status refresh")
				m, _ = update(m, wizardMsg{id: m.id, kind: "install", hasSnapshot: true, snapshot: onboardingDefaultSnapshot(),
					result: app.InstallResult{InstalledVersion: "v1.19.33", GeoData: &app.GeoPreparation{Prepared: app.DefaultGeoFiles()}}})
				checkCard("installed")
			})
		}
	}
}

func TestInstallImportUsesOrdinaryProfilesPage(t *testing.T) {
	for _, saved := range []bool{false, true} {
		m := readyInstallGuide()
		m.snapshot = onboardingDefaultSnapshot()
		m.snapshot.Profiles = []string{"default"}
		if saved {
			m.snapshot.Profiles = append(m.snapshot.Profiles, "saved")
		}
		m.wizard.Inline = false
		m.completedInstall = &core.Model{Step: core.Result}
		m.focus = "setup.import"
		m.layout()
		m, _ = update(m, special(tea.KeyEnter))
		if m.page != "profiles" || m.focus != "profiles.url" || !m.inputVisible("profiles.url") {
			t.Fatalf("unexpected import page, saved=%v:\n%s", saved, ansi.Strip(m.screen))
		}
		if saved {
			continue
		}
		m, _ = update(m, tea.WindowSizeMsg{Width: 239, Height: 54})
		input := findTarget(t, m, "profiles.url")
		view := ansi.Strip(m.screen)
		cursor := m.View().Cursor
		if strings.Contains(view, "▀") || !strings.Contains(view, m.tr("empty.profiles.none")) ||
			cursor == nil ||
			cursor.Position.X != input.X+2 || cursor.Position.Y != input.Y+1 {
			t.Fatalf("misplaced first import guidance or cursor:\n%s", view)
		}
		for _, letter := range "lLsSzZ" {
			m, _ = update(m, key(string(letter)))
		}
		if m.profilesUI.URL.Value() != "lLsSzZ" {
			t.Fatal("scene intercepted a subscription URL")
		}
		m.snapshot.Profiles = append(m.snapshot.Profiles, "first")
		m.snapshot.ProfileDetails = profileFixtures("first")
		m.layout()
		if findTarget(t, m, "profiles.url") != input || !m.targetVisible("profile.0") {
			t.Fatalf("handoff obscured a profile control:\n%s", ansi.Strip(m.screen))
		}
		m.navigate("overview")
		m.navigate("profiles")
		m.layout()
		if findTarget(t, m, "profiles.url") != input {
			t.Fatal("subscription input moved after leaving the page")
		}
	}
}
