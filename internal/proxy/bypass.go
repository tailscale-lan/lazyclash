package proxy

import (
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
)

type BypassScope string

const (
	CommonBypass    BypassScope = "common"
	TerminalBypass  BypassScope = "terminal"
	SystemBypass    BypassScope = "system"
	PrivateNetworks             = "10.0.0.0/8,172.16.0.0/12,192.168.0.0/16"
	// ChinaBypass names GEO databases, so only the core can apply these entries.
	ChinaBypass = "geosite:cn,geoip:cn"
)

// BypassRules keeps user input separate from the inherited shell and desktop lists.
type BypassRules struct {
	CommonBypass   string `json:",omitempty"`
	TerminalBypass string `json:",omitempty"`
	SystemBypass   string `json:",omitempty"`
}

// Normalized identifies the field to correct, including when the combined
// list would exceed the endpoint limit.
func (r BypassRules) Normalized() (BypassRules, BypassScope, error) {
	var err error
	if r.CommonBypass, err = NormalizeBypass(CommonBypass, r.CommonBypass); err != nil {
		return r, CommonBypass, err
	}
	if r.TerminalBypass, err = NormalizeBypass(TerminalBypass, r.TerminalBypass); err != nil {
		return r, TerminalBypass, err
	}
	if r.SystemBypass, err = NormalizeBypass(SystemBypass, r.SystemBypass); err != nil {
		return r, SystemBypass, err
	}
	for _, scope := range []BypassScope{TerminalBypass, SystemBypass} {
		if len(r.For(scope)) > maxBypassBytes {
			return r, scope, diag.New("bypass.combinedLength", "Shared and specific rules together exceed 16 KiB.")
		}
	}
	return r, "", nil
}

// For combines normalized rules in application order. Desktop wildcard
// suffixes use the leading-dot syntax in NO_PROXY.
func (r BypassRules) For(scope BypassScope) string {
	var shared []string
	for _, entry := range splitBypass(r.CommonBypass) {
		if !geoBypass(entry) {
			shared = append(shared, entry)
		}
	}
	common := strings.Join(shared, ",")
	switch scope {
	case TerminalBypass:
		return MergeBypass(strings.ReplaceAll(common, "*.", "."), r.TerminalBypass)
	case SystemBypass:
		return MergeBypass(common, r.SystemBypass)
	default:
		return r.CommonBypass
	}
}

func geoBypass(entry string) bool {
	return slices.Contains(strings.Split(ChinaBypass, ","), entry)
}

func BypassCount(list string) int {
	if list == "" {
		return 0
	}
	return strings.Count(list, ",") + 1
}

func (r BypassRules) Count() int {
	return BypassCount(r.CommonBypass) + BypassCount(r.TerminalBypass) + BypassCount(r.SystemBypass)
}

const maxBypassBytes = 16 * 1024

var domainLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// NormalizeBypass validates user input before it enters preferences or shell commands.
// Errors identify the entry by position so pasted credentials never enter diagnostics.
func NormalizeBypass(scope BypassScope, raw string) (string, error) {
	if scope != TerminalBypass && scope != SystemBypass && scope != CommonBypass {
		return "", diag.New("bypass.scope", "Unknown proxy bypass list")
	}
	if len(raw) > maxBypassBytes {
		return "", diag.New("bypass.length", "The bypass list exceeds 16 KiB.")
	}
	var entries []string
	for i, part := range splitBypass(raw) {
		entry := strings.ToLower(strings.TrimSpace(part))
		if entry == "" {
			continue
		}
		switch {
		case scope == CommonBypass && geoBypass(entry):
			// Keep the name. For omits it from the lists of other programs.
		case entry == "*" && scope != TerminalBypass:
			return "", diag.New("bypass.wildcard", "Entry %d uses a standalone * outside the terminal-specific rules.", i+1)
		case strings.Contains(entry, "://") || strings.Contains(entry, "@"):
			return "", diag.New("bypass.url", "Entry %d contains a URL or credentials. Enter only the destination host or network.", i+1)
		case strings.Contains(entry, "/"):
			prefix, err := netip.ParsePrefix(entry)
			if err != nil {
				return "", diag.New("bypass.network", "Entry %d needs a valid IP network and prefix length.", i+1)
			}
			entry = prefix.Masked().String()
		default:
			if addr, err := netip.ParseAddr(entry); err == nil && addr.Zone() == "" {
				entry = addr.String()
			} else if entry != "*" || scope != TerminalBypass {
				domain := strings.TrimPrefix(entry, ".")
				if strings.HasPrefix(entry, "*.") {
					domain = strings.TrimPrefix(entry, "*.")
					if scope == TerminalBypass {
						entry = "." + domain
					}
				}
				if !validDomain(domain) {
					return "", diag.New("bypass.host", "Entry %d needs a valid hostname, domain suffix, IP address or CIDR.", i+1)
				}
			}
		}
		entries = append(entries, entry)
	}
	return MergeBypass(strings.Join(entries, ",")), nil
}

func validDomain(domain string) bool {
	if len(domain) == 0 || len(domain) > 253 || strings.Trim(domain, "0123456789.") == "" {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if !domainLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func splitBypass(list string) []string {
	return strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' })
}

// MergeBypass mirrors the hooks: keep the first occurrence, in source order.
func MergeBypass(lists ...string) string {
	seen := make(map[string]bool)
	var entries []string
	for _, list := range lists {
		for _, part := range splitBypass(list) {
			entry := strings.TrimSpace(part)
			if entry != "" && !seen[entry] {
				entries = append(entries, entry)
				seen[entry] = true
			}
		}
	}
	return strings.Join(entries, ",")
}

func displayableBypass(entry string) bool {
	if entry == "*" || entry == "<local>" {
		return true
	}
	// Native settings and some terminal clients also accept a port suffix.
	if host, port, err := net.SplitHostPort(entry); err == nil {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 || host == "" {
			return false
		}
		entry = host
	}
	_, err := NormalizeBypass(SystemBypass, entry)
	return err == nil
}

// DisplayBypass omits unsafe externally supplied tokens without changing what the
// native backend preserves. The caller can mark an incomplete preview.
func DisplayBypass(lists ...string) (visible string, hidden bool) {
	var entries []string
	for _, list := range lists {
		for _, part := range splitBypass(list) {
			entry := strings.TrimSpace(part)
			if entry == "" {
				continue
			}
			if !displayableBypass(entry) {
				hidden = true
				continue
			}
			entries = append(entries, entry)
		}
	}
	return MergeBypass(strings.Join(entries, ",")), hidden
}
