package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/process"
	"github.com/nelvko/lazyclash/internal/profile"
)

type profileDownload struct {
	source  profile.Source
	retried bool
}

// Download and normalize without holding the instance lock. Each HTTP attempt
// has the configured timeout; cancellation of the operation stops both.
func (a *App) fetchProfileSource(ctx context.Context, request profileSourceUpdate) (profileDownload, error) {
	if !profile.IsRemoteSource(request.address) {
		source, err := profile.ReadSource(ctx, request.address, "", profile.Device{}, 0, nil)
		if err == nil {
			err = mihomo.ValidateSource(source.Raw)
		}
		if err == nil {
			err = ctx.Err()
		}
		return profileDownload{source: source}, err
	}
	saved, _, err := prefs.Read(a.SettingsDir)
	if err != nil {
		return profileDownload{}, err
	}
	ua := request.userAgent
	if ua == "" {
		ua = saved.Client.UserAgent()
	}
	device, err := profile.LocalDevice(saved.Client.SubscriptionHWID, a.SettingsDir)
	if err != nil {
		return profileDownload{}, err
	}
	read := func(client *http.Client) (profile.Source, error) {
		return profile.ReadSource(ctx, request.address, ua, device, saved.Client.Timeout(), client)
	}
	var result profileDownload
	if !request.proxyUpdates {
		result.source, err = read(a.HTTP)
	}
	if request.proxyUpdates || profile.EligibleForProxyRetry(err) {
		if ctx.Err() != nil {
			return profileDownload{}, ctx.Err()
		}
		client, proxyErr := a.subscriptionProxyClient(ctx, request.target)
		if proxyErr != nil {
			if !request.proxyUpdates && errors.Is(proxyErr, errSubscriptionProxyUnavailable) {
				return profileDownload{}, diag.New("diagnostic.source.noProxyRetry", "direct subscription download failed; no active local Mihomo HTTP or mixed proxy is available")
			}
			return profileDownload{}, proxyErr
		}
		defer client.CloseIdleConnections()
		result.retried = !request.proxyUpdates
		result.source, err = read(client)
		if err != nil && ctx.Err() == nil {
			if result.retried {
				return profileDownload{}, diag.New("diagnostic.source.retryFailed", "direct download failed; Mihomo retry failed: %w", err)
			}
			return profileDownload{}, diag.New("diagnostic.source.proxyFailed", "download through Mihomo failed: %w", err)
		}
	}
	if err != nil {
		return profileDownload{}, err
	}
	result.source.Raw, err = mihomo.NormalizeSubscription(result.source.Raw, result.source.Headers.Get("Content-Type"))
	if err != nil {
		return profileDownload{}, err
	}
	return result, ctx.Err()
}

var errSubscriptionProxyUnavailable = diag.New("diagnostic.source.proxyUnavailable", "no active local Mihomo HTTP or mixed proxy is available")

// Never dispatch a retry to a default port, environment proxy, or unmanaged
// listener. Check the reviewed source before resolving the live instance.
func (a *App) subscriptionProxyClient(ctx context.Context, target profileDownloadTarget) (*http.Client, error) {
	checkCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var m manifest
	var api controller.Client
	var pid int
	err := a.locked(checkCtx, func() error {
		current, _, err := a.load()
		if err != nil {
			return errSubscriptionProxyUnavailable
		}
		if current.ID != target.installation {
			return profileDownloadChanged()
		}
		if target.id != "" {
			index, err := a.library().LoadIndex()
			if err != nil {
				return err
			}
			record, ok := index.PrepareDownload(target.id)
			if !ok || downloadTarget(current.ID, target.id, record) != target {
				return profileDownloadChanged()
			}
		}
		runtime, client, _, err := a.inspectRuntimeLocked(checkCtx)
		if err != nil || runtime.State != "ready" {
			return errSubscriptionProxyUnavailable
		}
		m, api, pid = current, client, runtime.Service.PID
		return nil
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		if checkCtx.Err() != nil {
			return nil, errSubscriptionProxyUnavailable
		}
		return nil, err
	}
	cfg, err := api.Configuration(checkCtx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, errSubscriptionProxyUnavailable
	}
	if cfg.AllowLAN == nil || cfg.BindAddress == nil || cfg.LANAllowedIPs == nil || cfg.LANDisallowedIPs == nil {
		return nil, errSubscriptionProxyUnavailable
	}
	live := mihomo.ListenerOptions{AllowLAN: *cfg.AllowLAN, BindAddress: *cfg.BindAddress}
	host := live.ProxyDialHost()
	ip, err := netip.ParseAddr(host)
	if err != nil || !proxySourceAllowed(ip.Unmap(), cfg.LANAllowedIPs, cfg.LANDisallowedIPs) {
		return nil, errSubscriptionProxyUnavailable
	}
	ownsListener := func(bind string) bool {
		return !a.hasLiveListeners() || (pid > 0 && process.SharesNetworkNamespace(pid) && process.OwnsTCP(pid, bind))
	}
	for _, candidate := range [...]struct {
		saved int
		live  *int
	}{{m.Port, cfg.MixedPort}, {m.Listeners.HTTPPort, cfg.HTTPPort}} {
		if candidate.saved <= 0 || candidate.live == nil || candidate.saved != *candidate.live {
			continue
		}
		bind := live.ProxyListenAddress(candidate.saved)
		if !ownsListener(bind) {
			continue
		}
		address := net.JoinHostPort(host, strconv.Itoa(candidate.saved))
		proxy := &url.URL{Scheme: "http", Host: address, User: mihomo.FirstProxyUser(m.proxyUsers)}
		dialer := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(host)}}
		return &http.Client{Transport: &http.Transport{
			Proxy: http.ProxyURL(proxy),
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				if addr != address || !ownsListener(bind) {
					return nil, errSubscriptionProxyUnavailable
				}
				return dialer.DialContext(ctx, network, addr)
			},
		}}, nil
	}
	return nil, errSubscriptionProxyUnavailable
}

func proxySourceAllowed(ip netip.Addr, allowed, denied []string) bool {
	contains := func(list []string) bool {
		for _, value := range list {
			if p, err := netip.ParsePrefix(value); err == nil && p.Contains(ip) {
				return true
			}
		}
		return false
	}
	return contains(allowed) && !contains(denied)
}
