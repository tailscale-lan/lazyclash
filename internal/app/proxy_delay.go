package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/prefs"
)

const proxyDelayPreparationTimeout = 9 * time.Second

type proxyDelayPreparation struct {
	settings  prefs.DelaySettings
	source    ProxyDelaySource
	observed  time.Time
	client    controller.Client
	directory *ProxyDelayDirectory
	err       error
}

type proxyDelaySession struct {
	app      *App
	mu       sync.Mutex
	loading  chan struct{}
	prepared proxyDelayPreparation
}

func (a *App) NewProxyDelaySession(ctx context.Context) *ProxyDelayScheduler {
	session := &proxyDelaySession{app: a}
	var scheduler *ProxyDelayScheduler
	scheduler = NewProxyDelayScheduler(ctx, func(ctx context.Context, target ProxyDelayTarget) (controller.ProxyDelay, error) {
		result, err := session.execute(ctx, target)
		var runtimeFailure proxyDelayRuntimeError
		if controller.ProxyDelayControllerUnavailable(err) || errors.As(err, &runtimeFailure) {
			scheduler.abortCurrent(ctx, err)
		}
		return result, err
	})
	return scheduler
}

var errProxyDelayTargetChanged = errors.New("proxy delay target changed")

type proxyDelayRuntimeError struct{ error }

func (e proxyDelayRuntimeError) Unwrap() error { return e.error }

func proxyDelayCoreChanged() error {
	return proxyDelayRuntimeError{diag.New("diagnostic.runtime.delayCoreChanged", "core changed during the delay test; retry after it is ready")}
}

func proxyDelayTargetChanged() error {
	return errors.Join(proxyNodeUnavailable(), errProxyDelayTargetChanged)
}

func proxyDelaySource(source ConfigSource, revisions map[proxyScope]proxyRevision) ProxyDelaySource {
	return ProxyDelaySource{ConfigSource: source, Revision: revisions[proxyCoreScope].version}
}

// All workers from a submitted run share one directory read. Concurrent runs
// share a read started near their admission; a later submission can refresh it.
func (s *proxyDelaySession) prepare(ctx context.Context, target ProxyDelayTarget) proxyDelayPreparation {
	for ctx.Err() == nil {
		s.mu.Lock()
		current := s.prepared
		withinRun := !current.observed.Before(target.submittedAt)
		shared := current.err == nil && current.directory != nil && current.directory.Contains(target.key) &&
			!current.observed.Before(target.submittedAt.Add(-250*time.Millisecond))
		if current.settings == target.key.DelaySettings && current.source == target.key.Source && (withinRun || shared) {
			s.mu.Unlock()
			return current
		}
		if pending := s.loading; pending != nil {
			s.mu.Unlock()
			select {
			case <-ctx.Done():
			case <-pending:
			}
			continue
		}
		s.loading = make(chan struct{})
		s.mu.Unlock()

		prepared := s.app.prepareProxyDelay(ctx, target.key.Source)
		s.mu.Lock()
		s.prepared = prepared
		close(s.loading)
		s.loading = nil
		s.mu.Unlock()
		return prepared
	}
	return proxyDelayPreparation{err: ctx.Err()}
}

func (a *App) prepareProxyDelay(ctx context.Context, source ProxyDelaySource) proxyDelayPreparation {
	prepared := proxyDelayPreparation{source: source, observed: time.Now()}
	ctx, cancel := context.WithTimeout(ctx, proxyDelayPreparationTimeout)
	defer cancel()
	var snapshot Snapshot
	prepared.err = a.locked(ctx, func() error {
		state, client, id, err := a.inspectRuntimeLocked(ctx)
		if err != nil {
			return err
		}
		if state.State != "ready" {
			return proxyRuntimeError(state)
		}
		revisions := a.proxyRevisions()
		current := proxyDelaySource(id.config(state.Generation), revisions)
		if source.Installation != "" && source != current || revisions[proxyCoreScope].changes > 0 {
			return proxyDelayCoreChanged()
		}
		saved, _, err := prefs.Read(a.SettingsDir)
		if err != nil {
			return err
		}
		prepared.client, prepared.settings = client, saved.Client.DelaySettings()
		snapshot.ClientSettings = saved.Client
		snapshot.Source = current.ConfigSource
		snapshot.Generation, snapshot.Service, snapshot.proxyRevisions = state.Generation, state.Service, revisions
		return nil
	})
	if prepared.err != nil {
		return prepared
	}
	client, closeReads := prepared.client.ReadSession()
	defer closeReads()
	snapshot.Proxies, prepared.err = client.Proxies(ctx)
	if prepared.err != nil {
		return prepared
	}
	snapshot.Groups = controller.ProxyGroups(snapshot.Proxies)
	if len(snapshot.Groups) > 0 {
		snapshot.ProxyMembers, prepared.err = readProxyMembers(ctx, client, snapshot.Proxies)
		if prepared.err != nil {
			return prepared
		}
	}
	prepared.directory = NewProxyDelayDirectory(snapshot)
	return prepared
}

func (s *proxyDelaySession) execute(ctx context.Context, target ProxyDelayTarget) (controller.ProxyDelay, error) {
	if err := s.app.checkProxyDelayTarget(target); err != nil {
		return controller.ProxyDelay{}, err
	}
	if err := s.app.checkProxyDelaySettings(ctx, target.key.DelaySettings); err != nil {
		return controller.ProxyDelay{}, err
	}
	prepared := s.prepare(ctx, target)
	if prepared.err != nil {
		// Discovery is shared by this configuration. No node was probed.
		return controller.ProxyDelay{}, proxyDelayRuntimeError{prepared.err}
	}
	if !prepared.directory.Contains(target.key) {
		return controller.ProxyDelay{}, proxyDelayTargetChanged()
	}
	return s.app.executeProxyDelay(ctx, prepared.client, target)
}

func (a *App) executeProxyDelay(ctx context.Context, client controller.Client, target ProxyDelayTarget) (controller.ProxyDelay, error) {
	if err := proxyDelayRequestAllowed(ctx); err != nil {
		return controller.ProxyDelay{}, err
	}
	if err := checkProxyDelayObjects(ctx, client, target); err != nil {
		return controller.ProxyDelay{}, err
	}
	if err := a.checkProxyDelayProcess(ctx, target); err != nil {
		return controller.ProxyDelay{}, err
	}
	if err := proxyDelayRequestAllowed(ctx); err != nil {
		return controller.ProxyDelay{}, err
	}
	if err := a.checkProxyDelaySettings(ctx, target.key.DelaySettings); err != nil {
		return controller.ProxyDelay{}, err
	}
	var result controller.ProxyDelay
	var err error
	if provider := target.key.Provider; provider != "" {
		result, err = client.TestProviderProxyDelay(ctx, provider, target.Name, target.key.URL, target.key.Timeout)
	} else {
		result, err = client.TestProxyDelay(ctx, target.Name, target.key.URL, target.key.Timeout)
	}
	if ctx.Err() != nil {
		return controller.ProxyDelay{}, ctx.Err()
	}
	checkCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if checkErr := a.checkProxyDelayProcess(checkCtx, target); checkErr != nil {
		return controller.ProxyDelay{}, checkErr
	}
	// A failed probe needs no further controller requests, but its error
	// belongs to the same target and request settings as a successful result.
	if err == nil {
		err = checkProxyDelayObjects(checkCtx, client, target)
	}
	if checkErr := a.checkProxyDelayTarget(target); checkErr != nil {
		return controller.ProxyDelay{}, checkErr
	}
	if checkErr := a.checkProxyDelaySettings(checkCtx, target.key.DelaySettings); checkErr != nil {
		return controller.ProxyDelay{}, checkErr
	}
	if err != nil {
		return controller.ProxyDelay{}, err
	}
	return result, nil
}

// A queued or in-flight measurement must still match the saved URL and timeout,
// even if another invocation changed it without changing the core generation.
func (a *App) checkProxyDelaySettings(ctx context.Context, expected prefs.DelaySettings) error {
	saved, err := a.ReadPreferences(ctx)
	if err != nil {
		return err
	}
	if saved.Client.DelaySettings() != expected {
		return proxyDelayTargetChanged()
	}
	return nil
}

func (a *App) checkProxyDelayProcess(ctx context.Context, target ProxyDelayTarget) error {
	state, err := a.inspectProcess(ctx)
	if err != nil {
		return proxyDelayRuntimeError{err}
	}
	if !state.Active {
		return proxyDelayRuntimeError{proxyRuntimeError(RuntimeSnapshot{State: "stopped"})}
	}
	if source := target.key.Source; state.PID != source.PID || state.StartTimestampMonotonic != source.Started {
		return proxyDelayCoreChanged()
	}
	return a.checkProxyDelayTarget(target)
}

func (a *App) checkProxyDelayTarget(target ProxyDelayTarget) error {
	source := target.key.Source
	generation, err := os.Readlink(filepath.Join(a.Home, "installation", "current"))
	if err != nil || source.Installation == "" || generation != source.Generation {
		return proxyDelayCoreChanged()
	}
	m := &a.proxyMutations
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.currentLocked(proxyCoreScope, source.Revision) {
		return proxyDelayCoreChanged()
	}
	for _, hop := range target.path {
		if hop.Provider != "" && !m.currentLocked(proxyScope{"provider", hop.Provider}, hop.ProviderRevision) ||
			hop.Reference && !m.currentLocked(proxyScope{"selection", hop.Name}, hop.SelectionRevision) {
			return proxyDelayTargetChanged()
		}
	}
	return nil
}

func checkProxyDelayObjects(ctx context.Context, client controller.Client, target ProxyDelayTarget) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	reads, closeReads := client.ReadSession()
	defer closeReads()
	for _, hop := range target.path {
		object, matches, err := hop.observe(ctx, reads, hop.Reference || hop.Dialer != "")
		if err != nil {
			return err
		}
		if !matches || hop.Reference && object.Now != hop.Now || object.DialerProxy != hop.Dialer {
			return proxyDelayTargetChanged()
		}
	}
	return nil
}
