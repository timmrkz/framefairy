package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"framefairy/engine"

	"github.com/spf13/afero"
)

// captionsMark is a video with one clip set whose captions were changed
// in every way the mark at the head of the captions group puts back.
type captionsMark struct {
	t     testing.TB
	svc   *FrameFairy
	video string
	plan  string
}

func newCaptionsMark(t testing.TB) captionsMark {
	t.Helper()
	svc, mine := memoryLibrary(t, "ep.mp4")
	video := mine[0]
	plan := filepath.Join(engine.LogsDir(video), "clips.json")
	clips := `{"source": "ep.mp4", "clips": [{"id": "01", "slug": "eins", "segments": [{"start": 10.0, "end": 14.0}], "words": [[10.1, 10.5, "eins"]]}]}`
	if err := afero.WriteFile(svc.store.files, plan, []byte(clips), 0o644); err != nil {
		t.Fatal(err)
	}
	c := captionsMark{t: t, svc: svc, video: video, plan: plan}
	ctx := context.Background()
	if err := svc.SetCaptionStyle(ctx, video, plan, "", 60); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetCaptionSwitch(ctx, video, plan, "box", false); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetCaptionColours(ctx, video, plan, "#ffcc00", 1, "", 0, "", 0); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetCaptionsHeight(video, 600); err != nil {
		t.Fatal(err)
	}
	return c
}

// head is what the mark offers now.
func (c captionsMark) head() CaptionsHead {
	c.t.Helper()
	h, err := c.svc.CaptionsHead(c.video, c.plan, 0)
	if err != nil {
		c.t.Fatal(err)
	}
	return h
}

// changed says the captions look as newCaptionsMark changed them.
func (c captionsMark) changed(when string) {
	c.t.Helper()
	look, err := c.svc.captionsLookOf(c.video, c.plan)
	if err != nil {
		c.t.Fatal(err)
	}
	if look.size != 60 || look.boxOn || look.y != 600 || look.primary == startingLook().primary {
		c.t.Errorf("%s the captions look %+v", when, look)
	}
}

// started says the captions look as they start out.
func (c captionsMark) started(when string) {
	c.t.Helper()
	look, err := c.svc.captionsLookOf(c.video, c.plan)
	if err != nil {
		c.t.Fatal(err)
	}
	if look != startingLook() {
		c.t.Errorf("%s the captions look %+v, not as they start out, %+v", when, look, startingLook())
	}
}

// Put the captions back puts the face, the size, the colours, the switches
// and the height back as they start out in one step of undo, and the mark
// then offers the way back, which puts all of it back as it was, in one
// step too.
func TestTheCaptionsArePutBackAndAsTheyWereInOneStepEach(t *testing.T) {
	t.Parallel()
	c := newCaptionsMark(t)
	ctx := context.Background()
	if h := c.head(); h.Offers != captionsOfferBack {
		t.Fatalf("captions changed offer %+v", h)
	}
	if err := c.svc.PutCaptionsBack(ctx, c.video, c.plan); err != nil {
		t.Fatal(err)
	}
	c.started("put back,")
	if h := c.head(); h.Offers != captionsOfferWere || h.Size != 60 || h.Y != 600 {
		t.Fatalf("captions put back offer %+v", h)
	}
	// A second click before the window heard of the first is no step.
	if err := c.svc.PutCaptionsBack(ctx, c.video, c.plan); err != nil {
		t.Fatal(err)
	}
	if _, err := c.svc.Undo(c.video); err != nil {
		t.Fatal(err)
	}
	c.changed("one undo after Put the captions back,")
	if h := c.head(); h.Offers != captionsOfferBack {
		t.Errorf("after the undo the mark offers %+v", h)
	}
	if _, err := c.svc.Redo(c.video); err != nil {
		t.Fatal(err)
	}
	if err := c.svc.PutCaptionsAsTheyWere(ctx, c.video, c.plan); err != nil {
		t.Fatal(err)
	}
	c.changed("put back as they were,")
	if h := c.head(); h.Offers != captionsOfferBack {
		t.Errorf("after the way back the mark offers %+v", h)
	}
	if _, err := c.svc.Undo(c.video); err != nil {
		t.Fatal(err)
	}
	c.started("one undo after the way back,")
}

// A change of the captions after they were put back ends the way back.
func TestAChangeAfterTheCaptionsWerePutBackEndsTheWayBack(t *testing.T) {
	t.Parallel()
	c := newCaptionsMark(t)
	ctx := context.Background()
	if err := c.svc.PutCaptionsBack(ctx, c.video, c.plan); err != nil {
		t.Fatal(err)
	}
	if err := c.svc.SetCaptionSwitch(ctx, c.video, c.plan, "highlight", false); err != nil {
		t.Fatal(err)
	}
	if h := c.head(); h.Offers != captionsOfferBack {
		t.Errorf("captions changed after the put back offer %+v", h)
	}
	if err := c.svc.PutCaptionsAsTheyWere(ctx, c.video, c.plan); !errors.Is(err, errNoCaptionsBack) {
		t.Errorf("the way back after a change answered %v", err)
	}
}

// refusingSettings is a disk that refuses to write the app's settings.
type refusingSettings struct {
	afero.Fs
}

var errRefused = errors.New("the disk refused")

func (r refusingSettings) refuses(name string) bool {
	return strings.Contains(name, "settings.json")
}

func (r refusingSettings) Rename(from, to string) error {
	if r.refuses(to) {
		return errRefused
	}
	return r.Fs.Rename(from, to)
}

func (r refusingSettings) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	if r.refuses(name) && flag&(os.O_WRONLY|os.O_RDWR) != 0 {
		return nil, errRefused
	}
	return r.Fs.OpenFile(name, flag, perm)
}

func (r refusingSettings) Create(name string) (afero.File, error) {
	if r.refuses(name) {
		return nil, errRefused
	}
	return r.Fs.Create(name)
}

// The height refused as the captions are put back leaves the captions
// and the way back as they were: no half of the click is done.
func TestTheCaptionsPutBackWithTheHeightRefusedStayAsTheyWere(t *testing.T) {
	t.Parallel()
	c := newCaptionsMark(t)
	c.svc.store.files = refusingSettings{c.svc.store.files}
	if err := c.svc.PutCaptionsBack(context.Background(), c.video, c.plan); err == nil {
		t.Fatal("the put back with its height refused answered no error")
	}
	c.changed("the height refused,")
	if h := c.head(); h.Offers != captionsOfferBack {
		t.Errorf("the height refused, the mark offers %+v", h)
	}
	if b := c.svc.historyOf(c.video).captions.get(); b != nil {
		t.Errorf("the height refused, the way back %+v was kept", b)
	}
}

// While the captions are dragged, the mark answers for the height under
// the hand: dragged away from where they start out, the captions put back
// offer the put back, and dragged back there, the way back again.
func TestTheMarkFollowsTheCaptionsWhileTheyAreDragged(t *testing.T) {
	t.Parallel()
	c := newCaptionsMark(t)
	if err := c.svc.PutCaptionsBack(context.Background(), c.video, c.plan); err != nil {
		t.Fatal(err)
	}
	if h, err := c.svc.CaptionsHead(c.video, c.plan, 500); err != nil || h.Offers != captionsOfferBack {
		t.Errorf("the captions dragged to 500 offer %+v, %v", h, err)
	}
	if h, err := c.svc.CaptionsHead(c.video, c.plan, startingLook().y); err != nil || h.Offers != captionsOfferWere {
		t.Errorf("the captions dragged back to where they start out offer %+v, %v", h, err)
	}
}

// refusingPlan is a disk that refuses to write one clip set.
type refusingPlan struct {
	afero.Fs
	plan string
}

func (r refusingPlan) Rename(from, to string) error {
	if to == r.plan {
		return errRefused
	}
	return r.Fs.Rename(from, to)
}

// A clip set refused as the height is put on every clip set of the video
// leaves the captions as they were: the style written, the height kept
// and the heights placed by hand on the clip sets written before it are
// all taken back, and the click is no step.
func TestTheCaptionsPutBackWithAClipSetRefusedStayAsTheyWere(t *testing.T) {
	t.Parallel()
	c := newCaptionsMark(t)
	files := c.svc.store.files
	other := filepath.Join(engine.LogsDir(c.video), "clips-2.json")
	clips := `{"source": "ep.mp4", "clips": [{"id": "02", "slug": "zwei", "segments": [{"start": 20.0, "end": 24.0}], "words": [[20.1, 20.5, "zwei"]]}]}`
	if err := afero.WriteFile(files, other, []byte(clips), 0o644); err != nil {
		t.Fatal(err)
	}
	// The clip set put back is the newest, written last: the clip sets
	// come newest first.
	for _, set := range [][2]string{{other, "02"}, {c.plan, "01"}} {
		if err := engine.SetCaptionY(files, set[0], set[1], 700); err != nil {
			t.Fatal(err)
		}
	}
	// The clip set put back is written first, then the other, which the
	// disk refuses.
	if plans := c.svc.plansOf(c.video); len(plans) != 2 || plans[0].Path != c.plan {
		t.Fatalf("the clip sets come in the order %v", plans)
	}
	// A clip set as it reads, apart from how often it was written.
	read := func(plan string) string {
		b, err := afero.ReadFile(files, plan)
		if err != nil {
			t.Fatal(err)
		}
		var v map[string]any
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		delete(v, "revision")
		out, _ := json.Marshal(v)
		return string(out)
	}
	before := map[string]string{c.plan: read(c.plan), other: read(other)}
	stepsBefore := len(c.svc.historyOf(c.video).undo)
	c.svc.store.files = refusingPlan{files, other}
	if err := c.svc.PutCaptionsBack(context.Background(), c.video, c.plan); !errors.Is(err, errRefused) {
		t.Fatalf("the put back with a clip set refused answered %v", err)
	}
	c.svc.store.files = files
	for plan, was := range before {
		if now := read(plan); now != was {
			t.Errorf("%s was left as\n%s\nnot as it was\n%s", filepath.Base(plan), now, was)
		}
	}
	c.changed("a clip set refused,")
	if b := c.svc.historyOf(c.video).captions.get(); b != nil {
		t.Errorf("a clip set refused, the way back %+v was kept", b)
	}
	if steps := len(c.svc.historyOf(c.video).undo); steps != stepsBefore {
		t.Errorf("a clip set refused, the click made %d steps of undo", steps-stepsBefore)
	}
}

// How long the mark at the head of the captions group takes to answer,
// which a drag of the captions asks at every step, with the height under
// the hand.
func BenchmarkTheCaptionsMarkWhileDragged(b *testing.B) {
	c := newCaptionsMark(b)
	y := 0.0
	for b.Loop() {
		y = math.Mod(y+7, 1000) + 1
		if _, err := c.svc.CaptionsHead(c.video, c.plan, y); err != nil {
			b.Fatal(err)
		}
	}
}
