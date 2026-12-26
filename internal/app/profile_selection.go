package app

import (
	"context"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/service"
)

func (a *App) Apply(ctx context.Context, name string) error {
	return a.locked(ctx, func() error {
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		id, err := lib.ResolveID(name)
		if err != nil {
			return err
		}
		if err := a.requireService(); err != nil {
			return err
		}
		m, target, err := a.load()
		if err != nil {
			return err
		}
		return a.applyProfileLocked(ctx, lib, old, id, m, target)
	})
}

// DeactivateProfile keeps an explicit card action bound to its original ID.
// An empty expectedID deliberately addresses whichever profile is selected.
func (a *App) DeactivateProfile(ctx context.Context, expectedID string) error {
	return a.locked(ctx, func() error {
		m, target, err := a.buildTarget()
		if err != nil || target == "" || m.selectedProfile() == "" {
			return err
		}
		if expectedID != "" && expectedID != m.Applied {
			return diag.New("diagnostic.profile.deactivateSelectionChanged", "the selected profile changed; review the selection before deactivating it")
		}
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		return a.applyProfileLocked(ctx, lib, old, "default", m, target)
	})
}

func (a *App) applyProfileLocked(ctx context.Context, lib profile.Library, old []byte, name string, m manifest, target string) error {
	status, err := a.profileServiceStatus(ctx)
	if err != nil {
		return err
	}
	built, err := a.buildProfile(ctx, lib, name, m, false)
	if err != nil {
		return a.recordProfileValidation(ctx, lib, old, name, m, built.notices, err)
	}
	candidate, err := a.prepareProfileCandidate(ctx, name, m, built.config)
	if err != nil {
		return a.recordProfileValidation(ctx, lib, old, name, m, built.notices, err)
	}
	defer candidate.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	// Engine validation is complete even when the subsequent reload fails.
	if err := a.recordProfileValidation(ctx, lib, old, name, m, built.notices, nil); err != nil {
		return err
	}
	return a.publishProfileSelection(ctx, target, m, built, status, candidate)
}

// Publish the validated selection even when its effective YAML matches the
// previous one. The publisher chooses how to apply it to a running service.
func (a *App) publishProfileSelection(ctx context.Context, old string, m manifest, built profileBuild, status service.Status, candidate *geoCandidate) error {
	m.Applied, m.Build, m.EditNotices = built.recipe.Profile, &built.recipe, built.notices
	return a.publishProfileGeneration(ctx, old, m, built.config, status, generationUpdate{apply: controller.Client.Reload}, candidate)
}

func (a *App) profileServiceStatus(ctx context.Context) (service.Status, error) {
	status, err := a.verifiedStatus(ctx)
	if err == nil && serviceChanging(status) {
		return status, diag.New("diagnostic.profile.serviceChanging", "service is changing state")
	}
	return status, err
}
