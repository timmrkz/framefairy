package main

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/fsnotify/fsnotify"
	"github.com/rs/zerolog"
	"github.com/spf13/afero"

	"framefairy/engine"
)

// watching keeps a watch on the folders the files of the videos in the
// library are in, and on the models folder and the one over it, and hands
// every path that changed in them to heard, which is reconcile, whoever
// changed it: the person in Finder, the command line, a sync service, or
// the app itself. The system says what
// changed through fsnotify: kqueue on macOS, inotify on Linux,
// ReadDirectoryChangesW on Windows.
//
// Like every method here it does nothing on a nil watching, which is what
// a test that builds the service by hand has, and what a program has
// whose system would not watch.
//
// A folder is watched by one of two watchers, by how deep it is, so no
// watcher watches a folder and the folder it is in. On macOS a watcher
// that watches a folder watches what is in it too, and when a folder is
// made in it, it sets its own watch on the new one in the same moment the
// app adds it, and the one set last wins. Its own hears nothing written
// in the folder, so a speech model's tokens.txt, or a model in a models
// folder put back from a backup, went unheard, issue #722. Two watchers
// keep the app's watch on a folder the only one in its watcher. The races
// are fsnotify's own issue 783, still open, and once it is fixed one
// watcher is enough again.
//
// A folder a watcher watches already is never added to it again. On
// macOS fsnotify adds it again with the descriptor it opened for the
// folder, and when the folder was deleted in the same moment, fsnotify
// had closed that descriptor and closed it a second time, which closes
// whatever file the app had opened under the same number since: the
// folder a test was removing, in the one that failed, issue #722. A
// folder deleted is let go by its watcher by itself, which then says so
// of the folder, and that change brings the follow that watches the
// folder put back, see reconcile.
//
// The models folders have a pair of watchers of their own, and a new
// pair each time one of them is made again, see renewModels.
type watching struct {
	byDepth [2]watcher
	heard   func(changed []string)
	// models is the folder the models are kept in, watched with the
	// folder over it, so a model deleted or added outside the app shows
	// at once. Empty for none.
	models string
	// modelsBy is the pair that watches the models folders, by depth
	// like byDepth, handed on by modelsRun, and pair makes a new one.
	// retired is every pair the models had before, still open and quiet,
	// and renew says the next follow starts a new one. Nil when there is
	// no models folder to watch, and then byDepth watches them.
	modelsBy  [2]watcher
	modelsRun *pairRun
	pair      func() ([2]watcher, bool)
	retired   []*pairRun
	renew     atomic.Bool
	// mu keeps follow to one at a time, and away from stop, and watched
	// is what the last one counted, so the count is said only when it
	// changed. stopped says the watchers are closed, so nothing asks them
	// anything after. refused is the folders a watcher would not take,
	// so each is said once and not at every follow, which on Tim's Mac
	// said the same folder 139 times.
	mu      sync.Mutex
	watched int
	stopped bool
	refused map[string]bool
	// runs is the goroutines that hand on what a pair heard, one a pair.
	runs sync.WaitGroup
	// queue keeps following and next. A follow asked while another sets
	// the watch does not wait for it: the one under way takes its ask
	// next, the newest one only, see follow.
	queue     sync.Mutex
	following bool
	next      *followAsk
}

// followAsk is what a follow is asked to watch: the videos of the library
// as they were when it was asked, and where their files are read.
type followAsk struct {
	files    afero.Fs
	videos   []string
	shortsOf func(video string) []string
	// waiting is closed once a follow of this ask, or of a newer one,
	// is done, for the callers that wait for it, see followWaiting.
	waiting []chan struct{}
}

// over tells whoever waits for the ask that it was followed.
func (a *followAsk) over() {
	for _, w := range a.waiting {
		close(w)
	}
}

// watcher is what the watch asks of one of the system's watches on
// folders: fsnotify's, see systemWatcher, and in a test one it holds, so
// what the app asks of the system is seen and the system is not run.
type watcher interface {
	Add(name string) error
	Remove(name string) error
	WatchList() []string
	Close() error
	events() <-chan fsnotify.Event
	errors() <-chan error
}

// systemWatcher is fsnotify's watcher: kqueue on macOS, inotify on Linux,
// ReadDirectoryChangesW on Windows.
type systemWatcher struct{ *fsnotify.Watcher }

func (w systemWatcher) events() <-chan fsnotify.Event { return w.Events }
func (w systemWatcher) errors() <-chan error          { return w.Errors }

// newWatching starts a watch that hands what changed to heard, with the
// models folder models, or none when it is empty. It watches nothing
// until follow names the videos.
func newWatching(heard func(changed []string), models string) *watching {
	byDepth, ok := systemPair()
	if !ok {
		return nil
	}
	return watchingWith(heard, models, byDepth, systemPair)
}

// systemPair is two of the system's watchers, one for each depth, or
// false when the system would not watch.
func systemPair() ([2]watcher, bool) {
	var pair [2]watcher
	for i := range pair {
		w, err := fsnotify.NewWatcher()
		if err != nil {
			theLog.line(zerolog.WarnLevel, "files").Err(err).
				Msg("the disk cannot be watched, so a change made outside the app shows once the app comes back to the front")
			for _, made := range pair[:i] {
				_ = made.Close()
			}
			return pair, false
		}
		pair[i] = systemWatcher{w}
	}
	return pair, true
}

// watchingWith starts a watch with these two watchers, one for each
// depth, see watcherOf, and the models folders watched by a pair that
// pair makes, when there are models and a pair.
func watchingWith(heard func(changed []string), models string, byDepth [2]watcher, pair func() ([2]watcher, bool)) *watching {
	ws := &watching{byDepth: byDepth, heard: heard, models: models, pair: pair, refused: map[string]bool{}}
	ws.start(byDepth)
	if models != "" && pair != nil {
		if p, ok := pair(); ok {
			ws.modelsBy = p
			ws.modelsRun = ws.start(p)
		}
	}
	return ws
}

// pairRun is a pair of watchers whose changes are handed on, and quiet
// says they are no longer: the pair was retired, see renewModels.
type pairRun struct {
	pair  [2]watcher
	quiet atomic.Bool
}

// start hands on what the pair hears, until it is closed.
func (ws *watching) start(pair [2]watcher) *pairRun {
	r := &pairRun{pair: pair}
	ws.runs.Add(1)
	go ws.run(r)
	return r
}

// watcherOf is the watcher that watches path: the one of its depth, so a
// folder and the folder it is in are never watched by the same one, in
// the pair of the models for a models folder.
func (ws *watching) watcherOf(path string) watcher {
	pair := ws.byDepth
	if ws.modelsRun != nil && slices.Contains(ws.modelFolders(), path) {
		pair = ws.modelsBy
	}
	return pair[strings.Count(filepath.Clean(path), string(filepath.Separator))%2]
}

// watchList is everything watched, by both watchers and by the pair of
// the models, and not by a pair retired.
func (ws *watching) watchList() []string {
	list := append(ws.byDepth[0].WatchList(), ws.byDepth[1].WatchList()...)
	if ws.modelsRun != nil {
		list = append(append(list, ws.modelsBy[0].WatchList()...), ws.modelsBy[1].WatchList()...)
	}
	return list
}

// watchedOf is what is watched for a video: the folder it is in, which
// holds the video and its work folder, the work folder, its logs, which
// hold the transcript, the plans and the loudness, and its shorts, which
// the plans say, see engine.Episode.Shorts. A folder that is not there
// yet is watched once it is, since its making is a change in the folder
// above it. A short that is not there is not watched, and a short
// rendered again is watched again once its plan is written.
func watchedOf(video string, shorts []string) []string {
	work := engine.WorkDir(video)
	return append([]string{filepath.Dir(video), work, filepath.Join(work, "logs")}, shorts...)
}

// follow watches the folders of these videos that are there, and no
// other, with the shorts shortsOf says each video has. It is called
// after every look at the library, and after a plan is written, which
// may name a short just rendered, so the
// watch follows what was added, removed, deleted, made again and
// rendered, the way the library itself does.
//
// A follow asked while another is under way returns at once, and the one
// under way follows again with what it was asked. On macOS the system
// opens every file in a folder it watches, and the first start of a new
// build paid about 6 ms a file for it, 1.7 s on the median: the window's
// calls waited behind the watch, issue #990. The first look at the
// library claims the watch before the window is answered and sets it
// after, see lookFirst, so the library's own look, which follows too,
// hands its ask on and answers without waiting for it.
func (ws *watching) follow(files afero.Fs, videos []string, shortsOf func(video string) []string) {
	if ws == nil {
		return
	}
	ws.take(&followAsk{files: files, videos: videos, shortsOf: shortsOf})
}

// followWaiting is follow for a caller that must know the watch is set
// when it returns: it waits for a follow under way to take its ask. A
// models folder just made is read only once it is watched.
func (ws *watching) followWaiting(files afero.Fs, videos []string, shortsOf func(video string) []string) {
	if ws == nil {
		return
	}
	followed := make(chan struct{})
	ws.take(&followAsk{files: files, videos: videos, shortsOf: shortsOf, waiting: []chan struct{}{followed}})
	<-followed
}

// take follows ask now, or hands it to the follow under way, which
// takes the newest ask next.
func (ws *watching) take(ask *followAsk) {
	if ws.claim(ask) {
		ws.followFrom(ask)
	}
}

// claim makes the caller the one that follows, and says so, or hands
// ask to the follow under way, which takes the newest ask next, and says
// it did. A caller that claimed follows with followFrom, and until it
// does, every follow asked meanwhile is handed to it and returns at
// once. The first look at the library claims the watch before the
// window is answered, so a call of the window that looks at the library
// never sets the watch itself while the first look is still on its way
// to it, see lookFirst.
func (ws *watching) claim(ask *followAsk) bool {
	if ws == nil {
		return false
	}
	ws.queue.Lock()
	defer ws.queue.Unlock()
	if ws.following {
		if ws.next != nil {
			ask.waiting = append(ask.waiting, ws.next.waiting...)
		}
		ws.next = ask
		return false
	}
	ws.following = true
	return true
}

// followFrom follows ask, which claim gave the caller, and then every
// ask handed on meanwhile, the newest one only.
func (ws *watching) followFrom(ask *followAsk) {
	if ws == nil {
		return
	}
	defer func() {
		// An ask still in hand is one a panic ended: the next follow
		// runs instead of handing its ask to nobody, and nobody waits
		// for it for good.
		if ask != nil {
			ws.queue.Lock()
			if ws.next != nil {
				ws.next.over()
			}
			ws.following, ws.next = false, nil
			ws.queue.Unlock()
			ask.over()
		}
	}()
	for ask != nil {
		ws.followNow(ask.files, ask.videos, ask.shortsOf)
		ask.over()
		ws.queue.Lock()
		ask, ws.next = ws.next, nil
		ws.following = ask != nil
		ws.queue.Unlock()
	}
}

// followModels is followWaiting for a change to the models folders,
// with the paths that changed: once the models folder itself was made
// again, its watch starts over on a new pair, see renewModels.
func (ws *watching) followModels(changed []string, files afero.Fs, videos []string, shortsOf func(video string) []string) {
	if ws == nil {
		return
	}
	if slices.Contains(changed, ws.models) {
		ws.renew.Store(true)
	}
	ws.followWaiting(files, videos, shortsOf)
}

// renewModels starts the watch of the models folders over on a new pair
// of watchers, when the models folder is there. A pair that watched a
// folder deleted lets go of it and of its files a moment after, and on
// macOS it keeps each file by its name. A folder put back whole in that
// moment, the way a backup puts it back, was added to a pair still busy
// with the old one, and a model deleted from it later went unheard: its
// test hung on CI's Mac, issue #1023. Most likely the app's add and the
// pair's own letting go closed one descriptor twice, as in #722. A new
// pair has nothing of the old folder and nothing in hand. The folders
// of the videos keep their pair, and the same race when a video's
// folder is put back in that moment.
//
// The old pair is asked nothing more, since asking it about a folder it
// is letting go is that race, and it is closed when the watch stops.
// What it still hears is not handed on, or each pair retired would make
// another. Only the models folder made again, by a download or a
// backup, starts a new pair, a few times at most while the app is open.
func (ws *watching) renewModels(files afero.Fs) {
	if !ws.renew.Swap(false) || ws.modelsRun == nil {
		return
	}
	if _, err := files.Stat(ws.models); err != nil {
		return
	}
	fresh, ok := ws.pair()
	if !ok {
		return
	}
	ws.modelsRun.quiet.Store(true)
	ws.retired = append(ws.retired, ws.modelsRun)
	ws.modelsBy = fresh
	ws.modelsRun = ws.start(fresh)
}

// followNow is follow, under way.
func (ws *watching) followNow(files afero.Fs, videos []string, shortsOf func(video string) []string) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	if ws.stopped {
		return
	}
	ws.renewModels(files)
	want := map[string]bool{}
	for _, dir := range ws.modelFolders() {
		want[dir] = true
	}
	for _, v := range videos {
		for _, dir := range watchedOf(v, shortsOf(v)) {
			want[dir] = true
		}
	}
	// A folder that is gone is let go by its watcher by itself, so only
	// one that is still there is taken off, and a watched one is never
	// added again, see watching.
	watched := map[string]bool{}
	for _, dir := range ws.watchList() {
		watched[dir] = true
		if want[dir] {
			continue
		}
		if _, err := files.Stat(dir); err == nil {
			_ = ws.watcherOf(dir).Remove(dir)
		}
	}
	for dir := range want {
		if watched[dir] {
			continue
		}
		if _, err := files.Stat(dir); err != nil {
			continue
		}
		err := ws.watcherOf(dir).Add(dir)
		if err == nil {
			delete(ws.refused, dir)
			continue
		}
		if !ws.refused[dir] {
			theLog.line(zerolog.WarnLevel, "files").Str("folder", dir).Err(err).
				Msg("a folder of a video cannot be watched, so a change in it shows once the app comes back to the front")
		}
		ws.refused[dir] = true
	}
	for dir := range ws.refused {
		if !want[dir] {
			delete(ws.refused, dir)
		}
	}
	// How much is watched, and how many files are in the folders,
	// which on macOS each take a file descriptor of their own, and each
	// folder two, one in each watcher: what the decision record asked
	// to be measured on a real library.
	now := ws.watchList()
	if len(now) == ws.watched {
		return
	}
	ws.watched = len(now)
	folders, entries, models := 0, 0, 0
	for _, dir := range now {
		if slices.Contains(ws.modelFolders(), dir) {
			models++
			continue
		}
		if list, err := afero.ReadDir(files, dir); err == nil {
			folders++
			entries += len(list)
		}
	}
	theLog.line(zerolog.InfoLevel, "files").Int("videos", len(videos)).Int("folders", folders).
		Int("shorts", len(now)-folders-models).Int("files", entries).Int("models", models).
		Msg("the folders of the videos are watched for changes")
}

// run hands what the pair of r changed to heard until it is closed,
// and only takes it in once r is quiet, so the pair's watchers never
// wait on the app. A change heard while the last was handed on waits,
// and all that waits is handed on together, so the three steps of one
// file written in place, or a folder of many files deleted, are looked
// at once.
func (ws *watching) run(r *pairRun) {
	defer ws.runs.Done()
	a, b := r.pair[0], r.pair[1]
	aEvents, bEvents, aErrors, bErrors := a.events(), b.events(), a.errors(), b.errors()
	for {
		var changed []string
		var ev fsnotify.Event
		var err error
		ok := true
		select {
		case ev, ok = <-aEvents:
		case ev, ok = <-bEvents:
		case err, ok = <-aErrors:
		case err, ok = <-bErrors:
		}
		if !ok {
			return
		}
		if err != nil {
			// The system's queue of changes ran over, most often, so
			// which changed is not known: every video is looked at.
			if r.quiet.Load() {
				continue
			}
			theLog.line(zerolog.WarnLevel, "files").Err(err).Msg("the watch on the disk missed a change, so every video is looked at")
			ws.heard(nil)
			continue
		}
		changed = ws.heardOf(changed, ev)
		for more := true; more; {
			select {
			case ev, ok := <-aEvents:
				more = ok
				if ok {
					changed = ws.heardOf(changed, ev)
				}
			case ev, ok := <-bEvents:
				more = ok
				if ok {
					changed = ws.heardOf(changed, ev)
				}
			default:
				more = false
			}
		}
		if len(changed) > 0 && !r.quiet.Load() {
			ws.heard(changed)
		}
	}
}

// heardOf adds the path of an event to changed, once. A change of a
// file's permissions alone is left out: Spotlight and backups touch them
// all the time, and nothing the app has depends on them. So is what the
// app's own download writes, see downloading.
func (ws *watching) heardOf(changed []string, ev fsnotify.Event) []string {
	if ev.Op == fsnotify.Chmod || slices.Contains(changed, ev.Name) || ws.downloading(ev.Name) {
		return changed
	}
	return append(changed, ev.Name)
}

// downloading says whether path is where a download of the app writes a
// model before it is one, its part file or the folder it unpacks into,
// which it writes for minutes. Only the rename into place makes a model,
// and that is heard under the model's own name. Any other write in the
// models folder is heard, since a model copied there by hand, with Finder
// or cp, is made empty and becomes a model as it is written, see
// Installed in the engine.
func (ws *watching) downloading(path string) bool {
	if ws == nil || ws.models == "" || filepath.Dir(path) != ws.models {
		return false
	}
	return strings.HasSuffix(path, ".part") || strings.HasSuffix(path, ".unpacking")
}

// modelFolders is what is watched for the models: the models folder, the
// folder over it, which holds it, and the folder of each speech model,
// since a speech model is a folder whose tokens.txt says it is there, and
// one copied in by hand is written into after the folder is made.
func (ws *watching) modelFolders() []string {
	if ws == nil || ws.models == "" {
		return nil
	}
	dirs := []string{filepath.Dir(ws.models), ws.models}
	for _, m := range engine.SpeechModels() {
		dirs = append(dirs, filepath.Join(ws.models, m.Name))
	}
	return dirs
}

// modelsIn says whether a change at one of the paths can change which
// models are here, and whether one of the folders modelFolders names was
// made or deleted, which the watch then follows.
func (ws *watching) modelsIn(changed []string) (models, folder bool) {
	if ws == nil || ws.models == "" {
		return false, false
	}
	folders := ws.modelFolders()[1:]
	for _, p := range changed {
		if slices.Contains(folders, p) {
			models, folder = true, true
		} else if strings.HasPrefix(p, ws.models+string(filepath.Separator)) {
			models = true
		}
	}
	return models, folder
}

// stop ends the watch and returns once nothing more is handed on. It
// waits for a follow under way, and no follow asks the watchers anything
// after: a watcher asked to add a folder while it closes closed the
// folder's descriptor twice on macOS, see watching.
func (ws *watching) stop() {
	if ws == nil {
		return
	}
	ws.mu.Lock()
	ws.stopped = true
	pairs := [][2]watcher{ws.byDepth, ws.modelsBy}
	for _, r := range ws.retired {
		pairs = append(pairs, r.pair)
	}
	for _, pair := range pairs {
		for _, w := range pair {
			if w != nil {
				_ = w.Close()
			}
		}
	}
	ws.mu.Unlock()
	ws.runs.Wait()
}
