//go:build !windows

package main

import (
	"os/exec"
	"syscall"
	"time"
)

// gone says whether a process ends within the time given.
func gone(pid int, within time.Duration) bool {
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if noProcess(pid) {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

// goneAtLast waits for as long as a process lives, and says it ended.
func goneAtLast(pid int) bool {
	for !noProcess(pid) {
		time.Sleep(100 * time.Millisecond)
	}
	return true
}

// noProcess says whether no process pid is left.
func noProcess(pid int) bool { return syscall.Kill(pid, 0) != nil }

// detach puts the step in a session of its own, so it is not ended with
// the app it waits for.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// stop ends a process, asking first and then not.
func stop(pid int) {
	_ = syscall.Kill(pid, syscall.SIGTERM)
	if !gone(pid, 10*time.Second) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		gone(pid, 5*time.Second)
	}
}
