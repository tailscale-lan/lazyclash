package netprobe

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

type WebsiteResult struct {
	StatusCode int
	Duration   time.Duration
}

// TestWebsite measures the time to receive response headers.
func TestWebsite(ctx context.Context, client *http.Client, endpoint string) (WebsiteResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return WebsiteResult{}, err
	}
	started := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return WebsiteResult{}, ctx.Err()
		}
		var networkErr net.Error
		if errors.As(err, &networkErr) && networkErr.Timeout() {
			return WebsiteResult{}, context.DeadlineExceeded
		}
		return WebsiteResult{}, errors.New("website request through Mihomo failed")
	}
	defer resp.Body.Close()
	// A forward proxy can challenge a plain HTTP request before contacting
	// the website. For HTTPS this challenge already fails the CONNECT tunnel.
	if req.URL.Scheme == "http" && resp.StatusCode == http.StatusProxyAuthRequired {
		return WebsiteResult{}, errors.New("proxy authentication required for website test")
	}
	return WebsiteResult{StatusCode: resp.StatusCode, Duration: time.Since(started)}, nil
}
