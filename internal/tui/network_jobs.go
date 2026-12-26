package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

type networkMsg struct {
	id                 uint64
	kind               string
	coreReview         *app.CoreRestartConfirmation
	settings           app.RuntimeSettings
	addresses          []app.BindAddressOption
	auth               app.ProxyAuthSettings
	passwords          map[string]string
	secret, generation string
	savedBypass        proxy.BypassRules
	plan               app.RuntimeSettingsPlan
	result             app.RuntimeSettingsResult
	err                error
	saveOutcome
}

func (m *Model) loadNetwork() tea.Cmd {
	ctx := m.newJob("ports-load")
	id, backend, kind := m.id, m.backend, m.network.Kind
	generation, snapshotSettings := m.snapshot.Generation, m.snapshot.RuntimeSettings
	m.network.Step, m.network.Problem, m.network.Cancelling = "loading", "", false
	m.message = m.tr("ports.loading_message")
	return tea.Batch(func() tea.Msg {
		if kind == "auth" {
			users, passwords, err := backend.GetProxyAuthEditor(ctx, snapshotSettings, generation)
			return networkMsg{id: id, kind: "load", auth: users, passwords: passwords, generation: generation, err: err}
		}
		s, err := backend.GetRuntimeSettings(ctx)
		result := networkMsg{id: id, kind: "load", settings: s, generation: generation, err: err}
		if kind == "control" && err == nil {
			result.secret, result.err = backend.GetControllerSecret(ctx, s, generation)
		}
		if kind == "lan" && err == nil {
			result.addresses = backend.BindAddressOptions(ctx)
		}
		return result
	}, m.spinner.Tick)
}

func (m *Model) prepareNetwork() tea.Cmd {
	p := &m.network
	if !p.Open || p.Step != "edit" || m.busy || m.quitting {
		return nil
	}
	if p.Core != nil {
		return m.saveCoreEditor()
	}
	backend := m.backend
	if p.Kind == "bypass" {
		return m.saveBypass()
	}
	if p.Kind == "terminal" {
		if !p.Terminal.Changed(p.Current.MixedPort) {
			return nil
		}
		original, settings := p.Current, p.TerminalProposal()
		return m.checkNetwork(func(ctx context.Context) (app.RuntimeSettingsPlan, error) {
			return backend.PrepareRuntimeSettingsEdit(ctx, original, settings)
		})
	}
	if !p.EditingAccess() {
		return nil
	}
	if p.Kind == "auth" {
		prefixes, err := m.network.AuthPrefixes()
		if err != nil {
			p.Access.Sections[network.AuthBypassID] = true
			p.Focus, p.Reveal = network.SkipAuthPrefixesID, true
			return nil
		}
		if !m.network.AuthChanged(prefixes) {
			return nil
		}
		users, valid := m.networkEditor().AuthUsers()
		if !valid {
			return nil
		}
		original := p.Access.Auth.Current
		return m.checkNetwork(func(ctx context.Context) (app.RuntimeSettingsPlan, error) {
			return backend.PrepareProxyAuthRules(ctx, original, users, prefixes)
		})
	}
	settings, valid := m.networkEditor().AccessProposal()
	if !valid || settings == p.Current {
		return nil
	}
	if p.StageTerminalPort(settings.MixedPort) {
		m.closeNetwork()
		return nil
	}
	p.NormalizeProxyZero()
	original := p.Current
	return m.checkNetwork(func(ctx context.Context) (app.RuntimeSettingsPlan, error) {
		return backend.PrepareRuntimeSettingsEdit(ctx, original, settings)
	})
}

func (m *Model) checkNetwork(prepare func(context.Context) (app.RuntimeSettingsPlan, error)) tea.Cmd {
	ctx := m.newJob("ports-prepare")
	id := m.id
	m.network.BeginCheck()
	m.message = m.tr("ports.checking_message")
	return tea.Batch(func() tea.Msg {
		plan, err := prepare(ctx)
		return networkMsg{id: id, kind: "prepare", plan: plan, err: err}
	}, m.spinner.Tick)
}

func (m *Model) applyNetwork() tea.Cmd {
	if m.busy || (m.network.Step != "review" && m.network.Step != "preparing") {
		return nil
	}
	ctx := m.newJob("ports-apply")
	m.message = m.tr("ports.applying_message")
	return tea.Batch(applyNetworkCommand(&m.network, ctx, m.id, m.backend), m.spinner.Tick)
}

type settingsApplier interface {
	snapshotReader
	ApplyTerminalSettings(context.Context, app.RuntimeSettingsPlan, app.TerminalPreferences, app.TerminalPreferences) (app.RuntimeSettingsResult, error)
	ApplyRuntimeSettings(context.Context, app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error)
}

// Capture the reviewed values on the UI thread. The command must not
// read the live draft after it has been scheduled.
func applyNetworkCommand(p *network.Model, ctx context.Context, id uint64, backend settingsApplier) tea.Cmd {
	plan := p.Plan
	p.BeginApply()
	var original, next app.TerminalPreferences
	if p.Kind == "terminal" {
		original, next = p.Terminal.Preferences()
	}
	return func() tea.Msg {
		var result app.RuntimeSettingsResult
		var err error
		if original != next {
			result, err = backend.ApplyTerminalSettings(ctx, plan, original, next)
		} else {
			result, err = backend.ApplyRuntimeSettings(ctx, plan)
		}
		// Changed survives a failure to publish the new endpoint after commit.
		return networkMsg{id: id, kind: "apply", result: result, err: err,
			saveOutcome: observeSave(ctx, backend, err == nil || result.Changed)}
	}
}

func (m *Model) saveCoreEditor() tea.Cmd {
	p := &m.network
	c := p.Core
	if p.Step == "edit" {
		edit, changed := m.networkEditor().CoreProposal()
		if !changed {
			if p.Problem == "" {
				m.closeNetwork()
			}
			return nil
		}
		c.Edit, c.Confirmation = edit, nil
	} else if p.Step != "review" || c.Confirmation == nil {
		return nil
	}
	backend, edit, confirmation := m.backend, c.Edit, c.Confirmation
	ctx := m.newJob("ports-apply", notificationOperation{Key: p.Kind, Context: m.tr(p.Kind)})
	id := m.id
	p.BeginApply()
	m.message = m.tr("settings.coreSaving", m.tr(p.Kind))
	return tea.Batch(func() tea.Msg {
		review, err := backend.SaveCoreSettings(ctx, edit, confirmation)
		if review != nil && err == nil {
			return networkMsg{id: id, kind: "core-review", coreReview: review}
		}
		return networkMsg{id: id, kind: "apply", err: err, saveOutcome: observeSave(ctx, backend, err == nil)}
	}, m.spinner.Tick)
}
