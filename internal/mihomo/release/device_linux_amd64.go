package release

import (
	"os"

	"golang.org/x/sys/cpu"
)

func nativeAMD64Level() int {
	raw, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return 1
	}
	// AVX also needs kernel support for saving XMM/YMM state. x/sys/cpu
	// checks both CPUID and XGETBV, unlike a CPU model or /proc flag alone.
	avxOS := cpu.X86.HasOSXSAVE && cpu.X86.HasAVX && cpu.X86.HasAVX2
	return amd64Level(raw, avxOS)
}
