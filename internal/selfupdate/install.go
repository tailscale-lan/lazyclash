package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/version"
	"golang.org/x/sys/unix"
)

const (
	maxArchive = 128 << 20 // The archive embeds Rain Core and GEO databases.
	maxBinary  = 256 << 20
)

var (
	errChanged = diag.New("diagnostic.client.changed", "Cannot safely replace this client. Restart and check the installation path and permissions.")
	errInvalid = diag.New("diagnostic.client.invalid", "Release verification failed. Check the archive, checksum and client version.")
	errRestore = diag.New("diagnostic.client.restore", "Could not restore the previous client. Check the installation directory before retrying.")
)

// RecoveryFailed distinguishes an unsuccessful rollback from a clean cancellation.
func RecoveryFailed(err error) bool { return errors.Is(err, errRestore) }

func Install(ctx context.Context, current string, review Result, cfg download.Config, report func(download.Progress)) error {
	path, kind := runningPath()
	if !review.CanInstall || review.CurrentVersion != current || review.Source != kind || !Plan(review, current, cfg).CanInstall {
		return errChanged
	}
	// Never let a third-party accelerator supply both an executable and
	// its checksum. Plan disables installation for that route.
	client, err := download.NewClient(cfg, 5*time.Minute)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	return install(ctx, path, review.Latest, client, report, func() bool { return eligible(path, kind) })
}

func install(ctx context.Context, path, tag string, client *http.Client, report func(download.Progress), unchanged func() bool) error {
	parent := filepath.Dir(path)
	dir, err := os.Open(parent)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := unix.Flock(int(dir.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil || !unchanged() {
		return errChanged
	}
	work, err := os.MkdirTemp(parent, ".lazyclash-upgrade-")
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(work)
		}
	}()
	stage := filepath.Join(work, "lazyclash")
	if err := stageRelease(ctx, client, tag, stage, report); err != nil {
		return err
	}
	if err := verifyVersion(ctx, stage, tag); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	staged, err := os.Lstat(stage)
	if err != nil {
		return err
	}
	// The only publication boundary is a same-filesystem rename. Even a
	// SIGKILL leaves a complete, prevalidated executable at the public path.
	backup := filepath.Join(work, "previous")
	if err := os.Link(path, backup); err != nil {
		return err
	}
	if !unchanged() {
		return errChanged
	}
	if err := os.Rename(stage, path); err != nil {
		return err
	}
	// A separate installer does not take our lock. Never execute or
	// roll back over an unrelated image it has since published.
	ownsTarget := func() bool {
		current, err := os.Lstat(path)
		return err == nil && os.SameFile(current, staged)
	}
	err = dir.Sync()
	if err == nil && ownsTarget() {
		err = verifyVersion(ctx, path, tag)
	}
	if !ownsTarget() {
		keep = true
		return errors.Join(errChanged, errRestore)
	}
	if err != nil {
		if os.Rename(backup, path) != nil {
			keep = true
			return errors.Join(err, errRestore)
		}
		if syncErr := dir.Sync(); syncErr != nil {
			return errors.Join(err, syncErr, errRestore)
		}
		return err
	}
	return nil
}

func verifyVersion(ctx context.Context, path, tag string) error {
	probe, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probe, path, "--version")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C"}
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || strings.TrimSpace(string(out)) != tag {
		return errInvalid
	}
	return nil
}

func fetch(ctx context.Context, client *http.Client, url string, maxSize int64, dst io.Writer, report func(download.Progress)) error {
	const op = "release-file download"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return errInvalid
	}
	req.Header.Set("Accept-Encoding", "identity")
	res, err := client.Do(req)
	if err != nil {
		return download.Failure(ctx, op, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return download.HTTPError(op, res.StatusCode)
	}
	if res.ContentLength > maxSize {
		return errInvalid
	}
	p := download.Progress{Stage: "download", Total: res.ContentLength}
	w := download.NewProgressWriter(dst, time.Now(), p, report)
	n, err := io.Copy(w, io.LimitReader(res.Body, maxSize+1))
	if w.WriteError() != nil {
		return w.WriteError()
	}
	if err != nil {
		return download.Failure(ctx, op, err)
	}
	if n == 0 || n > maxSize || res.ContentLength >= 0 && n != res.ContentLength {
		return errInvalid
	}
	if report != nil {
		p.Downloaded = n
		report(p)
	}
	return nil
}

func stageRelease(ctx context.Context, client *http.Client, tag, stage string, report func(download.Progress)) error {
	base := version.ProjectURL + "/releases/download/" + tag + "/"
	prefix := "lazyclash_" + tag
	name := prefix + "_linux_" + runtime.GOARCH + ".tar.gz"
	var sums bytes.Buffer
	if err := fetch(ctx, client, base+prefix+"_SHA256SUMS", 64<<10, &sums, nil); err != nil {
		return err
	}
	var digest string
	for line := range strings.SplitSeq(sums.String(), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == name {
			if len(fields) != 2 || digest != "" {
				return errInvalid
			}
			digest = fields[0]
		}
	}
	if len(digest) != 64 {
		return errInvalid
	}
	archive, err := os.CreateTemp(filepath.Dir(stage), "archive-")
	if err != nil {
		return err
	}
	defer archive.Close()
	h := sha256.New()
	if err := fetch(ctx, client, base+name, maxArchive, io.MultiWriter(archive, h), report); err != nil {
		return err
	}
	if report != nil {
		report(download.Progress{Stage: "verify"})
	}
	if hex.EncodeToString(h.Sum(nil)) != digest {
		return errInvalid
	}
	if _, err = archive.Seek(0, 0); err != nil {
		return err
	}
	return extract(archive, stage)
}

// Never extract paths, permissions, symlinks or scripts from the archive.
func extract(archive io.Reader, stage string) error {
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return errInvalid
	}
	defer gz.Close()
	bounded := &io.LimitedReader{R: gz, N: maxBinary + (8 << 20)}
	tr := tar.NewReader(bounded)
	found := false
	for {
		entry, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return errInvalid
		}
		if entry.Name != "lazyclash" {
			continue
		}
		if found || entry.Typeflag != tar.TypeReg || entry.Size <= 0 || entry.Size > maxBinary {
			return errInvalid
		}
		found = true
		f, err := os.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, tr)
		if err == nil {
			err = f.Chmod(0755)
		}
		if err == nil {
			err = f.Sync()
		}
		if err = errors.Join(err, f.Close()); err != nil {
			return fmt.Errorf("lazyclash: %w", err)
		}
	}
	if _, err = io.Copy(io.Discard, bounded); err != nil || bounded.N == 0 || !found {
		return errInvalid
	}
	return nil
}
