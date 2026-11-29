package engine

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/afero"

	"framefairy/engine/runlog"
)

// framedPlan is a plan of one clip of 30 s in six pieces, four cuts
// between them and a part turned a quarter, with forty keyframes, every
// fourth a pair of circles, some in the cuts, the way a clip a person
// framed by hand over a camera switch at every sentence looks.
func framedPlan() []byte {
	pieces := []string{
		`{"start": 100.0, "end": 104.0, "crop_x": 420, "crop_x_auto": 420}`,
		`{"start": 105.0, "end": 109.0, "crop_x": 420, "crop_x_auto": 420}`,
		`{"start": 109.0, "end": 112.0, "crop_x": 420, "crop_x_auto": 420, "crop_x_turned": 200}`,
		`{"start": 113.5, "end": 120.0, "crop_x": 420, "crop_x_auto": 420}`,
		`{"start": 121.0, "end": 126.0, "crop_x": 420, "crop_x_auto": 420}`,
		`{"start": 127.0, "end": 135.0, "crop_x": 420, "crop_x_auto": 420}`,
	}
	var marks []string
	for i := range 40 {
		at := 100.1 + float64(i)*0.86
		turn := 0
		if at >= 109 && at < 112 {
			turn = 90
		}
		marks = append(marks, fmt.Sprintf(`{"at": %.3f, "x": %d, "turn": %d, "glide": %t}`, at, 100+(i*137)%1100, turn, i%4 >= 2))
	}
	return []byte(`{"source": "ep.mp4", "plan_id": "p1", "clips": [{"id": "01", "slug": "framed", "title": "Framed",
	  "rotations": [{"from": 109.0, "to": 112.0, "deg": 90}],
	  "segments": [` + strings.Join(pieces, ",") + `],
	  "crop_marks": [` + strings.Join(marks, ",") + `]}]}`)
}

// framedSource is the video framedPlan is cut from, 1920 by 1080 at 25
// frames a second.
var framedSource = SourceInfo{Width: 1920, Height: 1080, FPSNum: 25, FPSDen: 1}

func framedClip(b *testing.B) Clip {
	_, clips, err := parseClips(framedPlan())
	if err != nil || len(clips) != 1 {
		b.Fatalf("the plan reads as %d clips: %v", len(clips), err)
	}
	return clips[0]
}

// What reading a clip framed with keyframes over its cuts costs, which
// every state of a video sent to the window and every render takes.
func BenchmarkReadingAClipFramedOverItsCuts(b *testing.B) {
	data := framedPlan()
	for b.Loop() {
		if _, _, err := parseClips(data); err != nil {
			b.Fatal(err)
		}
	}
}

// What dressing a frame of the last piece of a clip framed over its cuts
// costs, with the stretch of frames dressed alike around it, which the
// video preview asks for each frame it shows.
func BenchmarkADressPastTheCuts(b *testing.B) {
	c := framedClip(b)
	pieces := SegmentViews(c.Segments)
	marks := framedSource.MarksOnFrames(CropMarkViews(c.CropMarks))
	turns := c.Rotations
	for b.Loop() {
		framedSource.Dress(pieces, turns, marks, 130, 1080, 1920)
	}
}

// What the render's filters of a clip framed over its cuts cost to write.
func BenchmarkTheRenderOfAClipFramedOverItsCuts(b *testing.B) {
	c := framedClip(b)
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(afero.NewMemMapFs()))
	rs := RenderSettings{OutW: 1080, OutH: 1920, ScaleUp: true}
	for b.Loop() {
		if _, _, _, err := e.BuildFilterGraph(context.Background(), c, framedSource, rs, ""); err != nil {
			b.Fatal(err)
		}
	}
}
