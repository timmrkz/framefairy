package engine

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/afero"

	"framefairy/engine/runlog"
	"framefairy/engine/timed"
	"framefairy/internal/ffmpegtest"
	"framefairy/internal/fixtures"
)

// A frame is 10 ms of 16 kHz samples, measured the way the transcription
// measures it, and a last part shorter than a frame is measured too, so the
// levels reach the end of the audio.
func TestLevelsAreTheTranscriptionsFrames(t *testing.T) {
	samples := make([]float32, SampleRate+SampleRate/2+80)
	for i := range SampleRate {
		samples[i] = 0.5
	}
	var raw bytes.Buffer
	binary.Write(&raw, binary.LittleEndian, samples)
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(afero.NewMemMapFs()))
	var frames []float32
	end, err := e.readLevels(context.Background(), &raw, func(f float32) bool {
		frames = append(frames, f)
		return true
	}, func(bool) bool { return true })
	if err != nil || !end {
		t.Fatal(err, end)
	}
	if len(frames) != 151 {
		t.Fatalf("%d frames for 1.505 s", len(frames))
	}
	if loud := frames[0]; math.Abs(float64(loud)-10*math.Log10(0.25)) > 0.01 {
		t.Errorf("a frame of 0.5 is %.2f dB", loud)
	}
	if frames[0] != frameDB(samples[:frameSamples]) {
		t.Error("not the transcription's own measure")
	}
	if frames[120] > -150 {
		t.Errorf("silence is %.1f dB", frames[120])
	}
}

// A whole episode is measured, written where the waveform reads it, and
// forgotten when the file changes. Readers that come while it is written
// never see frames the json does not vouch for.
//
// On the real disk: ffmpeg measures the episode.
func TestMeasureLevelsOfAnEpisode(t *testing.T) {
	t.Parallel()
	ffmpegtest.Need(t)
	dir := t.TempDir()
	// A second of tone, at the eighth of full scale ffmpeg plays it, about
	// -21 dB, and then two of silence. A copy, since the levels are kept
	// beside it.
	source := fixtures.Copy(t, "tone-then-silence.m4a", filepath.Join(dir, "episode.m4a"))
	if got := ReadLevels(disk, source); len(got.Frames) != 0 || got.Done {
		t.Fatal("levels out of nowhere")
	}
	added(t, disk, source)
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(disk))
	e.FFmpeg = "ffmpeg"

	var stop atomic.Bool
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for !stop.Load() {
				l := ReadLevels(disk, source)
				if l.To() > 3.1 {
					t.Errorf("levels reach %.2f s of 3", l.To())
				}
			}
		}()
	}
	var reached []float64
	err := e.MeasureLevels(context.Background(), source, nil, func(to float64) { reached = append(reached, to) })
	stop.Store(true)
	wg.Wait()
	if err != nil {
		t.Fatal(err)
	}

	l := ReadLevels(disk, source)
	if !l.Done || math.Abs(l.To()-3) > 0.05 {
		t.Fatalf("done %v, %.2f s", l.Done, l.To())
	}
	if len(reached) == 0 || math.Abs(reached[len(reached)-1]-l.To()) > 1e-9 {
		t.Errorf("progress said %v", reached)
	}
	if l.Frames[50] < -30 || l.Frames[250] > -60 {
		t.Errorf("tone %.1f dB, silence %.1f dB", l.Frames[50], l.Frames[250])
	}
	if e.Machine.Episode(source).Status("", nil).Silent {
		t.Error("a second of tone is said to be silent")
	}

	// Measured once is measured: a second call reads nothing again.
	before, _ := os.Stat(filepath.Join(WorkDir(source), "logs", "levels.frames"))
	if err := e.MeasureLevels(context.Background(), source, nil, nil); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(filepath.Join(WorkDir(source), "logs", "levels.frames"))
	if !after.ModTime().Equal(before.ModTime()) {
		t.Error("an episode measured already was measured again")
	}

	// A file that changed has levels of its own to measure.
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(source, later, later); err != nil {
		t.Fatal(err)
	}
	if got := ReadLevels(disk, source); len(got.Frames) != 0 {
		t.Error("the levels of the file before were read for the file now")
	}
}

// A video with no sound at all is measured as silence to its end, and
// done, rather than failing on a sound that is not there.
//
// On the real disk: ffprobe reads the video.
func TestMeasureLevelsOfAVideoWithNoSound(t *testing.T) {
	t.Parallel()
	ffmpegtest.Need(t)
	source := fixtures.Copy(t, "picture.mp4", filepath.Join(t.TempDir(), "picture.mp4"))
	added(t, disk, source)
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(disk))
	e.FFmpeg = "ffmpeg"
	if err := e.MeasureLevels(context.Background(), source, nil, nil); err != nil {
		t.Fatalf("a video with no sound could not be measured: %v", err)
	}
	l := ReadLevels(disk, source)
	if !l.Done || math.Abs(l.To()-10) > 0.05 {
		t.Fatalf("done %v, %.2f s of 10", l.Done, l.To())
	}
	if loudest := slices.Max(l.Frames); loudest > -90 {
		t.Errorf("a video with no sound is %.1f dB at its loudest", loudest)
	}
	if !e.Machine.Episode(source).Status("", nil).Silent {
		t.Error("a video with no sound, measured to its end, is not said to be silent")
	}
}

// Stopped part way, the measuring says so and leaves nothing that claims
// to be done.
//
// On the real disk: the episode is a file ffmpeg would measure.
func TestMeasureLevelsStops(t *testing.T) {
	ffmpegtest.Need(t)
	dir := t.TempDir()
	source := fixtures.Copy(t, "tone-then-silence.m4a", filepath.Join(dir, "episode.m4a"))
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(disk))
	e.FFmpeg = "ffmpeg"
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := e.MeasureLevels(ctx, source, nil, nil); err == nil {
		t.Error("a measuring called off said it finished")
	}
	if ReadLevels(disk, source).Done {
		t.Error("levels called off claim to be done")
	}
}

// How far the loudness reaches is read from the json alone, and agrees with
// the frames.
//
// On the real disk: ffmpeg measures the episode.
func TestLevelsReachAgreesWithTheFrames(t *testing.T) {
	ffmpegtest.Need(t)
	source := fixtures.Copy(t, "tone-then-silence.m4a", filepath.Join(t.TempDir(), "episode.m4a"))
	added(t, disk, source)
	if parts, done := LevelsReach(disk, source); len(parts) != 0 || done {
		t.Fatalf("an episode never measured has %v, done %v", parts, done)
	}
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(disk))
	e.FFmpeg = "ffmpeg"
	if err := e.MeasureLevels(context.Background(), source, nil, nil); err != nil {
		t.Fatal(err)
	}
	parts, done := LevelsReach(disk, source)
	if !done || len(parts) != 1 || parts[0][0] != 0 || math.Abs(parts[0][1]-ReadLevels(disk, source).To()) > 1e-9 {
		t.Errorf("parts %v done %v, frames %.2f", parts, done, ReadLevels(disk, source).To())
	}
	if st := e.Machine.Episode(source).Status("", nil); !st.MeasuredAll || st.Measured != parts[0][1] {
		t.Errorf("the library says %.2f, all %v", st.Measured, st.MeasuredAll)
	}
}

// sweep is a copy of a minute whose loudness rises and falls every few
// seconds, so a frame measured in the wrong place shows. A copy, since the
// levels are kept beside it.
//
// On the real disk: ffmpeg measures the episode.
func sweep(t *testing.T) string {
	t.Helper()
	ffmpegtest.Need(t)
	source := fixtures.Copy(t, "sweep.m4a", filepath.Join(t.TempDir(), "episode.m4a"))
	added(t, disk, source)
	return source
}

// Where the clip timeline looks is measured first, and when it moves to a
// part not measured yet, the measuring follows it there. What comes out is
// the same loudness a measuring from the start gives, joins and all.
//
// On the real disk: ffmpeg measures the episode.
func TestMeasureLevelsGoesWhereTheClipTimelineLooks(t *testing.T) {
	t.Parallel()
	source := sweep(t)
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(disk))
	// The measuring writes and asks where the clip timeline looks every
	// 2 reads of the sound, whatever the clock says. readLevels reads at
	// most 2 s of sound at a time, its buffer of frameSamples*4*200 bytes,
	// so the measuring from 50 s looks again by 54 s, before the sound
	// ends at 60 s, and follows the view to 30 s rather than finishing
	// the end first.
	e.levelsReads = 2
	// One measurer, whose way is what is tested.
	e.levelsMeasurers = 1
	e.FFmpeg = "ffmpeg"

	// The playhead near the end when the episode is added, and then moved
	// to the middle once the first of it is on screen.
	var mu sync.Mutex
	view := [2]float64{50, 51}
	focus := func() (float64, float64) {
		mu.Lock()
		defer mu.Unlock()
		return view[0], view[1]
	}
	var first, moved [][2]int
	err := e.MeasureLevels(context.Background(), source, viewAt(focus), func(float64) {
		l := ReadLevels(disk, source)
		if first == nil && len(l.Parts) > 0 {
			first = l.Parts
			mu.Lock()
			view = [2]float64{30, 31}
			mu.Unlock()
		}
		if moved == nil && covers(l.Parts, 30, 31) {
			moved = l.Parts
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 || first[0][0] != int(50/timed.FrameSeconds) {
		t.Errorf("measured first %v, want from 50 s, where the clip timeline showed", partSeconds(first))
	}
	if moved == nil || covers(moved, 0, 1) || covers(moved, 20, 21) || covers(moved, 50, 60) {
		t.Errorf("when the view moved to 30 s the parts were %v, want it there before the start and the end",
			partSeconds(moved))
	}

	jumped := ReadLevels(disk, source)
	if !jumped.Done || len(jumped.Parts) != 1 {
		t.Fatalf("done %v, parts %v", jumped.Done, partSeconds(jumped.Parts))
	}
	// The same episode measured from the start, in one go.
	again := filepath.Join(t.TempDir(), "again.m4a")
	raw, _ := os.ReadFile(source)
	if err := os.WriteFile(again, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	added(t, disk, again)
	if err := e.MeasureLevels(context.Background(), again, nil, nil); err != nil {
		t.Fatal(err)
	}
	whole := ReadLevels(disk, again)
	if len(whole.Frames) != len(jumped.Frames) {
		t.Fatalf("%d frames from the start, %d where the view went", len(whole.Frames), len(jumped.Frames))
	}
	worst := 0.0
	for i := range whole.Frames {
		worst = max(worst, math.Abs(float64(whole.Frames[i]-jumped.Frames[i])))
	}
	if worst > 1 {
		t.Errorf("frames differ by up to %.2f dB between the two", worst)
		for i := range whole.Frames {
			if d := math.Abs(float64(whole.Frames[i] - jumped.Frames[i])); d > 0.3 {
				t.Logf("frame %d (%.2f s): %.2f from the start, %.2f jumped", i, float64(i)*timed.FrameSeconds, whole.Frames[i], jumped.Frames[i])
			}
		}
	}
}

// A measuring cut off keeps what it has, and the next carries on from
// there rather than starting again.
//
// On the real disk: ffmpeg measures the episode.
func TestMeasureLevelsCarriesOn(t *testing.T) {
	t.Parallel()
	source := sweep(t)
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(disk))
	// Every 2 reads, see above.
	e.levelsReads = 2
	// One measurer, whose way is what is tested.
	e.levelsMeasurers = 1
	e.FFmpeg = "ffmpeg"
	// Cut off at the first write, which is part of what the clip timeline
	// shows and on from there.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := e.MeasureLevels(ctx, source, viewAt(func() (float64, float64) { return 15, 16 }),
		func(measured float64) {
			if measured > 0 {
				cancel()
			}
		}); err == nil {
		t.Fatal("a measuring cut off said it finished")
	}
	e.levelsReads = 0
	had := ReadLevels(disk, source)
	if had.Done || len(had.Parts) != 1 || had.Parts[0][0] != int(15/timed.FrameSeconds) {
		t.Fatalf("cut off with %v, done %v", partSeconds(had.Parts), had.Done)
	}
	if st := e.Machine.Episode(source).Status("", nil); st.MeasuredAll || st.Measured <= 0 || len(st.MeasuredParts) == 0 {
		t.Errorf("the library says %.2f in %v, all %v", st.Measured, st.MeasuredParts, st.MeasuredAll)
	}
	var calls int
	if err := e.MeasureLevels(context.Background(), source, nil, func(float64) { calls++ }); err != nil {
		t.Fatal(err)
	}
	l := ReadLevels(disk, source)
	if !l.Done || len(l.Parts) != 1 {
		t.Fatalf("done %v, parts %v", l.Done, partSeconds(l.Parts))
	}
	for _, p := range had.Parts {
		for n := p[0]; n < p[1]; n++ {
			if l.Frames[n] != had.Frames[n] {
				t.Fatalf("frame %d was measured again", n)
			}
		}
	}
}

// The measuring picks what the clip timeline shows, then on from there,
// then the start.
func TestWhereToMeasureNext(t *testing.T) {
	st := &levelState{end: -1}
	at := func(s float64) int { return int(s / timed.FrameSeconds) }
	for n := at(10); n < at(20); n++ {
		st.put(n, -20)
	}
	for _, c := range []struct {
		from, to float64
		want     int
	}{
		{0, 0, 0},
		{12, 30, at(20)},
		{25, 30, at(25)},
		{10, 20, at(20)},
	} {
		if got, ok := st.next(c.from, c.to); !ok || got != c.want {
			t.Errorf("showing %v to %v: next %v, want %v", c.from, c.to, got, c.want)
		}
	}
	st.end = at(20)
	for n := range at(10) {
		st.put(n, -20)
	}
	if _, ok := st.next(12, 30); ok || !st.done() {
		t.Error("an episode measured to its end has more to measure")
	}
	if parts := st.parts(); len(parts) != 1 || parts[0] != [2]int{0, at(20)} {
		t.Errorf("parts %v", parts)
	}
}

func covers(parts [][2]int, from, to float64) bool {
	for _, p := range parts {
		if float64(p[0])*timed.FrameSeconds <= from && float64(p[1])*timed.FrameSeconds >= to {
			return true
		}
	}
	return false
}

// The waveform has whatever either measured: the loudness measured on its
// own where it has been, the transcription's where only it has heard.
func TestLevelsOverATranscript(t *testing.T) {
	l := Levels{Frames: []float32{-90, -90, -10, -11, -90, -12}, Parts: [][2]int{{2, 4}, {5, 6}}}
	heard := &Transcript{Start: 0.01, Frames: []float32{-30, -31, -32, -33, -34, -35, -36}}
	got := l.Over(heard).Frames
	want := []float32{-90, -30, -10, -11, -33, -12, -35, -36}
	if len(got) != len(want) {
		t.Fatalf("%v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%v, want %v", got, want)
		}
	}
	if l.Over(nil).Frames[2] != -10 || (Levels{}).Over(heard) != heard {
		t.Error("with only one of them, that one is the waveform")
	}
}

// A measuring leaves for the view only when the view has a part not
// measured and it is not in it, judged by where it measures and not by the
// part before it that it decodes and throws away. Judged by that, one that
// started slowly left for where it already was, again and again.
func TestAMeasuringLeavesOnlyForAView(t *testing.T) {
	st := &levelState{end: -1}
	view := func() (float64, float64) { return 10, 20 }
	start := int(10 / timed.FrameSeconds)
	if st.leave(start, view) {
		t.Error("a measuring at the start of the view left it")
	}
	if !st.leave(start-levelsLead, view) {
		t.Error("the part thrown away is outside the view, which is what the measuring must not judge by")
	}
	if st.leave(max(start-levelsLead, start), view) {
		t.Error("a measuring still in the part it throws away left for where it was going")
	}
	if !st.leave(int(50/timed.FrameSeconds), view) {
		t.Error("a measuring elsewhere stayed while the view had nothing")
	}
	for n := start; n < int(20/timed.FrameSeconds); n++ {
		st.put(n, -20)
	}
	if st.leave(int(50/timed.FrameSeconds), view) {
		t.Error("a measuring left for a view measured already")
	}
}

// writes counts what is written into the files of a folder, and how often
// one of them is flushed to the drive.
type writes struct {
	afero.Fs
	under   string
	mu      sync.Mutex
	bytes   map[string]int
	times   map[string]int
	flushed int
}

func (w *writes) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	f, err := w.Fs.OpenFile(name, flag, perm)
	if err != nil || !strings.HasPrefix(name, w.under) {
		return f, err
	}
	return &counted{File: f, w: w}, nil
}

type counted struct {
	afero.File
	w *writes
}

func (c *counted) note(n int) {
	c.w.mu.Lock()
	defer c.w.mu.Unlock()
	// A file written beside its name and moved onto it is counted by its
	// name, see fileio.Replace.
	name := filepath.Base(c.Name())
	for _, kept := range []string{"levels.frames", "levels.json"} {
		if strings.Contains(name, kept) {
			name = kept
		}
	}
	c.w.bytes[name] += n
	c.w.times[name]++
}

func (c *counted) Write(b []byte) (int, error) {
	n, err := c.File.Write(b)
	c.note(n)
	return n, err
}

func (c *counted) WriteAt(b []byte, off int64) (int, error) {
	n, err := c.File.WriteAt(b, off)
	c.note(n)
	return n, err
}

func (c *counted) Sync() error {
	c.w.mu.Lock()
	c.w.flushed++
	c.w.mu.Unlock()
	return c.File.Sync()
}

// A long video's loudness is written as it is measured, each frame once,
// where it belongs in the file, and never flushed to the drive: it can be
// measured again. Written whole every half second, the frames of a four
// hour video were 5.8 MB rewritten and flushed twice a second, issue
// #609.
//
// On the real disk: ffmpeg measures the episode.
func TestALongMeasuringWritesEachFrameOnceAndFlushesNothing(t *testing.T) {
	t.Parallel()
	ffmpegtest.Need(t)
	source := fixtures.Copy(t, "grey-300s.mp4", filepath.Join(t.TempDir(), "episode.mp4"))
	added(t, disk, source)
	w := &writes{Fs: disk, under: WorkDir(source), bytes: map[string]int{}, times: map[string]int{}}
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(w))
	e.FFmpeg = "ffmpeg"
	e.levelsReads = 4
	if err := e.MeasureLevels(context.Background(), source, nil, nil); err != nil {
		t.Fatal(err)
	}
	l := ReadLevels(disk, source)
	// 300 s are 30000 frames of 10 ms, and AAC's last packet reaches a
	// few frames past them.
	if !l.Done || len(l.Frames) < 30000 || len(l.Frames) > 30010 {
		t.Fatalf("done %v, %d frames", l.Done, len(l.Frames))
	}
	if w.times["levels.frames"] < 10 {
		t.Fatalf("the frames were written %d times while 300 s were measured", w.times["levels.frames"])
	}
	if got, want := w.bytes["levels.frames"], 4*len(l.Frames); got != want {
		t.Errorf("%d bytes written for %d frames of 4 bytes", got, len(l.Frames))
	}
	if w.flushed != 0 {
		t.Errorf("flushed to the drive %d times", w.flushed)
	}
}

// A frames file that is gone or cut short while the loudness is measured
// is written whole at the next write, not only from where the new frames
// go: the hole would read as 0 dB, a full waveform that is never measured
// again.
func TestAFramesFileCutShortIsWrittenWholeAgain(t *testing.T) {
	fsys := afero.NewMemMapFs()
	logs := "/videos/episode.framefairy/logs"
	if err := fsys.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	_, framesAt := levelsPaths(logs)
	st := &levelState{end: -1, whole: true}
	for n := range 100 {
		st.put(n, -20)
	}
	if err := writeLevels(fsys, logs, sourceStamp{}, st); err != nil {
		t.Fatal(err)
	}
	for _, cut := range []func(){
		func() {
			f, err := fsys.OpenFile(framesAt, os.O_WRONLY, 0o644)
			if err != nil {
				t.Fatal(err)
			}
			_ = f.Truncate(40)
			f.Close()
		},
		func() { _ = fsys.Remove(framesAt) },
	} {
		cut()
		at := len(st.frames)
		for n := at; n < at+100; n++ {
			st.put(n, -30)
		}
		if err := writeLevels(fsys, logs, sourceStamp{}, st); err != nil {
			t.Fatal(err)
		}
		raw, err := afero.ReadFile(fsys, framesAt)
		if err != nil || len(raw) != 4*(at+100) {
			t.Fatalf("the frames file holds %d bytes for %d frames: %v", len(raw), at+100, err)
		}
		for n := range at + 100 {
			want := float32(-20)
			if n >= 100 {
				want = -30
			}
			if got := math.Float32frombits(binary.LittleEndian.Uint32(raw[4*n:])); got != want {
				t.Fatalf("frame %d reads %v dB, not %v", n, got, want)
			}
		}
	}
}

// levelsLead is how many frames before where it starts a reading decodes
// and throws away, soundLead in frames. The conversion only compiles while
// soundLead is a whole number of frames.
const levelsLead = int(soundLead / (timed.FrameSeconds * 1_000_000))

// What the log says of the loudness once it is measured tells a silent
// video from a loud one, and counts only what was measured, #831.
func TestTheLoudnessSaidOfWhatWasMeasured(t *testing.T) {
	var none levelState
	if _, ok := none.loudest(); ok {
		t.Error("nothing measured, and the loudness is said")
	}
	var silent levelState
	for n := range 4 {
		silent.put(n, -200)
	}
	if loudest, ok := silent.loudest(); !ok || loudest != -200 {
		t.Errorf("a silent video is said to be %v dB at the loudest, not -200", loudest)
	}
	var speech levelState
	speech.put(0, -70)
	speech.put(1, -20)
	speech.put(3, -12)
	if loudest, ok := speech.loudest(); !ok || loudest != -12 {
		t.Errorf("speech is said to be %v dB at the loudest, not -12", loudest)
	}
}

// viewAt is a clip timeline that looks where focus says and keeps none of
// the readings.
type viewAt func() (float64, float64)

func (v viewAt) View() (float64, float64) { return v() }
func (viewAt) Put(int, []float32)         {}

// Several measurers share a video: the first takes it from the start, the
// next the half still ahead of it, and so on, the longest work left first.
// A part nobody measures is taken from its start, and a view where nothing
// is measured, that no measurer is in, comes before all of it. Half a part
// is not worth an ffmpeg once it is shorter than levelsShare, #968.
func TestMeasurersShareTheLongestWorkLeft(t *testing.T) {
	at := func(s float64) int { return int(s / timed.FrameSeconds) }
	seconds := func(n int) float64 { return float64(n) * timed.FrameSeconds }
	m := &measuring{st: &levelState{end: -1}, at: map[int]int{}, length: at(600)}
	for _, c := range []struct {
		id       int
		from, to float64
		want     float64
	}{
		{0, 0, 0, 0},
		// Half of what is ahead of the first.
		{1, 0, 0, 300},
		{2, 0, 0, 150},
		// The view at 400 s, where the measurer from 300 s is not yet.
		{3, 400, 460, 400},
		// A measurer in the view already: the longest work left is the
		// 200 s ahead of the measurer from 400 s.
		{4, 400, 460, 500},
	} {
		if got, ok := m.claim(c.id, c.from, c.to); !ok || got != at(c.want) {
			t.Fatalf("measurer %d starts at %v s, ok %v, want %v", c.id, seconds(got), ok, c.want)
		}
	}

	// Measured from 0 to 590 s: the 10 s left are nobody's, and taken
	// from their start, and then there is nothing worth an ffmpeg.
	m = &measuring{st: &levelState{end: -1}, at: map[int]int{}, length: at(600)}
	for n := range at(590) {
		m.st.put(n, -20)
	}
	if got, ok := m.claim(0, 0, 0); !ok || got != at(590) {
		t.Fatalf("the part left starts at %v s, want 590", seconds(got))
	}
	if got, ok := m.claim(1, 0, 0); ok {
		t.Fatalf("half of 10 s is shared, from %v s", seconds(got))
	}

	// Where the sound ends is unknown and the probe said nothing: one
	// measurer, from the first gap, which finds the end.
	m = &measuring{st: &levelState{end: -1}, at: map[int]int{}}
	if got, ok := m.claim(0, 0, 0); !ok || got != 0 {
		t.Fatalf("with no length the first starts at %v, ok %v", got, ok)
	}
	if _, ok := m.claim(1, 0, 0); ok {
		t.Fatal("with no length a second measurer starts")
	}
}

// Only one measurer leaves for a view where nothing is measured, and the
// place is its own at once, so the others go on where they are.
func TestOneMeasurerLeavesForTheView(t *testing.T) {
	at := func(s float64) int { return int(s / timed.FrameSeconds) }
	m := &measuring{st: &levelState{end: -1}, at: map[int]int{0: at(10), 1: at(310)}, length: at(600)}
	if !m.leave(0, at(10), 200, 260) {
		t.Fatal("no measurer left for the view")
	}
	if m.at[0] != at(200) {
		t.Errorf("the measurer that left is at %d, not the view", m.at[0])
	}
	if m.leave(1, at(310), 200, 260) {
		t.Error("a second measurer left for the same view")
	}
}
