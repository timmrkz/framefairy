package engine

import (
	"slices"
	"strings"
	"testing"

	"github.com/spf13/afero"

	"framefairy/engine/timed"
)

// boxWords is every word of clip 01's caption box that can be corrected,
// its key and what it says there, in the order the captions show them.
func boxWords(t *testing.T, fsys afero.Fs, path string, tr *Transcript) []WordView {
	t.Helper()
	view, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []WordView
	for _, c := range view.Captions {
		for _, line := range c.Lines {
			for _, w := range line.Words {
				if w.Key != "" {
					out = append(out, w)
				}
			}
		}
	}
	return out
}

// boxKey is the key of the n-th word of the caption box that says text,
// counted from nought, the word a hand clicks.
func boxKey(t *testing.T, words []WordView, text string, n int) string {
	t.Helper()
	for _, w := range words {
		if w.Says == text {
			if n == 0 {
				return w.Key
			}
			n--
		}
	}
	t.Fatalf("no word %q in %v", text, words)
	return ""
}

// boxSays is what the caption box shows, one word after another.
func boxSays(words []WordView) string {
	var out []string
	for _, w := range words {
		out = append(out, w.Says)
	}
	return strings.Join(out, " ")
}

// A word typed into the caption box takes the place of that one word,
// and the words of the same heard word after it move along by as many
// words as were typed. The word a hand opened while the edit was on its
// way is found again by its key and the moves the edit answers, whatever
// it reads and however often the same text comes. The window works out
// none of it: each row is a gesture the caption box makes, the word
// edited, what was typed, and the word open meanwhile.
func TestAWordTypedMovesTheWordsAfterIt(t *testing.T) {
	t.Parallel()
	type edit struct {
		word  string // the word edited, and which of that text from the start
		nth   int
		typed string
	}
	cases := []struct {
		name  string
		heard []string // what the clip's words read before, one heard word each
		setup []edit
		edit  edit
		open  string // the word open while the edit is on its way
		openN int    // which of its text it is, before the edit and after it
		nowN  int
		reads string // what the word open reads after the edit, when not open
		shows string
		moved int // how many keys the edit moves
	}{
		{name: "a word typed after another moves no word", heard: []string{"Ich", "war", "vielleicht"},
			edit: edit{"war", 0, "war noch"}, open: "vielleicht", shows: "Ich war noch vielleicht", moved: 0},
		{name: "a word typed before moves the words after it", heard: []string{"Ich", "war", "vielleicht"},
			setup: []edit{{"war", 0, "war noch"}},
			edit:  edit{"war", 0, "ja war"}, open: "noch", shows: "Ich ja war noch vielleicht", moved: 1},
		{name: "the same text twice is two words", heard: []string{"Ich", "war", "vielleicht"},
			setup: []edit{{"war", 0, "war noch"}, {"war", 0, "ja war"}},
			edit:  edit{"ja", 0, "noch ja"}, open: "noch", nowN: 1, shows: "Ich noch ja war noch vielleicht", moved: 2},
		{name: "a word removed moves the words after it back", heard: []string{"Ich", "war", "vielleicht"},
			setup: []edit{{"war", 0, "war noch"}},
			edit:  edit{"war", 0, ""}, open: "noch", shows: "Ich noch vielleicht", moved: 2},
		{name: "two words typed into the middle", heard: []string{"Ich", "war", "vielleicht"},
			setup: []edit{{"war", 0, "a b c"}},
			edit:  edit{"b", 0, "x y"}, open: "c", shows: "Ich a x y c vielleicht", moved: 1},
		{name: "a word typed back beside a removed neighbour moves none", heard: []string{"weil", "ein", "Hund"},
			setup: []edit{{"ein", 0, ""}},
			edit:  edit{"weil", 0, "weil ein"}, open: "Hund", shows: "weil ein Hund", moved: 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			fsys := afero.NewMemMapFs()
			_, path := oneClipPlan(t, fsys, 9.9, 9.9+float64(len(c.heard))*0.6+0.1)
			var heard []timed.Cue
			for i, w := range c.heard {
				at := 10 + float64(i)*0.6
				heard = append(heard, timed.Cue{Start: at, End: at + 0.5, Text: w})
			}
			tr := fromStored(heard, nil, 0, 0, nil)
			do := func(e edit) WordMoves {
				t.Helper()
				moves, err := TypeWord(fsys, path, "01", boxKey(t, boxWords(t, fsys, path, tr), e.word, e.nth), e.typed, tr)
				if err != nil {
					t.Fatal(err)
				}
				return moves
			}
			for _, e := range c.setup {
				do(e)
			}
			open := boxKey(t, boxWords(t, fsys, path, tr), c.open, c.openN)
			moves := do(c.edit)
			words := boxWords(t, fsys, path, tr)
			if got := boxSays(words); got != c.shows {
				t.Errorf("the caption box shows %q, want %q", got, c.shows)
			}
			if len(moves) != c.moved {
				t.Errorf("the edit moved %v, want %d keys", moves, c.moved)
			}
			if to, ok := moves[open]; ok {
				open = to
			}
			// The word open is the same word, at the same place among the
			// words of its text.
			if got := boxKey(t, words, c.open, c.nowN); got != open {
				t.Errorf("the word open is %q after the edit, want %q (moves %v)", open, got, moves)
			}
		})
	}
}

// Two words of one heard word edited one after the other each change
// their own word, so the second edit keeps the first. The caption box
// used to send the whole heard word as it last drew it, and an edit sent
// before the answer to the one before it wrote that one over: "war noch"
// made "ja war noch", then "noch" made "nochmal", read "war nochmal".
func TestAnEditKeepsTheEditBeforeIt(t *testing.T) {
	t.Parallel()
	fsys := afero.NewMemMapFs()
	_, path := oneClipPlan(t, fsys, 9.9, 11.4)
	tr := fromStored([]timed.Cue{{Start: 10, End: 10.5, Text: "Ich"}, {Start: 10.6, End: 11.1, Text: "war"}}, nil, 0, 0, nil)
	war := boxKey(t, boxWords(t, fsys, path, tr), "war", 0)
	if _, err := TypeWord(fsys, path, "01", war, "war noch", tr); err != nil {
		t.Fatal(err)
	}
	noch := boxKey(t, boxWords(t, fsys, path, tr), "noch", 0)
	moves, err := TypeWord(fsys, path, "01", war, "ja war", tr)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := TypeWord(fsys, path, "01", moves[noch], "nochmal", tr); err != nil {
		t.Fatal(err)
	}
	if got := boxSays(boxWords(t, fsys, path, tr)); got != "Ich ja war nochmal" {
		t.Errorf("the caption box shows %q", got)
	}
}

// A key is what the window sends, so only a key spelled the way the
// engine spells it names a word, and a word it names has to be there.
func TestOnlyAKeyOfAWordNamesOne(t *testing.T) {
	t.Parallel()
	fsys := afero.NewMemMapFs()
	_, path := oneClipPlan(t, fsys, 9.9, 11.4)
	tr := fromStored([]timed.Cue{{Start: 10, End: 10.5, Text: "Ich"}, {Start: 10.6, End: 11.1, Text: "war"}}, nil, 0, 0, nil)
	war := boxKey(t, boxWords(t, fsys, path, tr), "war", 0)
	for _, key := range []string{"", "/1", war + "/0", war + "/01", war + "/x", war + "/-1", war + "/1", "h99000", "10600"} {
		if _, err := TypeWord(fsys, path, "01", key, "x", tr); err == nil {
			t.Errorf("the key %q named a word", key)
		}
	}
	plan := planAt(t, fsys, path)
	if c, _ := plan.clip("01"); len(c.Corrections) != 0 {
		t.Errorf("a refused key changed the clip: %v", c.Corrections)
	}
}

// A word typed into stays where it was while anything was typed, and the
// words after it move along by as many words as were typed, or back by
// one when nothing was: the edit says which word changed, so two words of
// the same text are never mistaken for each other.
func TestSpliced(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		n, part, typed int
		want           []int
	}{
		{1, 0, 2, []int{0}},
		{2, 0, 2, []int{0, 2}},
		{2, 1, 0, []int{0, -1}},
		{2, 0, 0, []int{-1, 0}},
		{3, 1, 2, []int{0, 1, 3}},
		{1, 0, 1, []int{0}},
	} {
		if got := spliced(c.n, c.part, c.typed); !slices.Equal(got, c.want) {
			t.Errorf("%d words, %d typed at %d, move %v, want %v", c.n, c.typed, c.part, got, c.want)
		}
	}
}
