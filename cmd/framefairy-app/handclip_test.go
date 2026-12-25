package main

import (
	"context"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"

	"framefairy/engine"
	"framefairy/engine/timed"
)

// madeByHand are the clips of an episode made with I and O.
func (d *desk) madeByHand(path string) []ClipEntry {
	var out []ClipEntry
	for _, c := range d.clips(path) {
		if strings.HasPrefix(c.Key, engine.HandPlanName+"/") {
			out = append(out, c)
		}
	}
	return out
}

// waitFor waits until a job is over, told by the queue the moment it is,
// and hands back how it ended.
func (d *desk) waitFor(id string) Job {
	d.t.Helper()
	var ended Job
	d.svc.jobs.until(func(jobs []*Job) bool {
		i := slices.IndexFunc(jobs, func(j *Job) bool { return j.ID == id && !j.going() })
		if i >= 0 {
			ended = *jobs[i]
		}
		return i >= 0
	}, nil)
	return ended
}

// I and O pressed while a search is still finding make their clips there
// and then: each has its card from the moment it is pressed, at the
// playhead, none waits for the search, and each lands in the clips made by
// hand with an id of its own.
func TestPathClipsMadeByHandWhileASearchFinds(t *testing.T) {
	d := open(t)
	d.model.hangs(true)
	asked := d.model.asking()
	ep := d.add("hand", minutes5)
	<-asked

	var jobs []Job
	for _, press := range []struct {
		at  float64
		out bool
	}{{20, false}, {90, false}, {200, true}} {
		var j Job
		if press.out {
			j = d.out(ep, press.at)
		} else {
			j = d.in(ep, press.at)
		}
		// Its card lies where the clip is guessed to, on from the playhead
		// for I and up to it for O, see ClipRequest.guess.
		if j.State != JobRunning || len(j.Underway) != 1 {
			t.Fatalf("pressed at %v, the job is %+v", press.at, j)
		}
		u := j.Underway[0]
		edge := u.Start
		if press.out {
			edge = u.End
		}
		if edge != press.at || u.End <= u.Start {
			t.Fatalf("pressed at %v, the job is %+v", press.at, j)
		}
		jobs = append(jobs, j)
	}
	var keys []string
	for _, j := range jobs {
		done := d.waitFor(j.ID)
		if done.State != JobDone || len(done.Underway) != 0 {
			t.Fatalf("a clip made by hand ended %+v", done)
		}
		keys = append(keys, done.Result)
	}
	if s, ok := d.svc.jobs.find(ep, engine.JobSearch); !ok || s.State != JobRunning {
		t.Errorf("the search is %+v, still finding", s)
	}
	made := d.madeByHand(ep)
	if len(made) != 3 {
		t.Fatalf("%d clips made by hand", len(made))
	}
	listed := map[string]bool{}
	for _, c := range made {
		listed[c.Key] = true
	}
	for _, key := range keys {
		if !listed[key] {
			t.Errorf("%s is not in the list: %v", key, listed)
		}
	}
	d.cancel(ep)
	d.idle(ep)
	d.model.hangs(false)
}

// The app closed on a clip made by hand while its part of the episode is
// being heard says so where the clip would have been, after it opens
// again, and Continue makes the clip, hearing nothing twice.
//
// On the real disk: ffmpeg and the episode's decoder read the episode.
func TestPathClosedWhileAClipIsHeard(t *testing.T) {
	d := open(t)
	ep := d.episode("late", minutes5)
	if _, err := d.svc.store.AddEpisodes([]string{ep}); err != nil {
		t.Fatal(err)
	}
	in, let := d.speech.hold()
	j := d.in(ep, 250)
	<-in
	d.closeWhileIn(j, let)
	given := d.speech.seconds()

	d.reopen()
	var stopped *Job
	for _, k := range d.svc.jobs.list() {
		if k.Episode == ep && k.Kind == engine.JobClip {
			stopped = &k
		}
	}
	if stopped == nil || stopped.State != JobInterrupted || stopped.At != 250 ||
		len(stopped.Underway) != 1 || stopped.Underway[0].Start != 250 {
		t.Fatalf("after the app closed on %s: %+v", j.ID, stopped)
	}
	again := d.svc.Continue(stopped.ID, "")
	done := d.waitFor(again.ID)
	if done.State != JobDone {
		t.Fatalf("Continue ended %+v", done)
	}
	if made := d.madeByHand(ep); len(made) != 1 || made[0].Start > 250 {
		t.Fatalf("made %+v", made)
	}
	// The clip done, the rest of the video is transcribed by itself, and
	// nothing twice either: what is transcribed is the episode once, the
	// piece the close cut off, and at most the shortest piece where a
	// short gap is transcribed whole, 15 s, see chunkMin in engine/audio.go.
	d.idle(ep)
	if done := d.speech.seconds(); done > 300+given+15 {
		t.Errorf("%.0f s transcribed for a 300 s episode, %.0f s of them before the app closed", done, given)
	}
	if left := engine.ReadJobs(disk, ep); len(left) != 0 {
		t.Errorf("records left: %+v", left)
	}
}

// A clip made with I or O is the clip chosen from the press, before the
// workspace picks its card, and its card is known by the name of the
// clip it becomes, so once it is written the same clip is chosen under
// the same name. So no state of the video between the press and the pick
// has the card gone and nothing chosen, which a busy machine showed when
// the clip was written before the pick came, issue #697.
//
// On the real disk: ffmpeg and the episode's decoder read the episode.
func TestPathAClipMadeByHandIsChosenFromThePress(t *testing.T) {
	d := open(t)
	ep := d.episode("chosen", minutes5)
	if _, err := d.svc.store.AddEpisodes([]string{ep}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	in, let := d.speech.hold()
	j := d.out(ep, 40)
	<-in
	card := engine.HandPlanName + "/h01"
	st, err := d.svc.State(ctx, ep)
	if err != nil {
		t.Fatal(err)
	}
	if st.Chosen != card {
		t.Errorf("while the clip made with O was on its way, %q was chosen, not its card %q", st.Chosen, card)
	}
	// Its sentences are not known, so the playhead stays where O was
	// pressed, issue #1088.
	if st.Made == nil || st.Made.Key != card || st.Made.At != nil {
		t.Errorf("while the clip made with O was on its way, the state said %+v was made, not %q with nowhere to go yet", st.Made, card)
	}
	let()
	done := d.waitFor(j.ID)
	if done.State != JobDone {
		t.Fatalf("made %+v", done)
	}
	st, err = d.svc.State(ctx, ep)
	if err != nil {
		t.Fatal(err)
	}
	if done.Result != card || st.Chosen != card {
		t.Errorf("the card %q was written as %q, and %q was chosen", card, done.Result, st.Chosen)
	}
	// Written before any state said where its pieces start, the playhead
	// still goes to its start, issue #1134, and an edit of the clip after
	// that moves nothing.
	at := slices.IndexFunc(st.Clips, func(c ClipEntry) bool { return c.Key == card })
	if at < 0 {
		t.Fatalf("the clip made is not among %d clips", len(st.Clips))
	}
	clip := st.Clips[at]
	start := clip.Segments[0].Start
	if start >= 40 || st.Made == nil || st.Made.Key != card || st.Made.At == nil || *st.Made.At != start {
		t.Fatalf("once written, the state said %+v was made, not %q with its start at %v", st.Made, card, start)
	}
	trim := engine.Gesture{Kind: "trim", Edge: "start", From: start + 2}
	cut, err := d.svc.Reshape(ctx, ep, clip.Plan, clip.ID, trim, [2]float64{start, start})
	if err != nil || cut.Segments[0].Start <= start {
		t.Fatalf("the start dragged two seconds in ended %v, with the clip %+v", err, cut)
	}
	if st, err = d.svc.State(ctx, ep); err != nil {
		t.Fatal(err)
	}
	if st.Made == nil || st.Made.At == nil || *st.Made.At != start {
		t.Errorf("an edit of the clip made sent the playhead to %+v, away from %v", st.Made, start)
	}
}

// The clip made with I or O is the clip made only while it is chosen. A
// clip chosen after it, by a hand or by the app, ends that, and the clip
// made picked again is a clip like any other, so picking it does not put
// the playhead on it where the playhead is, issue #781.
func TestAClipMadeIsMadeOnlyWhileItIsChosen(t *testing.T) {
	var p picked
	p.keepMade("hand/h01", 1)
	if p.made != "hand/h01" || p.kept.Clip != "hand/h01" {
		t.Fatalf("a clip made with O chose %q and was the clip made %q", p.kept.Clip, p.made)
	}
	p.choseAt("search/c01", 2)
	if p.made != "" {
		t.Errorf("another clip chosen left %q the clip made", p.made)
	}
	p.choseAt("hand/h01", 3)
	if p.made != "" {
		t.Errorf("the clip made picked again was the clip made %q", p.made)
	}
	p.keepMade("hand/h02", 4)
	p.chooseOnly("hand/h02")
	if p.made != "hand/h02" {
		t.Errorf("the clip made chosen again by a removal was no longer the clip made: %q", p.made)
	}
}

// Two clips made with O at the same moment, each call on a goroutine of
// its own the way Wails hands them over, are two cards under two names,
// and each is written under the name its card had. One name twice would
// be two rows under one key in the clip list, #777.
//
// On the real disk: ffmpeg and the episode's decoder read the episode.
func TestTwoClipsMadeAtOnceHaveTwoNames(t *testing.T) {
	d := open(t)
	ep := d.episode("two", minutes5)
	if _, err := d.svc.store.AddEpisodes([]string{ep}); err != nil {
		t.Fatal(err)
	}
	in, let := d.speech.hold()
	made := make([]Job, 2)
	var wg sync.WaitGroup
	for i := range made {
		wg.Go(func() { made[i] = d.out(ep, float64(40+120*i)) })
	}
	wg.Wait()
	<-in
	names := map[string]string{}
	for _, j := range d.svc.Jobs() {
		for _, m := range made {
			if j.ID == m.ID && len(j.Underway) == 1 {
				names[j.ID] = j.Underway[0].Clip
			}
		}
	}
	if len(names) != 2 || names[made[0].ID] == "" || names[made[0].ID] == names[made[1].ID] {
		t.Errorf("two clips made with O at once are on their way as %v", names)
	}
	let()
	for _, m := range made {
		if done := d.waitFor(m.ID); done.State != JobDone || done.Result != names[m.ID] {
			t.Errorf("the card %q was written as %+v", names[m.ID], done)
		}
	}
}

// An edit to a clip made by hand is undone and redone like an edit to any
// clip, and a clip made by hand after it, which goes into the same set,
// is not an edit and does not stand in the way.
func TestPathAClipMadeByHandIsEditedAndUndone(t *testing.T) {
	d := open(t)
	ep := d.episode("undo", minutes5)
	if _, err := d.svc.store.AddEpisodes([]string{ep}); err != nil {
		t.Fatal(err)
	}
	if done := d.waitFor(d.in(ep, 30).ID); done.State != JobDone {
		t.Fatalf("made %+v", done)
	}
	made := d.madeByHand(ep)
	if len(made) != 1 {
		t.Fatalf("%d clips", len(made))
	}
	c := made[0]
	ctx := context.Background()
	if _, err := d.svc.Reshape(ctx, ep, c.Plan, c.ID, engine.Gesture{Kind: "trim", Edge: "start", From: c.Start + 2},
		[2]float64{c.Start + 7, c.Start + 2}); err != nil {
		t.Fatal(err)
	}
	if done := d.waitFor(d.in(ep, 150).ID); done.State != JobDone {
		t.Fatalf("made %+v", done)
	}
	start := func() float64 {
		for _, m := range d.madeByHand(ep) {
			if m.Key == c.Key {
				return m.Start
			}
		}
		t.Fatalf("%s is gone", c.Key)
		return 0
	}
	if math.Abs(start()-(c.Start+2)) > 0.5 {
		t.Fatalf("trimmed to %.2f, from %.2f", start(), c.Start)
	}
	// The edge took the playhead along, so taking the edge back takes the
	// playhead back to where the hand found it.
	done, err := d.svc.Undo(ep)
	if err != nil || !done.Done {
		t.Fatalf("undo %+v %v", done, err)
	}
	if done.Playhead == nil || *done.Playhead != c.Start+7 {
		t.Errorf("undo put the playhead at %v, want %.2f", done.Playhead, c.Start+7)
	}
	if math.Abs(start()-c.Start) > 0.05 {
		t.Errorf("undone to %.2f, want %.2f", start(), c.Start)
	}
	done, err = d.svc.Redo(ep)
	if err != nil || !done.Done {
		t.Fatalf("redo %+v %v", done, err)
	}
	if done.Playhead == nil || *done.Playhead != c.Start+2 {
		t.Errorf("redo put the playhead at %v, want %.2f", done.Playhead, c.Start+2)
	}
	if math.Abs(start()-(c.Start+2)) > 0.5 {
		t.Errorf("redone to %.2f", start())
	}
	if n := len(d.madeByHand(ep)); n != 2 {
		t.Errorf("%d clips made by hand after undo and redo, want both", n)
	}
}

// A clip made by hand keeps a minute heard around it, so an edge dragged
// out finds its words there without waiting, and an edge dragged past
// that has what it brought in heard first, Tim on #745.
func TestPathAClipDraggedLongerIsHeardWhereItNowReaches(t *testing.T) {
	d := open(t)
	// The video is added the way the Add button adds it, and its
	// transcription is stopped by hand inside its first piece, so it
	// transcribes nothing and is not carried on once the clip is made,
	// see FrameFairy.searched. Carried on, it transcribed the video from
	// its start beside the clip and reached the stretch the start is
	// dragged to before the drag now and then, issue #1006.
	in, let := d.speech.hold()
	t.Cleanup(let)
	ep := d.episode("longer", minutes5)
	if added, err := d.svc.addEpisodes([]string{ep}); err != nil || len(added) != 1 {
		t.Fatalf("adding %s: %v", ep, err)
	}
	<-in
	whole, ok := d.svc.jobs.find(ep, engine.JobTranscribe)
	if !ok || whole.Hears() != engine.HearsWhole {
		t.Fatalf("adding the video started no transcription of it: %+v", d.svc.Jobs())
	}
	d.svc.CancelJob(whole.ID)
	let()
	if stopped := d.waitFor(whole.ID); stopped.State != JobStopped {
		t.Fatalf("Stop transcribing ended the transcription as %s", stopped.State)
	}
	if covered, _ := d.heard(ep); covered > 0 {
		t.Fatalf("the transcription stopped inside its first piece transcribed %.1f s", covered)
	}
	ctx := context.Background()
	// heard reads the state the way the window does once work ends, and
	// waits for each part it starts, and says what they heard and whether
	// each was room beside the clip.
	heard := func() (parts []Job) {
		for range 10 {
			if _, err := d.svc.State(ctx, ep); err != nil {
				t.Fatal(err)
			}
			hearing, ok := d.svc.jobs.find(ep, engine.JobTranscribe)
			if !ok || !hearing.going() {
				return parts
			}
			if done := d.waitFor(hearing.ID); done.State != JobDone {
				t.Fatalf("the part ended %+v", done)
			}
			parts = append(parts, hearing)
		}
		t.Fatalf("heard on and on: %+v", parts)
		return nil
	}
	clip := func() ClipEntry {
		made := d.madeByHand(ep)
		if len(made) != 1 {
			t.Fatalf("made %+v", made)
		}
		return made[0]
	}
	// O at 200 s hears back to 154 s, a clip's longest and two
	// sentences' reach, see engine.ClipRequest, and a little past the
	// clip. Then the rest of a minute on both sides of it, at once.
	if done := d.waitFor(d.out(ep, 200).ID); done.State != JobDone {
		t.Fatalf("made %+v", done)
	}
	c := clip()
	around := heard()
	if len(around) != 1 || around[0].Hears() != engine.HearsAround ||
		math.Abs(around[0].From-(c.Start-60)) > 0.5 || math.Abs(around[0].To-(c.End+60)) > 0.5 {
		t.Fatalf("around the clip %.1f to %.1f is heard by %+v", c.Start, c.End, around)
	}
	// Its start dragged back 50 s, into the stretch heard around it: the
	// words are there, and the side under 30 s is heard to a minute again.
	drag := func(from float64) ClipEntry {
		c := clip()
		if _, err := d.svc.Reshape(ctx, ep, c.Plan, c.ID, engine.Gesture{Kind: "trim", Edge: "start", From: from},
			[2]float64{c.Start, from}); err != nil {
			t.Fatal(err)
		}
		return clip()
	}
	if c = drag(c.Start - 50); len(c.Unheard) != 0 {
		t.Fatalf("dragged into the stretch heard, the clip has %v not heard", c.Unheard)
	}
	if view, err := d.svc.Captions(ep, c.Plan, c.ID); err != nil || len(view.Captions) == 0 || view.Captions[0].Start > 3 {
		t.Fatalf("dragged into the stretch heard, the first caption is at %+v, %v", view, err)
	}
	if more := heard(); len(more) != 1 || more[0].Hears() != engine.HearsAround || math.Abs(more[0].To-(c.Start-10)) > 1 {
		t.Fatalf("dragged to %.1f s, the stretch around it is heard again by %+v", c.Start, more)
	}
	// Past that: what it brought in is heard first, as a part of the
	// clip, in the turn of a clip made by hand, and then around it.
	before := d.speech.seconds()
	past := c.Start - 100
	c = drag(past)
	if len(c.Unheard) != 1 || math.Abs(c.Unheard[0][0]-past) > 0.05 {
		t.Fatalf("dragged to %.1f s, past what was heard, not heard is %v", past, c.Unheard)
	}
	more := heard()
	if len(more) == 0 || more[0].Hears() != engine.HearsPart || math.Abs(more[0].From-past) > 0.05 {
		t.Fatalf("dragged past what was heard, the clip's part is heard by %+v", more)
	}
	brought := c.Unheard[0][1] - past
	// The stretch before it ends at the video's start, 30 s, and a piece
	// the speech model is given may run on past a gap by up to 15 s.
	if got := d.speech.seconds() - before; got > brought+30+15 {
		t.Errorf("%.1f s heard for the %.1f s brought in and the stretch before it", got, brought)
	}
	if c = clip(); len(c.Unheard) != 0 {
		t.Errorf("once heard, the clip still has %v not heard", c.Unheard)
	}
	if view, err := d.svc.Captions(ep, c.Plan, c.ID); err != nil || len(view.Captions) == 0 || view.Captions[0].Start > 3 {
		t.Fatalf("dragged past what was heard, the first caption is at %+v, %v", view, err)
	}
}

// What of the clip chosen is heard by itself, and when it waits, issue
// #745. What of the clip is not heard goes first, then the stretch around
// a clip made by hand. A part that failed is not asked for again, or
// every state read would ask for it and fail again, up to several times
// a second. One the app was closed on carries on by itself. The whole
// video being transcribed holds nothing up.
func TestThePartOfTheClipChosenIsHeardUnlessItFailed(t *testing.T) {
	t.Parallel()
	searched := "clips-0-300.json/c1"
	byHand := engine.HandPlanName + "/h01"
	entry := func(key string, start, end float64) ClipEntry {
		return ClipEntry{Key: key, ClipView: engine.ClipView{Start: start, End: end,
			Segments: []engine.SegmentView{{Start: start, End: end}}}}
	}
	transcription := func(part timed.Window, around bool, state string) Job {
		j := Job{State: state, Seq: 1}
		j.JobRecord = engine.TranscribeRecord(part, around)
		return j
	}
	none := timed.Window{}
	inClip, aroundIt := timed.Window{Start: 120, End: 150}, timed.Window{Start: 117, End: 260}
	dragged := [][2]float64{{0, 100}, {150, 300}}
	made := [][2]float64{{154, 200}}
	for _, c := range []struct {
		name         string
		heard        [][2]float64
		chosen       ClipEntry
		jobs         []Job
		part, around timed.Window
	}{
		// A clip dragged back to 120 s past what was heard from 150 s.
		{"nothing runs", dragged, entry(searched, 120, 180), nil, inClip, none},
		{"another clip is chosen", dragged, entry("x", 0, 10), nil, none, none},
		{"the whole video is transcribed", dragged, entry(searched, 120, 180),
			[]Job{transcription(none, false, JobRunning)}, inClip, none},
		{"a part is heard already", dragged, entry(searched, 120, 180),
			[]Job{transcription(timed.Window{Start: 100, End: 110}, false, JobRunning)}, none, none},
		{"the stretch around it is heard", dragged, entry(byHand, 120, 180),
			[]Job{transcription(aroundIt, true, JobRunning)}, inClip, none},
		{"the same part failed", dragged, entry(searched, 120, 180),
			[]Job{transcription(inClip, false, JobFailed)}, none, none},
		{"the same part was stopped by hand", dragged, entry(searched, 120, 180),
			[]Job{transcription(inClip, false, JobStopped)}, none, none},
		{"a smaller part failed", dragged, entry(searched, 120, 180),
			[]Job{transcription(timed.Window{Start: 130, End: 150}, false, JobFailed)}, inClip, none},
		{"the app was closed on the same part", dragged, entry(searched, 120, 180),
			[]Job{transcription(inClip, false, JobInterrupted)}, inClip, none},
		{"the whole video failed", dragged, entry(searched, 120, 180),
			[]Job{transcription(none, false, JobFailed)}, inClip, none},
		// A clip made with O at 200 s, which heard back to 154 s.
		{"a clip found by a search has nothing heard around it", made, entry(searched, 177, 200), nil, none, none},
		{"a clip made by hand has a minute heard around it", made, entry(byHand, 177, 200), nil, none, aroundIt},
		{"heard around it", [][2]float64{{117, 260}}, entry(byHand, 177, 200), nil, none, none},
		{"its own part before what is around it", made, entry(byHand, 120, 200), nil,
			timed.Window{Start: 120, End: 154}, none},
		{"around it waits for its part being heard", made, entry(byHand, 177, 200),
			[]Job{transcription(timed.Window{Start: 140, End: 154}, false, JobRunning)}, none, none},
		{"around it failed", made, entry(byHand, 177, 200),
			[]Job{transcription(aroundIt, true, JobFailed)}, none, none},
	} {
		st := VideoState{Status: engine.EpisodeStatus{Heard: c.heard}, Clips: []ClipEntry{c.chosen},
			Chosen: c.chosen.Key, Jobs: c.jobs}
		if c.name == "another clip is chosen" {
			st.Chosen = "y"
		}
		for _, around := range []bool{false, true} {
			want := c.part
			if around {
				want = c.around
			}
			got, hear := partToHear(st, 300, around)
			if hear != (want != none) || got != want {
				t.Errorf("%s, around %v: hears %v %v, want %v", c.name, around, hear, got, want)
			}
		}
	}
}

// The whole video, the part of a clip and the stretch around it are
// three transcriptions, which run side by side, and asking for any again
// while it runs gives the one that runs, issue #745.
func TestAClipsPartIsHeardBesideTheWholeVideo(t *testing.T) {
	t.Parallel()
	svc, eps := memoryLibrary(t, "ep.mp4")
	svc.jobs = newIdleQueue(svc.store, func(JobUpdate) {}, func(string) {})
	whole := svc.Transcribe(eps[0])
	part := svc.transcribe(eps[0], timed.Window{Start: 120, End: 150}, false, false)
	around := svc.transcribe(eps[0], timed.Window{Start: 60, End: 210}, true, false)
	if whole.ID == part.ID || part.ID == around.ID || whole.Hears() != engine.HearsWhole ||
		part.Hears() != engine.HearsPart || around.Hears() != engine.HearsAround {
		t.Fatalf("the whole video is %+v, the part %+v, around it %+v", whole, part, around)
	}
	if again := svc.transcribe(eps[0], timed.Window{Start: 60, End: 210}, true, false); again.ID != around.ID {
		t.Errorf("around the clip asked for again is %s, not the one that runs, %s", again.ID, around.ID)
	}
	if again := svc.transcribe(eps[0], timed.Window{Start: 120, End: 150}, false, false); again.ID != part.ID {
		t.Errorf("the part asked for again is %s, not the one that runs, %s", again.ID, part.ID)
	}
	if again := svc.Transcribe(eps[0]); again.ID != whole.ID {
		t.Errorf("the whole video asked for again is %s, not the one that runs, %s", again.ID, whole.ID)
	}
}

// A clip made by hand that fails, or is stopped with Cancel, is told to
// the window failed or stopped in the same news as its card says so, never
// as a job still running with its clip in the step failed or stopped. The
// window draws a running job's clip by its step, and knows no such step,
// so its card said the job's name, Make a clip, until the next news came,
// issue #829.
//
// On the real disk: ffprobe is asked for the video that fails, which is
// not there.
func TestAClipMadeByHandThatEndsIsToldSoInOneNews(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		stops bool
		state string
		step  string
	}{
		{"failed", false, JobFailed, engine.StepFailed},
		{"stopped with Cancel", true, JobStopped, engine.StepStopped},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s, eps := memoryLibrary(t, "talk.mp4")
			var mu sync.Mutex
			var heard []Job
			ended := make(chan string, 4)
			s.jobs = newQueue(s.store, func(u JobUpdate) {
				mu.Lock()
				heard = append(heard, u.Job)
				mu.Unlock()
				if !u.Job.going() {
					ended <- u.Job.ID
				}
			}, func(string) {})
			logJobsOnFailure(t, s.jobs)
			id, req := engine.NewClipID(), engine.ClipRequest{At: 0}
			running := make(chan struct{})
			job := s.jobs.addSteps(eps[0], engine.JobClip, "Make a clip", false, func(j *Job) {
				j.JobRecord.ID, j.At = id, req.At
			}, func(ctx context.Context, p *engine.Project, host engine.Host) (string, error) {
				// The one stopped makes its clip once Cancel has reached it,
				// so it is called off on its way, the way the engine is
				// called off anywhere.
				if c.stops {
					close(running)
					<-ctx.Done()
				}
				return p.MakeClip(ctx, id, req, host)
			})
			if c.stops {
				<-running
				s.StopClipWork(eps[0], "")
			}
			for got := range ended {
				if got == job.ID {
					break
				}
			}
			mu.Lock()
			defer mu.Unlock()
			var last Job
			for _, j := range heard {
				if j.ID != job.ID {
					continue
				}
				for _, u := range j.Underway {
					if j.going() && (u.Step == engine.StepFailed || u.Step == engine.StepStopped) {
						t.Errorf("the window was told the job is %s with its clip %s: %+v", j.State, u.Step, j.Underway)
					}
				}
				if j.Seq > last.Seq {
					last = j
				}
			}
			if last.State != c.state || len(last.Underway) != 1 || last.Underway[0].Step != c.step {
				t.Errorf("the clip ended %s with %+v, not %s where it lies", last.State, last.Underway, c.state)
			}
		})
	}
}
