package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestOccupiedDefaultPortsAllowStoppedInstallationButPreventStart(t *testing.T) {
	a, svc := testApp(t)
	checks := 0
	a.CheckPorts = func(string, int) error {
		checks++
		return errors.New("fixture port occupied")
	}
	if _, err := a.Snapshot(t.Context()); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "mihomo")
	testutil.NoError(t, os.WriteFile(local, []byte("fixture engine"), 0700))
	plan, err := a.PrepareInstall(t.Context(), release.Info{}, local, false)
	if err != nil || plan.BlockedReason != "" || len(plan.Warnings) != 0 {
		t.Fatalf("install preflight incorrectly blocked on ports it will not open: %+v %v", plan, err)
	}
	if _, err := a.InstallCore(t.Context(), plan, download.Config{}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Snapshot(t.Context()); err != nil {
		t.Fatal(err)
	}
	if checks != 0 || svc.active || len(svc.actions) != 0 {
		t.Fatal("reading or installing a stopped instance probed ports or touched the service")
	}
	if err := a.Control(t.Context(), "start"); err == nil || !strings.Contains(err.Error(), "fixture port occupied") {
		t.Fatal("start did not recheck occupied runtime ports", err)
	}
	if checks != 1 || svc.active || len(svc.actions) != 0 {
		t.Fatal("failed start stopped another service or started the managed unit")
	}
}
