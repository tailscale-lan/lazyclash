package sharelink

import (
	"encoding/base64"
	"errors"
	"reflect"
	"strings"
	"testing"
)

const syntheticUUID = "00000000-0000-4000-8000-000000000001"
const syntheticPublicKey = "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA"

func TestVLESSRealityOptions(t *testing.T) {
	link := "VLESS://" + syntheticUUID + "@[2001:db8::1]:443?type=tcp&security=reality&sni=edge.example.invalid" +
		"&fp=chrome&flow=xtls-rprx-vision&pbk=" + syntheticPublicKey + "&sid=0123456789abcdef&spx=%2F&support-x25519mlkem768=false&packetEncoding=packet#%E6%B5%8B%E8%AF%95"
	nodes, err := Parse(link)
	want := map[string]any{
		"name": "测试", "type": "vless", "server": "2001:db8::1", "port": 443,
		"uuid": syntheticUUID, "tls": true, "servername": "edge.example.invalid", "client-fingerprint": "chrome",
		"flow": "xtls-rprx-vision", "network": "tcp", "packet-encoding": "packetaddr",
		"reality-opts": map[string]any{"public-key": syntheticPublicKey, "short-id": "0123456789abcdef", "support-x25519mlkem768": false},
	}
	if err != nil || !reflect.DeepEqual(nodes, []map[string]any{want}) {
		t.Fatalf("incorrect synthetic REALITY conversion: %v %v", nodes, err)
	}
	withoutPacket := strings.Replace(link, "packetEncoding=packet", "packetEncoding=none", 1)
	nodes, err = Parse(withoutPacket)
	want["packet-encoding"] = "none"
	if err != nil || !reflect.DeepEqual(nodes, []map[string]any{want}) {
		t.Fatalf("none packet encoding should be visible in the converted entry: %v %v", nodes, err)
	}
}

func TestURLTransports(t *testing.T) {
	vless := "vless://" + syntheticUUID + "@example.invalid:443?"
	for _, tc := range []struct {
		name string
		link string
		key  string
		want any
	}{
		{"vless websocket", vless + "security=tls&type=ws&host=ws.example.invalid&path=%2Fws&ed=64&eh=Early", "ws-opts", map[string]any{"headers": map[string]string{"Host": "ws.example.invalid"}, "path": "/ws", "max-early-data": 64, "early-data-header-name": "Early"}},
		{"vless xhttp", vless + "security=tls&type=splithttp&host=x.example.invalid&path=%2Fx&mode=stream-up", "xhttp-opts", map[string]any{"host": "x.example.invalid", "path": "/x", "mode": "stream-up"}},
		{"vless http header", vless + "type=tcp&headerType=http&host=two.example.invalid%2Cone.example.invalid&path=%2Fa", "http-opts", map[string]any{"headers": map[string][]string{"Host": {"two.example.invalid", "one.example.invalid"}}, "path": []string{"/a"}}},
		{"vless h2", vless + "type=h2&host=two.example.invalid%2Cone.example.invalid&path=%2Fh2", "h2-opts", map[string]any{"host": []string{"two.example.invalid", "one.example.invalid"}, "path": "/h2"}},
		{"trojan grpc", "trojan://synthetic%3Asecret@example.invalid?type=grpc&sni=tls.example.invalid&serviceName=fixture", "grpc-opts", map[string]any{"grpc-service-name": "fixture"}},
		{"trojan SS", "trojan://synthetic@example.invalid:443?encryption=ss%3Baes-128-gcm%3Bexample", "ss-opts", map[string]any{"enabled": true, "method": "aes-128-gcm", "password": "example"}},
		{"socks alias", "socks://example.invalid?udp=1", "udp", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nodes, err := Parse(tc.link)
			if err != nil || len(nodes) != 1 || !reflect.DeepEqual(nodes[0][tc.key], tc.want) {
				t.Fatalf("bad synthetic link options: %v %v", nodes, err)
			}
		})
	}
}

func TestBatchedForwardProxyLinks(t *testing.T) {
	links := "\r\nHTTPS://fixture%40user:fixture%3Asecret@example.invalid:8443/#Proxy+One\r\n\r\n" +
		"socks5://[2001:db8::5]:1080#Proxy%20Two\r\n"
	want := []map[string]any{
		{"name": "Proxy+One", "type": "http", "server": "example.invalid", "port": 8443, "tls": true, "username": "fixture@user", "password": "fixture:secret"},
		{"name": "Proxy Two", "type": "socks5", "server": "2001:db8::5", "port": 1080},
	}
	for _, input := range []string{
		links, base64.StdEncoding.EncodeToString([]byte(links)), base64.RawURLEncoding.EncodeToString([]byte(links)),
	} {
		nodes, err := Parse(input)
		if err != nil || !reflect.DeepEqual(nodes, want) {
			t.Fatalf("bad synthetic proxy batch: %v %v", nodes, err)
		}
	}
}

func TestRejectBadLinkWithoutReturningAnyEntriesOrInput(t *testing.T) {
	const marker = "redaction-fixture"
	const good = "http://example.invalid:8080#Fixture"
	for _, tc := range []struct {
		link, kind string
	}{
		{"unknown://" + marker + "@example.invalid:443", "scheme"},
		{"http://" + marker + "@example.invalid", "invalid"},
		{"http://" + marker + "@example.invalid:0", "invalid"},
		{"http://" + marker + "@[example.invalid]:8080", "invalid"},
		{"https://" + marker + "@example.invalid:443?tls=0", "option"},
		{"http://" + marker + "@example.invalid:8080?unexpected=1", "option"},
		{"trojan://" + marker + "@example.invalid:443?sni=a.example.invalid&SNI=b.example.invalid", "invalid"},
		{"vless://" + syntheticUUID + "@example.invalid:443?security=reality&pbk=" + marker, "invalid"},
		{"vless://" + syntheticUUID + "@example.invalid:443?security=reality&pbk=" + syntheticPublicKey + "&sid=012", "invalid"},
		{"vless://" + syntheticUUID + "@example.invalid:443?security=reality&pbk=" + syntheticPublicKey + "&spx=" + marker, "option"},
	} {
		batch := good + "\n\n" + tc.link
		for _, input := range []string{batch, base64.RawStdEncoding.EncodeToString([]byte(batch))} {
			nodes, err := Parse(input)
			var diagnostic *LineError
			if nodes != nil || !errors.As(err, &diagnostic) || diagnostic.Line != 3 || diagnostic.Kind != tc.kind {
				t.Fatalf("expected atomic %s failure on line 3; got %v entries and %v", tc.kind, len(nodes), err)
			}
			if strings.Contains(err.Error(), marker) || strings.Contains(err.Error(), "example.invalid") || strings.Contains(err.Error(), syntheticPublicKey) {
				t.Fatal("diagnostic exposes input")
			}
		}
	}
	var diagnostic *LineError
	if nodes, err := Parse(" \r\n\t"); nodes != nil || !errors.As(err, &diagnostic) || diagnostic.Kind != "empty" {
		t.Fatalf("expected typed empty error, got %v", err)
	}
}

func TestPackedVLESSAuthority(t *testing.T) {
	link := "vless://" + base64.RawURLEncoding.EncodeToString([]byte("none:"+syntheticUUID+"@example.invalid:443")) + "?type=sw&tls=1&path=%2Fexample#Packed"
	nodes, err := Parse(link)
	if err != nil || len(nodes) != 1 || nodes[0]["name"] != "Packed" || nodes[0]["uuid"] != syntheticUUID || nodes[0]["tls"] != true || nodes[0]["network"] != "ws" {
		t.Fatalf("packed VLESS authority was not preserved: %v %v", nodes, err)
	}
}

func FuzzParse(f *testing.F) {
	for _, input := range []string{
		"", "http://example.invalid:80", "socks5://[2001:db8::1]:1080", "vless://" + syntheticUUID + "@example.invalid:443?security=reality&pbk=" + syntheticPublicKey,
		"trojan://sample@example.invalid:443?type=ws&path=%2F", "foo://x", "vmess://", "ss://", "ssr://", "tuic://", "wg://",
	} {
		f.Add(input)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		entries, err := Parse(raw)
		if err == nil {
			if len(entries) == 0 {
				t.Fatal("empty success")
			}
			return
		}
		var lineError *LineError
		if entries != nil || !errors.As(err, &lineError) {
			t.Fatal("link parse failure was not atomic and typed")
		}
	})
}
