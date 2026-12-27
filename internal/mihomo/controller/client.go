// Package controller implements the Mihomo REST and WebSocket control protocol.
package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

const maxResponseSize = 8 << 20

type Client struct {
	BaseURL string
	Secret  string
	HTTP    *http.Client
	// UnixSocket selects a Unix connection for local HTTP requests and streams.
	UnixSocket   string
	readSession  *http.Client
	delayRequest bool
	// VerifyUnixPeer can check the identity of each connected Unix peer before
	// sending a request or WebSocket handshake.
	VerifyUnixPeer func(context.Context, *net.UnixConn) error
	// StreamReady runs once after a WebSocket handshake succeeds, including
	// quiet log streams. The callback must return promptly and is separate
	// from data delivery; connecting never invents a metric or log event.
	StreamReady func()
}

type Group struct {
	Name string   `json:"name"`
	Type string   `json:"type"`
	Now  string   `json:"now"`
	All  []string `json:"all"`
	// Hidden groups stay resolvable as references but are not listed.
	Hidden bool `json:"hidden,omitempty"`
}

func (c Client) open(ctx context.Context, method, path string, body []byte) (io.ReadCloser, error) {
	if c.readSession != nil && method == http.MethodGet {
		return c.openHTTP(ctx, c.readSession, method, unixControllerURL+path, body)
	}
	base, client, err := c.controllerHTTP(false)
	if err != nil {
		return nil, err
	}
	response, err := c.openHTTP(ctx, client, method, base+path, body)
	if err != nil {
		client.CloseIdleConnections()
		return nil, err
	}
	return apiBody{ReadCloser: response, closeIdle: client.CloseIdleConnections}, nil
}

func (c Client) openHTTP(ctx context.Context, client *http.Client, method, url string, body []byte) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return nil, diag.New("diagnostic.api.request", "cannot construct local controller request")
	}
	c.authorize(req.Header)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, c.controllerError(ctx, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return nil, &apiHTTPError{status: resp.StatusCode, err: diag.New("diagnostic.api.httpCredentials", "Mihomo API returned HTTP %d; verify the managed listener and credentials", resp.StatusCode)}
		}
		return nil, &apiHTTPError{status: resp.StatusCode, err: diag.New("diagnostic.api.http", "Mihomo API returned HTTP %d", resp.StatusCode)}
	}
	return resp.Body, nil
}

// apiHTTPError preserves the response status without exposing its untrusted body.
type apiHTTPError struct {
	status int
	err    error
}

func (e *apiHTTPError) Error() string     { return e.err.Error() }
func (e *apiHTTPError) Unwrap() error     { return e.err }
func (e *apiHTTPError) Diagnostic() error { return e.err }

// RequestRejected distinguishes an explicit HTTP rejection from a lost reply.
func RequestRejected(err error) bool {
	var status *apiHTTPError
	return errors.As(err, &status)
}

type apiBody struct {
	io.ReadCloser
	closeIdle func()
}

func (b apiBody) Close() error {
	err := b.ReadCloser.Close()
	b.closeIdle()
	return err
}

func (c Client) request(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	response, err := c.open(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	defer response.Close()
	data, err := io.ReadAll(io.LimitReader(response, maxResponseSize+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if timeout := c.proxyDelayTimeout(err); timeout != nil {
			return nil, timeout
		}
		return nil, diag.New("diagnostic.api.readResponse", "cannot read Mihomo API response")
	}
	if len(data) > maxResponseSize {
		return nil, diag.New("diagnostic.api.responseSize", "Mihomo API response exceeds 8 MiB")
	}
	return data, nil
}

func (c Client) Ping(ctx context.Context) error {
	_, err := c.Version(ctx)
	return err
}

func (c Client) Version(ctx context.Context) (string, error) {
	raw, err := c.request(ctx, http.MethodGet, "/version", nil)
	if err != nil {
		return "", err
	}
	var v struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(raw, &v) != nil || v.Version == "" {
		return "", diag.New("diagnostic.api.version", "local listener did not return a Mihomo version")
	}
	return v.Version, nil
}

func (c Client) Groups(ctx context.Context) ([]Group, error) {
	proxies, err := c.Proxies(ctx)
	if err != nil {
		return nil, err
	}
	return ProxyGroups(proxies), nil
}

// Selectable reports whether the controller accepts manual member changes.
func (g Group) Selectable() bool { return g.Type == "Selector" }

// Identical names may occur more than once when a group uses several providers.
func (g Group) MemberCount(node string) int {
	count := 0
	for _, name := range g.All {
		if name == node {
			count++
		}
	}
	return count
}

type PreparedSelection struct {
	Occurrences int
	Apply       func(context.Context) error
}

// PrepareSelection validates membership first so the caller can recheck its
// runtime before submitting and confirming the exact selection it inspected.
func (c Client) PrepareSelection(ctx context.Context, group, node string) (PreparedSelection, error) {
	groups, err := c.Groups(ctx)
	if err != nil {
		return PreparedSelection{}, err
	}
	for _, g := range groups {
		if g.Name != group {
			continue
		}
		if !g.Selectable() {
			return PreparedSelection{}, diag.New("diagnostic.api.automaticGroup", "this group is selected automatically by Mihomo")
		}
		if count := g.MemberCount(node); count > 0 {
			return PreparedSelection{
				Occurrences: count,
				Apply:       func(ctx context.Context) error { return c.selectAndConfirm(ctx, group, node) },
			}, nil
		}
	}
	return PreparedSelection{}, diag.New("diagnostic.api.nodeUnavailable", "the group or node is no longer available")
}

func (c Client) selectAndConfirm(ctx context.Context, group, node string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]string{"name": node})
	_, err := c.request(ctx, http.MethodPut, proxyControllerPath("", group), payload)
	if err != nil {
		if RequestRejected(err) {
			return err
		}
		return diag.New("diagnostic.api.selectUncertain", "The selection may have taken effect. Check the proxy list. %w", err)
	}
	groups, err := c.Groups(ctx)
	if err != nil {
		return diag.New("diagnostic.api.selectConfirm", "node selection was accepted but could not be confirmed: %w", err)
	}
	for _, g := range groups {
		if g.Name == group && g.Now == node {
			return nil
		}
	}
	return diag.New("diagnostic.api.selectUnapplied", "Mihomo did not apply the requested node selection")
}

type Configuration struct {
	Mode             string
	TUN              bool
	MixedPort        *int
	HTTPPort         *int
	AllowLAN         *bool
	BindAddress      *string
	LANAllowedIPs    []string
	LANDisallowedIPs []string
}

// Mihomo serializes an empty source filter as either null or []. Keep both
// distinct from a missing key, which cannot confirm the live access policy.
type reportedPrefixes []string

func (p *reportedPrefixes) UnmarshalJSON(raw []byte) error {
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	for _, value := range values {
		if _, err := netip.ParsePrefix(value); err != nil {
			return err
		}
	}
	if values == nil {
		values = []string{}
	}
	*p = values
	return nil
}

// ConfirmProxyPorts reads the core's bound listener ports. A disabled port
// must be reported explicitly as zero; a missing field cannot confirm it.
func (c Client) ConfirmProxyPorts(ctx context.Context, changes map[string]int) error {
	if len(changes) == 0 {
		return nil
	}
	raw, err := c.request(ctx, http.MethodGet, "/configs", nil)
	if err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return diag.New("diagnostic.api.configResponse", "invalid Mihomo runtime configuration response")
	}
	for key, want := range changes {
		var got *int
		if json.Unmarshal(fields[key], &got) != nil || got == nil || *got != want {
			return diag.New("diagnostic.settings.portUnconfirmed", "Mihomo did not confirm %s = %d", key, want)
		}
	}
	return nil
}

// Configuration returns observed engine settings, never an optimistic copy of
// the most recent PATCH request.
func (c Client) Configuration(ctx context.Context) (Configuration, error) {
	raw, err := c.request(ctx, http.MethodGet, "/configs", nil)
	if err != nil {
		return Configuration{}, err
	}
	var cfg struct {
		Mode             string           `json:"mode"`
		MixedPort        *int             `json:"mixed-port"`
		HTTPPort         *int             `json:"port"`
		AllowLAN         *bool            `json:"allow-lan"`
		BindAddress      *string          `json:"bind-address"`
		LANAllowedIPs    reportedPrefixes `json:"lan-allowed-ips"`
		LANDisallowedIPs reportedPrefixes `json:"lan-disallowed-ips"`
		TUN              *struct {
			Enable *bool `json:"enable"`
		} `json:"tun"`
	}
	if json.Unmarshal(raw, &cfg) != nil || !mihomo.ValidMode(cfg.Mode) || cfg.TUN == nil || cfg.TUN.Enable == nil {
		return Configuration{}, diag.New("diagnostic.api.configResponse", "invalid Mihomo runtime configuration response")
	}
	for _, port := range []*int{cfg.MixedPort, cfg.HTTPPort} {
		if port != nil && (*port < 0 || *port > 65535) {
			return Configuration{}, diag.New("diagnostic.api.configResponse", "invalid Mihomo runtime configuration response")
		}
	}
	return Configuration{
		Mode: cfg.Mode, TUN: *cfg.TUN.Enable, MixedPort: cfg.MixedPort, HTTPPort: cfg.HTTPPort,
		AllowLAN: cfg.AllowLAN, BindAddress: cfg.BindAddress,
		LANAllowedIPs: cfg.LANAllowedIPs, LANDisallowedIPs: cfg.LANDisallowedIPs,
	}, nil
}

// Reload re-reads the -f path that the managed service was launched with.
// Updating current before this call keeps live and next-start inputs identical.
func (c Client) Reload(ctx context.Context) (replied bool, err error) {
	return c.applyConfigRequest(ctx, http.MethodPut, "/configs?force=true", []byte("{}"))
}

// ApplyPayload changes only the running configuration. This works even when
// the managed -f path is fenced during a multi-file GEO transaction.
func (c Client) ApplyPayload(ctx context.Context, config []byte) (bool, error) {
	if len(config) == 0 {
		return true, diag.New("diagnostic.api.request", "cannot construct local controller request")
	}
	payload, err := json.Marshal(map[string]string{"payload": string(config)})
	if err != nil {
		return true, err
	}
	return c.applyConfigRequest(ctx, http.MethodPut, "/configs?force=true", payload)
}

// A request can still be executing in Mihomo after the transport loses contact.
func (c Client) applyConfigRequest(ctx context.Context, method, path string, payload []byte) (replied bool, err error) {
	if err := ctx.Err(); err != nil {
		return true, err // No request was sent.
	}
	// Core-side parsing and provider loading continue after the caller goes
	// away. Wait for an answer even if the TUI cancels, then let the transaction
	// observe cancellation. A lost answer needs a process fence on rollback.
	const limit = 30 * time.Second
	c = c.withDefaultTimeout(limit)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
	defer cancel()
	response, err := c.open(ctx, method, path, payload)
	if err != nil {
		return RequestRejected(err), err
	}
	_ = response.Close()
	return true, nil
}

func (c Client) SetMode(ctx context.Context, mode string) (bool, error) {
	if !mihomo.ValidMode(mode) {
		return true, diag.New("diagnostic.api.mode", "Mihomo mode must be rule, global or direct")
	}
	payload, _ := json.Marshal(map[string]string{"mode": mode})
	if replied, err := c.applyConfigRequest(ctx, http.MethodPatch, "/configs", payload); err != nil {
		return replied, errors.Join(err, ctx.Err())
	}
	cfg, err := c.Configuration(ctx)
	if err != nil {
		return true, diag.New("diagnostic.api.modeConfirm", "mode update was accepted but could not be confirmed: %w", err)
	}
	if cfg.Mode != mode {
		return true, diag.New("diagnostic.api.modeUnapplied", "Mihomo did not apply the requested mode")
	}
	return true, nil
}

// Provider refreshes can outlast ordinary API reads. Preserve a shorter
// caller deadline or HTTP timeout without mutating the shared client.
func (c Client) updateProvider(ctx context.Context, path string) error {
	const limit = 30 * time.Second
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	c = c.withDefaultTimeout(limit)
	_, err := c.request(ctx, http.MethodPut, path, nil)
	return err
}
