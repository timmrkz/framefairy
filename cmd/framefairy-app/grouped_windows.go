package main

import (
	"context"
	"os/exec"
)

// grouped starts a build's programs. Only the Mac app builds itself, so on
// Windows one that is called off ends alone.
type grouped struct{}

func (grouped) Run(ctx context.Context, dir string, env []string, program string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir, cmd.Env = dir, env
	return cmd.CombinedOutput()
}
