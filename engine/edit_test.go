package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/afero"

	"framefairy/engine/num"
	"framefairy/engine/timed"
)

// Every edit the app makes goes through editPlan, and the app has no save
// button, so a failed edit must leave the file exactly as it was and a
// successful one must leave a plan that still renders.

const editablePlan = `{
  "source": "ep.mp4",
  "plan_id": "p1",
  "custom": {"kept": "yes"},
  "clips": [
    {"id": "01", "slug": "eins", "note": "mine",
     "segments": [{"start": 10.0, "end": 11.1, "crop_x": 120},
                  {"start": 11.9, "end": 13.1, "crop_x": 120}],
     "words": [[10.0, 10.5, "eins"], [10.6, 11.0, "zwei"], [12.0, 12.4, "drei"]]},
    {"id": "02", "slug": "zwei",
     "segments": [{"start": 20.0, "end": 22.0}],
     "words": [[20.1, 20.6, "vier"]]}
  ]
}`

// editableTranscript is the episode behind editablePlan, made the way a
// transcript is read, so a word of it can be corrected.
func editableTranscript() *Transcript {
	return fromStored([]timed.Cue{
		{Start: 10, End: 10.5, Text: "eins"}, {Start: 10.6, End: 11, Text: "zwei"}, {Start: 12, End: 12.4, Text: "drei"}, {Start: 13, End: 13.5, Text: "vier"},
		{Start: 20.1, End: 20.6, Text: "fünf"}, {Start: 21, End: 21.5, Text: "sechs"},
	}, nil, 0, 0, nil)
}

// editablePlanPath is editablePlan in a plan file in memory, and the
// memory it is in.
func editablePlanPath(t testing.TB) (afero.Fs, string) {
	t.Helper()
	fsys := afero.NewMemMapFs()
	path := filepath.Join("/", "ep.framefairy", "logs", "clips.json")
	if err := afero.WriteFile(fsys, path, []byte(editablePlan), 0o644); err != nil {
		t.Fatal(err)
	}
	return fsys, path
}

func TestAFailedEditLeavesThePlanAlone(t *testing.T) {
	fsys, path := editablePlanPath(t)
	tr := editableTranscript()

	failures := []struct {
		name string
		run  func() error
	}{
		{"a clip that is not there", func() error { return SetRejected(fsys, nil, path, "99", true) }},
		{"a reason nobody knows", func() error { return SetRejected(fsys, nil, path, "01", true, "langweilig") }},
		{"a clip under a second", func() error { return TrimClip(fsys, path, "01", 12, 12.2, tr, 0.1, ToWords) }},
		{"a crop to the left of the frame", func() error { return SetCrop(fsys, path, "01", 10.5, -4, SourceInfo{}) }},
	}
	for _, c := range failures {
		t.Run(c.name, func(t *testing.T) {
			before, _ := afero.ReadFile(fsys, path)
			if err := c.run(); err == nil {
				t.Fatalf("the edit was accepted")
			}
			after, err := afero.ReadFile(fsys, path)
			if err != nil || string(after) != string(before) {
				t.Errorf("the plan changed:\n%s", after)
			}
		})
	}
	// A half-written plan is never left behind either.
	entries, _ := afero.ReadDir(fsys, filepath.Dir(path))
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".clips-") {
			t.Errorf("a temporary plan was left behind: %s", entry.Name())
		}
	}
}

func TestEveryEditRaisesTheRevision(t *testing.T) {
	fsys, path := editablePlanPath(t)
	tr := editableTranscript()
	revision := func() int {
		plan, _, err := LoadClips(fsys, path)
		if err != nil {
			t.Fatal(err)
		}
		n, _ := num.AsInt(plan.Raw["revision"])
		return n
	}
	if revision() != 0 {
		t.Fatalf("a fresh plan starts at %d", revision())
	}
	steps := []func() error{
		func() error { return SetRejected(fsys, nil, path, "02", true) },
		func() error { return TrimClip(fsys, path, "01", 10, 12.4, tr, 0.1, ToWords) },
		func() error { return SetCrop(fsys, path, "01", 10.5, 200, SourceInfo{}) },
		func() error { return SetCrop(fsys, path, "01", 10.5, 120, SourceInfo{}) },
	}
	for i, step := range steps {
		if err := step(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		if revision() != i+1 {
			t.Errorf("after step %d the revision is %d", i, revision())
		}
	}
	// The fields the loader knows nothing about are still there at the end.
	body, _ := afero.ReadFile(fsys, path)
	for _, want := range []string{`"custom"`, `"note": "mine"`, `"source": "ep.mp4"`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("%s was lost:\n%s", want, body)
		}
	}
}

// What a gesture shows while the hand moves is what it saves when the hand
// lets go: the pieces, and the captions the clip has with them. If the two
// differ, the clip timeline jumps as the hand lets go, which is the thing
// the gesture is there to stop. And showing one writes nothing.
func TestAShapeIsWhatTheGestureSaves(t *testing.T) {
	tr := editableTranscript()
	for _, c := range []struct {
		name string
		g    Gesture
	}{
		{"the start to words", Gesture{Kind: "trim", Edge: "start", From: 9.7, ToWords: true, Frames: at25}},
		{"the end to words", Gesture{Kind: "trim", Edge: "end", From: 13.6, ToWords: true, Frames: at25}},
		{"the start to frames", Gesture{Kind: "trim", Edge: "start", From: 10.23, Frames: at25}},
		{"the end to frames", Gesture{Kind: "trim", Edge: "end", From: 12.87, Frames: at25}},
		{"a cut to frames", Gesture{Kind: "cut", From: 10.51, To: 10.58, Frames: at25}},
		{"a cut to words", Gesture{Kind: "cut", From: 10.7, To: 10.8, ToWords: true, Frames: at25}},
		{"a cut moved", Gesture{Kind: "move", Index: 0, From: 11.0, To: 11.95, Frames: at25}},
		{"a cut put back", Gesture{Kind: "join", From: 11.5}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fsys, path := editablePlanPath(t)
			before, _ := afero.ReadFile(fsys, path)
			shown, err := ShapeClipView(planAt(t, fsys, path), "01", c.g, tr, 0.1, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if after, _ := afero.ReadFile(fsys, path); string(after) != string(before) {
				t.Fatal("showing a gesture changed the plan")
			}
			if err := Reshape(fsys, nil, path, "01", c.g, tr, 0.1, nil); err != nil {
				t.Fatal(err)
			}
			_, clips, err := LoadClips(fsys, path)
			if err != nil {
				t.Fatal(err)
			}
			saved := pieceViews(clips[0].Segments)
			if fmt.Sprint(shown.Pieces) != fmt.Sprint(saved) {
				t.Errorf("shown %v, saved %v", shown.Pieces, saved)
			}
			landed, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
			if err != nil {
				t.Fatal(err)
			}
			// As JSON, which is what the interface gets, and which reads what
			// a pointer points at rather than where it is.
			a, _ := json.Marshal(shown.Captions.Captions)
			b, _ := json.Marshal(landed.Captions)
			if string(a) != string(b) {
				t.Errorf("captions shown %+v\nsaved %+v", shown.Captions.Captions, landed.Captions)
			}
		})
	}
	// A gesture that is not one is refused, and nothing is written.
	fsys, path := editablePlanPath(t)
	before, _ := afero.ReadFile(fsys, path)
	for _, g := range []Gesture{
		{Kind: "trim", Edge: "start", From: math.NaN()},
		{Kind: "trim", Edge: "middle", From: 10},
		{Kind: "fold", From: 10},
		{Kind: "move", Index: 5, From: 10, To: 11},
		{Kind: "join", From: 20},
	} {
		if _, err := ShapeClip(planAt(t, fsys, path), "01", g, tr, 0.1, nil); err == nil {
			t.Errorf("%+v was shown", g)
		}
		if err := Reshape(fsys, nil, path, "01", g, tr, 0.1, nil); err == nil {
			t.Errorf("%+v was saved", g)
		}
	}
	if after, _ := afero.ReadFile(fsys, path); string(after) != string(before) {
		t.Error("a refused gesture changed the plan")
	}
}

// A word an edge cuts into is captioned exactly while it is said: while the
// clip holds some of its sound. It used to need the whole word inside the
// clip, so a word the clip said had no caption until the edge passed its
// start.
func TestAWordAnEdgeCutsIntoIsCaptionedWhileItIsSaid(t *testing.T) {
	tr := editableTranscript()
	for _, c := range []struct {
		name  string
		start float64
		said  bool
	}{
		// "eins" runs 10 to 10.5.
		{"edge inside the word", 10.24, true},
		{"edge at its last sound", 10.45, true},
		{"edge past it", 10.49, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			fsys, path := editablePlanPath(t)
			if err := TrimClip(fsys, path, "01", c.start, 13.1, tr, 0.1, ToFrames); err != nil {
				t.Fatal(err)
			}
			view, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(fmt.Sprint(view.Captions), "eins"); got != c.said {
				t.Errorf("eins is captioned: %v, said: %v\n%+v", got, c.said, view.Captions)
			}
			// The caption shows from the clip's first frame, and the word in
			// it keeps its own time, before that frame, so the parts of a
			// hyphenated word stay where they are said wherever the edge is.
			if c.said {
				first := view.Captions[0]
				if first.Start != 0 {
					t.Errorf("the caption appears at %v, not at the clip's first frame", first.Start)
				}
				if got := first.Lines[0].Words[0].Start; math.Abs(got-(10-c.start)) > 0.002 {
					t.Errorf("eins starts at %v on the clip's clock, want %v", got, 10-c.start)
				}
			}
		})
	}
}

func TestClipCaptionsComeBackOnTheClipClock(t *testing.T) {
	fsys, path := editablePlanPath(t)
	tr := editableTranscript()
	view, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The cut between the two pieces lies in the second of quiet between
	// zwei and drei, and a cut takes out what is in it and nothing else: the
	// pause still parts the two captions the episode has there. They were
	// one, because the pause was measured on the clip's clock, where the
	// cut had made it short.
	if len(view.Captions) != 2 {
		t.Fatalf("captions %+v", view.Captions)
	}
	caption := view.Captions[0]
	if caption.Start != 0 || caption.End <= caption.Start {
		t.Errorf("caption runs %v to %v", caption.Start, caption.End)
	}
	// It is held after zwei until the cut begins, 1.1 into the clip, where
	// the episode would still have held it.
	if math.Abs(caption.End-1.1) > 0.002 {
		t.Errorf("the first caption goes at %v, want where the cut begins, 1.1", caption.End)
	}
	if got := fmt.Sprint(captionWords(caption)); got != "[eins zwei]" {
		t.Errorf("first caption %v", got)
	}
	second := view.Captions[1]
	// The clip says four words: the second piece ends a tenth into vier,
	// and a word is said while the clip holds some of its sound.
	if got := fmt.Sprint(captionWords(second)); got != "[drei vier]" {
		t.Errorf("second caption %v", got)
	}
	// The cut between the two pieces is gone from the clock, so the third
	// word sits a good deal earlier than in the episode.
	if drei := second.Lines[0].Words[0]; drei.Start > 2 || drei.Start <= caption.Lines[0].Words[0].Start {
		t.Errorf("drei starts at %v, so the cut is still in", drei.Start)
	}

	// The look comes as shares of the frame height and as web colours.
	s := view.Style
	if s.Size <= 0 || s.Size > 1 || s.MarginV <= 0 || s.MarginV > 1 {
		t.Errorf("style %+v", s)
	}
	if s.HighlightColour != "rgba(148, 33, 146, 1)" || s.Primary != "rgba(255, 255, 255, 1)" {
		t.Errorf("colours %+v", s)
	}

	if _, err := ClipCaptionsView(planAt(t, fsys, path), "99", tr, nil); err == nil {
		t.Error("a clip that is not in the plan was accepted")
	}
}

// The face and the size of the captions belong to a whole clip set, and
// they are changed where the work happens, in the workspace.
func TestSetCaptionStyleTakesOnlyValuesTheRenderWouldKeep(t *testing.T) {
	fsys, path := editablePlanPath(t)
	if err := SetCaptionStyle(fsys, path, map[string]any{"font": "Anton", "size": 72.0}, nil); err != nil {
		t.Fatal(err)
	}
	plan, _, err := LoadClips(fsys, path)
	if err != nil {
		t.Fatal(err)
	}
	if s := new(Fonts).Style(plan.CaptionStyle()); s.Font != "Anton" || s.Size != 72 {
		t.Errorf("the style came back as %+v", s)
	}
	// The switches of the captions column, text and box, are on or off.
	if err := SetCaptionStyle(fsys, path, map[string]any{"text": false, "box": false}, nil); err != nil {
		t.Fatal(err)
	}
	if plan, _, err := LoadClips(fsys, path); err != nil {
		t.Fatal(err)
	} else if s := new(Fonts).Style(plan.CaptionStyle()); s.Text || s.Box {
		t.Errorf("switched off, the style came back as %+v", s)
	}
	if err := SetCaptionStyle(fsys, path, map[string]any{"text": true, "box": true}, nil); err != nil {
		t.Fatal(err)
	}

	for _, bad := range []map[string]any{
		{"size": 4.0},
		{"size": 900.0},
		{"size": "gross"},
		{"font": "Fett,Bold"},
		{"font": "a\nStyle: b"},
		{"font": ""},
		{"unknown": 1.0},
		{"size": nil},
		{"primary": "#FFFFFF"},
		{"primary": "&H00FFFFFF\nStyle: b"},
		{"back_colour": "&H80000"},
		{"back_colour": 5.0},
		{"highlight_colour": "red"},
		{"highlight_colour": "#942192\nStyle: b"},
		{"highlight_colour": "&H922194&"},
		{"text": 0.0},
		{"box": "off"},
	} {
		if err := SetCaptionStyle(fsys, path, bad, nil); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}

	// Nothing of the refused edits reached the file, and what was set stays.
	plan, _, err = LoadClips(fsys, path)
	if err != nil {
		t.Fatal(err)
	}
	if s := new(Fonts).Style(plan.CaptionStyle()); s.Font != "Anton" || s.Size != 72 {
		t.Errorf("the style came back as %+v", s)
	}
	// And the clips are still there, with the fields nobody knows.
	body, _ := afero.ReadFile(fsys, path)
	for _, want := range []string{`"custom"`, `"note": "mine"`, `"caption_style"`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("%s is missing:\n%s", want, body)
		}
	}
}

// The caption line of a clip is moved by hand in the app, in steps, and put
// back with one click. What the render draws has to follow.
func TestTheCaptionLineMovesInStepsAndComesBack(t *testing.T) {
	fsys, editedPlan := editablePlanPath(t)
	captionY := func() *float64 {
		t.Helper()
		_, clips, err := LoadClips(fsys, editedPlan)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range clips {
			if c.ID == "01" {
				return c.CaptionY
			}
		}
		t.Fatal("clip 01 is gone")
		return nil
	}

	if got := captionY(); got != nil {
		t.Fatalf("a fresh clip sits at %v", *got)
	}
	// Anywhere between two steps lands on the nearer one.
	if err := SetCaptionY(fsys, editedPlan, "01", 437); err != nil {
		t.Fatal(err)
	}
	if got := captionY(); got == nil || *got != 440 {
		t.Errorf("437 became %v", got)
	}
	// And nothing leaves the frame. The last one stands for the checks that
	// follow, so these run in the order they are written.
	for _, c := range []struct{ value, want float64 }{
		{9000, CaptionYMax},
		{-400, CaptionYMin},
	} {
		if err := SetCaptionY(fsys, editedPlan, "01", c.value); err != nil {
			t.Fatal(err)
		}
		if got := captionY(); got == nil || *got != c.want {
			t.Errorf("%v became %v, want %v", c.value, got, c.want)
		}
	}

	// The look the render uses for that clip carries the new line, and the
	// plan's own look is left alone for every other clip.
	_, clips, err := LoadClips(fsys, editedPlan)
	if err != nil {
		t.Fatal(err)
	}
	plan := map[string]any{"margin_v": 300.0}
	for _, c := range clips {
		style := clipStyle(plan, c)
		want := 300.0
		if c.CaptionY != nil {
			want = *c.CaptionY
		}
		if style["margin_v"] != want {
			t.Errorf("clip %s renders at %v, want %v", c.ID, style["margin_v"], want)
		}
	}
	if plan["margin_v"] != 300.0 {
		t.Errorf("the plan's own look was changed to %v", plan["margin_v"])
	}

	// What the app draws sits in the same place.
	view, err := ClipCaptionsView(planAt(t, fsys, editedPlan), "01", editableTranscript(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if view.Style.MarginV*1920 != CaptionYMin {
		t.Errorf("the app draws at %v", view.Style.MarginV*1920)
	}

	if err := ResetCaptionY(fsys, editedPlan, "01"); err != nil {
		t.Fatal(err)
	}
	if got := captionY(); got != nil {
		t.Errorf("after putting it back the clip sits at %v", *got)
	}

	if err := SetCaptionY(fsys, editedPlan, "99", 300); err == nil {
		t.Error("a clip that is not in the plan was moved")
	}
	if err := SetCaptionY(fsys, editedPlan, "01", math.Inf(1)); err == nil {
		t.Error("a caption line at infinity was accepted")
	}
}

// planEditsRead is the most edits one run of FuzzPlanEdits makes. The
// seeds added below are five edits at most.
const planEditsRead = 32

// FuzzPlanEdits runs whatever sequence of edits the fuzzer comes up with,
// the way a person clicking around the workspace would. Whatever happens,
// the plan stays a plan that renders. It is in memory: what is under test
// is the edits, and the disk only made each run wait for its flushes.
func FuzzPlanEdits(f *testing.F) {
	f.Add([]byte{0, 100, 130, 1, 60, 110, 2, 115, 0, 3, 105, 0})
	f.Add([]byte{1, 120, 124, 1, 120, 124})
	f.Add([]byte{4, 0, 0, 4, 1, 0, 2, 118, 1})
	// Cut a clip in two, move the cut, then put it back.
	f.Add([]byte{6, 112, 119, 8, 111, 120, 7, 115, 0})
	// Cut the same clip over and over, which is how a clip runs out of
	// pieces and out of length.
	f.Add([]byte{6, 100, 105, 6, 106, 110, 6, 112, 118, 6, 120, 130})
	// Thumbnails added, moved and removed while the clip is cut and
	// trimmed under them.
	f.Add([]byte{9, 104, 0, 9, 104, 120, 6, 110, 125, 9, 120, 0, 0, 100, 112})
	// Trim clip 02 past where its cameras switched and put the end back,
	// then cut across there and put the cut back.
	f.Add([]byte{0, 201, 205, 0, 201, 220, 6, 205, 215, 7, 211, 0})
	// Rotate the first part of clip 01, then place its crop on the part
	// after the cut, which left the turned part its old crop as filmed,
	// found by the review of #398.
	f.Add([]byte{4, 104, 3, 2, 124, 100})
	// Rotate the first part of clip 01 and place its crop, then rotate
	// the part after the cut the same way, which left that part in the
	// middle of the picture, so the clip had two crops turned 90, #402.
	f.Add([]byte{4, 104, 3, 2, 104, 4, 4, 124, 3})
	f.Fuzz(func(t *testing.T, script []byte) {
		fsys, path := editablePlanPath(t)
		// Clip 02 is two pieces that meet at 21, the way a search parted a
		// clip at a camera switch before #396, with the clip's one crop.
		// engine/shots_test.go holds how a plan with a crop for each camera
		// is made one.
		if err := afero.WriteFile(fsys, path, []byte(strings.Replace(editablePlan,
			`"segments": [{"start": 20.0, "end": 22.0}]`,
			`"segments": [{"start": 20.0, "end": 21.0, "crop_x": 100}, {"start": 21.0, "end": 22.0, "crop_x": 100}]`,
			1)), 0o644); err != nil {
			t.Fatal(err)
		}
		tr := editableTranscript()
		// Times are read as tenths of a second from 0 to 25.5, which covers
		// the whole plan and a good part either side of it.
		at := func(b byte) float64 { return float64(b) / 10 }
		lastRevision := 0
		// Only the first planEditsRead edits are made. Every edit is a plan
		// written whole, so a run costs as much as its script is long, and
		// the fuzzer grows scripts without end. When the plan was flushed to
		// the disk, a script of hundreds of edits took most of a second, and
		// shrinking one that reached new code took a minute, so the fuzzing
		// seemed to hang, see make fuzz.
		if len(script) > 3*planEditsRead {
			script = script[:3*planEditsRead]
		}
		_, was, err := LoadClips(fsys, path)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i+2 < len(script); i += 3 {
			clip := "01"
			if script[i+1]%2 == 1 {
				clip = "02"
			}
			var moved error
			switch script[i] % 10 {
			case 9:
				// Add at one moment, or move or remove the thumbnail at
				// another, with nought standing for none.
				from, to := at(script[i+1]), at(script[i+2])
				if script[i+2] == 0 {
					from, to = -1, from
				} else if script[i+1]%3 == 0 {
					to = -1
				}
				_ = SetThumbnail(fsys, path, clip, from, to, SourceInfo{})
			case 6:
				// A cut takes a part out of the middle, so this is the
				// one edit that makes pieces rather than only moving them.
				_ = CutClip(fsys, path, clip, at(script[i+1]), at(script[i+2]), tr, 0.1, ToWords)
			case 7:
				_ = JoinCut(fsys, path, clip, at(script[i+1]), tr)
			case 8:
				// The cut is read from the byte that picks the edit, so
				// any cut of either clip can be moved to any time, and
				// clip 02 is asked to move its camera switch, cut 0, too.
				// With the cut read from the bit that picks the clip, it
				// only ever moved cuts 1 and 3, #271.
				moved = MoveCut(fsys, path, clip, int(script[i]/10)%4,
					at(script[i+1]), at(script[i+2]), tr, 0.1, ToWords)
			case 0:
				_ = TrimClip(fsys, path, clip, at(script[i+1]), at(script[i+2]), tr, 0.1, Snap(script[i+2]%2 == 0))
			case 1:
				_ = SetCaptionStyle(fsys, path, map[string]any{"size": float64(24 + int(script[i+2])%176)}, nil)
			case 2:
				_ = SetCrop(fsys, path, clip, at(script[i+1]), int(script[i+2])*4, SourceInfo{})
			case 3:
				_ = SetCropMark(fsys, path, clip, -1, at(script[i+1]), int(script[i+2])*4, script[i+2]%2 == 0, at25)
			case 4:
				if script[i+2]%4 == 3 {
					_ = RotatePart(fsys, path, clip, at(script[i+1]), at25)
				} else {
					_ = SetRejected(fsys, nil, path, clip, script[i+2]%2 == 0)
				}
			case 5:
				if script[i+2]%4 == 0 {
					_ = ResetCaptionY(fsys, path, clip)
				} else {
					_ = SetCaptionY(fsys, path, clip, float64(script[i+2])*8)
				}
			}

			plan, clips, err := LoadClips(fsys, path)
			if err != nil {
				t.Fatalf("step %d left a plan that does not load: %v", i/3, err)
			}
			// One crop, read from the file, since LoadClips plays any
			// clip with one and a check through it could not fail.
			if err := cropsAlike(fsys, path); err != nil {
				t.Fatalf("step %d: %v", i/3, err)
			}
			if plan.Raw["custom"] == nil || plan.Raw["plan_id"] != "p1" {
				t.Fatalf("step %d lost a field the loader does not know", i/3)
			}
			revision, _ := num.AsInt(plan.Raw["revision"])
			if revision < lastRevision {
				t.Fatalf("the revision went backwards, %d after %d", revision, lastRevision)
			}
			lastRevision = revision
			if len(clips) == 0 {
				t.Fatalf("step %d emptied the plan", i/3)
			}
			// A move moves the edges of a cut and makes no new one, so
			// two pieces that meet still meet.
			if script[i]%10 == 8 && moved == nil {
				before, after := clipNamed(was, clip), clipNamed(clips, clip)
				if len(ClipCuts(after)) != len(ClipCuts(before)) {
					t.Fatalf("step %d moved a cut that was not there: %+v, then %+v",
						i/3, before.Segments, after.Segments)
				}
			}
			was = clips
			for _, c := range clips {
				if len(c.Thumbnails) > MaxThumbnails {
					t.Fatalf("clip %s asks for %d pictures", c.ID, len(c.Thumbnails))
				}
				for k, th := range c.Thumbnails {
					if !insidePieces(c.Segments, th) || (k > 0 && th <= c.Thumbnails[k-1]) {
						t.Fatalf("clip %s: thumbnail %v is outside the clip or out of order", c.ID, th)
					}
				}
				var previous float64
				for k, seg := range c.Segments {
					if seg.Start < previous {
						t.Fatalf("clip %s: piece %d starts at %v, before %v ends",
							c.ID, k, seg.Start, previous)
					}
					previous = seg.End
				}
				if c.Duration() <= 0 {
					t.Fatalf("clip %s is %v long", c.ID, c.Duration())
				}
				if y := c.CaptionY; y != nil && (*y < CaptionYMin || *y > CaptionYMax) {
					t.Fatalf("clip %s draws its captions at %v", c.ID, *y)
				}
			}
		}
		entries, _ := afero.ReadDir(fsys, filepath.Dir(path))
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".clips-") {
				t.Fatalf("a temporary plan was left behind: %s", entry.Name())
			}
		}
	})
}

// cropsAlike fails unless every clip of a plan file has one crop: the crop
// as filmed and the automatic one behind it alike on every piece, turned
// or not, the crop on the picture turned alike on the pieces turned one
// way, and none on a piece standing as filmed.
func cropsAlike(fsys afero.Fs, path string) error {
	data, err := afero.ReadFile(fsys, path)
	if err != nil {
		return err
	}
	var plan struct {
		Clips []struct {
			ID        string           `json:"id"`
			Rotations any              `json:"rotations"`
			Segments  []map[string]any `json:"segments"`
		} `json:"clips"`
	}
	if err := json.Unmarshal(data, &plan); err != nil {
		return err
	}
	show := func(seg map[string]any, key string) string {
		v, ok := seg[key]
		if !ok {
			return "none"
		}
		return fmt.Sprint(v)
	}
	for _, c := range plan.Clips {
		spans, err := readRotations(c.Rotations)
		if err != nil {
			return err
		}
		turned := map[int]string{}
		for _, seg := range c.Segments {
			first := c.Segments[0]
			for _, key := range []string{keyCropX, keyCropXAuto} {
				if show(seg, key) != show(first, key) {
					return fmt.Errorf("clip %s has two crops as filmed: %v", c.ID, c.Segments)
				}
			}
			turn := RotationAt(spans, number(seg[keyStart]))
			if turn == 0 {
				if _, ok := seg[keyCropXTurned]; ok {
					return fmt.Errorf("clip %s has a crop turned on a piece standing as filmed: %v",
						c.ID, c.Segments)
				}
				continue
			}
			if was, ok := turned[turn]; ok && was != show(seg, keyCropXTurned) {
				return fmt.Errorf("clip %s has two crops turned %d: %v", c.ID, turn, c.Segments)
			}
			turned[turn] = show(seg, keyCropXTurned)
		}
	}
	return nil
}

// clipNamed is the clip of clips with the id, or none.
func clipNamed(clips []Clip, id string) Clip {
	for _, c := range clips {
		if c.ID == id {
			return c
		}
	}
	return Clip{}
}

// The app makes one edit per click, and a click can land while the last one
// is still being written. Every edit has to survive that, because there is
// no save button to put a lost one back.
func TestEditsAtTheSameTimeDoNotLoseEachOther(t *testing.T) {
	fsys, path := editablePlanPath(t)
	const rounds = 12
	var wg sync.WaitGroup
	errs := make(chan error, rounds*2)
	for i := 0; i < rounds; i++ {
		for _, id := range []string{"01", "02"} {
			wg.Add(1)
			go func(id string, y float64) {
				defer wg.Done()
				if err := SetCaptionY(fsys, path, id, y); err != nil {
					errs <- err
				}
			}(id, 200+float64(i))
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("an edit failed: %s", err)
	}
	data, err := afero.ReadFile(fsys, path)
	if err != nil {
		t.Fatal(err)
	}
	var top struct {
		Revision int `json:"revision"`
		Clips    []struct {
			ID       string   `json:"id"`
			CaptionY *float64 `json:"caption_y"`
		} `json:"clips"`
	}
	if err := json.Unmarshal(data, &top); err != nil {
		t.Fatalf("the plan is no longer readable: %s", err)
	}
	if top.Revision != rounds*2 {
		t.Errorf("%d edits of %d landed", top.Revision, rounds*2)
	}
	for _, c := range top.Clips {
		if c.CaptionY == nil {
			t.Errorf("clip %s lost its caption line", c.ID)
		}
	}
}

// The text and the box of the captions take a colour each, the box with how
// much of the picture shows through it, and the video preview is told the
// same colours the render will use.
func TestCaptionColoursReachTheRenderAndThePreview(t *testing.T) {
	text, ok := AssColour("#ffcc00", 1)
	if !ok || text != "&H0000CCFF" {
		t.Fatalf("text %q %v", text, ok)
	}
	if half, _ := AssColour("#ffcc00", 0.5); half != "&H8000CCFF" {
		t.Errorf("half clear text %q", half)
	}
	box, ok := AssColour("#102030", 0.25)
	if !ok || box != "&HBF302010" {
		t.Fatalf("box %q %v", box, ok)
	}
	for _, bad := range []string{"", "ffcc00", "#fc0", "#gggggg", "#ffcc00\n"} {
		if _, ok := AssColour(bad, 1); ok {
			t.Errorf("%q was taken for a colour", bad)
		}
	}
	if _, ok := AssColour("#ffcc00", math.NaN()); ok {
		t.Error("an opacity that is not a number was taken")
	}

	fsys, path := editablePlanPath(t)
	tr := editableTranscript()
	if err := SetCaptionStyle(fsys, path, map[string]any{"primary": text, "back_colour": box}, nil); err != nil {
		t.Fatal(err)
	}
	plan, _, err := LoadClips(fsys, path)
	if err != nil {
		t.Fatal(err)
	}
	if s := new(Fonts).Style(plan.CaptionStyle()); s.Primary != text || s.BackColour != box {
		t.Errorf("the render would draw %s on %s", s.Primary, s.BackColour)
	}
	if err := SetCaptionStyle(fsys, path, map[string]any{"highlight_colour": "#00aa00"}, nil); err != nil {
		t.Fatal(err)
	}
	if view, _ := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil); view.Style.HighlightColour != "rgba(0, 170, 0, 1)" {
		t.Errorf("the pill is %s", view.Style.HighlightColour)
	}
	// A highlight with an opacity is kept whole, and the pill is as clear
	// in the short as in the video preview.
	if err := SetCaptionStyle(fsys, path, map[string]any{"highlight_colour": "&H6600AA00"}, nil); err != nil {
		t.Fatal(err)
	}
	if view, _ := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil); view.Style.HighlightColour != "rgba(0, 170, 0, 0.6)" {
		t.Errorf("the pill is %s", view.Style.HighlightColour)
	}
	if plan, _, err := LoadClips(fsys, path); err != nil {
		t.Fatal(err)
	} else if s := new(Fonts).Style(plan.CaptionStyle()); s.HighlightColour != "&H00AA00&" || s.HighlightAlpha != "66" {
		t.Errorf("the render would draw the pill %s at %s", s.HighlightColour, s.HighlightAlpha)
	}
	view, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	if view.Style.Primary != "rgba(255, 204, 0, 1)" || view.Style.Box != "rgba(16, 32, 48, 0.251)" {
		t.Errorf("the preview draws %s on %s", view.Style.Primary, view.Style.Box)
	}
}

// A word is shown and hidden by its alpha. A shown word takes the alpha of
// the text colour, so text given an opacity keeps it in the short, and a
// colour without one is shown solid.
func TestAShownWordKeepsTheTextOpacity(t *testing.T) {
	if got := shownTag("&H8000CCFF"); got != `{\alpha&H80&}` {
		t.Errorf("half clear text is shown as %s", got)
	}
	if got := shownTag("&H00FFFFFF"); got != `{\alpha&H00&}` {
		t.Errorf("solid text is shown as %s", got)
	}
	for _, odd := range []string{"", "&HFFFFFF", "&H80XXCCFF", "junk"} {
		if got := shownTag(odd); got != `{\alpha&H00&}` {
			t.Errorf("%q is shown as %s", odd, got)
		}
	}
	// The pill's alpha: a colour given as #RRGGBB, or no colour, is solid.
	for value, want := range map[any]string{"#942192": "00", "&H6600AA00": "66", "&H00AA00&": "00",
		"942192AB": "00", nil: "00", "&HZZ00AA00": "00"} {
		if got := alphaOrSolid(highlightAlpha(value)); got != want {
			t.Errorf("the pill of %v is %s clear", value, got)
		}
	}
	line := taggedText([]string{"eins", "zwei"}, [][]int{{0, 1}}, func(i int) bool { return i == 0 },
		shownTag("&H40FFFFFF"))
	if line != `{\alpha&H40&}eins {\alpha&HFF&}zwei` {
		t.Errorf("line %s", line)
	}
}

// The highlight is on or off and nothing else, because the render reads a
// number and a string would quietly count as on.
func TestCaptionHighlightTakesOnlyOnOrOff(t *testing.T) {
	fsys, path := editablePlanPath(t)
	for _, bad := range []any{"off", 0.0, nil} {
		if err := SetCaptionStyle(fsys, path, map[string]any{"highlight": bad}, nil); err == nil {
			t.Errorf("%v was taken for on or off", bad)
		}
	}
	if err := SetCaptionStyle(fsys, path, map[string]any{"highlight": false}, nil); err != nil {
		t.Fatal(err)
	}
	plan, _, err := LoadClips(fsys, path)
	if err != nil {
		t.Fatal(err)
	}
	if new(Fonts).Style(plan.CaptionStyle()).Highlight {
		t.Error("the highlight is still on")
	}
}

// A thumbnail is a moment inside the clip. It is added, moved and removed
// by the moment it stands at, refused where the short has nothing to show,
// and a trim that leaves it outside hides it without losing it.
func TestThumbnailsAreAddedMovedAndRemoved(t *testing.T) {
	fsys, path := editablePlanPath(t)
	tr := editableTranscript()
	thumbs := func() []float64 {
		t.Helper()
		_, clips, err := LoadClips(fsys, path)
		if err != nil {
			t.Fatal(err)
		}
		return clips[0].Thumbnails
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(SetThumbnail(fsys, path, "01", -1, 12.5, SourceInfo{}))
	must(SetThumbnail(fsys, path, "01", -1, 10.25, SourceInfo{}))
	if got := thumbs(); len(got) != 2 || got[0] != 10.25 || got[1] != 12.5 {
		t.Fatalf("the thumbnails are %v", got)
	}
	// Nothing where the short has no picture: in the cut between the two
	// pieces, before the clip and after it. Nor twice in one place.
	before, _ := afero.ReadFile(fsys, path)
	for _, at := range []float64{11.5, 9, 13.5} {
		if err := SetThumbnail(fsys, path, "01", -1, at, SourceInfo{}); err == nil {
			t.Errorf("a thumbnail was put at %v, which is not in the clip", at)
		}
	}
	if err := SetThumbnail(fsys, path, "01", -1, 12.5, SourceInfo{}); err == nil {
		t.Error("a second thumbnail was put on the same moment")
	}
	if err := SetThumbnail(fsys, path, "01", 10.7, -1, SourceInfo{}); err == nil {
		t.Error("a thumbnail that is not there was removed")
	}
	if err := SetThumbnail(fsys, path, "01", math.NaN(), 12, SourceInfo{}); err == nil {
		t.Error("a thumbnail was moved from nowhere")
	}
	after, _ := afero.ReadFile(fsys, path)
	if string(before) != string(after) {
		t.Fatal("a refused thumbnail changed the plan")
	}
	must(SetThumbnail(fsys, path, "01", 12.5, 10.75, SourceInfo{}))
	if got := thumbs(); len(got) != 2 || got[0] != 10.25 || got[1] != 10.75 {
		t.Fatalf("after the move the thumbnails are %v", got)
	}
	// A trim that leaves one outside hides it, and it comes back with the
	// piece it was in.
	must(TrimClip(fsys, path, "01", 10.5, 13.1, tr, 0.1, ToWords))
	if got := thumbs(); len(got) != 1 || got[0] != 10.75 {
		t.Fatalf("after the trim the thumbnails are %v", got)
	}
	must(TrimClip(fsys, path, "01", 10.0, 13.1, tr, 0.1, ToWords))
	if got := thumbs(); len(got) != 2 {
		t.Fatalf("after the trim back the thumbnails are %v", got)
	}
	must(SetThumbnail(fsys, path, "01", 10.25, -1, SourceInfo{}))
	must(SetThumbnail(fsys, path, "01", 10.75, -1, SourceInfo{}))
	if got := thumbs(); len(got) != 0 {
		t.Fatalf("after removing both the thumbnails are %v", got)
	}
	if strings.Contains(string(mustRead(t, fsys, path)), "thumbnails") {
		t.Error("an empty list was left in the plan")
	}
	// Where the rate is known, a thumbnail goes on the middle of the frame
	// that holds the moment it was put at, a millisecond early included.
	must(SetThumbnail(fsys, path, "01", -1, 10.279, SourceInfo{FPSNum: 25, FPSDen: 1}))
	must(SetThumbnail(fsys, path, "01", -1, 12.399, SourceInfo{FPSNum: 25, FPSDen: 1}))
	if got := thumbs(); len(got) != 2 || got[0] != 10.3 || got[1] != 12.42 {
		t.Fatalf("thumbnails put on frames of 0.04 s are at %v, want 10.3 and 12.42", got)
	}
}

func mustRead(t *testing.T, fsys afero.Fs, path string) []byte {
	t.Helper()
	b, err := afero.ReadFile(fsys, path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// What a plan file says about thumbnails is not trusted: only numbers
// inside the clip, each once, in order, and no more than the limit.
func TestThumbnailsInAPlanAreChecked(t *testing.T) {
	var list []any
	list = append(list, "12", 12.0, 12.0004, 11.5, -3.0, math.Inf(1), nil, 10.0)
	for i := 0; i < 80; i++ {
		list = append(list, 12.0+float64(i)/100)
	}
	pieces := []Segment{{Start: 10, End: 11.1}, {Start: 11.9, End: 13.1}}
	got := readThumbnails(list, pieces)
	if len(got) != MaxThumbnails || got[0] != 10 || got[1] != 12 {
		t.Fatalf("read %d thumbnails starting %v", len(got), got[:3])
	}
	for k := 1; k < len(got); k++ {
		if got[k] <= got[k-1] {
			t.Fatalf("thumbnail %d is not after the one before: %v", k, got)
		}
	}
}

// The stops an edge lands on with shift are the words the captions light
// up. A word too wide for a line is two stops, at the same times as its two
// halves in the captions, and a correction that reads as two words is two.
func TestTheWordsShownAreTheWordsTheCaptionsLight(t *testing.T) {
	long := "Donaudampfschifffahrtsgesellschaftskapitänsmütze"
	fsys, path := writePlanAt(t, `{"source": "ep.mp4", "clips": [{"id": "01", "slug": "x",
	  "segments": [{"start": 10.0, "end": 14.0}], "corrections": {"12500": "Und da"}}]}`)
	tr := fromStored([]timed.Cue{{Start: 10.2, End: 12.2, Text: long}, {Start: 12.5, End: 13.0, Text: "Und"}}, nil, 0, 0, nil)
	loaded, clip, err := planClip(fsys, path, "01")
	if err != nil {
		t.Fatal(err)
	}
	stops := ShowWords(tr.Of(clip).WordsBetween(10, 14), new(Fonts).Style(captionStyle(loaded, clip)), tr.Language())
	view, err := ClipCaptionsView(planAt(t, fsys, path), "01", tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	var lit []timed.Cue
	for _, c := range view.Captions {
		for _, line := range c.Lines {
			for _, w := range line.Words {
				lit = append(lit, timed.Cue{Start: num.RoundTo(10+w.Start, 3), End: num.RoundTo(10+w.End, 3), Text: w.Text})
			}
		}
	}
	if len(stops) < 4 || len(stops) != len(lit) {
		t.Fatalf("stops %+v\nlit %+v", stops, lit)
	}
	for i := range stops {
		if math.Abs(stops[i].Start-lit[i].Start) > 0.002 || math.Abs(stops[i].End-lit[i].End) > 0.002 ||
			stops[i].Text != lit[i].Text {
			t.Errorf("stop %d is %+v, the captions light %+v", i, stops[i], lit[i])
		}
	}
	// And they are where an edge dragged with shift lands: the start of the
	// clip dragged onto the second half of the long word starts the clip
	// there, and the playhead is on that start, in line with the edge.
	half := stops[1]
	shaped, err := ShapeClip(planAt(t, fsys, path), "01", Gesture{Kind: "trim", Edge: "start", From: half.Start + 0.01,
		ToWords: true, Frames: at25}, tr, 0.1, nil)
	if err != nil {
		t.Fatal(err)
	}
	// On the frame nearest it, where every edge lands, see PieceOnFrames.
	if got := shaped.Pieces[0].Start; got != (Gesture{Frames: at25}).onFrame(half.Start) {
		t.Errorf("the clip starts at %v, not at the second half %+v", got, half)
	}
	if shaped.Playhead != shaped.Pieces[0].Start {
		t.Errorf("the playhead is at %v, not on the clip's start %v", shaped.Playhead, shaped.Pieces[0].Start)
	}
}

// captionWords is the text of every word of a laid out caption, in order.
func captionWords(c CaptionView) []string {
	var out []string
	for _, l := range c.Lines {
		for _, w := range l.Words {
			out = append(out, w.Text)
		}
	}
	return out
}

// A double-click on a clip's edge puts it back where the clip was found, so
// the clip keeps where its edges were the first time anything changes them,
// and never after. A clip never changed is where it was found.
func TestAClipKeepsWhereItWasFound(t *testing.T) {
	fsys, path := editablePlanPath(t)
	tr := editableTranscript()
	view, err := ReadPlan(fsys, path)
	if err != nil {
		t.Fatal(err)
	}
	if got := view.Clips[0].Found; got != [2]float64{10, 13.1} {
		t.Fatalf("a clip never changed is found at %v, want its edges", got)
	}

	trim := func(edge string, at float64) {
		t.Helper()
		if err := Reshape(fsys, nil, path, "01", Gesture{Kind: "trim", Edge: edge, From: at}, tr, 0.1, nil); err != nil {
			t.Fatal(err)
		}
	}
	trim("start", 10.55)
	trim("end", 12.6)
	_, clips, err := LoadClips(fsys, path)
	if err != nil {
		t.Fatal(err)
	}
	if clips[0].Found == nil || *clips[0].Found != [2]float64{10, 13.1} {
		t.Fatalf("found %v after two trims, want the edges before the first", clips[0].Found)
	}
	if clips[0].Segments[0].Start == 10 {
		t.Fatal("the trim did not move the start")
	}

	// Putting the start back is a trim to where it was found.
	trim("start", 10)
	_, clips, _ = LoadClips(fsys, path)
	if clips[0].Segments[0].Start != 10 || *clips[0].Found != [2]float64{10, 13.1} {
		t.Errorf("start %v, found %v", clips[0].Segments[0].Start, clips[0].Found)
	}

	// A drag on frames lands on a frame.
	if err := Reshape(fsys, nil, path, "01", Gesture{Kind: "trim", Edge: "end", From: 12.73, Frames: at5}, tr, 0.1, nil); err != nil {
		t.Fatal(err)
	}
	_, clips, _ = LoadClips(fsys, path)
	if got := clips[0].Segments[len(clips[0].Segments)-1].End; got != 12.8 {
		t.Errorf("a drag to 12.73 lands at %v, want the frame at 12.8", got)
	}

	// The plan is untrusted: anything but two numbers in order is no edges.
	for _, raw := range []any{nil, "10", []any{1.0}, []any{5.0, 2.0}, []any{-1.0, 2.0}, []any{"a", 2.0}} {
		if got := readFound(raw); got != nil {
			t.Errorf("readFound(%v) = %v", raw, *got)
		}
	}
}

// Moving one edge of a cut never moves the other. Shift on the right edge
// put the left one on a word as well, and Tim saw it jump.
func TestMovingOneEdgeOfACutLeavesTheOther(t *testing.T) {
	tr := editableTranscript()
	// Each case starts from the clip with its cut's left edge moved into
	// zwei on a frame, where no word ends, so a word would move it.
	var fsys afero.Fs
	fresh := func() string {
		var path string
		fsys, path = editablePlanPath(t)
		if err := Reshape(fsys, nil, path, "01", Gesture{Kind: "move", Edge: "from", From: 10.8, To: 11.9, Frames: at25}, tr, 0.1, nil); err != nil {
			t.Fatal(err)
		}
		return path
	}
	move := func(path string, g Gesture) []Segment {
		t.Helper()
		g.Kind, g.Index, g.Frames = "move", 0, at25
		if err := Reshape(fsys, nil, path, "01", g, tr, 0.1, nil); err != nil {
			t.Fatal(err)
		}
		_, clips, err := LoadClips(fsys, path)
		if err != nil {
			t.Fatal(err)
		}
		return clips[0].Segments
	}

	// The right edge onto words with shift: the left one stays at 10.8.
	got := move(fresh(), Gesture{Edge: "to", From: 10.8, To: 12.2, ToWords: true})
	if got[0].End != 10.8 {
		t.Errorf("the left edge moved to %v when the right one was put on words", got[0].End)
	}
	if got[1].Start == 11.9 {
		t.Errorf("the right edge did not move: %+v", got)
	}

	// The left edge onto words with shift: the right one stays where it
	// is, on the frame of 11.9, which is 11.92.
	got = move(fresh(), Gesture{Edge: "from", From: 10.7, To: 11.9, ToWords: true})
	if got[1].Start != 11.92 {
		t.Errorf("the right edge moved to %v when the left one was put on words", got[1].Start)
	}
	if got[0].End == 10.8 {
		t.Errorf("the left edge did not move: %+v", got)
	}

	// An edge dragged past the other stops at it rather than pushing it.
	got = move(fresh(), Gesture{Edge: "to", From: 10.8, To: 10.3})
	if got[0].End != 10.8 || got[1].Start <= 10.8 {
		t.Errorf("dragging the right edge past the left one gave %+v", got)
	}

	// An edge a cut does not have is refused.
	if err := Reshape(fsys, nil, fresh(), "01", Gesture{Kind: "move", Edge: "middle", From: 10.8, To: 11.9}, tr, 0.1, nil); err == nil {
		t.Error("a move of an edge called middle was taken")
	}
}

// A clip from 10 to 20 with cuts from 12 to 13 and from 13.2 to 13.52, on frames,
// one with pieces a frame long beside its cuts, two with a second and a
// little on one side of a cut, and one with a cut two frames wide.
const shovelPlan = `{
  "source": "ep.mp4",
  "plan_id": "p1",
  "clips": [
    {"id": "01", "slug": "eins",
     "segments": [{"start": 10.0, "end": 12.0}, {"start": 13.0, "end": 13.2}, {"start": 13.52, "end": 20.0}]},
    {"id": "02", "slug": "zwei",
     "segments": [{"start": 30.0, "end": 30.04}, {"start": 31.0, "end": 39.0}, {"start": 39.52, "end": 39.56}]},
    {"id": "03", "slug": "drei",
     "segments": [{"start": 50.0, "end": 52.0}, {"start": 53.0, "end": 54.2}]},
    {"id": "04", "slug": "vier",
     "segments": [{"start": 60.0, "end": 61.2}, {"start": 62.0, "end": 64.0}]},
    {"id": "05", "slug": "fuenf",
     "segments": [{"start": 70.0, "end": 72.0}, {"start": 72.08, "end": 80.0}]}
  ]
}`

// An edge of the clip dragged into a cut pushes the cut's near edge ahead
// of it, like a snow shovel, with the least a piece may hold between
// them, so the edge stays under the hand and both can still be dragged.
// The cut's far edge stays where it is, so the cut gets narrower, and once
// too little of it is left it is gone and the edge goes on. The edge used
// to take the cut away, and Tim saw it jump past the cut while his finger
// was still at its edge. Then the cut was pushed whole, and Tim saw it
// carried across the video. Every step starts from the clip as saved, so
// dragged back, the cuts are where they were. A press, or a drag outward, pushes nothing, even past
// a piece a frame long, which moving a cut's edge made before.
func TestAnEdgeDraggedIntoACutPushesIt(t *testing.T) {
	tr := editableTranscript()
	// At 25 frames a second, the least a piece or a cut may hold is a
	// frame, 0.04, and the pieces are put on frames as they are saved.
	cases := []struct {
		name string
		clip string
		g    Gesture
		want string
	}{
		{"the start short of the cut", "01", Gesture{Edge: "start", From: 11}, "11.000-12.000 13.000-13.200 13.520-20.000"},
		{"the start into the first cut, which gets narrower", "01", Gesture{Edge: "start", From: 12.5},
			"12.520-12.560 13.000-13.200 13.520-20.000"},
		// Tim saw the cut go while several frames of it were left, when
		// the least was two frames: the cut is now a frame at the last,
		// and goes only once the edge is a frame from its far side.
		{"the start near the first cut's far side, which is two frames", "01", Gesture{Edge: "start", From: 12.88},
			"12.880-12.920 13.000-13.200 13.520-20.000"},
		{"the start nearer the first cut's far side, which is a frame", "01", Gesture{Edge: "start", From: 12.92},
			"12.920-12.960 13.000-13.200 13.520-20.000"},
		{"the start a frame from the first cut's far side, where it is gone", "01", Gesture{Edge: "start", From: 12.96},
			"12.960-13.200 13.520-20.000"},
		{"the start past the first cut, which stays behind", "01", Gesture{Edge: "start", From: 13.1},
			"13.120-13.200 13.520-20.000"},
		{"the start past both cuts, as far as the clip keeps a second", "01", Gesture{Edge: "start", From: 19.5},
			"19.000-20.000"},
		{"the end past the second cut into the first, which gets narrower", "01", Gesture{Edge: "end", From: 12.5},
			"10.000-12.000 12.480-12.520"},
		{"the end into the second cut, which gets narrower", "01", Gesture{Edge: "end", From: 13.3},
			"10.000-12.000 13.000-13.200 13.280-13.320"},
		{"the end a frame from the second cut's far side, where it is gone", "01", Gesture{Edge: "end", From: 13.24},
			"10.000-12.000 13.000-13.240"},
		{"the start dragged back out", "01", Gesture{Edge: "start", From: 9}, "9.000-12.000 13.000-13.200 13.520-20.000"},
		{"a press on a start a frame from a cut", "02", Gesture{Edge: "start", From: 30},
			"30.000-30.040 31.000-39.000 39.520-39.560"},
		{"a press on an end a frame from a cut", "02", Gesture{Edge: "end", From: 39.56},
			"30.000-30.040 31.000-39.000 39.520-39.560"},
		{"a start a frame from a cut dragged out", "02", Gesture{Edge: "start", From: 29},
			"29.000-30.040 31.000-39.000 39.520-39.560"},
		// With a second and a little after the cut, the start went no
		// further than the cut's near side while the hand went on into
		// it, as if all of the cut were still ahead, and jumped once the
		// hand had passed it.
		{"the start into a cut with a short part after it", "03", Gesture{Edge: "start", From: 52.5},
			"52.520-52.560 53.000-54.200"},
		{"the start near the far side of a cut with a short part after it", "03", Gesture{Edge: "start", From: 52.8},
			"52.800-52.840 53.000-54.200"},
		{"the end into a cut with a short part before it", "04", Gesture{Edge: "end", From: 61.5},
			"60.000-61.200 61.480-61.520"},
		// A cut two frames wide is pushed to a single frame, which can be
		// taken out of a video on its own, and is gone a frame later.
		{"the start a frame from a cut two frames wide", "05", Gesture{Edge: "start", From: 71.96},
			"71.960-72.000 72.080-80.000"},
		{"the start at a cut two frames wide, which is a frame", "05", Gesture{Edge: "start", From: 72},
			"72.000-72.040 72.080-80.000"},
		{"the start a frame into a cut two frames wide, where it is gone", "05", Gesture{Edge: "start", From: 72.04},
			"72.040-80.000"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fsys := afero.NewMemMapFs()
			path := filepath.Join("/", "ep.framefairy", "logs", "clips.json")
			if err := afero.WriteFile(fsys, path, []byte(shovelPlan), 0o644); err != nil {
				t.Fatal(err)
			}
			g := c.g
			g.Kind, g.Frames, g.To = "trim", at25, g.From
			shown, err := ShapeClip(planAt(t, fsys, path), c.clip, g, tr, 0.1, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := spans(shown.Clip.Segments); got != c.want {
				t.Errorf("while the edge is dragged the clip is %s, want %s", got, c.want)
			}
			if err := Reshape(fsys, nil, path, c.clip, g, tr, 0.1, nil); err != nil {
				t.Fatal(err)
			}
			_, clips, err := LoadClips(fsys, path)
			if err != nil {
				t.Fatal(err)
			}
			saved, err := findIn(clips, c.clip, path)
			if err != nil {
				t.Fatal(err)
			}
			if got := spans(saved.Segments); got != c.want {
				t.Errorf("the clip was saved as %s, want %s", got, c.want)
			}
		})
	}
}

// A cut's edge dragged out stops where the clip has a second left, the way
// an edge of the clip does. It went on, the clip was refused, and the
// person dragging it saw an error, which a walk found.
func TestACutsEdgeStopsWhereTheClipHasASecondLeft(t *testing.T) {
	tr := editableTranscript()
	const plan = `{
  "source": "ep.mp4",
  "plan_id": "p1",
  "clips": [
    {"id": "01", "slug": "eins",
     "segments": [{"start": 10.0, "end": 10.6}, {"start": 11.0, "end": 11.8}]},
    {"id": "02", "slug": "zwei",
     "segments": [{"start": 20.0, "end": 20.4}, {"start": 21.0, "end": 21.4}, {"start": 22.0, "end": 22.4}]},
    {"id": "03", "slug": "drei",
     "segments": [{"start": 30.0, "end": 30.4}, {"start": 31.0, "end": 31.6}]}
  ]
}`
	cases := []struct {
		name string
		clip string
		g    Gesture
		want string
	}{
		{"the left edge too far", "01", Gesture{Edge: "from", From: 10.08, To: 11}, "10.000-10.200 11.000-11.800"},
		{"the right edge too far", "01", Gesture{Edge: "to", From: 10.6, To: 11.72}, "10.000-10.600 11.400-11.800"},
		{"the right edge short of it", "01", Gesture{Edge: "to", From: 10.6, To: 11.2}, "10.000-10.600 11.200-11.800"},
		{"both edges too far", "01", Gesture{From: 10.2, To: 11.72}, "10.000-10.200 11.000-11.800"},
		{"both edges moved along", "01", Gesture{From: 10.4, To: 10.8}, "10.000-10.400 10.800-11.800"},
		{"a cut of two, where the other part counts", "02", Gesture{Index: 1, Edge: "from", From: 21.04, To: 22},
			"20.000-20.400 21.000-21.200 22.000-22.400"},
		{"a clip with a second and no more", "03", Gesture{Edge: "to", From: 30.4, To: 31.3}, "30.000-30.400 31.000-31.600"},
		{"the same clip, the cut made narrower", "03", Gesture{Edge: "to", From: 30.4, To: 30.8}, "30.000-30.400 30.800-31.600"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fsys := afero.NewMemMapFs()
			path := filepath.Join("/", "ep.framefairy", "logs", "clips.json")
			if err := afero.WriteFile(fsys, path, []byte(plan), 0o644); err != nil {
				t.Fatal(err)
			}
			g := c.g
			g.Kind, g.Frames = "move", at25
			shown, err := ShapeClip(planAt(t, fsys, path), c.clip, g, tr, 0.1, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := spans(shown.Clip.Segments); got != c.want {
				t.Errorf("while the edge is dragged the clip is %s, want %s", got, c.want)
			}
			if err := Reshape(fsys, nil, path, c.clip, g, tr, 0.1, nil); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// At every frame rate and wherever the clip lies, no edge dragged is
// refused for leaving less than a second, an edge of the clip, of a cut or
// both of a cut, and an edge dragged as far as it goes gets to within a
// few frames of it. The frames of most rates fall between milliseconds,
// and the edges are saved to the millisecond. An edge of the clip dragged
// in over a cut was held back too few times, and refused.
func TestNoEdgeIsRefusedForLeavingLessThanASecond(t *testing.T) {
	tr := editableTranscript()
	rng := rand.New(rand.NewPCG(1, 1))
	for _, rate := range [][2]int{{24000, 1001}, {24, 1}, {25, 1}, {30000, 1001}, {30, 1}, {50, 1}, {60000, 1001}} {
		frames := SourceInfo{FPSNum: rate[0], FPSDen: rate[1], VideoStart: 0.021}
		fps := int(frames.FPS() + 0.5)
		for range 100 {
			// Two to four pieces of up to a second, two seconds at most
			// between them, and a second in them together at least.
			var clip []Segment
			n := rng.IntN(100000)
			for i := range 2 + rng.IntN(3) {
				if i > 0 {
					n += 1 + rng.IntN(2*fps)
				}
				long := 1 + fps/2 + rng.IntN(fps/2)
				s, e := frames.PieceOnFrames(float64(n)/frames.FPS()+0.021, float64(n+long)/frames.FPS()+0.021)
				clip = append(clip, Segment{Start: s, End: e})
				n += long
			}
			var list []string
			for _, p := range clip {
				list = append(list, fmt.Sprintf(`{"start": %v, "end": %v}`, p.Start, p.End))
			}
			plan := `{"source": "ep.mp4", "plan_id": "p1", "clips": [{"id": "01", "slug": "eins", "segments": [` +
				strings.Join(list, ", ") + `]}]}`
			fsys := afero.NewMemMapFs()
			path := filepath.Join("/", "ep.framefairy", "logs", "clips.json")
			if err := afero.WriteFile(fsys, path, []byte(plan), 0o644); err != nil {
				t.Fatal(err)
			}
			summary := planAt(t, fsys, path)
			shape := func(g Gesture) float64 {
				t.Helper()
				g.Frames = frames
				shown, err := ShapeClip(summary, "01", g, tr, 0.1, nil)
				if err != nil {
					t.Fatalf("%d/%d, %+v of %s: %v", rate[0], rate[1], g, spans(clip), err)
				}
				return shown.Clip.Duration()
			}
			first, last := clip[0].Start, clip[len(clip)-1].End
			most := 1 + float64(len(clip)+1)/frames.FPS()
			if left := shape(Gesture{Kind: "trim", Edge: "start", From: last}); left > most {
				t.Errorf("%d/%d, the start of %s stopped with %.3f s left", rate[0], rate[1], spans(clip), left)
			}
			if left := shape(Gesture{Kind: "trim", Edge: "end", From: first}); left > most {
				t.Errorf("%d/%d, the end of %s stopped with %.3f s left", rate[0], rate[1], spans(clip), left)
			}
			for range 5 {
				at, to := first+rng.Float64()*(last-first), first+rng.Float64()*(last-first)
				i := rng.IntN(len(clip) - 1)
				shape(Gesture{Kind: "trim", Edge: "start", From: at})
				shape(Gesture{Kind: "trim", Edge: "end", From: at})
				shape(Gesture{Kind: "move", Index: i, Edge: "from", From: at, To: clip[i+1].Start})
				shape(Gesture{Kind: "move", Index: i, Edge: "to", From: clip[i].End, To: at})
				shape(Gesture{Kind: "move", Index: i, From: min(at, to), To: max(at, to)})
			}
		}
	}
}

// spans is where each piece starts and ends, to compare.
func spans(pieces []Segment) string {
	var out []string
	for _, p := range pieces {
		out = append(out, fmt.Sprintf("%.3f-%.3f", p.Start, p.End))
	}
	return strings.Join(out, " ")
}

// A caption stays up a little after its last word, and the clip timeline
// draws its block that long. An edge put on words stops where that block
// ends before it goes on to the word. It went straight to the word, past
// the end of the block Tim was looking at, and the block shrank under it.
func TestAnEdgeOnWordsStopsWhereTheCaptionGoes(t *testing.T) {
	tr := editableTranscript()
	// zwei ends at 11.0 and drei begins at 12.0, so "eins zwei" stays up
	// until 11.4. The clip's cut takes 11.1 to 11.9 and with it that hold.
	// In clip 02, sechs ends at 21.5 and "fünf sechs" stays up until 21.9.
	segments := func(fsys afero.Fs, path, clip string, g Gesture) []Segment {
		t.Helper()
		g.Frames, g.ToWords = at25, true
		if err := Reshape(fsys, nil, path, clip, g, tr, 0.1, nil); err != nil {
			t.Fatal(err)
		}
		_, clips, err := LoadClips(fsys, path)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range clips {
			if c.ID == clip {
				return c.Segments
			}
		}
		t.Fatalf("no clip %s", clip)
		return nil
	}
	// Each edge then lands on the start of its frame, at 25 frames a
	// second, see PieceOnFrames: 11.1 is half way between two and goes to
	// the later, 11.12, and so does the cut's right edge at 11.9.
	// An end dragged into the cut pushes the cut, see
	// TestAnEdgeDraggedIntoACutPushesIt, so the end of the clip is
	// dragged in clip 02, which has none.
	cases := []struct {
		name string
		clip string
		g    Gesture
		end  float64
	}{
		{"the left edge of a cut past where the caption goes", "01",
			Gesture{Kind: "move", Edge: "from", From: 11.6, To: 11.9}, 11.4},
		{"the left edge of a cut inside the time the caption stays", "01",
			Gesture{Kind: "move", Edge: "from", From: 11.3, To: 11.9}, 11.12},
		{"the left edge of a cut into the word", "01",
			Gesture{Kind: "move", Edge: "from", From: 10.9, To: 11.9}, 10.6},
		{"the end of the clip near where the caption goes", "02",
			Gesture{Kind: "trim", Edge: "end", From: 21.85}, 21.92},
		{"the end of the clip inside the time the caption stays", "02",
			Gesture{Kind: "trim", Edge: "end", From: 21.6}, 21.6},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fsys, path := editablePlanPath(t)
			got := segments(fsys, path, c.clip, c.g)
			if got[0].End != c.end {
				t.Errorf("the edge landed at %v, want %v: %+v", got[0].End, c.end, got)
			}
			if c.g.Kind == "move" && got[1].Start != 11.92 {
				t.Errorf("the right edge moved to %v", got[1].Start)
			}
		})
	}
}

// A cut's edge takes the playhead with it the way the clip's edges do, so
// the video preview shows the frame the edge leaves on screen while it is
// dragged. The cut's left edge ends the piece before it, the way the clip's
// end ends the clip, so the playhead stands a frame before it, in the last
// frame that piece shows. The right edge starts the piece after it, the
// way the clip's start does, so the playhead stands on it. On words it is
// the same, in line with the edge. Tim saw the playhead stay where it was
// while a cut's edge was dragged, and move with the clip's own edges, and
// then, with shift, leave the edge for the inside of a word a pause away,
// on the far side of the cut.
func TestACutsEdgeTakesThePlayheadTheWayTheClipsEdgesDo(t *testing.T) {
	t.Parallel()
	tr := cutsTranscript()
	frame := 1.0 / 25
	// Clip 02 is 20 to 21 and 24 to 26, with "fünf" 20.1 to 20.6, "sechs"
	// 20.7 to 21, "sieben" 24.1 to 24.6 and "acht" 25 to 25.6.
	cases := []struct {
		name string
		g    Gesture
		// The playhead, from the pieces the gesture leaves, and the word it
		// has to be in on words.
		want func(p []PieceView) float64
		word *timed.Cue
	}{
		{"the left edge on frames", Gesture{Kind: "move", Edge: "from", From: 20.61, To: 24},
			func(p []PieceView) float64 { return p[0].End - frame }, nil},
		{"the right edge on frames", Gesture{Kind: "move", Edge: "to", From: 21, To: 24.41},
			func(p []PieceView) float64 { return p[1].Start }, nil},
		{"the left edge on words", Gesture{Kind: "move", Edge: "from", From: 21.05, To: 24, ToWords: true},
			func(p []PieceView) float64 { return p[0].End - frame }, nil},
		{"the left edge on words, dragged on past the last word", Gesture{Kind: "move", Edge: "from", From: 22.5, To: 24, ToWords: true},
			func(p []PieceView) float64 { return p[0].End - frame }, nil},
		{"the right edge on words", Gesture{Kind: "move", Edge: "to", From: 21, To: 24.05, ToWords: true},
			func(p []PieceView) float64 { return p[1].Start }, nil},
		{"the right edge on words, dragged back over a word", Gesture{Kind: "move", Edge: "to", From: 21, To: 24.9, ToWords: true},
			func(p []PieceView) float64 { return p[1].Start }, nil},
		{"the clip's end on words", Gesture{Kind: "trim", Edge: "end", From: 25.3, ToWords: true},
			func(p []PieceView) float64 { return p[1].End - frame }, nil},
		{"the clip's start on words", Gesture{Kind: "trim", Edge: "start", From: 20.3, ToWords: true},
			func(p []PieceView) float64 { return p[0].Start }, nil},
		// The clip's own edges, for the same rules.
		{"the clip's end on frames", Gesture{Kind: "trim", Edge: "end", From: 25.41},
			func(p []PieceView) float64 { return p[1].End - frame }, nil},
		{"the clip's start on frames", Gesture{Kind: "trim", Edge: "start", From: 20.21},
			func(p []PieceView) float64 { return p[0].Start }, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			fsys, path := cutsPlanPath(t)
			c.g.Frames = at25
			shaped, err := ShapeClip(planAt(t, fsys, path), "02", c.g, tr, 0.1, nil)
			if err != nil {
				t.Fatal(err)
			}
			if c.want != nil {
				if want := num.RoundTo(c.want(shaped.Pieces), 3); math.Abs(shaped.Playhead-want) > 0.0005 {
					t.Errorf("the playhead is at %v, want %v, the pieces %+v", shaped.Playhead, want, shaped.Pieces)
				}
			}
			if c.word != nil && (shaped.Playhead < c.word.Start || shaped.Playhead >= c.word.End) {
				t.Errorf("the playhead is at %v, outside %+v, the pieces %+v", shaped.Playhead, *c.word, shaped.Pieces)
			}
		})
	}
	// Both edges of a cut moved at once, the way a clip moved whole is,
	// leave the playhead where it is.
	fsys, path := cutsPlanPath(t)
	shaped, err := ShapeClip(planAt(t, fsys, path), "02", Gesture{Kind: "move", From: 20.5, To: 24.5, Frames: at25}, tr, 0.1, nil)
	if err != nil {
		t.Fatal(err)
	}
	if shaped.Playhead >= 0 {
		t.Errorf("both edges moved put the playhead at %v", shaped.Playhead)
	}
}

// An edge put on words goes the way the hand goes, or stays where it is
// until the hand is nearer the next place it can land than where it
// stood. Found by Tim: a cut's left edge dragged right with shift first
// jumped left, to the nearest word, and only then went right.
func TestAnEdgeOnWordsGoesTheWayOfTheHand(t *testing.T) {
	t.Parallel()
	// Clip 02 with its cut's edges in the air between the words: "sechs"
	// ends at 21 and "sieben" starts at 24.1.
	plan := strings.Replace(cutsPlan, `{"start": 20.0, "end": 21.0, "crop_x": 300},
                  {"start": 24.0, "end": 26.0, "crop_x": 900}`,
		`{"start": 20.0, "end": 22.0, "crop_x": 300},
                  {"start": 23.0, "end": 26.0, "crop_x": 900}`, 1)
	tr := cutsTranscript()
	cases := []struct {
		name string
		g    Gesture
		// Where the edge stood, and where it is after the gesture.
		was  float64
		edge func(p []PieceView) float64
	}{
		{"a cut's left edge dragged right", Gesture{Kind: "move", Edge: "from", From: 22.05, To: 23}, 22,
			func(p []PieceView) float64 { return p[0].End }},
		{"a cut's left edge dragged left", Gesture{Kind: "move", Edge: "from", From: 21.95, To: 23}, 22,
			func(p []PieceView) float64 { return p[0].End }},
		{"a cut's left edge pressed", Gesture{Kind: "move", Edge: "from", From: 22, To: 23}, 22,
			func(p []PieceView) float64 { return p[0].End }},
		{"a cut's right edge dragged left", Gesture{Kind: "move", Edge: "to", From: 22, To: 22.95}, 23,
			func(p []PieceView) float64 { return p[1].Start }},
		{"a cut's right edge dragged right", Gesture{Kind: "move", Edge: "to", From: 22, To: 23.05}, 23,
			func(p []PieceView) float64 { return p[1].Start }},
		{"the clip's end dragged right", Gesture{Kind: "trim", Edge: "end", From: 26.05}, 26,
			func(p []PieceView) float64 { return p[len(p)-1].End }},
		{"the clip's end dragged left", Gesture{Kind: "trim", Edge: "end", From: 25.95}, 26,
			func(p []PieceView) float64 { return p[len(p)-1].End }},
		{"the clip's start dragged left", Gesture{Kind: "trim", Edge: "start", From: 19.95}, 20,
			func(p []PieceView) float64 { return p[0].Start }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			fsys, path := writePlanAt(t, plan)
			c.g.ToWords = true
			c.g.Frames = at25
			shaped, err := ShapeClip(planAt(t, fsys, path), "02", c.g, tr, 0.1, nil)
			if err != nil {
				t.Fatal(err)
			}
			hand := c.g.From
			if c.g.Edge == "to" {
				hand = c.g.To
			}
			landed := c.edge(shaped.Pieces)
			if (landed-c.was)*(hand-c.was) < 0 || (hand == c.was && math.Abs(landed-c.was) > 0.0005) {
				t.Errorf("the hand went from %v to %v and the edge to %v, the pieces %+v", c.was, hand, landed, shaped.Pieces)
			}
		})
	}
}

// Every step of a drag shapes the clip from the plan its video holds, read
// once and shared, so steps asked from several goroutines at once each get
// what one asked alone gets, and none changes the plan the next one reads.
func TestStepsOfADragFromSeveralAtOnceShareThePlan(t *testing.T) {
	fsys := afero.NewMemMapFs()
	path := filepath.Join("/", "ep.framefairy", "logs", "clips.json")
	if err := afero.WriteFile(fsys, path, []byte(shovelPlan), 0o644); err != nil {
		t.Fatal(err)
	}
	s := planAt(t, fsys, path)
	tr := editableTranscript()
	gestures := []Gesture{
		{Kind: "trim", Edge: "start", From: 12.5}, {Kind: "trim", Edge: "end", From: 13.3},
		{Kind: "trim", Edge: "start", From: 9}, {Kind: "cut", From: 15, To: 16},
		{Kind: "move", Index: 0, Edge: "to", To: 12.6}, {Kind: "trim", Edge: "start", From: 13.1},
	}
	alone := make([]string, len(gestures))
	for i, g := range gestures {
		if g.To == 0 {
			g.To = g.From
		}
		g.Frames = at25
		gestures[i] = g
		shown, err := ShapeClip(s, "01", g, tr, 0.1, nil)
		if err != nil {
			t.Fatalf("%s %s: %v", g.Kind, g.Edge, err)
		}
		alone[i] = spans(shown.Clip.Segments)
	}
	var wg sync.WaitGroup
	for range 8 {
		for i, g := range gestures {
			wg.Go(func() {
				shown, err := ShapeClip(s, "01", g, tr, 0.1, nil)
				if err != nil {
					t.Errorf("%s %s: %v", g.Kind, g.Edge, err)
					return
				}
				if got := spans(shown.Clip.Segments); got != alone[i] {
					t.Errorf("%s %s from several at once made %s, alone %s", g.Kind, g.Edge, got, alone[i])
				}
			})
		}
	}
	wg.Wait()
	clips, err := s.orderedClips()
	if err != nil {
		t.Fatal(err)
	}
	c, err := findClip(clips, "01")
	if err != nil {
		t.Fatal(err)
	}
	var kept []Segment
	for _, p := range segmentObjects(c) {
		kept = append(kept, Segment{Start: number(p.values[keyStart]), End: number(p.values[keyEnd])})
	}
	if got := spans(kept); got != "10.000-12.000 13.000-13.200 13.520-20.000" {
		t.Errorf("after the drag the plan held is %s, as saved it is 10.000-12.000 13.000-13.200 13.520-20.000", got)
	}
}

// An edge dragged into a cut carries the keyframes the way it does with
// no cut, by the rules of carry in cropmarks.go: the start carries
// the last keyframe it covers onto the clip's first frame, the cut,
// narrower now, carries the one it still covers onto the first frame after
// it, and a keyframe in a piece stays on its own moment. While the hand
// drags and once saved, the same.
func TestAnEdgeDraggedIntoACutCarriesTheKeyframes(t *testing.T) {
	const plan = `{
  "source": "ep.mp4",
  "plan_id": "p1",
  "clips": [
    {"id": "01", "slug": "eins",
     "segments": [{"start": 10.0, "end": 12.0}, {"start": 13.0, "end": 13.2}, {"start": 13.52, "end": 20.0}],
     "crop_marks": [{"at": 11.0, "x": 100}, {"at": 12.8, "x": 200}, {"at": 15.0, "x": 300}]},
    {"id": "02", "slug": "zwei",
     "segments": [{"start": 30.0, "end": 32.0}, {"start": 33.0, "end": 33.2}, {"start": 33.52, "end": 40.0}],
     "crop_marks": [{"at": 31.0, "x": 100, "glide": true}, {"at": 32.8, "x": 200, "glide": true}, {"at": 35.0, "x": 300, "glide": true}]},
    {"id": "03", "slug": "drei",
     "segments": [{"start": 50.0, "end": 56.48}, {"start": 56.8, "end": 57.0}, {"start": 58.0, "end": 60.0}],
     "crop_marks": [{"at": 55.0, "x": 100}, {"at": 57.2, "x": 200}, {"at": 59.0, "x": 300}]}
  ]
}`
	cases := []struct {
		name   string
		clip   string
		g      Gesture
		pieces string
		marks  []CropMark
	}{
		{"diamonds, the start into a cut", "01", Gesture{Edge: "start", From: 12.5}, "12.520-12.560 13.000-13.200 13.520-20.000",
			[]CropMark{{At: 12.52, X: 100}, {At: 13, X: 200}, {At: 15, X: 300}}},
		// The first circle starts its glide from the clip's own crop
		// wherever it is carried, see opened.
		{"circles, the start into a cut", "02", Gesture{Edge: "start", From: 32.5}, "32.520-32.560 33.000-33.200 33.520-40.000",
			[]CropMark{{At: 32.52, X: 100, Glide: true, Opens: true, FromClip: true}, {At: 33, X: 200, Glide: true}, {At: 35, X: 300, Glide: true}}},
		// The end carries the first keyframe it covers onto the clip's
		// end, and the narrower cut the one it still covers onto the
		// first frame after it.
		{"diamonds, the end into a cut", "03", Gesture{Edge: "end", From: 57.5}, "50.000-56.480 56.800-57.000 57.480-57.520",
			[]CropMark{{At: 55, X: 100}, {At: 57.48, X: 200}, {At: 57.52, X: 300, Last: true}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fsys := afero.NewMemMapFs()
			path := filepath.Join("/", "ep.framefairy", "logs", "clips.json")
			if err := afero.WriteFile(fsys, path, []byte(plan), 0o644); err != nil {
				t.Fatal(err)
			}
			g := c.g
			g.Kind, g.Frames, g.To = "trim", at25, g.From
			shown, err := ShapeClip(planAt(t, fsys, path), c.clip, g, editableTranscript(), 0.1, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := spans(shown.Clip.Segments); got != c.pieces {
				t.Fatalf("while the edge is dragged the clip is %s, want %s", got, c.pieces)
			}
			if !reflect.DeepEqual(shown.Clip.CropMarks, c.marks) {
				t.Errorf("while the edge is dragged the keyframes are %#v, want %#v", shown.Clip.CropMarks, c.marks)
			}
			if err := Reshape(fsys, nil, path, c.clip, g, editableTranscript(), 0.1, nil); err != nil {
				t.Fatal(err)
			}
			_, clips, err := LoadClips(fsys, path)
			if err != nil {
				t.Fatal(err)
			}
			clip, err := findIn(clips, c.clip, path)
			if err != nil {
				t.Fatal(err)
			}
			if got := spans(clip.Segments); got != c.pieces {
				t.Fatalf("the clip was saved as %s, want %s", got, c.pieces)
			}
			if !reflect.DeepEqual(clip.CropMarks, c.marks) {
				t.Errorf("once saved the keyframes are %#v, want %#v", clip.CropMarks, c.marks)
			}
		})
	}
}
