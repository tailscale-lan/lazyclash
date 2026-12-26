package controller

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

// A PATCH includes every managed standard listener. A failed rebind can leave
// GetPorts reporting zero, which Mihomo otherwise uses for omitted fields.
func listenerFields(opts mihomo.ListenerOptions, mixedPort int, access mihomo.AccessRules) map[string]any {
	opts = opts.SupportedListeners()
	fields := map[string]any{
		"mixed-port": mixedPort, "port": opts.HTTPPort, "socks-port": opts.SOCKSPort,
		"redir-port": opts.RedirPort, "tproxy-port": opts.TProxyPort,
		"allow-lan": opts.AllowLAN, "bind-address": opts.ConfiguredBindAddress(),
	}
	access.SetPrefixes(fields)
	return fields
}

// PatchListeners reports whether the core replied so recovery can fence an
// in-flight request if necessary. Listener creation errors may still yield 204.
func (c Client) PatchListeners(ctx context.Context, opts mihomo.ListenerOptions, mixedPort int, access mihomo.AccessRules) (bool, error) {
	payload, err := json.Marshal(listenerFields(opts, mixedPort, access))
	if err != nil {
		return true, err
	}
	return c.applyConfigRequest(ctx, http.MethodPatch, "/configs", payload)
}

func (c Client) ConfirmListeners(ctx context.Context, opts mihomo.ListenerOptions, mixedPort int, access mihomo.AccessRules) error {
	data, err := c.request(ctx, http.MethodGet, "/configs", nil)
	if err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return diag.New("diagnostic.api.configResponse", "invalid Mihomo runtime configuration response")
	}
	expected := listenerFields(opts, mixedPort, access)
	for _, key := range slices.Sorted(maps.Keys(expected)) {
		raw := fields[key]
		switch want := expected[key].(type) {
		case int:
			var port *int
			if json.Unmarshal(raw, &port) != nil || port == nil || *port != want {
				return diag.New("diagnostic.settings.portUnconfirmed", "Mihomo did not confirm %s = %d", key, want)
			}
		case []string:
			var got reportedPrefixes
			if json.Unmarshal(raw, &got) == nil {
				normalized, err := mihomo.NormalizePrefixes(strings.Join(got, "\n"))
				if err == nil && normalized == strings.Join(want, "\n") {
					continue
				}
			}
			return listenerUnconfirmed(key)
		default: // bool or string; reject both a missing field and an explicit null.
			var got any
			if json.Unmarshal(raw, &got) != nil || got != want {
				return listenerUnconfirmed(key)
			}
		}
	}
	return nil
}

func listenerUnconfirmed(key string) error {
	return diag.New("diagnostic.settings.listenerUnconfirmed", "Mihomo did not confirm listener setting %s", key)
}
