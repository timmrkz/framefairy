package engine

import (
	"math"
	"strings"
	"testing"

	"framefairy/engine/timed"

	"github.com/spf13/afero"
)

const captionPlan = `{
  "source": "ep.mp4",
  "plan_id": "p1",
  "clips": [
    {"id": "01", "slug": "schulhof",
     "segments": [{"start": 59.9, "end": 66.0}]}
  ]
}`

// captionHeard says two sentences with a pause between, so the clip has a
// caption for each.
func captionHeard() []timed.Cue {
	return []timed.Cue{{Start: 60, End: 60.4, Text: "Da"}, {Start: 60.45, End: 61, Text: "stand"}, {Start: 61.05, End: 61.4, Text: "ein"},
		{Start: 61.45, End: 62.1, Text: "Typ"}, {Start: 62.15, End: 62.4, Text: "auf"}, {Start: 62.45, End: 63, Text: "Schulhof."},
		{Start: 64.2, End: 64.6, Text: "Und"}, {Start: 64.65, End: 65.1, Text: "dann"}, {Start: 65.15, End: 65.6, Text: "kam"}}
}

func captionPlanPath(t *testing.T) (afero.Fs, string) {
	t.Helper()
	return writePlanAt(t, captionPlan)
}

func cueWords(c CaptionView) string {
	var out []string
	for _, l := range c.Lines {
		for _, w := range l.Words {
			out = append(out, w.Text)
		}
	}
	return strings.Join(out, " ")
}

// Removing a caption removes every word in it, the way removing each of
// them would, and leaves every other caption as it was. Asked for by Tim:
// a caption block clicked on the clip timeline and taken out with delete.
func TestRemovingACaptionRemovesItsWordsAndNothingElse(t *testing.T) {
	fsys, path := captionPlanPath(t)
	tr := fromStored(captionHeard(), nil, 0, 0, nil)
	before, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Captions) < 2 {
		t.Fatalf("the test needs two captions, the clip has %d", len(before.Captions))
	}
	gone := before.Captions[0]
	if err := RemoveCaption(fsys, path, "01", gone.First, tr, nil); err != nil {
		t.Fatal(err)
	}
	after, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Captions) != len(before.Captions)-1 {
		t.Fatalf("%d captions before, %d after", len(before.Captions), len(after.Captions))
	}
	for i, c := range after.Captions {
		was := before.Captions[i+1]
		if cueWords(c) != cueWords(was) || math.Abs(c.Start-was.Start) > 1e-9 || math.Abs(c.End-was.End) > 1e-9 {
			t.Errorf("caption %d was %.2f-%.2f %q, is %.2f-%.2f %q", i+1, was.Start, was.End, cueWords(was), c.Start, c.End, cueWords(c))
		}
	}
	// Each word is removed as it would be on its own, so each comes back
	// on its own too: corrected again, it reads what it is given.
	first := gone.Lines[0].Words[0]
	if err := setWordText(fsys, path, "01", *first.Said, "Hier", tr); err != nil {
		t.Fatal(err)
	}
	again, _ := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
	if !strings.HasPrefix(cueWords(again.Captions[0]), "Hier") {
		t.Errorf("the word put back reads %q", cueWords(again.Captions[0]))
	}
}

// A caption that is not there is refused, and nothing is written.
func TestRemovingACaptionThatIsNotThereIsRefused(t *testing.T) {
	fsys, path := captionPlanPath(t)
	tr := fromStored(captionHeard(), nil, 0, 0, nil)
	if err := RemoveCaption(fsys, path, "01", 63.5, tr, nil); err == nil {
		t.Error("a caption beginning where no word is was removed")
	}
	if body, _ := afero.ReadFile(fsys, path); string(body) != captionPlan {
		t.Errorf("a refused removal wrote the plan:\n%s", body)
	}
}

// Removing any one caption leaves every other caption as it was, its
// words and when it appears and goes. The caption before used to stay up
// through the time of the one removed, so its block on the clip timeline
// grew across the place, which read as the two merging. Found by Tim.
func TestRemovingAnyCaptionLeavesTheOthersAsTheyWere(t *testing.T) {
	text := "Ich habe ihn dort geschlagen und dann habe ich so Judostyle den Arm hochgerissen und dieser Regenschirm ist zersprungen."
	var heard []timed.Cue
	at := 60.0
	for _, w := range strings.Fields(text) {
		heard = append(heard, timed.Cue{Start: at, End: at + 0.3, Text: w})
		at += 0.35
	}
	tr := fromStored(heard, nil, 0, 0, nil)
	firstFS, firstPath := captionPlanPath(t)
	before, err := ClipCaptionsView(planAt(t, firstFS, firstPath), "01", tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Captions) < 3 {
		t.Fatalf("the test needs three captions, the clip has %d", len(before.Captions))
	}
	for k := range before.Captions {
		fsys, path := captionPlanPath(t)
		if err := RemoveCaption(fsys, path, "01", before.Captions[k].First, tr, nil); err != nil {
			t.Fatal(err)
		}
		after, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
		if err != nil {
			t.Fatal(err)
		}
		var want []CaptionView
		want = append(want, before.Captions[:k]...)
		want = append(want, before.Captions[k+1:]...)
		if len(after.Captions) != len(want) {
			t.Fatalf("removing caption %d left %d captions, not %d", k, len(after.Captions), len(want))
		}
		for i, c := range after.Captions {
			was := want[i]
			if cueWords(c) != cueWords(was) || math.Abs(c.Start-was.Start) > 1e-9 || math.Abs(c.End-was.End) > 1e-9 {
				t.Errorf("removing caption %d: %.2f-%.2f %q became %.2f-%.2f %q", k, was.Start, was.End, cueWords(was), c.Start, c.End, cueWords(c))
			}
		}
	}
}

// A caption removed takes with it the words its edges hid, dragged in
// over them, and leaves the caption after it as it was. They came back as
// a caption of their own, and the caption before stayed up until it
// appeared. Found by the Go test of random caption edits.
func TestARemovedCaptionTakesTheWordsItsEdgesHid(t *testing.T) {
	for _, c := range []struct {
		edge string
		word float64
		to   float64
	}{
		// The end of "Da stand ein Typ auf Schulhof." in over "Schulhof.".
		{"end", 62.45, 62.3},
		// Its start in over "Da" and "stand".
		{"start", 60, 61.02},
	} {
		t.Run(c.edge, func(t *testing.T) {
			fsys, path := captionPlanPath(t)
			tr := fromStored(captionHeard(), nil, 0, 0, nil)
			was, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(was.Captions) != 2 || cueWords(was.Captions[1]) != "Und dann kam" {
				t.Fatalf("the test needs two captions, the second Und dann kam: %+v", was.Captions)
			}
			if _, err := SetCaptionTime(fsys, path, "01", c.word, c.edge, c.to, false, tr, nil); err != nil {
				t.Fatal(err)
			}
			hid, _ := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
			if cueWords(hid.Captions[0]) == cueWords(was.Captions[0]) {
				t.Fatalf("the %s dragged in hid no word: %q", c.edge, cueWords(hid.Captions[0]))
			}
			if err := RemoveCaption(fsys, path, "01", hid.Captions[0].First, tr, nil); err != nil {
				t.Fatal(err)
			}
			after, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(after.Captions) != 1 {
				t.Fatalf("after the caption was removed, %d captions are left: %+v", len(after.Captions), after.Captions)
			}
			if got, want := after.Captions[0], was.Captions[1]; cueWords(got) != "Und dann kam" ||
				math.Abs(got.Start-want.Start) > 1e-9 || math.Abs(got.End-want.End) > 1e-9 {
				t.Errorf("the caption after is %.2f-%.2f %q, was %.2f-%.2f %q", got.Start, got.End, cueWords(got), want.Start, want.End, cueWords(want))
			}
		})
	}
}

// A caption removed whose start hides the first of a word typed in as
// two is gone too. The hidden half stays in the clip, but a caption
// whose words in its time were removed is a hole, see Captions. It came
// back as a caption of its own. Found by the Go test of random caption
// edits, issue #820.
func TestARemovedCaptionTakesTheHiddenHalfOfAWordTypedAsTwo(t *testing.T) {
	t.Parallel()
	fsys, path := captionPlanPath(t)
	tr := fromStored(captionHeard(), nil, 0, 0, nil)
	if _, err := TypeWord(fsys, path, "01", boxKey(t, boxWords(t, fsys, path, tr), "Da", 0), "Na ja", tr); err != nil {
		t.Fatal(err)
	}
	// "Na" is said from 60 to 60.2 and "ja" from 60.2 to 60.4, so a start
	// at 60.15 hides the first and shows the second.
	if _, err := SetCaptionTime(fsys, path, "01", 60, "start", 60.15, false, tr, nil); err != nil {
		t.Fatal(err)
	}
	hid, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := cueWords(hid.Captions[0]); !strings.HasPrefix(got, "ja stand") {
		t.Fatalf("the start dragged in over Na shows %q", got)
	}
	if err := RemoveCaption(fsys, path, "01", hid.Captions[0].First, tr, nil); err != nil {
		t.Fatal(err)
	}
	after, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range after.Captions {
		got = append(got, cueWords(c))
	}
	if strings.Join(got, " | ") != "Und dann kam" {
		t.Errorf("after the caption was removed the captions read %q, not Und dann kam alone", got)
	}
}

// A word a cut leaves out of a caption is no word of the clip's, so
// removing the caption leaves it as it was: the cut put back plays it
// again. Removing the words its edges hide took it too, found by the
// review of the pull request that began to.
func TestARemovedCaptionLeavesTheWordACutHid(t *testing.T) {
	// "auf", 62.15 to 62.4, is cut out of the first sentence.
	fsys, path := writePlanAt(t, strings.Replace(captionPlan,
		`{"start": 59.9, "end": 66.0}`, `{"start": 59.9, "end": 62.12}, {"start": 62.42, "end": 66.0}`, 1))
	tr := fromStored(captionHeard(), nil, 0, 0, nil)
	was, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(was.Captions) == 0 || cueWords(was.Captions[0]) != "Da stand ein Typ Schulhof." {
		t.Fatalf("the test needs the first caption to run over the cut: %+v", was.Captions)
	}
	if err := RemoveCaption(fsys, path, "01", was.Captions[0].First, tr, nil); err != nil {
		t.Fatal(err)
	}
	reshape(t, fsys, path, Gesture{Kind: "join", From: 62.2})
	after, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range after.Captions {
		got = append(got, cueWords(c))
	}
	if strings.Join(got, " | ") != "auf | Und dann kam" {
		t.Errorf("with the cut put back the captions read %q, not auf and then Und dann kam", got)
	}
}

// A caption whose words in its time are all cleared is gone, the way one
// whose every word is removed is, and leaves the captions beside it as
// they were. A word its start had hidden came back in a sliver at the
// edge instead, and the caption before stayed up until it. Found by the
// Go test of random caption edits, issue #820.
func TestACaptionWhoseShownWordsAreClearedIsGone(t *testing.T) {
	t.Parallel()
	fsys, path := captionPlanPath(t)
	tr := fromStored(captionHeard(), nil, 0, 0, nil)
	was, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The start of "Und dann kam" in over "Und" and "dann", whose middle
	// is 64.875, so it shows "kam" alone.
	if _, err := SetCaptionTime(fsys, path, "01", 64.2, "start", 64.95, false, tr, nil); err != nil {
		t.Fatal(err)
	}
	hid, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(hid.Captions) != 2 || cueWords(hid.Captions[1]) != "kam" {
		t.Fatalf("the start dragged in over Und dann shows %+v", hid.Captions)
	}
	if _, err := TypeWord(fsys, path, "01", boxKey(t, boxWords(t, fsys, path, tr), "kam", 0), "", tr); err != nil {
		t.Fatal(err)
	}
	after, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Captions) != 1 {
		t.Fatalf("with kam cleared, %d captions are left: %+v", len(after.Captions), after.Captions)
	}
	if got, want := after.Captions[0], was.Captions[0]; cueWords(got) != cueWords(want) ||
		math.Abs(got.Start-want.Start) > 1e-9 || math.Abs(got.End-want.End) > 1e-9 {
		t.Errorf("the caption before is %.2f-%.2f %q, was %.2f-%.2f %q", got.Start, got.End, cueWords(got), want.Start, want.End, cueWords(want))
	}
}
