package app

import (
	"net"
	"net/netip"
	"slices"
	"strconv"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/process"
)

// Redir UDP is optional. Its owned socket can mask whether the new listener
// will bind successfully until Mihomo releases the old one.
func redirOwnsUDPConflict(pid int, old mihomo.ListenerOptions, target mihomo.ListenerEndpoint) bool {
	port := old.SupportedListeners().RedirPort
	redir := mihomo.ListenerEndpoint{Network: "udp", Address: old.ProxyListenAddress(port)}
	if port == 0 || !target.Conflicts(redir) {
		return false
	}
	sockets, err := process.Listeners(pid, map[int]bool{port: true})
	if err != nil {
		return false
	}
	host, _, _ := net.SplitHostPort(target.Address)
	ip, _ := netip.ParseAddr(host)
	targetIPv4 := host == "" || ip.Unmap().Is4()
	found := false
	for _, socket := range sockets {
		if socket.Owned && socket.Matches(redir.Network, redir.Address) {
			found = true
		}
		// /proc omits IPV6_V6ONLY. A wildcard in the other family may
		// coexist with the target. Let the actual bind settle that case.
		if !socket.Owned && socket.Address.Addr().Is4() == targetIPv4 &&
			target.Conflicts(mihomo.ListenerEndpoint{Network: socket.Network, Address: socket.Address.String()}) {
			return false
		}
	}
	return found
}

func (a *App) confirmListenerSockets(pid int, old, next manifest) error {
	if !a.hasLiveListeners() {
		return nil // The in-memory service has no kernel sockets.
	}
	oldEndpoints := old.Listeners.Endpoints(old.Controller, old.Port)
	required := next.Listeners.Endpoints(next.Controller, next.Port)
	permitted := slices.Clone(required)
	// Mihomo attempts UDP for Redir but supports TCP-only operation. Retire its
	// previous UDP socket when that port is disabled or its bind scope changes.
	oldEndpoints = appendOptionalRedirUDP(oldEndpoints, old.Listeners)
	permitted = appendOptionalRedirUDP(permitted, next.Listeners)
	ports := make(map[int]bool)
	for _, endpoints := range [][]mihomo.ListenerEndpoint{oldEndpoints, required} {
		for _, ep := range endpoints {
			_, port, _ := net.SplitHostPort(ep.Address)
			n, _ := strconv.Atoi(port)
			ports[n] = true
		}
	}
	listeners, err := process.Listeners(pid, ports)
	if err != nil {
		return diag.New("diagnostic.settings.listenerInspect", "could not inspect the managed Mihomo process sockets: %w", err)
	}
	var missing error
	for _, ep := range required {
		if slices.ContainsFunc(listeners, func(s process.Listener) bool { return s.Owned && s.Matches(ep.Network, ep.Address) }) {
			continue
		}
		// Mixed and SOCKS close TCP when their UDP bind fails. Check every
		// missing endpoint for the actual bind error before reporting one
		// that is merely absent. A successful probe does not prove ownership.
		if err := probeListener(ep); err != nil {
			return err
		}
		if missing == nil {
			missing = diag.New("diagnostic.settings.listenerSocketMissing", "the managed Mihomo process does not own the expected %s listener at %s", ep.Network, ep.Address)
		}
	}
	if missing != nil {
		return missing
	}
	for _, s := range listeners {
		matches := func(ep mihomo.ListenerEndpoint) bool { return s.Matches(ep.Network, ep.Address) }
		if s.Owned && slices.ContainsFunc(oldEndpoints, matches) && !slices.ContainsFunc(permitted, matches) {
			return diag.New("diagnostic.settings.listenerSocketStale", "the managed Mihomo process still owns the previous %s listener at %s", s.Network, s.Address.String())
		}
	}
	return nil
}

func appendOptionalRedirUDP(endpoints []mihomo.ListenerEndpoint, opts mihomo.ListenerOptions) []mihomo.ListenerEndpoint {
	if opts = opts.SupportedListeners(); opts.RedirPort != 0 {
		return append(endpoints, mihomo.ListenerEndpoint{Network: "udp", Address: opts.ProxyListenAddress(opts.RedirPort)})
	}
	return endpoints
}
