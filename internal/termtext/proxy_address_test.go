package termtext

import (
	"slices"
	"strings"
	"testing"
)

func TestWrapProxyAddress(t *testing.T) {
	const login = "http://<用户名>:<密码>@"
	const loopback = "127.0.0.1:17897"
	for _, tc := range []struct {
		name  string
		width int
		lines []string
	}{
		{"exact fit", 38, []string{login + loopback}},
		{"one cell short", 37, []string{login, loopback}},
		{"no credentials", 15, []string{"http://", loopback}},
		{"localized host and port", 23, []string{login, "<局域网 IP>:17897"}},
		{"only the host fits", 15, []string{"http://", "[<局域网 IPv6>]", ":65535"}},
		{"English credentials and host", 24, []string{"socks5h://", "<username>:<password>@", "<LAN IP>:17897"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			address := strings.Join(tc.lines, "")
			if got := WrapProxyAddress(address, tc.width); !slices.Equal(got, tc.lines) {
				t.Errorf("wrapped lines = %q, want %q", got, tc.lines)
			}
		})
	}
}
