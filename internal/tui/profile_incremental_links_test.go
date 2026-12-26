package tui

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"encoding/base64"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

// Synthetic inputs only: nothing in these tests connects to the node.
const realityFixtureKey = "hSDwCYkwp1R0i33ctD73Wg2_Og0mOBr066SpjqqbTmo"
const realityFixtureLink = "vless://00000000-0000-4000-8000-000000000001@node.example.invalid:443?type=tcp&security=reality&sni=peer.example.invalid&fp=chrome&flow=xtls-rprx-vision&pbk=" + realityFixtureKey + "&sid=0123456789abcdef&packetEncoding=none#Reality%20fixture"

func TestNodeShareLinksStartWithoutTitle(t *testing.T) {
	for _, tc := range []struct {
		lang, title   string
		width, height int
		roomy         bool
	}{
		{i18n.Chinese, "节点链接", 40, 18, false},
		{i18n.English, "Node URIs", 50, 24, true},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			m.locale = i18n.New(tc.lang)
			cmd := m.openProfileCustomizationPage(backend.snapshot.Applied, "", "proxies")
			m.finishCustomization(t, cmd)
			m.profileDialogs.customization.Editor.Area(overrides.LinksID).SetValue("socks5://127.0.0.1:1080#Fixture")
			block := m.overrideView().FormBlock(tc.width, tc.height, tc.roomy)
			if len(block.Targets) == 0 || block.Targets[0].ID != overrides.LinksID || block.Targets[0].Y != 0 {
				t.Fatalf("node link input must start on the first line: %#v", block.Targets)
			}
			if line := ansi.Strip(block.Lines[0]); !strings.Contains(line, "socks5://") || strings.Contains(line, tc.title) {
				t.Fatalf("first line must contain the link, not a title: %q", line)
			}
			if line := ansi.Strip(block.Lines[block.Targets[0].H]); !strings.Contains(line, m.incrementalLabel("links_hint")) {
				t.Fatalf("missing format hint immediately below node links: %q", line)
			}
		})
	}
}

func TestNodeShareLinksPreviewThenSave(t *testing.T) {
	for _, tc := range []struct {
		lang          string
		width, height int
		button        string
		prepend       bool
		errorSnippet  string
	}{
		{i18n.Chinese, 80, 24, overrides.PrependID, true, "第 2 行"},
		{i18n.English, 120, 32, overrides.AppendID, false, "line 2"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			m.locale = i18n.New(tc.lang)
			cmd := m.openProfileCustomizationPage(backend.snapshot.Applied, "", "proxies")
			m.finishCustomization(t, cmd)
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			m, _ = clickTarget(t, m, overrides.LinksID)
			m, _ = update(m, tea.PasteMsg{Content: realityFixtureLink + "\nunknown://secret-marker@host.example.invalid:443"})
			m, cmd = clickTarget(t, m, tc.button)
			c := &m.profileDialogs.customization
			if cmd != nil || len(c.Draft.Edits.Proxies) != 0 || !strings.Contains(m.failure, tc.errorSnippet) ||
				strings.Contains(m.failure, "secret-marker") || m.profileDialogs.customization.Page.Focus != overrides.LinksID {
				t.Fatalf("invalid mixed batch should add nothing, return focus and redact credentials: %q", m.failure)
			}
			m.profileDialogs.customization.Editor.Area(overrides.LinksID).Reset()
			m, _ = update(m, tea.PasteMsg{Content: realityFixtureLink + "\nsocks5://127.0.0.1:1080#Second%20fixture"})
			m.clickCustomization(t, tc.button)
			c = &m.profileDialogs.customization
			additions := c.Draft.Edits.Proxies
			if len(additions) != 2 || backend.saveCount != 0 || additions[0].Name != "Reality fixture" ||
				additions[1].Name != "Second fixture" || additions[0].Prepend != tc.prepend || additions[1].Prepend != tc.prepend {
				t.Fatalf("preview lost the links, their order or placement, or persisted too early (%d edits, %d saves)", len(additions), backend.saveCount)
			}
			node := additions[0].Fields
			opts, _ := node["reality-opts"].(map[string]any)
			if node["type"] != "vless" || node["tls"] != true || node["flow"] != "xtls-rprx-vision" ||
				node["servername"] != "peer.example.invalid" || node["client-fingerprint"] != "chrome" ||
				opts["public-key"] != realityFixtureKey || opts["short-id"] != "0123456789abcdef" {
				t.Fatal("draft did not preserve the VLESS and Reality fields")
			}
			if node["xudp"] == true || node["packet-addr"] == true ||
				(node["packet-encoding"] != nil && node["packet-encoding"] != "" && node["packet-encoding"] != "none") {
				t.Fatal("packetEncoding=none must not enable packet encoding")
			}
			m.clickCustomization(t, overrides.SaveID)
			if m.profileDialogs.customization.Dirty || backend.saveCount != 1 || len(backend.saved.Edits.Proxies) != 2 {
				t.Fatal("confirmed save failed to persist the previewed nodes")
			}
		})
	}
}

func TestNodeShareLinkMihomoIntegration(t *testing.T) {
	bin := os.Getenv("LAZYCLASH_TEST_MIHOMO")
	if bin == "" {
		t.Skip("set LAZYCLASH_TEST_MIHOMO to a real Mihomo binary")
	}
	pack := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	private := url.PathEscape(base64.StdEncoding.EncodeToString([]byte(strings.Repeat("a", 32))))
	public := url.QueryEscape(base64.StdEncoding.EncodeToString([]byte(strings.Repeat("b", 32))))
	for _, tc := range []struct{ kind, link string }{
		{"socks5", "socks5://192.0.2.1:1080#SOCKS"},
		{"http", "https://fixture:pass@node.example.invalid:443#HTTPS"},
		{"ss", "ss://aes-128-gcm:fixture-pass@ss.example.invalid:8388#SS"},
		{"ssr", "ssr://" + pack("ssr.example.invalid:8388:auth_sha1_v4:chacha20-ietf:tls1.2_ticket_auth:"+pack("fixture-pass")+"/?remarks="+pack("SSR"))},
		{"vmess", "vmess://" + pack(`{"v":"2","ps":"VMess","add":"node.example.invalid","port":"8443","id":"00112233-4455-4677-8899-aabbccddeeff","aid":"0","scy":"auto","net":"tcp","type":"none"}`)},
		{"vless", realityFixtureLink},
		{"trojan", "trojan://fixture-pass@node.example.invalid:443?sni=peer.example.invalid#Trojan"},
		{"hysteria", "hysteria://node.example.invalid:443?auth=fixture-auth&upmbps=15&downmbps=20#HY1"},
		{"hysteria2", "hy2://fixture-auth@node.example.invalid:443?obfs=salamander&obfs-password=fixture-obfs#HY2"},
		{"tuic", "tuic://11111111-1111-4111-8111-111111111111:fixture-pass@node.example.invalid:443#TUIC"},
		{"wireguard", "wg://" + private + "@192.0.2.1:51820?address=192.0.2.2&publickey=" + public + "#WG"},
		{"anytls", "anytls://fixture-pass@node.example.invalid:443?fp=chrome#AnyTLS"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			workspace := overrides.NewWorkspace(nil, "proxies", "")
			workspace.Draft.Token = "loaded"
			addition, err := workspace.PrepareAddition(overrides.NewForm(), tc.link, false)
			testutil.NoError(t, err)
			node := addition.Edits.Proxies[0].Fields
			name, _ := node["name"].(string)
			if node["type"] != tc.kind || name == "" {
				t.Fatal("converter did not produce the expected Mihomo node")
			}
			draft := buildCustomizationFixture(app.ProfileCustomization{Edits: addition.Edits})
			if draft.BuildError != nil {
				t.Fatal(draft.BuildError)
			}
			dir := t.TempDir()
			config := filepath.Join(dir, "config.yaml")
			testutil.NoError(t, os.WriteFile(config, draft.Effective, 0600))
			testutil.NoError(t, mihomo.Validate(t.Context(), bin, config, dir))
		})
	}
}
