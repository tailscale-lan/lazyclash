package network

import (
	"fmt"

	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
)

// Manual describes the observed terminal endpoint without retaining credentials.
// A stopped or unverified endpoint has port zero and still permits restoration.
type Manual struct {
	Port          int
	Shell, Bypass string
	AuthRequired  bool
}

func (m Manual) Address(scheme, userinfo string) string {
	port := m.Port
	if port <= 0 {
		return ""
	}
	if userinfo != "" {
		userinfo += "@"
	}
	return fmt.Sprintf("%s://%s%s:%d", scheme, userinfo, proxy.Host, port)
}

func (m Manual) Clipboard(id string) string {
	shell, port := m.Shell, m.Port
	switch id {
	case "terminal.copyRestore":
		return shellproxy.ManualCommand(shell, 0, true)
	case "terminal.copyApply":
		if m.AuthRequired {
			return shellproxy.ManualAuthenticatedCommand(shell, port, m.Bypass)
		}
		return shellproxy.ManualCommand(shell, port, false, m.Bypass)
	case "terminal.copyHTTP", "terminal.copySOCKS":
		if !m.AuthRequired {
			scheme := "http"
			if id == "terminal.copySOCKS" {
				scheme = "socks5h"
			}
			return m.Address(scheme, "")
		}
	}
	return ""
}
