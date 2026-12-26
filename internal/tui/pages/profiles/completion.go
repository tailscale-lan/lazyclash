package profiles

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	maxPathEntries = 4096
	MaxPathMatches = 200
)

type PathMatch struct {
	Path, Label string
	Directory   bool
}

type PathMatchesMsg struct {
	Generation uint64
	query      string
	Matches    []PathMatch
	limited    bool
	Problem    string
}

// Bubbles textinput owns editing. This companion supplies asynchronous local
// directory matches and a bounded list, which its inline suggestions cannot.
type Completion struct {
	Generation uint64
	Query      string
	Matches    []PathMatch
	Index      int
	Active     bool
	Loading    bool
	Limited    bool
	problem    string
}

func (p *Completion) Reset() {
	*p = Completion{Generation: p.Generation + 1}
}

func (p *Completion) Request(value string) tea.Cmd {
	value = strings.TrimSpace(value)
	if p.Query == value && p.Active {
		return nil
	}
	p.Reset()
	if value == "" || strings.Contains(value, "://") {
		return nil
	}
	p.Query, p.Active, p.Loading = value, true, true
	generation := p.Generation
	return func() tea.Msg {
		result := ReadPathMatches(value)
		result.Generation = generation
		return result
	}
}

func (p *Completion) Accept(msg PathMatchesMsg) bool {
	if !p.Active || p.Generation != msg.Generation || p.Query != msg.query {
		return false
	}
	p.Matches, p.Limited, p.problem = msg.Matches, msg.limited, msg.Problem
	p.Loading, p.Index = false, 0
	return true
}

func (p *Completion) Move(delta int) {
	if len(p.Matches) > 0 {
		p.Index = min(max(0, p.Index+delta), len(p.Matches)-1)
	}
}

func (p Completion) SelectedPath() (string, bool) {
	if !p.Active || p.Loading || p.Index < 0 || p.Index >= len(p.Matches) {
		return "", false
	}
	return p.Matches[p.Index].Path, true
}

func (p Completion) View(width, rows int, locales ...i18n.Localizer) []string {
	var locale i18n.Localizer
	if len(locales) > 0 {
		locale = locales[0]
	}
	if !p.Active || width < 1 || rows < 1 {
		return nil
	}
	status := ""
	switch {
	case p.Loading:
		status = locale.T("path.finding")
	case p.problem != "":
		status = locale.Detail(p.problem)
	case len(p.Matches) == 0:
		status = locale.T("path.no_matches")
	}
	if status != "" {
		return []string{theme.Render(layout.Crop(status, width), theme.Muted, theme.ModalBackground, false)}
	}
	count := min(rows, len(p.Matches))
	showCount := rows > 1 && (len(p.Matches) > rows || p.Limited)
	if showCount {
		count = min(rows-1, len(p.Matches))
	}
	start := max(0, p.Index-count+1)
	lines := make([]string, 0, rows)
	for i := start; i < min(start+count, len(p.Matches)); i++ {
		match := p.Matches[i]
		prefix, foreground, background := "  ", theme.Foreground, theme.ModalBackground
		if match.Directory {
			foreground = theme.Accent
		}
		if i == p.Index {
			foreground, background = theme.SelectionForeground, theme.SelectionBackground
			prefix = theme.Render(widget.IconFocus+" ", theme.Focus, background, false)
		}
		lines = append(lines, theme.Render(layout.Pad(prefix+match.Label, width), foreground, background, false))
	}
	if showCount {
		label := locale.T("path.matches", len(p.Matches))
		if p.Limited {
			label = locale.T("path.more_entries")
		}
		lines = append(lines, theme.Render(layout.Crop(label, width), theme.Muted, theme.ModalBackground, false))
	}
	return lines
}

func ReadPathMatches(value string) PathMatchesMsg {
	result := PathMatchesMsg{query: value}
	if value == "~" {
		value = "~/"
	}
	prefix, name := filepath.Split(value)
	dir, err := profile.ResolvePath(prefix)
	if prefix == "" {
		dir, err = filepath.Abs(".")
	}
	if err != nil {
		result.Problem = err.Error()
		return result
	}
	if strings.HasPrefix(value, "~") && !strings.HasPrefix(value, "~/") {
		result.Problem = "Unsupported home directory path syntax"
		return result
	}
	file, err := os.Open(dir)
	if err != nil {
		result.Problem = pathReadProblem(err)
		return result
	}
	defer file.Close()
	var scanned int
	for scanned < maxPathEntries {
		entries, readErr := file.ReadDir(min(256, maxPathEntries-scanned))
		scanned += len(entries)
		for _, entry := range entries {
			label := entry.Name()
			if !strings.HasPrefix(label, name) || (!strings.HasPrefix(name, ".") && strings.HasPrefix(label, ".")) || strings.ContainsFunc(label, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
				continue
			}
			// The import store accepts ordinary files; special entries and
			// symlinks are not offered as configurations to select.
			if !entry.IsDir() && !entry.Type().IsRegular() {
				continue
			}
			if entry.IsDir() {
				label += string(filepath.Separator)
			}
			result.Matches = append(result.Matches, PathMatch{Path: prefix + label, Label: label, Directory: entry.IsDir()})
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				result.Problem = pathReadProblem(readErr)
				result.Matches = nil
			}
			break
		}
	}
	result.limited = scanned == maxPathEntries
	sort.Slice(result.Matches, func(i, j int) bool {
		if result.Matches[i].Directory != result.Matches[j].Directory {
			return result.Matches[i].Directory
		}
		return result.Matches[i].Label < result.Matches[j].Label
	})
	if len(result.Matches) > MaxPathMatches {
		result.Matches, result.limited = result.Matches[:MaxPathMatches], true
	}
	return result
}

func pathReadProblem(err error) string {
	if errors.Is(err, os.ErrNotExist) {
		return "Directory not found"
	}
	return "Cannot read this directory"
}
