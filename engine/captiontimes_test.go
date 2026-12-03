package engine

import (
	"bytes"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"framefairy/engine/timed"

	"github.com/spf13/afero"
)

// Two captions in two pieces of a clip: "Als Kind stand ich dort." from 10
// to 12 in the episode, 0 to 2 in the clip, and "Und dann" from 20.2, 3.2
// in the clip.
func timedClip() Clip {
	return Clip{Segments: []Segment{{Start: 10, End: 13}, {Start: 20, End: 22}}}
}

// timedWords are the words of the episode timedClip says.
func timedWords() []timed.Cue {
	return []timed.Cue{
		{Start: 10.1, End: 10.4, Text: "Als"}, {Start: 10.4, End: 10.7, Text: "Kind"}, {Start: 10.7, End: 11.2, Text: "stand"},
		{Start: 11.2, End: 11.5, Text: "ich"}, {Start: 11.5, End: 12.0, Text: "dort."},
		{Start: 20.2, End: 20.6, Text: "Und"}, {Start: 20.6, End: 21.4, Text: "dann"},
	}
}

func moved(start, end *float64) CaptionTime { return CaptionTime{Start: start, End: end} }

func at(v float64) *float64 { return &v }

// A share of a clip is a share of the clip as it plays, its cuts taken
// out, and lands in the episode past every cut before it. Issue #539.
func TestAShareOfAClipLandsPastItsCuts(t *testing.T) {
	for _, c := range []struct {
		name   string
		pieces []Segment
		shares [][2]float64
	}{
		{"no cut", []Segment{{Start: 10, End: 20}}, [][2]float64{{0, 10}, {0.5, 15}, {0.9, 19}}},
		// Half way is the first moment after the cut, never inside it.
		{"one cut in the middle", []Segment{{Start: 10, End: 14}, {Start: 16, End: 20}},
			[][2]float64{{0, 10}, {0.3, 12.4}, {0.5, 16}, {0.9, 19.2}}},
		{"a cut at the start", []Segment{{Start: 13, End: 20}}, [][2]float64{{0, 13}, {0.5, 16.5}, {0.9, 19.3}}},
		{"a cut at the end", []Segment{{Start: 10, End: 14}, {Start: 16, End: 17}},
			[][2]float64{{0, 10}, {0.5, 12.5}, {0.9, 16.5}}},
	} {
		for _, sh := range c.shares {
			if got := ShareTime(Clip{Segments: c.pieces}, sh[0]); !near(got, sh[1]) {
				t.Errorf("%s: %.1f of the clip is %.3f in the episode, want %.1f", c.name, sh[0], got, sh[1])
			}
		}
	}
}

func TestTheClocksOfAClipAndItsEpisodeMeet(t *testing.T) {
	clip := timedClip()
	for _, c := range []struct{ clip, episode float64 }{{0, 10}, {2.5, 12.5}, {3, 20}, {4.2, 21.2}} {
		if got := EpisodeTime(clip, c.clip); !near(got, c.episode) {
			t.Errorf("%.1f in the clip is %.2f in the episode, want %.1f", c.clip, got, c.episode)
		}
		if got := ClipTime(clip, c.episode); !near(got, c.clip) {
			t.Errorf("%.1f in the episode is %.2f in the clip, want %.1f", c.episode, got, c.clip)
		}
	}
	// A moment the clip cuts out is the moment the clip comes back.
	if got := ClipTime(clip, 16); !near(got, 3) {
		t.Errorf("a moment cut out is %.2f in the clip", got)
	}
}

func TestACaptionIsShownEarlier(t *testing.T) {
	clip := timedClip()
	natural := Captions(clip, timedWords(), 38, nil)
	// "Und dann" shown 0.15 s before "Und" is heard: 3.05 in the clip. It
	// lies in the pause after the first caption has gone, so nothing else
	// moves.
	clip.CaptionTimes = map[string]CaptionTime{wordKey(20.2): moved(at(20.05), nil)}
	got := Captions(clip, timedWords(), 38, nil)
	if !near(got[1].Start, 3.05) || !near(got[0].End, natural[0].End) {
		t.Errorf("got %+v, was %+v", got, natural)
	}
	// Earlier than the piece it is in begins is a moment the clip cuts out,
	// so it is shown the moment the clip comes back.
	clip.CaptionTimes = map[string]CaptionTime{wordKey(20.2): moved(at(19.8), nil)}
	if got := Captions(clip, timedWords(), 38, nil); !near(got[1].Start, 3.0) {
		t.Errorf("a start in what the clip cuts out: %+v", got[1])
	}
	// Earlier than the caption before it goes, which a plan of an older
	// version kept: it is shown where it was put, and the caption before
	// goes there, the way that version showed it. Moving an edge now never
	// puts it there, see TestACaptionEdgeStopsAtTheCaptionBeside.
	for _, early := range []float64{11.9, 0} {
		clip.CaptionTimes = map[string]CaptionTime{wordKey(20.2): moved(at(early), nil)}
		got = Captions(clip, timedWords(), 38, nil)
		want := math.Max(ClipTime(clip, early), natural[0].Start+shortestMoved)
		if !near(got[0].Start, natural[0].Start) || !near(got[1].Start, want) || !near(got[0].End, want) {
			t.Errorf("a start kept at %.1f over the caption before: %+v, was %+v", early, got, natural)
		}
	}
}

// A caption that appears later leaves the caption before it as it was,
// where the two met. It used to take it along.
func TestACaptionShownLaterLeavesTheOneBeforeAlone(t *testing.T) {
	clip := timedClip()
	words := []timed.Cue{{Start: 10.1, End: 10.4, Text: "Als"}, {Start: 10.4, End: 10.7, Text: "Kind"}, {Start: 10.7, End: 11.0, Text: "stand."},
		{Start: 11.0, End: 11.3, Text: "Und"}, {Start: 11.3, End: 11.6, Text: "dann"}, {Start: 11.6, End: 12.0, Text: "ich."}}
	natural := Captions(clip, words, 12, nil)
	if len(natural) < 2 || !near(natural[0].End, natural[1].Start) {
		t.Fatalf("two captions that meet were wanted: %+v", natural)
	}
	clip.CaptionTimes = map[string]CaptionTime{wordKey(natural[1].Opens): moved(at(EpisodeTime(clip, natural[1].Start)+0.3), nil)}
	got := Captions(clip, words, 12, nil)
	if !near(got[0].End, natural[0].End) || !near(got[1].Start, natural[1].Start+0.3) {
		t.Errorf("shown later: %+v, was %+v", got, natural)
	}
}

func TestACaptionGoesEarlierAndStaysLonger(t *testing.T) {
	clip := timedClip()
	natural := Captions(clip, timedWords(), 38, nil)
	// Gone half a second after "dort." starts: the next is where it was.
	clip.CaptionTimes = map[string]CaptionTime{wordKey(11.5): moved(nil, at(12.0))}
	got := Captions(clip, timedWords(), 38, nil)
	if !near(got[0].End, 2.0) || !near(got[1].Start, natural[1].Start) {
		t.Errorf("gone earlier: %+v", got)
	}
	// Longer than the next one lets it: it stops where the next begins.
	clip.CaptionTimes = map[string]CaptionTime{wordKey(11.5): moved(nil, at(21))}
	got = Captions(clip, timedWords(), 38, nil)
	if !near(got[0].End, got[1].Start) {
		t.Errorf("stayed over the next caption: %+v", got)
	}
	// And a caption never ends before it began.
	clip.CaptionTimes = map[string]CaptionTime{wordKey(11.5): moved(nil, at(0))}
	got = Captions(clip, timedWords(), 38, nil)
	if got[0].End < got[0].Start+shortestMoved-1e-9 {
		t.Errorf("ended before it began: %+v", got)
	}
}

// A timing kept against a word keeps that word at the edge of a caption,
// when the captions would break elsewhere, at another size or once words
// typed before it lay them out again. It used to be left unused there,
// and the words the hand had hidden came back, issue #820.
func TestATimingKeepsItsWordAtTheEdge(t *testing.T) {
	clip := timedClip()
	natural := Captions(clip, timedWords(), 38, nil)
	if len(natural) != 2 || !near(natural[0].Closes, 11.5) {
		t.Fatalf("the sentence is not one caption without the timing: %+v", natural)
	}
	clip.CaptionTimes = map[string]CaptionTime{wordKey(10.7): moved(nil, at(11.0))}
	got := Captions(clip, timedWords(), 38, nil)
	if len(got) != 3 {
		t.Fatalf("%d captions with the timing, want 3: %+v", len(got), got)
	}
	if !near(got[0].Closes, 10.7) || !near(got[0].End, 1.0) || got[0].Text != "Als Kind stand" {
		t.Errorf("the caption does not end on its word where the hand put it: %+v", got[0])
	}
	if !near(got[1].Opens, 11.2) || got[1].Text != "ich dort." {
		t.Errorf("the words after it are not the next caption: %+v", got[1])
	}
	if !near(got[2].Start, natural[1].Start) || !near(got[2].End, natural[1].End) {
		t.Errorf("the caption after the sentence moved: %+v, was %+v", got[2], natural[1])
	}
}

func TestSetCaptionTimeKeepsItAgainstTheWord(t *testing.T) {
	fsys, path := editablePlanPath(t)
	tr := editableTranscript()
	if _, err := SetCaptionTime(fsys, path, "01", 10.0, "start", 9.8, false, tr, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := SetCaptionTime(fsys, path, "01", 13.0, "end", 13.6, false, tr, nil); err != nil {
		t.Fatal(err)
	}
	c := clipsOf(t, fsys, path)["01"]
	if got := c.CaptionTimes[heardKey(10000)].Start; got == nil || !near(*got, 9.8) {
		t.Errorf("start %v", got)
	}
	if got := c.CaptionTimes[heardKey(13000)].End; got == nil || !near(*got, 13.6) {
		t.Errorf("end %v", got)
	}
	// Put back where the words put it, and nothing is left behind.
	if _, err := SetCaptionTime(fsys, path, "01", 10.0, "start", math.NaN(), false, tr, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := SetCaptionTime(fsys, path, "01", 13.0, "end", math.NaN(), false, tr, nil); err != nil {
		t.Fatal(err)
	}
	body, _ := afero.ReadFile(fsys, path)
	if strings.Contains(string(body), "caption_times") {
		t.Errorf("an empty record of moved captions was left:\n%s", body)
	}
	// Only a word of the clip, and only a moment of an episode.
	if _, err := SetCaptionTime(fsys, path, "01", 20.1, "start", 20, false, tr, nil); err == nil {
		t.Error("a word of another clip was taken")
	}
	if _, err := SetCaptionTime(fsys, path, "01", 10.0, "middle", 10, false, tr, nil); err == nil {
		t.Error("an edge that is not an edge was taken")
	}
	if _, err := SetCaptionTime(fsys, path, "01", 10.0, "start", math.Inf(1), false, tr, nil); err == nil {
		t.Error("a moment that is not one was taken")
	}
}

func TestCaptionTimesFromAPlanAreChecked(t *testing.T) {
	got := readCaptionTimes(map[string]any{
		"10100":  map[string]any{"start": 9.9},
		"x":      map[string]any{"start": 1.0},
		"010100": map[string]any{"start": 1.0},
		"-5":     map[string]any{"start": 1.0},
		"11500":  map[string]any{"end": -1.0, "start": "soon"},
		"12000":  "not an object",
	})
	if len(got) != 1 || got["10100"].Start == nil || *got["10100"].Start != 9.9 {
		t.Errorf("got %+v", got)
	}
}

// shownCaptions is what the captions of clip 01 of editablePlan read, with
// when each appears and goes on the clip's clock.
func shownCaptions(t *testing.T, fsys afero.Fs, path string, tr *Transcript) []string {
	t.Helper()
	view, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range view.Captions {
		var words []string
		for _, line := range c.Lines {
			for _, w := range line.Words {
				words = append(words, w.Text)
			}
		}
		out = append(out, fmt.Sprintf("%.2f-%.2f %s", c.Start, c.End, strings.Join(words, " ")))
	}
	return out
}

// An edge of a caption dragged in over a word takes the word out of it,
// and dragged back out over it puts it back. Clip 01 of editablePlan reads
// "eins zwei" from 0 to 1.1 on its clock, and "drei vier" from 1.2. Found
// by Tim, who shortened a caption on the clip timeline and found its word
// still there.
func TestDraggingACaptionEdgeOverAWordRemovesIt(t *testing.T) {
	fsys, path := editablePlanPath(t)
	tr := editableTranscript()
	was := shownCaptions(t, fsys, path, tr)
	if len(was) != 2 || !strings.HasSuffix(was[0], " eins zwei") || !strings.HasSuffix(was[1], " drei vier") {
		t.Fatalf("the clip reads %q", was)
	}
	// The end of "eins zwei" over the middle of "zwei", 10.8 in the
	// episode, to 10.7. The edge stays where it was let go, which is where
	// the drag showed it.
	if _, err := SetCaptionTime(fsys, path, "01", 10.6, "end", 10.7, false, tr, nil); err != nil {
		t.Fatal(err)
	}
	if got := shownCaptions(t, fsys, path, tr); got[0] != "0.00-0.70 eins" || got[1] != was[1] {
		t.Errorf("the right edge dragged over zwei: %q, was %q", got, was)
	}
	// Back out over it, and zwei is back, the edge where it was let go.
	if _, err := SetCaptionTime(fsys, path, "01", 10.6, "end", 11.05, false, tr, nil); err != nil {
		t.Fatal(err)
	}
	if got := shownCaptions(t, fsys, path, tr); got[0] != "0.00-1.05 eins zwei" || got[1] != was[1] {
		t.Errorf("the right edge dragged back over zwei: %q, was %q", got, was)
	}
	before := shownCaptions(t, fsys, path, tr)[0]
	// The start of "drei vier" over the middle of "drei", 12.2 in the
	// episode, to 12.5, which is 1.7 on the clip's clock. The caption
	// before stays as it was.
	if _, err := SetCaptionTime(fsys, path, "01", 12.0, "start", 12.5, false, tr, nil); err != nil {
		t.Fatal(err)
	}
	if got := shownCaptions(t, fsys, path, tr); got[0] != before || got[1] != "1.70-3.30 vier" {
		t.Errorf("the left edge dragged over drei: %q", got)
	}
	// And over every word: it stops just before the middle of the
	// last, which stays, since delete removes a caption whole. It passed
	// it and the caption showed a word outside its time, issue #820.
	if _, err := SetCaptionTime(fsys, path, "01", 10.0, "start", 10.95, false, tr, nil); err != nil {
		t.Fatal(err)
	}
	if got := shownCaptions(t, fsys, path, tr); got[0] != "0.80-1.05 zwei" {
		t.Errorf("the left edge dragged over the whole caption: %q", got)
	}
}

// An edge is moved no further out than the caption beside it, so moving
// one changes no other: not the edge beside it, and not later, when that
// one is put back where its words put it. The caption before used to grow
// into the place a start had been moved to when its end was put back.
func TestACaptionEdgeStopsAtTheCaptionBeside(t *testing.T) {
	fsys, path := editablePlanPath(t)
	tr := editableTranscript()
	was := shownCaptions(t, fsys, path, tr)
	// The start of "drei vier" out to 10.5, over all of "eins zwei".
	if _, err := SetCaptionTime(fsys, path, "01", 12.0, "start", 10.5, false, tr, nil); err != nil {
		t.Fatal(err)
	}
	if got := shownCaptions(t, fsys, path, tr); got[0] != was[0] || got[1] != "1.10-3.30 drei vier" {
		t.Fatalf("a start moved over the caption before: %q, was %q", got, was)
	}
	// The end of "eins zwei" in to 10.9, and then put back: it stops where
	// "drei vier" appears, which stays where it was put.
	if _, err := SetCaptionTime(fsys, path, "01", 10.6, "end", 10.9, false, tr, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := SetCaptionTime(fsys, path, "01", 10.6, "end", math.NaN(), false, tr, nil); err != nil {
		t.Fatal(err)
	}
	if got := shownCaptions(t, fsys, path, tr); got[0] != was[0] || got[1] != "1.10-3.30 drei vier" {
		t.Errorf("an end put back: %q, was %q", got, was)
	}
	// The end of "eins zwei" out over "drei vier" stops where it appears.
	if _, err := SetCaptionTime(fsys, path, "01", 12.0, "start", math.NaN(), false, tr, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := SetCaptionTime(fsys, path, "01", 10.6, "end", 12.6, false, tr, nil); err != nil {
		t.Fatal(err)
	}
	if got := shownCaptions(t, fsys, path, tr); got[0] != "0.00-1.20 eins zwei" || got[1] != was[1] {
		t.Errorf("an end moved over the caption after: %q, was %q", got, was)
	}
}

// An edge moved by hand stays where it was put when the word it is kept
// against is removed in the caption box. It is kept against the last word
// the caption was laid out from, and a removed word is still laid out. It
// was kept against the last word shown, so the caption Tim had shortened
// grew back to where its words put it the moment he removed its last word.
// The moment it is moved to, 0.85 on the clip's clock, is not where the
// words would put it, 0.9, so the test sees which of the two it is.
func TestAMovedEdgeStaysWhenItsWordIsRemoved(t *testing.T) {
	fsys, path := editablePlanPath(t)
	tr := editableTranscript()
	// The end of "eins zwei" moved from 1.1 to 0.85, short of the middle
	// of "zwei", 0.8, which stays.
	if _, err := SetCaptionTime(fsys, path, "01", 10.6, "end", 10.85, false, tr, nil); err != nil {
		t.Fatal(err)
	}
	if got := shownCaptions(t, fsys, path, tr); got[0] != "0.00-0.85 eins zwei" {
		t.Fatalf("moved: %q", got)
	}
	if err := setWordText(fsys, path, "01", 10.6, "", tr); err != nil {
		t.Fatal(err)
	}
	if got := shownCaptions(t, fsys, path, tr); got[0] != "0.00-0.85 eins" {
		t.Errorf("zwei removed in the caption box: %q", got)
	}
	if view, _ := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil); !view.Captions[0].EndMoved {
		t.Error("the edge where the hand put it is not said to be")
	}
}

// A word removed in the caption box stays removed whatever the edge of its
// caption does: dragged out over it, in and back out, or put back. Removing
// a word fixes what the caption reads, like a typo, and an edge sets when
// it is shown. Tim removed a word, dragged the start of the caption after
// it out to where he heard its next word begin, and the word came back,
// #598.
func TestNoEdgeBringsBackAWordRemovedInTheCaptionBox(t *testing.T) {
	fsys, path := editablePlanPath(t)
	tr := editableTranscript()
	if err := setWordText(fsys, path, "01", 10.6, "", tr); err != nil {
		t.Fatal(err)
	}
	if got := shownCaptions(t, fsys, path, tr)[0]; got != "0.00-0.90 eins" {
		t.Fatalf("zwei removed: %q", got)
	}
	for _, step := range []struct {
		name string
		at   float64
		want string
	}{
		{"dragged out over zwei", 11.05, "0.00-1.05 eins"},
		{"dragged in", 10.45, "0.00-0.45 eins"},
		{"dragged back out", 11.05, "0.00-1.05 eins"},
		{"put back", math.NaN(), "0.00-0.90 eins"},
	} {
		if _, err := SetCaptionTime(fsys, path, "01", 10.6, "end", step.at, false, tr, nil); err != nil {
			t.Fatal(err)
		}
		if got := shownCaptions(t, fsys, path, tr)[0]; got != step.want {
			t.Errorf("%s: %q, want %q", step.name, got, step.want)
		}
	}
}

// An edge moved out past where its words put it stays where it was put
// when its word is removed in the caption box, since removing a word fixes
// what the caption reads, not when it is shown, #598. Typed back, the word
// is shown from there again.
func TestAnEdgeMovedOutStaysWhenItsWordIsRemoved(t *testing.T) {
	fsys, path := editablePlanPath(t)
	tr := editableTranscript()
	// The start of "drei vier" moved out from 1.2 to 1.15.
	if _, err := SetCaptionTime(fsys, path, "01", 12.0, "start", 11.95, false, tr, nil); err != nil {
		t.Fatal(err)
	}
	if got := shownCaptions(t, fsys, path, tr); got[1] != "1.15-3.30 drei vier" {
		t.Fatalf("moved: %q", got)
	}
	if err := setWordText(fsys, path, "01", 12.0, "", tr); err != nil {
		t.Fatal(err)
	}
	view, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := shownCaptions(t, fsys, path, tr); got[1] != "1.15-3.30 vier" || !view.Captions[1].StartMoved {
		t.Errorf("drei removed in the caption box: %q, moved %v", got, view.Captions[1].StartMoved)
	}
	if err := setWordText(fsys, path, "01", 12.0, "drei", tr); err != nil {
		t.Fatal(err)
	}
	if got := shownCaptions(t, fsys, path, tr); got[1] != "1.15-3.30 drei vier" {
		t.Errorf("drei typed back: %q", got)
	}
}

// A word that the start of the clip cuts into is passed by the start of
// its caption in the part of it the clip shows: "eins" is 10.0 to 10.5 in
// the episode and the clip starts at 10.3, so it shows 0 to 0.2 of it, and
// a start moved to 0.15 takes it out. The word keeps its own time on the
// clip's clock, -0.3 to 0.2, whose middle the start can never pass, so it
// stayed, while the drag had hidden it.
func TestAWordTheClipCutsIntoIsPassed(t *testing.T) {
	fsys, path := editablePlanPath(t)
	tr := editableTranscript()
	if err := TrimClip(fsys, path, "01", 10.3, 13.1, tr, 0, ToFrames); err != nil {
		t.Fatal(err)
	}
	if got := shownCaptions(t, fsys, path, tr); !strings.HasSuffix(got[0], " eins zwei") {
		t.Fatalf("the clip reads %q", got)
	}
	if _, err := SetCaptionTime(fsys, path, "01", 10.0, "start", 10.45, false, tr, nil); err != nil {
		t.Fatal(err)
	}
	if got := shownCaptions(t, fsys, path, tr); !strings.HasSuffix(got[0], " zwei") || strings.Contains(got[0], "eins") {
		t.Errorf("the start moved over the part of eins the clip shows: %q", got)
	}
}

// What moving an edge shows while the hand moves is what letting go of it
// saves, and showing it writes nothing.
func TestAnEdgeShowsWhatItSaves(t *testing.T) {
	fsys, path := editablePlanPath(t)
	tr := editableTranscript()
	for _, step := range []struct {
		word float64
		edge string
		at   float64
	}{{10.6, "end", 10.7}, {10.6, "end", 11.05}, {12.0, "start", 12.5}, {12.0, "start", 10.5}, {10.0, "start", 10.95}} {
		view, err := ShapeCaptionTime(planAt(t, fsys, path), "01", step.word, step.edge, step.at, false, tr, nil)
		if err != nil {
			t.Fatal(err)
		}
		plan, _ := afero.ReadFile(fsys, path)
		if _, err := ShapeCaptionTime(planAt(t, fsys, path), "01", step.word, step.edge, step.at, false, tr, nil); err != nil {
			t.Fatal(err)
		}
		if now, _ := afero.ReadFile(fsys, path); !bytes.Equal(now, plan) {
			t.Fatal("showing an edge wrote the plan")
		}
		if _, err := SetCaptionTime(fsys, path, "01", step.word, step.edge, step.at, false, tr, nil); err != nil {
			t.Fatal(err)
		}
		saved, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !view.Drawing().InHand() || saved.Drawing().InHand() {
			t.Errorf("the edge shown is in the hand %v and the one saved %v, want only the one shown",
				view.Drawing().InHand(), saved.Drawing().InHand())
		}
		if !reflect.DeepEqual(view.Captions, saved.Captions) {
			t.Errorf("%s moved to %.2f showed %+v and saved %+v", step.edge, step.at, view.Captions, saved.Captions)
		}
		plan, _ = afero.ReadFile(fsys, path)
	}
}

// Only an edge of a caption is moved: a word in the middle of one is no
// edge, and a start is not an end.
func TestOnlyACaptionEdgeIsMoved(t *testing.T) {
	fsys, path := editablePlanPath(t)
	tr := editableTranscript()
	for _, c := range []struct {
		word float64
		edge string
	}{{10.6, "start"}, {10.0, "end"}, {13.0, "start"}} {
		if _, err := SetCaptionTime(fsys, path, "01", c.word, c.edge, 10.7, false, tr, nil); err == nil {
			t.Errorf("the %s of a caption on the word at %.1f was moved", c.edge, c.word)
		}
		if _, err := ShapeCaptionTime(planAt(t, fsys, path), "01", c.word, c.edge, 10.7, false, tr, nil); err == nil {
			t.Errorf("the %s of a caption on the word at %.1f was shown moved", c.edge, c.word)
		}
	}
}

// A double-click on an edge puts it back where all its words put it, and
// shows again the words its drag hid, however often it was dragged. Tim
// dragged a right edge in over a word and put it back, then dragged it in
// again and double-clicked, and the edge stayed where it was: putting it
// back only took it to where the words left put it, with the words still
// out, which after a drag is about where it already stood. A word removed
// in the caption box stays removed, since a double-click on an edge sets
// when the caption is shown, the way a drag does, #598.
func TestAnEdgePutBackShowsItsWords(t *testing.T) {
	fsys, path := editablePlanPath(t)
	tr := editableTranscript()
	was := shownCaptions(t, fsys, path, tr)
	for _, drag := range []float64{10.7, 10.3} {
		if _, err := SetCaptionTime(fsys, path, "01", 10.6, "end", drag, false, tr, nil); err != nil {
			t.Fatal(err)
		}
		if got := shownCaptions(t, fsys, path, tr); got[0] == was[0] {
			t.Fatalf("dragged to %.1f: %q", drag, got)
		}
		done, err := SetCaptionTime(fsys, path, "01", 10.6, "end", math.NaN(), false, tr, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := shownCaptions(t, fsys, path, tr); got[0] != was[0] || got[1] != was[1] || done.Back != 1 {
			t.Errorf("put back after a drag to %.1f: %q, %d back, was %q", drag, got, done.Back, was)
		}
	}
	// A word removed in the caption box draws the edge in, and the edge
	// was moved by no hand, so there is nothing to put back.
	if err := setWordText(fsys, path, "01", 10.6, "", tr); err != nil {
		t.Fatal(err)
	}
	view, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	if view.Captions[0].EndMoved {
		t.Error("an edge drawn in with its removed word says it can be put back")
	}
	if _, err := SetCaptionTime(fsys, path, "01", 10.6, "end", math.NaN(), false, tr, nil); err != nil {
		t.Fatal(err)
	}
	if got := shownCaptions(t, fsys, path, tr); got[0] != "0.00-0.90 eins" {
		t.Errorf("put back after a removal in the caption box: %q", got)
	}
	// And a start, over the first word.
	if _, err := SetCaptionTime(fsys, path, "01", 12.0, "start", 12.5, false, tr, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := SetCaptionTime(fsys, path, "01", 12.0, "start", math.NaN(), false, tr, nil); err != nil {
		t.Fatal(err)
	}
	if got := shownCaptions(t, fsys, path, tr); got[1] != was[1] || got[0] != "0.00-0.90 eins" {
		t.Errorf("a start put back: %q, was %q", got, was)
	}
}

// An edge dragged onto the edge of the caption beside lands on it, on the
// clock the captions are drawn on. The captions are laid out on the
// clip put on the video's frames, see ClipDrawing, and the moment an edge
// is dragged to was read on the plan's clip, whose pieces at 25 frames a
// second start up to a frame away, so the start of "drei vier" dragged
// onto the end of "eins zwei" stopped short of it by the difference.
func TestAnEdgeIsMovedOnTheClockItIsDrawnOn(t *testing.T) {
	fsys, path := editablePlanPath(t)
	// The clip from 10.01, inside the video's frame from 10.
	plan := strings.Replace(editablePlan, `"start": 10.0, "end": 11.1`, `"start": 10.01, "end": 11.1`, 1)
	if err := afero.WriteFile(fsys, path, []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := editableTranscript()
	look := &Look{Source: SourceInfo{FPSNum: 25, FPSDen: 1}}
	shown := func() []CaptionView {
		t.Helper()
		view, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, look)
		if err != nil {
			t.Fatal(err)
		}
		return view.Captions
	}
	_, clip, err := planClip(fsys, path, "01")
	if err != nil {
		t.Fatal(err)
	}
	framed := look.Source.OnFrames(clip)
	if ClipTime(framed, 12.5) == ClipTime(clip, 12.5) {
		t.Fatal("the clip is on the frames already, so the test proves nothing")
	}
	was := shown()
	onto := EpisodeTime(framed, was[0].End)
	if _, err := SetCaptionTime(fsys, path, "01", 12.0, "start", onto, false, tr, look); err != nil {
		t.Fatal(err)
	}
	now := shown()
	if math.Abs(now[1].Start-was[0].End) > 0.0015 {
		t.Errorf("the start of %q dragged onto the end of the caption before, %.3f, stopped at %.3f", "drei vier", was[0].End, now[1].Start)
	}
}
