package main

import (
	"math"
	"slices"
	"testing"
	"testing/synctest"

	"framefairy/engine"
)

// The start sound plays on the microphone's way once it is open, and the
// stop sound before the microphone is let go of, so both go out on the way
// the microphone holds. The window played the start sound before the
// microphone was open, and through Bluetooth headphones it was lost while
// they changed over, issue #1086.
func TestTheSoundsOfDictationGoOutWhileTheMicrophoneIsOpen(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f, mic, _ := dictating(t)
		if got := mic.done(); !slices.Equal(got, []string{"start sound"}) {
			t.Fatalf("once Listen answered the microphone was asked %q, not for the start sound", got)
		}
		mic.say(tone(1))
		if _, err := f.StopListening(); err != nil {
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
		f.CancelListening()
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
		f.CancelListening()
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
