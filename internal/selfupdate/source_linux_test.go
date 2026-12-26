package selfupdate

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestLinuxClientImage(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("needs an unprivileged test user")
	}
	if kind := os.Getenv("LAZYCLASH_TEST_IMAGE_KIND"); kind != "" {
		path, _ := os.Executable()
		r := Result{Status: Newer, Latest: "v1.2.3"}
		cfg := download.Config{}
		plan := Plan(r, "v1.0.0", cfg)
		if plan.Source != kind || plan.CanInstall != (kind == User) {
			t.Fatalf("wrong plan: %+v", plan)
		}
		if kind != User {
			if (plan.Command != "") != (kind == Homebrew || kind == NPM) {
				t.Fatal(plan)
			}
			plan.CanInstall = true
			if err := Install(t.Context(), "v1.0.0", plan, cfg, nil); err != errChanged {
				t.Fatal("managed image must refuse self-upgrade", err)
			}
			return
		}
		if Plan(r, "v1.2.3", cfg).CanInstall || Plan(r, "v2.0.0", cfg).CanInstall || Plan(r, "v1.0.0", download.Config{Method: download.MethodAccelerated}).CanInstall {
			t.Fatal("allowed unsafe plan")
		}
		testutil.NoError(t, install(t.Context(), path, r.Latest, releaseFixture(t, "#!/bin/sh\necho v1.2.3\n", ""), nil, func() bool { return eligible(path, kind) }))
		if eligible(path, kind) {
			t.Fatal("old process can upgrade a replaced executable")
		}
		return
	}
	for kind, rel := range map[string]string{User: ".local/bin/lazyclash", Homebrew: "brew/Caskroom/lazyclash/1.0.0/lazyclash", NPM: "lib/node_modules/lazyclash/node_modules/@nelvko/lazyclash-linux-arm64/bin/lazyclash", Unknown: "installation/lazyclash"} {
		t.Run(kind, func(t *testing.T) {
			home := t.TempDir()
			path := filepath.Join(home, rel)
			testutil.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
			src, err := os.Open("/proc/self/exe")
			testutil.NoError(t, err)
			defer src.Close()
			dst, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
			testutil.NoError(t, err)
			if _, err = io.Copy(dst, src); err != nil {
				t.Fatal(err)
			}
			if err = dst.Close(); err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), path, "-test.run=^TestLinuxClientImage$")
			cmd.Env = []string{"HOME=" + home, "LAZYCLASH_TEST_IMAGE_KIND=" + kind, "PATH=/usr/bin:/bin"}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("image: %v %s", err, out)
			}
		})
	}
}
