package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func TestWorkspaceDiagnosticCountStaysWithConfigurationPreview(t *testing.T) {
	for _, width := range []int{132, 80} {
		m, b := customizationFixtureModel(t)
		m.locale = i18n.New(i18n.Chinese)
		b.saved.Documents.Rules = "append: ['DOMAIN,after-match.invalid,DIRECT']\n"
		b.saved.ProfileOverride, b.saved.HasProfileOverride = []byte("log-level: info\n"), true
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 24})
		m.finishCustomization(t, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))

		c := &m.profileDialogs.customization
		c.Draft.View.Notices = []mihomo.EditNotice{{Path: "rules", Code: "test.notice", Message: "aggregate notice fixture"}}
		c.Draft.View.Managed = []string{"mixed-port"}
		c.Draft.BuildError = errors.New("aggregate failure fixture")
		c.Inline.Stale = true
		m.layout()

		rail := []string{overrides.RailPreview, overrides.RowID(overrides.ProfileItem), overrides.RowID(overrides.RulesItem),
			overrides.RowID(overrides.ProxiesItem), overrides.RowID(overrides.GroupsItem), overrides.RowID(overrides.GlobalItem)}
		if !slices.Equal(m.profileDialogs.customization.RailIDs(m.customizationWide()), rail) {
			t.Fatalf("width %d: focus order did not follow reading order: %v", width, m.profileDialogs.customization.RailIDs(m.customizationWide()))
		}
		assertCustomizationReadingOrder(t, m, rail)
		pin := findTarget(t, m, overrides.RailPreview)
		text := ansi.Strip(m.View().Content)
		line := ansi.Cut(strings.Split(text, "\n")[pin.Y], pin.X, pin.X+pin.W)
		if !strings.Contains(line, "配置预览") || !strings.HasSuffix(line, "3 ") || strings.Contains(text, "aggregate failure fixture") {
			t.Fatalf("width %d: expected a preview badge, not a repeated aggregate error:\n%s", width, text)
		}
		m = enterAggregatePreview(t, m)
		m, _ = clickTarget(t, m, overrides.PreviewPrefix+"diagnostics")
		if text := ansi.Strip(m.View().Content); !strings.Contains(text, "aggregate failure fixture") ||
			!strings.Contains(text, "aggregate notice fixture") || !strings.Contains(text, "mixed-port") {
			t.Fatalf("width %d: diagnostics tab lost error, warning, or managed field:\n%s", width, text)
		}
		if width < customizationWideWidth {
			m, _ = update(m, special(tea.KeyEscape))
		}
		m, _ = click(m, findTarget(t, m, overrides.RowID(overrides.ProfileItem)))
		text = ansi.Strip(m.View().Content)
		if strings.Contains(text, "aggregate failure fixture") || strings.Contains(text, "aggregate notice fixture") ||
			!strings.Contains(text, "log-level: info") {
			t.Fatalf("width %d: aggregate errors leaked into an unrelated YAML detail:\n%s", width, text)
		}
		m.failure = "item failure fixture"
		m.layout()
		if text := ansi.Strip(m.View().Content); !strings.Contains(text, "item failure fixture") ||
			strings.Contains(text, "aggregate failure fixture") {
			t.Fatalf("width %d: actual item error was lost or obscured:\n%s", width, text)
		}
	}
}
