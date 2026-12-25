package main

import (
	"context"
	"encoding/json"
	"errors"
	"hash/maphash"
	"math"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/rs/zerolog"

	"framefairy/engine"
	"framefairy/engine/runlog"
)

// VideoState is what the workspace shows of one video, read at one
// moment and sent whole, issue #606: its status, its clips, how often
// each part of it was searched and its jobs, with the clips each job has
// on the way. The window keeps the one with the largest Rev, see
// EpisodeSession in frontend/src/lib/session.svelte.ts, so it shows what
// the Go side says instead of working it out from pings.
type VideoState struct {
	Video string `json:"video"`
	// Rev is taken from the clock of the jobs, Job.Seq, as the jobs are
	// read, and the rest is read after them. So a state whose Rev is
	// larger than a job's Seq was read after that job's news was sent,
	// and holds every clip the job had said it wrote by then. An edit
	// takes a number from the same clock once it is written, see
	// ClipEntry.Rev, so a state read before the edit is never taken
	// over its answer.
	Rev    uint64               `json:"rev"`
	Status engine.EpisodeStatus `json:"status"`
	Clips  []ClipEntry          `json:"clips"`
	Jobs   []Job                `json:"jobs"`
	// Window is the video's window, with its limits, see WindowView, or
	// nil while the video cannot be read.
	Window *WindowView `json:"window"`
	// Heard is what of the video is heard, see HeardView.
	Heard HeardView `json:"heard"`
	// Marking is where I and O can make a clip, see engine.MarkingOf, or
	// nil while the video's length is not known: the keys are offered
	// then and the engine says why a clip could not be made.
	Marking *engine.Marking `json:"marking"`
	// Cards changes whenever the cards of what the video says do, the
	// transcript search's, see Sentences and engine.Episode.SaidStamp.
	// The window reads them again when it changes, and only then.
	Cards string `json:"cards"`
	// PutBack is how many seconds removed work can be put back before it
	// is forgotten, removalTime, so the row of work just removed runs
	// down for as long as Go keeps the work before Go has answered, and
	// the window keeps no time of its own for it. A removed clip's row is
	// news and keeps the window's time, since Undo puts it back whenever.
	PutBack float64 `json:"putBack"`
	// Chosen is the key of the clip chosen, by a hand or by the app, see
	// choose.go, or nothing. It is read after the clips, and chosen from
	// them and the jobs, so a clip the app chose comes with the state that
	// holds it.
	Chosen string `json:"chosen"`
	// Made is the clip chosen when I or O asked for it, see MadeView, or
	// nil when the clip chosen was chosen any other way. It comes in the
	// state that chooses the clip, whether that holds its card or the
	// clip written, so the window puts the playhead on it once, as the
	// clip is chosen.
	Made *MadeView `json:"made,omitempty"`
	// Turns is the clip chosen as it will be once one of its parts is
	// rotated a quarter further, see Turns. A state sent leaves it out
	// when the window has it as it is, see telling.trim. A state read by
	// a call always has it.
	Turns *Turns `json:"turns,omitempty"`
	// Order is, in a state sent to the window, every clip of the video in
	// the order of Clips in a state read, by its key and its hash. Clips
	// then holds only the clips the window was not sent as they are now,
	// see videoNews.trim, so a state of a video whose clips did not change
	// stays small. A state read by a call holds every clip and no Order.
	// A state sent of a video with no clips has an Order with nothing in
	// it, never none, so the window keeps it and knows the next Kept.
	// See docs/decisions/2026-11-13-a-state-sends-only-the-clips-that-changed.md.
	Order []ClipMark `json:"order,omitzero"`
	// Kept says, in a state sent to the window, that its clips are those
	// of the state sent before, all of them as they were and in the same
	// order, so it holds neither clips nor Order: a state that named
	// every clip went over the 8 KB Wails sends inline at about 95 clips.
	Kept bool `json:"kept,omitempty"`
}

// HeardView is what of a video is heard, as the workspace draws it: on
// the range picker, as the parts not heard yet in the clip column and in
// how much of a window a row says is transcribed. The engine says it, see
// engine.Episode.Reached, so the window keeps no mark of its own, #610.
type HeardView struct {
	// Saved is every part the transcript on disk holds, all of the video
	// once it is transcribed.
	Saved [][2]float64 `json:"saved"`
	// Heard is every part heard, saved or still being heard, which only
	// ever grows, see engine.Episode.Reached.
	Heard [][2]float64 `json:"heard"`
	// Unheard is what of the video Heard does not hold, gaps under a
	// second left out, see engine.NotHeard.
	Unheard [][2]float64 `json:"unheard"`
	// Whole is the part of Unheard that Transcribe whole video works on,
	// see wholePart, which the range picker frames, or nil while the
	// whole video is not being transcribed.
	Whole *[2]float64 `json:"whole"`
}

// wholePart is the part of unheard the video's transcription to its end
// works on, of the jobs of the video: the part it hears, which begins
// where its hearing has reached, or while it waits its turn the part it
// hears next, the first. It is nil while no such transcription runs or
// waits, and once it was told to stop.
func wholePart(jobs []Job, unheard [][2]float64) *[2]float64 {
	j := wholeJob(jobs)
	if j == nil || len(unheard) == 0 {
		return nil
	}
	part := unheard[0]
	if j.State == JobRunning && j.Step == engine.StepHearing && j.Progress != nil && j.Progress.Covered > 0 {
		// What is heard reaches the edge of the hearing, so the part it
		// hears begins there, give or take the rounding of the two.
		edge := j.Progress.Covered
		if i := slices.IndexFunc(unheard, func(g [2]float64) bool { return math.Abs(g[0]-edge) < 0.5 }); i >= 0 {
			part = unheard[i]
		}
	}
	return &part
}

// heardView is what of the video at path is heard, from its status, on
// a video of duration seconds, or nought while that is not known.
func (s *FrameFairy) heardView(path string, status engine.EpisodeStatus, duration float64) HeardView {
	saved := status.HeardIn(duration)
	if saved == nil {
		saved = [][2]float64{}
	}
	// A transcript out of date will be read again, and a work folder that
	// is gone holds nothing heard, so what was heard means nothing then.
	restart := status.TranscriptStale || !status.Work
	heard := s.store.machine.Episode(path).Reached(saved, restart)
	v := HeardView{Saved: saved, Heard: heard, Unheard: [][2]float64{}}
	if v.Heard == nil {
		v.Heard = [][2]float64{}
	}
	if duration > 0 {
		v.Unheard = append(v.Unheard, engine.NotHeard(heard, duration)...)
	}
	return v
}

// ClipMark is a clip in a state sent to the window, by its key and its
// hash, see VideoState.Order.
type ClipMark struct {
	Key  string `json:"key"`
	Hash string `json:"hash"`
}

// State reads the state of a video as it is now, see VideoState. It is
// what the workspace opens with and what it reads again after its own
// changes, and what is sent to it as the video's work goes on, see
// videoNews. Reading it is also where the app chooses a clip from what
// it read, so a read can change the clip chosen and write it to
// chosen.json, see chosenFor, and where it starts hearing what of that
// clip is not heard yet, so a read can queue a transcription, see
// hearChosen.
func (s *FrameFairy) State(ctx context.Context, path string) (VideoState, error) {
	if !s.store.Known(path) {
		return VideoState{}, errNotInLibrary
	}
	// The transcript first. The status says what it heard and the window
	// is fitted to its lines, and both take it from this one read, where
	// each read the files for itself before, #800.
	if read, err := s.heardIn(path); err == nil && read != nil {
		languageAside(path, read.Transcript)
	}
	jobs, rev := s.jobs.ofVideo(path)
	st := VideoState{Video: path, Rev: rev, Jobs: jobs, Status: s.episode(path, jobs), PutBack: removalTime.Seconds()}
	plans := st.Status.Plans
	if st.Status.Missing {
		// A video whose file is gone keeps its clips, see Clips.
		plans = s.plansOf(path)
	}
	info := s.probes.lastOf(path)
	if !st.Status.Missing {
		// A video that cannot be read now still has its status, its jobs
		// and its clips, as a missing one does, so the workspace says what
		// it can.
		if probed, err := s.probe(ctx, path); err != nil {
			theLog.line(zerolog.WarnLevel, "app").Str("video", filepath.Base(path)).Err(err).Msg("the video could not be read for its state")
		} else {
			info = probed
		}
	}
	st.Clips = s.clipsOf(path, plans, info, st.Status.Heard)
	st.Heard = s.heardView(path, st.Status, info.Duration)
	st.Heard.Whole = wholePart(st.Jobs, st.Heard.Unheard)
	st.Cards = s.saidStamp(path, plans, info)
	searchesEnded(st.Jobs, st.Status, info.Duration)
	if !st.Status.Missing {
		st.Window = s.windowFor(ctx, path, st, info.Duration)
		st.Marking = engine.MarkingOf(st.Status.HeardIn(info.Duration), st.Status.Said, info.Duration, taken(plans, st.Jobs))
	}
	st.Chosen, st.Made = s.chosenFor(path, st)
	st.Turns = s.turnsOf(path, plans, st.Chosen, st.Clips, info)
	s.hearChosen(path, st, info.Duration)
	return st, nil
}

// MadeView is the clip I or O asked for while it is the clip chosen. A
// clip made with I or O is made around the playhead, so the playhead is
// on it from the state that chooses it, and it is never dimmed, issue
// #781. Paused, the playhead goes to its start once that is known.
type MadeView struct {
	Key string `json:"key"`
	// At is where the playhead goes on it while the video is paused: the
	// start of its first piece, once its pieces are known. Until then nil,
	// and the playhead stays where I or O was pressed, rather than going
	// to a start guessed first, issue #1088. Written, it is where the clip
	// started as it was written, and stays that: an edit of the clip
	// afterwards moves nothing, so a hand at work elsewhere in the list is
	// not pulled back to it. States go out a few times a second, so a clip
	// can be written before any of them said its pieces, issue #1134.
	At *float64 `json:"at,omitempty"`
}

// madeOf is the clip made as st has it, see MadeView, with the lock held.
func (p *picked) madeOf(st VideoState) *MadeView {
	if p.madeAt == nil {
		for _, c := range st.Clips {
			if c.Key == p.made && len(c.Segments) > 0 {
				at := c.Segments[0].Start
				p.madeAt = &at
			}
		}
	}
	v := &MadeView{Key: p.made, At: p.madeAt}
	j := card(st.Jobs, p.made)
	if v.At != nil || j == nil {
		return v
	}
	for _, u := range j.Underway {
		if u.Clip == p.made && len(u.Pieces) > 0 {
			at := u.Pieces[0][0]
			v.At = &at
		}
	}
	return v
}

// languageAside reads the language of a video's words on a goroutine of
// its own, beside the rest of its state. The clip list names each clip's
// captions by it, see captionsOf, and it is read once for each read of
// the transcript, which a first state would otherwise wait on before
// the clip list, about a millisecond and a half. A panic in it is
// logged and ends only it, and the words then have no language, as
// words too few to tell have none.
func languageAside(path string, t *engine.Transcript) {
	if t == nil || t.LanguageRead() {
		return
	}
	go func() {
		defer func() {
			if caught := recover(); caught != nil {
				theLog.line(zerolog.ErrorLevel, "app").Str("video", filepath.Base(path)).Str("stack", string(debug.Stack())).Msgf("reading the language of the words stopped unexpectedly: %v", caught)
			}
		}()
		t.Language()
	}()
}

// stamp takes the next number of the clock the jobs and the states of
// the videos share, see VideoState.Rev. It does nothing without a queue,
// which is what a test that builds the service by hand may have.
func (s *FrameFairy) stamp() uint64 {
	if s.jobs == nil {
		return 0
	}
	return s.jobs.stamp()
}

// told says a video's state changed, so it is sent to the window.
func (s *FrameFairy) told(path string) {
	s.news.changed(path)
}

// How often a video's state is sent at most while its work goes on.
const newsEvery = 250 * time.Millisecond

// videoNews sends the state of a video to the window each time it
// changed: at most four times a second for each video, and always once
// more after the last change, so what the window has in the end is what
// is there. A change while a send is due is in that send, because the
// state is read when it is sent, not when it changed. Like every method
// here it does nothing on a nil videoNews, which is what a test that
// builds the service by hand has.
type videoNews struct {
	read func(path string) (VideoState, error)
	send func(VideoState)

	mu   sync.Mutex
	due  map[string]*telling
	shut bool
}

// telling is when a video's state was last sent, and the send due.
type telling struct {
	last  time.Time
	timer *time.Timer
	// sends is the sends asked for that have not ended, the one due last,
	// each closed once it has ended, so what waits on the news can tell
	// that it is all out, see sendDue in bridge_test.go.
	sends []chan struct{}
	// sent is the hash of each clip as the window was last sent it, by
	// its key, see trim. Only the send that holds sending reads or
	// changes it.
	sent map[string]string
	// order is the Order of the state sent last, nil until a state was.
	order []ClipMark
	// turns is the hash of the Turns the window was last sent, see trim.
	turns string
	// whole says the next state goes with every clip, because the window
	// lost track of what it was sent, see SendWhole.
	whole bool
	// sending is held while the state is read and sent, so the states of
	// a video go out one at a time, in the order they were read. Two
	// sends of one video at once, one begun while the other still read,
	// could end the other way round, and the older state went out last.
	// A send whose timer has fired waits on it before it takes anything,
	// so its timer stays set while it waits, and the changes that come
	// meanwhile join it: one send runs and one waits, however slow a read
	// is. A channel of one, so a send that waits on it is one a synctest
	// bubble sees waiting.
	sending chan struct{}
}

func newVideoNews(read func(string) (VideoState, error), send func(VideoState)) *videoNews {
	return &videoNews{read: read, send: quietly(send), due: map[string]*telling{}}
}

// changed says the state of the video at path changed.
func (n *videoNews) changed(path string) {
	if n == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.shut {
		return
	}
	t := n.due[path]
	if t == nil {
		t = &telling{sending: make(chan struct{}, 1)}
		n.due[path] = t
	}
	if t.timer != nil {
		return
	}
	wait := max(0, time.Until(t.last.Add(newsEvery)))
	sent := make(chan struct{})
	t.sends = append(t.sends, sent)
	t.timer = time.AfterFunc(wait, func() {
		n.tell(path, t)
		n.ended(t, sent)
	})
}

// ended says a send has ended.
func (n *videoNews) ended(t *telling, sent chan struct{}) {
	n.mu.Lock()
	t.sends = slices.DeleteFunc(t.sends, func(c chan struct{}) bool { return c == sent })
	n.mu.Unlock()
	close(sent)
}

// tell reads the state of the video and sends it, once the send before it
// has ended. A change from the moment it begins is due again, after the
// wait.
func (n *videoNews) tell(path string, t *telling) {
	t.sending <- struct{}{}
	defer func() { <-t.sending }()
	n.mu.Lock()
	// The app may have quit while the send before this one went out.
	if n.shut {
		n.mu.Unlock()
		return
	}
	t.timer = nil
	t.last = time.Now()
	if t.whole {
		t.whole = false
		t.sent, t.order, t.turns = nil, nil, ""
	}
	n.mu.Unlock()
	st, err := n.read(path)
	if errors.Is(err, errNotInLibrary) {
		// The video left the library, and there is nobody to tell.
		n.mu.Lock()
		if t.timer == nil && n.due[path] == t {
			delete(n.due, path)
		}
		n.mu.Unlock()
		return
	}
	if err != nil {
		theLog.line(zerolog.WarnLevel, "app").Str("video", filepath.Base(path)).Err(err).Msg("the state of the video could not be read")
		return
	}
	n.send(t.trim(st))
}

// trim leaves out of a state the clips the window was last sent as they
// are now, and says every clip in Order, see VideoState.Order, or, when
// not one clip changed, leaves out the clips and the order both, see
// VideoState.Kept. A video's
// state is sent about four times a second while its work goes on, and
// whole it was a kilobyte for every clip, though the clips seldom
// change: the window then fetched every one of them over a request of
// its own, which Wails makes for an event over 8 KB.
func (t *telling) trim(st VideoState) VideoState {
	if st.Turns != nil {
		if st.Turns.hash != "" && st.Turns.hash == t.turns {
			st.Turns = nil
		} else {
			t.turns = st.Turns.hash
		}
	}
	sent := make(map[string]string, len(st.Clips))
	order := make([]ClipMark, 0, len(st.Clips))
	changed := []ClipEntry{}
	for _, c := range st.Clips {
		c.Hash = ""
		h := clipHash(c)
		sent[c.Key] = h
		order = append(order, ClipMark{Key: c.Key, Hash: h})
		if t.sent[c.Key] != h {
			c.Hash = h
			changed = append(changed, c)
		}
	}
	was := t.order
	t.sent, t.order = sent, order
	if was != nil && len(changed) == 0 && slices.Equal(was, order) {
		st.Clips, st.Kept = []ClipEntry{}, true
		return st
	}
	st.Clips, st.Order = changed, order
	return st
}

// clipHash is what a clip holds, as a short text. A hash only ever meets
// hashes of the same run of the app, so its seed is the run's own.
func clipHash(c ClipEntry) string {
	var h maphash.Hash
	h.SetSeed(clipSeed)
	if err := json.NewEncoder(&h).Encode(c); err != nil {
		// Nothing in a clip fails to marshal. Should it, the clip is
		// sent every time.
		return ""
	}
	return strconv.FormatUint(h.Sum64(), 36)
}

// clipSeed is the seed of every clipHash of this run of the app.
var clipSeed = maphash.MakeSeed()

// sendWhole says the next state of the video goes with every clip, and
// that it is due.
func (n *videoNews) sendWhole(path string) {
	if n == nil {
		return
	}
	n.mu.Lock()
	if t := n.due[path]; t != nil {
		t.whole = true
	}
	n.mu.Unlock()
	n.changed(path)
}

// SendWhole sends the state of a video with every clip, for a window
// that was sent a clip by its key alone and does not have it, after it
// was opened again, see VideoState.Order.
func (s *FrameFairy) SendWhole(path string) error {
	if !s.store.Known(path) {
		return errNotInLibrary
	}
	theLog.line(zerolog.InfoLevel, "app").Str("video", filepath.Base(path)).Msg("the window asked for the state of the video with every clip")
	s.news.sendWhole(path)
	return nil
}

// stop sends nothing more, as the app quits, and returns once a send
// under way has ended. A state read before the stop is never sent after
// it: in a walk, the app opened again numbers its states from the start,
// and a late state of the app that closed would be newer than all of
// them, see VideoState.Rev.
func (n *videoNews) stop() {
	if n == nil {
		return
	}
	n.mu.Lock()
	n.shut = true
	var going []chan struct{}
	for _, t := range n.due {
		if t.timer != nil && t.timer.Stop() {
			// The send not begun yet is the one asked for last.
			t.timer = nil
			close(t.sends[len(t.sends)-1])
			t.sends = t.sends[:len(t.sends)-1]
		}
		going = append(going, t.sends...)
	}
	n.mu.Unlock()
	for _, sent := range going {
		<-sent
	}
}

// How a video stands with its work, engine.EpisodeStatus.Stands, which
// the sidebar draws as the video's dot. The sidebar once worked it out
// for itself from the status and the search, and a search set aside still
// marked the video, #436. A video transcribed whole with no clips is
// ready to search, and the rest, a video not yet transcribed whole,
// stands as nothing worth a mark.
const (
	// standsFailed is a video whose file is gone, or whose search failed.
	standsFailed = "failed"
	// standsLook is a video that needs a look: its search stopped or was
	// cut off, or its file changed since it was transcribed.
	standsLook = "look"
	// standsMade is a video with clips found or made in it.
	standsMade = "made"
	// standsReady is a video transcribed whole and fine, with no clips
	// yet: ready to search. Without it, it stood as nothing, a grey dot
	// in the colour of a lit row, which the user read as something wrong.
	standsReady = "ready"
)

// searchStanding is how the newest search of a video stands, see
// searchStands.
type searchStanding int

const (
	searchQuiet searchStanding = iota
	searchFailed
	searchStopped
)

// standing is how the video whose status is st stands with its search: a
// file gone and a failed search first, then what needs a look, then
// clips made, then transcribed whole.
func standing(st engine.EpisodeStatus, search searchStanding) string {
	switch {
	case st.Missing || search == searchFailed:
		return standsFailed
	case search == searchStopped || st.TranscriptStale:
		return standsLook
	case len(st.Plans) > 0:
		return standsMade
	case st.Transcribed:
		return standsReady
	}
	return ""
}

// searchStands is how the newest search among a video's jobs stands: of
// the newest search there is, only a failed one, or one that stopped or
// was cut off, counts. A search set aside, whose window a hand moved off,
// says nothing, #436. A search that runs says nothing either: that the
// video is busy is what the sidebar shows from its jobs and from the
// presses on their way.
func searchStands(jobs []Job) searchStanding {
	var last *Job
	for i := range jobs {
		if jobs[i].Kind == engine.JobSearch {
			last = &jobs[i]
		}
	}
	switch {
	case last == nil || last.Aside:
		return searchQuiet
	case last.State == JobFailed:
		return searchFailed
	case last.State == JobStopped || last.State == JobInterrupted:
		return searchStopped
	}
	return searchQuiet
}

// searchesEnded says of each search among jobs that is done or stopped
// how it ended, from the video's status and its length, see
// engine.SearchEnded.
func searchesEnded(jobs []Job, status engine.EpisodeStatus, duration float64) {
	heard := status.HeardIn(duration)
	for i := range jobs {
		j := &jobs[i]
		if j.Kind != engine.JobSearch || (j.State != JobDone && !j.unfinished()) {
			continue
		}
		j.Ended = engine.SearchEnded(j.JobRecord, j.State == JobDone, j.Written+j.Carried, heard, duration)
	}
}

// taken is where I and O make no clip among a video's plans and jobs,
// see engine.Taken, told which jobs run and which stopped.
func taken(plans []engine.PlanSummary, jobs []Job) [][2]float64 {
	var running, stopped []runlog.Underway
	for i := range jobs {
		if jobs[i].unfinished() {
			stopped = append(stopped, jobs[i].Underway...)
		} else {
			running = append(running, jobs[i].Underway...)
		}
	}
	return engine.Taken(plans, running, stopped)
}
