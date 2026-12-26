package app

import (
	"context"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/store"
)

// A runtime list belongs to a specific configuration, even when a hot reload
// preserves the process. Live metric streams follow runtimeIdentity alone.
type configRuntime struct {
	RuntimeSnapshot
	client controller.Client
	source ConfigSource
}

func (a *App) inspectConfigRuntimeLocked(ctx context.Context) (configRuntime, error) {
	s, client, identity, err := a.inspectRuntimeLocked(ctx)
	return configRuntime{RuntimeSnapshot: s, client: client, source: identity.config(s.Generation)}, err
}

func (a *App) inspectConfigRuntime(ctx context.Context) (configRuntime, error) {
	var core configRuntime
	err := a.locked(ctx, func() error {
		var err error
		core, err = a.inspectConfigRuntimeLocked(ctx)
		return err
	})
	return core, err
}

func (before configRuntime) sameConfig(current configRuntime) bool {
	return before.source == current.source
}

// A rollback can restore both process and generation. Sample the shared
// controller revision under the same lock as the source on either side of
// an HTTP read. Writes check the source separately and advance the revision.
func (a *App) observeConfigRuntime(ctx context.Context) (configRuntime, string, error) {
	var core configRuntime
	var revision []byte
	err := a.locked(ctx, func() error {
		var err error
		core, err = a.inspectConfigRuntimeLocked(ctx)
		if err == nil && core.State == "ready" {
			revision, err = a.controllerRevisionLocked()
		}
		return err
	})
	return core, string(revision), err
}

func readConfigRuntime[T any](a *App, ctx context.Context, query func(controller.Client, context.Context) (T, error), changed error) (configRuntime, T, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var zero T
	before, revision, err := a.observeConfigRuntime(ctx)
	if err != nil || before.State != "ready" {
		return before, zero, err
	}
	items, queryErr := query(before.client, ctx)
	if err := ctx.Err(); err != nil {
		return before, zero, err
	}
	current, latest, err := a.observeConfigRuntime(ctx)
	if err != nil {
		return before, zero, err
	}
	if err := ctx.Err(); err != nil {
		return before, zero, err
	}
	if current.State != "ready" {
		return current, zero, nil
	}
	if !before.sameConfig(current) || revision != latest {
		queryErr = changed
	}
	if queryErr != nil {
		current.State, current.Error, current.Diagnostic = "unavailable", queryErr.Error(), queryErr
		return current, zero, nil
	}
	return current, items, nil
}

// Proxy provider requests can overlap and run outside the instance lock.
// Their shared lock lets another client detect an update still in flight
// even when it began before that client sampled the controller revision.
const proxyUpdatesLock = "proxy-updates.lock"

type providerUpdate struct {
	discover       func(controller.Client, context.Context) error
	beginLocked    func() func()
	send           func(controller.Client, context.Context) error
	runtimeFailure func(RuntimeSnapshot) error
	changed        error
}

// Discovery and PUT run outside the application lock. Reserve affected proxy
// members during the final check so a selection cannot slip between the two.
func (a *App) updateProvider(ctx context.Context, expected *ConfigSource, update providerUpdate) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	before, err := a.inspectConfigRuntime(ctx)
	if err != nil {
		return err
	}
	if before.State != "ready" {
		return update.runtimeFailure(before.RuntimeSnapshot)
	}
	if expected != nil && *expected != before.source {
		return update.changed
	}
	if err := update.discover(before.client, ctx); err != nil {
		return err
	}
	check := func(ctx context.Context) error {
		current, err := a.inspectConfigRuntimeLocked(ctx)
		if err != nil {
			return err
		}
		if current.State != "ready" {
			return update.runtimeFailure(current.RuntimeSnapshot)
		}
		if !before.sameConfig(current) {
			return update.changed
		}
		return nil
	}
	var finish func()
	if err := a.locked(ctx, func() error {
		if err := check(ctx); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if update.beginLocked != nil {
			release, err := store.TrySharedLockFile(ctx, a.Home, proxyUpdatesLock)
			if err != nil {
				return err
			}
			if err := a.invalidateControllerReadsLocked(); err != nil {
				release()
				return err
			}
			done := update.beginLocked()
			finish = func() {
				done()
				release()
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if finish != nil {
		defer finish()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	updateErr := update.send(before.client, ctx)
	// Proxy provider PUTs run unlocked. Invalidate observations that started
	// after dispatch and before the new members were visible.
	confirm := func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return a.locked(ctx, func() error {
			if err := check(ctx); err != nil {
				return err
			}
			if finish != nil {
				return a.invalidateControllerReadsLocked()
			}
			return nil
		})
	}
	if err := confirm(ctx); err != nil {
		if cause := ctx.Err(); cause != nil && finish != nil {
			// A lost reply does not imply a rejected update. Give other
			// clients a bounded invalidation attempt, without retrying PUT.
			cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 250*time.Millisecond)
			defer stop()
			_ = confirm(cleanup)
			return providerUnconfirmed(cause)
		}
		return providerUnconfirmed(err)
	}
	if updateErr != nil && !controller.RequestRejected(updateErr) {
		return providerUnconfirmed(updateErr)
	}
	return updateErr
}

func providerUnconfirmed(err error) error {
	return diag.New("diagnostic.runtime.providerUnconfirmed", "The provider update may have taken effect. %w", err)
}
