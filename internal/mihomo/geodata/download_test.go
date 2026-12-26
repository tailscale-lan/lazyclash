package geodata

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
)

func TestDownloadDefaultGeoVerifiesBeforePublishing(t *testing.T) {
	for _, fixture := range []struct {
		kind, asset, local string
		data               []byte
	}{
		{"mmdb", "geoip.metadb", "geoip.metadb", geotest.CountryMMDB()},
		{"geosite", "geosite.dat", "GeoSite.dat", geotest.GeoSite()},
		{"geoip", "geoip.dat", "GeoIP.dat", geotest.GeoIP()},
		{"asn", "GeoLite2-ASN.mmdb", "ASN.mmdb", geotest.ASNMMDB()},
	} {
		t.Run(fixture.kind, func(t *testing.T) {
			var requests []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests = append(requests, r.URL.Path)
				if strings.HasSuffix(r.URL.Path, ".sha256sum") {
					fmt.Fprintf(w, "%x  %s\n", sha256.Sum256(fixture.data), fixture.asset)
				} else {
					w.Write(fixture.data)
				}
			}))
			defer server.Close()
			dest := filepath.Join(t.TempDir(), fixture.local)
			cfg := download.Config{Method: download.MethodAccelerated, Prefix: server.URL}
			var last download.Progress
			if err := Download(t.Context(), fixture.kind, dest, cfg, func(p download.Progress) {
				if p.Stage != "geodata" || p.Detail != fixture.local {
					t.Fatalf("unexpected progress: %+v", p)
				}
				last = p
			}); err != nil {
				t.Fatal(err)
			}
			if last.Downloaded != int64(len(fixture.data)) || last.Total != last.Downloaded {
				t.Fatalf("incorrect progress: %+v", last)
			}
			path := "/" + geoRelease + fixture.asset
			if !slices.Equal(requests, []string{path + ".sha256sum", path}) {
				t.Fatalf("wrong accelerator routing: %q", requests)
			}
			data, err := os.ReadFile(dest)
			if err != nil || !bytes.Equal(data, fixture.data) {
				t.Fatalf("published bytes: %v", err)
			}
			if err := Validate(t.Context(), fixture.kind, dest); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDownloadDefaultGeoFailureKeepsDestination(t *testing.T) {
	valid := geotest.GeoSite()
	for _, tc := range []struct {
		name   string
		sum    string
		data   []byte
		cancel bool
	}{
		{"wrong asset name", fmt.Sprintf("%x  geoip.dat\n", sha256.Sum256(valid)), valid, false},
		{"hash mismatch", fmt.Sprintf("%x  geosite.dat\n", sha256.Sum256([]byte("other"))), valid, false},
		{"invalid protobuf", fmt.Sprintf("%x  geosite.dat\n", sha256.Sum256([]byte("INVALID"))), []byte("INVALID"), false},
		{"truncated transfer", fmt.Sprintf("%x  geosite.dat\n", sha256.Sum256(valid)), valid, false},
		{"canceled transfer", fmt.Sprintf("%x  geosite.dat\n", sha256.Sum256(valid)), valid, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, ".sha256sum") {
					fmt.Fprint(w, tc.sum)
				} else if tc.name == "truncated transfer" {
					w.Header().Set("Content-Length", fmt.Sprint(len(valid)))
					w.Write(valid[:1])
				} else if tc.cancel {
					w.Write(tc.data[:1])
					w.(http.Flusher).Flush()
					cancel()
					<-r.Context().Done()
				} else {
					w.Write(tc.data)
				}
			}))
			defer server.Close()
			dir := t.TempDir()
			dest := filepath.Join(dir, "GeoSite.dat")
			if err := os.WriteFile(dest, []byte("previous"), 0600); err != nil {
				t.Fatal(err)
			}
			var last download.Progress
			err := Download(ctx, "geosite", dest, download.Config{Method: download.MethodAccelerated, Prefix: server.URL}, func(p download.Progress) { last = p })
			if tc.name == "truncated transfer" && (last.Downloaded != 1 || last.Total != int64(len(valid))) {
				t.Fatalf("lost final interrupted byte count: %+v", last)
			}
			if err == nil || tc.cancel && !errors.Is(err, context.Canceled) {
				t.Fatalf("expected failure, got %v", err)
			}
			left, err := os.ReadDir(dir)
			if err != nil || len(left) != 1 {
				t.Fatalf("staging files leaked: %v %v", left, err)
			}
			raw, err := os.ReadFile(dest)
			if err != nil || string(raw) != "previous" {
				t.Fatal("changed the previous file")
			}
		})
	}
}

func TestValidateDefaultGeoRejectsWrongFamilyAndCorruption(t *testing.T) {
	for _, tc := range []struct {
		kind string
		raw  []byte
	}{
		{"geosite", geotest.GeoIP()},
		{"geosite", append(geotest.GeoSite(), 0x0a, 0x80)},
		{"geosite", bytes.ReplaceAll(geotest.GeoSite(), []byte("CN"), []byte("US"))},
		{"geoip", geotest.GeoSite()},
		{"geoip", append(geotest.GeoIP(), 0x0a, 0x80)},
		{"geoip", bytes.ReplaceAll(geotest.GeoIP(), []byte("CN"), []byte("US"))},
		{"geoip", bytes.ReplaceAll(geotest.GeoIP(), []byte{0x10, 8}, []byte{0x10, 33})},
		{"asn", geotest.CountryMMDB()},
		{"asn", geotest.GeoIP()},
		{"mmdb", geotest.ASNMMDB()},
	} {
		path := filepath.Join(t.TempDir(), "db")
		if err := os.WriteFile(path, tc.raw, 0600); err != nil {
			t.Fatal(err)
		}
		if err := Validate(t.Context(), tc.kind, path); err == nil {
			t.Fatalf("%s accepted wrong, truncated, or unusable database", tc.kind)
		}
	}
}

func TestGeoMMDBUsesMihomoRecordTypes(t *testing.T) {
	// Field prefixes encode the tiny fixture's MaxMind UTF-8 keys and values.
	const country = "\xe1\x47country\xe1\x48iso_code\x42CN"
	const number = "\xe1\x58autonomous_system_number\xc2\xfc\x00"
	const ipinfo = "\xe1\x43asn\x47AS64512"
	for _, tc := range []struct {
		kind, dbType, record string
		want                 bool
	}{
		{"mmdb", "Meta-geoip0", "\x42cn", true},
		{"mmdb", "Meta-geoip0", "\x02\x04\x42cn\x42us", true}, // array of two strings
		{"mmdb", "sing-geoip", "\x42cn", true},
		{"mmdb", "GeoLite2-City", country, true},
		{"mmdb", "custom-country", country, true},
		{"mmdb", "custom-country", "\x42cn", false},
		{"mmdb", "Meta-geoip0", country, false},
		{"mmdb", "sing-geoip", "\x02\x04\x42cn\x42us", false},
		{"mmdb", "GeoLite2-ASN", number, false},
		{"asn", "GeoLite2-ASN", number, true},
		{"asn", "DBIP-ASN-Lite (compat=GeoLite2-ASN)", number, true},
		{"asn", "ipinfo generic_asn_free.mmdb", ipinfo, true},
		{"asn", "ipinfo generic_asn_free.mmdb", "\xe1\x43asn\x41A", false},
		{"asn", "custom-asn", number, false},
		{"asn", "Meta-geoip0", "\x42cn", false},
	} {
		t.Run(tc.kind+"/"+tc.dbType, func(t *testing.T) {
			// Replace both variable-length values in the one-node country fixture.
			// MMDB strings of length 29..284 store the excess after the control byte.
			typ := []byte{0x40 + byte(len(tc.dbType))}
			if len(tc.dbType) >= 29 {
				typ = []byte{0x5d, byte(len(tc.dbType) - 29)}
			}
			raw := bytes.Replace(geotest.CountryMMDB(), []byte("\x42cn"), []byte(tc.record), 1)
			raw = bytes.Replace(raw, []byte("\x4bMeta-geoip0"), append(typ, tc.dbType...), 1)
			if got := ValidMMDB(t.Context(), tc.kind, raw); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDefaultGeoSiteChecksMatcherTypeAndRegex(t *testing.T) {
	for _, tc := range []struct {
		name    string
		matcher byte
		value   string
		want    bool
	}{
		{"plain", 0, "a[", true}, {"root", 2, "example.com", true}, {"full", 3, "example.com", true},
		{"regexp", 1, "(?i)^www[0-9]+\\.example$", true}, {"invalid regexp", 1, "a[", false},
		{"unknown", 4, "example.com", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			domain := []byte{8, tc.matcher, 18, byte(len(tc.value))}
			domain = append(domain, tc.value...)
			entry := append([]byte{10, 2, 'C', 'N', 18, byte(len(domain))}, domain...)
			raw := append([]byte{10, byte(len(entry))}, entry...)
			if got := validDefaultGeoDAT(t.Context(), "geosite", raw); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
