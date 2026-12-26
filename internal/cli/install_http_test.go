package cli

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestInstallCLIUsesVersionTextAndReleaseFilesWithoutGitHubAPI(t *testing.T) {
	const version = "v1.20.0-rain.1"
	const official = "https://github.com/Hoxiee/rain-core/releases/"
	assetPath := "/" + official + "download/" + version + "/mihomo-linux-arm64-" + version + ".gz"
	geoFiles := []struct {
		remote, local string
		data          []byte
	}{
		{"geoip.metadb", "geoip.metadb", geotest.CountryMMDB()},
		{"geosite.dat", "GeoSite.dat", geotest.GeoSite()},
		{"geoip.dat", "GeoIP.dat", geotest.GeoIP()},
		{"GeoLite2-ASN.mmdb", "ASN.mmdb", geotest.ASNMMDB()},
	}
	geoAssets := make(map[string][]byte)
	for _, file := range geoFiles {
		path := "/https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/" + file.remote
		geoAssets[path] = file.data
		geoAssets[path+".sha256sum"] = []byte(fmt.Sprintf("%x  %s\n", sha256.Sum256(file.data), file.remote))
	}
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	_, _ = fmt.Fprintf(gz, "#!/bin/sh\necho 'Mihomo Meta %s fixture'\n", version)
	testutil.NoError(t, gz.Close())
	prefix := archive.Len() / 2
	const etag = `"fixture-v1"`
	var mu sync.Mutex
	var requests []string
	fullDownloads := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/" + official + "latest/download/checksums.txt":
			_, _ = fmt.Fprintf(w, "%064x  ./mihomo-linux-arm64-%s.gz\n", 0, version)
		case assetPath:
			w.Header().Set("Content-Type", "application/gzip")
			w.Header().Set("ETag", etag)
			switch r.Header.Get("Range") {
			case "bytes=0-4095":
				w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", archive.Len()-1, archive.Len()))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(archive.Bytes())
			case "":
				mu.Lock()
				fullDownloads++
				mu.Unlock()
				w.Header().Set("Content-Length", fmt.Sprint(archive.Len()))
				_, _ = w.Write(archive.Bytes()[:prefix])
			case fmt.Sprintf("bytes=%d-", prefix):
				if r.Header.Get("If-Range") != etag {
					t.Error("retry omitted the saved validator")
				}
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", prefix, archive.Len()-1, archive.Len()))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(archive.Bytes()[prefix:])
			default:
				t.Errorf("unexpected release range %q", r.Header.Get("Range"))
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			}
		default:
			if data, ok := geoAssets[r.URL.Path]; ok {
				_, _ = w.Write(data)
				return
			}
			t.Errorf("unexpected release or GeoData request: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	a, svc := installBackend(t)
	a.Resolve = (release.Resolver{Arch: "arm64"}).Resolve
	a.DownloadRelease = nil // Exercise the instance-scoped downloader used by the TUI and CLI.
	a.DownloadGeo = geodata.Download
	a.Version = mihomo.BinaryVersion
	run := func(wantFailure bool, args ...string) string {
		t.Helper()
		cmd := newInstallCommand(func() *app.App { return a })
		var out, diagnostics bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&diagnostics)
		cmd.SetArgs(append([]string{"--download-method", "accelerated", "--acceleration-prefix", server.URL + "/"}, args...))
		if err := cmd.ExecuteContext(t.Context()); (err != nil) != wantFailure {
			t.Fatalf("install %v: err=%v wantFailure=%t\n%s", args, err, wantFailure, diagnostics.String())
		}
		for line := range strings.SplitSeq(diagnostics.String(), "\n") {
			if !strings.HasPrefix(line, "geo") && (strings.Contains(line, "SHA256") || strings.Contains(line, "metadata")) {
				t.Fatalf("core download claims upstream digest or metadata validation: %s", line)
			}
		}
		return out.String()
	}
	run(false, "--dry-run")
	if svc.installs != 0 {
		t.Fatal("dry run installed a service")
	}
	if _, err := os.Lstat(filepath.Join(a.Home, "installation")); !os.IsNotExist(err) {
		t.Fatal("dry run created an installation")
	}
	mu.Lock()
	downloadedDuringPreflight := fullDownloads
	preflight := append([]string(nil), requests...)
	mu.Unlock()
	if downloadedDuringPreflight != 0 || len(preflight) != 2 || preflight[0] != "/"+official+"latest/download/checksums.txt" || preflight[1] != assetPath {
		t.Fatalf("unexpected dry run traffic: %v", preflight)
	}
	run(true, "--core-version", version)
	if svc.installs != 0 {
		t.Fatal("interrupted download installed a service")
	}
	result := run(false, "--core-version", version)
	if !strings.Contains(result, `"InstalledVersion": "`+version+`"`) || svc.installs != 1 || svc.starts != 0 {
		t.Fatalf("remote install did not publish a stopped core: %s installs=%d starts=%d", result, svc.installs, svc.starts)
	}
	mu.Lock()
	defer mu.Unlock()
	if fullDownloads != 1 || len(requests) != 6+len(geoAssets) {
		t.Fatalf("unexpected request chain: downloads=%d paths=%v", fullDownloads, requests)
	}
	for _, path := range requests[2:6] {
		if path != assetPath {
			t.Fatalf("expected pinned asset probe and transfer on each attempt: %v", requests)
		}
	}
	counts := make(map[string]int)
	for _, path := range requests[6:] {
		counts[path]++
	}
	for path := range geoAssets {
		if counts[path] != 1 {
			t.Fatalf("expected one request for %s; got %d", path, counts[path])
		}
	}
	for _, file := range geoFiles {
		got, err := os.ReadFile(filepath.Join(a.Home, "installation", "runtime", file.local))
		if err != nil || !bytes.Equal(got, file.data) {
			t.Fatalf("GeoData download %s was not published: %v", file.local, err)
		}
	}
}
