package engine

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/afero"

	"framefairy/engine/runlog"
)

// speedRecords are records of a test's own, in memory, with no timings
// yet.
func speedRecords() *Records {
	return NewRecords(afero.NewMemMapFs(), "/home/tim/.framefairy/training",
		"/home/tim/.framefairy/speed.json")
}

// A search measured against the one before it: 20 seconds loading, 30
// reading, 30 thinking at 50 tokens a second, 4 a clip for twelve clips, 10
// a clip asking again about the clips well off the length, 1.5 a clip of
// framing at the end, with one framer. Until the answer says otherwise,
// one clip is fitted and two are framed after it, so 141 in all.
var lastTime = searchSpeed{Version: speedVersion, Load: 20, Read: 1000, Thought: 30, Rate: 50,
	Clip: 4, Fit: 10, Tail: 1.5, Runs: 1}

// clockFor is a search clock measured against past, as a search makes one.
func clockFor(past searchSpeed) *searchClock {
	return &searchClock{clock: SystemClock{}, past: past, known: true}
}

func TestASearchWithNothingToGoOnSaysNoShare(t *testing.T) {
	f, r := searchProgress(searchNow{Part: partReading, Chars: 30000, Count: 12, Local: true}, searchSpeed{}, false)
	if f != runlog.Unknown || r != runlog.Unknown {
		t.Errorf("share %v, left %v", f, r)
	}
}

// Whatever happens, in whatever order the parts report, the share never
// goes back and never claims the whole before the search is over. The
// time left is a number or nothing.
func TestTheShareOnlyGrows(t *testing.T) {
	now := searchNow{Chars: 30000, Count: 12, Local: true, Loads: true, Budget: -1}
	clock := clockFor(lastTime)
	last := -1.0
	check := func(what string) {
		t.Helper()
		f, r := clock.measure(now)
		if f < last-1e-9 {
			t.Errorf("%s: share went back from %.4f to %.4f", what, last, f)
		}
		if f < 0 || f > 0.99 || (r < 0 && r != runlog.Unknown) {
			t.Errorf("%s: share %.4f, left %.1f", what, f, r)
		}
		last = f
	}
	now.Part = partLoading
	for _, at := range []float64{0, 5, 19, 25, 60} {
		now.InPart = at
		check("loading")
	}
	now.Part, now.InPart = partReading, 0
	for done := 0; done <= 9000; done += 1500 {
		now.ReadDone, now.ReadOf = done, 9000
		now.InPart += 3
		check("reading")
	}
	now.InPart = 80 // it has read it all and has not begun to think
	check("read")
	now.Part, now.InPart = partThinking, 0
	for thought := 0; thought < 4000; thought += 500 {
		now.Thought = thought
		now.InPart += 10
		check("thinking")
	}
	now.Part, now.InPart = partWriting, 0
	for clip := 0; clip < 12; clip++ {
		// Some clips come quickly and some take far longer than before.
		// Time only goes forward.
		for _, wait := range []float64{0, 2, 4, 24} {
			now.InPart += wait
			check("writing")
		}
		// Four of them are held back to be fitted to the length, which
		// the estimate learns of only as they come.
		now.Named++
		if clip%3 == 1 {
			now.Held++
		} else {
			now.Taken++
		}
		if clip > 1 && now.Framed < now.Taken-1 {
			now.Framed++
			now.Landed++
		}
		check("a clip taken")
	}
	// The four held back are asked for again, which takes far longer than
	// before, and the framing of what was taken goes on meanwhile.
	now.Part, now.InPart = partFitting, 0
	check("the answer whole")
	now.FitOf = 4
	for _, wait := range []float64{0, 5, 10, 60, 600} {
		now.InPart += wait
		check("fitting")
		now.FitDone = min(now.FitDone+1, 4)
		check("a clip fitted")
		if now.Framed < now.Taken {
			now.Framed++
			now.Landed++
		}
	}
	now.Taken = 12
	now.Part, now.InPart, now.FramedAt = partFraming, 0, now.Framed
	for now.Framed < 12 {
		now.Framed++
		now.Landed++
		now.InPart++
		check("framing")
	}
}

// The model asked again about clips well off the length is part of the
// search, and the fill says so: every clip it took has landed and the
// fill is still short of its end by the fitting and the framing after it.
// It went to its end the moment the last clip taken had landed, and stood
// there full while the model was asked about the two it held back.
func TestAFitKeepsTheFillShortOfTheEnd(t *testing.T) {
	past := lastTime
	now := searchNow{Part: partFitting, Chars: 30000, Count: 12, Local: true, Budget: -1,
		Named: 12, Held: 2, FitOf: 2, Taken: 10, Framed: 10, Landed: 10}
	f, left := searchProgress(now, past, true)
	// 23 of 131 seconds are still to go, the fitting and the framing, with
	// nothing to load.
	if left < 22.9 || left > 23.1 {
		t.Errorf("left %.1f, want 23", left)
	}
	if f > 0.86 {
		t.Errorf("share %.3f with the fitting still to do", f)
	}
	// Halfway through the fitting by the clock is halfway through its part.
	now.InPart = 10
	half, _ := searchProgress(now, past, true)
	if want := (108 + 10) / 131.0; half < want-0.01 || half > want+0.01 {
		t.Errorf("share %.3f, want %.3f", half, want)
	}
	// A model this machine has never timed at a fit is measured against
	// the stand-in's, never against nothing.
	past.Fit = 0
	if _, left := searchProgress(searchNow{Part: partFitting, Chars: 30000, Count: 12,
		Local: true, Named: 12, Held: 2, FitOf: 2, Taken: 10, Framed: 10, Landed: 10}, past,
		true); left < 2*measuredLocal.Fit {
		t.Errorf("left %.1f without a timed fit", left)
	}
	// A model in the cloud is never asked again, so it has no fitting.
	cloud := searchNow{Part: partFraming, Chars: 30000, Count: 12, Named: 12, Taken: 12,
		Framed: 11, FramedAt: 11, Landed: 11}
	if _, left := searchProgress(cloud, past, true); left > 3 {
		t.Errorf("left %.1f in the cloud", left)
	}
}

func TestTheModelsOwnCountBeatsTheClock(t *testing.T) {
	now := searchNow{Part: partReading, Chars: 30000, Count: 12, Local: true, Loads: true,
		InPart: 3, ReadDone: 8000, ReadOf: 10000}
	byCount, _ := searchProgress(now, lastTime, true)
	now.ReadOf = 0
	byClock, _ := searchProgress(now, lastTime, true)
	if byCount <= byClock {
		t.Errorf("four fifths read reads %.3f, three seconds of thirty reads %.3f", byCount, byClock)
	}
}

func TestWritingNeverRunsPastTheClipBeingWritten(t *testing.T) {
	now := searchNow{Part: partWriting, Chars: 30000, Count: 12, Named: 2, InPart: 1000}
	f, _ := searchProgress(now, lastTime, true)
	now.Named = 3
	after, _ := searchProgress(now, lastTime, true)
	if f >= after {
		t.Errorf("waiting on the third clip reads %.3f, the third clip taken reads %.3f", f, after)
	}
}

func TestAServerAlreadyRunningHasNothingToLoad(t *testing.T) {
	now := searchNow{Part: partReading, Chars: 30000, Count: 12, Local: true, Loads: false, Budget: -1}
	_, left := searchProgress(now, lastTime, true)
	// 30 reading, 30 thinking, 48 writing, 10 fitting, 3 framing, and none
	// of the 20 loading.
	if left < 120 || left > 122 {
		t.Errorf("left %.1f", left)
	}
}

// A budget is the most the model will think, however long it thought the
// time before. 500 tokens at 50 a second is 10 seconds, not 30, so 101
// are left: 30 reading, 10 thinking, 48 writing, 10 fitting and 3 framing.
func TestABudgetShortensTheThinking(t *testing.T) {
	now := searchNow{Part: partReading, Chars: 30000, Count: 12, Local: true, Budget: 500}
	if _, left := searchProgress(now, lastTime, true); left < 100 || left > 102 {
		t.Errorf("left %.1f, want 101", left)
	}
	// Halfway through the budget by its own count is halfway through the
	// thinking, whatever the clock says.
	now.Part, now.Thought, now.InPart = partThinking, 250, 1
	f, _ := searchProgress(now, lastTime, true)
	want := (30 + 5) / 101.0
	if f < want-0.01 || f > want+0.01 {
		t.Errorf("share %.3f, want %.3f", f, want)
	}
}

// A local model this machine has never timed is measured against the
// stand-in rather than not at all. A record of what an older version
// measured is no record.
func TestALocalModelSaysHowFarItIsTheFirstTime(t *testing.T) {
	r := speedRecords()
	if got, known := r.pastSpeed("local:new", true); !known || got != measuredLocal {
		t.Errorf("got %+v %v", got, known)
	}
	// A model in the cloud the app knows is measured against a guess of its
	// own, never against a local model, and one nobody knows not at all.
	if got, known := r.pastSpeed("claude-sonnet-5", false); !known || got != measuredCloud {
		t.Errorf("a model in the cloud: %+v %v", got, known)
	}
	if _, known := r.pastSpeed("claude-somebody-9", false); known {
		t.Error("a model nobody knows was given a guess")
	}
	old := `{"local:old": {"load": 24, "read": 127, "clip": 1, "tail": 28, "runs": 1}}`
	if fsys, path := r.Files, r.speeds; afero.WriteFile(fsys, path, []byte(old), 0o644) != nil {
		t.Fatal("the old record was not written")
	}
	if got, _ := r.pastSpeed("local:old", true); got != measuredLocal {
		t.Errorf("an old record was read as a new one: %+v", got)
	}
}

func TestTimingsAreKeptPerModelAndBlended(t *testing.T) {
	r := speedRecords()
	if _, known := r.pastSpeed("gemma", false); known {
		t.Fatal("a record out of nowhere")
	}
	r.keepSpeed("gemma", searchSpeed{Load: 20, Read: 1000, Thought: 20, Rate: 40, Clip: 4, Tail: 2, Runs: 1}, true)
	r.keepSpeed("gemma", searchSpeed{Load: 40, Read: 3000, Thought: 40, Rate: 60, Clip: 6, Tail: 4, Runs: 1}, true)
	// Against a server that was already running, and without thinking:
	// neither loading nor the speed of thought is measured.
	r.keepSpeed("gemma", searchSpeed{Load: 0, Read: 2000, Thought: 0, Clip: 5, Tail: 3, Runs: 1}, false)
	got, known := r.pastSpeed("gemma", false)
	want := searchSpeed{Version: speedVersion, Load: 30, Read: 2000, Thought: 15, Rate: 50,
		Clip: 5, Tail: 3, Runs: 3}
	if !known || got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got, _ := r.pastSpeed("claude-sonnet-5", false); got != measuredCloud {
		t.Error("one model's timings were taken for another's")
	}

	// A search that asked again times the fit. One that did not keeps it.
	r.keepSpeed("gemma", searchSpeed{Read: 2000, Clip: 5, Tail: 3, Fit: 10, Runs: 1}, false)
	r.keepSpeed("gemma", searchSpeed{Read: 2000, Clip: 5, Tail: 3, Fit: 20, Runs: 1}, false)
	r.keepSpeed("gemma", searchSpeed{Read: 2000, Clip: 5, Tail: 3, Runs: 1}, false)
	if got, _ := r.pastSpeed("gemma", false); got.Fit != 15 {
		t.Errorf("fit %.1f, want 15", got.Fit)
	}

	// A record nobody could have measured is no record.
	r.keepSpeed("broken", searchSpeed{Read: 0, Clip: 5, Runs: 1}, false)
	if _, known := r.pastSpeed("broken", false); known {
		t.Error("a search with no reading was kept")
	}
	if fsys, path := r.Files, r.speeds; afero.WriteFile(fsys, path, []byte("{not json"), 0o644) != nil {
		t.Fatal("the broken record was not written")
	}
	if _, known := r.pastSpeed("gemma", false); known {
		t.Error("a broken file was read as a record")
	}
	r.keepSpeed("gemma", searchSpeed{Load: 20, Read: 1000, Clip: 4, Tail: 2, Runs: 1}, true)
	if _, known := r.pastSpeed("gemma", false); !known {
		t.Error("a broken file was not replaced")
	}
}

// Many searches finishing at once, each on its own goroutine, keep every
// timing they report.
func TestTimingsKeptFromSeveralSearchesAtOnce(t *testing.T) {
	r := speedRecords()
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.keepSpeed("model", searchSpeed{Read: float64(1000 + i), Clip: 4, Runs: 1}, false)
			r.pastSpeed("model", false)
		}()
	}
	wg.Wait()
	if got, _ := r.pastSpeed("model", false); got.Runs != 16 {
		t.Errorf("%d of 16 searches kept", got.Runs)
	}
}

// A real search against the fake model, twice. The first is measured
// against the stand-in and leaves its own timings, which the second is
// measured against. Both say how far they are, and every clip that lands
// is in the progress the app hears.
//
// On the real disk: a search runs ffmpeg on the episode.
func TestASearchSaysHowFarItIs(t *testing.T) {
	t.Parallel()
	source := testEpisode(t, "40")
	var heard, asked int32
	server := fakeModel(t, &asked)
	defer server.Close()

	var mu sync.Mutex
	var progress []runlog.Event
	log := runlog.New(&bytes.Buffer{}, false, false)
	log.SetSink(func(ev runlog.Event) {
		if ev.Kind == runlog.EventProgress {
			mu.Lock()
			progress = append(progress, ev)
			mu.Unlock()
		}
	})
	e := NewEngine(log, NewMachine(disk))
	e.OpenRecognizer = func(string) (Recognizer, error) { return fakeRecognizer{&heard}, nil }
	r := ownRecords(e)
	base := DefaultOptions()
	base.LLMURL = server.URL
	base.ASRModel = t.TempDir()
	base.Width, base.Height = 360, 640
	p := addedProject(t, e, source, base)
	ctx := context.Background()
	if err := p.Transcribe(ctx); err != nil {
		t.Fatal(err)
	}

	search := func(from float64) []runlog.Event {
		t.Helper()
		mu.Lock()
		progress = nil
		mu.Unlock()
		if _, err := p.Plan(ctx, PlanRequest{From: from, To: from + 20, Count: 1}); err != nil {
			t.Fatalf("plan: %v %s", err, p.LastError())
		}
		mu.Lock()
		defer mu.Unlock()
		return append([]runlog.Event(nil), progress...)
	}

	says := func(events []runlog.Event) {
		t.Helper()
		shared := false
		for _, ev := range events {
			if ev.Fraction != runlog.Unknown {
				shared = true
				if ev.Fraction < 0 || ev.Fraction > 0.99 {
					t.Errorf("share %v", ev.Fraction)
				}
			}
		}
		if !shared {
			t.Errorf("the search never said how far it was: %+v", events)
		}
	}
	first := search(0)
	says(first)
	found := 0
	for _, ev := range first {
		found = max(found, ev.Found)
	}
	if found != 1 {
		t.Errorf("the clip that landed was not in the progress: %+v", first)
	}
	if got, known := readSpeeds(r.Files, r.speeds)[plannerName(base)]; !known || !got.usable() {
		t.Fatalf("the first search left no timings under %s", plannerName(base))
	}
	says(search(20))
	if atomic.LoadInt32(&asked) != 2 {
		t.Errorf("the model was asked %d times", atomic.LoadInt32(&asked))
	}

	// One file per answer: the saved reply, with how the model got to it.
	replies, _ := filepath.Glob(filepath.Join(p.LogsDir(), "reply-*.json"))
	if len(replies) != 2 {
		t.Fatalf("%d saved replies", len(replies))
	}
	body, _ := os.ReadFile(replies[0])
	if !bytes.Contains(body, []byte(`"how"`)) || !bytes.Contains(body, []byte(`"completion_tokens"`)) {
		t.Errorf("the reply does not say how it was made:\n%s", body)
	}
	if _, err := os.Stat(filepath.Join(p.LogsDir(), "plan-response.json")); !os.IsNotExist(err) {
		t.Error("the answer was written twice")
	}
}

// A part that runs longer than it did before does not hold the time left
// still. Six clips asked for, four of them held back to be fitted: the
// fitting was timed at 10 seconds and the framing after it at 3, and for a
// minute past its estimate the search said About 0:05 left, and went on
// saying it. Past the estimate, with nothing counted, the clock no longer
// knows how long is left and says no time at all. Once the model has
// given a clip again, what is left is worked out from how fast it goes.
func TestTimeLeftDoesNotStandStillPastTheEstimate(t *testing.T) {
	past := lastTime
	now := searchNow{Part: partFitting, Chars: 30000, Count: 6, Local: true, Budget: -1,
		Named: 6, Held: 4, FitOf: 4, Taken: 2, Framed: 1, Landed: 1}
	for _, at := range []float64{5, 20, 39} {
		now.InPart = at
		if _, left := searchProgress(now, past, true); left <= 0 {
			t.Errorf("%.0f seconds into a fitting of 40 says no time left: %.1f", at, left)
		}
	}
	for _, at := range []float64{45, 60, 120} {
		now.InPart = at
		if _, left := searchProgress(now, past, true); left != runlog.Unknown {
			t.Errorf("%.0f seconds into a fitting of 40, with nothing given again, says %.1f "+
				"seconds left", at, left)
		}
	}
	// Two of four given again in 60 seconds: 60 more for the other two,
	// and the framing of the four and of the one still on its way.
	now.InPart, now.FitDone = 60, 2
	if _, left := searchProgress(now, past, true); left < 67 || left > 68 {
		t.Errorf("left %.1f, want 67.5", left)
	}
}

// The fitting takes as long as the clips the model is asked about, and
// the framing after it as long as the clips it waits on. Four clips held
// back are four times one, which is what the estimate said before.
func TestTheFittingAndTheFramingCountTheirClips(t *testing.T) {
	now := searchNow{Part: partFitting, Chars: 30000, Count: 6, Local: true, Budget: -1,
		Named: 6, Held: 1, FitOf: 1, Taken: 5, Framed: 5, Landed: 5}
	_, one := searchProgress(now, lastTime, true)
	now.Held, now.FitOf, now.Taken, now.Framed, now.Landed = 4, 4, 2, 2, 2
	_, four := searchProgress(now, lastTime, true)
	// 10 and 1.5 a clip, one framer.
	if one < 11.4 || one > 11.6 || four < 45.9 || four > 46.1 {
		t.Errorf("one clip to fit leaves %.1f, want 11.5, four leave %.1f, want 46", one, four)
	}
	// A clip asked about a second time is a clip more.
	now.FitOf = 5
	if _, again := searchProgress(now, lastTime, true); again <= four {
		t.Errorf("asking again leaves %.1f, no more than %.1f", again, four)
	}
	// In the framing, what it waits on is what was not framed when it
	// began: three clips at 1.5 a clip, one of them framed. Framed three
	// at a time, they take as long as one.
	frame := searchNow{Part: partFraming, Chars: 30000, Count: 6, Local: true, Budget: -1,
		Named: 6, Taken: 6, FramedAt: 3, Framed: 4, Landed: 4}
	if _, left := searchProgress(frame, lastTime, true); left < 2.9 || left > 3.1 {
		t.Errorf("left %.1f, want 3", left)
	}
	// Nothing left to frame is no time left, not a time it cannot say.
	done := frame
	done.FramedAt, done.Framed, done.InPart = 6, 6, 5
	if _, left := searchProgress(done, lastTime, true); left != 0 {
		t.Errorf("left %.1f with every clip framed", left)
	}
	frame.Framers, frame.Framed = 3, 3
	if _, left := searchProgress(frame, lastTime, true); left < 1.4 || left > 1.6 {
		t.Errorf("left %.1f with three framers, want 1.5", left)
	}
}

// The fitting is kept per clip and the framing per round of the framers,
// four clips at a time framed as long as one. A search that had
// nothing left to frame when the model stopped keeps the framing it had.
// It was kept as no time, which halved the record on every such search.
func TestTheTailIsKeptPerClip(t *testing.T) {
	r := speedRecords()
	r.keepSpeed("gemma", searchSpeed{Read: 1000, Clip: 4, Fit: 6, Tail: 4, Runs: 1}, false)
	r.keepSpeed("gemma", searchSpeed{Read: 1000, Clip: 4, Runs: 1}, false)
	if got, _ := r.pastSpeed("gemma", true); got.Tail != 4 || got.Fit != 6 {
		t.Errorf("tail %.1f, fit %.1f, want 4 and 6", got.Tail, got.Fit)
	}
}

// The model's answer to the fitting is counted clip by clip as it is
// written, never past the clips it was asked about, and a finished search
// keeps how long a clip took to fit and to frame after the answer.
func TestTheClockCountsTheFittingAndKeepsItPerClip(t *testing.T) {
	r := speedRecords()
	c := newSearchClock(runlog.New(&bytes.Buffer{}, false, false), SystemClock{}, r, "gemma", true, 30000, 6, -1)
	c.now.Framers = 4
	c.enter(partReading)
	c.enter(partWriting)
	for i := range 6 {
		c.named(i < 4)
		if i >= 4 {
			c.taken()
		}
	}
	c.answerDone()
	listen := c.fitAsk(4)
	answer := `{"clips": [{"slug": "a", "keep": [[1, 2]]}, {"slug": "b", "keep": [[3, 4]]},` +
		` {"slug": "c", "keep": [[5, 6]]}, {"slug": "d", "keep": [[7, 8]]}, {"slug": "e", "keep": [[9, 9]]}]}`
	for i := 0; i < len(answer); i += 7 {
		listen.text(answer[i:min(i+7, len(answer))])
	}
	c.mu.Lock()
	done, of := c.now.FitDone, c.now.FitOf
	c.mu.Unlock()
	if done != 4 || of != 4 {
		t.Errorf("%d of %d given again, want 4 of 4", done, of)
	}
	for range 4 {
		c.taken()
	}
	c.fitted(true)
	for range 6 {
		c.framed()
		c.landed()
	}
	// The parts took what the test says they did.
	c.mu.Lock()
	c.took[partReading], c.took[partWriting], c.took[partFitting] = 30, 12, 40
	c.framingAt = c.lastFramed.Add(-time.Duration(12 * float64(time.Second)))
	c.mu.Unlock()
	c.finish(true)
	got, _ := r.pastSpeed("gemma", true)
	// 40 seconds for four clips, and 12 for the six still to frame, in two
	// rounds of four framers.
	if got.Fit != 10 || got.Tail != 6 || got.Clip != 2 {
		t.Errorf("fit %.2f, tail %.2f, clip %.2f, want 10, 6 and 2", got.Fit, got.Tail, got.Clip)
	}
}

// A recipe that never asks again about a clip, as middle, has no fitting
// to wait for, so the time left never holds one: the clip asked about and
// the round of framing it would wait on.
func TestASearchThatNeverFitsLeavesOutTheFitting(t *testing.T) {
	now := searchNow{Part: partThinking, Chars: 30000, Count: 6, Local: true, Budget: -1, Framers: 1}
	_, fits := searchProgress(now, measuredLocal, true)
	now.NoFit = true
	_, never := searchProgress(now, measuredLocal, true)
	if want := measuredLocal.Fit + measuredLocal.Tail; math.Abs(fits-never-want) > 0.01 {
		t.Errorf("%.2f s left with a fitting and %.2f without, want %.0f between", fits, never, want)
	}
}

// A local model thinks to its budget, which follows the window, so a
// search of a long window after one of a short window is not taken for a
// quarter of its thought. The fill follows the tokens, and the clock does
// not run ahead of a model that thinks slower than before.
func TestTheThinkingIsTheBudget(t *testing.T) {
	past := measuredLocal
	past.Thought = 7.5 // a five minute window, 512 tokens
	now := searchNow{Part: partThinking, Chars: 27000, Count: 6, Local: true, Budget: 2048,
		Framers: 4, Thought: 1024, InPart: 30}
	_, left := searchProgress(now, past, true)
	thinkLeft := 1024 / past.Rate
	if left < thinkLeft {
		t.Errorf("%.1f s left, with %.1f s of thought still to come", left, thinkLeft)
	}
	share := func(thought int, inPart float64) float64 {
		n := now
		n.Thought, n.InPart = thought, inPart
		f, _ := searchProgress(n, past, true)
		return f
	}
	if a, b := share(1024, 15), share(1024, 60); a != b {
		t.Errorf("the clock moved the fill while the count stood: %.3f, then %.3f", a, b)
	}
	if a, b := share(1024, 15), share(1536, 15); b <= a {
		t.Errorf("the count did not move the fill: %.3f, then %.3f", a, b)
	}
}

// middle writes its stories faster than the framers frame one, so every
// one of them waits when the model stops, and the time left counts that
// from the start rather than finding it out when the answer is in.
func TestEveryClipWaitsWhenTheModelWritesFast(t *testing.T) {
	now := searchNow{Count: 6, Framers: 4}
	if got := stillToFrame(now, 0.5, 16); got != 6 {
		t.Errorf("%d clips wait after six written in three seconds, want 6", got)
	}
	if got := stillToFrame(now, 16, 16); got != 1 {
		t.Errorf("%d clips wait after six written as fast as they are framed, want 1", got)
	}
	writing := searchNow{Part: partWriting, Chars: 27000, Count: 6, Local: true, NoFit: true,
		Budget: 2048, Framers: 4, Named: 5, Taken: 5, InPart: 2}
	_, before := searchProgress(writing, measuredLocal, true)
	framing := writing
	framing.Part, framing.Named, framing.Taken, framing.InPart = partFraming, 6, 6, 0
	_, after := searchProgress(framing, measuredLocal, true)
	if after > before+1 {
		t.Errorf("the time left went from %.1f s to %.1f s when the answer was in", before, after)
	}
}

// The time left goes down with the clock. An estimate above it for a
// report is not shown, and one that stays above is.
func TestTheTimeLeftGoesUpOnlyWhenItStaysUp(t *testing.T) {
	c := &searchClock{clock: SystemClock{}}
	at := time.Unix(1000, 0)
	if got := c.steadyLeft(15, at); got != 15 {
		t.Fatalf("first %.1f", got)
	}
	if got := c.steadyLeft(20, at.Add(500*time.Millisecond)); got != 14.5 {
		t.Errorf("a rise for one report showed %.1f, want 14.5", got)
	}
	// Less than a second up, across the five seconds the app rounds to.
	if got := c.steadyLeft(15.1, at.Add(600*time.Millisecond)); got > 14.5 {
		t.Errorf("a small rise showed %.1f, want at most 14.5", got)
	}
	if got := c.steadyLeft(13, at.Add(time.Second)); got != 13 {
		t.Errorf("the estimate back below showed %.1f, want 13", got)
	}
	for i := range 8 {
		got := c.steadyLeft(25, at.Add(time.Second+time.Duration(i+1)*500*time.Millisecond))
		if i < 5 && got > 13 {
			t.Errorf("a rise showed %.1f after %d reports", got, i+1)
		}
		if i == 7 && got != 25 {
			t.Errorf("a rise that stayed showed %.1f, want 25", got)
		}
	}
}

// The row of a search says how many clips it found of how many there will
// be. A search carried on counts in the clips the plan held before it, the
// way the clip list shows them, so with two of five there and one more
// written it says 3 of 5, never 1 of 5 beside a list of three.
func TestTheRowOfASearchCountsTheClipsItCarriedOn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		now  searchNow
		want string
	}{
		{"writing", searchNow{Part: partWriting, Count: 5, Named: 1, Landed: 1}, "1 of 5 found"},
		{"answer whole", searchNow{Part: partFraming, Count: 5, Named: 3, Landed: 1}, "1 of 3 found"},
		{"carried on, writing", searchNow{Part: partWriting, Count: 3, Had: 2, Named: 1, Landed: 1}, "3 of 5 found"},
		{"carried on, answer whole", searchNow{Part: partFraming, Count: 3, Had: 2, Named: 2, Landed: 1}, "3 of 4 found"},
		{"carried on, none landed yet", searchNow{Part: partWriting, Count: 3, Had: 2}, "Finding clips"},
	} {
		if got := searchLabel(c.now); got != c.want {
			t.Errorf("%s: the row says %q, not %q", c.name, got, c.want)
		}
	}
}
