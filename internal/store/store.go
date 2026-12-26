// Package store contains private, atomic filesystem operations for lazyclash.
package store

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/nelvko/lazyclash/internal/diag"
)

// XDGBase uses only absolute XDG paths. An unset or relative value selects
// the caller's fallback (or the empty string if it must be resolved lazily).
func XDGBase(value, fallback string) string {
	if filepath.IsAbs(value) {
		return filepath.Clean(value)
	}
	return fallback
}

// HomeForService separates root system instances from user data and inherited
// user environment. An explicit path remains available for isolated instances.
func HomeForService(override, name string) (string, error) {
	return homeForService(override, name, runtime.GOOS, os.Geteuid())
}

func homeForService(override, name, goos string, euid int) (string, error) {
	if override == "" && goos == "linux" && euid == 0 {
		if name == "" || name == "." || name == ".." || filepath.Base(name) != name {
			return "", diag.New("diagnostic.store.serviceName", "system data directory requires a valid service name")
		}
		override = filepath.Join("/var/lib/lazyclash", name)
	}
	if override == "" {
		base := XDGBase(os.Getenv("XDG_DATA_HOME"), "")
		if base == "" {
			h, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			base = filepath.Join(h, ".local", "share")
		}
		override = filepath.Join(base, "lazyclash")
	}
	if !filepath.IsAbs(override) {
		return "", diag.New("diagnostic.store.homeAbsolute", "lazyclash home must be an absolute path")
	}
	return filepath.Clean(override), nil
}

// Dir rejects a symlink at a managed directory boundary. Ancestor directories
// can include OS aliases (macOS /var). Call it at each managed directory level.
// We do not claim protection against another process with the same UID.
func Dir(path string) error {
	if !filepath.IsAbs(path) {
		return diag.New("diagnostic.store.directoryAbsolute", "private directory must be absolute")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return os.Mkdir(path, 0700)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return diag.New("diagnostic.store.directoryBoundary", "refusing non-directory or symlink: %s", path)
	}
	return nil
}

// MaxReadSize also bounds files that must be re-read by the default guards.
const MaxReadSize = 16 << 20

// ErrFileSize indicates that a managed file exceeds the operation's limit.
var ErrFileSize = diag.New("diagnostic.store.fileSize", "managed file exceeds size limit")

func Read(path string) ([]byte, error) {
	return readWithLimit(path, MaxReadSize)
}

func readWithLimit(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	return ReadObserved(path, info, limit)
}

// ReadObserved opens the regular file inspected with Lstat, including any
// caller-specific ownership checks. Detect replacement and size changes while
// reading without allocating more than one byte beyond the observed size.
func ReadObserved(path string, info os.FileInfo, limit int64) ([]byte, error) {
	if info == nil || !info.Mode().IsRegular() {
		return nil, diag.New("diagnostic.store.readRegular", "refusing to read a non-regular managed file")
	}
	size := info.Size()
	if size < 0 || size > limit || size >= int64(^uint(0)>>1) {
		return nil, ErrFileSize
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	now, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, now) || size != now.Size() || info.Mode() != now.Mode() {
		return nil, changedDuringRead()
	}
	data := make([]byte, size+1)
	n, err := io.ReadFull(f, data)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	if int64(n) != size {
		return nil, changedDuringRead()
	}
	return data[:n], nil
}

func changedDuringRead() error {
	return diag.New("diagnostic.store.changedRead", "managed file changed while reading")
}

// Replace uses expected bytes as a compare-and-swap guard. nil means the path
// must not exist; an existing user file is never silently overwritten.
func Replace(path string, data, expected []byte, mode os.FileMode) error {
	return replace(path, data, expected, mode, MaxReadSize)
}

// ReplaceWithLimit bounds both the new data and the read of the expected
// contents. Use the same limit for recovery and RemoveWithLimit.
func ReplaceWithLimit(path string, data, expected []byte, mode os.FileMode, limit int64) error {
	if int64(len(data)) > limit {
		return ErrFileSize
	}
	return replace(path, data, expected, mode, limit)
}

func replace(path string, data, expected []byte, mode os.FileMode, limit int64) error {
	if expected == nil {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			if err != nil {
				return err
			}
			return diag.New("diagnostic.store.noOverwrite", "file already exists; refusing to overwrite")
		}
	} else {
		old, err := readWithLimit(path, limit)
		if err != nil {
			return err
		}
		if !bytes.Equal(old, expected) {
			return diag.New("diagnostic.store.modifiedOverwrite", "managed file was modified; refusing to overwrite")
		}
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".lazyclash-write-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(mode); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	if expected == nil {
		err = os.Link(f.Name(), path)
	} else {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		return err
	}
	return SyncDir(filepath.Dir(path))
}

// Remove only deletes the unchanged regular file observed by the caller.
// Like Replace, this is guarded against accidental edits, not a hostile process
// running under the same UID.
func Remove(path string, expected []byte) error {
	return RemoveWithLimit(path, expected, MaxReadSize)
}

// RemoveWithLimit keeps Remove's regular-file and exact-content checks when
// the caller uses a different size limit for its managed files.
func RemoveWithLimit(path string, expected []byte, limit int64) error {
	if expected == nil {
		return diag.New("diagnostic.store.expectedContents", "refusing to remove a file without expected contents")
	}
	actual, err := readWithLimit(path, limit)
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, expected) {
		return diag.New("diagnostic.store.modifiedRemove", "managed file was modified; refusing to remove")
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	return SyncDir(filepath.Dir(path))
}

func SyncDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func Switch(path, target, expected string) error {
	old, err := os.Readlink(path)
	if expected == "" {
		if !errors.Is(err, os.ErrNotExist) {
			return diag.New("diagnostic.store.generationExists", "current generation already exists")
		}
	} else if err != nil || old != expected {
		return diag.New("diagnostic.store.generationChanged", "current generation changed; refusing to replace")
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".lazyclash-link-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	defer os.Remove(name)
	if err := os.Symlink(target, name); err != nil {
		return err
	}
	if expected == "" { // root is locked; avoid replacing foreign data even here.
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return diag.New("diagnostic.store.generationExists", "current generation already exists")
		}
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	return SyncDir(filepath.Dir(path))
}
