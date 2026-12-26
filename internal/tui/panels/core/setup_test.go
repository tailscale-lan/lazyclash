package core

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func setupCard(language string, step Step) SetupView {
	w := New()
	w.Step, w.Inline = step, true
	w.Plan = app.InstallPlan{Operation: "install", Release: release.Info{Version: "v1.19.33", Size: 1024}}
	locale := i18n.New(language)
	return SetupView{
		Model: &w, Now: time.Unix(100, 0),
		SetupStatus: SetupStatus{Snapshot: &app.Snapshot{}, Fresh: true, TransferView: TransferView{Locale: locale, Icons: widget.BasicIcons}},
		Bar:         widget.Progress{Style: widget.ProgressStrip, Surface: theme.Panel, FullColor: theme.Info, EmptyColor: theme.Divider},
		Form:        SourceForm{Model: &w, Locale: locale, Inline: true},
	}
}

func TestSetupEnvironmentPanel(t *testing.T) {
	const inset, height = 3, 17
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		v := setupCard(lang, Source)
		v.Snapshot.Capabilities = app.Capabilities{Backend: "builtin", Scope: "user", Runtime: app.Capability{Supported: true}}
		d := builder{SetupView: &v}
		tr := v.Locale.T
		manager := tr("dashboard.setup.userManager", tr("runtime.backend.builtin"))
		for _, width := range []int{36, 60} {
			lines := d.sidePanel(width, height, inset)
			for i, line := range lines {
				lines[i] = strings.TrimRight(ansi.Strip(line), " ")
			}
			pad := strings.Repeat(" ", inset)
			pair := func(key, value string) string {
				return pad + layout.Pair(tr(key), value, width-2*inset)
			}
			profileRow := 9
			if lang == i18n.English && width == 36 {
				if lines[6] != pad+tr("dashboard.setup.manager") || lines[7] != pad+manager {
					t.Fatalf("long service manager should wrap: %q", lines[6:8])
				}
				profileRow++
			} else if lines[6] != pair("dashboard.setup.manager", manager) {
				t.Fatalf("misaligned service manager: %q", lines[6])
			}
			if len(lines) != height || lines[2] != pad+tr("dashboard.setup.environment") ||
				lines[4] != pair("wizard.platform", platformName()) ||
				lines[profileRow-2] != "" || lines[profileRow-1] != "" ||
				lines[profileRow] != pad+tr("dashboard.setup.profilesTitle") || lines[profileRow+1] != "" {
				t.Fatalf("%s, width %d: unexpected environment layout:\n%s", lang, width, strings.Join(lines, "\n"))
			}
			hint := strings.Join(strings.Fields(strings.Join(lines[profileRow+2:], " ")), " ")
			if hint != tr("dashboard.setup.profilesHint") {
				t.Fatalf("%s, width %d: incomplete hint %q", lang, width, hint)
			}
		}
	}
}

// Entry focus must name a visible action, even if the old page remembered
// a control that disappeared while the installer was in the background.
func (v SetupView) checkEntry(t *testing.T, saved, want string, extra ...string) InstallCard {
	t.Helper()
	card := v.Card(112, 45, 0, true)
	target := v.EntryTarget(v.Model, saved, card.Targets)
	if target.ID != want {
		t.Fatalf("return from %q went to %q, want %q", saved, target.ID, want)
	}
	for _, id := range append(extra, want) {
		hit, ok := layout.Find(card.Targets, id)
		if !ok || hit.W <= 0 || hit.Y < 0 || hit.Y >= len(card.Lines) || hit.X < card.Panel.X || hit.X+hit.W > card.Panel.X+card.Panel.W {
			t.Fatalf("missing or clipped %s: %+v\n%s", id, hit, ansi.Strip(strings.Join(card.Lines, "\n")))
		}
	}
	return card
}

func TestSetupSourceRecoveryAndReplacement(t *testing.T) {
	v := setupCard(i18n.English, Source)
	v.Guided = true
	w := v.Model
	route := download.Config{}.Normalized()
	if w.CanInstall(false, route, route) {
		t.Fatal("unresolved release appeared ready")
	}
	w.Problem, w.FailedKind = "lookup failure", "install-check"
	card := v.checkEntry(t, "setup.install", "setup.resolve", "setup.choose-file", "setup.change-route")
	if !card.Floating() || !strings.Contains(ansi.Strip(strings.Join(card.Lines, "\n")), v.Locale.T("dashboard.setup.environment")) {
		t.Fatal("recovery options displaced the card in a tall view")
	}
	w.SelectSource("local")
	w.Local.SetValue("relative")
	if w.CanInstall(true, route, route) {
		t.Fatal("accepted relative path")
	}
	w.Local.SetValue(filepath.Join(t.TempDir(), "mihomo"))
	v.CanInstall = w.CanInstall(true, route, route)
	if !v.CanInstall {
		t.Fatal("offline installation blocked")
	}
	v.checkEntry(t, "setup.choose-file", "setup.install", "setup.local")
	w.Step, w.Focus = Confirm, "back"
	w.Plan.ExistingVersion = "v1.19.32"
	w.Plan.Release.Version = "v1.19.33"
	v.CanInstall = w.CanInstall(true, route, route)
	card = v.checkEntry(t, "setup.install", "setup.back", "setup.install")
	if !v.CanInstall || !strings.Contains(ansi.Strip(strings.Join(card.Lines, "\n")), "v1.19.32 → v1.19.33") {
		t.Fatal("replacement must review both versions")
	}
	w.Plan.BlockedReason = "conflict"
	v.CanInstall = w.CanInstall(false, route, route)
	card = v.checkEntry(t, "", "setup.back")
	if _, ok := layout.Find(card.Targets, "setup.install"); ok || v.CanInstall {
		t.Fatal("offered blocked replacement")
	}
}

func TestSetupResultActionsUseCurrentServiceObservation(t *testing.T) {
	v := setupCard(i18n.English, Result)
	v.Guided = true
	w := v.Model
	w.Problem = "interrupted"
	v.checkEntry(t, "setup.cancel", "setup.retry", "setup.done", "setup.job-route")
	w.Problem = ""
	v.Snapshot.Installed = true
	v.Snapshot.Service.State = "inactive"
	v.Fresh = false
	v.checkEntry(t, "setup.retry", "setup.refresh", "setup.done")
	v.Fresh = true
	ready := v.checkEntry(t, "setup.retry", "setup.start", "setup.import")
	if !strings.Contains(ansi.Strip(strings.Join(ready.Lines, "\n")), v.Locale.T("dashboard.setup.nextStep")) {
		t.Fatal("the completed installation did not explain the next actions")
	}
	v.Snapshot.Service.State, v.Snapshot.Service.Active = "active", true
	card := v.checkEntry(t, "setup.start", "setup.done", "setup.import")
	if _, ok := layout.Find(card.Targets, "setup.start"); ok || !Running(*v.Snapshot) ||
		strings.Contains(ansi.Strip(strings.Join(card.Lines, "\n")), v.Locale.T("dashboard.setup.nextStep")) {
		t.Fatal("running service still offered start")
	}
	v.Snapshot.ServiceError = "cannot read status"
	v.checkEntry(t, "setup.done", "setup.refresh", "setup.import")
}
