package app

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/store"
)

// Concurrent clients have separate proxy counters. A completed listener
// PATCH and its undo can leave the same process and generation in place.
// Invalidate in-flight reads before dispatch, even if the reply is lost.
const controllerRevisionFile = "controller-revision"

var controllerRevisionPattern = regexp.MustCompile(`^lazyclash-[a-f0-9]{24}$`)

func (a *App) controllerRevisionLocked() ([]byte, error) {
	raw, err := store.Read(filepath.Join(a.Home, controllerRevisionFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err == nil && !controllerRevisionPattern.Match(raw) {
		return nil, diag.New("diagnostic.runtime.invalidRevision", "invalid controller revision file; preserving it for inspection")
	}
	return raw, err
}

func (a *App) invalidateControllerReadsLocked() error {
	_, err := a.advanceControllerRevisionLocked()
	return err
}

func (a *App) advanceControllerRevisionLocked() (string, error) {
	old, err := a.controllerRevisionLocked()
	if err != nil {
		return "", err
	}
	return a.replaceControllerRevisionLocked(old)
}

func (a *App) replaceControllerRevisionLocked(old []byte) (string, error) {
	revision := "lazyclash-" + randomID()
	if err := store.Replace(filepath.Join(a.Home, controllerRevisionFile), []byte(revision), old, 0600); err != nil {
		return "", err
	}
	return revision, nil
}

// An HTTP observation is never published until its source is verified again.
type snapshotObservation struct {
	source               ConfigSource
	configSHA, binarySHA string
	controllerRevision   string
	revisions            map[proxyScope]proxyRevision
	deferPortDisable     bool

	version    string
	versionErr error
	proxies    map[string]controller.Proxy
	proxyErr   error
	groups     []controller.Group
	members    controller.ProxyMembers
	membersErr error
	config     controller.Configuration
	configErr  error
	routed     bool
	routingErr error
}

// Mihomo can serve /configs with mixed-port 0 before binding its listeners.
// Decide before the HTTP reads so a slow response cannot age out of startup.
func (s *Snapshot) startingWithMixedPort() bool {
	started := s.Service.StartedAt
	return s.MixedPort > 0 && (started.IsZero() || s.ServiceObservedAt.Sub(started) < coreReadyTimeout)
}

func (r *snapshotObservation) matches(source ConfigSource, m manifest, revision []byte, revisions map[proxyScope]proxyRevision) bool {
	return r != nil && r.source == source && r.configSHA == m.SHA && r.binarySHA == m.BinarySHA &&
		r.controllerRevision == string(revision) && maps.Equal(r.revisions, revisions)
}

func (r *snapshotObservation) fetch(ctx context.Context, client controller.Client) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	client, closeReads := client.ReadSession()
	defer closeReads()
	r.version, r.versionErr = client.Version(ctx)
	r.proxies, r.proxyErr = client.Proxies(ctx)
	if r.proxyErr == nil {
		r.groups = controller.ProxyGroups(r.proxies)
		if len(r.groups) > 0 {
			r.members, r.membersErr = readProxyMembers(ctx, client, r.proxies)
		}
	}
	r.config, r.configErr = client.Configuration(ctx)
	if r.configErr != nil {
		// Never publish a port from a partially decoded response.
		r.config = controller.Configuration{}
	}
}

func (r *snapshotObservation) apply(a *App, out *Snapshot) {
	out.RunningVersion = r.version
	if err := r.versionErr; err != nil {
		out.APIError, out.APIDiagnostic = err.Error(), err
	}
	if err := r.proxyErr; err != nil {
		out.APIError, out.APIDiagnostic = err.Error(), err
	} else {
		out.Proxies, out.Groups = r.proxies, r.groups
		// Keep the group directory usable if only metadata is missing.
		out.ProxyMembers, out.ProxyMembersDiagnostic = r.members, r.membersErr
		out.proxyRevisions = r.revisions
		out.proxyDelayPartial = !maps.Equal(r.revisions, a.proxyRevisions())
	}
	out.Mode.Running = true
	if err := r.configErr; err != nil {
		out.Mode.Error, out.Mode.ErrorDiagnostic = err.Error(), err
		return
	}
	cfg := r.config
	out.Mode.Actual = cfg.Mode
	if r.routingErr != nil {
		// Active's boolean is not evidence of an inactive route when the query failed.
		out.TUNActual = nil
		out.TUNDiagnostic = diag.New("diagnostic.snapshot.tunRouting", "Mihomo has opened TUN, but its routes could not be verified: %w", r.routingErr)
	} else {
		actual := cfg.TUN && r.routed
		out.TUNActual = &actual
		switch {
		case cfg.TUN && !r.routed:
			out.TUNDiagnostic = diag.New("diagnostic.snapshot.tunMissing", "Mihomo has opened TUN but its routes are inactive.")
		case actual != out.TUN:
			out.TUNDiagnostic = diag.New("diagnostic.snapshot.tunMismatch", "Running TUN differs from the saved policy; restart the service")
		}
	}
	if out.TUNDiagnostic != nil {
		out.TUNError = out.TUNDiagnostic.Error()
	}
}
