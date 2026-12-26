package app

import (
	"context"
	"errors"
	"maps"
	"net"
	"strconv"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
)

func (a *App) requireService() error {
	if a.Service == nil {
		if a.PlatformError != nil {
			return a.PlatformError
		}
		return diag.New("diagnostic.runtime.serviceUnavailable", "Linux core management is unavailable")
	}
	return nil
}

// Verify the installed command and paths before trusting a manager's status.
// Verification alone is also used on stop and recovery paths.
func (a *App) verifyService(ctx context.Context) error {
	if err := a.requireService(); err != nil {
		return err
	}
	bin, config, data := a.paths()
	return a.Service.Verify(ctx, bin, config, data)
}

func (a *App) verifiedStatus(ctx context.Context) (service.Status, error) {
	if err := a.verifyService(ctx); err != nil {
		return service.Status{}, err
	}
	return a.Service.Inspect(ctx)
}

// loadManaged checks ownership of the service before editing the live core.
// The caller holds the instance lock and decides which states permit the edit.
func (a *App) loadManaged(ctx context.Context) (manifest, deployedConfig, service.Status, error) {
	if err := a.requireService(); err != nil {
		return manifest{}, deployedConfig{}, service.Status{}, err
	}
	m, base, err := a.loadCurrent()
	if err != nil {
		return manifest{}, deployedConfig{}, service.Status{}, err
	}
	status, err := a.verifiedStatus(ctx)
	return m, base, status, err
}

func serviceChanging(status service.Status) bool {
	return status.State == "activating" || status.State == "deactivating" || status.State == "reloading"
}

// registerService uses published installation paths. The installation use case
// owns rollback and commits only after this returns; no start or enable occurs.
func (a *App) registerService(ctx context.Context) error {
	if err := a.requireService(); err != nil {
		return err
	}
	bin, config, data := a.paths()
	return a.Service.Install(ctx, bin, config, data)
}

func (a *App) client(m manifest, pid int) controller.Client {
	if a.controlClient != nil {
		return a.controlClient(m)
	}
	return controller.Client{
		UnixSocket: a.controlSocket(),
		Secret:     m.Secret,
		VerifyUnixPeer: func(ctx context.Context, conn *net.UnixConn) error {
			expected := pid
			if expected == 0 {
				status, err := a.Service.Inspect(ctx)
				if err != nil {
					return err
				}
				expected = status.PID
			}
			if expected <= 0 || socketPeerPID(conn) != expected {
				return diag.New("diagnostic.api.socketPeer", "the Mihomo control socket is not served by the managed process")
			}
			return nil
		},
	}
}

func (a *App) checkPorts(ctx context.Context, m manifest) error {
	if a.CheckPorts != nil {
		return a.CheckPorts(m.Controller, m.Port)
	}
	return checkRuntimePorts(ctx, manifest{}, manifestSettings(m), service.Status{})
}

func (a *App) probeProxy(ctx context.Context, port int) error {
	if a.ProbeProxy != nil {
		return a.ProbeProxy(ctx, port)
	}
	return checkAnonymousListener(ctx, port)
}

func (a *App) probeProxyHost(ctx context.Context, host string, port int) error {
	if a.ProbeProxy != nil {
		return a.ProbeProxy(ctx, port)
	}
	dialer := net.Dialer{Timeout: 200 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return diag.New("diagnostic.runtime.listenerNotReady", "Mihomo mixed proxy listener is not ready")
	}
	return conn.Close()
}

const coreReadyTimeout = 10 * time.Second

func (a *App) waitReady(ctx context.Context, m manifest) error {
	ctx, cancel := context.WithTimeout(ctx, coreReadyTimeout)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	waitingForListeners := false
	var lastAPIError error
	timeout := func(err error) error {
		if waitingForListeners {
			return diag.New("diagnostic.runtime.listenersNotReady", "Mihomo did not open all configured listeners; check ports, TLS files and service permissions: %w", err)
		}
		if errors.Is(err, context.DeadlineExceeded) && !errors.Is(lastAPIError, context.DeadlineExceeded) {
			err = errors.Join(lastAPIError, err)
		}
		return diag.New("diagnostic.runtime.apiNotReady", "Mihomo API did not become ready: %w", err)
	}
	for {
		if err := ctx.Err(); err != nil {
			return timeout(err)
		}
		status, err := a.Service.Inspect(ctx)
		if err != nil {
			return err
		}
		if status.State == "failed" {
			return diag.New("diagnostic.runtime.serviceFailed", "Mihomo service failed (result=%s, exit=%d); inspect status before retrying", status.Result, status.ExitCode)
		}
		client := a.client(m, status.PID)
		apiReady := false
		if status.Active {
			lastAPIError = client.Ping(ctx)
			apiReady = lastAPIError == nil
		}
		waitingForListeners = apiReady && !a.listenersReady(ctx, m, status.PID)
		if apiReady && !waitingForListeners {
			if !m.TUN {
				return nil
			}
			cfg, err := client.Configuration(ctx)
			if err == nil && cfg.TUN {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return timeout(ctx.Err())
		case <-tick.C:
		}
	}
}

func (a *App) restartReady(ctx context.Context, m manifest) error {
	if err := a.checkListenerFiles(ctx, manifestSettings(m)); err != nil {
		return err
	}
	if err := a.verifyService(ctx); err != nil {
		return err
	}
	finishProxyChange := a.beginProxyChange(proxyCoreScope)
	defer finishProxyChange()
	if err := a.Service.Action(ctx, "restart"); err != nil {
		return err
	}
	return a.waitReady(ctx, m)
}

// Control records intent before handing a job to the backend. Once submitted, a
// cancelled UI observation must never turn into an implicit stop request.
func (a *App) Control(ctx context.Context, action string) error {
	if action != "start" && action != "stop" && action != "restart" {
		return diag.New("diagnostic.runtime.action", "unsupported service action")
	}
	unlock, err := a.lockHome(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	if err := a.requireService(); err != nil {
		return err
	}
	j, raw, removalErr := a.pendingRemoval()
	if removalErr == nil && raw != nil {
		removalErr = a.cancelRegisteredRemoval(j, raw)
	}
	if removalErr != nil {
		// Only the home lock is held. Preserve the evidence needed for
		// removal, but let an explicit stop reach a verified service.
		if action != "stop" {
			return removalErr
		}
		if err := a.verifyService(ctx); err != nil {
			return errors.Join(removalErr, err)
		}
		if err := a.stopAndInspect(ctx); err != nil {
			return errors.Join(removalErr, err)
		}
		return errors.Join(diag.New("diagnostic.runtime.stopInspection", "stop was requested, but saved runtime state needs inspection"), removalErr, a.reconcileManagedDesktop(ctx, 0))
	}
	if action == "stop" {
		if err := a.stopLocked(ctx); err != nil {
			return err
		}
		return a.reconcileManagedDesktop(ctx, 0)
	}
	if err := a.recover(ctx); err != nil {
		return err
	}
	finishProxyChange := a.beginProxyChange(proxyCoreScope)
	defer finishProxyChange()
	return a.startOrRestartLocked(ctx, action)
}

// Between attempts the built-in supervisor can own the instance without a core PID.
func serviceStopped(status service.Status) bool {
	return !status.Active && status.PID == 0 && status.SupervisorPID == 0 &&
		(status.State == "inactive" || status.State == "failed")
}

func (a *App) startOrRestartLocked(ctx context.Context, action string) error {
	m, deployed, err := a.loadCurrent()
	if err != nil {
		return err
	}
	bin, config, data := a.paths()
	status, err := a.verifiedStatus(ctx)
	if err != nil {
		return err
	}
	// A login session is enough for manual start and restart. Only boot
	// activation requires a user manager that runs independently of login.
	if err := a.Service.Check(ctx); err != nil {
		return err
	}
	if m.TUN {
		if err := a.checkTUNConflict(ctx, m); err != nil {
			return err
		}
	}
	// Report a known conflict before preparing any missing GeoData. Probe again
	// after preparation because another process may have taken a socket meanwhile.
	if action == "start" && serviceStopped(status) {
		if err := a.checkPorts(ctx, m); err != nil {
			return a.suggestStartPort(ctx, m, deployed.target, m.Port, err)
		}
	}
	candidate, err := a.prepareGeoCandidate(ctx, bin, m, deployed.raw)
	if err != nil {
		return err
	}
	defer candidate.Close()
	status, err = a.Service.Inspect(ctx)
	if err != nil {
		return err
	}
	needsGeo := geoCandidateNeedsPublication(candidate, m)
	if status.State == "deactivating" || status.State == "reloading" || (needsGeo && !status.Active && !serviceStopped(status)) {
		return diag.New("diagnostic.runtime.serviceChanging", "service is changing state; wait before starting or restarting it")
	}
	if err := a.checkListenerFiles(ctx, manifestSettings(m)); err != nil {
		return err
	}
	if !status.Active && status.State != "activating" {
		if err := a.checkPorts(ctx, m); err != nil {
			if action == "start" && serviceStopped(status) {
				return a.suggestStartPort(ctx, m, deployed.target, m.Port, err)
			}
			return err
		}
	}
	r, old, err := a.loadRuntimeRecord(m)
	if err != nil {
		return err
	}
	if !r.Desired.Known {
		r.Desired.Autostart = status.Enabled
	}
	r.Desired.Known, r.Desired.Running = true, true
	r.Operation = OperationState{Action: action, State: "pending", UpdatedAt: time.Now().UTC()}
	raw, err := a.saveRuntimeRecord(r, old)
	if err != nil {
		return err
	}
	if err := a.clearStop(); err != nil {
		return a.finishOperation(r, raw, err)
	}
	// After the last automatic retry systemd can retain the process result
	// (e.g. "signal") instead of reporting "start-limit-hit".
	resetter, canReset := a.Service.(startLimitResetter)
	resetBeforeStart := canReset && (status.State == "failed" ||
		status.Active && status.Restarts > 0 && (action == "restart" || needsGeo))
	if resetBeforeStart {
		if err := resetter.ResetFailedOwned(ctx, bin, config, data); err != nil {
			return a.finishOperation(r, raw, err)
		}
	}
	if needsGeo {
		if err := a.publishPreparedGeo(ctx, deployed.target, m, deployed.raw, status, candidate); err != nil {
			return a.finishOperation(r, raw, err)
		}
	}
	if !needsGeo || !status.Active {
		err := a.Service.Action(ctx, action)
		if err != nil && canReset && !resetBeforeStart && ctx.Err() == nil {
			err = a.retryLimitedStart(ctx, action, resetter, err)
		}
		if err != nil {
			return a.finishOperation(r, raw, err)
		}
	}
	if err := a.waitReady(ctx, m); err != nil {
		return a.finishOperation(r, raw, err)
	}
	// systemd counts manual launches too. Give the newly started core a
	// fresh crash budget, but never reset it on an idempotent start or
	// while joining an automatic restart already in progress.
	if canReset && (action == "restart" || needsGeo && status.Active || serviceStopped(status)) {
		if err := resetter.ResetFailedOwned(ctx, bin, config, data); err != nil {
			return a.finishOperation(r, raw, err)
		}
	}
	if err := a.finishOperation(r, raw, a.markHasRunLocked(ctx)); err != nil {
		return err
	}
	return a.syncRunningDesktopLocked(ctx)
}

type startLimitResetter interface {
	ResetFailedOwned(context.Context, string, string, string) error
}

// An inactive unit may be unloaded, so only reset if systemd rejects
// the job for rate limiting. Retry once, never after a readiness failure.
func (a *App) retryLimitedStart(ctx context.Context, action string, svc startLimitResetter, err error) error {
	status, inspectErr := a.Service.Inspect(ctx)
	if inspectErr != nil || status.State != "failed" || status.Result != "start-limit-hit" {
		return err
	}
	bin, config, data := a.paths()
	if resetErr := svc.ResetFailedOwned(ctx, bin, config, data); resetErr != nil {
		return errors.Join(err, resetErr)
	}
	return a.Service.Action(ctx, action)
}

func geoCandidateNeedsPublication(c *geoCandidate, m manifest) bool {
	return !maps.Equal(c.Before, c.After) || !maps.Equal(c.Sources, m.GeoSources)
}
