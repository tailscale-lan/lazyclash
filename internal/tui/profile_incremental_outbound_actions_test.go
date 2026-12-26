package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func TestIncrementalOutboundRowsShareSearchAndRowActions(t *testing.T) {
	for _, page := range []string{"proxies", "groups"} {
		t.Run(page, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			// No group in this fixture uses either source node; exercise true removal.
			backend.saved.ProfileOverrideEnabled = true
			backend.saved.ProfileOverride = []byte("proxy-groups: [{name: choice, type: select, proxies: [DIRECT]}]\n")
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
			m.loadIncremental(t, backend.snapshot.Applied, page)
			c := &m.profileDialogs.customization
			row := findTarget(t, m, overrides.RowID(0))
			line := strings.Split(ansi.Strip(m.View().Content), "\n")[row.Y]
			if !strings.Contains(line, c.Outbounds()[0].Name) || strings.Contains(line, "⋯") || !strings.Contains(line, "×") {
				t.Fatalf("expected an outbound row with Delete and no actions menu, got %q", line)
			}
			original := c.Outbounds()[0].Name
			m, _ = click(m, row)
			m, _ = update(m, special(tea.KeyEnter))
			if m.profileDialogs.customization.Page.Name != page {
				t.Fatal("selecting an outbound should not open another page")
			}
			m, _ = update(m, key("/"), paste("#1"))
			if got := filteredEditorRows(m); !slices.Equal(got, []int{0}) {
				t.Fatalf("search must preserve original indices: %v", got)
			}
			findTarget(t, m, overrides.FilterRegexID)
			m, _ = update(m, special(tea.KeyEnter), special(tea.KeyTab))
			if focus := m.profileDialogs.customization.Page.Focus; focus != overrides.OutboundActions.ID("remove", 0) {
				t.Fatalf("Tab should focus Delete directly, got %q", focus)
			}
			m, cmd := update(m, special(tea.KeyEnter))
			m.finishCustomization(t, cmd)
			c = &m.profileDialogs.customization
			if r := c.Outbounds()[0]; !r.Removed || r.Name != original || !c.Dirty {
				t.Fatalf("existing row should remain in place after removal, got %q removed=%t dirty=%t", r.Name, r.Removed, c.Dirty)
			}
			m.clickCustomization(t, overrides.OutboundActions.ID("restore", 0))
			c = &m.profileDialogs.customization
			if r := c.Outbounds()[0]; r.Removed || r.Name != original || c.Dirty || backend.saveCount != 0 {
				t.Fatal("restoring the only change should clean the draft without saving")
			}
		})
	}
}

func TestIncrementalOutboundRestoreKeepsOriginalGroup(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m.loadIncremental(t, backend.snapshot.Applied, "groups")
	m.clickCustomization(t, overrides.OutboundActions.ID("remove", 0))
	c := &m.profileDialogs.customization
	if len(c.Draft.View.Groups) != 0 || c.Outbounds()[0].Name != "choice" || !c.Outbounds()[0].Removed {
		t.Fatal("removed group must keep its source position in the editor only")
	}
	m.clickCustomization(t, overrides.OutboundActions.ID("restore", 0))
	c = &m.profileDialogs.customization
	if c.Dirty || len(c.Draft.View.Groups) != 1 || !slices.Equal(overrides.OutboundNames(c.Draft.View.Groups[0].Fields["proxies"]), []string{"first", "second"}) {
		t.Fatal("restoring a group must retain the original membership")
	}
}

func TestIncrementalCustomNodeRelocatesByNameAndIsRemovedWithoutTombstone(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m.loadIncremental(t, backend.snapshot.Applied, "proxies")
	m.profileDialogs.customization.Editor.Area(overrides.LinksID).SetValue("socks5://127.0.0.1:1082#mine")
	m.layout()
	m.clickCustomization(t, overrides.PrependID)
	m.clickCustomization(t, overrides.OutboundActions.ID("relocate", 0))
	c := &m.profileDialogs.customization
	i := c.Page.Selected
	if i != len(c.Outbounds())-1 || c.Outbounds()[i].Name != "mine" || c.Outbounds()[i].Prepend || !strings.Contains(m.View().Content, "⤒") {
		t.Fatal("moving between positions should keep selection on the same node")
	}
	m.clickCustomization(t, overrides.OutboundActions.ID("remove", i))
	c = &m.profileDialogs.customization
	if len(c.Outbounds()) != 2 || c.Dirty || backend.saveCount != 0 {
		t.Fatal("deleting an added node should remove it completely and clean the draft")
	}
}

func TestVisualNewGroupStillUsesTheMemberPicker(t *testing.T) {
	m, backend := customizationFixtureModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
	m = openWorkspaceEditorFromCard(t, m, "groups")
	m, _ = clickTarget(t, m, overrides.GroupNameID)
	m, _ = update(m, paste("New visual group"))
	m, _ = clickTarget(t, m, overrides.MembersID)
	m, _ = update(m, paste("second"))
	m, _ = clickTarget(t, m, overrides.MemberPrefix+"second")
	m, _ = clickTarget(t, m, overrides.MemberDoneID)
	m.clickCustomization(t, overrides.PrependID)
	row := m.profileDialogs.customization.Outbounds()[0]
	if row.Name != "New visual group" || !row.Prepend || !slices.Equal(overrides.OutboundNames(row.Fields["proxies"]), []string{"second"}) {
		t.Fatalf("member picker did not populate the new group: %+v", row)
	}
	m.clickCustomization(t, overrides.SaveID)
	if m.profileDialogs.customization.Page.Name != "delta-groups" || backend.saveCount != 1 || len(backend.saved.Edits.Groups) != 1 {
		t.Fatal("saving the new group should persist it and return to the preview")
	}
}

func TestOutboundSearchIncludesEmptyTarget(t *testing.T) {
	for _, page := range []string{"proxies", "groups"} {
		t.Run(page, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			backend.saved.ProfileOverrideEnabled = true
			backend.saved.ProfileOverride = []byte("proxy-groups: [{name: choice, type: select, proxies: [DIRECT]}]\n")
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: 36})
			m.loadIncremental(t, backend.snapshot.Applied, page)
			m, _ = clickTarget(t, m, overrides.FilterRegexID)
			m, _ = clickTarget(t, m, overrides.FilterID)
			m, _ = update(m, paste("^$"))
			got := filteredEditorRows(m)
			if count := len(m.profileDialogs.customization.Outbounds()); strings.Contains(ansi.Strip(m.View().Content), m.tr("rules.invalid_regex")) || count == 0 || len(got) != count {
				t.Fatalf("empty target: matched %v of %d", got, count)
			}
		})
	}
}
