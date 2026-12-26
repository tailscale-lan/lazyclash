package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
)

func TestMirrorBrowserOnlyOnLocalDesktop(t *testing.T) {
	ssh := []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"}
	for _, name := range ssh {
		t.Setenv(name, "")
	}
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	if mirrorBrowser("linux", 501) != "" || mirrorBrowser("darwin", 501) != "/usr/bin/open" {
		t.Fatal("unexpected opener for headless Linux or local macOS")
	}
	for _, display := range []string{"DISPLAY", "WAYLAND_DISPLAY"} {
		t.Setenv(display, "local")
		if mirrorBrowser("linux", 501) != "xdg-open" {
			t.Fatalf("missing Linux opener with %s", display)
		}
		t.Setenv(display, "")
	}
	t.Setenv("DISPLAY", ":0")
	for _, platform := range []string{"darwin", "linux"} {
		if mirrorBrowser(platform, 0) != "" {
			t.Fatal("root session must only show the URL")
		}
		for _, name := range ssh {
			t.Setenv(name, "remote")
			if mirrorBrowser(platform, 501) != "" {
				t.Fatalf("unexpected opener for %s with %s", platform, name)
			}
			t.Setenv(name, "")
		}
	}
}

func TestMirrorGuideOpener(t *testing.T) {
	dir := t.TempDir()
	opener := filepath.Join(dir, "open")
	t.Setenv("GUIDE_ARGS", filepath.Join(dir, "args"))
	if err := os.WriteFile(opener, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$GUIDE_ARGS\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	locale := i18n.New("zh-Hans")
	if msg := openMirrorGuide(opener, "mirror-guide", locale)(); msg != nil {
		t.Fatalf("unexpected opener result %v", msg)
	}
	got, err := os.ReadFile(os.Getenv("GUIDE_ARGS"))
	if err != nil || string(got) != "https://lazyclash.pages.dev/guide/start/#候选镜像地址\n" {
		t.Fatalf("unexpected browser arguments %q, %v", got, err)
	}
	msg := openMirrorGuide(filepath.Join(dir, "missing"), "setup.mirror-guide", locale)()
	if msg != (mirrorOpenFailedMsg{"setup.mirror-guide"}) {
		t.Fatalf("missing manual fallback after opener failure: %v", msg)
	}
}

func TestMirrorGuideControls(t *testing.T) {
	t.Setenv("SSH_CONNECTION", "remote")
	clearDownloadProxyEnvironment(t)
	for lang, url := range map[string]string{
		"zh-Hans": "https://lazyclash.pages.dev/guide/start/#候选镜像地址",
		"en":      "https://lazyclash.pages.dev/en/guide/start/#mirror-urls",
	} {
		for _, prefix := range []string{"setup.", ""} {
			m := ready(&fakeBackend{prefs: prefs.Values{FirstInstallMirror: "https://mirror.test/"}})
			m.locale = i18n.New(lang)
			m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
			if prefix == "" {
				m, _ = update(m, key("7"))
				m.openDownloads()
				m.layout()
				if !m.downloads.EditingSettings || m.targetVisible("mirror-guide") || m.targetVisible("copy-mirror-guide") {
					t.Fatal("direct download settings should not show mirror controls")
				}
				m.selectDownloadMethod(download.MethodAccelerated)
				m.layout()
			}
			input := findTarget(t, m, prefix+"prefix")
			link := findTarget(t, m, prefix+"mirror-guide")
			copyLink := findTarget(t, m, prefix+"copy-mirror-guide")
			if link.Y <= input.Y || link.Y != copyLink.Y || link.X+link.W > copyLink.X {
				t.Fatalf("expected separate controls below the address: %+v %+v %+v", input, link, copyLink)
			}
			before := m.downloads.Route()
			m, _ = clickTarget(t, m, link.ID)
			m, _ = update(m, tea.WindowSizeMsg{Width: 60, Height: 20})
			assertScreen(t, m, 60, 20)
			if m.inputLayer() != layerMirrorGuide || !strings.Contains(ansi.Strip(m.screen), url) || m.targetVisible(input.ID) {
				t.Fatalf("%s: expected localized guide over the editor\n%s", link.ID, ansi.Strip(m.screen))
			}
			m, cmd := update(m, paste("discard"), special(tea.KeyTab), special(tea.KeyEnter))
			if actionCmd(t, cmd)() != tea.SetClipboard(url)() {
				t.Fatalf("%s: wrong mirror guide clipboard request", link.ID)
			}
			m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32}, special(tea.KeyEsc))
			if m.mirrorGuideFocus != "" || !m.targetVisible(input.ID) || m.tooltipFocus() != link.ID || m.downloads.Route() != before {
				t.Fatalf("%s: closing guide lost the editor, focus or draft", link.ID)
			}
			m, cmd = clickTarget(t, m, copyLink.ID)
			if actionCmd(t, cmd)() != tea.SetClipboard(url)() || m.downloads.Route() != before {
				t.Fatalf("%s: copy must request the %s documentation URL and preserve the draft", copyLink.ID, lang)
			}
			requireCopyNotification(t, m, m.tr("notification.copyRequested"))
			if prefix == "" {
				m.selectDownloadMethod(download.MethodProxy)
				m.layout()
				if m.targetVisible(link.ID) || m.targetVisible(copyLink.ID) {
					t.Fatal("proxy settings should not show mirror controls")
				}
			}
		}
	}
}

func TestMirrorGuideBrowserFailureAndResize(t *testing.T) {
	clearDownloadProxyEnvironment(t)
	m := ready(&fakeBackend{prefs: prefs.Values{FirstInstallMirror: "https://mirror.test/"}})
	size := tea.WindowSizeMsg{Width: 80, Height: 24}
	m, _ = update(m, size, mirrorOpenFailedMsg{"mirror-guide"})
	if m.mirrorGuideFocus != "" {
		t.Fatal("stale opener failure covered a different editor")
	}
	m, _ = update(m, mirrorOpenFailedMsg{"setup.mirror-guide"})
	findTarget(t, m, "mirror.confirm")
	m, _ = update(m, special(tea.KeyTab), tea.WindowSizeMsg{Width: 20, Height: 6})
	if len(m.targets) != 0 {
		t.Fatal("hidden actions still active")
	}
	m, _ = update(m, size, special(tea.KeyEnter))
	if m.inputLayer() != layerPage || !m.targetVisible("setup.mirror-guide") {
		t.Fatal("Enter should return to the installer after resizing")
	}
}
