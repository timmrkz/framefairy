package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/rs/zerolog"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// One holds the app's folder at a time: an open copy of the app, or the
// step that puts a build in place, see install.go.
//
// The store reads library.json once and writes it whole from memory, and
// which work runs is known only in memory, so a second copy of the app
// wiped what the first saved and worked in the same video's folder.
// macOS brings the running app forward when the same app is opened again,
// but not when it is started from another place, as make run does. And a
// build put in place under an open app swapped the bundle it runs from.
//
// So whoever comes locks lockName in the folder and writes there what it
// is. The system lets go of the lock however its holder ends, so a crash
// leaves nothing to clear. The app takes it first of all, before its log
// and the trial of a build. See
// docs/decisions/2026-12-25-one-copy-of-the-app-on-its-folder.md.
const (
	lockName = "open.lock"
	// mainWindow is the name of the app's window, which comes forward for
	// a second copy.
	mainWindow = "app"
)

// lockHolder is what holds the lock, as it writes it into the file.
type lockHolder string

const (
	// openApp is a copy of the app that stays open.
	openApp lockHolder = "open"
	// leavingApp is one on its way out, which one opened now waits for.
	leavingApp lockHolder = "leaving"
	// updateStep moves the app's bundle. An app opened now waits for it.
	updateStep lockHolder = "update"
)

// errHeld is a lock somebody else holds.
var errHeld = errors.New("another copy of Frame Fairy is open. Quit it before you open this one")

// folderLock is the lock this program holds on the app's folder. nil is one
// that could not be taken, which holds nothing.
type folderLock struct{ file *os.File }

// lockFolder takes the lock on dir as a holder of the kind as, or answers
// errHeld at once.
func lockFolder(dir string, as lockHolder) (*folderLock, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil { //nolint:forbidigo // the app's own folder
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, lockName), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	l := &folderLock{f}
	l.says(as)
	return l, nil
}

// says writes what the holder is now, with its process. Each line is as
// long as every other and written at once, so nobody reads half of one.
func (l *folderLock) says(as lockHolder) {
	if l != nil {
		_, _ = l.file.WriteAt(fmt.Appendf(nil, "%-8s%12d\n", as, os.Getpid()), 0)
	}
}

// release lets go of the lock before the process ends. Closing the file is
// not enough: a program being started at that moment has it open too, until
// it runs, and would hold the lock on.
func (l *folderLock) release() {
	if l != nil {
		_ = unlockFile(l.file)
		_ = l.file.Close()
	}
}

// whoHolds is what the holder of the lock on dir wrote, and its process. An
// app of a build before this one wrote nothing.
func whoHolds(dir string) (as lockHolder, pid int) {
	f, err := os.Open(filepath.Join(dir, lockName))
	if err != nil {
		return "", 0
	}
	defer f.Close()
	if _, err := fmt.Fscan(f, &as, &pid); err != nil || pid <= 0 {
		return "", 0
	}
	return as, pid
}

// onlyCopy takes the lock on dir for as long as this copy of the app runs.
// An app on its way out and a build going in are waited for by ended, which
// says whether a process ended, so the app opened right after Cmd+Q opens.
// Beside any other holder, or one that does not end, it is errHeld. Any
// other error is a folder that cannot be locked.
func onlyCopy(dir string, ended func(pid int) bool) (*folderLock, error) {
	waited := 0
	for {
		l, err := lockFolder(dir, openApp)
		if !errors.Is(err, errHeld) {
			return l, err
		}
		// The process waited for has ended, so a lock still held is that
		// of a third copy, which was quicker.
		as, pid := whoHolds(dir)
		if (as != leavingApp && as != updateStep) || pid == waited || !ended(pid) {
			return nil, err
		}
		waited = pid
	}
}

// aloneIn holds dir for the step, which moves the app's bundle, until free
// is called. With a copy of the app open it says no. A disk that knows no
// locks says nothing about other copies, and the bundle is moved all the
// same, or no update would ever go in there.
func aloneIn(dir string) (free func(), ok bool) {
	l, err := lockFolder(dir, updateStep)
	if errors.Is(err, errHeld) {
		return nil, false
	}
	return l.release, true
}

// inPlace notes the file at program, and says later whether it is there
// still. A build that went in while the app waited is another file.
func inPlace(program string) func() bool {
	was, err := os.Stat(program)
	return func() bool {
		is, err2 := os.Stat(program)
		return err != nil || (err2 == nil && os.SameFile(was, is))
	}
}

// openInstead opens app, the build that went in while this copy waited, in
// place of this one, which runs from the bundle that was moved aside, and
// says whether this copy has to end. The other waits for that.
func openInstead(lock *folderLock, app string, launch func(app string) error) bool {
	theLog.line(zerolog.InfoLevel, "updates").Msg("a build went in while the app started, so the app opens again")
	lock.says(leavingApp)
	if err := launch(app); err != nil {
		theLog.line(zerolog.ErrorLevel, "updates").Err(err).Msg("the build put in place could not be opened, so this one goes on")
		lock.says(openApp)
		return false
	}
	return true
}

// comeForward brings the app's window forward, for a second copy that was
// opened and ended, see callForward. An app still starting has none yet,
// and it comes forward by itself.
func comeForward() {
	app := application.Get()
	if app == nil {
		return
	}
	if w, ok := app.Window.GetByName(mainWindow); ok {
		theLog.line(zerolog.InfoLevel, "app").Msg("a second copy was opened and ended, so this one came forward")
		// A window that fills the screen stays as large as it is.
		if w.IsMinimised() {
			w.UnMinimise()
		}
		w.Show()
		w.Focus()
	}
}

// leaveToTheFirst ends this copy, since another holds dir, and brings that
// one forward. It writes nothing in the folder. An alert says why nothing
// opened when the other cannot be called: an app of a build before this
// one, one that hangs on its way out, or a build that takes long to go in.
func leaveToTheFirst(dir string) {
	fmt.Fprintln(os.Stderr, errHeld)
	as, pid := whoHolds(dir)
	switch {
	case as == openApp && callForward(pid) == nil:
		os.Exit(0)
	case as == leavingApp:
		cannotOpen("Frame Fairy is still closing", errors.New("Open it again in a moment. If it does not close, end it in Activity Monitor")) //nolint:staticcheck // the words of an alert
	case as == updateStep:
		cannotOpen("An update is still going in", errors.New("Open Frame Fairy again in a moment")) //nolint:staticcheck // the words of an alert
	default:
		cannotOpen("Frame Fairy is open already", errHeld)
	}
	os.Exit(1)
}
