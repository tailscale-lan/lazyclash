// Package process checks process identity and socket ownership.
package process

import (
	"net"
	"net/netip"
	"slices"
	"strconv"
)

// Listener describes a socket in the inspected process network namespace.
// Owned reports whether the process holds its file descriptor.
type Listener struct {
	Network string
	Address netip.AddrPort
	Owned   bool
}

// Matches reports whether the socket would satisfy the requested bind.
// Go may choose a dual-stack IPv6 socket for the IPv4 wildcard. Explicit
// interface addresses must match exactly, even when a wildcard could accept
// a connection directed to that interface.
func (s Listener) Matches(network, address string) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil || s.Network != network || port != strconv.Itoa(int(s.Address.Port())) {
		return false
	}
	ip := s.Address.Addr()
	if host == "" || host == "0.0.0.0" {
		return ip.IsUnspecified()
	}
	want, err := netip.ParseAddr(host)
	return err == nil && ip == want.Unmap()
}

func OwnsTCP(pid int, address string) bool {
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	n, _ := strconv.Atoi(port)
	listeners, err := Listeners(pid, map[int]bool{n: true})
	return err == nil && slices.ContainsFunc(listeners, func(s Listener) bool { return s.Owned && s.Matches("tcp", address) })
}

func OwnsUDP(pid int, ports []int) bool {
	missing := make(map[int]bool)
	for _, port := range ports {
		if port != 0 {
			missing[port] = true
		}
	}
	if len(missing) == 0 {
		return true
	}
	listeners, err := Listeners(pid, missing)
	for _, s := range listeners {
		if s.Owned && s.Network == "udp" {
			delete(missing, int(s.Address.Port()))
		}
	}
	return err == nil && len(missing) == 0
}
