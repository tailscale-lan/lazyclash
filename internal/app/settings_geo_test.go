package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestListenerEditPublishesOnlyTheValidatedGeoFilesAndRollsBackTogether(t *testing.T) {
	for _, confirm := range []bool{true, false} {
		t.Run(fmt.Sprintf("ports-confirmed-%v", confirm), func(t *testing.T) {
			a, svc := runningApp(t)
			m, old, err := a.load()
			testutil.NoError(t, err)
			_, _, data := a.paths()
			live := filepath.Join(data, "GeoSite.dat")
			original := geotest.GeoSite()
			write(t, live, original)
			var validated []byte
			validations := 0
			a.Validate = func(ctx context.Context, _, _, dir string) error {
				validations++
				validated = bytes.ReplaceAll(original, []byte("example.com"), []byte(fmt.Sprintf("example.%03d", validations)))
				return os.WriteFile(filepath.Join(dir, "GeoSite.dat"), validated, 0600)
			}
			proposed := manifestSettings(m)
			proposed.MixedPort = availableSettings(t).MixedPort
			plan, err := a.PrepareRuntimeSettings(t.Context(), proposed)
			if err != nil || !plan.RestartRequired || !bytes.Equal(read(t, live), original) || len(svc.actions) != 0 {
				t.Fatalf("preview mutated live data or missed the required restart: restart=%v actions=%v err=%v", plan.RestartRequired, svc.actions, err)
			}
			readback := proposed.MixedPort
			if !confirm {
				readback = m.Port
			}
			serveConfigReadback(a, fmt.Sprintf(`{"mixed-port":%d}`, readback))
			seen := false
			svc.actionHook = func(_ context.Context, action string) error {
				if action == "restart" && !seen {
					if !bytes.Equal(read(t, live), validated) {
						t.Fatal("restarted before publishing the exact files used at save time")
					}
					seen = true
				}
				return nil
			}
			out, err := a.ApplyRuntimeSettings(t.Context(), plan)
			_, current, loadErr := a.load()
			if !seen || validations != 2 || loadErr != nil || !svc.active {
				t.Fatalf("validations=%d restart=%v load=%v apply=%v", validations, seen, loadErr, err)
			}
			if confirm {
				if err != nil || current == old || !out.Restarted || out.HotApplied || !bytes.Equal(read(t, live), validated) {
					t.Fatalf("listener/GeoData publication failed: %+v %v", out, err)
				}
			} else if err == nil || current != old || !bytes.Equal(read(t, live), original) {
				t.Fatal("failed listener confirmation did not restore old settings and old GEO data")
			}
			assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
		})
	}
}

func TestListenerEditRequestsNewReviewWhenGeoRepairRequiresRestart(t *testing.T) {
	a, svc := runningApp(t)
	m, old, err := a.load()
	testutil.NoError(t, err)
	proposed := manifestSettings(m)
	proposed.MixedPort = availableSettings(t).MixedPort
	plan, err := a.PrepareRuntimeSettings(t.Context(), proposed)
	if err != nil || plan.RestartRequired {
		t.Fatalf("expected a hot plan, err=%v", err)
	}
	a.Validate = func(_ context.Context, _, _, dir string) error {
		return os.WriteFile(filepath.Join(dir, "GeoSite.dat"), geotest.GeoSite(), 0600)
	}
	if _, err := a.ApplyRuntimeSettings(t.Context(), plan); err == nil {
		t.Fatal("restarted a process without review")
	}
	_, current, err := a.load()
	if err != nil || current != old || len(svc.actions) != 0 {
		t.Fatalf("superseded plan modified the service or generation: %v %v", svc.actions, err)
	}
	_, _, data := a.paths()
	assertMissing(t, filepath.Join(data, "GeoSite.dat"))
}

func TestTUNEditKeepsValidatedGeoRepairAcrossPolicyFailure(t *testing.T) {
	for _, tc := range []struct {
		name           string
		active, reject bool
	}{
		{"stopped", false, false},
		{"running", true, false},
		{"running-policy-rejected", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, svc := installedApp(t)
			manager := attachTUN(t, a, svc)
			svc.active = tc.active

			_, config, data := a.paths()
			original := read(t, config)
			asset := geotest.GeoSite()
			validations := 0
			a.Validate = func(_ context.Context, _, file, dir string) error {
				validations++
				db := filepath.Join(dir, "GeoSite.dat")
				if bytes.Equal(read(t, file), original) {
					if !bytes.Equal(asset, read(t, db)) {
						t.Fatal("old policy was not validated with the prepared file")
					}
					// The original DNS policy also uses GeoIP. Both policies must
					// have been tested against the final set before touching runtime.
					return os.WriteFile(filepath.Join(dir, "GeoIP.dat"), geotest.GeoIP(), 0600)
				}
				return os.WriteFile(db, asset, 0600)
			}
			manager.policyHook = func(enabled bool) error {
				if !bytes.Equal(read(t, filepath.Join(data, "GeoSite.dat")), asset) {
					t.Fatal("TUN permission change ran before the old policy had usable GEO data")
				}
				if enabled && tc.reject {
					return errors.New("permission change rejected")
				}
				return nil
			}
			err := a.SetTUN(t.Context(), true)
			m, _, loadErr := a.load()
			if (err != nil) != tc.reject || loadErr != nil || validations != 3 || m.TUN == tc.reject || manager.policy != (m.TUN && tc.active) || svc.active != tc.active {
				t.Fatalf("repaired TUN transition: policy=%v validations=%d load=%v error=%v", manager.policy, validations, loadErr, err)
			}
			if !bytes.Equal(read(t, filepath.Join(data, "GeoSite.dat")), asset) ||
				!bytes.Equal(read(t, filepath.Join(data, "GeoIP.dat")), geotest.GeoIP()) {
				t.Fatal("independent old-policy repair was lost")
			}
			assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
		})
	}
}
