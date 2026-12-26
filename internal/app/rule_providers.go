package app

import (
	"context"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

type RuleProviderSnapshot struct {
	State      string
	Providers  []controller.RuleProvider
	Source     ConfigSource `json:"-"`
	ObservedAt time.Time
	Error      string
	Diagnostic error `json:"-"`
}

func (a *App) RuleProviders(ctx context.Context) (RuleProviderSnapshot, error) {
	s, providers, err := readConfigRuntime(a, ctx, controller.Client.RuleProviders, diag.New("diagnostic.runtime.ruleProvidersChanged", "core changed while loading rule providers; refresh to read its current providers"))
	return RuleProviderSnapshot{State: s.State, Providers: providers, Source: s.source, ObservedAt: s.ObservedAt, Error: s.Error, Diagnostic: s.Diagnostic}, err
}

// UpdateObservedRuleProvider rejects names from an obsolete controller list.
func (a *App) UpdateObservedRuleProvider(ctx context.Context, name string, source ConfigSource) error {
	return a.updateRuleProvider(ctx, name, &source)
}

func (a *App) updateRuleProvider(ctx context.Context, name string, expected *ConfigSource) error {
	if strings.TrimSpace(name) == "" {
		return diag.New("diagnostic.api.ruleProviderName", "rule provider name must not be empty")
	}
	discover := func(client controller.Client, ctx context.Context) error {
		providers, err := client.RuleProviders(ctx)
		if err != nil {
			return err
		}
		for _, provider := range providers {
			if provider.Name != name {
				continue
			}
			if strings.EqualFold(provider.VehicleType, "Inline") {
				return diag.New("diagnostic.api.ruleProviderInline", "inline rule providers have no external source to update")
			}
			return nil
		}
		return diag.New("diagnostic.api.ruleProviderUnavailable", "rule provider is no longer available; refresh the provider list")
	}
	return a.updateProvider(ctx, expected, providerUpdate{
		discover: discover,
		send: func(client controller.Client, ctx context.Context) error {
			return client.UpdateRuleProvider(ctx, name)
		},
		runtimeFailure: ruleProviderRuntimeError,
		changed:        diag.New("diagnostic.runtime.ruleProviderChanged", "The core or configuration changed. Refresh the rule provider list."),
	})
}

func ruleProviderRuntimeError(s RuntimeSnapshot) error {
	if s.State == "stopped" {
		return diag.New("diagnostic.runtime.ruleProviderNotRunning", "Mihomo is not running; start it before updating rule providers")
	}
	return runtimeError(s)
}
