package main

// The path tests: what a person does with the app, from adding a video to
// a finished short, told through the driver in driver_test.go. They were
// written against the app as it was before jobs became one thing each, see
// docs/JOBS.md, and passed on it. They stayed as they were while the way
// work is run underneath changed. What Cancel leaves behind changed later,
// on purpose: a search called off says so, the way one cut off does.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"framefairy/engine"
)

// The episodes of these tests are five minutes long, which the stand-in
// speech model hears in about a second: long enough to close the app
// while it hears.
const minutes5 = "300"

func TestPathAVideoAddedGetsItsFirstClips(t *testing.T) {
	d := open(t)
	ep := d.add("ep", minutes5)
	d.idle(ep)
	if _, done := d.heard(ep); !done {
		t.Error("the episode was not heard to the end of its first window")
	}
	if n := len(d.clips(ep)); n == 0 {
		t.Fatal("no clips in the list")
	}
	if o := d.outcome(ep); o != (outcome{}) {
		t.Errorf("a search that found its clips says %+v", o)
	}
}

// Tim moved a video's file away in Finder and opened the video again. Its
// picture said the file was gone, and a toast said it a second time,
// because the clip list asked for the file it no longer had. Issue #311.
//
// On the real disk: the file is moved the way Finder moves it, and ffprobe
// is what would have failed on it.
func TestPathAVideoMovedAwayKeepsItsClips(t *testing.T) {
	d := open(t)
	ep := d.add("ep", minutes5)
	d.idle(ep)
	before := d.clips(ep)
	if len(before) == 0 {
		t.Fatal("no clips in the list")
	}
	if err := os.Rename(ep, ep+".away"); err != nil {
		t.Fatal(err)
	}
	after, err := d.svc.Clips(context.Background(), ep)
	if err != nil {
		t.Fatalf("the clips of a video whose file is gone: %v", err)
	}
	if len(after) != len(before) {
		t.Errorf("%d clips before the file was moved away, %d after", len(before), len(after))
	}
	for i := range min(len(before), len(after)) {
		if !slices.Equal(after[i].CropLefts, before[i].CropLefts) {
			t.Errorf("clip %s: crops %v before, %v after", before[i].Key, before[i].CropLefts, after[i].CropLefts)
		}
	}
}

func TestPathClosedWhileHearing(t *testing.T) {
	d := open(t)
	in, let := d.speech.holdAfter(1)
	ep := d.add("ep", minutes5)
	<-in
	j, ok := d.svc.jobs.find(ep, "search")
	if !ok {
		t.Fatalf("no search hears the video: %+v", d.svc.jobs.list())
	}
	d.closeWhileIn(j, let)
	heardBefore, _ := d.heard(ep)
	given := d.speech.seconds()

	d.reopen()
	o := d.outcome(ep)
	if !o.interrupted {
		t.Fatalf("after the app was closed while it heard: %+v", o)
	}
	d.carryOn(ep)
	d.idle(ep)
	if n := len(d.clips(ep)); n == 0 {
		t.Fatal("Continue found no clips")
	}
	if o := d.outcome(ep); o != (outcome{}) {
		t.Errorf("after Continue: %+v", o)
	}
	// Carried on from what was heard, not from the start. A chunk at the
	// edge may be heard again, and nothing more.
	again := d.speech.seconds() - given
	t.Logf("heard %.0f s before the app closed, %.0f s after", heardBefore, again)
	if heardBefore <= 0 {
		t.Error("nothing heard was kept when the app closed")
	}
	if again > 300-heardBefore+30 {
		t.Errorf("%.0f s were heard before the app closed, and %.0f s after", heardBefore, again)
	}
}

// Search pressed and the app closed at once, before the search had begun:
// it was cancelled and said nothing after the restart, where it should say
// Interrupted with Continue. The walk searching.mjs found it in CI. A few
// times over, because how far a search gets before the closing reaches it
// is a matter of timing.
func TestPathClosedTheMomentASearchIsAsked(t *testing.T) {
	d := open(t)
	ep := d.add("ep", minutes5)
	d.idle(ep)
	for i := range 5 {
		from := float64(20 * (i + 1))
		d.svc.search(ep, engine.PlanRequest{From: from, To: from + 60, Count: 1, Min: 5}, "", 0)
		d.close()
		d.reopen()
		o := d.outcome(ep)
		if !o.interrupted || o.window != (window{from, from + 60}) {
			t.Fatalf("try %d: after the app was closed the moment a search was asked: %+v", i+1, o)
		}
	}
}

func TestPathClosedWhileFinding(t *testing.T) {
	d := open(t)
	d.model.hangs(true)
	asked := d.model.asking()
	ep := d.add("ep", minutes5)
	<-asked
	d.close()

	d.reopen()
	if o := d.outcome(ep); !o.interrupted {
		t.Fatalf("after the app was closed while the model was asked: %+v", o)
	}
	given := d.speech.seconds()
	d.model.hangs(false)
	d.carryOn(ep)
	d.idle(ep)
	if n := len(d.clips(ep)); n == 0 {
		t.Fatal("Continue found no clips")
	}
	if d.speech.seconds() != given {
		t.Error("the episode was heard again")
	}
}

func TestPathCancelWhileHearing(t *testing.T) {
	d := open(t)
	in, let := d.speech.holdAfter(1)
	ep := d.add("ep", minutes5)
	<-in
	d.cancel(ep)
	let()
	d.idle(ep)
	// Called off, it says so where its clips would be, with Continue, the
	// way a search cut off by the app closing does. It used to say
	// nothing, and Tim found the column bare after Cancel.
	if o := d.outcome(ep); !o.stopped {
		t.Errorf("a search called off says %+v", o)
	}
	if n := len(d.clips(ep)); n != 0 {
		t.Errorf("%d clips from a search called off while it heard", n)
	}
	// What was heard is kept, and Search goes on from there.
	heardBefore, _ := d.heard(ep)
	given := d.speech.seconds()
	d.search(ep, firstWindow)
	d.idle(ep)
	if n := len(d.clips(ep)); n == 0 {
		t.Fatal("New after Cancel found no clips")
	}
	again := d.speech.seconds() - given
	t.Logf("heard %.0f s before Cancel, %.0f s after", heardBefore, again)
	if heardBefore <= 0 {
		t.Error("nothing heard was kept on Cancel")
	}
	if again > 300-heardBefore+30 {
		t.Errorf("%.0f s were heard before Cancel, and %.0f s after", heardBefore, again)
	}
}

// Removed and added again, a video says how its work ended only as far as
// its work folder still holds it. Kept, the search called off says Stopped
// again. Deleted, nothing of it is left, and it is transcribed again from
// its start by itself. Tim removed a video, added the same file again, and its menu
// offered to carry on a transcription the video he added never had, his
// report of 24 October on #458.
//
// On the real disk: ffmpeg reads the episode the search hears.
func TestPathAVideoRemovedAndAddedAgainSaysOnlyWhatItsFolderHolds(t *testing.T) {
	d := open(t)
	in, let := d.speech.holdAfter(1)
	ep := d.add("ep", minutes5)
	<-in
	d.cancel(ep)
	let()
	d.idle(ep)
	if o := d.outcome(ep); !o.stopped {
		t.Fatalf("a search called off says %+v", o)
	}
	stopped, _ := d.svc.jobs.find(ep, engine.JobSearch)
	ended := func(when string) {
		t.Helper()
		for _, j := range d.svc.jobs.list() {
			if j.Episode == ep && j.unfinished() {
				t.Errorf("%s, %s %s still says it ended %s", when, j.ID, j.Kind, j.State)
			}
		}
	}
	again := func() {
		t.Helper()
		if added, err := d.svc.addEpisodes([]string{ep}); err != nil || len(added) != 1 {
			t.Fatalf("adding it again: %v", err)
		}
	}

	if err := d.svc.RemoveEpisode(ep, false); err != nil {
		t.Fatal(err)
	}
	ended("removed with its folder kept")
	for _, j := range d.svc.jobs.list() {
		if j.ID == stopped.ID && j.State != JobSettled {
			t.Errorf("removed, the search that stopped is %s, not settled", j.State)
		}
	}
	again()
	if o := d.outcome(ep); !o.stopped {
		t.Errorf("added again with its folder, its search says %+v", o)
	}

	if err := d.svc.RemoveEpisode(ep, true); err != nil {
		t.Fatal(err)
	}
	ended("removed with its folder")
	again()
	d.idle(ep)
	ended("added again without its folder")
	if n := len(d.clips(ep)); n != 0 {
		t.Errorf("added again without its folder, it has %d clips nobody searched for", n)
	}
	if _, done := d.heard(ep); !done {
		t.Error("added again without its folder, it is not transcribed to its end")
	}
}

func TestPathCancelWhileFinding(t *testing.T) {
	d := open(t)
	d.model.hangs(true)
	asked := d.model.asking()
	ep := d.add("ep", minutes5)
	<-asked
	d.cancel(ep)
	d.idle(ep)
	if o := d.outcome(ep); !o.stopped {
		t.Errorf("a search called off says %+v", o)
	}
	// And after the app is opened again, too.
	d.close()
	d.reopen()
	if o := d.outcome(ep); !o.stopped {
		t.Errorf("a search called off says %+v after a restart", o)
	}
	d.model.hangs(false)
	d.carryOn(ep)
	d.idle(ep)
	if n := len(d.clips(ep)); n == 0 {
		t.Error("Continue after Cancel found no clips")
	}
	if _, done := d.heard(ep); !done {
		t.Error("the transcript was not kept")
	}
}

// The steps of the walk that broke in plan row 2.222: the model holds its
// answers, a video is added, Cancel, Continue, the model answers, and a
// second video is added. While a search finds no search hears, see
// lanes.go, so the second video waits to be transcribed until the search
// Continue started has its answer. The model answers it once it answers
// again, and the second video then gets its first clips by itself.
//
// On the real disk: ffmpeg and the episode's decoder read the videos.
func TestPathAVideoAddedOnceTheModelAnswersGetsItsClips(t *testing.T) {
	d := open(t)
	d.model.hangs(true)
	asked := d.model.asking()
	first := d.add("first", "72")
	<-asked
	d.stop(first, "")
	d.idle(first)
	asked = d.model.asking()
	d.carryOn(first)
	<-asked
	d.model.hangs(false)
	second := d.add("second", "72")
	d.idle(second)
	d.idle(first)
	for _, ep := range []string{first, second} {
		if n := len(d.clips(ep)); n == 0 {
			t.Errorf("%s has no clips", filepath.Base(ep))
		}
	}
}

// Cancel pressed the moment after Search, and reaching the Go side before
// the search that Search asked for: the search is called off as it arrives, never
// takes a turn, and says Stopped with Continue, after a restart too. Plan
// row 2.131.
//
// On the real disk: the search works beside a video ffmpeg made and reads.
func TestPathCancelBeforeTheSearchIsAsked(t *testing.T) {
	d := open(t)
	ep := d.add("ep", minutes5)
	d.idle(ep)
	before := len(d.clips(ep))
	d.stop(ep, "press-1")
	d.press(ep, window{60, 240}, "press-1")
	d.idle(ep)
	if o := d.outcome(ep); !o.stopped || o.window != (window{60, 240}) {
		t.Fatalf("a search Cancel reached the Go side ahead of says %+v", o)
	}
	rec := engine.ReadSearch(disk, ep)
	if rec == nil || rec.Step != engine.StepStopped {
		t.Fatalf("its record is %+v", rec)
	}
	for _, step := range rec.Steps {
		if step.Step != engine.StepWaiting && step.Step != engine.StepStopped {
			t.Errorf("a search called off before it was asked for went on to %s", step.Step)
		}
	}
	if n := len(d.clips(ep)); n != before {
		t.Errorf("%d clips before, %d after a search that never started", before, n)
	}
	d.close()
	d.reopen()
	if o := d.outcome(ep); !o.stopped {
		t.Errorf("after a restart it says %+v", o)
	}
	// A Cancel is about the press it came after and no other: the next
	// Search runs.
	d.press(ep, window{60, 240}, "press-2")
	d.idle(ep)
	if j, _ := d.svc.jobs.find(ep, engine.JobSearch); j.State != JobDone {
		t.Errorf("New after it ended %s %s", j.State, j.Error)
	}
}

func TestPathFailureWhileHearing(t *testing.T) {
	d := open(t)
	d.speech.breaks(errBroken)
	ep := d.add("ep", minutes5)
	d.idle(ep)
	o := d.outcome(ep)
	if !strings.Contains(o.failed, errBroken.Error()) {
		t.Errorf("a search whose speech model failed says %+v", o)
	}
	// Continue once the model is there again.
	d.speech.breaks(nil)
	d.carryOn(ep)
	d.idle(ep)
	if n := len(d.clips(ep)); n == 0 {
		t.Fatal("Continue found no clips")
	}
	if o := d.outcome(ep); o != (outcome{}) {
		t.Errorf("after Continue: %+v", o)
	}
}

func TestPathFailureWhileFinding(t *testing.T) {
	d := open(t)
	d.model.fails(true)
	ep := d.add("ep", minutes5)
	d.idle(ep)
	if o := d.outcome(ep); o.failed == "" {
		t.Errorf("a search whose model failed says %+v", o)
	}
	d.model.fails(false)
	d.carryOn(ep)
	d.idle(ep)
	if n := len(d.clips(ep)); n == 0 {
		t.Fatal("Continue found no clips")
	}
}

// On the real disk: ffmpeg renders the short.
func TestPathRenderedToTheEnd(t *testing.T) {
	d := open(t)
	ep := d.add("ep", minutes5)
	d.idle(ep)
	clips := d.clips(ep)
	if len(clips) == 0 {
		t.Fatal("no clips to render")
	}
	d.render(ep, clips[0].Plan)
	d.idle(ep)
	if reason := d.failedRender(ep); reason != "" {
		t.Fatalf("the render failed: %s", reason)
	}
	if len(d.shorts()) == 0 {
		t.Fatal("no short was rendered")
	}
	// The short went to the folder the settings name for shorts, and the
	// clip knows it is there: Render says Render again, and Show in folder
	// shows it, which only a file of the library may be. A file beside it
	// is not one.
	short := d.clips(ep)[0].Short
	if !slices.Contains(d.shorts(), short) {
		t.Fatalf("the clip says its short is at %q, the shorts are %v", short, d.shorts())
	}
	if !d.svc.store.Known(short) {
		t.Errorf("the short at %s is refused as no file of the library", short)
	}
	beside := filepath.Join(filepath.Dir(short), "beside.mp4")
	if err := os.WriteFile(beside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if d.svc.store.Known(beside) {
		t.Errorf("%s, which no clip rendered, is taken for a file of the library", beside)
	}
}

func TestPathARenderThatFailsSaysWhy(t *testing.T) {
	d := open(t)
	ep := d.add("ep", minutes5)
	d.idle(ep)
	clips := d.clips(ep)
	if len(clips) == 0 {
		t.Fatal("no clips to render")
	}
	// The environment is the one way left to name another ffmpeg.
	t.Setenv("FRAMEFAIRY_FFMPEG", "/nowhere/ffmpeg")
	d.render(ep, clips[0].Plan)
	d.idle(ep)
	if d.failedRender(ep) == "" {
		t.Error("a render with no ffmpeg says nothing")
	}
}

// Two episodes added at once, and a render of the first while the second
// is still searched, all under the race detector.
func TestPathTwoEpisodesAndARender(t *testing.T) {
	d := open(t)
	// The files are made first, because a goroutine cannot end the test
	// when making one fails, see testing.T.FailNow. Adding them is what
	// is done at once.
	a, b := d.episode("a", minutes5), d.episode("b", minutes5)
	var wg sync.WaitGroup
	for _, path := range []string{a, b} {
		// Search is pressed on each the moment it is in.
		if abs, err := filepath.Abs(path); err == nil {
			d.searching.Store(abs, true)
		}
		wg.Go(func() {
			if added, err := d.svc.addEpisodes([]string{path}); err != nil || len(added) != 1 {
				t.Errorf("adding %s: %v", path, err)
			}
		})
	}
	wg.Wait()
	if t.Failed() {
		t.FailNow()
	}
	d.idle(a)
	clips := d.clips(a)
	if len(clips) == 0 {
		t.Fatal("no clips in the first episode")
	}
	d.render(a, clips[0].Plan)
	d.idle(a)
	d.idle(b)
	if len(d.clips(b)) == 0 {
		t.Error("no clips in the second episode")
	}
	if reason := d.failedRender(a); reason != "" || len(d.shorts()) == 0 {
		t.Errorf("the render: %q, %d shorts", reason, len(d.shorts()))
	}
	// Both episodes' clips are named alike, so the first one's short is
	// where the second one's would go, and it is still not the second's.
	for _, c := range d.clips(b) {
		if c.Short != "" || c.Rendered {
			t.Errorf("%s of the second episode, never rendered, says it is, at %s", c.ID, c.Short)
		}
	}
}

// Search on a window further on, in the part not heard yet, hears on from
// where the transcript ends, and never from the start of the episode. Tim
// saw a search of the half hour after the one heard start transcribing
// from the beginning, with almost six minutes left for a window that takes
// less than one.
func TestPathNewOnALaterWindowHearsOnlyWhatIsNew(t *testing.T) {
	d := open(t)
	// What the hearing reports, from a queue that tells it, set before any
	// work runs.
	var mu sync.Mutex
	var reports []float64
	listening := false
	d.svc.jobs = newQueue(d.svc.store, func(u JobUpdate) {
		mu.Lock()
		defer mu.Unlock()
		if listening && u.Job.Step == "hearing" && u.Job.Progress != nil && u.Job.Progress.Covered > 0 {
			reports = append(reports, u.Job.Progress.Covered, u.Job.Progress.Fraction)
		}
	}, func(string) {})
	t.Cleanup(func() { d.svc.jobs.shutDown() })
	path := d.episode("ep", minutes5)
	if _, err := d.svc.store.AddEpisodes([]string{path}); err != nil {
		t.Fatal(err)
	}
	d.search(path, window{0, 100})
	d.idle(path)
	heard, _ := d.heard(path)
	if heard < 99 || heard > 101 {
		t.Fatalf("the first window of 100 s was heard to %.0f s", heard)
	}
	given := d.speech.seconds()
	mu.Lock()
	listening = true
	mu.Unlock()
	d.search(path, window{150, 250})
	d.idle(path)
	again := d.speech.seconds() - given
	if again > 150+30 {
		t.Errorf("a window from 150 to 250, with 100 heard, heard %.0f s", again)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(reports) == 0 {
		t.Fatal("the hearing never said how far it was")
	}
	if first := reports[0]; first < 100 {
		t.Errorf("the hearing said it had got to %.0f s, where the transcript was at 100", first)
	}
	// How far it has come, and with it the time left, is measured to the
	// end of the window, 250, and not to the end of the episode, 300: at
	// the end of the window it is all the way, where to the end of the
	// episode it was three quarters of it.
	for i := 0; i+1 < len(reports); i += 2 {
		covered, share := reports[i], reports[i+1]
		if covered >= 245 && share < 0.95 {
			t.Errorf("at %.0f s of a window to 250 it said it was %.2f of the way", covered, share)
		}
	}
	t.Logf("heard %.0f s again, reports (covered, share): %v", again, reports)
}

// A video added gets as many clips as its first window suggests, not the
// target typed for a window of another length. The same length keeps it.
//
// On the real disk: the search works beside a video ffmpeg made and reads.
func TestPathATargetStaysWithItsWindow(t *testing.T) {
	d := open(t)
	if err := d.svc.setSearch("", 3, 1800, 20, 30); err != nil {
		t.Fatal(err)
	}
	asked := func(ep string) int {
		d.idle(ep)
		timings := engine.ReadTimings(disk, ep)
		if len(timings) != 1 {
			t.Fatalf("%d searches of %s", len(timings), ep)
		}
		return timings[0].Count
	}
	if n, want := asked(d.add("other", minutes5)), engine.SuggestedCount(300, 20, 30); n != want || n == 3 {
		t.Errorf("five minutes asked for %d, want the %d they suggest", n, want)
	}
	if err := d.svc.setSearch("", 3, 300, 20, 30); err != nil {
		t.Fatal(err)
	}
	if n := asked(d.add("same", minutes5)); n != 3 {
		t.Errorf("five minutes asked for %d, with 3 typed for five minutes", n)
	}
}

// A video has one window. Search pressed on a video just added is on it,
// the window the workspace draws, a search cancelled on it says
// Continue, moved off it the search is set aside and the job says so,
// Undo brings it back, and a search that found its clips moves the window
// on. The first search once placed a window of its own, two seconds off
// the workspace's, so Cancel said Search where it should have said
// Continue, Tim's report of 24 October on #458.
//
// On the real disk: ffprobe reads how long the video is, which places
// its window, and the speech model hears it.
func TestPathAVideoHasOneWindow(t *testing.T) {
	// Not side by side: open sets HOME for the whole process.
	d := open(t)
	in, let := d.speech.holdAfter(1)
	// A check that fails before Cancel lets the piece go too.
	t.Cleanup(let)
	ep := d.add("ep", "1200")
	<-in
	j, ok := d.svc.jobs.find(ep, "search")
	if !ok {
		t.Fatal("Search pressed on the video just added did not search it")
	}
	w := keptWindow(d.svc, ep)
	if w == nil || *w != (KeptWindow{From: 0, To: 600, Length: 600}) {
		t.Fatalf("the video's window is %+v, want the first ten minutes", w)
	}
	if j.From != w.From || j.To != w.To {
		t.Errorf("the search is of %v to %v, the video's window %v to %v", j.From, j.To, w.From, w.To)
	}
	d.cancel(ep)
	let()
	d.idle(ep)
	if o := d.outcome(ep); !o.stopped {
		t.Fatalf("cancelled, the search says %+v", o)
	}
	aside := func() bool {
		j, _ := d.svc.jobs.find(ep, "search")
		return j.Aside
	}
	if aside() {
		t.Error("the search was set aside on its own window")
	}
	if err := d.svc.chooseWindow(ep, 600, 1200, 600, true); err != nil {
		t.Fatal(err)
	}
	if !aside() {
		t.Error("the window moved off the stopped search did not set it aside")
	}
	if _, err := d.svc.Undo(ep); err != nil {
		t.Fatal(err)
	}
	if aside() {
		t.Error("Undo put the window back on the stopped search, and it stayed set aside")
	}
	d.carryOn(ep)
	d.idle(ep)
	if o := d.outcome(ep); o != (outcome{}) {
		t.Fatalf("carried on, the search says %+v", o)
	}
	if w := keptWindow(d.svc, ep); w == nil || *w != (KeptWindow{From: 600, To: 1200, Length: 600}) {
		t.Errorf("after the search found its clips the window is %+v, want the next ten minutes", w)
	}
}

// A video added is transcribed to its end by itself, and Search pressed
// meanwhile goes first, issue #447: the transcription stops, the search
// transcribes its own window, finds its clips, and the transcription then
// carries on to the end. The whole video's transcription and the work on
// its clips go one at a time, the user's report of 26 October, 12.27, so
// Transcribe video is refused while the search runs.
func TestPathASearchGoesFirstAndTheTranscriptionCarriesOn(t *testing.T) {
	// Not side by side: open sets HOME for the whole process.
	d := open(t)
	in, let := d.speech.hold()
	t.Cleanup(let)
	ep := d.episode("ep", "1200")
	if added, err := d.svc.addEpisodes([]string{ep}); err != nil || len(added) != 1 {
		t.Fatalf("adding %s: %v", ep, err)
	}
	<-in
	whole, ok := d.svc.jobs.find(ep, engine.JobTranscribe)
	if !ok || whole.Hears() != engine.HearsWhole {
		t.Fatalf("the video added is not transcribed by itself: %+v", d.svc.Jobs())
	}
	d.search(ep, window{600, 1200})
	if refused := d.svc.transcribeWhole(ep); refused.State != JobFailed || refused.Error != errClipsFirst {
		t.Errorf("Transcribe video asked for while the search runs is %s: %q", refused.State, refused.Error)
	}
	let()
	d.idle(ep)
	if o := d.outcome(ep); o.stopped || o.interrupted || o.failed != "" {
		t.Errorf("the search that went first says %+v", o)
	}
	search, _ := d.svc.jobs.find(ep, engine.JobSearch)
	var carried *Job
	for _, j := range d.svc.Jobs() {
		if j.Episode == ep && j.Hears() == engine.HearsWhole && j.ID != whole.ID && j.Error != errClipsFirst {
			carried = &j
		}
	}
	switch {
	case carried == nil:
		t.Errorf("the transcription was not carried on once the search was done: %+v", d.svc.Jobs())
	case carried.State != JobDone || carried.Seq < search.Seq:
		t.Errorf("the transcription carried on is %s with news %d, the search's last %d", carried.State, carried.Seq, search.Seq)
	}
	if _, done := d.heard(ep); !done {
		t.Error("the video is not transcribed to its end")
	}
}

// A video whose transcription the app closing cut off is transcribed on
// to its end once the app opens again, so a quit or a Relaunch leaves no
// video transcribed in part. Found by the second review of #995.
func TestPathAVideoCutOffAsItIsTranscribedCarriesOnOnceTheAppOpens(t *testing.T) {
	// Not side by side: open sets HOME for the whole process.
	d := open(t)
	in, let := d.speech.hold()
	t.Cleanup(let)
	ep := d.episode("ep", "1200")
	if added, err := d.svc.addEpisodes([]string{ep}); err != nil || len(added) != 1 {
		t.Fatalf("adding %s: %v", ep, err)
	}
	<-in
	whole, ok := d.svc.jobs.find(ep, engine.JobTranscribe)
	if !ok || whole.Hears() != engine.HearsWhole {
		t.Fatalf("the video added is not transcribed by itself: %+v", d.svc.Jobs())
	}
	d.closeWhileIn(whole, let)
	if _, done := d.heard(ep); done {
		t.Fatal("the video was transcribed to its end before the app closed")
	}
	d.reopen()
	d.idle(ep)
	if _, done := d.heard(ep); !done {
		t.Errorf("the video is not transcribed to its end once the app opened again: %+v", d.svc.Jobs())
	}
}

// A search that stopped the transcription and was cut off by the app
// closing has the transcription carried on once the app opens again,
// and not held back as one a person stopped.
func TestPathASearchCutOffLeavesTheTranscriptionToCarryOn(t *testing.T) {
	// Not side by side: open sets HOME for the whole process.
	d := open(t)
	in, let := d.speech.hold()
	t.Cleanup(let)
	ep := d.episode("ep", "1200")
	if added, err := d.svc.addEpisodes([]string{ep}); err != nil || len(added) != 1 {
		t.Fatalf("adding %s: %v", ep, err)
	}
	<-in
	d.search(ep, window{600, 1200})
	search, ok := d.svc.jobs.find(ep, engine.JobSearch)
	if !ok {
		t.Fatalf("no search: %+v", d.svc.Jobs())
	}
	d.closeWhileIn(search, let)
	d.reopen()
	d.idle(ep)
	if _, done := d.heard(ep); !done {
		t.Errorf("the video is not transcribed to its end once the app opened again: %+v", d.svc.Jobs())
	}
}

// Search pressed on a window transcribed already stops the transcription
// and finds its clips at once, issue #447: it transcribes nothing, so it
// is done while the transcription it stopped is still inside the piece
// it was in.
func TestPathASearchOfAWindowTranscribedFindsAtOnce(t *testing.T) {
	// Not side by side: open sets HOME for the whole process.
	d := open(t)
	d.speech.savesEach.Store(true)
	in, let := d.speech.holdAfter(4)
	t.Cleanup(let)
	ep := d.episode("ep", "1200")
	if added, err := d.svc.addEpisodes([]string{ep}); err != nil || len(added) != 1 {
		t.Fatalf("adding %s: %v", ep, err)
	}
	<-in
	covered, _ := d.heard(ep)
	if covered < 30 {
		t.Fatalf("four pieces transcribed cover %.1f s, too little to search", covered)
	}
	given := d.speech.seconds()
	d.search(ep, window{0, covered})
	d.svc.jobs.until(func(jobs []*Job) bool {
		return slices.ContainsFunc(jobs, func(j *Job) bool { return j.Episode == ep && j.Kind == engine.JobSearch && !j.going() })
	}, nil)
	if o := d.outcome(ep); o.stopped || o.interrupted || o.failed != "" {
		t.Errorf("the search of a window transcribed already says %+v", o)
	}
	if got := d.speech.seconds(); got != given {
		t.Errorf("the search of a window transcribed already gave the speech model %.1f s more", got-given)
	}
	let()
	d.idle(ep)
	if _, done := d.heard(ep); !done {
		t.Error("the video is not transcribed to its end once the search was done")
	}
}
