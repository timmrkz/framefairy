package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/spf13/afero"

	"framefairy/engine/fileio"
	"framefairy/engine/runlog"
	"framefairy/engine/timed"
)

// ---------------------------------------------------------------------------
// Jobs and their records
//
// A job is one piece of work a person started, or the app started for
// them: a search, which is hearing and then finding, or a render. Each keeps
// one record in the episode's work folder, in jobs/, written every time it
// goes from one step to the next. The record is the only place the job's
// state is kept, so an app that starts reads what every job was doing when
// it last ran: a record in a running step is a job that was cut off by the
// app closing or the machine going off. See docs/JOBS.md.
//
// A job that is done or called off has no record. What it made is in the
// transcript, the plans and the shorts. Being called off is the app's to
// clear, where the hand is: the engine only sees its context end, which the
// app closing does too, and that one leaves the record as it was.
//
// Each step leaves something that stays however the job ends: the
// transcript as far as it was heard, the clips as they land, the shorts
// that were finished. Carrying on starts from there.
// ---------------------------------------------------------------------------

// The steps a job goes through.
const (
	StepWaiting   = "waiting"
	StepHearing   = "hearing"
	StepFinding   = "finding"
	StepRendering = "rendering"
	// StepFraming is a clip made by hand having its crop placed, see
	// MakeClip. A search frames its clips in its finding step.
	StepFraming = "framing"
	// StepFitting is a clip of a search's answer well off the length, held
	// back while the model is asked for it again, see fit.
	StepFitting = "fitting"
	StepFailed  = "failed"
	// StepStopped is a job called off by hand, see StopJob.
	StepStopped = "stopped"
)

// The kinds of job.
const (
	JobSearch = "search"
	JobRender = "render"
	// JobClip is a clip made by hand, see MakeClip.
	JobClip = "clip"
	// JobTranscribe is the episode heard with no search after: the whole
	// of it to its end, a part of a clip not heard yet, or the stretch
	// kept heard around a clip, see TranscribeJob and Hears.
	JobTranscribe = "transcribe"
)

// SearchID is the id of an episode's search. An episode has one search at
// a time, and a new one takes the place of the last.
const SearchID = "search"

// The ids of an episode's transcriptions, one of each at a time, see
// Hears. TranscribeID hears the whole episode to its end.
// TranscribePartID hears a part of a clip not heard yet, which an edit
// brought in, and somebody waits on it. TranscribeAroundID hears the
// stretch kept heard around a clip, ahead of an edge dragged out, see
// ClipAround. Each has a record of its own, so they run side by side, and
// the app's lanes say which hears first.
const (
	TranscribeID       = "transcribe"
	TranscribePartID   = "transcribe-part"
	TranscribeAroundID = "transcribe-around"
)

// What a transcription hears, by its record, see Hears.
type Hearing int

const (
	// HearsNothing is a record of a job that is no transcription.
	HearsNothing Hearing = iota
	HearsWhole
	HearsPart
	HearsAround
)

// Hears says what the transcription of this record hears. It is the one
// place that tells them apart.
func (r JobRecord) Hears() Hearing {
	switch {
	case r.Kind != JobTranscribe:
		return HearsNothing
	case r.ID == TranscribeAroundID:
		return HearsAround
	case r.To > 0:
		return HearsPart
	}
	return HearsWhole
}

// TranscribeRecord is the record a transcription of part starts with: the
// whole episode for a part with no end, otherwise a part of a clip, or
// with around the stretch around a clip.
func TranscribeRecord(part timed.Window, around bool) JobRecord {
	r := JobRecord{ID: TranscribeID, Kind: JobTranscribe}
	if part.End > 0 {
		r.ID, r.From, r.To = TranscribePartID, part.Start, part.End
		if around {
			r.ID = TranscribeAroundID
		}
	}
	return r
}

// JobRecord is what the work folder keeps about a job.
type JobRecord struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`

	// A search: the window, To 0 for the end of the episode, and the
	// numbers it asks for. A transcription: the part it hears, the same.
	From   float64 `json:"from,omitempty"`
	To     float64 `json:"to,omitempty"`
	Count  int     `json:"count,omitempty"`
	Min    float64 `json:"min,omitempty"`
	Max    float64 `json:"max,omitempty"`
	Replan bool    `json:"replan,omitempty"`
	// Pass is which search of its window a search is, so one carried on
	// writes to the plan it began, see PlanRequest.Pass.
	Pass int `json:"pass,omitempty"`
	// Silent is a search done that found no speech in its window, so
	// nothing to make a clip from, see ErrNoSpeech and EndedSilent.
	Silent bool `json:"silent,omitempty"`

	// A render: the plan, its clips, empty for all of them, and the clips
	// finished so far.
	Plan    string   `json:"plan,omitempty"`
	Clips   []string `json:"clips,omitempty"`
	Preview bool     `json:"preview,omitempty"`
	Done    []string `json:"done,omitempty"`

	// A clip made by hand: the moment I or O was pressed at, whether it
	// was O, and the id of the clip in the clips made by hand, given when
	// it was asked for, see NextHandClipID.
	At       float64 `json:"at,omitempty"`
	Backward bool    `json:"backward,omitempty"`
	ClipID   string  `json:"clipId,omitempty"`

	Step  string    `json:"step"`
	Error string    `json:"error,omitempty"`
	Asked time.Time `json:"asked"`
	// Steps is when each step began and ended, in the order they came.
	// The last one has no end while it runs.
	Steps []StepTime `json:"steps"`
}

// StepTime is one step of a job and how long it took.
type StepTime struct {
	Step string     `json:"step"`
	From time.Time  `json:"from"`
	To   *time.Time `json:"to,omitempty"`
}

// Request is what a search asks for.
func (r JobRecord) Request() PlanRequest {
	return PlanRequest{From: r.From, To: r.To, Count: r.Count, Min: r.Min, Max: r.Max, Replan: r.Replan,
		Pass: r.Pass}
}

// planName is the name of the plan file a search writes, see PassName,
// for an episode duration seconds long.
func (r JobRecord) planName(duration float64) string {
	return PassName(searchWindow(r.From, r.To, r.Pass, duration), r.Pass)
}

// PlanPath is the plan the search of this record writes, for the episode
// at source, duration seconds long.
func (r JobRecord) PlanPath(source string, duration float64) string {
	return filepath.Join(LogsDir(source), r.planName(duration))
}

// Clip is what a clip made by hand asks for.
func (r JobRecord) Clip() ClipRequest {
	return ClipRequest{At: r.At, Backward: r.Backward, ID: r.ClipID}
}

// Part is the part of the episode a transcription hears, with no end for
// the whole episode to its end, see TranscribeJob.
func (r JobRecord) Part() timed.Window {
	return timed.Window{Start: r.From, End: r.To}
}

// Underway is the clip a job kept in this record had on the way, so a job
// asked for or read back from its record shows its clip where it would
// have appeared, where it is guessed to lie for clips as long as longest,
// see ClipRequest.guess. Only a clip made by hand has one: a search's
// clips on the way are either in its plan or not proposed yet.
func (r JobRecord) Underway(longest float64) []runlog.Underway {
	if r.Kind != JobClip {
		return nil
	}
	start, end := r.Clip().guess(longest)
	return []runlog.Underway{{N: 1, Start: start, End: end, Step: r.Step, Clip: r.Clip().Key()}}
}

// Render is what a render asks for, less the clips it has finished.
func (r JobRecord) Render() RenderRequest {
	return RenderRequest{Plan: r.Plan, Clips: r.Clips, Preview: r.Preview}
}

// JobsDir is where an episode's jobs keep their records.
func JobsDir(source string) string {
	return filepath.Join(WorkDir(source), "jobs")
}

// jobID is what an id may be. It names a file, and it is read back from
// disk, so it is held to something that cannot be a path.
var jobID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// reasonLimit is the most of a reason a record keeps. A reason is one line
// said to a person, and a record is read every time the app starts.
const reasonLimit = 500

// recordLimit is the most a record may weigh. A record holds a few numbers
// and a reason, and it is read every time the app starts.
const recordLimit = 64 << 10

// NewRenderID is a new id for a render.
func NewRenderID() string {
	return fmt.Sprintf("render-%d", time.Now().UnixNano())
}

// WriteJob writes a job's record, all at once.
func WriteJob(fsys afero.Fs, source string, rec JobRecord) error {
	if !jobID.MatchString(rec.ID) {
		return fmt.Errorf("%q is no job id", rec.ID)
	}
	if err := MakeDir(fsys, JobsDir(source)); err != nil {
		return err
	}
	body, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return fileio.WriteAtomic(fsys, filepath.Join(JobsDir(source), rec.ID+".json"), body)
}

// RemoveJob takes a job's record away. A job that has none is fine.
func RemoveJob(fsys afero.Fs, source, id string) error {
	if !jobID.MatchString(id) {
		return nil
	}
	err := fsys.Remove(filepath.Join(JobsDir(source), id+".json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// ReadJobs gives the records of an episode's jobs, the search first and
// the renders in the order they were asked for. Every file is read as
// untrusted: one that is not a record of this episode is no record.
func ReadJobs(fsys afero.Fs, source string) []JobRecord {
	entries, err := afero.ReadDir(fsys, JobsDir(source))
	if err != nil {
		return nil
	}
	var out []JobRecord
	for _, e := range entries {
		name := e.Name()
		id := strings.TrimSuffix(name, ".json")
		if !e.Mode().IsRegular() || id == name || !jobID.MatchString(id) {
			continue
		}
		if rec, ok := readJob(fsys, source, filepath.Join(JobsDir(source), name)); ok && rec.ID == id {
			out = append(out, rec)
		}
	}
	slices.SortStableFunc(out, func(a, b JobRecord) int {
		if (a.Kind == JobSearch) != (b.Kind == JobSearch) {
			if a.Kind == JobSearch {
				return -1
			}
			return 1
		}
		return a.Asked.Compare(b.Asked)
	})
	return out
}

// StopJob marks a job's record as called off by hand, once the job has
// stopped. What it did stays and it can be carried on, so it says so where
// its work was, the same way a job cut off by the app closing does, see
// docs/JOBS.md. It gives the record it wrote, or tried to, so the app
// tells the window the same record. A job with no record is left alone,
// and it gives false.
func StopJob(fsys afero.Fs, source, id string) (JobRecord, bool, error) {
	for _, rec := range ReadJobs(fsys, source) {
		if rec.ID == id {
			stopped := rec.Stopped(time.Now())
			return stopped, true, WriteJob(fsys, source, stopped)
		}
	}
	return JobRecord{}, false, nil
}

// Stopped is the record of a job called off by hand at now: the step it
// was in ends, and it is stopped. StopJob writes it, and the app tells the
// window it, see docs/JOBS.md.
func (r JobRecord) Stopped(now time.Time) JobRecord {
	r.Steps = slices.Clone(r.Steps)
	if n := len(r.Steps); n > 0 && r.Steps[n-1].To == nil {
		r.Steps[n-1].To = &now
	}
	r.Step = StepStopped
	r.Steps = append(r.Steps, StepTime{Step: StepStopped, From: now, To: &now})
	return r
}

// ReadSearch gives the record of the episode's search, or nil when it has
// none.
func ReadSearch(fsys afero.Fs, source string) *JobRecord {
	rec, ok := readJob(fsys, source, filepath.Join(JobsDir(source), SearchID+".json"))
	if !ok || rec.ID != SearchID {
		return nil
	}
	return &rec
}

func readJob(fsys afero.Fs, source, path string) (JobRecord, bool) {
	info, err := fileio.LstatIn(fsys, path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > recordLimit {
		return JobRecord{}, false
	}
	body, err := afero.ReadFile(fsys, path)
	if err != nil {
		return JobRecord{}, false
	}
	var rec JobRecord
	if json.Unmarshal(body, &rec) != nil || !saneJob(source, &rec) {
		return JobRecord{}, false
	}
	return rec, true
}

// saneJob checks a record read from disk and trims what it may say.
func saneJob(source string, r *JobRecord) bool {
	if !jobID.MatchString(r.ID) {
		return false
	}
	switch r.Step {
	case StepWaiting, StepHearing, StepFinding, StepFraming, StepRendering, StepFailed, StepStopped:
	default:
		return false
	}
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 }
	switch r.Kind {
	case JobSearch:
		if r.ID != SearchID || !finite(r.From) || !finite(r.To) || (r.To > 0 && r.To <= r.From) ||
			r.Count < 0 || r.Count > 1000 || !finite(r.Min) || !finite(r.Max) || r.Step == StepRendering ||
			r.Step == StepFraming {
			return false
		}
	case JobRender:
		// The plan is one of this episode's, by name and by where it is.
		if r.ID == SearchID || r.ID == TranscribeID || r.ID == TranscribePartID || r.ID == TranscribeAroundID ||
			filepath.Dir(r.Plan) != filepath.Join(WorkDir(source), "logs") ||
			!IsPlanFile(r.Plan) || len(r.Clips) > 1000 || len(r.Done) > 1000 ||
			r.Step == StepHearing || r.Step == StepFinding || r.Step == StepFraming {
			return false
		}
	case JobTranscribe:
		// The whole episode has no part, a part has an end after its start,
		// and the record is the one TranscribeRecord makes.
		if r.ID != TranscribeRecord(r.Part(), r.ID == TranscribeAroundID).ID || !finite(r.From) || !finite(r.To) ||
			r.From < 0 || r.To < 0 || (r.To > 0 && r.To <= r.From) || (r.To == 0 && r.From != 0) ||
			r.Step == StepFinding || r.Step == StepFraming || r.Step == StepRendering {
			return false
		}
	case JobClip:
		if !strings.HasPrefix(r.ID, "clip-") || !finite(r.At) || r.At > MaxEpisodeSeconds ||
			r.Step == StepFinding || r.Step == StepRendering {
			return false
		}
	default:
		return false
	}
	r.Error = strings.TrimSpace(r.Error)
	if runes := []rune(r.Error); len(runes) > reasonLimit {
		r.Error = string(runes[:reasonLimit])
	}
	if len(r.Steps) > 100 {
		r.Steps = r.Steps[len(r.Steps)-100:]
	}
	return true
}

// Turn waits until the job may start a step: the step's lane is free.
// Hearing, finding and rendering each have a lane, see docs/JOBS.md. The
// engine asks before every step. It is given the context the step runs in,
// which the app may end to take the lane back before the job is over, and
// a function that lets the lane go. nil runs every step at once, which is
// what the command line and the tests do.
//
// A job that goes on from hearing to its next step asks for that step
// while it still holds the hearing lane, and lets the lane go after, so
// nothing that waits to hear has its turn in between. A Turn lets go of
// the lane the job holds as soon as the ask for the next has its place,
// and the job's own letting go is then nothing. Let go first, the whole
// video heard for a moment between a search's hearing and its finding,
// and its frame on the range picker lit up and went dim again, Tim's
// report of 25 October, 14.33.
//
// waits is how the job hears that it waits for its turn: its ask found the
// lane taken, or its turn was taken back. The engine then writes that the
// job waits, so the record, and the window that is told it, say so the
// moment it happens. A Turn calls it before whoever took the turn has it,
// on whatever goroutine that is.
type Turn func(ctx context.Context, step string, waits func()) (context.Context, func(), error)

// Host is how the program a job runs in takes part in it. Turn hands the
// job its turns, and Changed is told every record the job writes, in the
// order it writes them, and the record of the job once it is done, which
// is in no step and no longer on disk. The app keeps what Changed is told
// as the job the window sees, so the engine alone says what step a job is
// in, see docs/JOBS.md. Changed is called on whatever goroutine wrote the
// record, one at a time, and should return quickly. Both belong to one
// job, so a record never has to say which job it is of. The zero Host runs
// every step at once and tells nobody, which is what the command line and
// the tests do.
type Host struct {
	Turn    Turn
	Changed func(JobRecord)
}

// job keeps a running job's record. It is the only writer of the record
// while the job runs, the step included, see docs/JOBS.md. mu is held
// for every change to rec, because a Turn may say the job waits from
// another goroutine.
type job struct {
	p    *Project
	host Host

	mu  sync.Mutex
	rec JobRecord
	// turns counts the turns the job has asked for, so news that one of
	// them waits is never news about a later one.
	turns int
	// over is set once the job has ended, after which nothing is written.
	over bool
}

func (p *Project) startJob(rec JobRecord, host Host) *job {
	now := time.Now()
	rec.Asked = now
	rec.Step = StepWaiting
	rec.Steps = []StepTime{{Step: StepWaiting, From: now}}
	j := &job{p: p, host: host, rec: rec}
	j.mu.Lock()
	j.writeLocked()
	j.mu.Unlock()
	return j
}

// writeLocked writes the record and tells the program running the job,
// see Host. j.mu is held, so the program hears the record in
// the order it was written.
func (j *job) writeLocked() {
	if err := WriteJob(j.p.Files, j.p.Source, j.rec); err != nil {
		j.p.engine.Log.Warn("could not note the %s: %s", j.rec.Kind, err)
	}
	j.changedLocked()
}

func (j *job) changedLocked() {
	if tell := j.host.Changed; tell != nil {
		rec := j.rec
		rec.Steps, rec.Done, rec.Clips = slices.Clone(rec.Steps), slices.Clone(rec.Done), slices.Clone(rec.Clips)
		tell(rec)
	}
}

// note changes the record and writes it.
func (j *job) note(change func(*JobRecord)) {
	j.mu.Lock()
	defer j.mu.Unlock()
	change(&j.rec)
	j.writeLocked()
}

// stepLocked ends the step the job is in and starts the next.
func (j *job) stepLocked(name string) {
	now := time.Now()
	if n := len(j.rec.Steps); n > 0 && j.rec.Steps[n-1].To == nil {
		j.rec.Steps[n-1].To = &now
	}
	j.rec.Step = name
	j.rec.Steps = append(j.rec.Steps, StepTime{Step: name, From: now})
	j.writeLocked()
}

// turn waits for the lane of a step and then starts it. It gives the
// context the step runs in and what lets the lane go again. The job says
// it waits only when it does, when the Turn says so, so a search that goes
// from hearing on to finding at once is never seen waiting in between.
func (j *job) turn(ctx context.Context, step string) (context.Context, func(), error) {
	// Stopped as the last step ended, it stays in that step.
	if ctx.Err() != nil {
		return nil, nil, ErrCancelled
	}
	stepCtx, release := ctx, func() {}
	if turn := j.host.Turn; turn != nil {
		j.mu.Lock()
		j.turns++
		mine := j.turns
		j.mu.Unlock()
		waits := func() {
			j.mu.Lock()
			defer j.mu.Unlock()
			// News of a turn before this one, of a job over or called off,
			// or of a job that already says it waits, changes nothing.
			if j.turns == mine && !j.over && ctx.Err() == nil && j.rec.Step != StepWaiting {
				j.stepLocked(StepWaiting)
			}
		}
		var err error
		stepCtx, release, err = turn(ctx, step, waits)
		if err != nil {
			if ctx.Err() != nil {
				return nil, nil, ErrCancelled
			}
			return nil, nil, err
		}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	// A turn taken back as it was given waits, and waits said so. The
	// look and the step are under the lock waits takes, and the turn's
	// context ends before waits is called, so the step is never written
	// over the news that it waits.
	if stepCtx.Err() == nil {
		j.stepLocked(step)
	}
	return stepCtx, release, nil
}

// end writes down how the job ended. Done, it adds its timings to the
// episode's and takes its record away. Failed, the record says why.
// Stopped from outside, the record stays as it was, see above. A panic is
// written down as a failure and goes on to whoever catches it.
func (j *job) end(err *error) {
	if r := recover(); r != nil {
		j.fail(fmt.Sprint(r))
		panic(r)
	}
	switch {
	case *err == nil:
		j.mu.Lock()
		defer j.mu.Unlock()
		j.over = true
		now := time.Now()
		if n := len(j.rec.Steps); n > 0 && j.rec.Steps[n-1].To == nil {
			j.rec.Steps[n-1].To = &now
		}
		j.p.addTimings(j.rec)
		if rerr := RemoveJob(j.p.Files, j.p.Source, j.rec.ID); rerr != nil {
			j.p.engine.Log.Warn("could not clear the %s: %s", j.rec.Kind, rerr)
		}
		// Done, it is in no step, and its record is gone.
		j.rec.Step = ""
		j.changedLocked()
	case errors.Is(*err, ErrCancelled):
		j.mu.Lock()
		j.over = true
		j.mu.Unlock()
	default:
		reason := j.p.LastError()
		if reason == "" {
			reason = (*err).Error()
		}
		j.fail(reason)
	}
}

func (j *job) fail(reason string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.over = true
	now := time.Now()
	if n := len(j.rec.Steps); n > 0 && j.rec.Steps[n-1].To == nil {
		j.rec.Steps[n-1].To = &now
	}
	j.rec.Error = reason
	j.rec.Step = StepFailed
	j.rec.Steps = append(j.rec.Steps, StepTime{Step: StepFailed, From: now, To: &now})
	j.writeLocked()
}

// Search finds clips in a window of the episode: it hears the episode as
// far as the window reaches, and no further, and then the model reads the
// window and answers. It is the command line's run, transcribing and then
// planning, with a record kept around both. It returns the plan.
//
// What was heard stays however the search ends, and the next search
// carries on from there.
func (p *Project) Search(ctx context.Context, req PlanRequest, host Host) (plan string, err error) {
	// The record first, before anything that can be cut off, so a search
	// the app closes on says it was interrupted, however early: working
	// out the pass of a window asks ffmpeg for the episode's length, and a
	// search cancelled there once left no record at all.
	j := p.startJob(JobRecord{ID: SearchID, Kind: JobSearch, From: req.From, To: req.To,
		Count: req.Count, Min: req.Min, Max: req.Max, Replan: req.Replan, Pass: req.Pass}, host)
	defer j.end(&err)
	// Whatever is read ahead of the search ends with it, however it ends,
	// see readahead.go.
	defer p.engine.ahead.close()
	// Called off before it was asked for, by a Cancel that reached the app
	// first, it keeps its record and does nothing else.
	if ctx.Err() != nil {
		return "", ErrCancelled
	}

	// A new search is the next pass over its window, with a plan of its
	// own beside the ones before it, and keeps every clip they have.
	if req.Pass == 0 {
		if req.Pass, err = p.nextPass(ctx, req); err != nil {
			return "", err
		}
		j.note(func(r *JobRecord) { r.Pass = req.Pass })
	}

	end, err := p.windowEnd(ctx, req)
	if err != nil {
		return "", err
	}
	// A model that cannot be loaded fails the search before it listens to
	// its window, which can take minutes, see roomBeforeSearch.
	if err := p.engine.roomBeforeSearch(p.Base, end-req.From); err != nil {
		return "", err
	}
	// The model loads while the window is still being heard, and reads
	// the transcript of it as it is heard, so the search has nothing to
	// wait for once it comes to finding and finds most of its prompt read.
	if p.readsAhead(timed.Window{Start: req.From, End: end}) {
		go p.warmAhead(ctx, req)
	}
	stepOf := func(ctx context.Context, step string) (context.Context, func(), error) {
		return j.turn(ctx, step)
	}
	letGo, err := p.hear(ctx, stepOf, timed.Window{Start: req.From, End: end})
	if err != nil {
		return "", err
	}
	stepCtx, release, err := j.turn(ctx, StepFinding)
	letGo()
	if err != nil {
		return "", err
	}
	defer release()
	plan, err = p.Plan(stepCtx, req)
	// A window nobody speaks in is what the video is, not a failure: the
	// search is done, with nothing found, and says why, #831.
	if errors.Is(err, ErrNoSpeech) {
		j.note(func(r *JobRecord) { r.Silent = true })
		return "", nil
	}
	return plan, err
}

// TranscribeJob hears a part of the episode, wherever the transcript has
// not heard it yet, and nothing after. A part with no end is the whole
// episode to its end: Transcribe whole video in a video's menu. A part
// with an end is a part of a clip not heard yet, see ClipUnheard, or with
// around the stretch kept heard around a clip, see ClipAround. Each has a
// record of its own, see TranscribeRecord. It keeps a record like a
// search, so an app closed while it hears says so, and carries on from
// what was heard. When it hears, before or after searches and clips made
// by hand, is the app's lanes to decide.
func (p *Project) TranscribeJob(ctx context.Context, part timed.Window, around bool, host Host) (err error) {
	j := p.startJob(TranscribeRecord(part, around), host)
	defer j.end(&err)
	if ctx.Err() != nil {
		return ErrCancelled
	}
	end, err := p.windowEnd(ctx, PlanRequest{To: part.End})
	if err != nil {
		return err
	}
	stepOf := func(ctx context.Context, step string) (context.Context, func(), error) {
		return j.turn(ctx, step)
	}
	letGo, err := p.hear(ctx, stepOf, timed.Window{Start: part.Start, End: end})
	letGo()
	return err
}

// hear has the one transcript hear a span of the episode, the way every job
// that needs words has it heard: only what of the span it has not heard
// yet, wherever that is. It takes a turn in the lane of hearing, through
// turn, for as long as there is anything to hear. It gives back the
// letting go of the last turn it heard in, still held, so the job asks for
// its next step first, see Turn. It is nothing when the job did not have
// to hear, and when hearing failed.
func (p *Project) hear(ctx context.Context, turn func(context.Context, string) (context.Context, func(), error),
	span timed.Window) (letGo func(), err error) {
	nothing := func() {}
	// What is unheard at the first turn is the whole of this hearing, so
	// a turn after the lane was taken back counts on from where the last
	// one got to rather than from nothing, issue #444.
	first := true
	defer func() {
		p.engine.mu.Lock()
		p.engine.hearingWhole = 0
		p.engine.mu.Unlock()
	}()
	for {
		gaps := p.unheard(span)
		if len(gaps) == 0 {
			return nothing, nil
		}
		if first {
			whole := 0.0
			for _, g := range gaps {
				whole += g.End - g.Start
			}
			p.engine.mu.Lock()
			p.engine.hearingWhole = whole
			p.engine.mu.Unlock()
			first = false
		}
		stepCtx, release, err := turn(ctx, StepHearing)
		if err != nil {
			return nothing, err
		}
		// Given back in a defer unless everything was heard, so a panic
		// while hearing does not keep the lane taken, and every later
		// search waiting, until a restart.
		heard := false
		err = func() error {
			defer func() {
				if !heard {
					release()
				}
			}()
			err := p.Hear(stepCtx, span)
			heard = err == nil
			return err
		}()
		if errors.Is(err, ErrCancelled) && ctx.Err() == nil {
			// The lane was taken back, by a search that finds while this
			// job hears, or a clip made by hand that needs words sooner.
			// What was heard is saved, and the job waits for its turn to
			// carry on.
			continue
		}
		if err != nil {
			return nothing, err
		}
		if gaps := p.unheard(span); len(gaps) > 0 {
			release()
			return nothing, fmt.Errorf("the transcription left %s to %s unheard", HMS(gaps[0].Start), HMS(gaps[0].End))
		}
		return release, nil
	}
}

// unheard is what of span the episode's transcript has not heard yet, see
// Unheard, from the transcript the machine holds. What hears next, or
// makes a clip of what was heard, reads the same transcript, so it is
// read once for both rather than once for each.
func (p *Project) unheard(span timed.Window) []timed.Window {
	var heard [][2]float64
	if t, err := p.heldTranscript(); err == nil {
		heard = t.Heard
	}
	return gapsIn(heard, span)
}

// windowEnd is where a search's window ends.
func (p *Project) windowEnd(ctx context.Context, req PlanRequest) (float64, error) {
	info, err := p.engine.Probe(ctx, p.Source)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ErrCancelled
		}
		return 0, err
	}
	return searchEnd(req, info.Duration), nil
}

// searchEnd is where a search of req ends in a video duration seconds
// long: its To, or the end of the video for a window with none or one
// that ends a hair before it.
func searchEnd(req PlanRequest, duration float64) float64 {
	if req.To <= 0 || req.To >= duration-0.05 {
		return duration
	}
	return req.To
}

// FirstStep is the step a search of req takes first, in the episode,
// duration seconds long, heard with the speech model in modelDir:
// StepHearing while part of its window is not heard yet, the parts Search
// hears first, see hear, and StepFinding once all of it is. The app
// queues a search in that step's lane from the press on, so it says what
// it waits for from the start. What is heard is the episode's, held by
// its stamp, see Heard, so a press reads no file that did not change.
func (ep *Episode) FirstStep(modelDir string, silenceDB *float64, req PlanRequest, duration float64) string {
	if len(gapsIn(ep.Heard(modelDir, silenceDB), timed.Window{Start: req.From, End: searchEnd(req, duration)})) > 0 {
		return StepHearing
	}
	return StepFinding
}

// RenderJob renders clips of a plan, one at a time, and keeps a record of
// the ones it has finished. Given the record of a render that was cut off
// or failed, it renders the clips that are not finished yet.
func (p *Project) RenderJob(ctx context.Context, id string, req RenderRequest, carry *JobRecord, host Host) (err error) {
	clips := req.Clips
	if len(clips) == 0 {
		view, err := ReadPlan(p.Files, req.Plan)
		if err != nil {
			return err
		}
		for _, c := range view.Clips {
			if !c.Rejected {
				clips = append(clips, c.ID)
			}
		}
	}
	rec := JobRecord{ID: id, Kind: JobRender, Plan: req.Plan, Clips: req.Clips, Preview: req.Preview}
	if carry != nil && carry.ID == id && carry.Plan == req.Plan {
		rec.Done = carry.Done
	}
	j := p.startJob(rec, host)
	defer j.end(&err)
	stepCtx, release, err := j.turn(ctx, StepRendering)
	if err != nil {
		return err
	}
	defer release()
	for _, clip := range clips {
		if slices.Contains(j.rec.Done, clip) {
			continue
		}
		if err := p.Render(stepCtx, RenderRequest{Plan: req.Plan, Clips: []string{clip}, Preview: req.Preview}); err != nil {
			return err
		}
		j.note(func(r *JobRecord) { r.Done = append(r.Done, clip) })
	}
	return nil
}

// timingsName is the file an episode's finished jobs add their timings to,
// one line each, in jobs/.
const timingsName = "timings.jsonl"

// Timing is one finished job in timings.jsonl: what it was, and how many
// seconds each of its steps took.
type Timing struct {
	Kind  string    `json:"kind"`
	Asked time.Time `json:"asked"`
	// Window is how long the window of a search was, 0 for the whole
	// episode, and Count how many clips it asked for.
	Window float64 `json:"window,omitempty"`
	Count  int     `json:"count,omitempty"`
	// Clips is how many clips a render rendered.
	Clips int `json:"clips,omitempty"`
	// Model is what found the clips: the local model's file, a server's
	// address, or the API's model.
	Model string        `json:"model,omitempty"`
	Steps []StepSeconds `json:"steps"`
	Total float64       `json:"total"`
}

// StepSeconds is how long one step took.
type StepSeconds struct {
	Step    string  `json:"step"`
	Seconds float64 `json:"seconds"`
}

// addTimings adds a finished job's timings to the episode's. They stay on
// the machine, and framefairy-train adds them up over the library.
func (p *Project) addTimings(rec JobRecord) {
	t := Timing{Kind: rec.Kind, Asked: rec.Asked}
	switch rec.Kind {
	case JobSearch:
		if rec.To > rec.From {
			t.Window = rec.To - rec.From
		}
		t.Count = rec.Count
		t.Model = p.modelName()
	case JobRender:
		t.Clips = len(rec.Done)
	}
	for _, s := range rec.Steps {
		if s.To == nil {
			continue
		}
		seconds := math.Round(s.To.Sub(s.From).Seconds()*1000) / 1000
		t.Steps = append(t.Steps, StepSeconds{Step: s.Step, Seconds: seconds})
		t.Total += seconds
	}
	t.Total = math.Round(t.Total*1000) / 1000
	line, err := json.Marshal(t)
	if err != nil {
		return
	}
	f, err := p.Files.OpenFile(filepath.Join(JobsDir(p.Source), timingsName), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		p.engine.Log.Warn("could not keep the timings: %s", err)
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}

// modelName is the model a search asks, as the timings name it.
func (p *Project) modelName() string {
	o := p.Base
	switch {
	case o.Planner == "api":
		return o.Model
	case o.LLMURL != "":
		return "local:" + o.LLMURL
	case o.LLMModel != "":
		return filepath.Base(o.LLMModel)
	}
	return "local"
}

// ReadTimings gives the timings of an episode's finished jobs, oldest
// first. A line that is not one is left out.
func ReadTimings(fsys afero.Fs, source string) []Timing {
	body, err := afero.ReadFile(fsys, filepath.Join(JobsDir(source), timingsName))
	if err != nil {
		return nil
	}
	var out []Timing
	for _, line := range strings.Split(string(body), "\n") {
		var t Timing
		if line != "" && json.Unmarshal([]byte(line), &t) == nil && t.Kind != "" {
			out = append(out, t)
		}
	}
	return out
}

// jobLogsKept is how many job logs an episode keeps. A log is read when
// something went wrong, and that is the last few jobs, not every job the
// episode ever ran.
const jobLogsKept = 20

// OpenJobLog makes a new log file for a job of an episode, in jobs/ of its
// work folder beside the job records, named by when it started and what it
// is, and takes
// away the oldest logs beyond jobLogsKept. A log is what the job said as
// it went, detail lines included, for when something went wrong. It is
// opened through the work folder as a root, so a link inside it is no way
// out of it.
func OpenJobLog(source, kind string, at time.Time) (*os.File, error) {
	if !jobID.MatchString(kind) {
		return nil, fmt.Errorf("%q is no kind of job", kind)
	}
	work, err := MakeWorkDir(afero.NewOsFs(), source)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(work)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir := "jobs"
	if err := root.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	name := at.Format("2006-01-02-150405.000") + "-" + kind + ".log"
	f, err := root.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	pruneJobLogs(root, dir)
	return f, nil
}

// pruneJobLogs takes away the oldest job logs beyond jobLogsKept. The
// names start with the time, so the oldest sort first.
func pruneJobLogs(root *os.Root, dir string) {
	d, err := root.Open(dir)
	if err != nil {
		return
	}
	names, _ := d.Readdirnames(-1)
	d.Close()
	var logs []string
	for _, n := range names {
		if strings.HasSuffix(n, ".log") {
			logs = append(logs, n)
		}
	}
	slices.Sort(logs)
	for len(logs) > jobLogsKept {
		_ = root.Remove(filepath.Join(dir, logs[0]))
		logs = logs[1:]
	}
}
