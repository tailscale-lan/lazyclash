package sharelink

import (
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Consume known options explicitly so a typo, conflicting duplicate, or an
// option not representable by this converter cannot silently change the node.
type linkFields struct {
	values  map[string]string
	invalid bool
}

func validText(value string) bool {
	return utf8.ValidString(value) && !strings.ContainsFunc(value, unicode.IsControl)
}

func (q *linkFields) value(names ...string) (string, bool) {
	var value string
	var found bool
	for _, name := range names {
		if next, set := q.values[name]; set {
			delete(q.values, name)
			if found && next != value {
				q.invalid = true
			}
			value, found = next, true
		}
	}
	return value, found
}

func (q *linkFields) take(names ...string) string {
	value, _ := q.value(names...)
	return value
}

func putText(target map[string]any, key, value string) {
	if value != "" {
		target[key] = value
	}
}

func csvFields(raw string) []string {
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (f *linkFields) done() bool { return !f.invalid && len(f.values) == 0 }

func strictQuery(raw string) (linkFields, bool) {
	q, err := url.ParseQuery(raw)
	if err != nil {
		return linkFields{}, false
	}
	out := linkFields{values: make(map[string]string, len(q))}
	for key, values := range q {
		if len(values) != 1 || !validName(key) || !validText(values[0]) {
			return linkFields{}, false
		}
		out.values[key] = values[0]
	}
	return out, true
}

func linkBody(raw string) string {
	_, body, _ := strings.Cut(raw, "://")
	return body
}

func validHost(host string) bool {
	return host != "" && validText(host) && !strings.ContainsFunc(host, unicode.IsSpace) && !strings.ContainsAny(host, "/?#@[]") &&
		(!strings.Contains(host, ":") || net.ParseIP(host) != nil)
}

func splitEndpoint(address string) (string, int, bool) {
	host, port, err := net.SplitHostPort(address)
	n, ok := validPort(port)
	return host, n, err == nil && ok && validHost(host)
}

func nodeName(name, host string, port int) (string, bool) {
	if name == "" {
		name = net.JoinHostPort(host, strconv.Itoa(port))
	}
	return name, validName(name) && utf8.ValidString(name)
}

func parseSwitch(raw string) (bool, bool) {
	switch strings.ToLower(raw) {
	case "1", "true", "yes", "on":
		return true, true
	case "0", "false", "no", "off":
		return false, true
	}
	return false, false
}

func applySwitch(f *linkFields, m map[string]any, field string, aliases ...string) {
	keys := append([]string{field}, aliases...)
	for _, key := range keys {
		if _, ok := f.values[key]; ok {
			raw := f.take(keys...)
			value, ok := parseSwitch(raw)
			if !ok && (raw != "" || field == "skip-cert-verify") {
				f.invalid = true
			}
			m[field] = value || raw == ""
			return
		}
	}
}
