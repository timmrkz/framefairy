package main

// The two sounds of dictation: two short notes going up when the
// microphone is open and what is said is written down, and the same two
// going down when it stops. The user asked for them, so a person who
// talks while looking at the workspace hears that dictation runs
// without looking at the report window. macOS Dictation, Siri and the Google
// Assistant do the same, so the pair is read as on and off without having
// been learnt. They are two soft sine notes a fifth apart, short and
// quiet, made here rather than played from a file, so nothing ships with
// the app for them.
//
// The app plays them, on the speakers the system chose, once the
// microphone has picked up its first sound, and not the window. Bluetooth headphones that
// record go over to another way of carrying sound as their microphone
// opens, and the window's start sound, played on the way they had before,
// was lost in that change on the user's Mac, while the stop sound, played
// on the way the microphone held, was heard, issue #1086. A sound that
// waits for the microphone's first sound goes out on the way the microphone
// holds open, and the stop sound plays before the microphone is let go
// of, for the same reason.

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
// the microphone picks it up, how long a note takes to reach that, and the
// gain it falls to by its end, so it rings rather than clicks.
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

// chimeLast is how long the microphone waits at most for the stop sound
// to be played before it is let go of, for speakers that have gone.
const chimeLast = time.Second

// systemMicrophone is the machine's own microphone, the one the system
// has chosen, through miniaudio: Core Audio on a Mac, WASAPI on Windows,
// PulseAudio or ALSA on Linux. It asks for the speech model's own format,
// so miniaudio does the converting. The speakers the sounds of dictation
// go out on are opened once it has picked up sound, see chime.
type systemMicrophone struct {
	ctx *malgo.AllocatedContext
	dev *malgo.Device
	// live is closed once the microphone hands over its first sound,
	// or once it is stopped, and spoke once speak is done with the
	// context.
	live     chan struct{}
	liveOnce sync.Once
	spoke    chan struct{}
	// Behind mu: the speakers, the sounds still to play, whether the
	// microphone was stopped, and what is told when the last sound is
	// played.
	mu      sync.Mutex
	out     *malgo.Device
	queue   []chiming
	halted  bool
	drained chan struct{}
}

// chiming is a sound asked for, how much of it is played, and where it
// says how it ended.
type chiming struct {
	sound  []float32
	at     int
	played chan bool
}

func (m *systemMicrophone) start(took func([]float32)) error {
	ctx, err := malgo.InitContext(nil, malgo.ContextConfig{}, nil)
	if err != nil {
		return err
	}
	m.live, m.spoke = make(chan struct{}), make(chan struct{})
	config := malgo.DefaultDeviceConfig(malgo.Capture)
	config.Capture.Format = malgo.FormatF32
	config.Capture.Channels = 1
	config.SampleRate = engine.SampleRate
	dev, err := malgo.InitDevice(ctx.Context, config, malgo.DeviceCallbacks{
		Data: func(_, in []byte, frames uint32) {
			samples := make([]float32, min(int(frames), len(in)/4))
			for i := range samples {
				samples[i] = math.Float32frombits(binary.LittleEndian.Uint32(in[i*4:]))
			}
			took(samples)
			if len(samples) > 0 {
				m.liveOnce.Do(func() { close(m.live) })
			}
		},
	})
	if err != nil {
		_ = ctx.Uninit()
		ctx.Free()
		return err
	}
	if err := dev.Start(); err != nil {
		dev.Uninit()
		_ = ctx.Uninit()
		ctx.Free()
		return err
	}
	m.ctx, m.dev = ctx, dev
	go m.speak()
	return nil
}

// speak opens the speakers the system chose once the microphone has
// picked up sound, and plays the sounds asked for on them.
func (m *systemMicrophone) speak() {
	defer close(m.spoke)
	<-m.live
	m.mu.Lock()
	halted := m.halted
	m.mu.Unlock()
	if halted {
		return
	}
	config := malgo.DefaultDeviceConfig(malgo.Playback)
	config.Playback.Format = malgo.FormatF32
	config.Playback.Channels = 1
	config.SampleRate = engine.SampleRate
	out, err := malgo.InitDevice(m.ctx.Context, config, malgo.DeviceCallbacks{Data: m.play})
	if err == nil {
		if err = out.Start(); err != nil {
			out.Uninit()
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		theLog.line(zerolog.WarnLevel, "listen").Err(err).Msg("the speakers could not start, so dictation makes no sound")
		return
	}
	if m.halted {
		out.Uninit()
		return
	}
	m.out = out
}

// play hands the speakers the sounds asked for, one after the other, and
// silence once there are none.
func (m *systemMicrophone) play(out, _ []byte, frames uint32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := min(int(frames), len(out)/4)
	for i := 0; i < n && len(m.queue) > 0; {
		q := &m.queue[0]
		k := min(n-i, len(q.sound)-q.at)
		for j := range k {
			binary.LittleEndian.PutUint32(out[(i+j)*4:], math.Float32bits(q.sound[q.at+j]))
		}
		i += k
		q.at += k
		if q.at == len(q.sound) {
			q.played <- true
			m.queue = m.queue[1:]
		}
	}
	if len(m.queue) == 0 && m.drained != nil {
		close(m.drained)
		m.drained = nil
	}
}

func (m *systemMicrophone) chime(sound []float32) <-chan bool {
	played := make(chan bool, 1)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.halted {
		played <- false
		return played
	}
	m.queue = append(m.queue, chiming{sound: sound, played: played})
	return played
}

// stop lets go of the microphone and the speakers once the sounds asked
// for are played, without waiting for them itself, so Stop is answered
// at once.
func (m *systemMicrophone) stop() {
	m.mu.Lock()
	m.halted = true
	var drained chan struct{}
	if m.out != nil && len(m.queue) > 0 {
		drained = make(chan struct{})
		m.drained = drained
	}
	m.mu.Unlock()
	// The microphone never picked up sound, so the speakers will not open.
	m.liveOnce.Do(func() { close(m.live) })
	go func() {
		if drained != nil {
			select {
			case <-drained:
			case <-time.After(chimeLast):
			}
		}
		// Nothing may use the context once it is freed.
		<-m.spoke
		m.mu.Lock()
		out := m.out
		m.out = nil
		for _, q := range m.queue {
			q.played <- false
		}
		m.queue = nil
		m.mu.Unlock()
		if out != nil {
			out.Uninit()
		}
		m.dev.Uninit()
		_ = m.ctx.Uninit()
		m.ctx.Free()
	}()
}
