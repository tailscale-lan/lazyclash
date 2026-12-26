package app

import (
	"context"
	"net"
	"strconv"

	"github.com/nelvko/lazyclash/internal/mihomo"
)

// RuntimeSettings owns the listeners independently of the applied profile.
type RuntimeSettings struct {
	mihomo.ListenerOptions
	mihomo.AccessRules
	installationID        string // Bind explicit credential copies to the saved installation.
	secretRevision        string // Detect concurrent rotations without exposing credentials.
	ControllerHost        string `json:"controller_host,omitempty"` // Empty selects 127.0.0.1.
	ExternalControlPaused bool   `json:"external_control_paused,omitempty"`
	NewSecret             string `json:"-"` // Write-only. Empty preserves the existing credential.
	MixedPort             int    `json:"mixed_port"`
	ControllerPort        int    `json:"controller_port"`
	ProxyUserCount        int    `json:"proxy_user_count,omitempty"`
}

type savedController struct {
	Address string `json:"address,omitempty"`
	mihomo.ControllerOptions
}

// ExternalControlEnabled reports whether the saved settings request a network listener.
// The instance management socket is available independently of this setting.
func (s RuntimeSettings) ExternalControlEnabled() bool {
	return !s.ExternalControlPaused && (s.ControllerPort != 0 || s.HTTPSAddress != "")
}

// ListenerEndpoints returns the sockets requested by the current configuration.
func (s RuntimeSettings) ListenerEndpoints() []mihomo.ListenerEndpoint {
	active := s.activeListeners()
	return active.Endpoints(active.HTTPControllerAddress(), active.MixedPort)
}

func (s RuntimeSettings) activeListeners() RuntimeSettings {
	if s.ExternalControlPaused {
		s.ExternalControlPaused = false
		s.ControllerHost, s.ControllerPort = "", 0
		s.ControllerOptions = mihomo.ControllerOptions{}
	}
	return s
}

type RuntimeSettingsPlan struct {
	Current         RuntimeSettings `json:"current"`
	Proposed        RuntimeSettings `json:"proposed"`
	ControllerHost  string          `json:"controller_host"`
	Active          bool            `json:"active"`
	Changed         bool            `json:"changed"`
	AppliedProfile  string          `json:"applied_profile"`
	SecretChanged   bool            `json:"secret_changed"`
	RestartRequired bool            `json:"restart_required"`
	accountsChanged bool
	replacement     func() string
	proxyAuth       *proxyAuthEdit
	guard, seal     string
}

type RuntimeSettingsResult struct {
	Settings   RuntimeSettings `json:"settings"`
	Controller string          `json:"controller"`
	Restarted  bool            `json:"restarted"`
	HotApplied bool            `json:"hot_applied"`
	Changed    bool            `json:"changed"`
}

func manifestSettings(m manifest) RuntimeSettings {
	address := m.Controller
	if m.PausedController != nil {
		address, m.Listeners.ControllerOptions = m.PausedController.Address, m.PausedController.ControllerOptions
	}
	host, port, _ := net.SplitHostPort(address)
	if host == "127.0.0.1" {
		host = ""
	}
	controllerPort, _ := strconv.Atoi(port)
	return RuntimeSettings{
		installationID: m.ID, secretRevision: m.SecretRevision,
		ListenerOptions: m.Listeners, AccessRules: m.accessRules,
		ControllerHost: host, ControllerPort: controllerPort, ExternalControlPaused: m.PausedController != nil,
		MixedPort: m.Port, ProxyUserCount: len(m.proxyUsers),
	}
}

func (a *App) GetRuntimeSettings(ctx context.Context) (RuntimeSettings, error) {
	var settings RuntimeSettings
	err := a.locked(ctx, func() error {
		m, _, err := a.load()
		if err != nil {
			return err
		}
		settings = manifestSettings(m)
		return nil
	})
	return settings, err
}

// HTTPControllerAddress formats the configured HTTP endpoint, including a paused
// listener. Call GetControllerAddress to verify a saved address before copying it.
func (s RuntimeSettings) HTTPControllerAddress() string {
	if s.ControllerPort == 0 {
		return ""
	}
	host := s.ControllerHost
	if host == "" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, strconv.Itoa(s.ControllerPort))
}

// Only the reviewed plan retains a write-only replacement. Ordinary formatting
// of the public plan and its JSON representation cannot reveal it.
func (s *RuntimeSettings) preserveHiddenPorts(installed mihomo.ListenerOptions) {
	s.CoreOS = installed.CoreOS
	if !installed.SupportsRedirect() {
		s.RedirPort = installed.RedirPort
	}
	if !installed.SupportsTProxy() {
		s.TProxyPort = installed.TProxyPort
	}
}

// Only fields owned by Mihomo's external control server require its lifecycle.
func (s RuntimeSettings) controlSettingsChanged(next RuntimeSettings) bool {
	s, next = s.activeListeners(), next.activeListeners()
	return s.HTTPControllerAddress() != next.HTTPControllerAddress() || s.ControllerOptions != next.ControllerOptions
}
