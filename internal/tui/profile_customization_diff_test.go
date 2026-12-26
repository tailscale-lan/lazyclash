package tui

import (
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestCompactCustomizationDiffRemainsSafeAtPreviewLimit(t *testing.T) {
	// A cutoff can split a value containing wide glyphs or omit later
	// replacement rows entirely. Neither should corrupt styling or indexing.
	before := []byte("a: short\nz: true\n")
	after := []byte("a: " + strings.Repeat("界", 40_000) + "\nz: false\n")
	diff, changes := document.Compare(before, after).Compact("unchanged", "rule diff limit")
	text, limited := document.PreviewText(diff)
	lines := strings.Split(text, "\n")
	styled := document.StyleCompactDiff(lines, changes)
	if !limited || len(lines) != 1 || !utf8.ValidString(lines[0]) ||
		ansi.Strip(styled[0]) != lines[0] || !strings.HasPrefix(lines[0], "~ a: short → 界") {
		t.Fatal("the compact diff did not preserve UTF-8 and style at the preview limit")
	}
	if got, changes := document.Compare([]byte("rules: [A, B]\n"), []byte("# only formatting\nrules:\n  - A\n  - B\n")).Compact("unchanged", "rule diff limit"); got != "unchanged" || len(changes) != 0 {
		t.Fatalf("format-only difference reported changes: %q", got)
	}
	if got, changes := document.Compare([]byte("rules: ["), after).Compact("unchanged", "rule diff limit"); got != "" || len(changes) != 0 {
		t.Fatalf("malformed YAML was rendered as a valid diff: %q", got)
	}
}

func TestProfileWorkspaceExpandsCompactDiffWithSearchAndExactRawAlternative(t *testing.T) {
	for _, tc := range []struct {
		theme, background, foreground, oldInk, newInk string
		lang                                          string
		width, height                                 int
	}{
		{prefs.ThemeDark, theme.GridCardBackground, theme.Foreground, theme.Error, theme.Success, i18n.Chinese, 132, 38},
		{prefs.ThemeLight, theme.MistCard, theme.MistBody, theme.MistRed, theme.MistGreen, i18n.English, 80, 24},
	} {
		t.Run(tc.theme, func(t *testing.T) {
			m := openWorkspaceFooterFixture(t, tc.lang, tc.width, tc.height)
			m.theme, m.colorProfile, m.noColor = tc.theme, colorprofile.TrueColor, false
			c := &m.profileDialogs.customization
			c.Draft.Source = []byte("allow-lan: true\ndns: {listen: '127.0.0.1:53'}\nlegacy: true\nrules: [A, B, C]\n")
			c.Draft.Effective = []byte("allow-lan: false\nauthentication: []\ndns: {listen: ''}\nrules: [A, D, C]\n")
			m.profileDialogs.customization.FullDiff = true
			m, _ = clickTarget(t, m, overrides.PreviewPrefix+"diff")
			preview := findTarget(t, m, overrides.DocumentID)
			compact := "~ allow-lan: true → false"
			plain := ansi.Strip(m.View().Content)
			for _, phrase := range []string{compact, "+ authentication: []", `~ dns.listen: 127.0.0.1:53 → ""`, "@@ rules @@"} {
				if !strings.Contains(plain, phrase) {
					t.Fatalf("expected compact workspace preview to display %q:\n%s", phrase, plain)
				}
			}
			if strings.Contains(plain, "@@ allow-lan @@") || strings.Contains(plain, "@@ authentication @@") {
				t.Fatal("raw scalar hunks leaked into the compact preview")
			}
			canvas := themeViewCells(m)
			// The first line starts after the workspace border and line-number gutter.
			base := preview.X + 1 + m.profileDialogs.customization.Inline.Digits + 3
			for _, x := range []int{preview.X, preview.X + 1, base, base + ansi.StringWidth(compact), preview.X + preview.W - 2} {
				expectThemeColor(t, "compact preview uses one surface", canvas.CellAt(x, preview.Y).Style.Bg, tc.background)
			}
			for _, col := range []int{0, 2, ansi.StringWidth("~ allow-lan: true ")} {
				expectThemeColor(t, "modification marker, field name and arrow stay neutral", canvas.CellAt(base+col, preview.Y).Style.Fg, tc.foreground)
			}
			for _, col := range []int{0, 2, len("+ authentication: ")} {
				expectThemeColor(t, "added row sign, field and value", canvas.CellAt(base+col, preview.Y+1).Style.Fg, tc.newInk)
			}
			for _, col := range []int{0, 2, len("- legacy: ")} {
				expectThemeColor(t, "removed row sign, field and value", canvas.CellAt(base+col, preview.Y+3).Style.Fg, tc.oldInk)
			}
			expectThemeColor(t, "previous value", canvas.CellAt(base+len("~ allow-lan: "), preview.Y).Style.Fg, tc.oldInk)
			expectThemeColor(t, "new value", canvas.CellAt(base+ansi.StringWidth("~ allow-lan: true → "), preview.Y).Style.Fg, tc.newInk)

			wantCompact := strings.Join(m.profileDialogs.customization.Inline.Lines, "\n")
			m, cmd := clickTarget(t, m, overrides.OpenDocumentID)
			m, _ = update(m, profileJobMessage(t, cmd))
			v := &m.profileDialogs.runtimeConfig
			if m.form != "runtime-config" || !v.Expanded || v.Diff == nil || v.Diff.Raw ||
				strings.Join(v.Lines, "\n") != wantCompact || v.Viewport.Width()+v.Digits+3 < preview.W-1 || v.Viewport.Height() <= preview.H {
				t.Fatalf("Expand did not show the same compact document in a larger viewport: preview %dx%d, expanded %dx%d",
					preview.W, preview.H, v.Viewport.Width()+v.Digits+3, v.Viewport.Height())
			}
			compactMode, rawMode, close := findTarget(t, m, document.CompactID), findTarget(t, m, document.RawDiffID), findTarget(t, m, document.CloseID)
			if compactMode.Y != rawMode.Y || rawMode.Y != close.Y ||
				compactMode.X+compactMode.W != rawMode.X || rawMode.X+rawMode.W >= close.X {
				t.Fatalf("expected left segment pair and a right Close, got %+v/%+v/%+v", compactMode, rawMode, close)
			}
			screen := ansi.Strip(m.View().Content)
			footer := strings.Split(screen, "\n")[compactMode.Y]
			if !strings.Contains(footer, m.tr("customization.workspace.compact_diff")) ||
				!strings.Contains(footer, m.tr("customization.workspace.raw_diff")) {
				t.Fatalf("both modes should be visible without a menu: %q", footer)
			}
			search := findTarget(t, m, document.SearchID)
			canvas = themeViewCells(m)
			textCol := search.X + v.Digits + 3
			expectThemeColor(t, "expanded previous value", canvas.CellAt(textCol+len("~ allow-lan: "), search.Y+1).Style.Fg, tc.oldInk)
			expectThemeColor(t, "expanded new value", canvas.CellAt(textCol+ansi.StringWidth("~ allow-lan: true → "), search.Y+1).Style.Fg, tc.newInk)
			m, _ = update(m, paste("must not write document"))
			if got := strings.Join(m.profileDialogs.runtimeConfig.Lines, "\n"); got != wantCompact || m.busy {
				t.Fatal("read-only expanded document accepted paste")
			}

			m, _ = update(m, key("/"), paste("allow-lan"), special(tea.KeyEnter))
			if v := m.profileDialogs.runtimeConfig; v.Query != "allow-lan" || len(v.Matches) != 1 {
				t.Fatalf("compact diff was not searchable: %q / %d matches", v.Query, len(v.Matches))
			}
			m, _ = update(m, shiftTab())
			if m.profileDialogs.runtimeConfig.Diff.Focus != document.RawDiffID || m.profileDialogs.runtimeConfig.Diff.Raw {
				t.Fatal("Shift+Tab should focus Raw without changing the selected format")
			}
			m, _ = update(m, special(tea.KeyEnter))
			wantRaw := "@@ allow-lan @@\n- allow-lan: true\n+ allow-lan: false\n" +
				"@@ authentication @@\n+ authentication: []\n@@ dns @@\n-   listen: 127.0.0.1:53\n+   listen: \"\"\n" +
				"@@ legacy @@\n- legacy: true\n@@ rules @@\n-   - B\n+   - D"
			if v := m.profileDialogs.runtimeConfig; !v.Diff.Raw || v.Query != "allow-lan" || len(v.Matches) != 3 ||
				strings.Join(v.Lines, "\n") != wantRaw {
				t.Fatalf("Raw did not retain the exact diff and reapply the search: %q / %d matches", strings.Join(v.Lines, "\n"), len(v.Matches))
			}
			m, _ = clickTarget(t, m, document.CompactID)
			if v := m.profileDialogs.runtimeConfig; v.Diff.Raw || v.Query != "allow-lan" || len(v.Matches) != 1 ||
				strings.Join(v.Lines, "\n") != wantCompact {
				t.Fatal("clicking Compact did not restore its representation and search")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.form != customizationForm || m.profileDialogs.customization.PreviewTab != "diff" ||
				m.profileDialogs.customization.Page.Focus != overrides.OpenDocumentID || !strings.Contains(ansi.Strip(m.View().Content), compact) {
				t.Fatal("closing the full viewer did not restore the compact workspace and its focus")
			}

			c = &m.profileDialogs.customization
			c.Draft.Source = []byte("long: old\n")
			c.Draft.Effective = []byte("long: " + strings.Repeat("界", 80) + "\n")
			c.Inline.Stale = true
			m, _ = update(m, tea.WindowSizeMsg{Width: 60, Height: 24})
			m, _ = clickTarget(t, m, overrides.DocumentID)
			m, _ = update(m, special(tea.KeyRight))
			if m.profileDialogs.customization.Inline.Viewport.XOffset() == 0 {
				t.Fatal("a long compact scalar line cannot scroll horizontally")
			}
			assertCanvas(t, m.View().Content, 60, 24)
		})
	}
}
