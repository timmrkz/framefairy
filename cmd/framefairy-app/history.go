package main

import (
	"errors"
	"path/filepath"
	"sync"
	"time"

	"framefairy/engine"

	"github.com/rs/zerolog"
)

// ---------------------------------------------------------------------------
// Undo and redo
//
// Everything a person does to an episode's clips can be taken back: a trim,
// a cut, the crop frame, the caption box, a word, the caption face and size,
// a clip removed, a search removed, and the window on the range picker
// moved or made longer or shorter. Each is one step, and the steps of an
// episode are kept while the app is open. Jobs are not in it, because they
// make things rather than change them, and neither is the window a search
// moves on by itself, nor moving about the episode or anything in the
// settings but the caption height, which is moved in the workspace like
// everything else here.
//
// Nothing is kept when the app closes. Everything is saved the moment it is
// done, so there is nothing to lose by closing, and a history that outlived
// the session would have to survive searches that replace what it knew.
// ---------------------------------------------------------------------------

// historyDepth is how many steps back an episode goes. Each step is a copy
// of the plans it touched, a few kilobytes, so this is generous.
const historyDepth = 200

type step struct {
	change *engine.Change
	// captionY is the caption height before and after, when the step
	// moved it. It is an app setting rather than a file of the episode.
	captionY *[2]float64
	// window is the window on the range picker before and after, when a
	// hand moved it, see ChooseWindow. Before is nil for an episode that
	// had none kept.
	window *[2]*KeptWindow
	// playhead is where the playhead stood before and after, when the
	// step was a gesture on the clip timeline that took it along, like an
	// edge dragged. Taking the edge back takes the playhead back with it,
	// because the hand moved both.
	playhead *[2]float64
}

// history is the undo and redo of one episode.
type history struct {
	// mu is held for a whole edit, from before it to after, so two edits
	// of one episode never take their pictures of the files in between
	// each other, and an undo never lands in the middle of an edit.
	mu   sync.Mutex
	undo []step
	redo []step
	// picked is the clip chosen and the window, with a lock of its own.
	picked picked
	// crops is the way back from the crop brought to where the app
	// places it, with a lock of its own, see cropback.go.
	crops cropBacks
	// captions is the way back from the captions put back as they start
	// out, with a lock of its own, see captionsback.go.
	captions captionsBacks
}

func (s *FrameFairy) historyOf(path string) *history {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.histories == nil {
		s.histories = map[string]*history{}
	}
	h := s.histories[path]
	if h == nil {
		h = &history{}
		s.histories[path] = h
	}
	return h
}

func (s *FrameFairy) forget(path string) {
	s.mu.Lock()
	delete(s.histories, path)
	s.mu.Unlock()
	s.store.machine.Forget(path)
}

// edit runs one edit of an episode and remembers what it changed. An edit
// that changed nothing is no step. One that failed part of the way, like a
// search removed from some of its plans but not all, is a step for what it
// did change.
func (s *FrameFairy) edit(path string, fn func() error) error {
	return s.editMoving(path, nil, fn)
}

// editMoving is edit for a gesture that moved the playhead as well, with
// where it stood before and after. The playhead is part of the step, never
// a step of its own: a gesture that changed nothing is still no step.
func (s *FrameFairy) editMoving(path string, playhead *[2]float64, fn func() error) error {
	return s.editing(path, playhead, false, fn)
}

// editWhole is edit for an edit that is done whole or not at all: one
// that failed part of the way takes back what it wrote, the caption height
// too, and is no step.
func (s *FrameFairy) editWhole(path string, fn func() error) error {
	return s.editing(path, nil, true, fn)
}

func (s *FrameFairy) editing(path string, playhead *[2]float64, whole bool, fn func() error) error {
	asked := s.clock()
	h := s.historyOf(path)
	h.mu.Lock()
	defer h.mu.Unlock()
	held := s.clock()
	ep := s.store.machine.Episode(path)
	before := ep.TakeSnapshot(s.store.records)
	read := s.clock()
	heightWas := s.store.Settings().CaptionY
	err := fn()
	if err != nil {
		theLog.line(zerolog.DebugLevel, "app").Str("video", filepath.Base(path)).Err(err).Msg("an edit of the clips was refused")
	}
	written := s.clock()
	// A search can land a clip while the edit runs. It is not the edit's.
	change := engine.ChangeBetween(before, ep.TakeSnapshot(s.store.records)).LeaveOutNewClips()
	if change != nil {
		s.told(path)
	}
	if err != nil && whole && s.takeBack(path, change, heightWas) {
		return err
	}
	slowEdit(path, asked, held, read, written, s.clock())
	heightNow := s.store.Settings().CaptionY
	st := step{change: change}
	if heightWas != heightNow {
		st.captionY = &[2]float64{heightWas, heightNow}
	}
	if change != nil && playhead != nil && playhead[0] != playhead[1] {
		st.playhead = playhead
	}
	if change != nil || st.captionY != nil {
		h.undo = append(h.undo, st)
		if len(h.undo) > historyDepth {
			h.undo = h.undo[len(h.undo)-historyDepth:]
		}
		h.redo = nil
	}
	return err
}

// Undone is what an undo or a redo did: whether there was anything to do,
// and the clip it changed, so the interface can show it.
type Undone struct {
	Done bool   `json:"done"`
	Clip string `json:"clip,omitempty"`
	// Window is where the step put the window, when it moved it.
	Window *KeptWindow `json:"window,omitempty"`
	// Playhead is where the step put the playhead, when it moved it.
	Playhead *float64 `json:"playhead,omitempty"`
}

// Undo takes back the last thing done to an episode's clips.
func (s *FrameFairy) Undo(path string) (Undone, error) {
	return s.step(path, true)
}

// Redo does again what the last undo took back.
func (s *FrameFairy) Redo(path string) (Undone, error) {
	return s.step(path, false)
}

func (s *FrameFairy) step(path string, back bool) (Undone, error) {
	if !s.store.Known(path) {
		return Undone{}, errNotInLibrary
	}
	// Told last, once the step is written and the history let go of.
	defer s.told(path)
	h := s.historyOf(path)
	h.mu.Lock()
	defer h.mu.Unlock()
	from, to := &h.undo, &h.redo
	if !back {
		from, to = to, from
	}
	if len(*from) == 0 {
		return Undone{}, nil
	}
	st := (*from)[len(*from)-1]

	// Only the files of this episode, judged by where they lead, the way
	// every other call is.
	if st.change != nil {
		for _, file := range st.change.Files() {
			if !s.store.Known(file) {
				return Undone{}, errNotInLibrary
			}
		}
	}
	var shown engine.ClipRef
	if st.change != nil {
		var err error
		if back {
			shown, err = st.change.Undo()
		} else {
			shown, err = st.change.Redo()
		}
		if errors.Is(err, engine.ErrChangedSince) {
			return Undone{}, lost(from)
		}
		if err != nil {
			return Undone{}, err
		}
	}
	// The caption height is one setting for every video, so another video
	// may have moved it since. It is put back all the same: it is one
	// number that nothing else rests on, and it is what the hand moved in
	// this video, so it is what the undo here shows.
	if st.captionY != nil {
		y := st.captionY[0]
		if !back {
			y = st.captionY[1]
		}
		if err := s.store.UpdateSettings(func(set *Settings) { set.CaptionY = y }); err != nil {
			return Undone{}, err
		}
	}
	// The window goes back where the hand had it, whatever a search did
	// with it since: a search moving it on is not a step of its own, so
	// it is no reason to give up the history before it.
	var window *KeptWindow
	if st.window != nil {
		window = st.window[0]
		if !back {
			window = st.window[1]
		}
		if window != nil {
			w := *window
			_, err := h.picked.change(s.store.files, path, func(c *chosen) bool {
				c.Window = &w
				return true
			})
			if err != nil {
				return Undone{}, err
			}
			s.markAside(path)
		}
	}
	*from = (*from)[:len(*from)-1]
	*to = append(*to, st)
	done := Undone{Done: true, Window: window}
	if st.playhead != nil {
		at := st.playhead[0]
		if !back {
			at = st.playhead[1]
		}
		done.Playhead = &at
	}
	if shown.ID != "" {
		done.Clip = filepath.Base(shown.Plan) + "/" + shown.ID
		s.undone(path, done.Clip)
	}
	return done, nil
}

// lost is a step that cannot be taken, because what it would put back was
// changed since by something the history does not know about, a search
// over the same part above all. Every step behind it in the same list may
// rest on it, so that list starts again from here. The other list stays:
// each of its steps checks its own clips when it is taken, so an undo
// that cannot be taken leaves the redo there, and a redo the undo.
func lost(steps *[]step) error {
	*steps = nil
	return errors.New("this has changed since, so it cannot be taken back")
}

// slowEdit says so when an edit of the clips took long enough to be felt,
// and where the time went: waiting for the edit before it to finish, which
// is the one thing edits of one video wait on each other for, reading the
// files as they were, the edit itself with its writes to the disk, and
// reading them again after. Tim felt the app take a moment to answer, and
// his machine is the one where the disk is the Mac's. Plan row 2.242.
func slowEdit(path string, asked, held, read, written, done time.Time) {
	if done.Sub(asked) < slowEditAfter {
		return
	}
	theLog.line(zerolog.WarnLevel, "edits").Str("video", filepath.Base(path)).
		Int64("ms", done.Sub(asked).Milliseconds()).
		Int64("waited", held.Sub(asked).Milliseconds()).
		Int64("before", read.Sub(held).Milliseconds()).
		Int64("edit", written.Sub(read).Milliseconds()).
		Int64("after", done.Sub(written).Milliseconds()).
		Msg("an edit of the clips was slow")
}

// slowEditAfter is how long an edit may take before it is said.
const slowEditAfter = 100 * time.Millisecond

// takeBack puts back what an edit refused part of the way wrote, see
// editWhole, and says whether all of it is back. What cannot be put back
// is logged, and stays a step of undo.
func (s *FrameFairy) takeBack(path string, change *engine.Change, heightWas float64) bool {
	var err error
	if change != nil {
		_, err = change.Undo()
	}
	if s.store.Settings().CaptionY != heightWas {
		err = errors.Join(err, s.store.UpdateSettings(func(set *Settings) { set.CaptionY = heightWas }))
	}
	if err != nil {
		theLog.line(zerolog.WarnLevel, "app").Str("video", filepath.Base(path)).Err(err).Msg("an edit refused part of the way could not be taken back")
	}
	return err == nil
}
