package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestGeoStartDuringSupervisorRetryDoesNotDrainSupervisor(t *testing.T) {
	for _, action := range []string{"start", "restart"} {
		t.Run(action, func(t *testing.T) {
			a, svc := installedApp(t)
			unit := &profileLifecycleService{Services: svc, status: service.Status{
				State: "activating", Result: "auto-restart", SupervisorPID: 42,
			}}
			a.Service = unit
			a.Validate = func(_ context.Context, _, _, dir string) error {
				return os.WriteFile(filepath.Join(dir, "GeoSite.dat"), geotest.GeoSite(), 0600)
			}
			_, old, err := a.load()
			testutil.NoError(t, err)
			marker := filepath.Join(a.Home, "runtime-state.json")
			intent, readErr := os.ReadFile(marker)
			if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
				t.Fatal(readErr)
			}
			if err := a.Control(t.Context(), action); err == nil {
				t.Fatal("published GEO data during supervisor backoff")
			}
			_, current, err := a.load()
			got, gotErr := os.ReadFile(marker)
			if gotErr != nil && !errors.Is(gotErr, os.ErrNotExist) {
				t.Fatal(gotErr)
			}
			if err != nil || old != current || len(svc.actions) != 0 || !bytes.Equal(intent, got) || (readErr == nil) != (gotErr == nil) {
				t.Fatalf("refused %s changed the instance: actions=%v load=%v read=%v", action, svc.actions, err, gotErr)
			}
			_, _, live := a.paths()
			assertMissing(t, filepath.Join(live, "GeoSite.dat"))
			assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
		})
	}
}

func TestStoppedGeoFencePreservesAnExternalStart(t *testing.T) {
	for _, action := range []string{"abort", "recover-interruption"} {
		t.Run(action, func(t *testing.T) {
			a, svc := installedApp(t)
			_, old, err := a.load()
			testutil.NoError(t, err)
			_, _, live := a.paths()
			db := filepath.Join(live, "GeoSite.dat")
			write(t, db, []byte("original stale file"))
			externalData := geotest.GeoSite()
			current := filepath.Join(a.Home, "installation", "current")
			interrupted := errors.New("management process exited at the fence")
			arrived := false
			a.Service = monitorService{Services: svc, inspect: func(ctx context.Context) (service.Status, error) {
				target, err := os.Readlink(current)
				testutil.NoError(t, err)
				if target == geoBarrier(old) && !arrived {
					// The last pre-journal inspection was inactive. Another starter
					// got through immediately before the -f fence and updated its DB.
					arrived, svc.active = true, true
					write(t, db, externalData)
					if action == "recover-interruption" {
						panic(interrupted)
					}
				}
				return svc.Inspect(ctx)
			}}
			a.DownloadGeo = func(_ context.Context, kind, path string, _ download.Config, _ func(download.Progress)) error {
				data := map[string][]byte{"mmdb": geotest.CountryMMDB(), "geosite": geotest.GeoSite(),
					"geoip": geotest.GeoIP(), "asn": geotest.ASNMMDB()}
				return os.WriteFile(path, data[kind], 0600)
			}
			if action == "recover-interruption" {
				func() {
					defer func() {
						if recover() != interrupted {
							t.Fatal("did not interrupt inspection at the durable fence")
						}
					}()
					_, _ = a.PrepareDefaultGeo(t.Context(), download.Config{}, nil)
				}()
				if target, err := os.Readlink(current); err != nil || target != geoBarrier(old) {
					t.Fatalf("missing interrupted fence: %q, %v", target, err)
				}
				for range 2 {
					if _, err := a.ListProfiles(t.Context()); err != nil {
						t.Fatal(err)
					}
				}
			} else {
				result, err := a.PrepareDefaultGeo(t.Context(), download.Config{}, nil)
				if err == nil || len(result.Prepared) != 0 {
					t.Fatalf("reported preparation success after external start: %+v", result)
				}
			}
			target, err := os.Readlink(current)
			if err != nil || target != old || !arrived || !svc.active || len(svc.actions) != 0 || !bytes.Equal(read(t, db), externalData) {
				t.Fatalf("failed to preserve external process, data, or original generation: target=%q actions=%v err=%v", target, svc.actions, err)
			}
			assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
			assertMissing(t, filepath.Join(live, "geoip.metadb"))
		})
	}
}
