//go:build !windows

package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"framefairy/updates/build"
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
		_, err := (&grouped{}).Run(ctx, "", nil, "/bin/sh", "-c", `sleep 1000 > "$0" & wait`, pipe)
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

// Programs that outlive the app hold the copy, so the app opened again
// starts nothing beside them. The shell stands in for make, and what it
// starts lives on after its parent, as after a crash. A pipe it holds open
// says when it ended.
//
// On the real disk: a lock is on a file, and what is tested is a process.
func TestProgramsThatOutliveTheAppHoldTheCopy(t *testing.T) {
	dir := t.TempDir()
	path, pipe := filepath.Join(dir, "copy", "source.lock"), filepath.Join(dir, "held")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	crashed := &grouped{}
	if _, err := crashed.hold(path); err != nil {
		t.Fatal(err)
	}
	// It lives until it is told to end.
	out, err := crashed.Run(t.Context(), "", nil, "/bin/sh", "-c", `(read _ < "$0") >/dev/null 2>&1 & echo started`, pipe)
	if err != nil || string(out) != "started\n" {
		t.Fatalf("%q, %v", out, err)
	}
	// The app is gone, and the system closed what it had open.
	if err := crashed.held.Load().Close(); err != nil {
		t.Fatal(err)
	}
	again := &grouped{}
	if _, err := again.hold(path); !errors.Is(err, build.ErrBusy) {
		t.Errorf("with a program of the build before still running, the copy answered %v", err)
	}
	// Told to end, it lets go, which waiting for the lock hears.
	end, err := os.OpenFile(pipe, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := end.WriteString("\n"); err != nil {
		t.Fatal(err)
	}
	_ = end.Close()
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	letGo, err := again.hold(path)
	if err != nil {
		t.Fatalf("once it ended, the copy answered %v", err)
	}
	letGo()
	if letGo, err = again.hold(path); err != nil {
		t.Fatalf("let go of, the copy answered %v", err)
	}
	letGo()
}
