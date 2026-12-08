package main

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/afero"

	"framefairy/engine"
)

// The store is the app's whole memory: the settings and the list of
// episodes, as plain files. It also decides which files the interface is
// allowed to read, so what it says is known matters beyond convenience.

// disk is the real disk, for the tests whose files an outside program or
// the system itself has to see.
var disk = afero.NewOsFs()

// memoryStore is a store with its settings, its library and every
// episode's files in memory, for a test of what the app does with them.
func memoryStore() *store {
	return openStoreIn(afero.NewMemMapFs(), "/home/tim/config/FrameFairy")
}

// memoryLibrary is the app with a library in memory that holds the named
// videos, each a few bytes that are not really a video.
func memoryLibrary(t testing.TB, names ...string) (*FrameFairy, []string) {
	t.Helper()
	st := memoryStore()
	var eps []string
	for _, name := range names {
		ep := filepath.Join("/home/tim/videos", name)
		if err := afero.WriteFile(st.files, ep, []byte("not really a video"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := markAdded(st.files, ep); err != nil {
			t.Fatal(err)
		}
		eps = append(eps, ep)
	}
	st.episodes = slices.Clone(eps)
	return &FrameFairy{store: st}, eps
}

func TestStoreRemembersSettingsAndEpisodes(t *testing.T) {
	home, files := "/home/tim", afero.NewMemMapFs()
	config := filepath.Join(home, "config", "FrameFairy")
	st := openStoreIn(files, config)
	if st.Settings().Target != 0 {
		t.Errorf("a fresh store starts at %+v", st.Settings())
	}

	if err := st.UpdateSettings(func(set *Settings) {
		set.Target = 7
		set.HighlightColour = "#123456"
	}); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(home, "b.mp4")
	second := filepath.Join(home, "a.mp4")
	if _, err := st.AddEpisodes([]string{first, second, first}); err != nil {
		t.Fatal(err)
	}

	// A second store reads the same files back.
	again := openStoreIn(files, config)
	if again.Settings().Target != 7 || again.Settings().HighlightColour != "#123456" {
		t.Errorf("settings came back as %+v", again.Settings())
	}
	episodes := again.Episodes()
	if len(episodes) != 2 || episodes[0] != first || episodes[1] != second {
		t.Errorf("episodes %v, want them in the order added and without the repeat", episodes)
	}
	// What the settings become for the engine.
	// A target typed is the search's to take, for its window, see
	// TestATargetIsForItsWindow. The engine's count follows the window.
	o := again.Settings().options()
	if o.Count != 0 || o.HighlightColour != "#123456" || o.Min != engine.DefaultOptions().Min {
		t.Errorf("options %+v", o)
	}

	if err := again.RemoveEpisode(second); err != nil {
		t.Fatal(err)
	}
	if got := openStoreIn(files, config).Episodes(); len(got) != 1 || got[0] != first {
		t.Errorf("after removing %v", got)
	}
}

func TestKnownOnlyAcceptsFilesOfListedEpisodes(t *testing.T) {
	home := "/home/tim"
	episode := filepath.Join(home, "ep.mp4")
	st := memoryStore()
	if err := afero.WriteFile(st.files, episode, []byte("not really a video"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddEpisodes([]string{episode}); err != nil {
		t.Fatal(err)
	}
	work := engine.WorkDir(episode)
	known := []string{
		episode,
		filepath.Join(work, "logs", "clips.json"),
		filepath.Join(work, "out", "01_a.mp4"),
		filepath.Join(work, "logs", "..", "out", "01_a.mp4"),
	}
	for _, path := range known {
		if !st.Known(path) {
			t.Errorf("%s should be known", path)
		}
	}
	unknown := []string{
		filepath.Join(home, "andere.mp4"),
		filepath.Join(home, "ep.mp4.txt"),
		// A folder whose name only starts like the work folder.
		work + "-fremd/x.mp4",
		filepath.Join(work, "..", "geheim.txt"),
		work,
		home,
		"",
		"relativ.mp4",
	}
	for _, path := range unknown {
		if st.Known(path) {
			t.Errorf("%s should not be served", path)
		}
	}
}

// FuzzKnownStaysInTheLibrary checks the rule the interface relies on from
// the outside: a file is only served when it is an episode in the list or
// sits inside that episode's work folder.
func FuzzKnownStaysInTheLibrary(f *testing.F) {
	f.Add("ep.mp4", "ep.framefairy/out/01.mp4")
	f.Add("ep.mp4", "../../etc/passwd")
	f.Add("ep.mp4", "ep.framefairy-fremd/x")
	f.Add("a b.mp4", "a b.framefairy/logs/clips.json")
	f.Fuzz(func(t *testing.T, name, asked string) {
		if name == "" || strings.ContainsRune(name, 0) || strings.ContainsRune(asked, 0) {
			t.Skip()
		}
		home := "/home/tim"
		episode := filepath.Join(home, name)
		if !filepath.IsLocal(name) {
			t.Skip()
		}
		st := memoryStore()
		if _, err := st.AddEpisodes([]string{episode}); err != nil {
			t.Skip()
		}
		path := filepath.Join(home, asked)
		if !st.Known(path) {
			return
		}
		if filepath.Clean(path) == filepath.Clean(episode) {
			return
		}
		rel, err := filepath.Rel(engine.WorkDir(episode), path)
		if err != nil || rel == "." || rel == ".." ||
			strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			t.Fatalf("%q is served but is not %q nor inside %q",
				path, episode, engine.WorkDir(episode))
		}
	})
}

func TestCancellingAQueuedJobNeverRunsIt(t *testing.T) {
	st := memoryStore()
	updates := make(chan JobUpdate, 100)
	q := newQueue(st, func(u JobUpdate) { updates <- u }, nil)

	release := make(chan struct{})
	running := make(chan struct{}, 1)
	ran := make(chan string, 4)
	first := q.add("a.mp4", "render", "Render", func(ctx context.Context, _ *engine.Project) (string, error) {
		running <- struct{}{}
		<-release
		ran <- "first"
		return "", nil
	})
	// The second job waits in the same lane, so it can still be called off.
	second := q.add("a.mp4", "render", "Render", func(context.Context, *engine.Project) (string, error) {
		ran <- "second"
		return "", nil
	})
	<-running
	q.cancel(second.ID)
	close(release)

	if name := <-ran; name != "first" {
		t.Fatalf("%s ran", name)
	}
	// Once the goroutines of both jobs are done, the second can no longer
	// run, so whatever it ran is in ran by now.
	q.until(func(jobs []*Job) bool { return !slices.ContainsFunc(jobs, func(j *Job) bool { return j.alive }) }, nil)
	select {
	case name := <-ran:
		t.Fatalf("the cancelled job ran as %s", name)
	default:
	}

	states := map[string]string{}
	for _, j := range q.list() {
		states[j.ID] = j.State
	}
	if states[first.ID] != JobDone || states[second.ID] != JobCancelled {
		t.Errorf("states %v", states)
	}
	// The newest job of a kind is the one the interface asks about.
	if job, ok := q.find("a.mp4", "render"); !ok || job.ID != second.ID {
		t.Errorf("find gave %+v", job)
	}
}

func TestAFailedJobKeepsItsReason(t *testing.T) {
	st := memoryStore()
	done := make(chan Job, 20)
	q := newQueue(st, func(u JobUpdate) {
		if u.Job.State == JobFailed || u.Job.State == JobCancelled {
			done <- u.Job
		}
	}, nil)

	q.add("a.mp4", "plan", "Find clips", func(context.Context, *engine.Project) (string, error) {
		return "", errors.New("no model on this machine")
	})
	q.add("b.mp4", "plan", "Find clips", func(context.Context, *engine.Project) (string, error) {
		return "", engine.ErrCancelled
	})
	seen := map[string]Job{}
	for len(seen) < 2 {
		job := <-done
		seen[job.Episode] = job
	}
	if seen["a.mp4"].State != JobFailed || seen["a.mp4"].Error != "no model on this machine" {
		t.Errorf("failed job %+v", seen["a.mp4"])
	}
	if seen["b.mp4"].State != JobCancelled || seen["b.mp4"].Error != "" {
		t.Errorf("cancelled job %+v", seen["b.mp4"])
	}
}

// Two settings changed at once both stay. Each used to read the settings,
// change its own and write the whole of them back, so the one written
// second put the other back to what it had read: the number of clips set
// in the workspace while the captions were being dragged was lost.
func TestTwoSettingsChangedAtOnceBothStay(t *testing.T) {
	for round := range 20 {
		s, eps := memoryLibrary(t, "ep.mp4")
		path := eps[0]
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			for i := range 30 {
				_ = s.setSearch("", i%20+1, 1800, 20, 30)
			}
			_ = s.setSearch("", 7, 1800, 20, 30)
		}()
		go func() {
			defer wg.Done()
			for i := range 30 {
				_ = s.SetCaptionsHeight(path, float64(120+40*(i%10)))
			}
			_ = s.SetCaptionsHeight(path, 600)
		}()
		wg.Wait()
		if set := s.store.Settings(); set.Target != 7 || set.CaptionY != 600 {
			t.Fatalf("round %d: %d clips at %v, both were set last to 7 at 600",
				round, set.Target, set.CaptionY)
		}
	}
}

// A settings file from before the target followed the window has a count,
// which every search took whatever its window. It is read as following the
// window, and a target typed since is kept.
func TestAnOldCountFollowsTheWindow(t *testing.T) {
	files, dir := afero.NewMemMapFs(), "/home/tim/config/FrameFairy"
	if err := afero.WriteFile(files, filepath.Join(dir, "settings.json"), []byte(`{"count": 8, "min": 20, "max": 30}`), 0o600); err != nil {
		t.Fatal(err)
	}
	st := openStoreIn(files, dir)
	if set := st.Settings(); set.Target != 0 || set.options().Count != 0 {
		t.Errorf("an old count became a target: %+v", set)
	}
}

// A target typed is for the window it was typed for. Another window, of
// another episode or drawn anew, follows its own suggestion, and the
// window it was typed for keeps it. Three typed for the six minutes of one
// episode went on asking for three in the half hour of the next.
func TestATargetIsForItsWindow(t *testing.T) {
	s := &FrameFairy{store: memoryStore()}
	if err := s.setSearch("", 3, 360, 20, 30); err != nil {
		t.Fatal(err)
	}
	set := s.store.Settings()
	if set.targetFor(360) != 3 || set.targetFor(360.2) != 3 {
		t.Errorf("the window it was typed for asks for %d", set.targetFor(360))
	}
	if n := set.targetFor(1800); n != 0 {
		t.Errorf("a half hour window asks for the %d typed for six minutes", n)
	}
	// Cleared, every window follows its own.
	if err := s.setSearch("", 0, 360, 20, 30); err != nil {
		t.Fatal(err)
	}
	if n := s.store.Settings().targetFor(360); n != 0 {
		t.Errorf("a cleared target still asks for %d", n)
	}
	// A target from before windows were kept with it is for none.
	if err := s.store.UpdateSettings(func(set *Settings) { set.Target, set.TargetWindow = 5, 0 }); err != nil {
		t.Fatal(err)
	}
	if n := s.store.Settings().targetFor(1800); n != 0 {
		t.Errorf("a target kept without its window asks for %d", n)
	}
}

// A list of videos the app cannot read, from a build that keeps it in
// another shape, once started the app with no videos and no word, and
// the next video added saved over the old list. It is set aside whole,
// never saved over, and said once in a toast, and a build that can read
// it puts its videos back.
func TestAListOfVideosTheAppCannotReadIsSetAsideAndComesBack(t *testing.T) {
	files := afero.NewMemMapFs()
	config := "/home/tim/config/FrameFairy"
	library := filepath.Join(config, "library.json")
	write := func(name, body string) {
		t.Helper()
		if err := afero.WriteFile(files, filepath.Join(config, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		t.Helper()
		b, err := afero.ReadFile(files, filepath.Join(config, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return string(b)
	}
	// The shape a later build might keep the list in.
	later := `[{"path": "/home/tim/videos/one.mp4"}, {"path": "/home/tim/videos/two.mp4"}]`
	write("library.json", later)

	st := openStoreIn(files, config)
	if got := st.Episodes(); len(got) != 0 {
		t.Fatalf("a list that cannot be read opened as %v", got)
	}
	if got := read("library.unreadable.json"); got != later {
		t.Fatalf("the list set aside holds %q, want it as it was", got)
	}
	app := &FrameFairy{store: st}
	var told []Notice
	app.tell = emitterFunc(func(name string, data ...any) bool {
		if name == string(noticeEvent) && len(data) == 1 {
			told = append(told, data[0].(Notice))
		}
		return true
	})
	app.Library()
	app.Library()
	if len(told) != 1 || told[0].Video != "" || !strings.Contains(told[0].Text, "library.unreadable.json") {
		t.Fatalf("the window was told %+v, want one notice about the app that names the list set aside", told)
	}

	// The next video added saves a list of its own, and the old one stays.
	three := "/home/tim/videos/three.mp4"
	if err := afero.WriteFile(files, three, []byte("not really a video"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddEpisodes([]string{three}); err != nil {
		t.Fatal(err)
	}
	if got := read("library.unreadable.json"); got != later {
		t.Fatalf("after an add the list set aside holds %q", got)
	}

	// Opened again by a build that cannot read its own list either, the
	// one set aside first is kept and the second goes beside it.
	write("library.json", "{")
	openStoreIn(files, config)
	if got := read("library.unreadable.json"); got != later {
		t.Fatalf("the first list set aside became %q", got)
	}
	if got := read("library.unreadable-2.json"); got != "{" {
		t.Fatalf("the second list set aside holds %q", got)
	}

	// A build that reads lists of paths puts back every one it can read,
	// before the videos of its own list and without a repeat, and lets
	// go of it. One it cannot read waits.
	write("library.json", `["/home/tim/videos/three.mp4", "/home/tim/videos/one.mp4"]`)
	write("library.unreadable.json", `["/home/tim/videos/one.mp4", "/home/tim/videos/two.mp4"]`)
	write("library.unreadable-3.json", `["/home/tim/videos/four.mp4"]`)
	again := openStoreIn(files, config)
	want := []string{"/home/tim/videos/one.mp4", "/home/tim/videos/two.mp4", "/home/tim/videos/four.mp4", three}
	if got := again.Episodes(); !slices.Equal(got, want) {
		t.Fatalf("the videos came back as %v, want %v", got, want)
	}
	if got := openStoreIn(files, config).Episodes(); !slices.Equal(got, want) {
		t.Fatalf("the list saved with them back opens as %v, want %v", got, want)
	}
	// The one no build can read moves up, so a start looks for one name.
	if got := read("library.unreadable.json"); got != "{" {
		t.Errorf("the list no build can read became %q", got)
	}
	for _, name := range []string{"library.unreadable-2.json", "library.unreadable-3.json"} {
		if _, err := files.Stat(filepath.Join(config, name)); err == nil {
			t.Errorf("%s is still there", name)
		}
	}
	if _, err := files.Stat(library); err != nil {
		t.Fatal(err)
	}
}

// A list of videos that can be neither read nor set aside is held: no
// add saves over it.
func TestAListOfVideosThatCannotBeSetAsideIsNeverSavedOver(t *testing.T) {
	files := afero.NewMemMapFs()
	config := "/home/tim/config/FrameFairy"
	one := "/home/tim/videos/one.mp4"
	for name, body := range map[string]string{filepath.Join(config, "library.json"): "{", one: "not really a video"} {
		if err := afero.WriteFile(files, name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st := openStoreIn(noRenames{files}, config)
	if _, err := st.AddEpisodes([]string{one}); err == nil || !strings.Contains(err.Error(), "set aside") {
		t.Fatalf("an add over a list that could not be read said %v, want why it was not added", err)
	}
	if b, _ := afero.ReadFile(files, filepath.Join(config, "library.json")); string(b) != "{" {
		t.Errorf("the list became %q", b)
	}
	if got := st.Episodes(); len(got) != 0 {
		t.Errorf("the video refused is in the library, %v", got)
	}
	if _, err := files.Stat(engine.WorkDir(one)); err == nil {
		t.Error("the video refused has a work folder")
	}
	if st.note() == "" {
		t.Error("nothing is said about the list held")
	}
}

// Settings the app cannot read in full start as new where they could not
// be read, and the next change saved over them. A copy is kept, which no
// change saves over, and a toast says where.
func TestSettingsTheAppCannotReadAreKept(t *testing.T) {
	files := afero.NewMemMapFs()
	config := "/home/tim/config/FrameFairy"
	broken := `{"target": 7, "highlightColour": "#123456",`
	if err := afero.WriteFile(files, filepath.Join(config, "settings.json"), []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	st := openStoreIn(files, config)
	if err := st.UpdateSettings(func(set *Settings) { set.Target = 3 }); err != nil {
		t.Fatal(err)
	}
	if b, err := afero.ReadFile(files, filepath.Join(config, "settings.unreadable.json")); err != nil || string(b) != broken {
		t.Errorf("the settings kept are %q, %v, want them as they were", b, err)
	}
	if got := openStoreIn(files, config).Settings().Target; got != 3 {
		t.Errorf("the change after them came back as %d", got)
	}
	if note := st.note(); !strings.Contains(note, "settings.unreadable.json") {
		t.Errorf("the toast says %q, want where the settings are kept", note)
	}
}

// noRenames is a disk that moves no file.
type noRenames struct{ afero.Fs }

func (noRenames) Rename(string, string) error { return errors.New("this disk moves no file") }
