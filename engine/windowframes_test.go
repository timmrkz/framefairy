package engine

import (
	"errors"
	"slices"
	"testing"
)

// keeps is what the schedule names as the window's frames now.
func keeps(s *Schedule) []int { return s.Keeps().Frames }

// The window keeps what the schedule sent it, within the window's one
// limit in bytes, the frame used longest ago going first, and every
// change is a newer naming, so an answer that comes late names less than
// the newest. A frame the window shows from what it keeps is used again.
func TestTheScheduleNamesTheFramesTheWindowKeeps(t *testing.T) {
	s := scheduleOf(t, newHeldDecoder(t))
	defer s.Close()
	s.mu.Lock()
	s.window.most = 3 * 4 * 2 * 4
	s.window.sent("", lookGrid, 4, 2, 10)
	s.window.sent("", lookGrid, 4, 2, 11)
	s.window.sent("", lookGrid, 4, 2, 12)
	s.mu.Unlock()
	before := s.Keeps().N
	if got := keeps(s); !slices.Equal(got, []int{10, 11, 12}) {
		t.Fatalf("the window keeps %v, want 10 to 12", got)
	}
	h := rest(10)
	h.Shown, h.Has = 10, true
	if got := <-lookFor(s, h); !errors.Is(got.err, ErrShown) {
		t.Fatalf("the tell got %+v, %v", got.seen, got.err)
	}
	s.mu.Lock()
	s.window.sent("", lookGrid, 4, 2, 13)
	s.mu.Unlock()
	if got := keeps(s); !slices.Equal(got, []int{10, 12, 13}) {
		t.Fatalf("the window keeps %v, want 10, 12 and 13: 11 was used longest ago", got)
	}
	if s.Keeps().N <= before {
		t.Fatalf("the naming stayed at %d after a change", before)
	}
	// A frame of another size takes its place's room.
	s.mu.Lock()
	s.window.sent("", lookGrid, 8, 4, 12)
	s.mu.Unlock()
	if got := keeps(s); !slices.Equal(got, []int{12}) {
		t.Fatalf("the window keeps %v, want only 12 at its new size", got)
	}
}

// A frame the window asks for is one it does not keep: the answer that
// carried it never came. A window the schedule does not know by its name
// keeps nothing, and neither does one whose answer was not written.
func TestTheWindowKeepsNothingItDidNotGet(t *testing.T) {
	s := scheduleOf(t, newHeldDecoder(t))
	defer s.Close()
	s.mu.Lock()
	for f := 20; f <= 24; f++ {
		s.window.sent("", lookGrid, 4, 2, f)
	}
	s.mu.Unlock()
	h := rest(22)
	h.Shown = 22
	_ = lookFor(s, h)
	until(s, func() bool { return s.looking.any() })
	if got := keeps(s); !slices.Equal(got, []int{20, 21, 23, 24}) {
		t.Fatalf("the window keeps %v after asking for 22", got)
	}
	s.Lost([]Seen{{Frame: 23}})
	if got := keeps(s); !slices.Equal(got, []int{20, 21, 24}) {
		t.Fatalf("the window keeps %v after the answer with 23 was not written", got)
	}
	other := rest(30)
	other.Sent = Sent{Window: "another", N: 1}
	_ = lookFor(s, other)
	until(s, func() bool { return s.hand.Frame == 30 })
	if got := keeps(s); len(got) != 0 {
		t.Fatalf("another window keeps %v, want nothing", got)
	}
}

// The words' frames an Ahead reads go to the frames the window keeps,
// the cards' frames to the cards, which the window keeps for as long as
// they are there.
func TestTheWordsReadAheadAreKeptAndTheCardsAreNot(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	read := aheadFor(s, aheadOf([]int{50}, []int{200}))
	word := dec.next(t)
	for f := 49; f <= 50+lookAhead; f++ {
		_ = word.give(t, f)
	}
	card := dec.next(t)
	_ = card.give(t, 200)
	if got := <-read; got.err != nil || len(got.frames) != 7 {
		t.Fatalf("the Ahead got %v, %v", got.frames, got.err)
	}
	if got, want := keeps(s), []int{49, 50, 51, 52, 53, 54}; !slices.Equal(got, want) {
		t.Fatalf("the window keeps %v, want %v", got, want)
	}
}

// Every answer names the frames as runs, which is short at any size of
// the video preview.
func TestKeepsAreWrittenAsRuns(t *testing.T) {
	for _, c := range []struct {
		frames []int
		want   string
	}{
		{nil, ""},
		{[]int{7}, "7"},
		{[]int{33, 34, 35, 52, 90, 91}, "33-35,52,90-91"},
	} {
		if got := (Keeps{Frames: c.frames}).Text(); got != c.want {
			t.Errorf("%v is written %q, want %q", c.frames, got, c.want)
		}
	}
}

// A card's frame is read for its card even where the window keeps the
// same frame to draw from again: that one is dressed as the frames are,
// and a click on the card drew its clip's captions after the click.
func TestACardIsReadWhereTheWindowKeepsItsFrame(t *testing.T) {
	dec := newHeldDecoder(t)
	s := scheduleOf(t, dec)
	defer s.Close()
	s.mu.Lock()
	s.window.sent("", lookGrid, 4, 2, 200)
	s.mu.Unlock()
	read := aheadFor(s, aheadOf(nil, []int{200}))
	card := dec.next(t)
	if card.from != 200 {
		t.Fatalf("the card's frame was read from %d", card.from)
	}
	_ = card.give(t, 200)
	if got := <-read; got.err != nil || len(got.frames) != 1 || got.frames[0] != 200 {
		t.Fatalf("the Ahead got %v, %v, want the card's frame", got.frames, got.err)
	}
}

// A request that waited while the video preview opened again, a window
// of another name, hands its frames to a window that is gone: the window
// now holds none of them.
func TestAFrameForAWindowThatWentIsNotNamed(t *testing.T) {
	s := scheduleOf(t, newHeldDecoder(t))
	defer s.Close()
	s.mu.Lock()
	s.window.of("new")
	s.window.sent("old", lookGrid, 4, 2, 10)
	s.window.sent("new", lookGrid, 4, 2, 11)
	s.mu.Unlock()
	if got := keeps(s); !slices.Equal(got, []int{11}) {
		t.Fatalf("the window keeps %v, want only 11", got)
	}
}
