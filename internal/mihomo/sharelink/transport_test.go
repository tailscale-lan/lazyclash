package sharelink

import (
	"encoding/base64"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestParseTransportProtocols(t *testing.T) {
	const fixtureUUID = "11111111-1111-4111-8111-111111111111"
	privateKey := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("a", 32)))
	publicKey := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("b", 32)))
	cases := []struct {
		name, link string
		fields     map[string]any
	}{
		{"Hysteria v1", "hysteria://hy.example?auth=fixture-auth&protocol=wechat-video&upmbps=15&down=20%20Mbps&mport=443%2C13000-13002&obfsParam=fixture-obfs&peer=hy.example&insecure=0#HY1", map[string]any{"name": "HY1", "type": "hysteria", "server": "hy.example", "port": 443, "auth-str": "fixture-auth", "protocol": "wechat-video", "up": "15", "down": "20 Mbps", "ports": "443,13000-13002", "obfs": "fixture-obfs", "sni": "hy.example", "skip-cert-verify": false}},
		{"Hysteria2 authority hopping", "hy2://fixture:pass%40word@[2001:db8::1]:443,10000-10003?obfs=salamander&obfs-password=fixture-obfs&alpn=h3&sni=hy2.example#HY2", map[string]any{"name": "HY2", "type": "hysteria2", "server": "2001:db8::1", "port": 443, "ports": "443,10000-10003", "password": "fixture:pass@word", "obfs": "salamander", "obfs-password": "fixture-obfs", "alpn": []string{"h3"}, "sni": "hy2.example"}},
		{"Hysteria2 long alias", "hysteria2://fixture@hy2.example?pinSHA256=" + strings.Repeat("AB:", 31) + "AB#HY2-full", map[string]any{"name": "HY2-full", "type": "hysteria2", "server": "hy2.example", "port": 443, "password": "fixture", "fingerprint": strings.Repeat("ab", 32)}},
		{"TUIC v5", "tuic://" + fixtureUUID + ":fixture%3Apass@[2001:db8::2]?alpn=h3&disable-sni&congestion-controller=bbr&udp-relay-mode=native&heartbeat-interval=10000#TUIC5", map[string]any{"name": "TUIC5", "type": "tuic", "server": "2001:db8::2", "port": 443, "uuid": fixtureUUID, "password": "fixture:pass", "alpn": []string{"h3"}, "disable-sni": true, "congestion-controller": "bbr", "udp-relay-mode": "native", "heartbeat-interval": 10000}},
		{"TUIC v4", "tuic://fixture-token@tuic.example#TUIC4", map[string]any{"name": "TUIC4", "type": "tuic", "server": "tuic.example", "port": 443, "token": "fixture-token"}},
		{"AnyTLS", "anytls://source-user:fixture%40secret@anytls.example?fp=chrome&alpn=h2,http%2F1.1&idle-session-check-interval=25&min-idle-session=0&udp=0#AnyTLS", map[string]any{"name": "AnyTLS", "type": "anytls", "server": "anytls.example", "port": 443, "password": "fixture@secret", "client-fingerprint": "chrome", "alpn": []string{"h2", "http/1.1"}, "idle-session-check-interval": 25, "min-idle-session": 0, "udp": false}},
		{"WireGuard single peer", "wg://" + url.PathEscape(privateKey) + "@wg.example:51820?address=192.0.2.1%2F24%2C2001%3Adb8%3A%3A10%2F64&publickey=" + url.QueryEscape(publicKey) + "&allowed-ips=192.0.2.0%2F24%2C2001%3Adb8%3A%3A%2F64&reserved=0,1,255&mtu=1280&remote-dns-resolve=1&dns=192.0.2.53#WG", map[string]any{"name": "WG", "type": "wireguard", "ip": "192.0.2.1/24", "ipv6": "2001:db8::10/64", "private-key": privateKey, "mtu": 1280, "udp": true, "remote-dns-resolve": true, "dns": []string{"192.0.2.53"}, "peers": []map[string]any{{"server": "wg.example", "port": 51820, "public-key": publicKey, "allowed-ips": []string{"192.0.2.0/24", "2001:db8::/64"}, "reserved": []int{0, 1, 255}}}}},
		{"WireGuard unpadded key", "wireguard://" + strings.TrimRight(privateKey, "=") + "@wg.example:51820?address=192.0.2.1&public-key=" + url.QueryEscape(strings.TrimRight(publicKey, "=")) + "#WG-long", map[string]any{"name": "WG-long", "type": "wireguard", "server": "wg.example", "port": 51820, "ip": "192.0.2.1", "private-key": privateKey, "public-key": publicKey, "udp": true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(tc.link)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if !reflect.DeepEqual(got, []map[string]any{tc.fields}) {
				t.Fatalf("got %#v; want %#v", got, tc.fields)
			}
		})
	}
}

func TestParseTransportOptionsFailClosed(t *testing.T) {
	valid := "hy2://fixture@hy2.example#Good"
	for _, tc := range []struct{ link, reason string }{
		{"hysteria://hy.example?upmbps=10", "invalid"},
		{"hysteria://hy.example?upmbps=10&downmbps=20&ca=%2Ffixture.pem", "option"},
		{"hysteria2://fixture@hy2.example:8500-8400", "invalid"},
		{"hysteria2://fixture@hy2.example?obfs=fixture-obfs", "option"},
		{"hysteria2://fixture@hy2.example:8400-8500?mport=8400-8500", "option"},
		{"hysteria2://fixture@hy2.example?insecure=wrong", "option"},
		{"tuic://11111111-1111-4111-8111-111111111111:fixture@tuic.example?token=fixture", "option"},
		{"tuic://wrong:fixture@tuic.example", "invalid"},
		{"anytls://fixture-secret@anytls.example?security=reality", "option"},
		{"anytls://fixture-secret@anytls.example?insecure=1&skip-cert-verify=0", "option"},
		{"wg://bad@wg.example?address=192.0.2.1&publickey=bad", "option"},
	} {
		got, err := Parse(valid + "\n\n" + tc.link)
		var problem *LineError
		if got != nil || !errors.As(err, &problem) || problem.Line != 3 || problem.Kind != tc.reason {
			t.Errorf("Parse returned %#v, %v; want atomic line 3, %s", got, err, tc.reason)
		}
		if err != nil && (strings.Contains(err.Error(), "://") || strings.Contains(err.Error(), "fixture")) {
			t.Errorf("error disclosed link or credentials: %v", err)
		}
	}
}
