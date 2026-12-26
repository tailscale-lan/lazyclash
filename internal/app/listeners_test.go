package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestReviewedListenersPersistWithInstanceACLAndWriteOnlySecret(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	source := fixtureFile(t, "acl.yaml", []byte("rules: [MATCH,DIRECT]\nauthentication: [fixture:original]\nlan-allowed-ips: [192.0.2.0/24]\nlan-disallowed-ips: [192.0.2.1/32]\n"))
	testutil.NoError(t, addTestSubscription(ctx, a, "acl", source))
	testutil.NoError(t, a.Apply(ctx, "acl"))
	write(t, source, []byte("rules: [MATCH,DIRECT]\nauthentication: [fixture:new]\n"))
	seedDeployedAccess(t, a, []string{"fixture:original"}, mihomo.AccessRules{LANAllowedIPs: "192.0.2.0/24", LANDisallowedIPs: "192.0.2.1/32"})
	original, err := a.GetRuntimeSettings(ctx)
	testutil.NoError(t, err)
	next := availableSettings(t)
	next.AccessRules = original.AccessRules
	next.HTTPPort, next.MixedPort = next.MixedPort, 0
	next.AllowLAN = true
	next.NewSecret = "rotated-private-test-value"
	next.AllowedOrigins = "https://panel.example\nhttps://*.example"
	next.AllowPrivateNetwork = true
	next.DoHPath = "/dns-query"
	plan, err := a.PrepareRuntimeSettingsEdit(ctx, original, next)
	testutil.NoError(t, err)
	public, _ := json.Marshal(plan)
	if !plan.SecretChanged || plan.Proposed.NewSecret != "" || strings.Contains(string(public), next.NewSecret) || strings.Contains(fmt.Sprintf("%+v", plan), next.NewSecret) {
		t.Fatal("review exposed a replacement credential")
	}
	result, err := a.ApplyRuntimeSettings(ctx, plan)
	if err != nil || result.Settings.NewSecret != "" {
		t.Fatal("failed to apply reviewed listener settings", err)
	}
	if _, err := a.PrepareRuntimeSettingsEdit(ctx, original, original); err == nil {
		t.Fatal("stale listener edit accepted")
	}
	err = a.locked(ctx, func() error {
		_, err := a.terminalEndpointLocked(ctx, true)
		return err
	})
	if issue, ok := errors.AsType[*diag.Error](err); !ok || issue.Code != "diagnostic.settings.mixedDisabled" {
		t.Fatalf("terminal proxy did not reject a disabled mixed endpoint: %v", err)
	}
	m, _, err := a.load()
	if err != nil || m.Secret != next.NewSecret {
		t.Fatal("replacement credential not persisted")
	}
	check := func(want string) {
		t.Helper()
		_, config, _ := a.paths()
		var cfg map[string]any
		testutil.NoError(t, yaml.Unmarshal(read(t, config), &cfg))
		if cfg["bind-address"] != "*" || cfg["mixed-port"] != 0 || cfg["port"] != next.HTTPPort || cfg["external-controller-unix"] != mihomo.ControlSocketName || cfg["external-doh-server"] != next.DoHPath || cfg["secret"] != next.NewSecret {
			t.Fatal("persisted listeners changed during generation rebuild")
		}
		if want != "" && (fmt.Sprint(cfg["authentication"]) != want || fmt.Sprint(cfg["lan-allowed-ips"]) != "[192.0.2.0/24]" || fmt.Sprint(cfg["lan-disallowed-ips"]) != "[192.0.2.1/32]") {
			t.Fatal("enabling LAN discarded the applied profile access policy")
		}
	}
	check("[fixture:original]")
	snapshot, err := a.Snapshot(ctx)
	raw, _ := json.Marshal(snapshot)
	if err != nil || !snapshot.RuntimeSettings.AllowLAN || strings.Contains(string(raw), next.NewSecret) || strings.Contains(string(raw), "fixture:original") {
		t.Fatal("snapshot missing settings or exposed credentials", err)
	}
	testutil.NoError(t, a.DeactivateProfile(ctx, ""))
	check("[fixture:original]")
}

func TestReviewRejectsForeignSocketsAndUDPConflicts(t *testing.T) {
	a, _ := installedApp(t)
	next := availableSettings(t)
	file := a.controlSocket()
	write(t, file, []byte("keep"))
	if _, err := a.PrepareRuntimeSettings(t.Context(), next); err == nil {
		t.Fatal("foreign file accepted as a Unix socket")
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "keep" {
		t.Fatal("foreign socket candidate modified")
	}
	testutil.NoError(t, os.Remove(file))
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	testutil.NoError(t, err)
	defer udp.Close()
	next.SOCKSPort = udp.LocalAddr().(*net.UDPAddr).Port
	if _, err := a.PrepareRuntimeSettings(t.Context(), next); err == nil || !strings.Contains(err.Error(), "udp") {
		t.Fatal("SOCKS UDP conflict not identified", err)
	}
}

func TestManagementSocketIsFixedAndExternalHTTPIsOptional(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	socket := a.controlSocket()
	check := func(wantAddress string) {
		t.Helper()
		state, err := a.Snapshot(ctx)
		if err != nil || state.ControlSocket != socket || state.Controller != wantAddress {
			t.Fatalf("expected management socket and external address %q, got %q and %q (%v)", wantAddress, state.ControlSocket, state.Controller, err)
		}
		_, config, _ := a.paths()
		var cfg map[string]any
		testutil.NoError(t, yaml.Unmarshal(read(t, config), &cfg))
		if cfg["external-controller-unix"] != mihomo.ControlSocketName || cfg["external-controller"] != wantAddress {
			t.Fatal("generated config does not match the managed and external listeners")
		}
	}
	check("")
	next := availableSettings(t)
	for _, port := range []int{next.ControllerPort, 0} {
		next.ControllerPort = port
		plan, err := a.PrepareRuntimeSettings(ctx, next)
		testutil.NoError(t, err)
		applyFixtureSettings(t, ctx, a, plan)
		check(next.HTTPControllerAddress())
	}
}

func TestPauseAndResumeExternalControl(t *testing.T) {
	a, svc := installedApp(t)
	ctx := t.Context()
	ports := availableSettings(t)
	next, err := a.GetRuntimeSettings(ctx)
	testutil.NoError(t, err)
	next.MixedPort, next.ControllerPort = 0, ports.ControllerPort
	next.HTTPSAddress = fmt.Sprintf("127.0.0.1:%d", ports.MixedPort)
	next.CertificatePath, next.PrivateKeyPath = controllerCertificate(t)
	next.AllowedOrigins, next.AllowPrivateNetwork = "https://panel.example", true
	next.RoutingMark, next.DoHPath = 50, "/dns-query"

	apply := func(settings RuntimeSettings) RuntimeSettingsResult {
		t.Helper()
		plan, err := a.PrepareRuntimeSettings(ctx, settings)
		testutil.NoError(t, err)
		result, err := a.ApplyRuntimeSettings(ctx, plan)
		testutil.NoError(t, err)
		return result
	}
	if saved := apply(next); !saved.Settings.ExternalControlEnabled() || saved.Restarted {
		t.Fatal("an enabled controller should be saved for the stopped service")
	}
	next.ExternalControlPaused = true
	svc.active = true
	// The listener must be switchable off even if the TLS material has since disappeared.
	key := read(t, next.PrivateKeyPath)
	testutil.NoError(t, os.Remove(next.PrivateKeyPath))
	paused := apply(next)
	if paused.Controller != "" || !paused.Restarted || paused.Settings.ExternalControlEnabled() {
		t.Fatal("disabling external control did not restart the running service without TCP control")
	}
	checkPaused := func() {
		t.Helper()
		saved, err := a.GetRuntimeSettings(ctx)
		if err != nil || saved != next {
			t.Fatal("disabled controller did not retain its settings", err)
		}
		_, config, _ := a.paths()
		var cfg map[string]any
		testutil.NoError(t, yaml.Unmarshal(read(t, config), &cfg))
		if cfg["external-controller"] != "" || cfg["external-controller-tls"] != "" || cfg["external-controller-unix"] != mihomo.ControlSocketName || cfg["external-doh-server"] != "" || cfg["tls"] != nil {
			t.Fatal("paused controller options were applied or the Unix management socket was disabled")
		}
		for _, https := range []bool{false, true} {
			if addr, err := a.GetControllerAddress(ctx, saved, https); addr != "" || err == nil {
				t.Fatal("paused listener returned an address for clients")
			}
		}
	}
	checkPaused()
	next.RoutingMark++
	if result := apply(next); result.HotApplied || result.Restarted {
		t.Fatal("editing dormant controller options changed the running listeners")
	}
	svc.active = false
	testutil.NoError(t, a.DeactivateProfile(ctx, ""))
	checkPaused()
	proxy := next
	proxy.MixedPort = next.ControllerPort
	if _, err := a.PrepareRuntimeSettingsEdit(ctx, next, proxy); err != nil {
		t.Fatal("a paused controller reserved its port against a proxy listener", err)
	}
	clash, err := net.Listen("tcp", next.HTTPControllerAddress())
	testutil.NoError(t, err)
	defer clash.Close()
	resume := next
	resume.ExternalControlPaused = false
	if _, err := a.PrepareRuntimeSettingsEdit(ctx, next, resume); err == nil {
		t.Fatal("resuming without the saved private key succeeded")
	}
	write(t, next.PrivateKeyPath, key)
	if _, err := a.PrepareRuntimeSettingsEdit(ctx, next, resume); err == nil || !strings.Contains(err.Error(), "address already in use") {
		t.Fatal("resuming did not recheck the retained port", err)
	}
	checkPaused()
	testutil.NoError(t, clash.Close())
	result := apply(resume)
	if result.Settings != resume || !result.Settings.ExternalControlEnabled() || result.Controller != next.HTTPControllerAddress() {
		t.Fatal("resuming did not restore the original controller settings")
	}
	m, _, err := a.load()
	if err != nil || m.PausedController != nil || m.Controller != resume.HTTPControllerAddress() || m.Listeners.ControllerOptions != resume.ControllerOptions {
		t.Fatal("resumed generation lost controller settings", err)
	}
}

func TestSecretOnlyRotationInvalidatesOtherOpenDrafts(t *testing.T) {
	a, _ := installedApp(t)
	ports, err := a.PrepareRuntimeSettings(t.Context(), availableSettings(t))
	testutil.NoError(t, err)
	if _, err = a.ApplyRuntimeSettings(t.Context(), ports); err != nil {
		t.Fatal(err)
	}
	original, err := a.GetRuntimeSettings(t.Context())
	testutil.NoError(t, err)
	next := original
	next.NewSecret = "replacement-test-value"
	plan, err := a.PrepareRuntimeSettingsEdit(t.Context(), original, next)
	testutil.NoError(t, err)
	applyFixtureSettings(t, t.Context(), a, plan)
	next.NewSecret = "another-test-value"
	if _, err := a.PrepareRuntimeSettingsEdit(t.Context(), original, next); err == nil {
		t.Fatal("concurrent secret rotation accepted a stale draft")
	}
}
