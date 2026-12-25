package engine

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"framefairy/internal/framewire"
)

// The schedule is a function of the places the hand gives it and of what
// the decoder answers, so these tests give it places and make the
// decoder's frames themselves, one at a time, and count what was decoded
// and what was sent. A stream of the decoder stands still until the test
// gives it a frame, so no test waits on the clock.

// heldDecoder is a decoder whose streams hand over a frame when the test
// gives one, and say so once the schedule has taken it. It reads a frame
// into a buffer given back, see Give, where it has one, the way the
// episode's decoder does.
type heldDecoder struct {
	t      testing.TB
	opened chan *heldStream

	mu sync.Mutex
	// free are the buffers given back, and made counts the ones made new.
	free [][]byte
	made int
}

type heldStream struct {
	from   int
	key    bool
	skip   func() float64
	ctx    context.Context
	frames chan heldFrame
	ended  chan error
}

type heldFrame struct {
	// panics has the decoder panic with it rather than make the frame.
	panics string
	frame  int
	took   chan error
	end    error
}

func newHeldDecoder(t testing.TB) *heldDecoder {
	return &heldDecoder{t: t, opened: make(chan *heldStream, 16)}
}

// scheduleOf is a schedule of a decoder whose mistakes fail the test: a
// panic it caught, a look it left waiting, a frame given back twice, all
// it writes to the log as an error.
func scheduleOf(t testing.TB, frames framesSource) *Schedule {
	s := newSchedule(frames)
	s.say = func(level slog.Level, line string) {
		if level >= slog.LevelError {
			t.Errorf("the schedule said: %s", line)
		}
	}
	return s
}

func (d *heldDecoder) Stream(ctx context.Context, grid framewire.Grid, from float64, width, height int, key bool,
	skip func() float64, got func(at float64, frame []byte) error) error {
	s := &heldStream{from: grid.Holding(from), key: key, skip: skip, ctx: ctx, frames: make(chan heldFrame), ended: make(chan error, 1)}
	d.opened <- s
	for {
		select {
		case <-ctx.Done():
			s.ended <- ctx.Err()
			return ctx.Err()
		case f := <-s.frames:
			if f.panics != "" {
				s.ended <- errors.New(f.panics)
				panic(f.panics)
			}
			if f.end != nil {
				s.ended <- f.end
				f.took <- f.end
				return f.end
			}
			// Every byte of a frame is its number, so a test sees what
			// was read into a buffer.
			picture := d.buffer(width * height * 4)
			for i := range picture {
				picture[i] = byte(f.frame)
			}
			err := got(grid.At(f.frame), picture)
			f.took <- err
			if err != nil {
				s.ended <- err
				return err
			}
		}
	}
}

// buffer is a buffer given back, or a new one.
func (d *heldDecoder) buffer(size int) []byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i, b := range d.free {
		if len(b) == size {
			d.free = slices.Delete(d.free, i, i+1)
			return b
		}
	}
	d.made++
	return make([]byte, size)
}

// Give takes a buffer back, once: two frames would be read into one that
// was given back twice, issue #1108.
func (d *heldDecoder) Give(frame []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if slices.ContainsFunc(d.free, func(b []byte) bool { return &b[0] == &frame[0] }) {
		d.t.Errorf("the buffer of frame %d was given back twice", frame[0])
		return
	}
	d.free = append(d.free, frame)
}

// given says whether the buffer of picture was given back.
func (d *heldDecoder) given(picture []byte) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.ContainsFunc(d.free, func(b []byte) bool { return &b[0] == &picture[0] })
}

// give hands over a frame and says what the schedule made of it: nil to
// go on, or why the stream ends.
func (s *heldStream) give(t *testing.T, frame int) error {
	t.Helper()
	took := make(chan error, 1)
	select {
	case s.frames <- heldFrame{frame: frame, took: took}:
	case <-s.ctx.Done():
		t.Fatalf("frame %d was given to the stream from %d, which was stopped", frame, s.from)
	}
	return <-took
}

// next is the stream the schedule opens next.
func (d *heldDecoder) next(t *testing.T) *heldStream {
	t.Helper()
	return <-d.opened
}

// none says no stream was opened since the last one taken.
func (d *heldDecoder) none(t *testing.T) {
	t.Helper()
	select {
	case s := <-d.opened:
		t.Fatalf("a stream from %d was opened", s.from)
	default:
	}
}

// stopped says the stream was stopped, by the schedule or by itself.
func (s *heldStream) stopped(t *testing.T) {
	t.Helper()
	<-s.ctx.Done()
}

// until goes on once ok says yes, asked again each time a look starts to
// wait, never on the clock. ok is asked with the schedule's lock held.
func until(s *Schedule, ok func() bool) {
	for {
		s.mu.Lock()
		if ok() {
			s.mu.Unlock()
			return
		}
		changed := s.looks.WaitLocked()
		s.mu.Unlock()
		<-changed
	}
}

// waits goes on once the hand's look for h waits on the schedule.
func waits(s *Schedule, h Hand) {
	until(s, func() bool {
		return slices.ContainsFunc(s.looking.waiting, func(w *lookWaiter[Hand, Seen]) bool { return reflect.DeepEqual(w.look, h) })
	})
}

var lookGrid = framewire.Grid{Num: 25, Den: 1, Count: 500}

type looked struct {
	seen Seen
	err  error
}

// lookFor asks the schedule for a place, answered on the channel.
func lookFor(s *Schedule, h Hand) chan looked {
	out := make(chan looked, 1)
	go func() {
		seen, err := s.Look(context.Background(), h)
		out <- looked{seen, err}
	}()
	return out
}

// onScreen is the window that drew the frame of the place the hand rests
// on and asks Near, holding none of the frames around it. Nothing is read
// around a resting place before. Answered on the channel.
func onScreen(s *Schedule, h Hand) chan []Seen {
	out := make(chan []Seen, 1)
	go func() { out <- s.Near(context.Background(), h) }()
	return out
}

func rest(frame int) Hand { return Hand{Grid: lookGrid, Frame: frame, W: 4, H: 2, Shown: -1} }
func move(frame, shown int) Hand {
	return Hand{Grid: lookGrid, Frame: frame, W: 4, H: 2, Moving: true, Shown: shown}
}

// The arrow keys after a click find their frames kept: the frame of the
// click, the one before it, and a few after it, from one stream.
func TestAClickBringsItsFrameAndTheFramesBesideIt(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	click := lookFor(s, rest(48))
	st := dec.next(t)
	if st.from != 47 || st.key {
		t.Fatalf("a click opened a stream from %d, key first %v, want from the frame before it without the key frame", st.from, st.key)
	}
	if err := st.give(t, 47); err != nil {
		t.Fatalf("frame 47 ended the stream: %v", err)
	}
	// The stream ends at the click's frame while the window draws it.
	if err := st.give(t, 48); !errors.Is(err, errLookDone) {
		t.Fatalf("the stream went on past the click's frame before it was drawn: %v", err)
	}
	got := <-click
	if got.err != nil || got.seen.Frame != 48 || !got.seen.Exact {
		t.Fatalf("the click got %+v, %v", got.seen, got.err)
	}
	dec.none(t)
	near := onScreen(s, rest(48))
	if st = dec.next(t); st.from != 49 || st.key {
		t.Fatalf("once the frame was drawn, a stream was opened from %d, key first %v, want from the frame after it", st.from, st.key)
	}
	for f := 49; f < 48+lookAhead; f++ {
		if err := st.give(t, f); err != nil {
			t.Fatalf("frame %d ended the stream: %v", f, err)
		}
	}
	if err := st.give(t, 48+lookAhead); !errors.Is(err, errLookDone) {
		t.Fatalf("the stream went on past the frames after the click: %v", err)
	}
	// Then the frames further before it, from the key frame before them.
	if behind := dec.next(t); behind.from != 25 || !behind.key {
		t.Fatalf("the frames before the click were read from %d, key first %v", behind.from, behind.key)
	}
	step := func(f int) {
		t.Helper()
		got := <-lookFor(s, rest(f))
		if got.err != nil || got.seen.Frame != f || !got.seen.Exact {
			t.Fatalf("a step to %d got %+v, %v", f, got.seen, got.err)
		}
	}
	step(47)
	// The hand went on before the frames before the click were read: the
	// window is handed what was read by then, but for the frame of the
	// step, which it has.
	var handed []int
	for _, n := range <-near {
		handed = append(handed, n.Frame)
	}
	if want := []int{49, 50, 51, 52}; !slices.Equal(handed, want) {
		t.Fatalf("the window was handed frames %v, want %v", handed, want)
	}
	step(49)
	step(48 + lookAhead)
}

// A click far from the frame on screen has its own frame read first, and
// the frame before it once the frames after it are read. Read from the
// frame before, the frame clicked came a frame later, and the frame
// before can lie before the place's key frame, a whole seek further back.
func TestAFarClickBringsItsOwnFrameFirst(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	far := rest(300)
	far.Shown = 10
	click := lookFor(s, far)
	st := dec.next(t)
	if st.from != 300 || st.key {
		t.Fatalf("a far click opened a stream from %d, key first %v, want from its own frame", st.from, st.key)
	}
	_ = st.give(t, 300)
	if got := <-click; got.err != nil || got.seen.Frame != 300 || !got.seen.Exact {
		t.Fatalf("the click got %+v, %v", got.seen, got.err)
	}
	onScreen(s, far)
	if st = dec.next(t); st.from != 301 {
		t.Fatalf("once the frame was drawn, a stream was opened from %d, want from the frame after it", st.from)
	}
	for f := 301; f < 300+lookAhead; f++ {
		_ = st.give(t, f)
	}
	if err := st.give(t, 300+lookAhead); !errors.Is(err, errLookDone) {
		t.Fatalf("the stream went on past the frames after the click: %v", err)
	}
	// The frames before it come last, from the key frame before the
	// furthest of them, in one stream.
	before := dec.next(t)
	if before.from != 275 || !before.key {
		t.Fatalf("the frames before the click were read from %d, key first %v", before.from, before.key)
	}
	for f := 275; f < 299; f++ {
		_ = before.give(t, f)
	}
	if err := before.give(t, 299); !errors.Is(err, errLookDone) {
		t.Fatalf("the reading of the frames before went on: %v", err)
	}
	until(s, func() bool { return s.run == nil })
	if got := <-lookFor(s, rest(299)); !got.seen.Kept {
		t.Fatalf("a step back after the click got %+v, %v, want it kept", got.seen, got.err)
	}
	dec.none(t)
}

// A click on another place before the frame came stops the decoder's work
// for the first at once, and the first click is answered as overtaken.
func TestTheNewestPlaceWins(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	first := lookFor(s, rest(48))
	old := dec.next(t)
	second := lookFor(s, rest(200))
	if got := <-first; !errors.Is(got.err, ErrOvertaken) {
		t.Fatalf("the first click got %+v, %v, want it overtaken", got.seen, got.err)
	}
	old.stopped(t)
	st := dec.next(t)
	if st.from != 199 {
		t.Fatalf("the second click opened a stream from %d", st.from)
	}
	_ = st.give(t, 199)
	_ = st.give(t, 200)
	if got := <-second; got.err != nil || got.seen.Frame != 200 || !got.seen.Exact {
		t.Fatalf("the second click got %+v, %v", got.seen, got.err)
	}
}

// A key frame further from the place than the frame on screen is not
// sent: the picture would jump away from the hand.
func TestAKeyFrameFurtherThanTheFrameOnScreenIsNotSent(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	at := lookFor(s, move(120, 118))
	st := dec.next(t)
	_ = st.give(t, 100)
	select {
	case got := <-at:
		t.Fatalf("the place got %+v, %v while its key frame was further than the frame on screen", got.seen, got.err)
	default:
	}
	_ = st.give(t, 120)
	if got := <-at; got.seen.Frame != 120 || !got.seen.Exact {
		t.Fatalf("the place got %+v, %v", got.seen, got.err)
	}
}

// Letting go is a place that rests: it stops the decoder's work for a
// place the hand moved over at once, without waiting for its key frame,
// and asks the frame under the hand without its key frame first. A place
// parked behind a stream for a place the hand had left waited up to
// 950 ms on Tim's Mac, issue #924.
func TestLettingGoStopsTheWorkForAPlacePassed(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	passed := lookFor(s, move(120, 10))
	old := dec.next(t)
	letGo := lookFor(s, rest(300))
	if got := <-passed; !errors.Is(got.err, ErrOvertaken) {
		t.Fatalf("the place passed got %+v, %v", got.seen, got.err)
	}
	old.stopped(t)
	// Let go after a drag, every frame from the key frame before it is
	// shown on the way, with nothing on screen near it.
	st := dec.next(t)
	if st.from != 300 || !st.key {
		t.Fatalf("letting go opened a stream from %d, key first %v", st.from, st.key)
	}
	_ = st.give(t, 300)
	if got := <-letGo; got.seen.Frame != 300 || !got.seen.Exact {
		t.Fatalf("letting go got %+v, %v", got.seen, got.err)
	}
}

// A hand going slowly to the left: the span of key frames it drags into
// is read whole, every frame of it kept, and once its own frame is there
// the span before is read next, so the steps back find their frames kept
// and the hand never waits at the end of the frames read. Read only to
// the hand's frame, each step back into a span was a seek of its own,
// issue #596, and a slow drag to the left stood still every few frames.
// No frame of the span past the hand goes up on the way to it.
func TestASlowDragBackReadsWholeSpansBehindTheHand(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	press := lookFor(s, rest(100))
	st := dec.next(t)
	_ = st.give(t, 99)
	_ = st.give(t, 100)
	<-press
	// The frame kept nearest the hand is sent at once, and the span the
	// hand drags into is read from its key frame.
	if got := <-lookFor(s, move(97, 100)); got.seen.Frame != 99 || got.seen.Exact {
		t.Fatalf("the step back got %+v, %v, want frame 99 kept", got.seen, got.err)
	}
	st.stopped(t)
	run := dec.next(t)
	if run.from != 75 || !run.key {
		t.Fatalf("a slow step back opened a stream from %d, key first %v", run.from, run.key)
	}
	back := lookFor(s, move(97, 99))
	// The frames before the hand are past it, seen from the picture, and
	// none goes up on the way: the first frame sent is the hand's own.
	// Issue #1054.
	for f := 75; f < 97; f++ {
		_ = run.give(t, f)
	}
	if err := run.give(t, 97); !errors.Is(err, errLookDone) {
		t.Fatalf("the stream went on past the hand: %v", err)
	}
	if got := <-back; got.seen.Frame != 97 || !got.seen.Exact {
		t.Fatalf("the step back got %+v, %v", got.seen, got.err)
	}
	behind := dec.next(t)
	if behind.from != 50 || !behind.key {
		t.Fatalf("the span behind the hand was read from %d, key first %v", behind.from, behind.key)
	}
	for f := 96; f >= 75; f-- {
		if got := <-lookFor(s, move(f, f+1)); got.seen.Frame != f || !got.seen.Exact || !got.seen.Kept {
			t.Fatalf("the step back to %d got %+v, %v, want it kept", f, got.seen, got.err)
		}
	}
	dec.none(t)
}

// A stream that fails says why to the look that waits for it.
func TestAFailedStreamSaysWhy(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	at := lookFor(s, rest(48))
	st := dec.next(t)
	broke := errors.New("the picture could not be decoded")
	took := make(chan error, 1)
	st.frames <- heldFrame{end: broke, took: took}
	<-took
	if got := <-at; !errors.Is(got.err, broke) {
		t.Fatalf("the look got %+v, %v", got.seen, got.err)
	}
	dec.none(t)
}

// The frames kept are held to their bytes, the one used longest ago let
// go of first.
func TestTheKeptFramesLetTheOldestGo(t *testing.T) {
	k := newKeptFrames(3*8, nil)
	key := func(f int) keptKey { return keptKey{grid: lookGrid, w: 2, h: 1, frame: f} }
	for f := range 3 {
		k.put(key(f), 0, make([]byte, 8))
	}
	if _, ok := k.get(key(0)); !ok {
		t.Fatal("frame 0 was let go of")
	}
	k.put(key(3), 0, make([]byte, 8))
	if _, ok := k.get(key(1)); ok {
		t.Error("frame 1, used longest ago, is still kept")
	}
	for _, f := range []int{0, 2, 3} {
		if _, ok := k.get(key(f)); !ok {
			t.Errorf("frame %d was let go of", f)
		}
	}
}

// keepOnly has the schedule keep no more than so many frames of 4 by 2,
// so a test sees frames let go of without filling lookKeptBytes.
func keepOnly(s *Schedule, frames int) {
	s.mu.Lock()
	s.kept.most = frames * 4 * 2 * 4
	s.mu.Unlock()
}

// A frame sent to the window goes back to the decoder only once it is
// written: read into while the window copies it, the video preview would
// show half of one frame and half of another. A frame nobody was sent
// goes back as soon as the schedule lets go of it.
func TestAFrameSentGoesBackToTheDecoderOnlyOnceWritten(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	keepOnly(s, 1)
	click := lookFor(s, rest(48))
	st := dec.next(t)
	_ = st.give(t, 47)
	_ = st.give(t, 48)
	sent := <-click
	if sent.err != nil || sent.seen.Frame != 48 {
		t.Fatalf("the click got %+v, %v", sent.seen, sent.err)
	}
	if dec.mu.Lock(); len(dec.free) != 1 {
		t.Fatalf("%d buffers went back once frame 47 was let go of, want 1", len(dec.free))
	}
	dec.mu.Unlock()
	// Another place: frame 48 is let go of while the window still writes
	// it.
	far := lookFor(s, rest(300))
	st = dec.next(t)
	_ = st.give(t, 299)
	_ = st.give(t, 300)
	if got := <-far; got.err != nil || got.seen.Frame != 300 {
		t.Fatalf("the second click got %+v, %v", got.seen, got.err)
	}
	if dec.given(sent.seen.Picture) || !bytes.Equal(sent.seen.Picture, bytes.Repeat([]byte{48}, len(sent.seen.Picture))) {
		t.Fatalf("frame 48 went back to the decoder while the window was writing it, and reads %v", sent.seen.Picture)
	}
	s.Give(sent.seen.Picture)
	if !dec.given(sent.seen.Picture) {
		t.Fatal("frame 48 did not go back to the decoder once written")
	}
}

// aroundAPlace is a click on frame 48 and the frames around it the
// window was handed and wrote, all kept, the click's from 47 and Near's
// from 33 to 52.
func aroundAPlace(t *testing.T, dec *heldDecoder, s *Schedule) {
	t.Helper()
	click := lookFor(s, rest(48))
	st := dec.next(t)
	_ = st.give(t, 47)
	_ = st.give(t, 48)
	got := <-click
	s.Give(got.seen.Picture)
	near := make(chan []Seen, 1)
	go func() { near <- s.Near(context.Background(), rest(48)) }()
	st = dec.next(t)
	for f := 49; f <= 48+lookAhead; f++ {
		_ = st.give(t, f)
	}
	behind := dec.next(t)
	for f := behind.from; f <= 46; f++ {
		_ = behind.give(t, f)
	}
	for _, n := range <-near {
		s.Give(n.Picture)
	}
}

// letAllGo clicks far from frame 48 with room for one frame, so the
// schedule lets go of every frame it kept around it.
func letAllGo(t *testing.T, dec *heldDecoder, s *Schedule) {
	t.Helper()
	keepOnly(s, 1)
	far := lookFor(s, rest(300))
	st := dec.next(t)
	_ = st.give(t, 299)
	_ = st.give(t, 300)
	if got := <-far; got.err != nil || got.seen.Frame != 300 {
		t.Fatalf("the far click got %+v, %v", got.seen, got.err)
	}
}

// writtenBack says every frame sent goes back to the decoder only once
// the window gives it back, still reading as the frame it is until then.
func writtenBack(t *testing.T, dec *heldDecoder, s *Schedule, sent []Seen) {
	t.Helper()
	for _, f := range sent {
		if dec.given(f.Picture) || !bytes.Equal(f.Picture, bytes.Repeat([]byte{byte(f.Frame)}, len(f.Picture))) {
			t.Fatalf("frame %d went back to the decoder while the window was writing it, and reads %v", f.Frame, f.Picture)
		}
	}
	for _, f := range sent {
		s.Give(f.Picture)
		if !dec.given(f.Picture) {
			t.Fatalf("frame %d did not go back to the decoder once written", f.Frame)
		}
	}
}

// The frames Near hands over, and the frames read ahead, go back to the
// decoder only once written, as a look's do. Issue #969.
func TestFramesNearAndAheadGoBackToTheDecoderOnlyOnceWritten(t *testing.T) {
	t.Run("near", func(t *testing.T) {
		dec := newHeldDecoder(t)
		s := scheduleOf(t, dec)
		defer s.Close()
		click := lookFor(s, rest(48))
		st := dec.next(t)
		_ = st.give(t, 47)
		_ = st.give(t, 48)
		got := <-click
		s.Give(got.seen.Picture)
		near := make(chan []Seen, 1)
		go func() { near <- s.Near(context.Background(), rest(48)) }()
		st = dec.next(t)
		for f := 49; f <= 48+lookAhead; f++ {
			_ = st.give(t, f)
		}
		behind := dec.next(t)
		for f := behind.from; f <= 46; f++ {
			_ = behind.give(t, f)
		}
		sent := <-near
		if len(sent) == 0 {
			t.Fatal("Near handed over no frames")
		}
		letAllGo(t, dec, s)
		writtenBack(t, dec, s, sent)
	})
	t.Run("ahead", func(t *testing.T) {
		dec := newHeldDecoder(t)
		s := scheduleOf(t, dec)
		defer s.Close()
		aroundAPlace(t, dec, s)
		// The word beside frame 46 is all kept, 45 to 50, and handed over
		// at once to another window, which holds none of it.
		a := aheadOf([]int{46}, nil)
		a.Sent = Sent{Window: "another", N: 1}
		got, err := s.Ahead(context.Background(), a)
		if err != nil || len(got) != 6 {
			t.Fatalf("the read ahead gave %d frames, %v, want the 6 of the word", len(got), err)
		}
		letAllGo(t, dec, s)
		writtenBack(t, dec, s, got)
	})
}

// The frames an Ahead took that nobody is sent are lent to nobody, so
// they go back to the decoder once the schedule lets go of them, with no
// window to give them back: an Ahead held and then overtaken by a newer
// one, and an Ahead whose request ended while it read. Issue #969.
func TestFramesAnAheadTookGoBackWhenNobodyIsSentThem(t *testing.T) {
	kept := func(s *Schedule, frames ...int) [][]byte {
		s.mu.Lock()
		defer s.mu.Unlock()
		var out [][]byte
		for _, f := range frames {
			if k, ok := s.kept.peek(keptKey{grid: lookGrid, w: 4, h: 2, frame: f}); ok {
				out = append(out, k.picture)
			}
		}
		return out
	}
	// Lent to nobody: the schedule gives it back as soon as it lets go
	// of it, see TestAFrameSentGoesBackToTheDecoderOnlyOnceWritten.
	lentToNobody := func(t *testing.T, s *Schedule, pictures [][]byte) {
		t.Helper()
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, p := range pictures {
			if n := s.kept.readers[&p[0]]; n != 0 {
				t.Fatalf("frame %d is still lent to %d windows that were never sent it", p[0], n)
			}
		}
	}
	t.Run("held and overtaken", func(t *testing.T) {
		dec := newHeldDecoder(t)
		s := scheduleOf(t, dec)
		defer s.Close()
		aroundAPlace(t, dec, s)
		taken := kept(s, 45, 46, 47, 48, 49, 50)
		held := aheadOf([]int{46}, nil)
		held.Held = true
		if got, err := s.Ahead(context.Background(), held); got != nil || err != nil {
			t.Fatalf("a held read ahead gave %v, %v", got, err)
		}
		if got, err := s.Ahead(context.Background(), aheadOf(nil, nil)); len(got) != 0 || err != nil {
			t.Fatalf("an empty read ahead gave %v, %v", got, err)
		}
		lentToNobody(t, s, taken)
	})
	t.Run("ended by its request", func(t *testing.T) {
		dec := newHeldDecoder(t)
		s := scheduleOf(t, dec)
		defer s.Close()
		aroundAPlace(t, dec, s)
		// The word beside 50 is kept up to 52, and 53 and 54 are read.
		taken := kept(s, 49, 50, 51, 52)
		ctx, cancel := context.WithCancel(context.Background())
		ended := make(chan error, 1)
		go func() {
			_, err := s.Ahead(ctx, aheadOf([]int{50}, nil))
			ended <- err
		}()
		reading := dec.next(t)
		cancel()
		if err := <-ended; !errors.Is(err, context.Canceled) {
			t.Fatalf("the read ahead ended with %v", err)
		}
		<-reading.ended
		lentToNobody(t, s, taken)
	})
}

// Over a drag, the decoder reads its frames into the buffers of the frames
// the schedule let go of, and makes no new memory for every frame: a frame
// of the video preview of a Mac is several megabytes, at 30 frames a
// second while the hand moves. Issue #969.
func TestADragReadsIntoTheFramesLetGoOf(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	keepOnly(s, 4)
	for f := 20; f < 480; f += 20 {
		click := lookFor(s, rest(f))
		st := dec.next(t)
		_ = st.give(t, f-1)
		_ = st.give(t, f)
		got := <-click
		if got.err != nil || got.seen.Frame != f {
			t.Fatalf("the click on %d got %+v, %v", f, got.seen, got.err)
		}
		s.Give(got.seen.Picture)
	}
	// The four frames kept and the one on its way to them.
	dec.mu.Lock()
	defer dec.mu.Unlock()
	if dec.made > 5 {
		t.Fatalf("the decoder made %d buffers for 46 frames, want no more than 5", dec.made)
	}
}

// A video whose workspace went to sleep keeps its decoder a while, and
// none of the frames it kept: three videos each kept up to lookKeptBytes.
func TestASleepingVideoKeepsNoFrames(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	click := lookFor(s, rest(48))
	st := dec.next(t)
	_ = st.give(t, 47)
	_ = st.give(t, 48)
	<-click
	s.LetFramesGo()
	s.mu.Lock()
	kept := s.kept.bytes
	s.mu.Unlock()
	if kept != 0 {
		t.Fatalf("the schedule still keeps %d bytes of frames", kept)
	}
}

type readAhead struct {
	frames []int
	err    error
}

// aheadFor asks the schedule to read a ahead, answered on the channel
// with the frames handed over.
func aheadFor(s *Schedule, a Ahead) chan readAhead {
	out := make(chan readAhead, 1)
	go func() {
		seen, err := s.Ahead(context.Background(), a)
		got := readAhead{err: err}
		for _, f := range seen {
			got.frames = append(got.frames, f.Frame)
		}
		out <- got
	}()
	return out
}

func aheadOf(frames, cards []int) Ahead {
	return Ahead{Grid: lookGrid, W: 4, H: 2, Frames: frames, Cards: cards}
}

// The frames read ahead wait until the decoder has nothing to do for the
// hand, and a step or a card clicked then finds its frame kept, nothing
// decoded for it. The word beside first, then the frames before the
// hand, then the cards. Issue #383.
func TestTheFramesAheadAreReadOnceTheHandRestsAndFoundKept(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	click := lookFor(s, rest(10))
	st := dec.next(t)
	read := aheadFor(s, aheadOf([]int{50}, []int{200}))
	until(s, func() bool { return s.ahead != nil })
	dec.none(t)
	_ = st.give(t, 9)
	_ = st.give(t, 10)
	if got := <-click; got.seen.Frame != 10 || got.seen.Kept {
		t.Fatalf("the click got %+v, %v", got.seen, got.err)
	}
	onScreen(s, rest(10))
	st = dec.next(t)
	for f := 11; f <= 10+lookAhead; f++ {
		_ = st.give(t, f)
	}
	// The word's frame comes with the frame before it, where the arrow to
	// the left steps, and the frames after it, where the arrow to the
	// right does. It comes before the frames before the click, which cost
	// the frames from the key frame before them, and a word key pressed
	// next waits for it.
	// No key frame first: nobody waits to be shown one.
	word := dec.next(t)
	if word.from != 49 || word.key {
		t.Fatalf("the word beside was read from %d, key first %v", word.from, word.key)
	}
	for f := 49; f < 50+lookAhead; f++ {
		if err := word.give(t, f); err != nil {
			t.Fatalf("the reading stopped at %d: %v", f, err)
		}
	}
	if err := word.give(t, 50+lookAhead); !errors.Is(err, errLookDone) {
		t.Fatalf("the reading went on past the word's frames: %v", err)
	}
	// Then the frames before the click, before the cards.
	behind := dec.next(t)
	if behind.from != 0 || !behind.key {
		t.Fatalf("the frames before the click were read from %d, key first %v", behind.from, behind.key)
	}
	for f := 0; f < 8; f++ {
		_ = behind.give(t, f)
	}
	if err := behind.give(t, 8); !errors.Is(err, errLookDone) {
		t.Fatalf("the reading of the frames before went on: %v", err)
	}
	card := dec.next(t)
	if card.from != 200 {
		t.Fatalf("the card's frame was read from %d", card.from)
	}
	_ = card.give(t, 200)
	got := <-read
	if got.err != nil {
		t.Fatalf("the reading ahead ended with %v", got.err)
	}
	if want := []int{49, 50, 51, 52, 53, 54, 200}; !slices.Equal(got.frames, want) {
		t.Fatalf("the window was handed frames %v, want %v", got.frames, want)
	}
	for _, f := range []int{50, 200} {
		if got := <-lookFor(s, rest(f)); !got.seen.Exact || !got.seen.Kept {
			t.Errorf("a step to frame %d got %+v, %v, want it kept", f, got.seen, got.err)
		}
	}
}

// A look of the hand stops the reading ahead between two frames, and the
// frame it was reading is read once the hand rests again, before the
// frames before the hand: a word key pressed next wants it, and a frame
// before the hand costs the frames from the key frame before.
func TestTheHandStopsTheReadingAhead(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	read := aheadFor(s, aheadOf([]int{50}, nil))
	word := dec.next(t)
	_ = word.give(t, 40)
	click := lookFor(s, rest(300))
	word.stopped(t)
	st := dec.next(t)
	if st.from != 299 {
		t.Fatalf("the click opened a stream from %d", st.from)
	}
	_ = st.give(t, 299)
	_ = st.give(t, 300)
	if got := <-click; got.seen.Frame != 300 {
		t.Fatalf("the click got %+v, %v", got.seen, got.err)
	}
	onScreen(s, rest(300))
	st = dec.next(t)
	for f := 301; f <= 300+lookAhead; f++ {
		_ = st.give(t, f)
	}
	again := dec.next(t)
	if again.from != 49 {
		t.Fatalf("the reading ahead went on from %d, not the word's frames", again.from)
	}
	for f := 49; f <= 50+lookAhead; f++ {
		_ = again.give(t, f)
	}
	behind := dec.next(t)
	if behind.from > 300-lookBack {
		t.Fatalf("the frames before the click were read from %d", behind.from)
	}
	for f := behind.from; f < 298; f++ {
		_ = behind.give(t, f)
	}
	if err := behind.give(t, 298); !errors.Is(err, errLookDone) {
		t.Fatalf("the reading of the frames before went on: %v", err)
	}
	if got := <-read; got.err != nil {
		t.Fatalf("the reading ahead ended with %v", got.err)
	}
}

// The word after a hand at rest is read by the hand's own run reading
// on, where that is sooner than a seek. A stream of its own decoded every
// frame up to it again from the key frame before: a step a word on came
// 18 % later than on main.
func TestTheNextWordIsReadOnByTheHandsOwnRun(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	click := lookFor(s, rest(10))
	st := dec.next(t)
	read := aheadFor(s, aheadOf([]int{18}, nil))
	until(s, func() bool { return s.ahead != nil })
	_ = st.give(t, 9)
	_ = st.give(t, 10)
	if got := <-click; got.seen.Frame != 10 {
		t.Fatalf("the click got %+v, %v", got.seen, got.err)
	}
	onScreen(s, rest(10))
	if st = dec.next(t); st.from != 11 {
		t.Fatalf("once the frame was drawn, a stream was opened from %d, want from the frame after it", st.from)
	}
	for f := 11; f < 18+lookAhead; f++ {
		if err := st.give(t, f); err != nil {
			t.Fatalf("the run stopped at %d: %v", f, err)
		}
	}
	if err := st.give(t, 18+lookAhead); !errors.Is(err, errLookDone) {
		t.Fatalf("the run read on past the word's frames: %v", err)
	}
	// Then the frames before the hand, and the reading ahead is done.
	behind := dec.next(t)
	for f := behind.from; f < 9; f++ {
		_ = behind.give(t, f)
	}
	got := <-read
	if got.err != nil || !slices.Equal(got.frames, []int{17, 18, 19, 20, 21, 22}) {
		t.Fatalf("the reading ahead got %v, %v", got.frames, got.err)
	}
}

// While the hand holds the playhead nothing is read ahead: a card's seek
// stood between the hand and the frame under it, issue #596. Once it lets
// go, the reading starts.
func TestNothingIsReadAheadWhileTheHandHoldsThePlayhead(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	held := aheadOf(nil, []int{200})
	held.Held = true
	if got := <-aheadFor(s, held); got.err != nil || got.frames != nil {
		t.Fatalf("the Ahead while held got %v, %v", got.frames, got.err)
	}
	dec.none(t)
	read := aheadFor(s, aheadOf(nil, []int{200}))
	card := dec.next(t)
	if card.from != 200 {
		t.Fatalf("the card's frame was read from %d", card.from)
	}
	_ = card.give(t, 200)
	if got := <-read; got.err != nil {
		t.Fatalf("the reading ahead ended with %v", got.err)
	}
}

// The window holds the frames around the place the hand rests on, the
// ones it does not have yet, once the run for the place has read them:
// a step with the arrow keys then shows its frame with no request.
func TestTheFramesAroundAPlaceGoToTheWindow(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	click := lookFor(s, rest(48))
	st := dec.next(t)
	_ = st.give(t, 47)
	_ = st.give(t, 48)
	<-click
	if !s.HasNear(rest(48)) {
		t.Fatal("the look says no frames are near the place the hand rests on")
	}
	// Nothing more is read until the window has drawn the frame and asks.
	dec.none(t)
	near := make(chan []Seen, 1)
	go func() { near <- s.Near(context.Background(), rest(48)) }()
	// The frames after it, read on from where the stream that made it
	// ended.
	st = dec.next(t)
	for f := 49; f <= 48+lookAhead; f++ {
		_ = st.give(t, f)
	}
	// The frames before it, from the key frame before the furthest.
	behind := dec.next(t)
	for f := behind.from; f <= 46; f++ {
		_ = behind.give(t, f)
	}
	var got []int
	for _, n := range <-near {
		got = append(got, n.Frame)
	}
	if want := []int{33, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 46, 47, 49, 50, 51, 52}; !slices.Equal(got, want) {
		t.Fatalf("the window was handed frames %v, want %v", got, want)
	}
}

// The frames the window keeps are the ones the schedule names, see
// windowFrames: those are not read again for it, and a frame the window
// let go of is. Before, the window let go of frames by a rule of its own,
// and the schedule went on counting the ones it named with its last look,
// so a step there found its frame missing.
func TestTheFramesTheWindowKeepsAreNotReadAgain(t *testing.T) {
	for _, c := range []struct {
		name string
		// room is how many frames the window keeps, and last the last
		// frame read before the hand.
		room, last int
	}{
		{"all kept", 9, 105},
		{"the oldest let go of", 5, 109},
	} {
		t.Run(c.name, func(t *testing.T) {
			dec := newHeldDecoder(t)
			s := scheduleOf(t, dec)
			defer s.Close()
			s.mu.Lock()
			s.window.most = c.room * 4 * 2 * 4
			for f := 106; f <= 114; f++ {
				s.window.sent("", lookGrid, 4, 2, f)
			}
			s.mu.Unlock()
			h := rest(110)
			h.Shown, h.Has = 110, true
			if got := <-lookFor(s, h); !errors.Is(got.err, ErrShown) {
				t.Fatalf("the tell got %+v, %v", got.seen, got.err)
			}
			behind := dec.next(t)
			if behind.from != 75 || !behind.key {
				t.Fatalf("the frames before the hand were read from %d, key first %v", behind.from, behind.key)
			}
			for f := 75; f < c.last; f++ {
				if err := behind.give(t, f); err != nil {
					t.Fatalf("the reading stopped at %d, want it to read up to %d: %v", f, c.last, err)
				}
			}
			if err := behind.give(t, c.last); !errors.Is(err, errLookDone) {
				t.Fatalf("the reading went on past %d into the frames the window holds: %v", c.last, err)
			}
			until(s, func() bool { return s.run == nil })
			dec.none(t)
		})
	}
}

// A newer Ahead takes the place of the one before, an empty one too, as a
// play starts: what was being read is stopped, so the play's frames do
// not wait behind it.
func TestANewerAheadStopsTheOneBefore(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	read := aheadFor(s, aheadOf([]int{50, 60}, nil))
	word := dec.next(t)
	if got := <-aheadFor(s, aheadOf(nil, nil)); got.err != nil {
		t.Fatalf("an empty Ahead ended with %v", got.err)
	}
	if got := <-read; !errors.Is(got.err, ErrOvertaken) {
		t.Fatalf("the Ahead before got %v", got.err)
	}
	word.stopped(t)
	dec.none(t)
}

// An Ahead the window sent before the newest one, which reached the Go
// side after it, is answered as overtaken and stops nothing: the newest
// one reads on. The window paused a play and sent the frames of the
// playhead it stopped on a millisecond after an older ask, which came
// last and took its place, so a step to the next word waited for its
// frame.
func TestAnAheadSentBeforeTheNewestTakesNothingsPlace(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	newest := aheadOf([]int{50}, nil)
	newest.Sent = Sent{Window: "a", N: 2}
	read := aheadFor(s, newest)
	word := dec.next(t)
	older := aheadOf([]int{300}, nil)
	older.Sent = Sent{Window: "a", N: 1}
	if got := <-aheadFor(s, older); !errors.Is(got.err, ErrOvertaken) || got.frames != nil {
		t.Fatalf("the Ahead sent before the newest got %v, %v, want it overtaken", got.frames, got.err)
	}
	for f := 49; f <= 50+lookAhead; f++ {
		if err := word.give(t, f); f < 50+lookAhead && err != nil {
			t.Fatalf("the newest Ahead stopped at %d: %v", f, err)
		}
	}
	if got := <-read; got.err != nil || len(got.frames) != 6 {
		t.Fatalf("the newest Ahead got %v, %v", got.frames, got.err)
	}
	// Another window's ask is the newest when it comes.
	other := aheadOf([]int{300}, nil)
	other.Sent = Sent{Window: "b", N: 1}
	read = aheadFor(s, other)
	st := dec.next(t)
	if st.from != 299 {
		t.Fatalf("another window's Ahead was read from %d", st.from)
	}
	for f := 299; f <= 300+lookAhead; f++ {
		_ = st.give(t, f)
	}
	if got := <-read; got.err != nil {
		t.Fatalf("another window's Ahead got %v", got.err)
	}
}

// A look the window sent before the newest one, which reached the Go side
// after it, is answered as overtaken and leaves the newest place waiting:
// the decoder goes on to where the hand is, not to where it was.
func TestALookSentBeforeTheNewestTakesNothingsPlace(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	newest := rest(200)
	newest.Sent = Sent{Window: "a", N: 2}
	place := lookFor(s, newest)
	st := dec.next(t)
	older := rest(48)
	older.Sent = Sent{Window: "a", N: 1}
	if got := <-lookFor(s, older); !errors.Is(got.err, ErrOvertaken) {
		t.Fatalf("the look sent before the newest got %+v, %v, want it overtaken", got.seen, got.err)
	}
	_ = st.give(t, 199)
	_ = st.give(t, 200)
	if got := <-place; got.err != nil || got.seen.Frame != 200 {
		t.Fatalf("the newest look got %+v, %v", got.seen, got.err)
	}
}

// What the window holds is neither read nor handed over again, and what
// the schedule kept already is handed over with no decoding.
func TestTheWindowIsHandedOnlyWhatItLacks(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	click := lookFor(s, rest(50))
	st := dec.next(t)
	_ = st.give(t, 49)
	_ = st.give(t, 50)
	<-click
	near := onScreen(s, rest(50))
	st = dec.next(t)
	for f := 51; f <= 50+lookAhead; f++ {
		_ = st.give(t, f)
	}
	behind := dec.next(t)
	for f := behind.from; f < 48; f++ {
		_ = behind.give(t, f)
	}
	if err := behind.give(t, 48); !errors.Is(err, errLookDone) {
		t.Fatalf("the reading of the frames before went on: %v", err)
	}
	<-near
	// The window keeps 51 of the word's frames, and the card's frame of
	// 300. The others were sent in answers it never got.
	s.Lost([]Seen{{Frame: 49}, {Frame: 50}, {Frame: 52}, {Frame: 53}, {Frame: 54}})
	a := aheadOf([]int{50}, []int{200, 300})
	a.Has = []int{300}
	read := aheadFor(s, a)
	card := dec.next(t)
	if card.from != 200 {
		t.Fatalf("the reading ahead started from %d, not the card the window lacks", card.from)
	}
	_ = card.give(t, 200)
	got := <-read
	if got.err != nil {
		t.Fatalf("the reading ahead ended with %v", got.err)
	}
	if want := []int{49, 50, 52, 53, 54, 200}; !slices.Equal(got.frames, want) {
		t.Fatalf("the window was handed frames %v, want %v", got.frames, want)
	}
	dec.none(t)
}

// The frame under the hand and the first frame of the play cued there are
// asked for at once: the second does not take the first one's place, and
// both get the frame. One of them came back empty, and the picture stood
// on the frame after the playhead for good.
func TestTheSamePlaceAskedTwiceAnswersBoth(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	still := lookFor(s, rest(48))
	st := dec.next(t)
	waits(s, rest(48))
	cue := lookFor(s, rest(48))
	until(s, func() bool { return len(s.looking.waiting) == 2 })
	_ = st.give(t, 47)
	_ = st.give(t, 48)
	for _, got := range []looked{<-still, <-cue} {
		if got.err != nil || got.seen.Frame != 48 || !got.seen.Exact {
			t.Fatalf("a look at the place got %+v, %v", got.seen, got.err)
		}
	}
	dec.none(t)
}

// What the schedule wants the decoder to do next, for each kind of hand,
// see want: the frame under the hand first, then the frames on the side
// it drags to, then a few on either side.
func TestTheScheduleWantsTheFramesTheHandNeedsFirst(t *testing.T) {
	cases := []struct {
		name string
		hand Hand
		// back and step are how the hand moved last.
		back bool
		step int
		kept []int
		want work
		none bool
	}{
		{name: "a click reads from the frame before it, for the arrow to the left, and stops at its own",
			hand: rest(110), want: work{kind: runHand, from: 109, to: 110}},
		{name: "a far click reads its own frame first, and only it",
			hand: Hand{Grid: lookGrid, Frame: 110, W: 4, H: 2, Shown: 400}, want: work{kind: runHand, from: 110, to: 110}},
		{name: "a drag to the right reads every frame nearer than the picture",
			hand: move(110, 104), step: 3, want: work{kind: runHand, from: 105, to: 110 + 2*lookAhead, key: true}},
		{name: "a drag to the right from the span before reads from the key frame",
			hand: move(110, 90), step: 3, want: work{kind: runHand, from: 100, to: 110 + 2*lookAhead, key: true}},
		{name: "a drag to the right skips what is kept",
			hand: move(110, 104), step: 3, kept: []int{105, 106}, want: work{kind: runHand, from: 107, to: 110 + 2*lookAhead, key: true}},
		{name: "a slow drag to the left reads its span whole",
			hand: move(110, 112), back: true, step: 2, want: work{kind: runHand, from: 100, to: 110, key: true}},
		{name: "a fast drag to the left opens at the key frame between the hand and the picture",
			hand: move(110, 140), back: true, step: 30, want: work{kind: runHand, from: 125, to: 125, key: true}},
		{name: "a drag to the right with its frame reads ahead of it",
			hand: move(110, 109), step: 1, kept: []int{110}, want: work{kind: runAfter, from: 111, to: 110 + 2*lookAhead}},
		{name: "a drag to the left with its frame reads the span behind it",
			hand: move(110, 111), back: true, step: 1, kept: []int{110}, want: work{kind: runBefore, from: 75, to: 109, key: true}},
		{name: "a drag to the left with its span reads a few after it",
			hand: move(110, 111), back: true, step: 1, kept: span(85, 110), want: work{kind: runAfter, from: 111, to: 110 + lookAhead}},
		{name: "a fast drag with its frame reads nothing more",
			hand: move(110, 140), back: true, step: 30, kept: []int{110}, none: true},
		{name: "a hand at rest has the frames after it, then before it",
			hand: rest(110), kept: span(110, 110+lookAhead), want: work{kind: runBefore, from: 75, to: 109, key: true}},
		{name: "a hand at rest with all of it kept wants nothing",
			hand: rest(110), kept: span(110-lookBack, 110+lookAhead), none: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scheduleOf(t, newHeldDecoder(t))
			s.hand, s.handSet, s.back, s.step = c.hand, true, c.back, c.step
			s.early = c.hand.Moving
			for _, f := range c.kept {
				s.kept.put(keptKey{grid: lookGrid, w: 4, h: 2, frame: f}, lookGrid.At(f), make([]byte, 32))
			}
			got, ok := s.want()
			if c.none {
				if ok {
					t.Fatalf("wants %+v, want nothing", got)
				}
				return
			}
			if !ok || got != c.want {
				t.Fatalf("wants %+v, %v, want %+v", got, ok, c.want)
			}
		})
	}
}

// span is the frames from one to another, both in.
func span(from, to int) []int {
	var out []int
	for f := from; f <= to; f++ {
		out = append(out, f)
	}
	return out
}

// Whether the run under way goes on for what the schedule wants next, or
// is stopped for a new stream, see goesOn.
func TestARunGoesOnOnlyWhereThatIsQuickest(t *testing.T) {
	cases := []struct {
		name string
		run  lookRun
		hand int
		job  work
		want bool
	}{
		{name: "a drag on within the span reads on",
			run: lookRun{kind: runHand, from: 100, next: 105, target: 108}, hand: 110,
			job: work{kind: runHand, from: 106, to: 118}, want: true},
		{name: "a drag past a key frame seeks to it",
			run: lookRun{kind: runHand, from: 100, next: 105, target: 108}, hand: 130,
			job: work{kind: runHand, from: 126, to: 138}, want: false},
		{name: "a run that has yet to reach the hand goes on, though the picture fell further behind",
			run: lookRun{kind: runHand, from: 100, next: 105, target: 110}, hand: 110,
			job: work{kind: runHand, from: 102, to: 110}, want: true},
		{name: "a hand gone back before the run starts again",
			run: lookRun{kind: runHand, from: 100, next: 105, target: 110}, hand: 103,
			job: work{kind: runHand, from: 100, to: 103}, want: false},
		{name: "the frames behind go on to the same end",
			run: lookRun{kind: runBefore, from: 75, next: 80, target: 99}, hand: 100,
			job: work{kind: runBefore, from: 80, to: 99}, want: true},
		// The schedule let go of the frames by the hand it kept, for the
		// ones the run read, and each frame of the run a new stream
		// started, reading on.
		{name: "the frames behind a hand that moved on read on to the new end",
			run: lookRun{kind: runBefore, from: 75, next: 80, target: 99}, hand: 101,
			job: work{kind: runBefore, from: 80, to: 100}, want: true},
		{name: "the frames behind that the run passed start again",
			run: lookRun{kind: runBefore, from: 75, next: 80, target: 99}, hand: 100,
			job: work{kind: runBefore, from: 75, to: 99, key: true}, want: false},
		{name: "the frames behind are not read on by a run for the hand",
			run: lookRun{kind: runAfter, from: 60, next: 70, target: 104}, hand: 100,
			job: work{kind: runBefore, from: 75, to: 99}, want: false},
		// A hand going left that reached the frames read behind it: the
		// decoder is on its way to its frame from the same key frame.
		// On the user's drags of 1 December a new stream from that key
		// frame had the picture wait at every key frame.
		{name: "the frames behind read on for a hand that reached them",
			run: lookRun{kind: runBefore, from: 100, next: 105, target: 115}, hand: 110,
			job: work{kind: runHand, from: 100, to: 110, key: true}, want: true},
		{name: "the frames behind give way to a hand past their key frame span",
			run: lookRun{kind: runBefore, from: 100, next: 105, target: 130}, hand: 127,
			job: work{kind: runHand, from: 125, to: 127, key: true}, want: false},
		{name: "reading ahead for the cards gives way to the hand",
			run: lookRun{kind: runAhead, from: 100, next: 105, target: 110}, hand: 106,
			job: work{kind: runHand, from: 106, to: 106}, want: false},
		// The decoder is still on its way from the key frame at 100 to the
		// run's first frame: reading on to 126 would decode every frame up
		// to the key frame at 125, a seek is quicker. Judged by the frame
		// the run will hand next, it read on.
		{name: "a run still on its way to its first frame seeks to a key frame further on",
			run: lookRun{kind: runHand, from: 124, next: 124, at: 100, target: 130}, hand: 130,
			job: work{kind: runHand, from: 126, to: 130}, want: false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scheduleOf(t, newHeldDecoder(t))
			s.hand, s.handSet = move(c.hand, c.hand-1), true
			r := c.run
			r.grid, r.w, r.h = lookGrid, 4, 2
			if r.at == 0 {
				// A run that handed the frames before next has its decoder
				// at next, see got. goesOn judges by where the decoder
				// stands, not by the frame the run hands next, which a run
				// still on its way to its first frame is far from.
				r.at, r.gave = r.next, r.next > r.from
			}
			if got := s.goesOn(&r, c.job); got != c.want {
				t.Fatalf("goes on %v, want %v", got, c.want)
			}
		})
	}
}

// A window that holds the frame under the hand says where the hand is all
// the same: nothing is read for that frame, and the frames around it are.
// One that shows the frame at another size, from before the app was
// sized, waits for it at the new size.
func TestAWindowWithTheFrameStillSaysWhereTheHandIs(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	h := rest(110)
	h.Shown, h.Has = 110, true
	if got := <-lookFor(s, h); !errors.Is(got.err, ErrShown) {
		t.Fatalf("a look at the frame on screen got %+v, %v", got.seen, got.err)
	}
	st := dec.next(t)
	if st.from != 111 || st.key {
		t.Fatalf("a hand on the frame on screen had a stream from %d, key first %v, want the frames after it", st.from, st.key)
	}
	sized := Hand{Grid: lookGrid, Frame: 110, W: 8, H: 4, Shown: 110}
	resized := lookFor(s, sized)
	st.stopped(t)
	again := dec.next(t)
	_ = again.give(t, 109)
	_ = again.give(t, 110)
	if got := <-resized; got.err != nil || got.seen.Frame != 110 || !got.seen.Exact {
		t.Fatalf("the frame on screen at another size got %+v, %v", got.seen, got.err)
	}
}

// A drag is written to the log as one line once the hand lets go, with
// every place it went to, so a drag that lagged on someone's machine is
// told in their report the way it went, with how often the picture went
// past the hand, which the rule of what is shown never lets it.
func TestADragIsLoggedOnceTheHandLetsGo(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	var lines []string
	s.say = func(_ slog.Level, line string) { lines = append(lines, line) }
	// The picture at 8 left of the hand, then at 15 right of it, past
	// the hand where it was and where it is.
	for _, h := range []Hand{move(10, -1), move(11, 8), move(13, 15)} {
		_ = lookFor(s, h)
		waits(s, h)
	}
	until(s, func() bool { return len(lines) == 0 && s.drag != nil && len(s.drag.places) == 3 })
	_ = lookFor(s, rest(13))
	until(s, func() bool { return len(lines) == 1 })
	s.mu.Lock()
	line := lines[0]
	s.mu.Unlock()
	if !strings.Contains(line, "over 3 places") || !strings.Contains(line, "past the hand at 1 looks") || !strings.HasSuffix(line, "places 10,11,13") {
		t.Fatalf("the drag was logged as %q", line)
	}
}

// A press on the range picker far from the picture, and a drag on from
// it, is no pass of the hand: the picture of the place before is up
// while the hand moves on from the frame pressed, which comes after. The
// user's report of 3 December counted it once in a drag to the right.
func TestTheFramePressedIsNoPassOfTheHand(t *testing.T) {
	s := scheduleOf(t, newHeldDecoder(t))
	defer s.Close()
	var lines []string
	s.say = func(_ slog.Level, line string) { lines = append(lines, line) }
	s.mu.Lock()
	for _, h := range []Hand{move(362, 1004), move(376, 361), move(400, 392), move(461, 392)} {
		s.logDrag(h)
	}
	s.logDrag(rest(461))
	s.mu.Unlock()
	if len(lines) != 1 || !strings.Contains(lines[0], "past the hand at 0 looks") {
		t.Fatalf("the drag was logged as %q", lines)
	}
}

// A hand that jumps far is shown no frame kept from the stretch it left,
// though it lies between the picture and the hand: it is a frame of where
// the hand had been, which flashed up for a moment and moved the picture
// only a little of the way. The first frame on the way is the key frame
// before the hand, read from the start.
func TestAFarJumpShowsNoFrameOfTheStretchItLeft(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	s.mu.Lock()
	for f := 10; f <= 40; f++ {
		s.kept.put(keptKey{grid: lookGrid, w: 4, h: 2, frame: f}, lookGrid.At(f), make([]byte, 32))
	}
	s.mu.Unlock()
	at := lookFor(s, move(110, 10))
	st := dec.next(t)
	if st.from != 100 || !st.key {
		t.Fatalf("the jump had a stream from %d, key first %v, want from its key frame at 100", st.from, st.key)
	}
	_ = st.give(t, 100)
	if got := <-at; got.err != nil || got.seen.Frame != 100 || got.seen.Exact {
		t.Fatalf("the jump got %+v, %v, want the key frame before the hand on the way", got.seen, got.err)
	}
}

// Nor a frame read around the place the hand left, by a stream that ends
// as the hand jumps: only the hand's own stream has a frame of its
// stretch put up on the way. A frame read ahead once flashed up on a far
// drag on the clip timeline.
func TestAFarJumpShowsNoFrameReadAroundThePlaceItLeft(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	h := move(400, 48)
	at := lookFor(s, h)
	st := dec.next(t)
	waits(s, h)
	for _, kind := range []runKind{runAfter, runAhead} {
		left := &lookRun{kind: kind, grid: lookGrid, w: 4, h: 2, from: 49, target: 60, next: 49, at: 49, stop: func() {}, done: make(chan struct{})}
		if err := s.got(left, lookGrid.At(52), make([]byte, 32)); !errors.Is(err, errLookDone) {
			t.Fatalf("a stream the schedule no longer runs went on: %v", err)
		}
	}
	_ = st.give(t, 400)
	if got := <-at; got.err != nil || got.seen.Frame != 400 {
		t.Fatalf("the jump got %+v, %v, want the key frame at 400 and nothing read around 48", got.seen, got.err)
	}
}

// A video preview that lets go of the video in the middle of a drag
// leaves no hand behind: the first look of the next is the frame of its
// place, and no frame on the way, as the hand never moved there. An
// episode opened on its clip showed a frame before the clip's first,
// because a trim had dragged the playhead before its workspace slept.
func TestTheNextVideoPreviewFindsNoDragLeftBehind(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	dragged := lookFor(s, move(30, 20))
	st := dec.next(t)
	_ = st.give(t, 30)
	if got := <-dragged; got.err != nil || got.seen.Frame != 30 {
		t.Fatalf("the drag got %+v, %v", got.seen, got.err)
	}
	s.LetFramesGo()
	opened := lookFor(s, rest(19))
	again := dec.next(t)
	if again.key {
		t.Fatalf("the look of a new video preview had a stream from %d with its key frame first, as for a drag", again.from)
	}
	for f := again.from; f < 19; f++ {
		_ = again.give(t, f)
	}
	_ = again.give(t, 19)
	if got := <-opened; got.err != nil || got.seen.Frame != 19 || !got.seen.Exact {
		t.Fatalf("the look of a new video preview got %+v, %v, want its own frame and none on the way", got.seen, got.err)
	}
}

// The span of key frames is learned from where the decoder starts: a
// second until it shows otherwise, longer once it started from a key frame
// for a frame further on, and the gap between two key frames once that
// gap is less than twice the longest seen. A video with a key frame every
// two seconds was read as if it had one every second, and each guess cost
// the frames between the key frame and the one guessed.
func TestTheSpanOfKeyFramesIsLearnedFromTheDecoder(t *testing.T) {
	type seen struct{ key, from int }
	cases := []struct {
		name string
		seen []seen
		span int
	}{
		{"nothing seen", nil, 25},
		{"a key frame a second", []seen{{100, 110}, {200, 224}}, 25},
		{"two seen a span apart", []seen{{100, 120}, {125, 140}}, 25},
		{"two seen far apart", []seen{{100, 110}, {9000, 9010}}, 25},
		{"a frame 40 after its key frame", []seen{{100, 140}}, 41},
		{"two seconds apart", []seen{{100, 140}, {150, 160}}, 50},
		{"ten seconds apart", []seen{{0, 200}, {250, 260}, {750, 900}}, 250},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scheduleOf(t, newHeldDecoder(t))
			defer s.Close()
			s.mu.Lock()
			defer s.mu.Unlock()
			for _, k := range c.seen {
				s.learnKey(lookGrid, k.key, k.from)
			}
			if got := s.span(lookGrid); got != c.span {
				t.Fatalf("the span is %d, want %d", got, c.span)
			}
			for _, k := range c.seen {
				if got := s.keyBefore(lookGrid, k.from); got != k.key {
					t.Fatalf("the key frame before %d is %d, want %d, where the decoder started for it", k.from, got, k.key)
				}
			}
		})
	}
}

// A slow drag is handed the frames read beside the hand, so each step
// finds its frame in the window: without them every step waited for a
// look, 10 ms in the cloud where the window that read its own frames
// took 1 ms. A drag too fast to show the frames on its way is not: the
// frames around each place would be sent and let go of again.
func TestASlowDragIsHandedTheFramesBesideIt(t *testing.T) {
	cases := []struct {
		name string
		from int
		to   int
		near bool
	}{
		{"slowly to the left", 60, 59, true},
		{"slowly to the right", 60, 61, true},
		{"fast to the left", 60, 40, false},
		{"fast to the right", 40, 60, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dec := newHeldDecoder(t)
			s := scheduleOf(t, dec)
			defer s.Close()
			s.mu.Lock()
			for f := 30; f <= 70; f++ {
				s.kept.put(keptKey{grid: lookGrid, w: 4, h: 2, frame: f}, lookGrid.At(f), make([]byte, 32))
			}
			s.mu.Unlock()
			<-lookFor(s, move(c.from, c.from+1))
			h := move(c.to, c.from)
			<-lookFor(s, h)
			if got := s.HasNear(h); got != c.near {
				t.Fatalf("the window is handed the frames near the hand: %v, want %v", got, c.near)
			}
		})
	}
}

// The cards are read ahead the likeliest to be clicked first: the card
// under the pointer, then the cards nearest the chosen one, one after it
// before one as far before it, and never the chosen one, whose frame is
// on screen. The window handed them over in this order, a rule of its
// own, #1070.
func TestTheCardsAreReadTheLikeliestFirst(t *testing.T) {
	t.Parallel()
	cards := []int{100, 200, 300, 400, 500}
	for _, c := range []struct {
		name            string
		chosen, hovered int
		want            []int
	}{
		{"none chosen, from the top", -1, -1, []int{100, 200, 300, 400, 500}},
		{"the third chosen", 2, -1, []int{400, 200, 500, 100}},
		{"the third chosen, the first under the pointer", 2, 0, []int{100, 400, 200, 500}},
		{"the last chosen", 4, -1, []int{400, 300, 200, 100}},
		{"the chosen one under the pointer", 1, 1, []int{300, 100, 400, 500}},
	} {
		if got := CardsInOrder(cards, c.chosen, c.hovered); !slices.Equal(got, c.want) {
			t.Errorf("%s: read %v, want %v", c.name, got, c.want)
		}
	}
}

// A drag that lets go on a frame the window came to hold meanwhile, a
// clip's first frame read ahead, says so with a newer look, and the look
// that waits for that place is answered: nothing reads the frame of a
// place the window holds, and the frames read ahead, which wait while a
// look waits, waited for it for good. Issue #1077.
func TestALookThatWaitsEndsOnceTheWindowHoldsItsFrame(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	h := move(109, 80)
	dragged := lookFor(s, h)
	waits(s, h)
	_ = dec.next(t)
	held := rest(109)
	held.Shown, held.Has = 109, true
	if got := <-lookFor(s, held); !errors.Is(got.err, ErrShown) {
		t.Fatalf("a look at the frame the window holds got %+v, %v", got.seen, got.err)
	}
	s.mu.Lock()
	waiting := s.looking.any()
	s.mu.Unlock()
	if waiting {
		t.Fatal("the look of the drag still waits for a frame the window holds")
	}
	if got := <-dragged; !errors.Is(got.err, ErrOvertaken) {
		t.Fatalf("the look of the drag got %+v, %v, want it overtaken", got.seen, got.err)
	}
}

// A video preview that opens as the one before it lets go of the video
// can ask for its frame before the letting go is heard: the frame still
// comes. The letting go forgot the hand, so nothing read on for the look,
// and it waited for good.
func TestALookIsAnsweredThoughTheVideoPreviewBeforeItLetsGo(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	h := rest(48)
	opened := lookFor(s, h)
	waits(s, h)
	st := dec.next(t)
	s.LetFramesGo()
	if err := st.give(t, 47); err != nil {
		t.Fatalf("the reading for a look that waits ended a frame before it: %v", err)
	}
	_ = st.give(t, 48)
	if got := <-opened; got.err != nil || got.seen.Frame != 48 {
		t.Fatalf("the look got %+v, %v, want its frame", got.seen, got.err)
	}
}
