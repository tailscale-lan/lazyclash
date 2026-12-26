package app

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// One GIO client and resolver live across all proxy changes. A KDE fixture can
// supply an equivalent KIO application using the same line-oriented protocol.
const gioTrafficClient = `
import sys
from urllib.parse import urlsplit
from gi.repository import Gio, GLib
client = Gio.SocketClient.new()
client.set_timeout(12)
client.set_proxy_resolver(Gio.ProxyResolver.get_default())
print("ready", flush=True)
for line in sys.stdin:
    ctx = GLib.MainContext.default()
    while ctx.pending():
        ctx.iteration(False)
    url = urlsplit(line.strip())
    conn = client.connect_to_uri(line.strip(), url.port, None)
    try:
        request = f"GET {url.path} HTTP/1.0\r\nHost: {url.netloc}\r\nConnection: close\r\n\r\n"
        conn.get_output_stream().write_all(request.encode("ascii"), None)
        body = bytearray()
        while data := conn.get_input_stream().read_bytes(4096, None).get_data():
            body.extend(data)
        print(body.partition(b"\r\n\r\n")[2].decode("ascii"), flush=True)
    finally:
        conn.close(None)
`

func TestLiveDesktopProxyTraffic(t *testing.T) {
	if runtime.GOOS != "linux" || os.Getenv("LAZYCLASH_TEST_DESKTOP_TRAFFIC") != "1" {
		t.Skip("requires a disposable local Linux desktop login")
	}
	binary := os.Getenv("LAZYCLASH_TEST_MIHOMO")
	if !filepath.IsAbs(binary) {
		t.Fatal("requires LAZYCLASH_TEST_MIHOMO pointing to an absolute executable path")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	ip := desktopTrafficAddress(t)
	route, err := exec.CommandContext(ctx, "ip", "-4", "route", "get", ip).Output()
	if err != nil || !strings.Contains(string(route), " dev lo ") {
		t.Fatalf("target must route over the guest loopback device: %s %v", route, err)
	}
	t.Log(strings.TrimSpace(string(route)))
	origin, err := net.Listen("tcp4", net.JoinHostPort(ip, "0"))
	testutil.NoError(t, err)
	type heldRequest struct {
		path    string
		release chan struct{}
	}
	pending := make(chan heldRequest)
	prefix := "/" + randomID() + "/"
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Connection", "close")
		if !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		req := heldRequest{r.URL.Path, make(chan struct{})}
		select {
		case pending <- req:
		case <-r.Context().Done():
			return
		}
		select {
		case <-req.release:
			io.WriteString(w, r.URL.Path)
		case <-r.Context().Done():
		}
	})}
	go server.Serve(origin)
	defer server.Close()
	client := exec.CommandContext(ctx, "/usr/bin/python3", "-I", "-c", gioTrafficClient)
	if helper := os.Getenv("LAZYCLASH_TEST_DESKTOP_CLIENT"); helper != "" {
		if !filepath.IsAbs(helper) {
			t.Fatal("desktop client must be an absolute path")
		}
		client = exec.CommandContext(ctx, helper)
	}
	input, err := client.StdinPipe()
	testutil.NoError(t, err)
	// The harness owns its GUI subprocesses and uses EOF to close them.
	client.Cancel = input.Close
	client.WaitDelay = 8 * time.Second
	client.Stderr = os.Stderr
	out, err := client.StdoutPipe()
	testutil.NoError(t, err)
	testutil.NoError(t, client.Start())
	defer func() { cancel(); client.Wait() }()
	replies := make(chan string, 1)
	go func() {
		defer close(replies)
		lines := bufio.NewScanner(out)
		for lines.Scan() {
			select {
			case replies <- lines.Text():
			case <-ctx.Done():
				return
			}
		}
	}()
	if <-replies != "ready" {
		t.Fatal("persistent desktop client did not start")
	}
	t.Logf("desktop client %s PID %d, guest origin %s", filepath.Base(client.Path), client.Process.Pid, origin.Addr())
	runLiveDesktopSystemProxy(t, binary, func(a *App, port int) {
		t.Helper()
		limit := time.Now().Add(6 * time.Second)
		for attempt := 0; ; attempt++ {
			path := prefix + randomID()
			if _, err := fmt.Fprintln(input, "http://"+origin.Addr().String()+path); err != nil {
				t.Fatal(err)
			}
			var request heldRequest
			select {
			case request = <-pending:
			case response, open := <-replies:
				if !open {
					t.Fatal("desktop client stdout closed before reaching the origin")
				}
				if response != "request-failed" {
					t.Fatalf("unexpected response before reaching the origin (%d bytes)", len(response))
				}
				if time.Now().After(limit) {
					t.Fatalf("desktop client still failed before reaching the origin after %d retries", attempt)
				}
				if attempt == 0 {
					t.Log("first request failed before reaching the origin, retrying with a fresh URL")
				}
				time.Sleep(100 * time.Millisecond)
				continue
			case <-time.After(time.Until(limit)):
				t.Fatalf("desktop client did not reach the guest origin after %d retries", attempt)
			}
			observed := func() string {
				defer close(request.release)
				if request.path != path {
					t.Fatal("unexpected request path at guest origin")
				}
				return desktopConnectionPort(t, ctx, a, origin.Addr().(*net.TCPAddr), port)
			}()
			if <-replies != path {
				t.Fatal("client did not receive the fresh origin response")
			}
			if observed == strconv.Itoa(port) {
				t.Logf("guest origin %s, /connections observed mixed inbound %s (0 = direct), retries=%d", origin.Addr(), observed, attempt)
				return
			}
			if time.Now().After(limit) {
				t.Fatalf("held request on mixed inbound %s, want %d", observed, port)
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
}

func desktopTrafficAddress(t *testing.T) string {
	t.Helper()
	addresses, err := net.InterfaceAddrs()
	testutil.NoError(t, err)
	for _, address := range addresses {
		if ip, ok := address.(*net.IPNet); ok && ip.IP.To4() != nil && ip.IP.IsGlobalUnicast() {
			return ip.IP.String()
		}
	}
	t.Fatal("guest needs an IPv4 interface address")
	return ""
}

func desktopConnectionPort(t *testing.T, ctx context.Context, a *App, target *net.TCPAddr, expected int) string {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://mihomo/connections", nil)
	testutil.NoError(t, err)
	transport := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", a.controlSocket())
		},
	}
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	testutil.NoError(t, err)
	defer resp.Body.Close()
	var frame struct{ Connections json.RawMessage }
	var connections []struct {
		Metadata struct {
			Type, Host, DestinationIP, SourceIP      string
			DestinationPort, SourcePort, InboundPort json.Number
		}
	}
	// The controller returns null for an empty connection list.
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&frame) != nil || json.Unmarshal(frame.Connections, &connections) != nil {
		t.Fatal("Mihomo /connections did not return a connection list")
	}
	for _, row := range connections {
		m := row.Metadata
		if m.DestinationPort.String() != strconv.Itoa(target.Port) || (m.DestinationIP != target.IP.String() && m.Host != target.IP.String()) {
			continue
		}
		if m.InboundPort.String() != "" {
			if m.InboundPort.String() == strconv.Itoa(expected) {
				t.Logf("Mihomo /connections type=%s src=%s:%s dst=%s inboundPort=%s", m.Type, m.SourceIP, m.SourcePort, target, m.InboundPort)
			}
			return m.InboundPort.String()
		}
		if expected == 0 {
			return "proxied"
		}
		// Older Mihomo versions omit inboundPort. Correlate the live API source
		// tuple with the established socket of this exact core's service PID.
		status, err := a.Snapshot(ctx)
		testutil.NoError(t, err)
		sockets, err := exec.CommandContext(ctx, "ss", "-tnHp", "state", "established", "sport", "=", ":"+strconv.Itoa(expected), "and", "dport", "=", ":"+m.SourcePort.String()).Output()
		testutil.NoError(t, err)
		if strings.Contains(string(sockets), net.JoinHostPort(m.SourceIP, m.SourcePort.String())) && strings.Contains(string(sockets), fmt.Sprintf("pid=%d,", status.Service.PID)) {
			t.Logf("Mihomo /connections type=%s src=%s:%s dst=%s, ss mixed port=%d core PID=%d", m.Type, m.SourceIP, m.SourcePort, target, expected, status.Service.PID)
			return strconv.Itoa(expected)
		}
		return "unmatched"
	}
	return "0"
}
