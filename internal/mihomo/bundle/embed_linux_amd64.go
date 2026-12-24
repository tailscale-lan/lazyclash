//go:build bundle && linux

package bundle

import (
	"embed"
	"io/fs"
)

// Run scripts/fetch-bundle.py for the target architecture before building.
//
//go:embed assets/amd64/manifest.json assets/amd64/*.gz
var assets embed.FS

var embedded = func() fs.FS {
	files, err := fs.Sub(assets, "assets/amd64")
	if err != nil {
		return nil
	}
	return files
}()
