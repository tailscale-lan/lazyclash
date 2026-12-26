package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestGeoRecoveryAfterBackupBeforeFenceLeavesRunningCoreUntouched(t *testing.T) {
	a, svc := runningApp(t)
	m, old, err := a.load()
	testutil.NoError(t, err)
	_, cfg, live := a.paths()
	next, err := a.writeGeneration(filepath.Dir(live), m, append([]byte("# candidate\n"), read(t, cfg)...))
	testutil.NoError(t, err)
	db := "GeoSite.dat"
	site := geotest.GeoSite()
	p := pending{Old: old, New: next, Active: true, Geo: &geoTransition{
		Kinds: map[string]bool{"geosite": true}, Before: map[string]string{db: digest(site)}, BackupReady: true,
	}}
	if p.OldGuard, err = a.generationGuard(old); err != nil {
		t.Fatal(err)
	}
	if p.NewGuard, err = a.generationGuard(next); err != nil {
		t.Fatal(err)
	}
	undo := a.geoUndoDirectory(p)
	testutil.NoError(t, os.Mkdir(undo, 0700))
	write(t, filepath.Join(undo, db), site)
	raw, err := json.Marshal(p)
	testutil.NoError(t, err)
	journal := filepath.Join(a.Home, "apply-pending.json")
	write(t, journal, raw)
	// The manager died between fsyncing BackupReady and installing the
	// startup fence. The original process subsequently finished an update.
	updated := bytes.ReplaceAll(site, []byte("example.com"), []byte("example.org"))
	write(t, filepath.Join(live, db), updated)
	testutil.NoError(t, a.recover(t.Context()))
	_, current, err := a.load()
	if err != nil || current != old || !svc.active || len(svc.actions) != 0 || !bytes.Equal(read(t, filepath.Join(live, db)), updated) {
		t.Fatalf("disturbed a running old generation after backup: current=%q actions=%v err=%v", current, svc.actions, err)
	}
	assertMissing(t, undo)
	assertMissing(t, journal)
}

func TestGeoRecoveryRestoresRequiredCategoryWhenDATTruncatesBetweenEntries(t *testing.T) {
	a, svc := installedApp(t)
	source := fixtureFile(t, "source.yaml", []byte("rules: ['GEOSITE,QA,DIRECT', 'MATCH,REJECT']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "custom-site", source))
	testutil.NoError(t, a.Apply(t.Context(), "custom-site"))
	m, old, err := a.load()
	testutil.NoError(t, err)
	_, cfg, live := a.paths()
	db := filepath.Join(live, "GeoSite.dat")
	cn := geotest.GeoSite()
	qa := bytes.ReplaceAll(cn, []byte("CN"), []byte("QA"))
	complete := append(bytes.Clone(cn), qa...)
	write(t, db, complete)
	before, err := hashGeoFiles(t.Context(), live)
	testutil.NoError(t, err)
	c := &geoCandidate{Data: t.TempDir(), Before: before, After: maps.Clone(before), Sources: maps.Clone(m.GeoSources)}
	c.Sources["mmdb"] = digest([]byte("different country source"))
	svc.active = true
	status, _ := svc.Inspect(t.Context())
	interrupted := errors.New("management interrupted after signaling stop")
	svc.actionHook = func(_ context.Context, action string) error {
		if action == "stop" {
			// Ends immediately after a complete protobuf entry. This file is
			// structurally valid, but lacks the QA category required by -f.
			write(t, db, cn)
			svc.active = false
			panic(interrupted)
		}
		return nil
	}
	func() {
		defer func() {
			if recover() != interrupted {
				t.Fatal("did not reach the stop after saving the original files")
			}
		}()
		_ = a.publishPreparedGeo(t.Context(), old, m, read(t, cfg), status, c)
	}()
	if _, err := inspectGeoFile(t.Context(), live, "GeoSite.dat", true); err != nil {
		t.Fatal("truncated fixture must pass structural validation", err)
	}
	attempts := 0
	svc.actionHook = func(_ context.Context, action string) error {
		if action == "restart" {
			attempts++
			current, err := os.Readlink(filepath.Join(a.Home, "installation", "current"))
			if err != nil || current != old || !bytes.Contains(read(t, cfg), []byte("GEOSITE,QA,DIRECT")) {
				t.Fatal("did not try the original selected profile", err)
			}
			if !bytes.Contains(read(t, db), qa) {
				return errors.New("Mihomo cannot load the required QA GeoSite category")
			}
		}
		return nil
	}
	for range 2 {
		testutil.NoError(t, a.recover(t.Context()))
	}
	if attempts != 2 || !svc.active || !bytes.Equal(read(t, db), complete) {
		t.Fatalf("expected one readiness failure then recovery using the original GEO bytes: attempts=%d active=%v", attempts, svc.active)
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
}
