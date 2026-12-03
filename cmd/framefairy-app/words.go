package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"github.com/spf13/afero"

	"framefairy/engine"
)

// transcript is the whole-episode transcript as the engine holds it, see
// engine.Episode, for the calls the timeline makes over and over as it is
// moved. A four hour transcript is megabytes of words and levels, and
// reading it for every swipe made the timeline crawl and the waveform
// arrive in steps. What it hands out is shared, so only what reads goes
// through here.
func (s *FrameFairy) transcript(path string) (*engine.Transcript, error) {
	h, err := s.heardIn(path)
	if err != nil {
		return nil, err
	}
	return h.Transcript, nil
}

// heardIn is the transcript of the video at path as the engine holds it,
// with the settings as they are now, see transcript.
func (s *FrameFairy) heardIn(path string) (*engine.TranscriptRead, error) {
	s.oldCorrections(path)
	o := s.store.Settings().options()
	return s.store.machine.Episode(path).Transcript(o.ASRModel, o.SilenceDB)
}

// oldCorrections says once, at info, that a video still has the
// corrections.json a version before 2.249 kept for the whole video, and
// how many words it held. Corrections and removed words are a clip's now,
// and the file is left where it is and unread, so a report of a fix gone
// after the update explains itself. It never says what the words read.
func (s *FrameFairy) oldCorrections(path string) {
	file := filepath.Join(engine.LogsDir(path), "corrections.json")
	// Looked for once for each video in a run, since the file only ever
	// comes from before 2.249, and not on every read of the transcript.
	if _, looked := s.toldOld.LoadOrStore(file, true); looked {
		return
	}
	data, err := afero.ReadFile(s.store.files, file)
	if err != nil {
		return
	}
	var words map[string]any
	_ = json.Unmarshal(data, &words)
	theLog.line(zerolog.InfoLevel, "edits").Str("video", filepath.Base(path)).Int("words", len(words)).
		Msg("the corrections of the whole video from before are left unread")
}

// wordCounts adds to the line of an edit of a clip's words how many words
// the clip corrects and how many it removes once the edit is made, never
// which, so a word come back or a fix gone is read from the log alone.
func (s *FrameFairy) wordCounts(line *zerolog.Event, path, plan, clipID string) *zerolog.Event {
	summary, err := s.store.machine.Episode(path).Plan(plan)
	if err != nil {
		return line
	}
	for _, c := range summary.AllClips() {
		if c.ID == clipID {
			return line.Int("corrections", len(c.Corrections)).Int("removed_words", len(c.RemovedWords))
		}
	}
	return line
}

// words is what an episode says, see engine/words.go, from the transcript
// read once and kept. An episode not transcribed yet says nothing, which
// is an empty answer and not a failure.
func (s *FrameFairy) words(path string) (*engine.Transcript, error) {
	t, err := s.transcript(path)
	if errors.Is(err, engine.ErrNoTranscript) {
		return &engine.Transcript{}, nil
	}
	return t, err
}

// Sentences returns what the video says, as far as it has been heard, as
// cards for searching it in the clip column: a card for every caption of
// every clip that is not rejected, named by the clip's key, and cards of
// sentences for what no clip keeps, see engine.SaidCards. Before the first
// transcription there are none, which is an empty answer and not a
// failure.
func (s *FrameFairy) Sentences(path string) (cards []engine.SentenceView, err error) {
	if !s.store.Known(path) {
		return nil, errNotInLibrary
	}
	// The stamp of what the cards are made of, taken before they are, so
	// a file written while they are made changes it after, and the next
	// search makes them again.
	stamp := s.cardsStamp(path)
	defer func() {
		if err == nil {
			s.store.machine.Episode(path).KeepCards(stamp, cards)
		}
	}()
	began := time.Now()
	plans := s.plansOf(path)
	var clips []engine.ClipSaid
	// How long the cards took and how many there were, so a report of a
	// transcript that came empty or slow says so. Never a word of them.
	defer func() {
		level := zerolog.DebugLevel
		if err != nil {
			level = zerolog.ErrorLevel
		}
		theLog.line(level, "files").Str("video", filepath.Base(path)).Int("plans", len(plans)).Int("clips", len(clips)).
			Int("cards", len(cards)).Int64("ms", time.Since(began).Milliseconds()).Err(err).Msg("the cards of what was said")
	}()
	t, err := s.words(path)
	if err != nil {
		return nil, err
	}
	for _, summary := range plans {
		of := summary.Said(t, s.captionLook(path, summary.Path))
		for i := range of {
			of[i].Key = filepath.Base(summary.Path) + "/" + of[i].Key
		}
		clips = append(clips, of...)
	}
	cards = engine.SaidCards(t, clips)
	// A video that cannot be read lands a card a thirtieth of a second in.
	info, _ := s.probe(context.Background(), path)
	info.LandCards(cards)
	return cards, nil
}

// SearchSaid answers what is typed in the search in the clip column: the
// cards of what was said that answer it, and the words to set in bold in
// each, see engine.SaidSearch. The cards are the ones Sentences would
// send now, kept ready by the video's Episode until their stamp changes,
// see engine.Episode.SaidSearch, so a letter typed reads no transcript
// and lays out no caption. When they changed since the window read them,
// it reads them again by the stamp in the video's state, and asks again.
func (s *FrameFairy) SearchSaid(path, typed string) (found []engine.CardFound, err error) {
	if !s.store.Known(path) {
		return nil, errNotInLibrary
	}
	began := time.Now()
	// How long an answer took and how much it found, never what was
	// typed nor a word of the cards.
	defer func() {
		level := zerolog.DebugLevel
		if err != nil {
			level = zerolog.ErrorLevel
		}
		theLog.line(level, "files").Str("video", filepath.Base(path)).Int("typed", len([]rune(typed))).
			Int("found", len(found)).Float64("ms", float64(time.Since(began).Microseconds())/1000).Err(err).Msg("the transcript search answered")
	}()
	search, err := s.store.machine.Episode(path).SaidSearch(s.cardsStamp(path), func() ([]engine.SentenceView, error) {
		return s.Sentences(path)
	})
	if err != nil {
		return nil, err
	}
	return search.Answer(typed), nil
}

// cardsStamp is the stamp of the cards Sentences makes for the video at
// path, see engine.Episode.SaidStamp, from the same plans and the same
// probe Sentences lays their captions out with.
func (s *FrameFairy) cardsStamp(path string) string {
	return s.saidStamp(path, s.plansOf(path), s.unprobed.source(path, s.probe))
}

// saidStamp is VideoState.Cards for the video at path with plans, on the
// frames of source, the probe the state read: it changes whenever what
// Sentences answers would, the look of each plan made the way Sentences
// makes it. It asks ffprobe nothing and logs nothing, since a state is
// read up to four times a second, and a video that cannot be read would
// have been probed again, and its look warned about, on every one.
func (s *FrameFairy) saidStamp(path string, plans []engine.PlanSummary, source engine.SourceInfo) string {
	o := s.store.Settings().options()
	return s.store.machine.Episode(path).SaidStamp(o.ASRModel, o.SilenceDB, plans, func(p engine.PlanSummary) *engine.Look {
		look, _ := s.lookIn(source, p)
		return look
	})
}

// WordAnswer is the answer to an edit in the caption box: the clip as it
// is now, and its captions, which say which of their words the edit gave
// another key, see engine.TypeWord. Both come in one answer, so the box
// draws the words and keeps the word open on the same captions, and asks
// for nothing more.
type WordAnswer struct {
	Clip     ClipEntry            `json:"clip"`
	Captions *engine.CaptionsView `json:"captions"`
}

// SetWord corrects a word of one clip, the word of its caption box key
// names, to what was typed into it. Every other clip still reads it as it
// was heard. A word typed empty is removed from the clip, and a word the
// clip removed typed back in beside its neighbour comes back in it. See
// engine.TypeWord.
func (s *FrameFairy) SetWord(ctx context.Context, path, plan, clipID, key, typed string) (WordAnswer, error) {
	return s.typeWord(ctx, path, plan, clipID, key, typed)
}

// RemoveWord removes a word from the captions of one clip, the word of its
// caption box key names. The video still says it and every other clip
// still shows it. See engine.TypeWord.
func (s *FrameFairy) RemoveWord(ctx context.Context, path, plan, clipID, key string) (WordAnswer, error) {
	return s.typeWord(ctx, path, plan, clipID, key, "")
}

func (s *FrameFairy) typeWord(ctx context.Context, path, plan, clipID, key, typed string) (WordAnswer, error) {
	if !s.store.PlanOf(path, plan) {
		return WordAnswer{}, errNotInLibrary
	}
	// A correction changes the clip and never what the video says, so the
	// words kept are the words to read.
	t, err := s.words(path)
	if err != nil {
		return WordAnswer{}, err
	}
	began := time.Now()
	var moves engine.WordMoves
	err = s.edit(path, func() error {
		var err error
		moves, err = engine.TypeWord(s.store.files, plan, clipID, key, typed, t)
		return err
	})
	// Which word and whether it was removed, never what it reads: a key
	// is a moment and a number.
	removed := strings.TrimSpace(typed) == ""
	msg := "a word was corrected"
	if removed {
		msg = "a word was removed"
	}
	line := s.wordCounts(editLine(editLevel(err), path, clipID, time.Since(began)).Err(err), path, plan, clipID)
	line.Str("word", key).Bool("removed", removed).Int("moved", len(moves)).Msg(msg)
	if err != nil {
		return WordAnswer{}, err
	}
	entry, err := s.answer(ctx, path, plan, clipID)
	if err != nil {
		return WordAnswer{}, err
	}
	view, err := s.Captions(path, plan, clipID)
	if err != nil {
		return WordAnswer{}, err
	}
	view.Moved = moves
	return WordAnswer{Clip: entry, Captions: view}, nil
}

// RemoveCaption removes the caption of a clip that begins on the word heard
// at first, every word in it, from that clip alone, as one step to undo.
// See engine.RemoveCaption.
func (s *FrameFairy) RemoveCaption(ctx context.Context, path, plan, clipID string, first float64) (ClipEntry, error) {
	if !s.store.PlanOf(path, plan) {
		return ClipEntry{}, errNotInLibrary
	}
	// As RemoveWord: the clip changes, and the words said do not.
	t, err := s.words(path)
	if err != nil {
		return ClipEntry{}, err
	}
	// Taken before the edit, as SetCaptionTime does.
	look := s.captionLook(path, plan)
	began := time.Now()
	err = s.edit(path, func() error {
		return engine.RemoveCaption(s.store.files, plan, clipID, first, t, look)
	})
	line := s.wordCounts(editLine(editLevel(err), path, clipID, time.Since(began)).Err(err), path, plan, clipID)
	line.Float64("word", first).Msg("a caption was removed")
	if err != nil {
		return ClipEntry{}, err
	}
	return s.answer(ctx, path, plan, clipID)
}
