package mihomo

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"slices"
	"testing"
)

func TestProxyPortRangeAndPlatformValidation(t *testing.T) {
	for _, port := range []int{0, 1, 80, 1023, 65535} {
		if err := (ListenerOptions{}).Validate("127.0.0.1:19097", "fixture", port); err != nil {
			t.Fatalf("port %d: %v", port, err)
		}
	}
	for _, platform := range []struct {
		os               string
		redirect, tproxy bool
	}{
		{"windows", false, false}, {"darwin", true, false}, {"linux", true, true},
		{"android", true, true}, {"", true, true},
	} {
		t.Run(platform.os, func(t *testing.T) {
			const controller = "127.0.0.1:19097"
			opts := ListenerOptions{CoreOS: platform.os, RedirPort: 81, TProxyPort: 82}
			testutil.NoError(t, opts.Validate(controller, "fixture", 80))
			endpoints := opts.Endpoints(controller, 80)
			if slices.Contains(endpoints, ListenerEndpoint{"tcp", "127.0.0.1:81"}) != platform.redirect ||
				slices.Contains(endpoints, ListenerEndpoint{"udp", "127.0.0.1:82"}) != platform.tproxy {
				t.Fatal("wrong platform sockets", endpoints)
			}
			opts.RedirPort, opts.TProxyPort = 0, 80
			if err := opts.Validate(controller, "fixture", 80); (err != nil) != platform.tproxy {
				t.Fatal("unexpected TProxy conflict result", err)
			}
			opts.RedirPort, opts.TProxyPort = -1, 0
			if err := opts.Validate(controller, "fixture", 80); (err != nil) != platform.redirect {
				t.Fatal("unexpected Redirect range result", err)
			}
		})
	}
}

func TestManagedControllerAddressesAndAdditionalEndpoints(t *testing.T) {
	if target, err := ControllerTarget("[::]:19097"); err != nil || target != "[::1]:19097" {
		t.Fatal(target, err)
	}
	if target, err := ControllerTarget("0.0.0.0:19097"); err != nil || target != "127.0.0.1:19097" {
		t.Fatal(target, err)
	}
	if _, err := ControllerTarget("192.0.2.99:19097"); err == nil {
		t.Fatal("would send API credentials to remote controller")
	}
	if target, err := ResolveController(t.Context(), "localhost:19097"); err != nil || target != "127.0.0.1:19097" {
		t.Fatal(target, err)
	}
	for _, opt := range []ListenerOptions{
		{HTTPPort: 19097}, {RedirPort: -1}, {SOCKSPort: 12001, TProxyPort: 12001},
		{ControllerOptions: ControllerOptions{HTTPSAddress: "127.0.0.1:19997"}},
		{ControllerOptions: ControllerOptions{DoHPath: "//private/invalid"}},
		{ControllerOptions: ControllerOptions{AllowedOrigins: "https://user:password@dashboard.invalid"}},
	} {
		if err := opt.Validate("127.0.0.1:19097", "private", 0); err == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
}
