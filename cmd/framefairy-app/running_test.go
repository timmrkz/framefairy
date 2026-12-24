//go:build !windows

package main

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// neverWaits is a wait for a holder that is not on its way out, which
// nothing asks for.
func neverWaits(t *testing.T) func(int) bool {
	return func(pid int) bool {
		t.Errorf("waited for process %d to end", pid)
		return false
	}
}

// openCopy is a copy of the app open on folder, as long as the test runs
// or until quit is called.
//
// On the real disk: the lock is the system's, on a file of the app's folder.
func openCopy(t *testing.T, folder string) (lock *folderLock, quit func()) {
	t.Helper()
	lock, err := onlyCopy(folder, neverWaits(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(lock.release)
	return lock, lock.release
}

// otherCopy is another process that holds folder as as. said gives the next
// word it says, and leaves has it end.
func otherCopy(t *testing.T, folder string, as lockHolder) (copied *exec.Cmd, said func() string, leaves func()) {
	t.Helper()
	copied = exec.Command(os.Args[0], "-test.run=^$")
	copied.Env = append(os.Environ(), holdFolder+"="+folder, holdAs+"="+string(as))
	out, err := copied.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	in, err := copied.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := copied.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = copied.Process.Kill(); _ = copied.Wait() })
	words := bufio.NewScanner(out)
	said = func() string { words.Scan(); return words.Text() }
	if got := said(); got != "held" {
		t.Fatalf("the other copy said %q, want held", got)
	}
	return copied, said, func() { _ = in.Close() }
}

// The app opened again right after it quit, while the step still loads
// the new build, keeps the bundle it runs from: the step waited only for
// the copy that quit, and swapped the bundle under the one that was open.
// On Relaunch no second app is opened beside it either. The build goes in
// once that copy quits, since the app finds it again.
//
// On the real disk: an update moves a bundle, and the lock is a file.
func TestAnAppOpenedAgainIsNotReplacedUnderItself(t *testing.T) {
	for name, relaunch := range map[string]bool{"on quit": false, "on Relaunch": true} {
		t.Run(name, func(t *testing.T) {
			target, from := twoBuilds(t)
			s := testStep(t, target, from, quitAt)
			s.open = relaunch
			var quit func()
			s.loads = func(string) error { _, quit = openCopy(t, s.folder); return nil }
			if err := s.run(); err == nil {
				t.Error("the step said nothing of an app that was open")
			}
			if says(t, target) != "old" {
				t.Errorf("the app says %q", says(t, target))
			}
			for _, left := range []string{filepath.Dir(from), filepath.Join(s.folder, beforeDir)} {
				if _, err := os.Stat(left); !os.IsNotExist(err) {
					t.Errorf("%s is there: %v", left, err)
				}
			}
			if failedBuild(s.folder) != "" {
				t.Errorf("written down as failed: %q", failedBuild(s.folder))
			}
			quit()
			bundle(t, from, "new")
			next := testStep(t, target, from, quitAt)
			if err := next.run(); err != nil || says(t, target) != "new" {
				t.Errorf("once it quit the app says %q, %v", says(t, target), err)
			}
		})
	}
}

// A build that does not load is not put in, and Relaunch opens the app
// again only when nobody has.
//
// On the real disk: an update would move a bundle, and the lock is a file.
func TestRelaunchOpensNoSecondAppAfterABuildThatDoesNotLoad(t *testing.T) {
	target, from := twoBuilds(t)
	s := testStep(t, target, from, quitAt)
	s.open = true
	s.loads = func(string) error { openCopy(t, s.folder); return os.ErrInvalid }
	if err := s.run(); err == nil {
		t.Error("no error")
	}
	if says(t, target) != "old" {
		t.Errorf("the app says %q", says(t, target))
	}
}

// The step lets go of the lock before it opens the new build, which would
// take a lock still held for a build going in, and open itself once more.
//
// On the real disk: an update moves a bundle, and the lock is a file.
func TestTheBuildRelaunchOpensDoesNotWait(t *testing.T) {
	s, opened, _ := relaunched(t, func(s installStep) {
		openCopy(t, s.folder)
		if err := endTrial(s.folder, s.version); err != nil {
			t.Fatal(err)
		}
	})
	if err := s.run(); err != nil || len(*opened) != 1 {
		t.Errorf("opened %v, %v", *opened, err)
	}
}

// An app opened while a build goes in waits until it is in, opens the
// build that went in and ends. That one waits for it, since it says it is
// on its way out. An app whose bundle stayed goes on.
//
// On the real disk: the lock is the system's, and an update moves a bundle.
func TestAnAppOpenedWhileABuildGoesInWaits(t *testing.T) {
	for name, goesIn := range map[string]bool{"the build went in": true, "the app was left as it was": false} {
		t.Run(name, func(t *testing.T) {
			target, from := twoBuilds(t)
			folder := t.TempDir()
			free, ok := aloneIn(folder)
			if !ok {
				t.Fatal("nobody is open, and the step was refused")
			}
			stayed := inPlace(filepath.Join(target, "Contents", "MacOS", "framefairy-app"))
			waited := 0
			lock, err := onlyCopy(folder, func(pid int) bool {
				waited++
				if goesIn {
					if err := replaceBundle(target, from, filepath.Join(folder, "before.app")); err != nil {
						t.Fatal(err)
					}
				}
				free()
				return pid == os.Getpid()
			})
			if err != nil || waited != 1 {
				t.Fatalf("waited %d times, %v", waited, err)
			}
			defer lock.release()
			if stayed() == goesIn {
				t.Errorf("the app says its bundle stayed: %v", stayed())
			}
		})
	}
}

// The app opens the build that went in and leaves the folder to it. When
// that cannot be opened it goes on and keeps the folder.
//
// On the real disk: the lock is the system's, on a file of the app's folder.
func TestTheAppOpensTheBuildThatWentIn(t *testing.T) {
	folder := t.TempDir()
	lock, _ := openCopy(t, folder)
	var said lockHolder
	launched := errors.New("macOS did not open it")
	launch := func(string) error { said, _ = whoHolds(folder); return launched }
	if openInstead(lock, "/Applications/Frame Fairy.app", launch) {
		t.Error("the app ended though nothing opened in its place")
	}
	if as, _ := whoHolds(folder); as != openApp || said != leavingApp {
		t.Errorf("it said %q as it opened the build and %q after", said, as)
	}
	launched = nil
	if !openInstead(lock, "/Applications/Frame Fairy.app", launch) || said != leavingApp {
		t.Errorf("the app goes on from the bundle that was moved aside, saying %q", said)
	}
}

// The step that undoes a build that did not start leaves it alone while a
// copy of the app is open.
//
// On the real disk: an update moves a bundle, and the lock is a file.
func TestTheBuildBeforeDoesNotGoBackUnderAnOpenApp(t *testing.T) {
	target, from := twoBuilds(t)
	s := testStep(t, target, from, quitAt)
	if err := s.run(); err != nil {
		t.Fatal(err)
	}
	_, quit := openCopy(t, s.folder)
	var opened []string
	launch := func(app string) error { opened = append(opened, says(t, app)); return nil }
	if put, err := undo(s.folder, nil, s.alone, launch); put || err == nil || says(t, target) != "new" || len(opened) != 0 {
		t.Errorf("put back %v, %v, the app says %q, opened %v", put, err, says(t, target), opened)
	}
	quit()
	if put, err := undo(s.folder, nil, s.alone, launch); !put || err != nil || says(t, target) != "old" || len(opened) != 1 {
		t.Errorf("with no app open, put back %v, %v, the app says %q, opened %v", put, err, says(t, target), opened)
	}
}

// A build before that cannot be put back leaves the build on trial
// starting. It ended every start once, and no app opened at all.
//
// On the real disk: the build on trial and the one before are bundles.
// Not parallel, since it changes the environment.
func TestABuildThatCannotBeUndoneStillStarts(t *testing.T) {
	target := onItsThirdStart(t)
	if err := os.RemoveAll(filepath.Join(appFolder(), beforeDir, filepath.Base(target))); err != nil {
		t.Fatal(err)
	}
	lock, _ := openCopy(t, appFolder())
	if undoIfUnstarted(lock) || says(t, target) != "old" {
		t.Errorf("it ended, and the app says %q", says(t, target))
	}
	if as, _ := whoHolds(appFolder()); as != openApp {
		t.Errorf("the app goes on and says it is %q", as)
	}
}

// A second copy of the app is refused the folder while the first is open,
// and gets it once the first has ended. Before, both opened, and each save
// of one wiped what the other had saved. No build goes in under
// an open app either.
//
// On the real disk: the lock is the system's, on a file of the app's folder.
func TestASecondCopyIsRefusedTheFolder(t *testing.T) {
	t.Parallel()
	folder := filepath.Join(t.TempDir(), "Frame Fairy")
	_, quit := openCopy(t, folder)
	for range 2 {
		if l, err := onlyCopy(folder, neverWaits(t)); !errors.Is(err, errHeld) || l != nil {
			t.Fatalf("a second copy was given %v, %v, want errHeld", l, err)
		}
	}
	if _, ok := aloneIn(folder); ok {
		t.Error("a build went in under an open app")
	}
	quit()
	free, ok := aloneIn(folder)
	if !ok {
		t.Fatal("nobody is open, and the step was refused")
	}
	free()
	if _, err := onlyCopy(folder, neverWaits(t)); err != nil {
		t.Fatalf("the folder stayed locked after its copy ended: %v", err)
	}
}

// The app opened again while the first copy is still on its way out waits
// for it to end and then opens, rather than leave the user with no app.
//
// On the real disk: the lock is the system's, on a file of the app's folder.
func TestACopyOpenedWhileTheFirstLeavesWaitsForIt(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	first, quit := openCopy(t, folder)
	first.says(leavingApp)
	waited := []int{}
	second, err := onlyCopy(folder, func(pid int) bool {
		waited = append(waited, pid)
		quit()
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	defer second.release()
	if len(waited) != 1 || waited[0] != os.Getpid() {
		t.Errorf("waited for %v, want once for %d", waited, os.Getpid())
	}
	// What the first copy wrote on its way out is not said of the second.
	if _, err := onlyCopy(folder, neverWaits(t)); !errors.Is(err, errHeld) {
		t.Errorf("a third copy answered %v, want errHeld", err)
	}
}

// A copy that hangs on its way out does not hold the next one for good, and
// of two copies waiting for one to leave the slower is refused rather than
// wait for a process that has ended over and over.
//
// On the real disk: the lock is the system's, on a file of the app's folder.
func TestACopyWaitsForAnotherOnce(t *testing.T) {
	t.Parallel()
	for name, ended := range map[string]bool{"it hangs": false, "a quicker copy has the lock": true} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			first, _ := openCopy(t, folder)
			first.says(leavingApp)
			waits := 0
			_, err := onlyCopy(folder, func(int) bool { waits++; return ended })
			if !errors.Is(err, errHeld) || waits != 1 {
				t.Errorf("answered %v after %d waits, want errHeld after 1", err, waits)
			}
		})
	}
}

// Letting go of the lock lets go of it also while a program is being
// started, which holds the file until it runs. The app's tests start
// programs beside this one, and the lock stayed held in one of three runs.
//
// On the real disk: the lock is the system's, on a file of the app's folder.
func TestLettingGoIsNotHeldUpByAProgramThatStarts(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	lock, _ := openCopy(t, folder)
	// The file as such a program has it.
	other, err := unix.Dup(int(lock.file.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(other)
	lock.release()
	if _, err := onlyCopy(folder, neverWaits(t)); err != nil {
		t.Errorf("the lock is held still: %v", err)
	}
}

// A copy that is killed, as by a crash, leaves nothing behind that keeps
// the app from opening.
//
// On the real disk: the lock is the system's, and the other copy a process.
func TestACrashLetsGoOfTheFolder(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	other, _, _ := otherCopy(t, folder, openApp)
	if _, err := onlyCopy(folder, neverWaits(t)); !errors.Is(err, errHeld) {
		t.Errorf("with the other copy open the folder answered %v, want errHeld", err)
	}
	if err := other.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = other.Wait()
	if _, err := onlyCopy(folder, neverWaits(t)); err != nil {
		t.Errorf("after the other copy was killed the folder answered %v", err)
	}
}

// A folder that cannot be locked is not said to be open in another copy, so
// the app opens on it and an update goes in.
//
// On the real disk: the lock is the system's, on a file of the app's folder.
func TestAFolderThatTakesNoLockIsNotOpenAlready(t *testing.T) {
	t.Parallel()
	folder := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(folder, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := onlyCopy(folder, neverWaits(t))
	if err == nil || errors.Is(err, errHeld) {
		t.Fatalf("a folder that cannot be locked answered %v", err)
	}
	// What the app does with it either way.
	l.says(leavingApp)
	l.release()
	free, ok := aloneIn(folder)
	if !ok {
		t.Fatal("no update goes in there")
	}
	free()
}

// The app says it is on its way out as it closes, so one opened then waits
// for it. On Relaunch it does not, since the build going in is opened by
// itself.
//
// On the real disk: the lock is the system's, on a file of the app's folder.
func TestTheAppSaysItIsOnItsWayOut(t *testing.T) {
	for name, relaunch := range map[string]bool{"on quit": false, "on Relaunch": true} {
		t.Run(name, func(t *testing.T) {
			s, _ := memoryLibrary(t)
			s.jobs = newQueue(s.store, func(JobUpdate) {}, func(string) {})
			want := leavingApp
			if relaunch {
				s.updates, want = &updating{relaunching: true}, openApp
			}
			folder := t.TempDir()
			s.lock, _ = openCopy(t, folder)
			s.closeDown()
			if as, _ := whoHolds(folder); as != want {
				t.Errorf("it says %q, want %q", as, want)
			}
		})
	}
}

// awayFromHome makes the app's folder one of the test's own.
//
// On the real disk: the lock and the bundles are, and they lie in it.
func awayFromHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".state"))
}

// onItsThirdStart is an app whose build, the one the tests are, did not
// say it started twice, with the build before kept.
//
// On the real disk: the build on trial and the one before are bundles.
func onItsThirdStart(t *testing.T) (target string) {
	t.Helper()
	awayFromHome(t)
	target, _ = twoBuilds(t)
	bundle(t, filepath.Join(appFolder(), beforeDir, filepath.Base(target)), "before")
	if err := writeTrial(appFolder(), trial{Version: runningVersion(), App: target, Starts: failedStarts}); err != nil {
		t.Fatal(err)
	}
	return target
}

// asTheApp is the program itself, started with the folder of the test and
// the stand-in for macOS's open, see TestMain.
//
// On the real disk: the program is another process, with its own folder.
func asTheApp(t *testing.T) *exec.Cmd {
	t.Helper()
	tools := t.TempDir()
	if err := os.Symlink(os.Args[0], filepath.Join(tools, "open")); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "PATH="+tools, runsMain+"=1")
	return cmd
}

// The program itself takes the lock as it starts, once a copy on its way out
// has ended, and has it as it undoes its build. It says it is on its way out
// as it opens the build before, which waits for it. It is started here as an
// app on its third start, which ends before it opens a window.
//
// On the real disk: the program is another process, with its own folder.
// Not parallel, since it changes the environment.
func TestTheProgramUndoesItsBuild(t *testing.T) {
	target := onItsThirdStart(t)
	other, _, leaves := otherCopy(t, appFolder(), leavingApp)
	app := asTheApp(t)
	var out bytes.Buffer
	app.Stdout, app.Stderr = &out, &out
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	leaves()
	_ = other.Wait()
	if err := app.Wait(); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	if says(t, target) != "before" {
		t.Errorf("the app says %q", says(t, target))
	}
	if got, err := os.ReadFile(filepath.Join(appFolder(), foundLock)); err != nil || string(got) != string(leavingApp) {
		t.Errorf("as it opened the build before, the lock said %q, %v", got, err)
	}
}

// The program started beside an open copy calls that one forward and ends,
// and touches nothing: the build on trial is not counted and not undone.
//
// On the real disk: the program is another process, with its own folder.
// Not parallel, since it changes the environment.
func TestASecondProgramCallsTheFirstAndEnds(t *testing.T) {
	target := onItsThirdStart(t)
	_, said, _ := otherCopy(t, appFolder(), openApp)
	if out, err := asTheApp(t).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got := said(); got != "called" {
		t.Errorf("the open copy said %q, want called", got)
	}
	if tr, ok := readTrial(appFolder()); !ok || tr.Starts != failedStarts || says(t, target) != "old" {
		t.Errorf("the trial is %+v, and the app says %q", tr, says(t, target))
	}
}
