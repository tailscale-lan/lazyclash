package controller

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func serveUnixController(t testing.TB, handler http.HandlerFunc) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "lc-controller-") // Keep the pathname short on macOS as well as Linux.
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "control.sock")
	listener, err := net.Listen("unix", path)
	testutil.NoError(t, err)
	server := &http.Server{Handler: handler}
	t.Cleanup(func() { _ = server.Close() })
	go func() { _ = server.Serve(listener) }()
	return path
}

func TestUnixReadSessionReusesOnePeerAndClosesIt(t *testing.T) {
	path := serveUnixController(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"version":"v1.19.33"}`)
		} else {
			w.WriteHeader(http.StatusNoContent)
		}
	})
	verified := make(chan *net.UnixConn, 6)
	client := Client{UnixSocket: path, VerifyUnixPeer: func(_ context.Context, conn *net.UnixConn) error {
		verified <- conn
		return nil
	}}
	for range 2 {
		reads, closeReads := client.ReadSession()
		testutil.NoError(t, reads.Ping(t.Context()))
		var readPeer *net.UnixConn
		select {
		case readPeer = <-verified:
		default:
			t.Fatal("GET used an unverified connection")
		}
		if _, err := reads.request(t.Context(), http.MethodPatch, "/configs", []byte(`{"mode":"rule"}`)); err != nil {
			t.Fatal(err)
		}
		select {
		case <-verified: // The mutation dialed a separate, verified connection.
		default:
			t.Fatal("PATCH reused the read session")
		}
		testutil.NoError(t, reads.Ping(t.Context()))
		if len(verified) != 0 {
			t.Fatal("second GET opened a new connection")
		}
		closeReads()
		if err := readPeer.SetDeadline(time.Now()); !errors.Is(err, net.ErrClosed) {
			t.Fatalf("session left a connection open: %v", err)
		}
	}
}

func TestUnixReadSessionRechecksPeerAfterDisconnect(t *testing.T) {
	var calls atomic.Int32
	path := serveUnixController(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Connection", "close")
		_, _ = io.WriteString(w, `{"version":"v1.19.33"}`)
	})
	var verified atomic.Int32
	client := Client{UnixSocket: path, VerifyUnixPeer: func(context.Context, *net.UnixConn) error {
		if verified.Add(1) == 1 {
			return nil
		}
		return errors.New("peer changed")
	}}
	reads, closeReads := client.ReadSession()
	defer closeReads()
	testutil.NoError(t, reads.Ping(t.Context()))
	var d *diag.Error
	if err := reads.Ping(t.Context()); !errors.As(err, &d) || d.Code != "diagnostic.api.socketPeer" {
		t.Fatalf("replacement peer accepted: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("replacement peer received a request: calls=%d", calls.Load())
	}
}

func TestProxyDelayBypassesUnixReadSession(t *testing.T) {
	path := serveUnixController(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/version":
			_, _ = io.WriteString(w, `{"version":"v1.19.33"}`)
		case "/proxies/ordinary/delay", "/providers/proxies/source/provider-node/healthcheck":
			w.WriteHeader(http.StatusGatewayTimeout)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	var verified atomic.Int32
	client := Client{UnixSocket: path, VerifyUnixPeer: func(context.Context, *net.UnixConn) error {
		verified.Add(1)
		return nil
	}}
	reads, closeReads := client.ReadSession()
	defer closeReads()
	testutil.NoError(t, reads.Ping(t.Context()))

	top, err := reads.TestProxyDelay(t.Context(), "ordinary", DefaultProxyDelayURL, ProxyDelayTimeout)
	if err != nil || top.State != "timeout" || verified.Load() != 2 {
		t.Fatalf("top-level delay used the read session: %+v calls=%d err=%v", top, verified.Load(), err)
	}
	provider, err := reads.TestProviderProxyDelay(t.Context(), "source", "provider-node", DefaultProxyDelayURL, ProxyDelayTimeout)
	if err != nil || provider.State != "timeout" || verified.Load() != 3 {
		t.Fatalf("provider delay used the read session: %+v calls=%d err=%v", provider, verified.Load(), err)
	}
	if err := reads.Ping(t.Context()); err != nil || verified.Load() != 3 {
		t.Fatalf("delay disturbed the read session: calls=%d err=%v", verified.Load(), err)
	}
}

func TestProxyDelayLosingOneResponseDoesNotMakeControllerUnavailable(t *testing.T) {
	path := serveUnixController(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/proxies/disconnected/delay":
			conn, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = conn.Close()
		case "/proxies/healthy/delay":
			_, _ = io.WriteString(w, `{"delay":35}`)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	client := Client{UnixSocket: path}
	if result, err := client.TestProxyDelay(t.Context(), "disconnected", DefaultProxyDelayURL, ProxyDelayTimeout); err == nil || ProxyDelayControllerUnavailable(err) || result.State != "" {
		t.Fatalf("one response loss was classified as a controller outage: %+v %v", result, err)
	}
	if result, err := client.TestProxyDelay(t.Context(), "healthy", DefaultProxyDelayURL, ProxyDelayTimeout); err != nil || result.Delay != 35 {
		t.Fatalf("controller stopped responding after one result was lost: %+v %v", result, err)
	}
	client.UnixSocket = filepath.Join(filepath.Dir(path), "missing.sock")
	if _, err := client.TestProxyDelay(t.Context(), "healthy", DefaultProxyDelayURL, ProxyDelayTimeout); !ProxyDelayControllerUnavailable(err) {
		t.Fatalf("lost controller socket was not classified as unavailable: %v", err)
	}
}

func TestProxyDelayResetOfOneTCPResponseDoesNotMakeControllerUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/proxies/disconnected/delay":
			conn, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			if err := conn.(*net.TCPConn).SetLinger(0); err != nil {
				t.Error(err)
			}
		case "/proxies/healthy/delay":
			_, _ = io.WriteString(w, `{"delay":35}`)
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	defer transport.CloseIdleConnections()
	client := Client{BaseURL: server.URL, HTTP: &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			response, err := transport.RoundTrip(req)
			if req.URL.Path == "/proxies/disconnected/delay" && !errors.Is(err, syscall.ECONNRESET) {
				t.Errorf("server did not reset the established connection: %v", err)
			}
			return response, err
		}),
	}}
	if result, err := client.TestProxyDelay(t.Context(), "disconnected", DefaultProxyDelayURL, ProxyDelayTimeout); err == nil || ProxyDelayControllerUnavailable(err) || result.State != "" {
		t.Fatalf("one reset response was classified as a controller outage: %+v %v", result, err)
	}
	if result, err := client.TestProxyDelay(t.Context(), "healthy", DefaultProxyDelayURL, ProxyDelayTimeout); err != nil || result.Delay != 35 {
		t.Fatalf("controller stopped responding after one connection reset: %+v %v", result, err)
	}
}

func TestProxyDelayControllerKeepsDialAndReadWriteFailuresDistinct(t *testing.T) {
	for _, tt := range []struct {
		name, operation string
		cause           error
		delayRequest    bool
		code            string
		unavailable     bool
	}{
		{"read reset", "read", syscall.ECONNRESET, true, "diagnostic.api.readResponse", false},
		{"write refused by closed peer", "write", syscall.EPIPE, true, "diagnostic.api.readResponse", false},
		{"read aborted", "read", syscall.ECONNABORTED, true, "diagnostic.api.readResponse", false},
		{"dial reset", "dial", syscall.ECONNRESET, true, "diagnostic.api.unreachable", true},
		{"read timeout", "read", os.ErrDeadlineExceeded, true, "diagnostic.api.requestTimeout", false},
		{"ordinary controller call", "read", syscall.ECONNRESET, false, "diagnostic.api.unreachable", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := Client{delayRequest: tt.delayRequest}
			err := client.controllerError(t.Context(), &url.Error{Op: "Get", Err: &net.OpError{Op: tt.operation, Net: "tcp", Err: tt.cause}})
			var problem *diag.Error
			if !errors.As(err, &problem) || problem.Code != tt.code || ProxyDelayControllerUnavailable(err) != tt.unavailable {
				t.Fatalf("unexpected error for %s: %v", tt.operation, err)
			}
		})
	}
}

func BenchmarkUnixSnapshotReads(b *testing.B) {
	path := serveUnixController(b, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"version":"v1.19.33"}`)
	})
	base := Client{UnixSocket: path}
	for _, name := range []string{"separate", "session"} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				client, closeReads := base, func() {}
				if name == "session" {
					client, closeReads = base.ReadSession()
				}
				// Isolate the transport cost of four lightweight reads in a
				// single snapshot, including connecting and releasing its peer.
				for range 4 {
					if err := client.Ping(b.Context()); err != nil {
						b.Fatal(err)
					}
				}
				closeReads()
			}
		})
	}
}

func TestUnixControllerRESTAndWebSocket(t *testing.T) {
	finished := make(chan struct{})
	path := serveUnixController(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "mihomo" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected host or authorization on %s", r.URL.Path)
		}
		switch r.URL.Path {
		case "/version":
			_, _ = io.WriteString(w, `{"version":"v1.19.33"}`)
		case "/configs":
			if r.Method == http.MethodGet {
				_, _ = io.WriteString(w, `{"mode":"global","tun":{"enable":false}}`)
				return
			}
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Method != http.MethodPatch ||
				r.Header.Get("Content-Type") != "application/json" || body["mode"] != "global" {
				t.Errorf("expected a JSON settings change: %v %v", body, err)
			}
			w.WriteHeader(http.StatusNoContent)
		case "/traffic":
			defer close(finished)
			conn := acceptTestWebSocket(t, w, r)
			if conn == nil {
				return
			}
			defer conn.CloseNow()
			if err := conn.Write(t.Context(), websocket.MessageText, []byte(`{"up":12,"down":23,"upTotal":34,"downTotal":45}`)); err != nil {
				t.Errorf("write fixture frame: %v", err)
				return
			}
			_, _, _ = conn.Read(t.Context())
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	var peers atomic.Int64
	client := Client{
		BaseURL:    "http://unexpected.invalid",
		Secret:     "private-http-secret",
		UnixSocket: path,
		VerifyUnixPeer: func(_ context.Context, conn *net.UnixConn) error {
			if conn.RemoteAddr().String() != path {
				return errors.New("incorrect socket")
			}
			peers.Add(1)
			return nil
		},
	}
	if version, err := client.Version(t.Context()); err != nil || version != "v1.19.33" {
		t.Fatalf("version=%q error=%v", version, err)
	}
	if _, err := client.SetMode(t.Context(), "global"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	var traffic Traffic
	err := client.StreamTraffic(ctx, func(sample Traffic) {
		traffic = sample
		cancel()
	})
	if !errors.Is(err, context.Canceled) || traffic.Up != 12 || traffic.Down != 23 || peers.Load() != 4 {
		t.Fatalf("traffic=%+v verified connections=%d error=%v", traffic, peers.Load(), err)
	}
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("cancellation left the WebSocket open")
	}
}

func TestUnixControllerFailsClosed(t *testing.T) {
	var requests atomic.Int64
	var redirects atomic.Int64
	tcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirects.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer tcp.Close()
	path := serveUnixController(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Redirect(w, r, tcp.URL, http.StatusFound)
	})
	client := Client{BaseURL: tcp.URL, UnixSocket: path}
	if err := client.Ping(t.Context()); err == nil {
		t.Fatal("accepted a redirect")
	}
	client.VerifyUnixPeer = func(context.Context, *net.UnixConn) error { return errors.New("private-peer-detail") }
	for _, call := range []func() error{
		func() error { return client.Ping(t.Context()) },
		func() error { return client.StreamTraffic(t.Context(), func(Traffic) {}) },
	} {
		var d *diag.Error
		err := call()
		if !errors.As(err, &d) || d.Code != "diagnostic.api.socketPeer" || strings.Contains(err.Error(), "private-peer-detail") {
			t.Fatalf("unexpected peer error: %v", err)
		}
	}
	client.UnixSocket = filepath.Join(filepath.Dir(path), "missing.sock")
	if err := client.Ping(t.Context()); err == nil || strings.Contains(err.Error(), client.UnixSocket) {
		t.Fatalf("unexpected missing socket error: %v", err)
	}
	if requests.Load() != 1 || redirects.Load() != 0 {
		t.Fatalf("socket got %d requests, TCP got %d", requests.Load(), redirects.Load())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
