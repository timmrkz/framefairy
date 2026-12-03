package main

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/spf13/afero"

	"framefairy/engine"
	"framefairy/engine/runlog"
)

// A state of the video as the Go side reads it, made by hand: its rev,
// its clips by key, of the clip set of each key, and its jobs.
func stateOf(rev uint64, keys []string, jobs ...Job) VideoState {
	st := VideoState{Rev: rev, Jobs: jobs}
	for _, k := range keys {
		plan := k[:len(k)-2]
		st.Clips = append(st.Clips, ClipEntry{Key: k, Plan: plan})
	}
	return st
}

func searchJob(state string) Job {
	return Job{ID: "s1", State: state, Result: "new", JobRecord: engine.JobRecord{Kind: engine.JobSearch}}
}

// The rules the app chooses a clip by as a search runs, opens and lands
// a card, each from the states the window would be sent, see choose.go.
func TestTheAppChoosesTheClipsASearchFinds(t *testing.T) {
	old := []string{"old/1", "old/2"}
	with := func(more ...string) []string { return append(append([]string{}, old...), more...) }
	type step struct {
		st      VideoState
		pick    string
		playing bool
		// A hand works in the clip timeline or the cards, see AtWork.
		working bool
		want    string
	}
	cases := []struct {
		what  string
		steps []step
	}{
		{"a video opened on nothing chosen opens on its first clip", []step{
			{st: stateOf(1, old), want: "old/1"},
		}},
		{"a search's first clip is chosen, and the next is not", []step{
			{st: stateOf(1, old), want: "old/1"},
			{st: stateOf(2, old, searchJob(JobRunning)), want: "old/1"},
			{st: stateOf(3, with("new/2"), searchJob(JobRunning)), want: "new/2"},
			{st: stateOf(4, with("new/1", "new/2"), searchJob(JobRunning)), want: "new/2"},
		}},
		{"at its end the earliest it found is chosen in place of its own", []step{
			{st: stateOf(1, old), want: "old/1"},
			{st: stateOf(2, old, searchJob(JobRunning)), want: "old/1"},
			{st: stateOf(3, with("new/2"), searchJob(JobRunning)), want: "new/2"},
			{st: stateOf(4, with("new/1", "new/2"), searchJob(JobDone)), want: "new/1"},
		}},
		{"a clip a hand chose while it runs stays chosen", []step{
			{st: stateOf(1, old), want: "old/1"},
			{st: stateOf(2, old, searchJob(JobRunning)), want: "old/1"},
			{pick: "old/2", st: stateOf(3, with("new/2"), searchJob(JobRunning)), want: "old/2"},
			{st: stateOf(4, with("new/1", "new/2"), searchJob(JobDone)), want: "old/2"},
		}},
		{"nothing is chosen while the video plays", []step{
			{st: stateOf(1, old), want: "old/1"},
			{st: stateOf(2, old, searchJob(JobRunning)), playing: true, want: "old/1"},
			{st: stateOf(3, with("new/2"), searchJob(JobRunning)), playing: true, want: "old/1"},
			{st: stateOf(4, with("new/1", "new/2"), searchJob(JobDone)), playing: true, want: "old/1"},
		}},
		{"nothing is chosen while a hand works", []step{
			{st: stateOf(1, old), want: "old/1"},
			{st: stateOf(2, old, searchJob(JobRunning)), want: "old/1"},
			{st: stateOf(3, with("new/2"), searchJob(JobRunning)), working: true, want: "old/1"},
			{st: stateOf(4, with("new/1", "new/2"), searchJob(JobDone)), want: "old/1"},
		}},
		{"a window searched again chooses nothing while a hand works", []step{
			{st: stateOf(1, []string{"old/1", "new/1", "new/2"}), want: "old/1"},
			{st: stateOf(2, []string{"old/1", "new/1", "new/2"}, searchJob(JobRunning)), working: true, want: "old/1"},
			{st: stateOf(3, []string{"old/1", "new/1", "new/2"}, searchJob(JobDone)), want: "old/1"},
		}},
		{"a search that stopped chooses nothing at its end", []step{
			{st: stateOf(1, old), want: "old/1"},
			{st: stateOf(2, old, searchJob(JobRunning)), playing: true, want: "old/1"},
			{st: stateOf(3, with("new/2"), searchJob(JobRunning)), playing: true, want: "old/1"},
			{st: stateOf(4, with("new/1", "new/2"), searchJob(JobStopped)), want: "old/1"},
		}},
		{"a search that failed chooses nothing at its end", []step{
			{st: stateOf(1, old), want: "old/1"},
			{st: stateOf(2, old, searchJob(JobRunning)), want: "old/1"},
			{st: stateOf(3, with("new/1"), searchJob(JobFailed)), want: "old/1"},
		}},
		{"a window searched again chooses the first clip of its clip set", []step{
			{st: stateOf(1, []string{"old/1", "new/1", "new/2"}), want: "old/1"},
			{st: stateOf(2, []string{"old/1", "new/1", "new/2"}, searchJob(JobRunning)), want: "old/1"},
			{st: stateOf(3, []string{"old/1", "new/1", "new/2"}, searchJob(JobDone)), want: "new/1"},
		}},
		{"a state older than the newest chooses nothing", []step{
			{st: stateOf(5, old), want: "old/1"},
			{st: stateOf(4, with("new/1"), searchJob(JobRunning)), want: "old/1"},
		}},
		{"a state older than the newest names no clip it does not hold", []step{
			{st: stateOf(1, old), want: "old/1"},
			{st: stateOf(2, old, searchJob(JobRunning)), want: "old/1"},
			{st: stateOf(4, with("new/2"), searchJob(JobRunning)), want: "new/2"},
			{st: stateOf(3, old, searchJob(JobRunning)), want: "old/1"},
		}},
		{"a clip chosen that is gone gives way to the first", []step{
			{st: stateOf(1, old), want: "old/1"},
			{pick: "gone/1", st: stateOf(2, old), want: "old/1"},
		}},
		{"a card chosen is its clip once it is written", []step{
			{st: stateOf(1, old), want: "old/1"},
			{pick: "hand/1", st: stateOf(2, old, Job{ID: "c1", State: JobRunning, JobRecord: engine.JobRecord{Kind: engine.JobClip},
				Underway: []runlog.Underway{{N: 1, Clip: "hand/1"}}}), want: "hand/1"},
			{st: stateOf(3, with("hand/1"), Job{ID: "c1", State: JobRunning, JobRecord: engine.JobRecord{Kind: engine.JobClip}}), want: "hand/1"},
			{st: stateOf(4, with("hand/1"), Job{ID: "c1", State: JobDone, Result: "hand/1", JobRecord: engine.JobRecord{Kind: engine.JobClip}}), want: "hand/1"},
		}},
		{"a card with no clip set is known by its job", []step{
			{st: stateOf(1, old), want: "old/1"},
			{pick: "c1/1", st: stateOf(2, old, Job{ID: "c1", State: JobRunning, JobRecord: engine.JobRecord{Kind: engine.JobSearch},
				Underway: []runlog.Underway{{N: 1}}}), want: "c1/1"},
		}},
	}
	for _, c := range cases {
		t.Run(c.what, func(t *testing.T) {
			s, eps := memoryLibrary(t, "ep.mp4")
			ep := eps[0]
			s.jobs = newQueue(s.store, func(JobUpdate) {}, func(string) {})
			for i, st := range c.steps {
				if st.working {
					// The search the states say runs, running in the queue
					// AtWork asks.
					job := searchJob(JobRunning)
					job.Episode = ep
					s.jobs.mu.Lock()
					s.jobs.jobs = append(s.jobs.jobs, &job)
					s.jobs.mu.Unlock()
					if err := s.AtWork(ep); err != nil {
						t.Fatal(err)
					}
				}
				if st.pick != "" {
					if err := s.pick(ep, st.pick); err != nil {
						t.Fatal(err)
					}
				}
				if err := s.Playing(ep, st.playing); err != nil {
					t.Fatal(err)
				}
				if got := s.chosenFor(ep, st.st); got != st.want {
					t.Fatalf("step %d chose %q, not %q", i+1, got, st.want)
				}
			}
		})
	}
}

// The video opened on a clip chosen last that is still there opens on
// it, and the first clip chosen as it opens is not written: the file
// says what a hand or a search chose.
func TestAVideoOpensOnTheClipChosenLast(t *testing.T) {
	s, eps := memoryLibrary(t, "ep.mp4", "other.mp4")
	if err := s.pick(eps[0], "old/2"); err != nil {
		t.Fatal(err)
	}
	s.forget(eps[0])
	if got := s.chosenFor(eps[0], stateOf(1, []string{"old/1", "old/2"})); got != "old/2" {
		t.Errorf("opened on %q, not on the clip chosen last", got)
	}
	if got := s.chosenFor(eps[1], stateOf(1, []string{"old/1", "old/2"})); got != "old/1" {
		t.Errorf("opened on %q, not on the first clip", got)
	}
	if on := readChosen(s.store.files, eps[1]); on.Clip != "" {
		t.Errorf("the first clip chosen as it opened was written, %q", on.Clip)
	}
}

// Removing the clip chosen chooses the one beside it, the next, or the
// one before when it was the last, and putting it back while that one is
// still chosen chooses it again. An undo chooses the clip it changed.
func TestARemovedClipsNeighbourIsChosenAndAnUndoChoosesItsClip(t *testing.T) {
	svc, mine, plan := anEpisodeWithAPlan(t)
	ctx := context.Background()
	first, second := "clips.json/01", "clips.json/02"
	if _, err := svc.ChooseClip(context.Background(), mine, first); err != nil {
		t.Fatal(err)
	}
	// The answer needs the video read, and this one is not a video.
	// The edit is made either way.
	_, _ = svc.RemoveClip(ctx, mine, plan, "01", true)
	if got := chosenClip(svc, mine); got != second {
		t.Fatalf("removing the clip chosen chose %q, not the next", got)
	}
	_, _ = svc.RemoveClip(ctx, mine, plan, "01", false)
	if got := chosenClip(svc, mine); got != first {
		t.Fatalf("putting it back chose %q, not the clip put back", got)
	}
	// The last removed chooses the one before it.
	if _, err := svc.ChooseClip(context.Background(), mine, second); err != nil {
		t.Fatal(err)
	}
	_, _ = svc.RemoveClip(ctx, mine, plan, "02", true)
	if got := chosenClip(svc, mine); got != first {
		t.Fatalf("removing the last clip chose %q, not the one before", got)
	}
	// A hand chose another since, the clip removed beside it, so putting
	// it back chooses nothing.
	if _, err := svc.ChooseClip(context.Background(), mine, "clips.json/02"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ChooseClip(context.Background(), mine, first); err != nil {
		t.Fatal(err)
	}
	_, _ = svc.RemoveClip(ctx, mine, plan, "02", false)
	if got := chosenClip(svc, mine); got != first {
		t.Fatalf("putting back a clip after another was chosen chose %q", got)
	}
	// Removing a clip that is not chosen chooses nothing, and its undo
	// chooses it.
	if _, err := svc.ChooseClip(context.Background(), mine, first); err != nil {
		t.Fatal(err)
	}
	_, _ = svc.RemoveClip(ctx, mine, plan, "02", true)
	if got := chosenClip(svc, mine); got != first {
		t.Fatalf("removing a clip not chosen chose %q", got)
	}
	if done, err := svc.Undo(mine); err != nil || !done.Done {
		t.Fatalf("the remove was not undone: %v", err)
	}
	if got := chosenClip(svc, mine); got != second {
		t.Errorf("the undo chose %q, not the clip it changed", got)
	}
}

// A search seen first in a state that already holds its first clip,
// because the state was read late, still chooses that clip: the clips
// there were are noted as its work begins, not when a state first sees
// it, and so at its end its earliest.
func TestASearchSeenLateStillChoosesItsFirstClip(t *testing.T) {
	svc, mine, plan := anEpisodeWithAPlan(t)
	ctx := context.Background()
	if st, err := svc.State(ctx, mine); err != nil || st.Chosen != "clips.json/01" {
		t.Fatalf("the video opened on %q, %v", st.Chosen, err)
	}
	svc.searchBegins(mine)
	found := filepath.Join(filepath.Dir(plan), "clips-found.json")
	if err := afero.WriteFile(svc.store.files, found, []byte(historyPlan), 0o644); err != nil {
		t.Fatal(err)
	}
	job := Job{ID: "s1", Episode: mine, State: JobRunning, JobRecord: engine.JobRecord{Kind: engine.JobSearch}}
	svc.jobs.mu.Lock()
	svc.jobs.jobs = append(svc.jobs.jobs, &job)
	svc.jobs.mu.Unlock()
	st, err := svc.State(ctx, mine)
	if err != nil {
		t.Fatal(err)
	}
	if st.Chosen != "clips-found.json/01" {
		t.Errorf("a search first seen with its clip written chose %q, not its clip", st.Chosen)
	}
}

// A hand at work in the clip timeline or the transcript cards while a
// search runs keeps the app from choosing any of its clips, in a video
// with no clip chosen too, from its first clip to its end, and the
// video stays with none chosen. The next search, with no hand at work,
// chooses its first clip again. Tim's
// report of 14 November: a search's first clip took the playhead, the
// cards and the clip timeline away from the cards he was picking.
func TestASearchChoosesNothingWhileAHandWorks(t *testing.T) {
	svc, eps := memoryLibrary(t, "ep.mp4")
	mine := eps[0]
	svc.jobs = newQueue(svc.store, func(JobUpdate) {}, func(string) {})
	ctx := context.Background()
	chosenNow := func(what string, want string) {
		t.Helper()
		st, err := svc.State(ctx, mine)
		if err != nil {
			t.Fatal(err)
		}
		if st.Chosen != want {
			t.Fatalf("%s: %q is chosen, not %q", what, st.Chosen, want)
		}
	}
	running := func(id string) *Job {
		job := &Job{ID: id, Episode: mine, State: JobRunning, JobRecord: engine.JobRecord{Kind: engine.JobSearch}}
		svc.jobs.mu.Lock()
		svc.jobs.jobs = append(svc.jobs.jobs, job)
		svc.jobs.mu.Unlock()
		return job
	}
	end := func(job *Job) {
		svc.jobs.mu.Lock()
		job.State = JobDone
		svc.jobs.mu.Unlock()
	}
	write := func(name string) {
		t.Helper()
		if err := afero.WriteFile(svc.store.files, filepath.Join(engine.LogsDir(mine), name), []byte(historyPlan), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.AtWork(mine); err != nil {
		t.Fatal(err)
	}
	chosenNow("a video added", "")

	first := running("s1")
	svc.searchBegins(mine)
	chosenNow("its search begins", "")
	if err := svc.AtWork(mine); err != nil {
		t.Fatal(err)
	}
	write("clips.json")
	chosenNow("its first clips written while a hand works", "")
	end(first)
	chosenNow("its search done", "")

	second := running("s2")
	svc.searchBegins(mine)
	chosenNow("the next search begins", "")
	write("clips-found.json")
	chosenNow("the next search's first clips written", "clips-found.json/01")
	end(second)
	chosenNow("the next search done", "clips-found.json/01")
}

// A pick answers with the state read after it, newer than a state read
// before it, which says the clip picked is chosen.
func TestAPickAnswersWithTheStateAfterIt(t *testing.T) {
	svc, mine, _ := anEpisodeWithAPlan(t)
	before, err := svc.State(context.Background(), mine)
	if err != nil {
		t.Fatal(err)
	}
	after, err := svc.ChooseClip(context.Background(), mine, "clips.json/02")
	if err != nil {
		t.Fatal(err)
	}
	if after.Rev <= before.Rev {
		t.Errorf("the pick answered with a state at %d, not after the one at %d", after.Rev, before.Rev)
	}
	if after.Chosen != "clips.json/02" {
		t.Errorf("the state after the pick says %q is chosen", after.Chosen)
	}
}

// A card on its way is known by the key of the clip it becomes, so a
// card a hand picked is that clip once it is written, in every state from
// then on, whenever it is read: while its job still runs, after the job
// is done, and in a state read before the pick and answered after it.
// Before, the card was renamed when it was written, and each of these
// states once said a card the list no longer showed was chosen, so for a
// frame nothing was, issues #697 and #782. A search's card and a clip
// made by hand are written the same way.
func TestACardIsItsClipOnceWritten(t *testing.T) {
	for _, kind := range []string{engine.JobClip, engine.JobSearch} {
		t.Run(kind, func(t *testing.T) {
			svc, mine, _ := anEpisodeWithAPlan(t)
			ctx := context.Background()
			older, err := svc.State(ctx, mine)
			if err != nil {
				t.Fatal(err)
			}
			const key = "clips.json/02"
			job := &Job{ID: "c1", Episode: mine, State: JobRunning, JobRecord: engine.JobRecord{Kind: kind},
				Underway: []runlog.Underway{{N: 1, Start: 3, End: 3, Step: engine.StepFraming, Clip: key}}}
			svc.jobs.mu.Lock()
			svc.jobs.jobs = append(svc.jobs.jobs, job)
			svc.jobs.mu.Unlock()
			on, err := svc.ChooseClip(ctx, mine, key)
			if err != nil {
				t.Fatal(err)
			}
			if on.Chosen != key {
				t.Fatalf("the card on its way was not chosen, %q was", on.Chosen)
			}
			// Written as the clip it was on its way as, which the plan
			// holds: off the list of clips on the way in one news, the job
			// still running.
			svc.jobs.update(job, func(j *Job) { j.Underway, j.Written = nil, 1 })
			if written, err := svc.State(ctx, mine); err != nil || written.Chosen != key {
				t.Errorf("once the card was written, its job running, %q was chosen, %v", written.Chosen, err)
			}
			svc.jobs.update(job, func(j *Job) { j.State, j.Result = JobDone, key })
			if done, err := svc.State(ctx, mine); err != nil || done.Chosen != key {
				t.Errorf("once its job was done, %q was chosen, %v", done.Chosen, err)
			}
			if clip := svc.chosenFor(mine, older); clip != key {
				t.Errorf("a state from before the card was picked, answered after, says %q", clip)
			}
		})
	}
}

// A clip made with O while a state of the video was being read: the
// state read the jobs before the clip's job was queued, and chose from
// them after its card was chosen. It held neither the card nor its job,
// took the card for gone and chose the first clip in its place, and the
// clip made with O was never chosen once written, issue #864. A state
// read before the job was queued chooses nothing, says the clip chosen
// before, and the card stays chosen.
func TestAStateReadBeforeAClipMadeWithOLeavesItsCardChosen(t *testing.T) {
	svc, mine, _ := anEpisodeWithAPlan(t)
	svc.jobs = newIdleQueue(svc.store, func(JobUpdate) {}, func(string) {})
	ctx := context.Background()
	if _, err := svc.ChooseClip(ctx, mine, "clips.json/02"); err != nil {
		t.Fatal(err)
	}
	jobs, rev := svc.jobs.ofVideo(mine)
	older := stateOf(rev, []string{"clips.json/01", "clips.json/02"}, jobs...)
	now, err := svc.MakeClip(ctx, mine, 21, true)
	if err != nil {
		t.Fatal(err)
	}
	// The press answers with the state read after the clip was queued, so
	// its card comes with the clips and the clip chosen in one state.
	i := slices.IndexFunc(now.Jobs, func(j Job) bool { return j.Kind == engine.JobClip })
	if i < 0 || now.Jobs[i].State != JobRunning {
		t.Fatalf("the state the press of O answers with holds no clip on its way: %+v", now.Jobs)
	}
	card := now.Jobs[i].Underway[0].Clip
	if card != engine.HandPlanName+"/h01" {
		t.Errorf("the card of the clip made with O is known as %q, not as the clip it becomes", card)
	}
	if clip := svc.chosenFor(mine, older); clip != "clips.json/02" {
		t.Errorf("a state read before the clip made with O was queued says %q", clip)
	}
	if now.Chosen != card {
		t.Errorf("the state the press answers with says %q is chosen, not the card %q", now.Chosen, card)
	}
}

// A clip picked by a hand while a state was being read. The state read
// before the pick chooses nothing from what it read: it does not hold
// the card picked, and still leaves it chosen.
func TestAStateReadBeforeAPickLeavesThePickChosen(t *testing.T) {
	svc, mine, _ := anEpisodeWithAPlan(t)
	ctx := context.Background()
	if _, err := svc.ChooseClip(ctx, mine, "clips.json/02"); err != nil {
		t.Fatal(err)
	}
	jobs, rev := svc.jobs.ofVideo(mine)
	older := stateOf(rev, []string{"clips.json/01", "clips.json/02"}, jobs...)
	const card = engine.HandPlanName + "/h01"
	job := Job{ID: "c1", Episode: mine, State: JobRunning, JobRecord: engine.JobRecord{Kind: engine.JobClip},
		Underway: []runlog.Underway{{N: 1, Clip: card}}}
	svc.jobs.mu.Lock()
	svc.jobs.jobs = append(svc.jobs.jobs, &job)
	svc.jobs.mu.Unlock()
	if err := svc.pick(mine, card); err != nil {
		t.Fatal(err)
	}
	if clip := svc.chosenFor(mine, older); clip != "clips.json/02" {
		t.Errorf("a state read before the card was picked says %q", clip)
	}
	if now, err := svc.State(ctx, mine); err != nil {
		t.Fatal(err)
	} else if now.Chosen != card {
		t.Errorf("the state read after says %q is chosen, not the card picked", now.Chosen)
	}
}

// An undo chooses the clip it put back, rule 6, while a state was being
// read. The state read before the undo does not hold that clip, the way
// it would not hold the clips of a removed search the undo brought back.
// It chooses nothing from what it read, and the clip the undo chose
// stays chosen, the cause of issue #864 for an undo.
func TestAStateReadBeforeAnUndoLeavesItsClipChosen(t *testing.T) {
	svc, mine, _ := anEpisodeWithAPlan(t)
	ctx := context.Background()
	if _, err := svc.ChooseClip(ctx, mine, "clips.json/01"); err != nil {
		t.Fatal(err)
	}
	jobs, rev := svc.jobs.ofVideo(mine)
	older := stateOf(rev, []string{"clips.json/01"}, jobs...)
	svc.undone(mine, "clips.json/02")
	if clip := svc.chosenFor(mine, older); clip != "clips.json/01" {
		t.Errorf("a state read before the undo, without its clip, says %q", clip)
	}
	if now, err := svc.State(ctx, mine); err != nil {
		t.Fatal(err)
	} else if now.Chosen != "clips.json/02" {
		t.Errorf("the state read after the undo says %q is chosen, not the clip it chose", now.Chosen)
	}
}

// Everything the window can do to what is chosen at once, from several
// goroutines, while states are read: picks, plays and pauses, a hand at work, removes
// and states, under the race detector.
func TestWhatIsChosenTakesEverythingAtOnce(t *testing.T) {
	svc, mine, plan := anEpisodeWithAPlan(t)
	ctx := context.Background()
	// A search runs, so a hand at work, AtWork, notes it as the others
	// pick, play and read.
	job := Job{ID: "s1", Episode: mine, State: JobRunning, JobRecord: engine.JobRecord{Kind: engine.JobSearch}}
	svc.jobs.mu.Lock()
	svc.jobs.jobs = append(svc.jobs.jobs, &job)
	svc.jobs.mu.Unlock()
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if _, err := svc.ChooseClip(context.Background(), mine, fmt.Sprintf("clips.json/0%d", 1+i%2)); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if err := svc.Playing(mine, i%2 == 0); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if err := svc.AtWork(mine); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if _, err := svc.State(ctx, mine); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			_, _ = svc.RemoveClip(ctx, mine, plan, "02", i%2 == 0)
		})
	}
	wg.Wait()
	st, err := svc.State(ctx, mine)
	if err != nil {
		t.Fatal(err)
	}
	if st.Chosen != chosenClip(svc, mine) {
		t.Errorf("the state says %q is chosen, the app holds %q", st.Chosen, chosenClip(svc, mine))
	}
}
