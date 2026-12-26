package main

import (
	"errors"
	"math"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"framefairy/engine"
)

// The start sound plays on the microphone's way once it is open, and the
// stop sound before the microphone is let go of, so both go out on the way
// the microphone holds. The window played the start sound before the
// microphone was open, and through Bluetooth headphones it was lost while
// they changed over.
func TestTheSoundsOfDictationGoOutWhileTheMicrophoneIsOpen(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f, mic, _ := dictating(t)
		if got := mic.done(); !slices.Equal(got, []string{"start sound"}) {
			t.Fatalf("once Listen answered the microphone was asked %q, not for the start sound", got)
		}
		mic.say(tone(1))
		if _, err := f.StopListening(reportField); err != nil {
			t.Fatal(err)
		}
		if got := mic.done(); !slices.Equal(got, []string{"start sound", "stop sound", "stop"}) {
			t.Errorf("the microphone was asked %q, not the start sound, the stop sound and then to stop", got)
		}
	})
}

// A recording dropped as Report a Problem goes still says it stopped.
func TestADroppedRecordingSoundsItsStop(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f, mic, _ := dictating(t)
		f.CancelListening(reportField)
		f.listening.running.Wait()
		if got := mic.done(); !slices.Equal(got, []string{"start sound", "stop sound", "stop"}) {
			t.Errorf("the microphone was asked %q, not the start sound, the stop sound and then to stop", got)
		}
	})
}

// What the microphone picks up while the stop sound plays is not written
// down: it is the stop sound, or the person after they stopped.
func TestNothingRecordedAfterStopIsKept(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f, mic, _ := dictating(t)
		mic.say(tone(1))
		r := f.listening.now
		r.hush()
		before := len(r.recorded())
		mic.say(tone(1))
		if after := len(r.recorded()); after != before {
			t.Errorf("%d samples were kept after the stop, the stop sound among them", after-before)
		}
		f.CancelListening(reportField)
	})
}

// The start sound goes up, E5 then B5, and the stop sound comes down the
// same two, the second note 75 ms after the first, the way macOS
// Dictation sounds.
func TestTheSoundsGoUpAndDown(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name          string
		sound         []float32
		first, second float64
	}{
		{"start", startSound, chimeLow, chimeHigh},
		{"stop", stopSound, chimeHigh, chimeLow},
	} {
		if got := pitch(c.sound, 0.005, 0.07); math.Abs(got-c.first) > 15 {
			t.Errorf("the %s sound starts at %.0f Hz, not %.0f", c.name, got, c.first)
		}
		if got := pitch(c.sound, 0.115, 0.18); math.Abs(got-c.second) > 15 {
			t.Errorf("the %s sound ends at %.0f Hz, not %.0f", c.name, got, c.second)
		}
		if loudest(c.sound, 0.075, 0.09) <= loudest(c.sound, 0.06, 0.075) {
			t.Errorf("the second note of the %s sound does not come in at 75 ms", c.name)
		}
		if loudest(c.sound, 0, chimeNext+chimeNote) > chimeLoud*1.5 {
			t.Errorf("the %s sound is louder than a quiet chime", c.name)
		}
	}
}

// A sound waits for the microphone's first sound that is not silence, so
// through Bluetooth headphones it plays once they have changed over to
// carry the microphone, and its speakers are closed once it has played.
// While they change over the microphone hands over silence, and the
// start sound played 200 ms after the press was lost.
func TestASoundWaitsForTheMicrophonesFirstSound(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := &testSpeakers{}
		c := newChimes(s)
		played := c.chime(startSound)
		c.took(nil)
		c.took(make([]float32, engine.SampleRate/10))
		synctest.Wait()
		if opened, _, _ := s.seen(); opened != 0 {
			t.Fatal("the speakers opened before the microphone picked up a sound that is not silence")
		}
		c.took(startSound)
		if !<-played {
			t.Fatal("the start sound did not play")
		}
		c.halt()
		c.wait()
		opened, closed, out := s.seen()
		if opened != 1 || closed != 1 {
			t.Errorf("the speakers were opened %d times and closed %d, not once each", opened, closed)
		}
		if !slices.Equal(out[:min(len(out), len(startSound))], startSound) {
			t.Error("the speakers did not play the start sound whole")
		}
	})
}

// The stop sound is asked for right after the start sound when a person
// presses Dictate and Stop at once. It plays after the start sound, never
// over it, and the microphone is let go of only after both.
func TestTheStopSoundPlaysAfterTheStartSound(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := &testSpeakers{}
		c := newChimes(s)
		up, down := c.chime(startSound), c.chime(stopSound)
		c.took(startSound)
		c.halt()
		c.wait()
		if !<-up || !<-down {
			t.Fatal("the start or the stop sound did not play")
		}
		opened, closed, out := s.seen()
		if opened != 2 || closed != 2 {
			t.Errorf("the speakers were opened %d times and closed %d, not twice each", opened, closed)
		}
		if !slices.Equal(out[:len(startSound)], startSound) {
			t.Fatal("the start sound did not play first and whole")
		}
		if !slices.ContainsFunc(blocksFrom(out, len(startSound)), func(at int) bool {
			return at+len(stopSound) <= len(out) && slices.Equal(out[at:at+len(stopSound)], stopSound)
		}) {
			t.Error("the stop sound did not play whole after the start sound")
		}
	})
}

// A microphone stopped before it picked up any sound plays nothing, and
// nothing asked for once it was stopped.
func TestNoSoundWithoutTheMicrophone(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := &testSpeakers{}
		c := newChimes(s)
		up := c.chime(startSound)
		c.halt()
		down := c.chime(stopSound)
		c.wait()
		if <-up || <-down {
			t.Error("a sound played though the microphone never picked up a sound")
		}
		if opened, _, _ := s.seen(); opened != 0 {
			t.Errorf("the speakers were opened %d times", opened)
		}
	})
}

// A sound asked for once the microphone was stopped is not played, even
// when the microphone had picked up sound.
func TestNoSoundAfterTheMicrophoneStopped(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := &testSpeakers{}
		c := newChimes(s)
		c.took(startSound)
		c.halt()
		if <-c.chime(stopSound) {
			t.Error("a sound asked for after the stop played")
		}
		c.wait()
		if opened, _, _ := s.seen(); opened != 0 {
			t.Errorf("the speakers were opened %d times", opened)
		}
	})
}

// Speakers that go while a sound plays, or that cannot start, say the
// sound did not play, and the microphone is let go of all the same.
func TestSpeakersThatGoLetTheMicrophoneGo(t *testing.T) {
	t.Parallel()
	for _, s := range []*testSpeakers{{gone: true}, {broken: true}} {
		synctest.Test(t, func(t *testing.T) {
			c := newChimes(s)
			played := c.chime(startSound)
			c.took(startSound)
			c.halt()
			c.wait()
			if <-played {
				t.Error("the sound says it played on speakers that went")
			}
			if opened, closed, _ := s.seen(); opened != closed {
				t.Errorf("the speakers were opened %d times and closed %d", opened, closed)
			}
		})
	}
}

// Sounds asked for from several goroutines while the microphone picks up
// its first sound and is stopped each say once whether they played, each
// one that played played whole and alone, and every speaker opened is
// closed.
func TestSoundsAskedForAllAtOnce(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := &testSpeakers{}
		c := newChimes(s)
		const n, long = 8, 1000
		answers := make([]bool, n)
		var asking sync.WaitGroup
		for i := range n {
			asking.Go(func() {
				sound := make([]float32, long)
				for k := range sound {
					sound[k] = float32(i + 1)
				}
				answers[i] = <-c.chime(sound)
			})
		}
		asking.Go(func() { c.took(startSound) })
		asking.Go(func() {
			synctest.Wait()
			c.halt()
		})
		asking.Wait()
		c.wait()
		opened, closed, out := s.seen()
		if opened != closed {
			t.Errorf("the speakers were opened %d times and closed %d", opened, closed)
		}
		var runs []float32
		for at := 0; at < len(out); {
			if out[at] == 0 {
				at++
				continue
			}
			v, from := out[at], at
			for at < len(out) && out[at] == v {
				at++
			}
			if at-from != long {
				t.Errorf("sound %v played %d samples, not %d whole", v, at-from, long)
			}
			runs = append(runs, v)
		}
		said := 0
		for _, a := range answers {
			if a {
				said++
			}
		}
		if said != len(runs) || said != opened {
			t.Errorf("%d sounds said they played, %d played and the speakers opened %d times", said, len(runs), opened)
		}
		slices.Sort(runs)
		if len(slices.Compact(runs)) != len(runs) {
			t.Error("a sound played twice")
		}
	})
}

// testSpeakers stand in for the system's speakers. Each opened plays a
// block of 10 ms every 10 ms of the bubble's clock, and what they played
// is kept in order. Speakers that are gone play nothing, and broken ones
// do not open.
type testSpeakers struct {
	mu             sync.Mutex
	opened, closed int
	played         []float32
	gone, broken   bool
}

func (s *testSpeakers) open(fill func([]float32)) (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.broken {
		return nil, errors.New("no speakers")
	}
	s.opened++
	shut, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		block := make([]float32, testBlock)
		for {
			select {
			case <-shut:
				return
			default:
			}
			if !s.gone {
				fill(block)
				s.mu.Lock()
				s.played = append(s.played, block...)
				s.mu.Unlock()
			}
			time.Sleep(10 * time.Millisecond) //nolint:forbidigo // synctest bubble
		}
	}()
	return func() {
		close(shut)
		<-ended
		s.mu.Lock()
		s.closed++
		s.mu.Unlock()
	}, nil
}

// seen is how often the speakers were opened and closed, and what they
// played.
func (s *testSpeakers) seen() (opened, closed int, played []float32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.opened, s.closed, slices.Clone(s.played)
}

// testBlock is a block of the test's speakers, 10 ms.
const testBlock = engine.SampleRate / 100

// blocksFrom is where every block of out starts from sample from on.
func blocksFrom(out []float32, from int) []int {
	var at []int
	for b := from / testBlock * testBlock; b < len(out); b += testBlock {
		at = append(at, b)
	}
	return at
}

// pitch is how often sound crosses zero going up between from and to
// seconds, in Hz.
func pitch(sound []float32, from, to float64) float64 {
	a, b := int(from*engine.SampleRate), int(to*engine.SampleRate)
	ups := 0
	for i := a + 1; i < b; i++ {
		if sound[i-1] < 0 && sound[i] >= 0 {
			ups++
		}
	}
	return float64(ups) / (to - from)
}

// loudest is the largest sample between from and to seconds.
func loudest(sound []float32, from, to float64) float64 {
	most := 0.0
	for _, s := range sound[int(from*engine.SampleRate):min(int(to*engine.SampleRate), len(sound))] {
		most = max(most, math.Abs(float64(s)))
	}
	return most
}
