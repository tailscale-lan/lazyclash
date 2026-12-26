package sysproxy

import (
	"context"
	"encoding/hex"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// CurrentDesktop identifies the foreground caller's own active local login.
// A user's systemd manager and session bus can be shared with SSH logins.
func CurrentDesktop(ctx context.Context) string {
	if runtime.GOOS != "linux" {
		return ""
	}
	uid := os.Getuid()
	runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
	if runtimeDir != "/run/user/"+strconv.Itoa(uid) || !ownedSessionSocket(runtimeDir, uid) {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	showSelf := func() (map[string]string, error) {
		// The trusted system login manager must answer even when the caller
		// supplied a custom PATH or DBUS_SYSTEM_BUS_ADDRESS.
		cmd := exec.CommandContext(ctx, "/usr/bin/loginctl", "--no-pager", "--all", "show-session", "self")
		cmd.Env = []string{"LC_ALL=C"}
		out, err := cmd.Output()
		properties := make(map[string]string)
		for line := range strings.SplitSeq(string(out), "\n") {
			if key, value, ok := strings.Cut(line, "="); ok {
				properties[key] = value
			}
		}
		return properties, err
	}
	desktop := callerDesktop(uid, os.Geteuid(), os.Getenv, showSelf)
	if desktop == "" {
		return ""
	}
	// A login can outlive its display server. Only advertise an accessible
	// local display, including virtual X servers used by desktop sessions.
	socket := displaySocket(runtimeDir, os.Getenv("WAYLAND_DISPLAY"), os.Getenv("DISPLAY"))
	if socket == "" {
		return ""
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", socket)
	if err != nil {
		return ""
	}
	conn.Close()
	return desktop
}

func displaySocket(runtimeDir, wayland, x11 string) string {
	if wayland != "" {
		if filepath.IsAbs(wayland) && filepath.Dir(wayland) == runtimeDir {
			return wayland
		}
		if filepath.IsLocal(wayland) && filepath.Base(wayland) == wayland {
			return filepath.Join(runtimeDir, wayland)
		}
		return ""
	}
	display, local := strings.CutPrefix(x11, ":")
	display, _, _ = strings.Cut(display, ".")
	if !local || display == "" || strings.Trim(display, "0123456789") != "" {
		return ""
	}
	return "/tmp/.X11-unix/X" + display
}

func ownedSessionSocket(dir string, uid int) bool {
	owned := func(path string, mode os.FileMode) bool {
		info, err := os.Lstat(path)
		if err != nil || info.Mode().Type() != mode {
			return false
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		return ok && int(stat.Uid) == uid
	}
	return owned(dir, os.ModeDir) && owned(dir+"/bus", os.ModeSocket)
}

func callerDesktop(uid, euid int, env func(string) string, showSelf func() (map[string]string, error)) string {
	if uid != euid {
		return ""
	}
	for _, key := range []string{"SSH_CLIENT", "SSH_CONNECTION", "SSH_TTY", "SUDO_USER", "SUDO_UID", "SUDO_GID", "SUDO_COMMAND", "TMUX", "STY"} {
		if env(key) != "" {
			return ""
		}
	}
	owner := strconv.Itoa(uid)
	if !localBusAddress(env("DBUS_SESSION_BUS_ADDRESS"), "/run/user/"+owner) {
		return ""
	}
	declaredDesktop := env("XDG_CURRENT_DESKTOP")
	desktop := desktopFamily(declaredDesktop)
	if (declaredDesktop != "" && desktop == "") || (env("WAYLAND_DISPLAY") == "" && !strings.HasPrefix(env("DISPLAY"), ":")) {
		return ""
	}
	p, err := showSelf()
	// A user manager can inherit a login's environment and audit identity.
	// Neither binds its apps or services to the current foreground login.
	if err != nil {
		return ""
	}
	declaredID := env("XDG_SESSION_ID")
	if p["Id"] == "" || (declaredID != "" && declaredID != p["Id"]) || p["User"] != owner ||
		p["Remote"] != "no" || p["Active"] != "yes" || p["Class"] != "user" || p["Seat"] == "" {
		return ""
	}
	sessionType := p["Type"]
	if t := env("XDG_SESSION_TYPE"); t != "" && t != sessionType {
		return ""
	}
	switch sessionType {
	case "wayland":
		if env("WAYLAND_DISPLAY") == "" {
			return ""
		}
	case "x11":
		if !strings.HasPrefix(env("DISPLAY"), ":") {
			return ""
		}
	default:
		return ""
	}
	if named := p["Desktop"]; named != "" {
		family := loginDesktopFamily(named)
		if declaredDesktop == "" {
			// Some desktop session files omit DesktopNames. logind binds the
			// selected session to this caller, unlike a shared user manager.
			return family
		}
		if family != desktop {
			return ""
		}
	}
	return desktop
}

func localBusAddress(address, dir string) bool {
	if address == "" {
		return true
	}
	target, guid, hasGUID := strings.Cut(address, ",guid=")
	if target != "unix:path="+dir+"/bus" {
		return false
	}
	if hasGUID {
		_, err := hex.DecodeString(guid)
		return len(guid) == 32 && err == nil
	}
	return true
}

func desktopFamily(value string) string {
	for name := range strings.SplitSeq(strings.ToLower(value), ":") {
		switch name {
		case "gnome":
			return "gnome"
		case "kde", "plasma":
			return "kde"
		case "x-cinnamon", "cinnamon":
			return "cinnamon"
		case "dde":
			return "deepin"
		case "mate", "budgie", "unity", "deepin", "pantheon", "ukui":
			return name
		case "xfce", "lxde", "lxqt", "cosmic":
			return ""
		}
	}
	return ""
}

// Display managers often record the selected session filename rather than
// the XDG_CURRENT_DESKTOP family. Reject conflicting or unknown logind names.
func loginDesktopFamily(name string) string {
	lower := strings.ToLower(name)
	switch lower {
	case "ubuntu-budgie", "budgie-desktop":
		return "budgie"
	case "unity7", "ubuntu-unity":
		return "unity"
	case "cinnamon2d", "cinnamon-wayland":
		return "cinnamon"
	case "ubuntu", "ubuntu-xorg", "ubuntu-wayland":
		return "gnome"
	case "plasmax11", "plasmawayland", "plasma-x11", "plasma-wayland":
		return "kde"
	}
	if strings.HasPrefix(lower, "gnome-") {
		return "gnome"
	}
	return desktopFamily(name)
}
