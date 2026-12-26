package providers

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
)

func TestBatchUpdatesOnlyEligibleMatches(t *testing.T) {
	for _, kind := range []Kind{Proxies, Rules} {
		for _, language := range []string{i18n.English, i18n.Chinese} {
			for _, width := range []int{24, 40, 160} {
				t.Run(fmt.Sprintf("%s/%s/%d", kind, language, width), func(t *testing.T) {
					m := providerFrame(t, kind)
					m.Locale = i18n.New(language)
					m.snapshot.Providers = []row{
						{Name: "hidden", VehicleType: "HTTP", updateable: true},
						{Name: "match_file", VehicleType: "File", updateable: true},
						{Name: "match_static", VehicleType: "Inline"},
						{Name: "match_remote", VehicleType: "HTTP", updateable: true},
					}
					view, hits := renderPanel(m, width, 16)
					if !hasAction(hits, "providers.all") || strings.Contains(ansi.Strip(view), "Can update") || strings.Contains(ansi.Strip(view), "可更新") {
						t.Fatalf("initial scope still showed an update-count hint: %q", ansi.Strip(view))
					}
					m.focusSearch()
					m.UpdateInput(tea.PasteMsg{Content: " MATCH_ "})
					view, hits = renderPanel(m, width, 16)
					assertCanvas(t, view, width, 16)
					assertRegions(t, hits, width, 16)
					if hasAction(hits, "providers.all") || !strings.Contains(ansi.Strip(view), m.title()) {
						t.Fatalf("filtered update action is misleading: %q", ansi.Strip(view))
					}
					target := findTarget(t, hits, "providers.matches")
					m.Key(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
					if m.Focus != target.ID || !strings.Contains(m.ContextHelp(), m.tr("providers.update_matches")) {
						t.Fatalf("Shift+Tab failed to identify matching update: %s %q", m.Focus, m.ContextHelp())
					}
					if m.Key(tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true}) != nil || m.activate("providers.all") != nil || m.activate("provider.update.hidden") != nil {
						t.Fatal("stale controls or a repeated key triggered an update")
					}
					var cmd tea.Cmd
					if kind == Proxies {
						cmd = m.Mouse(tea.MouseClickMsg{Button: tea.MouseLeft, X: target.X + 1, Y: target.Y}, hits)
					} else {
						cmd = m.Key(tea.KeyPressMsg{Code: tea.KeyEnter})
					}
					messages := providerMessages(cmd)
					if len(messages) != 2 || messages[0].(UpdateResult).name != "match_file" || messages[1].(UpdateResult).name != "match_remote" || len(m.queue) != 0 {
						t.Fatalf("batch selected the wrong sources: %+v", messages)
					}
					if m.activate("providers.matches") != nil {
						t.Fatal("a repeated batch enqueued duplicates")
					}
				})
			}
		}
	}
}

func TestBatchSkipsReadOnlyAndEmptyResults(t *testing.T) {
	for _, kind := range []Kind{Proxies, Rules} {
		m := providerFrame(t, kind)
		query := "Inline"
		if kind == Proxies {
			query = "Compatible"
		}
		for _, filter := range []string{query, "missing"} {
			m.search.SetValue(filter)
			m.reconcileSelection()
			m.Focus = "providers.all"
			view, hits := renderPanel(m, 80, 24)
			if hasAction(hits, "providers.all") || hasAction(hits, "providers.matches") || m.hasControl("providers.matches") {
				t.Fatalf("%s: no eligible results should disable the batch: %q", filter, ansi.Strip(view))
			}
			if m.activate("providers.matches") != nil || m.activate("providers.all") != nil || len(m.updates) != 0 {
				t.Fatal("an empty scope updated hidden sources")
			}
		}
		m.search.Reset()
		_, hits := renderPanel(m, 80, 24)
		if !hasAction(hits, "providers.all") || m.activate("providers.matches") != nil {
			t.Fatal("clearing a search promoted a stale matches action to update all")
		}
		renderPanel(m, 20, 7)
		m.Focus = "providers.all"
		if m.Key(tea.KeyPressMsg{Code: tea.KeyEnter}) != nil {
			t.Fatal("a batch button hidden by a resize remained active")
		}
	}
}
