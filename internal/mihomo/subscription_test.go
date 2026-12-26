package mihomo

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/diag"
)

func TestNormalizeSubscriptionPreservesSourceYAML(t *testing.T) {
	// Its standard Base64 form contains both '+' and '/' and needs padding.
	raw := []byte("mode: rule\r\n#??? ~~~\r\n")
	got, err := NormalizeSubscription(raw, "text/html; charset=utf-8")
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("native YAML changed or failed: %v", err)
	}
	for _, tc := range []struct {
		name     string
		encoding *base64.Encoding
	}{
		{"standard", base64.StdEncoding}, {"standard-unpadded", base64.RawStdEncoding},
		{"url", base64.URLEncoding}, {"url-unpadded", base64.RawURLEncoding},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := tc.encoding.EncodeToString(raw)
			got, err := NormalizeSubscription([]byte(" \n"+body[:12]+"\r\n"+body[12:]+"\n"), "text/html")
			if err != nil || !bytes.Equal(got, raw) {
				t.Fatalf("wrapped YAML changed or failed: %v", err)
			}
		})
	}
}

func TestNormalizeSubscriptionReportsSafeFormatErrors(t *testing.T) {
	links := " \nSS://private@node.invalid\r\n\r\nvless://private@node.invalid#node\n"
	for _, tc := range []struct{ name, raw, code string }{
		{"node-links", links, "diagnostic.config.nodeLinks"},
		{"encoded-links", base64.RawURLEncoding.EncodeToString([]byte(links)), "diagnostic.config.nodeLinks"},
		{"web-page", "\ufeff\r\n <!dOcTyPe hTmL><title>private</title>", "diagnostic.source.webPage"},
		{"web-page-without-doctype", "<HTML lang='en'><body>private</body></HTML>", "diagnostic.source.webPage"},
		{"empty", "", "diagnostic.source.emptyResponse"},
		{"whitespace", "\ufeff \r\n\t", "diagnostic.source.emptyResponse"},
		{"encoded-whitespace", "IAo=", "diagnostic.source.emptyResponse"},
		{"plain-text", "subscription expired", "diagnostic.source.unrecognized"},
		{"plain-text-with-colons", "Error: subscription: private", "diagnostic.source.unrecognized"},
		{"plain-word", "Unauthorized", "diagnostic.source.unrecognized"},
		{"localized-text", "订阅已过期", "diagnostic.source.unrecognized"},
		{"mixed-lines", "ss://private\nerror downloading subscription\n", "diagnostic.source.unrecognized"},
		{"ordinary-url", "https://example.invalid/?token=private", "diagnostic.source.unrecognized"},
		{"malformed-envelope", "bW9kZTogcnVsZQ===private", "diagnostic.source.unrecognized"},
		{"double-envelope", base64.StdEncoding.EncodeToString([]byte(base64.StdEncoding.EncodeToString([]byte(DefaultProfile)))), "diagnostic.source.unrecognized"},
		{"duplicate-keys", "mode: rule\nmode: private", "diagnostic.config.yamlMapping"},
		{"duplicate-json-config-keys", `{"message":"extension","rules":[],"rules":["private"]}`, "diagnostic.config.yamlMapping"},
		{"duplicate-error-keys", `{"error":"one","error":"private"}`, "diagnostic.source.unrecognized"},
		{"malformed-config", "rules: [private", "diagnostic.config.yamlMapping"},
		{"multiple-documents", "mode: rule\n---\nmode: private", "diagnostic.config.yamlDocuments"},
		{"wrong-container", "proxies: private", "diagnostic.config.list"},
		{"other-core", base64.StdEncoding.EncodeToString([]byte(`{"outbounds":[{"tag":"private"}]}`)), "diagnostic.config.otherCore"},
		{"error-object", `{"message":"private"}`, "diagnostic.source.unrecognized"},
		{"error-array", `[{"error":"private"}]`, "diagnostic.source.unrecognized"},
		{"wrapped-error-object", base64.StdEncoding.EncodeToString([]byte(`{"error":"private"}`)), "diagnostic.source.unrecognized"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeSubscription([]byte(tc.raw), "text/plain")
			var d *diag.Error
			if got != nil || !errors.As(err, &d) || d.Code != tc.code || strings.Contains(err.Error(), "private") {
				t.Fatalf("wanted safe %s diagnostic, got %v", tc.code, err)
			}
		})
	}
}

func TestNormalizeSubscriptionPreservesJSONConfiguration(t *testing.T) {
	raw := []byte(`{"message":"extension","rules":["MATCH,DIRECT"]}`)
	got, err := NormalizeSubscription(raw, "application/json")
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("JSON-formatted Mihomo configuration changed or failed: %v", err)
	}
}

func TestNormalizeSubscriptionChecksSizeBeforeUnwrapping(t *testing.T) {
	body := base64.StdEncoding.AppendEncode(nil, []byte(DefaultProfile))
	body = append(body, bytes.Repeat([]byte{'\n'}, MaxConfigSize-len(body))...)
	if got, err := NormalizeSubscription(body, ""); err != nil || string(got) != DefaultProfile {
		t.Fatalf("subscription at size limit failed: %v", err)
	}
	var d *diag.Error
	if _, err := NormalizeSubscription(append(body, '\n'), ""); !errors.As(err, &d) || d.Code != "diagnostic.config.yamlSize" {
		t.Fatalf("oversized encoded subscription returned %v", err)
	}
}
