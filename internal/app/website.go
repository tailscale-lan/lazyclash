package app

import (
	"context"
	"time"

	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/prefs"
)

// TestWebsite measures the time to receive the first site's response headers
// using the current routing rules. Redirects are returned to the caller.
func (a *App) TestWebsite(ctx context.Context, site prefs.Website) (netprobe.WebsiteResult, error) {
	site, err := site.Normalized()
	if err != nil {
		return netprobe.WebsiteResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	client, err := a.runtimeProxyClient(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return netprobe.WebsiteResult{}, ctx.Err()
		}
		return netprobe.WebsiteResult{}, err
	}
	defer client.CloseIdleConnections()
	return netprobe.TestWebsite(ctx, client, site.URL)
}
