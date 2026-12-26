package tui

import (
	"context"
	"errors"
	"testing"

	"github.com/nelvko/lazyclash/internal/testutil"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

const customizationFixture = `proxies:
  - {name: first, type: socks5, server: 127.0.0.1, port: 1080}
  - {name: second, type: socks5, server: 127.0.0.1, port: 1081}
proxy-groups:
  - {name: choice, type: select, proxies: [first, second]}
rules: ['MATCH,DIRECT']
`

type customizationFixtureBackend struct {
	*fakeBackend
	saved           app.ProfileCustomization
	lastReadID      string
	saveCount       int
	saveReloaded    bool
	overrideWrites  int
	baselineReads   int
	localBaseline   func(app.ProfileCustomization) ([]byte, error)
	failProfileRead bool
}

func buildCustomizationFixture(draft app.ProfileCustomization) app.ProfileCustomization {
	draft.Source = []byte(customizationFixture)
	opts := mihomo.BuildOptions{
		Base: draft.Source, Edits: draft.Edits, Controller: "127.0.0.1:9091", MixedPort: 7901, Secret: "fixture",
	}
	if draft.GlobalOverrideEnabled {
		opts.GlobalOverride = draft.GlobalOverride
	}
	if draft.ProfileOverrideEnabled {
		opts.Overrides = draft.ProfileOverride
	}
	draft.Effective, draft.View, draft.BuildError = mihomo.BuildWithReport(opts)
	return draft
}

func (b *customizationFixtureBackend) GetProfileCustomization(_ context.Context, id string) (app.ProfileCustomization, error) {
	b.lastReadID = id
	if b.failProfileRead {
		return app.ProfileCustomization{}, errors.New("profile unavailable")
	}
	draft := b.saved
	draft.ProfileID, draft.ProfileName, draft.Token = id, "Office", "test-token"
	draft.Applied = id == b.snapshot.Applied
	return buildCustomizationFixture(draft), nil
}

func stageCustomizationFixtureYAML(draft app.ProfileCustomization) app.ProfileCustomization {
	switch draft.YAMLKind {
	case "rules":
		draft.Documents.Rules = draft.YAMLText
	case "proxies":
		draft.Documents.Proxies = draft.YAMLText
	case "groups":
		draft.Documents.Groups = draft.YAMLText
	}
	draft.YAMLKind, draft.YAMLText = "", ""
	return draft
}

func (b *customizationFixtureBackend) PreviewProfileCustomization(_ context.Context, draft app.ProfileCustomization) (app.ProfileCustomization, error) {
	return buildCustomizationFixture(stageCustomizationFixtureYAML(draft)), nil
}

func (b *customizationFixtureBackend) SaveProfileCustomization(_ context.Context, draft app.ProfileCustomization) (app.ProfileCustomization, error) {
	b.saveCount++
	b.saved = buildCustomizationFixture(stageCustomizationFixtureYAML(draft))
	saved := b.saved
	saved.Reloaded = b.saveReloaded
	return saved, saved.BuildError
}

func (b *customizationFixtureBackend) BuildProfileLocalBaseline(ctx context.Context, draft app.ProfileCustomization) ([]byte, error) {
	b.baselineReads++
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if b.localBaseline != nil {
		return b.localBaseline(draft)
	}
	if !draft.ProfileOverrideEnabled && draft.Edits.Empty() {
		return draft.Effective, nil
	}
	opts := mihomo.BuildOptions{Base: draft.Source, Controller: "127.0.0.1:9091", MixedPort: 7901, Secret: "fixture"}
	if draft.GlobalOverrideEnabled {
		opts.GlobalOverride = draft.GlobalOverride
	}
	return mihomo.Build(opts)
}

func (b *customizationFixtureBackend) SetProfileOverrideEnabled(_ context.Context, id string, enabled bool) error {
	b.overrideWrites++
	if id == "" {
		b.saved.GlobalOverrideEnabled = enabled
	} else {
		b.saved.ProfileOverrideEnabled = enabled
	}
	return nil
}

func (b *customizationFixtureBackend) GetProfileDocument(ctx context.Context, id string, kind app.ProfileDocumentKind) (app.ProfileDocument, error) {
	if id != "" || kind != app.ProfileOverrides {
		return b.fakeBackend.GetProfileDocument(ctx, id, kind)
	}
	return app.ProfileDocument{ID: id, Kind: kind, Bytes: b.saved.GlobalOverride, OverrideEnabled: b.saved.GlobalOverrideEnabled}, ctx.Err()
}

func (b *customizationFixtureBackend) SaveProfileDocument(ctx context.Context, doc app.ProfileDocument, raw []byte) error {
	if doc.ID != "" || doc.Kind != app.ProfileOverrides {
		return b.fakeBackend.SaveProfileDocument(ctx, doc, raw)
	}
	b.overrideWrites++
	b.saved.GlobalOverride = raw
	b.saved.HasGlobalOverride = len(raw) != 0
	if !b.saved.HasGlobalOverride {
		b.saved.GlobalOverrideEnabled = false
	}
	return ctx.Err()
}

func customizationFixtureModel(t *testing.T) (Model, *customizationFixtureBackend) {
	t.Helper()
	m, original := profileClickModel(t, true, true, true, false)
	b := &customizationFixtureBackend{fakeBackend: original.fakeBackend}
	m.backend = b
	m.layout()
	return m, b
}

func (m *Model) finishCustomization(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	msg := profileJobMessage(t, cmd)
	result, ok := msg.(customizationResult)
	if !ok {
		t.Fatalf("expected customization result, got %T", msg)
	}
	*m, _ = update(*m, result)
	testutil.NoError(t, result.err)
}

func (m *Model) clickCustomization(t *testing.T, id string) {
	t.Helper()
	var cmd tea.Cmd
	*m, cmd = clickTarget(t, *m, id)
	m.finishCustomization(t, cmd)
}

func (m *Model) openCustomizationMenu(t *testing.T) {
	t.Helper()
	*m = profileMenuRightClick(t, *m, "profile.0")
	var cmd tea.Cmd
	*m, cmd = chooseProfileMenuItem(t, *m, "customize")
	m.finishCustomization(t, cmd)
}

func (m *Model) loadIncremental(t *testing.T, profile, page string) {
	t.Helper()
	m.finishCustomization(t, m.openProfileCustomizationPage(profile, "", page))
}

func chooseWorkspaceEditor(t *testing.T, m Model, editor string) (Model, tea.Cmd) {
	t.Helper()
	if m.profileDialogs.customization.PreviewKind() != editor {
		index := map[string]int{"rules": overrides.RulesItem, "proxies": overrides.ProxiesItem, "groups": overrides.GroupsItem}[editor]
		m, _ = click(m, findTarget(t, m, overrides.RailID(m.profileDialogs.customization.Page.Name == "hub", index)))
	}
	return clickTarget(t, m, overrides.IncrementalEditID)
}

func openWorkspaceEditorFromCard(t *testing.T, m Model, editor string) Model {
	t.Helper()
	if m.form != customizationForm {
		m.openCustomizationMenu(t)
	}
	m, _ = chooseWorkspaceEditor(t, m, editor)
	return m
}
