//go:build !windows

package main

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// Run starts one of a build's programs in a process
// group of its own, so one that is called off ends with every program it
// started: the compilers and npm under make went on by themselves
// otherwise, writing into the folder the next build uses.
func (g *grouped) Run(ctx context.Context, dir string, env []string, program string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir, cmd.Env = dir, env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	// The lock on the copy goes along, open, to this program and to every
	// one it starts, see hold.
	if f := g.held.Load(); f != nil {
		cmd.ExtraFiles = []*os.File{f}
	}
	// A program that left the group and kept the output open is not
	// waited for.
	cmd.WaitDelay = 5 * time.Second
	return cmd.CombinedOutput()
}
