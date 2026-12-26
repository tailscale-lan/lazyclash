//go:build !linux

package app

import (
	"os"

	"golang.org/x/sys/unix"
)

// Only Linux runs a managed core. Other systems use local test managers.
func holdUnusedFile(f *os.File) error {
	return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
}

func detachGeneration(old, retired string) error {
	return os.Rename(old, retired)
}
