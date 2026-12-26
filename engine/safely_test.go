package engine

import (
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

// errorsOf has the lines the schedule writes to the log as an error
// collected rather than fail the test. Read once what was written them
// has answered.
func errorsOf(s *Schedule) *[]string {
	said := &[]string{}
	s.say = func(level slog.Level, line string) {
		if level == slog.LevelError {
			*said = append(*said, line)
		}
	}
	return said
}

// A panic while the frames of the video preview are read fails the look
// that waits for them, is in the log with where it was, and the next look
// is answered as ever. It ended the whole app, with every search and
// render in it, issue #1100.
func TestAPanicInAStreamFailsItsLookNotTheApp(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dec := newHeldDecoder(t)
		s := scheduleOf(t, dec)
		defer s.Close()
		said := errorsOf(s)
		look := lookFor(s, rest(48))
		dec.next(t).frames <- heldFrame{panics: "no such frame"}
		if got := <-look; got.err == nil || !strings.Contains(got.err.Error(), "no such frame") || strings.Contains(got.err.Error(), "\n") {
			t.Errorf("the look was answered with %v, want one line with the reason", got.err)
		}
		synctest.Wait()
		if len(*said) != 1 || !strings.Contains((*said)[0], "no such frame") || !strings.Contains((*said)[0], "heldDecoder") {
			t.Errorf("the log says %q, want the reason with where it was", *said)
		}
		look = lookFor(s, rest(100))
		st := dec.next(t)
		_ = st.give(t, 99)
		_ = st.give(t, 100)
		if got := <-look; got.err != nil || got.seen.Frame != 100 {
			t.Errorf("the look after it was answered with frame %d, %v", got.seen.Frame, got.err)
		}
	})
}

// A panic while the schedule works out what to read next fails what waits
// for it and leaves the schedule to the next look, its lock let go of.
func TestAPanicInThePlanLeavesTheScheduleToTheNextLook(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dec := newHeldDecoder(t)
		s := scheduleOf(t, dec)
		defer s.Close()
		said := errorsOf(s)
		look := lookFor(s, rest(48))
		st := dec.next(t)
		ahead := aheadFor(s, aheadOf(nil, []int{300}))
		synctest.Wait()
		s.mu.Lock()
		// A grid of no rate, which no video has.
		s.hand.Grid.Den = 0
		s.plan()
		s.mu.Unlock()
		if got := <-look; got.err == nil || !strings.Contains(got.err.Error(), "divide by zero") {
			t.Errorf("the look was answered with %v, want the reason", got.err)
		}
		if got := <-ahead; got.err == nil || !strings.Contains(got.err.Error(), "divide by zero") {
			t.Errorf("the frames ahead were answered with %v, want the reason", got.err)
		}
		st.stopped(t)
		if len(*said) != 1 || !strings.Contains((*said)[0], "divide by zero") {
			t.Errorf("the log says %q, want the reason once", *said)
		}
		look = lookFor(s, rest(100))
		st = dec.next(t)
		_ = st.give(t, 99)
		_ = st.give(t, 100)
		if got := <-look; got.err != nil || got.seen.Frame != 100 {
			t.Errorf("the look after it was answered with frame %d, %v", got.seen.Frame, got.err)
		}
	})
}

// A panic while the frames of a play are read ends the play with the
// reason, and the hand has the decoder again.
func TestAPanicInAPlayEndsThePlayNotTheApp(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dec := newHeldDecoder(t)
		s := scheduleOf(t, dec)
		defer s.Close()
		said := errorsOf(s)
		_, _, ended := playOf(s, []PlayPiece{{1, 1.2}}, 1)
		st := dec.next(t)
		_ = st.give(t, 25)
		st.frames <- heldFrame{panics: "no such frame"}
		if err := <-ended; err == nil || !strings.Contains(err.Error(), "no such frame") {
			t.Errorf("the play ended with %v, want the reason", err)
		}
		if len(*said) != 1 || !strings.Contains((*said)[0], "no such frame") {
			t.Errorf("the log says %q, want the reason once", *said)
		}
		look := lookFor(s, rest(100))
		st = dec.next(t)
		_ = st.give(t, 99)
		_ = st.give(t, 100)
		if got := <-look; got.err != nil || got.seen.Frame != 100 {
			t.Errorf("the look after it was answered with frame %d, %v", got.seen.Frame, got.err)
		}
	})
}

// Work done side by side that panics panics where it is waited for, once
// all of it is done, so the recover of the job it is for has it, and the
// log has where it was.
func TestAPanicInWorkSideBySideReachesWhoWaitsForIt(t *testing.T) {
	t.Parallel()
	var done atomic.Int32
	var line, stack string
	broke := errors.New("a frame nobody can read")
	caught := func() (caught any) {
		defer func() { caught = recover() }()
		together(4, func(l string, s []byte) { line, stack = l, string(s) }, func(i int) {
			if i == 1 {
				panic(broke)
			}
			done.Add(1)
		})
		return nil
	}()
	if caught != broke {
		t.Errorf("the work ended with %v, want the panic itself", caught)
	}
	if done.Load() != 3 {
		t.Errorf("%d of the other three were done", done.Load())
	}
	if line != broke.Error() || !strings.Contains(stack, "TestAPanicInWorkSideBySide") {
		t.Errorf("the log was told %q, at %q", line, stack)
	}
}
