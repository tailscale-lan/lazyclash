package tui

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func TestImportRequiresNonblankSource(t *testing.T) {
	importButton := func(m Model) string {
		return "[" + m.tr("profiles.add") + "]"
	}
	for _, width := range []int{60, 160} {
		m := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, width, 32)
		m.noColor = true
		m.activate("profiles.url")
		m, _ = update(m, paste("　 "), special(tea.KeyEnter))
		if m.busy || m.profilesUI.URLError != "" || hasAction(m.targets, "profiles.add") ||
			strings.Contains(strings.ReplaceAll(ansi.Strip(m.screen), " ", ""), importButton(m)) {
			t.Fatal("whitespace enabled submission or produced a validation error")
		}
		m.focus = "profiles.url.paste"
		m, _ = update(m, special(tea.KeyTab))
		assertFocus(t, m, "profiles.create")

		m.activate("profiles.url")
		m, _ = update(m, paste("/tmp/profile.yaml"))
		if !hasAction(m.targets, "profiles.add") || !strings.Contains(strings.ReplaceAll(ansi.Strip(m.screen), " ", ""), importButton(m)) {
			t.Fatal("entering a path did not enable Import")
		}
		m, _ = clickTarget(t, m, "profiles.url.clear")
		if hasAction(m.targets, "profiles.add") || !hasAction(m.targets, "profiles.create") {
			t.Fatal("clearing the field did not leave only New available")
		}
	}
}

func TestImportToolbarKeepsItsPositionsAndCancels(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{24, 28, 48, 80, 100, 160} {
			t.Run(fmt.Sprintf("%s/%d", language, width), func(t *testing.T) {
				m := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, width, 32)
				m.locale = i18n.New(language)
				const source = "/tmp/office.yaml"
				m.profilesUI.URL.SetValue(source)
				m.layout()
				add := findTarget(t, m, "profiles.add")
				newButton := findTarget(t, m, "profiles.create")
				paste := findTarget(t, m, "profiles.url.paste")
				cancelSlot := paste
				cancelSlot.ID, cancelSlot.Tooltip = profiles.CancelImportID, layout.Tooltip{} // Cancel has a text label.
				m, cmd := click(m, add)
				textAt := func(hit layout.Region) string {
					line := strings.Split(m.screen, "\n")[hit.Y]
					return ansi.Strip(ansi.Cut(line, hit.X, hit.X+hit.W))
				}
				if !strings.Contains(textAt(add), "⠋ "+m.tr("profiles.importing")) ||
					!strings.Contains(textAt(newButton), m.tr("profiles.create")) {
					t.Fatalf("busy labels moved: import %q, new %q", textAt(add), textAt(newButton))
				}
				cancel := findTarget(t, m, profiles.CancelImportID)
				if cancel != cancelSlot || !strings.Contains(textAt(cancel), m.tr("profiles.create_cancel")) {
					t.Fatalf("cancel did not replace paste in place: %+v, want %+v", cancel, cancelSlot)
				}
				for _, id := range []string{"profiles.add", "profiles.create", "profiles.url.paste", "profiles.url.clear"} {
					if hasAction(m.targets, id) {
						t.Fatalf("busy control %s is actionable", id)
					}
				}
				job := m.id
				m, _ = click(m, add)
				m, _ = click(m, newButton)
				m, _ = update(m, m.spinner.Tick())
				if !strings.Contains(textAt(add), "⠙ "+m.tr("profiles.importing")) || m.id != job || m.opCtx.Err() != nil || m.form != "" {
					t.Fatal("repeated clicks or the next spinner frame changed the running import")
				}
				if language == i18n.Chinese {
					m, _ = click(m, cancel)
				} else {
					m, _ = update(m, special(tea.KeyEscape))
				}
				if m.opCtx.Err() != context.Canceled {
					t.Fatal("import did not receive cancellation")
				}
				m = finishProfileJob(t, m, cmd)
				if m.busy || m.profilesUI.URL.Value() != source || findTarget(t, m, "profiles.url.paste") != paste ||
					findTarget(t, m, "profiles.add") != add || findTarget(t, m, "profiles.create") != newButton {
					t.Fatal("cancellation did not restore the draft and original toolbar")
				}
			})
		}
	}
}

func TestProfileAddressValidationStaysWithEditableInput(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, source := range []string{"1243", "ftp://example.com/sub", "https://", "https://example.com/%zz"} {
			t.Run(language+"/"+source, func(t *testing.T) {
				calls := 0
				m := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}, add: func(context.Context, string, string) error {
					calls++
					return nil
				}}, 120, 32)
				m.locale = i18n.New(language)
				m.profilesUI.URL.SetValue(source)
				m.focus = "profiles.add"
				m, _ = update(m, special(tea.KeyEnter))
				if calls != 0 || m.busy || m.failure != "" || m.profilesUI.URLError == "" || m.profilesUI.URL.Value() != source {
					t.Fatal("invalid address escaped local validation or discarded its input", m.failure, m.profilesUI.URLError)
				}
				if m.focus != "profiles.url" || !m.profilesUI.Editing {
					t.Fatal("invalid input is not ready for correction")
				}
				body, _ := bodyText(m.profileBlock(86))
				if !strings.Contains(strings.Join(strings.Fields(ansi.Strip(body)), " "), m.profilesUI.URLError) {
					t.Fatal("local validation was not rendered beside the URL")
				}
				m, _ = update(m, paste("a"))
				if m.profilesUI.URLError != "" {
					t.Fatal("editing left the previous validation issue visible")
				}
			})
		}
	}
}

func TestProfileAddressValidationLeavesToolbarTargetsAccurate(t *testing.T) {
	for _, width := range []int{18, 25, 40, 69, 70, 86, 112} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, max(40, width), 24)
			m.profilesUI.URL.SetValue("1243")
			m.beginProfileURLImport()
			block := m.profileView().Toolbar(width)
			for _, line := range block.Lines {
				if ansi.StringWidth(line) > width {
					t.Fatalf("validation overflowed toolbar: %q", ansi.Strip(line))
				}
			}
			for _, hit := range block.Targets {
				if hit.X < 0 || hit.Y < 0 || hit.X+hit.W > width || hit.Y+hit.H > len(block.Lines) {
					t.Fatalf("validation invalidated toolbar hit region: %+v", hit)
				}
				if hit.ID == "profiles.add" && !strings.Contains(ansi.Strip(ansi.Cut(block.Lines[hit.Y], hit.X, hit.X+hit.W)), m.tr("profiles.add")) {
					t.Fatal("Import hit region no longer matches its rendered row")
				}
			}
		})
	}
}

func TestProfileAddressValidationClearsWhenLeavingPage(t *testing.T) {
	m := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, 120, 32)
	m.profilesUI.URL.SetValue("1243")
	m.beginProfileURLImport()
	m.navigate("settings")
	m.reconcileProfiles()
	if m.profilesUI.URLError != "" || m.profilesUI.URL.Value() != "1243" {
		t.Fatal("navigation carried local validation to another page or discarded the draft")
	}
}

func TestNormalizeProfileSource(t *testing.T) {
	for _, source := range []string{"https://example.com/sub?token=private", "http://localhost:8080/sub", "/tmp/config.yaml"} {
		if got, err := profile.NormalizeSource(" " + source + " "); err != nil || got != source {
			t.Errorf("valid source %q became %q: %v", source, got, err)
		}
	}
	for _, path := range []string{"配置 folder/文件", "file", "./1243", "../config.yml", "./file#?%20"} {
		want, err := filepath.Abs(path)
		testutil.NoError(t, err)
		if got, err := profile.NormalizeSource(path); err != nil || got != want {
			t.Errorf("path %q became %q, want %q: %v", path, got, want, err)
		}
	}
	for _, source := range []string{" ", "~someone/file", "https://", "http:/bad", "https://example.com/%zz", "1243", "ftp://example.com/sub"} {
		if _, err := profile.NormalizeSource(source); err == nil {
			t.Errorf("accepted invalid source %q", source)
		}
	}
}

func TestProfileSourceAcrossImportForms(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, entry := range []string{"toolbar", "new", "source", "settings"} {
		t.Run(entry, func(t *testing.T) {
			var saved string
			b := &fakeBackend{
				snapshot:            app.Snapshot{Installed: true, Profiles: []string{"p"}, ProfileDetails: []app.ProfileInfo{{ID: "p", Name: "Example"}}},
				add:                 func(_ context.Context, _, address string) error { saved = address; return nil },
				saveProfileSettings: func(_ context.Context, values app.ProfileSettings) error { saved = values.Address; return nil },
			}
			m := profileInteractionsModel(b, 120, 32)
			switch entry {
			case "toolbar":
				m.activate("profiles.url")
			case "new":
				m.openProfileCreate()
			case "source":
				m.openForm()
			case "settings":
				m = openSettingsForTest(t, m, "p")
				m.profileCreateSetField(profileCreateSource)
			}
			for _, invalid := range []string{"ftp://example.org/file", "1243"} {
				m, _ = update(m, tea.PasteMsg{Content: invalid})
				m, _ = update(m, special(tea.KeyEnter))
				if m.busy || saved != "" || (m.failure == "" && m.profilesUI.URLError == "") {
					t.Fatal("invalid source bypassed local validation")
				}
				m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
			}
			m, _ = update(m, paste("~/配置 folder/文件"))
			m, cmd := update(m, special(tea.KeyEnter))
			finishProfileJob(t, m, cmd)
			if saved != filepath.Join(home, "配置 folder/文件") {
				t.Fatalf("backend received %q instead of the expanded path", saved)
			}
		})
	}
}
