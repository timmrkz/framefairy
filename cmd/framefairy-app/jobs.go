package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/rs/zerolog"

	"framefairy/asr"
	"framefairy/engine"
	"framefairy/engine/runlog"
	"framefairy/internal/wake"
)

// Job states.
const (
	JobQueued  = "queued"
	JobRunning = "running"
	JobDone    = "done"
	JobFailed  = "failed"
	// JobCancelled is a job called off that nothing in this run of the app
	// carries on: one still in the queue, a render or a download called
	// off, a job running when its video is removed, or work the app is
	// closing on, which its record brings back as interrupted when the app
	// starts again.
	JobCancelled = "cancelled"
	// JobSettled is a job that ended before it was done, interrupted,
	// stopped or failed, and was taken care of since: carried on by
	// Continue, taken up by a new Search or Transcribe video, its row
	// removed, or its video taken out of the library. It has nothing more
	// to say, see settle.
	JobSettled = "settled"
	// JobInterrupted is a job whose record says it was running when the
	// app last stopped: the app was closed or fell over in the middle of
	// it. Continue carries it on.
	JobInterrupted = "interrupted"
	// JobStopped is a job called off by hand, with Cancel or Stop
	// transcribing, that keeps what it did: a search, a clip made by hand
	// or the whole video heard. Continue carries it on, as it does one
	// that was interrupted, after a restart too.
	JobStopped = "stopped"
)

// Job is one engine step the interface asked for.
type Job struct {
	ID      string `json:"id"`
	Episode string `json:"episode"`
	Label   string `json:"label"`
	State   string `json:"state"`
	Result  string `json:"result,omitempty"`
	// JobRecord is what the job was asked to do, the step it is in and why
	// it failed, in the shape of the record a search, a render, a clip
	// made by hand or the whole video heard keeps in the episode's work
	// folder, see engine/jobs.go. It is held, not copied field by field,
	// issue #606. A job read back as the app starts holds its record
	// whole. A job started now holds what the app asked for until the
	// engine writes its record, and from then on every record the engine
	// writes, see heard, so the engine alone says what step it is in. The
	// queue adds only the lane, and, for a job called off by hand or one
	// that failed in the app rather than in the engine, how it ended, see
	// runJob.
	//
	// Its ID is the record's, empty for a job that keeps none, and never
	// the job's own ID. How the job ended is State, never read from the
	// record's step. Its fields go to the window as the job's own:
	// Kind, the step, the error, the window of a search and the clips it
	// was asked for, what a render is of from the moment it is queued, and
	// the moment I or O was pressed at. The clip list holds as many rows
	// open as a search's Count, whatever the workspace would ask for now,
	// and reads what it found by its Min, not by Shortest as it is now.
	engine.JobRecord
	// Last is the most recent event, so a screen opened later still shows
	// where the job is.
	Last     *runlog.Event `json:"last,omitempty"`
	Progress *runlog.Event `json:"progress,omitempty"`
	Queued   time.Time     `json:"queued"`
	// Lane is "hearing", "finding" or "rendering". Each lane runs one job at
	// a time, so a long transcription never holds up finding or rendering
	// clips, and a render never holds up a search. A search moves from one
	// lane to the other as it goes from hearing to finding.
	Lane string `json:"lane"`
	// Holds is what the job keeps from changing while it waits or runs,
	// "language" and "speech", see holdsOf. The settings read it to say
	// so before they are asked, and keep no rule of their own about which
	// job holds what.
	Holds []string `json:"holds,omitempty"`
	// Underway is every clip the job has on the way, proposed and not
	// written yet, whoever proposed it, see runlog.Underway. The clip list
	// shows each in its place until it is written. It goes to the window
	// as the job's cards, see cardsOf, never as it is.
	Underway []runlog.Underway `json:"-"`
	// Named is, for a search, the key of every clip it has had on the way,
	// in the order they came, written or not, so a running search's rows
	// keep the places they came into, see the clip list.
	Named []string `json:"named,omitempty"`
	// Line and Cards are what the window shows of the job: the line its
	// row says while it runs, and the card of each clip it has on the way.
	// They are worked out as the job is sent, see MarshalJSON in cards.go,
	// and never kept.
	Line  *StepLine  `json:"line,omitempty"`
	Cards []CardView `json:"cards,omitempty"`
	// Taken is, on the answer to I or O, where I and O make no clip now
	// the clip is asked for, its own frame included, see
	// engine.Marking.Taken. A job anywhere else has none.
	Taken *[][2]float64 `json:"taken,omitempty"`
	// Written is how many clips the job has written, from the same event
	// as Underway, so a clip is never counted both as written and as on
	// the way, or as neither.
	Written int `json:"written,omitempty"`
	// Carried is, for a search that carries on one that stopped, how many
	// clips the search it carries on had written to its plan, so a
	// Continue with nothing left to write ends as the search that found
	// them and not as one that found nothing, Tim's report of 25 October,
	// 21.40.
	Carried int `json:"carried,omitempty"`
	// Whole is, for a search, that its answer is read to its end, so every
	// clip still to come is in Underway.
	Whole bool `json:"whole,omitempty"`
	// Aside is, for a search that stopped, that the video's window was
	// moved off the window it was about, see markAside.
	Aside bool `json:"aside,omitempty"`
	// Away is, for work that stopped and was removed, how its removal
	// stands, see removal.go.
	Away *JobAway `json:"away,omitempty"`
	// Stopping is, for work that runs, that it was told to stop and has
	// not ended yet, from the moment it was told: by its own Stop or
	// Cancel, or as work on the clips stops the video's transcription,
	// see stopTranscribing. The interface says Stopping from it.
	Stopping bool `json:"stopping,omitempty"`
	// Waits is that Relaunch waits for the job while it runs or waits its
	// turn, see relaunchWaits. Every job but the whole video's
	// transcription, which the app carries on by itself once it opens
	// again, see transcribeCutOff. The Updates page says so from it.
	Waits bool `json:"waits,omitempty"`
	// Ended is, for a search that is over or stopped, how it ended, see
	// engine.SearchEnded, set as the video's state is read, so the
	// interface picks the words and works nothing out.
	Ended string `json:"ended,omitempty"`
	// Seq grows with every change to any job, and is set under the queue's
	// lock, so of two snapshots of a job the later one has the larger
	// number. News is sent after the lock is let go, so two changes made
	// at nearly the same moment can reach the window the other way round:
	// a job that ran and finished read as queued again, for good. The
	// window keeps the snapshot with the larger number.
	Seq uint64 `json:"seq"`

	work func(ctx context.Context, p *engine.Project) (string, error)
	// steps is the work of a job that takes a turn in a lane for each of
	// its steps, a search or a render, instead of one for the whole job.
	steps  func(ctx context.Context, p *engine.Project, host engine.Host) (string, error)
	ask    *ask
	cancel context.CancelFunc
	ctx    context.Context
	// byHand is a search, a clip or a render called off with Cancel, see
	// stopByHand. A job that makes clips says so where its work was the way
	// one cut off by the app closing does, and a render takes its record
	// with it, see runJob.
	byHand bool
	// asking is the lane the job's newest turn asks for, see turn.
	asking string
	// ending is the record the engine wrote as the job ended, done or
	// failed, which the window is told with how the job ended, see heard.
	ending *engine.JobRecord
	// endingWay is the clips on the way the engine said as the job ended,
	// failed or stopped where each would have appeared, told with how the
	// job ended the same way, see endsUnderway.
	endingWay *runlog.Event
	// click is the press of Search or Continue that asked for the job, named
	// by the window, see stopClips.
	click string
	// act is what the person did that asked for the job, so the app's log
	// ties the job's lines to it however long it runs. See applog.go.
	act string
	// alive is set while the job's goroutine runs, from the moment it is
	// started until runSafely returns. A job's state says it ended before
	// the job has closed its log in the video's work folder, told the
	// window and let go of its lane, so whatever waits for jobs to stop
	// waits for this too, see runSafely.
	alive bool
	// after is the jobs of the same record that were still going when
	// this one was added, called off, see waitForThoseBefore.
	after []*Job
	// wrote is set once the engine has written the job's record, see
	// heard.
	wrote bool
	// byItself is work the app asked for by itself, not a press: refused,
	// it is dropped without a word, see transcribeRest.
	byItself bool
	// madeWay is the whole video's transcription stopped for the work on
	// its clips, not by a person, so it carries on once that work has
	// ended, see searched.
	madeWay bool
	// following is work on clips that has ended and whose ending is still
	// being told to queue.searched, which may carry the video's
	// transcription on. Set in the same step as the job ends, so whoever
	// waits for a video's work to end sees that carry-on too.
	following bool
}

// going says whether a job is queued or running.
func (j *Job) going() bool { return j.State == JobQueued || j.State == JobRunning }

// callOff tells a job to stop. One waiting its turn is called off then and
// there, and one that runs is stopping until its work ends. The caller
// holds the queue's lock and stamps the job.
// relaunchWaits says whether Relaunch waits for the job while it runs or
// waits its turn. The whole video's transcription is not waited for: it
// can take an hour, the app starts it by itself once a video is added,
// and the quit cuts it off with what it transcribed kept, to be carried
// on once the app opens again, see transcribeCutOff.
func (j *Job) relaunchWaits() bool {
	return j.Hears() != engine.HearsWhole
}

func (j *Job) callOff() {
	j.cancel()
	switch j.State {
	case JobQueued:
		j.State = JobCancelled
	case JobRunning:
		j.Stopping = true
	}
}

// unfinished is a job that ended before it was done, interrupted, stopped
// or failed, and says so where its work was until Continue carries it on
// or it is settled.
func (j *Job) unfinished() bool {
	return j.State == JobInterrupted || j.State == JobStopped || j.State == JobFailed
}

// JobUpdate is what the interface receives on the "job" event, for a
// job of no video, see toWindow.
type JobUpdate struct {
	Job Job `json:"job"`
}

// toWindow says whether a job's news goes to the window on the "job"
// event. A video's jobs reach it in the video's state alone, one channel,
// so its clips, its window and the clip chosen change in the same frame
// as the job that changed them, issue #513. A job of no video, a model
// being downloaded, has no state, and is sent as it is.
func toWindow(u JobUpdate) bool {
	return u.Job.Episode == ""
}

// Lanes the queue runs side by side, one for each kind of machinery a step
// uses: the speech model, the language model, ffmpeg encoding a short, and
// ffmpeg decoding the picture to place the crop of a clip made by hand. A
// search places its own clips' crops in its turn of finding.
const (
	LaneHearing   = "hearing"
	LaneFinding   = "finding"
	LaneRendering = "rendering"
	LaneFraming   = "framing"
	// LaneUploading sends shorts to YouTube and Instagram, one at a time.
	LaneUploading = "uploading"
)

// queue runs one job in each lane at a time. More would only make each of
// them slower. Every job runs on a goroutine of its own and waits for its
// turn in a lane, see lanes.go.
type queue struct {
	mu    sync.Mutex
	jobs  []*Job
	next  int
	lanes *lanes
	// idle is a queue that takes work and does none of it, see
	// newIdleQueue.
	idle   bool
	emit   func(JobUpdate)
	store  *store
	notify func(episode string)
	// closed counts, per episode, the removals under way. While an episode
	// is being removed nothing new is queued for it. A search that is told
	// to stop carries on the transcription it paused on its way out, and
	// the open workspace can ask for a search of its own, so without this
	// a job started after the removal began ran on for hours on an episode
	// that was no longer there, and the removal waited for it in vain.
	closed map[string]int
	// shut is set when the app quits. Nothing is queued after it.
	shut bool
	// relaunching is set once Relaunch has found no work running, and
	// nothing is queued after it either, see closeIfIdle.
	relaunching bool
	seq         uint64
	// calledOff is, per episode, the press of Search or Continue the last
	// Cancel at the head of the clip list was about, see stopClips.
	calledOff map[string]string
	// searched is told when a job that makes clips or transcribes has ended,
	// with the job as it ended, so the app keeps its models loaded again,
	// see keep.go: such a job may have put the kept local model aside for
	// another one, or for a bigger copy of it, and the speech model kept
	// gives way to a transcription with another. And the work on a
	// video's clips that ended carries the transcription of the video on
	// to its end, see transcribeRest.
	searched func(Job)
	// uploads is told when a render or a job of an upload has ended, see
	// uploadJobEnded.
	uploads func(Job)
	// changed tells whoever waits on the jobs of every change to one, so
	// a wait for jobs to stop goes on the moment they have, see until.
	changed wake.Wake
	// news is told the video whose state a job changed, with its news or
	// as it heard more of the video, so the video's state is sent to the
	// window, see videoNews.
	news func(episode string)
	// notice is told each failure to say, once, see notice.go.
	notice func(Notice)
	// removals stops the timer of each removed job, which forgets it
	// when its time is up, on the machine's clock, see removal.go.
	removals map[string]func() bool
}

// moved says a job changed the state of its video.
func (q *queue) moved(episode string) {
	if q.news != nil && episode != "" {
		q.news(episode)
	}
}

// stamp takes the next number of the clock of the jobs, which the states
// of the videos share, see VideoState.Rev.
func (q *queue) stamp() uint64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.seq++
	return q.seq
}

// nextStampLocked is the number the next change to the jobs takes, with
// q.mu held. A job being added takes it, so a state read before the job
// was added has a smaller one, see picked.keep.
func (q *queue) nextStampLocked() uint64 {
	return q.seq + 1
}

// ofVideo is the jobs of one video the workspace shows as they are now,
// and the number the clock of the jobs gives this moment, see
// VideoState.Rev. Those are the jobs queued or running, those that ended
// before they were done and still say so, and of the rest the newest of
// each kind. The state is the one way a video's jobs reach the window,
// so a job that is not in it is one the window forgets. The queue keeps
// every job since the app opened, so a state sent four times a second
// does not carry the renders of the whole day.
func (q *queue) ofVideo(episode string) ([]Job, uint64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := []Job{}
	q.shownLocked(episode, func(j *Job) { out = append(out, *j) })
	q.seq++
	return out, q.seq
}

// ofVideos is ofVideo for every video at once, by video, under one lock,
// for the library, which says how each video stands with its jobs.
func (q *queue) ofVideos() map[string][]Job {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := map[string][]Job{}
	q.shownLocked("", func(j *Job) { out[j.Episode] = append(out[j.Episode], *j) })
	return out
}

// shownLocked hands keep, in the queue's order, each job the workspace
// shows of the video episode, or of every video when episode is empty,
// see ofVideo. q.mu is held.
func (q *queue) shownLocked(episode string, keep func(j *Job)) {
	type kindOf struct{ episode, kind string }
	of := func(j *Job) bool { return j.Episode != "" && (episode == "" || j.Episode == episode) }
	newest := map[kindOf]*Job{}
	for _, j := range q.jobs {
		if of(j) && !j.going() {
			k := kindOf{j.Episode, j.Kind}
			if n := newest[k]; n == nil || j.Seq > n.Seq {
				newest[k] = j
			}
		}
	}
	for _, j := range q.jobs {
		if of(j) && (j.going() || j.unfinished() || newest[kindOf{j.Episode, j.Kind}] == j) {
			keep(j)
		}
	}
}

// stampLocked marks a change to a job, and tells whoever waits on the
// jobs. q.mu is held.
func (q *queue) stampLocked(j *Job) {
	q.seq++
	j.Seq = q.seq
	j.Waits = j.relaunchWaits()
	q.changed.WakeLocked()
}

// newQueue builds the queue.
func newQueue(s *store, emit func(JobUpdate), notify func(string)) *queue {
	q := &queue{store: s, notify: quietly(notify), closed: map[string]int{},
		lanes: newLanes(), calledOff: map[string]string{}, removals: map[string]func() bool{}}
	tell := quietly(emit)
	q.emit = func(u JobUpdate) {
		// The video's state is due before the job's news goes out, so
		// whatever hears the news and then waits behind every state due,
		// a walk's mark, see sendDue, waits for the one this news asks for.
		q.moved(u.Job.Episode)
		if tell != nil {
			tell(u)
		}
	}
	return q
}

// Which lane a kind of work runs in. Each model install shares the lane of
// the work that needs it, so whatever is queued behind it waits for the
// model rather than failing on it: the speech model with hearing, which
// cannot start without it, and the language model with finding clips.
// That way installing one does not hold up the other. A search starts in
// the lane of its first step, see firstLane, and moves as its steps go,
// see lanes.go.
func laneFor(kind string) string {
	switch kind {
	case "model", engine.JobTranscribe:
		return LaneHearing
	case "render":
		return LaneRendering
	case jobUpload:
		return LaneUploading
	case engine.JobClip:
		return LaneFraming
	}
	return LaneFinding
}

// addOnce queues work unless the same work is already queued or running,
// in which case it hands back the job that is already there.
//
// Looking first and then adding is two locks with a gap between them, and
// two calls that arrive together both look, both see nothing, and both add.
// The interface can do that by being opened twice, or by a customer
// pressing a button twice, and the result is two transcriptions of one
// episode or two downloads writing over each other's files. So
// the looking and the adding happen under one lock.
func (q *queue) addOnce(episode, kind, label string,
	work func(ctx context.Context, p *engine.Project) (string, error)) Job {
	return q.queue(episode, kind, label, true, work)
}

func (q *queue) queue(episode, kind, label string, once bool,
	work func(ctx context.Context, p *engine.Project) (string, error)) Job {
	return q.queueFor(episode, kind, label, "", nil, once, work)
}

func (q *queue) queueFor(episode, kind, label, plan string, clips []string, once bool,
	work func(ctx context.Context, p *engine.Project) (string, error)) Job {
	lane := laneFor(kind)
	refuse := func(why string) Job {
		// Work on an upload is taken up again as the app opens, or its
		// video is gone, so nobody has to hear of it.
		if kind == jobWords || kind == jobUpload {
			return Job{}
		}
		return q.refuse(episode, kind, label, why)
	}
	q.mu.Lock()
	if q.closed[episode] > 0 {
		q.mu.Unlock()
		return refuse("the video is being removed")
	}
	if q.shut {
		q.mu.Unlock()
		return refuse("the app is closing")
	}
	if q.relaunching {
		q.mu.Unlock()
		return refuse("the app is relaunching into a new build")
	}
	if once {
		for i := len(q.jobs) - 1; i >= 0; i-- {
			j := q.jobs[i]
			if j.Episode == episode && j.Kind == kind && j.going() {
				already := *j
				q.mu.Unlock()
				return already
			}
		}
	}
	q.next++
	ctx, cancel := context.WithCancel(context.Background())
	job := &Job{ID: fmt.Sprintf("job-%d", q.next), Episode: episode, Kind: kind, Label: label,
		State: JobQueued, Queued: time.Now(), Lane: lane, Holds: holdsOf(kind), work: work, cancel: cancel, ctx: ctx,
		Plan: plan, Clips: append([]string(nil), clips...)}
	// Its turn is asked for now, under the lock, so jobs of one lane run
	// in the order they were queued.
	job.ask = q.lanes.enqueue(lane, plainTurn)
	job.alive = !q.idle
	q.stampLocked(job)
	q.jobs = append(q.jobs, job)
	snapshot := *job
	idle := q.idle
	q.mu.Unlock()
	q.emit(JobUpdate{Job: snapshot})
	if !idle {
		go q.runSafely(job)
	}
	return snapshot
}

// addSteps queues a search or a render: work that takes a turn in a lane
// for each of its steps. It runs from the start, waiting for its first
// turn. With once, it hands back the job of the kind and the record that
// already runs for the episode instead, looked for under the same lock,
// see addOnce. The record tells a clip's part from the whole video, which
// run side by side, see transcribe.
func (q *queue) addSteps(episode, kind, label string, once bool, prepare func(*Job),
	steps func(ctx context.Context, p *engine.Project, host engine.Host) (string, error)) Job {
	// What is asked for, read off a job of its own, never added: a clip
	// made by hand keeps its pick only for the job that runs.
	asked := Job{Episode: episode, JobRecord: engine.JobRecord{Kind: kind}}
	if prepare != nil && (once || kind == engine.JobTranscribe) {
		prepare(&asked)
	}
	// Work the app asks for by itself and cannot have now is dropped
	// without a word: nobody asked, so nothing failed.
	refuse := func(why string) Job {
		if asked.byItself {
			return Job{}
		}
		return q.refuse(episode, kind, label, why, prepare)
	}
	q.mu.Lock()
	if q.closed[episode] > 0 {
		q.mu.Unlock()
		return refuse("the video is being removed")
	}
	if q.shut {
		q.mu.Unlock()
		return refuse("the app is closing")
	}
	if q.relaunching {
		q.mu.Unlock()
		return refuse("the app is relaunching into a new build")
	}
	// The whole video's transcription and the work on its clips go one at
	// a time, looked at under the same lock as the job is added, so a
	// search pressed the moment the app asks for the rest of the video to
	// be transcribed never runs beside it, see transcribeRest. The calls
	// before the add, makeWayForTranscribe and stopTranscribing, say so at
	// once.
	if asked.Hears() == engine.HearsWhole && q.clipWorkLocked(episode) {
		q.mu.Unlock()
		return refuse(errClipsFirst)
	}
	var stopped []Job
	if makesClips(kind) {
		stopped = q.stopWholeLocked(episode)
	}
	if once {
		record := asked
		for _, j := range q.jobs {
			// One that was called off and is still stopping is not it: Search
			// pressed right after Cancel is a new search.
			if j.Episode == episode && j.Kind == kind && j.JobRecord.ID == record.JobRecord.ID && j.going() &&
				j.ctx.Err() == nil {
				already := *j
				q.mu.Unlock()
				return already
			}
		}
	}
	q.next++
	ctx, cancel := context.WithCancel(context.Background())
	// It waits, which is what the engine's record says until the job has
	// a turn, from the moment the engine writes it, see heard.
	job := &Job{ID: fmt.Sprintf("job-%d", q.next), Episode: episode, Kind: kind, Label: label,
		State: JobRunning, Step: engine.StepWaiting, Queued: time.Now(), Lane: laneFor(kind), Holds: holdsOf(kind),
		steps: steps, cancel: cancel, ctx: ctx, act: theLog.acting()}
	if prepare != nil {
		prepare(job)
	}
	// Cancel was pressed after the press that asked for it, and reached
	// the Go side first. It is called off before it starts, and ends the
	// way one called off while it ran does, see stopClips.
	if makesClips(kind) && job.click != "" && q.calledOff[episode] == job.click {
		job.byHand = job.JobRecord.ID != ""
		cancel()
	}
	// The jobs before it that write the same record and have not ended,
	// looked for under the same lock as the job is added, so one called
	// off a moment ago is among them, see waitForThoseBefore.
	if job.JobRecord.ID != "" {
		for _, j := range q.jobs {
			if j.Episode == episode && j.JobRecord.ID == job.JobRecord.ID && j.going() {
				job.after = append(job.after, j)
			}
		}
	}
	job.alive = !q.idle
	q.stampLocked(job)
	q.jobs = append(q.jobs, job)
	snapshot := *job
	idle := q.idle
	q.mu.Unlock()
	q.tellStopped(stopped, kind)
	q.emit(JobUpdate{Job: snapshot})
	if !idle {
		go q.runSafely(job)
	}
	return snapshot
}

// clipWorkLocked says whether a search or a clip made by hand of an
// episode is going. q.mu is held.
func (q *queue) clipWorkLocked(episode string) bool {
	return slices.ContainsFunc(q.jobs, func(j *Job) bool {
		return j.Episode == episode && makesClips(j.Kind) && j.going()
	})
}

// stopWholeLocked calls off the whole video's transcription of an
// episode the way Stop transcribing does, for work on its clips, and
// gives what it called off. It carries on once that work has ended, see
// madeWay. q.mu is held.
func (q *queue) stopWholeLocked(episode string) []Job {
	var stopped []Job
	for _, j := range q.jobs {
		if j.Episode == episode && j.Hears() == engine.HearsWhole && j.going() && j.ctx.Err() == nil {
			j.byHand = j.JobRecord.ID != ""
			j.madeWay = true
			j.callOff()
			q.stampLocked(j)
			stopped = append(stopped, *j)
		}
	}
	return stopped
}

// tellStopped logs and sends the transcriptions stopWholeLocked called
// off, once the lock is let go. why is the work they made way for.
func (q *queue) tellStopped(stopped []Job, why string) {
	for _, j := range stopped {
		theLog.jobLine(zerolog.InfoLevel, &j).Str("why", why).Msg("the whole video's transcription is stopped for the work on its clips")
		q.emit(JobUpdate{Job: j})
	}
}

// wholeHeldBack says whether the newest whole video's transcription of
// an episode ended in a way the app does not carry on by itself: it
// failed, or a person stopped it with Stop transcribing. One refused
// before it began wrote nothing and says nothing either way.
func (q *queue) wholeHeldBack(episode string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range slices.Backward(q.jobs) {
		if j.Episode != episode || j.Hears() != engine.HearsWhole || j.JobRecord.ID == "" {
			continue
		}
		return j.State == JobFailed || j.State == JobStopped && !j.madeWay
	}
	return false
}

// turn is how a job with steps waits for the lane of each. The engine
// says which step the job is in, and that it waits, see engine.Turn, and
// the queue only which lane: the lane the newest turn asks for, said with
// the next record the engine writes, see heard. opts are the settings the
// job runs with, which say where its language model is: the API, or
// llama-server on another machine at LLMURL, are both not this one, issue
// #276.
func (q *queue) turn(job *Job, opts engine.Options) engine.Turn {
	onThisMachine := opts.Planner != "api" && opts.LLMURL == ""
	// The turn the job holds, let go of once it has asked for its next,
	// see engine.Turn. The engine asks for a job's turns one after another.
	var holding func()
	// Its record says which lane it hears in, and heard writes the record
	// whole while a turn is asked for, so it is read once, under the lock,
	// see jobLine.
	q.mu.Lock()
	rec := job.JobRecord
	q.mu.Unlock()
	return func(ctx context.Context, step string, waits func()) (context.Context, func(), error) {
		lane, kind := laneOfStep(rec, step, onThisMachine)
		// Which lane a step waits for and whether its model is on this
		// machine, so a log says why a transcription waited on a search.
		q.jobLine(zerolog.DebugLevel, job).Str("step", step).Str("lane", lane).
			Bool("model_here", onThisMachine).Msg("the job waits for its turn")
		if waits == nil {
			waits = func() {}
		}
		q.mu.Lock()
		job.asking = lane
		q.mu.Unlock()
		// Its ask found the lane taken. A job that says it waits already,
		// for its first turn, has nothing new in its record, so the queue
		// says the lane it waits for itself. Any other is told it with
		// the waiting the engine writes, see heard. Only the job's own
		// goroutine writes its step while it asks, so the step looked at
		// is the step it is in.
		asked := func() {
			q.mu.Lock()
			already := job.Step == engine.StepWaiting
			q.mu.Unlock()
			if already {
				q.update(job, func(j *Job) { j.Lane = lane })
			}
			waits()
		}
		// A turn taken back says so the moment it is, not once the step
		// has finished the piece it is in and asks again: the whole video,
		// put on hold by a search, kept its frame's motes and moved its
		// dots on for two seconds after Search, Tim's report of 24 October.
		// The lanes say so before the job that took it back says it waits
		// or has its turn, so news of that job is never news from before
		// the one it took the turn from went on hold.
		letGo := holding
		holding = nil
		stepCtx, release, err := q.lanes.takeTold(ctx, lane, kind, letGo, asked, waits)
		if err != nil {
			return nil, nil, err
		}
		holding = release
		return stepCtx, release, nil
	}
}

// heard keeps the record the engine wrote for a job as the job the window
// sees, see engine.Host. The lane goes with it, so the window is told the
// step and the lane it is in at once. How far the step before came is not
// how far this one is, so the progress starts again with it.
//
// The record of a job that ended, done and in no step or failed, waits
// for runJob, which tells it with how the job ended. Told at once, the
// window read a job running in no step as one waiting for its lane, and
// said Waiting to render while the app recorded the clips the render was
// of, found by the review of #655.
func (q *queue) heard(job *Job, rec engine.JobRecord) {
	if rec.Step == "" || rec.Step == engine.StepFailed {
		q.mu.Lock()
		job.ending = &rec
		job.wrote = true
		q.changed.WakeLocked()
		q.mu.Unlock()
		return
	}
	q.update(job, func(j *Job) {
		j.wrote = true
		if rec.Step != j.Step {
			j.Progress = nil
		}
		if j.asking != "" {
			j.Lane = j.asking
		}
		j.JobRecord = rec
	})
}

// onTheWay keeps what the engine said of the clips a job has on the way
// and the clips it has written.
func (j *Job) onTheWay(ev runlog.Event) {
	j.Underway, j.Written, j.Whole = ev.Underway, ev.Found, ev.Whole
	if j.Kind == engine.JobSearch {
		for _, u := range ev.Underway {
			if u.Clip != "" && !slices.Contains(j.Named, u.Clip) {
				j.Named = append(j.Named, u.Clip)
			}
		}
	}
}

// endsUnderway says whether clips on the way are said as their job ends:
// one that failed or stopped stays where it would have appeared, see
// engine.MakeClip. The job runs until runJob tells how it ended, so these
// wait for that news, the way the record it ended with does, see heard.
// Told at once, the window had a running job with a clip in a step no
// running work is in, and its card said the job's name, Make a clip,
// issue #829.
func endsUnderway(list []runlog.Underway) bool {
	return slices.ContainsFunc(list, func(u runlog.Underway) bool {
		return u.Step == engine.StepFailed || u.Step == engine.StepStopped
	})
}

// makesClips says whether a kind of job makes clips: a search and a clip
// made by hand. Called off by hand, such a job keeps its record and says
// Stopped with Continue, because what it did stays and can be carried on,
// and the clip list's Cancel and Continue take all of them at once.
func makesClips(kind string) bool {
	return kind == engine.JobSearch || kind == engine.JobClip
}

// stopsAsStopped says whether a kind of job called off by hand keeps its
// record and says Stopped with Continue: those that make clips, and the
// whole video being transcribed, whose Stop transcribing offers Continue
// transcribing, after a restart too. Found by the review of #458: its
// record was removed instead, and could take the record of the Continue
// clicked right after with it.
func stopsAsStopped(kind string) bool {
	return makesClips(kind) || kind == engine.JobTranscribe
}

// jobLabel is what a job is called, by what it does, the record it keeps
// or would keep.
func jobLabel(rec engine.JobRecord) string {
	switch {
	case rec.Kind == engine.JobRender && rec.Preview:
		return "Preview"
	case rec.Kind == engine.JobRender:
		return "Render"
	case rec.Kind == engine.JobClip:
		return "Make a clip"
	case rec.Hears() == engine.HearsAround:
		// The stretch around the clip chosen, see hearChosen.
		return "Transcribe around the clip"
	case rec.Hears() == engine.HearsPart:
		// The part of the clip chosen not heard yet, see hearChosen.
		return "Transcribe the clip"
	case rec.Hears() == engine.HearsWhole:
		return "Transcribe whole video"
	}
	return "Find clips"
}

// restore puts the jobs the episodes' records say were cut off, stopped
// by hand or failed into the queue, as the app starts, so each says so
// where its work was. See engine/jobs.go.
func (q *queue) restore(episodes []string) {
	longest := q.store.Settings().options().Max
	for _, episode := range episodes {
		for _, rec := range engine.ReadJobs(q.store.files, episode) {
			state := JobInterrupted
			switch rec.Step {
			case engine.StepFailed:
				state = JobFailed
			case engine.StepStopped:
				state = JobStopped
			}
			q.mu.Lock()
			q.next++
			job := &Job{ID: fmt.Sprintf("job-%d", q.next), Episode: episode, JobRecord: rec,
				Label: jobLabel(rec), State: state, Queued: rec.Asked,
				Lane: laneFor(rec.Kind), Holds: holdsOf(rec.Kind), Underway: rec.Underway(longest), cancel: func() {}, ctx: context.Background()}
			q.stampLocked(job)
			q.jobs = append(q.jobs, job)
			snapshot := *job
			q.mu.Unlock()
			q.emit(JobUpdate{Job: snapshot})
		}
	}
}

// refuse records a job that was never started, so the interface hears why
// in the same place it hears everything else about its jobs. with fills in
// what the job was asked to do, as addSteps does for one that starts.
func (q *queue) refuse(episode, kind, label, reason string, with ...func(*Job)) Job {
	lane := laneFor(kind)
	q.mu.Lock()
	q.next++
	job := &Job{ID: fmt.Sprintf("job-%d", q.next), Episode: episode, Kind: kind, Label: label,
		State: JobFailed, Error: reason, Queued: time.Now(), Lane: lane, Holds: holdsOf(kind),
		cancel: func() {}, ctx: context.Background()}
	for _, fill := range with {
		if fill != nil {
			fill(job)
		}
	}
	// It wrote nothing, so there is no record to carry on from, whatever
	// the record would have been.
	job.JobRecord.ID = ""
	q.stampLocked(job)
	q.jobs = append(q.jobs, job)
	snapshot := *job
	q.mu.Unlock()
	q.emit(JobUpdate{Job: snapshot})
	q.tell(snapshot)
	return snapshot
}

// closeIfIdle is how Relaunch asks the queue. When no job runs or waits,
// it takes no new job from now on and says yes, and reopen takes the no
// back, for a relaunch that did not happen. When work runs it says no and
// changes nothing. The looking and the closing are one step under the
// lock: a search started between Relaunch finding the queue idle and the
// app quitting was stopped half way by the quit, issue #382. What it
// waits for is relaunchWaits.
func (q *queue) closeIfIdle() (reopen func(), idle bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if slices.ContainsFunc(q.jobs, func(j *Job) bool { return j.going() && j.relaunchWaits() }) {
		return func() {}, false
	}
	q.relaunching = true
	return sync.OnceFunc(func() {
		q.mu.Lock()
		q.relaunching = false
		q.mu.Unlock()
	}), true
}

func (q *queue) list() []Job {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]Job, len(q.jobs))
	for i, j := range q.jobs {
		out[i] = *j
	}
	return out
}

func (q *queue) cancel(id string) {
	q.mu.Lock()
	var job *Job
	for _, j := range q.jobs {
		if j.ID == id {
			job = j
		}
	}
	if job == nil {
		q.mu.Unlock()
		return
	}
	if job.going() {
		job.callOff()
	}
	// Always said, also for a job that had already ended: the window asked
	// because it thinks the job is still going, and without an answer it
	// went on saying Cancelling for good.
	q.stampLocked(job)
	snapshot := *job
	q.mu.Unlock()
	q.emit(JobUpdate{Job: snapshot})
}

// How long a job is given to stop after it is told to. A render has an
// ffmpeg to end and a transcription has what it has heard to save, so
// stopping is not instant.
const stopWait = 15 * time.Second

// closeEpisode stops every job of an episode and lets nothing new be
// queued for it until the reopen it hands back is called. Closing and
// cancelling happen under one lock, so no job slips in between the two.
func (q *queue) closeEpisode(episode string) (reopen func()) {
	q.mu.Lock()
	q.closed[episode]++
	var told []Job
	for _, j := range q.jobs {
		if j.Episode != episode || !j.going() {
			continue
		}
		j.callOff()
		q.stampLocked(j)
		told = append(told, *j)
	}
	q.mu.Unlock()
	for _, j := range told {
		q.emit(JobUpdate{Job: j})
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			q.mu.Lock()
			if q.closed[episode]--; q.closed[episode] <= 0 {
				delete(q.closed, episode)
			}
			q.mu.Unlock()
		})
	}
}

// openEpisode lets work be queued for an episode again. An episode that was
// removed stays closed until it is added again: the app checks that an
// episode is in the library and then queues, and a removal that finished
// between the two let a job in for an episode that was gone.
func (q *queue) openEpisode(episode string) {
	q.mu.Lock()
	delete(q.closed, episode)
	q.mu.Unlock()
}

// waitEpisode waits until no job of an episode is running any more, and
// its goroutine is done, and says whether that happened within stopWait.
func (q *queue) waitEpisode(episode string) bool {
	return q.stopped(func(j *Job) bool { return j.Episode == episode && (j.State == JobRunning || j.alive) })
}

// stopped waits, at most stopWait, until no job that left picks is left,
// and says whether that happened in time.
func (q *queue) stopped(left func(*Job) bool) bool {
	timer := time.NewTimer(stopWait)
	defer timer.Stop()
	return q.until(func(jobs []*Job) bool { return !slices.ContainsFunc(jobs, left) }, timer.C)
}

// until waits until done holds for the jobs, and says whether it did
// before expire fired. It looks again at every change to a job, the
// moment it is made, see changed, never on a clock of its own. A nil
// expire never fires, which is how a test waits for as long as the work
// takes. done is called under the queue's lock, so it only reads.
func (q *queue) until(done func(jobs []*Job) bool, expire <-chan time.Time) bool {
	expired := false
	for {
		q.mu.Lock()
		if done(q.jobs) {
			q.mu.Unlock()
			return true
		}
		if expired {
			q.mu.Unlock()
			return false
		}
		changed := q.changed.WaitLocked()
		q.mu.Unlock()
		select {
		case <-changed:
		case <-expire:
			expired = true
		}
	}
}

// shutDown stops every job and the time of removed work, and waits, at
// most stopWait, for the running ones to end and their goroutines to be
// done. The app calls it on the way out. A render's ffmpeg and a
// transcription were left running after the app had gone, and a
// transcription keeps the file it writes open, so the next start found it
// half written by a program nobody could see.
func (q *queue) shutDown() bool {
	q.mu.Lock()
	q.shut = true
	// Removed work is forgotten by a timer of its own, which the process
	// ending stops in the app. The walks' bridge opens the app again in
	// the same process, on the same clock, and a timer left running
	// forgot the record of a search in the next walk's first video, found
	// in the review of the fix for issue #713.
	for _, stop := range q.removals {
		stop()
	}
	clear(q.removals)
	for _, j := range q.jobs {
		if j.going() {
			j.callOff()
			q.stampLocked(j)
		}
	}
	q.mu.Unlock()
	return q.stopped(func(j *Job) bool { return j.State == JobRunning || j.alive })
}

// carriedOnLocked says whether another job that waits or runs writes the
// same record as this one: Continue clicked while this one stopped.
func (q *queue) carriedOnLocked(job *Job) bool {
	for _, j := range q.jobs {
		if j != job && j.Episode == job.Episode && j.JobRecord.ID == job.JobRecord.ID &&
			(j.State == JobQueued || j.State == JobRunning) && j.ctx.Err() == nil {
			return true
		}
	}
	return false
}

// stopByHand calls off a job that keeps a record with Cancel or Stop
// transcribing. One that stopsAsStopped ends as work that stopped, not as
// work that is gone, and a render ends with its record forgotten, see
// runJob.
func (q *queue) stopByHand(id string) {
	q.mu.Lock()
	for _, j := range q.jobs {
		if j.ID == id && j.JobRecord.ID != "" {
			j.byHand = true
		}
	}
	q.mu.Unlock()
	q.cancel(id)
}

// makeWayForSearch readies the queue for a search of a video, asked for
// by Search or Continue. A search called off a moment ago may still be on
// its way out, and it writes the same record as it goes, so the new one
// waits for it. The new job would wait for it too, see
// waitForThoseBefore, but only once it is added, and the search that
// stopped has to have ended here, so that settle finds it stopped and its
// row says no more that it stopped. The video's transcription and the work on its clips go one
// at a time, so the whole video being transcribed stops, see
// makeWayForTranscribe. And a search that stopped is settled, since the
// new one writes a record of its own in its place.
func (q *queue) makeWayForSearch(path string) {
	for _, j := range q.list() {
		if j.Episode == path && j.Kind == engine.JobSearch && j.State == JobRunning && j.ctx.Err() != nil {
			q.waitJob(j.ID)
		}
	}
	q.stopTranscribing(path, "search")
	q.settle(path, engine.JobSearch, "")
}

// makeWayForTranscribe readies the queue for the whole video to be
// transcribed, asked for by Transcribe video or Continue transcribing. It
// says false while a search or a clip made by hand of the video runs,
// since those go first. The whole video's transcription that stopped is
// settled, since the new one writes the record again in its place. A part
// of a clip and the stretch around one keep theirs. The one before may
// still be on its way out, see carriedOnLocked.
func (q *queue) makeWayForTranscribe(path string) bool {
	for _, j := range q.list() {
		if j.Episode == path && makesClips(j.Kind) && j.going() {
			return false
		}
	}
	q.settle(path, engine.JobTranscribe, engine.TranscribeID)
	return true
}

// stopTranscribing stops the whole video's transcription the way Stop
// transcribing does, for a search or a clip made by hand of the video,
// see makeWayForTranscribe. What it heard stays. A part of a clip and the
// stretch around one are heard in turn with the search's window, not
// stopped by it, or the clip would wait for words for good.
func (q *queue) stopTranscribing(path, why string) {
	q.mu.Lock()
	stopped := q.stopWholeLocked(path)
	q.mu.Unlock()
	q.tellStopped(stopped, why)
}

// stopClips is Cancel at the head of the clip list: it calls off all the
// work on the clips of an episode, the search and every clip made by hand,
// the way stopByHand calls off one of them. It names the episode and not a
// job, so it needs nothing from the Go side first: Cancel takes effect the
// moment it is pressed, also before the search that Search asked for is in the
// queue. click is the press of Search or Continue the Cancel came after. A
// job that press asked for and that reaches the queue later is called off
// as it does, see addSteps. Both happen under the queue's lock, so
// whichever of the two calls comes first, the job never starts.
func (q *queue) stopClips(episode, click string) {
	q.mu.Lock()
	if click != "" {
		q.calledOff[episode] = click
	}
	var stopped []Job
	for _, j := range q.jobs {
		if j.Episode != episode || !makesClips(j.Kind) || !j.going() ||
			j.ctx.Err() != nil {
			continue
		}
		j.byHand = j.JobRecord.ID != ""
		j.callOff()
		q.stampLocked(j)
		stopped = append(stopped, *j)
	}
	q.mu.Unlock()
	for _, j := range stopped {
		q.emit(JobUpdate{Job: j})
	}
}

// settle marks the jobs of one kind of an episode that stopped, were cut
// off or failed, a search, a render, a clip made by hand or the whole
// video heard, as settled: carried on by a new job, or their row removed.
// A record id picks one of them, and "" all of that kind.
func (q *queue) settle(episode, kind, record string) {
	q.mu.Lock()
	var settled []Job
	for _, j := range q.jobs {
		if j.Episode == episode && j.Kind == kind && (record == "" || j.JobRecord.ID == record) &&
			j.unfinished() && j.JobRecord.ID != "" {
			j.State = JobSettled
			j.Away = nil
			q.stampLocked(j)
			settled = append(settled, *j)
		}
	}
	q.mu.Unlock()
	for _, j := range settled {
		theLog.jobLine(zerolog.InfoLevel, &j).Msg("the job that stopped is settled, nothing says it stopped any more")
		q.emit(JobUpdate{Job: j})
	}
}

// setAside marks each search of an episode that stopped by aside, and
// tells the window of those it changed.
func (q *queue) setAside(episode string, aside func(j *Job) bool) {
	q.mu.Lock()
	var changed []Job
	for _, j := range q.jobs {
		if j.Episode != episode || j.Kind != engine.JobSearch || !j.unfinished() {
			continue
		}
		if now := aside(j); now != j.Aside {
			j.Aside = now
			q.stampLocked(j)
			changed = append(changed, *j)
		}
	}
	q.mu.Unlock()
	for _, j := range changed {
		theLog.jobLine(zerolog.InfoLevel, &j).Bool("aside", j.Aside).Msg("the window was moved off the stopped search, or back onto it")
		q.emit(JobUpdate{Job: j})
	}
}

// forgetEpisode settles every job of a video that left the library and
// said how it ended, stopped, cut off or failed, so none of it says so any
// more. Tim removed a video, added the same file again, and its menu
// offered to carry on a transcription the video he added never had, his
// report of 24 October on #458. What the work folder still holds, when it was kept, comes
// back from its records when the video is added again, see addEpisodes.
func (q *queue) forgetEpisode(episode string) {
	q.mu.Lock()
	var settled []Job
	for _, j := range q.jobs {
		if j.Episode == episode && j.unfinished() {
			j.State = JobSettled
			q.stampLocked(j)
			settled = append(settled, *j)
		}
	}
	q.mu.Unlock()
	for _, j := range settled {
		theLog.jobLine(zerolog.InfoLevel, &j).Msg("the video left the library, nothing says how its job ended any more")
		q.emit(JobUpdate{Job: j})
	}
}

// settleRefused settles a job the queue refused, which failed before it
// wrote anything, so its row goes like one whose record was forgotten.
func (q *queue) settleRefused(id string) {
	q.mu.Lock()
	var settled []Job
	for _, j := range q.jobs {
		if j.ID == id && j.State == JobFailed && j.JobRecord.ID == "" {
			j.State = JobSettled
			j.Away = nil
			q.stampLocked(j)
			settled = append(settled, *j)
		}
	}
	q.mu.Unlock()
	for _, j := range settled {
		theLog.jobLine(zerolog.InfoLevel, &j).Msg("the job that was refused is settled, its row removed")
		q.emit(JobUpdate{Job: j})
	}
}

// waitJob waits, at most stopWait, until a job is no longer running and
// its goroutine is done.
func (q *queue) waitJob(id string) {
	q.stopped(func(j *Job) bool { return j.ID == id && (j.going() || j.alive) })
}

// runSafely runs a job and keeps the lane alive whatever happens around
// it. The work itself is guarded by run, but the lane also sets the job
// up and reports on it, and a panic there ended the goroutine that is the
// lane: every job queued after it waited for ever, and the app looked
// frozen with nothing to say why.
func (q *queue) runSafely(job *Job) {
	// Registered first, so it runs last, once everything the job does on
	// its way out is done, see alive.
	defer func() {
		q.mu.Lock()
		job.alive = false
		q.changed.WakeLocked()
		q.mu.Unlock()
	}()
	defer func() {
		if caught := recover(); caught != nil {
			q.jobLine(zerolog.ErrorLevel, job).Str("stack", string(debug.Stack())).Msgf("the job stopped unexpectedly: %v", caught)
			q.update(job, func(j *Job) {
				if j.State == JobRunning {
					j.State = JobFailed
					j.Error = fmt.Sprintf("%s stopped unexpectedly: %v", j.Label, caught)
					j.Progress = nil
				}
			})
		}
	}()
	q.runJob(job)
}

// waitForThoseBefore waits until the jobs of the same record that were
// still going when job was added can no longer write over its record:
// until each has written its record once, since every job writes it as it
// begins, also one called off before it began, see engine.Search, and a
// search until it has ended, since a search writes its record as it goes,
// see makeWayForSearch. Continue clicked while the one before had not yet
// begun started the new job beside it, and the one before wrote its
// record of another pass over the new one's, issue #827. The jobs are
// named as job is added, under the queue's lock, so a Cancel that came
// between Search and the search being added is no way past it, the way
// it was past makeWayForSearch. A whole video heard that stops writes no
// more, so Continue transcribing carries on while it still saves what it
// heard. Nothing waits on job meanwhile: it holds no turn of a lane.
func (q *queue) waitForThoseBefore(job *Job) {
	if len(job.after) == 0 {
		return
	}
	q.until(func([]*Job) bool {
		return !slices.ContainsFunc(job.after, func(j *Job) bool {
			return j.going() && (!j.wrote || j.Kind == engine.JobSearch)
		})
	}, nil)
}

// quietly is a function that never panics into its caller. What the queue
// hands its news to is the window's, and the queue must not die of it.
func quietly[T any](f func(T)) func(T) {
	if f == nil {
		return nil
	}
	return func(v T) {
		defer func() { _ = recover() }()
		f(v)
	}
}

func (q *queue) runJob(job *Job) {
	if (makesClips(job.Kind) || job.Kind == engine.JobTranscribe) && q.searched != nil {
		defer func() {
			q.mu.Lock()
			ended := *job
			q.mu.Unlock()
			q.searched(ended)
			q.mu.Lock()
			job.following = false
			q.changed.WakeLocked()
			q.mu.Unlock()
		}()
	}
	if q.uploads != nil && (job.Kind == engine.JobRender || job.Kind == jobWords || job.Kind == jobPolish || job.Kind == jobUpload) {
		defer func() {
			q.mu.Lock()
			ended := *job
			q.mu.Unlock()
			q.uploads(ended)
		}()
	}
	q.waitForThoseBefore(job)
	ctx := job.ctx
	if job.ask != nil {
		turnCtx, release, err := q.lanes.wait(job.ctx, job.ask)
		if err != nil {
			// Called off while it waited. Cancel has said so already.
			return
		}
		defer release()
		ctx = turnCtx
		// Called off in the moment its turn came, it does not start: it
		// said cancelled already, and nothing waits for a job that says
		// so, so work it did now would run on behind everyone's back.
		started := false
		q.update(job, func(j *Job) {
			if j.State == JobQueued && j.ctx.Err() == nil {
				j.State = JobRunning
				started = true
			}
		})
		if !started {
			return
		}
	} else {
		q.update(job, func(j *Job) {})
	}

	// What the job says as it goes is kept in a file in the episode's work
	// folder, detail lines too, for when something went wrong. Work that
	// belongs to no episode, a model being installed, keeps none, and
	// neither does one whose episode is gone, which would only make it a
	// work folder again.
	var out io.Writer = io.Discard
	if _, err := os.Stat(job.Episode); job.Episode != "" && err == nil {
		if f, err := engine.OpenJobLog(job.Episode, job.Kind, time.Now()); err == nil {
			defer f.Close()
			out = f
		}
	}
	log := runlog.New(out, false, true)
	// Where the part being heard began, so a new part is seen beginning.
	var partMu sync.Mutex
	partFrom := -1.0
	log.SetSink(func(ev runlog.Event) {
		// Detail lines are for bug reports, not for the interface.
		if ev.Kind == runlog.EventDetail {
			return
		}
		// A warning is in app.log too, which a report carries and the
		// job's own log in the video's work folder is not.
		// It is written from the job as it stands under the queue's lock,
		// since the step the job is in is written there while the engine
		// warns, see heard.
		if ev.Kind == runlog.EventWarn {
			q.mu.Lock()
			seen := *job
			q.mu.Unlock()
			theLog.jobLine(zerolog.WarnLevel, &seen).Msg(ev.Text)
		}
		copied := ev
		// A hearing that begins another part has saved the part before
		// it, so the library is read again: what it says was heard stays
		// true while a job hears a video in parts, not only once the job
		// ends. Read only when it ended, a share of the video worked out
		// from it went back each time the work went on to another part,
		// found by Tim on #458.
		if copied.Kind == runlog.EventProgress && copied.Covered > 0 {
			partMu.Lock()
			moved := partFrom >= 0 && copied.From != partFrom
			partFrom = copied.From
			partMu.Unlock()
			if moved && q.notify != nil {
				q.notify(job.Episode)
			}
		}
		if copied.Kind == runlog.EventUnderway {
			if endsUnderway(copied.Underway) {
				q.mu.Lock()
				job.endingWay = &copied
				q.mu.Unlock()
				return
			}
			q.update(job, func(j *Job) { j.onTheWay(copied) })
			return
		}
		q.update(job, func(j *Job) {
			j.Last = &copied
			if copied.Kind == runlog.EventProgress {
				j.Progress = &copied
			} else if copied.Kind == runlog.EventIdle {
				// Only the log says when nothing is in progress: a step
				// that ends inside a search leaves the search's line.
				j.Progress = nil
			}
		})
	})
	started := time.Now()
	q.jobLine(zerolog.InfoLevel, job).Msg("the job started")
	e := engine.NewEngine(log, q.store.machine)
	opts := jobOptions(q.store, e)
	project := engine.NewProject(e, job.Episode, opts)

	host := engine.Host{Turn: q.turn(job, opts), Changed: func(rec engine.JobRecord) { q.heard(job, rec) }}
	result, err := q.run(ctx, job, project, host)
	// A search called off by hand says so in its record before it says
	// it has ended, so the note is there whenever anyone looks, the app
	// quit a moment later included. A render called off by hand forgets
	// its record at the same point, once nothing it does can write it
	// again, so the record is gone by the time the window hears it ended.
	//
	// Continue may have been clicked while it stopped, and the job it
	// started writes the same record. That record is the newer job's, so
	// it is left alone. The look and the write are under the queue's lock,
	// so a job added at the same moment is either seen here or writes its
	// record after this one, found by the review of #458. The write ends in
	// a full flush and holds every job's news for as long, tens of
	// milliseconds on a slow drive. That is chosen: it happens once, on a
	// press of Stop or Cancel, and a write outside the lock could land
	// over the record of the job Continue started.
	q.mu.Lock()
	// The record the window is told a job called off by hand ends with:
	// the one written, or, when Continue has the record, this job's own.
	stopped := job.JobRecord.Stopped(time.Now())
	switch {
	case !job.byHand || !errors.Is(err, engine.ErrCancelled):
	// Stopped for the work on its clips, its record stays as the app
	// closing leaves it, so a quit before that work has ended has it
	// carried on once the app opens again, see transcribeCutOff.
	case job.madeWay:
	case stopsAsStopped(job.Kind) && q.carriedOnLocked(job):
	case stopsAsStopped(job.Kind):
		rec, found, serr := engine.StopJob(q.store.files, job.Episode, job.JobRecord.ID)
		if found {
			stopped = rec
		}
		if serr != nil {
			project.Log().Warn("could not note the search as stopped: %s", serr)
		}
	default:
		if rerr := engine.RemoveJob(q.store.files, job.Episode, job.JobRecord.ID); rerr != nil {
			project.Log().Warn("could not clear the record of the render: %s", rerr)
		}
	}
	q.mu.Unlock()
	log.SetSink(nil)
	q.update(job, func(j *Job) {
		j.Progress = nil
		j.Stopping = false
		j.Result = result
		if j.ending != nil {
			j.JobRecord, j.ending = *j.ending, nil
		}
		if j.endingWay != nil {
			j.onTheWay(*j.endingWay)
			j.endingWay = nil
		}
		j.following = makesClips(j.Kind) && q.searched != nil
		switch {
		case err == nil:
			j.State, j.Underway = JobDone, nil
		case errors.Is(err, engine.ErrCancelled) && j.byHand && stopsAsStopped(j.Kind):
			// Called off by hand, a search says Stopped, Click Continue,
			// because what it heard stays and it can be carried on.
			j.State, j.JobRecord = JobStopped, stopped
		case errors.Is(err, engine.ErrCancelled):
			j.State, j.Underway = JobCancelled, nil
		default:
			j.State = JobFailed
			j.Error = project.LastError()
			if j.Error == "" {
				j.Error = err.Error()
			}
		}
	})
	q.mu.Lock()
	seen := *job
	q.mu.Unlock()
	state, failed, written := seen.State, seen.Error, seen.Written
	ended := theLog.jobLine(zerolog.InfoLevel, &seen)
	if state == JobFailed {
		ended = theLog.jobLine(zerolog.ErrorLevel, &seen).Str("error", failed)
	}
	ended.Str("state", string(state)).Int("written", written).Int64("ms", time.Since(started).Milliseconds()).Msg("the job ended")
	q.moved(job.Episode)
	if q.notify != nil {
		q.notify(job.Episode)
	}
}

// jobOptions are the options a job runs with, the engine readied for it.
// Whatever is held to what a job makes takes them from here too, the size
// of the short the video preview draws the captions of among them, see
// serveCaptions, so the two never decide it apart.
func jobOptions(st *store, e *engine.Engine) engine.Options {
	opts := st.Settings().options()
	st.setUp(e, &opts)
	return opts
}

// setUp readies the engine and the options a job runs with: the speech
// model the app carries, unless a test handed the store stand-ins, see
// store.standIns.
func (st *store) setUp(e *engine.Engine, o *engine.Options) {
	if st != nil && st.standIns != nil {
		st.standIns(e, o)
		return
	}
	e.OpenRecognizer = asr.Open
}

// run does the work of a job and turns a panic into a job that failed. A
// desktop app that dies takes the interface, the other lane and whatever
// was being transcribed with it, and one bad episode is not worth that.
// The job's error is the line its toast shows, and the stack goes to the
// app's log only: a toast that held the whole stack was a screen of Go
// nobody could read, issue #604.
func (q *queue) run(ctx context.Context, job *Job, project *engine.Project, host engine.Host) (result string, err error) {
	defer func() {
		if caught := recover(); caught != nil {
			q.jobLine(zerolog.ErrorLevel, job).Str("stack", string(debug.Stack())).Msgf("the job stopped unexpectedly: %v", caught)
			err = fmt.Errorf("%s stopped unexpectedly: %v", job.Label, caught)
		}
	}()
	if job.steps != nil {
		return job.steps(ctx, project, host)
	}
	return job.work(ctx, project)
}

// jobLine starts a line of the app's log about a job that may be
// running, read under the queue's lock. A job's kind is its record's, and
// heard writes the record whole from whichever goroutine let a lane go
// and told the job it waits, while the job's own goroutine writes a line.
// Found by the step path's race test, issue #613.
func (q *queue) jobLine(level zerolog.Level, job *Job) *zerolog.Event {
	q.mu.Lock()
	seen := *job
	q.mu.Unlock()
	return theLog.jobLine(level, &seen)
}

func (q *queue) update(job *Job, change func(*Job)) {
	q.mu.Lock()
	was := job.going()
	change(job)
	q.stampLocked(job)
	snapshot := *job
	q.mu.Unlock()
	q.emit(JobUpdate{Job: snapshot})
	if was && snapshot.State == JobFailed {
		q.tell(snapshot)
	}
}

// Render queues rendering clips of a plan. The render keeps a record of
// the clips it has finished, so one that is cut off carries on with the
// rest, see search.go.
func (s *FrameFairy) Render(path string, req engine.RenderRequest) Job {
	return s.render(path, req, nil)
}

// Jobs lists queued, running and finished jobs.
// The searches and renders cut off the last time are in it once the
// first look has restored them, see lookFirst.
func (s *FrameFairy) Jobs() []Job {
	s.store.afterFirstLook()
	return s.jobs.list()
}

// CancelJob stops a job, or takes it out of the queue.
func (s *FrameFairy) CancelJob(id string) {
	// A search or a render takes its record with it, see search.go.
	if s.cancelSteps(id) {
		return
	}
	s.jobs.cancel(id)
}

// StopClipWork is Cancel at the head of the clip list: it stops all the
// work on the clips of an episode, and the search the press of Search or
// Continue named click asked for, whether or not that has reached the Go
// side yet, see stopClips.
func (s *FrameFairy) StopClipWork(path, click string) {
	if !s.store.Known(path) {
		return
	}
	s.jobs.stopClips(path, click)
}
