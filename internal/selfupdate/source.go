package selfupdate

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/version"
)

const (
	User     = "user"
	System   = "system"
	NPM      = "npm"
	Homebrew = "homebrew"
	Unknown  = "unknown"
)

// Classify the resolved image, never argv[0], PATH or a package-manager
// environment variable. A package layout can only offer advice, never writes.
func source(path, home string, uid int) string {
	if filepath.Base(path) != "lazyclash" {
		return Unknown
	}
	switch {
	case strings.Contains(path, "/Caskroom/lazyclash/"), strings.Contains(path, "/Cellar/lazyclash/"):
		return Homebrew
	case strings.Contains(path, "/node_modules/lazyclash/"), strings.Contains(path, "/node_modules/@nelvko/lazyclash-linux-"):
		return NPM
	case path == "/usr/local/bin/lazyclash":
		return System
	case uid != 0 && filepath.IsAbs(home) && path == filepath.Join(home, ".local/bin/lazyclash"):
		return User
	}
	return Unknown
}

func runningPath() (string, string) {
	path, err := os.Executable()
	if err != nil {
		return "", Unknown
	}
	return path, source(path, os.Getenv("HOME"), os.Geteuid())
}

// Verify the image is still current even if another process upgraded after
// this process started. Root can only ever write the fixed system location.
func validTarget(path string, uid int, running os.FileInfo) bool {
	if !filepath.IsAbs(path) || running == nil {
		return false
	}
	for p := path; ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil || info.Mode()&(os.ModeSymlink|os.ModeSetuid|os.ModeSetgid) != 0 {
			return false
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || int(st.Uid) != uid && st.Uid != 0 {
			return false
		}
		// A root-owned sticky ancestor (e.g. /tmp) protects the next
		// owned directory. The actual installation directory must be private.
		if info.Mode().Perm()&0022 != 0 && !(p != filepath.Dir(path) && info.IsDir() && st.Uid == 0 && info.Mode()&os.ModeSticky != 0) {
			return false
		}
		if p == path {
			if !info.Mode().IsRegular() || int(st.Uid) != uid || !os.SameFile(info, running) {
				return false
			}
		} else if !info.IsDir() {
			return false
		}
		if p == "/" {
			return true
		}
	}
}

func eligible(path, kind string) bool {
	uid := os.Geteuid()
	if runtime.GOOS != "linux" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") ||
		!(kind == System && uid == 0 || kind == User && uid != 0) {
		return false
	}
	running, err := os.Stat("/proc/self/exe")
	return err == nil && validTarget(path, uid, running)
}

func Plan(r Result, current string, cfg download.Config) Result {
	path, kind := runningPath()
	r.CurrentVersion, r.Source = current, kind
	r.CanInstall, r.Command = false, ""
	if r.Status != Newer {
		return r
	}
	switch kind {
	case NPM:
		r.Command = "npm install -g lazyclash@latest"
	case Homebrew:
		r.Command = "brew upgrade --cask nelvko/tap/lazyclash"
	case System:
		if os.Geteuid() != 0 {
			if self, err := os.Stat("/proc/self/exe"); err == nil && validTarget(path, 0, self) {
				r.Command = "sudo /usr/local/bin/lazyclash upgrade"
			}
			return r
		}
	}
	r.CanInstall = version.IsStableTag(current) && version.IsStableTag(r.Latest) && compareStable(current, r.Latest) == Newer &&
		cfg.Normalized().Method != download.MethodAccelerated && eligible(path, kind)
	return r
}
