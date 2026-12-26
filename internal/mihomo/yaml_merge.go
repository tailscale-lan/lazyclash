package mihomo

import "slices"

// mergeMapping merges a YAML mapping into a private destination. Incoming
// mappings and sequences are copied, so subsequent edits cannot change a layer.
func mergeMapping(dst, src map[string]any) {
	for key, value := range src {
		dst[key] = mergeValue(dst[key], value)
	}
}

func mergeValue(previous, override any) any {
	switch value := override.(type) {
	case dnsPolicy:
		prior, _ := previous.(dnsPolicy)
		return prior.merge(value)
	case map[string]any:
		if prior, ok := previous.(map[any]any); ok {
			for key, child := range value {
				prior[key] = mergeValue(prior[key], child)
			}
			return prior
		}
		prior, ok := previous.(map[string]any)
		if !ok {
			prior = make(map[string]any, len(value))
		}
		mergeMapping(prior, value)
		return prior
	case map[any]any:
		prior, ok := previous.(map[any]any)
		if !ok {
			prior = make(map[any]any, len(value))
			if fields, ok := previous.(map[string]any); ok {
				for key, child := range fields {
					prior[key] = child
				}
			}
		}
		for key, child := range value {
			prior[key] = mergeValue(prior[key], child)
		}
		return prior
	case []any:
		items := make([]any, len(value))
		for i, child := range value {
			items[i] = mergeValue(nil, child)
		}
		return items
	case []string:
		return slices.Clone(value)
	default:
		return value
	}
}
