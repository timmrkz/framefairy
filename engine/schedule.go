package engine

import (
	"cmp"
	"container/list"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"framefairy/internal/framewire"
	"framefairy/internal/wake"
)

// Schedule decides which frames of a video the decoder makes for the
// video preview while it stands still: a click, a drag of the playhead, a
// step with the arrow keys. The window says where the hand is and which
// frame it shows, Hand, and draws the frame it is sent. Which frame comes
// next, what the decoder gives up on and what is kept is decided here,
// where the cursors and their cost can be seen, see
// docs/decisions/2026-11-20-the-video-preview-keeps-up-with-the-hand.md.
//
// It is one rule, asked again after every frame the decoder makes and
// every move of the hand, see plan: the decoder always works toward the
// frame under the hand while the window does not have it, and every frame
// it makes that lies between the frame on screen and the hand goes up at
// once, see shows: the picture moves toward the hand and never passes it. Once the hand's frame is there, it reads the frames around it, the
// way the hand is going, and then what the hand is likely to ask for next,
// see Ahead.
type Schedule struct {
	frames framesSource
	// say writes a line for the log, see dragLog, safely and settle. Nil
	// says nothing.
	say func(level slog.Level, line string)

	mu sync.Mutex
	// hand is the newest look of the hand, once there is one, and back
	// says its last move went to the left. early says a look of the place
	// takes a frame on the way to it: the hand drags, or let go of a drag
	// there. A click takes only its own frame.
	hand    Hand
	handSet bool
	back    bool
	early   bool
	// step is how far the hand's last move went, in frames.
	step int
	// sides are the runs around the hand's place started since it got
	// there, by kind and last frame, see want: each is read once for a
	// place, so frames the kept ones had no room for are not read again
	// and again. So are the frames on the way to the place: passed is the
	// key frame the hand passed that was read for it, see keyPassed, and
	// made the furthest frame before it a run for it made, each -1 for
	// none. In a big video preview the frames made last let go of the ones
	// before them, and a stream that went back for those never reached the
	// hand.
	sides        []work
	passed, made int
	// The looks of the hand's place that wait for a frame that moves their
	// picture toward it, see shows, and where the newest look stood among what its
	// window sent, see Sent.
	looking looks[Hand, Seen]
	// The decoder's work: one stream at a time.
	run  *lookRun
	kept keptFrames
	// keys are the key frames of each grid the decoder was seen to start
	// from, in order, see keyBefore.
	keys map[framewire.Grid][]keyFrame
	// What to read while the hand rests, see Ahead.
	ahead *aheadWork
	// window are the frames the window keeps of what the schedule sent
	// it: they are not read again for it, see want.
	window windowFrames
	// drawing says the window draws the frame of the place the hand rests
	// on, from the moment its look was answered until the window asks Near
	// once the frame is on screen: no stream starts and the one under way
	// ends at its end, see plan, so the decoder takes no processor from
	// the window as it draws.
	drawing bool
	// The play that has the decoder, see Play.
	play *Play
	// Where the newest Ahead stood among what its window sent, see Sent.
	lastAhead Sent
	// looks wakes whoever waits whenever a look starts to wait or a run
	// starts or ends, so a test goes on once the schedule has it. Only the
	// tests wait on it.
	looks wake.Wake
	// drag is the drag under way, for the log, see dragLog.
	drag *dragLog
}

// dragLog is what a drag did, written as one line once the hand lets go:
// every place the hand went to in turn, and how long the window waited
// at most for a frame. A drag that lagged on someone's machine is then
// told in their report the way it went, and can be played in the
// simulation, see drag_test.go.
type dragLog struct {
	began  time.Time
	places []int
	// longest is the longest a look waited for its answer, at place at.
	longest time.Duration
	at      int
	// shown is the frame on screen at the look before, -1 for none, at
	// the hand's place then, and passes how often the picture went to the
	// other side of the hand, which the rule of what is shown never does,
	// see shows. A frame drawn between two looks was put up for a hand
	// somewhere between their places, so only a frame past both counts.
	shown, hand int
	passes      int
	// before is the frame on screen at the drag's first look, the
	// picture of the place before the drag. The first frame after it is
	// not a pass: on a press far off, the old picture was still up when
	// the hand moved on from the frame pressed, and the frame pressed
	// came after.
	before int
}

// dragPlaces is how many places of a drag the log keeps, about eight
// seconds of it.
const dragPlaces = 500

// logDrag takes a look into the drag under way, and writes the drag that
// ended. Under the lock.
func (s *Schedule) logDrag(l Hand) {
	if !l.Moving {
		s.endDrag()
		return
	}
	if s.drag == nil {
		s.drag = &dragLog{began: time.Now(), shown: -1, before: l.Shown}
	}
	d := s.drag
	past := func(h int) bool { return d.shown != h && l.Shown != h && (d.shown < h) != (l.Shown < h) }
	if d.shown >= 0 && l.Shown >= 0 && past(d.hand) && past(l.Frame) {
		d.passes++
	}
	if d.shown >= 0 || l.Shown != d.before {
		d.shown = l.Shown
	}
	d.hand = l.Frame
	if len(d.places) < dragPlaces && (len(d.places) == 0 || d.places[len(d.places)-1] != l.Frame) {
		d.places = append(d.places, l.Frame)
	}
}

// waited notes how long a look of a drag waited. Under the lock.
func (s *Schedule) waited(l Hand, took time.Duration) {
	if d := s.drag; d != nil && l.Moving && took > d.longest {
		d.longest, d.at = took, l.Frame
	}
}

// endDrag writes the drag under way, if any. Under the lock.
func (s *Schedule) endDrag() {
	d := s.drag
	if d == nil {
		return
	}
	s.drag = nil
	if s.say == nil || len(d.places) == 0 {
		return
	}
	var b strings.Builder
	for i, f := range d.places {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(f))
	}
	s.say(slog.LevelDebug, fmt.Sprintf("a drag of %d ms over %d places, the longest wait %d ms at frame %d, the picture past the hand at %d looks, places %s",
		time.Since(d.began).Milliseconds(), len(d.places), d.longest.Milliseconds(), d.at, d.passes, b.String()))
}

// framesSource is where a schedule's frames come from, the episode's
// decoder in the app, see EpisodeFrames.Stream. A test hands in its own,
// which makes frames when the test says.
type framesSource interface {
	Stream(ctx context.Context, grid framewire.Grid, from float64, width, height int, key bool,
		skip func() float64, got func(at float64, frame []byte) error) error
	// Give takes back a frame Stream handed over, for a later frame to be
	// read into, once nobody reads it any more.
	Give(frame []byte)
}

// NewSchedule is the schedule of the video whose decoder this is. What it
// says for the log goes where the decoder's lines go.
func NewSchedule(f *EpisodeFrames) *Schedule {
	s := newSchedule(f)
	s.say = func(level slog.Level, line string) { f.said.say("schedule", f.path, 0, level, line) }
	return s
}

func newSchedule(frames framesSource) *Schedule {
	return &Schedule{frames: frames, kept: newKeptFrames(lookKeptBytes, frames.Give), window: windowFrames{most: lookWindowBytes},
		passed: -1, made: -1,
		keys: map[framewire.Grid][]keyFrame{}}
}

// tell writes a line for the log, where there is one.
func (s *Schedule) tell(level slog.Level, line string) {
	if s.say != nil {
		s.say(level, line)
	}
}

// safely runs work of the schedule, or of a play it runs, and turns a
// panic in it into its error, with the stack in the log, see safely.
func (s *Schedule) safely(what string, work func() error) error {
	return safely(what, func(line string, stack []byte) { s.tell(slog.LevelError, line+"\n"+string(stack)) }, work)
}

// Follows makes this schedule the one after before, whose video is
// another file now: every naming of what the window keeps is newer than
// any of before's, however late one of those comes, so the window lets go
// of the old file's frames with the first answer of this one. Counted
// from nothing, the namings were older than what the window had, and it
// kept the old file's frames beside the new, see Keeps.
func (s *Schedule) Follows(before *Schedule) {
	n := before.Keeps().N
	s.mu.Lock()
	defer s.mu.Unlock()
	s.window.n = (n>>32 + 1) << 32
}

// Hand is where the hand is: a frame of the grid, at a size, and what it
// does there.
type Hand struct {
	Grid  framewire.Grid
	Frame int
	W, H  int
	// Moving says the hand moves over the place, a drag of the playhead
	// past its first place. A look that does not move rests: a click, a
	// step, a drag that let go.
	Moving bool
	// Shown is the frame on screen, or -1: a look is answered with a frame
	// between that one and the place, see Schedule.shows.
	Shown int
	// Has says the window holds the frame of the place at this size: the
	// look tells only where the hand is, and is answered with ErrShown at
	// once. A frame on screen of the place at another size, from before
	// the app was sized, is no such frame. Which other frames the window
	// holds is the schedule's to know, see windowFrames.
	Has bool
	// Sent is where the look stands among what its window sent.
	Sent Sent
}

// Sent is where a look or an Ahead stands among what its window sent: the
// window's own name, and how many it had sent before. Requests reach the
// Go side in any order, since each is served on a goroutine of its own,
// so the newest is the one the window sent last, not the one that came
// last. An Ahead sent a millisecond before the newest once came after it
// and took its place, and the frames of the word beside were never read.
// A request with no window's name stands nowhere and is the newest when
// it comes.
type Sent struct {
	Window string
	N      uint64
}

// before says the window sent s before t.
func (s Sent) before(t Sent) bool {
	return s.Window != "" && s.Window == t.Window && s.N < t.N
}

// Seen is a frame sent for a look: which frame of the grid, where it
// starts, its picture, see framewire.Picture, which nobody may change,
// whether it is the frame of the place, or one on the way to it, and
// whether it was kept, so nothing was decoded for it. Whoever is sent it
// gives its picture back with Schedule.Give once it is written out.
type Seen struct {
	Frame   int
	At      float64
	Picture []byte
	Exact   bool
	Kept    bool
}

// Give takes back the picture of a frame the schedule sent, a Seen or a
// PlayFrame, once it is written out to the window, or could not be: the
// schedule gives it to the decoder, which reads a later frame into it,
// once it keeps it no more either. Whoever is sent a frame gives it back
// once, and one never given back is cleaned up as any other memory is.
func (s *Schedule) Give(picture []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.kept.written(picture)
}

// ErrOvertaken answers a look that a newer look took the place of. Its
// window has moved on and draws nothing for it.
var ErrOvertaken = errors.New("a newer look took this one's place")

// ErrShown answers a look whose window shows the frame of its place
// already: the schedule now knows where the hand is, and there is nothing
// to send.
var ErrShown = errors.New("the window shows the frame of the place")

// How many frames a schedule reads around the place the hand is on, in
// frames of the grid: after a place the hand rests on, so a step to the
// right finds its frame kept, and before it, so the steps to the left
// find theirs. A hand that drags to the right has twice as many read
// ahead of it, and one that drags to the left has the frames from the key
// frame before it read, see around. A click further than lookBack frames
// from the frame on screen has its own frame read first, see startHand.
// Issue #596.
const (
	lookAhead = 4
	lookBack  = 15
	lookFast  = 8
)

// lookSeek is how many frames ahead of a stream a key frame has to lie
// before a new stream that seeks to it is worth more than reading on:
// about what an open costs, 10 ms, at 3.8 ms a frame on an M2 Max.
const lookSeek = 2

// lookKeptBytes is how much of the frames a schedule decoded it keeps,
// the ones used last first: about 40 frames at 1512 by 850, a big
// window's video preview. lookCardBytes is how much of the first frames
// of the clips on the cards are read ahead for the window to keep: about
// 78 clips at that size, the likeliest cards first, see Ahead.
const (
	lookKeptBytes = 192 << 20
	lookCardBytes = 400 << 20
)

// What a run of the decoder reads for: the frame under the hand, the
// frames around it, see around, or what the hand is likely to ask for
// next, see Ahead.
type runKind int

const (
	runHand runKind = iota
	runAfter
	runBefore
	runAhead
)

// lookRun is one stream of the decoder: from a frame on, every frame it
// makes handed over, kept, and sent to the looks that want it, until the
// schedule wants other work, see plan.
type lookRun struct {
	kind runKind
	grid framewire.Grid
	w, h int
	from int
	// key says the stream hands over the key frame it starts decoding
	// from first, and every frame from there, see EpisodeFrames.Stream.
	key bool
	// target is the last frame the run reads.
	target int
	// next is the frame after the last one it handed over, and at the
	// frame the decoder decodes next, as far as the schedule knows: a
	// stream that opened decodes from the key frame before its first frame
	// without handing them over.
	next int
	at   int
	gave bool
	stop context.CancelFunc
	// done is closed once the run's stream has ended, see Near.
	done chan struct{}
}

func (r *lookRun) sized(l Hand) bool {
	return r.grid == l.Grid && r.w == l.W && r.h == l.H
}

// Look answers where the hand is with a frame: the frame of the place,
// or, while the hand drags or once it lets go of a drag, the frame kept or
// made next that lies between the frame on screen and the place, see
// shows. A newer
// look of another place answers it with ErrOvertaken.
func (s *Schedule) Look(ctx context.Context, l Hand) (Seen, error) {
	seen, w, err := s.look(l)
	if w == nil {
		return seen, err
	}
	asked := time.Now()
	seen, answered, err := s.looking.wait(ctx, &s.mu, w)
	if answered {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.waited(l, time.Since(asked))
		if err == nil {
			s.window.sent(l.Sent.Window, l.Grid, l.W, l.H, seen.Frame)
		}
	}
	return seen, err
}

// look takes a look in and answers it with what there is, or with where
// it waits, see Look.
func (s *Schedule) look(l Hand) (Seen, *lookWaiter[Hand, Seen], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.looking.newest(l.Sent) {
		// The window has sent a newer look, which took this one's place
		// before it came.
		return Seen{}, nil, ErrOvertaken
	}
	s.logDrag(l)
	s.drawing = false
	// A Near for the place before gives up waiting, see Near.
	s.looks.WakeLocked()
	s.window.of(l.Sent.Window)
	if l.Has {
		s.window.used(l.Grid, l.W, l.H, l.Frame)
	} else {
		// The window asks for a frame it does not hold: an answer that
		// carried it never came.
		s.window.lost(l.Frame)
	}
	same := s.handSet && sameSize(s.hand, l)
	if !same || s.hand.Frame != l.Frame {
		s.overtake()
		s.sides, s.passed, s.made = s.sides[:0], -1, -1
		s.early = l.Moving || same && s.hand.Moving
		if same && l.Frame != s.hand.Frame {
			s.back = l.Frame < s.hand.Frame
			s.step = framesApart(l.Frame, s.hand.Frame)
		}
	} else {
		// The same place asked again: the window drew a frame on the way
		// and wants the next, or two asks crossed. Both are answered.
		s.early = s.early || l.Moving
	}
	s.hand, s.handSet = l, true
	// The hand takes the playhead from a play.
	s.stopPlay()
	if l.Has {
		// The window holds the frame of the place, so nothing reads it,
		// see want, and a look of the same place that waits would wait
		// for good, and the frames read ahead with it, issue #1077. This
		// newer look takes its place.
		s.overtake()
		s.plan()
		return Seen{}, nil, ErrShown
	}
	if seen, ok := s.best(l, -1); ok {
		s.drawing = seen.Exact && !l.Moving
		s.kept.lend(seen.Picture)
		s.window.sent(l.Sent.Window, l.Grid, l.W, l.H, seen.Frame)
		s.plan()
		return seen, nil, nil
	}
	w := s.looking.add(l)
	s.plan()
	s.looks.WakeLocked()
	return Seen{}, w, nil
}

func sameSize(a, b Hand) bool {
	return a.Grid == b.Grid && a.W == b.W && a.H == b.H
}

// shows is the one rule of what goes up in the video preview for a look:
// the frame of its place, and while the hand drags, or let go of a drag
// there, a frame between the frame on screen and the place. Every frame
// shown on the way moves the picture toward the hand from the side it is
// on, and none passes it. A frame nearer the hand on its far side, the
// rule before, had a drag to the left jump past the hand to the key frame
// before it and walk back to the right, issue #1054. It reads only the
// look and whether the hand drags, nothing of the decoder: what the
// decoder makes next is asked of it, see nearer and landing, and never
// the other way round. Under the lock.
func (s *Schedule) shows(l Hand, f int) bool {
	if f == l.Frame {
		return true
	}
	switch {
	case !s.early:
		return false
	case l.Shown < 0:
		// Nothing on screen, nothing to pass.
		return true
	}
	return min(l.Shown, l.Frame) < f && f < max(l.Shown, l.Frame)
}

// best is the kept frame a look is answered with: its own, or the kept
// frame nearest its place of those shows puts up, the one a run just
// made, or one kept within a few spans of key frames of the place and not
// before the key frame before it. One further, or of a stretch before the
// hand's, is of a place the hand left: on a far jump it flashed up for a
// moment, a frame of where the hand had been, and moved the picture only
// a little of the way. Under the lock.
func (s *Schedule) best(l Hand, made int) (Seen, bool) {
	key := keptKey{grid: l.Grid, w: l.W, h: l.H, frame: l.Frame}
	if k, ok := s.kept.get(key); ok {
		return Seen{Frame: l.Frame, At: k.at, Picture: k.picture, Exact: true, Kept: true}, true
	}
	found, far := -1, 4*s.span(l.Grid)
	for k := range s.kept.at {
		if k.grid != l.Grid || k.w != l.W || k.h != l.H || !s.shows(l, k.frame) ||
			k.frame != made && (framesApart(k.frame, l.Frame) > far || k.frame < s.keyBefore(l.Grid, l.Frame)) {
			continue
		}
		// Of two as near, the one before the place, so the answer does not
		// hang on the order a map is ranged in.
		if d, e := framesApart(k.frame, l.Frame), framesApart(found, l.Frame); found < 0 || d < e || d == e && k.frame < found {
			found = k.frame
		}
	}
	if found < 0 {
		return Seen{}, false
	}
	key.frame = found
	k, _ := s.kept.get(key)
	return Seen{Frame: found, At: k.at, Picture: k.picture, Kept: true}, true
}

// overtake answers every look that waits with ErrOvertaken: the hand went
// elsewhere. Under the lock.
func (s *Schedule) overtake() { s.looking.overtake() }

// LetFramesGo empties the frames the schedule kept, once the video's
// workspace is asleep: the decoder stays open a while for a video that
// comes back, and each of those kept up to lookKeptBytes.
func (s *Schedule) LetFramesGo() {
	s.mu.Lock()
	defer s.mu.Unlock()
	// The hand of the video preview that let go is no hand any more: a
	// drag it left unfinished would have the first look of the next
	// answered with frames on the way, as if the hand had moved there. A
	// look that waits keeps its hand: the video preview opened again may
	// have asked before it was heard that the one before let go, and with
	// no hand nothing would be read for it, so it would wait for good.
	s.endDrag()
	if !s.looking.any() {
		s.forgetHand()
	}
	s.looks.WakeLocked()
	s.kept.clear()
	// Frames read ahead for the video preview opened again waited for the
	// window to say it drew, which it says of a hand this forgot.
	s.plan()
}

// Close stops the decoder's work for the hand and answers every look that
// waits with ErrOvertaken: the video preview has let go of the video.
func (s *Schedule) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endDrag()
	s.overtake()
	s.forgetHand()
	if a := s.ahead; a != nil {
		s.ahead = nil
		a.end(&s.kept, ErrOvertaken)
	}
	s.stopPlay()
	s.stopRun()
	s.kept.clear()
	s.window.forget()
}

// forgetHand has nothing read for the hand until it asks again. The window
// draws nothing for it then either, see drawing: frames to read ahead
// asked after the video preview let go, or after its decoder failed,
// waited for good for the window to say it drew. Under the lock.
func (s *Schedule) forgetHand() {
	s.handSet, s.drawing = false, false
}

// stopRun stops the decoder's work between two frames. Under the lock.
func (s *Schedule) stopRun() {
	r := s.run
	if r == nil {
		return
	}
	r.stop()
	s.run = nil
	if a := s.ahead; r.kind == runAhead && a != nil && r.next <= r.target && a.grid == r.grid && a.w == r.w && a.h == r.h {
		// The hand came first: the frames are read once it rests again.
		a.todo = append([]aheadSpan{{from: r.next, to: r.target}}, a.todo...)
	}
	s.looks.WakeLocked()
}

// keyFrame is a key frame the decoder was seen to start from, and the
// furthest frame it started there for: no key frame lies between the two.
type keyFrame struct {
	at, clear int
}

// span is how many frames there are from one key frame to the next, as
// far as the schedule knows. Encoders differ: a second is common, two
// seconds is what streaming guides ask for, and x264 left to itself puts
// one every 250 frames, and one at each cut besides. A second's worth is
// the guess until the decoder shows otherwise. Each key frame it starts
// from for a frame further on says the span is at least that long, and
// the shortest gap between two key frames it started from is the span
// where that gap is no longer than the longest seen and less than twice
// it: two key frames seen need not be neighbours, and a gap twice the
// span is a gap between two that are not. Under the lock.
func (s *Schedule) span(g framewire.Grid) int {
	guess := max(1, (g.Num+g.Den/2)/g.Den)
	keys := s.keys[g]
	least, gap := 0, 0
	for i, k := range keys {
		least = max(least, k.clear-k.at+1)
		if i > 0 && (gap == 0 || k.at-keys[i-1].at < gap) {
			gap = k.at - keys[i-1].at
		}
	}
	switch {
	case gap > 0 && least <= gap && 2*least > gap:
		return gap
	case least > guess:
		return least
	}
	return guess
}

// keyBefore is the key frame the decoder starts from for a frame, as far
// as the schedule knows: the one the decoder was seen to start from for
// it or a frame after it, and otherwise one on the spans counted from the
// nearest seen before it, or from the start. Under the lock.
func (s *Schedule) keyBefore(g framewire.Grid, frame int) int {
	span := s.span(g)
	keys := s.keys[g]
	i, _ := slices.BinarySearchFunc(keys, frame+1, func(k keyFrame, f int) int { return k.at - f })
	if i == 0 {
		if len(keys) > 0 && keys[0].at-frame <= span {
			// Counted back from the first key frame known, and never
			// before the first frame: a run from one before it had not
			// read its first frame however often it was made, and was
			// started again and again for as long as the hand stood there.
			return max(0, frame-((frame-keys[0].at)%span+span)%span)
		}
		return frame - frame%span
	}
	k := keys[i-1]
	if frame <= k.clear {
		return k.at
	}
	return k.at + (frame-k.at)/span*span
}

// learnKey keeps a key frame the decoder was seen to start from for a
// frame. Under the lock.
func (s *Schedule) learnKey(g framewire.Grid, key, frame int) {
	keys := s.keys[g]
	i, found := slices.BinarySearchFunc(keys, key, func(k keyFrame, f int) int { return k.at - f })
	if found {
		keys[i].clear = max(keys[i].clear, frame)
		return
	}
	s.keys[g] = slices.Insert(keys, i, keyFrame{at: key, clear: frame})
}

// work is what the decoder should do next: a run of a kind, from a frame
// to a frame, with the key frame first or not.
type work struct {
	kind     runKind
	from, to int
	key      bool
}

// plan is the schedule's one rule, asked again after every frame the
// decoder makes, every look of the hand, and every change of what has the
// decoder: what the decoder should do now, see want, and whether the run
// under way does it, see goesOn. A run that does not is stopped between
// two frames and the one that does is started. No look waits once it is
// asked and nothing is made, see settle. A panic on the way fails what
// waits with its reason, and the next look of the hand is planned afresh:
// it came up in whatever the window asked, with the lock held, and nothing
// of the video was answered after it. Under the lock.
func (s *Schedule) plan() {
	err := s.safely("planning the frames of the video preview", func() error {
		s.decide()
		s.settle()
		return nil
	})
	if err != nil {
		s.giveUp(err)
	}
}

// ErrStalled answers a look nothing is made for any more, see settle.
var ErrStalled = errors.New("the video preview made no frame for the place")

// settle ends the looks that wait once the decoder makes nothing: the
// schedule thought their frame was there, and no frame would come. Each is
// answered with the frame kept nearest its place, or fails, and the log
// says where the hand was. A wait nothing ends is a picture that stands
// still for good while the playhead moves, with nothing in a report about
// it, issue #1101. It is a mistake of the schedule's whenever it comes to
// that, and TestNoRequestWaitsWithNothingMadeForIt looks for one. Under
// the lock.
func (s *Schedule) settle() {
	if s.run != nil || s.play != nil || !s.looking.any() {
		return
	}
	s.tell(slog.LevelError, fmt.Sprintf("a look waited with nothing made for it, the hand %+v, set %v, back %v, early %v, drawing %v, %d frames kept",
		s.hand, s.handSet, s.back, s.early, s.drawing, len(s.kept.at)))
	s.answer(-1)
	s.looking.fail(func(Hand) error { return ErrStalled })
	// The frames read ahead waited for the looks.
	s.readAhead()
}

// giveUp ends everything that waits for the decoder with why, and has it
// make nothing until the hand moves or the window asks again. Under the
// lock.
func (s *Schedule) giveUp(why error) {
	s.forgetHand()
	s.looking.fail(func(Hand) error { return why })
	if a := s.ahead; a != nil {
		s.ahead = nil
		a.end(&s.kept, why)
	}
	s.stopRun()
}

// decide has the decoder do what plan says. Under the lock.
func (s *Schedule) decide() {
	s.answerAhead()
	if s.play != nil {
		return
	}
	if s.drawing && !s.looking.any() {
		// Nothing new starts before the window asks Near, and the run
		// under way ends at its end: the hand's run at the frame it was
		// for, a read ahead at once, put back for later, see stopRun.
		// Once the window asks, a run reads on from where it ended.
		if r := s.run; r != nil && (r.kind != runHand || r.next > r.target) {
			s.stopRun()
		}
		return
	}
	j, ok := s.want()
	if ok && j.kind != runHand && !slices.ContainsFunc(s.sides, func(d work) bool { return d.kind == j.kind && d.to == j.to }) {
		s.sides = append(s.sides, j)
	}
	if r := s.run; r != nil {
		if ok && s.landing(r) {
			return
		}
		if ok && s.goesOn(r, j) {
			r.kind, r.target = j.kind, max(j.to, r.next-1)
			return
		}
		if !ok && (s.readingAhead(r) || s.readsOn(r)) {
			return
		}
		s.stopRun()
	}
	if !ok {
		s.readAhead()
		return
	}
	s.start(j)
}

// want is what the decoder should do for the hand, the most wanted
// first: the frame under it, then the frames on the side it drags to,
// then a few on either side, and false when all of it is kept. The few on
// either side are read whatever the hand does, since nobody knows where
// it goes next, and a decoder with nothing to do costs the hand the same
// as one stopped between two frames for its next place. Under the lock.
func (s *Schedule) want() (work, bool) {
	if !s.handSet {
		return work{}, false
	}
	h := s.hand
	// A frame is there when the schedule keeps it or the window holds
	// it: read again for the window, a frame it holds is decoded and not
	// sent, see Near. The schedule lets go of frames the window holds, and
	// the frames around the hand were read again from the key frame
	// before them at every press of a key.
	has := func(f int) bool {
		return s.window.has(h.Grid, h.W, h.H, f) || s.kept.has(keptKey{grid: h.Grid, w: h.W, h: h.H, frame: f})
	}
	after, before := s.around()
	// What is read around the place fits in the kept frames with room to
	// spare, at any size of the video preview: a stream behind the hand
	// reads from the key frame before the furthest frame it wants. More
	// than fits would have each run let go of what the one before read,
	// and the decoder start again for good.
	room := s.room(h)
	span := s.span(h.Grid)
	// A span of key frames that fits beside the frames around the hand is
	// read behind it from its key frame, every frame kept. One that does
	// not, a big video preview or key frames far apart, is decoded from
	// its key frame and only the frames nearest the hand kept.
	whole := room - span - 2*lookAhead
	most := func(n int, behind bool) int {
		switch {
		case behind && whole > 0:
			return min(n, whole)
		case behind:
			// All the room but the frames the hand looks ahead to on
			// either side: a smaller piece sent the decoder back to the
			// key frame more often on the reported drags.
			return min(n, max(1, room-2*lookAhead))
		}
		return min(n, room/4)
	}
	// The frame under the hand is there once the window holds it too: a big
	// video preview has the frames around the place let go of it again, and
	// it was read and let go of in turn for as long as the hand rested. A
	// look that waits is a window that lacks it, whatever it was sent.
	there := h.Has || has(h.Frame)
	if s.looking.any() {
		there = s.kept.has(keptKey{grid: h.Grid, w: h.W, h: h.H, frame: h.Frame})
	}
	if !there {
		j := s.forHand(h, after)
		for j.from < h.Frame && (j.from <= s.made || has(j.from)) {
			j.from++
		}
		return j, true
	}
	// A hand that drags to the right looks for frames it lacks up to the
	// next key frame, not only as far as it reads: a frame missing deep in
	// the stretch costs every frame from its key frame before, and is read
	// from there in time only when it is found while the hand is that far
	// off. A frame after the next key frame costs an open, whenever it is
	// found.
	seek := 0
	if s.hand.Moving && !s.back {
		seek = min(h.Grid.Count-1, s.keyBefore(h.Grid, h.Frame+span)-1)
	}
	ahead := func(n int) (work, bool) {
		last := min(h.Grid.Count-1, h.Frame+n)
		for f := h.Frame + 1; f <= max(last, seek); f++ {
			if !has(f) {
				return work{kind: runAfter, from: f, to: max(last, min(f+n-1, seek))}, true
			}
		}
		return work{}, false
	}
	behind := func(n int) (work, bool) {
		// The lowest of the frames kept one after another up to the hand.
		b := h.Frame
		for b > 0 && h.Frame-b < n && has(b-1) {
			b--
		}
		if b == 0 || h.Frame-b >= n {
			return work{}, false
		}
		// One stream from the key frame before the furthest of them up
		// to the kept ones: the frames from that key frame on are decoded
		// either way, and the hand that goes on to the left wants them
		// next. Where the first of them are kept, from the first that is
		// not: the decoder reads on to it from a stream that stands
		// before it, and decodes the rest from the key frame before it
		// otherwise, without making pictures of frames kept already.
		j := work{kind: runBefore, from: s.keyBefore(h.Grid, max(0, h.Frame-n)), to: b - 1, key: true}
		if whole <= 0 {
			// The n frames before the kept ones, cut where they end, not
			// where the hand is: a run that read from n before the hand
			// was a new stream at every move, each opened at the same key
			// frame and stopped before its first frame, and a hand going
			// on to the left found nothing read, on the user's drags of 1
			// December. The kept ones end where they end until the hand
			// leaves them.
			j.from, j.key = max(s.keyBefore(h.Grid, b-1), b-n), false
		}
		for j.from < j.to && has(j.from) {
			j.from++
			j.key = false
		}
		return j, true
	}
	sides := []func() (work, bool){
		func() (work, bool) { return ahead(most(after, false)) },
		func() (work, bool) { return behind(most(before, true)) },
		func() (work, bool) { return ahead(most(lookAhead, false)) },
		func() (work, bool) { return behind(most(lookBack, true)) },
	}
	if s.hand.Moving && s.step > lookFast {
		sides = sides[:2]
	} else if !s.hand.Moving && s.ahead.wordsLeft(h) {
		// A hand at rest has the words beside read first, then the
		// frames before it: a frame before it costs the frames from the
		// key frame before, and a word key pressed next waits for them.
		sides = sides[:1]
	} else if s.hand.Moving && s.back {
		sides[0], sides[1] = sides[1], sides[0]
		sides[2], sides[3] = sides[3], sides[2]
	}
	for _, side := range sides {
		if j, ok := side(); ok && !s.sideRead(j) {
			return j, true
		}
	}
	return work{}, false
}

// sideRead tells whether a run around the hand's place was started for
// it before and is not the run under way. Under the lock.
func (s *Schedule) sideRead(j work) bool {
	if r := s.run; r != nil && r.kind == j.kind && r.target == j.to {
		return false
	}
	return slices.ContainsFunc(s.sides, func(d work) bool { return d.kind == j.kind && d.to == j.to })
}

// room is how many frames of the hand's size the schedule keeps, less a
// quarter for the frames the window was sent last. Under the lock.
func (s *Schedule) room(h Hand) int {
	return s.kept.most / max(1, h.W*h.H*4) * 3 / 4
}

// around is how many frames after the hand and before it are read first,
// once its own frame is there: a few either side of a hand that rests,
// more ahead of one that drags to the right, and a span of key frames
// behind one that drags to the left, where every frame costs a seek to
// the key frame before it. A hand that drags faster than lookFast frames
// at a move passes over them before they would be shown, and has only the
// few either side read: the decoder is kept for the frame under it. Under
// the lock.
func (s *Schedule) around() (after, before int) {
	switch {
	case !s.hand.Moving:
		return lookAhead, lookBack
	case s.step > lookFast:
		return 0, 0
	case s.back:
		return 0, s.span(s.hand.Grid)
	}
	return 2 * lookAhead, 0
}

// forHand is the run for the frame under the hand. A hand that drags has
// the key frame the decoder starts from first, and every frame from
// there, each sent where shows puts it up: the picture follows the hand
// while the decoder works its way to the frame.
// A click has its own frame and the frame before, which the arrow to the
// left asks for next, from the frame before: the frames between the key
// frame and it are decoded and not made into pictures. A click far from
// the frame on screen has its own frame first, and the frame before is
// read after, see want. Under the lock.
func (s *Schedule) forHand(h Hand, after int) work {
	to := min(h.Grid.Count-1, h.Frame+after)
	if k, ok := s.keyPassed(h); ok {
		return work{kind: runHand, from: k, to: k, key: true}
	}
	switch {
	case h.Moving && s.back && (h.Shown < 0 || h.Shown > h.Frame):
		// Every frame of the span the hand drags into: it wants them
		// one after another as it goes on, and a stream that read only
		// the nearest would seek back to the same key frame for the rest.
		// Where a span is more than the kept frames hold, the first made
		// are let go of first, the ones furthest from the hand, which it
		// needs last. A stream that handed only the frames nearest the
		// hand was passed by a fast hand before it handed any, and opened
		// again at the same key frame, on the user's drags of 1 December.
		return work{kind: runHand, from: s.keyBefore(h.Grid, h.Frame), to: to, key: true}
	case h.Moving || s.early:
		return work{kind: runHand, from: s.nearer(h), to: to, key: true}
	case h.Shown >= 0 && framesApart(h.Frame, h.Shown) > lookBack:
		return work{kind: runHand, from: h.Frame, to: h.Frame}
	}
	// A hand at rest has the frames after its own read once its frame is
	// drawn, see drawing: read on at once, they took the processor from
	// the window drawing it. The stream stands at the frame and reads on
	// to them then.
	return work{kind: runHand, from: max(0, h.Frame-1), to: h.Frame}
}

// nearer is the first frame of a drag's run, as the rule of what is
// shown has it, see shows. A picture before the hand has every frame
// after it shown as it comes, so the run starts at the frame after the
// picture, or at the key frame before the hand where that is later. A
// picture past the hand, a drag to the left, has none of the frames up to
// the hand shown on the way: they are kept for the places the hand goes
// to next, as many as fit, and the run makes pictures from there. Under
// the lock.
func (s *Schedule) nearer(h Hand) int {
	k := s.keyBefore(h.Grid, h.Frame)
	switch {
	case h.Shown < 0:
		return k
	case h.Shown < h.Frame && s.back:
		// A hand that drags toward the picture passes the key frame before
		// it as fast as it moved last: a run from there hands a frame the
		// hand left behind it. The key frame before where its next move
		// takes it is still between the two when it comes.
		return max(s.keyBefore(h.Grid, max(0, h.Frame-2*s.step)), h.Shown+1)
	case h.Shown < h.Frame:
		return max(k, h.Shown+1)
	}
	return max(k, h.Frame-s.room(h)/2)
}

// keyPassed is the key frame after the hand where the rule of what is
// shown puts it up, see shows: the hand dragged past it, and the picture
// is further on. Its frame comes as soon as the stream opens there, where
// none of the frames from the key frame before the hand goes up before the
// hand's own, the whole stretch decoded. A drag to the left faster than
// the decoder follows has its picture move toward the hand by the key
// frames it passed. Under the lock.
func (s *Schedule) keyPassed(h Hand) (int, bool) {
	if !h.Moving && !s.early || h.Shown <= h.Frame {
		return 0, false
	}
	before := s.keyBefore(h.Grid, h.Frame)
	if h.Frame-before <= lookSeek {
		return 0, false
	}
	// Past where the next move of a hand that drags toward the picture
	// takes it, as for nearer.
	next := h.Frame
	if !s.back {
		next = min(h.Grid.Count-1, h.Frame+2*s.step)
	}
	k := s.keyBefore(h.Grid, min(h.Grid.Count-1, s.keyBefore(h.Grid, next)+s.span(h.Grid)))
	if k <= next || k == s.passed || !s.shows(h, k) || s.kept.has(keptKey{grid: h.Grid, w: h.W, h: h.H, frame: k}) {
		return 0, false
	}
	return k, true
}

// landing tells whether the run under way for a dragging hand goes on
// until it hands over its first frame, the key frame it opened at, where
// the rule of what is shown puts that frame up, see shows: stopped for
// the next place, a fast drag's hand would be gone again before that
// place's key frame came. On the user's Mac a look came every 10 ms and a
// key frame took 15 ms, and a drag across a three hour video on the range
// picker started a new stream at every look and stood still for up to
// 436 ms. A click's run hands nothing before its own frame, a span of
// decoding away, and is stopped. Under the lock.
func (s *Schedule) landing(r *lookRun) bool {
	if r.kind != runHand || !r.key || r.gave || !s.hand.Moving || !r.sized(s.hand) {
		return false
	}
	h := s.hand
	return h.Shown < 0 || s.shows(h, s.keyBefore(r.grid, r.from))
}

// goesOn tells whether the run under way does the job: it reads the
// frames of the job by reading on, on the same grid at the same size,
// with no key frame worth seeking to on the way. A job before the run's
// place, or after a key frame it would read up to first, is a new stream:
// a seek to that key frame is quicker than reading every frame up to it.
// A job that wants the key frame first is done by a run that reads on to
// its frame, since that run sends every frame on the way. Under the lock.
func (s *Schedule) goesOn(r *lookRun, j work) bool {
	if !r.sized(s.hand) || r.kind == runAhead {
		return false
	}
	if j.kind == runBefore && r.kind != runBefore {
		return false
	}
	if j.key && !r.key && !r.gave && s.shows(s.hand, s.keyBefore(r.grid, j.from)) {
		// A click the hand now drags from: the key frame it opens at goes
		// up on the way, see shows, and is worth more than what the
		// stream has decoded so far. A key frame that would not go up is
		// worth nothing, and a stream that reads on from it is no worse.
		return false
	}
	if j.kind == runHand && r.kind == runBefore && r.from <= s.hand.Frame && s.hand.Frame <= r.target &&
		s.keyBefore(r.grid, r.from) == s.keyBefore(r.grid, s.hand.Frame) {
		// A read behind the hand that the hand has reached: it reads the
		// frames up to the hand's from the same key frame, and the decoder
		// is already on its way there. A new stream from that key frame
		// would decode again what this one has, and on the user's drags of
		// 1 December the picture waited for it at every key frame.
		return true
	}
	if j.from < r.next {
		// The run passed frames the job wants. A run for the hand that
		// has yet to reach its frame goes on all the same: the frames it
		// hands on the way go up too, and a new
		// stream would start over on each move of a hand that drags back
		// toward it.
		if j.kind != runHand || r.kind != runHand || r.next > s.hand.Frame {
			return false
		}
		return s.keyBefore(r.grid, s.hand.Frame) <= r.at+lookSeek
	}
	return s.keyBefore(r.grid, j.from) <= r.at+lookSeek
}

// start starts the decoder on a job for the hand. Under the lock.
func (s *Schedule) start(j work) {
	s.startRun(j, s.hand.Grid, s.hand.W, s.hand.H)
}

// startRun starts a stream of the decoder for a job on a grid at a size.
// Under the lock.
func (s *Schedule) startRun(j work, grid framewire.Grid, w, h int) {
	ctx, stop := context.WithCancel(context.Background())
	r := &lookRun{kind: j.kind, grid: grid, w: w, h: h, from: j.from, key: j.key, target: j.to, next: j.from, at: s.keyBefore(grid, j.from), stop: stop, done: make(chan struct{})}
	s.run = r
	s.looks.WakeLocked()
	go func() {
		s.ended(r, s.safely("reading the frames of the video preview", func() error {
			return s.frames.Stream(ctx, r.grid, r.grid.At(r.from), r.w, r.h, r.key, nil, func(at float64, frame []byte) error {
				return s.got(r, at, frame)
			})
		}))
	}()
}

// errLookDone ends a run that has no more to do: it read the frames it was
// for, or the schedule wants other work.
var errLookDone = errors.New("the look has its frames")

// got takes a frame the decoder made for a run: kept, sent to every look
// whose picture it moves toward the hand, see shows, and then the
// schedule asked whether the run goes on, see plan.
func (s *Schedule) got(r *lookRun, at float64, picture []byte) error {
	frame := r.grid.Holding(at)
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.key && !r.gave && frame < r.from {
		s.learnKey(r.grid, frame, r.from)
	}
	r.gave = true
	// The key frame handed first leaves the run where it was asked to
	// start: the frames up to there are decoded and not handed.
	r.next = max(r.next, frame+1)
	r.at = frame + 1
	// Only the hand's own stream has a frame of the stretch the hand left
	// put up: a frame read around that place or ahead of it is one of where
	// the hand had been, see best.
	made := -1
	if r.kind == runHand {
		made = frame
		if s.run == r && r.sized(s.hand) {
			if frame > s.hand.Frame {
				s.passed = frame
			} else {
				s.made = max(s.made, frame)
			}
		}
	}
	s.keep(keptKey{grid: r.grid, w: r.w, h: r.h, frame: frame}, at, picture, made)
	if s.run != r {
		return errLookDone
	}
	if r.kind == runAhead {
		if frame >= r.target {
			if _, ok := s.want(); !ok && s.readsOn(r) {
				return nil
			}
			s.run = nil
			s.looks.WakeLocked()
			s.plan()
			return errLookDone
		}
		return nil
	}
	s.plan()
	if s.run != r {
		return errLookDone
	}
	return nil
}

// keep keeps a frame the decoder made, for a run or for a play, and hands
// it to whatever waits for it: the frames read ahead, and the looks shows
// puts it up for. A frame of a run or a play that was stopped is shown
// too: it was made, and the hand that left its place may be near. Made is
// the frame where the hand's own stream made it, or -1, see best. Under
// the lock.
func (s *Schedule) keep(k keptKey, at float64, picture []byte, made int) {
	s.kept.put(k, at, picture)
	if a := s.ahead; a != nil {
		a.take(&s.kept, k.grid, k.w, k.h, k.frame, at, picture)
	}
	s.answer(made)
}

// answer sends the looks that wait the kept frame shows puts up nearest
// their place, see best. Under the lock.
func (s *Schedule) answer(made int) {
	s.looking.answer(func(l Hand) (Seen, bool) {
		seen, ok := s.best(l, made)
		if !ok {
			return Seen{}, false
		}
		seen.Kept = false
		if seen.Exact && !l.Moving && l.Frame == s.hand.Frame {
			s.drawing = true
		}
		s.kept.lend(seen.Picture)
		return seen, true
	})
}

// ended takes the end of a run's stream. A run that read what it was for,
// or was stopped, leaves the schedule to say what comes next. One for the
// hand whose decoder failed, or whose video ended before its last frame,
// tells every look that waits why, and the hand's place is read no more
// until the hand moves: asked again, it would fail again. A look before
// the frames the run read waited for it too, for the key frame a hand that
// drags to the left has passed, see keyPassed, and was told nothing.
func (s *Schedule) ended(r *lookRun, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	close(r.done)
	if s.run != r {
		return
	}
	s.run = nil
	s.looks.WakeLocked()
	failed := err != nil && !errors.Is(err, errLookDone)
	if !failed && r.next > r.target {
		s.plan()
		return
	}
	why := err
	if !failed {
		why = errors.New("the video ended before the frame asked for")
	}
	if r.kind != runAhead {
		s.looking.fail(func(Hand) error { return why })
		s.forgetHand()
	}
	s.plan()
}

// Ahead is what the hand is likely to ask for next while it rests, read
// whenever the decoder has nothing to do for the hand and handed to the
// window to keep, so a step there costs no request: the first frames of
// the words either side of the playhead, which Shift and an arrow step
// to, with the frame before each and lookAhead after, which the arrows
// step to from there, and then the first frames of the clips on the
// cards, the likeliest to be clicked first, as many as lookCardBytes
// holds. Each in the order given. Tim asked for every clip on the cards
// to be ready to show, issue #383.
type Ahead struct {
	Grid   framewire.Grid
	W, H   int
	Frames []int
	Cards  []int
	// Has are the cards' frames the window holds at this size already,
	// which are neither read nor handed over again. Which other frames it
	// holds is the schedule's to know, see windowFrames.
	Has []int
	// Held says the hand holds the playhead: nothing is read until a newer
	// Ahead says it let go. A card's seek stood between the hand and the
	// frame under it, issue #596.
	Held bool
	// Sent is where it stands among what its window sent.
	Sent Sent
}

// CardsInOrder are the first frames of the clips on the cards, in the
// order they are read ahead, the likeliest to be clicked first: the card
// under the pointer, then the cards nearest the chosen one in the clip
// list, one after it before one as far before it. cards are in the order
// the clip list shows them, chosen is the place of the chosen clip among
// them, whose frame is on screen and is not read, and hovered the place
// of the card under the pointer, each -1 for none. With none chosen, the
// cards nearest the top go first.
func CardsInOrder(cards []int, chosen, hovered int) []int {
	type card struct {
		frame int
		far   float64
	}
	from := max(chosen, 0)
	order := make([]card, 0, len(cards))
	for i, f := range cards {
		if i == chosen {
			continue
		}
		far := math.Abs(float64(i - from))
		if i < from {
			far += 0.5
		}
		if i == hovered {
			far = -1
		}
		order = append(order, card{f, far})
	}
	slices.SortStableFunc(order, func(a, b card) int { return cmp.Compare(a.far, b.far) })
	out := make([]int, len(order))
	for i, c := range order {
		out[i] = c.frame
	}
	return out
}

// word is the first and last frame read for the word that starts at f:
// the frame before it, for a step back, and the frames a hand that walks
// on from it reaches first.
func (a Ahead) word(f int) (from, to int) {
	return max(0, f-1), min(a.Grid.Count-1, f+lookAhead)
}

// keep are the frames read for the words beside, the ones the window
// holds already too, which it keeps as the ones used last, see Ahead.
func (a Ahead) keep() []int {
	var out []int
	for _, f := range a.Frames {
		from, to := a.word(f)
		for g := from; g <= to; g++ {
			if !slices.Contains(out, g) {
				out = append(out, g)
			}
		}
	}
	return out
}

type aheadWork struct {
	grid framewire.Grid
	w, h int
	// todo is where each read starts and ends, in the order given.
	todo []aheadSpan
	// wants are the frames to hand over, and out the ones read or kept
	// so far, in the order they came.
	wants map[int]bool
	// words are the frames read for the words beside, the first reads of
	// todo.
	words []int
	out   []Seen
	held  bool
	done  chan aheadDone
}

// wordsLeft tells whether a frame for the words beside is still to be
// read: the frames before a hand at rest wait for them, since the next
// press of a word key wants one of them. Under the lock.
func (a *aheadWork) wordsLeft(h Hand) bool {
	if a == nil || a.held || a.grid != h.Grid || a.w != h.W || a.h != h.H {
		return false
	}
	return slices.ContainsFunc(a.words, func(f int) bool { return a.wants[f] })
}

type aheadSpan struct{ from, to int }

type aheadDone struct {
	out []Seen
	err error
}

// take hands a kept frame over to the window, once, where it is one it
// wants, and counts it as sent, see keptFrames.lend. Under the lock.
func (a *aheadWork) take(k *keptFrames, grid framewire.Grid, w, h, frame int, at float64, picture []byte) {
	if grid != a.grid || w != a.w || h != a.h || !a.wants[frame] {
		return
	}
	delete(a.wants, frame)
	k.lend(picture)
	a.out = append(a.out, Seen{Frame: frame, At: at, Picture: picture, Exact: true, Kept: true})
}

// end answers the Ahead, and where it has no answer, why: the frames it
// took then go to nobody and are written by nobody. Under the lock.
func (a *aheadWork) end(k *keptFrames, err error) {
	if err != nil {
		for _, f := range a.out {
			k.written(f.Picture)
		}
		a.done <- aheadDone{err: err}
		return
	}
	a.done <- aheadDone{out: a.out}
}

// Ahead reads the frames of a while the hand rests and returns them once
// they are all read, the ones kept already with them. A newer Ahead takes
// this one's place and answers it with ErrOvertaken, an empty one too,
// which stops the reading: a play's frames come from the same decoder. A
// held one returns at once with nothing. The frames of the words go to
// the frames the window keeps, see windowFrames, and the cards' frames
// to the cards.
func (s *Schedule) Ahead(ctx context.Context, a Ahead) ([]Seen, error) {
	work := s.takeAhead(a)
	switch {
	case work == nil:
		return nil, ErrOvertaken
	case a.Held:
		// Kept for when the hand lets go, which a newer Ahead says. No
		// request waits on it meanwhile.
		return nil, nil
	}
	select {
	case d := <-work.done:
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, f := range d.out {
			if !slices.Contains(a.Cards, f.Frame) {
				s.window.sent(a.Sent.Window, a.Grid, a.W, a.H, f.Frame)
			}
		}
		return d.out, d.err
	case <-ctx.Done():
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.ahead == work {
			s.ahead = nil
			if r := s.run; r != nil && r.kind == runAhead {
				s.stopRun()
			}
			work.end(&s.kept, ctx.Err())
		}
		// Answered as the request ended: nobody writes what it took.
		if d := <-work.done; d.err == nil {
			for _, f := range d.out {
				s.kept.written(f.Picture)
			}
		}
		return nil, ctx.Err()
	}
}

// takeAhead takes an Ahead in, in the place of the one before, and gives
// what is to be read for it, or nil where the window has sent a newer one,
// which took this one's place before it came.
func (s *Schedule) takeAhead(a Ahead) *aheadWork {
	work := &aheadWork{grid: a.Grid, w: a.W, h: a.H, held: a.Held, wants: map[int]bool{}, done: make(chan aheadDone, 1)}
	s.mu.Lock()
	defer s.mu.Unlock()
	if a.Sent.before(s.lastAhead) {
		return nil
	}
	s.lastAhead = a.Sent
	s.window.of(a.Sent.Window)
	// The words' frames the window holds are the ones it used last, so
	// the frames that come make room by letting others go, and a word key
	// pressed next finds its frame there.
	for _, f := range a.keep() {
		s.window.used(a.Grid, a.W, a.H, f)
	}
	has := func(f int) bool { return slices.Contains(a.Has, f) || s.window.has(a.Grid, a.W, a.H, f) }
	inGrid := func(f int) bool { return f >= 0 && f < a.Grid.Count }
	for _, f := range a.Frames {
		read := aheadSpan{from: -1}
		from, to := a.word(f)
		for g := from; g <= to; g++ {
			if has(g) || work.wants[g] {
				continue
			}
			work.wants[g] = true
			work.words = append(work.words, g)
			if read.from < 0 {
				read.from = g
			}
			read.to = g
		}
		if read.from >= 0 {
			work.todo = append(work.todo, read)
		}
	}
	room := lookCardBytes
	for _, f := range a.Cards {
		if size := a.W * a.H * 4; size > room {
			break
		} else {
			room -= size
		}
		// A card's frame is the card's, dressed as its clip, see
		// app.ts: the same frame kept by the window to draw from again
		// is dressed as the frames are, and a click on the card drew
		// its clip's captions after it.
		if !inGrid(f) || slices.Contains(a.Has, f) || work.wants[f] {
			continue
		}
		work.wants[f] = true
		work.todo = append(work.todo, aheadSpan{from: f, to: f})
	}
	if old := s.ahead; old != nil {
		s.ahead = nil
		old.end(&s.kept, ErrOvertaken)
	}
	if r := s.run; r != nil && r.kind == runAhead {
		s.stopRun()
	}
	for f := range work.wants {
		if k, ok := s.kept.peek(keptKey{grid: a.Grid, w: a.W, h: a.H, frame: f}); ok {
			work.take(&s.kept, a.Grid, a.W, a.H, f, k.at, k.picture)
		}
	}
	slices.SortFunc(work.out, func(x, y Seen) int { return x.Frame - y.Frame })
	s.ahead = work
	s.plan()
	s.looks.WakeLocked()
	return work
}

// readAhead starts the decoder on the next frame to read ahead, once it
// has nothing to do for the hand and the hand does not hold the playhead,
// or says the reading is done. Under the lock.
func (s *Schedule) readAhead() {
	a := s.ahead
	if a == nil || a.held || s.run != nil || s.play != nil || s.looking.any() {
		return
	}
	for len(a.todo) > 0 {
		read := a.todo[0]
		a.todo = a.todo[1:]
		// The frames of the read the window still wants, from the first.
		for read.from <= read.to && !a.wants[read.from] {
			read.from++
		}
		if read.from > read.to {
			continue
		}
		s.startRun(work{kind: runAhead, from: read.from, to: read.to}, a.grid, a.w, a.h)
		return
	}
	s.ahead = nil
	a.end(&s.kept, nil)
}

// answerAhead hands the window the frames read ahead once none is left
// to read, whatever the decoder does next: the first frame of the next
// word was read in tens of milliseconds and then waited for the frames
// behind the hand, hundreds, and a press of the word key in between
// found it missing. Under the lock.
func (s *Schedule) answerAhead() {
	a := s.ahead
	if a == nil || a.held {
		return
	}
	if r := s.run; r != nil && r.kind == runAhead {
		return
	}
	for _, read := range a.todo {
		for f := read.from; f <= read.to; f++ {
			if a.wants[f] {
				return
			}
		}
	}
	s.ahead = nil
	a.end(&s.kept, nil)
}

// readingAhead tells whether the run under way reads frames ahead that
// are still to come, and is left to read them: a hand that moved onto a
// frame the window holds wants nothing of the decoder, and a run stopped
// for that and started again for the same frames is a new stream, which
// seeks while the one stopped ends. Under the lock.
func (s *Schedule) readingAhead(r *lookRun) bool {
	a := s.ahead
	return r.kind == runAhead && a != nil && !a.held && s.play == nil && !s.looking.any() &&
		r.grid == a.grid && r.w == a.w && r.h == a.h && r.next <= r.target
}

// readsOn has the run under way read the next of the frames read ahead,
// where reading on gets there sooner than a seek: the next word mostly
// lies in the stretch the hand's run reads, and a stream of its own
// decoded every frame up to it again from the key frame before. Under
// the lock.
func (s *Schedule) readsOn(r *lookRun) bool {
	a := s.ahead
	// A run that has handed no frame yet may still decode its way from
	// the key frame before its first: it stands nowhere near it, and a
	// stream of its own reads on from wherever the decoder stands. A word
	// key pressed 150 ms after the one before waited for frames read on
	// from a stream that was still decoding from the key frame 23 frames
	// back.
	if a == nil || a.held || !r.gave || s.play != nil || s.looking.any() || r.grid != a.grid || r.w != a.w || r.h != a.h {
		return false
	}
	for len(a.todo) > 0 {
		read := a.todo[0]
		for read.from <= read.to && !a.wants[read.from] {
			read.from++
		}
		if read.from > read.to {
			a.todo = a.todo[1:]
			continue
		}
		if read.from < r.next || s.keyBefore(r.grid, read.from) > r.next+lookSeek {
			return false
		}
		a.todo = a.todo[1:]
		r.kind, r.target = runAhead, read.to
		return true
	}
	return false
}

// Near hands over the frames kept around a place the hand rests on, the
// ones the runs for it read on the way, after it and before it, once the
// runs for its frame and the frames around it have ended: lookBack frames
// before it and lookAhead after, and of those only the ones the window
// does not hold, see windowFrames. The window keeps them, so the arrow
// keys and a slow drag find their frames with no request, see app.ts. It
// is also the window saying the frame of the place is on screen: nothing
// is read around a resting place before, see drawing. Once the hand
// moves on, Near hands over what is kept by then.
func (s *Schedule) Near(ctx context.Context, l Hand) []Seen {
	from, to := max(0, l.Frame-lookBack), min(l.Grid.Count-1, l.Frame+lookAhead)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.window.of(l.Sent.Window)
	here := func() bool { return s.handSet && sameSize(s.hand, l) && s.hand.Frame == l.Frame }
	if here() {
		// The frame is on screen: the frames around the place are read
		// now, but for the ones the window holds, and handed over once
		// they are.
		s.drawing = false
		s.plan()
	}
	for {
		r := s.run
		if !here() || r == nil || r.kind == runAhead || !r.sized(l) || r.target < from || r.from > to {
			// The hand went on, or the runs around the place have ended.
			break
		}
		changed := s.looks.WaitLocked()
		s.mu.Unlock()
		select {
		case <-r.done:
		case <-changed:
		case <-ctx.Done():
		}
		s.mu.Lock()
		if ctx.Err() != nil {
			return nil
		}
	}
	var near []Seen
	for f := from; f <= to; f++ {
		if f == l.Frame || s.window.has(l.Grid, l.W, l.H, f) {
			continue
		}
		if k, ok := s.kept.peek(keptKey{grid: l.Grid, w: l.W, h: l.H, frame: f}); ok {
			s.kept.lend(k.picture)
			s.window.sent(l.Sent.Window, l.Grid, l.W, l.H, f)
			near = append(near, Seen{Frame: f, At: k.at, Picture: k.picture, Exact: true, Kept: true})
		}
	}
	return near
}

// HasNear tells whether Near would hand over frames around the place of
// a look the window had answered: a run reads around it, or frames around
// it are kept. A drag faster than lookFast frames a step has none, the
// frames around each place would be sent and let go of again. A slower
// drag has: its next places are the frames read beside it, and each step
// that finds its frame in the window shows it with no request. Without
// them a slow drag waited for a look at every step, 10 ms in the cloud,
// where the window that read its own frames took 1 ms. A hand at rest
// always has: nothing is read around its place until the window asks,
// see drawing.
func (s *Schedule) HasNear(l Hand) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l.Moving && s.step > lookFast {
		return false
	}
	if !l.Moving {
		// What is around a resting place is read once its frame is drawn,
		// and the window asks for it then.
		return true
	}
	from, to := max(0, l.Frame-lookBack), min(l.Grid.Count-1, l.Frame+lookAhead)
	if r := s.run; r != nil && r.kind != runAhead && r.sized(l) && r.target >= from && r.from <= to {
		return true
	}
	for f := from; f <= to; f++ {
		if f != l.Frame && s.kept.has(keptKey{grid: l.Grid, w: l.W, h: l.H, frame: f}) {
			return true
		}
	}
	return false
}

// keptKey is a frame of a grid at a size.
type keptKey struct {
	grid  framewire.Grid
	w, h  int
	frame int
}

type keptFrame struct {
	key     keptKey
	at      float64
	picture []byte
}

// keptFrames holds the frames decoded last, up to most bytes, the frame
// used longest ago let go of first. A frame kept is never changed. Once
// it is let go of, and nobody writes it out any more, its buffer goes
// back to the decoder, which reads a later frame into it rather than into
// new memory, see lend.
type keptFrames struct {
	most  int
	bytes int
	order list.List
	at    map[keptKey]*list.Element
	// readers counts, by a picture's first byte, the frames sent with it
	// that are not written out yet, see lend, and dropped are the
	// pictures let go of while one still was: each goes back to the
	// decoder once the last is written.
	readers map[*byte]int
	dropped map[*byte][]byte
	// give hands a picture nobody keeps or writes any more back to the
	// decoder, see EpisodeFrames.Give. Nil keeps nothing.
	give func(picture []byte)
}

func newKeptFrames(most int, give func([]byte)) keptFrames {
	return keptFrames{most: most, at: map[keptKey]*list.Element{}, readers: map[*byte]int{}, dropped: map[*byte][]byte{}, give: give}
}

func (k *keptFrames) get(key keptKey) (keptFrame, bool) {
	e, ok := k.at[key]
	if !ok {
		return keptFrame{}, false
	}
	k.order.MoveToFront(e)
	return e.Value.(keptFrame), true
}

func (k *keptFrames) put(key keptKey, at float64, picture []byte) {
	k.remove(key)
	k.at[key] = k.order.PushFront(keptFrame{key: key, at: at, picture: picture})
	k.bytes += len(picture)
	k.fit()
}

func (k *keptFrames) remove(key keptKey) {
	if e, ok := k.at[key]; ok {
		k.letGo(e)
	}
}

// fit lets the frames used longest ago go until the rest fit.
func (k *keptFrames) fit() {
	for k.bytes > k.most && k.order.Len() > 1 {
		k.letGo(k.order.Back())
	}
}

// letGo lets a kept frame go, and gives its picture back unless a frame
// sent with it is still being written.
func (k *keptFrames) letGo(e *list.Element) {
	f := e.Value.(keptFrame)
	k.order.Remove(e)
	delete(k.at, f.key)
	k.bytes -= len(f.picture)
	if len(f.picture) == 0 {
		return
	}
	if k.readers[&f.picture[0]] > 0 {
		k.dropped[&f.picture[0]] = f.picture
		return
	}
	if k.give != nil {
		k.give(f.picture)
	}
}

// lend counts a kept picture as sent, to be written out by whoever it
// was sent to, who gives it back with written once it is: until then it
// is not given to the decoder, whose next frame would be read into it
// while it is written.
func (k *keptFrames) lend(picture []byte) {
	if len(picture) > 0 {
		k.readers[&picture[0]]++
	}
}

// written takes back a picture lend counted, and gives it to the decoder
// where it was let go of and this was the last frame sent with it. One
// that was never counted, or was cleared since, is left alone.
func (k *keptFrames) written(picture []byte) {
	if len(picture) == 0 {
		return
	}
	at := &picture[0]
	n := k.readers[at]
	if n == 0 {
		return
	}
	if n > 1 {
		k.readers[at] = n - 1
		return
	}
	delete(k.readers, at)
	if p, ok := k.dropped[at]; ok {
		delete(k.dropped, at)
		if k.give != nil {
			k.give(p)
		}
	}
}

// clear lets go of every frame kept, and gives none back: the memory is
// what the schedule lets go of, see LetFramesGo. A frame sent and written
// later is then nobody's, and is cleaned up as any other memory is.
func (k *keptFrames) clear() {
	*k = newKeptFrames(k.most, k.give)
}

// peek is get without making the frame the one used last.
func (k *keptFrames) peek(key keptKey) (keptFrame, bool) {
	if e, ok := k.at[key]; ok {
		return e.Value.(keptFrame), true
	}
	return keptFrame{}, false
}

func (k *keptFrames) has(key keptKey) bool {
	_, ok := k.at[key]
	return ok
}

func framesApart(a, b int) int {
	if a < b {
		return b - a
	}
	return a - b
}
