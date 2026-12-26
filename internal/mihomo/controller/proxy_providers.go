package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
)

// ProxyProvider is an observation of a loaded source. Proxies contains display
// metadata for the runtime directory and is omitted from provider summaries.
type ProxyProvider struct {
	Name             string            `json:"name"`
	Type             string            `json:"type"`
	VehicleType      string            `json:"vehicleType"`
	ProxyCount       int               `json:"proxyCount"`
	UpdatedAt        time.Time         `json:"updatedAt"`
	SubscriptionInfo *SubscriptionInfo `json:"subscriptionInfo,omitempty"`
	Proxies          []Proxy           `json:"-"`
}

// SubscriptionInfo is parsed by Mihomo from the subscription-userinfo
// response header returned by an HTTP proxy provider.
type SubscriptionInfo struct {
	Upload   int64 `json:"Upload"`
	Download int64 `json:"Download"`
	Total    int64 `json:"Total"`
	Expire   int64 `json:"Expire"`
}

// ProxyProviderUpdatedAt is a fallback for cores whose members omit an adapter ID.
func (c Client) ProxyProviderUpdatedAt(ctx context.Context, name string) (time.Time, error) {
	c.delayRequest = true
	raw, err := c.request(ctx, http.MethodGet, "/providers/proxies/"+escapeProxyControllerName(name), nil)
	if err != nil {
		return time.Time{}, err
	}
	var provider struct {
		Name      string    `json:"name"`
		UpdatedAt time.Time `json:"updatedAt"`
	}
	if err := json.Unmarshal(raw, &provider); err != nil || provider.Name != name {
		return time.Time{}, diag.New("diagnostic.api.proxyProvidersResponse", "invalid Mihomo proxy providers response")
	}
	return provider.UpdatedAt, nil
}

func (c Client) ProxyProviders(ctx context.Context) ([]ProxyProvider, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	raw, err := c.request(ctx, http.MethodGet, "/providers/proxies", nil)
	if err != nil {
		return nil, err
	}
	invalid := diag.New("diagnostic.api.proxyProvidersResponse", "invalid Mihomo proxy providers response")
	var response struct {
		Providers json.RawMessage `json:"providers"`
	}
	if json.Unmarshal(raw, &response) != nil || len(response.Providers) == 0 || bytes.Equal(bytes.TrimSpace(response.Providers), []byte("null")) {
		return nil, invalid
	}
	var entries map[string]*struct {
		Name             *string           `json:"name"`
		Type             *string           `json:"type"`
		VehicleType      *string           `json:"vehicleType"`
		Proxies          json.RawMessage   `json:"proxies"`
		UpdatedAt        *time.Time        `json:"updatedAt"`
		SubscriptionInfo *SubscriptionInfo `json:"subscriptionInfo"`
	}
	if json.Unmarshal(response.Providers, &entries) != nil {
		return nil, invalid
	}
	providers := make([]ProxyProvider, 0, len(entries))
	for name, entry := range entries {
		if strings.TrimSpace(name) == "" || entry == nil || entry.Name == nil || *entry.Name != name || entry.Type == nil || *entry.Type != "Proxy" || entry.VehicleType == nil || strings.TrimSpace(*entry.VehicleType) == "" || len(entry.Proxies) == 0 || bytes.Equal(bytes.TrimSpace(entry.Proxies), []byte("null")) {
			return nil, invalid
		}
		var proxies []json.RawMessage
		if json.Unmarshal(entry.Proxies, &proxies) != nil {
			return nil, invalid
		}
		updated := time.Time{}
		if entry.UpdatedAt != nil {
			updated = *entry.UpdatedAt
		}
		provider := ProxyProvider{
			Name: name, Type: *entry.Type, VehicleType: *entry.VehicleType,
			ProxyCount: len(proxies), UpdatedAt: updated, SubscriptionInfo: entry.SubscriptionInfo,
		}
		for _, raw := range proxies {
			var proxy Proxy
			if json.Unmarshal(raw, &proxy) == nil && strings.TrimSpace(proxy.Name) != "" {
				provider.Proxies = append(provider.Proxies, proxy)
			}
		}
		providers = append(providers, provider)
	}
	sort.Slice(providers, func(i, j int) bool { return providers[i].Name < providers[j].Name })
	return providers, nil
}

// UpdateProxyProvider preserves a shorter caller/client deadline and never
// modifies the caller's HTTP client. Source eligibility is checked by the app.
func (c Client) UpdateProxyProvider(ctx context.Context, name string) error {
	if strings.TrimSpace(name) == "" {
		return diag.New("diagnostic.api.proxyProviderName", "proxy provider name must not be empty")
	}
	return c.updateProvider(ctx, "/providers/proxies/"+escapeProxyControllerName(name))
}
