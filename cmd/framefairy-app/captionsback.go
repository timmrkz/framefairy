package main

import (
	"context"
	"errors"
	"sync"

	"framefairy/engine"
)

// ---------------------------------------------------------------------------
// The mark at the head of the captions group
//
// Go decides everything about it, the way it does the arrow in the crop
// frame's corner, see docs/decisions/2026-11-28-go-decides-the-crop-arrow.md:
// whether the captions differ from how they start out, what putting them
// back writes, and the way back. The window draws what CaptionsHead says
// and forwards a click to PutCaptionsBack or PutCaptionsAsTheyWere. Each
// is one edit, so one step of undo, and does all of it or nothing.
// ---------------------------------------------------------------------------

// What the mark at the head of the captions group offers, see
// CaptionsHead.Offers: the captions put back as they start out, and put
// back as they were before that.
const (
	captionsOfferBack = "back"
	captionsOfferWere = "were"
)

// captionKeys are the parts of a clip set's caption style the mark puts
// back: the face, the size, the three colours and the three switches. The
// height is the other part, a setting of the app.
var captionKeys = []string{"font", "size", "primary", "back_colour", "highlight_colour", "text", "box", "highlight"}

// captionsLook is how the captions of a clip set look, in everything the
// mark puts back: the face asked for, even one this machine lacks, the
// size, the colours, the switches and the height.
type captionsLook struct {
	font, primary, box, highlightColour, highlightAlpha string
	size, y                                             float64
	text, boxOn, highlight                              bool
}

// lookOfStyle is the captions' look in a style and at a height.
func lookOfStyle(st engine.Style, y float64) captionsLook {
	font := st.Font
	if st.Missing != "" {
		font = st.Missing
	}
	return captionsLook{font: font, primary: st.Primary, box: st.BackColour, highlightColour: st.HighlightColour,
		highlightAlpha: st.HighlightAlpha, size: st.Size, y: y, text: st.Text, boxOn: st.Box, highlight: st.Highlight}
}

// startingLook is how the captions start out, see engine.StartingCaptions.
func startingLook() captionsLook {
	return lookOfStyle(new(engine.Fonts).Style(nil), engine.DefaultCaptionY)
}

// captionsLookOf is how the captions of a plan look now, as the window is
// shown them.
func (s *FrameFairy) captionsLookOf(path, plan string) (captionsLook, error) {
	summary, err := s.heldPlan(path, plan)
	if err != nil {
		return captionsLook{}, err
	}
	style, err := s.store.Settings().options().CaptionLook(summary.Plan())
	if err != nil {
		style = summary.Plan().CaptionStyle()
	}
	return lookOfStyle(s.store.machine.Fonts.Style(style), s.captionHeight()), nil
}

// captionHeight is where the captions sit, from the bottom of a 1080x1920
// frame.
func (s *FrameFairy) captionHeight() float64 {
	return heightOf(s.store.Settings().CaptionY)
}

// captionsBack is the way back from the captions put back as they start
// out: the clip set, its caption style as the plan wrote it before, the
// height before, and how the captions looked then. It holds while the
// captions still look as they start out.
type captionsBack struct {
	plan   string
	style  map[string]any
	height float64
	was    captionsLook
}

// captionsBacks is the way back of one video, with a lock of its own.
type captionsBacks struct {
	mu   sync.Mutex
	back *captionsBack
}

func (c *captionsBacks) get() *captionsBack {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.back
}

func (c *captionsBacks) set(b *captionsBack) {
	c.mu.Lock()
	c.back = b
	c.mu.Unlock()
}

// CaptionsHead is what the mark at the head of the captions group offers:
// "back" puts the captions back as they start out, "were" puts them back
// as they were before that, and nothing offers neither. Font, Size and Y
// are what "were" puts back, for its title.
type CaptionsHead struct {
	Offers string  `json:"offers"`
	Font   string  `json:"font,omitempty"`
	Size   float64 `json:"size,omitempty"`
	Y      float64 `json:"y,omitempty"`
}

// CaptionsHead says what the mark at the head of the captions group of a
// clip set offers now.
func (s *FrameFairy) CaptionsHead(path, plan string) (CaptionsHead, error) {
	if !s.store.PlanOf(path, plan) {
		return CaptionsHead{}, errNotInLibrary
	}
	now, err := s.captionsLookOf(path, plan)
	if err != nil {
		return CaptionsHead{}, err
	}
	if now != startingLook() {
		return CaptionsHead{Offers: captionsOfferBack}, nil
	}
	if b := s.historyOf(path).captions.get(); b != nil && b.plan == plan {
		return CaptionsHead{Offers: captionsOfferWere, Font: b.was.font, Size: b.was.size, Y: b.was.y}, nil
	}
	return CaptionsHead{}, nil
}

// errNoCaptionsBack answers Put the captions back as you had them where
// the captions have changed since they were put back.
var errNoCaptionsBack = errors.New("the captions have changed since, so they cannot be put back as you had them")

// PutCaptionsBack puts the captions of a clip set back as they start out,
// the face, the size, the colours, the switches and the height, and keeps
// the way back. Captions that start out as they are change nothing, so a
// second click is no second step.
func (s *FrameFairy) PutCaptionsBack(ctx context.Context, path, plan string) error {
	if !s.store.PlanOf(path, plan) {
		return errNotInLibrary
	}
	backs := &s.historyOf(path).captions
	return s.edit(path, func() error {
		now, err := s.captionsLookOf(path, plan)
		if err != nil {
			return err
		}
		start := startingLook()
		if now == start {
			return nil
		}
		summary, err := s.heldPlan(path, plan)
		if err != nil {
			return err
		}
		was := ownStyle(summary.Plan().CaptionStyle())
		height := s.store.Settings().CaptionY
		if err := s.putCaptions(path, plan, ownStyle(engine.DefaultStyle), start.y, was, height); err != nil {
			return err
		}
		backs.set(&captionsBack{plan: plan, style: was, height: height, was: now})
		return nil
	})
}

// PutCaptionsAsTheyWere puts the captions of a clip set back as they were
// before PutCaptionsBack, while they still look as it left them, and lets
// the way back go. With no way back it changes nothing.
func (s *FrameFairy) PutCaptionsAsTheyWere(ctx context.Context, path, plan string) error {
	if !s.store.PlanOf(path, plan) {
		return errNotInLibrary
	}
	backs := &s.historyOf(path).captions
	return s.edit(path, func() error {
		b := backs.get()
		if b == nil || b.plan != plan {
			return nil
		}
		now, err := s.captionsLookOf(path, plan)
		if err != nil {
			return err
		}
		if now != startingLook() {
			return errNoCaptionsBack
		}
		summary, err := s.heldPlan(path, plan)
		if err != nil {
			return err
		}
		if err := s.putCaptions(path, plan, b.style, b.height, ownStyle(summary.Plan().CaptionStyle()), s.store.Settings().CaptionY); err != nil {
			return err
		}
		backs.set(nil)
		return nil
	})
}

// ownStyle is the parts of a caption style the mark puts back, as style
// has them.
func ownStyle(style map[string]any) map[string]any {
	out := map[string]any{}
	for _, key := range captionKeys {
		if v, ok := style[key]; ok {
			out[key] = v
		}
	}
	return out
}

// putCaptions writes a clip set's caption style and the height, or
// neither: where the height is refused, the style goes back to was and
// the height to wasHeight.
func (s *FrameFairy) putCaptions(path, plan string, style map[string]any, height float64, was map[string]any, wasHeight float64) error {
	if err := engine.PutCaptionStyle(s.store.files, plan, captionKeys, style); err != nil {
		return err
	}
	if s.captionHeight() == heightOf(height) {
		return nil
	}
	if err := s.putHeight(path, height); err != nil {
		_ = engine.PutCaptionStyle(s.store.files, plan, captionKeys, was)
		_ = s.store.UpdateSettings(func(set *Settings) { set.CaptionY = wasHeight })
		return err
	}
	return nil
}

// heightOf is where the captions sit at a height as the settings keep it,
// where nothing kept is where the app puts them.
func heightOf(y float64) float64 {
	if y > 0 {
		return engine.SnapCaptionY(y)
	}
	return engine.DefaultCaptionY
}

// putHeight sets the height of the captions for every clip, and puts the
// clips placed by hand on it.
func (s *FrameFairy) putHeight(path string, y float64) error {
	if err := s.store.UpdateSettings(func(set *Settings) { set.CaptionY = y }); err != nil {
		return err
	}
	return s.followTheHeight(path)
}
