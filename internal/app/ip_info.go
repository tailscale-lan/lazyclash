package app

import (
	"context"
	"time"

	"github.com/nelvko/lazyclash/internal/netprobe"
)

// LookupIPInfo observes the exit used by the current Mihomo rules for IPPure,
// with ipwho.is as a basic-information fallback.
func (a *App) LookupIPInfo(ctx context.Context) (netprobe.IPInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	client, err := a.runtimeProxyClient(ctx)
	if err != nil {
		return netprobe.IPInfo{}, err
	}
	defer client.CloseIdleConnections()
	return netprobe.LookupIPInfo(ctx, client)
}
