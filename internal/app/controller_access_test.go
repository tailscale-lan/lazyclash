package app

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"net"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func controllerCertificate(t *testing.T) (string, string) {
	t.Helper()
	server := httptest.NewTLSServer(nil)
	t.Cleanup(server.Close)
	cert := server.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	testutil.NoError(t, err)
	dir := t.TempDir()
	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	write(t, certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}))
	write(t, keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}))
	return certPath, keyPath
}

func TestCopySavedControllerAddressAndSecret(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	current, err := a.GetRuntimeSettings(ctx)
	testutil.NoError(t, err)
	for _, https := range []bool{false, true} {
		if value, err := a.GetControllerAddress(ctx, current, https); err == nil || value != "" {
			t.Fatal("disabled controller returned a client address")
		}
	}
	ports := availableSettings(t)
	next := current
	next.MixedPort = 0
	next.ControllerHost, next.ControllerPort = "0.0.0.0", ports.ControllerPort
	next.HTTPSAddress = net.JoinHostPort("127.0.0.1", strconv.Itoa(ports.MixedPort))
	next.CertificatePath, next.PrivateKeyPath = controllerCertificate(t)
	next.NewSecret = strings.Repeat("0123456789abcdef", 3)
	plan, err := a.PrepareRuntimeSettingsEdit(ctx, current, next)
	testutil.NoError(t, err)
	applyFixtureSettings(t, ctx, a, plan)
	saved, err := a.GetRuntimeSettings(ctx)
	testutil.NoError(t, err)
	_, generation, err := a.load()
	testutil.NoError(t, err)
	for https, want := range map[bool]string{false: "http://127.0.0.1:" + strconv.Itoa(next.ControllerPort), true: "https://" + next.HTTPSAddress} {
		address, err := a.GetControllerAddress(ctx, saved, https)
		if err != nil || address != want {
			t.Fatal("wrong saved controller address", err)
		}
	}
	if secret, err := a.GetControllerSecret(ctx, saved, generation); err != nil || secret != next.NewSecret {
		t.Fatal("could not explicitly copy the stored controller secret")
	}
	draft := saved
	draft.NewSecret = "unsaved-replacement"
	for _, stale := range []RuntimeSettings{current, draft} {
		if address, err := a.GetControllerAddress(ctx, stale, false); err == nil || address != "" {
			t.Fatal("superseded settings or a draft returned an address")
		}
		if secret, err := a.GetControllerSecret(ctx, stale, generation); err == nil || secret != "" || strings.Contains(err.Error(), next.NewSecret) || strings.Contains(err.Error(), draft.NewSecret) {
			t.Fatal("superseded settings or a draft exposed a credential")
		}
	}
	plan, err = a.PrepareRuntimeSettingsEdit(ctx, saved, draft)
	testutil.NoError(t, err)
	applyFixtureSettings(t, ctx, a, plan)
	if secret, err := a.GetControllerSecret(ctx, saved, generation); err == nil || secret != "" {
		t.Fatal("the old editor received a key rotated without changing any listener")
	}
}

func TestCopyControllerSecretRejectsReinstalledInstance(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	first, err := a.GetRuntimeSettings(ctx)
	testutil.NoError(t, err)
	installed, generation, err := a.load()
	testutil.NoError(t, err)
	raw, err := base64.RawURLEncoding.DecodeString(installed.Secret)
	if err != nil || len(installed.Secret) != 32 || len(raw) != 24 {
		t.Fatal("expected the installed controller secret to encode 24 bytes as 32 unpadded Base64URL characters")
	}
	unbound := first
	unbound.installationID = ""
	if secret, err := a.GetControllerSecret(ctx, unbound, generation); err == nil || secret != "" {
		t.Fatal("settings without a saved installation identity exposed a credential")
	}
	testutil.NoError(t, a.RemoveCore(ctx))
	testutil.NoError(t, installTestCore(ctx, a, ""))
	if secret, err := a.GetControllerSecret(ctx, first, generation); err == nil || secret != "" {
		t.Fatal("a stale editor received the new installation's secret")
	}
}
