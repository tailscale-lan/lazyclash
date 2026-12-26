package app

import (
	"testing"

	"github.com/nelvko/lazyclash/internal/service"
)

func TestCapabilitiesFollowManagedServiceScope(t *testing.T) {
	for _, scope := range []service.Scope{service.User, service.System} {
		t.Run(string(scope), func(t *testing.T) {
			a := &App{Service: &service.Systemd{Scope: scope}}
			c := a.serviceCapabilities()
			if c.Backend != service.SystemdBackend || !c.Autostart.Supported || c.Scope != string(scope) || !c.Runtime.Supported || !c.TUN.Supported || !c.TUNLiveSwitch || c.TUNAuthorized != (scope == service.System) {
				t.Fatalf("unexpected scope capabilities: %+v", c)
			}
			if (scope == service.User && c.TUNScope != "uid") || (scope == service.System && c.TUNScope != "host") {
				t.Fatal("user scope omitted the host TUN boundary")
			}
		})
	}
}

type builtinPreferenceFixture struct{ *preferenceService }

func (*builtinPreferenceFixture) BackendName() string { return service.BuiltinBackend }

func TestBuiltinAutostartRefusedWithoutChangingIntent(t *testing.T) {
	a, s := testApp(t)
	svc := &builtinPreferenceFixture{&preferenceService{fakeService: s}}
	a.Service = svc
	c := a.serviceCapabilities()
	if c.Backend != service.BuiltinBackend || c.Autostart.Supported || c.Autostart.Reason == "" || !c.Runtime.Supported {
		t.Fatalf("builtin capabilities: %+v", c)
	}
	for _, on := range []bool{true, false} {
		if err := a.SetAutostart(t.Context(), on); err == nil || err.Error() != c.Autostart.Reason {
			t.Fatalf("incorrect result for %t: %v", on, err)
		}
	}
	if svc.enabled {
		t.Fatal("unsupported autostart changed the backend")
	}
	if drift := runtimeDrift(DesiredState{Known: true, Autostart: true}, service.Status{State: "inactive"}, "", false); drift != "" {
		t.Fatalf("reported autostart drift without boot capability: %s", drift)
	}
}
