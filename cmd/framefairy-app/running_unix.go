//go:build !windows

package main

import (
	"errors"
	"os"
	"os/signal"

	"golang.org/x/sys/unix"
)

// lockFile takes the lock on an open file, or says errHeld at once when
// somebody else has it.
func lockFile(f *os.File) error {
	for {
		err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		switch {
		case errors.Is(err, unix.EINTR):
			continue
		case errors.Is(err, unix.EWOULDBLOCK):
			return errHeld
		}
		return err
	}
}

func unlockFile(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_UN) }

// callForward asks the open app at pid to come forward. The signal is
// SIGCONT, since it does nothing to a program that does not listen for it,
// should the number be another program's by now. Wails has a way of its own
// for this, with a second lock in the temporary folder that can disagree
// with ours and then ends the app without a word.
func callForward(pid int) error { return unix.Kill(pid, unix.SIGCONT) }

// called hears callForward.
func called() <-chan os.Signal {
	c := make(chan os.Signal, 1)
	signal.Notify(c, unix.SIGCONT)
	return c
}
