package mihomo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestEffectiveOwnsListenersAndPreservesRouting(t *testing.T) {
	raw := []byte(`proxies:
  - name: private-node
    type: socks5
    server: example.org
    port: 1080
proxy-groups:
  - name: PROXY
    type: select
    proxies: [private-node, DIRECT]
rules: ["MATCH,PROXY"]
external-controller: 0.0.0.0:9999
secret: subscription-secret
mixed-port: 9998
allow-lan: true
ss-config: ss://private-token
listeners: [{name: extra, type: http, port: 8080}]
tunnels: [{network: tcp, address: 0.0.0.0:2000, target: example.org:80}]
tun: {enable: false, auto-route: true}
profile: {store-selected: false, store-fake-ip: true}
dns:
  enable: true
  listen: 0.0.0.0:53
  nameserver: [https://resolver.example/dns-query]
  proxy-server-nameserver: [tls://node-resolver.example]
  nameserver-policy: {"+.internal": 192.0.2.53}
iptables: {enable: true}
`)
	out, err := EffectiveListeners(buildOptions(string(raw)))
	testutil.NoError(t, err)
	var cfg map[string]any
	if err = yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg["external-controller"] != "127.0.0.1:19090" || cfg["secret"] != "managed-secret" || cfg["mixed-port"] != 17890 || cfg["allow-lan"] != false {
		t.Fatal("managed listener fields lost")
	}
	if !strings.Contains(string(out), "private-node") || !strings.Contains(string(out), "MATCH,PROXY") {
		t.Fatal("routing definitions lost")
	}
	for _, key := range []string{"port", "socks-port", "redir-port", "tproxy-port"} {
		if cfg[key] != 0 {
			t.Fatalf("%s remains enabled", key)
		}
	}
	for _, key := range []string{"tun", "iptables", "ntp", "tuic-server"} {
		if cfg[key].(map[string]any)["enable"] != false {
			t.Fatalf("%s remains enabled", key)
		}
	}
	dns := cfg["dns"].(map[string]any)
	if dns["listen"] != "" || dns["enable"] != true || dns["nameserver"].([]any)[0] != "https://resolver.example/dns-query" || dns["proxy-server-nameserver"].([]any)[0] != "tls://node-resolver.example" || dns["nameserver-policy"].(map[string]any)["+.internal"] != "192.0.2.53" {
		t.Fatal("DNS resolver policy lost or DNS listener remains enabled")
	}
	for _, key := range []string{"listeners", "tunnels"} {
		if len(cfg[key].([]any)) != 0 {
			t.Fatalf("%s remains enabled", key)
		}
	}
	if cfg["ss-config"] != "" {
		t.Fatal("SS inbound remains enabled")
	}
	profile := cfg["profile"].(map[string]any)
	if profile["store-selected"] != false || profile["store-fake-ip"] != true {
		t.Fatal("effective configuration changed the profile cache settings")
	}
}

func TestEffectiveDNSDefaultsAndDisabledResolver(t *testing.T) {
	for _, raw := range []string{
		"rules: [\"MATCH,DIRECT\"]\n",
		"dns: {enable: false, listen: '0.0.0.0:53', nameserver: [192.0.2.53]}\n",
	} {
		out, err := EffectiveListeners(buildOptions(raw))
		testutil.NoError(t, err)
		var cfg map[string]any
		testutil.NoError(t, yaml.Unmarshal(out, &cfg))
		dns := cfg["dns"].(map[string]any)
		if dns["enable"] != false || dns["listen"] != "" {
			t.Fatal("DNS default or disabled state changed")
		}
		if strings.Contains(raw, "nameserver") && dns["nameserver"].([]any)[0] != "192.0.2.53" {
			t.Fatal("disabled resolver policy lost")
		}
	}
}

func TestEffectiveRejectsIndependentTUNListener(t *testing.T) {
	_, err := EffectiveListeners(buildOptions("listeners: [{name: network, type: tun}]\n"))
	if err == nil || !strings.Contains(err.Error(), "TUN listener") {
		t.Fatalf("expected unsupported TUN listener diagnostic: %v", err)
	}
}

func TestConfigModePreservesOtherSettings(t *testing.T) {
	raw, err := EffectiveListeners(buildOptions("rules: [\"DOMAIN,example.invalid,REJECT\"]"))
	testutil.NoError(t, err)
	for _, mode := range []string{"rule", "global", "direct"} {
		next, err := WithMode(raw, mode)
		testutil.NoError(t, err)
		actual, err := ConfigMode(next)
		if err != nil || actual != mode || !strings.Contains(string(next), "DOMAIN,example.invalid,REJECT") || strings.Contains(string(next), "store-selected:") {
			t.Fatalf("mode mutation changed unrelated settings: %s %v", next, err)
		}
	}
	if _, err := WithMode(raw, "invalid"); err == nil {
		t.Fatal("invalid mode accepted")
	}
	if applied, err := ReadAppliedConfig(raw, "", GeneralSettings{}); err != nil || applied.TUN {
		t.Fatalf("generated TUN state is invalid: %v %v", applied.TUN, err)
	}
}

func TestDefaultRoutesDirectlyInRuleModeWithoutProxies(t *testing.T) {
	out, err := Build(buildOptions(DefaultProfile))
	testutil.NoError(t, err)
	var cfg struct {
		Mode    string           `yaml:"mode"`
		Rules   []string         `yaml:"rules"`
		Proxies []map[string]any `yaml:"proxies"`
		Groups  []map[string]any `yaml:"proxy-groups"`
	}
	if err = yaml.Unmarshal(out, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Mode != "rule" || len(cfg.Rules) != 0 || len(cfg.Groups) != 0 || len(cfg.Proxies) != 0 {
		t.Fatalf("invalid default: %+v", cfg)
	}
}

func TestEffectiveRejectsInvalidInputWithoutEchoingSecrets(t *testing.T) {
	for _, raw := range []string{"", "# comment", "[]", "private-token: [", "a: 1\na: 2", "a: 1\n---\nb: 2", "null", "dns: private-token", "dns: [private-token]"} {
		_, err := EffectiveListeners(buildOptions(raw))
		if err == nil {
			t.Fatalf("accepted %q", raw)
		}
		if strings.Contains(err.Error(), "private-token") {
			t.Fatal("parser error leaked input")
		}
	}
}

func script(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "engine")
	testutil.NoError(t, os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o700))
	return p
}

func TestBinaryAndValidationWithholdOutput(t *testing.T) {
	if version, err := BinaryVersion(t.Context(), script(t, "echo 'Mihomo Meta v1.19.33 linux arm64'\n")); err != nil || version != "v1.19.33" {
		t.Fatalf("version=%q err=%v", version, err)
	}
	bad := script(t, "echo 'secret-private-token' >&2\nexit 1\n")
	if _, err := BinaryVersion(t.Context(), bad); err == nil || strings.Contains(err.Error(), "secret-private-token") {
		t.Fatalf("unsafe version error: %v", err)
	}
	if err := Validate(t.Context(), bad, "config", "data"); err == nil || strings.Contains(err.Error(), "secret-private-token") {
		t.Fatalf("unsafe validation error: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Validate(ctx, bad, "config", "data"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
	// exec replaces the shell so CommandContext can terminate the actual process.
	ctx, cancel = context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	if _, err := BinaryVersion(ctx, script(t, "exec sleep 10\n")); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline lost: %v", err)
	}
}

func TestEngineValidationErrorReportsOnlyTheCategoryAndEntry(t *testing.T) {
	const private = "https://private.example.invalid/config?token=private-token"
	for _, tc := range []struct {
		line  string
		code  string
		entry int
	}{
		{`level=error msg="proxy 2: unsupport proxy type: ` + private, "validationProxy", 3},
		{`level=error msg="rules[0] [INVALID,` + private + `,DIRECT] error: unsupported rule type"`, "validationRule", 1},
		{`level=error msg="rules[0] ` + private + ` error: load GeoSite data error: invalid protobuf"`, "validationGeoSite", 0},
		{`level=fatal msg="can't download MMDB from ` + private, "validationGeoIP", 0},
		{`level=info msg="proxy 3: ` + private + "\"\n" + `level=error msg="unrecognized ` + private, "validation", 0},
	} {
		err := engineValidationError(tc.line)
		var d *diag.Error
		if !errors.As(err, &d) || d.Code != "diagnostic.config."+tc.code || strings.Contains(err.Error(), "private") {
			t.Fatalf("unexpected diagnostic for %s: %v", tc.code, err)
		}
		if tc.entry == 0 && len(d.Args) != 0 || tc.entry > 0 && (len(d.Args) != 1 || d.Args[0] != tc.entry) {
			t.Errorf("%s has unexpected message arguments: %v", tc.code, d.Args)
		}
	}
}
