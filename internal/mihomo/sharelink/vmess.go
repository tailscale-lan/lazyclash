package sharelink

import (
	"encoding/json"
	"io"
	"net/url"
	"strconv"
	"strings"
)

func readVMessJSON(raw string) (linkFields, bool) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return linkFields{}, false
	}
	f := linkFields{values: make(map[string]string)}
	for decoder.More() {
		key, err := decoder.Token()
		s, ok := key.(string)
		if err != nil || !ok {
			return linkFields{}, false
		}
		if _, exists := f.values[s]; exists {
			return linkFields{}, false
		}
		var field any
		if decoder.Decode(&field) != nil {
			return linkFields{}, false
		}
		switch value := field.(type) {
		case string:
			if !validText(value) {
				return linkFields{}, false
			}
			f.values[s] = value
		case json.Number:
			f.values[s] = value.String()
		case bool:
			f.values[s] = strconv.FormatBool(value)
		case nil:
			f.values[s] = ""
		default:
			return linkFields{}, false
		}
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') {
		return linkFields{}, false
	}
	_, err := decoder.Token()
	return f, err == io.EOF
}

func parseVMess(raw string) (map[string]any, string) {
	body, fragment, _ := strings.Cut(linkBody(raw), "#")
	authority, query, _ := strings.Cut(body, "?")
	f, ok := strictQuery(query)
	if !ok {
		return nil, "invalid"
	}
	auth, err := url.PathUnescape(authority)
	if err != nil {
		return nil, "invalid"
	}
	if decoded, ok := decodeBase64(auth); ok {
		auth = string(decoded)
	}
	if strings.HasPrefix(strings.TrimSpace(auth), "{") {
		if !f.done() || fragment != "" {
			return nil, "option"
		}
		if f, ok = readVMessJSON(auth); !ok {
			return nil, "invalid"
		}
	} else {
		// Some clients encode cipher:uuid@host:port instead of JSON.
		u, err := url.Parse("vmess://" + auth)
		if err != nil || u.User == nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			return nil, "invalid"
		}
		cipher, uuid := "", u.User.Username()
		if secret, hasPassword := u.User.Password(); hasPassword {
			cipher, uuid = uuid, secret
		}
		name, err := url.PathUnescape(fragment)
		if err != nil {
			return nil, "invalid"
		}
		for k, v := range map[string]string{"ps": name, "add": u.Hostname(), "port": u.Port(), "id": uuid, "scy": cipher} {
			if v != "" {
				if _, exists := f.values[k]; exists {
					return nil, "option"
				}
				f.values[k] = v
			}
		}
	}
	return vmessNode(&f)
}

func vmessNode(f *linkFields) (map[string]any, string) {
	version := f.take("v")
	if version != "" && version != "2" && version != "1" {
		return nil, "option"
	}
	host := strings.TrimSuffix(strings.TrimPrefix(f.take("add"), "["), "]")
	port, portOK := validPort(f.take("port"))
	name, named := nodeName(f.take("ps", "remarks", "remark"), host, port)
	uuid := f.take("id", "uuid")
	if !validHost(host) || !portOK || !named || !validVMessID(uuid) {
		return nil, "invalid"
	}
	alter := 0
	if raw := f.take("aid", "alterId", "alter-id"); raw != "" {
		var err error
		alter, err = strconv.Atoi(raw)
		if err != nil || alter < 0 || alter > 65535 {
			return nil, "invalid"
		}
	}
	cipher := strings.ToLower(f.take("scy", "cipher"))
	switch cipher {
	case "":
		cipher = "auto"
	case "auto", "none", "zero", "aes-128-gcm", "chacha20-poly1305":
	default:
		return nil, "option"
	}
	node := map[string]any{"name": name, "type": "vmess", "server": host, "port": port, "uuid": uuid, "cipher": cipher, "alterId": alter, "udp": true}
	security := strings.ToLower(f.take("tls", "security"))
	if strings.EqualFold(f.values["obfs"], "wss") {
		if security != "" && security != "tls" && security != "wss" {
			return nil, "option"
		}
		security = "wss"
	}
	switch security {
	case "tls", "reality", "wss":
		node["tls"] = true
	case "", "none":
	default:
		tls, ok := parseSwitch(security)
		if !ok {
			return nil, "option"
		}
		node["tls"] = tls
	}
	putText(node, "servername", f.take("sni", "servername"))
	putText(node, "client-fingerprint", f.take("fp", "client-fingerprint"))
	putText(node, "fingerprint", f.take("fingerprint"))
	switch packet := strings.ToLower(f.take("packetEncoding", "packet-encoding", "packet_encoding")); packet {
	case "", "none":
	case "packet", "packetaddr":
		node["packet-encoding"] = "packetaddr"
	case "xudp":
		node["packet-encoding"] = packet
	default:
		return nil, "option"
	}
	if alpn := f.take("alpn"); alpn != "" {
		node["alpn"] = csvFields(alpn)
	}
	for field, aliases := range map[string][]string{
		"skip-cert-verify": {"allowInsecure", "allow-insecure", "insecure"}, "tfo": {"fast-open"},
		"udp": {"udp-relay"}, "global-padding": {}, "authenticated-length": {},
	} {
		applySwitch(f, node, field, aliases...)
	}
	if value := f.take("verify_cert", "tls-verification"); value != "" {
		verify, ok := parseSwitch(value)
		if actual, specified := node["skip-cert-verify"]; !ok || specified && actual != !verify {
			return nil, "option"
		}
		node["skip-cert-verify"] = !verify
	}
	key, sid := f.take("pbk", "public-key"), f.take("sid", "short-id")
	if security == "reality" {
		if key == "" {
			return nil, "invalid"
		}
		options := map[string]any{"public-key": key}
		putText(options, "short-id", sid)
		applySwitch(f, options, "support-x25519mlkem768")
		node["reality-opts"] = options
	} else if key != "" || sid != "" {
		return nil, "option"
	}
	if !vmessTransport(f, node) || !f.done() {
		return nil, "option"
	}
	return node, ""
}

func validVMessID(raw string) bool {
	if len(raw) != 32 && len(raw) != 36 {
		return false
	}
	for i, c := range raw {
		if len(raw) == 36 && (i == 8 || i == 13 || i == 18 || i == 23) {
			if c != '-' {
				return false
			}
			continue
		}
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func vmessTransport(f *linkFields, node map[string]any) bool {
	network := strings.ToLower(f.take("net", "network"))
	header := strings.ToLower(f.take("type", "headerType"))
	obfs := strings.ToLower(f.take("obfs"))
	if network == "" || network == "tcp" {
		switch {
		case header == "http" || obfs == "http":
			network, header, obfs = "http", "", ""
		case obfs == "websocket" || obfs == "ws" || obfs == "wss":
			network, obfs = "ws", ""
		case network == "" && (header == "ws" || header == "grpc" || header == "h2" || header == "httpupgrade"):
			network, header = header, ""
		case network == "":
			network = "tcp"
		}
	}
	if obfs != "" && obfs != "none" || header != "" && header != "none" && !(network == "grpc" && (header == "gun" || header == "multi")) {
		return false
	}
	host, path, service := f.take("host", "obfsParam"), f.take("path", "obfs-path"), f.take("serviceName", "service-name")
	switch network {
	case "tcp", "raw":
		if host != "" || path != "" || service != "" {
			return false
		}
		node["network"] = "tcp"
	case "ws", "websocket", "httpupgrade":
		if service != "" {
			return false
		}
		options := map[string]any{}
		putText(options, "path", path)
		if host != "" {
			options["headers"] = map[string]any{"Host": host}
		}
		if network == "httpupgrade" {
			options["v2ray-http-upgrade"] = true
		}
		node["network"], node["ws-opts"] = "ws", options
	case "http", "h2":
		if service != "" {
			return false
		}
		options := map[string]any{}
		if network == "http" {
			if path != "" {
				options["path"] = csvFields(path)
			}
			if host != "" {
				options["headers"] = map[string]any{"Host": csvFields(host)}
			}
		} else {
			putText(options, "path", path)
			if host != "" {
				options["host"] = csvFields(host)
			}
		}
		node["network"], node[network+"-opts"] = network, options
	case "grpc":
		if host != "" || service != "" && path != "" && service != path {
			return false
		}
		if service == "" {
			service = path
		}
		options := map[string]any{}
		putText(options, "grpc-service-name", service)
		if header == "multi" {
			return false // Mihomo does not expose a matching VMess option here.
		}
		node["network"], node["grpc-opts"] = network, options
	default:
		return false
	}
	return true
}
