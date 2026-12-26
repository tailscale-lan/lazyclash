//go:build !linux || !amd64

package release

func nativeAMD64Level() int { return 1 }
