package store

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGuardAndSymlink(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "file")
	testutil.NoError(t, Replace(p, []byte("old"), nil, 0600))
	if err := Replace(p, []byte("new"), nil, 0600); err == nil {
		t.Fatal("overwrite")
	}
	if err := Replace(p, []byte("new"), []byte("wrong"), 0600); err == nil {
		t.Fatal("modified file")
	}
	testutil.NoError(t, Replace(p, []byte("new"), []byte("old"), 0600))
	link := filepath.Join(root, "link")
	os.Symlink(p, link)
	if _, err := Read(link); err == nil {
		t.Fatal("read symlink")
	}
	if err := Dir(link); err == nil {
		t.Fatal("directory symlink")
	}
}
func TestLockCancellationAndReuse(t *testing.T) {
	root := t.TempDir()
	unlock, err := Lock(context.Background(), root)
	testutil.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if _, err := Lock(ctx, root); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("%v", err)
	}
	unlock()
	again, err := Lock(context.Background(), root)
	testutil.NoError(t, err)
	again()
	if _, err := os.Stat(filepath.Join(root, ".lock")); err != nil {
		t.Fatal(err)
	}
}

func TestLockFileUsesSeparateNamespace(t *testing.T) {
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	dataUnlock, err := Lock(ctx, root)
	testutil.NoError(t, err)
	defer dataUnlock()
	settingsUnlock, err := LockFile(ctx, root, "settings.lock")
	testutil.NoError(t, err)
	defer settingsUnlock()
	info, err := os.Stat(filepath.Join(root, "settings.lock"))
	testutil.NoError(t, err)
	if info.Mode().Perm() != 0600 {
		t.Fatalf("lock mode = %o, want 0600", info.Mode().Perm())
	}
	wait, stop := context.WithTimeout(ctx, 60*time.Millisecond)
	defer stop()
	release, err := LockFile(wait, root, "settings.lock")
	if err == nil {
		release()
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second settings lock: %v", err)
	}
}

func TestLockFileRejectsPathsAndSymlinks(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "absent")
	for _, name := range []string{"", ".", "..", "/", "sub/name", "../outside", "/tmp/settings.lock"} {
		unlock, err := LockFile(t.Context(), root, name)
		if err == nil {
			unlock()
		}
		if !errors.Is(err, os.ErrInvalid) {
			t.Errorf("LockFile(%q): %v, want invalid argument", name, err)
		}
	}
	if _, err := os.Lstat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid lock names created storage: %v", err)
	}
	testutil.NoError(t, os.Symlink("missing", filepath.Join(parent, "settings.lock")))
	if unlock, err := LockFile(t.Context(), parent, "settings.lock"); err == nil {
		unlock()
		t.Fatal("opened a symlink as a lock")
	}
}

func TestReadLockDoesNotCreateStorageAndCoordinatesWithWriters(t *testing.T) {
	root := filepath.Join(t.TempDir(), "absent")
	readUnlock, err := ReadLock(t.Context(), root)
	testutil.NoError(t, err)
	readUnlock()
	if _, err := os.Lstat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read lock created storage: %v", err)
	}
	writeUnlock, err := Lock(t.Context(), root)
	testutil.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
	defer cancel()
	if _, err := ReadLock(ctx, root); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("read lock bypassed writer: %v", err)
	}
	writeUnlock()
	readUnlock, err = ReadLock(t.Context(), root)
	testutil.NoError(t, err)
	second, err := ReadLock(t.Context(), root)
	testutil.NoError(t, err)
	second()
	ctx, cancelWriter := context.WithTimeout(t.Context(), 60*time.Millisecond)
	defer cancelWriter()
	if _, err := Lock(ctx, root); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("writer bypassed read lock: %v", err)
	}
	readUnlock()
	writeUnlock, err = Lock(t.Context(), root)
	testutil.NoError(t, err)
	writeUnlock()
}
