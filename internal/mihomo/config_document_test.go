package mihomo

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestEffectiveListenersMatchesBuildOnDeployedConfig(t *testing.T) {
	opts := buildOptions(`tun: {enable: true, device: foreign}
dns: {enable: false, nameserver-policy: {z: first, a: second}}
tls: {certificate: foreign, custom: preserved}
rules: ["MATCH,DIRECT"]
`)
	opts.Mode = "direct"
	opts.General = DefaultGeneralSettings()
	opts.General.LogLevel = "warning"
	opts.ProxyUsers = []string{"user:fixture"}
	opts.AccessRules = &AccessRules{LANAllowedIPs: "192.0.2.0/24"}
	opts.Listeners.CertificatePath, opts.Listeners.PrivateKeyPath = "server.pem", "server.key"
	opts.ServiceName = "lazyclash-test"
	for _, tun := range []bool{false, true} {
		opts.TUN = tun
		deployed, err := Build(opts)
		testutil.NoError(t, err)
		next := opts
		next.MixedPort++
		want, err := Build(next)
		testutil.NoError(t, err)
		next.Base, next.Mode, next.General = deployed, "", GeneralSettings{}
		got, err := EffectiveListeners(next)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("listener update differs from a fresh build with TUN=%v: %v", tun, err)
		}
		if applied, err := ReadAppliedConfig(got, "", GeneralSettings{}); err != nil || applied.TUN != tun {
			t.Fatalf("listener update ignored TUN authorization: %v, %v", applied.TUN, err)
		}
	}
}

func TestBuildAndEffectiveListenersRejectIndependentTUN(t *testing.T) {
	for _, source := range []string{
		"listeners: [{name: extra, type: tun}]",
		"listeners: [{name: extra, !!binary dHlwZQ==: tun}]",
		"listeners: [{1: extra, type: tun}]",
	} {
		opts := buildOptions(source)
		opts.TUN, opts.ServiceName = true, "lazyclash-test"
		for _, rewrite := range []func(BuildOptions) ([]byte, error){Build, EffectiveListeners} {
			var d *diag.Error
			if _, err := rewrite(opts); !errors.As(err, &d) || d.Code != "diagnostic.config.tunListener" {
				t.Fatalf("expected rejection before applying managed listeners, got %v", err)
			}
		}
	}
}

func TestBuildRecognizesStringKeysDecodedFromBinary(t *testing.T) {
	// yaml.v3 decodes these keys as strings in an interface-keyed map.
	cfg := builtConfig(t, buildOptions(`tls: {custom: preserved, !!binary b3RoZXI=: 2}
dns: {!!binary ZW5hYmxl: true, nameserver-policy: {z: first, a: second}}
`))
	tls, _ := cfg["tls"].(map[string]any)
	dns, _ := cfg["dns"].(map[string]any)
	if tls["custom"] != "preserved" || tls["other"] != 2 || dns["enable"] != true || dns["listen"] != "" {
		t.Fatal("listener application lost native fields with tagged string keys")
	}
}

func TestRewritesPreserveLiteralMergeKeysInPolicyTemplates(t *testing.T) {
	opts := buildOptions(`template: &policy {'<<': literal, z: first, a: second}
dns: {nameserver-policy: *policy}
`)
	for _, rewrite := range []func() ([]byte, error){
		func() ([]byte, error) { return Build(opts) },
		func() ([]byte, error) { return WithMode(opts.Base, "direct") },
	} {
		out, err := rewrite()
		testutil.NoError(t, err)
		var config struct{ Template map[string]string }
		if err := yaml.Unmarshal(out, &config); err != nil || config.Template["<<"] != "literal" {
			t.Fatalf("template no longer contains its literal key: %v", err)
		}
		checkDNSPolicy(t, out, "nameserver-policy", "<<", "z", "a")
	}
}

func TestRewritesRejectDuplicateNormalizedExtensionKeys(t *testing.T) {
	for _, source := range []string{
		"extension: [{0x7f: private-value, '127': other}]",
		"dns: {nameserver-policy: {z: {0x7f: private-value, '127': other}}}",
	} {
		opts := buildOptions(source)
		for _, rewrite := range []func() ([]byte, error){
			func() ([]byte, error) { return Build(opts) },
			func() ([]byte, error) { return WithMode(opts.Base, "direct") },
		} {
			if out, err := rewrite(); err == nil || len(out) != 0 || strings.Contains(err.Error(), "private-value") {
				t.Fatalf("ambiguous keys accepted or value exposed: %v", err)
			}
		}
	}
}

func TestRewritesCheckExpandedOutputSize(t *testing.T) {
	// Alias expansion can exceed the limit even when the input is small.
	source := []byte("template: &v " + strings.Repeat("x", MaxConfigSize/8) + "\nvalues: [" + strings.Repeat("*v,", 8) + "]")
	out, err := WithMode(source, "global")
	var d *diag.Error
	if len(out) != 0 || !errors.As(err, &d) || d.Code != "diagnostic.config.yamlSize" {
		t.Fatalf("expanded configuration returned %d bytes, err=%v", len(out), err)
	}
}
