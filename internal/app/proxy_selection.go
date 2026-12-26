package app

import (
	"context"
	"errors"
	"syscall"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/store"
)

// ProxySelection is an immutable selection from one rendered directory. A
// provider can replace an adapter without a process or configuration change.
type ProxySelection struct {
	group        string
	member       proxyMemberIdentity
	source       ConfigSource
	coreRevision uint64
	occurrences  int
	unresolved   bool
}

func (s *Snapshot) ProxySelection(group, node string) ProxySelection {
	member, resolved := s.ProxyMembers.Lookup(s.Proxies, group, node)
	selection := ProxySelection{
		group: group, source: s.Source, coreRevision: s.proxyRevisions[proxyCoreScope].version,
		unresolved: !resolved || s.ProxyMembersDiagnostic != nil,
		member:     memberIdentity(node, member, 0),
	}
	selection.member.ProviderRevision = selection.providerRevision(s.proxyRevisions).version
	for _, g := range s.Groups {
		if g.Name == group {
			selection.occurrences = g.MemberCount(node)
			break
		}
	}
	return selection
}

// An unresolved name can belong to any provider. Use their combined revision
// only in this case, so independent renewals leave known members available.
// Revisions are monotonic within the separately checked core revision.
func (s ProxySelection) providerRevision(revisions map[proxyScope]proxyRevision) proxyRevision {
	if !s.unresolved {
		return revisions[proxyScope{"provider", s.member.Provider}]
	}
	var total proxyRevision
	for scope, revision := range revisions {
		if scope.kind == "provider" {
			total.version += revision.version
			total.changes += revision.changes
		}
	}
	return total
}

func (s ProxySelection) Names() (group, node string) { return s.group, s.member.Name }

func (a *App) selectionCurrent(selection *ProxySelection, source ConfigSource) bool {
	if selection == nil {
		return true
	}
	if selection.source != source {
		return false
	}
	m := &a.proxyMutations
	m.mu.Lock()
	defer m.mu.Unlock()
	provider := selection.providerRevision(m.sources)
	return m.currentLocked(proxyCoreScope, selection.coreRevision) &&
		provider.changes == 0 && provider.version == selection.member.ProviderRevision
}

func (a *App) Select(ctx context.Context, group, node string) error {
	return a.selectNode(ctx, group, node, nil)
}

// SelectObserved checks the selection the user saw, including time in a
// command queue and time spent discovering members on the controller.
func (a *App) SelectObserved(ctx context.Context, selection ProxySelection) error {
	group, node := selection.Names()
	return a.selectNode(ctx, group, node, &selection)
}

func (a *App) selectNode(ctx context.Context, group, node string, expected *ProxySelection) error {
	before, revision, err := a.observeConfigRuntime(ctx)
	if err != nil {
		return err
	}
	if before.State == "stopped" {
		return diag.New("diagnostic.runtime.selectStopped", "start the managed service before selecting a node")
	}
	if before.State != "ready" {
		return runtimeError(before.RuntimeSnapshot)
	}
	changed := diag.New("diagnostic.runtime.selectionChanged", "The core, configuration or proxy member changed. Check the current proxy list.")
	if !a.selectionCurrent(expected, before.source) {
		return changed
	}
	prepared, err := before.client.PrepareSelection(ctx, group, node)
	if err != nil {
		return err
	}
	if expected != nil && prepared.Occurrences != expected.occurrences {
		return changed
	}
	// Confirm external renewals outside the application lock. Static
	// members are already pinned by the configuration generation.
	if expected != nil && expected.member.Provider != "" {
		readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_, matches, err := expected.member.observe(readCtx, before.client, false)
		cancel()
		if err != nil {
			return err
		}
		if !matches {
			return changed
		}
	}
	return a.locked(ctx, func() error {
		current, err := a.inspectConfigRuntimeLocked(ctx)
		if err != nil {
			return err
		}
		if current.State != "ready" || !before.sameConfig(current) || !a.selectionCurrent(expected, current.source) {
			return changed
		}
		latest, err := a.controllerRevisionLocked()
		if err != nil {
			return err
		}
		if string(latest) != revision {
			return changed
		}
		if expected != nil && (expected.unresolved || expected.member.Provider != "") {
			// Another client may be changing the adapter or introducing an
			// ambiguous name. New updates cannot begin under the instance lock.
			release, err := store.TryLockFile(ctx, a.Home, proxyUpdatesLock)
			if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
				return changed
			}
			if err != nil {
				return err
			}
			release()
		}
		if _, err := a.replaceControllerRevisionLocked(latest); err != nil {
			return err
		}
		finishProxyChange := a.beginProxyChange(proxyScope{"selection", group})
		defer finishProxyChange()
		if err := prepared.Apply(ctx); err != nil {
			return err
		}
		// The lock pins the local generation. A service restart can still
		// make the confirmation GET refer to a different process.
		status, err := a.inspectProcess(ctx)
		if err != nil {
			return diag.New("diagnostic.api.selectConfirm", "node selection was accepted but could not be confirmed: %w", err)
		}
		if !status.Active || status.PID != current.source.PID || status.StartTimestampMonotonic != current.source.Started ||
			!a.selectionCurrent(expected, current.source) {
			return diag.New("diagnostic.api.selectConfirm", "node selection was accepted but could not be confirmed: %w", changed)
		}
		return nil
	})
}
