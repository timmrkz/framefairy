//go:build !darwin

package main

import "framefairy/engine"

// readGraphics hands the machine nothing away from a Mac, where a
// graphics card has memory of its own, see engine.Machine.ReadGraphicsWith.
func readGraphics(*engine.Machine) {}
