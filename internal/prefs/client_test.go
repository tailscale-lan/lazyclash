package prefs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestClientSettingsDefaultsAndValidation(t *testing.T) {
	var defaults ClientSettings
	if defaults.UserAgent() != profile.DefaultSourceUserAgent() || defaults.Timeout() != 45*time.Second ||
		defaults.DelayURL() != controller.DefaultProxyDelayURL || defaults.DelayTimeout() != 5*time.Second {
		t.Fatalf("wrong initial defaults: %+v", defaults)
	}
	for _, tc := range []struct {
		key ClientSetting
		bad []string
	}{
		{SubscriptionUserAgent, []string{"private\r\nX-Test: value", "\x1bbad", strings.Repeat("字", 180)}},
		{SubscriptionHWID, []string{"short", "private id with spaces", "private_underscore", "private\r\nX: y", strings.Repeat("a", 65)}},
		{SubscriptionTimeout, []string{"0", "-1", "+1", "1.0", "1s", "２", "301", "1 2", "1\n"}},
		{ManualDelayTimeout, []string{"0", "-1", "+1", "1.0", "1s", "２", "61", "1 2", "1\n"}},
		{ManualDelayEndpoint, []string{"example.test", "file:///a", "https:/x", "https://", "https://x:", "https://x:65536",
			"http://user:secret@x/", "https://x/#", "https://x/#private", "https://x/a\u202eb", "https://x/\tprivate", strings.Repeat("x", 2049)}},
	} {
		for _, v := range tc.bad {
			if _, err := defaults.With(tc.key, v); err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "private") {
				t.Fatalf("%s accepted or exposed invalid input %q: %v", tc.key, v, err)
			}
		}
	}
	valid := map[ClientSetting]string{SubscriptionUserAgent: "Fixture/custom (test)", SubscriptionTimeout: "1",
		SubscriptionHWID:    "Fixture-device=1",
		ManualDelayEndpoint: "http://[::1]:8080/probe?status=204", ManualDelayTimeout: "60"}
	p := defaults
	for key, value := range valid {
		next, err := p.With(key, " "+value+" ")
		if err != nil || next.Value(key) != value {
			t.Fatalf("invalid save %s=%q: %+v %v", key, value, next, err)
		}
		p = next
	}
	if p.DelayTimeout() != time.Minute || p.Timeout() != time.Second {
		t.Fatalf("timeouts should remain independent: %+v", p)
	}
	for key := range valid {
		next, err := p.With(key, "")
		if err != nil || next.Value(key) != "" {
			t.Fatalf("invalid reset %s: %+v %v", key, next, err)
		}
		p = next
	}
	if p != defaults {
		t.Fatalf("reset did not restore defaults: %+v", p)
	}
}

func TestManualDelayTimeoutValidatesStoredSeconds(t *testing.T) {
	for _, seconds := range []int{-1, 61} {
		_, err := (ClientSettings{ManualDelayTimeoutSeconds: seconds}).normalized()
		if err == nil {
			t.Fatalf("accepted invalid stored timeout %d", seconds)
		}
	}
	p, err := (ClientSettings{ManualDelayTimeoutSeconds: 1}).With(ManualDelayTimeout, "5")
	if err != nil || p != (ClientSettings{}) {
		t.Fatalf("explicit default was stored as an override: %+v %v", p, err)
	}
}

func TestInvalidClientSettingsAreNotOverwritten(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, Filename)
	original, err := json.Marshal(Values{Client: ClientSettings{ManualDelayURL: "http://user:private@host"}})
	testutil.NoError(t, err)
	testutil.NoError(t, os.WriteFile(f, original, 0600))
	if err := Edit(t.Context(), dir, dir, func(p *Values) error { p.Theme = ThemeLight; return nil }); err == nil {
		t.Fatal("invalid file was accepted")
	}
	raw, err := os.ReadFile(f)
	if err != nil || string(raw) != string(original) {
		t.Fatalf("invalid file overwritten: %v", err)
	}
}

func TestHWIDPreferenceSelectsAutomaticCustomOrOff(t *testing.T) {
	for value, want := range map[string]string{"": profile.MachineHWID(), "custom-device-1": "custom-device-1", "off": "", " OFF ": ""} {
		p, err := (ClientSettings{}).With(SubscriptionHWID, value)
		if err != nil || p.HWID() != want {
			t.Errorf("preference %q sends %q, want %q: %v", value, p.HWID(), want, err)
		}
	}
}
