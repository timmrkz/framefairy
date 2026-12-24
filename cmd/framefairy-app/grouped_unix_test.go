//go:build !windows

package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A build that is called off ends every program it started, not make
// alone: a compiler that went on would write into the folder the next
// build uses. The shell stands in for make and sleep for what it starts,
// which holds a pipe open for as long as it lives.
//
// On the real disk: a named pipe is a file, and what is tested is a process.
func TestABuildCalledOffEndsEveryProgramItStarted(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "held")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ended := make(chan error, 1)
	go func() {
		_, err := grouped{}.Run(ctx, "", nil, "/bin/sh", "-c", `sleep 1000 > "$0" & wait`, pipe)
		ended <- err
	}()
	// Opens once sleep has the other end.
	held, err := os.Open(pipe)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	cancel()
	if err := <-ended; err == nil {
		t.Error("a program that was called off says it ended well")
	}
	// Ends once nothing holds the other end any more.
	if _, err := io.ReadAll(held); err != nil {
		t.Error(err)
	}
}
