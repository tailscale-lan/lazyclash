package sharelink

import (
	"encoding/base64"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func legacyTestEncode(raw string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func TestParseShadowsocksVariants(t *testing.T) {
	for _, tc := range []struct {
		name, link string
		want       map[string]any
	}{
		{"SIP002 URL-safe userinfo with obfs", "ss://" + legacyTestEncode("chacha20-poly1305:fixture-pass") + "@[2001:db8::1]:8388/?plugin=obfs-local%3Bobfs%3Dhttp%3Bobfs-host%3Dedge.invalid&uot=true&tfo=0#SIP002+Label", map[string]any{
			"name": "SIP002+Label", "type": "ss", "server": "2001:db8::1", "port": 8388, "cipher": "chacha20-ietf-poly1305", "password": "fixture-pass", "udp": true, "plugin": "obfs",
			"plugin-opts": map[string]any{"mode": "http", "host": "edge.invalid"}, "udp-over-tcp": true, "tfo": false,
		}},
		{"SIP002 plain userinfo with AEAD 2022", "ss://2022-blake3-aes-128-gcm:fixture%2Bpass%3D@node.invalid:443#Node%20A", map[string]any{
			"name": "Node A", "type": "ss", "server": "node.invalid", "port": 443, "cipher": "2022-blake3-aes-128-gcm", "password": "fixture+pass=", "udp": true,
		}},
		{"legacy packed authority", "ss://" + legacyTestEncode("aes-128-gcm:fixture:pass@node.invalid:8388"), map[string]any{
			"name": "node.invalid:8388", "type": "ss", "server": "node.invalid", "port": 8388, "cipher": "aes-128-gcm", "password": "fixture:pass", "udp": true,
		}},
		{"plugin escaped delimiter", "ss://aes-128-gcm:fixture-pass@node.invalid:8388/?plugin=" + url.QueryEscape(`v2ray-plugin;tls;path=/foo\;bar;host=front.invalid`), map[string]any{
			"name": "node.invalid:8388", "type": "ss", "server": "node.invalid", "port": 8388, "cipher": "aes-128-gcm", "password": "fixture-pass", "udp": true, "plugin": "v2ray-plugin",
			"plugin-opts": map[string]any{"mode": "websocket", "tls": true, "host": "front.invalid", "path": "/foo;bar"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(tc.link)
			if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0], tc.want) {
				t.Fatalf("got %#v, %v; want %#v", got, err, tc.want)
			}
		})
	}
}

func TestParseShadowsocksRWithEncodedParameters(t *testing.T) {
	blob := "2001:db8::1:443:auth_sha1_v4:aes-128-cfb:tls1.2_ticket_auth:" + legacyTestEncode("fixture-pass") +
		"/?remarks=" + legacyTestEncode("SSR Node") + "&obfsparam=" + legacyTestEncode("front.invalid") +
		"&protoparam=" + legacyTestEncode("1:fixture-auth") + "&group=" + legacyTestEncode("Local group")
	got, err := Parse("ssr://" + legacyTestEncode(blob))
	want := map[string]any{"type": "ssr", "name": "SSR Node", "server": "2001:db8::1", "port": 443, "password": "fixture-pass",
		"protocol": "auth_sha1_v4", "cipher": "aes-128-cfb", "obfs": "tls1.2_ticket_auth", "obfs-param": "front.invalid", "protocol-param": "1:fixture-auth", "udp": true}
	if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Fatalf("got %#v, %v; want %#v", got, err, want)
	}
}

func TestParseVMessVariants(t *testing.T) {
	const uuid = "00112233-4455-4677-8899-aabbccddeeff"
	json := `{"v":"2","ps":"VMess JSON","add":"[2001:db8::2]","port":443,"id":"` + uuid + `","aid":"0","scy":"auto","net":"ws","type":"none","host":"front.invalid","path":"/test","tls":"tls","sni":"sni.invalid","alpn":"h2,http/1.1","packetEncoding":"packet","fp":"chrome","allowInsecure":false}`
	got, err := Parse("vmess://" + legacyTestEncode(json) + "\nvmess://" + legacyTestEncode("auto:"+uuid+"@server.invalid:443") + "?obfs=wss&packetEncoding=none#Alt")
	if err != nil || len(got) != 2 {
		t.Fatalf("got %#v, %v", got, err)
	}
	want := map[string]any{"type": "vmess", "name": "VMess JSON", "server": "2001:db8::2", "port": 443,
		"uuid": uuid, "alterId": 0, "cipher": "auto", "udp": true, "tls": true, "servername": "sni.invalid", "client-fingerprint": "chrome",
		"alpn": []string{"h2", "http/1.1"}, "packet-encoding": "packetaddr", "skip-cert-verify": false, "network": "ws", "ws-opts": map[string]any{"path": "/test", "headers": map[string]any{"Host": "front.invalid"}}}
	if !reflect.DeepEqual(got[0], want) {
		t.Fatalf("got %#v; want %#v", got[0], want)
	}
	if got[1]["tls"] != true || got[1]["network"] != "ws" || got[1]["uuid"] != uuid || got[1]["name"] != "Alt" || got[1]["packet-encoding"] != nil {
		t.Fatalf("compact VMess lost fields: %#v", got[1])
	}
}

func TestParseLegacyRejectsPartialBatchAndRedactsSecrets(t *testing.T) {
	const secret = "fixture-not-logged"
	const uuid = "00112233-4455-4677-8899-aabbccddeeff"
	for _, tc := range []struct{ link, kind string }{
		{"ss://aes-128-gcm:" + secret + "@node.invalid:8388?plugin=unsupported", "option"},
		{"ss://aes-128-gcm:" + secret + "@node.invalid:8388?udp=true&udp=false", "invalid"},
		{"ss://aes-128-gcm:" + secret + "@node.invalid:65536", "invalid"},
		{"ssr://" + legacyTestEncode("node.invalid:8388:origin:aes-128-cfb:plain:"+legacyTestEncode(secret)+"/?obfsparam=!!"), "invalid"},
		{"vmess://" + legacyTestEncode(`{"add":"node.invalid","port":"8443","id":"`+uuid+`","net":"made-up","ps":"`+secret+`"}`), "option"},
		{"vmess://" + legacyTestEncode(`{"add":"node.invalid","port":"8443","id":"`+uuid+`","id":"`+secret+`"}`), "invalid"},
		{"vmess://" + legacyTestEncode(`{"add":"node.invalid","port":443,"id":"`+uuid+`","unknown":"`+secret+`"}`), "option"},
	} {
		got, err := Parse("socks5://node.invalid:1080\n\n" + tc.link)
		var lineErr *LineError
		if got != nil || !errors.As(err, &lineErr) || lineErr.Line != 3 || lineErr.Kind != tc.kind || strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "node.invalid") {
			t.Fatalf("expected redacted line 3 %q failure, got %#v, %v", tc.kind, got, err)
		}
	}
}

func TestParseVMessTransportOptions(t *testing.T) {
	const base = `{"add":"node.invalid","port":443,"id":"00112233-4455-4677-8899-aabbccddeeff",`
	for _, tc := range []struct {
		options, network, key string
		want                  map[string]any
	}{
		{`"net":"grpc","type":"gun","serviceName":"Tunnel"}`, "grpc", "grpc-opts", map[string]any{"grpc-service-name": "Tunnel"}},
		{`"net":"h2","host":"one.invalid,two.invalid","path":"/h2"}`, "h2", "h2-opts", map[string]any{"host": []string{"one.invalid", "two.invalid"}, "path": "/h2"}},
		{`"net":"tcp","type":"http","host":"one.invalid,two.invalid","path":"/a,/b"}`, "http", "http-opts", map[string]any{"headers": map[string]any{"Host": []string{"one.invalid", "two.invalid"}}, "path": []string{"/a", "/b"}}},
		{`"net":"httpupgrade","host":"front.invalid","path":"/upgrade"}`, "ws", "ws-opts", map[string]any{"headers": map[string]any{"Host": "front.invalid"}, "path": "/upgrade", "v2ray-http-upgrade": true}},
	} {
		t.Run(tc.key, func(t *testing.T) {
			got, err := Parse("vmess://" + legacyTestEncode(base+tc.options))
			if err != nil || len(got) != 1 || got[0]["network"] != tc.network || !reflect.DeepEqual(got[0][tc.key], tc.want) {
				t.Fatalf("expected transport %s %#v, got %#v, %v", tc.network, tc.want, got, err)
			}
		})
	}
}
