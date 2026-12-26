package tun

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"syscall"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/service/internal/syscmd"
	"github.com/nelvko/lazyclash/internal/store"
)

const (
	helperPath = "/usr/local/libexec/lazyclash-tun"
	grantDir   = "/etc/lazyclash/tun-grants"
	socketDir  = "/run/lazyclash-tun"
	unitDir    = "/etc/systemd/system"
)

var hexDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

type grantRecord struct {
	Account, Key, Instance, Service string
}

func hash(s string) string       { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func grantPath(uid int) string   { return filepath.Join(grantDir, strconv.Itoa(uid)+".json") }
func socketPath(uid int) string  { return filepath.Join(socketDir, strconv.Itoa(uid)+".sock") }
func sudoersPath(uid int) string { return "/etc/sudoers.d/lazyclash-tun-" + strconv.Itoa(uid) }

func parseUID(id string) (int, error) {
	n, err := strconv.ParseUint(id, 10, 32)
	if err != nil || n == 1<<32-1 || id != strconv.Itoa(int(n)) {
		return 0, errors.New("invalid TUN account")
	}
	return int(n), nil
}

func account(uid int) (string, error) {
	u, err := user.LookupId(strconv.Itoa(uid))
	if err != nil {
		return "", err
	}
	return hash(u.Uid + "\x00" + u.Username + "\x00" + u.HomeDir + "\x00" + u.Gid), nil
}

func sudoUID() (int, error) {
	uid, err := parseUID(os.Getenv("SUDO_UID"))
	if err != nil || uid == 0 {
		return 0, errors.New("a user TUN grant requires sudo from the target account")
	}
	u, err := user.LookupId(strconv.Itoa(uid))
	if err != nil || u.Username != os.Getenv("SUDO_USER") {
		return 0, errors.New("cannot confirm sudo caller")
	}
	return uid, nil
}

// Check each parent before descending. None of the paths used by the helper
// come from a request. In particular sudo must never execute a home install.
func trustedDir(path string, create bool) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("invalid privileged directory")
	}
	if path != "/" {
		if err := trustedDir(filepath.Dir(path), create); err != nil {
			return err
		}
	}
	fi, err := os.Lstat(path)
	if create && errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(path, 0755); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		fi, err = os.Lstat(path)
	}
	if err != nil {
		return err
	}
	if !fi.IsDir() || fi.Mode().Perm()&0022 != 0 || fi.Sys().(*syscall.Stat_t).Uid != 0 {
		return fmt.Errorf("unsafe TUN directory %s", path)
	}
	return nil
}

func trustedFile(path string, executable bool) error {
	if err := trustedDir(filepath.Dir(path), false); err != nil {
		return err
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() || fi.Mode()&(os.ModeSetuid|os.ModeSetgid|0022) != 0 || fi.Sys().(*syscall.Stat_t).Uid != 0 || executable && fi.Mode().Perm()&0111 == 0 {
		return fmt.Errorf("unsafe TUN file %s", path)
	}
	return nil
}

func storedGrant(uid int) (grantRecord, error) {
	var g grantRecord
	path := grantPath(uid)
	if err := trustedFile(path, false); err != nil {
		return g, err
	}
	raw, err := store.Read(path)
	if err != nil {
		return g, err
	}
	if json.Unmarshal(raw, &g) != nil || !hexDigest.MatchString(g.Account) || !hexDigest.MatchString(g.Key) || !validID.MatchString(g.Instance) || !validName(g.Service) {
		return g, errors.New("invalid user TUN grant")
	}
	return g, nil
}

func readGrant(uid int) (grantRecord, error) {
	g, err := storedGrant(uid)
	if err != nil {
		return g, err
	}
	identity, err := account(uid)
	if err != nil || g.Account != identity {
		return grantRecord{}, errors.New("user TUN grant has expired")
	}
	return g, nil
}

func (g grantRecord) matches(r request) bool {
	return g.Instance == r.Instance && g.Service == r.Service && g.Key == hash(r.Key)
}

func (c Client) Authorized() bool {
	if os.Geteuid() == 0 {
		return true
	}
	g, err := readGrant(os.Geteuid())
	return err == nil && g.matches(c.identity()) && trustedFile(helperPath, true) == nil
}

// A damaged or writable helper must never trigger an automatic replacement.
func authorizationPath() (string, error) {
	if err := trustedFile(helperPath, true); err == nil {
		return helperPath, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", diag.New("diagnostic.runtime.tunUnsafe", "The existing TUN helper or its parent directory is unsafe. Ask an administrator to check ownership and permissions.")
	}
	for _, installed := range []string{"/usr/local/bin/lazyclash", "/usr/bin/lazyclash"} {
		if trustedFile(installed, true) == nil {
			return installed, nil
		}
	}
	return "", nil
}

func NeedsBootstrap() bool {
	path, err := authorizationPath()
	return err == nil && path == ""
}

func (c Client) AuthorizationCommand(ctx context.Context, revoke, allowInstall bool) (*exec.Cmd, error) {
	if os.Geteuid() == 0 || !c.valid() {
		return nil, errors.New("invalid user TUN authorization")
	}
	sudo, err := syscmd.LookPath("sudo")
	if err != nil {
		return nil, err
	}
	path, err := authorizationPath()
	if err != nil {
		return nil, err
	}
	if path == "" {
		if revoke || !allowInstall {
			return nil, diag.New("diagnostic.runtime.tunChanged", "The installation or running core changed. Review TUN again.")
		}
		return c.bootstrapCommand(ctx, sudo)
	}
	verb := "grant"
	if revoke {
		verb = "revoke"
	}
	return exec.CommandContext(ctx, sudo, "--", path, "__tun", verb, c.Service, c.Instance, hash(c.Key)), nil
}

// Only a root invocation or a sudo-approved, administrator-protected
// installation may publish this image. Never overwrite a different helper.
func installHelper() error {
	if err := trustedFile(helperPath, true); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(helperPath)
	if err := trustedDir(dir, true); err != nil {
		return err
	}
	src, err := os.Open("/proc/self/exe")
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.CreateTemp(dir, ".lazyclash-tun-*")
	if err != nil {
		return err
	}
	defer os.Remove(dst.Name())
	defer dst.Close()
	if _, err := io.Copy(dst, src); err != nil {
		return err
	}
	if err := dst.Chmod(0755); err != nil {
		return err
	}
	if err := dst.Sync(); err != nil {
		return err
	}
	if err := dst.Close(); err != nil {
		return err
	}
	return os.Link(dst.Name(), helperPath)
}

const socketUnit = `[Unit]
Description=lazyclash TUN socket for UID %i

[Socket]
ListenStream=/run/lazyclash-tun/%i.sock
SocketUser=%i
SocketMode=0600
DirectoryMode=0755
RemoveOnStop=yes

[Install]
WantedBy=sockets.target
`

const workerUnit = `[Unit]
Description=lazyclash TUN worker for UID %i

[Service]
Type=exec
UMask=0077
ExecStart=` + helperPath + ` __tun serve %i
ExecStopPost=` + helperPath + ` __tun cleanup %i
RuntimeDirectory=lazyclash
RuntimeDirectoryMode=0700
RuntimeDirectoryPreserve=yes
CapabilityBoundingSet=CAP_NET_ADMIN
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
DevicePolicy=closed
DeviceAllow=/dev/net/tun rw
RestrictAddressFamilies=AF_UNIX AF_NETLINK AF_INET AF_INET6
TimeoutStopSec=20s
`

func usingSystemd() bool {
	info, err := os.Stat("/run/systemd/system")
	return err == nil && info.IsDir()
}

func control(ctx context.Context, args ...string) error {
	bin, err := syscmd.LookPath("systemctl")
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = adminEnv
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("systemctl %s: %w", args, err)
	}
	return nil
}

var adminEnv = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C", "HOME=/"}

func fixedFile(path, content string, mode os.FileMode, remove bool) error {
	if err := trustedDir(filepath.Dir(path), false); err != nil {
		return err
	}
	err := trustedFile(path, false)
	if errors.Is(err, os.ErrNotExist) {
		if remove {
			return nil
		}
		return store.Replace(path, []byte(content), nil, mode)
	}
	if err != nil {
		return err
	}
	raw, err := store.Read(path)
	if err != nil {
		return err
	}
	if string(raw) != content {
		return fmt.Errorf("refusing to replace changed TUN activation file %s", path)
	}
	if remove {
		return store.Remove(path, raw)
	}
	return nil
}

func activation(ctx context.Context, uid int, enable bool) error {
	if !usingSystemd() {
		if uid == 0 {
			return nil
		}
		// The only passwordless operation takes no arguments, derives the UID
		// from sudo and cannot grant, revoke or supply any network policy.
		line := fmt.Sprintf("#%d ALL=(root) NOPASSWD: NOSETENV: %s __tun wake\n", uid, helperPath)
		return fixedFile(sudoersPath(uid), line, 0440, !enable)
	}
	unit := "lazyclash-tun@" + strconv.Itoa(uid)
	if !enable {
		if err := control(ctx, "disable", "--now", unit+".socket"); err != nil {
			return err
		}
		return control(ctx, "stop", unit+".service")
	}
	for _, file := range []struct{ name, content string }{{"service", workerUnit}, {"socket", socketUnit}} {
		if err := fixedFile(filepath.Join(unitDir, "lazyclash-tun@."+file.name), file.content, 0644, false); err != nil {
			return err
		}
	}
	if err := control(ctx, "daemon-reload"); err != nil {
		return err
	}
	if uid == 0 {
		return control(ctx, "start", unit+".socket")
	}
	return control(ctx, "enable", "--now", unit+".socket")
}

func (c Client) ensureRoot(ctx context.Context) error {
	if os.Geteuid() != 0 {
		return errors.New("host TUN requires root")
	}
	if err := installHelper(); err != nil {
		return err
	}
	if usingSystemd() {
		if _, err := os.Lstat(socketPath(0)); errors.Is(err, os.ErrNotExist) {
			return activation(ctx, 0, true)
		}
	}
	return nil
}

func manageGrant(ctx context.Context, verb, name, id, digest string) error {
	uid, err := sudoUID()
	if err != nil {
		return err
	}
	if !validName(name) || !validID.MatchString(id) || !hexDigest.MatchString(digest) {
		return errors.New("invalid TUN authorization request")
	}
	identity, err := account(uid)
	if err != nil {
		return err
	}
	if err := trustedDir(grantDir, true); err != nil {
		return err
	}
	unlock, err := store.Lock(ctx, grantDir)
	if err != nil {
		return err
	}
	defer unlock()
	path := grantPath(uid)
	current, err := storedGrant(uid)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	g := grantRecord{Account: identity, Instance: id, Service: name, Key: digest}
	raw, _ := json.Marshal(g)
	if verb == "revoke" {
		if err == nil && current != g {
			return errors.New("TUN authorization belongs to a different installation")
		}
		if err == nil {
			if err := store.Remove(path, raw); err != nil {
				return err
			}
		}
		if err := activation(ctx, uid, false); err != nil {
			return err
		}
		return cleanupUID(ctx, uid)
	}
	if err := installHelper(); err != nil {
		return err
	}
	if err := activation(ctx, uid, true); err != nil {
		return err
	}
	if current == g {
		return nil
	}
	var previous []byte
	if current != (grantRecord{}) {
		// Reinstalling the core as a fresh instance discards its old key.
		// Only a new, interactive sudo grant may replace the expired record.
		// Serialize the transfer with preparation of the previous instance.
		if err := PrepareRuntime(); err != nil {
			return err
		}
		release, err := store.Lock(ctx, "/run/lazyclash")
		if err != nil {
			return err
		}
		defer release()
		claim, _, err := (Lifecycle{}).claim()
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if claim.OwnerUID == uid {
			return errors.New("stop the existing user TUN session before authorizing this installation")
		}
		previous, _ = json.Marshal(current)
	}
	return store.Replace(path, raw, previous, 0644)
}
