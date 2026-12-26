package tui

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func acceptPathMatches(t *testing.T, m Model) Model {
	t.Helper()
	if !m.paths.Loading {
		t.Fatal("editing a local path did not schedule completion")
	}
	result := profiles.ReadPathMatches(m.paths.Query)
	result.Generation = m.paths.Generation
	m, _ = update(m, result)
	return m
}

func TestImportPathCompletionSelectsWithoutSubmittingAndNavigatesFolders(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "配置 folder")
	testutil.NoError(t, os.Mkdir(folder, 0700))
	file := filepath.Join(folder, "config no suffix")
	testutil.NoError(t, os.WriteFile(file, []byte("rules: ['MATCH,DIRECT']\n"), 0600))
	calls, imported := 0, ""
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}, add: func(_ context.Context, name, source string) error {
		calls++
		imported = source
		if name != "" {
			t.Fatal("local import assigned a custom name")
		}
		return nil
	}})
	m.page = "profiles"
	m.openForm()
	m, _ = update(m, tea.PasteMsg{Content: dir + "/配置"})
	m = acceptPathMatches(t, m)
	if !strings.Contains(ansi.Strip(m.View().Content), "配置 folder/") {
		t.Fatal("matching folder was not listed")
	}
	m, _ = update(m, special(tea.KeyTab))
	if m.input.Value() != folder+"/" || m.form != "source" || calls != 0 {
		t.Fatal("Tab did not complete the directory or submitted an import")
	}
	m = acceptPathMatches(t, m)
	m, _ = update(m, special(tea.KeyEnter))
	if m.form != "source" || calls != 0 {
		t.Fatal("Enter attempted to import a directory")
	}
	m, _ = update(m, special(tea.KeyTab))
	if m.input.Value() != file || calls != 0 {
		t.Fatal("file completion did not preserve spaces and Unicode")
	}
	m, cmd := update(m, special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if calls != 1 || imported != file || m.form != "" || m.failure != "" {
		t.Fatal("Enter did not explicitly import the completed file", imported, m.failure)
	}
}

func TestImportCompletionUsesSelectedMatchAndRejectsClosedResults(t *testing.T) {
	dir := completionDirectory(t)
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}})
	m.openForm()
	m, _ = update(m, tea.PasteMsg{Content: dir + "/config"})
	m = acceptPathMatches(t, m)
	m, _ = update(m, special(tea.KeyDown), special(tea.KeyTab))
	if m.input.Value() != filepath.Join(dir, "config no suffix") {
		t.Fatal("Tab did not use the selected file")
	}
	late := profiles.ReadPathMatches(m.paths.Query)
	late.Generation = m.paths.Generation
	m, _ = update(m, special(tea.KeyEsc))
	m, _ = update(m, late)
	if m.paths.Active || m.form != "" {
		t.Fatal("closed import accepted a late directory listing")
	}
}

func TestRelativePathImportResolvesBeforeCallingBackend(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "config.yaml")
	testutil.NoError(t, os.WriteFile(file, []byte("rules: ['MATCH,DIRECT']\n"), 0600))
	working, err := os.Getwd()
	testutil.NoError(t, err)
	relative, err := filepath.Rel(working, file)
	testutil.NoError(t, err)
	imports := 0
	m := ready(&fakeBackend{
		snapshot: app.Snapshot{Installed: true},
		add: func(_ context.Context, _, path string) error {
			imports++
			if path != file {
				t.Fatal("backend received an unresolved local path", path)
			}
			return nil
		},
	})
	m.openForm()
	m.input.SetValue(relative)
	m, cmd := update(m, special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if imports != 1 || m.failure != "" {
		t.Fatal("relative paths were not accepted", m.failure)
	}
}

func TestImportCompletionFitsNarrowAndShortTerminals(t *testing.T) {
	dir := completionDirectory(t)
	for _, size := range [][2]int{{120, 32}, {60, 20}, {30, 12}, {24, 7}, {20, 7}, {8, 4}} {
		m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}})
		m.openForm()
		m, _ = update(m, tea.PasteMsg{Content: dir + "/"})
		m = acceptPathMatches(t, m)
		m.failure = "Choose a configuration file"
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		assertCanvas(t, m.View().Content, size[0], size[1])
		assertRegions(t, m.targets, size[0], size[1])
		if size[0] >= 24 {
			findTarget(t, m, "import-input")
			if !strings.Contains(ansi.Strip(m.View().Content), "Esc") {
				t.Fatal("short import dialog lost its cancel hint")
			}
		}
	}
}
