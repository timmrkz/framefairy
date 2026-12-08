//go:build !darwin

package main

// graphicsMemory is zero away from a Mac: a graphics card has memory of
// its own, and llama-server keeps on it only the layers that fit, so
// only all of the machine's memory is judged, see graphicsMemory on a Mac.
func graphicsMemory() int64 { return 0 }
