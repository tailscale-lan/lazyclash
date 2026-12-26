package app

import (
	"context"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

type ProxyProviderSnapshot struct {
	State      string
	Providers  []controller.ProxyProvider
	Source     ConfigSource `json:"-"`
	ObservedAt time.Time
	Error      string
	Diagnostic error `json:"-"`
}

func (a *App) ProxyProviders(ctx context.Context) (ProxyProviderSnapshot, error) {
	s, providers, err := readConfigRuntime(a, ctx, controller.Client.ProxyProviders, diag.New("diagnostic.runtime.proxyProvidersChanged", "core changed while loading proxy providers; reopen the provider list"))
	return ProxyProviderSnapshot{State: s.State, Providers: providers, Source: s.source, ObservedAt: s.ObservedAt, Error: s.Error, Diagnostic: s.Diagnostic}, err
}

// UpdateObservedProxyProvider checks the source against the observed list and
// updates a loaded HTTP or File source. Inline/Compatible sources are read only.
func (a *App) UpdateObservedProxyProvider(ctx context.Context, name string, source ConfigSource) error {
	return a.updateProxyProvider(ctx, name, &source)
}

func (a *App) updateProxyProvider(ctx context.Context, name string, expected *ConfigSource) error {
	if strings.TrimSpace(name) == "" {
		return diag.New("diagnostic.api.proxyProviderName", "proxy provider name must not be empty")
	}
	discover := func(client controller.Client, ctx context.Context) error {
		providers, err := client.ProxyProviders(ctx)
		if err != nil {
			return err
		}
		for _, provider := range providers {
			if provider.Name != name {
				continue
			}
			if !strings.EqualFold(provider.Type, "Proxy") || (!strings.EqualFold(provider.VehicleType, "HTTP") && !strings.EqualFold(provider.VehicleType, "File")) {
				return diag.New("diagnostic.api.proxyProviderReadOnly", "this proxy provider has no supported external source to update")
			}
			return nil
		}
		return diag.New("diagnostic.api.proxyProviderUnavailable", "proxy provider is no longer available; reopen the provider list")
	}
	return a.updateProvider(ctx, expected, providerUpdate{
		discover:    discover,
		beginLocked: func() func() { return a.beginProxyChange(proxyScope{"provider", name}) },
		send: func(client controller.Client, ctx context.Context) error {
			return client.UpdateProxyProvider(ctx, name)
		},
		runtimeFailure: proxyProviderRuntimeError,
		changed:        diag.New("diagnostic.runtime.proxyProviderChanged", "The core or configuration changed. Refresh the proxy provider list."),
	})
}

func proxyProviderRuntimeError(s RuntimeSnapshot) error {
	if s.State == "stopped" {
		return diag.New("diagnostic.runtime.proxyProviderNotRunning", "Mihomo is not running; start it before updating proxy providers")
	}
	return runtimeError(s)
}
