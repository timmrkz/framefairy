package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"framefairy/internal/standin"
)

// An app bundle as small as can be: a program that says which build it is,
// and a link, the way a bundle's frameworks are links.
//
// On the real disk: a bundle holds a link and a program with its mode.
func bundle(t *testing.T, at, says string) {
	t.Helper()
	macos := filepath.Join(at, "Contents", "MacOS")
	if err := os.MkdirAll(macos, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := standin.Write(filepath.Join(macos, "framefairy-app"), []byte(says), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("MacOS/framefairy-app", filepath.Join(at, "Contents", "Current")); err != nil {
		t.Fatal(err)
	}
}

// On the real disk: the program read is in a bundle on the disk.
func says(t *testing.T, app string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(app, "Contents", "MacOS", "framefairy-app"))
	if err != nil {
		return "nothing: " + err.Error()
	}
	return string(data)
}

// The app, and a new build as the updater leaves it, unpacked in a folder
// of its own.
//
// On the real disk: an update moves a bundle with its links and modes.
func twoBuilds(t *testing.T) (target, from string) {
	t.Helper()
	dir := t.TempDir()
	target = filepath.Join(dir, "Applications", "Frame Fairy.app")
	from = filepath.Join(dir, "wails-update-1", "Frame Fairy.app")
	bundle(t, target, "old")
	bundle(t, from, "new")
	return target, from
}

// nobodyElse is the hold of an app that is the only one open.
func nobodyElse() (func(), bool) { return func() {}, true }

func quitAt(int, time.Duration) bool     { return true }
func neverQuits(int, time.Duration) bool { return false }

// testStep is the step on quit for target and from, with the app's folder
// beside them, whose new build loads.
//
// On the real disk: the step moves bundles between the app's place and the app's folder.
func testStep(t *testing.T, target, from string, wait func(int, time.Duration) bool) installStep {
	t.Helper()
	folder := filepath.Join(filepath.Dir(filepath.Dir(target)), "Application Support", "FrameFairy")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	return installStep{
		target: target, from: from, version: "0.3.0-main.5", pid: 42, folder: folder,
		program: "framefairy-app", gone: wait,
		// A stand-in waits for nothing, so as long as the app lives is
		// the longest wait there is.
		goneAtLast: func(pid int) bool { return wait(pid, math.MaxInt64) },
		loads:      func(string) error { return nil },
		alone:      func() (func(), bool) { return aloneIn(folder) },
		launch:     func(string) error { t.Error("the step on quit opened an app"); return nil },
		started:    func(string, time.Duration) bool { t.Error("the step on quit waited for a start"); return false },
		stop:       func(int) { t.Error("the step on quit ended a program") },
	}
}

func (s installStep) withTarget(target string) installStep {
	s.target = target
	return s
}

// Once the app is gone, the new build is where the app was, whole, and
// nothing is left beside it or where it was unpacked.
//
// On the real disk: an update moves a bundle with its links and modes.
func TestAReadyBuildGoesInPlaceOfTheApp(t *testing.T) {
	target, from := twoBuilds(t)
	step := testStep(t, target, from, quitAt)
	if err := step.run(); err != nil {
		t.Fatal(err)
	}
	if got := says(t, target); got != "new" {
		t.Errorf("the app says %q", got)
	}
	program := filepath.Join(target, "Contents", "MacOS", "framefairy-app")
	if info, err := os.Stat(program); err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("the program is %v, %v", info, err)
	}
	if link, err := os.Readlink(filepath.Join(target, "Contents", "Current")); err != nil || link != "MacOS/framefairy-app" {
		t.Errorf("the link is %q, %v", link, err)
	}
	if _, err := os.Stat(filepath.Dir(from)); !os.IsNotExist(err) {
		t.Errorf("%s is still there", filepath.Dir(from))
	}
	// The build before is kept until the new one says it started.
	if got := says(t, filepath.Join(step.folder, beforeDir, "Frame Fairy.app")); got != "old" {
		t.Errorf("the build before kept says %q", got)
	}
}

// An app that did not quit after all is never replaced under itself.
func TestAnAppThatDidNotQuitIsLeftAlone(t *testing.T) {
	target, from := twoBuilds(t)
	if err := testStep(t, target, from, neverQuits).run(); err == nil {
		t.Error("replaced an app that was still running")
	}
	if says(t, target) != "old" || says(t, from) != "new" {
		t.Errorf("the app says %q and the build %q", says(t, target), says(t, from))
	}
}

// The step only ever replaces an app, only with a build the updater
// unpacked, whatever its environment names.
//
// On the real disk: an update would move a bundle with its links and modes.
func TestTheStepReplacesNothingElse(t *testing.T) {
	target, from := twoBuilds(t)
	elsewhere := filepath.Join(t.TempDir(), "Frame Fairy.app")
	bundle(t, elsewhere, "someone else's")
	for _, c := range []struct{ target, from string }{
		{filepath.Dir(target), from},
		{"Frame Fairy.app", from},
		{target, elsewhere},
		{target, filepath.Dir(from)},
	} {
		if err := testStep(t, target, c.from, quitAt).withTarget(c.target).run(); err == nil {
			t.Errorf("replaced %s with %s", c.target, c.from)
		}
	}
	if says(t, target) != "old" {
		t.Errorf("the app says %q", says(t, target))
	}
}

// A build that is gone by the time the app quits leaves the app as it was.
//
// On the real disk: an update moves a bundle with its links and modes.
func TestAMissingBuildLeavesTheApp(t *testing.T) {
	target, from := twoBuilds(t)
	_ = os.RemoveAll(from)
	if err := testStep(t, target, from, quitAt).run(); err == nil {
		t.Error("no error")
	}
	if says(t, target) != "old" {
		t.Errorf("the app says %q", says(t, target))
	}
}

// Across volumes a folder cannot be renamed, so it is copied, and a copy
// keeps the links and the modes an app needs.
//
// On the real disk: what is tested is a link and a mode on the disk.
func TestACopiedBuildKeepsItsLinksAndModes(t *testing.T) {
	_, from := twoBuilds(t)
	to := filepath.Join(t.TempDir(), "Frame Fairy.app")
	if err := copyTree(from, to); err != nil {
		t.Fatal(err)
	}
	if says(t, to) != "new" {
		t.Errorf("the copy says %q", says(t, to))
	}
	if info, _ := os.Lstat(filepath.Join(to, "Contents", "Current")); info == nil || info.Mode()&os.ModeSymlink == 0 {
		t.Error("the link became a file")
	}
	if info, _ := os.Stat(filepath.Join(to, "Contents", "MacOS", "framefairy-app")); info == nil || info.Mode().Perm()&0o100 == 0 {
		t.Error("the program lost its mode")
	}
}

func TestBundleOf(t *testing.T) {
	for exe, want := range map[string]string{
		"/Applications/Frame Fairy.app/Contents/MacOS/framefairy-app": "/Applications/Frame Fairy.app",
		"/Users/tim/framefairy/bin/framefairy-app":                    "",
	} {
		if got := bundleOf(exe); got != want {
			t.Errorf("%s: got %q", exe, got)
		}
	}
}

// Wails unpacks a build beside what it replaces, so the app looks for
// what it left there: beside the .app, or beside a program in no .app.
func TestStagingFolder(t *testing.T) {
	for exe, want := range map[string]string{
		"/Applications/Frame Fairy.app/Contents/MacOS/framefairy-app": "/Applications",
		"/Users/tim/framefairy/bin/framefairy-app":                    "/Users/tim/framefairy/bin",
	} {
		if got := stagingFolder(exe); got != filepath.FromSlash(want) {
			t.Errorf("%s: got %q", exe, got)
		}
	}
}

// Quitting with a build ready starts the step, once, for the app it runs
// from. With nothing ready, or after Relaunch, it starts nothing.
func TestQuittingWithABuildReadyInstallsIt(t *testing.T) {
	t.Parallel()
	cs := newChannelServer(t)
	cs.publish(t, [3]string{"main", "0.3.0-main.5", "main"})
	c, _ := newTestUpdating(t, cs, false)
	c.app = inApplications
	cleanStaged(t, c)
	var started [][2]string
	c.install = func(target, from, version string, open bool) error {
		if open || version != "0.3.0-main.5" {
			t.Errorf("the step on quit was asked to open %v the build %q", open, version)
		}
		started = append(started, [2]string{target, from})
		return nil
	}

	c.installOnQuit()
	if len(started) != 0 {
		t.Fatalf("started with nothing ready: %v", started)
	}
	_ = c.Follow("main")
	waitFor(t, c, "ready", func(s UpdateState) bool { return s.Phase == "ready" })
	c.installOnQuit()
	if len(started) != 1 || started[0][0] != "/Applications/Frame Fairy.app" || started[0][1] != c.staged() {
		t.Fatalf("started %v", started)
	}

	started = nil
	c.mu.Lock()
	c.relaunching = true
	c.mu.Unlock()
	c.installOnQuit()
	if len(started) != 0 {
		t.Errorf("started after Relaunch: %v", started)
	}
}

// When the app starts, it removes what updating left in a folder once it
// is old, and only what is Frame Fairy's.
//
// On the real disk: what is tested is the age the system gives a file.
func TestOldLeftoversAreRemoved(t *testing.T) {
	dir := t.TempDir()
	now := time.Now() //nolint:forbidigo // the disk gives a file its time by the real clock
	put := func(name, content string, age time.Duration) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, now.Add(-age), now.Add(-age))
		return p
	}
	unpacked := func(name, app string, age time.Duration) string {
		p := filepath.Join(dir, name)
		bundle(t, filepath.Join(p, app), "x")
		_ = os.Chtimes(p, now.Add(-age), now.Add(-age))
		return p
	}
	day := 24 * time.Hour
	gone := []string{
		put("framefairy-install-1.log", "went wrong", 8*day),
		put("wails-update-2.log", "helper start: target=/Applications/Frame Fairy.app", 2*day),
		unpacked("wails-update-3", "Frame Fairy.app", 2*day),
	}
	kept := []string{
		put("framefairy-install-4.log", "went wrong yesterday", day),
		put("wails-update-5.log", "helper start: target=/Applications/Frame Fairy.app", time.Hour),
		unpacked("wails-update-6", "Frame Fairy.app", time.Hour),
		// Another app made with Wails.
		put("wails-update-7.log", "helper start: target=/Applications/Other.app", 9*day),
		unpacked("wails-update-8", "Other.app", 9*day),
		put("something-else.log", "", 30*day),
	}
	tidyUpdates(dir, now)
	for _, p := range gone {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s is still there", filepath.Base(p))
		}
	}
	for _, p := range kept {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was removed", filepath.Base(p))
		}
	}
}
