//go:build bundle && linux

package bundle

import (
	"embed"
	"io/fs"
)

// Run scripts/fetch-bundle.py for the target architecture before building.
//
//go:embed assets/arm64/manifest.json assets/arm64/*.gz
var assets embed.FS

var embedded = func() fs.FS {
	files, err := fs.Sub(assets, "assets/arm64")
	if err != nil {
		return nil
	}
	return files
}()
