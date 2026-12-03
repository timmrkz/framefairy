package engine

import (
	"strings"

	"github.com/spf13/afero"

	"framefairy/engine/runes"
)

// setWordText corrects the word heard at a moment to read text, the whole
// of it, the way a caption edit used to reach the engine before the box
// named its words, see TypeWord. The tests of what a correction does to
// the words around it set the whole word this way, and nothing typed
// removes it.
func setWordText(fsys afero.Fs, planPath, clipID string, at float64, text string, t *Transcript) error {
	if strings.TrimSpace(runes.Scrub(text, 200)) == "" {
		return removeWordAt(fsys, planPath, clipID, at, -1, t)
	}
	return editClipWords(fsys, planPath, clipID, t, func(corrections map[string]string, removed RemovedWords) error {
		work := *t.Of(Clip{Corrections: corrections})
		heard, ok := work.HeardAt(at)
		var moved []int
		if ok {
			moved = wholeMoved(strings.Fields(heard.Text), strings.Fields(text))
		}
		return correctWord(corrections, removed, at, text, &work, moved)
	})
}

// removeWordAt removes the word heard at a moment from a clip, or one of
// the words a correction made of it, see removePart.
func removeWordAt(fsys afero.Fs, planPath, clipID string, at float64, part int, t *Transcript) error {
	return editClipWords(fsys, planPath, clipID, t, func(corrections map[string]string, removed RemovedWords) error {
		work := *t.Of(Clip{Corrections: corrections})
		heard, ok := work.HeardAt(at)
		if !ok {
			return renderErr("there is no word at %s", HMS(at))
		}
		return removePart(corrections, removed, heard, part, &work)
	})
}

// wholeMoved is where each word of was stands in now when a whole word is
// set at once and no edit says which word changed: the words both begin
// with stay, the words both end with move along, and the rest are taken.
func wholeMoved(was, now []string) []int {
	same := 0
	for same < min(len(was), len(now)) && was[same] == now[same] {
		same++
	}
	tail := 0
	for tail < min(len(was), len(now))-same && was[len(was)-1-tail] == now[len(now)-1-tail] {
		tail++
	}
	moved := make([]int, len(was))
	for part := range was {
		switch {
		case part < same:
			moved[part] = part
		case part >= len(was)-tail:
			moved[part] = part + len(now) - len(was)
		default:
			moved[part] = -1
		}
	}
	return moved
}
