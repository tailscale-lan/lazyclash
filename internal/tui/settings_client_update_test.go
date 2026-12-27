package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/selfupdate"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func clientUpdateTestModel(t *testing.T, width, height int) Model {
	t.Helper()
	m := New(t.Context(), &fakeBackend{}, nil, i18n.Chinese)
	m.page, m.focus, m.busy, m.snapshotReady = "settings", "settings.language", false, true
	m.width, m.height = width, height
	m.layout()
	m.revealContentFocus()
	return m
}

func TestAboutClientUpdateManualNewer(t *testing.T) {
	for _, width := range []int{118, 80, 24} {
		m := clientUpdateTestModel(t, width, 18)
		route := download.Config{Method: download.MethodProxy, ProxyURL: "socks5://127.0.0.1:1088"}
		m.downloads.Saved = route
		m.downloads.Draft = download.Config{Method: download.MethodDirect}
		times := 0
		expected := selfupdate.Result{
			Status: selfupdate.Newer, Latest: "v1.1.0",
			Notes: strings.Repeat("新功能说明，按官方发布页为准。\n", 8),
			URL:   "https://github.com/tailscale-lan/lazyclash/releases/tag/v1.1.0",
		}
		m.clientUpdate.check = func(ctx context.Context, current string, cfg download.Config) selfupdate.Result {
			if cfg != route {
				t.Fatal("update check did not use the saved resource download route")
			}
			if ctx.Err() != nil || current == "" {
				t.Fatal("missing current version or canceled prematurely")
			}
			times++
			return expected
		}

		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 18})
		if times != 0 || m.clientUpdate.request != nil {
			t.Fatal("automatic check")
		}
		m.openAbout()
		m, cmd := update(m, key("u"))
		m, duplicate := update(m, key("U"))
		if cmd == nil || duplicate != nil || m.busy {
			t.Fatal("manual update should be independent and cannot start twice")
		}
		m, _ = update(m, cmd())
		if m.form != clientUpdateForm || times != 1 || m.clientUpdate.request != nil ||
			m.clientUpdate.focus != clientClose || !strings.Contains(ansi.Strip(m.screen), "v1.1.0") ||
			!strings.Contains(ansi.Strip(m.screen), "新功能说明") {
			t.Fatalf("missing newer release preview at width %d:\n%s", width, ansi.Strip(m.screen))
		}
		if width == 24 {
			if m.clientUpdate.maxScroll == 0 {
				t.Fatal("long notes should scroll on narrow terminals")
			}
			m, _ = update(m, special(tea.KeyEnd))
			if m.clientUpdate.scroll == 0 || m.clientUpdate.scroll != m.clientUpdate.maxScroll {
				t.Fatal("could not scroll to end")
			}
		}
		m, _ = update(m, special(tea.KeyTab))
		m = finishFocusTooltip(t, m)
		hit := tooltipAnchor(m.tooltip.anchors, clientCopyLink)
		if m.clientUpdate.focus != clientCopyLink || m.tooltip.open != clientCopyLink || hit.W != 4 || hit.Tooltip.Text != m.tr("tooltip.copy") {
			t.Fatalf("Tab did not identify the copy control: %+v", hit)
		}
		m, write := update(m, special(tea.KeyEnter))
		if write == nil || write() != tea.SetClipboard(expected.URL)() {
			t.Fatal("copy did not use the official link")
		}
		m, _ = update(m, paste("unexpected input"))
		if m.form != clientUpdateForm || m.input.Value() != "" {
			t.Fatal("read-only update dialog accepted paste")
		}
		m, _ = update(m, special(tea.KeyEscape))
		if m.form != "" || m.about == nil || m.focus != "settings.language" {
			t.Fatalf("focus after closing: %s (form %q)", m.focus, m.form)
		}
	}
}

func TestAboutClientUpdateStatusesDoNotOpenDialog(t *testing.T) {
	for _, test := range []struct {
		status selfupdate.Status
		key    string
	}{
		{selfupdate.NoStableRelease, "no_stable"},
		{selfupdate.NotComparable, "unknown"},
		{selfupdate.Current, "latest"},
		{selfupdate.Ahead, "ahead"},
		{selfupdate.RateLimited, "rate_limit"},
		{selfupdate.Malformed, "bad_response"},
		{selfupdate.Unavailable, "failed"},
	} {
		m := clientUpdateTestModel(t, 118, 30)
		m.clientUpdate.check = func(context.Context, string, download.Config) selfupdate.Result {
			return selfupdate.Result{Status: test.status}
		}
		m.openAbout()
		check := m.beginClientUpdate()
		m, _ = update(m, check())
		if m.form != "" || !strings.Contains(ansi.Strip(m.View().Content), m.tr("client_update."+test.key)) {
			t.Fatalf("missing inline %s result", test.key)
		}
	}
}

func TestAboutClientUpdateDoesNotInterruptAnotherDialog(t *testing.T) {
	m := clientUpdateTestModel(t, 118, 30)
	m.clientUpdate.check = func(context.Context, string, download.Config) selfupdate.Result {
		return selfupdate.Result{Status: selfupdate.Newer, Latest: "v9.0.0"}
	}
	m.openAbout()
	cmd := m.beginClientUpdate()
	m.form = "editor-preference"
	m.acceptClientUpdate(cmd().(clientUpdateResult))
	if m.form != "editor-preference" || m.clientUpdate.request != nil {
		t.Fatal("update interrupted another dialog")
	}

	m.form = ""
	cmd = m.beginClientUpdate()
	m.cancelClientUpdate()
	m.acceptClientUpdate(cmd().(clientUpdateResult))
	if m.form != "" {
		t.Fatal("stale response reopened a dialog")
	}
}

func TestAboutClientUpdateCancelledOnClose(t *testing.T) {
	m := clientUpdateTestModel(t, 120, 32)
	m.openAbout()
	m.clientUpdate.check = func(ctx context.Context, _ string, _ download.Config) selfupdate.Result {
		if ctx.Err() == nil {
			t.Fatal("request still active")
		}
		return selfupdate.Result{Status: selfupdate.Newer}
	}
	cmd := m.beginClientUpdate()
	if !strings.Contains(ansi.Strip(m.View().Content), m.tr("client_update.checking")) {
		t.Fatal("missing progress")
	}
	m, _ = update(m, key("q"))
	m.openAbout()
	m, _ = update(m, cmd())
	if m.clientUpdate.request != nil || m.form != "" || m.about == nil {
		t.Fatal("stale reply interrupted new visit")
	}
}

func TestAboutClientUpdatePointerDoesNotActivateVersion(t *testing.T) {
	m := clientUpdateTestModel(t, 118, 32)
	m.openAbout()
	var trigger layout.Region
	for y, line := range strings.Split(ansi.Strip(m.View().Content), "\n") {
		if at := strings.Index(line, m.tr("about.update")); at >= 0 {
			trigger = layout.Region{X: ansi.StringWidth(line[:at]), Y: y, W: 1, H: 1}
		}
	}
	if trigger.W == 0 {
		t.Fatal("missing check button")
	}
	denied, _ := update(m, tea.MouseClickMsg{Button: tea.MouseLeft, X: trigger.X, Y: trigger.Y - 1})
	if denied.clientUpdate.request != nil {
		t.Fatal("passive area performed an action")
	}
	m.clientUpdate.check = func(context.Context, string, download.Config) selfupdate.Result {
		return selfupdate.Result{Status: selfupdate.Newer, Latest: "v9.1.0", URL: "https://github.com/tailscale-lan/lazyclash/releases/tag/v9.1.0"}
	}
	m, cmd := click(m, trigger)
	if cmd == nil || m.clientUpdate.request == nil {
		t.Fatal("check button was not activated by mouse")
	}
	m.acceptClientUpdate(clientUpdateResult{request: m.clientUpdate.request, current: "v1.0.0",
		result: m.clientUpdate.check(t.Context(), "v1.0.0", m.downloads.Saved)})
	m.layout()
	copyLink := findTarget(t, m, clientCopyLink)
	m, write := click(m, copyLink)
	m, _ = update(m, tea.MouseMotionMsg{})
	if write == nil || m.clientUpdate.focus != clientCopyLink || themeViewCells(m).CellAt(copyLink.X, copyLink.Y).Content == "›" {
		t.Fatal("copy by mouse should preserve the target without a keyboard marker")
	}
	m, write = update(m, special(tea.KeyEnter))
	if write == nil || themeViewCells(m).CellAt(copyLink.X, copyLink.Y).Content != "›" {
		t.Fatal("Enter did not restore keyboard focus to the copy button")
	}
	m, _ = clickTarget(t, m, clientClose)
	if m.form != "" {
		t.Fatal("clicking Close did not dismiss release preview")
	}
}

func TestAboutClientUpdateInsideDrawer(t *testing.T) {
	m := clientUpdateTestModel(t, 40, 24)
	m.openDrawer()
	m.layout()
	m.clientUpdate.check = func(context.Context, string, download.Config) selfupdate.Result {
		return selfupdate.Result{Status: selfupdate.Newer, Latest: "v9.2.0", URL: "https://github.com/tailscale-lan/lazyclash/releases/tag/v9.2.0"}
	}
	m, _ = update(m, key("a"), shiftTab())
	m, cmd := update(m, special(tea.KeyEnter))
	if cmd == nil || m.clientUpdate.request == nil {
		t.Fatal("keyboard could not reach Check for updates")
	}
	m, _ = update(m, cmd())
	if !strings.Contains(ansi.Strip(m.View().Content), "v9.2.0") {
		t.Fatal("release notes hidden by navigation")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.about == nil || m.form != "" || !strings.Contains(ansi.Strip(m.View().Content), "[U]") {
		t.Fatal("did not return to Check for updates")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if !m.sidebarOpen || m.focus != "nav.settings" || m.about != nil {
		t.Fatal("lost drawer or focus")
	}
}

func TestClientUpgradeConfirmationAndCancel(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		m := clientUpdateTestModel(t, 80, 24)
		m.openAbout()
		r := selfupdate.Result{Status: selfupdate.Newer, CanInstall: true, Source: selfupdate.User, Latest: "v1.1.0", URL: "https://github.com/tailscale-lan/lazyclash/releases/tag/v1.1.0"}
		route := m.downloads.Saved
		if !cancel {
			r.Mirror = "https://mirror.example"
			route = download.Config{Method: download.MethodAccelerated, Prefix: r.Mirror + "/proxy/"}
			m.downloads.Saved = route
		}
		m.clientUpdate.check = func(context.Context, string, download.Config) selfupdate.Result { return r }
		m.clientUpdate.install = func(ctx context.Context, review selfupdate.Result, cfg download.Config, report func(download.Progress)) error {
			if review != r || cfg != route || cancel != (ctx.Err() != nil) {
				t.Fatal("incorrect target or cancellation")
			}
			report(download.Progress{Stage: "download", Downloaded: 1 << 20})
			return ctx.Err()
		}
		check := m.beginClientUpdate()
		m, _ = update(m, check())
		if m.clientUpdate.focus != clientClose || !strings.Contains(ansi.Strip(m.screen), "下载并升级") ||
			!strings.Contains(ansi.Strip(m.screen), r.Mirror) {
			t.Fatal(ansi.Strip(m.screen))
		}
		m, _ = update(m, shiftTab())
		if m.clientUpdate.focus != clientInstall {
			t.Fatal("reverse traversal")
		}
		repeat := special(tea.KeyEnter)
		repeat.IsRepeat = true
		m, _ = update(m, repeat)
		if m.busy {
			t.Fatal("key repeat installed client")
		}
		m, cmd := update(m, special(tea.KeyEnter))
		if !m.busy || m.job != "client-install" || cmd == nil {
			t.Fatal("upgrade not started")
		}
		if cancel {
			m, _ = update(m, special(tea.KeyEscape))
		}
		batch := cmd().(tea.BatchMsg)
		done := batch[1]()
		if !cancel {
			m, _ = update(m, batch[0]())
			if !strings.Contains(ansi.Strip(m.screen), "1.0 MiB") {
				t.Fatal(ansi.Strip(m.screen))
			}
		}
		m, _ = update(m, done)
		if m.busy || m.clientUpdate.upgraded == cancel || m.clientUpdate.focus != clientClose {
			t.Fatal("unexpected result")
		}
		if !cancel {
			screen := ansi.Strip(m.screen)
			if strings.Count(screen, m.tr("client_update.finished")) != 1 || !strings.Contains(screen, m.tr("client_update.reopen")) {
				t.Fatal(screen)
			}
		}
	}
}

func TestClientUpgradeHTTPMirrorCheckOnly(t *testing.T) {
	m := clientUpdateTestModel(t, 80, 24)
	m.openAbout()
	m.clientUpdate.check = func(context.Context, string, download.Config) selfupdate.Result {
		return selfupdate.Result{Status: selfupdate.Newer, Source: selfupdate.User, Latest: "v1.1.0", Mirror: "http://mirror.example"}
	}
	check := m.beginClientUpdate()
	m, _ = update(m, check())
	screen := ansi.Strip(m.screen)
	if !strings.Contains(screen, "HTTPS") || strings.Contains(screen, "下载并升级") || m.clientUpdateAction(clientInstall) != nil {
		t.Fatal(screen)
	}
}

func TestClientPackageManagerCommand(t *testing.T) {
	for _, command := range []string{"npm install -g lazyclash@latest", "brew upgrade --cask nelvko/tap/lazyclash"} {
		m := clientUpdateTestModel(t, 80, 24)
		m.openAbout()
		m.clientUpdate.check = func(context.Context, string, download.Config) selfupdate.Result {
			return selfupdate.Result{Status: selfupdate.Newer, Latest: "v1.1.0", Command: command}
		}
		check := m.beginClientUpdate()
		m, _ = update(m, check())
		if !strings.Contains(ansi.Strip(m.screen), command) || strings.Contains(ansi.Strip(m.screen), "下载并升级") {
			t.Fatal(ansi.Strip(m.screen))
		}
		m, _ = update(m, special(tea.KeyTab))
		m, copy := update(m, special(tea.KeyEnter))
		if copy == nil || copy() != tea.SetClipboard(command)() || m.busy {
			t.Fatal("expected copy command only")
		}
	}
}

func TestClientUpgradeReleaseLayout(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		m := clientUpdateTestModel(t, 120, 32)
		m.locale = i18n.New(lang)
		m.openAbout()
		const mirror = "https://mirror.example"
		const zh = "- 简化首次安装，支持断点续传和重复安装检测。首次安装 Mihomo 可沿用安装脚本选定的镜像。"
		const en = "- Resume downloads and reuse the same mirror for the initial Mihomo setup."
		first, last, other := "• 简化", "最后一项", "Resume downloads"
		if lang == i18n.English {
			first, last, other = "• Resume", "Last change", "简化"
		}
		m.clientUpdate.check = func(context.Context, string, download.Config) selfupdate.Result {
			r := selfupdate.Result{Status: selfupdate.Newer, CanInstall: true, Source: selfupdate.User,
				Latest: "v1.1.0", Mirror: mirror}
			r.SetNotes(strings.Repeat(zh+"\n", 7) + "- 最后一项\n\n" + strings.Repeat(en+"\n", 7) + "- Last change")
			return r
		}
		check := m.beginClientUpdate()
		m, _ = update(m, check())
		m.clientUpdate.current = "v1.0.0"
		for _, size := range [][2]int{{160, 45}, {120, 32}, {80, 24}, {40, 16}, {120, 32}} {
			m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]}, special(tea.KeyHome))
			screen := ansi.Strip(m.screen)
			version := "v1.0.0 → v1.1.0"
			if strings.Contains(screen, "仅替换客户端") || strings.Contains(screen, "Only the client changes") {
				t.Fatalf("%s %v redundant upgrade explanation:\n%s", lang, size, screen)
			}
			if !strings.Contains(screen, version) || !strings.Contains(screen, mirror) ||
				!strings.Contains(screen, m.tr("client_update.notes")) || !strings.Contains(screen, first) || strings.Contains(screen, other) {
				t.Fatalf("%s %v missing review details:\n%s", lang, size, screen)
			}
			install := findTarget(t, m, clientInstall)
			if size[0] >= 120 {
				if m.clientUpdate.maxScroll != 0 || !strings.Contains(screen, last) || m.dialogBounds.W <= 72 {
					t.Fatalf("%s %v unnecessary wrapping:\n%s", lang, size, screen)
				}
				continue
			}
			if m.clientUpdate.maxScroll == 0 || !strings.Contains(screen, "┃") {
				t.Fatalf("%s %v missing scrollbar:\n%s", lang, size, screen)
			}
			m.hideScrollbars = true
			m, _ = update(m, special(tea.KeyEnd))
			screen = ansi.Strip(m.screen)
			if strings.Contains(screen, "┃") {
				t.Fatalf("%s %v scrollbar remained visible", lang, size)
			}
			m.hideScrollbars = false
			if !strings.Contains(screen, last) || !strings.Contains(screen, mirror) ||
				!strings.Contains(screen, version) || findTarget(t, m, clientInstall).Y != install.Y || m.clientUpdate.focus != clientClose {
				t.Fatalf("%s %v scrolling displaced review controls:\n%s", lang, size, screen)
			}
		}
	}
}

func TestClientUpgradeListIndent(t *testing.T) {
	const notes = "- 通过镜像下载客户端并校验安装包。\n* Check the release before installing.\nPlain text"
	lines := clientReleaseLines(notes, 16)
	for i, line := range lines {
		lines[i] = ansi.Strip(line)
		if ansi.StringWidth(line) > 16 {
			t.Fatalf("overflow: %q", line)
		}
	}
	if got := strings.Join(lines, "\n"); got != "• 通过镜像下载客\n  户端并校验安装\n  包。\n• Check the\n  release before\n  installing.\nPlain text" {
		t.Fatal(got)
	}
}
