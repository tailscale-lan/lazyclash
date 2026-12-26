package mihomo

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"testing"
)

func TestTUNRequiresManagedAuthorizationAndUsesPrivateResources(t *testing.T) {
	raw, err := Build(buildOptions(DefaultProfile))
	testutil.NoError(t, err)
	first, err := ManagedTUN("lazyclash-first")
	testutil.NoError(t, err)
	second, _ := ManagedTUN("lazyclash-second")
	if first == second || len(first.Device) > 15 || first.Rule+10 >= 32766 {
		t.Fatalf("invalid resource allocation: %+v %+v", first, second)
	}
	enabled, err := WithTUN(raw, true, "lazyclash-first")
	testutil.NoError(t, err)
	cfg, err := decodeConfig(enabled)
	testutil.NoError(t, err)
	tun := cfg["tun"].(map[string]any)
	if tun["device"] != first.Device || tun["iproute2-table-index"] != nil || tun["iproute2-rule-index"] != nil || tun["stack"] != "gvisor" || tun["auto-route"] != false || tun["auto-redirect"] != false || tun["dns-mode"] != "disabled" {
		t.Fatalf("unexpected TUN policy: %#v", tun)
	}
	disabled, err := WithTUN(enabled, false, "lazyclash-first")
	testutil.NoError(t, err)
	if applied, err := ReadAppliedConfig(disabled, "", GeneralSettings{}); err != nil || applied.TUN {
		t.Fatalf("disable TUN: %v %v", applied.TUN, err)
	}
	if _, err := WithTUN(raw, true, "../../foreign"); err == nil {
		t.Fatal("invalid service identity accepted")
	}
}

func TestBuildPreservesExplicitTUNPolicyAcrossProfileBuild(t *testing.T) {
	raw, err := Build(BuildOptions{Base: []byte("tun: {enable: false, device: foreign}\nrules: [\"MATCH,DIRECT\"]\n"), Controller: "127.0.0.1:9097", Secret: "test-secret", MixedPort: 7897, Mode: "direct", TUN: true, ServiceName: "lazyclash-test"})
	testutil.NoError(t, err)
	if applied, err := ReadAppliedConfig(raw, "", GeneralSettings{}); err != nil || !applied.TUN {
		t.Fatalf("TUN lost during build: %v %v", applied.TUN, err)
	}
	if mode, err := ConfigMode(raw); err != nil || mode != "direct" {
		t.Fatalf("mode lost during build: %q %v", mode, err)
	}
}
