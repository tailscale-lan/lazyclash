package mihomo

import (
	"bytes"
	"io"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/diag"
)

// A document is private to a single build or edit. Apply all changes to its
// fields before serializing, including the instance's listener and TUN policy.
type configDocument map[string]any

// ConfigDiffFields exposes the builder's normalized values, including
// ordered policies, without applying any additional instance settings.
func ConfigDiffFields(raw []byte) (map[string]any, error) {
	return decodeConfig(raw)
}

func decodeConfig(raw []byte) (configDocument, error) {
	cfg, _, err := decodeConfigWithNode(raw)
	return cfg, err
}

func decodeConfigWithNode(raw []byte) (configDocument, *yaml.Node, error) {
	if len(raw) > MaxConfigSize || len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil, configSizeError()
	}
	var doc yaml.Node
	d := yaml.NewDecoder(bytes.NewReader(raw))
	if err := d.Decode(&doc); err != nil {
		return nil, nil, invalidConfigMapping()
	}
	cfg, err := configFields(&doc)
	if err != nil || cfg == nil {
		return nil, nil, invalidConfigMapping()
	}
	if err := d.Decode(&yaml.Node{}); err != io.EOF {
		return nil, nil, diag.New("diagnostic.config.yamlDocuments", "invalid Mihomo YAML: multiple documents are not supported")
	}
	return cfg, &doc, nil
}

func configSizeError() error {
	return diag.New("diagnostic.config.yamlSize", "Mihomo YAML must be nonempty and at most 8 MiB")
}

func invalidConfigMapping() error {
	return diag.New("diagnostic.config.yamlMapping", "invalid Mihomo YAML: expected one mapping with unique keys")
}

// yaml.v3 chooses the map type from key tags before decoding the keys.
// An explicit !!binary key, for example, can still decode to a string.
func stringMapping(value any) map[string]any {
	switch fields := value.(type) {
	case map[string]any:
		return fields
	case map[any]any:
		converted := make(map[string]any, len(fields))
		for key, value := range fields {
			name, ok := key.(string)
			if !ok {
				return nil
			}
			converted[name] = value
		}
		return converted
	}
	return nil
}

func (cfg configDocument) encode() ([]byte, error) {
	out, err := encodeConfigYAML(cfg)
	if err != nil || !needsKeyCheck(map[string]any(cfg)) {
		return out, err
	}
	// Only unusual native mappings need the normalized key text. Aliases
	// and real merge instructions have already been expanded by the decoder.
	var doc yaml.Node
	if yaml.Unmarshal(out, &doc) != nil || !checkMappingKeys(&doc) {
		return nil, invalidConfigMapping()
	}
	return encodeConfigYAML(&doc)
}

// Stop the encoder as soon as merged fields or expanded aliases exceed the
// output limit. The YAML encoder wraps writer errors, so record the cause.
type configBuffer struct {
	bytes.Buffer
	overflow bool
}

func (out *configBuffer) Write(p []byte) (int, error) {
	if len(p) > MaxConfigSize-out.Len() {
		out.overflow = true
		return 0, io.ErrShortWrite
	}
	return out.Buffer.Write(p)
}

func encodeConfigYAML(value any) ([]byte, error) {
	var out configBuffer
	enc := yaml.NewEncoder(&out)
	if enc.Encode(value) != nil || enc.Close() != nil {
		if out.overflow {
			return nil, configSizeError()
		}
		return nil, diag.New("diagnostic.config.encode", "cannot encode Mihomo YAML")
	}
	return out.Bytes(), nil
}

func needsKeyCheck(value any) bool {
	switch v := value.(type) {
	case map[any]any:
		return true
	case map[string]any:
		if _, exists := v["<<"]; exists {
			return true
		}
		for _, child := range v {
			if needsKeyCheck(child) {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if needsKeyCheck(item) {
				return true
			}
		}
	case dnsPolicy:
		for _, entry := range v {
			if needsKeyCheck(entry.value) {
				return true
			}
		}
	}
	return false
}

func checkMappingKeys(n *yaml.Node) bool {
	if n.Kind == yaml.MappingNode {
		keys := make(map[string]bool, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			if keys[key.Value] {
				return false
			}
			keys[key.Value] = true
			if key.Value == "<<" {
				key.Tag, key.Style = "!!str", yaml.DoubleQuotedStyle
			}
		}
	}
	for _, child := range n.Content {
		if !checkMappingKeys(child) {
			return false
		}
	}
	return true
}
