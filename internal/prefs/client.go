package prefs

import (
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/profile"
)

type ClientSetting string

const (
	SubscriptionUserAgent      ClientSetting = "settings.app.userAgent"
	SubscriptionTimeout        ClientSetting = "settings.app.timeout"
	SubscriptionHWID           ClientSetting = "settings.app.hwid"
	ManualDelayEndpoint        ClientSetting = "settings.app.delayURL"
	ManualDelayTimeout         ClientSetting = "settings.app.delayTimeout"
	DefaultSubscriptionSeconds               = 45
	DefaultManualDelaySeconds                = int(controller.ProxyDelayTimeout / time.Second)
	MaxSubscriptionSeconds                   = profile.MaxDownloadTimeoutSeconds
	MaxManualDelaySeconds                    = 60 // Keep milliseconds within Mihomo's uint16 delay range.
	MaxDefaultUserAgentBytes                 = 512
	MaxManualDelayURLBytes                   = 2048
)

// HWIDOff is too short to be a valid device identifier.
const HWIDOff = "off"

// ClientSettings contains only request defaults owned by LazyClash, never
// fields supplied by a subscription or used to generate a Mihomo config.
type ClientSettings struct {
	SubscriptionUserAgent      string `json:",omitempty"`
	SubscriptionTimeoutSeconds int    `json:",omitempty"`
	SubscriptionHWID           string `json:",omitempty"` // Empty is automatic, HWIDOff sends nothing.
	ManualDelayURL             string `json:",omitempty"`
	ManualDelayTimeoutSeconds  int    `json:",omitempty"`
}

func (p ClientSettings) UserAgent() string {
	if p.SubscriptionUserAgent != "" {
		return p.SubscriptionUserAgent
	}
	return profile.DefaultSourceUserAgent()
}

// HWID returns the device identifier to send, or nothing if sending is off.
func (p ClientSettings) HWID() string {
	switch p.SubscriptionHWID {
	case HWIDOff:
		return ""
	case "":
		return profile.MachineHWID()
	}
	return p.SubscriptionHWID
}

func (p ClientSettings) Timeout() time.Duration {
	return time.Duration(p.TimeoutSeconds()) * time.Second
}

func (p ClientSettings) TimeoutSeconds() int {
	if p.SubscriptionTimeoutSeconds != 0 {
		return p.SubscriptionTimeoutSeconds
	}
	return DefaultSubscriptionSeconds
}

func (p ClientSettings) DelayURL() string {
	if p.ManualDelayURL != "" {
		return p.ManualDelayURL
	}
	return controller.DefaultProxyDelayURL
}

func (p ClientSettings) DelayTimeoutSeconds() int {
	if p.ManualDelayTimeoutSeconds != 0 {
		return p.ManualDelayTimeoutSeconds
	}
	return DefaultManualDelaySeconds
}

func (p ClientSettings) DelayTimeout() time.Duration {
	return time.Duration(p.DelayTimeoutSeconds()) * time.Second
}

// DelaySettings identifies the effective request shared by single and batch probes.
type DelaySettings struct {
	URL     string
	Timeout time.Duration
}

func (p ClientSettings) DelaySettings() DelaySettings {
	return DelaySettings{URL: p.DelayURL(), Timeout: p.DelayTimeout()}
}

// Value returns the saved override, not its resolved default.
func (p ClientSettings) Value(key ClientSetting) string {
	switch key {
	case SubscriptionUserAgent:
		return p.SubscriptionUserAgent
	case SubscriptionTimeout:
		if p.SubscriptionTimeoutSeconds != 0 {
			return strconv.Itoa(p.SubscriptionTimeoutSeconds)
		}
	case SubscriptionHWID:
		return p.SubscriptionHWID
	case ManualDelayEndpoint:
		return p.ManualDelayURL
	case ManualDelayTimeout:
		if p.ManualDelayTimeoutSeconds != 0 {
			return strconv.Itoa(p.ManualDelayTimeoutSeconds)
		}
	}
	return ""
}

type ClientEdit struct {
	Key   ClientSetting
	Value string
}

// Apply returns the first invalid field so a form can focus it without
// committing any preceding edits.
func (p ClientSettings) Apply(edits ...ClientEdit) (ClientSettings, ClientSetting, error) {
	for _, edit := range edits {
		next, err := p.With(edit.Key, edit.Value)
		if err != nil {
			return ClientSettings{}, edit.Key, err
		}
		p = next
	}
	return p, "", nil
}

func (p ClientSettings) With(key ClientSetting, value string) (ClientSettings, error) {
	var err error
	switch key {
	case SubscriptionUserAgent:
		p.SubscriptionUserAgent = value
	case SubscriptionTimeout:
		p.SubscriptionTimeoutSeconds, err = ParseSubscriptionTimeout(value)
	case SubscriptionHWID:
		p.SubscriptionHWID = value
	case ManualDelayEndpoint:
		p.ManualDelayURL = value
	case ManualDelayTimeout:
		p.ManualDelayTimeoutSeconds, err = parseTimeout(value, MaxManualDelaySeconds)
	default:
		return ClientSettings{}, diag.New("settings.app.invalidField", "Unknown setting in General")
	}
	if err != nil {
		return ClientSettings{}, err
	}
	return p.normalized()
}

func (p ClientSettings) normalized() (ClientSettings, error) {
	if len(p.SubscriptionUserAgent) > MaxDefaultUserAgentBytes {
		return ClientSettings{}, diag.New("diagnostic.source.longUserAgent", "User-Agent cannot exceed %d bytes", MaxDefaultUserAgentBytes)
	}
	ua, err := profile.NormalizeUserAgent(p.SubscriptionUserAgent)
	if err != nil {
		return ClientSettings{}, err
	}
	p.SubscriptionUserAgent = ua
	p.SubscriptionHWID = strings.Trim(p.SubscriptionHWID, " \t")
	if strings.EqualFold(p.SubscriptionHWID, HWIDOff) {
		p.SubscriptionHWID = HWIDOff
	} else if p.SubscriptionHWID != "" && !profile.ValidHWID(p.SubscriptionHWID) {
		return ClientSettings{}, diag.New("settings.app.invalidHWID", "Enter 10–64 letters, digits, = or -, or off to disable")
	}
	if p.SubscriptionTimeoutSeconds < 0 || p.SubscriptionTimeoutSeconds > MaxSubscriptionSeconds {
		return ClientSettings{}, invalidTimeout(MaxSubscriptionSeconds)
	}
	if p.SubscriptionTimeoutSeconds == DefaultSubscriptionSeconds {
		p.SubscriptionTimeoutSeconds = 0
	}
	if p.ManualDelayTimeoutSeconds < 0 || p.ManualDelayTimeoutSeconds > MaxManualDelaySeconds {
		return ClientSettings{}, invalidTimeout(MaxManualDelaySeconds)
	}
	if p.ManualDelayTimeoutSeconds == DefaultManualDelaySeconds {
		p.ManualDelayTimeoutSeconds = 0
	}
	delay, err := normalizeManualDelayURL(p.ManualDelayURL)
	if err != nil {
		return ClientSettings{}, err
	}
	p.ManualDelayURL = delay
	if delay == controller.DefaultProxyDelayURL {
		p.ManualDelayURL = ""
	}
	return p, nil
}

// ParseSubscriptionTimeout accepts a blank field for inheritance. Unlike a
// global setting, an explicit subscription value of 45 must remain explicit.
func ParseSubscriptionTimeout(value string) (int, error) {
	return parseTimeout(value, MaxSubscriptionSeconds)
}

func parseTimeout(value string, limit int) (int, error) {
	value = strings.Trim(value, " \t")
	if value == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(value, 10, 16)
	if err != nil || len(value) > 3 || n == 0 || n > uint64(limit) {
		return 0, invalidTimeout(limit)
	}
	return int(n), nil
}

func invalidTimeout(limit int) error {
	return diag.New("settings.app.invalidTimeout", "Enter a whole number of seconds from 1 to %d", limit)
}

func normalizeManualDelayURL(value string) (string, error) {
	value = strings.Trim(value, " \t")
	if value == "" {
		return "", nil
	}
	invalid := func() (string, error) {
		return "", diag.New("settings.app.invalidDelayURL", "Enter a complete HTTP(S) URL without credentials or a fragment")
	}
	if len(value) > MaxManualDelayURLBytes || !utf8.ValidString(value) || strings.ContainsRune(value, '#') ||
		strings.ContainsFunc(value, func(r rune) bool {
			return unicode.IsControl(r) || unicode.IsSpace(r) || unicode.Is(unicode.Cf, r)
		}) {
		return invalid()
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" || u.Hostname() == "" ||
		u.User != nil || strings.HasSuffix(u.Host, ":") {
		return invalid()
	}
	host := strings.TrimSuffix(u.Hostname(), ".")
	if _, err := netip.ParseAddr(host); err != nil && (strings.HasPrefix(u.Host, "[") || !validWebsiteHost(host)) {
		return invalid()
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return invalid()
		}
	}
	return u.String(), nil
}
