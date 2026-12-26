// Package termtext formats text for terminal display.
package termtext

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// WrapProxyAddress wraps a displayed client URI, optionally preceded by a row
// label. Localized placeholders such as "<LAN IP>" are part of the host.
func WrapProxyAddress(line string, width int) []string {
	if width <= 0 || ansi.StringWidth(line) <= width {
		return []string{line}
	}
	scheme, endpoint, ok := strings.Cut(line, "://")
	if !ok {
		return strings.Split(ansi.Hardwrap(line, width, true), "\n")
	}
	parts := []string{scheme + "://"}
	if at := strings.LastIndexByte(endpoint, '@'); at >= 0 {
		parts = append(parts, endpoint[:at+1])
		endpoint = endpoint[at+1:]
	}
	if port := strings.LastIndexByte(endpoint, ':'); port >= 0 && ansi.StringWidth(endpoint) > width {
		parts = append(parts, endpoint[:port], endpoint[port:])
	} else {
		parts = append(parts, endpoint)
	}
	lines := []string{""}
	for _, part := range parts {
		last := len(lines) - 1
		partWidth := ansi.StringWidth(part)
		switch {
		case ansi.StringWidth(lines[last])+partWidth <= width:
			lines[last] += part
		case partWidth <= width:
			lines = append(lines, part)
		default:
			wrapped := ansi.Hardwrap(lines[last]+part, width, true)
			lines = append(lines[:last], strings.Split(wrapped, "\n")...)
		}
	}
	return lines
}
