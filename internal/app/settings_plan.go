package app

import (
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"slices"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
)

func (p RuntimeSettingsPlan) replacementSecret() string {
	if p.replacement == nil {
		return ""
	}
	return p.replacement()
}

func runtimeSettingsSeal(plan RuntimeSettingsPlan) string {
	raw, _ := json.Marshal(plan)
	return digest(append(raw, []byte(plan.guard+digest([]byte(plan.replacementSecret())))...))
}

// PrepareRuntimeSettingsEdit rejects drafts based on superseded listener settings.
func (a *App) PrepareRuntimeSettingsEdit(ctx context.Context, original, proposed RuntimeSettings) (RuntimeSettingsPlan, error) {
	return a.prepareRuntimeSettings(ctx, &original, proposed, nil)
}

func (a *App) prepareRuntimeSettings(ctx context.Context, original *RuntimeSettings, proposed RuntimeSettings, auth *proxyAuthEdit) (RuntimeSettingsPlan, error) {
	var plan RuntimeSettingsPlan
	err := a.locked(ctx, func() error {
		var checked *checkedRuntimeSettings
		var err error
		plan, checked, err = a.prepareRuntimeSettingsLocked(ctx, original, proposed, auth)
		if err == nil {
			checked.geo.Close()
		}
		return err
	})
	return plan, err
}

// Only the plan leaves the lock. The matching manifest, account data and
// validated files are discarded after review or consumed by this transaction.
type checkedRuntimeSettings struct {
	before manifest
	target string
	users  []string
	config []byte
	geo    *geoCandidate
}

func (a *App) prepareRuntimeSettingsLocked(ctx context.Context, original *RuntimeSettings, proposed RuntimeSettings, auth *proxyAuthEdit) (RuntimeSettingsPlan, *checkedRuntimeSettings, error) {
	var plan RuntimeSettingsPlan

	if err := a.requireService(); err != nil {
		return plan, nil, err
	}
	m, deployed, err := a.loadCurrent()
	if err != nil {
		return plan, nil, err
	}
	return a.checkRuntimeSettings(ctx, m, deployed, original, proposed, auth)
}

func (a *App) checkRuntimeSettings(ctx context.Context, m manifest, deployed deployedConfig, original *RuntimeSettings, proposed RuntimeSettings, auth *proxyAuthEdit) (RuntimeSettingsPlan, *checkedRuntimeSettings, error) {
	var plan RuntimeSettingsPlan
	var err error
	current := manifestSettings(m)
	if original != nil {
		// Value-based edit callers can supply their previously applied settings.
		// A snapshot from the app additionally identifies its installation.
		expected := current
		if original.installationID == "" {
			expected.installationID = ""
		}
		if *original != expected {
			return plan, nil, diag.New("diagnostic.settings.editChanged", "listener settings changed while editing; reopen the editor")
		}
	}
	users := m.proxyUsers
	authChanged := false
	if auth != nil {
		proposed = current
		draft, err := auth.resolve(m.proxyUsers, deployed.target)
		if err != nil {
			return plan, nil, err
		}
		authChanged = !slices.Equal(draft, m.proxyUsers)
		if authChanged {
			users = draft
		}
		proposed.SkipAuthPrefixes, err = mihomo.NormalizePrefixes(auth.prefixes)
		if err != nil {
			return plan, nil, err
		}
	} else {
		if original == nil {
			// A listener-only change, such as resolving a port conflict, keeps the current access rules.
			proposed.AccessRules = m.accessRules
		}
		proposed.SkipAuthPrefixes = m.accessRules.SkipAuthPrefixes
		proposed.LANAllowedIPs, err = mihomo.NormalizePrefixes(proposed.LANAllowedIPs)
		if err != nil {
			return plan, nil, err
		}
		proposed.LANDisallowedIPs, err = mihomo.NormalizePrefixes(proposed.LANDisallowedIPs)
		if err != nil {
			return plan, nil, err
		}
	}
	proposed.BindAddress, err = mihomo.NormalizeBindAddress(proposed.ConfiguredBindAddress())
	if err != nil {
		return plan, nil, err
	}
	if proposed.BindAddress == "*" {
		proposed.BindAddress = ""
	}
	proposed.ProxyUserCount = len(m.proxyUsers)
	proposed.preserveHiddenPorts(m.Listeners)
	bin, _, _ := a.paths()
	status, err := a.verifiedStatus(ctx)
	if err != nil {
		return plan, nil, err
	}
	if serviceChanging(status) {
		return plan, nil, diag.New("diagnostic.settings.serviceChanging", "service is changing state; wait and review the port settings again")
	}
	resolve := func(address, saved string) (string, error) {
		// Pausing must still work after the previously bound interface disappears.
		if address == "" || (proposed.ExternalControlPaused && address == saved) {
			return address, nil
		}
		return mihomo.ResolveController(ctx, address)
	}
	controller, err := resolve(proposed.HTTPControllerAddress(), current.HTTPControllerAddress())
	if err != nil {
		return plan, nil, err
	}
	host, _, _ := net.SplitHostPort(controller)
	proposed.HTTPSAddress, err = resolve(proposed.HTTPSAddress, current.HTTPSAddress)
	if err != nil {
		return plan, nil, err
	}
	proposed.ControllerHost = host
	if host == "127.0.0.1" {
		proposed.ControllerHost = ""
	}
	secret := m.Secret
	if proposed.NewSecret != "" {
		secret = proposed.NewSecret
	}
	if proposed.ExternalControlPaused {
		// Check retained values without reserving dormant endpoints against proxy ports.
		dormant := mihomo.ListenerOptions{ControllerOptions: proposed.ControllerOptions}
		if err := dormant.Validate(controller, secret, 0); err != nil {
			return plan, nil, err
		}
	}
	proposed.NewSecret = ""
	proposed.installationID, proposed.secretRevision = current.installationID, current.secretRevision
	plan = RuntimeSettingsPlan{Current: current, Proposed: proposed, ControllerHost: host, Active: status.Active, AppliedProfile: m.selectedProfile(), SecretChanged: secret != m.Secret}
	if plan.SecretChanged {
		plan.replacement = func() string { return secret }
	}
	plan.proxyAuth = auth
	plan.accountsChanged = authChanged
	plan.RestartRequired = status.Active && (plan.SecretChanged || plan.Current.controlSettingsChanged(proposed))
	plan.Changed = plan.Current != plan.Proposed || plan.SecretChanged || authChanged
	// Retain the deployed routing policy, even if the source profile changed.
	active := proposed.activeListeners()
	effective, err := mihomo.EffectiveListeners(mihomo.BuildOptions{
		Base: deployed.raw, Controller: active.HTTPControllerAddress(), Secret: secret, MixedPort: active.MixedPort,
		Listeners: active.ListenerOptions, ProxyUsers: users, AccessRules: &active.AccessRules,
		TUN: m.TUN, ServiceName: a.Name,
	})
	if err != nil {
		return plan, nil, err
	}
	if authChanged {
		plan.Proposed.ProxyUserCount = len(users)
	}
	guard, err := guardGenerationTree(filepath.Join(a.Home, "installation", deployed.target), m, deployed.manifestSHA)
	if err != nil {
		return plan, nil, err
	}
	plan.guard = a.settingsIdentity(deployed.target, guard, m.BinarySHA, status)
	checked := &checkedRuntimeSettings{before: m, target: deployed.target, users: users, config: effective}
	if plan.Changed {
		if err := a.checkListenerFiles(ctx, proposed); err != nil {
			return plan, nil, err
		}
		if err := checkRuntimePorts(ctx, m, proposed, status); err != nil {
			return plan, nil, err
		}
		checked.geo, err = a.prepareGeoCandidate(ctx, bin, m, effective)
		if err != nil {
			return plan, nil, err
		}
		if status.Active && geoCandidateNeedsPublication(checked.geo, m) {
			plan.RestartRequired = true
		}
	}
	if err := ctx.Err(); err != nil {
		checked.geo.Close()
		return plan, nil, err
	}
	plan.seal = runtimeSettingsSeal(plan)
	return plan, checked, nil
}

// Include the exact instance, files and process in both review and commit.
func (a *App) settingsIdentity(target, guard, binarySHA string, status service.Status) string {
	identity, _ := json.Marshal([]any{a.Home, a.Name, target, guard, binarySHA, status.Active, status.State, profileProcess(status)})
	return digest(identity)
}
