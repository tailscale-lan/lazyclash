package settings

import (
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"strings"
	"testing"
)

func TestSettingsValuesNotesAndCommandActionsStayOnLeft(t *testing.T) {
	for _, width := range []int{60, 100, 220} {
		o := Options{}
		block := settingsSection(o, width, "Service", []settingsRow{
			{label: "Version", value: "v1.2.3"},
			{label: "Controller API", value: "127.0.0.1:9097"},
			{label: "Ports", note: "HTTP/SOCKS5 port: 7897", actions: []action{{id: "runtime-settings", label: "Edit", enabled: true}}},
		})
		var values []int
		for _, line := range block.Lines {
			plain := ansi.Strip(line)
			for _, value := range []string{"v1.2.3", "127.0.0.1:9097"} {
				if index := strings.Index(plain, value); index >= 0 {
					values = append(values, ansi.StringWidth(plain[:index]))
				}
			}
		}
		if len(values) != 2 || values[0] != values[1] || values[0] != 18 {
			t.Fatalf("width %d moved values away from their label column: %v", width, values)
		}
		if len(block.Targets) != 1 || block.Targets[0].X != values[0] {
			t.Fatalf("width %d did not align the action with values: %+v", width, block.Targets)
		}
		if note := ansi.Strip(block.Lines[block.Targets[0].Y+1]); !strings.HasPrefix(note, "  HTTP/SOCKS5 port: 7897") {
			t.Fatalf("width %d moved the port note away from the left inset: %q", width, note)
		}
		for _, line := range block.Lines {
			if ansi.StringWidth(line) > width {
				t.Fatalf("row exceeded width %d: %q", width, line)
			}
		}
	}
}

func TestSettingsProxyAddressCopyFollowsFinalLine(t *testing.T) {
	const local = "http://127.0.0.1:7897"
	const ipv6Host = "[2001:db8:1234:5678:90ab:cdef:1234:5678]"
	const ipv6 = "http://" + ipv6Host + ":7897"
	const authenticatedIPv6 = "http://<用户名>:<密码>@" + ipv6Host + ":7897"
	o := Options{Locale: i18n.New(i18n.Chinese)}
	for _, tc := range []struct {
		name, address string
		width, copyY  int
		suffix        string
	}{
		{"beside label", local, 40, 0, local + "  ⧉ "},
		{"below label", local, 32, 1, local + "  ⧉ "},
		{"wrapped address", ipv6, 32, 2, "cdef:1234:5678]:7897  ⧉ "},
		{"authenticated IPv6 wraps before port", authenticatedIPv6, 32, 3, ":7897  ⧉ "},
		{"five-digit port and host fit with copy", "socks5://127.0.0.1:65535", 21, 2, "127.0.0.1:65535  ⧉ "},
		{"authenticated loopback", "http://<用户名>:<密码>@127.0.0.1:17897", 28, 2, "127.0.0.1:17897  ⧉ "},
		{"port fits with copy", local, 10, 3, ":7897  ⧉ "},
		{"exact fit", ipv6, 28, 2, "0ab:cdef:1234:5678]:7897  ⧉ "},
		{"one cell short", local, 24, 2, "  ⧉ "},
		{"wrapped one cell short", strings.TrimSuffix(ipv6, "7897") + "17897", 28, 3, "  ⧉ "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := settingsRow{label: "代理地址", value: tc.address, control: settingsAddress, rightAlign: true,
				actions: []action{{id: "settings.copyProxyAddress", label: "⧉", enabled: true}}}
			b := renderSettingsRow(o, row, tc.width, 8, theme.Panel)
			if len(b.Targets) != 1 || b.Targets[0].ID != "settings.copyProxyAddress" {
				t.Fatalf("missing copy action: %v", b.Targets)
			}
			hit := b.Targets[0]
			labelWidth := 4
			if hit.Y != tc.copyY || hit.X != tc.width-labelWidth || hit.W != labelWidth {
				t.Fatalf("copy hit region at %+v, want last %d cells of line %d", hit, labelWidth, tc.copyY)
			}
			line := ansi.Strip(b.Lines[hit.Y])
			if !strings.HasSuffix(line, tc.suffix) || ansi.StringWidth(line) != tc.width {
				t.Fatalf("copy line %q, want right-aligned suffix %q", line, tc.suffix)
			}
			var rendered string
			for _, line := range b.Lines {
				rendered += strings.TrimSpace(ansi.Strip(line))
			}
			address := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(rendered, row.label), "⧉"))
			if address != tc.address {
				t.Fatalf("displayed address %q, want %q", address, tc.address)
			}
		})
	}
}
