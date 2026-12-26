package tui

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func testRelease() release.Info {
	return release.Info{Version: "v1.19.33", Asset: "mihomo-linux-arm64-v1.19.33.gz", URL: "https://github.com/MetaCubeX/mihomo/releases/download/v1.19.33/mihomo-linux-arm64-v1.19.33.gz", Platform: "linux/arm64", Size: 1024}
}

// update drives real Bubble Tea messages in order. Only the last command
// is returned. Stop at a single message when its command must be run.
func update(m Model, msg tea.Msg, rest ...tea.Msg) (Model, tea.Cmd) {
	next, cmd := m.Update(msg)
	for _, msg := range rest {
		next, cmd = next.Update(msg)
	}
	return next.(Model), cmd
}

func shiftTab() tea.KeyPressMsg       { return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift} }
func paste(value string) tea.PasteMsg { return tea.PasteMsg{Content: value} }

func clickTarget(t *testing.T, m Model, id string) (Model, tea.Cmd) {
	t.Helper()
	return click(m, findTarget(t, m, id))
}

func focusControl(m *Model, id string) {
	m.focus = id
	m.revealContentFocus()
	m.layout()
}

func assertFocus(t *testing.T, m Model, want string) {
	t.Helper()
	if m.focus != want {
		t.Fatalf("page %s: focus %q, want %q (scroll %d)", m.page, m.focus, want, m.scroll)
	}
}

func assertScreen(t *testing.T, m Model, width, height int) {
	t.Helper()
	assertCanvas(t, m.screen, width, height)
	assertRegions(t, m.targets, width, height)
}

func key(value string) tea.KeyPressMsg {
	r := []rune(value)
	code := rune(0)
	if len(r) > 0 {
		code = r[0]
	}
	return tea.KeyPressMsg{Code: code, Text: value}
}
func special(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code} }
func ctrlC() tea.KeyPressMsg            { return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl} }

type memoryBackend interface {
	Backend
	websiteStore
}

func newTestModel(ctx context.Context, backend memoryBackend, languages ...string) Model {
	return New(ctx, backend, backend, languages...)
}

func ready(b *fakeBackend) Model {
	m := newTestModel(context.Background(), b, "en")
	m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	// Most tests begin after the initial observation. Keep their backend call
	// counts independent; startup tests drive the actual CheckUpdate command.
	if m.inlineVersionCtx != nil {
		m.stopInlineVersionCheck()
		m.wizard.UpdateCheck = app.CoreUpdateCheck{LatestVersion: "v1.19.33", Channel: mihomo.ChannelStable, Status: mihomo.UpdateNotInstalled, CheckedAt: time.Now()}
		m.message = ""
		m.layout()
	}
	return m
}
func profileFixtures(ids ...string) []app.ProfileInfo {
	profiles := make([]app.ProfileInfo, 0, len(ids))
	for _, id := range ids {
		profiles = append(profiles, app.ProfileInfo{ID: id, Name: id, Core: "mihomo", Validated: true})
	}
	return profiles
}
func commandBatch(t *testing.T, cmd tea.Cmd) tea.BatchMsg {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected asynchronous command")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) == 0 {
		t.Fatal("expected operation batch")
	}
	return batch
}
func actionCmd(t *testing.T, cmd tea.Cmd) tea.Cmd { t.Helper(); return commandBatch(t, cmd)[0] }
func activateWizard(m Model, id string) (Model, tea.Cmd) {
	if m.wizard.Inline && !m.wizard.Open && !m.downloads.Open {
		m.focus = "setup." + id
	}
	m.wizard.Focus = id
	return update(m, special(tea.KeyEnter))
}

// confirmModel isolates the already-prepared installation transaction. The
// ordinary first-run UI is exercised separately and no longer visits Confirm.
func confirmModel(t *testing.T, b *fakeBackend) Model {
	t.Helper()
	m := ready(b)
	m.wizard.Inline = false
	m.wizard.Open, m.wizard.Step, m.wizard.Focus = true, core.Confirm, "install"
	plan, err := b.PrepareInstall(t.Context(), testRelease(), "", false)
	testutil.NoError(t, err)
	m.wizard.Plan, m.wizard.Release = plan, plan.Release
	m.layout()
	return m
}
func findTarget(t *testing.T, m Model, id string) layout.Region {
	t.Helper()
	for _, r := range m.targets {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("target %q absent; got %+v", id, m.targets)
	return layout.Region{}
}
func click(m Model, r layout.Region) (Model, tea.Cmd) {
	x, y := r.X+r.W/2, r.Y+r.H/2
	if r.InputWidth > 0 {
		// A shared input frame also contains inner actions. Clicking the input
		// target means its editor, rather than an action at the frame's center.
		x, y = r.X+2+r.InputWidth/2, r.Y+min(1, r.H-1)
	}
	return update(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
}
func expectQuit(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected quit after cleanup")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("expected QuitMsg")
	}
}
