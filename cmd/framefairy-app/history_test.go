package main

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/spf13/afero"

	"framefairy/engine"
)

const historyPlan = `{
  "source": "ep.mp4",
  "clips": [
    {"id": "01", "slug": "eins", "segments": [{"start": 10.0, "end": 12.0}], "words": [[10.1, 10.5, "eins"]]},
    {"id": "02", "slug": "zwei", "segments": [{"start": 20.0, "end": 22.0}], "words": [[20.1, 20.6, "zwei"]]}
  ]
}`

// anEpisodeWithAPlan is an episode in the library with one plan of two
// clips.
func anEpisodeWithAPlan(t *testing.T) (*FrameFairy, string, string) {
	t.Helper()
	svc, eps := memoryLibrary(t, "ep.mp4")
	mine := eps[0]
	svc.jobs = newQueue(svc.store, func(JobUpdate) {}, func(string) {})
	plan := filepath.Join(engine.LogsDir(mine), "clips.json")
	if err := afero.WriteFile(svc.store.files, plan, []byte(historyPlan), 0o644); err != nil {
		t.Fatal(err)
	}
	return svc, mine, plan
}

func removed(t *testing.T, svc *FrameFairy, plan, id string) bool {
	t.Helper()
	_, clips, err := engine.LoadClips(svc.store.files, plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range clips {
		if c.ID == id {
			return c.Rejected
		}
	}
	t.Fatalf("no clip %s", id)
	return false
}

func TestARemovedClipComesBackWithUndo(t *testing.T) {
	svc, mine, plan := anEpisodeWithAPlan(t)
	ctx := context.Background()
	// The answer describes the clip for the interface, which needs the video
	// read, and this one is not a video. The edit is made either way.
	_, _ = svc.RemoveClip(ctx, mine, plan, "02", true)
	if !removed(t, svc, plan, "02") {
		t.Fatal("the clip was not removed")
	}
	done, err := svc.Undo(mine)
	if err != nil {
		t.Fatal(err)
	}
	if !done.Done || done.Clip != "clips.json/02" || removed(t, svc, plan, "02") {
		t.Errorf("undo %+v, still removed %v", done, removed(t, svc, plan, "02"))
	}
	done, err = svc.Redo(mine)
	if err != nil || !done.Done || !removed(t, svc, plan, "02") {
		t.Errorf("redo %+v %v, removed %v", done, err, removed(t, svc, plan, "02"))
	}
	// Nothing further back than the first thing done.
	_, _ = svc.Undo(mine)
	if done, err := svc.Undo(mine); err != nil || done.Done {
		t.Errorf("undo past the beginning: %+v %v", done, err)
	}
}

func TestTheCaptionHeightIsTakenBack(t *testing.T) {
	svc, mine, _ := anEpisodeWithAPlan(t)
	was := svc.store.Settings().CaptionY
	if err := svc.SetCaptionsHeight(mine, was+200); err != nil {
		t.Fatal(err)
	}
	if svc.store.Settings().CaptionY == was {
		t.Fatal("the height did not move")
	}
	if done, err := svc.Undo(mine); err != nil || !done.Done {
		t.Fatalf("undo %+v %v", done, err)
	}
	if got := svc.store.Settings().CaptionY; got != was {
		t.Errorf("height %v after undo, was %v", got, was)
	}
}

// The caption height is one setting for every video, yet each move of it
// is a step of the video it was moved in. A move in another video since is
// no reason to refuse the undo in this one, nor to throw its redo away.
func TestTheCaptionHeightMovedInAnotherVideoIsStillTakenBack(t *testing.T) {
	svc, eps := memoryLibrary(t, "a.mp4", "b.mp4")
	a, b := eps[0], eps[1]
	svc.jobs = newQueue(svc.store, func(JobUpdate) {}, func(string) {})
	plan := filepath.Join(engine.LogsDir(a), "clips.json")
	if err := afero.WriteFile(svc.store.files, plan, []byte(historyPlan), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := svc.SetCaptionsHeight(a, 600); err != nil {
		t.Fatal(err)
	}
	_, _ = svc.RemoveClip(ctx, a, plan, "02", true)
	if !removed(t, svc, plan, "02") {
		t.Fatal("the clip was not removed")
	}
	if err := svc.SetCaptionsHeight(b, 1000); err != nil {
		t.Fatal(err)
	}

	if done, err := svc.Undo(a); err != nil || !done.Done || removed(t, svc, plan, "02") {
		t.Fatalf("first undo in A %+v %v did not bring the clip back", done, err)
	}
	if done, err := svc.Undo(a); err != nil || !done.Done {
		t.Fatalf("second undo in A %+v %v was refused", done, err)
	}
	if got := svc.store.Settings().CaptionY; got != engine.DefaultCaptionY {
		t.Errorf("height %v after the second undo in A, want %v, where it was before A moved it", got, engine.DefaultCaptionY)
	}
	if done, err := svc.Redo(a); err != nil || !done.Done {
		t.Fatalf("first redo in A %+v %v", done, err)
	}
	if got := svc.store.Settings().CaptionY; got != 600 {
		t.Errorf("height %v after the redo in A, want 600, where A moved it", got)
	}
	if done, err := svc.Redo(a); err != nil || !done.Done || !removed(t, svc, plan, "02") {
		t.Errorf("second redo in A %+v %v did not remove the clip again", done, err)
	}
}

// An undo that cannot be taken, because its clip was changed since by
// something the history does not know about, gives up the undos behind
// it. The redo it did not touch is still there.
func TestAnUndoThatCannotBeTakenKeepsTheRedo(t *testing.T) {
	svc, mine, plan := anEpisodeWithAPlan(t)
	ctx := context.Background()
	_, _ = svc.RemoveClip(ctx, mine, plan, "02", true)
	_, _ = svc.RemoveClip(ctx, mine, plan, "01", true)
	if !removed(t, svc, plan, "01") || !removed(t, svc, plan, "02") {
		t.Fatal("the clips were not removed")
	}
	if done, err := svc.Undo(mine); err != nil || !done.Done || removed(t, svc, plan, "01") {
		t.Fatalf("undo %+v %v did not bring clip 01 back", done, err)
	}
	// Clip 02 changes outside the history, the way a search can change it.
	if err := engine.SetCaptionY(svc.store.files, plan, "02", 300); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Undo(mine); err == nil {
		t.Fatal("the undo of clip 02 wrote over what changed since")
	}
	if !removed(t, svc, plan, "02") {
		t.Error("a refused undo brought clip 02 back")
	}
	if done, err := svc.Redo(mine); err != nil || !done.Done || !removed(t, svc, plan, "01") {
		t.Errorf("redo %+v %v did not remove clip 01 again", done, err)
	}
	if done, err := svc.Undo(mine); err != nil || !done.Done || removed(t, svc, plan, "01") {
		t.Errorf("undo of the redone removal %+v %v", done, err)
	}
	if done, err := svc.Undo(mine); err != nil || done.Done {
		t.Errorf("undo past the refused step %+v %v, want nothing left", done, err)
	}
}

// A new edit after an undo is a new branch, and what was undone is gone
// for good, the way every editor does it.
func TestANewEditForgetsWhatWasUndone(t *testing.T) {
	svc, mine, plan := anEpisodeWithAPlan(t)
	ctx := context.Background()
	// Each step is checked, or an undo that did nothing left nothing to
	// redo and the test passed for that.
	_, _ = svc.RemoveClip(ctx, mine, plan, "02", true)
	if !removed(t, svc, plan, "02") {
		t.Fatal("the clip was not removed")
	}
	if done, err := svc.Undo(mine); err != nil || !done.Done || removed(t, svc, plan, "02") {
		t.Fatalf("undo %+v %v did not bring the clip back", done, err)
	}
	_, _ = svc.RemoveClip(ctx, mine, plan, "01", true)
	if !removed(t, svc, plan, "01") {
		t.Fatal("the new edit did not remove its clip")
	}
	done, err := svc.Redo(mine)
	if err != nil {
		t.Fatal(err)
	}
	if done.Done || removed(t, svc, plan, "02") {
		t.Errorf("redo %+v brought back what a new edit replaced", done)
	}
}

func TestUndoIsOnlyForTheLibrary(t *testing.T) {
	svc, eps := memoryLibrary(t, "ep.mp4")
	other := filepath.Join(filepath.Dir(eps[0]), "not-mine.mp4")
	if _, err := svc.Undo(other); err == nil {
		t.Error("Undo answered for a file that is not in the library")
	}
	if _, err := svc.Redo(other); err == nil {
		t.Error("Redo answered for a file that is not in the library")
	}
}

// Everything the interface can do to the history at once: edits, undos and
// redos from several goroutines. Each is whole, so the plan always loads,
// and the history never holds a step twice or loses count.
func TestEditsAndUndosAtOnce(t *testing.T) {
	svc, mine, plan := anEpisodeWithAPlan(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id := []string{"01", "02"}[i%2]
			switch i % 3 {
			case 0:
				_, _ = svc.RemoveClip(ctx, mine, plan, id, i%4 == 0)
			case 1:
				_, _ = svc.Undo(mine)
			case 2:
				_, _ = svc.Redo(mine)
			}
		}()
	}
	wg.Wait()
	if _, _, err := engine.LoadClips(svc.store.files, plan); err != nil {
		t.Fatalf("the plan no longer loads: %v", err)
	}
	// Undo all the way back always ends on the plan as it began.
	for range 100 {
		if done, err := svc.Undo(mine); err != nil || !done.Done {
			break
		}
	}
	if removed(t, svc, plan, "01") || removed(t, svc, plan, "02") {
		t.Error("undoing everything did not end where it began")
	}
}

// The caption colours are an edit like any other: saved to the plan the
// render reads, taken back by Undo, and a colour that is not one is refused
// before anything is written.
func TestCaptionColoursAreSavedAndUndone(t *testing.T) {
	svc, mine, plan := anEpisodeWithAPlan(t)
	ctx := context.Background()
	style := func() engine.Style {
		t.Helper()
		p, _, err := engine.LoadClips(svc.store.files, plan)
		if err != nil {
			t.Fatal(err)
		}
		return svc.store.machine.Fonts.Style(p.CaptionStyle())
	}
	if err := svc.SetCaptionColours(ctx, mine, plan, "#ffcc00", 0.5, "#102030", 0.25, "#00aa00", 0.6); err != nil {
		t.Fatal(err)
	}
	if s := style(); s.Primary != "&H8000CCFF" || s.BackColour != "&HBF302010" ||
		s.HighlightColour != "&H00AA00&" || s.HighlightAlpha != "66" {
		t.Errorf("the render would draw %s on %s", s.Primary, s.BackColour)
	}
	// The video preview shows the plan's own highlight, not the one of the
	// settings, which is only for a plan without one.
	if view, err := svc.Captions(mine, plan, "01"); err != nil || view.Style.HighlightColour != "rgba(0, 170, 0, 0.6)" {
		t.Errorf("the preview's pill: %v %v", view, err)
	}
	if _, err := svc.Undo(mine); err != nil {
		t.Fatal(err)
	}
	if s := style(); s.Primary == "&H8000CCFF" || s.BackColour == "&HBF302010" {
		t.Error("undo left the colours")
	}
	// Nothing below may write the plan. Undo counts as an edit of its own,
	// so the file to compare with is the one after it.
	before, _ := afero.ReadFile(svc.store.files, plan)
	for _, bad := range [][2]string{{"red", ""}, {"", "#12345"}, {"#ffcc00\n", ""}} {
		if err := svc.SetCaptionColours(ctx, mine, plan, bad[0], 1, bad[1], 0.5, "", 1); err == nil {
			t.Errorf("%q was taken for a colour", bad)
		}
	}
	if err := svc.SetCaptionColours(ctx, mine, plan, "", 1, "", 1, "#12", 1); err == nil {
		t.Error("a highlight that is not a colour was taken")
	}
	if err := svc.SetCaptionColours(ctx, mine, filepath.Join(filepath.Dir(plan), "..", "..", "x.json"),
		"#ffffff", 1, "", 1, "", 1); err == nil {
		t.Error("a plan outside the library was written")
	}
	after, _ := afero.ReadFile(svc.store.files, plan)
	if string(before) != string(after) {
		t.Errorf("the plan is not as it was:\n%s", after)
	}
}

// The word highlight is switched off and on for a whole clip set, saved to
// the plan the render reads, shown by the video preview and taken back by
// Undo. Off means the words alone: no pill and no bounce.
func TestCaptionSwitchesAreSwitchedAndUndone(t *testing.T) {
	svc, mine, plan := anEpisodeWithAPlan(t)
	ctx := context.Background()
	on := func() bool {
		t.Helper()
		p, _, err := engine.LoadClips(svc.store.files, plan)
		if err != nil {
			t.Fatal(err)
		}
		return svc.store.machine.Fonts.Style(p.CaptionStyle()).Highlight
	}
	if !on() {
		t.Fatal("a new plan starts without the highlight")
	}
	if err := svc.SetCaptionSwitch(ctx, mine, plan, "highlight", false); err != nil {
		t.Fatal(err)
	}
	if on() {
		t.Error("the render would still draw the highlight")
	}
	if view, err := svc.Captions(mine, plan, "01"); err != nil || view.Style.Highlight {
		t.Errorf("the video preview would still draw the highlight: %v", err)
	}
	if _, err := svc.Undo(mine); err != nil {
		t.Fatal(err)
	}
	if !on() {
		t.Error("undo left the highlight off")
	}
	// The text and the box are switched the same way, and the video
	// preview is told.
	for _, which := range []string{"text", "box"} {
		if err := svc.SetCaptionSwitch(ctx, mine, plan, which, false); err != nil {
			t.Fatal(err)
		}
	}
	if view, err := svc.Captions(mine, plan, "01"); err != nil || view.Style.Text || view.Style.BoxOn {
		t.Errorf("the video preview would still draw the text or the box: %v %+v", err, view.Style)
	}
	if err := svc.SetCaptionSwitch(ctx, mine, plan, "font", false); err == nil {
		t.Error("something that is no switch was switched")
	}
	if err := svc.SetCaptionSwitch(ctx, mine, filepath.Join(filepath.Dir(plan), "..", "..", "x.json"),
		"highlight", false); err == nil {
		t.Error("a plan outside the library was written")
	}
}

// A thumbnail is an edit of the clip like any other: saved to the plan the
// render reads and taken back by Undo, adding, moving and removing alike.
func TestThumbnailsAreSavedAndUndone(t *testing.T) {
	svc, mine, plan := anEpisodeWithAPlan(t)
	ctx := context.Background()
	thumbs := func() []float64 {
		t.Helper()
		_, clips, err := engine.LoadClips(svc.store.files, plan)
		if err != nil {
			t.Fatal(err)
		}
		return clips[0].Thumbnails
	}
	_, clips, err := engine.LoadClips(svc.store.files, plan)
	if err != nil {
		t.Fatal(err)
	}
	inside := clips[0].Segments[0].Start + 0.5
	// The answer describes the clip for the interface, which needs the video
	// read, and this one is not a video. The edit is made either way.
	_, _ = svc.SetThumbnail(ctx, mine, plan, "01", -1, inside)
	if got := thumbs(); len(got) != 1 || got[0] != inside {
		t.Fatalf("the thumbnail was not added: %v", got)
	}
	_, _ = svc.SetThumbnail(ctx, mine, plan, "01", inside, inside+0.25)
	if got := thumbs(); len(got) != 1 || got[0] != inside+0.25 {
		t.Fatalf("the thumbnail was not moved: %v", got)
	}
	_, _ = svc.SetThumbnail(ctx, mine, plan, "01", inside+0.25, -1)
	if got := thumbs(); len(got) != 0 {
		t.Fatalf("the thumbnail was not removed: %v", got)
	}
	for _, want := range []int{1, 1, 0} {
		if _, err := svc.Undo(mine); err != nil {
			t.Fatal(err)
		}
		if got := thumbs(); len(got) != want {
			t.Fatalf("undo left %v", got)
		}
	}
	if _, err := svc.SetThumbnail(ctx, mine, filepath.Join(filepath.Dir(plan), "..", "..", "x.json"),
		"01", -1, inside); err == nil {
		t.Error("a plan outside the library was written")
	}
}

// A render says which clip it is of from the moment it is queued, so the
// Render button of that clip can show it running. Result only says so
// once the job is over, which is how the button never saw its own render.
func TestARenderSaysWhatItIsOfFromTheStart(t *testing.T) {
	svc, mine, plan := anEpisodeWithAPlan(t)
	// Another render holds the lane, so this one is still waiting for its
	// turn when it is called off, and never fails first on a video that
	// is not one.
	_, release, err := svc.jobs.lanes.take(context.Background(), LaneRendering, plainTurn)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	job := svc.render(mine, engine.RenderRequest{Plan: plan, Clips: []string{"01"}}, nil)
	defer calledOff(t, svc, mine, job.ID)
	if job.Plan != plan || len(job.Clips) != 1 || job.Clips[0] != "01" {
		t.Fatalf("the render is of %q %v", job.Plan, job.Clips)
	}
	for _, j := range svc.Jobs() {
		if j.ID == job.ID && (j.Plan != plan || len(j.Clips) != 1) {
			t.Errorf("the job list has the render of %q %v", j.Plan, j.Clips)
		}
	}
}

// calledOff presses Cancel on a render and checks that its record is gone
// by the time the job says it has stopped: the window offers Render again
// from that moment, and a record left behind would say Interrupted after
// a restart. It then waits for the job's goroutine to be done, before the
// test's library goes.
func calledOff(t *testing.T, svc *FrameFairy, path, id string) {
	t.Helper()
	svc.CancelJob(id)
	svc.jobs.until(func(jobs []*Job) bool {
		return !slices.ContainsFunc(jobs, func(j *Job) bool { return j.ID == id && j.going() })
	}, nil)
	if recs := engine.ReadJobs(svc.store.files, path); len(recs) != 0 {
		t.Errorf("the render called off says it has stopped, and its record %s is still there", recs[0].ID)
	}
	svc.jobs.until(func(jobs []*Job) bool {
		return !slices.ContainsFunc(jobs, func(j *Job) bool { return j.ID == id && j.alive })
	}, nil)
}
