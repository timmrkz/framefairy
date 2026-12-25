package main

import (
	"context"
	"os/exec"
)

// Run starts one of a build's programs. Only the Mac app builds itself, so
// on Windows one that is called off ends alone.
func (*grouped) Run(ctx context.Context, dir string, env []string, program string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir, cmd.Env = dir, env
	return cmd.CombinedOutput()
}
