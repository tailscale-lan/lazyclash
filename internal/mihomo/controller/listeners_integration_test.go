package controller

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestMihomoAdditionalListenerIntegration(t *testing.T) {
	bin := integrationBinary(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	home, err := os.MkdirTemp("/tmp", "lc-access-") // Unix socket paths are length-limited on both supported platforms.
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	certServer := httptest.NewTLSServer(http.NotFoundHandler())
	pair := certServer.TLS.Certificates[0]
	certServer.Close()
	key, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	testutil.NoError(t, err)
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: pair.Certificate[0]})
	if err = os.WriteFile(filepath.Join(home, "api.crt"), cert, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(home, "api.key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), 0600); err != nil {
		t.Fatal(err)
	}
	var reservations []net.Listener
	reserve := func() int {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		testutil.NoError(t, err)
		t.Cleanup(func() { _ = l.Close() })
		reservations = append(reservations, l)
		return l.Addr().(*net.TCPAddr).Port
	}
	controller := fmt.Sprintf("127.0.0.1:%d", reserve())
	opts := mihomo.ListenerOptions{HTTPPort: reserve(), SOCKSPort: reserve(), ControllerOptions: mihomo.ControllerOptions{
		HTTPSAddress: fmt.Sprintf("127.0.0.1:%d", reserve()), CertificatePath: "api.crt", PrivateKeyPath: "api.key",
		AllowedOrigins: "https://panel.example", DoHPath: "/dns-query",
	}}
	const secret = "synthetic-access-fixture"
	config, err := mihomo.Build(mihomo.BuildOptions{Base: []byte(mihomo.DefaultProfile), Controller: controller, Secret: secret, Listeners: opts})
	testutil.NoError(t, err)
	path := filepath.Join(home, "config.yaml")
	if err = os.WriteFile(path, config, 0600); err != nil {
		t.Fatal(err)
	}
	if err = mihomo.Validate(ctx, bin, path, home); err != nil {
		t.Fatal(err)
	}
	for _, l := range reservations {
		_ = l.Close()
	}
	httpClient := Client{BaseURL: "http://" + controller, Secret: secret}
	startIntegrationCore(t, ctx, bin, home, path, httpClient)
	if err := httpClient.ConfirmProxyPorts(ctx, map[string]int{"mixed-port": 0, "port": opts.HTTPPort, "socks-port": opts.SOCKSPort, "redir-port": 0, "tproxy-port": 0}); err != nil {
		t.Fatal("core listener status differs from applied configuration", err)
	}
	if bad := (Client{BaseURL: "http://" + controller, Secret: "old"}).Ping(ctx); bad == nil {
		t.Fatal("controller ignored the API credential")
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(cert)
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}
	defer transport.CloseIdleConnections()
	httpsClient := Client{BaseURL: "https://" + opts.HTTPSAddress, Secret: secret, HTTP: &http.Client{Transport: transport}}
	if err := httpsClient.Ping(ctx); err != nil {
		t.Fatal("TLS API did not accept the managed certificate and credential", err)
	}
	for _, port := range []int{opts.HTTPPort, opts.SOCKSPort} {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
		if err != nil {
			t.Fatal("proxy listener unavailable", err)
		}
		_ = conn.Close()
	}
	conn, err := net.DialTimeout("unix", filepath.Join(home, "control.sock"), time.Second)
	if err != nil {
		t.Fatal("Unix listener unavailable", err)
	}
	_ = conn.Close()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+controller+"/version", nil)
	req.Header.Set("Origin", "https://panel.example")
	req.Header.Set("Authorization", "Bearer "+secret)
	resp, err := http.DefaultClient.Do(req)
	testutil.NoError(t, err)
	defer resp.Body.Close()
	if resp.Header.Get("Access-Control-Allow-Origin") != "https://panel.example" {
		t.Fatal("CORS origin missing")
	}
}
