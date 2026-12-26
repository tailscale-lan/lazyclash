package mihomo

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"os"
	"path/filepath"
	"testing"
)

func TestPrivilegedExecutableRejectedBeforeAnyExecution(t *testing.T) {
	for _, mode := range []os.FileMode{os.ModeSetuid, os.ModeSetgid} {
		t.Run(mode.String(), func(t *testing.T) {
			dir := t.TempDir()
			marker := filepath.Join(dir, "executed")
			bin := filepath.Join(dir, "mihomo")
			testutil.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\ntouch '"+marker+"'\necho 'Mihomo Meta v1.19.33 linux amd64'\n"), 0700))
			testutil.NoError(t, os.Chmod(bin, 0700|mode))
			info, err := os.Stat(bin)
			testutil.NoError(t, err)
			if info.Mode()&mode == 0 {
				t.Skip("filesystem does not retain the privilege mode")
			}
			if _, err := BinaryVersion(t.Context(), bin); err == nil {
				t.Fatal("privileged version check was executed")
			}
			if err := Validate(t.Context(), bin, filepath.Join(dir, "config.yaml"), dir); err == nil {
				t.Fatal("privileged validation was executed")
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatal("rejected executable ran before privilege check")
			}
			link := filepath.Join(dir, "linked-mihomo")
			testutil.NoError(t, os.Symlink(bin, link))
			if err := SafeExecutable(link); err == nil {
				t.Fatal("privileged symlink target was accepted")
			}
		})
	}
}

func TestSafeExecutableRequiresOrdinaryExecutableFile(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "mihomo")
	testutil.NoError(t, os.WriteFile(bin, []byte("fixture"), 0600))
	for _, path := range []string{dir, bin, filepath.Join(dir, "missing")} {
		if err := SafeExecutable(path); err == nil {
			t.Fatalf("accepted non-executable file %s", filepath.Base(path))
		}
	}
	testutil.NoError(t, os.Chmod(bin, 0700))
	if err := SafeExecutable(bin); err != nil {
		t.Fatalf("ordinary executable rejected: %v", err)
	}
}
