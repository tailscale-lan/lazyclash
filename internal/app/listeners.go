package app

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/process"
	"github.com/nelvko/lazyclash/internal/service"
)

// Mihomo resolves these paths relative to its stable -d directory. It unlinks
// an existing Unix socket name and serves it without API authentication.
func (a *App) listenerPath(path string) string {
	if path == "" {
		return ""
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	_, _, runtime := a.paths()
	return filepath.Join(runtime, path)
}

func (a *App) controlSocket() string {
	_, _, runtime := a.paths()
	return filepath.Join(runtime, mihomo.ControlSocketName)
}

// Live backends verify kernel socket ownership. In-memory backends do not
// create operating-system listeners or bind real Unix socket paths.
func (a *App) hasLiveListeners() bool {
	switch a.Service.(type) {
	case *service.Systemd, *service.Builtin:
		return true
	}
	return false
}

func (a *App) checkControlSocketLength() error {
	const maxLinuxSocketPath = 107 // sockaddr_un.sun_path also holds the terminating NUL.
	if a.hasLiveListeners() && len(a.controlSocket()) > maxLinuxSocketPath {
		return diag.New("diagnostic.runtime.socketPathLength", "Mihomo control socket path exceeds the Unix socket limit (%d bytes); choose a shorter data directory", maxLinuxSocketPath)
	}
	return nil
}

func (a *App) checkListenerFiles(ctx context.Context, next RuntimeSettings) error {
	if !next.ExternalControlPaused && next.HTTPSAddress != "" {
		cert, err := a.readControllerPEM(next.CertificatePath)
		if err != nil {
			return err
		}
		key, err := a.readControllerPEM(next.PrivateKeyPath)
		if err != nil {
			return err
		}
		if _, err := tls.X509KeyPair(cert, key); err != nil {
			return diag.New("diagnostic.settings.tlsKeyPair", "HTTPS requires a matching PEM certificate and private key")
		}
	}
	return a.checkControlSocket(ctx)
}

func (a *App) controlSocketOwner(socket string) (int, error) {
	uid := os.Geteuid()
	if s := a.systemService(); s != nil {
		var err error
		uid, _, err = s.Identity()
		if err != nil {
			return 0, err
		}
	}
	dir, err := os.Lstat(filepath.Dir(socket))
	private := diag.New("diagnostic.settings.socketPrivate", "the Unix socket requires an existing private directory accessible only to the Mihomo account")
	if err != nil || !dir.IsDir() || dir.Mode().Perm() != 0700 {
		return 0, private
	}
	stat, ok := dir.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != uid {
		return 0, private
	}
	return uid, nil
}

func (a *App) checkControlSocket(ctx context.Context) error {
	_, err := a.inspectControlSocket(ctx, true)
	return err
}

// A returned file describes an owned socket with no listener.
func (a *App) inspectControlSocket(ctx context.Context, allowRunning bool) (os.FileInfo, error) {
	if err := a.checkControlSocketLength(); err != nil {
		return nil, err
	}
	return a.inspectSocketAt(ctx, a.controlSocket(), allowRunning)
}

func (a *App) inspectSocketAt(ctx context.Context, socket string, allowRunning bool) (os.FileInfo, error) {
	uid, err := a.controlSocketOwner(socket)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(socket)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	occupied := diag.New("diagnostic.settings.socketOccupied", "the Unix socket path already exists and does not belong to this listener")
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		return nil, occupied
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(owner.Uid) != uid {
		return nil, occupied
	}
	d := net.Dialer{Timeout: 250 * time.Millisecond}
	conn, err := d.DialContext(ctx, "unix", socket)
	if err != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return info, nil
	}
	if err != nil {
		return nil, occupied
	}
	defer conn.Close()
	if !allowRunning {
		return nil, occupied
	}
	status, err := a.Service.Inspect(ctx)
	if err != nil {
		return nil, err
	}
	// The backend's ready hook may still be running after Mihomo binds the socket.
	if (!status.Active && status.State != "activating") || status.PID <= 0 || socketPeerPID(conn.(*net.UnixConn)) != status.PID {
		return nil, occupied
	}
	return nil, nil
}

// In system scope the manager is root and runtime belongs to the service
// account. Confine data reads and reject devices, pipes and oversized inputs.
func (a *App) readControllerPEM(name string) ([]byte, error) {
	path := a.listenerPath(name)
	var f *os.File
	var err error
	if a.systemService() != nil {
		_, _, data := a.paths()
		relative, pathErr := filepath.Rel(data, path)
		if pathErr != nil || !filepath.IsLocal(relative) {
			return nil, diag.New("diagnostic.settings.systemTLSPath", "put the system controller certificate and private key inside the Mihomo runtime directory")
		}
		root, rootErr := os.OpenRoot(data)
		if rootErr != nil {
			return nil, rootErr
		}
		defer root.Close()
		f, err = root.OpenFile(relative, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	} else {
		f, err = os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	}
	if err != nil {
		return nil, diag.New("diagnostic.settings.tlsFile", "HTTPS certificate and private key must refer to existing regular files")
	}
	defer f.Close()
	const limit = 1 << 20
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, diag.New("diagnostic.settings.tlsFile", "HTTPS certificate and private key must refer to existing regular files")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return nil, diag.New("diagnostic.settings.tlsFile", "HTTPS certificate and private key must refer to existing regular files")
	}
	return data, nil
}

func (a *App) listenersReady(ctx context.Context, m manifest, pid int) bool {
	m.Listeners = m.Listeners.SupportedListeners()
	for _, port := range []int{m.Port, m.Listeners.HTTPPort, m.Listeners.SOCKSPort, m.Listeners.RedirPort, m.Listeners.TProxyPort} {
		if port != 0 && a.probeProxyHost(ctx, m.Listeners.ProxyDialHost(), port) != nil {
			return false
		}
	}
	udpReady := a.ProbeUDP
	if udpReady == nil {
		udpReady = process.OwnsUDP
	}
	if !udpReady(pid, []int{m.Port, m.Listeners.SOCKSPort, m.Listeners.TProxyPort}) {
		return false
	}
	if a.hasLiveListeners() && m.Controller != "" && !process.OwnsTCP(pid, m.Controller) {
		return false
	}
	d := net.Dialer{Timeout: 250 * time.Millisecond}
	if address := m.Listeners.HTTPSAddress; address != "" {
		if a.hasLiveListeners() && !process.OwnsTCP(pid, address) {
			return false
		}
		target, err := mihomo.ControllerTarget(address)
		if err != nil {
			return false
		}
		// This loopback/local interface check only waits for a TLS handshake.
		// No Authorization header or application data is sent.
		probe, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		conn, err := (&tls.Dialer{NetDialer: &d, Config: &tls.Config{InsecureSkipVerify: true}}).DialContext(probe, "tcp", target)
		cancel()
		if err != nil {
			return false
		}
		_ = conn.Close()
	}
	return true
}

// A stopped settings edit probes newly configured sockets. A start passes an
// empty current manifest to probe every socket. For a running instance, hot apply verifies
// the resulting sockets against the managed PID after Mihomo has rebound them.
func checkRuntimePorts(ctx context.Context, current manifest, next RuntimeSettings, status service.Status) error {
	owned := current.Listeners.Endpoints(current.Controller, current.Port)
	endpoints := next.ListenerEndpoints()
	if status.Active && next.AllowLAN && current.Listeners.ProxyListenHost() != next.ProxyListenHost() {
		// A previous wildcard socket can overlap a nonexistent local IP. Verify
		// the new address separately before skipping occupied, owned ports.
		host := next.ProxyListenHost()
		if ip := net.ParseIP(host); ip != nil && !ip.IsUnspecified() && slices.ContainsFunc(endpoints, func(ep mihomo.ListenerEndpoint) bool {
			return !next.ExternalControlEnabled() || (ep.Address != next.HTTPControllerAddress() && ep.Address != next.HTTPSAddress)
		}) {
			probe, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
			if err != nil {
				return diag.New("diagnostic.settings.proxyBindLocal", "cannot bind the proxy to this local address")
			}
			if err := probe.Close(); err != nil {
				return err
			}
		}
	}
	for _, endpoint := range endpoints {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !status.Active && slices.Contains(owned, endpoint) {
			continue
		}
		if status.Active && slices.ContainsFunc(owned, endpoint.Conflicts) {
			continue
		}
		if err := probeListener(endpoint); err != nil {
			var occupied *occupiedListener
			if status.Active && errors.As(err, &occupied) && redirOwnsUDPConflict(status.PID, current.Listeners, endpoint) {
				continue
			}
			return err
		}
	}
	return ctx.Err()
}

func probeListener(endpoint mihomo.ListenerEndpoint) error {
	var closer io.Closer
	var err error
	if endpoint.Network == "udp" {
		closer, err = net.ListenPacket("udp", endpoint.Address)
	} else {
		closer, err = net.Listen("tcp", endpoint.Address)
	}
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return diag.New("diagnostic.settings.portPermission", "permission denied binding local %s listener %s", endpoint.Network, endpoint.Address)
		}
		if errors.Is(err, syscall.EADDRINUSE) {
			return &occupiedListener{endpoint: endpoint, err: diag.New("diagnostic.settings.portInUse", "local %s port %s is unavailable (address already in use)", endpoint.Network, endpoint.Address)}
		}
		return diag.New("diagnostic.settings.portUnavailable", "local %s port %s is unavailable; no other service was stopped", endpoint.Network, endpoint.Address)
	}
	if err := closer.Close(); err != nil {
		return diag.New("diagnostic.settings.probeCleanup", "port check could not release its temporary socket")
	}
	return nil
}
