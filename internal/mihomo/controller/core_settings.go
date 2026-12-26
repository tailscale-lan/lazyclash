package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

// ConfigUpdate applies the published configuration to the running core. The
// reply flag tells transaction recovery whether the request might still run.
type ConfigUpdate func(Client, context.Context) (bool, error)

// ConfigUpdateForSetting patches settings the core can observe without a reload.
func ConfigUpdateForSetting(key string, cfg mihomo.GeneralSettings) ConfigUpdate {
	var value any
	switch key {
	case "log-level":
		value = cfg.LogLevel
	case "tcp-concurrent":
		value = cfg.TCPConcurrent == "on"
	case "find-process-mode":
		value = cfg.FindProcessMode
	default:
		return Client.Reload
	}
	return func(c Client, ctx context.Context) (bool, error) {
		return c.patchCoreSetting(ctx, key, value)
	}
}

func (c Client) patchCoreSetting(ctx context.Context, key string, value any) (bool, error) {
	payload, err := json.Marshal(map[string]any{key: value})
	if err != nil {
		return true, err
	}
	replied, err := c.applyConfigRequest(ctx, http.MethodPatch, "/configs", payload)
	var status *apiHTTPError
	if errors.As(err, &status) && (status.status == http.StatusMethodNotAllowed || status.status == http.StatusNotImplemented) {
		replied, err = c.Reload(ctx)
	}
	if err != nil {
		return replied, err
	}
	data, err := c.request(ctx, http.MethodGet, "/configs", nil)
	if err != nil {
		return true, err
	}
	var fields map[string]any
	if json.Unmarshal(data, &fields) != nil {
		return true, diag.New("diagnostic.api.configResponse", "invalid Mihomo runtime configuration response")
	}
	if fields[key] != value {
		return true, diag.New("diagnostic.settings.coreUnconfirmed", "Mihomo did not confirm setting %s", key)
	}
	return true, nil
}
