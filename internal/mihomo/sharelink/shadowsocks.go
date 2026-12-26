package sharelink

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
)

func shadowsocksCipher(value string) string {
	cipher := strings.ToLower(value)
	if cipher == "chacha20-poly1305" {
		return "chacha20-ietf-poly1305"
	}
	return cipher
}

// parseSS accepts SIP002 (plain or base64 userinfo) and the older fully packed
// base64 authority. Keep plugin options typed as the Mihomo schema expects.
func parseSS(raw string) (map[string]any, string) {
	body, fragment, _ := strings.Cut(linkBody(raw), "#")
	authority, query, _ := strings.Cut(body, "?")
	authority = strings.TrimSuffix(authority, "/")
	name, err := url.PathUnescape(fragment)
	if err != nil {
		return nil, "invalid"
	}
	f, ok := strictQuery(query)
	if !ok {
		return nil, "invalid"
	}
	packed := !strings.Contains(authority, "@")
	if packed {
		decoded, ok := decodeBase64(authority)
		if !ok {
			return nil, "invalid"
		}
		authority = string(decoded)
	}
	at := strings.LastIndex(authority, "@")
	if at < 0 {
		return nil, "invalid"
	}
	auth, addr := authority[:at], authority[at+1:]
	method, password, plain := strings.Cut(auth, ":")
	if !packed {
		if plain {
			method, err = url.PathUnescape(method)
			if err != nil {
				return nil, "invalid"
			}
			password, err = url.PathUnescape(password)
		} else {
			var decoded []byte
			auth, err = url.PathUnescape(auth)
			decoded, ok = decodeBase64(auth)
			if !ok {
				return nil, "invalid"
			}
			method, password, plain = strings.Cut(string(decoded), ":")
		}
	}
	host, port, endpoint := splitEndpoint(addr)
	name, named := nodeName(name, host, port)
	if err != nil || !plain || !endpoint || !named || !validName(method) || password == "" || !validText(password) {
		return nil, "invalid"
	}
	node := map[string]any{"name": name, "type": "ss", "server": host, "port": port, "cipher": shadowsocksCipher(method), "password": password, "udp": true}
	if plugin := f.take("plugin"); plugin != "" {
		kind, options, ok := parseSSPlugin(plugin)
		if !ok {
			return nil, "option"
		}
		node["plugin"], node["plugin-opts"] = kind, options
	}
	if plugin := f.take("v2ray-plugin"); plugin != "" {
		if node["plugin"] != nil {
			return nil, "option"
		}
		decoded, ok := decodeBase64(plugin)
		if !ok {
			return nil, "invalid"
		}
		var options map[string]any
		if json.Unmarshal(decoded, &options) != nil || len(options) == 0 {
			return nil, "invalid"
		}
		for key, value := range options {
			switch key {
			case "mode", "host", "path", "fingerprint", "name-cert-verify":
				s, ok := value.(string)
				if !ok || !validText(s) || (key == "mode" && s != "websocket") {
					return nil, "option"
				}
			case "tls", "mux", "skip-cert-verify", "v2ray-http-upgrade":
				if _, ok := value.(bool); !ok {
					return nil, "option"
				}
			default:
				return nil, "option"
			}
		}
		if _, ok := options["mode"]; !ok {
			options["mode"] = "websocket"
		}
		node["plugin"], node["plugin-opts"] = "v2ray-plugin", options
	}
	applySwitch(&f, node, "udp-over-tcp", "uot")
	applySwitch(&f, node, "tfo")
	applySwitch(&f, node, "udp")
	if version := f.take("udp-over-tcp-version", "uot-version"); version != "" {
		if version != "1" && version != "2" {
			return nil, "option"
		}
		node["udp-over-tcp-version"], _ = strconv.Atoi(version)
	}
	if !f.done() {
		return nil, "option"
	}
	return node, ""
}

// Semicolons split SIP003 options unless escaped. Split the key only at the
// first '=' so credentials and paths do not lose embedded equals signs.
func parseSSPlugin(raw string) (string, map[string]any, bool) {
	var items []string
	var part strings.Builder
	escaped := false
	for _, r := range raw {
		switch {
		case escaped:
			part.WriteRune(r)
			escaped = false
		case r == '\\':
			escaped = true
		case r == ';':
			items = append(items, part.String())
			part.Reset()
		default:
			part.WriteRune(r)
		}
	}
	items = append(items, part.String())
	f := linkFields{values: map[string]string{}}
	for _, item := range items[1:] {
		key, val, _ := strings.Cut(item, "=")
		if !validName(key) || !validText(val) {
			return "", nil, false
		}
		if _, exists := f.values[key]; exists {
			return "", nil, false
		}
		f.values[key] = val
	}
	fields := map[string]any{}
	kind := items[0]
	switch kind {
	case "obfs", "obfs-local", "simple-obfs", "simple-obfs-local":
		kind = "obfs"
		mode := f.take("obfs", "mode")
		if mode != "http" && mode != "tls" {
			return "", nil, false
		}
		fields["mode"] = mode
		putText(fields, "host", f.take("obfs-host", "host"))
	case "v2ray-plugin", "gost-plugin":
		mode := f.take("mode")
		if mode != "" && mode != "websocket" {
			return "", nil, false
		}
		fields["mode"] = "websocket"
		putText(fields, "host", f.take("host", "obfs-host"))
		for _, key := range []string{"path", "fingerprint", "name-cert-verify"} {
			putText(fields, key, f.take(key))
		}
		for _, key := range []string{"tls", "mux", "skip-cert-verify", "v2ray-http-upgrade"} {
			applySwitch(&f, fields, key)
		}
	default:
		return "", nil, false
	}
	return kind, fields, !escaped && f.done()
}

func parseSSR(raw string) (map[string]any, string) {
	decoded, ok := decodeBase64(linkBody(raw))
	if !ok || !validText(string(decoded)) {
		return nil, "invalid"
	}
	line, query, _ := strings.Cut(string(decoded), "/?")
	line = strings.TrimSuffix(line, "/")
	parts := [5]string{} // port, protocol, cipher, obfs, password; host may contain colons.
	for i := len(parts) - 1; i >= 0; i-- {
		cut := strings.LastIndexByte(line, ':')
		if cut < 0 {
			return nil, "invalid"
		}
		parts[i], line = line[cut+1:], line[:cut]
	}
	host := strings.TrimSuffix(strings.TrimPrefix(line, "["), "]")
	port, ok := validPort(parts[0])
	password, decodedOK := decodeBase64(parts[4])
	if !ok || !validHost(host) || !validName(parts[1]) || !validName(parts[2]) || !validName(parts[3]) || !decodedOK || len(password) == 0 || !validText(string(password)) {
		return nil, "invalid"
	}
	f, ok := strictQuery(query)
	if !ok {
		return nil, "invalid"
	}
	read := func(key string) string {
		raw := f.take(key)
		if raw == "" {
			return ""
		}
		value, ok := decodeBase64(raw)
		if !ok || !validText(string(value)) {
			f.invalid = true
		}
		return string(value)
	}
	name, ok := nodeName(read("remarks"), host, port)
	node := map[string]any{"name": name, "type": "ssr", "server": host, "port": port, "protocol": parts[1], "cipher": shadowsocksCipher(parts[2]), "obfs": parts[3], "password": string(password), "udp": true}
	putText(node, "protocol-param", read("protoparam"))
	putText(node, "obfs-param", read("obfsparam"))
	read("group") // A client-side grouping label, not a node setting.
	applySwitch(&f, node, "udp")
	if !ok || f.invalid {
		return nil, "invalid"
	}
	if !f.done() {
		return nil, "option"
	}
	return node, ""
}
