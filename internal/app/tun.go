package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/service/tun"
)

type tunTransition struct {
	Operation string `json:"operation"`
	Old       bool   `json:"old"`
	New       bool   `json:"new"`
}

func (a *App) validateTUN(m manifest, enabled bool) error {
	if enabled != m.TUN {
		return fmt.Errorf("saved TUN policy differs from the managed configuration")
	}
	return nil
}

// SetTUN applies the confirmed traffic scope without changing the service registration.
func (a *App) SetTUN(ctx context.Context, enabled bool) error {
	return a.setTUN(ctx, enabled, nil)
}

// TUNReview identifies the instance and process behind the confirmation.
// It contains no secret and grants no permissions.
type TUNReview struct {
	Scope, Generation string
	Running           bool
	InstallHelper     bool
	Source            ConfigSource
}

func (s Snapshot) TUNReview() TUNReview {
	return TUNReview{Scope: s.Capabilities.TUNScope, Generation: s.Generation, Running: s.Service.Active,
		InstallHelper: s.Capabilities.TUNNeedsInstall, Source: s.Source}
}

// AuthorizationError interprets the foreground command using the operation
// that was confirmed before handing the terminal to sudo.
func (r TUNReview) AuthorizationError(err error) error {
	return tun.AuthorizationError(err, r.InstallHelper)
}

func (a *App) checkTUNReview(review TUNReview, m manifest, generation string, status service.Status) error {
	if !review.Running && !serviceStopped(status) {
		return diag.New("diagnostic.runtime.tunStarted", "the core is no longer stopped; review the TUN change again")
	}
	if review.Scope != a.serviceCapabilities().TUNScope || generation != review.Generation || status.Active != review.Running ||
		status.Active && review.Source != processIdentity(m.ID, status).config(generation) {
		return diag.New("diagnostic.runtime.tunChanged", "The installation or running core changed. Review TUN again.")
	}
	return nil
}

// SetObservedTUN rechecks the reviewed state under the same installation
// lock as publication, including after a potentially long sudo prompt.
func (a *App) SetObservedTUN(ctx context.Context, enabled bool, observed TUNReview) error {
	return a.setTUN(ctx, enabled, &observed)
}

func (a *App) setTUN(ctx context.Context, enabled bool, review *TUNReview) error {
	if enabled && !a.serviceCapabilities().TUN.Supported {
		return diag.New("diagnostic.runtime.tunUnavailable", "Managed TUN requires Linux")
	}
	return a.locked(ctx, func() error {
		m, base, status, err := a.loadManaged(ctx)
		if err != nil {
			return err
		}
		bin, _, _ := a.paths()
		if serviceChanging(status) {
			return fmt.Errorf("service is changing state; wait before changing TUN")
		}
		if review != nil {
			if err := a.checkTUNReview(*review, m, base.target, status); err != nil {
				return err
			}
		}
		if m.TUN == enabled {
			if status.Active {
				cfg, err := a.client(m, status.PID).Configuration(ctx)
				if err != nil {
					return fmt.Errorf("cannot confirm the running TUN state: %w", err)
				}
				if cfg.TUN != enabled {
					return fmt.Errorf("running TUN differs from saved policy; restart the service")
				}
				if enabled {
					network, err := a.networkFor(m.ID, "")
					if err != nil {
						return err
					}
					active, err := network.Active(ctx, status.PID)
					if err != nil {
						return err
					}
					if !active {
						return errors.New("the saved TUN has no active routing session")
					}
				}
			}
			return nil
		}
		change := &tunTransition{Old: m.TUN, New: enabled, Operation: tun.NewOperation()}
		c, err := a.networkFor(m.ID, change.Operation)
		if err != nil {
			return err
		}
		if enabled {
			if !c.Authorized() {
				return diag.New("diagnostic.runtime.tunAuthorization", "Authorize TUN for this user before enabling it.")
			}
			// A refused activation must leave an ordinary running proxy alone.
			// Prepare rechecks ownership under the namespace lock after validation.
			if status.Active {
				if err := c.Check(ctx); err != nil {
					return err
				}
			}
		}
		nextManifest := m
		nextManifest.TUN = enabled
		nextConfig, err := a.tunConfig(ctx, &nextManifest, base.raw)
		if err != nil {
			return err
		}
		candidate, err := a.prepareGeoCandidate(ctx, bin, m, nextConfig)
		if err != nil {
			return err
		}
		defer candidate.Close()
		if geoCandidateNeedsPublication(candidate, m) {
			// Repair the old configuration first. A rejected TUN permission change
			// can then restore that generation without downloading its GEO inputs.
			sources, err := mihomo.GeoSources(base.raw)
			if err != nil {
				return err
			}
			if !maps.Equal(sources, candidate.Sources) {
				return diag.New("diagnostic.geo.tunSources", "GEO data sources changed; apply the profile before changing TUN")
			}
			if err := a.validateGeoCandidateConfig(ctx, bin, base.raw, candidate); err != nil {
				return err
			}
			after, err := inspectGeoFiles(ctx, candidate.Data, true)
			if err != nil {
				return err
			}
			// The previous DNS policy may initialize another database. Confirm
			// that the proposed policy also accepts the resulting files.
			if !maps.Equal(after, candidate.After) {
				if err := a.validateGeoCandidateConfig(ctx, bin, nextConfig, candidate); err != nil {
					return err
				}
				stable, err := hashGeoFiles(ctx, candidate.Data)
				if err != nil {
					return err
				}
				if !maps.Equal(stable, after) {
					return diag.New("diagnostic.geo.changed", "GEO data changed during validation")
				}
				candidate.After = after
			}
			if err := a.publishPreparedGeo(ctx, base.target, m, base.raw, status, candidate); err != nil {
				return err
			}
			m, base, err = a.loadCurrent()
			if err != nil {
				return err
			}
			nextManifest.GeoSources = m.GeoSources
			status, err = a.profileServiceStatus(ctx)
			if err != nil {
				return err
			}
		}
		tx, err := a.stageApply(base.target, nextManifest, nextConfig, candidate)
		if err != nil {
			return err
		}
		defer tx.discard()
		observed, err := a.Service.Inspect(ctx)
		if err != nil {
			return err
		}
		if review != nil && !review.Running && !serviceStopped(observed) {
			return diag.New("diagnostic.runtime.tunStarted", "the core is no longer stopped; review the TUN change again")
		}
		if observed.Active != status.Active || observed.State != status.State || profileProcess(observed) != profileProcess(status) {
			return fmt.Errorf("service changed while validating TUN; retry")
		}
		tx.Active, tx.HotReload = status.Active, true
		tx.TUNChange = change
		if err := tx.begin(); err != nil {
			return err
		}
		rollback := func(cause error) error {
			cleanup, cancel := cleanupContext()
			defer cancel()
			return errors.Join(cause, tx.restore(cleanup))
		}
		if status.Active {
			if err := stageTUNNetwork(ctx, c, enabled); err != nil {
				if !enabled {
					// Withdrawal may already have removed part of a live policy.
					return rollback(err)
				}
				// Preparation cannot publish routes. Nothing has been sent to
				// Mihomo yet, so a compensating reload would disrupt a working
				// proxy. A lost worker response is also bounded by its lease.
				cleanup, cancel := cleanupContext()
				defer cancel()
				return errors.Join(err, c.Cleanup(cleanup), tx.cancelBeforePublish())
			}
		} else if enabled {
			if err := c.Check(ctx); err != nil {
				return errors.Join(err, tx.cancelBeforePublish())
			}
		}
		if err := tx.publish(); err != nil {
			return rollback(err)
		}
		if status.Active {
			if err := a.applyTUNReady(ctx, c, nextManifest, status, &tx.pending, &tx.raw); err != nil {
				return rollback(err)
			}
		} else if err := a.checkProfileProcess(ctx, status); err != nil {
			return rollback(err)
		}
		if err := ctx.Err(); err != nil {
			return rollback(err)
		}
		if err := tx.finish(rollback); err != nil {
			return err
		}
		a.retainGenerations(tx.Old, tx.files)
		return nil
	})
}

func (a *App) tunConfig(ctx context.Context, next *manifest, raw []byte) ([]byte, error) {
	// Refresh ownership of dns.enable and restore inherited DNS and IPv6
	// values when TUN is disabled. Use only the deployed generation's inputs.
	if built, err := a.buildAppliedRecipe(ctx, *next); err == nil {
		next.EditNotices = built.notices
		return built.config, nil
	}
	// Losing the original inputs must never prevent disabling host TUN.
	if next.TUN {
		return mihomo.WithTUN(raw, true, a.Name)
	}
	return mihomo.WithoutTUN(raw, next.CoreSettings)
}

type tunControl interface {
	Authorized() bool
	Check(context.Context) error
	Prepare(context.Context) error
	Commit(context.Context, int) error
	Active(context.Context, int) (bool, error)
	Withdraw(context.Context) error
	Release(context.Context) error
	Cleanup(context.Context) error
}

func (a *App) tunClient(id, operation string) (tun.Client, error) {
	record, err := service.ReadInstance(filepath.Join(a.Home, "installation"))
	if err != nil {
		return tun.Client{}, err
	}
	if record.ID != id || record.Backend != a.backendName() {
		return tun.Client{}, errors.New("TUN installation changed")
	}
	c := tun.NewClient(a.Name, id, record.TUNKey)
	if operation != "" {
		c.Operation = operation
	}
	return c, nil
}

func (a *App) networkFor(id, operation string) (tunControl, error) {
	if a.tunNetwork != nil {
		return a.tunNetwork(id, operation)
	}
	return a.tunClient(id, operation)
}

// Authorization runs on the user's terminal, outside the instance lock.
// A subsequent SetObservedTUN always rechecks the installation and actual grant.
func (a *App) TUNAuthorization(ctx context.Context, revoke bool, review TUNReview) (*exec.Cmd, error) {
	var cmd *exec.Cmd
	err := a.locked(ctx, func() error {
		if a.serviceCapabilities().TUNScope != "uid" || os.Geteuid() == 0 {
			return errors.New("TUN authorization requires a user instance")
		}
		m, generation, err := a.load()
		if err != nil {
			return err
		}
		status, err := a.Service.Inspect(ctx)
		if err != nil {
			return err
		}
		if err := a.checkTUNReview(review, m, generation, status); err != nil {
			return err
		}
		if revoke && m.TUN {
			return errors.New("turn off TUN before revoking its authorization")
		}
		c, err := a.tunClient(m.ID, "")
		if err != nil {
			return err
		}
		if c.Authorized() != revoke {
			return nil
		}
		cmd, err = c.AuthorizationCommand(ctx, revoke, review.InstallHelper)
		return err
	})
	return cmd, err
}

func (a *App) checkTUNConflict(ctx context.Context, m manifest) error {
	c, err := a.networkFor(m.ID, "")
	if err != nil {
		return err
	}
	return c.Check(ctx)
}

func stageTUNNetwork(ctx context.Context, c tunControl, enabled bool) error {
	if enabled {
		return c.Prepare(ctx)
	}
	if c.Authorized() {
		return c.Withdraw(ctx)
	}
	return nil
}

// The new generation contains both listener and DNS policy. Mihomo's live
// reload consumes the same file as a cold start. A recorded in-flight request
// is fenced by the existing hot recovery protocol if the reply is lost.
func (a *App) applyTUNReady(ctx context.Context, c tunControl, m manifest, status service.Status, p *pending, raw *[]byte) error {
	client := a.client(m, status.PID)
	if err := a.trackedReload(ctx, status, p, raw, func() (bool, error) { return client.Reload(ctx) }); err != nil {
		return err
	}
	if err := a.checkProfileProcess(ctx, status); err != nil {
		return err
	}
	if err := a.waitTUNAPI(ctx, m, status.PID); err != nil {
		return err
	}
	if m.TUN {
		if err := c.Commit(ctx, status.PID); err != nil {
			return err
		}
	} else if c.Authorized() {
		if err := c.Release(ctx); err != nil {
			return err
		}
	}
	if err := a.waitReady(ctx, m); err != nil {
		return err
	}
	return a.checkProfileProcess(ctx, status)
}

// Both managers call these hooks independently of an interactive client.
// They must not acquire the application lock held by a start/restart command.
func (a *App) ServiceLifecycle(ctx context.Context, action string) error {
	if action == "exec-core" {
		return a.execSupervisedCore(ctx)
	}
	if err := a.requireService(); err != nil {
		return err
	}
	if (a.systemService() != nil) != (os.Geteuid() == 0) {
		return errors.New("service instance and execution identity differ")
	}
	if err := a.verifyService(ctx); err != nil {
		return err
	}
	operation := os.Getenv("INVOCATION_ID")
	if action == "cleanup" {
		id, err := a.lifecycleIdentity()
		if err != nil {
			return err
		}
		if a.systemService() != nil {
			if err := trustedRootFile(filepath.Join(a.Home, "installation", "lazyclash")); err != nil {
				return err
			}
		}
		c, err := a.networkFor(id, operation)
		if err != nil {
			return err
		}
		return c.Cleanup(ctx)
	}
	m, _, err := a.load()
	if err != nil {
		return err
	}
	switch action {
	case "prepare":
		if err := a.checkControlSocket(ctx); err != nil {
			return err
		}
	case "ready":
	default:
		return errors.New("invalid service lifecycle action")
	}
	if !m.TUN {
		return nil
	}
	c, err := a.networkFor(m.ID, operation)
	if err != nil {
		return err
	}
	if action == "prepare" {
		return c.Prepare(ctx)
	}
	status, err := a.Service.Inspect(ctx)
	if err != nil {
		return err
	}
	if status.PID <= 1 {
		return errors.New("missing TUN core PID")
	}
	if err := a.waitTUNAPI(ctx, m, status.PID); err != nil {
		return err
	}
	return c.Commit(ctx, status.PID)
}

func (a *App) execSupervisedCore(ctx context.Context) error {
	backend, ok := a.Service.(*service.Builtin)
	if !ok {
		return errors.New("the core launcher requires a builtin installation")
	}
	if err := service.AwaitCoreLaunch(); err != nil {
		return err
	}
	_, _, err := a.load()
	if err != nil {
		return err
	}
	bin, config, data := a.paths()
	if err := a.Service.Verify(ctx, bin, config, data); err != nil {
		return err
	}
	// A crash can leave the owned socket name behind. Mihomo replaces an
	// unconnected socket, but must never unlink a live or unrelated endpoint.
	if _, err := a.inspectControlSocket(ctx, false); err != nil {
		return err
	}
	uid, gid := os.Geteuid(), os.Getegid()
	if s := a.systemService(); s != nil {
		uid, gid, err = s.Identity()
		if err != nil {
			return err
		}
	}
	return service.ExecSupervisedCore(backend.ServiceScope(), uid, gid, bin, config, data)
}

// Mihomo exposes the TUN interface before its stack initialization completes.
// The post-start hook observes the final API state before the backend marks it active.
func (a *App) waitTUNAPI(ctx context.Context, m manifest, pid int) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for {
		cfg, err := a.client(m, pid).Configuration(ctx)
		if err == nil && cfg.TUN == m.TUN {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("Mihomo TUN API did not become ready: %w", ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
}
