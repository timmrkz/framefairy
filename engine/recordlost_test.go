package engine

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/afero"

	"framefairy/engine/runlog"
)

// decisions are the decisions recorded so far, each as its event and clip.
func decisions(records *Records) []string {
	var out []string
	_ = records.readRecords(filepath.Join(records.TrainingDir(), "decisions.jsonl"), func(line []byte) {
		var d DecisionRecord
		if json.Unmarshal(line, &d) == nil {
			out = append(out, d.Event+" "+d.CID)
		}
	})
	return out
}

// A short made is recorded for training by the engine, so the command line
// teaches as much as the app does, once for each render of a clip. A run
// that made its plan itself renders clips nobody has seen, which says
// nothing about them, and a preview is no short.
//
// On the real disk: ffmpeg renders the shorts.
func TestAShortIsRecordedForTrainingWhateverRendersIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p, _ := searchProject(t, nil)
	records := ownRecords(p.engine)
	opts := p.Base
	opts.Source, opts.Out = p.Source, t.TempDir()
	opts.Count, opts.Min, opts.NoCaptions = 1, 5, true
	opts.Width, opts.Height = 180, 320
	run := func(what string) {
		t.Helper()
		if code := p.engine.Run(ctx, opts); code != 0 {
			t.Fatalf("%s ended with %d: %s", what, code, p.LastError())
		}
	}
	run("the run that searches")
	if shorts, _ := filepath.Glob(filepath.Join(opts.Out, "*.mp4")); len(shorts) == 0 {
		t.Fatal("the run that searches rendered no short, so this test shows nothing")
	}
	if got := decisions(records); len(got) != 0 {
		t.Errorf("clips nobody has seen were recorded: %v", got)
	}

	plan := filepath.Join(p.LogsDir(), PlanName(nil))
	view, err := ReadPlan(disk, plan)
	if err != nil || len(view.Clips) == 0 {
		t.Fatalf("the plan holds no clip: %v", err)
	}
	want := []string{"rendered " + view.Clips[0].ID}
	run("the same command again")
	if got := decisions(records); len(got) != 0 {
		t.Errorf("a run that names no clip recorded %v", got)
	}
	opts.Clip = []string{view.Clips[0].ID}
	run("the run that names a clip")
	opts.Clip = nil
	if got := decisions(records); strings.Join(got, ", ") != strings.Join(want, ", ") {
		t.Errorf("the command line recorded %v, not %v", got, want)
	}
	if d := lastDecision(t, records); d.Final == nil || len(d.Final.Segments) == 0 || d.Changes == nil || !d.Changes.Unchanged {
		t.Errorf("a clip rendered as it was proposed was recorded as %+v", d)
	}

	p.Base = opts
	if err := p.Render(ctx, RenderRequest{Plan: plan, Clips: []string{view.Clips[0].ID}, Preview: true}); err != nil {
		t.Fatal(err)
	}
	if got := decisions(records); len(got) != len(want) {
		t.Errorf("a preview was recorded: %v", got)
	}
	if err := p.RenderJob(ctx, NewRenderID(), RenderRequest{Plan: plan, Clips: []string{view.Clips[0].ID}}, nil, Host{}); err != nil {
		t.Fatal(err)
	}
	if got := decisions(records); len(got) != len(want)+1 || got[len(got)-1] != want[0] {
		t.Errorf("a render of the app recorded %v after %v", got, want)
	}
}

// A render whose record cannot be written says so in the log and is still
// a render, and --no-record records nothing and says nothing.
func TestARenderThatCannotBeRecordedSaysSo(t *testing.T) {
	t.Parallel()
	fsys, path, records := trainingFixture(t)
	plan, clips, err := LoadClips(fsys, path)
	if err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	e := NewEngine(runlog.New(&log, false, false), NewMachine(fsys))
	e.Records = records
	(&runner{e: e, opts: Options{NoRecord: true, Clip: []string{clips[0].ID}}}).recordRendered(plan, clips[0])
	if got := decisions(records); len(got) != 0 {
		t.Errorf("recorded though the run was asked to record nothing: %v", got)
	}
	records.Files = afero.NewReadOnlyFs(fsys)
	(&runner{e: e, opts: Options{Clip: []string{clips[0].ID}}}).recordRendered(plan, clips[0])
	if n := strings.Count(log.String(), "could not record the render of "+clips[0].Basename()); n != 1 {
		t.Errorf("the lost record was said %d times:\n%s", n, log.String())
	}
}

// An edit that cannot be recorded for training is saved all the same, and
// the program hears of the record it lost, once for each edit, whichever
// way the edit came: a clip removed or put back, a cut, an undo.
func TestAnEditThatCannotBeRecordedIsHeardOf(t *testing.T) {
	t.Parallel()
	fsys, path, records := trainingFixture(t)
	records.Files = afero.NewReadOnlyFs(fsys)
	var lost []string
	records.Lost = func(err error) { lost = append(lost, err.Error()) }
	heard := func(what, event string) {
		t.Helper()
		if len(lost) != 1 || !strings.HasPrefix(lost[0], "clip 01, "+event+": ") {
			t.Errorf("%s, the program heard %q", what, lost)
		}
		lost = nil
	}
	rejected := func() bool {
		t.Helper()
		_, clips, err := LoadClips(fsys, path)
		if err != nil {
			t.Fatal(err)
		}
		return clips[0].Rejected
	}

	before := snapshotOf(fsys, records, filepath.Dir(path), []string{path})
	if err := SetRejected(fsys, records, path, "01", true); err != nil || !rejected() {
		t.Fatalf("the clip was not removed: %v", err)
	}
	heard("a clip removed", DecisionRejected)

	if _, err := ChangeBetween(before, snapshotOf(fsys, records, filepath.Dir(path), []string{path})).Undo(); err != nil || rejected() {
		t.Fatalf("the removal was not undone: %v", err)
	}
	heard("a removal undone", DecisionKept)

	if err := Reshape(fsys, records, path, "01", Gesture{Kind: "cut", From: 15.5, To: 16.5, ToWords: true}, trainingTranscript(), 0.1, nil); err != nil {
		t.Fatal(err)
	}
	heard("a cut made", DecisionEdited)

	// A program that asked to hear of nothing is not told, and the edit is
	// saved.
	records.Lost = nil
	if err := SetRejected(fsys, records, path, "01", true); err != nil || !rejected() {
		t.Fatalf("the clip was not removed: %v", err)
	}
}
