package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"

	"github.com/spf13/afero"

	"framefairy/engine"
)

// Tim deleted a video's folder in Finder to remove the video, and it
// stayed in the sidebar with nothing in it, and opening it wrote a folder
// back. Its folder is everything the app has of a video, so a video whose
// folder is gone leaves the library. Plan row 2.247.

func listed(lib []engine.EpisodeStatus, path string) bool {
	return slices.ContainsFunc(lib, func(e engine.EpisodeStatus) bool { return e.Source == path })
}

// isMarked says whether the folder of a video is known to carry the mark.
func isMarked(files afero.Fs, video string) bool {
	ok, err := marked(files, video)
	return ok && err == nil
}

// withJobs gives the app a queue, which letting a video go stops the work
// of.
func withJobs(svc *FrameFairy) *FrameFairy {
	svc.jobs = newQueue(svc.store, func(JobUpdate) {}, func(string) {})
	return svc
}

func TestAVideoWhoseFolderIsDeletedLeavesTheLibrary(t *testing.T) {
	svc, eps := memoryLibrary(t, "youtube.mp4", "start.mp4")
	withJobs(svc)
	files := svc.store.files
	gone, stays := eps[0], eps[1]
	if lib := svc.Library(); !listed(lib, gone) || !listed(lib, stays) {
		t.Fatalf("the library before is %v", lib)
	}
	if err := files.RemoveAll(engine.WorkDir(gone)); err != nil {
		t.Fatal(err)
	}
	lib := svc.Library()
	if listed(lib, gone) || !listed(lib, stays) {
		t.Fatalf("with the folder of %s deleted, the library is %v", gone, lib)
	}
	if svc.store.Known(gone) {
		t.Errorf("%s is still known to the store", gone)
	}
	if again := openStoreIn(files, svc.store.dir).Episodes(); slices.Contains(again, gone) {
		t.Errorf("the library read again still has %s: %v", gone, again)
	}
	if ok, _ := afero.Exists(files, gone); !ok {
		t.Errorf("the video %s itself was deleted", gone)
	}
	// Added again, it is a video like any other, with its folder marked.
	if added, err := svc.store.AddEpisodes([]string{gone}); err != nil || len(added) != 1 {
		t.Fatalf("adding it again: %v %v", added, err)
	}
	if !listed(svc.Library(), gone) || !isMarked(files, gone) {
		t.Errorf("added again, %s is not in the library with its folder marked", gone)
	}
}

func TestAVideoNotThereKeepsItsPlaceWhateverItsFolder(t *testing.T) {
	// A drive taken out takes the video and its folder together, and the
	// video says File not found until it is back.
	svc, eps := memoryLibrary(t, "youtube.mp4")
	files := svc.store.files
	if err := files.RemoveAll(filepath.Dir(eps[0])); err != nil {
		t.Fatal(err)
	}
	lib := svc.Library()
	if len(lib) != 1 || !lib[0].Missing {
		t.Errorf("with the video and its folder gone, the library is %+v", lib)
	}
}

// emptiedOutside deletes everything in a video's folder outside the app
// and leaves the folder itself, and the app writes the clip chosen into
// it: the folder is there, with nothing of the video's own in it.
func emptiedOutside(t *testing.T, files afero.Fs, ep string) {
	t.Helper()
	if err := files.RemoveAll(engine.WorkDir(ep)); err != nil {
		t.Fatal(err)
	}
	if err := files.Mkdir(engine.WorkDir(ep), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeChosen(files, ep, chosen{Opened: 1}); err != nil {
		t.Fatal(err)
	}
}

func TestAFolderEmptiedOutsideTheAppIsLetGoAndCleared(t *testing.T) {
	svc, eps := memoryLibrary(t, "youtube.mp4")
	withJobs(svc)
	files := svc.store.files
	ep := eps[0]
	emptiedOutside(t, files, ep)
	if lib := svc.Library(); listed(lib, ep) {
		t.Fatalf("the folder written back kept %s in the library", ep)
	}
	svc.clearing.Wait()
	if there, _ := afero.DirExists(files, engine.WorkDir(ep)); there {
		t.Errorf("what was written back into %s is still there", engine.WorkDir(ep))
	}
}

// The app ended in the middle of a removal: the folder is moved aside,
// out of sight in Finder, with the shorts still in it. The next start
// finds the video without its folder and lets it go, and what was moved
// aside goes with it. The video stays.
//
// On the real disk: a folder is moved aside only there.
func TestARemovalCutShortIsFinishedAtTheNextStart(t *testing.T) {
	svc, ep, _ := library(t)
	work := engine.WorkDir(ep)
	if err := os.WriteFile(filepath.Join(work, "short.mp4"), []byte("short"), 0o644); err != nil {
		t.Fatal(err)
	}
	aside := filepath.Join(filepath.Dir(work), "."+filepath.Base(work)+".removing")
	if err := os.Rename(work, aside); err != nil {
		t.Fatal(err)
	}
	if lib := svc.Library(); listed(lib, ep) {
		t.Fatal("the video is still in the library with its folder gone")
	}
	svc.clearing.Wait()
	if _, err := os.Lstat(aside); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder moved aside is still there, %v", err)
	}
	if _, err := os.Stat(ep); err != nil {
		t.Errorf("the video itself is gone: %v", err)
	}
}

// removeHeld is a disk whose RemoveAll says that it began and waits to be
// let go, so a test holds a delete in the middle.
type removeHeld struct {
	afero.Fs
	began, letGo chan struct{}
	once         sync.Once
}

func (f *removeHeld) RemoveAll(path string) error {
	f.once.Do(func() { close(f.began) })
	<-f.letGo
	return f.Fs.RemoveAll(path)
}

func TestQuittingWaitsForTheDeleteOfAVideoLetGo(t *testing.T) {
	// The app quit while it deleted what was written back into the folder
	// of a video let go, and left part of it behind, issue #507. The
	// delete is held, and quitting waits for it.
	synctest.Test(t, func(t *testing.T) {
		svc, eps := memoryLibrary(t, "youtube.mp4")
		files := svc.store.files
		ep := eps[0]
		emptiedOutside(t, files, ep)
		held := &removeHeld{Fs: files, began: make(chan struct{}), letGo: make(chan struct{})}
		svc.store.files, svc.store.machine.Files = held, held
		withJobs(svc)
		if listed(svc.Library(), ep) {
			t.Fatalf("the folder written back kept %s in the library", ep)
		}
		<-held.began
		quit := make(chan struct{})
		go func() {
			svc.stopAll()
			close(quit)
		}()
		synctest.Wait()
		select {
		case <-quit:
			t.Fatal("the app quit in the middle of deleting what was written back")
		default:
		}
		close(held.letGo)
		<-quit
		if there, _ := afero.DirExists(files, engine.WorkDir(ep)); there {
			t.Errorf("what was written back into %s is still there after the app quit", engine.WorkDir(ep))
		}
	})
}

func TestTheLibraryIsReadWhileAVideoLetGoIsCleared(t *testing.T) {
	// Reading the library waited for the whole delete of what was written
	// back into the folder of a video let go, issue #691: the delete held
	// the store's lock, and the library, its settings and its list all
	// wait for that lock. The delete is held in the middle, and the
	// library is read while it is, on the test's own goroutine, so a read
	// that waits for the delete hangs the test until go test's -timeout.
	// The same video added again meanwhile still waits for the delete, so
	// the mark it writes is not deleted with the rest.
	synctest.Test(t, func(t *testing.T) {
		svc, eps := memoryLibrary(t, "youtube.mp4", "start.mp4")
		files := svc.store.files
		gone, stays := eps[0], eps[1]
		emptiedOutside(t, files, gone)
		held := &removeHeld{Fs: files, began: make(chan struct{}), letGo: make(chan struct{})}
		svc.store.files, svc.store.machine.Files = held, held
		withJobs(svc)
		if listed(svc.Library(), gone) {
			t.Fatalf("the folder written back kept %s in the library", gone)
		}
		<-held.began
		if lib := svc.Library(); !listed(lib, stays) || listed(lib, gone) {
			t.Errorf("read while %s is cleared, the library is %v", gone, lib)
		}
		if eps := svc.store.Episodes(); !slices.Equal(eps, []string{stays}) {
			t.Errorf("read while %s is cleared, the list is %v", gone, eps)
		}
		if err := svc.store.UpdateSettings(func(s *Settings) { s.Target = 3 }); err != nil {
			t.Fatal(err)
		}
		if got := svc.store.Settings().Target; got != 3 {
			t.Errorf("settings changed while %s is cleared read back %d", gone, got)
		}
		added := make(chan error)
		go func() {
			_, err := svc.store.AddEpisodes([]string{gone})
			added <- err
		}()
		synctest.Wait()
		select {
		case err := <-added:
			t.Fatalf("%s was added again in the middle of the delete, %v", gone, err)
		default:
		}
		close(held.letGo)
		if err := <-added; err != nil {
			t.Fatal(err)
		}
		svc.clearing.Wait()
		if !listed(svc.Library(), gone) || !isMarked(files, gone) {
			t.Errorf("added again while it was cleared, %s is not in the library with its folder marked", gone)
		}
	})
}

func TestAVideoLetGoWhileTheAppQuitsIsClearedAtOnce(t *testing.T) {
	// Once quitting waits for the deletes under way, a video let go starts
	// none beside them, and is cleared before the library is read.
	svc, eps := memoryLibrary(t, "youtube.mp4")
	withJobs(svc)
	svc.stopAll()
	files := svc.store.files
	ep := eps[0]
	emptiedOutside(t, files, ep)
	if listed(svc.Library(), ep) {
		t.Fatalf("the folder written back kept %s in the library", ep)
	}
	if there, _ := afero.DirExists(files, engine.WorkDir(ep)); there {
		t.Errorf("what was written back into %s is still there once the library was read", engine.WorkDir(ep))
	}
}

func TestAVideoDeletedWithItsFolderLeavesTheLibrary(t *testing.T) {
	// Tim deleted two videos from Documents with their folders, and they
	// stayed with a red lamp, File not found. The folder they were in is
	// still there, so they were deleted, not taken away on a drive.
	svc, eps := memoryLibrary(t, "PXL_1.mp4", "PXL_2.mp4", "start.mp4")
	withJobs(svc)
	files := svc.store.files
	both, videoOnly := eps[0], eps[1]
	for _, p := range []string{both, engine.WorkDir(both), videoOnly} {
		if err := files.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
	}
	lib := svc.Library()
	if listed(lib, both) {
		t.Errorf("%s, deleted with its folder, is still in the library", both)
	}
	// A video moved away whose work is still beside where it was can be
	// moved back, so it stays and says File not found.
	if !listed(lib, videoOnly) || !listed(lib, eps[2]) {
		t.Errorf("the library is %v, want %s and %s still in it", lib, videoOnly, eps[2])
	}
}

func TestTheAppNeverOpensOnAVideoDeletedOutsideIt(t *testing.T) {
	// Tim deleted a video with its folder while it was open, the build
	// before #218 wrote the chosen clip back, and after the update the app
	// opened on it, asking the Go side about a video it had just let go.
	svc, eps := memoryLibrary(t, "PXL_1.mp4", "start.mp4")
	withJobs(svc)
	files := svc.store.files
	gone, stays := eps[0], eps[1]
	if err := writeChosen(files, stays, chosen{Opened: 1}); err != nil {
		t.Fatal(err)
	}
	emptiedOutside(t, files, gone)
	if err := files.Remove(gone); err != nil {
		t.Fatal(err)
	}
	// The app starts: it looks at the disk before the window is
	// answered, the look lookFirst takes, here without the watch, which
	// would hear the real disk under a library in memory.
	svc.reconcile(nil)
	t.Cleanup(svc.clearing.Wait)
	if opened := svc.Opened(10); slices.Contains(opened, gone) || !slices.Contains(opened, stays) {
		t.Errorf("the app opens on %v, want %s and not %s", opened, stays, gone)
	}
}

// markUnreadable is a disk on which the mark of a work folder cannot be
// looked at, while everything else reads as usual: a network share or an
// external drive waking from sleep that fails one look.
type markUnreadable struct {
	afero.Fs
	err error
}

func (f markUnreadable) Stat(name string) (os.FileInfo, error) {
	if filepath.Base(name) == addedFile {
		return nil, &os.PathError{Op: "stat", Path: name, Err: f.err}
	}
	return f.Fs.Stat(name)
}

func TestAMarkThatCannotBeLookedAtKeepsTheVideoAndItsWork(t *testing.T) {
	// One failed look at the mark of a video's folder took the video out
	// of the library and deleted its transcript, as if the folder had
	// been deleted in Finder. Only a mark that is not there means that.
	for _, c := range []struct {
		name string
		err  error
	}{
		{"an input or output error", syscall.EIO},
		{"no permission", syscall.EACCES},
		{"a drive that went away for a moment", syscall.ENXIO},
	} {
		t.Run(c.name, func(t *testing.T) {
			svc, eps := memoryLibrary(t, "youtube.mp4")
			withJobs(svc)
			ep := eps[0]
			files := svc.store.files
			transcript := filepath.Join(engine.WorkDir(ep), "logs", "transcript.json")
			if err := afero.WriteFile(files, transcript, []byte("{}"), 0o644); err != nil {
				t.Fatal(err)
			}
			svc.store.files = markUnreadable{files, c.err}

			lib := svc.Library()
			svc.clearing.Wait()
			if !listed(lib, ep) {
				t.Errorf("with its mark not to be looked at, %s left the library", ep)
			}
			if there, _ := afero.Exists(files, transcript); !there {
				t.Errorf("with its mark not to be looked at, the transcript of %s was deleted", ep)
			}

			// Out of the library, a folder whose mark cannot be looked at
			// may be the folder of the same video added again, so it is
			// not deleted either.
			svc.store.episodes = nil
			if cleared, err := svc.store.clearLetGo(ep); cleared || err == nil {
				t.Errorf("clearing the folder of %s with its mark not to be looked at said %v, %v", ep, cleared, err)
			}
			if there, _ := afero.Exists(files, transcript); !there {
				t.Errorf("clearing the folder of %s with its mark not to be looked at deleted its transcript", ep)
			}
		})
	}
}

// The first look at the library runs beside the making of the app's
// window, which waited behind it for 1.6 s on the first start of every
// new build, issue #888. A call from the window that names a video waits
// for the look, so a video deleted outside the app while it was closed is
// gone by the time the call answers, and is never read or written first.
// The job list and the library wait for it too.
func TestTheWindowsCallsWaitForTheFirstLook(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, eps := memoryLibrary(t, "PXL_1.mp4", "start.mp4")
		withJobs(svc)
		defer svc.jobs.shutDown()
		svc.store.looked = make(chan struct{})
		gone, stays := eps[0], eps[1]
		for _, p := range []string{gone, engine.WorkDir(gone)} {
			if err := svc.store.files.RemoveAll(p); err != nil {
				t.Fatal(err)
			}
		}
		known := make(chan [2]bool, 1)
		go func() { known <- [2]bool{svc.store.Known(gone), svc.store.Known(stays)} }()
		listed := make(chan int, 1)
		go func() { listed <- len(svc.Library()) }()
		jobs := make(chan []Job, 1)
		go func() { jobs <- svc.Jobs() }()
		synctest.Wait()
		if len(known) > 0 || len(listed) > 0 || len(jobs) > 0 {
			t.Fatal("the window was answered before the first look at the library")
		}

		svc.lookFirst()
		if got := <-known; got[0] || !got[1] {
			t.Errorf("after the first look, the video deleted outside is known %v and the one that stays %v", got[0], got[1])
		}
		if n := <-listed; n != 1 {
			t.Errorf("the library lists %d videos after the first look, want the 1 that stays", n)
		}
		<-jobs
	})
}

// gatedWatcher is a watcher that adds no folder until gate is closed, the
// way macOS opens every file of a folder it watches before it answers.
type gatedWatcher struct {
	*heldWatcher
	gate chan struct{}
}

func (w gatedWatcher) Add(name string) error {
	<-w.gate
	return w.heldWatcher.Add(name)
}

// On the first start of a new build, macOS took 1.7 s on the median to
// let the watch open the files in the folders of the videos, and the
// library, the job list and the video the app opens on waited for it,
// issue #990. They wait for the look at the videos, and the watch is set
// after they are answered. The window's calls are made the moment the
// first look has answered, before it sets the watch: there the library's
// own look reached the watch first, set it itself and waited for it, one
// run in 300, issue #1011.
func TestTheWindowIsAnsweredWhileTheWatchIsBeingSet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, eps := memoryLibrary(t, "PXL_1.mp4", "start.mp4")
		withJobs(svc)
		defer svc.jobs.shutDown()
		svc.store.looked = make(chan struct{})
		gate := make(chan struct{})
		svc.watch = watchingWith(svc.reconcile, "", [2]watcher{
			gatedWatcher{newHeldWatcher(), gate}, gatedWatcher{newHeldWatcher(), gate},
		}, nil)
		defer svc.watch.stop()
		known := make(chan bool, 1)
		listed := make(chan int, 1)
		jobs := make(chan []Job, 1)
		// Whether the window waited, once all it asked is answered or
		// waits for good.
		waited := make(chan bool, 1)
		svc.firstAnswered = func() {
			go func() { known <- svc.store.Known(eps[0]) }()
			go func() { listed <- len(svc.Library()) }()
			go func() { jobs <- svc.Jobs() }()
			synctest.Wait()
			waited <- len(known) == 0 || len(listed) == 0 || len(jobs) == 0
		}
		over := make(chan struct{})
		go func() {
			svc.lookFirst()
			close(over)
		}()
		if <-waited {
			close(gate)
			<-over
			t.Fatal("the window waited for the watch on the folders of the videos")
		}
		if !<-known {
			t.Errorf("%s is not known while the watch is being set", eps[0])
		}
		if n := <-listed; n != 2 {
			t.Errorf("the library lists %d videos while the watch is being set, want 2", n)
		}
		<-jobs
		close(gate)
		<-over
		for _, ep := range eps {
			if !slices.Contains(svc.watch.watchList(), engine.WorkDir(ep)) {
				t.Errorf("the work folder of %s is not watched once the first look is over", ep)
			}
		}
	})
}

// A first look that stops after it claimed the watch answers the window
// before it sets the watch, the way one that does not stop does: the
// window waited for the watch when the look stopped while it read the
// jobs back.
func TestAFirstLookThatStopsAnswersBeforeTheWatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, eps := memoryLibrary(t, "start.mp4")
		// With no queue, reading the jobs back stops the look, the way
		// anything wrong in it would.
		svc.store.looked = make(chan struct{})
		gate := make(chan struct{})
		svc.watch = watchingWith(svc.reconcile, "", [2]watcher{
			gatedWatcher{newHeldWatcher(), gate}, gatedWatcher{newHeldWatcher(), gate},
		}, nil)
		defer svc.watch.stop()
		over := make(chan struct{})
		go func() {
			svc.lookFirst()
			close(over)
		}()
		known := make(chan bool, 1)
		go func() { known <- svc.store.Known(eps[0]) }()
		synctest.Wait()
		if len(known) == 0 {
			close(gate)
			<-over
			t.Fatal("a first look that stopped held the window until the watch was set")
		}
		if !<-known {
			t.Errorf("%s is not known after a first look that stopped", eps[0])
		}
		close(gate)
		<-over
		if !slices.Contains(svc.watch.watchList(), engine.WorkDir(eps[0])) {
			t.Errorf("a first look that stopped did not set the watch")
		}
	})
}

// A first look that goes wrong holds no call for good: the window is
// answered with what the library holds.
func TestAFirstLookThatGoesWrongHoldsNoCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc, eps := memoryLibrary(t, "start.mp4")
		withJobs(svc)
		defer svc.jobs.shutDown()
		svc.store.looked = make(chan struct{})
		svc.setupNews = func(SetupState) { panic("a setup nobody could send") }
		known := make(chan bool, 1)
		go func() { known <- svc.store.Known(eps[0]) }()
		synctest.Wait()

		svc.lookFirst()
		if !<-known {
			t.Error("the video in the library is not known after a first look that went wrong")
		}
		// The library answers again after it, and so does every look,
		// which takes the lock the look held.
		if !svc.reconciling.TryLock() {
			t.Fatal("a first look that went wrong left the library locked, so it never answers again")
		}
		svc.reconciling.Unlock()
		svc.setupNews = nil
		if got := len(svc.Library()); got != len(eps) {
			t.Errorf("the library after a first look that went wrong has %d videos, want %d", got, len(eps))
		}
	})
}
