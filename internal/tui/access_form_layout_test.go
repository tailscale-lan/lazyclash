package tui

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestAccessHeaderAlignsPlainTitleWithBody(t *testing.T) {
	m := Model{width: 80, height: 24}
	for _, width := range []int{36, 74} {
		surface := widget.NewSurface(layout.Region{W: width, H: 6}, m.width, m.height, modalBackground, false)
		title, phase := "编辑代理端口", "确认变更"
		modal.Header(surface, title, phase, widget.DialogInset)
		line := ansi.Strip(strings.Split(surface.Render(""), "\n")[1])
		if !strings.HasPrefix(line, strings.Repeat(" ", widget.DialogInset)+title) || !strings.HasSuffix(strings.TrimRight(line, " "), phase) {
			t.Fatalf("width %d: expected a title aligned with the body and a trailing phase, got %q", width, line)
		}
	}
}

func TestAccessDialogsKeepFieldsAndTargetsStableOnMouseMotion(t *testing.T) {
	for _, entry := range []string{"runtime-settings", "settings.proxyAuth", "settings.externalControl"} {
		t.Run(entry, func(t *testing.T) {
			m := focusedPortsEntry(&fakeBackend{snapshot: settingsTestSnapshot()}, 160, 45)
			m, cmd := clickTarget(t, m, entry)
			m, _ = update(m, actionCmd(t, cmd)())
			m.colorProfile, m.noColor = colorprofile.TrueColor, false
			m.layout()
			if m.network.Step != "edit" {
				t.Fatalf("expected the edit form, got %q", m.network.Step)
			}
			before, focus := ansi.Strip(m.screen), m.network.Focus
			targets := slices.Clone(m.targets)
			for _, hit := range targets {
				m, _ = update(m, tea.MouseMotionMsg{X: hit.X, Y: hit.Y})
				if m.network.Focus != focus || !slices.Equal(targets, m.targets) {
					t.Fatalf("hovering %s moved focus or controls", hit.ID)
				}
				if !hit.Switch && !network.IsDisclosure(hit.ID) && ansi.Strip(m.screen) != before {
					t.Fatalf("hover changed the text or layout of %s", hit.ID)
				}
			}
		})
	}
}

func TestAccessHoverStaysInsideThePointedControl(t *testing.T) {
	saved := app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}
	saved.AllowLAN = true
	backend := &fakeBackend{snapshot: settingsTestSnapshot()}
	backend.getSettings = func(context.Context) (app.RuntimeSettings, error) { return saved, nil }
	check := func(m Model, ids ...string) {
		t.Helper()
		defer m.cancel()
		m.colorProfile, m.noColor = colorprofile.TrueColor, false
		m.network.Focus, m.hover = "ports.cancel", ""
		m.layout()
		idle := themeViewCells(m)
		targets := slices.Clone(m.targets)
		for _, id := range ids {
			hit := findTarget(t, m, id)
			x, y := hit.X+hit.W/2, hit.Y+hit.H/2
			m, _ = update(m, tea.MouseMotionMsg{X: x, Y: y})
			if m.hover != id || m.network.Focus != "ports.cancel" || !slices.Equal(targets, m.targets) {
				t.Fatalf("hover on %s missed or moved focus or targets", id)
			}
			after := themeViewCells(m)
			changed := false
			for row := range m.height {
				for col := range m.width {
					if idle.CellAt(col, row).Equal(after.CellAt(col, row)) {
						continue
					}
					if col < hit.X || col >= hit.X+hit.W || row < hit.Y || row >= hit.Y+hit.H {
						t.Fatalf("hover on %s changed cell %d,%d outside the control", id, col, row)
					}
					changed = true
				}
			}
			if !changed {
				t.Fatalf("missing hover feedback for %s", id)
			}
		}
	}

	ports := portsModel(t, backend)
	ports.network.Field("ports.mixed").SetValue("7898")
	check(ports, "ports.mixed", "ports.mixed.clear", layout.TooltipPrefix+"ports.mixed", "ports.save", "ports.cancel")
	lan := openNetworkAccessForm(t, "settings.allowLAN", saved, app.BindAddressOption{Address: "192.0.2.1", Interface: "eth0"})
	check(lan, layout.TooltipPrefix+network.AllowLANID, network.BindAddressID, network.BindAddressID+".clear", network.BindMenuID)
	check(openNetworkAccessForm(t, "settings.accessRules", saved), network.AllowedNetworksID, "ports.rulesReset")
	auth := openProxyAuthFixture(t, backend, 160, 45)
	auth.network.Field(network.AuthRowID("username", 0)).SetValue("demo")
	auth.network.Field(network.AuthRowID("password", 0)).SetValue("example")
	check(auth, network.AuthRowID("copy", 0), network.AuthRowID("remove", 0), network.AuthAddID)
	check(openControlCopyTest(t, backend), layout.TooltipPrefix+"ports.address", "ports.copyHTTPControl", network.RandomSecretID)
}

func TestAccessPortFormAlignsFiveRowsAtAllSizes(t *testing.T) {
	m := portsModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m.locale = i18n.New(language)
		for _, size := range []struct{ width, screenWidth, height, fieldRows int }{
			{30, 38, 16, 1}, {30, 38, 45, 1}, {50, 160, 24, 1}, {54, 160, 45, 3}, {54, 200, 46, 3},
		} {
			m.width, m.height = size.screenWidth, size.height
			d, _, _ := m.networkDocument(size.width)
			lineWith := func(needle string) int {
				return slices.IndexFunc(d.Lines, func(line string) bool { return strings.Contains(ansi.Strip(line), needle) })
			}
			standard, transparent := lineWith(m.tr("access.standard")), lineWith(m.tr("access.transparent"))
			if standard < 0 || transparent <= standard {
				t.Fatalf("%s %v: missing or misordered port groups", language, size)
			}
			previousEnd := standard + 1
			var column int
			for i, id := range network.ProxyFields {
				hit := findTarget(t, Model{targets: d.Targets}, id)
				if i == 0 {
					column = hit.X
				}
				if hit.X != column || hit.X+hit.W != size.width || hit.W > 20 || hit.InputWidth < 5 || hit.H != size.fieldRows {
					t.Fatalf("%s %v: expected a short right-aligned %s field, got %+v", language, size, id, hit)
				}
				if hit.Y < previousEnd || (i < 3 && hit.Y+hit.H > transparent) || (i >= 3 && hit.Y <= transparent) {
					t.Fatalf("%s %v: %s overlaps the previous row or falls outside its group: %+v", language, size, id, hit)
				}
				previousEnd = hit.Y + hit.H
				label := m.tr(network.AccessKey(id))
				labelY := lineWith(label)
				if labelY != hit.Y+hit.H/2 {
					t.Fatalf("%s %v: %s does not sit beside its field", language, size, label)
				}
				left := ansi.Strip(ansi.Cut(d.Lines[labelY], 0, hit.X))
				caption := strings.TrimSpace(left)
				labelX := strings.Index(left, caption)
				if (size.fieldRows == 3 && labelX != 2) || (size.fieldRows == 1 && labelX != 0) {
					t.Fatalf("%s %v: incorrect %s label inset: %d", language, size, id, labelX)
				}
				want := label
				if id != "ports.http" {
					want += " " + widget.TooltipIcon
					icon := findTarget(t, Model{targets: d.Targets}, layout.TooltipPrefix+id)
					if icon.Y != labelY || icon.X != labelX+ansi.StringWidth(label)+1 || icon.Tooltip.Owner != id || icon.Tooltip.Text == "" {
						t.Fatalf("%s %v: misplaced or missing tooltip for %s: %+v", language, size, label, icon)
					}
				}
				if caption != want {
					t.Fatalf("%s %v: expected %q beside the field, got %q", language, size, want, caption)
				}
				edges := ansi.Strip(ansi.Cut(d.Lines[hit.Y+hit.H/2], hit.X, hit.X+hit.W))
				if !strings.HasPrefix(edges, "│") || !strings.HasSuffix(edges, "│") {
					t.Fatalf("%s %v: field edges do not match the hit target: %q", language, size, edges)
				}
			}
		}
	}
}

func TestAccessControllerFormGroupsAndResponsiveTargets(t *testing.T) {
	m := portsModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
	m.network.Kind = "control"
	m.snapshot.ControlSocket = "/fixtures/private/control.sock"
	m.network.Current.ControllerPort = 9090
	m.network.Current.HTTPSAddress = "[::1]:9443"
	m.networkEditor().InitAccess()
	for _, language := range []string{i18n.English, i18n.Chinese} {
		m.locale = i18n.New(language)
		for _, layout := range []struct {
			width, keyLength int
			stackKeyActions  bool
		}{
			{28, 32, true}, {72, 32, false}, {68, 48, language == i18n.English}, {72, 48, false}, {84, 48, false},
		} {
			width := layout.width
			key := strings.Repeat("a", layout.keyLength)
			m.network.Field("ports.secret").SetValue(key)
			m.network.Access.Sections["ports.tlsSection"] = false
			d, _, _ := m.networkDocument(width)
			rendered := ansi.Strip(strings.Join(d.Lines, "\n"))
			if strings.Contains(rendered, m.snapshot.ControlSocket) || strings.Contains(rendered, m.tr("access.controlSocket")) ||
				hasAction(d.Targets, "ports.copyHTTPSControl") {
				t.Fatalf("%s width %d: collapsed controller form shows hidden fields", language, width)
			}
			m.network.Access.Sections["ports.tlsSection"] = true
			d, _, _ = m.networkDocument(width)
			view := Model{targets: d.Targets}
			for _, pair := range [][2]string{
				{"ports.address", "ports.copyHTTPControl"}, {"ports.secret", "ports.copyControlSecret"}, {"ports.https", "ports.copyHTTPSControl"},
			} {
				field, button := findTarget(t, view, pair[0]), findTarget(t, view, pair[1])
				start := button
				stacked := width == 28
				if pair[0] == "ports.secret" {
					stacked = layout.stackKeyActions
					if width >= 72 && !strings.Contains(ansi.Strip(d.Lines[field.Y+1]), key) {
						t.Fatalf("%s width %d: %d-character key was clipped", language, width, len(key))
					}
					start = findTarget(t, view, network.RandomSecretID)
					if button.Y != start.Y || button.X != start.X+start.W+1 {
						t.Fatal("Random and Copy should share a row with one cell between their targets")
					}
				}
				if !stacked && (start.Y != field.Y+1 || start.X <= field.X+field.W) ||
					stacked && (start.Y != field.Y+field.H || start.X != field.X) {
					t.Fatalf("%s width %d: %s not adjacent to its field: %+v, %+v", language, width, pair[1], field, button)
				}
				action := ansi.Strip(ansi.Cut(d.Lines[button.Y], button.X, button.X+button.W))
				if !strings.Contains(action, widget.IconCopy) || button.W != 4 || !button.Tooltip.OnFocus || button.Tooltip.MessageKey != "tooltip.copy" {
					t.Fatalf("%s width %d: copy label is clipped: %q", language, width, action)
				}
			}
			for _, id := range []string{"ports.tlsSection", "ports.corsSection", "ports.advancedSection"} {
				if hit := findTarget(t, view, id); hit.X != 0 || hit.W != width {
					t.Fatalf("width %d: %s disclosure did not cover its full row", width, id)
				}
			}
		}
	}
	m.network.Access.Sections["ports.corsSection"] = true
	d, _, _ := m.networkDocument(30)
	hit := findTarget(t, Model{targets: d.Targets}, "ports.origins")
	if hit.H != 5 || ansi.StringWidth(d.Lines[hit.Y]) != hit.W {
		t.Fatalf("CORS editor frame does not surround its three text rows: %+v", hit)
	}
}

func TestControllerFieldsExposeOfficialYAMLKeysThroughTooltips(t *testing.T) {
	m := openControlCopyTest(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
	for _, section := range []string{"ports.tlsSection", "ports.corsSection", "ports.advancedSection"} {
		m.activateNetwork(section)
	}
	for _, width := range []int{28, 72} {
		doc, _, _ := m.networkDocument(width)
		for _, field := range network.ControllerFields {
			icon := tooltipAnchor(doc.Targets, layout.TooltipPrefix+field)
			if icon.Tooltip.Owner != field || icon.Tooltip.Text == "" || field != network.ControlEnabledID && icon.Tooltip.Text != network.ControllerYAMLKeys[field] {
				t.Fatalf("width %d: %s missing its configuration tooltip", width, field)
			}
		}
	}
	m.network.Focus, m.network.Reveal = "ports.address", true
	m.layout()
	m, _ = update(m, special(tea.KeyF1))
	if !strings.Contains(ansi.Strip(m.screen), "external-controller") || !m.tooltip.keyboard {
		t.Fatal("F1 did not display the API listening address key")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if !m.network.Open || m.tooltip.open != "" {
		t.Fatal("Escape should dismiss only the field tooltip")
	}
}

func TestControlCopyTargetsFollowSavedValues(t *testing.T) {
	m := portsModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
	m.network.Kind = "control"
	m.network.Current.ControllerPort = 0
	m.network.Current.HTTPSAddress = ""
	m.networkEditor().InitAccess()
	m.network.Access.Sections["ports.tlsSection"] = true
	m.network.Access.SavedSecret = "fixture-key"
	d, _, _ := m.networkDocument(72)
	if hasAction(d.Targets, "ports.copyHTTPControl") || hasAction(d.Targets, "ports.copyHTTPSControl") {
		t.Fatal("a disabled listener offered an address to copy")
	}
	secret := findTarget(t, Model{targets: d.Targets}, "ports.copyControlSecret")
	if secret.W != 4 || secret.Tooltip.MessageKey != "tooltip.copy" {
		t.Fatal("Copy should reserve only its label, padding and focus marker")
	}
	m.network.Current.ControllerPort = 9090
	m.network.Current.HTTPSAddress = "[::1]:9443"
	m.networkEditor().InitAccess()
	m.network.Access.Sections["ports.tlsSection"] = true
	m.network.Field("ports.address").SetValue("127.0.0.1:9091")
	m.network.Field("ports.secret").SetValue("unsaved")
	d, _, _ = m.networkDocument(72)
	if hasAction(d.Targets, "ports.copyHTTPControl") || !hasAction(d.Targets, "ports.copyControlSecret") ||
		!hasAction(d.Targets, "ports.copyHTTPSControl") {
		t.Fatal("edited addresses cannot be copied until saved, but a credential draft can be copied")
	}
}

func TestProxyPortTooltipUsesModalFocusAndPointer(t *testing.T) {
	m := portsModel(t, &fakeBackend{snapshot: settingsTestSnapshot()})
	m.locale = i18n.New(i18n.Chinese)
	m.layout()
	id := "ports.mixed"
	icon := findTarget(t, m, layout.TooltipPrefix+id)
	if icon.Tooltip.Text != "同时支持 HTTP(S) 和 SOCKS5 代理协议。" || slices.Contains(m.network.Controls, icon.ID) || hasAction(m.targets, layout.TooltipPrefix+"ports.http") {
		t.Fatalf("unexpected tooltip binding or focus stops: %+v, %v", icon, m.network.Controls)
	}
	m, _ = update(m, tea.MouseMotionMsg{X: icon.X, Y: icon.Y})
	if m.tooltip.open != "" || m.tooltip.pointer.ID != icon.ID {
		t.Fatal("hovering the icon should arm the common tooltip delay")
	}
	m, _ = update(m, m.tooltip.generation)
	if m.tooltip.bounds.W == 0 || !strings.Contains(ansi.Strip(m.screen), icon.Tooltip.Text) {
		t.Fatal("hover did not show an explanation above the modal")
	}
	if box := m.tooltip.bounds; box.X != m.network.BodyBounds.X || box.Y+box.H != icon.Y {
		t.Fatalf("tooltip %+v should sit above the icon within the left edge of the dialog body at %d", box, m.network.BodyBounds.X)
	}
	m, _ = update(m, tea.MouseMotionMsg{X: icon.X - 1, Y: icon.Y})
	m, _ = click(m, icon)
	if m.tooltip.open != "" || m.network.Focus != id {
		t.Fatal("leaving or clicking an icon changed form focus or left the explanation open")
	}
	before := m.network.Field(id).Value()
	for _, mark := range []string{"?", "？"} {
		m, _ = update(m, key(mark))
	}
	if !strings.Contains(m.network.Field(id).Value(), "?？") || m.tooltip.open != "" || m.keyHints.pending {
		t.Fatal("typed question marks must belong to the annotated field")
	}
	m.network.Field(id).SetValue(before)
	if footer := ansi.Strip(strings.Split(m.screen, "\n")[m.height-1]); !strings.Contains(footer, m.tr("tooltip.editShortcut")) {
		t.Fatalf("the field should advertise F1 for its explanation: %s", footer)
	}
	m, _ = update(m, special(tea.KeyF1))
	if m.tooltip.bounds.W == 0 || !m.tooltip.keyboard {
		t.Fatal("F1 did not show the focused port's tooltip")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.tooltip.open != "" || !m.network.HasFieldTooltips() {
		t.Fatal("Escape should close only the explanation")
	}
	m, _ = clickTarget(t, m, "ports.http")
	m, _ = update(m, special(tea.KeyF1))
	if m.tooltip.open != "" || m.network.Field("ports.http").Value() != "" {
		t.Fatal("HTTP has no explanation and should not receive the shortcut as input")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.network.Open || m.tooltip.focused(id).ID != "" {
		t.Fatal("closing the modal must drop its tooltip anchors")
	}
}

func TestProxyPortTooltipHidesCursorOverItsText(t *testing.T) {
	m := portsModel(t, &fakeBackend{snapshot: settingsTestSnapshot()})
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 24})
	m, _ = clickTarget(t, m, "ports.http")
	cursor := m.inputCursor()
	icon := findTarget(t, m, layout.TooltipPrefix+"ports.socks")
	m, _ = update(m, tea.MouseMotionMsg{X: icon.X, Y: icon.Y})
	m, _ = update(m, m.tooltip.generation)
	if cursor == nil || !layout.Overlap(m.tooltip.bounds, layout.Region{X: cursor.X, Y: cursor.Y, W: 1, H: 1}) {
		t.Fatal("expected a tooltip over the active HTTP input")
	}
	if m.inputCursor() != nil {
		t.Fatal("the hardware cursor should stay behind the tooltip")
	}
}

func TestProxyPortTooltipExplainsUnknownPlatform(t *testing.T) {
	m := portsModel(t, &fakeBackend{snapshot: settingsTestSnapshot()})
	for _, platform := range []string{"windows", "darwin", "linux", "android", ""} {
		m.network.Current.CoreOS = platform
		m.layout()
		for _, id := range []string{"ports.redir", "ports.tproxy"} {
			icon := tooltipAnchor(m.targets, layout.TooltipPrefix+id)
			if platform == "windows" || platform == "darwin" && id == "ports.tproxy" {
				if icon.ID != "" {
					t.Errorf("%s: hidden %s still has a tooltip", platform, id)
				}
				continue
			}
			key := network.AccessKey(id) + ".tooltip"
			if platform == "" {
				key += ".unknownPlatform"
			}
			if icon.Tooltip.Text != m.tr(key) {
				t.Errorf("%s: incorrect %s explanation: %q", platform, id, icon.Tooltip.Text)
			}
		}
	}
}

func TestProxyPortTooltipRevealsFieldAfterScrolling(t *testing.T) {
	m := portsModel(t, &fakeBackend{snapshot: settingsTestSnapshot()})
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 13})
	m.network.Viewport.GotoBottom()
	m.renderLayout()
	if m.tooltip.offscreen.Tooltip.Owner != m.network.Focus {
		t.Fatal("fixture should have scrolled the focused port out of view")
	}
	m, _ = update(m, special(tea.KeyF1))
	if m.tooltip.bounds.W == 0 || m.tooltip.offscreen.ID != "" {
		t.Fatal("keyboard explanation did not reveal its focused field")
	}
	assertCanvas(t, m.screen, m.width, m.height)
}
