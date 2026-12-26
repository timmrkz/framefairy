package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"framefairy/internal/framewire"
)

// waitWalk is a video preview that asks for everything a schedule
// answers, in an order nobody planned: looks of a hand that clicks, drags
// and lets go, the frames around a place, frames read ahead, plays, a
// workspace that goes to sleep and one that closes. The decoder makes a
// frame, fails, panics or comes to the end of the video when the walk
// says, and between two steps everything stands still, in a testing/synctest
// bubble, so what waits then waits for something that has to come.
type waitWalk struct {
	t    *testing.T
	r    *rand.Rand
	dec  *heldDecoder
	s    *Schedule
	grid framewire.Grid

	streams []*waitStream
	plays   []*Play
	sent    uint64

	mu sync.Mutex
	// asked are the requests not answered yet, by what they asked, and
	// steps what the walk did, for a walk that failed.
	asked map[int]waitAsk
	next  int
	steps []string
	// written are the frames sent and not given back yet.
	written []waitFrame
	wrong   string
}

type waitAsk struct {
	what   string
	cancel context.CancelFunc
}

type waitFrame struct {
	frame   int
	picture []byte
}

// waitPanic is what a decoder that panics says, see make.
const waitPanic = "the decoder broke"

// waitStream is a stream of the decoder and the frame it makes next: the
// key frame before the first one asked for where the stream asked for it,
// and then every frame from the first.
type waitStream struct {
	*heldStream
	next int
}

const waitKeys = 12

func newWaitWalk(t *testing.T, seed uint64) *waitWalk {
	dec := newHeldDecoder(t)
	w := &waitWalk{t: t, r: rand.New(rand.NewPCG(seed, 1)), dec: dec, s: scheduleOf(t, dec),
		grid: framewire.Grid{Num: 25, Den: 1, Count: 120}, asked: map[int]waitAsk{}}
	// A look left waiting is a mistake, and so is every panic but the
	// decoder's own.
	w.s.say = func(level slog.Level, line string) {
		if level >= slog.LevelError && !strings.Contains(line, waitPanic) {
			t.Errorf("seed %d: the schedule said %s", seed, line)
		}
	}
	if w.r.IntN(2) == 0 {
		// Few frames kept, so the ones a place needs were let go of.
		keepOnly(w.s, 1+w.r.IntN(12))
	}
	return w
}

func (w *waitWalk) did(format string, args ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.steps = append(w.steps, fmt.Sprintf(format, args...))
}

// ask runs a request on a goroutine of its own, as the app serves it.
func (w *waitWalk) ask(what string, serve func(ctx context.Context) []waitFrame) {
	w.did("%s", what)
	ctx, cancel := context.WithCancel(context.Background())
	w.mu.Lock()
	n := w.next
	w.next++
	w.asked[n] = waitAsk{what, cancel}
	w.mu.Unlock()
	go func() {
		defer cancel()
		got := serve(ctx)
		w.mu.Lock()
		defer w.mu.Unlock()
		delete(w.asked, n)
		w.written = append(w.written, got...)
	}()
}

func (w *waitWalk) from() Sent {
	w.sent++
	return Sent{Window: "walk", N: w.sent}
}

func (w *waitWalk) hand() Hand {
	h := Hand{Grid: w.grid, Frame: w.r.IntN(w.grid.Count), W: 4, H: 2, Moving: w.r.IntN(2) == 0, Shown: w.r.IntN(w.grid.Count+1) - 1}
	w.s.mu.Lock()
	last, set := w.s.hand, w.s.handSet
	w.s.mu.Unlock()
	if set && w.r.IntN(3) > 0 {
		// Near the place before, or at it.
		h.Frame = min(max(last.Frame+w.r.IntN(9)-4, 0), w.grid.Count-1)
	}
	if w.r.IntN(12) == 0 {
		h.W = 6
	}
	return h
}

func (w *waitWalk) look() {
	h := w.hand()
	h.Sent = w.from()
	h.Has = w.r.IntN(4) == 0 && slices.Contains(w.s.Keeps().Frames, h.Frame) || w.r.IntN(20) == 0
	w.ask(fmt.Sprintf("look %d, moving %v, shown %d, has %v, wide %d", h.Frame, h.Moving, h.Shown, h.Has, h.W), func(ctx context.Context) []waitFrame {
		seen, err := w.s.Look(ctx, h)
		if err != nil {
			return nil
		}
		return []waitFrame{{seen.Frame, seen.Picture}}
	})
}

func (w *waitWalk) near() {
	w.s.mu.Lock()
	h, set := w.s.hand, w.s.handSet
	w.s.mu.Unlock()
	if !set {
		h = w.hand()
	}
	h.Sent = w.from()
	w.ask(fmt.Sprintf("near %d", h.Frame), func(ctx context.Context) []waitFrame { return seenFrames(w.s.Near(ctx, h)) })
}

func (w *waitWalk) ahead() {
	a := Ahead{Grid: w.grid, W: 4, H: 2, Held: w.r.IntN(6) == 0, Sent: w.from()}
	for range w.r.IntN(3) {
		a.Frames = append(a.Frames, w.r.IntN(w.grid.Count))
	}
	for range w.r.IntN(4) {
		a.Cards = append(a.Cards, w.r.IntN(w.grid.Count))
	}
	w.ask(fmt.Sprintf("ahead words %v cards %v held %v", a.Frames, a.Cards, a.Held), func(ctx context.Context) []waitFrame {
		seen, _ := w.s.Ahead(ctx, a)
		return seenFrames(seen)
	})
}

func seenFrames(seen []Seen) []waitFrame {
	var out []waitFrame
	for _, f := range seen {
		out = append(out, waitFrame{f.Frame, f.Picture})
	}
	return out
}

func (w *waitWalk) play() {
	start := float64(w.r.IntN(80)) / 25
	a := PlayAsk{Grid: w.grid, W: 4, H: 2, Pieces: []PlayPiece{{start, start + 0.4}, {start + 0.8, start + 1.2}}, Moment: start,
		Cue: w.r.IntN(3) == 0, Waits: w.r.IntN(2) == 0}
	w.did("play from %.2f, cue %v, waits %v", start, a.Cue, a.Waits)
	p := w.s.Play(a)
	w.plays = append(w.plays, p)
	go func() {
		_ = p.Pictures(context.Background(), func(f PlayFrame) error {
			w.mu.Lock()
			defer w.mu.Unlock()
			if !f.Rest {
				w.written = append(w.written, waitFrame{f.Frame, f.Picture})
			}
			return nil
		})
	}()
}

// steer does something to a play there is.
func (w *waitWalk) steer() {
	if len(w.plays) == 0 {
		return
	}
	i := w.r.IntN(len(w.plays))
	p := w.plays[i]
	switch w.r.IntN(4) {
	case 0:
		w.did("play %d goes", i)
		p.Go()
	case 1:
		w.did("play %d is held", i)
		p.Hold()
	case 2:
		start := p.program.pieces[0].Start
		_, ok := p.Retake([]PlayPiece{{start, start + 1}}, false, 0.2)
		w.did("play %d takes a change, %v", i, ok)
	case 3:
		w.did("play %d stops", i)
		p.Stop()
		w.plays = slices.Delete(w.plays, i, i+1)
	}
}

// open takes the streams the schedule opened, and drops the ones it
// stopped.
func (w *waitWalk) open() {
	for {
		select {
		case st := <-w.dec.opened:
			next := st.from
			if st.key {
				next -= next % waitKeys
			}
			w.streams = append(w.streams, &waitStream{st, next})
			continue
		default:
		}
		break
	}
	// Two runs of a play open their streams side by side, in either order.
	slices.SortStableFunc(w.streams, func(a, b *waitStream) int { return a.from - b.from })
	w.streams = slices.DeleteFunc(w.streams, func(st *waitStream) bool { return st.ctx.Err() != nil || len(st.ended) > 0 })
}

// make has the decoder make the next frame of a stream, or with fails
// come to grief on the way now and then.
func (w *waitWalk) make(fails bool) {
	if len(w.streams) == 0 {
		return
	}
	st := w.streams[w.r.IntN(len(w.streams))]
	f := heldFrame{frame: st.next, took: make(chan error, 1)}
	switch {
	case st.next >= w.grid.Count:
		f.end = errors.New("past the last frame")
	case fails && w.r.IntN(25) == 0:
		f.end = errors.New("the decoder failed")
	case fails && w.r.IntN(50) == 0:
		f.panics = waitPanic
	}
	select {
	case st.frames <- f:
		w.did("the stream from %d makes %d, %v%s", st.from, st.next, f.end, f.panics)
		st.next = max(st.next+1, st.from)
	default:
		// A play that was sent enough takes no more yet.
	}
}

// writeOut gives back the frames sent, as the app does once each is
// written, still reading as the frame it is.
func (w *waitWalk) writeOut() {
	w.mu.Lock()
	written := w.written
	w.written = nil
	w.mu.Unlock()
	for _, f := range written {
		for _, b := range f.picture {
			if b != byte(f.frame) {
				w.wrong = fmt.Sprintf("frame %d reads %v while it is written", f.frame, f.picture)
			}
		}
		w.s.Give(f.picture)
	}
}

// settled lets everything go on until it stands still, and says what is
// wrong then: a play that has the decoder and reads nothing, or a request
// that waits while the decoder has nothing to do, no play has it and the
// window owes no word that it drew.
func (w *waitWalk) settled() {
	synctest.Wait()
	w.open()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.s.mu.Lock()
	defer w.s.mu.Unlock()
	if w.wrong == "" && w.s.play != nil && len(w.streams) == 0 {
		w.wrong = fmt.Sprintf("the play from %.2f has the decoder and reads nothing", w.s.play.program.pieces[0].Start)
	}
	if w.wrong == "" && len(w.asked) > 0 && len(w.streams) == 0 && w.s.play == nil && (!w.s.drawing || w.s.looking.any()) {
		var asked []string
		for _, a := range w.asked {
			asked = append(asked, a.what)
		}
		w.wrong = fmt.Sprintf("%q wait and nothing is made for them", asked)
	}
}

func (w *waitWalk) check(seed uint64) {
	if w.wrong != "" {
		w.t.Fatalf("seed %d: %s, after\n%s", seed, w.wrong, strings.Join(w.steps, "\n"))
	}
}

// end lets go of all that still waits.
func (w *waitWalk) end() {
	for _, p := range w.plays {
		p.Stop()
	}
	w.mu.Lock()
	for _, a := range w.asked {
		a.cancel()
	}
	w.mu.Unlock()
	w.s.Close()
}

func (w *waitWalk) step() {
	switch n := w.r.IntN(100); {
	case n < 50:
		w.make(true)
	case n < 68:
		w.look()
	case n < 76:
		w.near()
	case n < 83:
		w.ahead()
	case n < 86:
		w.play()
	case n < 90:
		w.steer()
	case n < 96:
		w.writeOut()
	case n < 98:
		w.did("the workspace sleeps")
		w.s.LetFramesGo()
	case n < 99:
		w.did("the video preview closes")
		w.s.Close()
	default:
		w.mu.Lock()
		if len(w.asked) > 0 {
			a := w.asked[slices.Min(slices.Collect(maps.Keys(w.asked)))]
			a.cancel()
			w.steps = append(w.steps, "called off: "+a.what)
		}
		w.mu.Unlock()
	}
}

// Whatever a video preview asks of the schedule, in whatever order, no
// request waits once nothing is made for it, the decoder comes to rest,
// no play keeps it with nothing to read, every frame sent is whole until
// it is given back, and once all is over
// the schedule counts no frame as sent that was given back. A wait like
// that is a picture that stands still while the playhead moves, for good,
// issue #1101.
func TestNoRequestWaitsWithNothingMadeForIt(t *testing.T) {
	t.Parallel()
	for seed := range uint64(waitSeeds) {
		synctest.Test(t, func(t *testing.T) { newWaitWalk(t, seed).run(seed) })
	}
}

// waitSeeds is how many walks the test above takes, a few seconds under
// the race detector. A change to the schedule or to a play is worth many
// more, once, see docs/VIDEO-PREVIEW.md.
const waitSeeds = 400

func (w *waitWalk) run(seed uint64) {
	defer w.end()
	for range 80 {
		w.step()
		w.settled()
		w.check(seed)
	}
	// Everything comes to its end: the plays stop, and the decoder makes
	// what is asked of it while the window says it drew.
	for _, p := range w.plays {
		p.Stop()
	}
	for made := 0; ; made++ {
		w.settled()
		if made > 5000 {
			w.wrong = "the decoder never comes to rest"
		}
		w.check(seed)
		if len(w.streams) > 0 {
			w.make(false)
		} else if len(w.asked) > 0 {
			w.near()
		} else {
			break
		}
	}
	w.s.Close()
	w.writeOut()
	synctest.Wait()
	w.check(seed)
	w.s.mu.Lock()
	defer w.s.mu.Unlock()
	if n := len(w.s.kept.readers); n > 0 {
		w.t.Fatalf("seed %d: %d frames are counted as sent that nobody has, after\n%s", seed, n, strings.Join(w.steps, "\n"))
	}
}

// The decoder comes to rest at a place, and the look of it is answered:
// each of these had it read the same frames again for good, so whatever
// waited behind it, the frames around the place or the ones read ahead,
// never came.
func TestTheDecoderComesToRestAtAPlace(t *testing.T) {
	at := func(frame, shown int, moving bool) Hand {
		return Hand{Frame: frame, W: 4, H: 2, Shown: shown, Moving: moving}
	}
	for _, c := range []struct {
		name string
		// keep is how many frames the schedule keeps, and keys the key
		// frames the decoder was seen to start from.
		keep  int
		keys  []keyFrame
		looks []Hand
	}{
		{"before the first key frame seen, which counted back lies before the video", 100,
			[]keyFrame{{at: 24, clear: 48}}, []Hand{at(10, -1, false)}},
		{"in a big video preview, where the frames on the way let go of the first of them", 1,
			[]keyFrame{{at: 24, clear: 35}, {at: 48, clear: 48}}, []Hand{at(80, 33, true), at(61, 33, false)}},
		{"in a big video preview, where the frames on the way let go of the key frame passed", 1,
			[]keyFrame{{at: 12, clear: 23}, {at: 24, clear: 24}, {at: 36, clear: 36}}, []Hand{at(40, 116, true), at(35, 116, true)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				w := newWaitWalk(t, 0)
				defer w.end()
				keepOnly(w.s, c.keep)
				w.s.mu.Lock()
				w.s.keys[w.grid] = c.keys
				w.s.mu.Unlock()
				for _, h := range c.looks {
					h.Grid, h.Sent = w.grid, w.from()
					w.ask(fmt.Sprintf("look %d", h.Frame), func(ctx context.Context) []waitFrame {
						seen, err := w.s.Look(ctx, h)
						if err != nil {
							return nil
						}
						return []waitFrame{{seen.Frame, seen.Picture}}
					})
					w.settled()
				}
				drawn := false
				for made := 0; ; made++ {
					w.settled()
					if made > 500 {
						w.wrong = "the decoder never comes to rest"
					}
					w.check(0)
					if len(w.streams) > 0 {
						w.make(false)
					} else if !drawn {
						drawn = true
						w.near()
					} else {
						break
					}
				}
				if len(w.asked) > 0 {
					t.Errorf("%d requests still wait", len(w.asked))
				}
			})
		})
	}
}

// A drag to the left has the key frame the hand passed read first, and a
// decoder that fails on the way there fails the look, which waited for a
// frame before the ones the failed stream was to read and was told
// nothing.
func TestALookHearsOfTheKeyFrameItPassedFailing(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	h := move(60, 400)
	look := lookFor(s, h)
	waits(s, h)
	st := dec.next(t)
	if st.from <= h.Frame {
		t.Fatalf("the stream was opened from %d, want from a key frame the hand passed", st.from)
	}
	st.frames <- heldFrame{end: errors.New("the disk is gone"), took: make(chan error, 1)}
	if got := <-look; got.err == nil || !strings.Contains(got.err.Error(), "the disk is gone") {
		t.Errorf("the look was answered with %+v, %v, want why the decoder failed", got.seen, got.err)
	}
}

// Frames to read ahead are read though the window never says it drew the
// frame of a place: it went to sleep, let go of the video, or was told the
// decoder failed, and says so of no place any more.
func TestTheFramesAheadAreReadThoughTheWindowForgotThePlace(t *testing.T) {
	for _, c := range []struct {
		name   string
		forget func(s *Schedule)
		// again says the frames ahead are asked for once more after it.
		again bool
	}{
		{"the workspace went to sleep", (*Schedule).LetFramesGo, false},
		{"the video preview closed and opened again", (*Schedule).Close, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dec := newHeldDecoder(t)
				s := scheduleOf(t, dec)
				defer s.Close()
				click := lookFor(s, rest(48))
				st := dec.next(t)
				_ = st.give(t, 47)
				_ = st.give(t, 48)
				if got := <-click; got.err != nil {
					t.Fatal(got.err)
				}
				// The window draws the frame, and has not said so.
				ahead := aheadFor(s, aheadOf(nil, []int{300}))
				until(s, func() bool { return s.ahead != nil })
				dec.none(t)
				c.forget(s)
				if c.again {
					if got := <-ahead; !errors.Is(got.err, ErrOvertaken) {
						t.Fatalf("the frames ahead were answered with %v", got.err)
					}
					ahead = aheadFor(s, aheadOf(nil, []int{300}))
				}
				read := dec.next(t)
				_ = read.give(t, 300)
				if got := <-ahead; got.err != nil || !slices.Equal(got.frames, []int{300}) {
					t.Errorf("the frames ahead were answered with %v, %v", got.frames, got.err)
				}
			})
		})
	}
}

// Whatever leaves a look waiting with nothing made for it, the look ends
// all the same, with the frame nearest its place where one may go up and
// with an error otherwise, the log says where the hand was, and the frames
// to read ahead, which waited behind it, are read. No order
// of asks is known to leave one, see TestNoRequestWaitsWithNothingMadeForIt,
// so the schedule is told of a hand it forgot.
func TestALookNothingIsMadeForEnds(t *testing.T) {
	for _, c := range []struct {
		name string
		look Hand
		err  error
	}{
		{"with an error", rest(310), ErrStalled},
		{"with the frame kept nearest", move(310, 200), nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dec := newHeldDecoder(t)
				s := newSchedule(dec)
				defer s.Close()
				var said []string
				s.say = func(level slog.Level, line string) {
					if level == slog.LevelError {
						said = append(said, line)
					}
				}
				look := lookFor(s, c.look)
				waits(s, c.look)
				ahead := aheadFor(s, aheadOf(nil, []int{100}))
				until(s, func() bool { return s.ahead != nil })
				s.mu.Lock()
				s.kept.put(keptKey{grid: lookGrid, w: 4, h: 2, frame: 305}, lookGrid.At(305), make([]byte, 32))
				s.forgetHand()
				s.plan()
				lines := slices.Clone(said)
				s.mu.Unlock()
				got := <-look
				if !errors.Is(got.err, c.err) || c.err == nil && got.seen.Frame != 305 {
					t.Errorf("the look was answered with frame %d, %v, want %v", got.seen.Frame, got.err, c.err)
				}
				if len(lines) != 1 || !strings.Contains(lines[0], "Frame:310") {
					t.Errorf("the log says %q, want one line with the hand's place", lines)
				}
				// The streams of the look come first.
				read := dec.next(t)
				for read.ctx.Err() != nil {
					read = dec.next(t)
				}
				_ = read.give(t, 100)
				if got := <-ahead; got.err != nil || !slices.Equal(got.frames, []int{100}) {
					t.Errorf("the frames ahead were answered with %v, %v", got.frames, got.err)
				}
			})
		})
	}
}

// The frame under a hand that rests or drags is read once: held by the
// window, it is not read again because a big video preview had the frames
// around the place let go of it. A look that waits lacks it, and it is.
func TestTheFrameUnderTheHandIsNotReadAgainForAWindowThatHoldsIt(t *testing.T) {
	s := scheduleOf(t, newHeldDecoder(t))
	s.mu.Lock()
	defer s.mu.Unlock()
	h := move(48, 40)
	s.hand, s.handSet = h, true
	s.window.sent("", h.Grid, h.W, h.H, h.Frame)
	if j, ok := s.want(); !ok || j.from == h.Frame || j.kind == runHand {
		t.Errorf("wants %+v, %v, want the frames after the hand", j, ok)
	}
	s.looking.add(h)
	if j, ok := s.want(); !ok || j.kind != runHand || j.to < h.Frame {
		t.Errorf("wants %+v, %v while a look waits for the frame, want that frame", j, ok)
	}
}
