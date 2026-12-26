package sharelink

import (
	"encoding/base64"
	"encoding/hex"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Hysteria share links may put a port list or range directly in the URI
// authority. net/url requires a single numeric port, so split out the hopping
// ports before parsing the otherwise standard URL.
func parseTransportLink(raw, scheme string) (map[string]any, string) {
	var hopping string
	if scheme == "hysteria" || scheme == "hysteria2" {
		_, authority, _ := strings.Cut(raw, "://")
		n := strings.IndexAny(authority, "/?#")
		if n < 0 {
			n = len(authority)
		}
		colon := strings.LastIndexByte(authority[:n], ':')
		if colon > strings.LastIndexAny(authority[:n], "@]") {
			ports := authority[colon+1 : n]
			if strings.ContainsAny(ports, ",-:") {
				if !validHoppingPorts(ports) {
					return nil, "invalid"
				}
				hopping = ports
				first := strings.IndexAny(ports, ",-:")
				raw = raw[:len(raw)-len(authority)+colon+1] + ports[:first] + authority[n:]
			}
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, "invalid"
	}
	if hopping != "" {
		q, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return nil, "invalid"
		}
		q.Add("mport", hopping)
		u.RawQuery = q.Encode()
	}
	return parseTransportURL(u, scheme)
}

func parseTransportURL(u *url.URL, scheme string) (map[string]any, string) {
	if u.Path != "" && u.Path != "/" {
		return nil, "option"
	}
	node, reason := linkEndpoint(u, scheme, 443)
	if reason != "" {
		return nil, reason
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, "invalid"
	}
	options, ok := readTransportOptions(query, scheme)
	if !ok {
		return nil, "option"
	}
	for k, v := range options {
		node[k] = v
	}

	var user, password string
	var hasPassword bool
	if u.User != nil {
		user = u.User.Username()
		password, hasPassword = u.User.Password()
		if !transportText(user) || !transportText(password) {
			return nil, "invalid"
		}
	}
	auth := user
	if hasPassword {
		auth += ":" + password
	}
	switch scheme {
	case "hysteria":
		if auth != "" {
			if node["auth-str"] != nil {
				return nil, "option"
			}
			node["auth-str"] = auth
		}
		if node["up"] == nil || node["down"] == nil {
			return nil, "invalid"
		}
		if node["protocol"] == nil {
			node["protocol"] = "udp"
		}
	case "hysteria2":
		if auth == "" {
			return nil, "invalid"
		}
		node["password"] = auth
		if (node["obfs"] == nil) != (node["obfs-password"] == nil) {
			return nil, "option"
		}
	case "tuic":
		switch {
		case hasPassword:
			if !transportUUID(user) || password == "" {
				return nil, "invalid"
			}
			if node["token"] != nil {
				return nil, "option"
			}
			node["uuid"], node["password"] = user, password
		case user != "":
			if node["token"] != nil {
				return nil, "option"
			}
			node["token"] = user
		case node["token"] == nil:
			return nil, "invalid"
		}
	case "anytls":
		if hasPassword {
			auth = password
		}
		if auth == "" {
			return nil, "invalid"
		}
		node["password"] = auth
	case "wireguard":
		if hasPassword {
			return nil, "invalid"
		}
		if reason := finishWireGuardLink(node, user); reason != "" {
			return nil, reason
		}
	}
	return node, ""
}

// Each rule lists a destination and a representation. Aliases resolve to the
// same key, so even two spellings of one option cannot overwrite each other.
type transportOption struct{ key, kind string }

var transportTLS = map[string]transportOption{
	"sni": {"sni", ""}, "peer": {"sni", ""}, "servername": {"sni", ""},
	"alpn": {"alpn", "list"}, "insecure": {"skip-cert-verify", "bool"},
	"allowinsecure": {"skip-cert-verify", "bool"}, "skip-cert-verify": {"skip-cert-verify", "bool"},
	"pinsha256": {"fingerprint", "pin"}, "fingerprint": {"fingerprint", "pin"},
	"name-cert-verify": {"name-cert-verify", ""},
}

var transportOptions = map[string]map[string]transportOption{
	"hysteria": {
		"auth": {"auth-str", ""}, "auth-str": {"auth-str", ""},
		"obfs": {"obfs", ""}, "obfsparam": {"obfs", ""}, "obfs-param": {"obfs", ""},
		"upmbps": {"up", "rate"}, "up": {"up", "rate"}, "downmbps": {"down", "rate"}, "down": {"down", "rate"},
		"mport": {"ports", "ports"}, "ports": {"ports", "ports"}, "hop-interval": {"hop-interval", "int"},
		"protocol": {"protocol", "hy-protocol"}, "fastopen": {"fast-open", "bool"}, "fast-open": {"fast-open", "bool"},
		"recv-window-conn": {"recv-window-conn", "int"}, "recv-window": {"recv-window", "int"},
		"disable-mtu-discovery": {"disable-mtu-discovery", "bool"}, "disable_mtu_discovery": {"disable-mtu-discovery", "bool"},
	},
	"hysteria2": {
		"obfs": {"obfs", "hy2-obfs"}, "obfs-password": {"obfs-password", ""},
		"obfs-min-packet-size": {"obfs-min-packet-size", "int"}, "obfs-max-packet-size": {"obfs-max-packet-size", "int"},
		"mport": {"ports", "ports"}, "ports": {"ports", "ports"}, "hop-interval": {"hop-interval", ""},
		"up": {"up", "rate"}, "down": {"down", "rate"},
		"fastopen": {"tfo", "bool"}, "tfo": {"tfo", "bool"},
		"bbr-profile": {"bbr-profile", "bbr"}, "handshake-timeout": {"handshake-timeout", "int"},
	},
	"tuic": {
		"token": {"token", ""}, "ip": {"ip", "ip"},
		"heartbeat-interval": {"heartbeat-interval", "int"}, "request-timeout": {"request-timeout", "int"},
		"disable-sni": {"disable-sni", "bool"}, "reduce-rtt": {"reduce-rtt", "bool"},
		"udp-relay-mode": {"udp-relay-mode", "tuic-mode"}, "congestion-controller": {"congestion-controller", "tuic-cc"},
		"max-udp-relay-packet-size": {"max-udp-relay-packet-size", "int"}, "max-open-streams": {"max-open-streams", "int"},
		"fast-open": {"fast-open", "bool"}, "fastopen": {"fast-open", "bool"}, "bbr-profile": {"bbr-profile", "bbr"},
	},
	"anytls": {
		"fp": {"client-fingerprint", ""}, "client-fingerprint": {"client-fingerprint", ""}, "udp": {"udp", "bool"},
		"idle-session-check-interval": {"idle-session-check-interval", "int"},
		"idle-session-timeout":        {"idle-session-timeout", "int"}, "min-idle-session": {"min-idle-session", "int"},
		"client-metadata": {"client-metadata", ""},
	},
	"wireguard": {
		"address": {"address", "list"}, "ip": {"address", "list"}, "ipv6": {"ipv6", "ip-or-prefix"},
		"publickey": {"public-key", "wg-key"}, "public-key": {"public-key", "wg-key"},
		"pre-shared-key": {"pre-shared-key", "wg-key"}, "presharedkey": {"pre-shared-key", "wg-key"},
		"allowed-ips": {"allowed-ips", "prefixes"}, "allowedips": {"allowed-ips", "prefixes"},
		"reserved": {"reserved", "reserved"}, "udp": {"udp", "bool"}, "mtu": {"mtu", "positive"},
		"persistent-keepalive": {"persistent-keepalive", "int"}, "dialer-proxy": {"dialer-proxy", ""},
		"remote-dns-resolve": {"remote-dns-resolve", "bool"}, "dns": {"dns", "list"},
	},
}

func readTransportOptions(query url.Values, scheme string) (map[string]any, bool) {
	options := make(map[string]any, len(query))
	for name, values := range query {
		key := strings.ToLower(name)
		rule, ok := transportOptions[scheme][key]
		if !ok && scheme != "wireguard" {
			rule, ok = transportTLS[key]
		}
		if !ok || len(values) != 1 || !transportText(values[0]) {
			return nil, false
		}
		if _, duplicate := options[rule.key]; duplicate {
			return nil, false
		}
		value, ok := parseTransportOption(values[0], rule.kind)
		if !ok {
			return nil, false
		}
		options[rule.key] = value
	}
	return options, true
}

var transportRate = regexp.MustCompile(`^([0-9]+)(?: *[KMGT]?[Bb]ps)?$`)

func parseTransportOption(value, kind string) (any, bool) {
	switch kind {
	case "":
		return value, strings.TrimSpace(value) != ""
	case "bool":
		switch strings.ToLower(value) {
		case "", "true", "1":
			return true, true
		case "false", "0":
			return false, true
		}
	case "int", "positive":
		n, err := strconv.Atoi(value)
		return n, err == nil && (n > 0 || kind == "int" && n == 0)
	case "list", "prefixes", "reserved":
		items := strings.Split(value, ",")
		var reserved []int
		for i, item := range items {
			item = strings.TrimSpace(item)
			if item == "" {
				return nil, false
			}
			items[i] = item
			switch kind {
			case "prefixes":
				if _, err := netip.ParsePrefix(item); err != nil {
					return nil, false
				}
			case "reserved":
				n, err := strconv.Atoi(item)
				if err != nil || n < 0 || n > 255 {
					return nil, false
				}
				reserved = append(reserved, n)
			}
		}
		if kind == "reserved" {
			return reserved, len(reserved) == 3
		}
		return items, true
	case "ip":
		a, err := netip.ParseAddr(value)
		return a.String(), err == nil && a.Zone() == ""
	case "ip-or-prefix":
		_, ok := transportAddress(value)
		return value, ok
	case "pin":
		return transportPin(value)
	case "wg-key":
		return wireGuardKey(value)
	case "ports":
		return strings.ReplaceAll(value, ":", "-"), validHoppingPorts(value)
	case "rate":
		match := transportRate.FindStringSubmatch(value)
		if match != nil {
			n, err := strconv.ParseUint(match[1], 10, 64)
			return value, err == nil && n > 0 && n <= 1_000_000
		}
	case "hy-protocol", "hy2-obfs", "tuic-mode", "tuic-cc", "bbr":
		enums := map[string]string{
			"hy-protocol": " udp wechat-video faketcp ", "hy2-obfs": " salamander gecko ",
			"tuic-mode": " native quic ", "tuic-cc": " cubic new_reno reno bbr bbr2 bbr3 ",
			"bbr": " standard conservative aggressive ",
		}
		v := strings.ToLower(value)
		return v, v != "" && !strings.Contains(v, " ") && strings.Contains(enums[kind], " "+v+" ")
	}
	return nil, false
}

func transportText(s string) bool {
	return utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}

func transportUUID(value string) bool {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return false
	}
	x, err := hex.DecodeString(strings.ReplaceAll(value, "-", ""))
	return err == nil && len(x) == 16
}

func transportPin(s string) (string, bool) {
	hexText := strings.ReplaceAll(s, ":", "")
	if x, err := hex.DecodeString(hexText); err == nil && len(x) == 32 {
		return strings.ToLower(hexText), true
	}
	x, ok := decodeBase64(strings.ReplaceAll(s, " ", "+"))
	return hex.EncodeToString(x), ok && len(x) == 32
}

func validHoppingPorts(s string) bool {
	parts := strings.Split(s, ",")
	if len(parts) > 28 {
		return false
	}
	for _, text := range parts {
		first, last, ranged := strings.Cut(text, "-")
		if !ranged {
			first, last, ranged = strings.Cut(text, ":")
		}
		lo, ok := validPort(first)
		if !ok {
			return false
		}
		if ranged {
			hi, ok := validPort(last)
			if !ok || hi < lo {
				return false
			}
		}
	}
	return true
}

func wireGuardKey(s string) (string, bool) {
	x, ok := decodeBase64(strings.ReplaceAll(s, " ", "+"))
	return base64.StdEncoding.EncodeToString(x), ok && len(x) == 32
}

func transportAddress(s string) (netip.Addr, bool) {
	if p, err := netip.ParsePrefix(s); err == nil {
		return p.Addr(), true
	}
	a, err := netip.ParseAddr(s)
	return a, err == nil && a.Zone() == ""
}

func finishWireGuardLink(node map[string]any, auth string) string {
	key, ok := wireGuardKey(auth)
	if !ok || node["public-key"] == nil {
		return "invalid"
	}
	node["private-key"] = key
	addresses, _ := node["address"].([]string)
	delete(node, "address")
	if v, ok := node["ipv6"].(string); ok {
		address, _ := transportAddress(v)
		if address.Is4() {
			return "option"
		}
		addresses = append(addresses, v)
		delete(node, "ipv6")
	}
	for _, value := range addresses {
		address, ok := transportAddress(value)
		if !ok {
			return "option"
		}
		key := "ipv6"
		if address.Is4() {
			key = "ip"
		}
		if node[key] != nil {
			return "option"
		}
		node[key] = value
	}
	if len(addresses) == 0 {
		return "invalid"
	}
	if node["udp"] == nil {
		node["udp"] = true
	}
	if node["dns"] != nil && node["remote-dns-resolve"] != true {
		return "option"
	}
	if node["allowed-ips"] != nil {
		// Mihomo applies AllowedIPs only inside peers; its implicit single-peer
		// form installs default routes, ignoring top-level allowed-ips.
		peer := make(map[string]any)
		for _, field := range []string{"server", "port", "public-key", "pre-shared-key", "reserved", "allowed-ips"} {
			if v, ok := node[field]; ok {
				peer[field] = v
				delete(node, field)
			}
		}
		node["peers"] = []map[string]any{peer}
	}
	return ""
}
