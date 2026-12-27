package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/panels/downloads"
)

func TestCachedReleaseRemainsAvailableForIndependentFileTest(t *testing.T) {
	for _, changedSelection := range []bool{false, true} {
		t.Run(fmt.Sprint(changedSelection), func(t *testing.T) {
			calls, files := 0, 0
			b := &fakeBackend{resolve: func(context.Context, string, download.Config) (release.Info, error) {
				calls++
				if calls == 1 {
					return testRelease(), nil
				}
				return release.Info{}, errors.New("metadata unavailable")
			}, testFile: func(_ context.Context, r release.Info, _ download.Config) error {
				files++
				if r.Asset != testRelease().Asset {
					t.Fatal("wrong cached file")
				}
				return nil
			}}
			m := ready(b)
			m.openWizard(false)
			m.wizard.Step = core.Source
			m.abortLookup()
			m.wizard.Specific = true
			m.wizard.Version.SetValue("v1.19.33")
			m, cmd := update(m, actionCmd(t, m.resolveVersion())())
			if m.wizard.CachedRelease.Asset == "" {
				t.Fatal("successful metadata did not preserve a cache")
			}
			if changedSelection {
				m.wizard.Specific = true
				m.wizard.Version.SetValue("v1.20.0")
			}
			m, cmd = update(m, actionCmd(t, m.resolveVersion())())
			if m.wizard.Release.Asset != "" || m.wizard.Problem == "" {
				t.Fatal("lookup did not fail as expected")
			}
			m.openDownloads()
			m, cmd = activateWizard(m, "test")
			commands := commandBatch(t, cmd)
			if changedSelection {
				if len(commands) != 2 || m.downloads.File.Status != "Not applicable" {
					t.Fatal("a different selection reused the old asset")
				}
				m.cancel()
				return
			}
			if len(commands) != 3 || m.downloads.File.Status != "Testing" {
				t.Fatal("same-selection metadata failure hid independent file test")
			}
			m, _ = update(m, commands[0]())
			m, _ = update(m, commands[2]())
			if files != 1 || m.downloads.Version.Status != "Failed" || m.downloads.File.Status != "Passed" || m.busy {
				t.Fatal("cached file result was coupled to metadata failure")
			}
		})
	}
}

func TestNetworkTestPinsSharedStableVersionAndSelectedNetwork(t *testing.T) {
	cfg := download.Config{Method: "environment"}
	var calls []string
	b := &fakeBackend{
		checkUpdate: func(ctx context.Context, channel mihomo.Channel, used download.Config) (app.CoreUpdateCheck, error) {
			calls = append(calls, "check")
			if channel != mihomo.ChannelStable || used != cfg {
				t.Fatal("network test did not reuse the stable checker and selected download method")
			}
			return app.CoreUpdateCheck{LatestVersion: testRelease().Version, Channel: channel}, ctx.Err()
		},
		resolve: func(ctx context.Context, selection string, used download.Config) (release.Info, error) {
			calls = append(calls, "resolve")
			if selection != testRelease().Version || used != cfg {
				t.Fatal("network test did not pin the checked version before resolving its package")
			}
			return testRelease(), ctx.Err()
		},
		testFile: func(ctx context.Context, release release.Info, used download.Config) error {
			calls = append(calls, "file")
			if release != testRelease() || used != cfg {
				t.Fatal("package test changed the resolved release or selected download method")
			}
			return ctx.Err()
		},
	}
	m := ready(b)
	m.openDownloads()
	m.downloads.Draft = cfg
	commands := commandBatch(t, m.probeDownloads())
	m, probe := update(m, commands[0]())
	if probe == nil || strings.Join(calls, ",") != "check,resolve" || m.downloads.Version.Status != downloads.Passed {
		t.Fatal("version test did not prepare the pinned package connection test")
	}
	m, _ = update(m, probe())
	if m.busy || m.downloads.File.Status != downloads.Passed || strings.Join(calls, ",") != "check,resolve,file" {
		t.Fatal("network test did not complete both checks through the shared release flow")
	}
}

func TestChangedReleaseIdentityReprobesFileAndIgnoresOldResult(t *testing.T) {
	for _, sample := range []struct {
		name   string
		change func(*release.Info)
	}{
		{"version", func(r *release.Info) { r.Version = "v1.20.0" }},
		{"asset", func(r *release.Info) { r.Asset = "mihomo-linux-amd64-v1-v1.19.33.gz" }},
		{"url", func(r *release.Info) { r.URL += "?download=1" }},
		{"platform", func(r *release.Info) { r.Platform = "linux/amd64" }},
		{"size", func(r *release.Info) { r.Size++ }},
	} {
		for _, oldFirst := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/oldFirst=%v", sample.name, oldFirst), func(t *testing.T) {
				old := testRelease()
				current := old
				sample.change(&current)
				var probes []release.Info
				b := &fakeBackend{resolve: func(context.Context, string, download.Config) (release.Info, error) { return current, nil }, testFile: func(_ context.Context, r release.Info, _ download.Config) error {
					probes = append(probes, r)
					if r == old {
						return errors.New("old file unavailable")
					}
					return nil
				}}
				m := ready(b)
				m.wizard.Release = old
				m.openDownloads()
				m, cmd := activateWizard(m, "test")
				commands := commandBatch(t, cmd)
				m, reprobe := update(m, commands[0]())
				if reprobe == nil || m.downloads.Release != current || m.downloads.File.Status != "Testing" {
					t.Fatal("changed release identity did not replace the file under test")
				}
				if oldFirst {
					m, _ = update(m, commands[2]())
					if m.downloads.File.Status != "Testing" || !m.busy {
						t.Fatal("old result completed the new file test")
					}
					m, _ = update(m, reprobe())
				} else {
					m, _ = update(m, reprobe())
					if m.downloads.File.Status != "Passed" || !m.busy {
						t.Fatal("new result should still await old request cleanup")
					}
					m, _ = update(m, commands[2]())
				}
				if m.busy || m.downloads.File.Status != "Passed" || !strings.Contains(m.downloads.File.Detail, current.Asset) || strings.Contains(m.downloads.File.Detail, "old file unavailable") || len(probes) != 2 {
					t.Fatal("late old-release status overwrote the actual file under test")
				}
			})
		}
	}
}

func TestNetworkSaveLocksDraftAgainstKeyboardPasteAndMouse(t *testing.T) {
	m := ready(&fakeBackend{})
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m.openDownloads()
	m.downloads.Draft = download.Config{Method: "accelerated", Prefix: "https://accelerator.example.invalid/"}
	m.downloads.Prefix.SetValue(m.downloads.Draft.Prefix)
	m.wizard.Focus = "method-accelerated"
	m.wizard.Reveal = true
	m.layout()
	methodTarget := findTarget(t, m, "method-direct")
	before := m.downloads.Draft
	prefix := m.downloads.Prefix.Value()
	ctx := m.newJob("save-network")
	id := m.id
	m.wizard.Focus = "prefix"
	m, _ = update(m, key("q123"), paste("https://different.example.invalid/"))
	for _, control := range []string{"method-accelerated", "method-proxy"} {
		m.wizard.Focus = control
		m, _ = update(m, special(tea.KeyRight), special(tea.KeyEnter))
	}
	m.wizard.Focus = "method-accelerated"
	m.wizard.Reveal = true
	m.layout()
	if hasAction(m.targets, "method-accelerated") || hasAction(m.targets, "method-proxy") {
		t.Fatal("preference save retained a clickable draft choice")
	}
	m, _ = click(m, methodTarget)
	if m.downloads.Draft != before || m.downloads.Prefix.Value() != prefix || m.id != id || !m.busy || ctx.Err() != nil {
		t.Fatal("input modified or canceled an in-flight preference save")
	}
	m.cancel()
}

func TestWrappedPageBodyTargetsMatchTheirPaintedRows(t *testing.T) {
	for _, width := range []int{18, 25, 40} {
		m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true, Groups: []controller.Group{{Name: "alpha", Type: "Selector", Now: "DIRECT", All: []string{"DIRECT"}}}}})
		m.snapshot.Service.Active = true
		m.page = "proxies"
		body, hits := m.pageBody(width)
		lines := strings.Split(body, "\n")
		headerRow := -1
		for _, r := range hits {
			if r.ID == "group.0" {
				if headerRow < 0 {
					headerRow = r.Y
				}
				if r.Y < headerRow || r.Y+r.H > headerRow+2 || r.Y+r.H > len(lines) {
					t.Fatalf("group target row wrong at %d columns: %+v", width, r)
				}
			}
		}
		if headerRow < 0 || headerRow+1 >= len(lines) || !strings.Contains(ansi.Strip(lines[headerRow]), "alpha") ||
			strings.Contains(ansi.Strip(lines[headerRow]), "DIR") || !strings.Contains(ansi.Strip(lines[headerRow+1]), "DIR") ||
			!strings.HasPrefix(strings.TrimSpace(ansi.Strip(lines[headerRow+1])), "Selector ") {
			t.Fatalf("group targets do not align with the name and route at %d columns: %q", width, body)
		}
		m.page = "profiles"
		m.snapshot.Profiles = []string{"work"}
		m.snapshot.UnvalidatedProfiles = []string{"work"}
		m.snapshot.ProfileDetails = []app.ProfileInfo{{ID: "default", Name: "default"}, {ID: "work", Name: "work"}}
		body, hits = m.pageBody(width)
		lines = strings.Split(body, "\n")
		for _, r := range hits {
			if r.ID == "profile.0" && (r.H != m.profileView().Grid(width).CardHeight || r.Y+r.H > len(lines) || !strings.Contains(ansi.Strip(lines[r.Anchor().Y]), "work")) {
				t.Fatalf("wrapped import explanation shifted profile target: %+v", r)
			}
		}
	}
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true, Profiles: []string{"work"}, UnvalidatedProfiles: []string{"work"},
		ProfileDetails: []app.ProfileInfo{{ID: "default", Name: "default", Validated: true}, {ID: "work", Name: "work"}}}})
	m.page = "profiles"
	body, _ := m.pageBody(100)
	if !strings.Contains(ansi.Strip(body), "work") || !strings.Contains(ansi.Strip(body), m.tr("profiles.validation_pending")) {
		t.Fatal("preimported profile lost its validation status after installation")
	}
}

func TestResizeKeepsFocusedWizardBodyControlVisible(t *testing.T) {
	m := ready(&fakeBackend{})
	m.openDownloads()
	m.downloads.Draft.Method = download.MethodAccelerated
	m.wizard.Focus = "url-preview"
	m.wizard.Reveal = true
	m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 45})
	for _, size := range [][2]int{{120, 32}, {80, 24}, {60, 20}, {120, 18}, {100, 28}, {120, 32}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if m.wizard.Focus != "url-preview" {
			t.Fatal("resize changed focus")
		}
		target := findTarget(t, m, "url-preview")
		line := strings.Split(m.View().Content, "\n")[target.Y]
		if !strings.Contains(ansi.Strip(ansi.Cut(line, target.X, target.X+target.W)), "URL") {
			t.Fatalf("focused target not actually visible at %v", size)
		}
	}
}

func TestInstallResultCarriesFinalProgressBeforeErrorClassification(t *testing.T) {
	b := &fakeBackend{install: func(_ context.Context, _ app.InstallPlan, _ download.Config, report func(download.Progress)) (app.InstallResult, error) {
		for i := 0; i < 80; i++ {
			report(download.Progress{Stage: "download", Downloaded: int64(i)})
		}
		report(download.Progress{Stage: "extract", Detail: "final verification"})
		return app.InstallResult{}, errors.New("gzip integrity check failed")
	}}
	m := confirmModel(t, b)
	m, cmd := activateWizard(m, "install")
	id := m.id
	// Deliberately run only the result command: queued progress events can be
	// delivered later or dropped by the bounded progress channel.
	result := actionCmd(t, cmd)()
	m, _ = update(m, result)
	if m.wizard.FailedStage != "extract" || m.wizard.Progress.Stage != "extract" || m.wizard.Step != core.Result {
		t.Fatal("result classified failure using stale deploy/download progress")
	}
	m, _ = update(m, nextProgressMsg{progressMsg: progressMsg{id: id, progress: download.Progress{Stage: "download"}}})
	if m.wizard.Progress.Stage != "extract" || m.wizard.FailedStage != "extract" {
		t.Fatal("late progress overwrote final result stage")
	}
}

func TestV2ViewFlagsPasteMouseAndKeyboardReleaseSemantics(t *testing.T) {
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}})
	view := m.View()
	if !view.AltScreen || view.MouseMode != tea.MouseModeAllMotion || view.DisableBracketedPasteMode || ansi.Strip(view.Content) != ansi.Strip(m.screen) {
		t.Fatal("v2 View did not request terminal capabilities")
	}
	m, _ = update(m, paste("q"))
	if m.quitting || m.page != "overview" {
		t.Fatal("dashboard paste acted as a shortcut")
	}
	m, _ = update(m, tea.KeyReleaseMsg{Code: 'i', Text: "i"})
	if m.wizard.Open {
		t.Fatal("key release activated a shortcut")
	}
	m.openManagementWizard(false)
	m.wizard.Step = core.Source
	m.wizard.Specific = true
	m.wizard.Focus = "version-input"
	m.layout()
	m, _ = update(m, paste("q1234"))
	if m.wizard.Version.Value() != "q1234" || m.quitting || m.page != "overview" || m.wizard.Step != core.Source {
		t.Fatal("bracketed paste escaped wizard input")
	}
	m.wizard.Open = false
	m.layout()
	m, _ = update(m, key("a"), paste("q1234"))
	if m.input.Value() != "q1234" || m.quitting || m.page != "overview" {
		t.Fatal("bracketed paste escaped import input")
	}
	m.form = ""
	m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 45})
	target := findTarget(t, m, "nav.settings")
	m, _ = update(m, tea.MouseMotionMsg{X: target.X, Y: target.Y, Button: tea.MouseNone})
	if m.hover != "nav.settings" || m.page != "overview" {
		t.Fatal("motion should hover without activating")
	}
	m, _ = update(m, tea.MouseReleaseMsg{X: target.X, Y: target.Y, Button: tea.MouseLeft})
	if m.page != "overview" {
		t.Fatal("mouse release activated navigation")
	}
	m, _ = click(m, target)
	if m.page != "settings" {
		t.Fatal("v2 click failed to navigate")
	}
	m.focus = "network"
	m, _ = update(m, key(" "))
	if !m.downloads.Open {
		t.Fatal("v2 space key failed to activate focused control")
	}
}

func TestNewWizardClearsPreviousFailureAndNetworkPreviewIsActual(t *testing.T) {
	m := ready(&fakeBackend{})
	m.wizard.Problem = "old failure"
	m.wizard.FailedKind = "install"
	m.wizard.FailedStage = "Downloading"
	m.openManagementWizard(false)
	if m.wizard.Problem != "" || m.wizard.FailedKind != "" || m.wizard.FailedStage != "" {
		t.Fatal("new flow retained previous retry state")
	}
	m.wizard.Release = testRelease()
	m.openDownloads()
	m.downloads.Draft = download.Config{Method: "accelerated", Prefix: "https://accelerator.example.invalid/"}
	m.downloads.PreviewURL = true
	doc, _, _ := m.wizardDocument(300)
	preview := ansi.Strip(strings.Join(doc.Lines, "\n"))
	actual := "https://accelerator.example.invalid/" + testRelease().URL
	if !strings.Contains(preview, actual) {
		t.Fatal("preview did not show exact nested official release URL")
	}
	m.wizard.Release = release.Info{}
	doc, _, _ = m.wizardDocument(300)
	preview = ansi.Strip(strings.Join(doc.Lines, "\n"))
	if !strings.Contains(preview, "https://github.com/Hoxiee/rain-core/releases/latest/download/checksums.txt") || strings.Contains(preview, testRelease().Asset) {
		t.Fatal("unresolved preview did not use the real version query URL")
	}
}

func TestOverviewFollowsGroupOrderAndSelection(t *testing.T) {
	snapshot := app.Snapshot{Installed: true, Mode: app.ModeStatus{Desired: "rule", Actual: "rule", Running: true}, Groups: []controller.Group{
		{Name: "GLOBAL", Type: "Selector", Now: "global-node"},
		{Name: "Media", Type: "Selector", Now: "media-node"},
		{Name: "PROXY", Type: "Selector", Now: "proxy-node"},
		{Name: "Work", Type: "Selector", Now: "work-node"},
	}}
	snapshot.Service.Active = true
	for _, tc := range []struct{ selected, group, member string }{
		{"", "Media", "media-node"},
		{"PROXY", "PROXY", "proxy-node"},
		{"Work", "Work", "work-node"},
		{"GLOBAL", "Media", "media-node"},
		{"missing", "Media", "media-node"},
	} {
		card := overviewFrame(dashboardOptions{Snapshot: snapshot, SelectedGroup: tc.selected}).Card("overview.card.dashboard.control.routingMode", 80)
		value := ansi.Strip(strings.Join(card.Lines, "\n"))
		if !strings.Contains(value, tc.group+" ▾") || !strings.Contains(value, tc.member) {
			t.Fatalf("selected %q: %s", tc.selected, value)
		}
	}
	m := ready(&fakeBackend{snapshot: snapshot})
	setProxyTestGroup(&m, "Work")
	m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 45})
	if screen := ansi.Strip(m.View().Content); !strings.Contains(screen, "Work ▾") || !strings.Contains(screen, "work-node") {
		t.Fatal("model did not pass session group selection to Overview")
	}
}
