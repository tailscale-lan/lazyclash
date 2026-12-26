package app

import (
	"os"

	"golang.org/x/sys/unix"
)

// A write lease on a read-only descriptor fails if anyone has the file
// open. Hold it through unlink. Filesystems without leases keep the files.
func holdUnusedFile(f *os.File) error {
	_, err := unix.FcntlInt(f.Fd(), unix.F_SETLEASE, unix.F_WRLCK)
	return err
}

func detachGeneration(old, retired string) error {
	return unix.Renameat2(unix.AT_FDCWD, old, unix.AT_FDCWD, retired, unix.RENAME_NOREPLACE)
}
