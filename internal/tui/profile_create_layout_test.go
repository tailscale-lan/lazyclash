package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func TestProfileFormsShareFieldAndActionLayout(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			var createWidth int
			for _, form := range []string{"profile-create", "profile-settings"} {
				t.Logf("checking %s", form)
				m := profilesPreview(false)
				m.locale, m.width, m.height = i18n.New(language), 160, 45
				title := m.tr("profiles.create_title")
				if form == "profile-create" {
					m.openProfileCreate()
				} else {
					m = openSettingsForTest(t, m, "Everyday")
					title = m.tr("profile_settings.title")
				}
				m.profileDialogs.fields.source.SetValue("https://example.invalid/sub")
				m.layout()
				source := findTarget(t, m, "profile-create.source")
				description := findTarget(t, m, "profile-create.description")
				right := source.X + source.W
				fields := []string{"profile-create.name", description.ID, source.ID, "profile-create.user-agent"}
				sourceLabel := "profile_settings.address"
				descriptionLabel, agentLabel := m.tr("profiles.description"), "User-Agent"
				nextY := 0
				for _, id := range fields {
					field := findTarget(t, m, id)
					if field.X != source.X || field.W != source.W || field.Y < nextY {
						t.Fatalf("editor did not occupy its full row in visual order: %+v, minimum Y %d", field, nextY)
					}
					nextY = field.Y + field.H
				}
				if form == "profile-create" {
					createWidth = source.W
				} else if source.W != createWidth {
					t.Fatalf("settings field width %d differs from creation width %d", source.W, createWidth)
				}
				save := findTarget(t, m, "profile-create.save")
				cancel := findTarget(t, m, "profile-create.cancel")
				if save.Y != cancel.Y || save.X+save.W != right {
					t.Fatalf("primary action did not end the footer row: %+v / %+v", cancel, save)
				}
				if cancel.X+cancel.W != save.X {
					t.Fatalf("unexpected button before submit: %+v / %+v", cancel, save)
				}

				view, _ := m.renderProfileForm("")
				rows := strings.Split(ansi.Strip(view), "\n")
				titleY := slices.IndexFunc(rows, func(row string) bool { return strings.TrimSpace(row) == title })
				if titleY < 0 || !strings.HasPrefix(strings.TrimSpace(rows[source.Y-1]), m.tr(sourceLabel)+" ⓘ") {
					t.Fatalf("missing title or source help:\n%s", ansi.Strip(view))
				}
				agent := findTarget(t, m, "profile-create.user-agent")
				name := findTarget(t, m, "profile-create.name")
				if !strings.HasPrefix(strings.TrimSpace(rows[name.Y-1]), m.tr("profile_settings.name")+" ") ||
					!strings.Contains(rows[name.Y-1], "128") || !strings.HasPrefix(strings.TrimSpace(rows[description.Y-1]), descriptionLabel+" ") ||
					!strings.Contains(rows[description.Y-1], "512") || !strings.HasPrefix(strings.TrimSpace(rows[agent.Y-1]), agentLabel+" ⓘ") ||
					!strings.HasSuffix(strings.TrimSpace(rows[agent.Y-1]), m.tr("profile_settings.agentRule")) {
					t.Fatalf("unexpected %s field headings: %q / %q", form, rows[description.Y-1], rows[agent.Y-1])
				}
				if form == "profile-create" && !strings.Contains(rows[name.Y+1], m.tr("profiles.create_name_placeholder")) {
					t.Fatal("New form lost the auto-name placeholder")
				}
				if !strings.Contains(rows[agent.Y+1], profile.DefaultSourceUserAgent()) {
					t.Fatal("missing the built-in User-Agent placeholder")
				}
				if strings.Contains(view, "Tab") || strings.Contains(view, "Esc") {
					t.Fatal("dialog repeats keyboard shortcuts from the global hint bar")
				}
				if !strings.Contains(rows[save.Y-1], "──") {
					t.Fatal("missing separator above the action bar")
				}
				screen := uv.NewScreenBuffer(m.width, m.height)
				uv.NewStyledString(m.View().Content).Draw(screen, screen.Bounds())
				for y := titleY; y < save.Y; y++ {
					for x := source.X; x < right; x++ {
						cell := screen.CellAt(x, y)
						if cell.Content == " " {
							want := cell.Style
							want.Bg = lipgloss.Color(modalBackground)
							if !cell.Style.Equal(&want) {
								t.Fatalf("blank cell at %d,%d lost the modal surface", x, y)
							}
						}
					}
				}
				m, _ = click(m, description)
				if m.focus != description.ID {
					t.Fatalf("clicking description focused %q", m.focus)
				}
				m, _ = click(m, cancel)
				if m.form != "" || m.busy {
					t.Fatal("clicking Cancel should dismiss the draft")
				}
			}
		})
	}
}

func TestProfileCreateShortWindowPlacesMatchesBelowSource(t *testing.T) {
	m := profilesPreview(false)
	m.width, m.height = 40, 16
	m.openProfileCreate()
	m.profileDialogs.fields.source.SetValue("~/sub")
	m.paths = profiles.Completion{Active: true, Index: 1, Matches: []profiles.PathMatch{{Label: "sub-a.yaml", Path: "~/sub-a.yaml"}, {Label: "sub-b.yaml", Path: "~/sub-b.yaml"}}}
	m.layout()
	source := findTarget(t, m, "profile-create.source")
	save := findTarget(t, m, "profile-create.save")
	rows := strings.Split(ansi.Strip(m.screen), "\n")
	firstMatch := source.Y + source.H
	if strings.TrimSpace(rows[source.Y-1]) != m.tr("profile_settings.local_path") {
		t.Fatal("New local subscription has the wrong source label")
	}
	if firstMatch >= save.Y || !strings.Contains(rows[firstMatch], ".yaml") || !strings.Contains(strings.Join(rows[firstMatch:save.Y], "\n"), "› sub-b.yaml") {
		t.Fatalf("short window hid the selected completion or the actions:\n%s", strings.Join(rows, "\n"))
	}
	for _, hit := range m.targets {
		if hit.ID == "profile-create.user-agent" {
			t.Fatal("local source retained a User-Agent field")
		}
	}
	m, _ = update(m, special(tea.KeyTab))
	if m.profileDialogs.fields.source.Value() != "~/sub-b.yaml" || m.focus != source.ID {
		t.Fatal("Tab did not complete the visible selection into the source field")
	}
}

func TestProfileCreateNarrowWindowStacksCompleteFields(t *testing.T) {
	m := profilesPreview(false)
	m.locale, m.width, m.height = i18n.New(i18n.Chinese), 36, 40
	m.openProfileCreate()
	m.layout()
	fields := []string{"profile-create.name", "profile-create.description", "profile-create.source", "profile-create.user-agent"}
	source := findTarget(t, m, fields[0])
	nextY := source.Y
	for _, id := range fields {
		hit := findTarget(t, m, id)
		if hit.X != source.X || hit.W != source.W || hit.Y < nextY {
			t.Fatalf("field %s did not stack across the available width: %+v", id, hit)
		}
		nextY = hit.Y + hit.H
	}

	m.profileCreateSetField(profileCreateName)
	m, _ = update(m, tea.WindowSizeMsg{Width: 36, Height: 14})
	save := findTarget(t, m, "profile-create.save")
	m, _ = update(m, special(tea.KeyPgDown))
	if hasAction(m.targets, source.ID) || findTarget(t, m, save.ID).Y != save.Y {
		t.Fatal("paging down should move the fields while keeping the action bar in place")
	}
	m, _ = update(m, special(tea.KeyPgUp))
	for _, id := range fields {
		focused := findTarget(t, m, id)
		if m.focus != id || m.View().Cursor == nil {
			t.Fatalf("short layout lost its active editor %s: %+v", id, focused)
		}
		edges := map[int]bool{}
		for _, hit := range m.targets {
			if !slices.Contains(fields, hit.ID) {
				continue
			}
			if hit.InputWidth == 0 {
				t.Fatalf("short layout exposed a clipped field while editing %s: %+v", id, hit)
			}
			edges[hit.Y], edges[hit.Y+hit.H-1] = true, true
		}
		for y, row := range strings.Split(ansi.Strip(m.screen), "\n") {
			frame := ansi.Cut(row, source.X, source.X+source.W)
			if (strings.HasPrefix(frame, "╭─") || strings.HasPrefix(frame, "╰─")) && !edges[y] {
				t.Fatalf("short layout painted a detached field border while editing %s: %q", id, frame)
			}
		}
		m, _ = update(m, special(tea.KeyTab))
	}
}

func TestProfileModalShortFieldKeepsRuleOrError(t *testing.T) {
	m := profilesPreview(false)
	m.openProfileCreate()
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		m.locale = i18n.New(lang)
		for _, invalid := range []bool{false, true} {
			m.failure, m.profileDialogs.fields.invalid = "", ""
			want := m.tr("profiles.source_rule")
			if invalid {
				want = "Invalid"
				m.profileSourceError(want)
			}
			field := m.profileFormField(profileCreateSource, 20, 4)
			if len(field.Lines) > 4 || !strings.Contains(ansi.Strip(field.Lines[len(field.Lines)-1]), want) {
				t.Fatalf("short field lost its feedback or overlapped the footer: %q", field.Lines)
			}
		}
	}
}

func TestProfileModalHelpProtectsPrivateSource(t *testing.T) {
	const secret = "private-draft-value"
	m := profilesPreview(true)
	m.width, m.height = 80, 24
	fields := &m.profileDialogs.fields
	fields.source.SetValue("https://example.invalid/" + secret)
	fields.privateDraft = true
	m.layout()
	for _, field := range []int{profileCreateDescription, profileCreateSource, profileCreateUserAgent, profileCreateProxyUpdates} {
		m, _ = update(m, special(tea.KeyTab))
		if field == profileCreateDescription {
			continue
		}
		id := profileCreateFieldID(field)
		icon := findTarget(t, m, layout.TooltipPrefix+id)
		m, _ = update(m, special(tea.KeyF1))
		if m.focus != id || m.tooltip.open != icon.ID || strings.Contains(ansi.Strip(m.screen), secret) {
			t.Fatalf("help for %s changed focus or revealed the private source", id)
		}
		m, _ = update(m, special(tea.KeyEsc))
		if m.form != "profile-settings" || m.tooltip.open != "" {
			t.Fatal("Escape closed the profile instead of its help")
		}
	}
	m.profileDialogs.fields.source.SetValue(secret)
	m, _ = clickTarget(t, m, "profile-create.save")
	source := findTarget(t, m, "profile-create.source")
	rows := strings.Split(ansi.Strip(m.screen), "\n")
	if m.focus != source.ID || m.failure == "" || !strings.Contains(rows[source.Y+source.H], m.failure) || strings.Contains(ansi.Strip(m.screen), secret) {
		t.Fatal("failed Save should put the error by the source without revealing it")
	}
}
