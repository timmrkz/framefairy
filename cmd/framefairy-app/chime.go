package main

// The two sounds of dictation: two short notes going up when the
// microphone is open and what is said is written down, and the same two
// going down when it stops. The user asked for them, so a person who talks
// while looking at the workspace hears that dictation runs without
// looking at the report window. macOS Dictation, Siri and the Google
// Assistant do the same, so the pair is read as on and off without having
// been learnt. They are two soft sine notes a fifth apart, short and
// quiet, made here rather than played from a file, so nothing ships with
// the app for them.
//
// The app plays them, on the speakers the system chose, once the
// microphone has handed over its first sound that is not silence, and not
// the window. Bluetooth
// headphones that record go over to another way of carrying sound as
// their microphone opens, and the window's start sound, played on the way
// they had before, was lost in that change on the user's Mac, while the
// stop sound, played on the way the microphone held, was heard. A sound
// that waits for the microphone's first sound goes out on the way the
// microphone holds open, and the stop sound plays before the microphone
// is let go of, for the same reason. See
// docs/decisions/2026-12-05-the-app-plays-the-sounds-of-dictation.md.

import (
	"encoding/binary"
	"math"
	"sync"
	"time"

	"framefairy/engine"

	"github.com/gen2brain/malgo"
	"github.com/rs/zerolog"
)

// The notes, in Hz, E5 and B5, how long each sounds and how long after
// the first the second starts, in seconds, how loud, as a gain, quiet
// beside a voice and a tone the speech model writes nothing down for if
// the microphone picks it up, how long a note takes to reach that, and
// the gain it falls to by its end, so it rings rather than clicks.
const (
	chimeLow   = 659.26
	chimeHigh  = 987.77
	chimeNote  = 0.11
	chimeNext  = 0.075
	chimeLoud  = 0.12
	chimeRise  = 0.008
	chimeQuiet = 0.0001
)

var (
	startSound = chimePair(chimeLow, chimeHigh)
	stopSound  = chimePair(chimeHigh, chimeLow)
)

// chimePair writes the two notes into one sound, the second chimeNext
// after the first, so the pair plays whole and in order.
func chimePair(notes ...float64) []float32 {
	rate := float64(engine.SampleRate)
	out := make([]float32, int(math.Ceil((chimeNext+chimeNote)*rate)))
	for n, f := range notes {
		from := int(math.Round(float64(n) * chimeNext * rate))
		for i := 0; float64(i) < chimeNote*rate && from+i < len(out); i++ {
			t := float64(i) / rate
			loud := chimeLoud * t / chimeRise
			if t >= chimeRise {
				loud = chimeLoud * math.Pow(chimeQuiet/chimeLoud, (t-chimeRise)/(chimeNote-chimeRise))
			}
			out[from+i] += float32(loud * math.Sin(2*math.Pi*f*t))
		}
	}
	return out
}

// sound logs the sound of dictation named what once it has played, and
// nothing when it was not played.
func (r *recording) sound(what string, played <-chan bool) {
	r.running.Go(func() {
		if <-played {
			r.line(zerolog.DebugLevel).Str("sound", what).
				Dur("after", time.Since(r.started).Round(time.Millisecond)).Msg("a sound of dictation played")
		}
	})
}

// chimeLast is how long a sound may take to play at most, for speakers
// that have gone. The sounds are under a fifth of a second.
const chimeLast = time.Second

// speakers opens the speakers the system chose. fill is called for every
// block they play, one call after the other, with the block to fill,
// until close.
type speakers interface {
	open(fill func(block []float32)) (close func(), err error)
}

// chimes plays the sounds of one microphone. Each waits for the sound
// asked before it and for the microphone's first sound, and plays on
// speakers opened for it alone and closed once it has played. Nothing is
// shared with the speakers while they play but the sound.
type chimes struct {
	speakers speakers
	// live is closed once the microphone hands over its first sound that
	// is not silence, or is halted, whichever comes first.
	live     chan struct{}
	liveOnce sync.Once
	// Behind mu: whether the microphone handed over a sound before it was
	// halted, whether it was halted, and what is closed once the sound
	// asked for last is over.
	mu             sync.Mutex
	picked, halted bool
	last           chan struct{}
	playing        sync.WaitGroup
}

func newChimes(s speakers) *chimes {
	return &chimes{speakers: s, live: make(chan struct{})}
}

// took is what the microphone handed over. A Bluetooth headset hands
// over silence while it changes over to carry the microphone, and a
// sound played then is lost, so only a sound that is not silence says
// the microphone is live.
func (c *chimes) took(samples []float32) {
	if len(samples) == 0 || silent(samples) {
		return
	}
	c.liveOnce.Do(func() {
		c.mu.Lock()
		c.picked = !c.halted
		c.mu.Unlock()
		close(c.live)
	})
}

// chime plays sound once the microphone has picked up its first sound and
// the sound before it is over. It says true once the sound has been
// played whole, false when it was not, because the microphone was halted
// before it picked up anything, or the speakers failed or went.
func (c *chimes) chime(sound []float32) <-chan bool {
	played := make(chan bool, 1)
	c.mu.Lock()
	if c.halted {
		c.mu.Unlock()
		played <- false
		return played
	}
	before, over := c.last, make(chan struct{})
	c.last = over
	c.playing.Add(1)
	c.mu.Unlock()
	go func() {
		defer c.playing.Done()
		defer close(over)
		if before != nil {
			<-before
		}
		<-c.live
		c.mu.Lock()
		picked := c.picked
		c.mu.Unlock()
		played <- picked && c.play(sound)
	}()
	return played
}

// play plays sound on speakers of its own and closes them once it has
// played, or after chimeLast.
func (c *chimes) play(sound []float32) bool {
	done := make(chan struct{})
	at := 0
	shut, err := c.speakers.open(func(block []float32) {
		n := copy(block, sound[at:])
		clear(block[n:])
		at += n
		if n > 0 && at == len(sound) {
			close(done)
		}
	})
	if err != nil {
		theLog.line(zerolog.WarnLevel, "listen").Err(err).Msg("the speakers could not start, so dictation makes no sound")
		return false
	}
	defer shut()
	select {
	case <-done:
		return true
	case <-time.After(chimeLast):
		return false
	}
}

// halt plays no sound asked for from now on, and none asked for before
// when the microphone never picked up a sound.
func (c *chimes) halt() {
	c.mu.Lock()
	c.halted = true
	c.mu.Unlock()
	c.liveOnce.Do(func() { close(c.live) })
}

// wait returns once every sound asked for is over. Only after halt, so
// no sound is asked for while it waits.
func (c *chimes) wait() {
	c.playing.Wait()
}

// systemSpeakers are the speakers the system chose, through miniaudio, in
// the speech model's format, so miniaudio does the converting. audio is
// the listening's, held while they are set up and let go of.
type systemSpeakers struct {
	ctx   *malgo.AllocatedContext
	audio *sync.Mutex
}

func (s systemSpeakers) open(fill func([]float32)) (func(), error) {
	s.audio.Lock()
	defer s.audio.Unlock()
	config := malgo.DefaultDeviceConfig(malgo.Playback)
	config.Playback.Format = malgo.FormatF32
	config.Playback.Channels = 1
	config.SampleRate = engine.SampleRate
	var block []float32
	dev, err := malgo.InitDevice(s.ctx.Context, config, malgo.DeviceCallbacks{
		Data: func(out, _ []byte, frames uint32) {
			n := min(int(frames), len(out)/4)
			if cap(block) < n {
				block = make([]float32, n)
			}
			block = block[:n]
			fill(block)
			for i, v := range block {
				binary.LittleEndian.PutUint32(out[i*4:], math.Float32bits(v))
			}
		},
	})
	if err != nil {
		return nil, err
	}
	if err := dev.Start(); err != nil {
		dev.Uninit()
		return nil, err
	}
	return func() {
		s.audio.Lock()
		defer s.audio.Unlock()
		dev.Uninit()
	}, nil
}
