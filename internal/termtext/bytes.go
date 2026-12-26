package termtext

import "fmt"

var binaryUnits = [...]string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}

// Bytes formats a size in binary units.
func Bytes[T int64 | uint64](n T) string {
	return formatBytes(n, binaryUnits[:])
}

// BytesUpToGiB keeps large free-space and installation sizes in the same unit.
func BytesUpToGiB(n int64) string {
	return formatBytes(n, binaryUnits[:4])
}

func formatBytes[T int64 | uint64](n T, units []string) string {
	if n < 0 {
		return "--"
	}
	v := float64(n)
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

func Rate(n int64) string {
	if n < 0 {
		return "--"
	}
	return Bytes(n) + "/s"
}
