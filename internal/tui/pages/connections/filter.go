package connections

import (
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type Filter struct {
	Query string
	widget.MatchOptions
}

// Match fields independently, just like rules, so anchors describe a field
// and an expression cannot accidentally span unrelated connection metadata.
func (f Filter) Matcher() (func(controller.Connection) bool, error) {
	match, err := f.MatchOptions.Matcher(f.Query)
	if err != nil {
		return nil, err
	}
	return func(c controller.Connection) bool {
		md := c.Metadata
		for _, value := range []string{c.ID, md.Host, md.SourceIP, md.SourcePort, md.DestinationIP, md.DestinationPort,
			md.Network, md.Type, md.Process, md.ProcessPath, c.Rule, c.RulePayload} {
			if match(value) {
				return true
			}
		}
		for _, chain := range c.Chains {
			if match(chain) {
				return true
			}
		}
		return false
	}, nil
}
