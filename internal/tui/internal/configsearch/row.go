// Package configsearch defines the searchable fields of configuration lists.
package configsearch

import "strconv"

// Row represents a rule (type, payload, policy) or an outbound (type, name,
// empty target). Index is the original zero-based position before filtering.
type Row struct {
	Kind, Value, Target string
	Index               int
}

// Matches keeps regular expressions within one field. The displayed number
// starts at one; index:<n> uses Mihomo's zero-based numbering.
func (r Row) Matches(match func(string) bool) bool {
	return match(r.Kind) || match(r.Value) || match(r.Target) ||
		match("#"+strconv.Itoa(r.Index+1)) || match("index:"+strconv.Itoa(r.Index))
}
