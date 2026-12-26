package app

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
)

// RuntimeSnapshot is one bounded observation of the owned service. Nil metrics
// mean unavailable, never zero. Totals belong to the current core's counters;
// lazyclash does not integrate rates or persist historical traffic.
type RuntimeSnapshot struct {
	State                 string
	Service               service.Status
	RunningVersion        string
	Generation            string `json:"-"`
	ObservedAt            time.Time
	Traffic               *controller.Traffic
	Connections           *controller.ConnectionSnapshot
	Memory                *uint64
	Error                 string
	TrafficError          string
	ConnectionsError      string
	MemoryError           string
	Diagnostic            error `json:"-"`
	TrafficDiagnostic     error `json:"-"`
	ConnectionsDiagnostic error `json:"-"`
	MemoryDiagnostic      error `json:"-"`
}

// systemd can reuse a PID after a restart. Include its monotonic start time
// when checking that a controller response belongs to the inspected instance.
type runtimeIdentity struct {
	installation string
	pid          int
	started      uint64
}

func processIdentity(installation string, s service.Status) runtimeIdentity {
	return runtimeIdentity{installation: installation, pid: s.PID, started: s.StartTimestampMonotonic}
}

// ConfigSource is the credential-free identity of a live controller list.
// A hot reload changes its generation without replacing the process.
type ConfigSource struct {
	Installation, Generation string
	PID                      int
	Started                  uint64
}

func (id runtimeIdentity) config(generation string) ConfigSource {
	return ConfigSource{Installation: id.installation, Generation: generation, PID: id.pid, Started: id.started}
}

// inspectProcess checks for a restart inside an already verified runtime.
func (a *App) inspectProcess(ctx context.Context) (service.Status, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	inspect := a.Service.Inspect
	if process, ok := a.Service.(interface {
		InspectProcess(context.Context) (service.Status, error)
	}); ok {
		inspect = process.InspectProcess
	}
	return inspect(ctx)
}

// inspectRuntimeLocked checks ownership before exposing the local controller.
// The caller holds the application lock; no metric stream is opened here.
func (a *App) inspectRuntimeLocked(ctx context.Context) (RuntimeSnapshot, controller.Client, runtimeIdentity, error) {
	s := RuntimeSnapshot{State: "uninstalled", ObservedAt: time.Now()}
	m, generation, err := a.load()
	if errors.Is(err, os.ErrNotExist) {
		return s, controller.Client{}, runtimeIdentity{}, nil
	}
	if err != nil {
		return s, controller.Client{}, runtimeIdentity{}, err
	}
	if err := a.requireService(); err != nil {
		s.State, s.Error = "unsupported", err.Error()
		s.Diagnostic = err
		return s, controller.Client{}, runtimeIdentity{}, nil
	}
	s.Service, err = a.verifiedStatus(ctx)
	if err != nil {
		s.State, s.Error = "unavailable", err.Error()
		s.Diagnostic = err
		return s, controller.Client{}, runtimeIdentity{}, nil
	}
	s.State = "stopped"
	if !s.Service.Active {
		return s, controller.Client{}, runtimeIdentity{}, nil
	}
	s.State = "ready"
	s.Generation = generation
	id := processIdentity(m.ID, s.Service)
	return s, a.client(m, s.Service.PID), id, nil
}

func (a *App) Runtime(ctx context.Context) (RuntimeSnapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var s RuntimeSnapshot
	var client controller.Client
	var identity runtimeIdentity
	err := a.locked(ctx, func() error {
		var err error
		s, client, identity, err = a.inspectRuntimeLocked(ctx)
		return err
	})
	if err != nil || s.State != "ready" {
		return s, err
	}
	// Each source can fail independently. In particular /memory's first frame
	// is artificial zero, so its client waits for the following real sample.
	// Network sampling must not hold the lock needed to stop/restart the core.
	var wg sync.WaitGroup
	var versionErr error
	wg.Add(4)
	go func() {
		defer wg.Done()
		s.RunningVersion, versionErr = client.Version(ctx)
	}()
	go func() {
		defer wg.Done()
		value, err := client.Traffic(ctx)
		if err != nil {
			s.TrafficError = err.Error()
			s.TrafficDiagnostic = err
		} else {
			s.Traffic = &value
		}
	}()
	go func() {
		defer wg.Done()
		value, err := client.Connections(ctx)
		if err != nil {
			s.ConnectionsError = err.Error()
			s.ConnectionsDiagnostic = err
		} else {
			s.Connections = &value
		}
	}()
	go func() {
		defer wg.Done()
		value, err := client.Memory(ctx)
		if err != nil {
			s.MemoryError = err.Error()
			s.MemoryDiagnostic = err
		} else {
			s.Memory = &value
		}
	}()
	wg.Wait()
	s.ObservedAt = time.Now()
	if ctx.Err() != nil {
		return s, ctx.Err()
	}
	// A stop, restart or ownership change can happen while samples are in flight.
	// Check again under the same lock as service actions before publishing data.
	err = a.locked(ctx, func() error {
		current, _, currentID, err := a.inspectRuntimeLocked(ctx)
		if err != nil {
			return err
		}
		if current.State != "ready" {
			s = current
			return nil
		}
		if currentID != identity {
			changed := runtimeChanged()
			s = RuntimeSnapshot{State: "unavailable", Service: current.Service, ObservedAt: time.Now(), Error: changed.Error(), Diagnostic: changed}
			return nil
		}
		s.Service, s.Generation = current.Service, current.Generation
		if versionErr != nil {
			s = RuntimeSnapshot{State: "unavailable", Service: current.Service, ObservedAt: time.Now(), Error: versionErr.Error(), Diagnostic: versionErr}
			return nil
		}
		if s.Traffic == nil && s.Connections == nil && s.Memory == nil {
			s.State, s.Error = "unavailable", "Mihomo runtime data is unavailable; retry or check the controller"
		}
		// This also records starts performed outside lazyclash. Observations never
		// write traffic counters or historical usage to disk.
		return a.markHasRunLocked(ctx)
	})
	return s, err
}

func runtimeError(s RuntimeSnapshot) error {
	if s.Error != "" {
		if s.Diagnostic != nil && s.Diagnostic.Error() == s.Error {
			return s.Diagnostic
		}
		return errors.New(s.Error)
	}
	if s.State == "uninstalled" {
		return diag.New("diagnostic.runtime.notInstalled", "Mihomo is not installed")
	}
	return diag.New("diagnostic.runtime.notRunning", "Mihomo is not running; start it before viewing connections")
}

func runtimeChanged() error {
	return diag.New("diagnostic.snapshot.changedRuntime", "Core changed while sampling; reconnecting on the next refresh")
}

func (a *App) Connections(ctx context.Context) (controller.ConnectionSnapshot, error) {
	s, connections, err := readConfigRuntime(a, ctx, controller.Client.Connections, runtimeChanged())
	if err != nil {
		return controller.ConnectionSnapshot{}, err
	}
	if s.State != "ready" {
		return controller.ConnectionSnapshot{}, runtimeError(s.RuntimeSnapshot)
	}
	return connections, nil
}

// CloseConnection serializes the ownership check and exact-ID close against
// local service/configuration changes. A disappearing connection is reported
// without closing another one.
func (a *App) CloseConnection(ctx context.Context, id string) error {
	return a.closeConnection(ctx, id, nil, nil)
}

// CloseObservedConnection checks the lifetime shown in the inspector against
// the live controller, even if it has since reused the same ID.
func (a *App) CloseObservedConnection(ctx context.Context, id string, start time.Time, source ConfigSource) error {
	return a.closeConnection(ctx, id, &start, &source)
}

func (a *App) closeConnection(ctx context.Context, id string, start *time.Time, source *ConfigSource) error {
	if !controller.ValidConnectionID(id) {
		return diag.New("diagnostic.runtime.connectionID", "invalid connection ID")
	}
	return a.withConnectionController(ctx, source, func(ctx context.Context, client controller.Client) error {
		connections, err := client.Connections(ctx)
		if err != nil {
			return err
		}
		for _, connection := range connections.Connections {
			if connection.ID == id && (start == nil || connection.Start.Equal(*start)) {
				return client.CloseConnection(ctx, id)
			}
		}
		return diag.New("diagnostic.runtime.connectionGone", "connection is no longer active; refresh the list")
	})
}

// CloseAllConnections applies only to the process the user inspected.
func (a *App) CloseAllConnections(ctx context.Context, source ConfigSource) error {
	return a.withConnectionController(ctx, &source, func(ctx context.Context, client controller.Client) error {
		return client.CloseAllConnections(ctx)
	})
}

// Recheck the process under the management lock, including time spent waiting
// for the lock. Live connections survive a configuration reload.
func (a *App) withConnectionController(ctx context.Context, source *ConfigSource, run func(context.Context, controller.Client) error) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return a.locked(ctx, func() error {
		s, client, id, err := a.inspectRuntimeLocked(ctx)
		if err != nil {
			return err
		}
		if s.State != "ready" {
			return runtimeError(s)
		}
		if source != nil && (source.Installation != id.installation || source.PID != id.pid || source.Started != id.started) {
			return diag.New("diagnostic.runtime.connectionCoreChanged", "core changed, review the current connections before closing")
		}
		return run(ctx, client)
	})
}
