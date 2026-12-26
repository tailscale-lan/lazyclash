// Package sharelink converts pasted node links into Mihomo proxy entries.
// It neither resolves hosts nor connects to a node.
package sharelink

import (
	"encoding/base64"
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// LineError identifies the first bad line without exposing its contents.
// Line is one-based, or zero for an empty input or an input over the size limit.
type LineError struct {
	Line int
	Kind string // scheme, invalid, empty, or option
}

func (e *LineError) Error() string {
	switch e.Kind {
	case "empty":
		return "no node links"
	case "scheme":
		return fmt.Sprintf("unsupported node link scheme on line %d", e.Line)
	case "option":
		return fmt.Sprintf("unsupported node link option on line %d", e.Line)
	default:
		if e.Line == 0 {
			return "invalid node link input"
		}
		return fmt.Sprintf("invalid node link on line %d", e.Line)
	}
}

const maxInputBytes = 8 << 20

// Parse accepts one link per nonempty line, optionally wrapped together in
// Base64. If one link fails, no entries are returned; callers can stage the
// whole batch only after successful conversion.
func Parse(raw string) ([]map[string]any, error) {
	if len(raw) > maxInputBytes || !utf8.ValidString(raw) {
		return nil, &LineError{Kind: "invalid"}
	}
	raw = strings.TrimPrefix(raw, "\ufeff")
	if !strings.Contains(raw, "://") {
		if decoded, ok := decodeBase64(raw); ok && utf8.Valid(decoded) {
			raw = strings.TrimPrefix(string(decoded), "\ufeff")
		}
	}
	var nodes []map[string]any
	lineNumber := 0
	for rawLine := range strings.SplitSeq(raw, "\n") {
		lineNumber++
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		node, failure := parseLine(line)
		if failure != "" {
			return nil, &LineError{Line: lineNumber, Kind: failure}
		}
		nodes = append(nodes, node)
	}
	if len(nodes) == 0 {
		return nil, &LineError{Kind: "empty"}
	}
	return nodes, nil
}

func parseLine(line string) (map[string]any, string) {
	prefix, rest, ok := strings.Cut(line, "://")
	if !ok || rest == "" || prefix == "" || strings.ContainsFunc(line, unicode.IsControl) {
		return nil, "invalid"
	}
	scheme := strings.ToLower(prefix)
	line = scheme + "://" + rest
	switch scheme {
	case "ss":
		return parseSS(line)
	case "ssr":
		return parseSSR(line)
	case "vmess":
		return parseVMess(line)
	case "vless":
		return parseVLESS(line)
	case "hysteria", "hysteria2", "tuic", "wireguard", "anytls":
		return parseTransportLink(line, scheme)
	case "hy", "hy2", "wg":
		canonical := map[string]string{"hy": "hysteria", "hy2": "hysteria2", "wg": "wireguard"}[scheme]
		return parseTransportLink(line, canonical)
	case "http", "https", "socks", "socks5", "trojan":
	default:
		return nil, "scheme"
	}
	u, err := url.Parse(line)
	if err != nil || u.Opaque != "" || (u.Path != "" && u.Path != "/") {
		return nil, "invalid"
	}
	if scheme == "trojan" {
		return parseTrojan(u)
	}
	return parseForwardProxy(u, scheme)
}

func decodeBase64(raw string) ([]byte, bool) {
	raw = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, raw)
	if raw == "" {
		return nil, false
	}
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if result, err := encoding.DecodeString(raw); err == nil {
			return result, true
		}
	}
	return nil, false
}

func validName(value string) bool {
	return strings.TrimSpace(value) != "" && utf8.ValidString(value) && !strings.ContainsFunc(value, unicode.IsControl)
}

func validPort(raw string) (int, bool) {
	port, err := strconv.Atoi(raw)
	return port, err == nil && port > 0 && port <= 65535
}

func linkEndpoint(u *url.URL, kind string, fallbackPort int) (map[string]any, string) {
	server := u.Hostname()
	if server == "" || !utf8.ValidString(server) || strings.ContainsFunc(server, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return nil, "invalid"
	}
	if bracketed := strings.HasPrefix(u.Host, "["); bracketed || strings.ContainsRune(server, ':') {
		if ip, err := netip.ParseAddr(server); err != nil || !ip.Is6() || !bracketed {
			return nil, "invalid"
		}
	}
	port, ok := validPort(u.Port())
	if !ok {
		if u.Port() != "" || strings.HasSuffix(u.Host, ":") || fallbackPort == 0 {
			return nil, "invalid"
		}
		port = fallbackPort
	}
	name := u.Fragment
	if name == "" {
		name = u.Host
	}
	if !validName(name) {
		return nil, "invalid"
	}
	return map[string]any{"name": name, "type": kind, "server": server, "port": port}, ""
}
