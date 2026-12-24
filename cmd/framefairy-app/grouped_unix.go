//go:build !windows

package main

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

// grouped starts a build's programs, git and make, each in a process
// group of its own, so one that is called off ends with every program it
// started: the compilers and npm under make went on by themselves
// otherwise, writing into the folder the next build uses.
type grouped struct{}

func (grouped) Run(ctx context.Context, dir string, env []string, program string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir, cmd.Env = dir, env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	// A program that left the group and kept the output open is not
	// waited for.
	cmd.WaitDelay = 5 * time.Second
	return cmd.CombinedOutput()
}
