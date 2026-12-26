package download

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
)

func NewClient(cfg Config, timeout time.Duration) (*http.Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	cfg = cfg.Normalized()
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.DialContext = (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	tr.TLSHandshakeTimeout = 15 * time.Second
	tr.ResponseHeaderTimeout = 30 * time.Second
	// Preserve the numeric CONNECT response before net/http turns a rejection
	// into plain status text. No proxy body, headers or credentials are retained.
	tr.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, _ *http.Request, response *http.Response) error {
		if response.StatusCode == http.StatusOK {
			return nil
		}
		classified := HTTPError("connection proxy", response.StatusCode).(*Error)
		if classified.Kind == "HTTP response" {
			classified.Kind = "proxy connection"
		}
		return classified
	}
	switch cfg.Method {
	case MethodEnvironment:
		tr.Proxy = environmentProxy()
	case MethodProxy:
		proxy, err := proxyURL(cfg.ProxyURL)
		if err != nil {
			return nil, err
		}
		tr.Proxy = http.ProxyURL(proxy)
	}
	return &http.Client{Transport: tr, Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return diag.New("diagnostic.network.redirectLimit", "redirect limit exceeded")
		}
		if len(via) > 0 && via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https" {
			return diag.New("diagnostic.network.httpsDowngrade", "HTTPS downgrade redirect refused")
		}
		req.Header.Del("Referer")
		if len(via) > 0 && via[0].URL.Host != req.URL.Host {
			req.Header.Del("Authorization")
			req.Header.Del("Proxy-Authorization")
		}
		return nil
	}}, nil
}

func envValue(names ...string) string {
	for _, name := range names {
		if v := os.Getenv(name); v != "" {
			return v
		}
	}
	return ""
}

// EnvironmentStatus reports whether an HTTPS GitHub request would use an
// environment proxy. It never returns its URL or credentials.
func EnvironmentStatus() (string, error) {
	const endpoint = "https://github.com/Hoxiee/rain-core/releases/latest/download/checksums.txt"
	req, _ := http.NewRequest(http.MethodGet, endpoint, nil)
	proxy, err := environmentProxy()(req)
	if err != nil {
		return "", err
	}
	if proxy != nil {
		return "configured", nil
	}
	if envValue("HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy") != "" {
		return "bypassed", nil
	}
	return "missing", nil
}

// Each new client snapshots the environment. Unlike ProxyFromEnvironment, this
// does not cache the first process-wide values or accidentally affect no-proxy.
func environmentProxy() func(*http.Request) (*url.URL, error) {
	httpProxy := envValue("HTTP_PROXY", "http_proxy")
	httpsProxy := envValue("HTTPS_PROXY", "https_proxy")
	allProxy := envValue("ALL_PROXY", "all_proxy")
	noProxy := envValue("NO_PROXY", "no_proxy")
	cgi := os.Getenv("REQUEST_METHOD") != ""
	return func(req *http.Request) (*url.URL, error) {
		if bypass(req.URL, noProxy) {
			return nil, nil
		}
		raw := allProxy
		if req.URL.Scheme == "https" && httpsProxy != "" {
			raw = httpsProxy
		}
		if req.URL.Scheme == "http" && httpProxy != "" {
			if cgi {
				return nil, diag.New("diagnostic.network.cgiProxy", "HTTP_PROXY is unavailable in CGI environments")
			}
			raw = httpProxy
		}
		if raw == "" {
			return nil, nil
		}
		if !strings.Contains(raw, "://") {
			raw = "http://" + raw
		}
		p, err := proxyURL(raw)
		if err != nil {
			return nil, diag.New("diagnostic.network.environmentProxy", "invalid environment proxy URL")
		}
		return p, nil
	}
}
func bypass(u *url.URL, list string) bool {
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	ip := net.ParseIP(host)
	if host == "localhost" || (ip != nil && ip.IsLoopback()) {
		return true
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	for _, item := range strings.Split(list, ",") {
		item = strings.ToLower(strings.TrimSpace(item))
		if item == "" {
			continue
		}
		if item == "*" {
			return true
		}
		if _, network, err := net.ParseCIDR(item); err == nil {
			if ip != nil && network.Contains(ip) {
				return true
			}
			continue
		}
		entryHost, entryPort, err := net.SplitHostPort(item)
		if err == nil {
			if port != entryPort {
				continue
			}
			item = entryHost
		}
		item = strings.Trim(item, "[]")
		if parsed := net.ParseIP(item); parsed != nil {
			if ip != nil && ip.Equal(parsed) {
				return true
			}
			continue
		}
		if strings.HasPrefix(item, "*.") {
			item = item[1:]
		}
		if strings.HasPrefix(item, ".") {
			if strings.HasSuffix(host, item) {
				return true
			}
		} else if host == item || strings.HasSuffix(host, "."+item) {
			return true
		}
	}
	return false
}
