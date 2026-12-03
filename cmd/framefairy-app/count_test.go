package main

import (
	"context"
	"testing"
	"time"

	"framefairy/engine"
)

// A search says how many clips it was asked for, from the moment it is
// asked for to the moment it is over, so the clip list holds that many rows
// open, not what the workspace would ask for now. The first search of an
// episode was once asked for by the Go side, and the workspace worked out
// another number and opened three rows for a search that looked for six.
func TestASearchSaysHowManyItWasAskedFor(t *testing.T) {
	d := open(t)
	ep := d.add("a", minutes5)
	d.idle(ep)
	job := d.svc.search(ep, engine.PlanRequest{From: 0, To: 60, Count: 4, Min: 5, Replan: true}, "", 0)
	if job.Count != 4 {
		t.Fatalf("the search was asked for 4 and says %d", job.Count)
	}
	d.idle(ep)
	for _, j := range d.svc.Jobs() {
		if j.ID == job.ID && j.Count != 4 {
			t.Fatalf("the search, %s, says it was asked for %d", j.State, j.Count)
		}
	}
}

// A search asked for with its window alone, the way the workspace asks,
// looks for the numbers typed last: how many clips and how long. On a
// busy Mac a Target typed and Search pressed at once searched with the
// number from before the typing, because the press read it from the
// state the typing had not answered yet, issue #877. With nothing typed
// it looks for what the window suggests, the count the workspace shows.
//
// Not parallel: open sets HOME for the whole process.
func TestASearchAsksForTheNumbersTypedLast(t *testing.T) {
	d := open(t)
	ep := d.add("a", minutes5)
	d.idle(ep)
	ctx := context.Background()
	st, err := d.svc.State(ctx, ep)
	if err != nil || st.Window == nil {
		t.Fatalf("no window to search: %v", err)
	}
	w := st.Window
	if w.Typed != 0 || w.Count < 1 {
		t.Fatalf("the test needs a window with nothing typed and a count: %+v", w.WindowLimits)
	}
	suggested := w.Count
	job := d.svc.search(ep, engine.PlanRequest{From: w.From, To: w.To, Replan: true}, "", 0)
	if job.Count != suggested {
		t.Errorf("with nothing typed the search looks for %d clips, the window shows %d", job.Count, suggested)
	}
	d.idle(ep)
	if _, err := d.svc.SetSearch(ctx, ep, 2, 11, 24, "target"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.svc.SetSearch(ctx, ep, 2, 11, 24, "min"); err != nil {
		t.Fatal(err)
	}
	job = d.svc.search(ep, engine.PlanRequest{From: w.From, To: w.To, Replan: true}, "", 0)
	if job.Count != 2 || job.Min != 11 {
		t.Errorf("2 clips of 11 s typed, the search looks for %d of %v s", job.Count, job.Min)
	}
	d.idle(ep)
}

// A search the queue will not start says which window it was asked for,
// so its row and its Continue are about that window. It wrote no record,
// so Continue does not take up the one on disk, which is an older
// search's, about another window.
//
// On the real disk: the record lies beside an episode ffmpeg made and reads.
func TestARefusedSearchKeepsItsWindow(t *testing.T) {
	d := open(t)
	ep := d.add("a", minutes5)
	d.idle(ep)
	// An older search of another window, stopped, left on disk.
	older := engine.JobRecord{ID: engine.SearchID, Kind: engine.JobSearch, From: 0, To: 60, Count: 1,
		Min: 5, Step: engine.StepStopped, Asked: time.Now()}
	if err := engine.WriteJob(disk, ep, older); err != nil {
		t.Fatal(err)
	}
	d.svc.jobs.shutDown()
	refused := d.svc.search(ep, engine.PlanRequest{From: 120, To: 180, Count: 2, Min: 5}, "", 0)
	if refused.State != JobFailed || refused.JobRecord.ID != "" {
		t.Fatalf("the search was %s with record %q, not refused", refused.State, refused.JobRecord.ID)
	}
	if refused.From != 120 || refused.To != 180 || refused.Count != 2 {
		t.Fatalf("the refused search says %.0f to %.0f for %d", refused.From, refused.To, refused.Count)
	}
	again := d.svc.carryOn(refused.ID, "")
	if again.From != 120 || again.To != 180 {
		t.Fatalf("Continue asked for %.0f to %.0f, not the window that was refused", again.From, again.To)
	}
}

// A Continue of a search that was called off once its clips were written
// has nothing left to write, and says how many the search it carries on
// had written, so its row does not say Nothing new found. Read from the
// plan, so it is true after the app was closed and opened again. Tim's
// report of 25 October, 21.40.
//
// On the real disk: the record and the plan lie beside an episode ffmpeg
// made and reads.
func TestAContinueCountsTheClipsOfTheSearchItCarriesOn(t *testing.T) {
	d := open(t)
	ep := d.add("a", minutes5)
	d.idle(ep)
	var found Job
	for _, j := range d.svc.Jobs() {
		if j.Episode == ep && j.Kind == engine.JobSearch {
			found = j
		}
	}
	if found.State != JobDone || found.Written == 0 {
		t.Fatalf("the search ended %s with %d clips, and this test needs one that wrote clips", found.State, found.Written)
	}
	// Called off after it wrote them, the way Cancel leaves its record.
	stopped := engine.JobRecord{ID: engine.SearchID, Kind: engine.JobSearch, From: found.From, To: found.To,
		Count: found.Count, Min: found.Min, Max: 30, Pass: 1, Step: engine.StepStopped, Asked: time.Now()}
	if err := engine.WriteJob(disk, ep, stopped); err != nil {
		t.Fatal(err)
	}
	d.close()
	d.reopen()
	o := d.outcome(ep)
	if !o.stopped {
		t.Fatalf("opened again, the search says %+v, not stopped", o)
	}
	j, _ := d.svc.jobs.find(ep, "search")
	again := d.svc.carryOn(j.ID, "")
	if again.Carried != found.Written {
		t.Fatalf("Continue carries on a search that wrote %d clips and says %d", found.Written, again.Carried)
	}
	d.idle(ep)
	for _, j := range d.svc.Jobs() {
		if j.ID == again.ID && j.Written+j.Carried == 0 {
			t.Fatalf("the search carried on ended %s and says it found nothing", j.State)
		}
	}
}
