package profile

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/store"
)

type Source struct {
	Raw     []byte
	Headers http.Header
	local   os.FileInfo
}

// StillAvailable rechecks a local source after the caller reacquires the
// instance lock. A generation used as an import could have been retired.
func (s Source) StillAvailable(address string) bool {
	if s.local == nil {
		return true
	}
	now, err := os.Lstat(address)
	return err == nil && os.SameFile(s.local, now)
}

// retryableSourceError retains only a sanitized diagnostic. Raw transport
// errors can contain the full subscription URL.
type retryableSourceError struct{ error }

func (err retryableSourceError) Unwrap() error     { return err.error }
func (err retryableSourceError) Diagnostic() error { return err.error }

func EligibleForProxyRetry(err error) bool {
	var retryable retryableSourceError
	return errors.As(err, &retryable)
}

func sourceConnectionFailure(err error) bool {
	if errors.Is(err, context.Canceled) {
		return false
	}
	var dns *net.DNSError
	var op *net.OpError
	return errors.As(err, &dns) || (errors.As(err, &op) && op.Op == "dial") || sourceTimeout(err)
}

func sourceTimeout(err error) bool {
	var network net.Error
	return errors.As(err, &network) && network.Timeout()
}

// ReadSource reads a local file or fetches a subscription without using ambient proxy settings.
// A non-empty hwid is sent as the device identifier, including after redirects.
func ReadSource(ctx context.Context, source, userAgent, hwid string, timeout time.Duration, httpClient *http.Client) (Source, error) {
	if IsRemoteSource(source) {
		req, err := http.NewRequestWithContext(ctx, "GET", source, nil)
		if err != nil || req.URL.Hostname() == "" {
			return Source{}, diag.New("diagnostic.source.invalidURL", "invalid subscription URL")
		}
		if userAgent == "" {
			userAgent = DefaultSourceUserAgent()
		}
		req.Header.Set("User-Agent", userAgent)
		setDeviceHeaders(req.Header, hwid)
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.Proxy = nil
		defer tr.CloseIdleConnections()
		client := &http.Client{Timeout: timeout, Transport: tr}
		if httpClient != nil {
			copied := *httpClient
			if copied.Timeout == 0 || copied.Timeout > timeout {
				copied.Timeout = timeout
			}
			client = &copied
		}
		client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
			next.Header.Del("Referer")
			if len(via) >= 10 {
				return diag.New("diagnostic.source.redirectLimit", "too many subscription redirects")
			}
			if via[0].URL.Scheme == "https" && next.URL.Scheme != "https" {
				return diag.New("diagnostic.source.httpsDowngrade", "subscription redirect would downgrade HTTPS")
			}
			return nil
		}
		tracker, _ := ctx.Value(sourceTrackerKey{}).(*sourceTracker)
		if tracker != nil {
			tracker.start()
			defer tracker.finish()
		}
		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return Source{}, ctx.Err()
			}
			var policy *diag.Error
			if errors.As(err, &policy) && (policy.Code == "diagnostic.source.redirectLimit" || policy.Code == "diagnostic.source.httpsDowngrade") {
				return Source{}, policy
			}
			safe := diag.New("diagnostic.source.download", "subscription download failed")
			if sourceConnectionFailure(err) {
				return Source{}, retryableSourceError{safe}
			}
			return Source{}, safe
		}
		defer resp.Body.Close()
		// A panel over its device limit may still answer 200 with placeholder nodes.
		if resp.Header.Get("X-HWID-Max-Devices-Reached") == "true" || resp.Header.Get("X-HWID-Limit") == "true" {
			return Source{}, diag.New("diagnostic.source.hwidLimit", "This subscription has reached its device limit. Remove an old device in the provider's panel, or set a registered HWID.")
		}
		if resp.StatusCode != 200 && resp.Header.Get("X-HWID-Not-Supported") == "true" {
			return Source{}, diag.New("diagnostic.source.hwidRequired", "This subscription requires a device ID. Set HWID in Settings > General > Advanced Settings.")
		}
		if resp.StatusCode != 200 {
			return Source{}, diag.New("diagnostic.source.http", "subscription download failed (HTTP %d)", resp.StatusCode)
		}
		body := io.LimitReader(resp.Body, MaxDocumentSize+1)
		if tracker != nil {
			body = tracker.body(body, resp.ContentLength)
		}
		raw, err := io.ReadAll(body)
		if err != nil {
			if ctx.Err() != nil {
				return Source{}, ctx.Err()
			}
			safe := diag.New("diagnostic.source.readResponse", "subscription download failed while reading the response")
			if sourceTimeout(err) {
				return Source{}, retryableSourceError{safe}
			}
			return Source{}, safe
		}
		if len(raw) > MaxDocumentSize {
			return Source{}, diag.New("diagnostic.source.size", "subscription download failed: response exceeds 8 MiB")
		}
		return Source{Raw: raw, Headers: resp.Header.Clone()}, nil
	}
	if !filepath.IsAbs(source) {
		return Source{}, diag.New("diagnostic.source.address", "subscription source must be an HTTP(S) URL or absolute file path")
	}
	var raw []byte
	info, err := os.Lstat(source)
	if err == nil {
		raw, err = store.ReadObserved(source, info, store.MaxReadSize)
	}
	if err != nil {
		return Source{}, diag.New("diagnostic.source.readFile", "cannot read subscription file")
	}
	return Source{Raw: raw, local: info}, nil
}
