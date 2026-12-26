package mihomo

import (
	"bytes"
	"io"
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
	"gopkg.in/yaml.v3"
)

// CheckOverride validates the document independently of its subscription.
func CheckOverride(raw []byte) error {
	_, err := decodeOverride(raw)
	return err
}

func decodeOverride(raw []byte) (map[string]any, error) {
	if len(raw) > MaxConfigSize {
		return nil, diag.New("diagnostic.config.overrideSize", "YAML override exceeds 8 MiB")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	var doc yaml.Node
	err := decoder.Decode(&doc)
	if err == io.EOF {
		return nil, nil
	}
	invalid := func() error {
		return diag.New("diagnostic.config.overridesMapping", "override must be one YAML mapping with unique keys")
	}
	if err != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, invalid()
	}
	if err := decoder.Decode(&yaml.Node{}); err != io.EOF {
		return nil, invalid()
	}
	if !standardYAMLTags(&doc) {
		return nil, diag.New("diagnostic.config.overrideTag", "YAML overrides only accept standard YAML tags")
	}
	fields, err := configFields(&doc)
	if err != nil || fields == nil {
		return nil, invalid()
	}
	for _, key := range []string{"set", "prepend-rules", "append-rules"} {
		if _, exists := fields[key]; exists {
			return nil, diag.New("diagnostic.config.overrideLegacy", "override contains retired field %s. Use native Mihomo fields and the configuration editors", key)
		}
	}
	return fields, nil
}

func standardYAMLTags(node *yaml.Node) bool {
	switch node.ShortTag() {
	case "", "!!map", "!!seq", "!!str", "!!null", "!!bool", "!!int", "!!float",
		"!!timestamp", "!!binary", "!!merge", "!!set", "!!omap", "!!pairs":
	default:
		return false
	}
	for _, child := range node.Content {
		if !standardYAMLTags(child) {
			return false
		}
	}
	return true
}

func applyOverrideLayers(cfg map[string]any, global, profile []byte, policy instancePolicy, report *ConfigEditView) error {
	instance, err := decodeOverride(global)
	if err != nil {
		return diag.New("diagnostic.config.globalOverrideLayer", "global YAML override: %w", err)
	}
	local, err := decodeOverride(profile)
	if err != nil {
		return diag.New("diagnostic.config.profileOverrideLayer", "profile YAML override: %w", err)
	}
	mergeMapping(cfg, instance)
	mergeMapping(cfg, local)
	if report != nil {
		policy.describe(cfg, instance, local, report)
	}
	return nil
}

// These are the same assignments applied by the builder, not a second list of
// managed YAML keys. Compute ownership before validation so drafts retain it.
type instancePolicy struct {
	general, listeners, dns map[string]any
	tun                     bool
}

func (p instancePolicy) describe(cfg, global, local map[string]any, report *ConfigEditView) {
	report.Ownership = make(map[string]FieldOwnership)
	record := func(path string, owner EditSource) {
		var source EditSource
		switch {
		case !definesField(cfg, path):
			// A later layer can replace an entire mapping with null.
		case definesField(local, path):
			source = EditSourceOverlay
		case definesField(global, path):
			source = EditSourceGlobalOverlay
		default:
			source = EditSourceBase
		}
		if owner == "" {
			owner = source
		} else if source == EditSourceOverlay || source == EditSourceGlobalOverlay {
			report.Managed = append(report.Managed, path)
		}
		report.Ownership[path] = FieldOwnership{Input: source, Effective: owner}
	}
	for _, path := range []string{"rules", "proxies", "proxy-groups"} {
		record(path, "")
	}
	for key := range p.general {
		if key == ipv6Key && p.tun {
			record(key, EditSourceTUN)
		} else {
			record(key, EditSourceSettings)
		}
	}
	for key := range p.listeners {
		record(key, EditSourceSettings)
	}
	// These mappings are edited by key, not replaced wholesale.
	record("profile."+storeFakeIPKey, EditSourceSettings)
	record("dns."+dnsListenKey, EditSourceSettings)
	for _, name := range controllerTLSFields {
		record("tls."+name, EditSourceSettings)
	}
	for _, key := range []string{dnsEnableKey, "enhanced-mode", ipv6Key} {
		var owner EditSource
		if key == dnsEnableKey && p.tun {
			owner = EditSourceTUN
		} else if _, ok := p.dns[key]; ok {
			owner = EditSourceSettings
		}
		record("dns."+key, owner)
	}
	dns, _ := cfg["dns"].(map[string]any)
	for _, upstream := range tunDNSDefaults {
		// Match deployment order: apply the instance field first, then
		// let TUN supply only missing upstreams.
		var owner EditSource
		layer := dns
		if _, ok := p.dns[upstream.key]; ok {
			owner, layer = EditSourceSettings, p.dns
		}
		if p.tun && upstream.missing(layer) {
			owner = EditSourceTUNDefault
		}
		record("dns."+upstream.key, owner)
	}
	slices.Sort(report.Managed)
}

func definesField(layer map[string]any, path string) bool {
	parent, child, nested := strings.Cut(path, ".")
	value, exists := layer[parent]
	if nested {
		fields, _ := value.(map[string]any)
		_, exists = fields[child]
	}
	return exists
}
