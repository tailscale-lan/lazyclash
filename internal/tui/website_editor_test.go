package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
)

func finishWebsiteAction(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	for cmd != nil {
		switch msg := cmd().(type) {
		case websiteListSavedMsg, websiteChangeMsg:
			m, _ = update(m, msg)
			return m
		case tea.BatchMsg:
			cmd = msg[0]
		default:
			t.Fatalf("unexpected website action message %T", msg)
		}
	}
	t.Fatal("website action did not submit")
	return m
}

func TestWebsiteEditorKeepsFailedDraftAndFocusesAddedSite(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		b := &fakeBackend{snapshot: settingsTestSnapshot()}
		got := prefs.Website{Name: "Status", URL: "status.example"}
		added := prefs.Website{Name: got.Name, URL: "https://status.example/"}
		calls := 0
		b.addWebsite = func(_ context.Context, site prefs.Website) ([]prefs.Website, error) {
			calls++
			if site != got {
				t.Fatalf("incorrect draft: %+v", site)
			}
			if calls == 1 {
				return nil, errors.New("save failed")
			}
			return append(prefs.DefaultWebsites(), added), nil
		}
		m := ready(b)
		directionCleanup(t, &m)
		m.locale, m.width, m.height = i18n.New(language), 40, 16
		m.beginWebsiteEdit(prefs.Website{})
		m.layout()
		m, _ = update(m, special(tea.KeyEscape))
		if m.form != "" || m.focus != "website.add" || calls != 0 {
			t.Fatal("canceling Add should return to the plus button")
		}
		m.beginWebsiteEdit(prefs.Website{})
		m.layout()
		if m.form != "website-editor" || m.focus != "websiteEditor.address" || m.inputCursor() == nil {
			t.Fatalf("unexpected initial form focus %s/%s", m.form, m.focus)
		}
		m, _ = update(m, special(tea.KeyEnter))
		if m.focus != "websiteEditor.address" || !strings.Contains(ansi.Strip(m.screen), m.tr("websiteEditor.required")) {
			t.Fatal("blank address did not keep focus and explain the required input")
		}
		m, _ = update(m, paste("q"))
		m, _ = clickTarget(t, m, "websiteEditor.address.clear")
		if m.websiteEditor.address.Value() != "" || m.quitting {
			t.Fatal("failed to clear pasted text")
		}
		m, _ = update(m, tea.PasteMsg{Content: got.URL})
		m, _ = update(m, special(tea.KeyEnter))
		m, _ = update(m, tea.PasteMsg{Content: got.Name})
		var cmd tea.Cmd
		m, cmd = clickTarget(t, m, "websiteEditor.save")
		m = finishWebsiteAction(t, m, cmd)
		if m.form != "website-editor" || !strings.Contains(ansi.Strip(m.screen), "save failed") ||
			m.websiteEditor.address.Value() != got.URL || m.websiteEditor.name.Value() != got.Name || !slices.Equal(m.overview.Sites(), prefs.DefaultWebsites()) {
			t.Fatal("failed save lost the draft or changed the website list")
		}
		m, cmd = clickTarget(t, m, "websiteEditor.save")
		m = finishWebsiteAction(t, m, cmd)
		if m.form != "website-list" || m.focus != overview.WebsiteActionID(added) || !hasAction(m.targets, m.focus) || !slices.Contains(m.overview.Sites(), added) {
			t.Fatalf("new website did not receive focus in the full list: %s/%s", m.form, m.focus)
		}
	}
}

func TestWebsiteEditorCancelPrecedesSubmit(t *testing.T) {
	site := prefs.DefaultWebsites()[0]
	for _, operation := range []string{"add", "edit"} {
		t.Run(operation, func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
			directionCleanup(t, &m)
			m.width, m.height = 40, 16
			if operation == "add" {
				m.beginWebsiteEdit(prefs.Website{})
			} else {
				m.beginWebsiteEdit(site)
			}
			m.layout()
			cancel, action := findTarget(t, m, "websiteEditor.cancel"), findTarget(t, m, "websiteEditor.save")
			if cancel.Y != action.Y || cancel.X+cancel.W > action.X {
				t.Fatalf("expected Cancel to the left of the submit button: %+v, %+v", cancel, action)
			}
			m, _ = update(m, special(tea.KeyTab)) // Address to name.
			m, _ = update(m, special(tea.KeyTab))
			if m.focus != cancel.ID {
				t.Fatalf("first footer focus = %q, want %q", m.focus, cancel.ID)
			}
			m, _ = update(m, special(tea.KeyTab))
			if m.focus != action.ID {
				t.Fatalf("Tab from Cancel focused %q, want %q", m.focus, action.ID)
			}
			m, _ = update(m, shiftTab())
			if m.focus != cancel.ID {
				t.Fatalf("Shift+Tab from submit focused %q, want %q", m.focus, cancel.ID)
			}
		})
	}
}

func TestWebsiteEditorStaleSiteRestoresCurrentList(t *testing.T) {
	initial := prefs.DefaultWebsites()
	current := initial[1:]
	stale := diag.New("diagnostic.website.missing", "website was removed")
	b := &fakeBackend{snapshot: settingsTestSnapshot(),
		updateWebsite: func(context.Context, prefs.Website, prefs.Website) ([]prefs.Website, error) {
			return current, stale
		},
	}
	m := ready(b)
	m.locale = i18n.New(i18n.Chinese)
	directionCleanup(t, &m)
	m.beginWebsiteEdit(initial[0])
	m.layout()
	m, cmd := clickTarget(t, m, "websiteEditor.save")
	m = finishWebsiteAction(t, m, cmd)
	if m.form != "" || m.focus != overview.WebsiteActionID(current[0]) || !slices.Equal(m.overview.Sites(), current) {
		t.Fatal("stale edit did not restore the current list and focus")
	}
	if len(m.notification.Items) == 0 || m.notification.Items[0].Message != m.tr("diagnostic.website.missing") || m.notification.Items[0].Kind != "warning" {
		t.Fatal("stale edit did not explain the changed list")
	}
}

func TestWebsiteEditorUpdatesExistingNameAndURL(t *testing.T) {
	initial := prefs.DefaultWebsites()
	changed := prefs.Website{Name: "Work", URL: "https://work.example/"}
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	calls := 0
	b.updateWebsite = func(_ context.Context, original, replacement prefs.Website) ([]prefs.Website, error) {
		calls++
		if original != initial[1] || replacement != (prefs.Website{Name: changed.Name, URL: "Work.Example"}) {
			t.Fatalf("incorrect update %+v -> %+v", original, replacement)
		}
		// Another session moved the website before this edit acquired the lock.
		return []prefs.Website{initial[0], initial[2], changed}, nil
	}
	m := ready(b)
	directionCleanup(t, &m)
	m.width, m.height = 40, 16
	for _, cancel := range []bool{true, false} {
		m.beginWebsiteEdit(initial[1])
		m.layout()
		if m.form != "website-editor" || m.focus != "websiteEditor.address" || m.websiteEditor.address.Value() != initial[1].URL || m.websiteEditor.name.Value() != initial[1].Name || !strings.Contains(ansi.Strip(m.screen), m.tr("websiteEditor.edit")) {
			t.Fatal("existing site's editor did not open prefilled")
		}
		m, _ = clickTarget(t, m, "websiteEditor.address.clear")
		m, _ = update(m, paste("Work.Example"))
		m, _ = clickTarget(t, m, "websiteEditor.name.clear")
		m, _ = update(m, tea.PasteMsg{Content: changed.Name})
		if cancel {
			m, _ = update(m, special(tea.KeyEscape))
			if m.form != "" || m.focus != overview.WebsiteActionID(initial[1]) || !slices.Equal(m.overview.Sites(), initial) || calls != 0 {
				t.Fatal("cancel published draft or lost focus")
			}
		} else {
			var cmd tea.Cmd
			m, cmd = update(m, special(tea.KeyEnter))
			m = finishWebsiteAction(t, m, cmd)
			if calls != 1 || len(m.overview.Sites()) != 3 || m.overview.Sites()[2] != changed || m.form != "" || m.focus != overview.WebsiteActionID(changed) || !hasAction(m.targets, m.focus) {
				t.Fatal("edit did not focus the published website at its current position")
			}
		}
	}
}

func TestWebsiteEditorCancelsPendingSave(t *testing.T) {
	for _, tc := range []struct{ edit, committed bool }{{false, false}, {false, true}, {true, false}, {true, true}} {
		committed := tc.committed
		original := prefs.Website{}
		if tc.edit {
			original = prefs.DefaultWebsites()[0]
		}
		entered := make(chan struct{})
		added := prefs.Website{Name: "New", URL: "https://status.example/"}
		b := &fakeBackend{snapshot: settingsTestSnapshot()}
		publish := func(ctx context.Context, site prefs.Website) ([]prefs.Website, error) {
			if site != added {
				t.Errorf("incorrect draft: %+v", site)
			}
			close(entered)
			<-ctx.Done()
			if committed {
				sites := prefs.DefaultWebsites()
				if tc.edit {
					sites[0] = added
					return sites, nil
				}
				return append(sites, added), nil
			}
			return nil, ctx.Err()
		}
		b.addWebsite = publish
		b.updateWebsite = func(ctx context.Context, before, after prefs.Website) ([]prefs.Website, error) {
			if before != original {
				t.Errorf("submitted stale draft base %+v", before)
			}
			return publish(ctx, after)
		}
		m := ready(b)
		directionCleanup(t, &m)
		m.beginWebsiteEdit(original)
		m.layout()
		m.websiteEditor.address.SetValue(added.URL)
		m.websiteEditor.name.SetValue(added.Name)
		cmd := m.websiteEditorAction("websiteEditor.save")
		done := make(chan tea.Msg, 1)
		go func() { done <- cmd() }()
		<-entered
		m, _ = update(m, special(tea.KeyEscape))
		var msg tea.Msg
		select {
		case msg = <-done:
		case <-time.After(time.Second):
			t.Fatal("Escape did not cancel the blocked save")
		}
		m, _ = update(m, msg)
		if m.busy || committed != slices.Contains(m.overview.Sites(), added) {
			t.Fatal("editor ignored the result of a save racing with cancellation")
		}
		if committed && (m.form != "" || m.focus != overview.WebsiteActionID(added)) {
			t.Fatal("published save remained editable for duplicate submission")
		}
		if !committed && (m.form != "website-editor" || m.websiteEditor.address.Value() != added.URL || !strings.Contains(ansi.Strip(m.screen), m.tr("websiteEditor.notSaved"))) {
			t.Fatal("cancellation lost the draft or failed to acknowledge it")
		}
	}
}

func TestWebsiteEditorKeepsRulesAndFieldErrorsLocal(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
		m.locale, m.width, m.height = i18n.New(lang), 80, 24
		m.beginWebsiteEdit(prefs.Website{})
		m.layout()
		m, _ = update(m, special(tea.KeyF1))
		if m.tooltip.bounds.W == 0 || m.focus != "websiteEditor.address" {
			t.Fatal("no help for the site address")
		}
		m, _ = update(m, special(tea.KeyEsc), special(tea.KeyEnter))
		field := findTarget(t, m, "websiteEditor.address")
		if row := strings.Split(ansi.Strip(m.screen), "\n")[field.Y+field.H]; !strings.Contains(row, m.tr("websiteEditor.required")) {
			t.Fatalf("missing address error: %s", row)
		}
		m, _ = update(m, paste("example.invalid"), special(tea.KeyEnter), paste("Example"))
		for _, size := range [][2]int{{80, 24}, {32, 14}, {24, 11}} {
			m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			assertCanvas(t, m.screen, m.width, m.height)
			for _, key := range []string{"websiteEditor.format", "websiteEditor.hostname"} {
				if !strings.Contains(ansi.Strip(m.screen), m.tr(key)) {
					t.Fatalf("%v missing %s after typing", size, key)
				}
			}
			findTarget(t, m, "websiteEditor.save")
		}
	}
}
