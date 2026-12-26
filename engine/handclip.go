package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/afero"

	"framefairy/engine/runlog"
	"framefairy/engine/timed"
)

// ---------------------------------------------------------------------------
// Clips made by hand
//
// The model sometimes misses the moment a person wants. I and O make a clip
// at the playhead, the way In and Out mark one in every video editor. Only
// what differs from a search is here: what a clip made by hand asks for,
// how the playhead proposes a clip, and the clip set it goes into. Hearing
// is the one transcript's, see hear, and shaping, framing, numbering and
// writing are the one plan builder's, see propose. See docs/JOBS.md.
// ---------------------------------------------------------------------------

// HandPlanName is the clip set the clips made by hand go into. It grows
// with every clip, and it was made over no part of the episode, see
// madeOver.
const HandPlanName = "clips-hand.json"

// ClipRequest is a clip made by hand: the moment I or O was pressed at,
// whether it was O, which ends the clip there rather than starting it,
// and the id it is written under, see NextHandClipID.
type ClipRequest struct {
	At       float64
	Backward bool
	ID       string
}

// Key is the key the clip has in the clip list, from the moment it is
// asked for: its card is known by the name of the clip it becomes, so it
// keeps it when it is written. Empty while it has no id.
func (r ClipRequest) Key() string {
	if r.ID == "" {
		return ""
	}
	return HandPlanName + "/" + r.ID
}

// handPrefix begins the id of every clip made by hand.
const handPrefix = "h"

// NextHandClipID is the id the next clip made by hand of the episode at
// source is written under: the one after the highest of the clips made by
// hand there are and of taken, the ids given to clips made by hand still
// on their way. A clip has it from the moment it is asked for, so its
// card is known by the name of the clip it becomes, and nothing changes
// its name when it is written.
func NextHandClipID(fsys afero.Fs, source string, taken []string) string {
	last := lastNumber(fsys, filepath.Join(LogsDir(source), HandPlanName), handPrefix)
	for _, id := range taken {
		rest, ok := strings.CutPrefix(id, handPrefix)
		if !ok {
			continue
		}
		if n, err := strconv.Atoi(rest); err == nil && n > last {
			last = n
		}
	}
	return fmt.Sprintf("%s%02d", handPrefix, last+1)
}

// NewClipID is a new id for a clip made by hand.
func NewClipID() string {
	return fmt.Sprintf("clip-%d", time.Now().UnixNano())
}

// guess is where the clip lies until its sentences are known: Longest
// from the playhead the way it grows, on from it for I and back from it
// for O, in seconds. The app draws its frame there from the press on and
// fits the clip timeline to it once, and both edges slide to the clip's
// sentences as they come, the one at the playhead too, so the person
// sees a frame at once and what becomes of it, issue #1088. The end may
// lie past the end of the video, which the app draws to.
func (r ClipRequest) guess(longest float64) (start, end float64) {
	if r.Backward {
		return max(0, r.At-longest), r.At
	}
	return r.At, r.At + longest
}

// reach is what of the episode has to be heard for the clip: Longest from
// the playhead the way the clip grows, and on both sides the line the
// playhead stands in and a sentence's reach from it, where the clip's
// edges are put.
func (r ClipRequest) reach(longest, duration float64) timed.Window {
	before, after := 2*sentenceReach, 2*sentenceReach
	if r.Backward {
		before += longest
	} else {
		after += longest
	}
	return timed.Window{Start: max(0, r.At-before), End: min(duration, r.At+after)}
}

// MakeClip makes a clip at a moment as a job, with a record, so it is cut
// off and carried on the way every job is. It has the transcript heard as
// far as the clip can reach, has the playhead propose the clip, and hands
// it to the plan builder, which shapes, frames and writes it the way it
// does every clip. It answers with the clip's key, the clip set's name and
// the clip's id.
//
// It says which clip it has on the way from the moment it starts, where
// it is guessed to lie, and the builder says it from the moment it has
// its sentences,
// so the app shows it arriving the way it shows a search's clips.
func (p *Project) MakeClip(ctx context.Context, id string, req ClipRequest, host Host) (key string, err error) {
	if req.ID == "" {
		req.ID = NextHandClipID(p.engine.Files, p.Source, nil)
	}
	j := p.startJob(JobRecord{ID: id, Kind: JobClip, At: req.At, Backward: req.Backward, ClipID: req.ID}, host)
	defer j.end(&err)
	log := p.engine.Log
	o := p.Base
	start, end := req.guess(o.Max)
	// Where it was last said to lie: guessed, and then as the builder
	// said it, with its pieces.
	way := runlog.Underway{N: 1, Start: start, End: end, Clip: req.Key()}
	// Made, it is on the way no more. Called off or failed, it stays where
	// it was last said to lie, and says so there, until it is carried on
	// or put away. Said at the guess again, its frame went back out to it.
	defer func() {
		switch {
		case err == nil:
			log.Underway(nil, 1, true)
		case errors.Is(err, ErrCancelled):
			way.Step = StepStopped
			log.Underway([]runlog.Underway{way}, 0, true)
		default:
			way.Step = StepFailed
			log.Underway([]runlog.Underway{way}, 0, true)
		}
	}()
	// Whatever a job called off runs into on its way out, ffmpeg ended
	// or a step not begun, it was called off. This runs before the two
	// above, which go by it.
	defer func() {
		if err != nil && ctx.Err() != nil {
			err = ErrCancelled
		}
	}()
	// The clip where it is guessed to lie, in whatever step the job is
	// in, until the builder has it.
	stepOf := func(ctx context.Context, step string) (context.Context, func(), error) {
		log.Underway([]runlog.Underway{{N: 1, Start: start, End: end, Step: StepWaiting, Clip: req.Key()}}, 0, true)
		stepCtx, release, err := j.turn(ctx, step)
		if err == nil {
			log.Underway([]runlog.Underway{{N: 1, Start: start, End: end, Step: step, Clip: req.Key()}}, 0, true)
		}
		return stepCtx, release, err
	}
	log.Underway([]runlog.Underway{{N: 1, Start: start, End: end, Step: StepWaiting, Clip: req.Key()}}, 0, true)
	// Called off before it was asked for, it keeps its record and does
	// nothing else, the way a search does.
	if ctx.Err() != nil {
		return "", ErrCancelled
	}

	source, err := p.engine.Probe(ctx, p.Source)
	if err != nil {
		return "", err
	}
	letGo, err := p.hear(ctx, stepOf, req.reach(o.Max, source.Duration))
	if err != nil {
		return "", err
	}
	// Framing is asked for before hearing is let go, see Turn.
	stepCtx, release, err := stepOf(ctx, StepFraming)
	letGo()
	if err != nil {
		return "", err
	}
	defer release()

	// The transcript hear just read, and with no loudness, which neither
	// the clip nor its plan reads.
	t, err := p.heldTranscript()
	if err != nil {
		return "", err
	}
	lines := BuildLines(t.Words, nil, o.MaxPause)
	build := p.engine.newPlanBuilder(stepCtx, p.Source, source, lines, nil, PlanOptions{
		Count: 1, MinLen: o.Min, MaxLen: o.Max, OutW: o.Width, OutH: o.Height,
		MaxPause: o.MaxPause, KeepPause: o.KeepPause, Recipe: o.Recipe, LogDir: p.LogsDir(),
		PlanPath: p.HandPlanPath(), By: ByHand, Grows: true, IDPrefix: handPrefix, ID: req.ID}, "")
	defer build.stop()
	defer func() {
		if u, ok := build.lastSaid(1); ok {
			way.Start, way.End, way.Pieces = u.Start, u.End, u.Pieces
		}
	}()
	entry, err := handEntry(lines, req, o.Min, o.Max, build.seconds)
	if err != nil {
		return "", err
	}
	// Placing the crop says how far it has come, the way hearing does, so
	// the card fills while the crop is placed rather than only wearing the
	// beam. It holds the progress line until the clip is written.
	build.placing = newCropWork()
	stopWork := make(chan struct{})
	reported := make(chan struct{})
	go func() {
		defer close(reported)
		_ = safely("saying how far the crop is", p.engine.wentWrong, func() error {
			build.placing.report(log, stopWork)
			return nil
		})
	}()
	defer func() {
		close(stopWork)
		<-reported
	}()
	build.propose(entry)
	clips, _, _, err := build.finish()
	if err != nil {
		return "", err
	}
	if len(clips) == 0 {
		if ctx.Err() != nil {
			return "", ErrCancelled
		}
		return "", renderErr("there is nothing to make a clip of at %s", HMS(req.At))
	}
	return HandPlanName + "/" + clips[0].ID, nil
}

// HandPlanPath is where this episode's clips made by hand are kept.
func (p *Project) HandPlanPath() string { return filepath.Join(p.LogsDir(), HandPlanName) }

// Marking is where in a video I and O can make a clip, see MarkingOf: I,
// which starts a clip, at a moment before InBefore, and O, which ends
// one, at a moment from OutFrom on, and neither in Taken.
type Marking struct {
	InBefore float64 `json:"inBefore"`
	OutFrom  float64 `json:"outFrom"`
	// Taken is every stretch a clip or a clip on its way covers, from its
	// start to its end, cuts included, as the app knows them. The clip is
	// there already, and its edges are dragged to where it should be, so
	// a play of a clip never has its clip changed under it by I or O.
	Taken [][2]float64 `json:"taken"`
}

// markRoom is how much of the part on the playhead's side may be unheard
// and still count as heard, the half second the rest of the workspace
// allows an edge, and the last moments of a video where I makes nothing:
// play that runs out stops the playhead where the last frame or the sound
// ends, short of the duration, and a clip cannot start in so little.
const (
	markRoom  = 0.5
	markLeast = 0.05
)

// MarkingOf is where I and O can make a clip in a video of duration
// seconds, of which heard is heard and said is from the start of the
// first line to the end of the last, see EpisodeStatus.Said, or nil
// while no word is, with taken where clips are, see Taken. I makes none after the last line, and O none before
// the first, wherever the part on that side of the playhead is heard:
// handEntry finds nothing there. Where that part is not heard yet, a
// clip is made by hearing it first, so it is offered. Neither makes one
// in the last or the first moments of the video, see markLeast. It is
// nil for a video of no known length.
func MarkingOf(heard [][2]float64, said *[2]float64, duration float64, taken [][2]float64) *Marking {
	if !(duration > 0) {
		return nil
	}
	gaps := unheardIn(heard, duration)
	// From where the part after the playhead counts as heard: the moment
	// the unheard after it add up to markRoom, counted from the end.
	after, left := 0.0, markRoom
	for i := len(gaps) - 1; i >= 0; i-- {
		g := gaps[i]
		if g[1]-g[0] > left {
			after = g[1] - left
			break
		}
		left -= g[1] - g[0]
	}
	// Up to where the part before the playhead counts as heard.
	before, left := duration, markRoom
	for _, g := range gaps {
		if g[1]-g[0] > left {
			before = g[0] + left
			break
		}
		left -= g[1] - g[0]
	}
	in, out := after, before
	if said != nil {
		in, out = math.Max(after, said[1]), math.Min(before, said[0])
	}
	if taken == nil {
		taken = [][2]float64{}
	}
	return &Marking{InBefore: math.Min(in, duration-markLeast), OutFrom: math.Max(out, markLeast), Taken: taken}
}

// Taken is where I and O make no clip, see Marking.Taken, each stretch
// where the clip timeline draws a clip's frame: every clip of plans not
// removed, every clip on its way whose job runs, on its pieces once they
// are known and where it is said to lie before, and every clip whose job
// stopped where it was said to lie, as its card shows it. It reads the
// clips the summaries hold, which is quicker than their views.
func Taken(plans []PlanSummary, running, stopped []runlog.Underway) [][2]float64 {
	out := [][2]float64{}
	for _, p := range plans {
		for _, c := range p.clips {
			if c.Rejected || len(c.Segments) == 0 {
				continue
			}
			out = append(out, [2]float64{c.Segments[0].Start, c.Segments[len(c.Segments)-1].End})
		}
	}
	for _, u := range running {
		if len(u.Pieces) > 0 {
			out = append(out, [2]float64{u.Pieces[0][0], u.Pieces[len(u.Pieces)-1][1]})
			continue
		}
		out = append(out, [2]float64{u.Start, u.End})
	}
	for _, u := range stopped {
		out = append(out, [2]float64{u.Start, u.End})
	}
	return out
}

// unheardIn is what of 0 to duration the parts heard do not hold, in
// order.
func unheardIn(heard [][2]float64, duration float64) [][2]float64 {
	parts := slices.Clone(heard)
	slices.SortFunc(parts, func(a, b [2]float64) int { return cmp.Compare(a[0], b[0]) })
	var gaps [][2]float64
	at := 0.0
	for _, p := range parts {
		if p[0] > at {
			gaps = append(gaps, [2]float64{at, math.Min(p[0], duration)})
		}
		at = math.Max(at, p[1])
		if at >= duration {
			break
		}
	}
	if at < duration {
		gaps = append(gaps, [2]float64{at, duration})
	}
	return gaps
}

// handEntry is the clip the playhead proposes: forward, it starts with the
// sentence the playhead stands in, from that sentence's beginning, and
// takes the lines after it. Backward, it ends with that sentence, at its
// end, and takes the lines before it, for a moment noticed only once it
// has passed. Either way it grows a line at a time until it is as long as
// shortest, never past longest for the sake of a line more. From there the
// builder puts its other edge on a sentence, the way it does every clip's.
func handEntry(lines []Line, req ClipRequest, shortest, longest float64,
	seconds func([][2]int) float64) (PlanEntry, error) {
	if len(lines) == 0 {
		return PlanEntry{}, renderErr("nothing is said here yet")
	}
	// The line the playhead stands in, counted from 1. In a pause, that is
	// the line after it for a clip that starts here and the line before it
	// for one that ends here.
	here := 0
	for n := 1; n <= len(lines); n++ {
		if lines[n-1].End() > req.At {
			here = n
			break
		}
	}
	switch {
	case here == 0 && !req.Backward:
		return PlanEntry{}, renderErr("nothing is said after %s", HMS(req.At))
	case here == 0:
		here = len(lines)
	case req.Backward && lines[here-1].Start() > req.At:
		if here == 1 {
			return PlanEntry{}, renderErr("nothing is said before %s", HMS(req.At))
		}
		here--
	}
	startOf := func(n int) int { return sentenceStart(lines, n) }
	endOf := func(n int) int { return sentenceEnd(lines, n) }
	length := func(first, last int) float64 { return seconds([][2]int{{first, last}}) }
	var first, last int
	if req.Backward {
		last = endOf(here)
		first = startOf(last)
		for first > 1 && length(first, last) < shortest && length(first-1, last) <= longest {
			first--
		}
	} else {
		first, last = startOf(here), here
		for last < len(lines) && length(first, last) < shortest && length(first, last+1) <= longest {
			last++
		}
	}
	// Called by its first words, the way a clip a search finds is, see
	// clipTitle.
	var words []string
	for _, l := range lines[first-1 : last] {
		for _, w := range l.Cues {
			if len(words) < titleWords {
				words = append(words, strings.Fields(w.Text)...)
			}
		}
	}
	title := clipTitle(words)
	return PlanEntry{Slug: planSlug(title, "clip"), Title: title, Keep: [][2]int{{first, last}}}, nil
}
