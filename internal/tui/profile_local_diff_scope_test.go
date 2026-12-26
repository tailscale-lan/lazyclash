package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func diffScopeFixture(t *testing.T, width int) (Model, *customizationFixtureBackend) {
	t.Helper()
	m, b := customizationFixtureModel(t)
	m.locale = i18n.New(i18n.Chinese)
	b.saved.GlobalOverride, b.saved.GlobalOverrideEnabled = []byte("dns: {enable: true}\n"), true
	b.saved.ProfileOverride, b.saved.ProfileOverrideEnabled = []byte("hosts: {local.example.invalid: 192.0.2.6}\n"), true
	b.saved.Edits.Rules.Prepend = []string{"DOMAIN,added.example.invalid,DIRECT"}
	b.saved.Edits.Rules.Append = []string{"DOMAIN,tail.example.invalid,DIRECT"}
	m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 28})
	m.finishCustomization(t, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
	return enterAggregatePreview(t, m), b
}

func workspaceLocalDiffMessage(t *testing.T, cmd tea.Cmd) workspaceLocalDiff {
	t.Helper()
	msg := profileJobMessage(t, cmd)
	v, ok := msg.(workspaceLocalDiff)
	if !ok {
		t.Fatalf("expected captured baseline result, got %T", msg)
	}
	return v
}

func TestWorkspaceDiffDefaultLocalWithIndependentFullScopeAndExpansion(t *testing.T) {
	for _, w := range []int{132, 80} {
		m, b := diffScopeFixture(t, w)
		if b.baselineReads != 0 || hasAction(m.targets, customizationDiffLocal) {
			t.Fatal("baseline was built or selector shown outside the diff")
		}
		m, cmd := clickTarget(t, m, overrides.PreviewPrefix+"diff")
		if !strings.Contains(ansi.Strip(m.View().Content), m.tr("customization.workspace.diff_local_loading")) ||
			b.baselineReads != 0 || m.busy || hasAction(m.targets, overrides.OpenDocumentID) {
			t.Fatal("default scope should load only on demand without blocking another scope")
		}
		m, _ = update(m, workspaceLocalDiffMessage(t, cmd))
		local := strings.Join(m.profileDialogs.customization.Inline.Lines, "\n")
		if strings.Contains(local, "dns.") || strings.Contains(local, "mixed-port") ||
			!strings.Contains(local, "hosts.") || !strings.Contains(local, "added.example.invalid") ||
			!strings.Contains(local, "tail.example.invalid") || strings.Contains(local, "MATCH,DIRECT") {
			t.Fatalf("width %d: local scope showed unrelated values or lost saved edits:\n%s", w, local)
		}
		left, right := findTarget(t, m, customizationDiffLocal), findTarget(t, m, overrides.OpenDocumentID)
		if left.Y != right.Y || left.X >= right.X {
			t.Fatalf("width %d: scope should share the existing footer row, not push down preview", w)
		}

		m, cmd = click(m, right)
		m, _ = update(m, profileJobMessage(t, cmd))
		if c := &m.profileDialogs.customization; !strings.Contains(c.viewerTitle, "此订阅覆写") || c.FullDiff {
			t.Fatal("expanded local preview lost scope")
		}
		m, _ = clickTarget(t, m, document.RawDiffID)
		if v := &m.profileDialogs.runtimeConfig; v.Diff == nil || !v.Diff.Raw ||
			strings.Contains(strings.Join(v.Lines, "\n"), "mixed-port") ||
			!strings.Contains(strings.Join(v.Lines, "\n"), "added.example.invalid") {
			t.Fatal("raw representation discarded local comparison")
		}
		m, _ = update(m, special(tea.KeyEscape))
		if c := &m.profileDialogs.customization; c.FullDiff || c.Page.Focus != overrides.OpenDocumentID {
			t.Fatal("return from expanded diff did not restore scope or focus")
		}

		focusCustomizationByTab(t, &m, customizationDiffLocal)
		m, _ = update(m, special(tea.KeyRight))
		if c := &m.profileDialogs.customization; c.FullDiff || c.Page.Focus != customizationDiffAll {
			t.Fatal("arrow focus should wait for Enter before changing scope")
		}
		m, _ = update(m, special(tea.KeyEnter))
		full := strings.Join(m.profileDialogs.customization.Inline.Lines, "\n")
		if !m.profileDialogs.customization.FullDiff || !strings.Contains(full, "dns.") ||
			!strings.Contains(full, "mixed-port") || !strings.Contains(full, "hosts.") {
			t.Fatalf("width %d: full scope lost original-to-final changes:\n%s", w, full)
		}

		if w >= customizationWideWidth {
			m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
			if c := &m.profileDialogs.customization; c.Page.Name != "preview" ||
				c.Page.Focus != customizationDiffAll || !c.FullDiff {
				t.Fatal("scope focus or selection lost when resizing into one pane")
			}
		}
		m, _ = clickTarget(t, m, customizationDiffLocal)
		if b.baselineReads != 1 || strings.Join(m.profileDialogs.customization.Inline.Lines, "\n") != local ||
			b.saveCount != 0 || b.overrideWrites != 0 {
			t.Fatal("switching scope rebuilt the same baseline or wrote user data")
		}
		m, _ = clickTarget(t, m, overrides.PreviewPrefix+"effective")
		if hasAction(m.targets, customizationDiffAll) {
			t.Fatal("scope control leaked to Final config")
		}
	}
}

func TestWorkspaceDiffBaselineErrorStaysLocalAndStaleResultIsIgnored(t *testing.T) {
	m, b := diffScopeFixture(t, 132)
	const cause = "baseline cannot resolve fixture rule"
	b.localBaseline = func(app.ProfileCustomization) ([]byte, error) { return nil, errors.New(cause) }
	m, cmd := clickTarget(t, m, overrides.PreviewPrefix+"diff")
	old := workspaceLocalDiffMessage(t, cmd)
	// Full is usable while the local baseline is pending and after failure.
	m, _ = clickTarget(t, m, customizationDiffAll)
	m, _ = update(m, old)
	if full := strings.Join(m.profileDialogs.customization.Inline.Lines, "\n"); strings.Contains(full, cause) || !strings.Contains(full, "mixed-port") {
		t.Fatalf("an unrelated local error blocked the full view: %s", full)
	}
	m, _ = clickTarget(t, m, customizationDiffLocal)
	if screen := ansi.Strip(m.View().Content); !strings.Contains(screen, cause) ||
		strings.Contains(screen, m.tr("customization.no_diff")) || hasAction(m.targets, overrides.OpenDocumentID) {
		t.Fatal("a failed baseline became an empty or full comparison")
	}

	// Accepting a new snapshot invalidates the memo, even when the edit
	// token stayed the same. An old asynchronous result cannot replace it.
	b.localBaseline = nil
	load := profileJobMessage(t, m.reloadCustomization())
	m, cmd = update(m, load)
	active := m.profileDialogs.customization.localDiff.request
	if active == nil || active == old.request {
		t.Fatal("reloading did not create an independent baseline request")
	}
	m, _ = update(m, old)
	if state := m.profileDialogs.customization.localDiff; state.Ready || state.Err != nil || state.request != active {
		t.Fatal("the stale result replaced the new baseline")
	}
	m, _ = update(m, workspaceLocalDiffMessage(t, cmd))
	if screen := ansi.Strip(m.View().Content); strings.Contains(screen, cause) ||
		!strings.Contains(screen, "added.example.invalid") || b.baselineReads != 2 ||
		b.saveCount != 0 || b.overrideWrites != 0 {
		t.Fatal("a valid reloaded baseline did not replace the failed one")
	}
}
