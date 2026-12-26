package tui

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func completionDirectory(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, directory := range []string{"config folder", "配置目录", ".private-dir"} {
		testutil.NoError(t, os.Mkdir(filepath.Join(dir, directory), 0700))
	}
	for _, file := range []string{"config.yaml", "config no suffix", "配置.yml", ".private.yaml", "ignore.txt", "unsafe\x1b.yaml"} {
		testutil.NoError(t, os.WriteFile(filepath.Join(dir, file), []byte("rules: ['MATCH,DIRECT']\n"), 0600))
	}
	return dir
}

func TestPathCompletionMatchesDirectoriesFilesAndTypedPrefixes(t *testing.T) {
	dir := completionDirectory(t)
	for _, tc := range []struct {
		prefix string
		want   []string
	}{
		{"config", []string{"config folder/", "config no suffix", "config.yaml"}},
		{"配置", []string{"配置目录/", "配置.yml"}},
		{".private", []string{".private-dir/", ".private.yaml"}},
	} {
		query := dir + "/" + tc.prefix
		result := profiles.ReadPathMatches(query)
		if result.Problem != "" || len(result.Matches) != len(tc.want) {
			t.Fatalf("%s: unexpected matches: %+v", query, result)
		}
		for i, want := range tc.want {
			if result.Matches[i].Label != want || result.Matches[i].Path != dir+"/"+want {
				t.Fatalf("bad match %d: %+v; want %q", i, result.Matches[i], want)
			}
		}
	}
	result := profiles.ReadPathMatches(dir + "/")
	for _, match := range result.Matches {
		if strings.HasPrefix(match.Label, ".") || strings.Contains(match.Label, "\x1b") {
			t.Fatal("hidden or unsafe filename offered without a matching prefix", match)
		}
	}

	working, err := os.Getwd()
	testutil.NoError(t, err)
	relative, err := filepath.Rel(working, dir)
	testutil.NoError(t, err)
	result = profiles.ReadPathMatches(relative + "/config.y")
	if len(result.Matches) != 1 || result.Matches[0].Path != relative+"/config.yaml" {
		t.Fatal("relative completion did not preserve the typed path style", result)
	}
	home, err := os.UserHomeDir()
	testutil.NoError(t, err)
	homeRelative, err := filepath.Rel(home, dir)
	testutil.NoError(t, err)
	query := "~/" + homeRelative + "/config.y"
	result = profiles.ReadPathMatches(query)
	if len(result.Matches) != 1 || result.Matches[0].Path != "~/"+homeRelative+"/config.yaml" {
		t.Fatal("home-relative completion did not preserve its prefix", result)
	}
}

func TestPathCompletionIsAsynchronousAndDiscardsStaleResults(t *testing.T) {
	dir := completionDirectory(t)
	var completion profiles.Completion
	first := completion.Request(dir + "/config")
	if first == nil || !completion.Loading || len(completion.Matches) != 0 {
		t.Fatal("filesystem lookup did not return a command")
	}
	second := completion.Request(dir + "/配置")
	if completion.Accept(first().(profiles.PathMatchesMsg)) {
		t.Fatal("stale result replaced the active prefix")
	}
	if !completion.Accept(second().(profiles.PathMatchesMsg)) {
		t.Fatal("current result was discarded")
	}
	selected, ok := completion.SelectedPath()
	if !ok || selected != dir+"/配置目录/" {
		t.Fatal("first directory was not selected", selected)
	}
	completion.Move(1)
	selected, ok = completion.SelectedPath()
	if !ok || selected != dir+"/配置.yml" {
		t.Fatal("navigation did not select the file", selected)
	}
	if cmd := completion.Request(dir + "/配置"); cmd != nil {
		t.Fatal("unchanged prefix unnecessarily repeated a directory lookup")
	}
	completion.Reset()
	if completion.Accept(second().(profiles.PathMatchesMsg)) {
		t.Fatal("closed import accepted a pending result")
	}
	for _, query := range []string{"", "https://example.invalid/sub", "http://127.0.0.1/config"} {
		if cmd := completion.Request(query); cmd != nil || completion.Active {
			t.Fatal("URL or empty input initiated a directory lookup")
		}
	}
}

func TestPathCompletionReportsMissingDirectoryAndNoMatches(t *testing.T) {
	dir := completionDirectory(t)
	for _, tc := range []struct {
		query, want string
	}{
		{dir + "/missing/private-token/config", "Directory not found"},
		{dir + "/config.yaml/not-a-directory/", "Cannot read this directory"},
		{dir + "/nothing-matches", "No matching files or folders"},
		{"~other-user/config", "unsupported home directory path syntax"},
	} {
		var completion profiles.Completion
		cmd := completion.Request(tc.query)
		completion.Accept(cmd().(profiles.PathMatchesMsg))
		view := ansi.Strip(strings.Join(completion.View(100, 5), "\n"))
		if !strings.Contains(view, tc.want) || strings.Contains(view, "private-token") {
			t.Fatalf("unexpected path feedback: %q", view)
		}
	}
}

func TestPathCompletionBoundsLargeDirectoriesAndListGeometry(t *testing.T) {
	dir := t.TempDir()
	for index := range profiles.MaxPathMatches + 1 {
		testutil.NoError(t, os.WriteFile(filepath.Join(dir, fmt.Sprintf("file-%03d.yaml", index)), nil, 0600))
	}
	var completion profiles.Completion
	completion.Accept(completion.Request(dir + "/")().(profiles.PathMatchesMsg))
	if len(completion.Matches) != profiles.MaxPathMatches || !completion.Limited {
		t.Fatal("large directory was not bounded")
	}
	completion.Move(-1)
	if completion.Index != 0 {
		t.Fatal("Up wrapped to the last path")
	}
	completion.Move(profiles.MaxPathMatches - 1)
	completion.Move(1)
	if completion.Index != profiles.MaxPathMatches-1 {
		t.Fatal("Down wrapped to the first path")
	}
	for _, width := range []int{1, 8, 40} {
		for _, rows := range []int{1, 3, 5} {
			lines := completion.View(width, rows)
			if len(lines) > rows || len(lines) == 0 {
				t.Fatal("candidate list exceeded its height")
			}
			for _, line := range lines {
				if ansi.StringWidth(line) > width {
					t.Fatal("candidate list exceeded its width", width, line)
				}
			}
		}
	}
}

func TestPathCompletionFocusColorOnlyMarksTheCursor(t *testing.T) {
	p := profiles.Completion{Active: true, Matches: []profiles.PathMatch{{Label: "dir/", Directory: true}}}
	m := Model{width: 16, height: 2, screen: p.View(16, 2)[0]}
	cells := themeViewCells(m)
	cursor, label := cells.CellAt(0, 0), cells.CellAt(2, 0)
	if cursor.Content != "›" || label.Content != "d" {
		t.Fatalf("unexpected candidate: %q", ansi.Strip(m.screen))
	}
	expectThemeColor(t, "path cursor", cursor.Style.Fg, theme.Focus)
	expectThemeColor(t, "path label", label.Style.Fg, theme.SelectionForeground)
	expectThemeColor(t, "path highlight", label.Style.Bg, theme.SelectionBackground)
}

func TestResolveLocalPathPreservesURLsAndExpandsLocalPaths(t *testing.T) {
	home, err := os.UserHomeDir()
	testutil.NoError(t, err)
	working, err := os.Getwd()
	testutil.NoError(t, err)
	for _, tc := range []struct{ input, want string }{
		{"~/配置 folder/config.yaml", filepath.Join(home, "配置 folder/config.yaml")},
		{"~", home},
		{"./config.yaml", filepath.Join(working, "config.yaml")},
		{"../config.yml", filepath.Join(filepath.Dir(working), "config.yml")},
		{"https://example.invalid/sub?token=private#fragment", "https://example.invalid/sub?token=private#fragment"},
	} {
		got, err := profile.ResolvePath(tc.input)
		if err != nil || got != tc.want {
			t.Fatal("unexpected path resolution", tc.input, got, err)
		}
	}
	if _, err := profile.ResolvePath("~other-user/config.yaml"); err == nil {
		t.Fatal("unsupported home notation was silently treated as a filename")
	}
}
