package profile

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/version"
)

// IsRemoteSource reports whether the address uses a supported HTTP scheme.
func IsRemoteSource(address string) bool {
	return strings.HasPrefix(address, "https://") || strings.HasPrefix(address, "http://")
}

func DefaultSourceUserAgent() string { return "lazyclash/" + version.Current + " (clash.meta)" }

// SourceUserAgent returns the optional request header for a remote source.
// A local file has no HTTP request options to retain.
func SourceUserAgent(address, value string) (string, error) {
	if !IsRemoteSource(address) {
		return "", nil
	}
	return NormalizeUserAgent(value)
}

func NormalizeUserAgent(value string) (string, error) {
	if !utf8.ValidString(value) || strings.ContainsFunc(value, func(r rune) bool { return r != '\t' && unicode.IsControl(r) }) {
		return "", diag.New("diagnostic.source.invalidUserAgent", "User-Agent must be a valid single-line HTTP header value")
	}
	return strings.Trim(value, " \t"), nil
}

// NormalizeSource validates a subscription address typed by the user.
// Resolve relative filenames before storing them or starting a download.
func NormalizeSource(source string) (string, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return "", diag.New("profiles.source_required", "Subscription source is required")
	}
	if IsRemoteSource(source) {
		u, err := url.ParseRequestURI(source)
		if err != nil || u.Hostname() == "" {
			return "", diag.New("diagnostic.source.invalidURL", "invalid subscription URL")
		}
		return source, nil
	}
	// Check ambiguous input before filepath.Abs turns it into a plausible path.
	first, _, _ := strings.Cut(source, "/")
	if !filepath.IsAbs(source) && (strings.Contains(first, ":") || strings.Trim(source, "0123456789") == "") {
		return "", diag.New("profiles.source_invalid", "Enter an HTTP(S) URL or prefix the local path with ./")
	}
	return ResolvePath(source)
}

// ResolvePath expands local path input, including incomplete directory
// prefixes used for completion. Remote addresses pass through unchanged.
func ResolvePath(value string) (string, error) {
	value = strings.TrimSpace(value)
	if IsRemoteSource(value) {
		return value, nil
	}
	if value == "" {
		return "", diag.New("diagnostic.path_required", "enter a local file path")
	}
	if value == "~" || strings.HasPrefix(value, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", diag.New("diagnostic.home_not_found", "cannot locate your home directory")
		}
		value = filepath.Join(home, strings.TrimPrefix(value, "~"))
	} else if strings.HasPrefix(value, "~") {
		return "", diag.New("diagnostic.home_syntax", "unsupported home directory path syntax")
	}
	return filepath.Abs(value)
}
