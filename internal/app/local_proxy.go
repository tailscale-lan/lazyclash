package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/service"
)

// TerminalPortIssue records what the live listener observation established.
// A zero port alone can also mean that the observation is missing.
type TerminalPortIssue uint8

const (
	TerminalPortDisabled TerminalPortIssue = iota + 1
	TerminalBindExcluded
	TerminalAccessDenied
	TerminalProbeFailed
	TerminalCoreStopped
	TerminalListenerUnknown
	TerminalAuthMismatch
)

// TerminalListenerIssue reports reachability independently of the shell's
// request and receipt. Never treat the configured port as a live observation.
func (s Snapshot) TerminalListenerIssue() TerminalPortIssue {
	switch {
	case s.ServiceError != "":
		return TerminalListenerUnknown
	case serviceStopped(s.Service) || !s.Installed && !s.Service.Active:
		return TerminalCoreStopped
	case !s.Service.Active:
		return TerminalListenerUnknown
	case s.TerminalAuthRequired && s.RuntimeSettings.ProxyUserCount == 0:
		return TerminalAuthMismatch
	case s.TerminalPortIssue != 0:
		return s.TerminalPortIssue
	case s.TerminalPort <= 0:
		return TerminalListenerUnknown
	case s.TerminalProxy.State == "on" && s.TerminalProxy.MixedPort > 0 && s.TerminalProxy.MixedPort != s.TerminalPort:
		return TerminalListenerUnknown
	}
	return 0
}

// TerminalCanStart requires a confirmed stop, including the supervisor.
func (s Snapshot) TerminalCanStart() bool {
	return s.Installed && s.ServiceError == "" && serviceStopped(s.Service)
}

func (s Snapshot) TerminalBypassesAll() bool {
	return slices.Contains(strings.Split(s.TerminalBypass.Current, ","), "*")
}

// LoopbackMixedPort checks the IPv4 loopback binding and source rules for the
// local mixed endpoint. Clients supply credentials separately when required.
func (s RuntimeSettings) LoopbackMixedPort() int {
	if s.ProxyDialHost() != proxy.Host || !containsLoopback(s.LANAllowedIPs) || containsLoopback(s.LANDisallowedIPs) {
		return 0
	}
	return s.MixedPort
}

func containsLoopback(networks string) bool {
	loopback := netip.MustParseAddr(proxy.Host)
	for _, network := range strings.Fields(networks) {
		if prefix, err := netip.ParsePrefix(network); err == nil && prefix.Contains(loopback) {
			return true
		}
	}
	return false
}

// Desktop publication requires the live binding and access policy. Shell
// integration can use saved values for fields omitted by older control APIs.
// A negative port indicates incomplete evidence, zero a confirmed exclusion.
func (s RuntimeSettings) observedLoopbackPorts(cfg controller.Configuration) (terminal, desktop int, issue TerminalPortIssue) {
	if cfg.MixedPort == nil {
		return -1, -1, 0
	}
	if *cfg.MixedPort == 0 {
		return 0, 0, TerminalPortDisabled
	}
	s.MixedPort = *cfg.MixedPort
	if cfg.AllowLAN != nil {
		s.AllowLAN = *cfg.AllowLAN
	}
	if cfg.BindAddress != nil {
		s.BindAddress = *cfg.BindAddress
	}
	if cfg.LANAllowedIPs != nil {
		s.LANAllowedIPs = strings.Join(cfg.LANAllowedIPs, "\n")
	}
	if cfg.LANDisallowedIPs != nil {
		s.LANDisallowedIPs = strings.Join(cfg.LANDisallowedIPs, "\n")
	}
	port := s.LoopbackMixedPort()
	bindingKnown := cfg.AllowLAN != nil && cfg.BindAddress != nil
	filtersKnown := cfg.LANAllowedIPs != nil && cfg.LANDisallowedIPs != nil
	// Saved fallbacks may guide publication, but cannot prove a live restriction.
	if port == 0 {
		switch {
		case bindingKnown && s.ProxyDialHost() != proxy.Host:
			issue = TerminalBindExcluded
		case cfg.LANAllowedIPs != nil && !containsLoopback(s.LANAllowedIPs),
			cfg.LANDisallowedIPs != nil && containsLoopback(s.LANDisallowedIPs):
			issue = TerminalAccessDenied
		}
	}
	if !bindingKnown || !filtersKnown {
		return port, -1, issue
	}
	return port, port, issue
}

func terminalLoopbackUnavailable() error {
	return diag.New("diagnostic.settings.terminalLoopback", "the mixed proxy binding or access rules exclude 127.0.0.1")
}

func (a *App) proxyNamespace() string {
	hash := sha256.Sum256([]byte(a.Home + "\x00" + a.Name))
	return hex.EncodeToString(hash[:])
}

func (a *App) runningLoopbackPortLocked(ctx context.Context, requireLivePolicy bool) (int, error) {
	m, status, err := a.proxyCoreLocked(ctx)
	if err != nil {
		return 0, err
	}
	return a.liveLoopbackPort(ctx, m, status, requireLivePolicy)
}

func (a *App) proxyCoreLocked(ctx context.Context) (manifest, service.Status, error) {
	if err := a.requireService(); err != nil {
		return manifest{}, service.Status{}, err
	}
	m, _, err := a.load()
	if err != nil {
		return manifest{}, service.Status{}, err
	}
	status, err := a.verifiedStatus(ctx)
	return m, status, err
}

func (a *App) liveLoopbackPort(ctx context.Context, manifest manifest, status service.Status, requireLivePolicy bool) (int, error) {
	if !status.Active {
		return 0, fmt.Errorf("start Mihomo before enabling a local proxy")
	}
	cfg, err := a.client(manifest, status.PID).Configuration(ctx)
	if err != nil {
		return 0, err
	}
	port, desktop, _ := manifestSettings(manifest).observedLoopbackPorts(cfg)
	if requireLivePolicy {
		port = desktop
	}
	if cfg.MixedPort == nil || *cfg.MixedPort == 0 || port < 0 {
		return 0, fmt.Errorf("Mihomo did not confirm an active mixed proxy port")
	}
	if port == 0 {
		return 0, terminalLoopbackUnavailable()
	}
	return port, nil
}

var errTerminalAuthRequired = diag.New("diagnostic.settings.terminalAuth", "the local mixed proxy requires a username and password")

// Negotiate SOCKS5 on the mixed port without contacting a destination or sending credentials.
func checkAnonymousListener(ctx context.Context, port int) error {
	ctx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	invalid := diag.New("diagnostic.runtime.listenerNotReady", "Mihomo mixed proxy listener is not ready")
	dial := net.Dialer{}
	conn, err := dial.DialContext(ctx, "tcp", net.JoinHostPort(proxy.Host, strconv.Itoa(port)))
	if err != nil {
		return invalid
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	if _, err := conn.Write([]byte{5, 2, 0, 2}); err != nil {
		return invalid
	}
	var method [2]byte
	if _, err := io.ReadFull(conn, method[:]); err != nil || method[0] != 5 {
		return invalid
	}
	switch method[1] {
	case 0:
		return ctx.Err()
	case 2:
		return errTerminalAuthRequired
	default:
		return invalid
	}
}
