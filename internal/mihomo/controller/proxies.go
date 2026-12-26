package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
)

// Proxy contains display metadata and observed references returned by the core.
// Connection endpoints and credentials are deliberately absent.
type Proxy struct {
	Name          string                     `json:"name"`
	Type          string                     `json:"type"`
	Now           string                     `json:"now"`
	All           []string                   `json:"all"`
	Hidden        bool                       `json:"hidden"`
	UDP           bool                       `json:"udp"`
	History       []ProxyHistory             `json:"history"`
	DelayByURL    map[string]ProxyURLHistory `json:"-"`
	ID            string                     `json:"-"`
	DialerProxy   string                     `json:"-"`
	emptyFallback string                     `json:"-"`
}

func (p *Proxy) UnmarshalJSON(raw []byte) error {
	type display Proxy
	var observed struct {
		display
		ID            json.RawMessage `json:"id"`
		DialerProxy   json.RawMessage `json:"dialer-proxy"`
		EmptyFallback json.RawMessage `json:"emptyFallback"`
		DelayByURL    json.RawMessage `json:"extra"`
	}
	if err := json.Unmarshal(raw, &observed); err != nil {
		return err
	}
	*p = Proxy(observed.display)
	_ = json.Unmarshal(observed.DelayByURL, &p.DelayByURL)
	// Missing or unrecognized identity metadata leaves the display usable.
	_ = json.Unmarshal(observed.ID, &p.ID)
	_ = json.Unmarshal(observed.DialerProxy, &p.DialerProxy)
	_ = json.Unmarshal(observed.EmptyFallback, &p.emptyFallback)
	return nil
}

type ProxyURLHistory struct {
	History []ProxyHistory `json:"history"`
}

type ProxyHistory struct {
	Time  time.Time `json:"time"`
	Delay int       `json:"delay"`
}

func (p Proxy) IsGroup() bool {
	if p.All != nil {
		return true
	}
	switch p.Type {
	case "Selector", "URLTest", "Fallback", "LoadBalance", "Relay":
		return true
	}
	return false
}

// ProxyTypeSupportsDelay reports whether this type can have a single outbound
// to test. For a group, callers must also resolve its selected member.
func ProxyTypeSupportsDelay(kind string) bool {
	switch strings.ToLower(kind) {
	case "reject", "rejectdrop", "loadbalance", "relay":
		return false
	}
	return true
}

func (c Client) Proxies(ctx context.Context) (map[string]Proxy, error) {
	raw, err := c.request(ctx, http.MethodGet, "/proxies", nil)
	if err != nil {
		return nil, err
	}
	var result struct {
		Proxies map[string]Proxy `json:"proxies"`
	}
	if err := json.Unmarshal(raw, &result); err != nil || result.Proxies == nil {
		return nil, diag.New("diagnostic.api.proxyResponse", "invalid Mihomo proxy response")
	}
	for name, proxy := range result.Proxies {
		// References use the map key; never trust a conflicting embedded name.
		proxy.Name = name
		result.Proxies[name] = proxy
	}
	return result.Proxies, nil
}

// ProxyGroups derives the group directory from the same observation as metadata.
func ProxyGroups(proxies map[string]Proxy) []Group {
	groups := make([]Group, 0)
	for name, p := range proxies {
		if p.IsGroup() {
			groups = append(groups, Group{Name: name, Type: p.Type, Now: p.Now, All: p.All, Hidden: p.Hidden})
		}
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Name < groups[j].Name })
	return groups
}

// OrderGroups sorts groups by their position in the configuration. The
// controller returns an unordered map. Groups missing from names, such as the
// implicit GLOBAL, keep their relative order at the end.
func OrderGroups(groups []Group, names []string) {
	position := make(map[string]int, len(names))
	for i, name := range names {
		if _, exists := position[name]; !exists {
			position[name] = i
		}
	}
	rank := func(group Group) int {
		if i, exists := position[group.Name]; exists {
			return i
		}
		return len(names)
	}
	sort.SliceStable(groups, func(i, j int) bool { return rank(groups[i]) < rank(groups[j]) })
}

// Listed reports whether a group belongs in directories and pickers. GLOBAL is
// the only group in global mode, so it always stays available there.
func (g Group) Listed() bool { return !g.Hidden || g.Name == "GLOBAL" }

const DefaultProxyDelayURL = "https://www.gstatic.com/generate_204"
const ProxyDelayTimeout = 5 * time.Second

// ProxyDelay is one test observation, distinct from the core's older history.
// A failed/timeout observation never carries a fabricated zero-millisecond delay.
type ProxyDelay struct {
	State string
	Delay int
	Time  time.Time
	URL   string
}

func (c Client) TestProxyDelay(ctx context.Context, node, targetURL string, timeout time.Duration) (ProxyDelay, error) {
	if node == "" {
		return ProxyDelay{URL: targetURL}, diag.New("diagnostic.api.nodeUnavailable", "the group or node is no longer available")
	}
	return c.testProxyDelay(ctx, proxyControllerPath("", node)+"/delay", targetURL, timeout)
}

func (c Client) TestProviderProxyDelay(ctx context.Context, provider, node, targetURL string, timeout time.Duration) (ProxyDelay, error) {
	if strings.TrimSpace(provider) == "" || node == "" {
		return ProxyDelay{URL: targetURL}, diag.New("diagnostic.api.nodeUnavailable", "the group or node is no longer available")
	}
	return c.testProxyDelay(ctx, proxyControllerPath(provider, node)+"/healthcheck", targetURL, timeout)
}

// ProxyObject reads the live metadata of an adapter by name.
func (c Client) ProxyObject(ctx context.Context, provider, node string) (Proxy, error) {
	if node == "" || (provider != "" && strings.TrimSpace(provider) == "") {
		return Proxy{}, diag.New("diagnostic.api.nodeUnavailable", "the group or node is no longer available")
	}
	c.delayRequest = true
	path := proxyControllerPath(provider, node)
	if provider != "" && node == "healthcheck" {
		// The bare path is the whole-provider health check. The member's
		// nested router also accepts a trailing slash for its metadata GET.
		path += "/"
	}
	raw, err := c.request(ctx, http.MethodGet, path, nil)
	if err != nil {
		return Proxy{}, err
	}
	var proxy *Proxy
	if err := json.Unmarshal(raw, &proxy); err != nil || proxy == nil || (proxy.Name != "" && proxy.Name != node) {
		return Proxy{}, diag.New("diagnostic.api.proxyResponse", "invalid Mihomo proxy response")
	}
	proxy.Name = node
	return *proxy, nil
}

func proxyControllerPath(provider, node string) string {
	if provider != "" {
		return "/providers/proxies/" + escapeProxyControllerName(provider) + "/" + escapeProxyControllerName(node)
	}
	return "/proxies/" + escapeProxyControllerName(node)
}

func escapeProxyControllerName(name string) string {
	if percent := strings.IndexByte(name, '%'); percent >= 0 {
		if _, err := url.PathUnescape(name); err == nil {
			// Mihomo unescapes route parameters. Also escape one hex digit
			// so Chi sees the raw segment and passes it through intact.
			return url.PathEscape(name[:percent+1]) + fmt.Sprintf("%%%02X", name[percent+1]) + url.PathEscape(name[percent+2:])
		}
		// An invalid escape makes Mihomo preserve the whole parameter.
	}
	return url.PathEscape(name)
}

// ProxyDelayControllerUnavailable reports failures to reach or verify the
// controller serving a delay operation.
func ProxyDelayControllerUnavailable(err error) bool {
	var problem *diag.Error
	if !errors.As(err, &problem) {
		return false
	}
	switch problem.Code {
	case "diagnostic.api.socketPeer", "diagnostic.api.socketUnreachable", "diagnostic.api.unreachable", "diagnostic.api.httpCredentials":
		return true
	default:
		return false
	}
}

func (c Client) testProxyDelay(ctx context.Context, path, targetURL string, timeout time.Duration) (ProxyDelay, error) {
	result := ProxyDelay{URL: targetURL}
	// A delay GET changes core history. Use a fresh connection so the
	// transport cannot replay it after an error on a reused read connection.
	c.readSession = nil
	c.delayRequest = true
	// Allow the core's probe timer to produce its authoritative HTTP 504
	// before our bounded HTTP request expires. Preserve the caller's deadline.
	client := &http.Client{}
	if c.HTTP != nil {
		*client = *c.HTTP
	}
	client.Timeout = timeout + 2*time.Second
	c.HTTP = client
	query := url.Values{"url": {targetURL}, "timeout": {strconv.FormatInt(timeout.Milliseconds(), 10)}}
	raw, err := c.request(ctx, http.MethodGet, path+"?"+query.Encode(), nil)
	result.Time = time.Now()
	if err != nil {
		var status *apiHTTPError
		if errors.As(err, &status) {
			switch status.status {
			case http.StatusGatewayTimeout:
				result.State = "timeout"
				return result, nil
			case http.StatusServiceUnavailable:
				result.State = "failed"
				return result, nil
			}
		}
		return result, err
	}
	var response struct {
		Delay int `json:"delay"`
	}
	if json.Unmarshal(raw, &response) != nil || response.Delay <= 0 || response.Delay > 65535 {
		return result, diag.New("diagnostic.api.delayResponse", "invalid Mihomo proxy delay response")
	}
	result.State, result.Delay = "success", response.Delay
	return result, nil
}
