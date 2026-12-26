package app

import (
	"context"
	"errors"
	"testing"

	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

type delayProcessInspector struct {
	Services
	status              service.Status
	err                 error
	processReads, reads int
}

func (s *delayProcessInspector) Inspect(context.Context) (service.Status, error) {
	s.reads++
	return s.status, nil
}

func (s *delayProcessInspector) InspectProcess(context.Context) (service.Status, error) {
	s.processReads++
	return s.status, s.err
}

func TestProxyDelayChecksCurrentProcessWithoutFullServiceInspection(t *testing.T) {
	a, services := installedApp(t)
	_, generation, err := a.load()
	testutil.NoError(t, err)
	inspect := &delayProcessInspector{Services: services, status: service.Status{Active: true, PID: 123, StartTimestampMonotonic: 456}}
	a.Service = inspect
	target := ProxyDelayTarget{key: ProxyDelayKey{Source: ProxyDelaySource{ConfigSource: ConfigSource{Installation: "owned", Generation: generation, PID: 123, Started: 456}}}}
	if err := a.checkProxyDelayProcess(t.Context(), target); err != nil {
		t.Fatalf("current process was rejected: %v", err)
	}
	inspect.status.StartTimestampMonotonic++
	if err := a.checkProxyDelayProcess(t.Context(), target); err == nil {
		t.Fatal("replacement using the same PID was accepted")
	}
	if inspect.processReads != 2 || inspect.reads != 0 {
		t.Fatalf("got %d process checks and %d full status checks, want 2 and 0", inspect.processReads, inspect.reads)
	}
	inspect.err = errors.New("service manager unavailable")
	var runtimeFailure proxyDelayRuntimeError
	if err := a.checkProxyDelayProcess(t.Context(), target); !errors.As(err, &runtimeFailure) || !errors.Is(err, inspect.err) {
		t.Fatalf("process inspection failure was not reported as a shared runtime error: %v", err)
	}
}
