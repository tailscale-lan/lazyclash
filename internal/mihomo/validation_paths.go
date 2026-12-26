package mihomo

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
)

// ValidationConfig keeps -d-relative semantics in an isolated copy of the
// runtime. Only native path fields can refer to copied assets: an identical
// string used as a password, HTTP header or node name is still literal data.
// The returned paths refer to the live instance, before rebasing.
func ValidationConfig(raw []byte, live string) ([]byte, []string, error) {
	cfg, err := decodeConfig(raw)
	if err != nil {
		return nil, nil, err
	}
	changed := false
	var assets []string
	paths := func(value any, fields ...string) {
		obj, _ := value.(map[string]any)
		for _, field := range fields {
			for _, key := range validationPathKeys(obj, field) {
				path, ok := obj[key].(string)
				if !ok || path == "" {
					continue
				}
				// Inline PEM credentials are literal data, never filenames.
				if strings.HasPrefix(strings.TrimSpace(path), "-----BEGIN ") && strings.Contains(path, "\n") {
					continue
				}
				if !filepath.IsAbs(path) {
					assets = append(assets, filepath.Join(live, path))
					continue
				}
				assets = append(assets, path)
				relative, err := filepath.Rel(live, path)
				if err == nil && filepath.IsLocal(relative) {
					obj[key] = relative
					changed = true
				}
			}
		}
	}
	proxies := func(value any) {
		entries, _ := value.([]any)
		for _, entry := range entries {
			proxy, _ := entry.(map[string]any)
			switch proxy["type"] {
			case "ssh":
				paths(proxy, "private-key")
			case "socks5", "http", "hysteria", "hysteria2", "tuic", "vmess", "vless", "anytls", "gost-relay", "trojan", "trusttunnel":
				paths(proxy, "private-key", "certificate")
				if proxy["type"] == "hysteria2" {
					for _, key := range validationPathKeys(proxy, "realm-opts") {
						paths(proxy[key], "private-key", "certificate")
					}
				}
				if proxy["type"] == "vless" {
					for _, key := range validationPathKeys(proxy, "xhttp-opts") {
						xhttp, _ := proxy[key].(map[string]any)
						for _, nested := range validationPathKeys(xhttp, "download-settings") {
							paths(xhttp[nested], "private-key", "certificate")
						}
					}
				}
			case "easytier", "tailscale":
				paths(proxy, "state-dir")
			case "zerotier":
				paths(proxy, "state-dir", "planet")
			}
		}
	}
	paths(cfg["tls"], "certificate", "private-key", "client-auth-cert", "ech-key")
	proxies(cfg["proxies"])
	for _, key := range []string{"proxy-providers", "rule-providers"} {
		providers, _ := cfg[key].(map[string]any)
		for _, item := range providers {
			provider, _ := item.(map[string]any)
			paths(provider, "path")
			if key == "proxy-providers" {
				for _, key := range validationPathKeys(provider, "payload") {
					proxies(provider[key])
				}
			}
		}
	}
	if changed {
		raw, err = cfg.encode()
	}
	return raw, assets, err
}

// Mihomo's native proxy/provider option decoder falls back to case-insensitive
// comparison and treats underscores like hyphens when no exact tag exists.
// Keep all fallback matches so map iteration cannot hide a possible reference.
func validationPathKeys(obj map[string]any, field string) []string {
	if _, ok := obj[field]; ok {
		return []string{field}
	}
	var matches []string
	for key := range obj {
		if strings.EqualFold(strings.ReplaceAll(key, "_", "-"), field) {
			matches = append(matches, key)
		}
	}
	return matches
}

// CopyValidationAssets uses the same identity as -t. In particular, root
// must not make protected file contents accessible to the service by copying
// entries from its writable runtime. cp -P copies links without following
// them. The caller checks link containment before invoking the core.
func CopyValidationAssets(ctx context.Context, paths []string, dest string) error {
	if len(paths) == 0 {
		return ctx.Err()
	}
	args := append([]string{"-R", "-P"}, paths...)
	cmd := exec.CommandContext(ctx, "/bin/cp", append(args, dest)...)
	if identity, ok := ctx.Value(executionIdentityKey{}).(executionIdentity); ok {
		if err := setExecutionIdentity(cmd, identity, true); err != nil {
			return err
		}
	}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return diag.New("diagnostic.geo.copy", "could not copy runtime assets for isolated configuration validation")
	}
	return nil
}
