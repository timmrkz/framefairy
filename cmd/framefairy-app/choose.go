package main

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"

	"github.com/rs/zerolog"

	"framefairy/engine"
)

// The clip the app chooses by itself. A hand chooses with ChooseClip, and
// everything else that chooses a clip is here, in the app's Go side, so
// the workspace decides nothing about it: it draws the clip the video's
// state says is chosen, see VideoState.Chosen, and sends what the hand
// did, a pick and whether the video plays. See the decision record
// docs/decisions/2026-11-01-every-rule-of-the-workspace-in-go.md.
//
// The app chooses a clip
//
//  1. when a search writes its first clip, the earliest it has written,
//     if the clip chosen is still the one chosen when it began,
//  2. when a search ends done, the earliest of what it found, if the clip
//     chosen is still the one chosen when it began or the one it chose.
//     A window searched again comes back under the names its clips had,
//     so then it is the first clip of its clip set,
//  3. never when a search stopped, was cancelled or failed,
//  4. when the clip chosen is not among the clips, the first, so a video
//     opens on the clip chosen last if it is still there, or else the
//     first,
//  5. when the clip chosen is removed, the one beside it, and when it is
//     put back while that one is still chosen, the clip put back,
//  6. after an undo or a redo, the clip it changed.
//
// A clip on its way, a card, is known by the key of the clip it becomes
// from the moment it is there, see engine.NextHandClipID and idOf in
// engine/planbuild.go, so a card chosen is that clip once it is written,
// with nothing to choose.
//
// The first two only while the video is paused, so a picture that is
// playing never jumps to a clip nobody asked for, and the first two and
// the fourth, for a video with no clip chosen, only while no hand works
// in the clip timeline, the clip list or the transcript cards during the
// search, see AtWork. A clip chosen moves the playhead, the cards and the
// clip timeline to it, and they moved under a hand at work there, Tim's
// reports of 14 and 30 November.

// followed is the search the app follows to choose its clips: the clip
// chosen and the clips there were when it began, and the clip it chose.
type followed struct {
	id     string
	before string
	known  map[string]bool
	chose  string
	shown  bool
}

// Playing says whether the video plays in its workspace. The app chooses
// a search's clips only while it is paused.
func (s *FrameFairy) Playing(path string, playing bool) error {
	if !s.store.Known(path) {
		return errNotInLibrary
	}
	p := s.chosenIn(path)
	p.load(s.store.files, path)
	p.mu.Lock()
	p.playing = playing
	p.mu.Unlock()
	return nil
}

// AtWork says a hand works in the video's clip timeline, its clip list
// or its transcript cards: it put the playhead, clicked or picked a card,
// scrolled the list or the cards or moved the view. The app then chooses none of the
// clips of the search that runs, so what the hand is at work in stays
// where it put it. The clips it finds come into the list, and a hand
// chooses among them. Nothing is noted while no search runs.
func (s *FrameFairy) AtWork(path string) error {
	if !s.store.Known(path) {
		return errNotInLibrary
	}
	jobs, _ := s.jobs.ofVideo(path)
	id := ""
	for i := range jobs {
		if jobs[i].Kind == engine.JobSearch && jobs[i].going() {
			id = jobs[i].ID
		}
	}
	if id == "" {
		return nil
	}
	p := s.chosenIn(path)
	p.load(s.store.files, path)
	p.mu.Lock()
	noted := p.workedIn != id
	p.workedIn = id
	p.mu.Unlock()
	if noted {
		theLog.line(zerolog.InfoLevel, "chosen").Str("video", filepath.Base(path)).Str("job", id).Msg("a hand works in the clip timeline or the cards, so the app chooses none of the search's clips")
	}
	return nil
}

// searchBegins notes the clips there are as a search of the video begins
// its work, before it writes any, so the clips it writes are known as its
// own however late a state first sees it running, rules 1 and 2.
func (s *FrameFairy) searchBegins(path string) {
	known := map[string]bool{}
	for _, summary := range s.plansOf(path) {
		for _, c := range summary.View().Clips {
			known[filepath.Base(summary.Path)+"/"+c.ID] = true
		}
	}
	p := s.chosenIn(path)
	p.load(s.store.files, path)
	p.mu.Lock()
	p.begins = &followed{before: p.kept.Clip, known: known}
	p.mu.Unlock()
}

// chosenFor is the clip chosen in the video whose state st is, read with
// its jobs and its clips, after the app chose by rules 1, 2, 3 and 4 from
// them. A state older than the newest it chose from, or than the last
// choice of a hand or an undo, chooses nothing, see picked.choseAt. It
// says what is chosen now when its clips hold it, and otherwise the clip
// chosen before, so a state never names a clip it does not hold.
func (s *FrameFairy) chosenFor(path string, st VideoState) (clip string) {
	clip, _ = s.chosenAndMade(path, st)
	return clip
}

// chosenAndMade is chosenFor, and the clip I or O asked for when that is
// the clip chosen, or nothing, read under the same hold of the lock. Read
// apart, a press of O or a hand's pick between the two reads gave a state
// that chose the clip made and did not say it was made, see MadeView.
func (s *FrameFairy) chosenAndMade(path string, st VideoState) (clip, made string) {
	p := s.chosenIn(path)
	var said []string
	if _, err := p.with(s.store.files, path, func(p *picked) bool {
		defer func() {
			clip = p.answer(st)
			if p.made == clip {
				made = clip
			}
		}()
		if st.Rev != 0 && st.Rev <= p.decided {
			return false
		}
		p.decided = st.Rev
		before := p.kept.Clip
		var now string
		now, said = p.follow(st, before, said)
		if now != before {
			p.choose(now)
			return true
		}
		if first := firstKept(st.Clips); first != "" && !holdsClip(st.Clips, now) && card(st.Jobs, now) == nil && (now != "" || p.workedIn == "") {
			// Rule 4. What is chosen here is not written: the file says
			// what a hand or a search chose, and a video opened again
			// opens on the clip chosen last once it is there. A video
			// with no clip chosen because a hand was at work during its
			// search stays so until a hand or a later search chooses.
			p.choose(first)
			said = append(said, "the clip chosen is not there, so the first")
		}
		return false
	}); err != nil {
		theLog.line(zerolog.WarnLevel, "chosen").Str("video", filepath.Base(path)).Err(err).Msg("the clip the app chose could not be kept")
	}
	for _, why := range said {
		theLog.line(zerolog.InfoLevel, "chosen").Str("video", filepath.Base(path)).Str("clip", clip).Str("why", why).Msg("the app chose a clip")
	}
	return clip, made
}

// answer is the clip chosen a state says, with the lock held: the clip
// chosen, or for a state older than the newest that chose, the clip
// chosen before when its clips do not hold the one now.
func (p *picked) answer(st VideoState) string {
	now := p.kept.Clip
	if st.Rev != 0 && st.Rev < p.decided && !holdsClip(st.Clips, now) && card(st.Jobs, now) == nil {
		now = ""
		if holdsClip(st.Clips, p.prior) {
			now = p.prior
		}
	}
	return now
}

// follow chooses for the newest search of the video, rules 1, 2 and 3,
// with the lock held. now is the clip chosen.
func (p *picked) follow(st VideoState, now string, said []string) (string, []string) {
	var search *Job
	for i := range st.Jobs {
		if st.Jobs[i].Kind == engine.JobSearch {
			search = &st.Jobs[i]
		}
	}
	if search == nil {
		p.search = nil
		return now, said
	}
	if p.search == nil || p.search.id != search.ID {
		switch {
		case p.begins != nil:
			// The clips there were as the search began its work.
			p.search, p.begins = p.begins, nil
			p.search.id = search.ID
		case search.going():
			// A search seen running that began before the app noted it,
			// one read back as the app starts.
			known := map[string]bool{}
			for _, c := range st.Clips {
				known[c.Key] = true
			}
			p.search = &followed{id: search.ID, before: now, known: known}
		}
	}
	f := p.search
	if f == nil || f.id != search.ID {
		return now, said
	}
	var found []ClipEntry
	for _, c := range st.Clips {
		if !f.known[c.Key] {
			found = append(found, c)
		}
	}
	if search.going() {
		if len(found) == 0 || f.shown {
			return now, said
		}
		f.shown = true
		if now != f.before || p.playing || p.workedIn == f.id {
			return now, said
		}
		f.chose = found[0].Key
		return f.chose, append(said, "the first clip the search found")
	}
	p.search = nil
	if search.State != JobDone {
		return now, said
	}
	if len(found) > 0 {
		f.shown = true
		if (now != f.before && now != f.chose) || p.playing || p.workedIn == f.id || found[0].Key == now {
			return now, said
		}
		return found[0].Key, append(said, "the earliest clip the search found")
	}
	if f.shown || now != f.before || p.playing || p.workedIn == f.id || search.Result == "" {
		return now, said
	}
	for _, c := range st.Clips {
		if c.Plan == search.Result {
			return c.Key, append(said, "the first clip of the window searched again")
		}
	}
	return now, said
}

// firstKept is the first of the clips not removed, or nothing.
func firstKept(clips []ClipEntry) string {
	for _, c := range clips {
		if !c.Rejected {
			return c.Key
		}
	}
	return ""
}

// holdsClip says whether key is one of the clips.
func holdsClip(clips []ClipEntry, key string) bool {
	for _, c := range clips {
		if c.Key == key {
			return true
		}
	}
	return false
}

// card is the job whose clip on its way key is, or nil when key is no
// card. A card is known by the key of the clip it becomes, and one that
// has none, a clip of a run that writes no clip set, by its job's id and
// its number.
func card(jobs []Job, key string) *Job {
	for i := range jobs {
		for _, u := range jobs[i].Underway {
			if u.Clip == key || u.Clip == "" && jobs[i].ID+"/"+strconv.Itoa(u.N) == key {
				return &jobs[i]
			}
		}
	}
	return nil
}

// removing chooses for a clip removed or put back, rule 5. before is the
// state as it was before the remove, which the clip beside is read from:
// the clips not removed, in the order of the list, the same the arrow
// keys walk.
func (s *FrameFairy) removing(path, key string, removed bool, before VideoState) {
	p := s.chosenIn(path)
	var why string
	if _, err := p.with(s.store.files, path, func(p *picked) bool {
		if removed {
			if p.kept.Clip != key {
				return false
			}
			var list []ClipEntry
			for _, c := range before.Clips {
				if !c.Rejected || c.Key == key {
					list = append(list, c)
				}
			}
			beside := ""
			for i, c := range list {
				if c.Key != key {
					continue
				}
				if i+1 < len(list) {
					beside = list[i+1].Key
				} else if i > 0 {
					beside = list[i-1].Key
				}
			}
			if p.instead == nil {
				p.instead = map[string]string{}
			}
			p.instead[key] = beside
			p.chooseOnly(beside)
			why = "the clip beside the one removed"
			return true
		}
		then, ok := p.instead[key]
		delete(p.instead, key)
		if !ok || p.kept.Clip != then {
			return false
		}
		p.chooseOnly(key)
		why = "the clip put back, which was chosen when it was removed"
		return true
	}); err != nil {
		theLog.line(zerolog.WarnLevel, "chosen").Str("video", filepath.Base(path)).Err(err).Msg("the clip the app chose could not be kept")
	}
	if why != "" {
		theLog.line(zerolog.InfoLevel, "chosen").Str("video", filepath.Base(path)).Str("clip", p.get(s.store.files, path).Clip).Str("why", why).Msg("the app chose a clip")
	}
}

// undone chooses the clip an undo or a redo changed, rule 6.
func (s *FrameFairy) undone(path, key string) {
	if key == "" {
		return
	}
	// With the clock, the way a hand chooses: a state read before the undo
	// does not hold the clips it put back, and chose the first clip in
	// place of the one chosen here, issue #864.
	rev := s.stamp()
	changed, err := s.chosenIn(path).with(s.store.files, path, func(p *picked) bool {
		return p.choseAt(key, rev)
	})
	if err != nil {
		theLog.line(zerolog.WarnLevel, "chosen").Str("video", filepath.Base(path)).Err(err).Msg("the clip the app chose could not be kept")
	}
	if changed {
		theLog.line(zerolog.InfoLevel, "chosen").Str("video", filepath.Base(path)).Str("clip", key).Str("why", "the clip the undo changed").Msg("the app chose a clip")
	}
}

// stateBefore is the state of a video read before an edit that chooses
// from it, or an empty one when it cannot be read.
func (s *FrameFairy) stateBefore(path string) VideoState {
	st, err := s.State(context.Background(), path)
	if err != nil && !errors.Is(err, errNotInLibrary) {
		theLog.line(zerolog.WarnLevel, "chosen").Str("video", filepath.Base(path)).Err(err).Msg("the clips could not be read before the edit")
	}
	return st
}
