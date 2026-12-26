package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
)

// Both queries take a shared instance lock. Even rebinding the adapter to
// the same policy from two readers is a data race.
func TestConcurrentReadsPreserveServicePolicy(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		name := "concurrent update checks"
		if mixed {
			name = "runtime config during update check"
		}
		t.Run(name, func(t *testing.T) {
			a, _ := updateFixture(t, "v1.19.0")
			svc := &service.Systemd{Name: a.Name, Scope: service.User, UnitDir: t.TempDir(), Lifecycle: "/stable"}
			a.Service = svc
			start := make(chan struct{})
			var readers sync.WaitGroup
			for i := range 4 {
				readers.Go(func() {
					<-start
					for range 3 {
						if mixed && i%2 == 0 {
							raw, err := a.ReadRuntimeConfig(t.Context())
							if err != nil || len(raw) == 0 {
								t.Errorf("read runtime config: %v (size %d)", err, len(raw))
							}
							continue
						}
						check, err := a.CheckUpdate(t.Context(), "", download.Config{})
						if err != nil || check.InstalledError != "" || check.InstalledVersion != "v1.19.0" {
							t.Errorf("check update: %v, installed version %q, error %q", err, check.InstalledVersion, check.InstalledError)
						}
					}
				})
			}
			close(start)
			readers.Wait()
			if a.Service != svc || svc.Lifecycle != "/stable" {
				t.Fatal("reading the installation changed the shared service policy")
			}
		})
	}
}

// Force a second reader into the version probe and a writer into the network
// phase. A fix that serializes the readers or extends the lock past the local
// observation would block one of these operations.
func TestServicePolicyAcrossInterleavedGenerationReads(t *testing.T) {
	a, _ := updateFixture(t, "v1.19.0")
	svc := &service.Systemd{Name: a.Name, Scope: service.User, UnitDir: t.TempDir(), Lifecycle: "/stable"}
	a.Service = svc
	version, query := a.Version, a.QueryLatest
	a.Version = func(ctx context.Context, path string) (string, error) {
		readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if raw, err := a.ReadRuntimeConfig(readCtx); err != nil || len(raw) == 0 {
			t.Fatalf("runtime config during local probe: %v (size %d)", err, len(raw))
		}
		if svc.Lifecycle != "/stable" {
			t.Error("overlapping readers rebound the shared service")
		}
		return version(ctx, path)
	}
	a.QueryLatest = func(ctx context.Context, channel mihomo.Channel, cfg download.Config) (string, error) {
		switchRuntimeGeneration(t, a)
		return query(ctx, channel, cfg)
	}
	previous := checkedUpgrade(t, a)
	a.Version, a.QueryLatest = version, query
	current := checkedUpgrade(t, a)
	if previous.guard == current.guard {
		t.Fatal("update check lost the generation observed before the network query")
	}
	if a.Service != svc || svc.Lifecycle != "/stable" {
		t.Fatal("switching generations altered the shared service policy")
	}
}
