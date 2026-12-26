package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

type occupiedListener struct {
	endpoint mihomo.ListenerEndpoint
	err      error
}

func (e *occupiedListener) Error() string     { return e.err.Error() }
func (e *occupiedListener) Unwrap() error     { return e.err }
func (e *occupiedListener) Diagnostic() error { return e.err }

// StartPortConflict describes an external listener occupying the requested
// mixed proxy port. SuggestedPort is zero if the search found no free port.
type StartPortConflict struct {
	CurrentPort, SuggestedPort int
	Err                        error
	target, guard              string
}

func (e *StartPortConflict) Error() string     { return e.Err.Error() }
func (e *StartPortConflict) Unwrap() error     { return e.Err }
func (e *StartPortConflict) Diagnostic() error { return e.Err }

func (a *App) suggestStartPort(ctx context.Context, m manifest, target string, attempted int, cause error) error {
	// A failed settings rollback must remain visible even if its original
	// trigger was a listener conflict.
	if joined, ok := cause.(interface{ Unwrap() []error }); ok && len(joined.Unwrap()) > 1 {
		return cause
	}
	var busy *occupiedListener
	if !errors.As(cause, &busy) || busy.endpoint.Address != m.Listeners.ProxyListenAddress(attempted) || diag.RequiresAttention(cause) {
		return cause
	}
	port, err := nextMixedPort(ctx, m, attempted)
	if err != nil {
		return err
	}
	guard, err := a.generationGuard(target)
	if err != nil {
		return err
	}
	return &StartPortConflict{CurrentPort: attempted, SuggestedPort: port, Err: busy.err, target: target, guard: guard}
}

func nextMixedPort(ctx context.Context, m manifest, current int) (int, error) {
	const minPort, maxPort = 1024, 65535
	reserved := m.Listeners.Endpoints(m.Controller, 0)
	port := max(current, minPort-1)
next:
	for range maxPort - minPort + 1 {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		port++
		if port > maxPort {
			port = minPort
		}
		if port == current {
			break
		}
		address := m.Listeners.ProxyListenAddress(port)
		for _, network := range []string{"tcp", "udp"} {
			endpoint := mihomo.ListenerEndpoint{Network: network, Address: address}
			if slices.ContainsFunc(reserved, endpoint.Conflicts) {
				continue next
			}
			if err := probeListener(endpoint); err != nil {
				var busy *occupiedListener
				if errors.As(err, &busy) {
					continue next
				}
				return 0, err
			}
		}
		return port, nil
	}
	return 0, nil
}

// StartWithPort saves the chosen mixed port and starts the same stopped
// installation the user saw. A newly occupied port requires a new choice.
func (a *App) StartWithPort(ctx context.Context, conflict *StartPortConflict, port int) error {
	if port < 1 || port > 65535 {
		return diag.New("diagnostic.settings.startPortRange", "the mixed port for startup must be between 1 and 65535")
	}
	return a.locked(ctx, func() error {
		m, deployed, err := a.loadCurrent()
		if err != nil {
			return err
		}
		target := deployed.target
		guard, err := guardGenerationTree(filepath.Join(a.Home, "installation", target), m, deployed.manifestSHA)
		if err != nil {
			return err
		}
		if conflict == nil || conflict.target != target || conflict.guard != guard {
			return changedStartPortReview()
		}
		if err := a.requireService(); err != nil {
			return err
		}
		status, err := a.Service.Inspect(ctx)
		if err != nil {
			return err
		}
		if !serviceStopped(status) {
			return changedStartPortReview()
		}
		settings := manifestSettings(m)
		settings.MixedPort = port
		plan, checked, err := a.checkRuntimeSettings(ctx, m, deployed, nil, settings, nil)
		if err != nil {
			return a.suggestStartPort(ctx, m, target, port, err)
		}
		defer checked.geo.Close()
		if plan.Active {
			return changedStartPortReview()
		}
		var result RuntimeSettingsResult
		if err := a.applyCheckedRuntimeSettingsLocked(ctx, plan, checked, TerminalPreferences{}, TerminalPreferences{}, &result); err != nil {
			return a.suggestStartPort(ctx, m, target, port, err)
		}
		return a.startOrRestartLocked(ctx, "start")
	})
}

func changedStartPortReview() error {
	return diag.New("diagnostic.settings.reviewChanged", "installation or service changed since review; review the port settings again")
}
