//go:build !darwin

package engine

import "runtime"

// systemMemory is MemTotal on Linux, and zero on a system that will not
// say, see MachineMemory.
func systemMemory() int64 {
	if runtime.GOOS == "linux" {
		return memTotal("/proc/meminfo")
	}
	return 0
}

// systemFreeMemory is MemAvailable on Linux, and zero on a system that
// will not say, see FreeMemory.
func systemFreeMemory() int64 {
	if runtime.GOOS == "linux" {
		return meminfo("/proc/meminfo", "MemAvailable:")
	}
	return 0
}

// systemGraphics is zero: away from a Mac, a graphics card has memory of
// its own, and llama-server keeps on it only what fits, see GraphicsMemory.
func systemGraphics() int64 { return 0 }
