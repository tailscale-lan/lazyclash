package release

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
)

// Only the source fingerprint reaches disk. A download route can include
// private URL components, and validators are meaningful only for that source.
func releasePartialKey(source, version string) string {
	sum := sha256.Sum256([]byte(source + "\n" + version))
	return hex.EncodeToString(sum[:])
}

func strongReleaseTag(tag string) bool {
	if len(tag) < 2 || len(tag) > 256 || tag[0] != '"' || tag[len(tag)-1] != '"' {
		return false
	}
	for i := 1; i < len(tag)-1; i++ {
		if tag[i] < '!' || tag[i] == '"' || tag[i] >= 0x7f {
			return false
		}
	}
	return true
}

type releasePartialHeader struct {
	Key, ETag string
	Total     int64
}

type releasePartial struct {
	releasePartialHeader
	file     *os.File
	received int64
}

func writeReleasePartialHeader(w io.Writer, h releasePartialHeader) (int64, error) {
	b, err := json.Marshal(h)
	if err != nil {
		return 0, err
	}
	n, err := w.Write(append(b, '\n'))
	return int64(n), err
}

func readReleasePartial(path, key string, expectedSize int64) *releasePartial {
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	// Unknown, stale and incomplete cache entries simply start a fresh transfer.
	info, err := f.Stat()
	if err == nil && info.Mode().IsRegular() && info.Size() <= MaxArchiveSize+4096 {
		line, err := bufio.NewReaderSize(f, 4096).ReadSlice('\n')
		var h releasePartialHeader
		n := info.Size() - int64(len(line))
		if err == nil && json.Unmarshal(line, &h) == nil && h.Key == key && strongReleaseTag(h.ETag) &&
			h.Total <= MaxArchiveSize && n > 0 && n < h.Total && (expectedSize == 0 || h.Total == expectedSize) {
			if _, err := f.Seek(int64(len(line)), io.SeekStart); err == nil {
				return &releasePartial{h, f, n}
			}
		}
	}
	f.Close()
	os.Remove(path)
	return nil
}

func releaseResponse(ctx context.Context, client *http.Client, source string, saved *releasePartial) (*http.Response, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, 0, diag.New("diagnostic.download.request", "cannot construct release-file request")
	}
	req.Header.Set("Accept-Encoding", "identity")
	get := func(r *http.Request) (*http.Response, error) {
		resp, err := client.Do(r)
		if err != nil {
			return nil, download.Failure(ctx, "release-file download", err)
		}
		return resp, nil
	}
	if saved != nil {
		ranged := req.Clone(ctx)
		ranged.Header.Set("Range", fmt.Sprintf("bytes=%d-", saved.received))
		ranged.Header.Set("If-Range", saved.ETag)
		resp, err := get(ranged)
		if err != nil {
			return nil, 0, err
		}
		switch resp.StatusCode {
		case http.StatusOK:
			// A changed validator or a server ignoring ranges gives a full body.
			return resp, 0, nil
		case http.StatusPartialContent:
			contentRange := fmt.Sprintf("bytes %d-%d/%d", saved.received, saved.Total-1, saved.Total)
			if resp.Header.Get("ETag") == saved.ETag && resp.Header.Get("Content-Range") == contentRange &&
				(resp.ContentLength < 0 || resp.ContentLength == saved.Total-saved.received) {
				return resp, saved.received, nil
			}
		case http.StatusRequestedRangeNotSatisfiable, http.StatusPreconditionFailed, http.StatusBadRequest, http.StatusNotImplemented:
			// Fall back to one unconditional request using the selected route.
		default:
			resp.Body.Close()
			return nil, 0, download.HTTPError("release-file download", resp.StatusCode)
		}
		resp.Body.Close()
	}
	resp, err := get(req)
	if err != nil {
		return nil, 0, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, 0, download.HTTPError("release-file download", resp.StatusCode)
	}
	return resp, 0, nil
}
