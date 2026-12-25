package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/spf13/afero"

	"framefairy/engine/fileio"
	"framefairy/engine/runlog"
	"framefairy/engine/timed"
	"framefairy/internal/ffmpegtest"
	"framefairy/internal/fixtures"
	"framefairy/internal/standin"
)

// searchProject makes a project of a forty second episode with the stand-in
// speech model and the stand-in language model.
//
// On the real disk: ffmpeg reads the episode the search hears.
func searchProject(t *testing.T, rec func(string) (Recognizer, error)) (*Project, *int32) {
	t.Helper()
	return searchProjectOf(t, testEpisode(t, "40"), rec)
}

// searchProjectOf is searchProject on the video at source.
//
// On the real disk: ffmpeg reads the video the search hears.
func searchProjectOf(t *testing.T, source string, rec func(string) (Recognizer, error)) (*Project, *int32) {
	t.Helper()
	var asked int32
	server := fakeModel(t, &asked)
	t.Cleanup(server.Close)
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(disk))
	var heard int32
	if rec == nil {
		rec = func(string) (Recognizer, error) { return fakeRecognizer{&heard}, nil }
	}
	e.OpenRecognizer = rec
	base := DefaultOptions()
	base.LLMURL = server.URL
	base.ASRModel = t.TempDir()
	base.Width, base.Height = 360, 640
	base.Preset = "ultrafast"
	return addedProject(t, e, source, base), &asked
}

// On the real disk: ffmpeg reads the episode the search hears.
func TestASearchHearsItsWindowAndFindsItsClips(t *testing.T) {
	t.Parallel()
	p, asked := searchProject(t, nil)
	var turns []string
	turn := func(ctx context.Context, step string, waits func()) (context.Context, func(), error) {
		turns = append(turns, step)
		// While it waits for its turn, the record says so.
		waits()
		if rec := ReadSearch(disk, p.Source); rec == nil || rec.Step != StepWaiting {
			t.Errorf("waiting for %s, the record says %+v", step, rec)
		}
		var once sync.Once
		return ctx, func() { once.Do(func() { turns = append(turns, "let go of "+step) }) }, nil
	}
	// The app queues the search in the lane of its first step, the one
	// the engine says, so the two cannot disagree, #610.
	first := func(from, to float64) string {
		return p.engine.Machine.Episode(p.Source).FirstStep(p.Base.ASRModel, nil, PlanRequest{From: from, To: to}, 40)
	}
	if got := first(5, 25); got != StepHearing {
		t.Errorf("a window not heard yet starts with %s", got)
	}
	plan, err := p.Search(context.Background(), PlanRequest{From: 5, To: 25, Count: 1, Min: 5}, Host{Turn: turn})
	if err != nil {
		t.Fatalf("%v %s", err, p.LastError())
	}
	for _, c := range []struct {
		from, to float64
		want     string
	}{{5, 25, StepFinding}, {10, 20, StepFinding}, {5, 30, StepHearing}, {0, 25, StepHearing}} {
		if got := first(c.from, c.to); got != c.want {
			t.Errorf("with 5 to 25 s heard, a search of %v to %v s starts with %s, not %s", c.from, c.to, got, c.want)
		}
	}
	if filepath.Base(plan) != "clips-5-25.json" || *asked != 1 {
		t.Errorf("plan %s, the model asked %d times", plan, *asked)
	}
	// Finding is asked for before hearing is let go, so nothing that waits
	// to hear takes the lane in between. Let go first, the whole video had
	// its turn for a moment and its frame lit up, Tim's report of 25
	// October, 14.33.
	if strings.Join(turns, ", ") != "hearing, finding, let go of hearing, let go of finding" {
		t.Errorf("turns asked for and let go of: %v", turns)
	}
	// Heard the window and nothing else.
	if parts := HeardParts(disk, p.Source, p.Base.ASRModel); len(parts) != 1 || parts[0] != [2]float64{5, 25} {
		t.Errorf("heard %v", parts)
	}
	if rec := ReadSearch(disk, p.Source); rec != nil {
		t.Errorf("a search that found its clips keeps %+v", rec)
	}
	timings := ReadTimings(disk, p.Source)
	if len(timings) != 1 {
		t.Fatalf("%d timings", len(timings))
	}
	var steps []string
	for _, s := range timings[0].Steps {
		steps = append(steps, s.Step)
	}
	if got := strings.Join(steps, " "); got != "waiting hearing waiting finding" {
		t.Errorf("timed %s", got)
	}
	if timings[0].Window != 20 || timings[0].Count != 1 || timings[0].Total <= 0 {
		t.Errorf("timings %+v", timings[0])
	}

	// The next window goes on from what was heard, and only needs the
	// model when the transcript is there already. The model gives the
	// moment the first search found, so the search keeps nothing, and
	// ends with a plan that says so rather than failing.
	turns = nil
	again, err := p.Search(context.Background(), PlanRequest{From: 5, To: 15, Count: 1, Min: 5}, Host{Turn: turn})
	if err != nil {
		t.Fatal(err, p.LastError())
	}
	if _, clips, err := LoadClips(disk, again); err != nil || len(clips) != 0 {
		t.Errorf("a window with nothing new: %v, %d clip(s)", err, len(clips))
	}
	if strings.Join(turns, ", ") != "finding, let go of finding" {
		t.Errorf("a window already heard asked for %v", turns)
	}
}

// The whole episode is heard to its end, and the transcript is finished.
//
// On the real disk: ffmpeg reads the episode the search hears.
func TestASearchOfTheWholeEpisodeFinishesTheTranscript(t *testing.T) {
	t.Parallel()
	p, _ := searchProject(t, nil)
	if _, err := p.Search(context.Background(), PlanRequest{Count: 1, Min: 5}, Host{}); err != nil {
		t.Fatalf("%v %s", err, p.LastError())
	}
	if _, done := Coverage(disk, p.Source, p.Base.ASRModel); !done {
		t.Error("the transcript was not finished")
	}
}

// stops is a speech model that stops the search the way the app closing
// does. It stops the work as it is given its second piece, so the first is
// heard to its end and kept: a piece still being heard at the stop is let
// go.
type stops struct {
	cancel context.CancelFunc
	fakeRecognizer
}

func (s stops) Recognize(samples []float32, rate int) []Token {
	if atomic.LoadInt32(s.calls) > 0 {
		s.cancel()
	}
	return s.fakeRecognizer.Recognize(samples, rate)
}

// Stopped from outside while it hears, the record says it was hearing, so
// an app that starts reads it as cut off. What was heard stays.
//
// On the real disk: ffmpeg reads the episode the search hears.
func TestASearchStoppedWhileItHearsKeepsItsRecord(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var heard int32
	p, _ := searchProject(t, func(string) (Recognizer, error) { return stops{cancel, fakeRecognizer{&heard}}, nil })
	_, err := p.Search(ctx, PlanRequest{From: 0, To: 30, Count: 1, Min: 5}, Host{})
	if !errors.Is(err, ErrCancelled) {
		t.Fatalf("stopped: %v", err)
	}
	rec := ReadSearch(disk, p.Source)
	if rec == nil || rec.Step != StepHearing || rec.To != 30 {
		t.Fatalf("the record: %+v", rec)
	}
	if req := rec.Request(); req.To != 30 || req.Count != 1 || req.Min != 5 {
		t.Errorf("carried on as %+v", req)
	}
	if covered, _ := Coverage(disk, p.Source, p.Base.ASRModel); covered <= 0 {
		t.Error("nothing heard was kept")
	}
	if len(ReadTimings(disk, p.Source)) != 0 {
		t.Error("a search that did not finish was timed")
	}
}

// Stopped while it waits for the model's lane, the record says waiting.
//
// On the real disk: ffmpeg reads the episode the search hears.
func TestASearchStoppedWhileItWaitsKeepsItsRecord(t *testing.T) {
	t.Parallel()
	p, asked := searchProject(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	turn := func(ctx context.Context, step string, waits func()) (context.Context, func(), error) {
		if step == StepFinding {
			waits()
			cancel()
			return nil, nil, ctx.Err()
		}
		return ctx, func() {}, nil
	}
	if _, err := p.Search(ctx, PlanRequest{To: 20, Count: 1, Min: 5}, Host{Turn: turn}); !errors.Is(err, ErrCancelled) {
		t.Fatalf("stopped: %v", err)
	}
	if rec := ReadSearch(disk, p.Source); rec == nil || rec.Step != StepWaiting {
		t.Errorf("the record: %+v", rec)
	}
	if *asked != 0 {
		t.Error("the model was asked")
	}
}

// silentRecognizer hears no word, the way a video with no speech is
// heard.
type silentRecognizer struct{}

func (silentRecognizer) Recognize([]float32, int) []Token { return nil }
func (silentRecognizer) Close()                           {}

// A window nobody speaks in is what the video is, not a failure: the
// search is done with nothing found and its record says why, so the row
// says it and no toast offers to report it, #831. The model is never
// asked, since there is nothing to read.
//
// On the real disk: ffmpeg reads the episode the search hears.
func TestASearchOfAWindowWithNoSpeechIsDoneWithNothingFound(t *testing.T) {
	t.Parallel()
	p, asked := searchProject(t, func(string) (Recognizer, error) { return silentRecognizer{}, nil })
	var ended JobRecord
	host := Host{Changed: func(rec JobRecord) { ended = rec }}
	plan, err := p.Search(context.Background(), PlanRequest{From: 5, To: 25, Count: 1, Min: 5}, host)
	if err != nil {
		t.Fatalf("a window with no speech failed the search: %v", err)
	}
	if plan != "" || *asked != 0 {
		t.Errorf("plan %q, the model asked %d times", plan, *asked)
	}
	if !ended.Silent || ended.Step != "" {
		t.Errorf("the search ended as %+v, not done and silent", ended)
	}
	if last := p.LastError(); last != "" {
		t.Errorf("a search that ended done keeps the error %q", last)
	}
	// Only part of the video is heard, so it is not known that nobody
	// speaks in the rest.
	if p.engine.Machine.Episode(p.Source).Status(p.Base.ASRModel, nil).Speechless {
		t.Error("a video heard in part is said to have nobody speak in it")
	}
	if got := SearchEnded(ended, true, 0, HeardParts(disk, p.Source, p.Base.ASRModel), 40); got != EndedSilent {
		t.Errorf("the search is said to have ended %q, not %q", got, EndedSilent)
	}
}

// On the real disk: ffprobe reads the video, which has no sound at all.
func TestASearchOfAVideoWithNoSoundIsDoneWithNothingFound(t *testing.T) {
	t.Parallel()
	ffmpegtest.Need(t)
	body, err := os.ReadFile(fixtures.Path(t, "picture.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "picture.mp4")
	if err := os.WriteFile(source, body, 0o644); err != nil {
		t.Fatal(err)
	}
	// The recogniser that hears a word in every piece: a video with no
	// sound has nothing for it to hear.
	p, asked := searchProjectOf(t, source, nil)
	var ended JobRecord
	host := Host{Changed: func(rec JobRecord) { ended = rec }}
	plan, err := p.Search(context.Background(), PlanRequest{From: 0, To: 10, Count: 1, Min: 5}, host)
	if err != nil {
		t.Fatalf("a video with no sound failed its search: %v", err)
	}
	if plan != "" || *asked != 0 || !ended.Silent {
		t.Errorf("plan %q, the model asked %d times, the search ended as %+v, not done and silent", plan, *asked, ended)
	}
	if last := p.LastError(); last != "" {
		t.Errorf("a search that ended done keeps the error %q", last)
	}
	// The search heard the whole video, so the video says nobody speaks
	// in it, and the clip list keeps saying so.
	if st := p.engine.Machine.Episode(source).Status(p.Base.ASRModel, nil); !st.Transcribed || !st.Speechless {
		t.Errorf("a video with no sound, heard to its end, is transcribed %v and speechless %v", st.Transcribed, st.Speechless)
	}
}

// On the real disk: ffmpeg reads the episode the search hears.
func TestASearchThatFailsSaysWhy(t *testing.T) {
	t.Parallel()
	t.Run("while it hears", func(t *testing.T) {
		p, _ := searchProject(t, func(string) (Recognizer, error) {
			return nil, errors.New("the speech model is not there")
		})
		if _, err := p.Search(context.Background(), PlanRequest{To: 20, Count: 1, Min: 5}, Host{}); err == nil {
			t.Fatal("no error")
		}
		rec := ReadSearch(disk, p.Source)
		if rec == nil || rec.Step != StepFailed ||
			!strings.Contains(rec.Error, "the speech model is not there") {
			t.Errorf("the record: %+v", rec)
		}
		if last := rec.Steps[len(rec.Steps)-1]; last.Step != StepFailed || last.To == nil {
			t.Errorf("the last step: %+v", last)
		}
	})
	t.Run("with no speech model", func(t *testing.T) {
		p, _ := searchProject(t, func(dir string) (Recognizer, error) {
			return nil, fmt.Errorf("%w: the speech model folder %s is missing [tokens.txt]", ErrNoSpeechModel, dir)
		})
		if _, err := p.Search(context.Background(), PlanRequest{To: 20, Count: 1, Min: 5}, Host{}); err == nil {
			t.Fatal("no error")
		}
		// The row of the search says it in words, with the settings as
		// the way on, issue #411.
		want := "The speech model is not on this computer. Download it in the settings, under Speech model."
		if rec := ReadSearch(disk, p.Source); rec == nil || rec.Error != want {
			t.Errorf("the record: %+v", rec)
		}
	})
	t.Run("while it finds", func(t *testing.T) {
		p, _ := searchProject(t, nil)
		broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, `{"error": {"message": "out of memory"}}`, http.StatusInternalServerError)
		}))
		defer broken.Close()
		p.Base.LLMURL = broken.URL
		if _, err := p.Search(context.Background(), PlanRequest{To: 20, Count: 1, Min: 5}, Host{}); err == nil {
			t.Fatal("no error")
		}
		rec := ReadSearch(disk, p.Source)
		if rec == nil || rec.Step != StepFailed || !strings.Contains(rec.Error, "out of memory") {
			t.Errorf("the record: %+v", rec)
		}
		// What was heard stays.
		if covered, _ := Coverage(disk, p.Source, p.Base.ASRModel); covered < 19.9 {
			t.Errorf("heard to %.1f", covered)
		}
	})
}

// A render renders its clips one at a time and keeps a record of the ones
// it finished, so one that was cut off carries on with the rest.
//
// On the real disk: ffmpeg renders the shorts.
func TestARenderCarriesOnWithTheClipsItHasNotFinished(t *testing.T) {
	t.Parallel()
	p, _ := searchProject(t, nil)
	plan, err := p.Search(context.Background(), PlanRequest{Count: 1, Min: 5}, Host{})
	if err != nil {
		t.Fatal(err)
	}
	view, err := ReadPlan(disk, plan)
	if err != nil || len(view.Clips) == 0 {
		t.Fatalf("plan: %v", err)
	}
	id := NewRenderID()
	// A render that was cut off after the first clip.
	cut := &JobRecord{ID: id, Kind: JobRender, Plan: plan, Done: []string{view.Clips[0].ID}, Step: StepRendering}
	var turns []string
	turn := func(ctx context.Context, step string, _ func()) (context.Context, func(), error) {
		turns = append(turns, step)
		return ctx, func() {}, nil
	}
	p.Base.Out = t.TempDir()
	shorts := func() int {
		found, _ := filepath.Glob(filepath.Join(p.Base.Out, "*.mp4"))
		return len(found)
	}
	if err := p.RenderJob(context.Background(), id, RenderRequest{Plan: plan}, cut, Host{Turn: turn}); err != nil {
		t.Fatalf("%v %s", err, p.LastError())
	}
	if got := shorts(); got != len(view.Clips)-1 {
		t.Errorf("%d shorts rendered, the %d clips less the one finished before", got, len(view.Clips))
	}
	if strings.Join(turns, " ") != StepRendering {
		t.Errorf("turns %v", turns)
	}
	if len(ReadJobs(disk, p.Source)) != 0 {
		t.Error("a finished render keeps its record")
	}
	timings := ReadTimings(disk, p.Source)
	if len(timings) != 2 || timings[1].Kind != JobRender {
		t.Errorf("timings %+v", timings)
	}

	// And one from the start renders every clip.
	if err := p.RenderJob(context.Background(), NewRenderID(), RenderRequest{Plan: plan}, nil, Host{}); err != nil {
		t.Fatalf("%v %s", err, p.LastError())
	}
	if n := ReadTimings(disk, p.Source)[2].Clips; n != len(view.Clips) || shorts() != len(view.Clips) {
		t.Errorf("rendered %d of %d clips, %d shorts", n, len(view.Clips), shorts())
	}
}

func TestARecordThatIsNotOneIsNoRecord(t *testing.T) {
	fsys, source := afero.NewMemMapFs(), "/home/tim/ep.mp4"
	videoIn(t, fsys, source)
	logs := filepath.Join(WorkDir(source), "logs")
	good := []JobRecord{
		{ID: SearchID, Kind: JobSearch, To: 60, Count: 12, Min: 20, Max: 30, Step: StepHearing},
		{ID: "render-1", Kind: JobRender, Plan: filepath.Join(logs, "clips-0-60.json"), Step: StepRendering},
		{ID: TranscribeID, Kind: JobTranscribe, Step: StepHearing},
		{ID: TranscribePartID, Kind: JobTranscribe, From: 120, To: 154, Step: StepHearing},
		{ID: TranscribeAroundID, Kind: JobTranscribe, From: 117, To: 260, Step: StepHearing},
	}
	for _, r := range good {
		if err := WriteJob(fsys, source, r); err != nil {
			t.Fatal(err)
		}
	}
	bad := map[string]string{
		"render-2.json": `{"id": "render-2", "kind": "render", "plan": "/etc/clips.json", "step": "rendering"}`,
		"render-3.json": `{"id": "render-3", "kind": "render", "plan": "` + filepath.Join(logs, "notes.txt") + `", "step": "rendering"}`,
		"render-4.json": `{"id": "render-5", "kind": "render", "step": "rendering"}`,
		"render-6.json": `{"id": "render-6", "kind": "render", "step": "hearing"}`,
		// An id in capitals. Not Search.json: macOS does not tell that from
		// search.json, and it overwrote the good record on the build runner.
		"Other.json":     `{"id": "Other", "kind": "search", "step": "hearing"}`,
		"other.json":     `{"id": "other", "kind": "search", "step": "hearing"}`,
		"render-7.json":  `not json`,
		"render-11.json": `{"id": "render-11", "kind": "transcribe", "step": "hearing"}`,
		"render-8.json":  `{"id": "render-8", "kind": "upload", "step": "waiting"}`,
		"render-9.json":  `{"id": "render-9", "kind": "render", "step": "done"}`,
		"timings.jsonl":  `{"kind": "search"}`,
		"render-10.json": `{"id": "render-10", "kind": "render", "step": "rendering", "plan": "` + filepath.Join(logs, "clips.json") + `", "clips": ["` + strings.Repeat(`a", "`, 1001) + `"]}`,
	}
	for name, body := range bad {
		if err := afero.WriteFile(fsys, filepath.Join(JobsDir(source), name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := ReadJobs(fsys, source)
	if len(got) != 5 || got[0].ID != SearchID || got[1].ID != "render-1" || got[2].ID != TranscribeAroundID ||
		got[3].ID != TranscribePartID || got[4].ID != TranscribeID {
		t.Errorf("read %+v", got)
	}
	if err := WriteJob(fsys, source, JobRecord{ID: "../out", Kind: JobRender}); err == nil {
		t.Error("a record written outside the jobs folder")
	}
	if err := RemoveJob(fsys, source, "render-1"); err != nil || len(ReadJobs(fsys, source)) != 4 {
		t.Errorf("removed: %v, %d left", err, len(ReadJobs(fsys, source)))
	}
	// The whole video with a part, a part with no end and the stretch
	// around a clip with none, in a video of their own, since their names are the good records' names.
	other := "/home/tim/other.mp4"
	for name, body := range map[string]string{
		"transcribe.json":        `{"id": "transcribe", "kind": "transcribe", "from": 10, "to": 20, "step": "hearing"}`,
		"transcribe-part.json":   `{"id": "transcribe-part", "kind": "transcribe", "from": 10, "step": "hearing"}`,
		"transcribe-around.json": `{"id": "transcribe-around", "kind": "transcribe", "step": "hearing"}`,
	} {
		if err := afero.WriteFile(fsys, filepath.Join(JobsDir(other), name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := ReadJobs(fsys, other); len(got) != 0 {
		t.Errorf("a transcription's part that is not one is read as %+v", got)
	}
}

// A record is read from disk, where anything can be written. Whatever is
// there, reading it never fails the app, and what is read is sane.
func FuzzReadJob(f *testing.F) {
	f.Add([]byte(`{"id": "search", "kind": "search", "to": 60, "count": 12, "step": "hearing"}`))
	f.Add([]byte(`{"id": "render-1", "kind": "render", "plan": "x", "step": "failed", "error": "` + strings.Repeat("é", 600) + `"}`))
	f.Add([]byte(`{"id": "search", "kind": "search", "from": 1e400, "step": "finding"}`))
	fsys := afero.NewMemMapFs()
	source := "/ep.mp4"
	f.Fuzz(func(t *testing.T, body []byte) {
		path := "/record.json"
		if err := afero.WriteFile(fsys, path, body, 0o644); err != nil {
			t.Fatal(err)
		}
		rec, ok := readJob(fsys, source, path)
		if !ok {
			return
		}
		if !jobID.MatchString(rec.ID) || len([]rune(rec.Error)) > reasonLimit || len(rec.Steps) > 100 {
			t.Errorf("read %+v", rec)
		}
		if rec.Kind == JobRender && filepath.Dir(rec.Plan) != filepath.Join(WorkDir(source), "logs") {
			t.Errorf("a render of %s", rec.Plan)
		}
	})
}

// takenBack is a speech model that ends the step it hears in the first time
// it is given audio, the way the app takes the hearing lane back for a
// search that finds.
type takenBack struct {
	take *context.CancelFunc
	fakeRecognizer
}

func (s takenBack) Recognize(samples []float32, rate int) []Token {
	if *s.take != nil {
		(*s.take)()
		*s.take = nil
	}
	return s.fakeRecognizer.Recognize(samples, rate)
}

// A search whose hearing lane is taken back waits for its turn again and
// carries on from what it heard.
//
// On the real disk: ffmpeg reads the episode the search hears.
func TestASearchCarriesOnHearingWhenItGetsTheLaneBack(t *testing.T) {
	t.Parallel()
	var take context.CancelFunc
	var heard int32
	p, asked := searchProject(t, func(string) (Recognizer, error) {
		return takenBack{&take, fakeRecognizer{&heard}}, nil
	})
	var turns []string
	turn := func(ctx context.Context, step string, _ func()) (context.Context, func(), error) {
		turns = append(turns, step)
		stepCtx, cancel := context.WithCancel(ctx)
		if step == StepHearing && len(turns) == 1 {
			take = cancel
		}
		return stepCtx, cancel, nil
	}
	// The whole episode, which is heard to its end without a hold to stop
	// at first.
	if _, err := p.Search(context.Background(), PlanRequest{Count: 1, Min: 5}, Host{Turn: turn}); err != nil {
		t.Fatalf("%v %s", err, p.LastError())
	}
	if got := strings.Join(turns, " "); got != "hearing hearing finding" {
		t.Errorf("turns %s", got)
	}
	if *asked != 1 {
		t.Errorf("the model asked %d times", *asked)
	}
	if _, done := Coverage(disk, p.Source, p.Base.ASRModel); !done {
		t.Error("the transcript was not finished")
	}
}

// Called off by hand, a job's record says so, and keeps the window and the
// numbers it was asked for, so it can be carried on.
func TestAJobCalledOffByHandSaysSo(t *testing.T) {
	fsys, source := afero.NewMemMapFs(), "/home/tim/ep.mp4"
	videoIn(t, fsys, source)
	if err := WriteJob(fsys, source, JobRecord{ID: SearchID, Kind: JobSearch, To: 1800, Count: 12, Min: 20,
		Step: StepHearing, Steps: []StepTime{{Step: StepHearing}}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := StopJob(fsys, source, SearchID); err != nil {
		t.Fatal(err)
	}
	rec := ReadSearch(fsys, source)
	if rec == nil || rec.Step != StepStopped || rec.To != 1800 || rec.Count != 12 {
		t.Fatalf("the record: %+v", rec)
	}
	if rec.Steps[0].To == nil {
		t.Error("the step it was in did not end")
	}
	if _, _, err := StopJob(fsys, source, "render-9"); err != nil {
		t.Errorf("a job with no record: %v", err)
	}
}

// counting is a speech model that counts the seconds of audio it is given.
type counting struct {
	seconds *float64
	fakeRecognizer
}

func (c counting) Recognize(samples []float32, rate int) []Token {
	*c.seconds += float64(len(samples)) / float64(rate)
	return c.fakeRecognizer.Recognize(samples, rate)
}

// A search of a later window hears its window, not the episode from the
// start or from where the transcript ends, and says how long is left until
// the end of what it hears, not until the end of the episode. Tim saw a
// search of the half hour after a half hour already heard say almost six
// minutes left.
//
// On the real disk: ffmpeg reads the episode the search hears.
func TestASearchOfALaterWindowHearsOnlyWhatIsNew(t *testing.T) {
	t.Parallel()
	var heard int32
	seconds := 0.0
	p, _ := searchProject(t, func(string) (Recognizer, error) {
		return counting{&seconds, fakeRecognizer{&heard}}, nil
	})
	if _, err := p.Search(context.Background(), PlanRequest{To: 15, Count: 1, Min: 5}, Host{}); err != nil {
		t.Fatalf("%v %s", err, p.LastError())
	}
	first := seconds
	if first > 15+hearingPad+0.1 {
		t.Errorf("the first window of 15 s heard %.1f s", first)
	}
	var lefts []float64
	p.engine.Log.SetSink(func(ev runlog.Event) {
		if ev.Kind == runlog.EventProgress && ev.Stage == "" && ev.Covered > 0 {
			lefts = append(lefts, ev.Remaining)
		}
	})
	seconds = 0
	if _, err := p.Search(context.Background(), PlanRequest{From: 20, To: 30, Count: 1, Min: 5}, Host{}); err != nil {
		t.Fatalf("%v %s", err, p.LastError())
	}
	if seconds > 10+2*hearingPad+0.1 {
		t.Errorf("a window from 20 to 30 heard %.1f s", seconds)
	}
	if gaps := Unheard(disk, p.Source, p.Base.ASRModel, timed.Window{Start: 0, End: 30}); len(gaps) != 1 || gaps[0] != (timed.Window{Start: 15, End: 20}) {
		t.Errorf("unheard %v, want only what no search asked for", gaps)
	}
	t.Logf("heard %.1f s, then %.1f s, time left said %v", first, seconds, lefts)
}

// Captions switched off in the captions column render a short without any:
// no caption file is made for it, and the short is there.
//
// On the real disk: ffmpeg renders the short.
func TestAShortRendersWithoutCaptionsWhenTheyAreOff(t *testing.T) {
	t.Parallel()
	p, _ := searchProject(t, nil)
	plan, err := p.Search(context.Background(), PlanRequest{Count: 1, Min: 5}, Host{})
	if err != nil {
		t.Fatal(err)
	}
	if err := SetCaptionStyle(disk, plan, map[string]any{"text": false}, nil); err != nil {
		t.Fatal(err)
	}
	p.Base.Out = t.TempDir()
	if err := p.Render(context.Background(), RenderRequest{Plan: plan}); err != nil {
		t.Fatalf("%v %s", err, p.LastError())
	}
	if shorts, _ := filepath.Glob(filepath.Join(p.Base.Out, "*.mp4")); len(shorts) == 0 {
		t.Fatal("no short")
	}
	if made, _ := filepath.Glob(filepath.Join(p.CaptionsDir(), "*.ass")); len(made) != 0 {
		t.Errorf("captions were made for a short without them: %v", made)
	}
}

// A panic while a job hears gives the lane of hearing back. The queue
// recovers the panic and fails the job, but a lane held for good would
// leave every later search waiting for a turn that never comes.
func TestAPanicWhileHearingGivesTheLaneBack(t *testing.T) {
	t.Parallel()
	p, _ := searchProject(t, func(string) (Recognizer, error) {
		panic("the speech model broke")
	})
	held := 0
	turn := func(ctx context.Context, step string, _ func()) (context.Context, func(), error) {
		held++
		stepCtx, cancel := context.WithCancel(ctx)
		return stepCtx, func() { held--; cancel() }, nil
	}
	func() {
		defer func() { _ = recover() }()
		_, _ = p.Search(context.Background(), PlanRequest{Count: 1, Min: 5}, Host{Turn: turn})
	}()
	if held != 0 {
		t.Errorf("%d lanes still held after the panic", held)
	}
}

// A render that fails leaves the short there was before it, and no half of
// the new one. ffmpeg here writes a few bytes where it was told to and
// fails, the way a render cut off halfway leaves a file behind.
//
// On the real disk: ffmpeg renders the short, and a script in its place is run.
func TestARenderThatFailsKeepsTheShortBefore(t *testing.T) {
	t.Parallel()
	p, _ := searchProject(t, nil)
	plan, err := p.Search(context.Background(), PlanRequest{Count: 1, Min: 5}, Host{})
	if err != nil {
		t.Fatal(err)
	}
	p.Base.Out = t.TempDir()
	if err := p.Render(context.Background(), RenderRequest{Plan: plan}); err != nil {
		t.Fatalf("%v %s", err, p.LastError())
	}
	shorts, _ := filepath.Glob(filepath.Join(p.Base.Out, "*.mp4"))
	if len(shorts) != 1 {
		t.Fatalf("shorts %v", shorts)
	}
	before, err := os.ReadFile(shorts[0])
	if err != nil {
		t.Fatal(err)
	}

	// Every other call goes to the real ffmpeg. The render is the one call
	// that asks for +faststart.
	broken := filepath.Join(t.TempDir(), "ffmpeg")
	script := "#!/bin/sh\n" +
		"for a in \"$@\"; do last=$a; done\n" +
		"case \" $* \" in *\" +faststart \"*) printf half > \"$last\"; exit 1 ;; esac\n" +
		"exec '" + p.Engine().FFmpeg + "' \"$@\"\n"
	if err := standin.Write(broken, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	p.Engine().FFmpeg = broken
	if err := p.Render(context.Background(), RenderRequest{Plan: plan}); err == nil {
		t.Fatal("the render did not fail")
	}
	after, err := os.ReadFile(shorts[0])
	if err != nil {
		t.Fatalf("the short before is gone: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Error("the short before was overwritten")
	}
	if left, _ := filepath.Glob(filepath.Join(p.Base.Out, "*")); len(left) != 1 {
		t.Errorf("left in the folder: %v", left)
	}
}

// The plan a search says it wrote is the plan it wrote, whatever the
// window's edges. Run is handed the window as text to the millisecond and
// names the plan from that, so an edge a hair under a whole second was
// named one second apart on either side, and the search answered with a
// plan that was not there.
func TestAPlanIsWhereTheSearchSaysItIs(t *testing.T) {
	t.Parallel()
	p, _ := searchProject(t, nil)
	plan, err := p.Search(context.Background(), PlanRequest{From: 9.9996, To: 39.9996, Count: 1, Min: 5}, Host{})
	if err != nil {
		t.Fatalf("%v %s", err, p.LastError())
	}
	if !fileio.IsFile(p.Files, plan) {
		made, _ := afero.Glob(p.Files, filepath.Join(p.LogsDir(), "clips-*.json"))
		t.Fatalf("the search answered %s, and wrote %v", filepath.Base(plan), made)
	}
}

// A search the app closes on is interrupted, from the moment it is asked
// for. Its record is what says so after a restart, so it is written
// before anything the search does can be cut off: the pass of a window to
// the episode's end asks ffmpeg for its length, and a search the closing
// cancelled there left no record, and nothing to say it had been asked
// for. The walk searching.mjs found it, Search pressed and the app closed.
//
// On the real disk: ffmpeg is asked how long the episode is.
func TestASearchCutOffBeforeItBeginsIsInterrupted(t *testing.T) {
	t.Parallel()
	for _, req := range []PlanRequest{
		{From: 5, To: 25, Count: 1, Min: 5},
		{From: 5, Count: 2, Min: 5},
		{Count: 1, Min: 5, Pass: 0},
	} {
		p, _ := searchProject(t, nil)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := p.Search(ctx, req, Host{})
		if !errors.Is(err, ErrCancelled) {
			t.Errorf("%+v: a search cut off says %v", req, err)
		}
		rec := ReadSearch(disk, p.Source)
		if rec == nil {
			t.Errorf("%+v: a search cut off before it began left no record", req)
			continue
		}
		if rec.Step == StepFailed || rec.From != req.From || rec.To != req.To || rec.Count != req.Count {
			t.Errorf("%+v: the record says %+v", req, rec)
		}
	}
}

// Transcribe whole video hears what no search heard, to the end of the
// episode, and finds nothing: it takes turns to hear and no other, and
// leaves no record once it is done.
//
// On the real disk: ffmpeg reads the episode the transcription hears.
func TestATranscriptionHearsTheWholeEpisodeAndNothingElse(t *testing.T) {
	t.Parallel()
	p, asked := searchProject(t, nil)
	if _, err := p.Search(context.Background(), PlanRequest{From: 5, To: 15, Count: 1, Min: 5}, Host{}); err != nil {
		t.Fatalf("%v %s", err, p.LastError())
	}
	plans := p.Plans()
	var turns []string
	turn := func(ctx context.Context, step string, _ func()) (context.Context, func(), error) {
		turns = append(turns, step)
		if rec := ReadJobs(disk, p.Source); len(rec) != 1 || rec[0].ID != TranscribeID || rec[0].Step != StepWaiting {
			t.Errorf("waiting for %s, the records say %+v", step, rec)
		}
		return ctx, func() {}, nil
	}
	if err := p.TranscribeJob(context.Background(), timed.Window{}, false, Host{Turn: turn}); err != nil {
		t.Fatalf("%v %s", err, p.LastError())
	}
	if _, done := Coverage(disk, p.Source, p.Base.ASRModel); !done {
		t.Errorf("the transcript was not finished, heard %v", HeardParts(disk, p.Source, p.Base.ASRModel))
	}
	if strings.Join(turns, " ") != "hearing" || *asked != 1 || len(p.Plans()) != len(plans) {
		t.Errorf("turns %v, the model asked %d times, plans %v then %v", turns, *asked, plans, p.Plans())
	}
	if rec := ReadJobs(disk, p.Source); len(rec) != 0 {
		t.Errorf("a finished transcription keeps %+v", rec)
	}
	// Heard to the end, there is nothing left to wait for.
	turns = nil
	if err := p.TranscribeJob(context.Background(), timed.Window{}, false, Host{Turn: turn}); err != nil || len(turns) != 0 {
		t.Errorf("again: %v, turns %v", err, turns)
	}
}

// A transcription of a part hears that part and no more, and keeps the
// part in its record, so one carried on hears the same part. It is how a
// clip dragged out over a part nobody heard gets its words, issue #745.
//
// On the real disk: ffmpeg reads the episode the transcription hears.
func TestATranscriptionOfAPartHearsThatPart(t *testing.T) {
	t.Parallel()
	p, asked := searchProject(t, nil)
	part := timed.Window{Start: 10, End: 20}
	var turns []string
	turn := func(ctx context.Context, step string, _ func()) (context.Context, func(), error) {
		turns = append(turns, step)
		if rec := ReadJobs(disk, p.Source); len(rec) != 1 || rec[0].Hears() != HearsPart ||
			rec[0].Part() != part {
			t.Errorf("waiting for %s, the records say %+v", step, rec)
		}
		return ctx, func() {}, nil
	}
	if err := p.TranscribeJob(context.Background(), part, false, Host{Turn: turn}); err != nil {
		t.Fatalf("%v %s", err, p.LastError())
	}
	if gaps := Unheard(disk, p.Source, p.Base.ASRModel, part); len(gaps) != 0 {
		t.Errorf("the part left %v unheard", gaps)
	}
	heard := HeardParts(disk, p.Source, p.Base.ASRModel)
	if len(heard) == 0 || heard[0][0] > 10 || heard[0][0] < 5 || heard[len(heard)-1][1] > 25 {
		t.Errorf("hearing 10 to 20 s heard %v", heard)
	}
	if strings.Join(turns, " ") != "hearing" || *asked != 0 {
		t.Errorf("turns %v, the model asked %d times", turns, *asked)
	}
	if rec := ReadJobs(disk, p.Source); len(rec) != 0 {
		t.Errorf("a finished transcription keeps %+v", rec)
	}
}

// The engine alone says what step a job is in, and the program running
// the job hears every record it writes, in order, issue #606. A job says
// it waits only when its Turn says so: news that a turn it no longer
// holds waits, or a turn taken back as it was given, never writes a step
// over the one it is in. Done, it is in no step.
func TestTheEngineAloneSaysWhatStepAJobIsIn(t *testing.T) {
	fsys := afero.NewMemMapFs()
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(fsys))
	var told []JobRecord
	p := addedProject(t, e, "/videos/talk.mp4", DefaultOptions())
	videoIn(t, fsys, p.Source)
	steps := func() string {
		var out []string
		for _, rec := range told {
			out = append(out, rec.Step)
		}
		return strings.Join(out, " ")
	}

	ctx := context.Background()
	var waits func()
	given := func(_ context.Context, _ string, w func()) (context.Context, func(), error) {
		waits = w
		return ctx, func() {}, nil
	}
	takenBack, takeBack := context.WithCancel(ctx)
	takeBack()
	asGiven := func(context.Context, string, func()) (context.Context, func(), error) {
		return takenBack, func() {}, nil
	}
	turn := given
	j := p.startJob(JobRecord{ID: SearchID, Kind: JobSearch, To: 60}, Host{
		Turn: func(ctx context.Context, step string, w func()) (context.Context, func(), error) {
			return turn(ctx, step, w)
		},
		Changed: func(rec JobRecord) { told = append(told, rec) },
	})
	if _, _, err := j.turn(ctx, StepHearing); err != nil {
		t.Fatal(err)
	}
	hearing := waits
	// Taken back while it hears, it waits at once.
	hearing()
	// Given and taken back at the same moment, it goes on waiting.
	turn = asGiven
	if _, _, err := j.turn(ctx, StepHearing); err != nil {
		t.Fatal(err)
	}
	turn = given
	// News of the first turn, which it no longer holds, changes nothing.
	hearing()
	if got := steps(); got != "waiting hearing waiting" {
		t.Errorf("heard and taken back, the job said %q", got)
	}

	// Given at once, it goes from hearing on to finding with no wait.
	told = nil
	if _, _, err := j.turn(ctx, StepHearing); err != nil {
		t.Fatal(err)
	}
	if _, _, err := j.turn(ctx, StepFinding); err != nil {
		t.Fatal(err)
	}
	if got := steps(); got != "hearing finding" {
		t.Errorf("given its turns at once, the job said %q", got)
	}
	if rec := ReadSearch(fsys, p.Source); rec == nil || rec.Step != StepFinding {
		t.Errorf("finding, the record on disk is %+v", rec)
	}

	var err error
	j.end(&err)
	waits()
	if got := steps(); got != "hearing finding " {
		t.Errorf("done, the job said %q", got)
	}
	if rec := ReadSearch(fsys, p.Source); rec != nil {
		t.Errorf("done, the record on disk is %+v", rec)
	}
	// Each record told is the record as it was then, not one the job went
	// on writing to.
	if n := len(told[0].Steps); n != 4 || told[0].Steps[n-1].To != nil {
		t.Errorf("hearing, the job was told with the steps %+v", told[0].Steps)
	}
}

// A Turn says a job waits on the goroutine of whoever took its turn,
// while the job goes on to its next step on its own. The record the
// program hears last is the record on disk, however the two meet.
func TestAJobHearsItWaitsFromAnotherGoroutine(t *testing.T) {
	fsys := afero.NewMemMapFs()
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(fsys))
	var mu sync.Mutex
	var last JobRecord
	p := addedProject(t, e, "/videos/talk.mp4", DefaultOptions())
	videoIn(t, fsys, p.Source)
	ctx := context.Background()
	var wg sync.WaitGroup
	takes := func(_ context.Context, _ string, waits func()) (context.Context, func(), error) {
		wg.Go(waits)
		return ctx, func() {}, nil
	}
	j := p.startJob(JobRecord{ID: TranscribeID, Kind: JobTranscribe}, Host{Turn: takes, Changed: func(rec JobRecord) {
		mu.Lock()
		last = rec
		mu.Unlock()
	}})
	for range 50 {
		if _, _, err := j.turn(ctx, StepHearing); err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
	recs := ReadJobs(fsys, p.Source)
	mu.Lock()
	defer mu.Unlock()
	if len(recs) != 1 || recs[0].Step != last.Step || len(recs[0].Steps) != len(last.Steps) {
		t.Errorf("the record on disk is %+v, the last one heard %+v", recs, last)
	}
}

// videoIn puts a few bytes where a video is, in memory, so the folder it
// lies in is there and its work folder can be made, see MakeDir.
func videoIn(t *testing.T, fsys afero.Fs, source string) {
	t.Helper()
	if err := afero.WriteFile(fsys, source, []byte("not really a video"), 0o644); err != nil {
		t.Fatal(err)
	}
	added(t, fsys, source)
}

// A video whose folder was renamed or taken away while the app was closed
// is searched, the way a job of it carried on would be. The search fails,
// and leaves no folder behind: its record, its logs and its plan are made
// only beside a video that is there, see MakeDir. The record was written
// first, and made the folder again under its old name, so it could not be
// renamed back and the video was taken for one deleted outside the app.
func TestASearchOfAVideoWhoseFolderIsGoneMakesNoFolder(t *testing.T) {
	t.Parallel()
	fsys := afero.NewMemMapFs()
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(fsys))
	source := "/home/tim/videos/Season 1/ep.mp4"
	if err := fsys.MkdirAll("/home/tim/videos", 0o755); err != nil {
		t.Fatal(err)
	}
	p := NewProject(e, source, DefaultOptions())
	if _, err := p.Search(context.Background(), PlanRequest{From: 0, To: 60, Count: 1, Min: 1, Max: 30}, Host{}); err == nil {
		t.Error("the search of a video whose folder is gone did not fail")
	}
	if _, err := fsys.Stat(filepath.Dir(source)); err == nil {
		t.Errorf("the search made %s again", filepath.Dir(source))
	}
}
