package tui

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/internal/terminal"
)

func openTerminalSettingsForTest(t *testing.T, m Model) Model {
	t.Helper()
	m.page, m.focus = "settings", "network.terminalDetails"
	cmd := m.activate(m.focus)
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.network.Open || m.network.Kind != "terminal" || m.network.Step != "edit" {
		t.Fatal("could not open terminal settings")
	}
	return m
}

func TestTerminalManualActionsFollowShellAndLiveEndpoint(t *testing.T) {
	for _, shell := range []string{"dash", "nu", ""} {
		b := hostTUNBackend()
		b.snapshot.TerminalProxy = shellproxy.Status{State: "unsupported", Shell: shell}
		b.snapshot.Service.Active = true
		b.snapshot.TerminalPort = 18881
		m := ready(b)
		m.width, m.height = 100, 42
		m = openTerminalSettingsForTest(t, m)
		wantControls := []string{"terminal.copyHTTP", "terminal.copySOCKS"}
		copies := slices.Clone(wantControls)
		if shell != "" {
			wantControls = append(wantControls, "terminal.viewRestore", "terminal.copyRestore", "terminal.viewApply", "terminal.copyApply")
			copies = append(copies, "terminal.copyRestore", "terminal.copyApply")
		}
		wantControls = append(wantControls, "terminal.ports", "terminal.default")
		if !slices.Equal(m.network.Controls[:min(len(wantControls), len(m.network.Controls))], wantControls) || !slices.Contains(m.network.Controls, "ports.cancel") {
			t.Fatalf("%s controls %v", shell, m.network.Controls)
		}
		for _, id := range copies {
			hit := tooltipAnchor(m.tooltip.anchors, id)
			if hit.W != 4 || !hit.Tooltip.OnFocus || hit.Tooltip.Text != m.tr("tooltip.copy") {
				t.Fatalf("missing manual copy icon or tooltip for %s: %+v", id, hit)
			}
			if id == "terminal.copyApply" || id == "terminal.copyRestore" {
				view := findTarget(t, m, strings.Replace(id, ".copy", ".view", 1))
				if view.Y != hit.Y || view.X+view.W > hit.X {
					t.Fatalf("view and copy commands have separate targets on the same row: %+v %+v", view, hit)
				}
			}
			value := m.manualProxy().Clipboard(id)
			if value == "" || id != "terminal.copyRestore" && !strings.Contains(value, "18881") {
				t.Fatal("missing live endpoint or restore command", id)
			}
			cmd := m.activateNetwork(id)
			if cmd == nil || cmd() != tea.SetClipboard(value)() {
				t.Fatal("copy action failed", id)
			}
			m.layout()
			requireCopyNotification(t, m, m.tr("notification.copyRequested"))
		}
		m.snapshot.TerminalPort = 0
		m.snapshot.Service.Active = false
		m.layout()
		if hasAction(m.targets, "terminal.copyApply") || m.manualProxy().Clipboard("terminal.copyHTTP") != "" || slices.Contains(m.network.Controls, "terminal.copyRestore") != (shell != "") {
			t.Fatal("stopped core lost restore or offered a dead endpoint")
		}
		m.closeNetwork()
		m.stopRuntime()
	}
}

func TestManualAddressCopyFollowsLiveAuthenticationAndPort(t *testing.T) {
	b := hostTUNBackend()
	b.snapshot.TerminalProxy = shellproxy.Status{State: "unsupported"}
	b.snapshot.Service.Active, b.snapshot.TerminalPort = true, 17897
	b.snapshot.RuntimeSettings.ProxyUserCount = 2
	m := ready(b)
	t.Cleanup(m.stopRuntime)
	m.locale = i18n.New(i18n.Chinese)
	m = openTerminalSettingsForTest(t, m)
	m.network.Focus = "terminal.ports" // Measure the copy gutter without its focus marker.
	for _, auth := range []bool{false, true} {
		m.snapshot.TerminalAuthRequired = auth
		info := ""
		if auth {
			info = "<用户名>:<密码>@"
		}
		for _, width := range []int{25, 26, 32, 80} {
			doc := modal.Document{Width: width, Locale: m.locale}
			m.manualAddressControls(&doc)
			start := 0
			for _, endpoint := range []struct{ scheme, protocol string }{{"http", "HTTP"}, {"socks5h", "SOCKS"}} {
				address := endpoint.scheme + "://" + info + "127.0.0.1:17897"
				lines := termtext.WrapProxyAddress(address, width)
				last := lines[len(lines)-1]
				wantY := start + len(lines) - 1
				if ansi.StringWidth(last+"  ⧉ ") > width {
					wantY++
					last = ""
				}
				hit := findTarget(t, Model{targets: doc.Targets}, m.manualAddressCopyID(endpoint.protocol))
				if got := strings.TrimRight(ansi.Strip(doc.Lines[hit.Y]), " "); hit.Y != wantY || hit.X != ansi.StringWidth(last) || hit.W != 4 || !hit.Tooltip.OnFocus || got != last+"  ⧉" {
					t.Fatalf("auth=%t width=%d %s: copy at %+v on %q", auth, width, endpoint.scheme, hit, got)
				}
				start = hit.Y + 1
			}
		}
	}
}

func TestManualCommandViewPrintsSelectableShellInput(t *testing.T) {
	for _, shell := range []string{"dash", "nu"} {
		for _, restore := range []bool{false, true} {
			command := shellproxy.ManualCommand(shell, 18881, restore)
			var output bytes.Buffer
			view := terminal.CommandView{Command: command, Prompt: "Press Enter to return."}
			view.SetStdout(&output)
			view.SetStdin(strings.NewReader("\n"))
			if err := view.Run(); err != nil || output.String() != "\n"+command+"\n\n"+view.Prompt+"\n" {
				t.Fatal("viewer lost original whitespace or shell syntax", shell, restore, err)
			}
		}
	}
}

func TestManualFocusFollowsActionsAfterCoreStops(t *testing.T) {
	for _, size := range [][2]int{{40, 16}, {160, 45}} {
		for _, tc := range []struct{ shell, focused, want string }{
			{"dash", "terminal.copyApply", "terminal.copyRestore"},
			{"nu", "terminal.viewApply", "terminal.viewRestore"},
			{"", "terminal.copySOCKS", "ports.cancel"},
		} {
			b := hostTUNBackend()
			b.snapshot.TerminalProxy = shellproxy.Status{State: "unsupported", Shell: tc.shell}
			b.snapshot.Service.Active, b.snapshot.TerminalPort = true, 18881
			m := ready(b)
			m.width, m.height = size[0], size[1]
			m = openTerminalSettingsForTest(t, m)
			m.layout()
			tab, back := special(tea.KeyTab), shiftTab()
			order := slices.Clone(m.network.Controls)
			first := slices.Index(order, m.network.Focus)
			for i := 1; i <= len(order); i++ {
				m, _ = update(m, tab)
				if m.network.Focus != order[(first+i)%len(order)] {
					t.Fatalf("%v Tab to %s", size, m.network.Focus)
				}
			}
			for i := 1; i <= len(order); i++ {
				m, _ = update(m, back)
				if m.network.Focus != order[(first-i+len(order))%len(order)] {
					t.Fatalf("%v Shift+Tab to %s", size, m.network.Focus)
				}
			}
			m.network.Focus = tc.focused
			// A service event can precede the full endpoint readback.
			b.snapshot.Service.Active = false
			m.adoptSnapshot(b.snapshot)
			m.layout()
			if m.network.Focus != tc.want || !hasAction(m.targets, tc.want) {
				t.Fatalf("%v %s returned focus to %s", size, tc.focused, m.network.Focus)
			}
			m, _ = update(m, special(tea.KeyEscape))
			assertFocus(t, m, "network.terminalDetails")
			m.stopRuntime()
		}
	}
}

func TestManualCommandViewAndCopyUsePrivatePromptForAuthenticatedPort(t *testing.T) {
	for _, shell := range []string{"dash", "nu"} {
		b := hostTUNBackend()
		b.snapshot.TerminalProxy = shellproxy.Status{State: "unsupported", Shell: shell}
		b.snapshot.Service.Active = true
		b.snapshot.TerminalPort = 18813
		b.snapshot.TerminalAuthRequired = true
		b.snapshot.RuntimeSettings.ProxyUserCount = 1
		m := ready(b)
		t.Cleanup(m.stopRuntime)
		got := m.manualProxy().Clipboard("terminal.copyApply")
		if got == "" || got != shellproxy.ManualAuthenticatedCommand(shell, 18813) || got == shellproxy.ManualCommand(shell, 18813, false) {
			t.Fatalf("%s did not request credentials", shell)
		}
		b.snapshot.Service.Active = false
		m.adoptSnapshot(b.snapshot)
		if m.manualProxy().Clipboard("terminal.copyApply") != "" || m.manualProxy().Clipboard("terminal.copyRestore") == "" {
			t.Fatal("stopped authenticated endpoint lost the restore boundary")
		}
	}
}
