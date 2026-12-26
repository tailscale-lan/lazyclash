// Package selfupdate checks and installs stable lazyclash client releases.
package selfupdate

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/version"
)

const (
	endpoint     = "https://api.github.com/repos/" + version.Repository + "/releases/latest"
	releasePage  = version.ProjectURL + "/releases/tag/"
	checkTimeout = 8 * time.Second
	maxResponse  = 1 << 20
	maxNoteLines = 8
	maxNoteRunes = 560
)

type Status string

const (
	Unavailable     Status = "unavailable"
	NoStableRelease Status = "no-stable-release"
	RateLimited     Status = "rate-limited"
	Malformed       Status = "malformed"
	NotComparable   Status = "incomparable"
	Current         Status = "current"
	Ahead           Status = "ahead"
	Newer           Status = "available"
)

type Result struct {
	Status         Status `json:"status"`
	CurrentVersion string `json:"installedVersion"`
	Latest         string `json:"latestVersion,omitempty"`
	Notes          string `json:"notes,omitempty"`
	URL            string `json:"url,omitempty"`
	Source         string `json:"source"`
	Command        string `json:"command,omitempty"`
	CanInstall     bool   `json:"canInstall"`
}

// Check uses the selected download route for public release metadata only.
// Links shown to the user always point to the official GitHub release.
func Check(ctx context.Context, current string, cfg download.Config) Result {
	if !version.IsStable(current) {
		return Result{Status: NotComparable}
	}
	source, err := cfg.URL(endpoint)
	if err != nil {
		return Result{Status: Unavailable}
	}
	client, err := download.NewClient(cfg, checkTimeout)
	if err != nil {
		return Result{Status: Unavailable}
	}
	defer client.CloseIdleConnections()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return check(ctx, current, source, client)
}

func check(ctx context.Context, current, source string, client *http.Client) Result {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return Result{Status: Unavailable}
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "lazyclash")
	resp, err := client.Do(req)
	if err != nil {
		return Result{Status: Unavailable}
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		// A mirror may not support the releases API at all.
		if source != endpoint {
			return Result{Status: Unavailable}
		}
		return Result{Status: NoStableRelease}
	case http.StatusTooManyRequests:
		return Result{Status: RateLimited}
	case http.StatusForbidden:
		if resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != "" {
			return Result{Status: RateLimited}
		}
		return Result{Status: Unavailable}
	case http.StatusOK:
	default:
		return Result{Status: Unavailable}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return Result{Status: Unavailable}
	}
	var release struct {
		Tag        string `json:"tag_name"`
		Body       string `json:"body"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if len(body) > maxResponse || json.Unmarshal(body, &release) != nil || release.Draft || release.Prerelease {
		return Result{Status: Malformed}
	}
	switch compareStable(current, release.Tag) {
	case NotComparable:
		return Result{Status: Malformed}
	case Newer:
		return Result{Status: Newer, Latest: release.Tag, Notes: shortNotes(release.Body),
			URL: releasePage + url.PathEscape(release.Tag)}
	case Ahead:
		return Result{Status: Ahead, Latest: release.Tag}
	default:
		return Result{Status: Current, Latest: release.Tag}
	}
}

func compareStable(current, latest string) Status {
	order, ok := version.CompareStable(current, latest)
	switch {
	case !ok:
		return NotComparable
	case order < 0:
		return Newer
	case order > 0:
		return Ahead
	default:
		return Current
	}
}

// Do not interpret Markdown or allow release metadata to emit terminal
// escapes, control characters, bidi overrides, or invisible format controls.
func shortNotes(body string) string {
	body = ansi.Strip(strings.ReplaceAll(body, "\r\n", "\n"))
	body = strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case r == '\n':
			return r
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		case unicode.IsSpace(r):
			return ' '
		}
		return r
	}, body)
	lines := make([]string, 0, maxNoteLines)
	count := 0
	for line := range strings.SplitSeq(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(lines) == maxNoteLines {
			return strings.Join(lines, "\n") + "…"
		}
		for i := range line {
			if count == maxNoteRunes {
				lines = append(lines, strings.TrimRightFunc(line[:i], unicode.IsSpace)+"…")
				return strings.Join(lines, "\n")
			}
			count++
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}
