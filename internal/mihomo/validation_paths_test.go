package mihomo

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bytes"
	"reflect"
	"slices"
	"testing"
)

func TestValidationConfigOnlyRebasesRuntimeAssets(t *testing.T) {
	raw := []byte(`tls: {certificate: /runtime/cert.pem, private-key: /runtime/key.pem}
proxies:
- {type: ssh, name: /runtime/id, username: /runtime/id, private-key: /runtime/id}
- {type: wireguard, private-key: /runtime/id}
- type: ssh
  private-key: |
    -----BEGIN EXAMPLE-----
    sample
    -----END EXAMPLE-----
- {type: ssh, PRIVATE_KEY: /runtime/alias}
- {type: tailscale, state-dir: /runtime/state}
- {type: zerotier, planet: /runtime/planet, state-dir: /runtime-extra/state}
- {type: hysteria2, realm-opts: {certificate: /runtime/client.pem, token: /runtime/id}}
- {type: vless, xhttp-opts: {download-settings: {private-key: /runtime/key.pem}}}
proxy-providers:
  local:
    type: inline
    payload: [{type: socks5, private-key: /runtime/embedded.pem, password: /runtime/id}]
rule-providers: {local: {type: file, path: /runtime/rules.yaml}}
geox-url: {geosite: "https://example.test/runtime/site.dat"}
`)
	out, original, err := ValidationConfig(raw, "/runtime")
	testutil.NoError(t, err)
	// Parse both YAML values: the candidate can reformat YAML, but only
	// filesystem references under the actual -d root change interpretation.
	expected := raw
	for _, v := range [][2]string{{"PRIVATE_KEY: /runtime/alias", "PRIVATE_KEY: alias"}, {"certificate: /runtime/", "certificate: "}, {"private-key: /runtime/key.pem", "private-key: key.pem"}, {"type: ssh, name: /runtime/id, username: /runtime/id, private-key: /runtime/id", "type: ssh, name: /runtime/id, username: /runtime/id, private-key: id"}, {"state-dir: /runtime/", "state-dir: "}, {"planet: /runtime/", "planet: "}, {"private-key: /runtime/embedded.pem", "private-key: embedded.pem"}, {"path: /runtime/", "path: "}} {
		expected = bytes.ReplaceAll(expected, []byte(v[0]), []byte(v[1]))
	}
	want, err := decodeConfig(expected)
	testutil.NoError(t, err)
	got, err := decodeConfig(out)
	if err != nil || !reflect.DeepEqual(want, got) {
		t.Fatal("changed a non-path field or failed to map a native asset path", err)
	}
	same, rebased, err := ValidationConfig(out, "/runtime")
	if err != nil || !bytes.Equal(out, same) {
		t.Fatalf("reprocessing a candidate changed it: %v", err)
	}
	assets := []string{"/runtime/cert.pem", "/runtime/key.pem", "/runtime/id", "/runtime/alias",
		"/runtime/state", "/runtime-extra/state", "/runtime/planet", "/runtime/client.pem",
		"/runtime/key.pem", "/runtime/embedded.pem", "/runtime/rules.yaml"}
	if !slices.Equal(original, assets) || !slices.Equal(rebased, assets) {
		t.Fatalf("changed asset paths: %q -> %q", original, rebased)
	}
}

func TestValidationConfigAmbiguousAssetKeys(t *testing.T) {
	raw := []byte("proxies: [{type: ssh, PRIVATE_KEY: /other/a, private_key: /other/b}]")
	out, assets, err := ValidationConfig(raw, "/runtime")
	slices.Sort(assets)
	if err != nil || !bytes.Equal(out, raw) || !slices.Equal(assets, []string{"/other/a", "/other/b"}) {
		t.Fatalf("lost a possible native path: %q, %v", assets, err)
	}
}
