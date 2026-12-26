package app

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/testutil"
	"os"
	"path/filepath"
	"testing"
)

func TestGeoCandidateIsolatesAbsoluteAssetsAndIgnoresUnusedDanglingLinks(t *testing.T) {
	a, _ := installedApp(t)
	m, _, err := a.load()
	testutil.NoError(t, err)
	bin, _, live := a.paths()
	const original = "user's test fixture"
	filename := filepath.Join(live, "key.pem")
	write(t, filename, []byte(original))
	for name, target := range map[string]string{"b-alias": filename, "a-chain": "b-alias", "unused": "old-file"} {
		testutil.NoError(t, os.Symlink(target, filepath.Join(live, name)))
	}
	cfg := []byte(fmt.Sprintf("proxies: [{type: ssh, private-key: %q}]\nrules: ['MATCH,DIRECT']\n", filepath.Join(live, "a-chain")))
	a.Validate = func(_ context.Context, _, config, data string) error {
		raw := read(t, config)
		if !bytes.Contains(raw, []byte("private-key: a-chain")) {
			t.Fatal("absolute path not rebased in candidate")
		}
		assertMissing(t, filepath.Join(data, "unused"))
		if string(read(t, filepath.Join(data, "a-chain"))) != original {
			t.Fatal("wrong staged key")
		}
		return os.WriteFile(filepath.Join(data, "a-chain"), []byte("independent copy"), 0600)
	}
	c, err := a.prepareGeoCandidate(t.Context(), bin, m, cfg)
	testutil.NoError(t, err)
	defer c.Close()
	if string(read(t, filename)) != original {
		t.Fatal("wrote back through the absolute link")
	}
	if target, err := os.Readlink(filepath.Join(live, "unused")); err != nil || target != "old-file" {
		t.Fatal("changed runtime dangling link", err)
	}
}

func TestRealGeoCandidateRebasesSSHKeyForEachValidation(t *testing.T) {
	bin := os.Getenv("LAZYCLASH_TEST_MIHOMO")
	if bin == "" {
		t.Skip("set LAZYCLASH_TEST_MIHOMO to run a real candidate validation")
	}
	a, _ := installedApp(t)
	if os.Geteuid() == 0 {
		t.Skip("this standalone probe uses the ordinary user scope")
	}
	m, _, err := a.load()
	testutil.NoError(t, err)
	_, _, live := a.paths()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	testutil.NoError(t, err)
	pk, err := x509.MarshalPKCS8PrivateKey(key)
	testutil.NoError(t, err)
	name := filepath.Join(live, "ssh.pem")
	write(t, name, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pk}))
	cfg := []byte(fmt.Sprintf("proxies: [{name: fixture, type: ssh, server: 127.0.0.1, port: 9999, username: test, private-key: %q}]\nrules: ['MATCH,DIRECT']\n", name))
	a.Validate = mihomo.Validate
	c, err := a.prepareGeoCandidate(t.Context(), bin, m, cfg)
	testutil.NoError(t, err)
	defer c.Close()
	testutil.NoError(t, a.validateGeoCandidateConfig(t.Context(), bin, []byte("rules: ['MATCH,DIRECT']\n"), c))
	testutil.NoError(t, a.validateGeoCandidateConfig(t.Context(), bin, cfg, c))
	// A shell allowlist must not permit reading the original runtime from -t.
	t.Setenv("SKIP_SAFE_PATH_CHECK", "true")
	t.Setenv("SAFE_PATHS", live)
	originConfig := filepath.Join(t.TempDir(), "absolute.yaml")
	write(t, originConfig, cfg)
	if err := mihomo.Validate(t.Context(), bin, originConfig, c.Data); err == nil {
		t.Fatal("probe inherited permission to read runtime directly")
	}
	if !bytes.Contains(cfg, []byte(name)) {
		t.Fatal("mutated deployment YAML")
	}
}
