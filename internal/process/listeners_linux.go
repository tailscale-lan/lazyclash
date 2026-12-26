package process

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Listeners reads TCP listeners and bound UDP sockets for the requested ports,
// or all ports when ports is nil. The tables belong to the PID's namespace.
// Only entries whose inode also appears in the PID's file descriptors belong to it.
func Listeners(pid int, ports map[int]bool) ([]Listener, error) {
	if pid <= 0 {
		return nil, os.ErrNotExist
	}
	proc := processDir(pid)
	fdDir := filepath.Join(proc, "fd")
	fds, err := os.ReadDir(fdDir)
	if err != nil {
		return nil, err
	}
	owned := make(map[string]bool)
	for _, fd := range fds {
		target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
		if errors.Is(err, os.ErrNotExist) {
			continue // A connection can close while listing descriptors.
		}
		if err != nil {
			return nil, err
		}
		if inode, ok := strings.CutPrefix(target, "socket:["); ok {
			owned[strings.TrimSuffix(inode, "]")] = true
		}
	}
	var result []Listener
	for _, table := range []string{"tcp", "tcp6", "udp", "udp6"} {
		file, err := os.Open(filepath.Join(proc, "net", table))
		if errors.Is(err, os.ErrNotExist) && strings.HasSuffix(table, "6") {
			continue // IPv6 tables are absent when the kernel disables IPv6.
		}
		if err != nil {
			return nil, err
		}
		network := strings.TrimSuffix(table, "6")
		state := "0A" // TCP_LISTEN
		if network == "udp" {
			state = "07" // An unconnected, bound UDP socket.
		}
		rows := bufio.NewScanner(file)
		for rows.Scan() {
			fields := strings.Fields(rows.Text())
			if len(fields) < 10 || fields[3] != state {
				continue
			}
			host, portHex, _ := strings.Cut(fields[1], ":")
			port, err := strconv.ParseUint(portHex, 16, 16)
			if err != nil || ports != nil && !ports[int(port)] {
				continue
			}
			raw, err := hex.DecodeString(host)
			if err != nil || (len(raw) != 4 && len(raw) != 16) {
				_ = file.Close()
				return nil, os.ErrInvalid
			}
			for i := 0; i < len(raw); i += 4 {
				binary.BigEndian.PutUint32(raw[i:], binary.NativeEndian.Uint32(raw[i:]))
			}
			ip, _ := netip.AddrFromSlice(raw)
			result = append(result, Listener{Network: network, Address: netip.AddrPortFrom(ip.Unmap(), uint16(port)), Owned: owned[fields[9]]})
		}
		_ = file.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return result, nil
}
