package main

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"framefairy/engine"
)

// What the window shows of a job's work, worked out here and sent with
// the job, so the window draws it and works nothing out: the line its row
// says, and the card of each clip it has on the way. See the decision
// record docs/decisions/2026-12-09-go-says-what-each-card-on-its-way-shows.md.

// StepLine is what a job says while it runs, in the words of the app,
// one for each step, never the engine's: the engine reports in its own
// words and case, part by part, and a row that passed them on said
// "loading the speech model", "Finding clips" and "2 of 12 found" in turn.
type StepLine struct {
	What string `json:"what"`
	// Left is the time left, when the work can say, rounded up to five
	// seconds, so it is something to read and not something that flickers.
	Left string `json:"left"`
	// Fraction is how far the step has come, from 0 to 1, or -1 when it
	// cannot say.
	Fraction float64 `json:"fraction"`
}

// CardView is a clip on its way into the clip list, as its card shows it,
// from a search or from I and O alike.
type CardView struct {
	// Key is the key of the clip it becomes, so the card and the clip are
	// one row, or its job's id and number for a clip of a run that writes
	// no clip set.
	Key string `json:"key"`
	Job string `json:"job"`
	N   int    `json:"n"`
	// Start and End are where it lies, which is where it goes in the list.
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	// Pieces are what of it is kept, once its pauses are cut.
	Pieces [][2]float64 `json:"pieces,omitempty"`
	// Span is what the range picker and the clip timeline draw of it: its
	// pieces, or where it is guessed to lie until they are known, see
	// Guessed.
	Span    [][2]float64 `json:"span"`
	Guessed bool         `json:"guessed,omitempty"`
	Title   string       `json:"title"`
	Step    string       `json:"step,omitempty"`
	// What it says, the time left and how far it has come. A search's
	// card says its own step, and how far the search has come is said by
	// one card only, Carries.
	StepLine
	// Stopped is a card whose job stopped before it was written, which
	// stays where it would have appeared until it is carried on or
	// removed. Failed says it failed, Error why.
	Stopped bool   `json:"stopped,omitempty"`
	Failed  bool   `json:"failed,omitempty"`
	Error   string `json:"error,omitempty"`
	// ByHand is a clip made with I or O.
	ByHand bool `json:"byHand,omitempty"`
	// Carries is the one card of a running search that wears the search's
	// fill: the first of its cards, which keeps it while it is on its way
	// and passes it to the next once it is written.
	Carries bool `json:"carries,omitempty"`
}

var waitingTo = map[string]string{
	LaneHearing:   "Waiting to transcribe",
	LaneFinding:   "Waiting to find clips",
	LaneRendering: "Waiting to render",
	LaneFraming:   "Waiting to place the crop",
}

var doing = map[string]string{
	engine.StepHearing:   "Transcribing",
	engine.StepFinding:   "Finding clips",
	engine.StepRendering: "Rendering",
	engine.StepFraming:   "Placing the crop",
	// A clip of a search's answer well off the length, asked for again.
	engine.StepFitting: "Fitting to the length",
}

// lineOf is what a job says in step. While it transcribes, how far it has
// come is the engine's own share of what this job transcribes, so it
// fills from 0 to 1 over the work it does, and before the first piece is
// done nothing is, issue #444.
func lineOf(j Job, step string) StepLine {
	p := j.Progress
	left := ""
	if p != nil && p.Remaining > 0 {
		left = "About " + clock(math.Ceil(p.Remaining/5)*5) + " left"
	}
	if step == "" || step == engine.StepWaiting {
		what, ok := waitingTo[j.Lane]
		if !ok {
			what = "Waiting"
		}
		return StepLine{What: what, Fraction: -1}
	}
	what, ok := doing[step]
	if !ok {
		what = sentence(strings.TrimSpace(j.Label))
	}
	known := -1.0
	if p != nil && p.Fraction >= 0 {
		known = p.Fraction
	}
	if step == engine.StepHearing {
		known = max(known, 0)
	}
	return StepLine{What: what, Left: left, Fraction: known}
}

// cardsOf is every clip j has on the way, as its cards show them. A job
// that runs shows its clips at work. One that was cut off, stopped or
// failed shows the clip it was making where it would have appeared, until
// it is carried on or removed.
func cardsOf(j Job) []CardView {
	running := j.State == JobQueued || j.State == JobRunning
	stopped := j.State == JobInterrupted || j.State == JobStopped || j.State == JobFailed
	if !running && !stopped || len(j.Underway) == 0 {
		return nil
	}
	out := make([]CardView, 0, len(j.Underway))
	// The first of a search's cards is the one named first, which a card
	// named after it never takes the fill from.
	first := -1
	if running && j.Kind == engine.JobSearch {
		for _, u := range j.Underway {
			if first < 0 || u.N < first {
				first = u.N
			}
		}
	}
	for _, u := range j.Underway {
		c := CardView{Key: u.Clip, Job: j.ID, N: u.N, Start: u.Start, End: u.End, Pieces: u.Pieces, Title: u.Title, Step: u.Step, ByHand: j.Kind == engine.JobClip}
		if c.Key == "" {
			c.Key = j.ID + "/" + strconv.Itoa(u.N)
		}
		c.Span, c.Guessed = u.Pieces, len(u.Pieces) == 0
		if c.Guessed {
			c.Span = [][2]float64{{u.Start, u.End}}
		}
		if stopped {
			c.Stopped, c.Failed = true, j.State == JobFailed
			// Where it lies, never why it failed: why is said whole in a
			// toast as it fails, and cut to a line here it was mostly
			// unreadable, issue #450.
			c.Left, c.Fraction = clock(u.Start), -1
			switch {
			case c.Failed:
				c.What, c.Error = "Failed. Click Continue", j.Error
			case j.State == JobStopped:
				c.What = "Stopped. Click Continue"
			default:
				c.What = "Interrupted. Click Continue"
			}
			out = append(out, c)
			continue
		}
		c.StepLine = lineOf(j, u.Step)
		if !c.ByHand {
			// A search's progress is the whole search's, said by the card
			// that carries it, not by each of its clips.
			c.Left, c.Fraction = "", -1
			c.Carries = u.N == first
		}
		out = append(out, c)
	}
	return out
}

// MarshalJSON sends a job with what the window shows of it, its line and
// its cards, worked out as it is sent, so every way a job reaches the
// window, a state, its news and the answer to a press, carries them.
func (j Job) MarshalJSON() ([]byte, error) {
	type plain Job
	if j.State == JobQueued || j.State == JobRunning {
		line := lineOf(j, j.Step)
		j.Line = &line
	}
	j.Cards = cardsOf(j)
	return json.Marshal(plain(j))
}

// clock is a moment the way the app writes it, minutes and seconds, and
// hours in front once there are any, the same as clock in
// frontend/src/lib/clock.ts.
func clock(seconds float64) string {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		seconds = 0
	}
	s := int(seconds)
	h, m := s/3600, s%3600/60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s%60)
	}
	return fmt.Sprintf("%d:%02d", m, s%60)
}
