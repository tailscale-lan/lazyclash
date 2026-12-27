package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/testutil"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func fixtureClient(t *testing.T, status int, headers http.Header, body string) *http.Client {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet || req.URL.Path != "/repos/tailscale-lan/lazyclash/releases/latest" ||
			req.Header.Get("Authorization") != "" || req.UserAgent() != "lazyclash" ||
			req.Header.Get("Accept") != "application/vnd.github+json" || req.URL.RawQuery != "" {
			t.Error("unexpected request for public release metadata")
		}
		for name, values := range headers {
			for _, value := range values {
				w.Header().Add(name, value)
			}
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	client := server.Client()
	base := client.Transport
	client.Transport = transportFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != endpoint || req.URL.Scheme != "https" {
			t.Fatal("request outside the official HTTPS endpoint")
		}
		req = req.Clone(req.Context())
		req.URL.Host = strings.TrimPrefix(server.URL, "https://")
		return base.RoundTrip(req)
	})
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client.Timeout = time.Second
	return client
}

func TestStableVersions(t *testing.T) {
	for _, test := range []struct {
		local, remote string
		want          Status
	}{
		{"v1.9.0", "v1.10.0", Newer},
		{"1.10.1", "v1.10.0", Ahead},
		{"1.10.0+local.01", "v1.10.0+github", Current},
		{"v99999999999999999999.0.0", "v100000000000000000000.0.0", Newer},
		{"dev", "v1.0.0", NotComparable},
		{"v1.0.0", "1.1.0-beta", NotComparable},
		{"v1.0.0", "v1.1", NotComparable},
		{"v1.0.0", "v1.01.0", NotComparable},
		{"v1.0.0", "v1.1.0+foo..bar", NotComparable},
		{"v1.0.0", "v1.1.0+\r\n", NotComparable},
		{"v1.0.0", "v1.1.0/path", NotComparable},
	} {
		if got := compareStable(test.local, test.remote); got != test.want {
			t.Errorf("%q vs %q: got %v, want %v", test.local, test.remote, got, test.want)
		}
	}
}

func TestClientCheckUsesOfficialTagAndSafeShortNotes(t *testing.T) {
	raw, err := json.Marshal(map[string]any{
		"tag_name": "v1.1.0", "html_url": "https://malicious.invalid/from-response",
		"body": "Highlights\r\n\x1b[2J- 新功能\x1b]52;c;ZmFrZQ==\a\u009b\x07\x00\u202E\n\n" +
			"- <b>plain text</b>\tstill plain\n" + strings.Repeat("字", 800),
	})
	testutil.NoError(t, err)
	got := check(t.Context(), "v1.0.0", endpoint, fixtureClient(t, http.StatusOK, nil, string(raw)))
	if got.Status != Newer || got.Latest != "v1.1.0" ||
		got.URL != "https://github.com/tailscale-lan/lazyclash/releases/tag/v1.1.0" {
		t.Fatalf("unexpected release: %+v", got)
	}
	if !strings.HasPrefix(got.Notes, "Highlights\n- 新功能\n- <b>plain text</b> still plain\n") ||
		!strings.HasSuffix(got.Notes, "…") || strings.ContainsAny(got.Notes, "\x1b\u202e") ||
		strings.Contains(got.Notes, "ZmFrZQ") {
		t.Fatalf("notes weren't cleaned and bounded: %q", got.Notes)
	}
	for _, r := range got.Notes {
		if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			t.Fatalf("terminal control remained: %q", r)
		}
	}
	lines := shortNotes(strings.Repeat("x\n", 9))
	if strings.Count(lines, "\n") != maxNoteLines-1 || !strings.HasSuffix(lines, "…") {
		t.Fatalf("line limit not reflected: %q", lines)
	}
}

func TestClientCheckStatus(t *testing.T) {
	for _, test := range []struct {
		name    string
		status  int
		headers http.Header
		body    string
		want    Status
	}{
		{"equal", 200, nil, `{"tag_name":"1.0.0+build"}`, Current},
		{"ahead", 200, nil, `{"tag_name":"v0.9.9"}`, Ahead},
		{"not published", 404, nil, "Not found", NoStableRelease},
		{"throttled", 429, nil, "", RateLimited},
		{"GitHub throttled", 403, http.Header{"X-Ratelimit-Remaining": {"0"}}, "", RateLimited},
		{"GitHub retry later", 403, http.Header{"Retry-After": {"15"}}, "", RateLimited},
		{"forbidden", 403, nil, "", Unavailable},
		{"transient", 503, nil, "", Unavailable},
		{"redirect", 302, http.Header{"Location": {"https://example.invalid/"}}, "", Unavailable},
		{"pre-release flag", 200, nil, `{"tag_name":"v1.1.0","prerelease":true}`, Malformed},
		{"pre-release tag", 200, nil, `{"tag_name":"v1.1.0-rc.1"}`, Malformed},
		{"draft", 200, nil, `{"tag_name":"v1.1.0","draft":true}`, Malformed},
		{"bad JSON", 200, nil, `{"tag_name":`, Malformed},
		{"trailing data", 200, nil, `{"tag_name":"v1.1.0"} { }`, Malformed},
		{"unversioned", 200, nil, `{}`, Malformed},
		{"oversize", 200, nil, strings.Repeat(" ", maxResponse+1), Malformed},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := check(t.Context(), "v1.0.0", endpoint, fixtureClient(t, test.status, test.headers, test.body))
			if got.Status != test.want || got.Notes != "" || got.URL != "" {
				t.Fatalf("got %+v, expected only status %v", got, test.want)
			}
		})
	}
}

func TestCheckDevDoesNotContactNetwork(t *testing.T) {
	for _, local := range []string{"dev", "unknown", "v1.0.0-rc.1", ""} {
		if got := Check(nil, local, download.Config{}); got.Status != NotComparable {
			t.Fatalf("%q: dev/unknown build got %+v", local, got)
		}
	}
}

func TestCheckNetworkFailureAndCancellation(t *testing.T) {
	netErr := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("network fixture")
	})}
	if got := check(t.Context(), "v1.0.0", endpoint, netErr); got.Status != Unavailable {
		t.Fatalf("network error rendered as %+v", got)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	local := fixtureClient(t, http.StatusOK, nil, `{"tag_name":"v2.0.0"}`)
	if got := check(ctx, "v1.0.0", endpoint, local); got.Status != Unavailable {
		t.Fatalf("canceled check rendered as %+v", got)
	}
}

func TestCheckThroughAcceleratorKeepsOfficialLink(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.RequestURI != "/proxy/"+endpoint || r.Header.Get("Authorization") != "" {
			t.Error("expected only the public release metadata request")
		}
		_, _ = io.WriteString(w, `{"tag_name":"v2.0.0","html_url":"https://mirror.invalid/"}`)
	}))
	defer server.Close()
	cfg := download.Config{Method: download.MethodAccelerated, Prefix: server.URL + "/proxy"}
	got := Check(t.Context(), "v1.0.0", cfg)
	if got.Status != Newer || got.URL != releasePage+"v2.0.0" {
		t.Fatalf("unexpected accelerated result: %+v", got)
	}
}

func TestAcceleratorFailureDoesNotClaimNoReleaseOrFollowRedirects(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusFound} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/unexpected" {
					t.Error("followed accelerator redirect")
				}
				w.Header().Set("Location", "/unexpected")
				w.WriteHeader(status)
			}))
			defer server.Close()
			cfg := download.Config{Method: download.MethodAccelerated, Prefix: server.URL}
			if got := Check(t.Context(), "v1.0.0", cfg); got.Status != Unavailable {
				t.Fatalf("unexpected accelerator failure result: %+v", got)
			}
		})
	}
}

func TestCheckRespectsSelectedProxy(t *testing.T) {
	for _, method := range []string{download.MethodProxy, download.MethodEnvironment} {
		t.Run(method, func(t *testing.T) {
			var requests atomic.Int32
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Method != http.MethodConnect || r.Host != "api.github.com:443" {
					t.Error("unexpected proxy destination")
				}
				w.WriteHeader(http.StatusForbidden)
			}))
			defer proxy.Close()
			t.Setenv("NO_PROXY", "")
			t.Setenv("no_proxy", "")
			t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
			cfg := download.Config{Method: method}
			if method == download.MethodEnvironment {
				t.Setenv("HTTPS_PROXY", proxy.URL)
			} else {
				cfg.ProxyURL = proxy.URL
			}
			if got := Check(t.Context(), "v1.0.0", cfg); got.Status != Unavailable || requests.Load() != 1 {
				t.Fatalf("proxy failure: got %+v after %d requests", got, requests.Load())
			}
		})
	}
}

func TestClientReleaseNotesByLanguage(t *testing.T) {
	const command = "升级前请执行以下命令：\nlazyclash off --stop\n完成后重新打开客户端。"
	const example = "- 升级步骤\nhttps://example.org/guide\n```sh\n# English\nlazyclash upgrade\n```"
	for _, tc := range []struct{ name, body, zh, en string }{
		{"unlabelled", "- 支持 Mihomo 和 Nerd Fonts。\r\n\r\n- Support Mihomo and Nerd Fonts.", "- 支持 Mihomo 和 Nerd Fonts。", "- Support Mihomo and Nerd Fonts."},
		{"headings", "### 首次发布\n管理 Mihomo。\n### Initial release\nManage Mihomo.", "### 首次发布\n管理 Mihomo。", "### Initial release\nManage Mihomo."},
		{"explicit sections", "### English\n- Rename 中文 to Chinese\n### 简体中文\n- 执行以下命令\nlazyclash upgrade", "- 执行以下命令\nlazyclash upgrade", "- Rename 中文 to Chinese"},
		{"only Chinese", "修复代理设置。", "修复代理设置。", "修复代理设置。"},
		{"only English", "### English\nFix downloads.", "Fix downloads.", "Fix downloads."},
		{"command in Chinese prose", strings.ReplaceAll(command, "\n", "\n\n"), command, command},
		{"unlabelled example", example, example, example},
		{"example before translation", example + "\n- Upgrade instructions\nhttps://example.org/en", example, "- Upgrade instructions\nhttps://example.org/en"},
		{"explicit section with code", "### 简体中文\n" + example + "\n### English\nUpgrade.", example, "Upgrade."},
		{"ambiguous prose", "修复问题。\nMore details.", "修复问题。\nMore details.", "修复问题。\nMore details."},
		{"links under headings", "### 首次发布\n[Docs](https://example.org)\n### Initial release\nRead this.", "### 首次发布\n[Docs](https://example.org)", "### Initial release\nRead this."},
		{"empty", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var r Result
			r.SetNotes(tc.body)
			if zh, en := r.NotesFor("zh-Hans"), r.NotesFor("en"); zh != tc.zh || en != tc.en {
				t.Fatalf("zh %q, en %q", zh, en)
			}
		})
	}
}

func TestClientReleaseNotesSelectBeforeTruncation(t *testing.T) {
	for _, prefix := range []string{strings.Repeat("- 更新\n", maxNoteLines+1), strings.Repeat("字", maxNoteRunes+1)} {
		raw, err := json.Marshal(map[string]string{
			"tag_name": "v1.1.0", "body": prefix + "\n\x1b[2J- Retry downloads\x1b]52;c;ZmFrZQ==\a\u202e",
		})
		testutil.NoError(t, err)
		r := check(t.Context(), "v1.0.0", endpoint, fixtureClient(t, http.StatusOK, nil, string(raw)))
		if !strings.HasSuffix(r.Notes, "…") || r.NotesFor("zh-Hans") != r.Notes || r.NotesFor("en") != "- Retry downloads" {
			t.Fatalf("notes lost or not sanitized: %+v", r)
		}
		out, err := json.Marshal(r)
		testutil.NoError(t, err)
		if strings.Contains(string(out), "Retry downloads") {
			t.Fatal("localized notes leaked into the CLI preview")
		}
	}
}
