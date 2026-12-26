// Package syscmd finds trusted administrative programs for the Linux backends.
package syscmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// LookPath resolves an administrative program in fixed system directories.
// Root management never consults the invoking user's PATH.
func LookPath(name string) (string, error) {
	for _, dir := range []string{"/usr/sbin", "/sbin", "/usr/bin", "/bin"} {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
			return path, nil
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	return "", fmt.Errorf("%s missing from system directories: %w", name, os.ErrNotExist)
}
