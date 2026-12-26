package app

import (
	"bytes"
	"context"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
)

type ModeStatus struct {
	Desired         string `json:"desired"`
	Actual          string `json:"actual,omitempty"`
	Running         bool   `json:"running"`
	Error           string `json:"error,omitempty"`
	ErrorDiagnostic error  `json:"-"`
}

// SetMode commits the restart configuration before applying a live API change.
// The existing guarded apply journal restores the old generation after a failed
// PATCH, failed readback or interrupted operation. Successful changes need no
// restart and remain effective when systemd later restarts Mihomo.
func (a *App) SetMode(ctx context.Context, mode string) error {
	if !mihomo.ValidMode(mode) {
		return diag.New("diagnostic.runtime.mode", "proxy mode must be rule, global or direct")
	}
	return a.locked(ctx, func() error {
		m, base, status, err := a.loadManaged(ctx)
		if err != nil {
			return err
		}
		bin, _, _ := a.paths()
		if serviceChanging(status) {
			return diag.New("diagnostic.runtime.modeChanging", "service is changing state; wait before changing the proxy mode")
		}
		previous := m.Mode
		m.Mode = mode
		nextConfig, err := mihomo.WithMode(base.raw, mode)
		if err != nil {
			return err
		}
		candidate, err := a.prepareGeoCandidate(ctx, bin, m, nextConfig)
		if err != nil {
			return err
		}
		defer candidate.Close()
		if geoCandidateNeedsPublication(candidate, m) {
			return a.publishPreparedGeo(ctx, base.target, m, nextConfig, status, candidate)
		}
		if previous == m.Mode && bytes.Equal(base.raw, nextConfig) {
			if !status.Active {
				return nil
			}
			actual, err := a.client(m, status.PID).Configuration(ctx)
			if err != nil {
				return err
			}
			if actual.Mode == mode {
				return a.checkProfileProcess(ctx, status)
			}
		}
		return a.publishProfileGeneration(ctx, base.target, m, nextConfig, status, generationUpdate{apply: patchMode(mode), modePatch: true}, candidate)
	})
}

// ReapplySavedMode resolves the current preference under the instance lock. The
// first controller request is the PATCH; its readback confirms the live mode.
func (a *App) ReapplySavedMode(ctx context.Context) error {
	return a.locked(ctx, func() error {
		m, base, err := a.loadCurrent()
		if err != nil {
			return err
		}
		status, err := a.profileServiceStatus(ctx)
		if err != nil {
			return err
		}
		if !status.Active {
			return diag.New("diagnostic.runtime.reapplyModeStopped", "start the managed service before reapplying its saved mode")
		}
		return a.publishProfileGeneration(ctx, base.target, m, base.raw, status, generationUpdate{apply: patchMode(m.Mode), modePatch: true}, nil)
	})
}

func patchMode(mode string) controller.ConfigUpdate {
	return func(client controller.Client, ctx context.Context) (bool, error) {
		return client.SetMode(ctx, mode)
	}
}

// Recovery has switched current back to the guarded old generation. A completed
// request that left its mode untouched needs no compensating write to Mihomo.
func (a *App) restoreRunningMode(ctx context.Context, m manifest, status service.Status, p *pending, raw *[]byte) error {
	if p.Reloading == nil {
		next, _, err := a.loadGeneration(p.New)
		if err != nil {
			return err
		}
		if m.SHA == next.SHA && m.Mode == next.Mode {
			// A completed PATCH of the already-saved mode has no change to
			// undo. Leave a failed readback retryable even if reads still fail.
			return a.checkProfileProcess(ctx, status)
		}
	}
	config, err := a.readGenerationConfig(p.Old, m.SHA)
	if err != nil {
		return err
	}
	mode, err := mihomo.ConfigMode(config)
	if err != nil {
		return err
	}
	actual, err := a.client(m, status.PID).Configuration(ctx)
	if err == nil && actual.Mode == mode {
		return a.checkProfileProcess(ctx, status)
	}
	return a.applyProfileReady(ctx, m, status, p, raw, patchMode(mode))
}
