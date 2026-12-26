package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func TestGeoMaintenanceHintMatchesTheAvailableAction(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, active := range []bool{true, false} {
			s := settingsTestSnapshot()
			start, pending := "geo.action.prepare", "geo.action.cancelPreparation"
			if active {
				s.Service.Active, s.Service.State = true, "active"
				start, pending = "geo.action.update", "geo.action.stopWaiting"
			}
			m := ready(&fakeBackend{snapshot: s})
			directionCleanup(t, &m)
			m.page, m.settings.Tab, m.focus = "settings", settings.Resources, settings.GeoID
			m.width, m.height, m.locale = 120, 32, i18n.New(language)
			m.revealContentFocus()
			m.layout()
			check := func(key string) {
				t.Helper()
				rows := strings.Split(ansi.Strip(m.screen), "\n")
				if !m.targetVisible(settings.GeoID) || !strings.Contains(rows[len(rows)-1], "Enter "+m.tr(key)) {
					t.Fatalf("expected GeoData action %q in the footer:\n%s", key, ansi.Strip(m.screen))
				}
			}
			check(start)
			m, _ = update(m, special(tea.KeyEnter))
			check(pending)
			m, _ = update(m, special(tea.KeyEnter))
			if m.opCtx.Err() == nil {
				t.Fatal("second activation should cancel the pending request")
			}
			m.notification.operation.Key = "refresh"
			if got := m.contextHelp(); got != m.tr("navigation.hints.busy") {
				t.Fatalf("unrelated work exposed a GeoData action: %q", got)
			}
		}
	}
}

func TestGeoMaintenanceUsesServiceStateAndSupportsStoppingTheWait(t *testing.T) {
	for _, running := range []bool{false, true} {
		b := &fakeBackend{snapshot: settingsTestSnapshot()}
		network := download.Config{Method: download.MethodAccelerated, Prefix: "https://example.invalid/"}
		b.prefs.Network = network
		b.snapshot.Service.Active = running
		if running {
			b.snapshot.Service.State = "active"
		}
		stops, updates := 0, 0
		b.prepareGeo = func(_ context.Context, cfg download.Config, _ func(download.Progress)) (app.GeoPreparation, error) {
			stops++
			if cfg != network.Normalized() {
				t.Fatalf("download method changed: %+v", cfg)
			}
			return app.GeoPreparation{Present: []string{"GeoSite.dat"}}, nil
		}
		b.updateGeo = func(ctx context.Context) error {
			updates++
			if err := ctx.Err(); err != nil {
				return diag.New("diagnostic.geo.updateWaitStopped", "stopped waiting for the GEO update, Mihomo may continue updating: %w", err)
			}
			return nil
		}
		m := ready(b)
		m.page, m.settings.Tab, m.focus, m.width, m.height = "settings", settings.Resources, settings.GeoID, 150, 46
		m.layout()
		m, run := clickTarget(t, m, settings.GeoID)
		if !m.busy || run == nil {
			t.Fatal("resource page did not start an action")
		}
		if running {
			if !strings.Contains(m.screen, m.tr("geo.action.stopWaiting")) {
				t.Fatal("running check did not expose Stop waiting")
			}
			m, _ = update(m, key("enter"))
			if m.opCtx.Err() == nil {
				t.Fatal("keyboard action did not cancel the request context")
			}
		}
		m, _ = update(m, inlineOperationMsg(t, run))
		if len(m.notification.Items) == 0 || m.notification.Items[len(m.notification.Items)-1].Silent {
			t.Fatal("GeoData completion was hidden from the resource page")
		}
		if running {
			if updates != 1 || stops != 0 || !strings.Contains(m.message, m.tr("geo.result.stoppedWaiting")) {
				t.Fatalf("incorrect active update result: updates=%d prepares=%d message=%q", updates, stops, m.message)
			}
		} else if stops != 1 || updates != 0 || !strings.Contains(m.message, "GeoSite.dat") {
			t.Fatalf("incorrect stopped result: updates=%d prepares=%d message=%q", updates, stops, m.message)
		}
	}
}
