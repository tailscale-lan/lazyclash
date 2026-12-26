package app

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"errors"
	"fmt"
	"maps"
	"net"
	"path/filepath"
	"strings"
	"testing"
)

func TestStoppedCoreStartRejectsMixedUDPConflict(t *testing.T) {
	a, svc := installedApp(t)
	ports := availableSettings(t)
	plan, err := a.PrepareRuntimeSettings(t.Context(), ports)
	testutil.NoError(t, err)
	applyFixtureSettings(t, t.Context(), a, plan)
	a.CheckPorts = nil
	listener, err := net.ListenPacket("udp", fmt.Sprintf("127.0.0.1:%d", ports.MixedPort))
	testutil.NoError(t, err)
	defer listener.Close()
	before, _ := installationTree(filepath.Join(a.Home, "installation"))
	var conflict *StartPortConflict
	if err := a.Control(t.Context(), "start"); !errors.As(err, &conflict) || conflict.CurrentPort != ports.MixedPort ||
		conflict.SuggestedPort == 0 || conflict.SuggestedPort == ports.MixedPort || !strings.Contains(err.Error(), "udp port") {
		t.Fatal("start ignored a UDP-only proxy-port conflict", err)
	}
	after, _ := installationTree(filepath.Join(a.Home, "installation"))
	if svc.active || len(svc.actions) != 0 || !maps.Equal(before, after) {
		t.Fatal("conflicting start modified installation or reached the service action")
	}

	// Another process takes the offered candidate before the user accepts it.
	occupied, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", conflict.SuggestedPort))
	testutil.NoError(t, err)
	defer occupied.Close()
	var replacement *StartPortConflict
	if err := a.StartWithPort(t.Context(), conflict, conflict.SuggestedPort); !errors.As(err, &replacement) ||
		replacement.CurrentPort != conflict.SuggestedPort || replacement.SuggestedPort == conflict.SuggestedPort {
		t.Fatal("stale suggestion did not return a new choice", err)
	}
	settings, err := a.GetRuntimeSettings(t.Context())
	if err != nil || settings.MixedPort != ports.MixedPort || svc.active {
		t.Fatal("lost the original stopped state after a candidate was taken", settings.MixedPort, err)
	}
	testutil.NoError(t, a.StartWithPort(t.Context(), replacement, replacement.SuggestedPort))
	settings, err = a.GetRuntimeSettings(t.Context())
	if err != nil || settings.MixedPort != replacement.SuggestedPort || !svc.active || len(svc.actions) != 1 || svc.actions[0] != "start" {
		t.Fatal("confirmed choice was not saved and started exactly once", settings.MixedPort, svc.actions, err)
	}
}

func TestManualStartPortHonorsStoppedInstallationReview(t *testing.T) {
	for _, change := range []string{"manual", "external start", "new generation", "controller conflict"} {
		t.Run(change, func(t *testing.T) {
			a, svc := installedApp(t)
			ports := availableSettings(t)
			plan, err := a.PrepareRuntimeSettings(t.Context(), ports)
			testutil.NoError(t, err)
			applyFixtureSettings(t, t.Context(), a, plan)
			a.CheckPorts = nil
			busy := ports.MixedPort
			if change == "controller conflict" {
				busy = ports.ControllerPort
			}
			blocker, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", busy))
			testutil.NoError(t, err)
			defer blocker.Close()
			var conflict *StartPortConflict
			err = a.Control(t.Context(), "start")
			if change == "controller conflict" {
				if err == nil || errors.As(err, &conflict) || svc.active {
					t.Fatal("non-mixed listener produced a mixed port suggestion", err)
				}
				return
			}
			if !errors.As(err, &conflict) {
				t.Fatal("expected a mixed-port choice", err)
			}
			selected := availableSettings(t).MixedPort
			wantPort := ports.MixedPort
			switch change {
			case "external start":
				svc.active = true
			case "new generation":
				next := ports
				next.MixedPort = selected
				edit, err := a.PrepareRuntimeSettings(t.Context(), next)
				testutil.NoError(t, err)
				applyFixtureSettings(t, t.Context(), a, edit)
				wantPort = selected
				selected = availableSettings(t).MixedPort
			}
			err = a.StartWithPort(t.Context(), conflict, selected)
			if change == "manual" {
				wantPort = selected
				if err != nil || !svc.active || len(svc.actions) != 1 || svc.actions[0] != "start" {
					t.Fatal("manual choice did not start the instance", err, svc.actions)
				}
			} else if err == nil || len(svc.actions) != 0 {
				t.Fatal("superseded review touched the instance", err, svc.actions)
			}
			actual, err := a.GetRuntimeSettings(t.Context())
			if err != nil || actual.MixedPort != wantPort {
				t.Fatal("unexpected saved mixed port", actual.MixedPort, wantPort, err)
			}
		})
	}
}

func TestStoppedAccountEditWithOccupiedMixedPort(t *testing.T) {
	a, svc := installedApp(t)
	ctx := t.Context()
	ports := availableSettings(t)
	plan, err := a.PrepareRuntimeSettings(ctx, ports)
	testutil.NoError(t, err)
	if _, err = a.ApplyRuntimeSettings(ctx, plan); err != nil {
		t.Fatal(err)
	}
	busy, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", ports.MixedPort))
	testutil.NoError(t, err)
	defer busy.Close()
	current, err := a.GetProxyAuth(ctx)
	testutil.NoError(t, err)
	plan, err = a.PrepareProxyAuth(ctx, current, []ProxyAuthUser{{Username: "local", Password: "fixture"}})
	testutil.NoError(t, err)
	applyFixtureSettings(t, ctx, a, plan)
	saved, err := a.GetProxyAuth(ctx)
	if err != nil || len(saved.Usernames) != 1 || saved.Usernames[0] != "local" {
		t.Fatalf("saved accounts %v, error %v", saved.Usernames, err)
	}
	a.CheckPorts = nil
	var conflict *StartPortConflict
	if err := a.Control(ctx, "start"); !errors.As(err, &conflict) || conflict.CurrentPort != ports.MixedPort {
		t.Fatalf("start ignored occupied port: %v", err)
	}
	if svc.active || len(svc.actions) != 0 {
		t.Fatalf("service actions: %v", svc.actions)
	}
}
