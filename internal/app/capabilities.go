package app

import (
	"context"

	"github.com/nelvko/lazyclash/internal/service"
)

type Capability struct {
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
}

type Capabilities struct {
	Scope           string     `json:"scope"`
	Backend         string     `json:"backend,omitempty"`
	Runtime         Capability `json:"runtime"`
	Autostart       Capability `json:"autostart"`
	TUN             Capability `json:"tun"`
	TUNScope        string     `json:"tun_scope,omitempty"`
	TUNAuthorized   bool       `json:"tun_authorized"`
	TUNNeedsInstall bool       `json:"tun_needs_install,omitempty"`
	TUNLiveSwitch   bool       `json:"tun_live_switch"`
	SystemProxy     Capability `json:"system_proxy"`
}

type autostartService interface {
	SetEnabled(context.Context, bool) error
}

// The manager selects the instance. The platform selects supported TUN operations.
func (a *App) serviceCapabilities() Capabilities {
	_, canEnable := a.Service.(autostartService)
	backend := a.backendName()
	c := Capabilities{
		Scope:     "user",
		Backend:   backend,
		Runtime:   Capability{Supported: a.Service != nil},
		Autostart: Capability{Supported: canEnable && backend != service.BuiltinBackend},
		TUN:       Capability{Reason: "Managed TUN requires Linux"},
	}
	if backend == service.BuiltinBackend {
		c.Autostart.Reason = "The built-in supervisor does not configure startup at boot"
	}
	if s, ok := a.Service.(interface{ ServiceScope() service.Scope }); ok {
		c.TUN = Capability{Supported: true}
		c.TUNScope, c.TUNLiveSwitch = "uid", true
		if s.ServiceScope() == service.System {
			c.Scope, c.TUNScope, c.TUNAuthorized = "system", "host", true
		}
	}
	if a.Service == nil {
		c.Runtime.Reason = "Core management requires Linux"
		if a.PlatformError != nil {
			c.Runtime.Reason = a.PlatformError.Error()
		}
	}
	return c
}
