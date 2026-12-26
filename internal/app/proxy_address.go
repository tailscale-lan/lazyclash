package app

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/proxy"
)

// ProxyAddressRequiresAuth reports whether the advertised endpoint can require
// credentials. A live loopback observation describes only that listener.
func (s Snapshot) ProxyAddressRequiresAuth() bool {
	cfg := s.RuntimeSettings
	host, _ := netip.ParseAddr(cfg.ProxyListenHost())
	host = host.Unmap()
	if host == netip.MustParseAddr(proxy.Host) && s.Service.Active && s.ServiceError == "" &&
		s.TerminalPort > 0 && s.TerminalPort == cfg.MixedPort {
		return s.TerminalAuthRequired
	}
	if cfg.ProxyUserCount == 0 {
		return false
	}
	// A LAN endpoint has no single client IP. Check whether any admitted
	// source in the advertised address family falls outside the exemptions.
	sources := cfg.AccessRules
	sources.LANDisallowedIPs += "\n" + sources.SkipAuthPrefixes
	switch {
	case host.IsLoopback() && host.Is4():
		sources.LANAllowedIPs = proxy.Host + "/32"
	case host.IsLoopback():
		sources.LANAllowedIPs = "::1/128"
	case host.Is4():
		sources.LANDisallowedIPs += "\n::/0"
	case host.Is6():
		sources.LANDisallowedIPs += "\n0.0.0.0/0"
	}
	return !sources.DeniesAllSources()
}

// ProxyAddress formats a client URI. Wildcard hosts are templates because a
// bind address alone cannot identify the interface a remote client will use.
func (s RuntimeSettings) ProxyAddress(userinfo string) string {
	port, scheme := s.MixedPort, "http"
	if port == 0 {
		port = s.HTTPPort
	}
	if port == 0 {
		port, scheme = s.SOCKSPort, "socks5"
	}
	if port < 1 || port > 65535 {
		return ""
	}
	host := "127.0.0.1"
	if s.AllowLAN {
		host = strings.Trim(s.ConfiguredBindAddress(), "[]")
		if host == "*" {
			host = "<LAN IP>"
		} else {
			ip, err := netip.ParseAddr(host)
			if err != nil {
				return ""
			}
			ip = ip.Unmap()
			switch {
			case ip.Is4() && ip.IsUnspecified():
				host = "<LAN IPv4>"
			case ip.IsUnspecified():
				host = "[<LAN IPv6>]"
			case ip.IsMulticast(), ip.Is6() && ip.IsLinkLocalUnicast(), ip.Is4() && ip.As4()[0] >= 240:
				return ""
			default:
				host = ip.String()
			}
		}
	}
	if userinfo != "" {
		userinfo += "@"
	}
	return scheme + "://" + userinfo + net.JoinHostPort(host, strconv.Itoa(port))
}

// GetProxyAddress resolves a password only for an explicit copy action.
// The generation guard also covers addresses, ports and account changes.
func (a *App) GetProxyAddress(ctx context.Context, original ProxyAuthSettings, username string) (string, error) {
	return a.copyProxyAddress(ctx, original, username, 0)
}

// GetTerminalProxyAddress copies the selected account for the verified, live
// loopback listener. The displayed port and the account generation must still match.
func (a *App) GetTerminalProxyAddress(ctx context.Context, original ProxyAuthSettings, username string, port int) (string, error) {
	if port < 1 || port > 65535 {
		return "", terminalLoopbackUnavailable()
	}
	return a.copyProxyAddress(ctx, original, username, port)
}

func (a *App) copyProxyAddress(ctx context.Context, original ProxyAuthSettings, username string, terminalPort int) (string, error) {
	var address string
	err := a.locked(ctx, func() error {
		m, generation, err := a.load()
		if err != nil {
			return err
		}
		stale := diag.New("diagnostic.settings.proxyAuthStale", "proxy settings changed while editing; reopen the editor")
		if original.revision != generation {
			return stale
		}
		var user *url.Userinfo
		for _, record := range m.proxyUsers {
			name, password, ok := strings.Cut(record, ":")
			if ok && name == username {
				user = url.UserPassword(name, password)
				break
			}
		}
		if user == nil {
			return stale
		}
		if terminalPort == 0 {
			address = manifestSettings(m).ProxyAddress(user.String())
			if address == "" {
				return stale
			}
			return nil
		}
		port, err := a.runningLoopbackPortLocked(ctx, false)
		if err != nil {
			return err
		}
		if port != terminalPort {
			return stale
		}
		if err := a.probeProxy(ctx, port); err == nil {
			return stale
		} else if !errors.Is(err, errTerminalAuthRequired) {
			return err
		}
		address = (&url.URL{Scheme: "http", User: user, Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}).String()
		return nil
	})
	return address, err
}
