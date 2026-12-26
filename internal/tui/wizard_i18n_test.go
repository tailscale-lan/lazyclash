package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/panels/downloads"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestWizardBilingualInstallKeepsReviewedMachineValues(t *testing.T) {
	for _, sample := range []struct{ language, title, installed string }{
		{"en", "Install Mihomo", "Mihomo installed and verified"},
		{"zh-Hans", "安装 Mihomo", "Mihomo 已安装并通过校验"},
	} {
		t.Run(sample.language, func(t *testing.T) {
			installs := 0
			b := &fakeBackend{install: func(_ context.Context, plan app.InstallPlan, cfg download.Config, _ func(download.Progress)) (app.InstallResult, error) {
				installs++
				if plan.Operation != "install" || plan.Release.Asset != testRelease().Asset || cfg.Normalized().Method != "direct" {
					t.Fatal("translation changed the reviewed operation or release")
				}
				return app.InstallResult{InstalledVersion: plan.Release.Version, ActualPath: "/tmp/Install proxy core/mihomo", Operation: plan.Operation}, nil
			}}
			m := ready(b)
			m.locale = i18n.New(sample.language)
			m.width, m.height = 120, 40
			initial := m.openManagementWizard(false)
			m, _ = update(m, actionCmd(t, initial)())
			_, _, title := m.wizardDocument(100)
			if title != sample.title {
				t.Fatalf("unexpected wizard title %q", title)
			}
			m, cmd := activateWizard(m, "install")
			for _, stage := range []string{"resolve", "prepare", "install"} {
				if m.job != stage || m.wizard.Step == core.Confirm {
					t.Fatalf("localized installation did not continue through %s", stage)
				}
				m, cmd = update(m, actionCmd(t, cmd)())
			}
			doc, _, _ := m.wizardDocument(100)
			plain := ansi.Strip(strings.Join(doc.Lines, "\n"))
			if installs != 1 || m.wizard.Step != core.Result || !strings.Contains(plain, sample.installed) || !strings.Contains(plain, "/tmp/Install proxy core/mihomo") {
				t.Fatal("installation result lost localized text or changed a path", plain)
			}
		})
	}
}

func TestWizardNetworkBilingualLabelsKeepIndependentResults(t *testing.T) {
	for _, sample := range []struct{ language, failed, passed, version, file string }{
		{"en", "Failed", "Passed", "Version information", "Package connection"},
		{"zh-Hans", "失败", "通过", "版本信息", "安装包连接"},
	} {
		t.Run(sample.language, func(t *testing.T) {
			b := &fakeBackend{resolve: func(context.Context, string, download.Config) (release.Info, error) {
				return release.Info{}, errors.New("fixture-metadata-rejected")
			}}
			m := ready(b)
			m.locale = i18n.New(sample.language)
			m.wizard.Release = testRelease()
			m.openDownloads()
			commands := commandBatch(t, m.probeDownloads())
			m, _ = update(m, commands[0]())
			m, _ = update(m, commands[2]())
			if m.busy || m.downloads.Version.Status != downloads.Failed || m.downloads.File.Status != downloads.Passed {
				t.Fatal("localized status labels affected test completion")
			}
			doc, _, _ := m.wizardDocument(100)
			screen := strings.Join(doc.Lines, "\n")
			if !strings.Contains(screen, theme.Render(sample.failed, theme.Error, modalBackground, false)) || !strings.Contains(screen, theme.Render(sample.passed, theme.Success, modalBackground, false)) {
				t.Fatal("network test lost a translated semantic state")
			}
			plain := ansi.Strip(screen)
			if !strings.Contains(plain, "fixture-metadata-rejected") || !strings.Contains(plain, testRelease().Asset) {
				t.Fatal("network test altered an external diagnostic or asset")
			}
			if !strings.Contains(plain, sample.version) || !strings.Contains(plain, sample.file) {
				t.Fatal("network checks did not explain their separate purposes", plain)
			}
		})
	}
}

func TestReleaseVerificationDetailsDescribeActualChecksWithoutOfficialDigestClaim(t *testing.T) {
	for _, sample := range []struct {
		language string
		checks   []string
	}{
		{"en", []string{"TLS", "gzip decompression", "archive integrity", "executable version", "No independent upstream digest or signature is verified."}},
		{"zh-Hans", []string{"TLS", "完整解压 gzip", "压缩包完整性", "可执行文件版本", "未验证独立的上游摘要或签名。"}},
	} {
		t.Run(sample.language, func(t *testing.T) {
			assertChecks := func(name, screen string) {
				t.Helper()
				plain := strings.Join(strings.Fields(strings.ReplaceAll(ansi.Strip(screen), "│", " ")), " ")
				for _, check := range sample.checks {
					if !strings.Contains(plain, check) {
						t.Fatalf("%s omitted actual verification detail %q: %s", name, check, plain)
					}
				}
				for _, claim := range []string{"SHA256", "GitHub API", "Release digest source", "Checksum source", "发布摘要来源", "校验值来源"} {
					if strings.Contains(plain, claim) {
						t.Fatalf("%s claimed an unavailable upstream digest: %s", name, plain)
					}
				}
			}
			m := ready(&fakeBackend{})
			m.locale = i18n.New(sample.language)
			m.wizard.Step = core.Confirm
			m.wizard.Plan = app.InstallPlan{Release: testRelease(), ActualPath: "/tmp/mihomo", Operation: "install"}
			doc, _, _ := m.wizardDocument(180)
			assertChecks("installation review", strings.Join(doc.Lines, "\n"))
		})
	}
}

func TestWizardBilingualLayoutKeepsCanvasAndHitRegions(t *testing.T) {
	for _, language := range []string{"en", "zh-Hans"} {
		m := ready(&fakeBackend{})
		m.locale = i18n.New(language)
		m.openManagementWizard(false)
		m.wizard.Release = testRelease()
		m.wizard.Plan = app.InstallPlan{Release: testRelease(), ActualPath: "/tmp/mihomo", Operation: "install", FreeBytes: 1024, DiskKnown: true}
		m.wizard.Progress = download.Progress{Stage: "download", Downloaded: 1024, Total: 4096, Detail: "fixture-progress"}
		m.wizard.Result = app.InstallResult{InstalledVersion: testRelease().Version, ActualPath: "/tmp/mihomo", Operation: "install"}
		for _, size := range [][2]int{{160, 45}, {110, 30}, {80, 24}, {60, 20}, {40, 12}, {20, 5}} {
			m.width, m.height = size[0], size[1]
			for _, step := range []core.Step{core.Manage, core.Source, core.Confirm, core.Installing, core.Result} {
				m.wizard.Step = step
				screen, hits := m.renderWizard("")
				assertCanvas(t, screen, size[0], size[1])
				assertRegions(t, hits, size[0], size[1])
				if m.wizard.Step != step {
					t.Fatal("layout changed the semantic wizard step")
				}
			}
			m.downloads.Open = true
			screen, hits := m.renderWizard("")
			assertCanvas(t, screen, size[0], size[1])
			assertRegions(t, hits, size[0], size[1])
			m.downloads.Open = false
		}
	}
}

func TestPortsBilingualValidationReviewAndApply(t *testing.T) {
	for _, sample := range []struct{ language, rangeError, sameError, apply string }{
		{"en", "whole number", "must differ", "Apply settings"},
		{"zh-Hans", "之间的整数", "必须不同", "应用设置"},
	} {
		t.Run(sample.language, func(t *testing.T) {
			b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Service: service.Status{Active: true}}}
			m := portsModel(t, b)
			m.locale = i18n.New(sample.language)
			m.network.Mixed.SetValue("not-a-port")
			if cmd := m.prepareNetwork(); cmd != nil || !strings.Contains(m.network.ProxyFieldError("ports.mixed"), sample.rangeError) {
				t.Fatal("invalid range did not get a localized field error")
			}
			m.network.Mixed.SetValue("18080")
			m.network.Field("ports.http").SetValue("18080")
			if cmd := m.prepareNetwork(); cmd != nil || !strings.Contains(m.network.ProxyFieldError("ports.http"), sample.sameError) {
				t.Fatal("duplicate ports did not get a localized error")
			}
			m = reviewPorts(t, m)
			_, buttons, _ := m.networkDocument(80)
			if len(buttons) != 2 || buttons[1].ID != "ports.apply" || buttons[1].Label != sample.apply || m.network.Plan.Proposed.MixedPort != 0 {
				t.Fatal("review translation changed apply semantics")
			}
			for _, size := range [][2]int{{120, 32}, {80, 24}, {60, 20}, {40, 12}, {20, 5}} {
				m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				assertScreen(t, m, size[0], size[1])
			}
			m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
			m, cmd := clickTarget(t, m, "ports.apply")
			m, _ = update(m, actionCmd(t, cmd)())
			if !m.network.Applied || m.network.Result.Settings.MixedPort != 0 || !m.network.Result.HotApplied || m.network.Result.Restarted {
				t.Fatal("localized review failed to apply the original settings")
			}
		})
	}
}

func TestPortsMessageCleanupUsesOperationState(t *testing.T) {
	m := ready(&fakeBackend{})
	m.locale = i18n.New("zh-Hans")
	m.network.Open, m.network.Step = true, "preparing"
	m.message = "正在检查运行设置"
	m.closeNetwork()
	if m.message != "" {
		t.Fatal("closing a check retained its localized progress message")
	}
	m.network.Open, m.network.Step = true, "result"
	m.message = "Checking runtime is a completed result, not a pending check"
	m.closeNetwork()
	if m.message == "" {
		t.Fatal("closing a result discarded it based on its English prefix")
	}
}
