package mihomo

import (
	"cmp"
	"maps"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
)

// GeneralSettings belongs to one managed instance and applies to every profile.
type GeneralSettings struct {
	IPv6              string `json:"ipv6"`
	UnifiedDelay      string `json:"unified_delay"`
	LogLevel          string `json:"log_level"`
	TCPConcurrent     string `json:"tcp_concurrent"`
	DisableKeepAlive  string `json:"disable_keep_alive"`
	KeepAliveIdle     string `json:"keep_alive_idle"`
	KeepAliveInterval string `json:"keep_alive_interval"`
	FindProcessMode   string `json:"find_process_mode"`
	ETagSupport       string `json:"etag_support"`
	GeoAutoUpdate     string `json:"geo_auto_update"`
	GeoUpdateInterval string `json:"geo_update_interval"`
	GeodataLoader     string `json:"geodata_loader"`
	StoreFakeIP       string `json:"store_fake_ip"`
	BypassChina       string `json:"bypass_china"`
}

func DefaultGeneralSettings() GeneralSettings {
	return GeneralSettings{
		IPv6: "on", UnifiedDelay: "off", LogLevel: "info",
		TCPConcurrent: "off", DisableKeepAlive: "off", FindProcessMode: "strict", ETagSupport: "on",
		KeepAliveIdle: "15", KeepAliveInterval: "15",
		GeoAutoUpdate: "off", GeoUpdateInterval: "24", GeodataLoader: "memconservative", StoreFakeIP: "off",
		BypassChina: "on",
	}
}

// resolveApplied fills unset selections from the verified generation that was
// actually deployed. Its profile may since have been edited or refreshed.
func (s GeneralSettings) resolveApplied(decode func(any) error) (GeneralSettings, error) {
	if s.validate() == nil {
		return s, nil
	}
	defaults := DefaultGeneralSettings()
	applied := struct {
		IPv6              bool   `yaml:"ipv6"`
		UnifiedDelay      bool   `yaml:"unified-delay"`
		LogLevel          string `yaml:"log-level"`
		TCPConcurrent     bool   `yaml:"tcp-concurrent"`
		DisableKeepAlive  bool   `yaml:"disable-keep-alive"`
		FindProcessMode   string `yaml:"find-process-mode"`
		ETagSupport       bool   `yaml:"etag-support"`
		KeepAliveIdle     int    `yaml:"keep-alive-idle"`
		KeepAliveInterval int    `yaml:"keep-alive-interval"`
		GeoAutoUpdate     bool   `yaml:"geo-auto-update"`
		GeoUpdateInterval int    `yaml:"geo-update-interval"`
		GeodataLoader     string `yaml:"geodata-loader"`
		Profile           struct {
			StoreFakeIP bool `yaml:"store-fake-ip"`
		} `yaml:"profile"`
	}{
		IPv6: defaults.IPv6 == "on", LogLevel: defaults.LogLevel,
		FindProcessMode: defaults.FindProcessMode, ETagSupport: defaults.ETagSupport == "on",
		GeoUpdateInterval: 24, GeodataLoader: defaults.GeodataLoader,
	}
	if err := decode(&applied); err != nil {
		return s, invalidGeneralSetting()
	}
	// Mihomo accepts memc as an alias. With a nonpositive interval its
	// startup code does not register an updater, even if the switch is on.
	applied.GeodataLoader = strings.ToLower(applied.GeodataLoader)
	if applied.GeodataLoader == "memc" {
		applied.GeodataLoader = "memconservative"
	}
	if applied.GeoUpdateInterval <= 0 {
		applied.GeoAutoUpdate = false
		applied.GeoUpdateInterval = 24
	}
	// Read selections without a stored concrete value from the deployed config.
	selected := func(saved, effective string) string {
		if saved == "" || saved == "inherit" {
			return effective
		}
		return saved
	}
	seconds := func(saved string, applied int, fallback string) string {
		if saved == "default" {
			return fallback
		}
		if applied <= 0 {
			return selected(saved, fallback)
		}
		return selected(saved, strconv.Itoa(applied))
	}
	s.IPv6 = selected(s.IPv6, toggleValue(applied.IPv6))
	s.UnifiedDelay = selected(s.UnifiedDelay, toggleValue(applied.UnifiedDelay))
	s.LogLevel = cmp.Or(s.LogLevel, strings.ToLower(applied.LogLevel))
	s.TCPConcurrent = selected(s.TCPConcurrent, toggleValue(applied.TCPConcurrent))
	s.DisableKeepAlive = selected(s.DisableKeepAlive, toggleValue(applied.DisableKeepAlive))
	s.FindProcessMode = selected(s.FindProcessMode, strings.ToLower(applied.FindProcessMode))
	s.ETagSupport = cmp.Or(s.ETagSupport, toggleValue(applied.ETagSupport))
	s.KeepAliveIdle = seconds(s.KeepAliveIdle, applied.KeepAliveIdle, defaults.KeepAliveIdle)
	s.KeepAliveInterval = seconds(s.KeepAliveInterval, applied.KeepAliveInterval, defaults.KeepAliveInterval)
	s.GeoAutoUpdate = cmp.Or(s.GeoAutoUpdate, toggleValue(applied.GeoAutoUpdate))
	s.GeoUpdateInterval = cmp.Or(s.GeoUpdateInterval, strconv.Itoa(applied.GeoUpdateInterval))
	s.GeodataLoader = selected(s.GeodataLoader, applied.GeodataLoader)
	s.StoreFakeIP = cmp.Or(s.StoreFakeIP, toggleValue(applied.Profile.StoreFakeIP))
	// The switch owns generated rules, not a YAML field. An installation that
	// predates it was deployed without them.
	s.BypassChina = cmp.Or(s.BypassChina, "off")
	return s, s.validate()
}

func toggleValue(enabled bool) string {
	if enabled {
		return "on"
	}
	return "off"
}

// KeepAliveSettings groups the values captured when a proxy listener starts.
type KeepAliveSettings struct {
	Enabled        bool
	Idle, Interval string
}

func (s GeneralSettings) KeepAlive() KeepAliveSettings {
	return KeepAliveSettings{s.DisableKeepAlive == "off", s.KeepAliveIdle, s.KeepAliveInterval}
}

func (s GeneralSettings) WithKeepAlive(k KeepAliveSettings) (GeneralSettings, error) {
	next := s
	next.DisableKeepAlive = toggleValue(!k.Enabled)
	if k.Enabled {
		if k.Idle != "" {
			next.KeepAliveIdle = canonicalInterval(k.Idle)
		}
		if k.Interval != "" {
			next.KeepAliveInterval = canonicalInterval(k.Interval)
		}
	}
	if err := next.validate(); err != nil {
		return s, err
	}
	return next, nil
}

// With validates a single edit and keeps all unrelated selections.
func (s GeneralSettings) With(key, value string) (GeneralSettings, error) {
	next := s
	switch key {
	case "ipv6":
		next.IPv6 = value
	case "unified-delay":
		next.UnifiedDelay = value
	case "log-level":
		next.LogLevel = value
	case "tcp-concurrent":
		next.TCPConcurrent = value
	case "disable-keep-alive":
		next.DisableKeepAlive = value
	case "keep-alive-idle":
		next.KeepAliveIdle = canonicalInterval(value)
	case "keep-alive-interval":
		next.KeepAliveInterval = canonicalInterval(value)
	case "find-process-mode":
		next.FindProcessMode = value
	case "etag-support":
		next.ETagSupport = value
	case "geo-auto-update":
		next.GeoAutoUpdate = value
	case "geo-update-interval":
		next.GeoUpdateInterval = canonicalInterval(value)
	case "geodata-loader":
		next.GeodataLoader = value
	case "profile.store-fake-ip":
		next.StoreFakeIP = value
	case "bypass-china":
		next.BypassChina = value
	default:
		return s, invalidGeneralSetting()
	}
	if err := next.validate(); err != nil {
		return s, err
	}
	return next, nil
}

func invalidGeneralSetting() error {
	return diag.New("diagnostic.settings.coreOption", "invalid Mihomo general setting or value")
}

func (s GeneralSettings) validate() error {
	for _, value := range [...]string{s.IPv6, s.UnifiedDelay, s.TCPConcurrent, s.DisableKeepAlive, s.ETagSupport, s.GeoAutoUpdate, s.StoreFakeIP, s.BypassChina} {
		if value != "on" && value != "off" {
			return invalidGeneralSetting()
		}
	}
	for _, v := range [...]string{s.KeepAliveIdle, s.KeepAliveInterval} {
		if !positiveDuration(v, time.Second) {
			return invalidGeneralSetting()
		}
	}
	switch s.GeodataLoader {
	case "memconservative", "standard":
	default:
		return invalidGeneralSetting()
	}
	if !positiveDuration(s.GeoUpdateInterval, time.Hour) {
		return invalidGeneralSetting()
	}
	switch s.FindProcessMode {
	case "always", "strict", "off":
	default:
		return invalidGeneralSetting()
	}
	switch s.LogLevel {
	case "silent", "error", "warning", "info", "debug":
		return nil
	default:
		return invalidGeneralSetting()
	}
}

func positiveDuration(value string, unit time.Duration) bool {
	n, err := strconv.ParseUint(value, 10, 63)
	return err == nil && n > 0 && n <= uint64(math.MaxInt64/unit)
}

// Go's decimal parser and Mihomo's integer settings treat leading zeros as
// insignificant. Keep one representation so repeating an edit is a no-op.
func canonicalInterval(value string) string {
	if n, err := strconv.ParseUint(value, 10, 63); err == nil {
		return strconv.FormatUint(n, 10)
	}
	return value
}

// WithGeneralSettings updates the deployed YAML even when its original inputs
// are unavailable. Host TUN still requires IPv6 while it is active.
func WithGeneralSettings(raw []byte, s GeneralSettings, tun bool) ([]byte, error) {
	cfg, err := decodeConfig(raw)
	if err != nil {
		return nil, err
	}
	if err := s.apply(cfg, s.fields(tun)); err != nil {
		return nil, err
	}
	return cfg.encode()
}

func (s GeneralSettings) fields(tun bool) map[string]any {
	cfg := make(map[string]any)
	cfg[ipv6Key] = tun || s.IPv6 == "on"
	cfg["unified-delay"] = s.UnifiedDelay == "on"
	cfg["tcp-concurrent"] = s.TCPConcurrent == "on"
	cfg["disable-keep-alive"] = s.DisableKeepAlive == "on"
	cfg["log-level"] = s.LogLevel
	cfg["find-process-mode"] = s.FindProcessMode
	cfg["etag-support"] = s.ETagSupport == "on"
	cfg["keep-alive-idle"], _ = strconv.Atoi(s.KeepAliveIdle)
	cfg["keep-alive-interval"], _ = strconv.Atoi(s.KeepAliveInterval)
	cfg["geo-auto-update"] = s.GeoAutoUpdate == "on"
	cfg["geo-update-interval"], _ = strconv.Atoi(s.GeoUpdateInterval)
	cfg["geodata-loader"] = s.GeodataLoader
	return cfg
}

const storeFakeIPKey = "store-fake-ip"

func (s GeneralSettings) apply(cfg, fields map[string]any) error {
	if err := s.validate(); err != nil {
		return err
	}
	maps.Copy(cfg, fields)
	profile, ok := cfg["profile"].(map[string]any)
	if !ok {
		if cfg["profile"] != nil {
			return invalidGeneralSetting()
		}
		profile = make(map[string]any)
		cfg["profile"] = profile
	}
	profile[storeFakeIPKey] = s.StoreFakeIP == "on"
	return nil
}
