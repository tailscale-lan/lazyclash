package tui

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func installTextPosition(t *testing.T, screen, label string) (int, int) {
	t.Helper()
	for y, line := range strings.Split(screen, "\n") {
		if before, _, ok := strings.Cut(line, label); ok {
			return ansi.StringWidth(before), y
		}
	}
	t.Fatalf("missing %q on screen:\n%s", label, screen)
	return -1, -1
}

func TestInlineInstallSelectorsReflowWithCardWidth(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		for _, width := range []int{42, 96, 160, 200} {
			t.Run(fmt.Sprintf("%s/%d", language, width), func(t *testing.T) {
				m := ready(&fakeBackend{})
				m.locale = i18n.New(language)
				m.width, m.height = 120, 32
				body, targets := m.inlineInstallBody(width)
				screen := ansi.Strip(body)
				if got := ansi.StringWidth(strings.Split(screen, "\n")[0]); got != min(width, 72) {
					t.Fatalf("install card width %d at %d columns", got, width)
				}
				titleX, titleY := installTextPosition(t, screen, m.tr("dashboard.setup.coreTitle"))
				statusX, statusY := installTextPosition(t, screen, m.tr("dashboard.status.notInstalled"))
				if statusY != titleY || statusX <= titleX {
					t.Fatalf("title and status are not grouped:\n%s", screen)
				}
				platform := runtime.GOOS + " / " + release.RecommendedVariant()
				_, platformY := installTextPosition(t, strings.ToLower(screen), strings.ToLower(platform))
				_, managerY := installTextPosition(t, screen, corestatus.ManagerLabel(m.locale, m.snapshot.Capabilities))
				if platformY <= titleY || managerY != platformY {
					t.Fatalf("platform and manager do not share an environment row:\n%s", screen)
				}
				if len(targets) != 3 || targets[0].ID != "setup.version" || targets[1].ID != "setup.method" || targets[2].ID != "setup.install" {
					t.Fatalf("unexpected ready-state controls: %+v", targets)
				}
				source, route, install := targets[0], targets[1], targets[2]
				for _, field := range []struct {
					label  string
					target layout.Region
				}{
					{m.tr("dashboard.setup.source"), source}, {m.tr("dashboard.setup.downloadMethod"), route},
				} {
					x, y := installTextPosition(t, screen, field.label)
					if y != field.target.Y-1 || x != field.target.X {
						t.Fatalf("%s label is detached from its selector: %+v\n%s", field.label, field.target, screen)
					}
				}
				if width == 42 {
					if route.Y <= source.Y || install.Y <= route.Y {
						t.Fatalf("narrow controls should stack: %+v", targets)
					}
				} else if source.Y != route.Y || route.Y != install.Y || route.X < source.X+source.W || install.X < route.X+route.W {
					t.Fatalf("wide controls should share a row in reading order: %+v", targets)
				}
				if source.X != titleX {
					t.Fatalf("source begins at %d, title begins at %d", source.X, titleX)
				}
				if width > 42 {
					m.wizard.Specific = true
					m.wizard.Version.SetValue("v1.19.33")
					_, pinned := m.inlineInstallBody(width)
					if len(pinned) < 4 || pinned[0] != source || pinned[1] != route || pinned[2] != install {
						t.Fatalf("editing the version tag moved the action row: %+v", pinned)
					}
				}
			})
		}
	}
}

func TestInlineInstallFieldsFollowSelectedSource(t *testing.T) {
	m := ready(&fakeBackend{})
	m.locale = i18n.New("zh-Hans")
	m.width, m.height = 120, 32
	m.wizard.Specific = true
	m.wizard.Version.SetValue("v1.18.0")
	body, targets := m.inlineInstallBody(90)
	if !strings.Contains(body, "v1.18.0") || strings.Contains(body, m.wizard.UpdateCheck.LatestVersion) ||
		!hasAction(targets, "setup.version-input") || !hasAction(targets, "setup.method") {
		t.Fatalf("specific version controls missing or stale:\n%s", ansi.Strip(body))
	}
	m.wizard.LocalMode = true
	m.wizard.Local.SetValue("/tmp/mihomo")
	body, targets = m.inlineInstallBody(42)
	screen := ansi.Strip(body)
	for _, want := range []string{m.tr("dashboard.setup.file"), m.tr("dashboard.setup.coreFile"), "/tmp/mihomo", m.tr("dashboard.setup.installLocal")} {
		if !strings.Contains(screen, want) {
			t.Fatalf("local source missing %q:\n%s", want, screen)
		}
	}
	if !hasAction(targets, "setup.local") || hasAction(targets, "setup.method") || hasAction(targets, "setup.version-input") {
		t.Fatalf("unexpected local source controls: %+v", targets)
	}
}

func TestInstallLookupKeepsSelectorsAndActionInPlace(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		for _, size := range [][2]int{{40, 16}, {80, 24}, {120, 32}} {
			t.Run(fmt.Sprintf("%s/%dx%d", language, size[0], size[1]), func(t *testing.T) {
				m := newTestModel(t.Context(), &fakeBackend{}, language)
				m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
				positions := func(version string) [2][2]int {
					t.Helper()
					screen := ansi.Strip(m.screen)
					var found [2][2]int
					for i, label := range []string{m.tr("dashboard.setup.downloadMethod"), m.tr("wizard.download_install")} {
						found[i][0], found[i][1] = installTextPosition(t, screen, label)
					}
					installTextPosition(t, screen, version)
					return found
				}
				before := positions(m.tr("dashboard.setup.checking"))
				if hasAction(m.targets, "setup.install") {
					t.Fatal("pending lookup exposed an installation action")
				}
				msg := inlineVersionMsg{ctx: m.inlineVersionCtx, check: app.CoreUpdateCheck{LatestVersion: "v1.19.34"}}
				m, _ = update(m, key("2"))
				m, _ = update(m, msg)
				m, _ = update(m, key("1"))
				if got := positions("v1.19.34"); got != before || !hasAction(m.targets, "setup.install") {
					t.Fatalf("ready actions at %v, pending actions at %v", got, before)
				}
			})
		}
	}
}

func TestFailedInstallLookupSpacing(t *testing.T) {
	for _, width := range []int{40, 140} {
		m := ready(&fakeBackend{})
		m.locale = i18n.New("zh-Hans")
		m.width, m.height = width, 24
		m.wizard.FailedKind, m.wizard.Problem = "install-check", "unavailable"
		body, _ := m.inlineInstallBody(width)
		lines := strings.Split(ansi.Strip(body), "\n")
		message := m.tr("dashboard.setup.versionCheckFailed")
		found := false
		for i, line := range lines {
			prefix, _, ok := strings.Cut(line, message)
			if !ok {
				continue
			}
			found = true
			if i < 1 || i+2 >= len(lines) || strings.TrimSpace(lines[i-1]) != "" || !strings.Contains(prefix, "▌") {
				t.Fatalf("width %d: lookup failure lacks spacing:\n%s", width, ansi.Strip(body))
			}
			buttonPrefix, _, ok := strings.Cut(lines[i+2], m.tr("dashboard.setup.changeRoute"))
			if strings.TrimSpace(lines[i+1]) != "▌" || !ok || ansi.StringWidth(prefix)+1 != ansi.StringWidth(buttonPrefix) {
				t.Fatalf("width %d: message and action are misaligned:\n%s", width, ansi.Strip(body))
			}
		}
		if !found {
			t.Fatalf("width %d: missing %q", width, message)
		}
	}
}

func TestInstallManagerReflectsServiceScope(t *testing.T) {
	m := ready(&fakeBackend{})
	m.locale = i18n.New("zh-Hans")
	for _, tc := range []struct {
		supported             bool
		backend, scope, label string
	}{
		{true, "systemd", "system", "systemd（系统级）"},
		{true, "systemd", "user", "systemd（用户级）"},
		{true, "builtin", "system", "内置托管（系统级）"},
		{true, "builtin", "user", "内置托管（用户级）"},
		{false, "", "user", m.tr("dashboard.status.unavailable")},
	} {
		m.snapshot.Capabilities.Runtime.Supported = tc.supported
		m.snapshot.Capabilities.Backend = tc.backend
		m.snapshot.Capabilities.Scope = tc.scope
		if got := corestatus.ManagerLabel(m.locale, m.snapshot.Capabilities); got != tc.label {
			t.Fatalf("supported=%v scope=%s: got %q, want %q", tc.supported, tc.scope, got, tc.label)
		}
	}
}

func TestInstallJobFooterKeepsReturnAndRetryAtOppositeEdges(t *testing.T) {
	for _, width := range []int{40, 160} {
		m := ready(&fakeBackend{})
		m.locale = i18n.New("zh-Hans")
		m.width, m.height = width, 32
		m.wizard.Step, m.wizard.Problem = core.Result, "下载中断"
		body, targets := m.inlineInstallBody(width)
		if len(targets) != 3 || targets[0].ID != "setup.done" || targets[1].ID != "setup.job-route" || targets[2].ID != "setup.retry" {
			t.Fatalf("%d columns: unexpected actions %+v", width, targets)
		}
		back, retry := targets[0], targets[2]
		if back.X != 2 || retry.X+retry.W != width-2 || retry.Y < back.Y {
			t.Fatalf("%d columns: misplaced footer %+v", width, targets)
		}
		lines := strings.Split(ansi.Strip(body), "\n")
		dividerRow, elapsedRow := -1, -1
		for i, line := range lines {
			if strings.TrimSpace(line) == strings.Repeat("─", width-4) {
				dividerRow = i
			}
			if strings.Contains(line, m.tr("dashboard.setup.elapsed", "0:00")) {
				elapsedRow = i
			}
		}
		if elapsedRow < 1 || elapsedRow > 2 || dividerRow <= elapsedRow || back.Y <= dividerRow {
			t.Fatalf("%d columns: misplaced header clock or footer:\n%s", width, ansi.Strip(body))
		}
		m.wizard.Problem = ""
		m.snapshot = onboardingDefaultSnapshot()
		m.wizard.Result.InstalledVersion = m.snapshot.Version
		body, targets = m.inlineInstallBody(width)
		if len(targets) != 2 || targets[0].ID != "setup.import" || targets[1].ID != "setup.start" {
			t.Fatalf("%d columns: unexpected result actions %+v", width, targets)
		}
		add, start := targets[0], targets[1]
		if start.X+start.W != width-2 || add.Y != start.Y || add.X+add.W != start.X {
			t.Fatalf("%d columns: misplaced result actions %+v", width, targets)
		}
		if !strings.Contains(ansi.Strip(body), "导入订阅") || !strings.Contains(ansi.Strip(body), "启动内核") {
			t.Fatalf("%d columns: missing result actions:\n%s", width, ansi.Strip(body))
		}
	}
}
