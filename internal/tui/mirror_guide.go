package tui

import (
	"os"
	"os/exec"
	"runtime"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func mirrorGuideURL(locale i18n.Localizer) string {
	if locale.Language() == i18n.Chinese {
		return "https://lazyclash.pages.dev/guide/start/#候选镜像地址"
	}
	return "https://lazyclash.pages.dev/en/guide/start/#mirror-urls"
}

// Never start a graphical application on a remote host or as root.
func mirrorBrowser(platform string, uid int) string {
	if uid == 0 || os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_CLIENT") != "" || os.Getenv("SSH_TTY") != "" {
		return ""
	}
	switch platform {
	case "darwin":
		return "/usr/bin/open"
	case "linux":
		if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
			return "xdg-open"
		}
	}
	return ""
}

type mirrorOpenFailedMsg struct{ target string }

func (m *Model) mirrorGuideAction(id string) tea.Cmd {
	if m.downloads.Draft.Method != download.MethodAccelerated || m.quitting || m.job == "save-network" {
		return nil
	}
	if id == networkview.CopyMirrorGuide {
		return m.notifyCopyRequest(tea.SetClipboard(mirrorGuideURL(m.locale)), false)
	}
	browser := mirrorBrowser(runtime.GOOS, os.Geteuid())
	if browser == "" {
		m.showMirrorGuideURL()
		return nil
	}
	target := networkview.MirrorGuide
	if !m.downloads.Open {
		target = "setup." + target
	}
	return openMirrorGuide(browser, target, m.locale)
}

func openMirrorGuide(browser, target string, locale i18n.Localizer) tea.Cmd {
	url := mirrorGuideURL(locale)
	return func() tea.Msg {
		// Only the fixed documentation URL may reach the browser, never the draft.
		if err := exec.Command(browser, url).Run(); err != nil {
			return mirrorOpenFailedMsg{target}
		}
		return nil
	}
}

func (m *Model) showMirrorGuideURL() {
	m.hover = ""
	m.mirrorGuideFocus = "mirror.cancel"
}

func (m *Model) activateMirrorGuide(id string) tea.Cmd {
	switch id {
	case "mirror.cancel":
		m.mirrorGuideFocus, m.hover = "", ""
	case "mirror.confirm":
		return m.mirrorGuideAction(networkview.CopyMirrorGuide)
	}
	return nil
}

func (m *Model) renderMirrorGuide(base string) (string, []layout.Region) {
	// Keep even the longer English URL on one line at 60 columns.
	width := min(68, m.width)
	back := m.modalButton("mirror.cancel", m.tr("wizard.back"), widget.ButtonSecondary, m.mirrorGuideFocus)
	copyLink := m.modalButton("mirror.confirm", m.tr("wizard.network.copy_link"), widget.ButtonPrimary, m.mirrorGuideFocus)
	details := []string{
		theme.Render(m.tr("wizard.network.mirror_prompt"), theme.Muted, modalBackground, false),
		theme.Render(mirrorGuideURL(m.locale), theme.Accent, modalBackground, false),
	}
	b := modal.Confirmation(width, m.modalHeight(), m.tr("wizard.network.mirrors_short"), details, back, copyLink)
	if len(b.Targets) == 0 {
		m.mirrorGuideFocus = "mirror.cancel"
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	return m.paintConfirmation(base, width, b)
}
