package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/afero"

	"framefairy/engine"
)

// The rules every edit of the captions keeps, whatever came before it:
// an edit stays where it was made, an edge moves its own caption only, a
// caption removed is gone, a removal changes no other caption, and Undo
// puts back what was there before the step it takes back, and Redo what
// was there after. They were checked after every step of every walk, in
// the window, through the whole app. Here they are checked after every
// step of random edits through the app's own calls, in memory, over fixed
// seeds, so a failure is played again by its seed.

// captionedPlan is one clip over two sentences with a pause between,
// where the speech runs on inside each, with a cut in the first.
const captionedPlan = `{
  "source": "ep.mp4",
  "clips": [
    {"id": "01", "slug": "schulhof", "segments": [{"start": 9.9, "end": 13.0}, {"start": 13.4, "end": 22.0}]}
  ]
}`

// captionedWords are the words the episode says: the sentence the walks'
// video says, a pause, and a second one, quick words among them.
func captionedWords() [][3]any {
	text := "Ich war vielleicht sechs Jahre alt, als mich auf dem Schulhof irgendein Typ geschubst hat."
	var words [][3]any
	at := 10.0
	for _, w := range strings.Fields(text) {
		long := 0.25 + 0.03*float64(len(w))
		words = append(words, [3]any{at, at + long, w})
		at += long + 0.05
	}
	at += 1.2
	for i, w := range strings.Fields("Und dann so habe ich mich gewehrt, weil das ein echtes Thema für mich war.") {
		long := 0.2 + 0.03*float64(len(w))
		if i == 2 {
			// "so" is said faster than a frame.
			long = 0.03
		}
		words = append(words, [3]any{at, at + long, w})
		at += long + 0.04
	}
	return words
}

// captionEditor is a video of the library with captionedPlan and its
// words, edited through the app's calls the way the interface makes them.
type captionEditor struct {
	t    *testing.T
	svc  *FrameFairy
	mine string
	plan string
}

func newCaptionEditor(t *testing.T) *captionEditor {
	t.Helper()
	svc, eps := memoryLibrary(t, "ep.mp4")
	mine := eps[0]
	svc.jobs = newQueue(svc.store, func(JobUpdate) {}, func(string) {})
	// A video of 25 frames a second, the rate of Tim's, so the captions
	// are laid out on its frames the way the app lays them out.
	svc.probeVideo = func(context.Context, string) (engine.SourceInfo, error) {
		return engine.SourceInfo{Width: 1920, Height: 1080, FPSNum: 25, FPSDen: 1, Duration: 30}, nil
	}
	plan := filepath.Join(engine.LogsDir(mine), "clips.json")
	if err := svc.store.files.MkdirAll(engine.LogsDir(mine), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := afero.WriteFile(svc.store.files, plan, []byte(captionedPlan), 0o644); err != nil {
		t.Fatal(err)
	}
	heardEpisode(t, svc, mine, 30, captionedWords())
	e := &captionEditor{t: t, svc: svc, mine: mine, plan: plan}
	if n := len(e.view().Captions); n < 4 {
		t.Fatalf("the test needs four captions or more, the clip has %d", n)
	}
	return e
}

// view is the clip's captions as the interface is given them.
func (e *captionEditor) view() *engine.CaptionsView {
	e.t.Helper()
	v, err := e.svc.Captions(e.mine, e.plan, "01")
	if err != nil {
		e.t.Fatal(err)
	}
	return v
}

// planFile is what the plan holds of its clips. An edit that writes the
// plan again with what it held is no step to take back, and neither is
// the count of its writes nor the shorts rendered from it.
func (e *captionEditor) planFile() map[string]any {
	e.t.Helper()
	body, err := afero.ReadFile(e.svc.store.files, e.plan)
	if err != nil {
		e.t.Fatal(err)
	}
	var held map[string]any
	if err := json.Unmarshal(body, &held); err != nil {
		e.t.Fatal(err)
	}
	delete(held, "revision")
	delete(held, "shorts")
	return held
}

// captionEdit is one edit the interface can make of the captions, and
// what it is called in a failure.
type captionEdit struct {
	name string
	// word is the word of the edit, where the episode says it: the word
	// corrected, the first word of the caption removed, or the word the
	// edge moved is on.
	word float64
	// text is what a word is corrected to, empty to remove it.
	text string
	// remove removes the caption that begins on word.
	remove bool
	// deletes removes the word, as delete does on the word framed.
	deletes bool
	// part is which of the words a correction made of the word heard the
	// edit is on, counted from nought, or below nought for a word heard as
	// one, the way the caption box names it.
	part int
	// edge is "start" or "end" for an edge moved to at, below nought to
	// put it back, with toWords for shift held.
	edge    string
	at      float64
	toWords bool
}

// make makes the edit through the app. A refused edit changes nothing,
// which the rules then hold it to, so whether it was made is read from
// the plan and not from the answer.
func (e *captionEditor) make(c captionEdit) {
	ctx := context.Background()
	switch {
	case c.edge != "":
		_, _ = e.svc.SetCaptionTime(ctx, e.mine, e.plan, "01", c.word, c.edge, c.at, c.toWords)
	case c.remove:
		_, _ = e.svc.RemoveCaption(ctx, e.mine, e.plan, "01", c.word)
	case c.deletes:
		_, _ = e.svc.RemoveWord(ctx, e.mine, e.plan, "01", e.key(c.word, c.part))
	default:
		_, _ = e.svc.SetWord(ctx, e.mine, e.plan, "01", e.key(c.word, c.part), c.text)
	}
}

// key is the key the caption box knows a word by, the word said at a
// moment, or one of the words a correction made of it, part counted from
// nought.
func (e *captionEditor) key(said float64, part int) string {
	e.t.Helper()
	return boxKey(e.t, e.svc, e.mine, e.plan, said, part)
}

// boxKey is the key the caption box of clip 01 knows a word by, the word
// said at a moment, or one of the words a correction made of it, part
// counted from nought, the first for one below.
func boxKey(t *testing.T, svc *FrameFairy, mine, plan string, said float64, part int) string {
	t.Helper()
	v, err := svc.Captions(mine, plan, "01")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range v.Captions {
		for _, l := range c.Lines {
			for _, w := range l.Words {
				if w.Key == "" || w.Said == nil || math.Abs(*w.Said-said) > 1e-3 {
					continue
				}
				if p := w.Part; p == nil && part <= 0 || p != nil && *p == max(part, 0) {
					return w.Key
				}
			}
		}
	}
	t.Fatalf("the caption box has no word said at %.3f, part %d", said, part)
	return ""
}

// wordsOf are a clip's words, each as its text and when it is shown on
// the clip's clock, with where the episode says it, or NaN for a word
// that stands for no word heard.
type shownWord struct {
	text       string
	start, end float64
	said       float64
	// part is which of the words a correction made of a word heard this
	// is, counted from nought, or below nought for the whole of it.
	part int
}

func wordsOf(v *engine.CaptionsView) []shownWord {
	var out []shownWord
	for _, c := range v.Captions {
		for _, l := range c.Lines {
			for _, w := range l.Words {
				said, part := math.NaN(), -1
				if w.Said != nil {
					said = *w.Said
				}
				if w.Part != nil {
					part = *w.Part
				}
				out = append(out, shownWord{w.Text, w.Start, w.End, said, part})
			}
		}
	}
	return out
}

// wordsAwayFrom says the words said before from or after to, and the words
// that stand for no word heard, as text with when each is shown.
func wordsAwayFrom(v *engine.CaptionsView, from, to float64) string {
	var out []string
	for _, w := range wordsOf(v) {
		if math.IsNaN(w.said) || w.said < from || w.said > to {
			out = append(out, fmt.Sprintf("%s@%.3f-%.3f", w.text, w.start, w.end))
		}
	}
	return strings.Join(out, " ")
}

// wordsBesides says the words of v that are not caption c's, as text with
// when each is shown: c's own words, and the words said between its first
// and its last, which its edges may hide or show, are left out. A word is
// known by where the episode says it and which of the words a correction
// made of it it is, since one heard word can be shown in two captions.
func wordsBesides(v *engine.CaptionsView, c engine.CaptionView) string {
	type which struct {
		said float64
		part int
	}
	own := map[which]bool{}
	for _, w := range wordsOf(&engine.CaptionsView{Captions: []engine.CaptionView{c}}) {
		own[which{w.said, w.part}] = true
	}
	var out []string
	for _, w := range wordsOf(v) {
		inside := w.said >= c.First-1e-3 && w.said <= c.Last+1e-3
		if !math.IsNaN(w.said) && (own[which{w.said, w.part}] || inside) {
			continue
		}
		out = append(out, fmt.Sprintf("%s@%.3f-%.3f", w.text, w.start, w.end))
	}
	return strings.Join(out, " ")
}

func spansOf(v *engine.CaptionsView) string {
	var out []string
	for _, c := range v.Captions {
		var words []string
		for _, l := range c.Lines {
			for _, w := range l.Words {
				words = append(words, w.Text)
			}
		}
		out = append(out, fmt.Sprintf("%.3f-%.3f %s", c.Start, c.End, strings.Join(words, " ")))
	}
	return strings.Join(out, " | ")
}

// sameClip says whether two answers show the same clip: its captions,
// their look and its pieces.
func sameClip(a, b *engine.CaptionsView) bool {
	key := func(v *engine.CaptionsView) string {
		body, _ := json.Marshal(struct {
			C []engine.CaptionView
			S engine.CaptionStyleView
			P []engine.PieceView
		}{v.Captions, v.Style, v.Pieces})
		return string(body)
	}
	return key(a) == key(b)
}

func close3(a, b float64) bool { return math.Abs(a-b) < 1e-3 }

// broken says which rule the edit c broke, going from before to after,
// or nothing.
func broken(c captionEdit, before, after *engine.CaptionsView) string {
	if c.edge != "" {
		return edgeBroken(c, before, after)
	}
	return removalBroken(c, before, after)
}

// An edge of a caption moved, or put back, moves that edge and nothing
// else: the other edge of the caption stays, every other caption appears
// and goes when it did, and the words outside the caption are as they
// were. The one exception is the caption before a start moved: it goes
// where it would on its own, or where this one now appears when that is
// sooner, so the two never overlap. A start moved out into its time
// takes that time, #598, and moved back in gives it back, never more
// than up to where this one now appears. The caption before used to grow
// into the place a start was dragged in from, found by Tim.
func edgeBroken(c captionEdit, before, after *engine.CaptionsView) string {
	at := slices.IndexFunc(before.Captions, func(b engine.CaptionView) bool {
		if c.edge == "start" {
			return close3(b.First, c.word)
		}
		return close3(b.Last, c.word)
	})
	if at < 0 {
		return fmt.Sprintf("no caption had its %s on the word at %.3f", c.edge, c.word)
	}
	cue := before.Captions[at]
	if wordsBesides(before, cue) != wordsBesides(after, cue) {
		return "an edge moved changed a word outside its caption"
	}
	// An end moved out over the words it hid, or put back, shows them
	// again. They take no room while hidden, so words typed in meanwhile
	// can leave too little for them, and the captions from this one on
	// are then laid out the way the words put them.
	relaid := slices.IndexFunc(after.Captions, func(a engine.CaptionView) bool { return close3(a.First, cue.First) })
	if c.edge == "end" && cue.EndMoved && relaid >= 0 && !close3(after.Captions[relaid].Last, cue.Last) {
		if relaid != at {
			return fmt.Sprintf("an edge moved moved caption %d", at+1)
		}
		for k := range at {
			if !close3(after.Captions[k].Start, before.Captions[k].Start) || !close3(after.Captions[k].End, before.Captions[k].End) {
				return fmt.Sprintf("an edge moved moved caption %d before it", k+1)
			}
		}
		return ""
	}
	if len(after.Captions) != len(before.Captions) {
		return fmt.Sprintf("an edge moved left %d captions of %d", len(after.Captions), len(before.Captions))
	}
	moved := after.Captions[at]
	for k, now := range after.Captions {
		was := before.Captions[k]
		if k == at {
			if c.edge == "start" && !close3(now.End, was.End) || c.edge == "end" && !close3(now.Start, was.Start) {
				return "an edge moved moved the other edge of its caption"
			}
			continue
		}
		// Where the caption before goes on its own is not known here. Up
		// against the start before, it went there or later, and so it goes
		// where this one appears now or between the two, and no later
		// than where this one's first word is said, so the room a start
		// dragged in clears stays empty, unless the hand put its end
		// there. A start put back lays the words out as they come, which
		// can give the caption before a word. Ending sooner, it went
		// where it does on its own, and
		// still does unless this one now appears sooner.
		ends := close3(now.End, was.End)
		if c.edge == "start" && k == at-1 {
			from, to := cue.Start, moved.Start
			if close3(was.End, from) {
				most := to
				if !was.EndMoved && c.at >= 0 {
					most = max(from, min(to, clipAt(before, cue.First)))
				}
				ends = now.End >= min(from, to)-1e-3 && now.End <= most+1e-3
			} else {
				ends = close3(now.End, min(was.End, to))
			}
		}
		if !close3(now.Start, was.Start) || !ends {
			return fmt.Sprintf("an edge moved moved caption %d beside it", k+1)
		}
	}
	return ""
}

// An edit of a word, or a caption removed, stays where it was made: every
// word more than three seconds of the episode away keeps its text and its
// time. A caption removed is gone, its words from the first to the last.
// Taking words out changes no other caption: every caption still there
// appears when it did and goes when it did, and the one a word was taken
// from only draws in to the words it still shows, at the edge the word
// was at. Where the speech runs on, the caption before one whose first
// word was taken out stays up until it appears, so nothing goes blank
// while someone talks, #597, and goes when it would on its own once the
// caption after it is removed.
// showsHeard is whether a caption shows a word of the word heard at said.
func showsHeard(view *engine.CaptionsView, said float64) bool {
	for _, c := range view.Captions {
		for _, line := range c.Lines {
			for _, w := range line.Words {
				if w.Said != nil && close3(*w.Said, said) {
					return true
				}
			}
		}
	}
	return false
}

func removalBroken(c captionEdit, before, after *engine.CaptionsView) string {
	till := c.word
	if c.remove {
		at := slices.IndexFunc(before.Captions, func(b engine.CaptionView) bool { return math.Abs(b.First-c.word) < 1e-6 })
		if at < 0 {
			return fmt.Sprintf("no caption began on %.3f", c.word)
		}
		till = before.Captions[at].Last
		if slices.ContainsFunc(after.Captions, func(a engine.CaptionView) bool { return math.Abs(a.First-c.word) < 1e-6 }) {
			return "a caption removed is still there"
		}
	}
	if wordsAwayFrom(before, c.word-3, till+3) != wordsAwayFrom(after, c.word-3, till+3) {
		return "an edit changed a word more than three seconds away"
	}
	if !c.remove && !c.deletes && c.text != "" {
		return ""
	}
	// One of the words a correction made of a heard word, removed alone, is
	// taken out of what the correction reads, which undoes the typing, so
	// the captions are laid out as they were before it was typed, see
	// engine.TypeWord. The caption box removes no more than that word. When
	// it was the last word of its heard word shown, the heard word is
	// removed, and keeps to the rule.
	if !c.remove && c.part >= 0 && showsHeard(after, c.word) {
		return ""
	}
	for k, now := range after.Captions {
		b := slices.IndexFunc(before.Captions, func(b engine.CaptionView) bool { return close3(b.First, now.First) })
		if b < 0 {
			return fmt.Sprintf("caption %d is new", k+1)
		}
		was := before.Captions[b]
		starts, ends := false, false
		if !c.remove {
			said := saidIn(was)
			starts, ends = close3(c.word, said[0]), close3(c.word, said[len(said)-1])
		}
		held := false
		if !c.remove && k+1 < len(after.Captions) {
			next := after.Captions[k+1]
			n := slices.IndexFunc(before.Captions, func(b engine.CaptionView) bool { return close3(b.First, next.First) })
			held = n >= 0 && close3(was.End, before.Captions[n].Start) && close3(now.End, next.Start)
		}
		// A caption that stayed up until the next appeared, or until the
		// next one's first word where the hand moved its start in, goes
		// when it would on its own once the next is gone, and leaves the
		// time empty. That is later when the hand had moved the next one's
		// start in over it, and the hand's start went with the caption, or
		// had moved its own end out under the next one, which it then goes
		// at, short of the caption after.
		gone := b+1 < len(before.Captions) &&
			!slices.ContainsFunc(after.Captions, func(a engine.CaptionView) bool { return close3(a.First, before.Captions[b+1].First) })
		lets := false
		if gone {
			next := before.Captions[b+1]
			following := math.Inf(1)
			if k+1 < len(after.Captions) {
				following = after.Captions[k+1].Start
			}
			meets := close3(was.End, next.Start) || close3(was.End, clipAt(before, next.First))
			lets = meets && (now.End < was.End ||
				next.StartMoved && now.End <= next.End+1e-3 ||
				was.EndMoved && now.End >= was.End && now.End <= following+1e-3)
		}
		startOK := close3(now.Start, was.Start) || starts && now.Start >= was.Start-1e-3
		endOK := close3(now.End, was.End) || held || lets || ends && now.End <= was.End+1e-3
		if !startOK || !endOK {
			return fmt.Sprintf("taking words out moved caption %d", k+1)
		}
	}
	return ""
}

// clipAt is where a moment of the episode is on the clock of the clip v
// shows.
func clipAt(v *engine.CaptionsView, at float64) float64 {
	var clip engine.Clip
	for _, p := range v.Pieces {
		clip.Segments = append(clip.Segments, engine.Segment{Start: p.Start, End: p.End})
	}
	return engine.ClipTime(clip, at)
}

// saidIn are where the episode says the words a caption shows.
func saidIn(c engine.CaptionView) []float64 {
	var out []float64
	for _, l := range c.Lines {
		for _, w := range l.Words {
			if w.Said != nil {
				out = append(out, *w.Said)
			}
		}
	}
	if len(out) == 0 {
		return []float64{math.NaN()}
	}
	return out
}

// typed are the words typed in the random walks of the window: some the
// video says, some it never does, and two at once.
var typed = []string{"auf", "dem", "Schulhof", "Typ", "eine", "Arm", "ja", "Kaffee", "zwei Worte"}

// randomCaptionEdit is an edit of the captions of v the app makes: a
// word replaced, a word typed at its end or its start, which puts a word
// removed back where the video says it, a word cleared, a word framed and
// deleted, a caption removed on the clip timeline, or an edge of a caption
// dragged there, with shift or without, or put back with a double-click.
func randomCaptionEdit(r *rand.Rand, v *engine.CaptionsView) captionEdit {
	said := saidWords(v)
	w := said[r.IntN(len(said))]
	word := typed[r.IntN(len(typed))]
	edit := captionEdit{word: w.said, part: w.part}
	switch k := r.IntN(8); k {
	case 5:
		c := v.Captions[r.IntN(len(v.Captions))]
		return captionEdit{name: fmt.Sprintf("the caption on %.3f removed", c.First), word: c.First, remove: true}
	case 6, 7:
		c := v.Captions[r.IntN(len(v.Captions))]
		edge, on := "start", c.First
		if k == 7 {
			edge, on = "end", c.Last
		}
		at := on - 1 + 2*r.Float64()
		if r.IntN(4) == 0 {
			at = -1
		}
		toWords := r.IntN(2) == 0
		return captionEdit{name: fmt.Sprintf("the %s of the caption on %.3f moved to %.3f, on words %v", edge, on, at, toWords),
			word: on, edge: edge, at: at, toWords: toWords}
	case 0:
		edit.text = word
	case 1:
		edit.text = w.text + " " + word
	case 2:
		edit.text = word + " " + w.text
	case 3:
		edit.name = fmt.Sprintf("%q at %.3f cleared", w.text, w.said)
		return edit
	default:
		edit.deletes = true
		edit.name = fmt.Sprintf("%q at %.3f, part %d, deleted", w.text, w.said, w.part)
		return edit
	}
	edit.name = fmt.Sprintf("%q at %.3f corrected to %q", w.text, w.said, edit.text)
	return edit
}

// randomTimelineEdit is a gesture on the clip timeline or a crop moved in
// the video preview: an edge of the clip trimmed, a part cut out, a cut
// put back or the crop moved to the side, made through the app and named
// for a failure. What it does to the clip is held by the engine's tests of
// the gestures. Here it is a step for Undo and Redo to take back.
func (e *captionEditor) randomTimelineEdit(r *rand.Rand) string {
	ctx := context.Background()
	var held struct {
		Clips []struct {
			Segments []struct {
				Start float64 `json:"start"`
				End   float64 `json:"end"`
			} `json:"segments"`
		} `json:"clips"`
	}
	body, err := afero.ReadFile(e.svc.store.files, e.plan)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := json.Unmarshal(body, &held); err != nil || len(held.Clips) == 0 || len(held.Clips[0].Segments) == 0 {
		e.t.Fatalf("the plan holds no clip: %v", err)
	}
	pieces := held.Clips[0].Segments
	first, last := pieces[0].Start, pieces[len(pieces)-1].End
	in := first + r.Float64()*(last-first)
	var g engine.Gesture
	switch r.IntN(5) {
	case 0:
		g = engine.Gesture{Kind: "trim", Edge: "start", From: first - 0.5 + 2*r.Float64(), ToWords: r.IntN(2) == 0}
	case 1:
		g = engine.Gesture{Kind: "trim", Edge: "end", From: last + 0.5 - 2*r.Float64(), ToWords: r.IntN(2) == 0}
	case 2:
		g = engine.Gesture{Kind: "cut", From: in, To: in + 0.2 + 0.4*r.Float64()}
	case 3:
		g = engine.Gesture{Kind: "join", From: in}
		if len(pieces) > 1 {
			k := r.IntN(len(pieces) - 1)
			g.From = (pieces[k].End + pieces[k+1].Start) / 2
		}
	default:
		left := r.IntN(1400)
		_, _ = e.svc.SetCrop(ctx, e.mine, e.plan, "01", in, left)
		return fmt.Sprintf("the crop at %.3f moved to %d", in, left)
	}
	_, _ = e.svc.Reshape(ctx, e.mine, e.plan, "01", g, [2]float64{in, in})
	return fmt.Sprintf("%s %s from %.3f to %.3f, on words %v", g.Kind, g.Edge, g.From, g.To, g.ToWords)
}

func saidWords(v *engine.CaptionsView) []shownWord {
	var out []shownWord
	for _, w := range wordsOf(v) {
		if !math.IsNaN(w.said) {
			out = append(out, w)
		}
	}
	return out
}

func TestRandomCaptionEditsKeepTheirRules(t *testing.T) {
	// The first sixteen, and the ones of the first 200 that broke a rule
	// after the first sixteen held, issue #820.
	seeds := []uint64{69, 91, 112}
	for seed := range uint64(16) {
		seeds = append(seeds, seed)
	}
	for _, seed := range seeds {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewPCG(seed, 0))
			e := newCaptionEditor(t)
			// The clip before each step, for Undo, and after each step
			// taken back, for Redo: its captions as the interface is
			// given them, and its plan, which holds its crops too.
			type clipThen struct {
				view *engine.CaptionsView
				file map[string]any
			}
			var undone, redone []clipThen
			now := e.view()
			var done []string
			for range 40 {
				before, file := now, e.planFile()
				var step string
				switch k := r.IntN(10); {
				case k == 0 || k == 1:
					back := k == 0
					step = map[bool]string{true: "undo", false: "redo"}[back]
					var got Undone
					var err error
					if back {
						got, err = e.svc.Undo(e.mine)
					} else {
						got, err = e.svc.Redo(e.mine)
					}
					now = e.view()
					from, to := &undone, &redone
					if !back {
						from, to = to, from
					}
					switch {
					case err != nil:
						t.Fatalf("after %s\n%s: %v", strings.Join(done, "\n"), step, err)
					case len(*from) == 0 && (got.Done || !sameClip(now, before)):
						t.Fatalf("after %s\n%s with nothing to take back did %+v\nthen %s\nnow  %s", strings.Join(done, "\n"), step, got, spansOf(before), spansOf(now))
					case len(*from) > 0:
						want := (*from)[len(*from)-1]
						*from = (*from)[:len(*from)-1]
						*to = append(*to, clipThen{before, file})
						if !got.Done || !sameClip(now, want.view) {
							t.Fatalf("after %s\n%s does not put it back\nwant %s\nnow  %s", strings.Join(done, "\n"), step, spansOf(want.view), spansOf(now))
						}
						if held := e.planFile(); !reflect.DeepEqual(held, want.file) {
							t.Fatalf("after %s\n%s does not put the plan back\nwant %v\nnow  %v", strings.Join(done, "\n"), step, want.file, held)
						}
					}
				case k == 2 || k == 3:
					step = e.randomTimelineEdit(r)
					now = e.view()
					if !reflect.DeepEqual(e.planFile(), file) {
						undone = append(undone, clipThen{before, file})
						redone = nil
					}
				case len(now.Captions) == 0:
					// Every caption is removed, and there is nothing to
					// edit until one is taken back.
					step = "nothing to edit"
				default:
					c := randomCaptionEdit(r, now)
					step = c.name
					e.make(c)
					now = e.view()
					if reflect.DeepEqual(e.planFile(), file) {
						if !sameClip(now, before) {
							t.Fatalf("after %s\n%s changed the captions and not the plan", strings.Join(done, "\n"), step)
						}
						break
					}
					undone = append(undone, clipThen{before, file})
					redone = nil
					if why := broken(c, before, now); why != "" {
						t.Fatalf("after %s\n%s: %s\nthen %s\nnow  %s", strings.Join(done, "\n"), step, why, spansOf(before), spansOf(now))
					}
				}
				done = append(done, step)
			}
		})
	}
}

// Every word corrected, removed or typed into two, and every caption
// removed, from the clip as it comes, keeps the rules, and so does
// every edge of every caption moved in, out and put back.
func TestEveryCaptionEditKeepsTheRules(t *testing.T) {
	t.Parallel()
	first := newCaptionEditor(t).view()
	var edits []captionEdit
	for _, w := range saidWords(first) {
		for _, text := range []string{"Hof", "", "zwei Worte"} {
			edits = append(edits, captionEdit{name: fmt.Sprintf("%q at %.3f corrected to %q", w.text, w.said, text), word: w.said, part: -1, text: text})
		}
	}
	for _, c := range first.Captions {
		edits = append(edits, captionEdit{name: fmt.Sprintf("the caption on %.3f removed", c.First), word: c.First, remove: true})
		for _, m := range []struct {
			edge  string
			word  float64
			moves []float64
		}{{"start", c.First, []float64{0.3, -0.5, -2}}, {"end", c.Last, []float64{-0.3, 0.5, 2}}} {
			for _, by := range m.moves {
				for _, toWords := range []bool{false, true} {
					edits = append(edits, captionEdit{name: fmt.Sprintf("the %s of the caption on %.3f moved by %.1f, on words %v", m.edge, m.word, by, toWords),
						word: m.word, edge: m.edge, at: m.word + by, toWords: toWords})
				}
			}
		}
	}
	for _, c := range edits {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newCaptionEditor(t)
			before, file := e.view(), e.planFile()
			e.make(c)
			after := e.view()
			// Every one of these edits does something to a fresh clip, so a
			// refused one would pass every rule below and prove nothing.
			if reflect.DeepEqual(e.planFile(), file) {
				t.Fatalf("the edit changed nothing in the plan")
			}
			if why := broken(c, before, after); why != "" {
				t.Errorf("%s\nthen %s\nnow  %s", why, spansOf(before), spansOf(after))
			}
			if c.edge == "" {
				return
			}
			// And put back, the double-click on the edge.
			back := c
			back.at = -1
			e.make(back)
			if why := broken(back, after, e.view()); why != "" {
				t.Errorf("put back: %s\nthen %s\nnow  %s", why, spansOf(after), spansOf(e.view()))
			}
		})
	}
}

// A word removed with its caption stays removed when a word typed in
// beside it, in the caption after, is deleted in the caption box: "Jahre"
// typed as "Jahre Schulhof", the caption with "Jahre" removed, then
// "Schulhof" deleted. "Jahre" came back, and the captions after it were
// laid out again, issue #820.
func TestAWordRemovedWithItsCaptionStaysRemoved(t *testing.T) {
	t.Parallel()
	e := newCaptionEditor(t)
	const jahre = 11.830
	e.make(captionEdit{word: jahre, text: "Jahre Schulhof"})
	typed := e.view()
	var holds, after float64 = math.NaN(), math.NaN()
	for _, c := range typed.Captions {
		for _, w := range wordsOf(&engine.CaptionsView{Captions: []engine.CaptionView{c}}) {
			if math.Abs(w.said-jahre) < 1e-3 && w.part == 0 {
				holds = c.First
			}
			if w.part == 1 && w.text == "Schulhof" {
				after = c.First
			}
		}
	}
	if math.IsNaN(holds) || math.IsNaN(after) || holds == after {
		t.Fatalf("the two words typed are not in two captions: %s", spansOf(typed))
	}
	e.make(captionEdit{word: holds, remove: true})
	removed := e.view()
	e.make(captionEdit{word: jahre, deletes: true, part: 1})
	now := e.view()
	for _, w := range wordsOf(now) {
		if w.text == "Jahre" {
			t.Fatalf("Jahre came back\nthen %s\nnow  %s", spansOf(removed), spansOf(now))
		}
	}
}

// A word corrected in the caption box while the transcript search is open
// reads corrected in its card the next time the cards are asked for,
// because the plan it changed is laid out again, and only that plan.
func TestAWordCorrectedWithTheSearchOpenReadsCorrectedInItsCard(t *testing.T) {
	e := newCaptionEditor(t)
	cards := func() string {
		t.Helper()
		cards, err := e.svc.Sentences(e.mine)
		if err != nil {
			t.Fatal(err)
		}
		var texts []string
		for _, c := range cards {
			texts = append(texts, c.Clip+" "+c.Text)
		}
		return strings.Join(texts, " | ")
	}
	before := cards()
	if !strings.Contains(before, "Schulhof") {
		t.Fatalf("no card reads Schulhof: %s", before)
	}
	at := -1.0
	for _, w := range captionedWords() {
		if w[2] == "Schulhof" {
			at = w[0].(float64)
		}
	}
	if _, err := e.svc.SetWord(context.Background(), e.mine, e.plan, "01", e.key(at, 0), "Pausenhof"); err != nil {
		t.Fatal(err)
	}
	after := cards()
	if strings.Contains(after, "Schulhof") || !strings.Contains(after, "clips.json/01") || !strings.Contains(after, "Pausenhof") {
		t.Errorf("after the correction the cards read %s", after)
	}
}

// The transcript search answers over the cards as they are, the ones
// Sentences sends, issue #927: a word corrected in a clip is found as it
// reads now, and no longer as it was. A search before any read of the
// cards reads them.
func TestTheTranscriptSearchAnswersOverTheCardsAsTheyAre(t *testing.T) {
	e := newCaptionEditor(t)
	finds := func(typed string) []string {
		t.Helper()
		found, err := e.svc.SearchSaid(e.mine, typed)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, f := range found {
			out = append(out, fmt.Sprintf("%s %v", f.Clip, f.Bold))
		}
		return out
	}
	if got := finds("schulhof"); len(got) != 1 || !strings.HasPrefix(got[0], "clips.json/01 [[") {
		t.Fatalf("schulhof, before any read of the cards, finds %v, want one card of clip 01 with a word in bold", got)
	}
	if got := finds("schulhfo"); len(got) != 1 {
		t.Errorf("schulhfo, typed with a slip, finds %v, want the card of Schulhof", got)
	}
	at := -1.0
	for _, w := range captionedWords() {
		if w[2] == "Schulhof" {
			at = w[0].(float64)
		}
	}
	if _, err := e.svc.SetWord(context.Background(), e.mine, e.plan, "01", e.key(at, 0), "Pausenhof"); err != nil {
		t.Fatal(err)
	}
	if got, gone := finds("pausenhof"), finds("schulhof"); len(got) != 1 || len(gone) != 0 {
		t.Errorf("after the correction, pausenhof finds %v and schulhof %v", got, gone)
	}
}

// A clip's first word corrected in the caption box renames the clip: the
// card says the words it shows now, in the answer to the correction and in
// the clip list after it. It kept the title it was found with, the user's
// report on issue #1015.
func TestAClipsFirstWordCorrectedRenamesItsCard(t *testing.T) {
	e := newCaptionEditor(t)
	title := func() string {
		t.Helper()
		clips, err := e.svc.Clips(context.Background(), e.mine)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range clips {
			if c.ID == "01" {
				return c.Title
			}
		}
		t.Fatal("the clip list has no clip 01")
		return ""
	}
	if got, want := title(), "Ich war vielleicht sechs Jahre alt, als mich auf dem"; got != want {
		t.Fatalf("before the correction the card says %q, not %q", got, want)
	}
	answer, err := e.svc.SetWord(context.Background(), e.mine, e.plan, "01", e.key(10, 0), "Er")
	if err != nil {
		t.Fatal(err)
	}
	want := "Er war vielleicht sechs Jahre alt, als mich auf dem Schulhof"
	if entry := answer.Clip; entry.Title != want {
		t.Errorf("the answer to the correction says %q, not %q", entry.Title, want)
	}
	if got := title(); got != want {
		t.Errorf("after the correction the card says %q, not %q", got, want)
	}
}
