//go:build !bundle || !linux || !(amd64 || arm64)

package bundle

import "io/fs"

var embedded fs.FS
