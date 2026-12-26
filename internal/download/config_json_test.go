package download

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"encoding/json"
	"testing"
)

func TestConfigDecodesCurrentDownloadSettings(t *testing.T) {
	for _, cfg := range []Config{
		{},
		{Method: MethodDirect, Prefix: "https://example.invalid/gh/", ProxyURL: "http://localhost:8080"},
		{Method: MethodEnvironment},
		{Method: MethodAccelerated, Prefix: "https://example.invalid/gh/"},
		{Method: MethodProxy, ProxyURL: "http://localhost:8080"},
	} {
		raw, err := json.Marshal(cfg)
		testutil.NoError(t, err)
		var got Config
		if err := json.Unmarshal(raw, &got); err != nil || got != cfg {
			t.Fatalf("decode current settings: got %+v; want %+v; err %v", got, cfg, err)
		}
	}
	var empty Config
	if err := json.Unmarshal([]byte("{}"), &empty); err != nil || empty.Normalized().Method != MethodDirect {
		t.Fatalf("empty settings should select direct: %+v, %v", empty, err)
	}
}

func TestConfigRejectsUnsupportedDownloadSettingsWithoutChangingRoute(t *testing.T) {
	for _, raw := range []string{
		`{"source":"official","proxy_mode":"none"}`,
		`{"source":"official","proxy_mode":"environment"}`,
		`{"source":"prefix","proxy_mode":"none","prefix":"https://example.invalid/gh/"}`,
		`{"method":"direct","mirror":""}`,
		`{"method":"direct","unexpected":1}`,
		`{"proxy_url":"http://localhost:8080"}`,
		`{"prefix":"https://example.invalid/gh/"}`,
		`{"method":42}`, `[]`, `null`,
	} {
		want := Config{Method: MethodEnvironment}
		got := want
		if err := json.Unmarshal([]byte(raw), &got); err == nil || got != want {
			t.Fatalf("invalid settings %s: got %+v, err %v", raw, got, err)
		}
	}
}
