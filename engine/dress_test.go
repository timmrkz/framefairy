package engine

import (
	"math"
	"testing"
)

// The video preview draws over each frame the crop the render crops that
// frame by, so the dress of every frame of a piece steered by keyframes,
// switching and gliding, is where the render has the crop.
func TestADressedFrameHasTheCropTheRenderCropsBy(t *testing.T) {
	t.Parallel()
	source := SourceInfo{Width: 480, Height: 270, FPSNum: 25, FPSDen: 1}
	pieces := []SegmentView{{Start: 0.4, End: 3.0, CropX: intPtr(50)}}
	marks := []CropMarkView{{At: 0.2, X: 10}, {At: 0.8, X: 0}, {At: 1.6, X: 328}, {At: 2.0, X: 100, Glide: true}, {At: 2.6, X: 300, Glide: true}}
	track := source.trackOf(pieces, marks)
	run := track.runOf(0, 152, 480)
	for k := int64(10); k < 75; k++ {
		at := source.keptAt(k)
		d := source.Dress(pieces, nil, marks, at, 1080, 1920)
		if !d.In || !d.Clip || d.Piece != 0 || d.CropWidth != 152 || d.Width != 480 || d.Height != 270 {
			t.Fatalf("frame %d at %.3f s is dressed %+v", k, at, d)
		}
		if render := run.at(track.onPiece(0, k)); math.Abs(d.Left-render) > 0.005 {
			t.Errorf("frame %d is dressed with the crop at %v, the render crops at %v", k, d.Left, render)
		}
		if !d.Moved {
			t.Errorf("frame %d of a piece keyframes steer is dressed as not moved", k)
		}
	}
}

// The crop frame is moved only on a frame whose crop stands elsewhere
// than where the app places it. A piece with a switch keyframe halfway
// stands where the app put it until the keyframe, even once a person
// placed it there by hand, and only from the keyframe on is it moved. The
// user saw the arrow that brings the crop back offered where it changed
// nothing, on the first half of such a clip.
func TestOnlyAFrameWhoseCropIsNotWhereTheAppPutItIsMoved(t *testing.T) {
	t.Parallel()
	source := SourceInfo{Width: 480, Height: 270, FPSNum: 25, FPSDen: 1}
	auto := SegmentView{Start: 0, End: 2, CropX: intPtr(50), Auto: intPtr(50)}
	again := auto
	again.Moved = true
	byHand := auto
	byHand.Moved, byHand.CropX = true, intPtr(120)
	away, onAuto := []CropMarkView{{At: 1, X: 300}}, []CropMarkView{{At: 1, X: 50}}
	for _, c := range []struct {
		name  string
		view  SegmentView
		marks []CropMarkView
		at    float64
		moved bool
	}{
		{"before the keyframe", auto, away, 0.2, false},
		{"on the frame before the keyframe", auto, away, 0.96, false},
		{"on the keyframe", auto, away, 1, true},
		{"after the keyframe", auto, away, 1.6, true},
		{"placed by hand where the app put it", again, away, 0.2, false},
		{"placed by hand elsewhere", byHand, away, 0.2, true},
		{"after a keyframe where the app put it", auto, onAuto, 1.6, false},
	} {
		d := source.Dress([]SegmentView{c.view}, nil, c.marks, c.at, 1080, 1920)
		if d.Moved != c.moved || d.Auto != 50 {
			t.Errorf("%s, at %.2f s, the crop at %v and the app's at %v is moved %v, want %v at 50", c.name, c.at, d.Left, d.Auto, d.Moved, c.moved)
		}
	}
}

// A frame says which keyframe holds its crop, where a drag on that
// keyframe would place the crop it shows: a switch keyframe from its own
// frame to the next keyframe, and a circle that ends a glide after it.
// Before the first keyframe the piece's own crop holds the frame, and
// while the crop glides nothing does.
func TestAFrameSaysWhichKeyframeHoldsItsCrop(t *testing.T) {
	t.Parallel()
	source := SourceInfo{Width: 480, Height: 270, FPSNum: 25, FPSDen: 1}
	marks := []CropMarkView{{At: 1, X: 300}, {At: 2, X: 100, Glide: true, Opens: true}, {At: 3, X: 200, Glide: true}}
	piece := SegmentView{Start: 0, End: 4, CropX: intPtr(50), Auto: intPtr(50)}
	for _, c := range []struct {
		at       float64
		held     bool
		keyframe float64
	}{
		{0.5, false, 0},
		{1, true, 1},
		{1.6, true, 1},
		{2.5, false, 0},
		{3, true, 3},
		{3.6, true, 3},
	} {
		d := source.Dress([]SegmentView{piece}, nil, marks, c.at, 1080, 1920)
		if d.Held != c.held || d.Keyframe != c.keyframe {
			t.Errorf("at %.1f s the crop is held %v by the keyframe at %v, want %v at %v", c.at, d.Held, d.Keyframe, c.held, c.keyframe)
		}
	}
}

// A frame after a cut names the keyframe before the cut as the one that
// holds its crop, on that keyframe's own moment, where a drag reaches it.
// The user saw no crop arrow after a cut.
func TestAFrameAfterACutSaysTheKeyframeBeforeItHoldsItsCrop(t *testing.T) {
	t.Parallel()
	source := SourceInfo{Width: 480, Height: 270, FPSNum: 25, FPSDen: 1}
	pieces := []SegmentView{{Start: 10, End: 14, CropX: intPtr(40), Auto: intPtr(40)}, {Start: 14.5, End: 16, CropX: intPtr(40), Auto: intPtr(40)}}
	d := source.Dress(pieces, nil, []CropMarkView{{At: 12, X: 300}}, 15, 1080, 1920)
	if !d.Held || d.Keyframe != 12 || d.Left != 300 {
		t.Errorf("after the cut the crop at %v is held %v by the keyframe at %v, want the one at 12", d.Left, d.Held, d.Keyframe)
	}
}

// The video preview dresses every frame with the crop the render crops it
// by, also where the clip's end carries a keyframe onto a last frame that
// holds a keyframe of the picture turned another way: the one the end
// carries gives way there, as the clip timeline shows. The render built
// its crop from the clip's keyframes, the video preview from what the
// window is sent, and the two once differed there, found by the review.
func TestTheVideoPreviewAndTheRenderCropAlikeWhereTheEndCarriesAKeyframe(t *testing.T) {
	t.Parallel()
	source := SourceInfo{Width: 1920, Height: 1080, FPSNum: 25, FPSDen: 1}
	pieces := SegmentViews([]Segment{{Start: 0, End: 10, CropX: intPtr(400)}, {Start: 10, End: 20, Rotate: 90}})
	marks := CropMarkViews([]CropMark{{At: 2, X: 400, Glide: true}, {At: 19.96, X: 200, Turn: 90}, {At: 20, X: 1200, Glide: true, Last: true}})
	render := source.trackOf(pieces, marks).runOf(0, 608, 1920)
	for k := range int64(250) {
		d := source.Dress(pieces, nil, source.MarksOnFrames(marks), source.keptAt(k), 1080, 1920)
		if want := stepEdge(render.at(k)); d.Left != want {
			t.Fatalf("on frame %d the video preview crops at %v, the render at %v", k, d.Left, want)
		}
		if d.Left != 400 {
			t.Fatalf("on frame %d the crop glides to %v, into a keyframe that gave way", k, d.Left)
		}
	}
}

// A frame of a cut, or from outside the clip, shows the crop of the piece
// nearest to it, as that piece's own frame next to it has it, and says no
// piece holds it. A cut inside the clip is still the clip's, for its
// captions.
func TestAFrameOfACutIsDressedWithTheNearestPiecesCrop(t *testing.T) {
	t.Parallel()
	source := SourceInfo{Width: 480, Height: 270, FPSNum: 25, FPSDen: 1}
	first := SegmentView{Start: 0, End: 1, CropX: intPtr(20)}
	second := SegmentView{Start: 2, End: 3, CropX: intPtr(200)}
	pieces := []SegmentView{first, second}
	marks := []CropMarkView{{At: 2, X: 100}, {At: 2.5, X: 300}}
	for _, c := range []struct {
		at    float64
		piece int
		left  float64
		clip  bool
	}{
		{1.2, 0, 20, true},
		{1.8, 1, 100, true},
		{3.4, 1, 300, false},
	} {
		d := source.Dress(pieces, nil, marks, c.at, 1080, 1920)
		if d.In || d.Piece != c.piece || d.Left != c.left || d.Clip != c.clip {
			t.Errorf("the frame at %.1f s is dressed %+v, not piece %d with the crop at %v, in the clip %v", c.at, d, c.piece, c.left, c.clip)
		}
	}
}

// A piece whose edges lie inside frames holds the frame its start falls
// in and the one its end falls in, which the video preview shows for
// those moments, and the crop frame stands over them.
func TestAPieceHoldsTheFramesItsEdgesFallIn(t *testing.T) {
	t.Parallel()
	source := SourceInfo{Width: 480, Height: 270, FPSNum: 25, FPSDen: 1}
	pieces := []SegmentView{{Start: 1.01, End: 2.01}, {Start: 3, End: 4}}
	for _, c := range []struct {
		at float64
		in bool
	}{{0.96, false}, {1, true}, {1.5, true}, {2, true}, {2.04, false}, {2.96, false}, {3, true}, {3.96, true}, {4, false}} {
		if d := source.Dress(pieces, nil, nil, c.at, 1080, 1920); d.In != c.in {
			t.Errorf("the frame at %.2f s is held by a piece %v, want %v", c.at, d.In, c.in)
		}
	}
}

// A frame in a stretch a person rotated is turned, the picture is as large
// as it stands turned, and the crop is cut out of it.
func TestARotatedFrameIsDressedTurned(t *testing.T) {
	t.Parallel()
	source := SourceInfo{Width: 1920, Height: 1080, FPSNum: 25, FPSDen: 1}
	pieces := []SegmentView{{Start: 0, End: 2}, {Start: 2, End: 4, Rotate: 90}}
	turns := []Rotation{{From: 2, To: math.Inf(1), Deg: 90}}
	upright := source.Dress(pieces, turns, nil, 1, 1080, 1920)
	turned := source.Dress(pieces, turns, nil, 3, 1080, 1920)
	if upright.Turn != 0 || upright.Width != 1920 || upright.CropWidth != 608 {
		t.Errorf("a frame before the rotated stretch is dressed %+v", upright)
	}
	if turned.Turn != 90 || turned.Width != 1080 || turned.Height != 1920 || turned.CropWidth != 1080 {
		t.Errorf("a frame of the rotated stretch is dressed %+v", turned)
	}
}

// The keyframe on a frame comes with its dress, and a drag may place the
// crop only on a keyframe that does not open a glide, or in a piece no
// keyframe steers, one turned another way than every keyframe was
// placed, the way the engine takes a crop.
func TestADressSaysTheKeyframeOnItsFrameAndWhetherTheCropMoves(t *testing.T) {
	t.Parallel()
	source := SourceInfo{Width: 480, Height: 270, FPSNum: 25, FPSDen: 1}
	marks := []CropMarkView{{At: 1.2, X: 40}, {At: 1.6, X: 300, Glide: true, Opens: true}}
	steered := SegmentView{Start: 1, End: 2, CropX: intPtr(50)}
	free := SegmentView{Start: 3, End: 4, CropX: intPtr(50), Rotate: 90}
	pieces := []SegmentView{steered, free}
	turns := []Rotation{{From: 3, To: math.Inf(1), Deg: 90}}
	for _, c := range []struct {
		at      float64
		mark    float64
		movable bool
	}{
		{1.2, 1.2, true},
		{1.22, 1.2, true},
		{1.4, -1, false},
		{1.6, 1.6, false},
		{3.5, -1, true},
	} {
		d := source.Dress(pieces, turns, marks, c.at, 1080, 1920)
		got := -1.0
		if d.Mark != nil {
			got = d.Mark.At
		}
		if got != c.mark || d.Movable != c.movable {
			t.Errorf("the frame at %.2f s has the keyframe at %v and movable %v, not %v and %v", c.at, got, d.Movable, c.mark, c.movable)
		}
	}
}

// A dress says the stretch of frames around its frame dressed alike, so
// the video preview can dress a frame of it whose own dress is on its
// way: a part turned ends it, a cut ends it, and a keyframe stands alone.
func TestADressSaysTheFramesDressedAlike(t *testing.T) {
	t.Parallel()
	source := SourceInfo{Width: 1920, Height: 1080, FPSNum: 25, FPSDen: 1}
	pieces := []SegmentView{{Start: 0, End: 2}, {Start: 2, End: 4, Rotate: 90}, {Start: 5, End: 30, CropX: intPtr(100)}}
	turns := []Rotation{{From: 2, To: 4, Deg: 90}}
	marks := []CropMarkView{{At: 6, X: 400}}
	for _, c := range []struct {
		at, from, to float64
	}{
		{1, 0, 2},
		{2.4, 2, 4},
		{4.4, 4, 4.52},
		{5.2, 5, 6},
		{6, 6, 6.04},
		{7, 6.04, 12.04},
	} {
		d := source.Dress(pieces, turns, marks, c.at, 1080, 1920)
		if math.Abs(d.From-c.from) > 1e-9 || math.Abs(d.To-c.to) > 1e-9 {
			t.Errorf("the frame at %v s is dressed alike from %v to %v, want %v to %v", c.at, d.From, d.To, c.from, c.to)
		}
	}
}

// How long a frame takes to dress, with the stretch of frames dressed
// alike around it, in a clip of three pieces with keyframes.
func BenchmarkADress(b *testing.B) {
	source := SourceInfo{Width: 1920, Height: 1080, FPSNum: 25, FPSDen: 1}
	marks := []CropMarkView{{At: 6, X: 400}, {At: 9, X: 100, Glide: true}, {At: 20, X: 700}}
	pieces := []SegmentView{{Start: 0, End: 2}, {Start: 2, End: 4, Rotate: 90}, {Start: 5, End: 30, CropX: intPtr(100)}}
	turns := []Rotation{{From: 2, To: 4, Deg: 90}}
	for b.Loop() {
		source.Dress(pieces, turns, marks, 14, 1080, 1920)
	}
}
