package main

import (
	"errors"
	"os"
)

// The app is made for the Mac for now, so on Windows nothing is locked, and
// no copy calls another.
func lockFile(*os.File) error { return nil }

func unlockFile(*os.File) error { return nil }

func callForward(int) error { return errors.New("no copy can be called on Windows") }

func called() <-chan os.Signal { return nil }
