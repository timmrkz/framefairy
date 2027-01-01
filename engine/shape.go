package engine

import (
	"fmt"
	"math"
	"slices"
	"sort"

	"github.com/spf13/afero"

	"framefairy/engine/num"
	"framefairy/engine/runes"
	"framefairy/engine/timed"
)

// What a hand does to a clip on the clip timeline, and what it makes of the
// clip, see docs/WORDS.md. A gesture is worked out here and nowhere else:
// where a dragged edge lands, on a frame or on a word, how far it may go,
// where the playhead stands while it is dragged, and which pieces the clip
// is left with. ShapeClip answers while the hand moves and writes nothing.
// Reshape saves it. Both go through the same functions, so what is drawn is
// what is saved, and the interface keeps no rules of its own.

// Gesture is what the hand does.
type Gesture struct {
	// Kind is "trim", an edge of the clip; "cut", a part taken out; "move",
	// the edges of a cut moved; "join", a cut put back; or "restore", a part
	// taken out again exactly as it was before it was put back.
	Kind string `json:"kind"`
	// Edge is the edge a trim moves, "start" or "end", or "both", and the
	// edge of a cut a move moves, "from" or "to", or "" for both. The edge
	// that is not moved stays exactly where it is.
	Edge string `json:"edge"`
	// Index is the cut a move moves, counted from the first.
	Index int `json:"index"`
	// From and To are where the hand put things on the episode's clock: the
	// edge of a trim in From (both edges for "both"), the part of a cut, the
	// new edges of a moved cut, the moment of a cut put back in From.
	From float64 `json:"from"`
	To   float64 `json:"to"`
	// ToWords puts edges on words, the way the captions show them.
	// Otherwise they land on the frame.
	ToWords bool `json:"toWords"`
	// Frames are the episode's frames: their rate and where the first one
	// begins, SourceInfo.VideoStart. The app sets them from its own probe
	// of the episode. Every edge a gesture leaves lands on the start of a
	// frame, see PieceOnFrames. Without a rate edges are left where they
	// were put, to the millisecond.
	Frames SourceInfo `json:"-"`
}

// PieceView is one kept part of a clip as a gesture leaves it.
type PieceView struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	// Part counts the parts of the clip, the pieces that play straight on
	// from each other with no cut between them, from nought: pieces of one
	// part have the same, see partsOf.
	Part int `json:"part"`
	// Rotate is how far the piece is rotated, in degrees to the left, see
	// Segment.Rotate, which the clip timeline draws the rotate icon by.
	Rotate int `json:"rotate,omitempty"`
}

// partsOf is the part of each piece, a piece at a time from the first, by
// where each starts and ends: a piece that plays straight on from the one
// before is in its part, and one after a cut starts the next. Every view
// of a clip's pieces carries it, so the window reads parts and keeps no
// rule of where one ends.
func partsOf(n int, start, end func(i int) float64) []int {
	parts := make([]int, n)
	for i := 1; i < n; i++ {
		parts[i] = parts[i-1]
		if !piecesMeet(end(i-1), start(i)) {
			parts[i]++
		}
	}
	return parts
}

// pieceViews is the pieces of a clip as the window sees them, each with
// its part.
func pieceViews(segs []Segment) []PieceView {
	parts := partsOf(len(segs), func(i int) float64 { return segs[i].Start }, func(i int) float64 { return segs[i].End })
	views := make([]PieceView, 0, len(segs))
	for i, s := range segs {
		views = append(views, PieceView{Start: s.Start, End: s.End, Part: parts[i], Rotate: s.Rotate})
	}
	return views
}

// Shaped is what a gesture makes of a clip.
type Shaped struct {
	Pieces []PieceView `json:"pieces"`
	// Playhead is where the playhead goes while an edge is dragged, so the
	// video preview shows the frame the clip now starts or ends on. Below
	// nought it stays where it is.
	Playhead float64 `json:"playhead"`
	// Clip is the clip as the gesture leaves it, for its captions.
	Clip Clip `json:"-"`
}

// ShapeClip works out what a gesture makes of a clip of the plan s, as
// its video's Episode holds it, and writes nothing. It reads no file, so
// a drag reads none on each step of the hand.
func ShapeClip(s PlanSummary, clipID string, g Gesture, t *Transcript, keepPause float64, fonts *Fonts) (Shaped, error) {
	plan := s.plan
	clip, err := s.clip(clipID)
	if err != nil {
		return Shaped{}, err
	}
	change, playhead, err := g.change(clip, t, keepPause, fonts.Style(captionStyle(plan, clip)))
	if err != nil {
		return Shaped{}, err
	}
	clips, err := s.orderedClips()
	if err != nil {
		return Shaped{}, err
	}
	c, err := findClip(clips, clipID)
	if err != nil {
		return Shaped{}, err
	}
	c = cloneObject(c)
	out, err := checkedPieces(change, segmentObjects(c), rotationsOf(c), g.Frames)
	if err != nil {
		return Shaped{}, err
	}
	// The clip with the pieces under the hand is read the way LoadClips
	// reads it once saved, its crop, its turns and the keyframes it shows
	// and steers by, an edge or a cut carrying those it covers, see carry.
	// So the crop, the keyframes and the glides follow the hand, and are
	// what is saved. A clip read a second way here once sent each piece
	// with no crop of its own, and the crop jumped to the middle while an
	// edge was dragged.
	under, err := shapedClip(c, out)
	if err != nil {
		return Shaped{}, err
	}
	shaped := Shaped{Playhead: playhead, Clip: clip}
	shaped.Clip.Segments, shaped.Clip.CropMarks = under.Segments, under.CropMarks
	shaped.Pieces = pieceViews(shaped.Clip.Segments)
	return shaped, nil
}

// shapedClip is a clip of a plan being edited with these pieces in place
// of its own, read by readClip, the one reading of a clip there is.
func shapedClip(c *object, pieces []*object) (Clip, error) {
	entry, _ := plainOf(c).(map[string]any)
	list := make([]any, len(pieces))
	for i, p := range pieces {
		list[i] = plainOf(p)
	}
	entry[keySegments] = list
	clip, ok, err := readClip(entry, 1)
	if err == nil && !ok {
		err = renderErr("that would leave the clip with nothing in it")
	}
	return clip, err
}

// plainOf is a value of a plan being edited as parseClips reads one, its
// objects as maps.
func plainOf(v any) any {
	switch v := v.(type) {
	case *object:
		out := make(map[string]any, len(v.keys))
		for _, k := range v.keys {
			out[k] = plainOf(v.values[k])
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = plainOf(item)
		}
		return out
	}
	return v
}

// Reshape makes a gesture's change to a clip and saves it, the same change
// ShapeClip shows while the hand moves. The edit is recorded in rec.
func Reshape(fsys afero.Fs, rec *Records, planPath, clipID string, g Gesture, t *Transcript, keepPause float64, fonts *Fonts) error {
	plan, clip, err := planClip(fsys, planPath, clipID)
	if err != nil {
		return err
	}
	change, _, err := g.change(clip, t, keepPause, fonts.Style(captionStyle(plan, clip)))
	if err != nil {
		return err
	}
	return editPieces(fsys, rec, planPath, clipID, change, g.Frames)
}

// change is what a gesture does to a clip's pieces, with its edges where
// they land, and where the playhead goes while it is made. s is the
// clip's caption style, whose words the edges land on.
func (g Gesture) change(clip Clip, t *Transcript, keepPause float64, s Style) (
	pieceChange, float64, error) {
	t = t.Of(clip)
	if !num.IsFinite(g.From) || !num.IsFinite(g.To) {
		return nil, -1, renderErr("a gesture has to say where, in numbers")
	}
	if len(clip.Segments) == 0 {
		return nil, -1, renderErr("clip %s has no pieces", clip.ID)
	}
	// The words an edge lands on are the words the captions show, halves
	// of a hyphenated word and all, see ShowWords.
	stops := func(from, to float64) []timed.Cue {
		return ShowWords(t.WordsBetween(from-60, to+60), s, t.Language())
	}
	first := clip.Segments[0].Start
	last := clip.Segments[len(clip.Segments)-1].End
	switch g.Kind {
	case "trim":
		start, end := first, last
		// The words and the captions an edge lands on are read only near
		// the hand, see wordsAround and fromPause, so a step of the drag
		// costs the same for a clip of a minute and of an hour.
		var words, toWords []timed.Cue
		var goes []float64
		if g.ToWords {
			words = wordsNear(t, s, g.From)
			if g.Edge == "both" {
				toWords = wordsNear(t, s, g.To)
			}
			if g.Edge == "end" {
				goes = goesNear(clip, t, words, g.From, s)
			}
		}
		// A cut the edge has not passed stays in the clip as the edge
		// pushes it, see shovel, so the clip keeps a second besides the
		// cuts ahead of the edge. Holding the edge back can put a cut it
		// had passed ahead of it again, so it is held back until that
		// settles. Back inside a cut it pushes, the cut only gets wider and
		// the clip no longer, so it goes back out of it at once, see outOf.
		// It went back a fixed number of times before, and was refused
		// where that was too few.
		switch g.Edge {
		case "start":
			start = toward(first, g.From, g.landStart(words, g.From, keepPause))
			for {
				held := math.Min(start, end-MinClip-cutsAhead(clip.Segments, start, end, g.leastPiece(), true, g.frame()))
				if held == start {
					break
				}
				start = math.Min(held, outOf(clip.Segments, start, g.leastPiece(), true))
			}
		case "end":
			end = toward(last, g.From, g.landEnd(words, goes, g.From, keepPause))
			for {
				held := math.Max(end, start+MinClip+cutsAhead(clip.Segments, start, end, g.leastPiece(), false, g.frame()))
				if held == end {
					break
				}
				end = math.Max(held, outOf(clip.Segments, end, g.leastPiece(), false))
			}
			// Not past the end of the video, which is where the hand
			// goes when it pulls the last clip of a video out to the end.
			// A word or a second more than the clip has left there.
			if over := g.Frames.End(); over > 0 {
				end = math.Min(end, over)
			}
		case "both":
			start, end = g.landStart(words, g.From, keepPause), g.landEnd(toWords, nil, g.To, keepPause)
			if over := g.Frames.End(); over > 0 {
				end = math.Min(end, over)
			}
			if end-start < MinClip {
				return nil, -1, renderErr("a clip needs at least one second")
			}
		default:
			return nil, -1, renderErr("a clip has a start and an end, not %s", runes.Scrub(g.Edge, 20))
		}
		start, end = num.RoundTo(math.Max(0, start), 3), num.RoundTo(end, 3)
		playhead := -1.0
		var pushed []shoved
		if g.Edge != "both" {
			playhead = g.edgePlayhead(start, end, g.Edge == "start")
			pushed = shovel(clip.Segments, start, end, g.leastPiece(), g.Edge == "start")
		}
		return func(pieces []*object) ([]*object, error) {
			out, err := trimPieces(joinAt(pieces, clip.Rotations, pushed), clip.Rotations, start, end)
			for _, p := range pushed {
				if !p.gone {
					out = applyCut(out, p.from, p.to)
				}
			}
			return out, err
		}, playhead, nil

	case "cut", "restore":
		from, to := math.Min(g.From, g.To), math.Max(g.From, g.To)
		switch {
		case g.Kind == "restore":
			from, to = num.RoundTo(math.Max(0, from), 3), num.RoundTo(to, 3)
		case g.ToWords:
			from, to = snapCut(stops(from, to), nil, from, to, keepPause)
		default:
			var ok bool
			if from, to, ok = g.cutOnFrames(clip, from, to); !ok {
				return nil, -1, renderErr("there is no room for a cut there")
			}
		}
		if to-from < g.leastPiece()-1e-6 {
			return nil, -1, renderErr("a cut has to take out more than that")
		}
		return func(pieces []*object) ([]*object, error) {
			out := applyCut(pieces, from, to)
			if len(out) == len(pieces) && pieceSpan(out) >= pieceSpan(pieces) {
				return nil, renderErr("that cut falls outside the clip")
			}
			return out, nil
		}, -1, nil

	case "move":
		// A cut is a gap between two pieces. Two pieces that meet have
		// none, which is where a clip is parted at the edge of a rotated
		// part, and moving that edge would pull one over the other. That is
		// checked once, on the pieces the move is made to, below.
		i := g.Index
		if i < 0 || i+1 >= len(clip.Segments) {
			return nil, -1, renderErr("this clip has no cut number %d", i+1)
		}
		from, to := g.From, g.To
		var words []timed.Cue
		if g.ToWords {
			words = stops(from, to)
			// Where the captions go is read with this cut left out, the
			// way they go when the edge is dragged back over them.
			joined := clip
			joined.Segments = append(append([]Segment{}, clip.Segments[:i]...),
				Segment{Start: clip.Segments[i].Start, End: clip.Segments[i+1].End})
			joined.Segments = append(joined.Segments, clip.Segments[i+2:]...)
			from, to = snapCut(words, captionsGo(joined, t, s), from, to, keepPause)
		} else {
			from, to = g.onFrame(from), g.onFrame(to)
		}
		// A cut lives between the two pieces it parts, and neither may be
		// squeezed out of existence, so the edges are held inside them. On
		// frames a cut and a piece are a frame at least, or putting their
		// edges on frames closes them, at five frames a second where a frame
		// is longer than the least a cut may be.
		least := g.leastPiece()
		low := clip.Segments[i].Start + least
		high := clip.Segments[i+1].End - least
		// The clip keeps a second, as it does when an edge of it is trimmed,
		// so a cut takes out no more than the clip has to spare. Without
		// this the edge went on and the clip was refused under the hand.
		spare := math.Max(0, clip.Duration()-MinClip)
		// Moving one edge never moves the other. The other edge is where
		// it was, not put on a word too, and the edge moved stops at it
		// rather than pushing it along. Shift on the right edge of a cut
		// put the left one on a word as well, and Tim saw it jump.
		switch g.Edge {
		case "from":
			to = clip.Segments[i+1].Start
			from = toward(clip.Segments[i].End, g.From, from)
			low = math.Max(low, g.frameAfter(clip.Segments[i].End-spare))
			from = math.Min(math.Max(from, low), to-least)
		case "to":
			from = clip.Segments[i].End
			to = toward(clip.Segments[i+1].Start, g.To, to)
			high = math.Min(high, g.frameBefore(clip.Segments[i+1].Start+spare))
			to = math.Max(math.Min(to, high), from+least)
		case "":
			from = math.Min(math.Max(from, low), high-least)
			wide := clip.Segments[i+1].Start - clip.Segments[i].End + spare
			high = math.Min(high, g.frameBefore(from+wide))
			to = math.Max(math.Min(to, high), from+least)
		default:
			return nil, -1, renderErr("a cut has a from and a to edge, not %s", runes.Scrub(g.Edge, 20))
		}
		from, to = num.RoundTo(from, 3), num.RoundTo(to, 3)
		// The playhead goes with the edge moved, the way it goes with an
		// edge of the clip: the left edge of a cut ends the piece before
		// it, as the clip's end ends the clip, and the right edge starts
		// the piece after it, as the clip's start does. Both edges moved
		// at once leave it where it is, as a clip moved whole does.
		playhead := -1.0
		switch g.Edge {
		case "from":
			playhead = g.edgePlayhead(clip.Segments[i].Start, from, false)
		case "to":
			playhead = g.edgePlayhead(to, clip.Segments[i+1].End, true)
		}
		return func(pieces []*object) ([]*object, error) {
			if i+1 >= len(pieces) || number(pieces[i+1].values[keyStart]) <= number(pieces[i].values[keyEnd]) {
				return nil, renderErr("this clip has no cut number %d", i+1)
			}
			// An edge moved out over what the cut left out brings it back
			// framed the way the clip is, as putting the cut back does, so
			// a cut across the edge of a rotated part moved back over it
			// leaves that edge where it was.
			end, start := number(pieces[i].values[keyEnd]), number(pieces[i+1].values[keyStart])
			before := []*object{copyObject(pieces[i])}
			if from > end {
				before = meet(before, framedBack(end, from, pieces, clip.Rotations))
			}
			before[len(before)-1].set(keyEnd, from)
			after := []*object{copyObject(pieces[i+1])}
			if to < start {
				after = meet(framedBack(to, start, pieces, clip.Rotations), after)
			}
			after[0].set(keyStart, to)
			out := append(append([]*object{}, pieces[:i]...), before...)
			out = append(out, after...)
			return append(out, pieces[i+2:]...), nil
		}, playhead, nil

	case "join":
		// The part the cut left out comes back framed the way the clip
		// is, and pieces framed alike become one piece again.
		at := g.From
		return func(pieces []*object) ([]*object, error) {
			for i := 0; i+1 < len(pieces); i++ {
				end := number(pieces[i].values[keyEnd])
				next := number(pieces[i+1].values[keyStart])
				if at >= end && at <= next && next > end {
					back := meet(meet(pieces[i:i+1], framedBack(end, next, pieces, clip.Rotations)), pieces[i+1:i+2])
					out := append([]*object{}, pieces[:i]...)
					out = append(out, back...)
					return append(out, pieces[i+2:]...), nil
				}
			}
			return nil, renderErr("there is no cut at %s", num.Fixed(at, 2))
		}, -1, nil
	}
	return nil, -1, renderErr("there is no gesture called %s", runes.Scrub(g.Kind, 20))
}

// leastPiece is the least a piece of a clip or a cut holds: one frame,
// the smallest step there is, so a single frame can be taken out or
// left in, and MinCut when the frames are not known. It holds beside a
// cut whose edge is moved, between a cut and the edge of the clip that
// pushes it, and for a cut made. It was MinCut in whole frames, two at
// 25 frames a second, and Tim saw a cut pushed by the clip's edge go
// while several frames of it were left.
func (g Gesture) leastPiece() float64 {
	if frame := g.frame(); frame > 0 {
		return frame
	}
	return MinCut
}

// onFrame puts a moment on the start of the frame it means, the only place
// a video is cut, see PieceOnFrames.
func (g Gesture) onFrame(at float64) float64 {
	return g.Frames.FrameAt(at)
}

// frameAfter and frameBefore are the first frame at or after a moment and
// the last at or before it, the moment itself where the rate is not known.
func (g Gesture) frameAfter(at float64) float64 {
	f := g.onFrame(at)
	if f < at-1e-9 {
		f += g.frame()
	}
	return f
}

func (g Gesture) frameBefore(at float64) float64 {
	f := g.onFrame(at)
	if f > at+1e-9 {
		f -= g.frame()
	}
	return f
}

// frame is one frame of the episode in seconds, or nought where its rate
// is not known.
func (g Gesture) frame() float64 {
	if g.Frames.FPSNum <= 0 || g.Frames.FPSDen <= 0 {
		return 0
	}
	return 1 / g.Frames.FPS()
}

// landStart and landEnd are where a clip's first and last edge land: on the
// nearest word, a little before or after it, or on the frame.
func (g Gesture) landStart(words []timed.Cue, at, keepPause float64) float64 {
	if g.ToWords {
		return SnapStart(words, at, keepPause)
	}
	return math.Max(0, g.onFrame(at))
}

func (g Gesture) landEnd(words []timed.Cue, goes []float64, at, keepPause float64) float64 {
	if g.ToWords {
		return SnapEnd(words, goes, at, keepPause)
	}
	return g.onFrame(at)
}

// captionsGo is where the captions of a clip go off the screen, on the
// episode's clock: the ends of the blocks the clip timeline draws. An edge
// put on words stops there as well as at the words, because a caption
// stays up a little after its last word and its block shows that. An edge
// that only knew the words went past the end of the block Tim was looking
// at, into it, and the block shrank under the edge. Only an end inside a
// piece is one: a caption a cut cuts short goes where the cut is. s is the
// clip's caption style.
func captionsGo(clip Clip, t *Transcript, s Style) []float64 {
	var ends []float64
	for _, c := range ClipCaptions(clip, t, s) {
		at := EpisodeTime(clip, c.End)
		for _, p := range clip.Segments {
			if at > p.Start && at < p.End {
				ends = append(ends, num.RoundTo(at, 3))
				break
			}
		}
	}
	return ends
}

// landingReach is how far from the hand, in seconds of the episode, the
// words and the captions an edge lands on are read. An edge lands on the
// word nearest the hand, see SnapStart and SnapEnd, and on where a caption
// goes when that is nearer still, so once a word is this near, nothing
// further away can be where it lands. A step of a drag read every word of
// the clip and laid out all of its captions, so it took longer the longer
// the clip was, and Tim found dragging the end of a long clip slow.
const landingReach = 30.0

// wordsNear are the words, as the captions show them in the style s, that
// an edge the hand has at can land on, see wordsAround.
func wordsNear(t *Transcript, s Style, at float64) []timed.Cue {
	return ShowWords(wordsAround(t.Words, at), s, t.Language())
}

// goesNear are where the captions of clip go near an end the hand has
// at, see captionsGo and fromPause. An end lands where a caption goes
// only when that is nearer the hand than the end of the nearest of words,
// the words it can land on, see SnapEnd, so the captions are laid out
// from the pause before that far back.
func goesNear(clip Clip, t *Transcript, words []timed.Cue, at float64, s Style) []float64 {
	near := math.Inf(1)
	for _, w := range words {
		near = math.Min(near, math.Abs(w.End-at))
	}
	clip = runOn(clip, at)
	if !math.IsInf(near, 1) {
		clip = fromPause(clip, t.Words, at-near-1)
	}
	return captionsGo(clip, t, s)
}

// wordsAround are the words within landingReach of at, and the one more
// on either side that SnapStart and SnapEnd look at beside the nearest.
// With no word that near, the nearest may be anywhere, so they are all
// the words there are. words are in the order they are said.
func wordsAround(words []timed.Cue, at float64) []timed.Cue {
	lo := sort.Search(len(words), func(i int) bool { return words[i].End > at-landingReach })
	hi := sort.Search(len(words), func(i int) bool { return words[i].Start >= at+landingReach })
	if lo >= hi {
		return words
	}
	return words[max(lo-1, 0):min(hi+1, len(words))]
}

// fromPause is clip from the middle of the last pause before at that is
// long enough to part two captions, captionPause, where the captions
// start afresh, see Captions. Only a caption too short to stand alone,
// minCaption, rides on over such a pause with the caption before it, and
// it ends where its words end either way, so where the captions after the
// pause go is the same whatever comes before it. A clip with no such
// pause in it before at is the whole clip.
// words are the clip's words in the order they are said.
func fromPause(clip Clip, words []timed.Cue, at float64) Clip {
	from := pauseBefore(words, at)
	var out []Segment
	for _, p := range clip.Segments {
		if p.End > from {
			p.Start = math.Max(p.Start, from)
			out = append(out, p)
		}
	}
	if len(out) == 0 || from <= clip.Segments[0].Start {
		return clip
	}
	clip.Segments = out
	return clip
}

// pauseBefore is the middle of the last pause before at long enough to
// part two captions, see fromPause, or no time at all when there is none.
// The pause is wholly before at: the word after it begins by at. words are
// in the order they are said.
func pauseBefore(words []timed.Cue, at float64) float64 {
	k := sort.Search(len(words), func(i int) bool { return words[i].Start > at }) - 2
	for ; k >= 0 && k+1 < len(words); k-- {
		if words[k+1].Start-words[k].End >= captionPause {
			return (words[k].End + words[k+1].Start) / 2
		}
	}
	return math.Inf(-1)
}

// runOn is a clip as it would be with its end dragged out past at, a
// minute on, so the captions around at go where they would with nothing
// after them cut.
func runOn(clip Clip, at float64) Clip {
	var out []Segment
	for _, s := range clip.Segments {
		if len(out) == 0 || s.Start < at {
			out = append(out, s)
		}
	}
	out[len(out)-1].End = math.Max(out[len(out)-1].End, at) + 60
	clip.Segments = out
	return clip
}

// shoved is a cut an edge of the clip pushed: where it was, was and
// wasTo, and where it is now, from and to, its near edge pushed in and
// its far edge where it was. A cut pushed until too little of it is left
// is gone, and what it took out plays.
type shoved struct {
	was, wasTo, from, to float64
	gone                 bool
}

// shovel is the cut an edge of the clip pushes into, like a snow shovel:
// a start dragged in toward a cut pushes the cut's near edge ahead of it,
// with least of the clip kept between them, so the edge and the cut stay
// apart and each can be dragged. The cut's far edge stays where it is, so
// the cut gets narrower as the edge goes in, and once less than least of
// it is left it is gone: the edge goes on into what it took out, and a
// cut it has gone past goes with the part trimmed off. An end does the
// same the other way. A drag back puts the cut back as it was, since every
// step of a drag starts from the clip as it was saved. The edge used to
// take the cut away at once, and its rest played again, and Tim, whose
// finger was still at the cut's edge, saw the clip's edge jump past it.
// Then the cut kept its width and was pushed whole, its far edge too, and
// Tim saw it carried across the video, which made no sense.
//
// Only the edge dragged pushes, and only once it has moved in. A press
// that moves nothing, or a drag outward, leaves every cut where it is,
// however little of the clip lies before it.
func shovel(pieces []Segment, start, end, least float64, fromStart bool) []shoved {
	if len(pieces) == 0 {
		return nil
	}
	in := (fromStart && start > pieces[0].Start) || (!fromStart && end < pieces[len(pieces)-1].End)
	if !in {
		return nil
	}
	var pushed []shoved
	for i := 1; i < len(pieces); i++ {
		c := shoved{was: pieces[i-1].End, wasTo: pieces[i].Start}
		if c.wasTo <= c.was {
			continue
		}
		c.from, c.to = c.was, c.wasTo
		if at := start + least; fromStart && c.wasTo > start && c.from < at {
			c.from = at
		}
		if at := end - least; !fromStart && c.was < end && c.to > at {
			c.to = at
		}
		if c.from == c.was && c.to == c.wasTo {
			continue
		}
		// Too little of it is left to be a cut: the edge has passed all
		// but least of it, and what it took out plays. A frame is the
		// least, so a cut a frame wide stays a cut.
		c.gone = c.to-c.from < least-1e-9
		c.from, c.to = num.RoundTo(c.from, 3), num.RoundTo(c.to, 3)
		pushed = append(pushed, c)
	}
	return pushed
}

// cutsAhead is how much of the clip the cuts ahead of the edge dragged
// take out, start for a start and end for an end, as narrow as the edge
// has pushed them, see shovel, with a frame for each, since the pieces
// beside them are put on frames as they are saved. A cut the edge has
// passed, or pushed until it is gone, takes nothing out. Counted at its
// full width, a cut the edge pushes held a start back before it while
// the hand went on, where the part after the cut was short, until the
// hand had passed the cut and the edge jumped.
func cutsAhead(pieces []Segment, start, end, least float64, fromStart bool, frame float64) float64 {
	pushed := shovel(pieces, start, end, least, fromStart)
	var w float64
	for i := 1; i < len(pieces); i++ {
		from, to := pieces[i-1].End, pieces[i].Start
		if to <= from || (fromStart && to <= start) || (!fromStart && from >= end) {
			continue
		}
		if k := slices.IndexFunc(pushed, func(c shoved) bool { return c.was == from && c.wasTo == to }); k >= 0 {
			if pushed[k].gone {
				continue
			}
			from, to = pushed[k].from, pushed[k].to
		}
		w += to - from + frame
	}
	return w
}

// outOf is where a clip's edge at a moment inside a cut goes back to when
// the clip is too short there: the last place before the cut, with least of
// the clip kept beside it. The cut gets narrower by all the edge goes into
// it, so the clip is as long anywhere in the cut. An edge in no cut stays.
func outOf(pieces []Segment, at, least float64, start bool) float64 {
	for i := 1; i < len(pieces); i++ {
		from, to := pieces[i-1].End, pieces[i].Start
		if at <= from-least || at >= to+least || to <= from {
			continue
		}
		if start && at < to {
			return from - least
		}
		if !start && at > from {
			return to + least
		}
	}
	return at
}

// joinAt puts back what the cuts an edge pushes took out where they were,
// framed the way the clip is, the way a join does, so they can be cut
// again where the edge pushed them.
func joinAt(pieces []*object, spans []Rotation, pushed []shoved) []*object {
	if len(pushed) == 0 {
		return pieces
	}
	out := make([]*object, 0, len(pieces))
	for _, seg := range pieces {
		if len(out) > 0 {
			end, next := number(out[len(out)-1].values[keyEnd]), number(seg.values[keyStart])
			if slices.ContainsFunc(pushed, func(c shoved) bool { return c.was == end && c.wasTo == next }) {
				back := meet(meet(out[len(out)-1:], framedBack(end, next, pieces, spans)), []*object{seg})
				out = append(out[:len(out)-1], back...)
				continue
			}
		}
		out = append(out, seg)
	}
	return out
}

// toward is where an edge that stood at was lands, when the hand is at hand
// and the rule it is put on, a word or a frame, puts it at landed: there,
// when that is the way the hand went, and otherwise where it stood. The
// nearest word can be behind the edge, and an edge that went there went
// against the hand. Tim pressed a cut's left edge with shift, moved right,
// and it jumped left first. So it stays until the hand is nearer a place
// ahead of it than where it stood, and a press, the hand where the edge
// is, moves nothing.
func toward(was, hand, landed float64) float64 {
	if (landed-was)*(hand-was) > 0 {
		return landed
	}
	return was
}

// edgePlayhead is where the playhead stands while an edge is dragged, an
// edge of the clip or of a cut. start and end are the kept part the edge
// bounds, the whole clip for a trim and the piece beside it for a cut, and
// opens says the edge is the part's start, the clip's start or a cut's
// right edge, rather than its end. It is the frame at the edge, on words
// as on frames: the part's first frame, or its last, a frame before the
// end, because the end is where the part is already over. So the playhead
// is in line with the edge the whole drag. With shift it used to stand
// inside the word the edge landed on, a pause away from the edge, and
// Tim saw it leave the cut's edge and land in a caption on the far side
// of the cut. The part is put on frames first, the way the pieces are
// as the gesture lands, see PieceOnFrames: an edge put on a word lies
// between frames until then, and the playhead stood up to half a frame
// from the edge drawn.
func (g Gesture) edgePlayhead(start, end float64, opens bool) float64 {
	up := g.Frames.EdgePlayheads(start, end)
	if opens {
		return up[0]
	}
	return up[1]
}

// Places is where the playhead is on a clip of these pieces, for the
// window to look a moment up in: on the clip from the first moment, at
// its end from the second, and off it again from the third. Those are
// where the frame the clip opens with begins to hold, where its last
// frame does, the frame a play of it stops on, and where the frame after
// that does, see framewire.Grid.From. With no frames known, where the
// playhead stands for its edges, and its end.
func (s SourceInfo) Places(pieces []SegmentView) [3]float64 {
	if len(pieces) == 0 {
		return [3]float64{}
	}
	last := pieces[len(pieces)-1]
	opens := s.EdgePlayheads(pieces[0].Start, pieces[0].End)[0]
	closes := s.EdgePlayheads(last.Start, last.End)[1]
	g := s.Grid()
	if !g.Valid() {
		return [3]float64{opens, closes, last.End}
	}
	// From the first frame of the video, which holds every moment before
	// it, as early as anything the window has.
	from := func(r int) float64 { return math.Max(g.From(r), -1) }
	first, end := g.Holding(opens), g.Holding(closes)
	return [3]float64{from(first), from(end), from(end + 1)}
}

// EdgePlayheads is where the playhead stands for each edge of a piece, put
// on frames first, see edgePlayhead: on the frame it opens with, and on
// its last frame, before the frame it closes on.
func (s SourceInfo) EdgePlayheads(start, end float64) [2]float64 {
	start, end = s.PieceOnFrames(start, end)
	frame := 1.0 / 30
	if s.FPSNum > 0 && s.FPSDen > 0 {
		frame = 1 / s.FPS()
	}
	return [2]float64{start, math.Max(end-frame, start)}
}

// cutOnFrames is where a cut put on frames goes. It is centred where it
// was put, both edges land on frames and it is a whole number of frames
// wide, rounded up, never narrower than the least a cut may be, a frame,
// see leastPiece. Rounding the two ends on their own brings them closer
// than they were asked to be.
// A cut in one piece stays inside it, with room left on both sides,
// because a piece squeezed to nothing is a clip that cannot be rendered,
// and it says so when there is no room for it. A cut drawn across into
// another piece takes from both.
func (g Gesture) cutOnFrames(clip Clip, from, to float64) (float64, float64, bool) {
	least := g.leastPiece()
	width := math.Max(to-from, least)
	if frame := g.frame(); frame > 0 {
		width = math.Ceil(width/frame-1e-9) * frame
	}
	mid := (from + to) / 2
	a := g.onFrame(mid - width/2)
	b := a + width
	// Whether a moment lies in a piece other than the one numbered.
	inOther := func(at float64, skip int) bool {
		for j, p := range clip.Segments {
			if j != skip && at >= p.Start && at <= p.End {
				return true
			}
		}
		return false
	}
	for i, p := range clip.Segments {
		if mid < p.Start || mid >= p.End {
			continue
		}
		// A cut drawn across into another piece takes from both, and is
		// not held inside one.
		if inOther(from, i) || inOther(to, i) {
			break
		}
		// The room keeps a little of the piece either side, on frames, so
		// the pieces left end on a frame and are not grown to one, which
		// pushed a sliver over the start of the next piece.
		low, high := g.frameAfter(p.Start+least), g.frameBefore(p.End-least)
		if high-low < least-1e-9 {
			return 0, 0, false
		}
		width = math.Min(width, high-low)
		if a < low {
			a = low
		}
		b = a + width
		if b > high {
			b = high
			a = math.Max(b-width, low)
		}
		break
	}
	if b-a < least-1e-9 {
		return 0, 0, false
	}
	return num.RoundTo(a, 3), num.RoundTo(b, 3), true
}

// trimPieces gives a clip's pieces with its first and last edge moved.
// Pieces left outside go, and the first and last piece keep their framing.
// An edge moved out over what the clip had left out puts it back framed the
// way the clip is, see framedBack. Edges that hold none of the old pieces
// are framed the same way.
func trimPieces(pieces []*object, spans []Rotation, start, end float64) ([]*object, error) {
	var kept []*object
	for _, seg := range pieces {
		if number(seg.values[keyEnd]) <= start || number(seg.values[keyStart]) >= end {
			continue
		}
		kept = append(kept, seg)
	}
	if len(kept) == 0 {
		kept = framedBack(start, end, pieces, spans)
	} else {
		first := number(kept[0].values[keyStart])
		last := number(kept[len(kept)-1].values[keyEnd])
		kept = meet(meet(framedBack(start, first, pieces, spans), kept), framedBack(last, end, pieces, spans))
	}
	if len(kept) == 0 {
		var nearest *object
		for _, seg := range pieces {
			if nearest == nil || math.Abs(number(seg.values[keyStart])-start) <
				math.Abs(number(nearest.values[keyStart])-start) {
				nearest = seg
			}
		}
		if nearest == nil {
			return nil, renderErr("the clip has no pieces")
		}
		kept = []*object{nearest}
	}
	out := make([]*object, len(kept))
	for i, seg := range kept {
		out[i] = copyObject(seg)
	}
	out[0].set(keyStart, start)
	out[len(out)-1].set(keyEnd, end)
	return out, nil
}

// framedBack is the piece that brings back the part of the episode from
// from to to, which the clip leaves out, framed the way the clip is: like a
// piece of the clip turned the way the part's start is, so a crop placed by
// hand comes back with it. Where no piece is turned that way, it is framed
// like the first piece as filmed, and partedAtTurns parts it where a turn
// starts or ends inside it.
func framedBack(from, to float64, pieces []*object, spans []Rotation) []*object {
	from, to = num.RoundTo(from, 3), num.RoundTo(to, 3)
	if to <= from || len(pieces) == 0 {
		return nil
	}
	turn := RotationAt(spans, from)
	like, turned := pieces[0], false
	for _, seg := range pieces {
		if rotationOf(seg, spans) == turn {
			like, turned = seg, true
			break
		}
	}
	piece := copyObject(like)
	if !turned {
		piece.remove(keyCropXTurned)
	}
	piece.set(keyStart, from)
	piece.set(keyEnd, to)
	return []*object{piece}
}

// meet is two runs of pieces one after the other, with the last of the
// first and the first of the second made one piece when they meet and are
// framed the same, which a cut had parted. Two pieces that meet framed
// differently, either side of the edge of a rotated part, stay two.
func meet(a, b []*object) []*object {
	out := append([]*object{}, a...)
	if len(a) == 0 || len(b) == 0 {
		return append(out, b...)
	}
	last, next := a[len(a)-1], b[0]
	if number(next.values[keyStart]) > number(last.values[keyEnd]) || !sameFraming(last, next) {
		return append(out, b...)
	}
	one := copyObject(last)
	one.set(keyEnd, next.values[keyEnd])
	out[len(out)-1] = one
	return append(out, b[1:]...)
}

// sameFraming says whether two pieces are framed alike: the same crop, and
// the same automatic crop behind it, or alike in the keys named.
func sameFraming(a, b *object, keys ...string) bool {
	if len(keys) == 0 {
		keys = []string{keyCropX, keyCropXAuto, keyCropXTurned}
	}
	for _, key := range keys {
		x, okA := a.get(key)
		y, okB := b.get(key)
		if okA != okB || fmt.Sprint(x) != fmt.Sprint(y) {
			return false
		}
	}
	return true
}
