package connections

import (
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func Duration(c controller.Connection, now time.Time) string {
	if c.Start.IsZero() || now.Before(c.Start) {
		return "--"
	}
	d := now.Sub(c.Start)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd%02dh", int(d.Hours())/24, int(d.Hours())%24)
	}
}

func Rule(c controller.Connection) string {
	if c.RulePayload == "" {
		return Text(c.Rule)
	}
	return layout.Clean(c.Rule + "(" + c.RulePayload + ")")
}

func Chain(c controller.Connection) string {
	// Mihomo returns the outbound first; display the routing path from the
	// policy group to the final outbound, as in desktop connection inspectors.
	chain := make([]string, len(c.Chains))
	for i, name := range c.Chains {
		chain[len(chain)-1-i] = layout.Clean(name)
	}
	return Text(strings.Join(chain, " → "))
}

func chainCell(c controller.Connection, width int) string {
	chain := Chain(c)
	if ansi.StringWidth(chain) <= width || len(c.Chains) == 0 {
		return layout.Crop(chain, width)
	}
	// The outbound is the meaningful end of a routed chain. Drop intermediate
	// groups before shortening its name; details retain the complete path.
	outbound := Text(c.Chains[0])
	if ansi.StringWidth(outbound)+4 <= width {
		return "… → " + outbound
	}
	return layout.Crop(outbound, width)
}

func Text(s string) string {
	if strings.TrimSpace(s) == "" {
		return "--"
	}
	return layout.Clean(s)
}

func Destination(c controller.Connection) string {
	host := c.Metadata.Host
	if host == "" {
		host = c.Metadata.DestinationIP
	}
	return Address(host, c.Metadata.DestinationPort)
}
func Address(host, port string) string {
	if host == "" {
		return "--"
	}
	if port == "" || port == "0" {
		return layout.Clean(host)
	}
	return layout.Clean(net.JoinHostPort(host, port))
}
