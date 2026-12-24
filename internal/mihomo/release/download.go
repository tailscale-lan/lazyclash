package release

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

// Download can save an interrupted transfer between attempts.
// The caller owns partialPath in its private instance directory and serializes
// access under the installation lock. An empty path disables retention.
func Download(ctx context.Context, dest, partialPath string, release Info, cfg download.Config, progress func(download.Progress)) error {
	if err := validRelease(release); err != nil {
		return err
	}
	client, err := download.NewClient(cfg, 5*time.Minute)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	source, err := cfg.URL(release.URL)
	if err != nil {
		return err
	}
	return transferRelease(ctx, dest, source, release.Size, release.Version, client, progress, partialPath)
}

func transferRelease(ctx context.Context, dest string, source string, expectedSize int64, expectedVersion string, client *http.Client, progress func(download.Progress), partialPath string) error {
	report := func(p download.Progress) {
		if progress != nil {
			progress(p)
		}
	}
	if _, err := os.Lstat(dest); err == nil {
		return diag.New("diagnostic.download.noReplace", "refusing to replace an existing binary")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if partialPath != "" {
		defer func() {
			if ctx.Err() != nil {
				os.Remove(partialPath)
			}
		}()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	report(download.Progress{Stage: "query", Total: expectedSize, Detail: "Connecting to selected release-file source"})
	key := releasePartialKey(source, expectedVersion)
	saved := readReleasePartial(partialPath, key, expectedSize)
	if saved != nil {
		defer saved.file.Close()
	}
	resp, offset, err := releaseResponse(ctx, client, source, saved)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if offset == 0 && saved != nil {
		os.Remove(partialPath)
	}
	if badArchiveMedia(resp.Header.Get("Content-Type")) {
		return diag.New("diagnostic.download.contentType", "release-file source returned HTML or JSON instead of gzip")
	}
	if expectedSize > 0 && resp.ContentLength >= 0 && resp.ContentLength != expectedSize-offset {
		return diag.New("diagnostic.download.contentLength", "release-file Content-Length differs from the probed release size")
	}
	if resp.ContentLength > MaxArchiveSize {
		return diag.New("diagnostic.download.archiveLimit", "Mihomo archive exceeds 64 MiB")
	}
	archive, err := os.CreateTemp(filepath.Dir(dest), ".mihomo-download-*")
	if err != nil {
		return err
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	total := expectedSize
	if offset > 0 {
		total = saved.Total
	} else if total == 0 && resp.ContentLength > 0 {
		total = resp.ContentLength
	}
	// A resumable staging file starts with its identity, so one rename can
	// publish the validator and its exact bytes together after interruption.
	var archiveStart int64
	tag := resp.Header.Get("ETag")
	retain := partialPath != "" && strongReleaseTag(tag) && total > 0 && total <= MaxArchiveSize
	if retain {
		archiveStart, err = writeReleasePartialHeader(archive, releasePartialHeader{key, tag, total})
		if err != nil {
			return err
		}
	}
	if offset > 0 {
		if _, err := io.CopyN(archive, saved.file, offset); err != nil {
			os.Remove(partialPath)
			return err
		}
	}
	started := time.Now()
	const detail = "Downloading Mihomo release bytes"
	initial := download.Progress{Stage: "download", Downloaded: offset, Total: total, Detail: detail}
	writer := download.NewProgressWriter(archive, started, initial, report)
	report(initial)
	copied, err := io.Copy(writer, io.LimitReader(resp.Body, MaxArchiveSize-offset+1))
	n := offset + copied
	if ctx.Err() != nil {
		report(download.Progress{Stage: "download", Downloaded: n, Total: total, Detail: detail})
		return ctx.Err()
	}
	if n > MaxArchiveSize {
		return diag.New("diagnostic.download.archiveLimit", "Mihomo archive exceeds 64 MiB")
	}
	if err != nil || (total > 0 && n != total) {
		report(download.Progress{Stage: "download", Downloaded: n, Total: total, Detail: detail})
		if writer.WriteError() != nil {
			return writer.WriteError()
		}
		if retain && copied > 0 && n < total && archive.Sync() == nil {
			// Caching is best-effort. Preserve the actual download error.
			_ = os.Rename(archive.Name(), partialPath)
		}
		if err != nil {
			return download.Failure(ctx, "release-file download", err)
		}
		return diag.New("diagnostic.download.assetSize", "release-file size differs from the probed release size")
	}
	if saved != nil {
		os.Remove(partialPath)
	}
	elapsed := time.Since(started).Seconds()
	report(download.Progress{Stage: "download", Downloaded: n, Total: total, BytesPerSecond: float64(copied) / elapsed, Detail: "Release-file transfer complete"})
	if _, err = archive.Seek(archiveStart, io.SeekStart); err != nil {
		return err
	}
	if err := unpack(ctx, dest, archive, expectedVersion, download.Progress{Downloaded: n, Total: total}, report); err != nil {
		return err
	}
	report(download.Progress{Stage: "done", Downloaded: n, Total: total, Detail: "Mihomo release downloaded and checked"})
	return nil
}

// Unpack installs an archive that is already on this machine. The digest covers
// the archive bytes and is checked before the executable is ever run.
func Unpack(ctx context.Context, dest string, archive io.ReadSeeker, release Info, digest string, progress func(download.Progress)) error {
	if err := validRelease(release); err != nil {
		return err
	}
	if _, err := os.Lstat(dest); err == nil {
		return diag.New("diagnostic.download.noReplace", "refusing to replace an existing binary")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	report := func(p download.Progress) {
		if progress != nil {
			progress(p)
		}
	}
	h := sha256.New()
	size, err := io.Copy(h, io.LimitReader(archive, MaxArchiveSize+1))
	if err != nil {
		return err
	}
	if size != release.Size || hex.EncodeToString(h.Sum(nil)) != digest {
		return diag.New("diagnostic.download.invalidArchive", "Mihomo release archive is invalid")
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return err
	}
	stored := download.Progress{Stage: "download", Downloaded: size, Total: size, Detail: "Using the core bundled with lazyclash"}
	report(stored)
	if err := unpack(ctx, dest, archive, release.Version, stored, report); err != nil {
		return err
	}
	report(download.Progress{Stage: "done", Downloaded: size, Total: size, Detail: "Bundled Mihomo release checked"})
	return nil
}

func unpack(ctx context.Context, dest string, archive io.Reader, expectedVersion string, size download.Progress, report func(download.Progress)) error {
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return diag.New("diagnostic.download.invalidArchive", "Mihomo release archive is invalid")
	}
	defer gz.Close()
	report(download.Progress{Stage: "extract", Downloaded: size.Downloaded, Total: size.Total, Detail: "Extracting and checking gzip integrity"})
	out, err := os.CreateTemp(filepath.Dir(dest), ".mihomo-binary-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	defer out.Close()
	const binaryLimit = 128 << 20
	extracted, err := io.Copy(out, io.LimitReader(gz, binaryLimit+1))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || extracted == 0 {
		return diag.New("diagnostic.download.extract", "cannot extract Mihomo release")
	}
	if extracted > binaryLimit {
		return diag.New("diagnostic.download.executableLimit", "Mihomo executable exceeds 128 MiB")
	}
	if err = mihomo.PrepareExecutable(ctx, out); err != nil {
		return err
	}
	if err = out.Sync(); err != nil {
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	report(download.Progress{Stage: "verify", Downloaded: size.Downloaded, Total: size.Total, Detail: "Verifying Mihomo executable"})
	version, err := mihomo.BinaryVersion(ctx, out.Name())
	if err != nil {
		return err
	}
	if version != expectedVersion {
		return diag.New("diagnostic.download.versionMismatch", "downloaded Mihomo version does not match the selected release")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = os.Link(out.Name(), dest); err != nil {
		return diag.New("diagnostic.download.commit", "commit downloaded Mihomo: %w", err)
	}
	return nil
}
