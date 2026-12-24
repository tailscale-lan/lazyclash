package mihomo

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
)

// BuildOptions describes the inputs pinned by one configuration generation.
type BuildOptions struct {
	Base               []byte
	GlobalOverride     []byte
	Overrides          []byte
	Edits              ConfigEdits
	Controller, Secret string
	MixedPort          int
	Listeners          ListenerOptions
	ProxyUsers         []string
	AccessRules        *AccessRules // nil uses the fresh instance policy.
	Mode               string
	General            GeneralSettings
	DNSOverride        DNSOverride
	Bypass             string // Normalized shared bypass entries, separated by commas.
	TUN                bool
	ServiceName        string
}

// Build preserves unknown Mihomo fields and delegates their final semantics to
// the installed core's -t validation. Errors never include configuration values.
func Build(opts BuildOptions) ([]byte, error) {
	return build(opts, nil)
}

// BuildWithReport uses the same pipeline as Build and captures the data needed
// by the editor. Rows remain available when final validation rejects the draft.
func BuildWithReport(opts BuildOptions) ([]byte, ConfigEditView, error) {
	var report ConfigEditView
	raw, err := build(opts, &report)
	return raw, report, err
}

func build(opts BuildOptions, report *ConfigEditView) ([]byte, error) {
	cfg, err := decodeConfig(opts.Base)
	if err != nil {
		return nil, diag.New("diagnostic.config.sourceLayer", "original configuration: %w", err)
	}
	if opts.General == (GeneralSettings{}) {
		opts.General = DefaultGeneralSettings()
	}
	mode := cmp.Or(opts.Mode, DefaultMode)
	dns, err := opts.DNSOverride.fields()
	if err != nil {
		return nil, err
	}
	policy := instancePolicy{
		general:   opts.General.fields(opts.TUN),
		dns:       dns,
		listeners: opts.listenerFields(),
		tun:       opts.TUN,
	}
	policy.general["mode"] = mode
	if err := applyOverrideLayers(cfg, opts.GlobalOverride, opts.Overrides, policy, report); err != nil {
		return nil, err
	}
	if err := validateContainers(cfg); err != nil {
		return nil, err
	}
	if err := applyConfigEdits(cfg, opts.Edits, report); err != nil {
		return nil, err
	}
	if report != nil {
		collectOutboundReferences(cfg, report)
	}
	// Validate the supplied mode before materializing the instance setting.
	if _, err := configMode(cfg); err != nil {
		return nil, err
	}
	if !ValidMode(mode) {
		return nil, diag.New("diagnostic.api.mode", "Mihomo mode must be rule, global or direct")
	}
	if err := opts.General.apply(cfg, policy.general); err != nil {
		return nil, err
	}
	if err := cfg.applyDNSOverride(policy.dns); err != nil {
		return nil, err
	}
	if err := applyGeoDefaults(cfg); err != nil {
		return nil, err
	}
	if err := validateContainers(cfg); err != nil {
		return nil, err
	}
	if err := normalizeProviderPaths(cfg); err != nil {
		return nil, err
	}
	if err := validateReferences(cfg); err != nil {
		return nil, err
	}
	// Add these after validation so its errors keep the numbering of the user's rules.
	if err := applyBypass(cfg, len(opts.Edits.Rules.Prepend), opts.Bypass); err != nil {
		return nil, err
	}
	if err := opts.applyListeners(cfg, policy.listeners); err != nil {
		return nil, err
	}
	return cfg.encode()
}

// On reload Mihomo defaults an omitted mode to the previous process value.
// Materialize the cold-start default so validation, reload and restart agree.
func applyGeoDefaults(cfg map[string]any) error {
	if cfg["geodata-mode"] == nil {
		cfg["geodata-mode"] = false
	}
	urls, ok := cfg["geox-url"].(map[string]any)
	if !ok {
		if cfg["geox-url"] != nil {
			return diag.New("diagnostic.config.geoURLs", "geox-url must be a mapping of GEO download URLs")
		}
		urls = make(map[string]any)
		cfg["geox-url"] = urls
	}
	for kind, source := range geodata.DefaultURLs() {
		if urls[kind] == nil {
			urls[kind] = source
		}
	}
	return nil
}

var sourceRoutingFields = []string{"proxies", "proxy-groups", "proxy-providers", "rules", "rule-providers"}
var sourceSettingsFields = []string{"mode", "dns", "hosts", "sniffer", "profile"}

// ValidateSource checks that a downloaded document contains Mihomo fields.
// Build checks its complete routing and the application's runtime constraints.
func ValidateSource(raw []byte) error {
	cfg, err := decodeConfig(raw)
	if err != nil {
		return err
	}
	// Mihomo ignores unknown YAML fields, so -t alone accepts an API error
	// object or another core's document as an empty, direct-routing profile.
	// Identify the downloaded format before building an effective configuration.
	hasRouting := false
	for _, key := range sourceRoutingFields {
		if _, exists := cfg[key]; exists {
			hasRouting = true
			break
		}
	}
	for _, key := range []string{"outbounds", "inbounds"} {
		if _, exists := cfg[key]; exists && !hasRouting {
			return diag.New("diagnostic.config.otherCore", "subscription appears to use another core's configuration format; expected Mihomo YAML")
		}
	}
	hasField := hasRouting
	for _, key := range sourceSettingsFields {
		if _, exists := cfg[key]; exists {
			hasField = true
			break
		}
	}
	if !hasField {
		return diag.New("diagnostic.config.noFields", "subscription contains no recognized Mihomo configuration fields")
	}
	return validateContainers(cfg)
}

func configEntries(cfg map[string]any, key string) ([]any, error) {
	value, exists := cfg[key]
	if !exists || value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, diag.New("diagnostic.config.list", "Mihomo %s must be a YAML list", key)
	}
	return items, nil
}

func configRules(cfg map[string]any) ([]string, error) {
	entries, err := configEntries(cfg, "rules")
	if err != nil {
		return nil, err
	}
	rules := make([]string, 0, len(entries))
	for _, entry := range entries {
		rule, ok := entry.(string)
		if !ok || strings.TrimSpace(rule) == "" {
			return nil, diag.New("diagnostic.config.ruleStrings", "Mihomo rules must contain nonempty strings")
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

// GLOBAL may be an explicit group, or the core creates it automatically. The
// remaining names are concrete outbounds installed before parsing user entries.
var builtinOutbounds = map[string]bool{
	"DIRECT": true, "REJECT": true, "REJECT-DROP": true,
	"COMPATIBLE": true, "PASS": true, "PASS-RULE": true,
}

func validateContainers(cfg map[string]any) error {
	names := make(map[string]bool)
	for _, key := range []string{"proxies", "proxy-groups"} {
		entries, err := configEntries(cfg, key)
		if err != nil {
			return err
		}
		for i, item := range entries {
			entry, ok := item.(map[string]any)
			if !ok {
				return invalidEntryError(key, i)
			}
			name, named := entry["name"].(string)
			kind, typed := entry["type"].(string)
			if !named || !typed || strings.TrimSpace(name) == "" || strings.TrimSpace(kind) == "" {
				return invalidEntryError(key, i)
			}
			if names[name] || builtinOutbounds[name] || (key == "proxies" && name == "GLOBAL") {
				return diag.New("diagnostic.config.names", "Mihomo %s entry %d has a duplicate or reserved outbound name", key, i+1)
			}
			names[name] = true
		}
	}
	if _, err := configRules(cfg); err != nil {
		return err
	}
	for _, key := range []string{"proxy-providers", "rule-providers"} {
		value, exists := cfg[key]
		if !exists || value == nil {
			continue
		}
		providers, ok := value.(map[string]any)
		if !ok {
			return diag.New("diagnostic.config.mapping", "Mihomo %s must be a mapping", key)
		}
		for name, item := range providers {
			if _, ok := item.(map[string]any); !ok || name == "" {
				return diag.New("diagnostic.config.namedMappings", "Mihomo %s entries must be named mappings", key)
			}
		}
	}
	return nil
}

func invalidEntryError(key string, index int) error {
	return diag.New("diagnostic.config.entry", "Mihomo %s entry %d requires a mapping with nonempty name and type", key, index+1)
}

func stringReferences(entry map[string]any, key string) ([]string, bool) {
	value, exists := entry[key]
	if !exists || value == nil {
		return nil, true
	}
	if refs, ok := value.([]string); ok {
		for _, ref := range refs {
			if strings.TrimSpace(ref) == "" {
				return nil, false
			}
		}
		return refs, true
	}
	items, ok := value.([]any)
	if !ok {
		return nil, false
	}
	refs := make([]string, 0, len(items))
	for _, item := range items {
		ref, ok := item.(string)
		if !ok || strings.TrimSpace(ref) == "" {
			return nil, false
		}
		refs = append(refs, ref)
	}
	return refs, true
}

func validateReferences(cfg map[string]any) error {
	outbounds := make(map[string]bool)
	concrete := make(map[string]bool)
	for name := range builtinOutbounds {
		outbounds[name], concrete[name] = true, true
	}
	nodes, _ := configEntries(cfg, "proxies")
	groups, _ := configEntries(cfg, "proxy-groups")
	for _, item := range nodes {
		entry := item.(map[string]any)
		name := entry["name"].(string)
		outbounds[name], concrete[name] = true, true
	}
	for _, item := range groups {
		entry := item.(map[string]any)
		outbounds[entry["name"].(string)] = true
	}
	providers, _ := cfg["proxy-providers"].(map[string]any)
	edges := make(map[string][]string)
	for i, item := range groups {
		group := item.(map[string]any)
		name := group["name"].(string)
		refs, ok := stringReferences(group, "proxies")
		if !ok {
			return diag.New("diagnostic.config.groupMembers", "proxy-groups[%d].proxies requires a list of nonempty names", i+1)
		}
		for _, ref := range refs {
			if !outbounds[ref] {
				return diag.New("diagnostic.config.unknownOutbound", "proxy-groups[%d].proxies references an unknown outbound", i+1)
			}
			edges[name] = append(edges[name], ref)
		}
		uses, ok := stringReferences(group, "use")
		if !ok {
			return diag.New("diagnostic.config.groupProviders", "proxy-groups[%d].use requires a list of nonempty names", i+1)
		}
		for _, ref := range uses {
			if _, ok := providers[ref]; !ok {
				return diag.New("diagnostic.config.unknownProvider", "proxy-groups[%d].use references an unknown proxy provider", i+1)
			}
		}
		if value := group["empty-fallback"]; value != nil && value != "" {
			fallback, ok := value.(string)
			if !ok || !concrete[fallback] {
				return diag.New("diagnostic.config.groupFallback", "proxy-groups[%d].empty-fallback must reference a concrete outbound", i+1)
			}
		}
	}
	if hasReferenceCycle(edges) {
		return diag.New("diagnostic.config.referenceCycle", "proxy-groups contain a reference cycle")
	}
	// Nodes may dial through groups or other nodes. Validate the complete
	// namespace, including node-to-node loops.
	outbounds["GLOBAL"] = true // Implicit GLOBAL is created after explicit groups.
	for i, item := range nodes {
		node := item.(map[string]any)
		value := node["dialer-proxy"]
		if value == nil || value == "" {
			continue
		}
		ref, ok := value.(string)
		if !ok || !outbounds[ref] {
			return diag.New("diagnostic.config.unknownDialer", "proxies[%d].dialer-proxy references an unknown outbound", i+1)
		}
		edges[node["name"].(string)] = append(edges[node["name"].(string)], ref)
	}
	if hasReferenceCycle(edges) {
		return diag.New("diagnostic.config.dialerCycle", "outbound dialer references contain a cycle")
	}
	return validateRuleReferences(cfg, outbounds)
}

func validateRuleReferences(cfg map[string]any, outbounds map[string]bool) error {
	ruleProviders, _ := cfg["rule-providers"].(map[string]any)
	subRules, ok := cfg["sub-rules"].(map[string]any)
	if cfg["sub-rules"] != nil && !ok {
		return diag.New("diagnostic.config.subRulesMapping", "sub-rules requires a mapping of named rule lists")
	}
	rules, _ := configRules(cfg)
	for i, rule := range rules {
		kind, payload, target := RuleFields(rule)
		if kind == "SUB-RULE" {
			if _, exists := subRules[target]; !exists {
				return diag.New("diagnostic.config.ruleSubRule", "rules[%d] references an unknown sub-rule", i+1)
			}
		} else if target != "" && !outbounds[target] {
			return diag.New("diagnostic.config.ruleOutbound", "rule %d references an unknown outbound", i+1)
		}
		if kind == "RULE-SET" && target != "" {
			if _, exists := ruleProviders[payload]; !exists {
				return diag.New("diagnostic.config.ruleProvider", "rule %d references an unknown rule provider", i+1)
			}
		}
	}
	edges := make(map[string][]string)
	for i, name := range slices.Sorted(maps.Keys(subRules)) {
		rules, ok := stringReferences(subRules, name)
		if name == "" || !ok {
			return diag.New("diagnostic.config.subRulesList", "sub-rules entry %d requires a name and a list of nonempty rules", i+1)
		}
		for j, rule := range rules {
			kind, payload, target := RuleFields(rule)
			switch {
			case kind == "SUB-RULE":
				if _, exists := subRules[target]; !exists {
					return diag.New("diagnostic.config.nestedSubRule", "sub-rules entry %d rule %d references an unknown sub-rule", i+1, j+1)
				}
				edges[name] = append(edges[name], target)
			case target != "" && !outbounds[target]:
				return diag.New("diagnostic.config.nestedRuleOutbound", "sub-rules entry %d rule %d references an unknown outbound", i+1, j+1)
			}
			if kind == "RULE-SET" && target != "" {
				if _, exists := ruleProviders[payload]; !exists {
					return diag.New("diagnostic.config.nestedRuleProvider", "sub-rules entry %d rule %d references an unknown rule provider", i+1, j+1)
				}
			}
		}
	}
	if hasReferenceCycle(edges) {
		return diag.New("diagnostic.config.subRuleCycle", "sub-rules contains a reference cycle")
	}
	return nil
}

// RuleFields separates the type, payload and outbound (or sub-rule) target of
// a raw Mihomo rule. It does not validate the rule or interpret its payload.
func RuleFields(rule string) (kind, payload, target string) {
	typeName, rest, found := strings.Cut(rule, ",")
	kind = strings.ToUpper(strings.TrimSpace(typeName))
	if !found {
		return kind, "", ""
	}
	// Mihomo uses the final comma for rules that accept commas in the payload.
	// Syntax inside a logical expression or regular expression belongs to the core.
	switch kind {
	case "MATCH":
		target, _, _ = strings.Cut(rest, ",")
	case "AND", "OR", "NOT", "SUB-RULE", "DOMAIN-REGEX", "PROCESS-NAME-REGEX", "PROCESS-PATH-REGEX":
		if last := strings.LastIndex(rest, ","); last >= 0 {
			payload, target = rest[:last], rest[last+1:]
		} else {
			target = rest
		}
	default:
		payload, rest, _ = strings.Cut(rest, ",")
		target, _, _ = strings.Cut(rest, ",")
	}
	return kind, strings.TrimSpace(payload), strings.TrimSpace(target)
}

func hasReferenceCycle(edges map[string][]string) bool {
	state := make(map[string]uint8)
	var visit func(string) bool
	visit = func(name string) bool {
		if state[name] == 1 {
			return true
		}
		if state[name] == 2 {
			return false
		}
		state[name] = 1
		for _, next := range edges[name] {
			if visit(next) {
				return true
			}
		}
		state[name] = 2
		return false
	}
	for name := range edges {
		if visit(name) {
			return true
		}
	}
	return false
}
