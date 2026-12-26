package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/testutil"
	"github.com/nelvko/lazyclash/internal/version"
)

func TestInstallationSource(t *testing.T) {
	for _, tc := range []struct {
		path string
		uid  int
		want string
	}{
		{"/home/user/.local/bin/lazyclash", 1000, User},
		{"/home/user/.local/bin/lazyclash", 0, Unknown},
		{"/usr/local/bin/lazyclash", 1000, System},
		{"/usr/local/bin/lazyclash", 0, System},
		{"/brew/Caskroom/lazyclash/0.2.0/lazyclash", 1000, Homebrew},
		{"/lib/node_modules/lazyclash/node_modules/@nelvko/lazyclash-linux-arm64/bin/lazyclash", 1000, NPM},
		{"/lib/node_modules/@nelvko/lazyclash-linux-x64/bin/lazyclash", 1000, NPM},
		{"/usr/local/libexec/lazyclash-tun", 0, Unknown},
		{"/home/user/installation/lazyclash", 1000, Unknown},
		{"/home/user/.local/bin/other", 1000, Unknown},
	} {
		if got := source(tc.path, "/home/user", tc.uid); got != tc.want {
			t.Errorf("%s: got %s", tc.path, got)
		}
	}
	for _, v := range []string{"dev", "v1.0.0-rc.1", "v1.0.0+other", "1.0.0", "v1.0.0/../"} {
		if version.IsStableTag(v) {
			t.Errorf("allowed %s", v)
		}
	}
}

func releaseFixture(t *testing.T, script, mode string) *http.Client {
	t.Helper()
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	for _, name := range []string{"install.sh", "lazyclash"} {
		h := &tar.Header{Name: name, Mode: 0755, Size: int64(len(script))}
		testutil.NoError(t, tw.WriteHeader(h))
		if _, err := io.WriteString(tw, script); err != nil {
			t.Fatal(err)
		}
	}
	testutil.NoError(t, tw.Close())
	testutil.NoError(t, gz.Close())
	filename := "lazyclash_v1.2.3_linux_" + runtime.GOARCH + ".tar.gz"
	sum := fmt.Sprintf("%x  %s\n", sha256.Sum256(archive.Bytes()), filename)
	if mode == "duplicate" {
		sum += sum
	}
	if mode == "corrupt" {
		archive.WriteString("tampered")
	}
	return &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		const base = "https://github.com/tailscale-lan/lazyclash/releases/download/v1.2.3/"
		body := archive.String()
		switch req.URL.String() {
		case base + "lazyclash_v1.2.3_SHA256SUMS":
			body = sum
		case base + filename:
		default:
			t.Fatal("unexpected URL", req.URL)
		}
		return &http.Response{StatusCode: 200, ContentLength: int64(len(body)), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
}

func TestClientReplacement(t *testing.T) {
	for _, mode := range []string{"success", "stale", "duplicate", "corrupt", "wrong-version", "rollback", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "lazyclash")
			testutil.NoError(t, os.WriteFile(path, []byte("old"), 0755))
			script := "#!/bin/sh\ntest \"$1\" = --version || exit 2\necho v1.2.3\n"
			if mode == "wrong-version" {
				script = "#!/bin/sh\necho v1.2.4\n"
			}
			if mode == "rollback" {
				script = "#!/bin/sh\ncase \"$0\" in */.lazyclash-upgrade-*/*) echo v1.2.3 ;; *) exit 1 ;; esac\n"
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			progress := 0
			err := install(ctx, path, "v1.2.3", releaseFixture(t, script, mode), func(p download.Progress) {
				progress++
				if mode == "cancel" {
					cancel()
				}
			}, func() bool { return mode != "stale" || progress == 0 })
			got, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if mode == "success" {
				if err != nil || string(got) != script || progress == 0 {
					t.Fatalf("install: %v, %q", err, got)
				}
			} else if err == nil || string(got) != "old" {
				t.Fatalf("did not preserve original: %v, %q", err, got)
			}
			entries, _ := os.ReadDir(filepath.Dir(path))
			if len(entries) != 1 {
				t.Errorf("left files: %v", entries)
			}
		})
	}
}
