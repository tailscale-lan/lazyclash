package tun

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/service/internal/syscmd"
	"github.com/nelvko/lazyclash/internal/version"
)

//go:embed bootstrap.sh
var bootstrapScript string

// Identify the image that is actually displaying the confirmation. Replacing
// ~/.local/bin/lazyclash during sudo must not change what gets installed.
func runningDigest() (string, error) {
	f, err := os.Open("/proc/self/exe")
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// The terminal belongs to sudo. Pass only positional arguments to a fixed
// installer, never a user executable name, shell fragment or download URL.
func (c Client) bootstrapCommand(ctx context.Context, sudo string) (*exec.Cmd, error) {
	sh, err := syscmd.LookPath("sh")
	if err != nil {
		return nil, err
	}
	tag := version.Current
	if !version.IsDev() && !version.IsReleaseTag(tag) {
		return nil, diag.New("diagnostic.runtime.tunVersion", "Unrecognized client version. Use an official release or have an administrator install the TUN helper.")
	}
	digest, err := runningDigest()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, sudo, "--", sh, "-c", bootstrapScript, "lazyclash-tun-install",
		strconv.Itoa(os.Getpid()), digest, tag, runtime.GOARCH, c.Service, c.Instance, hash(c.Key))
	cmd.Dir = "/"
	cmd.Env = append([]string{}, adminEnv...)
	for _, name := range []string{"TERM", "LANG", "LC_ALL", "SUDO_PROMPT"} {
		if value := os.Getenv(name); value != "" {
			cmd.Env = append(cmd.Env, name+"="+value)
		}
	}
	return cmd, nil
}
