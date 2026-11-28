package main

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/fsnotify/fsnotify"
	"github.com/spf13/afero"

	"framefairy/engine"
)

// heldWatcher stands in for one of the system's watchers. It keeps the
// folders it was asked to watch and every call it was asked, and what was
// asked of it once it was closed, which the system's own may answer by
// closing a descriptor it already closed.
type heldWatcher struct {
	mu        sync.Mutex
	watching  []string
	asked     []string
	afterward []string
	closed    bool
	// refuses is what Add answers for a folder it will not watch.
	refuses map[string]error
	ev      chan fsnotify.Event
	errs    chan error
}

func newHeldWatcher(watching ...string) *heldWatcher {
	return &heldWatcher{watching: watching, ev: make(chan fsnotify.Event), errs: make(chan error)}
}

func (w *heldWatcher) ask(call string) {
	w.asked = append(w.asked, call)
	if w.closed {
		w.afterward = append(w.afterward, call)
	}
}

func (w *heldWatcher) Add(name string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ask("add " + name)
	if err := w.refuses[name]; err != nil {
		return err
	}
	if !slices.Contains(w.watching, name) {
		w.watching = append(w.watching, name)
	}
	return nil
}

func (w *heldWatcher) Remove(name string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ask("remove " + name)
	w.watching = slices.DeleteFunc(w.watching, func(d string) bool { return d == name })
	return nil
}

func (w *heldWatcher) WatchList() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ask("list")
	return slices.Clone(w.watching)
}

func (w *heldWatcher) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.closed {
		w.closed = true
		close(w.ev)
		close(w.errs)
	}
	return nil
}

func (w *heldWatcher) events() <-chan fsnotify.Event { return w.ev }
func (w *heldWatcher) errors() <-chan error          { return w.errs }

// calls is the folders the watcher was asked to add, with verb "add",
// or to take off, with "remove".
func (w *heldWatcher) calls(verb string) []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var dirs []string
	for _, call := range w.asked {
		if dir, ok := strings.CutPrefix(call, verb+" "); ok {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// A folder the watch watches already is never added again, and one that
// is gone is left to its watcher, which lets it go by itself. On macOS
// fsnotify adds a watched folder again with the descriptor it had for it,
// and when the folder was deleted in the same moment it closed that
// descriptor a second time, which closed a file the test had open, issue
// #722. Only a folder not watched and there is added, and only one
// watched, there and no longer wanted is taken off.
func TestTheWatchAddsOnlyWhatItDoesNotWatchAndTakesOffOnlyWhatIsThere(t *testing.T) {
	t.Parallel()
	files := afero.NewMemMapFs()
	video := filepath.Join("/home", "tim", "Movies", "episode.mp4")
	work := engine.WorkDir(video)
	logs := filepath.Join(work, "logs")
	gone := filepath.Join("/home", "tim", "Old", "old.framefairy")
	left := filepath.Join("/home", "tim", "Kept", "kept.framefairy")
	for _, dir := range []string{logs, left} {
		if err := files.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// The video's folder and its work folder are watched, so are a work
	// folder deleted and one of a video no longer in the library.
	held := [2]*heldWatcher{newHeldWatcher(), newHeldWatcher()}
	ws := watchingWith(func([]string) {}, "", [2]watcher{held[0], held[1]}, nil)
	t.Cleanup(ws.stop)
	for _, dir := range []string{filepath.Dir(video), work, gone, left} {
		w := ws.watcherOf(dir).(*heldWatcher)
		w.watching = append(w.watching, dir)
	}

	ws.follow(files, []string{video}, func(string) []string { return nil })

	var adds, removes []string
	for _, w := range held {
		adds = append(adds, w.calls("add")...)
		removes = append(removes, w.calls("remove")...)
	}
	if !slices.Equal(adds, []string{logs}) {
		t.Errorf("added %q, want only the folder not watched yet, %s", adds, logs)
	}
	if !slices.Equal(removes, []string{left}) {
		t.Errorf("took off %q, want only the folder still there and not wanted, %s", removes, left)
	}
}

// Nothing asks a watcher anything once the watch is stopped: a follow
// after the stop does nothing, and one under way when the watch stops
// ends before the watchers close. On macOS a watcher asked to add a
// folder while it closed closed the folder's descriptor twice, which
// closed the folder a test was removing, issue #722. Run from several
// goroutines at once, so the race detector sees them together.
func TestNothingAsksAWatcherAnythingOnceTheWatchIsStopped(t *testing.T) {
	t.Parallel()
	files := afero.NewMemMapFs()
	video := filepath.Join("/home", "tim", "Movies", "episode.mp4")
	if err := files.MkdirAll(filepath.Join(engine.WorkDir(video), "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	shorts := func(string) []string { return nil }
	held := [2]*heldWatcher{newHeldWatcher(), newHeldWatcher()}
	ws := watchingWith(func([]string) {}, "", [2]watcher{held[0], held[1]}, nil)

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { ws.follow(files, []string{video}, shorts) })
	}
	wg.Go(ws.stop)
	wg.Wait()
	ws.follow(files, []string{video}, shorts)

	for i, w := range held {
		if !w.closed {
			t.Errorf("watcher %d is not closed", i)
		}
		if len(w.afterward) > 0 {
			t.Errorf("watcher %d was asked %q after it closed", i, w.afterward)
		}
	}
}

// A follow asked while another sets the watch does not wait for it, and
// what it asked is watched once the one under way is done: the library's
// look answered while the first look's watch was still being set, issue
// #990, and the video added in between is watched all the same.
func TestAFollowAskedWhileAnotherIsUnderWayIsFollowedByIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		files := afero.NewMemMapFs()
		first := filepath.Join("/home", "tim", "Movies", "first.mp4")
		added := filepath.Join("/home", "tim", "Shows", "added.mp4")
		for _, v := range []string{first, added} {
			if err := files.MkdirAll(filepath.Join(engine.WorkDir(v), "logs"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		shorts := func(string) []string { return nil }
		gate := make(chan struct{})
		ws := watchingWith(func([]string) {}, "", [2]watcher{
			gatedWatcher{newHeldWatcher(), gate}, gatedWatcher{newHeldWatcher(), gate},
		}, nil)
		defer ws.stop()
		over := make(chan struct{})
		go func() {
			ws.follow(files, []string{first}, shorts)
			close(over)
		}()
		synctest.Wait()
		asked := make(chan struct{})
		go func() {
			ws.follow(files, []string{first, added}, shorts)
			close(asked)
		}()
		synctest.Wait()
		select {
		case <-asked:
		default:
			close(gate)
			<-over
			t.Fatal("a follow waited for the one under way")
		}

		close(gate)
		<-over
		for _, v := range []string{first, added} {
			if !slices.Contains(ws.watchList(), engine.WorkDir(v)) {
				t.Errorf("the work folder of %s is not watched", v)
			}
		}
	})
}

// A follow asked after the watch was claimed, and before the one that
// claimed it began, is handed to it and returns at once: on the first
// start the library's look reached the watch before the first look did,
// set it itself and waited for it, issue #1011. The order is made here
// on purpose: the claim, then the library's follow, then the first
// look's.
func TestAFollowAskedOfAClaimedWatchIsHandedToTheClaim(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		files := afero.NewMemMapFs()
		first := filepath.Join("/home", "tim", "Movies", "first.mp4")
		added := filepath.Join("/home", "tim", "Shows", "added.mp4")
		for _, v := range []string{first, added} {
			if err := files.MkdirAll(filepath.Join(engine.WorkDir(v), "logs"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		shorts := func(string) []string { return nil }
		gate := make(chan struct{})
		ws := watchingWith(func([]string) {}, "", [2]watcher{
			gatedWatcher{newHeldWatcher(), gate}, gatedWatcher{newHeldWatcher(), gate},
		}, nil)
		defer ws.stop()
		mine := &followAsk{files: files, videos: []string{first}, shortsOf: shorts}
		if !ws.claim(mine) {
			t.Fatal("a watch nobody follows could not be claimed")
		}
		asked := make(chan struct{})
		go func() {
			ws.follow(files, []string{first, added}, shorts)
			close(asked)
		}()
		synctest.Wait()
		select {
		case <-asked:
		default:
			close(gate)
			ws.followFrom(mine)
			t.Fatal("a follow asked of a claimed watch set the watch itself and waited for it")
		}

		close(gate)
		ws.followFrom(mine)
		for _, v := range []string{first, added} {
			if !slices.Contains(ws.watchList(), engine.WorkDir(v)) {
				t.Errorf("the work folder of %s is not watched once the claim followed", v)
			}
		}
	})
}

// A follow that has to know the watch is set waits for the one under way
// to take its ask: a models folder just made is read only once it is
// watched, so a model written into it in between is heard, issue #722,
// also while the first start after an update sets the watch for seconds.
func TestAFollowThatWaitsReturnsOnceItsAskIsWatched(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		files := afero.NewMemMapFs()
		first := filepath.Join("/home", "tim", "Movies", "first.mp4")
		added := filepath.Join("/home", "tim", "Shows", "added.mp4")
		for _, v := range []string{first, added} {
			if err := files.MkdirAll(filepath.Join(engine.WorkDir(v), "logs"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		shorts := func(string) []string { return nil }
		gate := make(chan struct{})
		ws := watchingWith(func([]string) {}, "", [2]watcher{
			gatedWatcher{newHeldWatcher(), gate}, gatedWatcher{newHeldWatcher(), gate},
		}, nil)
		defer ws.stop()
		over := make(chan struct{})
		go func() {
			ws.follow(files, []string{first}, shorts)
			close(over)
		}()
		synctest.Wait()
		watched := make(chan []string, 1)
		go func() {
			ws.followWaiting(files, []string{first, added}, shorts)
			watched <- ws.watchList()
		}()
		synctest.Wait()
		select {
		case list := <-watched:
			close(gate)
			<-over
			t.Fatalf("a follow that waits returned while the one under way still set the watch, with %q watched", list)
		default:
		}

		close(gate)
		<-over
		if list := <-watched; !slices.Contains(list, engine.WorkDir(added)) {
			t.Errorf("a follow that waits returned with %q watched, not the work folder of %s", list, added)
		}
	})
}

// Which paths in and over the models folder are the app's own download
// at work, left unheard, and which can change the models the setup shows.
func TestWhatTheWatchHearsOfTheModels(t *testing.T) {
	t.Parallel()
	over := filepath.Join("/home", "tim", ".framefairy")
	models := filepath.Join(over, "models")
	ws := &watching{models: models}
	speech := filepath.Join(models, engine.SpeechModels()[0].Name)
	for _, c := range []struct {
		path                        string
		downloading, models, folder bool
	}{
		{models, false, true, true},
		{over, false, false, false},
		{filepath.Join(over, "speed.json"), false, false, false},
		{filepath.Join(over, "training"), false, false, false},
		{filepath.Join(models, "gemma.gguf"), false, true, false},
		{filepath.Join(models, "gemma.gguf.part"), true, true, false},
		{filepath.Join(models, "parakeet.unpacking"), true, true, false},
		{filepath.Join(models, "parakeet", "tokens.txt"), false, true, false},
		{filepath.Join(models, "parakeet", "x.part"), false, true, false},
		{filepath.Join(over, "models2", "gemma.gguf"), false, false, false},
		{filepath.Join(over, "models2"), false, false, false},
	} {
		heard, folder := ws.modelsIn([]string{c.path})
		if got := ws.downloading(c.path); got != c.downloading || heard != c.models || folder != c.folder {
			t.Errorf("%s: downloading %v, models %v, folder %v, want %v, %v, %v",
				c.path, got, heard, folder, c.downloading, c.models, c.folder)
		}
	}
	if _, folder := ws.modelsIn([]string{speech}); !folder {
		t.Errorf("the folder of a speech model is not followed: %s", speech)
	}
	var none *watching
	if m, f := none.modelsIn([]string{models}); m || f || none.downloading(models+"/x.part") {
		t.Error("no watch hears the models")
	}
}

// No watcher watches a folder and the folder it is in: on macOS the
// watcher of a folder sets a watch of its own on every folder made in it,
// in the same moment the app adds that folder, and when it came last the
// app heard nothing written in the new folder, issue #722. So every
// folder the app watches, for a video and for the models, is in the other
// watcher from the folder it is in.
func TestAFolderIsNeverWatchedByTheWatcherOfTheFolderItIsIn(t *testing.T) {
	t.Parallel()
	ws := newWatching(func([]string) {}, filepath.Join("/home", "tim", ".framefairy", "models"))
	if ws == nil {
		t.Skip("this system watches nothing")
	}
	t.Cleanup(ws.stop)
	video := filepath.Join("/home", "tim", "Movies", "episode.mp4")
	work := engine.WorkDir(video)
	folders := append(watchedOf(video, []string{filepath.Join(work, "shorts", "clip-1.mp4")}), ws.modelFolders()...)
	if ws.byDepth[0] == ws.byDepth[1] {
		t.Fatal("both depths have the same watcher")
	}
	for _, dir := range folders {
		if ws.watcherOf(dir) == ws.watcherOf(filepath.Dir(dir)) {
			t.Errorf("%s is watched by the watcher of %s, the folder it is in", dir, filepath.Dir(dir))
		}
	}
}

// A folder a watcher will not take is said in the log once, not at every
// look at the library, and said again only after it was watched once
// more. On Tim's Mac a folder macOS keeps to itself was said 139 times.
func TestAFolderThatCannotBeWatchedIsSaidOnce(t *testing.T) {
	_, read := testLog(t) // the log is the program's one, so not parallel
	files := afero.NewMemMapFs()
	video := filepath.Join("/home", "tim", "Movies", "episode.mp4")
	logs := filepath.Join(engine.WorkDir(video), "logs")
	if err := files.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	held := [2]*heldWatcher{newHeldWatcher(), newHeldWatcher()}
	ws := watchingWith(func([]string) {}, "", [2]watcher{held[0], held[1]}, nil)
	t.Cleanup(ws.stop)
	folder := filepath.Dir(video)
	refusing := ws.watcherOf(folder).(*heldWatcher)
	refusing.refuses = map[string]error{folder: errors.New("operation not permitted")}
	said := func() int {
		n := 0
		for _, line := range read() {
			if line["msg"] == "a folder of a video cannot be watched, so a change in it shows once the app comes back to the front" && line["folder"] == folder {
				n++
			}
		}
		return n
	}

	for range 3 {
		ws.follow(files, []string{video}, func(string) []string { return nil })
	}
	if n := said(); n != 1 {
		t.Fatalf("the folder that cannot be watched is said %d times after three looks, want once", n)
	}

	refusing.mu.Lock()
	refusing.refuses = nil
	refusing.mu.Unlock()
	ws.follow(files, []string{video}, func(string) []string { return nil })
	refusing.mu.Lock()
	refusing.refuses = map[string]error{folder: errors.New("operation not permitted")}
	refusing.watching = nil
	refusing.mu.Unlock()
	ws.follow(files, []string{video}, func(string) []string { return nil })
	if n := said(); n != 2 {
		t.Errorf("the folder refused again after it was watched is said %d times in all, want twice", n)
	}
}

// A models folder put back whole is watched by a new pair of watchers,
// and the pair that watched the folder deleted is asked nothing more,
// and what it still hears is not handed on. On macOS a pair lets go of a
// folder deleted only a moment after, and the folder put back in that
// moment was added to a pair still busy with the old one: a model
// deleted from it later went unheard, and its test hung on CI's Mac,
// issue #1023. A folder deleted is left to the pair that watches it, a
// speech model's folder made starts no pair, and the videos keep their
// watch.
func TestAModelsFolderMadeAgainIsWatchedByANewPair(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		files := afero.NewMemMapFs()
		over := filepath.Join("/home", "tim", ".framefairy")
		models := filepath.Join(over, "models")
		speech := filepath.Join(models, engine.SpeechModels()[0].Name)
		video := filepath.Join("/home", "tim", "Movies", "episode.mp4")
		for _, dir := range []string{models, filepath.Join(engine.WorkDir(video), "logs")} {
			if err := files.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		var pairs [][2]*heldWatcher
		pair := func() ([2]watcher, bool) {
			held := [2]*heldWatcher{newHeldWatcher(), newHeldWatcher()}
			pairs = append(pairs, held)
			return [2]watcher{held[0], held[1]}, true
		}
		var heard [][]string
		videos := [2]*heldWatcher{newHeldWatcher(), newHeldWatcher()}
		ws := watchingWith(func(changed []string) { heard = append(heard, changed) }, models, [2]watcher{videos[0], videos[1]}, pair)
		shorts := func(string) []string { return nil }
		ws.follow(files, []string{video}, shorts)
		watching := func(p [2]*heldWatcher) []string {
			return append(p[0].calls("add"), p[1].calls("add")...)
		}
		if got := watching(pairs[0]); !slices.Contains(got, models) || !slices.Contains(got, over) {
			t.Fatalf("the models are watched with %q, not %s and %s", got, models, over)
		}
		videoAdds := len(watching(videos))

		// Deleted: the pair still has the folder, as macOS does for a
		// moment.
		if err := files.RemoveAll(models); err != nil {
			t.Fatal(err)
		}
		ws.followModels([]string{models}, files, []string{video}, shorts)
		if len(pairs) != 1 {
			t.Fatalf("a models folder deleted made %d pairs, want the one there was", len(pairs))
		}

		// Put back whole.
		if err := files.MkdirAll(models, 0o755); err != nil {
			t.Fatal(err)
		}
		asked := [2]int{len(pairs[0][0].asked), len(pairs[0][1].asked)}
		ws.followModels([]string{models}, files, []string{video}, shorts)
		if len(pairs) != 2 {
			t.Fatalf("a models folder put back made %d pairs in all, want a new one", len(pairs))
		}
		if got := watching(pairs[1]); !slices.Contains(got, models) || !slices.Contains(got, over) {
			t.Errorf("the models folder put back is watched with %q by the new pair, not %s and %s", got, models, over)
		}
		if more := watching(videos)[videoAdds:]; len(more) > 0 {
			t.Errorf("the videos were watched again with %q when the models folder was put back", more)
		}

		// The old pair still hears the folder put back, and it is not
		// handed on. The new pair's news is.
		pairs[0][1].ev <- fsnotify.Event{Name: models, Op: fsnotify.Create}
		synctest.Wait()
		if len(heard) > 0 {
			t.Errorf("the pair retired handed on %q", heard)
		}
		pairs[1][1].ev <- fsnotify.Event{Name: models, Op: fsnotify.Create}
		synctest.Wait()
		if len(heard) != 1 {
			t.Errorf("the new pair handed on %q, want the models folder once", heard)
		}

		// A speech model's folder made, as a download makes it, starts
		// no pair.
		if err := files.MkdirAll(speech, 0o755); err != nil {
			t.Fatal(err)
		}
		ws.followModels([]string{speech}, files, []string{video}, shorts)
		if len(pairs) != 2 {
			t.Errorf("a speech model's folder made made %d pairs in all, want 2", len(pairs))
		}
		if got := watching(pairs[1]); !slices.Contains(got, speech) {
			t.Errorf("the speech model's folder is not watched by the new pair: %q", got)
		}
		for i, w := range pairs[0] {
			if more := w.asked[asked[i]:]; len(more) > 0 {
				t.Errorf("the pair of the folder deleted was asked %q after it was put back", more)
			}
		}

		ws.stop()
		for _, p := range append(pairs, videos) {
			for _, w := range p {
				if !w.closed {
					t.Error("a watcher was left open when the watch stopped")
				}
			}
		}
	})
}
