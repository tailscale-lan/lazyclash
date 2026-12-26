package app

import (
	"net"
	"strings"
)

// SettingsWarning identifies a change that requires confirmation.
type SettingsWarning uint8

const (
	WarnRestart SettingsWarning = iota
	WarnRotateSecret
	WarnOpenLAN
	WarnLastListener
	WarnDenyAllSources
	WarnRequireAuth
	WarnLastUser
	WarnBypassAuth
)

// Warnings compares the entire prepared change, including effects outside the
// edited fields. The order is the order in which the change should be reviewed.
func (p RuntimeSettingsPlan) Warnings() []SettingsWarning {
	before, after := p.Current, p.Proposed
	var warnings []SettingsWarning
	if p.RestartRequired {
		warnings = append(warnings, WarnRestart)
	}
	if p.SecretChanged {
		warnings = append(warnings, WarnRotateSecret)
	}
	opensLAN := after.hasOpenLANProxy() && !before.hasOpenLANProxy()
	if opensLAN {
		warnings = append(warnings, WarnOpenLAN)
	}
	if before.hasProxyListener() && !after.hasProxyListener() {
		warnings = append(warnings, WarnLastListener)
	}
	if (before.LANAllowedIPs != after.LANAllowedIPs || before.LANDisallowedIPs != after.LANDisallowedIPs) &&
		after.DeniesAllSources() && !before.DeniesAllSources() {
		warnings = append(warnings, WarnDenyAllSources)
	}
	beforeAuth := before.ProxyUserCount > 0 && !before.SkipsAuthForAllSources()
	afterAuth := after.ProxyUserCount > 0 && !after.SkipsAuthForAllSources()
	switch {
	case !beforeAuth && afterAuth:
		warnings = append(warnings, WarnRequireAuth)
	case before.ProxyUserCount > 0 && after.ProxyUserCount == 0:
		warnings = append(warnings, WarnLastUser)
	case beforeAuth && !afterAuth && !opensLAN:
		warnings = append(warnings, WarnBypassAuth)
	}
	return warnings
}

// Transparent listeners cannot replace an ordinary HTTP or SOCKS proxy.
func (s RuntimeSettings) hasProxyListener() bool {
	return s.MixedPort > 0 || s.HTTPPort > 0 || s.SOCKSPort > 0
}

func (s RuntimeSettings) hasOpenLANProxy() bool {
	if !s.AllowLAN || !s.hasProxyListener() {
		return false
	}
	address := s.ConfiguredBindAddress()
	wildcard := address == "*" || net.ParseIP(strings.Trim(address, "[]")).IsUnspecified()
	return wildcard && s.AllowsAllSources() && (s.ProxyUserCount == 0 || s.SkipsAuthForAllSources())
}
