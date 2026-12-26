package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestTerminalSettingsPublishPortPreferenceAndValidatedGeoTogether(t *testing.T) {
	for _, scenario := range []string{"commit", "port taken after stop", "interrupted-before-commit"} {
		t.Run(scenario, func(t *testing.T) {
			a, svc := installedApp(t)
			ctx := t.Context()
			previous := TerminalPreferences{DefaultEnabled: true}
			proposed := TerminalPreferences{}
			testutil.NoError(t, a.saveTerminalDefaultLocked(ctx, &previous.DefaultEnabled))
			m, old, err := a.load()
			testutil.NoError(t, err)
			_, _, live := a.paths()
			db := filepath.Join(live, "GeoSite.dat")
			original := geotest.GeoSite()
			replacement := bytes.ReplaceAll(original, []byte("example.com"), []byte("example.net"))
			write(t, db, original)
			a.Validate = func(_ context.Context, _, _, dir string) error {
				return os.WriteFile(filepath.Join(dir, "GeoSite.dat"), replacement, 0600)
			}
			svc.active = true
			current := manifestSettings(m)
			next := current
			next.MixedPort = availableSettings(t).MixedPort
			serveConfigReadback(a, fmt.Sprintf(`{"mixed-port":%d}`, next.MixedPort))
			plan, err := a.PrepareRuntimeSettingsEdit(ctx, current, next)
			if err != nil || !plan.RestartRequired {
				t.Fatalf("missing GeoData restart in reviewed settings: restart=%v err=%v", plan.RestartRequired, err)
			}
			journal := filepath.Join(a.Home, "apply-pending.json")
			wantPort, wantPrefs, wantDB := current.MixedPort, previous, original
			switch scenario {
			case "commit":
				wantPort, wantPrefs, wantDB = next.MixedPort, proposed, replacement
				result, err := a.ApplyTerminalSettings(ctx, plan, previous, proposed)
				if err != nil || !result.Changed || !result.Restarted || result.Settings.MixedPort != next.MixedPort {
					t.Fatalf("combined terminal save: changed=%v restarted=%v port=%d err=%v", result.Changed, result.Restarted, result.Settings.MixedPort, err)
				}
			case "port taken after stop":
				// Force the race between the initial review and the final
				// port check, after GeoData has already been staged.
				addr := fmt.Sprintf("127.0.0.1:%d", next.MixedPort)
				var owner net.Listener
				svc.actionHook = func(_ context.Context, action string) error {
					if action == "stop" && owner == nil {
						var err error
						owner, err = net.Listen("tcp", addr)
						if err != nil {
							return err
						}
						t.Cleanup(func() { _ = owner.Close() })
					}
					return nil
				}
				_, err := a.ApplyTerminalSettings(ctx, plan, previous, proposed)
				var occupied *occupiedListener
				if owner == nil || !errors.As(err, &occupied) || occupied.endpoint.Address != addr {
					t.Fatalf("late port conflict not reported: %v", err)
				}
			case "interrupted-before-commit":
				// Capture a real journal after installing the new port and database.
				interrupted := errors.New("management process interrupted")
				svc.actionHook = func(_ context.Context, action string) error {
					if action == "restart" {
						// Do not mistake a compensating restart for publication.
						target, err := os.Readlink(filepath.Join(a.Home, "installation", "current"))
						if err != nil {
							return err
						}
						if target != old && generationName.MatchString(target) {
							panic(interrupted)
						}
					}
					return nil
				}
				func() {
					defer func() {
						if p := recover(); p != nil && p != interrupted {
							panic(p)
						}
					}()
					_, err := a.ApplyTerminalSettings(ctx, plan, previous, proposed)
					t.Fatalf("did not reach the candidate restart: %v", err)
				}()
				svc.actionHook = nil
				var p pending
				if err := json.Unmarshal(read(t, journal), &p); err != nil || p.Geo == nil || !p.Geo.Ready || p.Geo.Committed ||
					p.PreviousTerminalDefault == nil || !*p.PreviousTerminalDefault {
					t.Fatalf("missing GEO or terminal preference rollback record: %v", err)
				}
				m, generation, err := a.load()
				if err != nil || generation != p.New || m.Port != next.MixedPort || !bytes.Equal(read(t, db), replacement) {
					t.Fatalf("interruption did not preserve the candidate state: generation=%s err=%v", generation, err)
				}
				// Reproduce SIGKILL after the preference write but before the
				// transaction's commit marker. A shell must still see the old value.
				testutil.NoError(t, a.saveTerminalDefaultLocked(ctx, &proposed.DefaultEnabled))
				if a.TerminalDefaultNamespace(ctx) == "" {
					t.Fatal("a new terminal adopted the pending preference")
				}
				if _, err := a.Snapshot(ctx); err != nil {
					t.Fatal(err)
				}
			}
			m, generation, err := a.load()
			if err != nil || m.Port != wantPort || (generation != old) != (scenario == "commit") ||
				!svc.active || !bytes.Equal(read(t, db), wantDB) {
				t.Fatalf("port, GeoData, or service state diverged: port=%d generation=%q active=%v err=%v", m.Port, generation, svc.active, err)
			}
			prefs, err := a.ReadPreferences(ctx)
			if err != nil || prefs.TerminalDefault != wantPrefs.DefaultEnabled || prefs.TerminalBypass != "" {
				t.Fatalf("terminal preferences = (%v, %q), want %+v, err=%v", prefs.TerminalDefault, prefs.TerminalBypass, wantPrefs, err)
			}
			assertMissing(t, journal)
		})
	}
}
