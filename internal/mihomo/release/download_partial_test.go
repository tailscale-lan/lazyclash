package release

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nelvko/lazyclash/internal/download"
)

func TestReleaseRetryResumesOnlyMatchingBytes(t *testing.T) {
	const tag = `"fixture-1"`
	for _, tc := range []struct {
		name        string
		initialTag  string
		rangeStatus int
		rangeTag    string
		resumes     bool
	}{
		{"matching range", tag, 206, tag, true},
		{"ignored range", tag, 200, tag, false},
		{"changed representation", tag, 200, `"fixture-2"`, false},
		{"rejected range", tag, 416, "", false},
		{"mismatched range validator", tag, 206, `"fixture-2"`, false},
		{"invalid range", tag, 206, tag, false},
		{"no validator", "", 0, "", false},
		{"weak validator", "W/" + tag, 0, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, body := releaseFixture(t, "v1.2.3-rain.1")
			prefix := len(body) / 2
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				call := calls.Add(1)
				w.Header().Set("Content-Type", "application/gzip")
				if call == 1 {
					w.Header().Set("ETag", tc.initialTag)
					w.Header().Set("Content-Length", strconv.Itoa(len(body)))
					w.Write(body[:prefix])
					return
				}
				if call == 2 && tc.rangeStatus != 0 {
					if req.Header.Get("Range") != fmt.Sprintf("bytes=%d-", prefix) || req.Header.Get("If-Range") != tag {
						t.Errorf("missing conditional range: %v", req.Header)
					}
					w.Header().Set("ETag", tc.rangeTag)
					switch tc.rangeStatus {
					case http.StatusPartialContent:
						start := prefix
						if tc.name == "invalid range" {
							start--
						}
						w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(body)-1, len(body)))
						w.WriteHeader(http.StatusPartialContent)
						w.Write(body[start:])
					case http.StatusOK:
						w.Write(body)
					default:
						w.WriteHeader(tc.rangeStatus)
					}
					return
				}
				if req.Header.Get("Range") != "" || req.Header.Get("If-Range") != "" {
					t.Errorf("unexpected range request: %v", req.Header)
				}
				w.Write(body)
			}))
			defer server.Close()

			dir := t.TempDir()
			checkpoint := filepath.Join(dir, ".partial")
			cfg := download.Config{Method: download.MethodAccelerated, Prefix: server.URL}
			attempt := func() ([]int64, error) {
				var sizes []int64
				dest := filepath.Join(t.TempDir(), "mihomo")
				// Use a different staging location for each attempt, as InstallCore does.
				err := Download(t.Context(), dest, checkpoint, r, cfg, func(p download.Progress) {
					if p.Stage == "download" {
						sizes = append(sizes, p.Downloaded)
					}
				})
				return sizes, err
			}
			sizes, err := attempt()
			if err == nil || len(sizes) == 0 || sizes[len(sizes)-1] != int64(prefix) {
				t.Fatalf("incomplete first download: progress=%v err=%v", sizes, err)
			}
			info, statErr := os.Stat(checkpoint)
			if tc.rangeStatus == 0 {
				if !errors.Is(statErr, os.ErrNotExist) {
					t.Fatal("retained unverifiable prefix")
				}
			} else if statErr != nil || info.Mode().Perm() != 0600 {
				t.Fatalf("missing private checkpoint: %v, %v", info, statErr)
			}
			sizes, err = attempt()
			wantStart := int64(0)
			if tc.resumes {
				wantStart = int64(prefix)
			}
			if err != nil || len(sizes) < 2 || sizes[0] != wantStart || sizes[len(sizes)-1] != r.Size {
				t.Fatalf("retry progress=%v want %d..%d err=%v", sizes, wantStart, r.Size, err)
			}
			if _, err := os.Stat(checkpoint); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("completed download retained its checkpoint")
			}
		})
	}
}

func TestReleasePartialIsScopedAndCancelledDownloadsDiscardIt(t *testing.T) {
	const tag = `"asset"`
	r, body := releaseFixture(t, "v1.2.3-rain.1")
	written := len(body) / 2
	dir := t.TempDir()
	cache := filepath.Join(dir, ".partial")
	dest := filepath.Join(dir, "mihomo")
	source := "https://fixture.invalid/private-accelerator/token"
	var ranges []string
	client := &http.Client{Transport: downloadTransportFunc(func(req *http.Request) (*http.Response, error) {
		ranges = append(ranges, req.Header.Get("Range"))
		resp := fixtureResponse(req, http.StatusOK, "application/gzip", body[:written])
		resp.Header.Set("ETag", tag)
		resp.ContentLength = r.Size
		return resp, nil
	})}
	attempt := func(url, v string) {
		t.Helper()
		if err := transferRelease(t.Context(), dest, url, r.Size, v, client, nil, cache); err == nil {
			t.Fatal("accepted incomplete transfer")
		}
	}
	attempt(source, r.Version)
	checkpoint, err := os.ReadFile(cache)
	if err != nil || bytes.Contains(checkpoint, []byte("private-accelerator")) || bytes.Contains(checkpoint, []byte("token")) {
		t.Fatalf("missing checkpoint or exposed route: %v", err)
	}
	attempt(source, "v1.2.4")
	attempt(strings.Replace(source, "private-accelerator", "other", 1), "v1.2.4")
	if !slices.Equal(ranges, []string{"", "", ""}) {
		t.Fatalf("prefix leaked between sources or versions: %v", ranges)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := transferRelease(ctx, dest, source, r.Size, r.Version, client, nil, cache); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	if _, err := os.Stat(cache); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("cancel left a cached partial")
	}
}
