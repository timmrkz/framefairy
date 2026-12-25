//go:build !windows

package main

import (
	"os/exec"
	"testing"
)

// On Relaunch the step waits for the app as long as it lives, and goes on
// the moment it has ended. A program of the system stands in for the app,
// since what is waited for is a process: the wait ends only when its
// standard input is closed, and its own result is what the test hears.
// Without this wait every Relaunch would quit into no app at all.
func TestTheStepOnRelaunchWaitsForTheAppToEnd(t *testing.T) {
	app := exec.Command("cat")
	in, err := app.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan bool, 1)
	go func() { ended <- goneAtLast(app.Process.Pid) }()
	select {
	case <-ended:
		t.Fatal("said the app was gone while it still ran")
	default:
	}
	_ = in.Close()
	_ = app.Wait()
	if !<-ended {
		t.Error("did not say the app was gone")
	}
}
