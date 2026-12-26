package sysproxy

import (
	"context"
	_ "embed"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/nelvko/lazyclash/internal/proxy"
)

//go:embed kde.py
var kdeHelper string

const plasmaLayout = "_file_layout"

var plasmaKeys = []string{"ProxyType", "httpProxy", "httpsProxy", "ftpProxy", "socksProxy", "NoProxyFor", "ReversedException"}

func plasmaSettings() (desktopSettings, error) {
	version := os.Getenv("KDE_SESSION_VERSION")
	if version != "5" && version != "6" {
		return desktopSettings{}, errUnavailable
	}
	for _, path := range []string{"/usr/bin/kreadconfig" + version, "/usr/bin/kwriteconfig" + version, "/usr/bin/dbus-send"} {
		if _, err := exec.LookPath(path); err != nil {
			return desktopSettings{}, errUnavailable
		}
	}
	return desktopSettings{database: "kioslaverc", canTakeOver: plasmaCanTakeOver, target: plasmaTarget,
		access: func(ctx context.Context, c *change) (snapshot, error) {
			ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			if CurrentDesktop(ctx) != "kde" || os.Getenv("KDE_SESSION_VERSION") != version ||
				!plasmaConfigDirs(os.Getenv("HOME"), os.Getenv("XDG_CONFIG_DIRS")) {
				return nil, errUnavailable
			}
			env := plasmaEnv()
			bus := exec.CommandContext(ctx, "/usr/bin/dbus-send", "--session", "--print-reply", "--reply-timeout=1000",
				"--dest=org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus.Peer.Ping")
			bus.Env = env
			if err := bus.Run(); err != nil {
				return nil, errUnavailable
			}
			return invokeKConfig(ctx, version, env, c)
		}, refresh: refreshPlasma}, nil
}

// Plasma itself prepends ~/.config/kdedefaults. A shell can replace the
// variable entirely, which must not let it bypass the administrator's layer.
func plasmaConfigDirs(home, value string) bool {
	if value == "" {
		value = "/etc/xdg"
	}
	dirs := strings.Split(value, ":")
	if !slices.Contains(dirs, "/etc/xdg") {
		return false
	}
	defaults := filepath.Join(home, ".config", "kdedefaults")
	if !slices.Contains(dirs, defaults) {
		if _, err := os.Lstat(filepath.Join(defaults, "kioslaverc")); !errors.Is(err, os.ErrNotExist) {
			return false
		}
	}
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
			return false
		}
		if dir == defaults {
			continue
		}
		for p := dir; p != "/"; p = filepath.Dir(p) {
			info, err := os.Lstat(p)
			if errors.Is(err, os.ErrNotExist) {
				continue // distributions can include not-yet-created directories
			}
			if err != nil || !info.IsDir() || info.Mode().Perm()&0022 != 0 {
				return false
			}
			st, ok := info.Sys().(*syscall.Stat_t)
			if !ok || st.Uid != 0 {
				return false
			}
		}
	}
	return true
}

func plasmaEnv() []string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	env := []string{"PATH=/usr/bin:/bin", "LC_ALL=C.UTF-8", "HOME=" + os.Getenv("HOME"),
		"XDG_CONFIG_HOME=" + filepath.Join(os.Getenv("HOME"), ".config"), "XDG_RUNTIME_DIR=" + dir,
		"DBUS_SESSION_BUS_ADDRESS=unix:path=" + filepath.Join(dir, "bus")}
	if dirs := os.Getenv("XDG_CONFIG_DIRS"); dirs != "" {
		env = append(env, "XDG_CONFIG_DIRS="+dirs)
	}
	return env
}

func invokeKConfig(ctx context.Context, version string, env []string, request *change) (snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	result, err := runSettingsHelper(ctx, kdeHelper, version, env, request, "could not commit the Plasma proxy settings")
	if err == nil && request == nil && (len(result) != len(plasmaKeys)+1) {
		return nil, errUnavailable
	}
	return result, err
}

func refreshPlasma(ctx context.Context) error {
	if CurrentDesktop(ctx) != "kde" {
		return errUnavailable
	}
	// The empty protocol tells all open KF5 schedulers and workers to reload.
	// KF6 consumers monitor kioslaverc through Qt/libproxy.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/dbus-send", "--session", "--type=signal", "/KIO/Scheduler",
		"org.kde.KIO.Scheduler.reparseSlaveConfiguration", "string:")
	cmd.Env = plasmaEnv()
	if err := cmd.Run(); err != nil {
		return errors.New("could not notify running KDE applications to reload their proxy")
	}
	return nil
}

func plasmaCanTakeOver(s snapshot) bool {
	if len(s) != len(plasmaKeys)+1 || s["ProxyType"].Value != "0" || s[plasmaLayout].User {
		return false
	}
	layout, ok := s[plasmaLayout].Value.(string)
	if !ok {
		return false
	}
	switch layout {
	case "absent", "file", "group":
	default:
		hash, found := strings.CutPrefix(strings.TrimPrefix(layout, "group-"), "unterminated:")
		if _, err := hex.DecodeString(hash); !found || len(hash) != 64 || err != nil {
			return false
		}
	}
	for _, key := range plasmaKeys {
		value, ok := s[key].Value.(string)
		if !ok || strings.ContainsAny(value, "@\r\n\x00") {
			return false
		}
		if strings.HasSuffix(key, "Proxy") && value != "" {
			// A dormant URL containing a token, path, or query cannot be
			// placed in the restoration journal. KDE separates ports by space.
			address := strings.ReplaceAll(value, " ", ":")
			if !strings.Contains(address, "://") {
				address = "http://" + address
			}
			u, err := url.Parse(address)
			if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
				return false
			}
		}
	}
	switch strings.ToLower(s["ReversedException"].Value.(string)) {
	case "false", "0", "no", "off", "true", "1", "yes", "on":
		return !strings.Contains(s["NoProxyFor"].Value.(string), "://")
	}
	return false
}

func plasmaTarget(j *journal, port int) snapshot {
	base := j.Original["NoProxyFor"].Value.(string)
	var hosts []string
	// A reversed list names sites to proxy. It cannot be merged with
	// ordinary bypass entries without inverting the user's exceptions.
	switch strings.ToLower(j.Original["ReversedException"].Value.(string)) {
	case "false", "0", "off", "no":
		if base != "" {
			hosts = strings.Split(base, ",")
		}
	}
	for _, host := range j.Bypass {
		if !slices.Contains(hosts, host) {
			hosts = append(hosts, host)
		}
	}
	address := proxy.Host + " " + strconv.Itoa(port)
	http, socks := field{"http://" + address, true}, field{"socks://" + address, true}
	return snapshot{plasmaLayout: {"group", false}, "ProxyType": {"1", true}, "httpProxy": http, "httpsProxy": http, "ftpProxy": http,
		"socksProxy": socks, "NoProxyFor": {strings.Join(hosts, ","), true}, "ReversedException": {"false", true}}
}
