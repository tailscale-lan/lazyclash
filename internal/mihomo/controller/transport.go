package controller

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

const controllerTimeout = 5 * time.Second
const unixControllerURL = "http://mihomo"

var errControllerPeer = errors.New("unexpected Mihomo control socket peer")

// ReadSession gives one operation a private pool for Unix GET requests.
// The caller closes it after all response bodies have been consumed. Mutations
// and WebSocket subscriptions keep their own independently verified connections.
func (c Client) ReadSession() (Client, func()) {
	if c.UnixSocket == "" {
		return c, func() {}
	}
	c.readSession = c.unixHTTP(false)
	return c, c.readSession.CloseIdleConnections
}

func (c Client) newHTTPClient(stream bool) *http.Client {
	client := &http.Client{}
	if c.HTTP != nil {
		*client = *c.HTTP
	}
	// The session context owns the lifetime of an idle WebSocket.
	if stream {
		client.Timeout = 0
	} else if client.Timeout <= 0 {
		client.Timeout = controllerTimeout
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client
}

func (c Client) unixHTTP(stream bool) *http.Client {
	client := c.newHTTPClient(stream)
	client.Transport = &http.Transport{DialContext: c.dialUnixController}
	client.Jar = nil
	return client
}

func (c Client) controllerHTTP(stream bool) (string, *http.Client, error) {
	if c.UnixSocket != "" {
		// The virtual host is for HTTP framing. The socket path is the only
		// destination and is never passed to HTTP or a proxy.
		return unixControllerURL, c.unixHTTP(stream), nil
	}

	base, err := url.Parse(c.BaseURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.User != nil || base.RawQuery != "" || base.Fragment != "" || (base.Path != "" && base.Path != "/") {
		return "", nil, diag.New("diagnostic.api.controllerURL", "invalid local controller URL")
	}
	base.Host, err = mihomo.ControllerTarget(base.Host)
	if err != nil {
		return "", nil, err
	}
	client := c.newHTTPClient(stream)
	if client.Transport == nil {
		client.Transport = http.DefaultTransport
	}
	if transport, ok := client.Transport.(*http.Transport); ok {
		transport = transport.Clone()
		transport.Proxy = nil
		if stream {
			transport.DialContext = (&net.Dialer{Timeout: controllerTimeout, KeepAlive: 30 * time.Second}).DialContext
			transport.TLSHandshakeTimeout = controllerTimeout
			transport.ResponseHeaderTimeout = controllerTimeout
		}
		client.Transport = transport
	}
	return strings.TrimRight(base.String(), "/"), client, nil
}

func (c Client) dialUnixController(ctx context.Context, _, _ string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, controllerTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", c.UnixSocket)
	if err != nil {
		return nil, err
	}
	if c.VerifyUnixPeer != nil {
		if err := c.VerifyUnixPeer(ctx, conn.(*net.UnixConn)); err != nil {
			_ = conn.Close()
			return nil, errControllerPeer
		}
	}
	return conn, nil
}

func (c Client) authorize(header http.Header) {
	if c.UnixSocket == "" {
		header.Set("Authorization", "Bearer "+c.Secret)
	}
}

func (c Client) controllerError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, errControllerPeer) {
		return diag.New("diagnostic.api.socketPeer", "the Mihomo control socket is not served by the managed process")
	}
	if timeout := c.proxyDelayTimeout(err); timeout != nil {
		return timeout
	}
	if c.delayRequest && controllerResponseInterrupted(err) {
		return diag.New("diagnostic.api.readResponse", "cannot read Mihomo API response")
	}
	if c.UnixSocket != "" {
		return diag.New("diagnostic.api.socketUnreachable", "cannot reach local Mihomo API; check the service and control socket")
	}
	return diag.New("diagnostic.api.unreachable", "cannot reach local Mihomo API; check the service and controller port")
}

func controllerResponseInterrupted(err error) bool {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	// A dial failure can affect an entire run. A reset or broken pipe after
	// connection establishment only establishes that this request was lost.
	var op *net.OpError
	if !errors.As(err, &op) || op.Op != "read" && op.Op != "write" {
		return false
	}
	return errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNABORTED) || errors.Is(err, syscall.EPIPE)
}

func (c Client) proxyDelayTimeout(err error) error {
	if !c.delayRequest {
		return nil
	}
	var timeout net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout()) {
		return diag.New("diagnostic.api.requestTimeout", "Mihomo controller request timed out")
	}
	return nil
}

func (c Client) withDefaultTimeout(limit time.Duration) Client {
	if c.HTTP == nil {
		c.HTTP = &http.Client{Timeout: limit}
	} else if c.HTTP.Timeout <= 0 {
		client := *c.HTTP
		client.Timeout = limit
		c.HTTP = &client
	}
	return c
}
