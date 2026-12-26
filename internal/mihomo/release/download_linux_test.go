//go:build linux

package release

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestRootDownloadChecksVersionAsDedicatedIdentity(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires root to verify downloaded executable ownership and execution")
	}
	dir, err := os.MkdirTemp("/tmp", "lazyclash-root-download-*")
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	testutil.NoError(t, os.Chmod(dir, 0755))
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	_, _ = gz.Write([]byte("#!/bin/sh\n" +
		"[ \"$(id -u)\" = 65534 ] && [ \"$(id -g)\" = 65534 ] && [ \"$(id -G)\" = 65534 ] || exit 1\n" +
		"[ ! -w \"$0\" ] && [ \"$HOME\" = /nonexistent ] || exit 1\n" +
		"echo 'Mihomo Meta v1.2.3-rain.1 fixture'\n"))
	testutil.NoError(t, gz.Close())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/gzip")
		_, _ = w.Write(archive.Bytes())
	}))
	defer server.Close()
	release, _ := releaseFixture(t, "v1.2.3-rain.1")
	release.Size = int64(archive.Len())
	ctx := mihomo.WithIdentity(t.Context(), 65534, 65534)
	dest := filepath.Join(dir, "mihomo")
	testutil.NoError(t, Download(ctx, dest, "", release, download.Config{Method: download.MethodAccelerated, Prefix: server.URL}, nil))
	info, err := os.Stat(dest)
	testutil.NoError(t, err)
	stat := info.Sys().(*syscall.Stat_t)
	if stat.Uid != 0 || stat.Gid != 65534 || info.Mode().Perm() != 0750 {
		t.Fatalf("download ownership/mode = %d:%d %v", stat.Uid, stat.Gid, info.Mode())
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("download staging files survived: %v, %v", files, err)
	}
}
