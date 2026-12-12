package main

import (
	"encoding/json"
	"reflect"
	"testing"

	"framefairy/engine"
	"framefairy/engine/runlog"
)

func cardJob(kind, state, step, lane string, progress *runlog.Event, underway ...runlog.Underway) Job {
	j := Job{ID: "j", Episode: "e", Label: "find clips", State: state, Lane: lane, Progress: progress, Underway: underway}
	j.Kind, j.Step = kind, step
	return j
}

func whats(cards []CardView) [][3]any {
	var out [][3]any
	for _, c := range cards {
		out = append(out, [3]any{c.Key, c.What, c.Left})
	}
	return out
}

// A search's clip and a clip made with I or O come in the same way, each
// with what is done to it in the app's words, and a search's never with
// the search's time left, which is the whole search's and not its clip's.
func TestEveryCardOnItsWaySaysWhatIsDoneToIt(t *testing.T) {
	busy := &runlog.Event{Kind: runlog.EventProgress, Fraction: 0.6, Remaining: 2}
	search := cardJob(engine.JobSearch, JobRunning, engine.StepFinding, LaneFinding, busy,
		runlog.Underway{N: 4, Start: 900, End: 925, Title: "Ein Moment", Step: engine.StepFraming})
	search.ID = "s"
	hand := cardJob(engine.JobClip, JobRunning, engine.StepFraming, LaneFraming, busy,
		runlog.Underway{N: 1, Start: 1000, End: 1025, Step: engine.StepFraming, Clip: "clips-hand.json/h03"})
	got := append(cardsOf(search), cardsOf(hand)...)
	want := [][3]any{{"s/4", "Placing the crop", ""}, {"clips-hand.json/h03", "Placing the crop", "About 0:05 left"}}
	if !reflect.DeepEqual(whats(got), want) {
		t.Errorf("the cards said %v, not %v", whats(got), want)
	}
	if got[0].Fraction != -1 || got[1].Fraction != 0.6 {
		t.Errorf("the search's card filled to %v and the hand's to %v, not -1 and 0.6", got[0].Fraction, got[1].Fraction)
	}
	waiting := cardJob(engine.JobClip, JobQueued, engine.StepWaiting, LaneFraming, nil, runlog.Underway{N: 1, Start: 5000, End: 5000, Step: engine.StepWaiting})
	if c := cardsOf(waiting); c[0].What != "Waiting to place the crop" || !c[0].Guessed || c[0].Span[0] != [2]float64{5000, 5000} {
		t.Errorf("a clip waiting its turn showed %+v", c[0])
	}
	hearing := cardJob(engine.JobClip, JobRunning, engine.StepHearing, LaneHearing, nil, runlog.Underway{N: 1, Start: 5000, End: 5000, Step: engine.StepHearing})
	if c := cardsOf(hearing); c[0].What != "Transcribing" || c[0].Fraction != 0 {
		t.Errorf("a clip whose words are transcribed, with nothing done yet, showed %+v", c[0])
	}
}

// A clip whose job was cut off, called off or failed stays where it
// would have appeared and says so there, where it lies and never why,
// which is said whole in a toast, issue #450. Only work that failed is
// marked failed, so it is said in red.
func TestACardWhoseJobStoppedSaysSo(t *testing.T) {
	for _, c := range []struct {
		state, what string
		failed      bool
	}{
		{JobInterrupted, "Interrupted. Click Continue", false},
		{JobStopped, "Stopped. Click Continue", false},
		{JobFailed, "Failed. Click Continue", true},
	} {
		j := cardJob(engine.JobClip, c.state, "", LaneFraming, nil, runlog.Underway{N: 1, Start: 3600, End: 3600, Step: c.state})
		j.Error = "nothing is said after 1:00:00"
		got := cardsOf(j)[0]
		if !got.Stopped || got.What != c.what || got.Left != "1:00:00" || got.Failed != c.failed || (got.Error != "") != c.failed {
			t.Errorf("a card whose job is %s showed %+v", c.state, got)
		}
	}
	for _, state := range []string{JobDone, JobCancelled} {
		if got := cardsOf(cardJob(engine.JobSearch, state, "", LaneFinding, nil, runlog.Underway{N: 1, Start: 1, End: 2})); got != nil {
			t.Errorf("a job %s still had cards %+v", state, got)
		}
	}
}

// One card carries a search's fill, the one named first, and keeps it
// while it is on its way, so a card named after it never takes it, and
// passes it on once it is written. A clip made by hand carries nothing.
func TestTheCardNamedFirstCarriesTheSearch(t *testing.T) {
	carries := func(j Job) (out []string) {
		for _, c := range cardsOf(j) {
			if c.Carries {
				out = append(out, c.Key)
			}
		}
		return out
	}
	u := func(n int, start float64) runlog.Underway {
		return runlog.Underway{N: n, Start: start, End: start + 25, Step: engine.StepFitting}
	}
	search := cardJob(engine.JobSearch, JobRunning, engine.StepFinding, LaneFinding, nil, u(3, 100), u(2, 900))
	search.ID = "s"
	if got := carries(search); !reflect.DeepEqual(got, []string{"s/2"}) {
		t.Errorf("%v carried the search, not the card named first, s/2", got)
	}
	search.Underway = []runlog.Underway{u(3, 100), u(4, 50)}
	if got := carries(search); !reflect.DeepEqual(got, []string{"s/3"}) {
		t.Errorf("once s/2 was written, %v carried the search, not s/3", got)
	}
	hand := cardJob(engine.JobClip, JobRunning, engine.StepFraming, LaneFraming, nil, u(1, 100))
	if got := carries(hand); got != nil {
		t.Errorf("a clip made by hand carried %v", got)
	}
}

// A job reaches the window with its line and its cards, however it is
// sent, and a search keeps the keys of its clips in the order they came,
// written or not, so its rows keep their places.
func TestAJobIsSentWithWhatTheWindowShows(t *testing.T) {
	j := cardJob(engine.JobSearch, JobRunning, engine.StepFinding, LaneFinding, nil)
	j.onTheWay(runlog.Event{Underway: []runlog.Underway{{N: 1, Start: 10, End: 30, Clip: "clips.json/02", Step: engine.StepFraming}}})
	j.onTheWay(runlog.Event{Found: 1, Underway: []runlog.Underway{{N: 2, Start: 5, End: 25, Clip: "clips.json/01", Step: engine.StepFraming}}})
	if want := []string{"clips.json/02", "clips.json/01"}; !reflect.DeepEqual(j.Named, want) {
		t.Errorf("the search named %v, not %v", j.Named, want)
	}
	body, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	var sent struct {
		Line  *StepLine  `json:"line"`
		Cards []CardView `json:"cards"`
	}
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatal(err)
	}
	if sent.Line == nil || sent.Line.What != "Finding clips" || len(sent.Cards) != 1 || sent.Cards[0].Key != "clips.json/01" {
		t.Errorf("the job was sent with the line %+v and the cards %+v", sent.Line, sent.Cards)
	}
}

// A search and a render say which step they are in, in the app's own
// words and never the engine's, and waiting says what it waits to do by
// the lane it waits for. No count of clips found, which the cards show.
func TestAJobSaysItsStepInItsOwnWords(t *testing.T) {
	found := &runlog.Event{Kind: runlog.EventProgress, Text: "2 of 12 found", Fraction: 0.4, Remaining: 61}
	if got, want := lineOf(cardJob(engine.JobSearch, JobRunning, engine.StepFinding, LaneFinding, found), engine.StepFinding),
		(StepLine{What: "Finding clips", Left: "About 1:05 left", Fraction: 0.4}); got != want {
		t.Errorf("finding said %+v, not %+v", got, want)
	}
	if got := lineOf(cardJob(engine.JobRender, JobRunning, engine.StepRendering, LaneRendering, nil), engine.StepRendering); got.What != "Rendering" {
		t.Errorf("a render said %q", got.What)
	}
	for lane, want := range map[string]string{
		LaneHearing:   "Waiting to transcribe",
		LaneFinding:   "Waiting to find clips",
		LaneRendering: "Waiting to render",
	} {
		if got := lineOf(cardJob(engine.JobSearch, JobQueued, engine.StepWaiting, lane, nil), engine.StepWaiting); got.What != want || got.Fraction != -1 {
			t.Errorf("waiting for %s said %+v, not %q", lane, got, want)
		}
	}
}

// Transcribing fills from 0 over what is left to transcribe, the engine's
// own share, so a window transcribed in part already does not start half
// full, and the speech model loading counts as nothing done yet.
func TestTranscribingFillsFromNothing(t *testing.T) {
	loading := &runlog.Event{Kind: runlog.EventProgress, Text: "loading the speech model", Fraction: -1, Remaining: -1}
	first := &runlog.Event{Kind: runlog.EventProgress, Text: "transcribing", Fraction: 0.1, Remaining: 90}
	for _, c := range []struct {
		p    *runlog.Event
		want float64
	}{{loading, 0}, {nil, 0}, {first, 0.1}} {
		if got := lineOf(cardJob(engine.JobSearch, JobRunning, engine.StepHearing, LaneHearing, c.p), engine.StepHearing); got.Fraction != c.want {
			t.Errorf("transcribing with %+v filled to %v, not %v", c.p, got.Fraction, c.want)
		}
	}
}

// Work told to stop says Stopping on its row and its cards, where it got
// to, until it has stopped, so the window lays only a press Go has not
// answered over them.
func TestWorkToldToStopSaysStopping(t *testing.T) {
	busy := &runlog.Event{Kind: runlog.EventProgress, Fraction: 0.6, Remaining: 2}
	for _, j := range []Job{
		cardJob(engine.JobSearch, JobRunning, engine.StepFinding, LaneFinding, busy, runlog.Underway{N: 1, Start: 100, End: 125, Step: engine.StepFraming}),
		cardJob(engine.JobClip, JobRunning, engine.StepFraming, LaneFraming, busy, runlog.Underway{N: 1, Start: 100, End: 125, Step: engine.StepFraming}),
	} {
		j.Stopping = true
		if line := lineOf(j, j.Step); line.What != "Stopping" || !line.Still || line.Fraction != 0.6 {
			t.Errorf("a %s told to stop said %+v on its row", j.Kind, line)
		}
		if c := cardsOf(j)[0]; c.What != "Stopping" || !c.Still {
			t.Errorf("a %s told to stop showed %+v on its card", j.Kind, c)
		}
	}
}
