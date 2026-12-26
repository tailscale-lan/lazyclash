package connections

import (
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func TestConnectionsSearchMatchesEachMetadataFieldWithoutCrossingBoundaries(t *testing.T) {
	entry := controller.Connection{
		ID: "id-token", Rule: "rule-token", RulePayload: "payload-token", Chains: []string{"first chain", "second chain"},
		Metadata: controller.ConnectionMetadata{Host: "host-token", SourceIP: "192.0.2.11", SourcePort: "12345", DestinationIP: "198.51.100.22", DestinationPort: "443", Network: "network-token", Type: "type-token", Process: "process-token", ProcessPath: "/tmp/process-path-token"},
	}
	m := New(i18n.New(i18n.English))
	m.Regex = true
	for _, field := range []string{entry.ID, entry.Metadata.Host, entry.Metadata.SourceIP, entry.Metadata.SourcePort, entry.Metadata.DestinationIP, entry.Metadata.DestinationPort, entry.Metadata.Network, entry.Metadata.Type, entry.Metadata.Process, entry.Metadata.ProcessPath, entry.Rule, entry.RulePayload, entry.Chains[0], entry.Chains[1]} {
		m.Search.SetValue("^" + strings.ReplaceAll(field, ".", `\.`) + "$")
		match, err := m.Filter().Matcher()
		if err != nil || !match(entry) {
			t.Fatalf("field %q was not independently searchable: %v", field, err)
		}
	}
	for _, query := range []string{"id-token host-token", "192.0.2.11 12345", "first chain second chain"} {
		for _, regular := range []bool{false, true} {
			m.Regex = regular
			m.Search.SetValue(query)
			match, err := m.Filter().Matcher()
			if err != nil || match(entry) {
				t.Fatalf("query %q regular=%t crossed field boundaries: %v", query, regular, err)
			}
		}
	}
}
