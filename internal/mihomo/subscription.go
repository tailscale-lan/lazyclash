package mihomo

import (
	"bytes"
	"encoding/base64"
	"errors"
	"mime"
	"net/http"
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
	"gopkg.in/yaml.v3"
)

// NormalizeSubscription returns the original Mihomo YAML, unwrapping at most
// one Base64 layer from a remote subscription. It does not rewrite the source.
func NormalizeSubscription(raw []byte, contentType string) ([]byte, error) {
	if len(raw) > MaxConfigSize {
		return nil, ValidateSource(raw)
	}
	body := bytes.TrimSpace(raw)
	if len(body) > 0 && bytes.IndexByte(body, ':') < 0 {
		// A colon rules out both Base64 alphabets, so regular YAML and node
		// links never need a decoding buffer.
		encoding := base64.StdEncoding
		if bytes.ContainsAny(body, "-_") {
			encoding = base64.URLEncoding
		}
		if body[len(body)-1] != '=' {
			encoding = encoding.WithPadding(base64.NoPadding)
		}
		if decoded, err := encoding.AppendDecode(nil, body); err == nil {
			raw = decoded
			body = bytes.TrimSpace(raw)
		}
	}
	if len(body) == 0 || bytes.Equal(body, []byte("\ufeff")) {
		return nil, diag.New("diagnostic.source.emptyResponse", "The subscription link returned empty content.")
	}
	if isNodeLinkList(raw) {
		return nil, diag.New("diagnostic.config.nodeLinks", "The subscription returned node sharing links.")
	}
	if err := ValidateSource(raw); err != nil {
		// Some providers serve valid subscriptions as text/html. Only diagnose
		// a web page after checking the subscription itself.
		if isWebPage(raw, contentType) {
			return nil, diag.New("diagnostic.source.webPage", "This link returned a web page.")
		}
		if unrecognizedSubscription(raw, err) {
			return nil, diag.New("diagnostic.source.unrecognized", "The response could not be recognized as a subscription.")
		}
		return nil, err
	}
	return raw, nil
}

func unrecognizedSubscription(raw []byte, err error) bool {
	issue, ok := errors.AsType[*diag.Error](err)
	if !ok {
		return false
	}
	switch issue.Code {
	case "diagnostic.config.noFields":
		return true
	case "diagnostic.config.yamlMapping":
		if bytes.IndexByte(raw, ':') < 0 {
			return true
		}
		isSourceField := func(field string) bool {
			return slices.Contains(sourceRoutingFields, field) || slices.Contains(sourceSettingsFields, field)
		}
		// A YAML node preserves duplicate keys even when decoding into a Go
		// map failed. Check every root key, including JSON written on one line.
		var doc yaml.Node
		if yaml.Unmarshal(raw, &doc) == nil {
			if len(doc.Content) == 1 && doc.Content[0].Kind == yaml.MappingNode {
				fields := doc.Content[0].Content
				for i := 0; i < len(fields); i += 2 {
					if isSourceField(fields[i].Value) {
						return false
					}
				}
			}
			return true
		}
		// When a syntax error prevents parsing, a recognizable field still
		// distinguishes a broken configuration from plain error text.
		for line := range bytes.Lines(raw) {
			key, _, found := bytes.Cut(line, []byte(":"))
			if found && isSourceField(string(bytes.Trim(key, "\ufeff \t{\"'"))) {
				return false
			}
		}
		return true
	}
	return false
}

func isWebPage(raw []byte, contentType string) bool {
	body := bytes.TrimLeft(raw, "\ufeff \t\r\n\f")
	if len(body) == 0 || body[0] != '<' {
		return false
	}
	mediaType, _, _ := mime.ParseMediaType(contentType)
	return mediaType == "text/html" || mediaType == "application/xhtml+xml" ||
		strings.HasPrefix(http.DetectContentType(body), "text/html")
}

func isNodeLinkList(raw []byte) bool {
	found := false
	for line := range bytes.Lines(raw) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		scheme, address, ok := bytes.Cut(line, []byte("://"))
		if !ok || len(scheme) > len("hysteria2+realm") || len(address) == 0 || bytes.ContainsAny(address, " \t") {
			return false
		}
		switch strings.ToLower(string(scheme)) {
		case "ss", "ssr", "vmess", "vless", "trojan", "hysteria", "hysteria2", "hy2", "hysteria2+realm", "hy2+realm",
			"tuic", "anytls", "socks", "socks5", "socks5+tls", "snell", "wireguard", "wg", "mieru":
			found = true
		default:
			return false
		}
	}
	return found
}
