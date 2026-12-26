package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/tui/panels/providers"
)

func TestProviderUnconfirmedAfterPanelChange(t *testing.T) {
	for _, scenario := range []string{"current", "closed", "reloaded", "cancelled before dispatch"} {
		t.Run(scenario, func(t *testing.T) {
			m, b := proxyProviderPanelModel(t)
			defer func() { m.providers.Stop(); m.stopRuntime(); m.stopCoreStatus() }()
			m.closeProviders()
			startListRuntime(&m)
			b.snapshot = m.snapshot
			m.updateProviders(m.openProviders(providers.Proxies)())
			m.layout()
			b.update = func(context.Context, string) error {
				// The controller received the update before the client lost confirmation.
				return diag.New("diagnostic.runtime.providerUnconfirmed", "The provider update may have taken effect. %w", context.Canceled)
			}
			m.focus = "provider.update." + b.proxies[0].Name
			cmd, _ := m.handleKey(special(tea.KeyEnter))
			if cmd == nil {
				t.Fatal("update was not queued")
			}
			if scenario == "cancelled before dispatch" {
				m.closeProviders()
			}
			result := cmd()
			switch scenario {
			case "closed":
				m.closeProviders()
			case "reloaded":
				next := m.snapshot
				pinListSource(&next, "B")
				m, _ = update(m, heartbeatFor(m, next, time.Now()))
			}
			id := m.statusGeneration
			m, _ = update(m, result)
			switch scenario {
			case "cancelled before dispatch":
				if len(m.notification.Items) > 0 || len(b.updates) > 0 {
					t.Fatal("a canceled queue item was sent or reported as an uncertain write")
				}
			case "current":
				screen := ansi.Strip(m.screen)
				if !strings.Contains(screen, "may have taken effect") || strings.Contains(screen, m.tr("providers.failed", "")) || len(m.notification.Items) > 0 {
					t.Fatal("the live row lost the uncertain outcome or incorrectly announced failure")
				}
			default:
				if len(m.notification.Items) != 1 || m.notification.Items[0].Kind != "warning" ||
					!strings.Contains(m.notification.Items[0].Message, "may have taken effect") {
					t.Fatal("the panel departed and lost the unconfirmed update")
				}
				if scenario == "reloaded" && (id != m.statusGeneration || strings.Contains(ansi.Strip(m.screen), b.proxies[0].Name)) {
					t.Fatal("old completion restarted the refresh or restored stale names")
				}
				if scenario == "closed" && m.providersOpen {
					t.Fatal("the warning reopened the closed panel")
				}
			}
		})
	}
}
