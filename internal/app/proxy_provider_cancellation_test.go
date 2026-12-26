package app

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/testutil"
)

// The second client starts its GET after dispatch. The PUT may have taken
// effect before cancellation, while its HTTP reply never reached the writer.
func TestCancelledProxyProviderUpdateInvalidatesConcurrentSnapshot(t *testing.T) {
	writer, svc := runningApp(t)
	reader, _ := testApp(t)
	reader.Home, reader.SettingsDir, reader.Service = writer.Home, writer.SettingsDir, svc
	cancelUpdate := pendingProxyProviderUpdate(t, writer)
	got, err := interleaveControllerRead(t, reader, "/proxies", reader.Snapshot, func(context.Context) {
		cancelUpdate()
	})
	if _, ok := got.Proxies["new"]; !ok || err != nil {
		t.Fatalf("did not retry stale proxy directory after cancellation: %v", err)
	}
}

func TestCancelledProxyProviderUpdateSkipsBusyOrChangedInstance(t *testing.T) {
	for _, state := range []string{"busy", "stopped"} {
		t.Run(state, func(t *testing.T) {
			a, svc := runningApp(t)
			cancelUpdate := pendingProxyProviderUpdate(t, a)
			path := filepath.Join(a.Home, controllerRevisionFile)
			revision := string(read(t, path))
			if state == "busy" {
				release, err := store.Lock(t.Context(), a.Home)
				testutil.NoError(t, err)
				defer release()
			} else {
				svc.active = false
			}
			cancelUpdate()
			if string(read(t, path)) != revision {
				t.Fatal("unexpected write after cancellation")
			}
		})
	}
}

func pendingProxyProviderUpdate(t *testing.T, a *App) func() {
	t.Helper()
	dispatched := make(chan struct{})
	a.HTTP.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet {
			return proxyTestResponse(r, `{"providers":{"remote":{"name":"remote","type":"Proxy","vehicleType":"HTTP","proxies":[]}}}`), nil
		}
		close(dispatched)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- a.updateProxyProvider(ctx, "remote", nil) }()
	select {
	case <-dispatched:
	case err := <-done:
		t.Fatalf("provider update not dispatched: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("provider update not dispatched")
	}
	return func() {
		t.Helper()
		cancel()
		select {
		case err := <-done:
			var d *diag.Error
			if !errors.Is(err, context.Canceled) || !errors.As(err, &d) || d.Code != "diagnostic.runtime.providerUnconfirmed" {
				t.Fatalf("incorrect cancellation outcome: %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("cancelled update did not return promptly")
		}
	}
}
