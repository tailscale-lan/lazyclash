package sharelink

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

func newProxyOptions(u *url.URL) *linkFields {
	q := &linkFields{values: make(map[string]string)}
	values, err := url.ParseQuery(u.RawQuery)
	q.invalid = err != nil
	for key, v := range values {
		key = strings.ToLower(key)
		for _, value := range v {
			if previous, set := q.values[key]; set && previous != value {
				q.invalid = true
			}
			if key == "" || !validText(key) || !validText(value) {
				q.invalid = true
			}
			q.values[key] = value
		}
	}
	return q
}

func (q *linkFields) flag(target map[string]any, key string, names ...string) {
	if raw, set := q.value(names...); set {
		flag, err := strconv.ParseBool(raw)
		if err != nil && raw != "" {
			q.invalid = true
			return
		}
		target[key] = flag || raw == ""
	}
}

func (q *linkFields) finish(node map[string]any) (map[string]any, string) {
	if q.invalid {
		return nil, "invalid"
	}
	if len(q.values) != 0 {
		return nil, "option"
	}
	return node, ""
}

func parseForwardProxy(u *url.URL, scheme string) (map[string]any, string) {
	kind := "http"
	if scheme == "socks" || scheme == "socks5" {
		kind = "socks5"
	}
	// The pre-existing editor required an explicit port. Preserve that for
	// the original schemes; the new socks alias accepts CVR's default.
	fallback := 0
	if scheme == "socks" {
		fallback = 443
	}
	node, failure := linkEndpoint(u, kind, fallback)
	if failure != "" {
		return nil, failure
	}
	if u.User != nil {
		username := u.User.Username()
		password, hasPassword := u.User.Password()
		if !validText(username) || !validText(password) {
			return nil, "invalid"
		}
		node["username"] = username
		if hasPassword {
			node["password"] = password
		}
	}
	q := newProxyOptions(u)
	q.flag(node, "tls", "tls")
	if scheme == "https" {
		if node["tls"] == false {
			return nil, "option"
		}
		node["tls"] = true
	}
	q.flag(node, "skip-cert-verify", "skip-cert-verify", "allowinsecure")
	if kind == "socks5" {
		q.flag(node, "udp", "udp")
	}
	putText(node, "fingerprint", q.take("fingerprint"))
	if version := q.take("ip-version"); version != "" {
		switch version {
		case "dual", "ipv4", "ipv6", "ipv4-prefer", "ipv6-prefer":
			node["ip-version"] = version
		default:
			return nil, "option"
		}
	}
	return q.finish(node)
}

func parseVLESS(line string) (map[string]any, string) {
	u, err := url.Parse(line)
	packed := false
	if err != nil || u.User == nil {
		// Some Shadowrocket links Base64-wrap the authority while leaving the
		// query and fragment outside that encoding.
		authority := strings.TrimPrefix(line, "vless://")
		i := strings.IndexAny(authority, "?#")
		if i < 0 {
			i = len(authority)
		}
		if decoded, ok := decodeBase64(authority[:i]); ok && validText(string(decoded)) && strings.ContainsRune(string(decoded), '@') {
			u, err = url.Parse("vless://" + string(decoded) + authority[i:])
			packed = true
		}
	}
	if err != nil || u.User == nil || (u.Path != "" && u.Path != "/") {
		return nil, "invalid"
	}
	node, failure := linkEndpoint(u, "vless", 0)
	if failure != "" {
		return nil, failure
	}
	uuid := u.User.Username()
	if other, set := u.User.Password(); set {
		if !packed || uuid != "none" {
			return nil, "option"
		}
		uuid = other
	}
	if !validName(uuid) || strings.ContainsFunc(uuid, unicode.IsSpace) {
		return nil, "invalid"
	}
	node["uuid"] = uuid
	q := newProxyOptions(u)
	applyRemark(node, u, q)
	if failure = applyURLTLS(node, q, false, packed); failure != "" {
		return nil, failure
	}
	if flow := q.take("flow"); flow != "" {
		if flow != "xtls-rprx-vision" && flow != "xtls-rprx-vision-udp443" {
			return nil, "option"
		}
		node["flow"] = flow
	}
	if encryption := q.take("encryption"); encryption != "none" {
		putText(node, "encryption", encryption)
	}
	if encoding, ok := normalizePacketEncoding(q.take("packetencoding", "packet_encoding", "packet-encoding")); !ok {
		return nil, "option"
	} else {
		putText(node, "packet-encoding", encoding)
	}
	q.flag(node, "udp", "udp")
	if failure = applyURLTransport(node, q, false, packed); failure != "" {
		return nil, failure
	}
	return q.finish(node)
}

func normalizePacketEncoding(raw string) (string, bool) {
	switch encoding := strings.ToLower(raw); encoding {
	case "":
		return "", true
	case "packet":
		return "packetaddr", true
	case "packetaddr", "xudp", "none":
		// Preserve an explicit none from the share link for review; Mihomo
		// still applies its own default unless packetaddr is selected.
		return encoding, true
	default:
		return "", false
	}
}

func parseTrojan(u *url.URL) (map[string]any, string) {
	node, failure := linkEndpoint(u, "trojan", 443)
	if failure != "" || u.User == nil {
		return nil, "invalid"
	}
	password := u.User.Username()
	if suffix, set := u.User.Password(); set {
		password += ":" + suffix
	}
	if !validName(password) {
		return nil, "invalid"
	}
	node["password"] = password
	q := newProxyOptions(u)
	applyRemark(node, u, q)
	if failure = applyURLTLS(node, q, true, false); failure != "" {
		return nil, failure
	}
	if ss := q.take("encryption"); ss != "" && ss != "none" {
		fields := strings.SplitN(ss, ";", 3)
		if len(fields) != 3 || fields[0] != "ss" || fields[1] == "" || fields[2] == "" {
			return nil, "option"
		}
		node["ss-opts"] = map[string]any{"enabled": true, "method": fields[1], "password": fields[2]}
	}
	q.flag(node, "udp", "udp")
	if failure = applyURLTransport(node, q, true, false); failure != "" {
		return nil, failure
	}
	return q.finish(node)
}

func applyRemark(node map[string]any, u *url.URL, q *linkFields) {
	if remark := q.take("remarks", "remark"); remark != "" && u.Fragment == "" {
		if !validName(remark) {
			q.invalid = true
		}
		node["name"] = remark
	}
}

func applyURLTLS(node map[string]any, q *linkFields, trojan, packed bool) string {
	security := strings.ToLower(q.take("security"))
	if value, set := q.value("tls"); set {
		tls, err := strconv.ParseBool(value)
		if err != nil {
			return "invalid"
		}
		if tls && security == "" {
			security = "tls"
			if packed && q.values["pbk"] != "" {
				security = "reality"
			}
		} else if tls && security == "none" || !tls && security != "" && security != "none" {
			return "option"
		} else if !tls && security == "" {
			security = "none"
		}
	}
	switch security {
	case "", "none":
		if trojan && security == "none" {
			return "option"
		}
	case "tls", "xtls", "reality":
		if !trojan {
			node["tls"] = true
		}
	default:
		return "option"
	}
	nameKey := "servername"
	if trojan {
		nameKey = "sni"
	}
	putText(node, nameKey, q.take("sni", "servername", "peer"))
	putText(node, "client-fingerprint", q.take("fp", "client-fingerprint"))
	putText(node, "fingerprint", q.take("fingerprint", "pcs"))
	if alpn := q.take("alpn"); alpn != "" {
		values := csvFields(alpn)
		if len(values) == 0 {
			return "invalid"
		}
		node["alpn"] = values
	}
	q.flag(node, "skip-cert-verify", "allowinsecure", "allow-insecure", "insecure", "skip-cert-verify")
	if security == "reality" {
		key := q.take("pbk", "publickey", "public-key")
		decoded, err := base64.RawURLEncoding.DecodeString(key)
		if err != nil || len(decoded) != 32 {
			return "invalid"
		}
		shortID := q.take("sid", "shortid", "short-id")
		if decoded, err := hex.DecodeString(shortID); err != nil || len(decoded) > 8 {
			return "invalid"
		}
		if spider := q.take("spx", "spiderx", "spider-x"); spider != "" && spider != "/" {
			// Mihomo does not expose the Xray spider path. The conventional
			// empty/default path requires no target setting.
			return "option"
		}
		reality := map[string]any{"public-key": key}
		putText(reality, "short-id", shortID)
		q.flag(reality, "support-x25519mlkem768", "support-x25519mlkem768", "supportx25519mlkem768")
		node["reality-opts"] = reality
	}
	return ""
}

func applyURLTransport(node map[string]any, q *linkFields, trojan, packed bool) string {
	network := strings.ToLower(q.take("type", "network"))
	header := strings.ToLower(q.take("headertype", "header-type"))
	if header == "http" && (network == "" || network == "tcp" || network == "raw" || network == "http") {
		network = "http"
	} else if header != "" && header != "none" {
		return "option"
	}
	httpUpgrade := network == "httpupgrade"
	switch network {
	case "", "tcp", "raw", "none":
		network = "tcp"
	case "sw":
		if !packed {
			return "option"
		}
		network = "ws"
	case "httpupgrade", "websocket":
		network = "ws"
	case "splithttp":
		network = "xhttp"
	}
	host := q.take("host")
	path := q.take("path")
	options := map[string]any{}
	switch network {
	case "tcp":
		if host != "" || path != "" {
			return "option"
		}
	case "ws":
		putText(options, "path", path)
		headers := map[string]string{}
		if raw := q.take("obfsparam", "headers"); raw != "" {
			if json.Unmarshal([]byte(raw), &headers) != nil || headers == nil {
				return "option"
			}
			for key, value := range headers {
				if !validName(key) || !validText(value) {
					return "invalid"
				}
				if strings.EqualFold(key, "Host") && host != "" && value != host {
					return "option"
				}
			}
		}
		if host != "" {
			headers["Host"] = host
		}
		if len(headers) != 0 {
			options["headers"] = headers
		}
		if httpUpgrade {
			options["v2ray-http-upgrade"] = true
			options["v2ray-http-upgrade-fast-open"] = true
		}
		if data := q.take("ed", "max-early-data"); data != "" {
			size, err := strconv.Atoi(data)
			if err != nil || size < 0 {
				return "invalid"
			}
			options["max-early-data"] = size
		}
		putText(options, "early-data-header-name", q.take("eh", "early-data-header-name"))
	case "grpc":
		if host != "" {
			return "option"
		}
		service := q.take("servicename", "service-name", "grpc-service-name")
		if service != "" && path != "" && service != path {
			return "option"
		}
		if service == "" {
			service = path
		}
		mode := q.take("mode")
		if mode != "" && mode != "gun" {
			return "option"
		}
		putText(options, "grpc-service-name", service)
	case "http", "h2", "xhttp":
		if trojan {
			return "option"
		}
		switch network {
		case "http":
			if host != "" {
				options["headers"] = map[string][]string{"Host": csvFields(host)}
			}
			if path != "" {
				options["path"] = []string{path}
			}
			putText(options, "method", q.take("method"))
		case "h2":
			if host != "" {
				options["host"] = csvFields(host)
			}
			putText(options, "path", path)
		case "xhttp":
			putText(options, "host", host)
			putText(options, "path", path)
			if mode := q.take("mode"); mode != "" {
				switch mode {
				case "auto", "packet-up", "stream-up", "stream-one":
					options["mode"] = mode
				default:
					return "option"
				}
			}
			q.flag(options, "no-grpc-header", "no-grpc-header", "nogrpcheader")
		}
	default:
		return "option"
	}
	if len(options) != 0 {
		node[network+"-opts"] = options
	}
	node["network"] = network
	if !trojan && node["tls"] == true && node["servername"] == nil && host != "" {
		if hosts := csvFields(host); len(hosts) != 0 {
			node["servername"] = hosts[0]
		}
	}
	return ""
}
