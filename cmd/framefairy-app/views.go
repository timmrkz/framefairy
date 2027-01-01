package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/rs/zerolog"

	"framefairy/engine"
)

// ClipEntry is one clip of any clip set of an episode, with the left edge of
// its crop resolved for every segment, as the render will place it.
type ClipEntry struct {
	engine.ClipView
	Key       string `json:"key"`
	Plan      string `json:"plan"`
	CropLefts []int  `json:"cropLefts"`
	// Framing names how the clip's frames are dressed, see Framing.Name.
	Framing string `json:"framing,omitempty"`
	// Track names the captions drawn over the clip's frames, see
	// captionName, so the window asks a frame of any clip dressed whole
	// from its first ask, a clip card's too, without asking the clip's
	// captions first. Empty for a clip with no word said in it, and for a
	// removed clip, which has no card.
	Track string `json:"track,omitempty"`
	// Unheard is what of the clip's pieces the video's transcript has not
	// heard yet, which has no captions until it is, see
	// engine.ClipView.Unheard. It changes as the words land, so the
	// captions of the clip are asked for again, issue #745.
	Unheard [][2]float64 `json:"unheard,omitempty"`
	// Glides is where the crop glides, over every piece, for the clip
	// timeline to draw, see engine.Glides.
	Glides []engine.GlideSpan `json:"glides"`
	// Places is where the playhead is on the clip, see Framing.Places.
	Places [3]float64 `json:"places"`
	// Upload is what the clip says online and how it stands there, nil for
	// a clip nobody asked to upload yet, see UploadView.
	Upload *UploadView `json:"upload,omitempty"`
	// Rev is, on the answer to an edit, the number the edit took from the
	// clock of the jobs once it was written, see VideoState.Rev. The
	// window takes no state of the video read before it. A clip in a
	// VideoState has none.
	Rev uint64 `json:"rev,omitempty"`
	// Taken is, on the answer to an edit, where I and O make no clip now
	// the edit is written, see engine.Marking.Taken, so the window has it
	// with the edit rather than with a state up to a quarter second
	// later. A clip in a VideoState has none.
	Taken *[][2]float64 `json:"taken,omitempty"`
	// Hash is, on a clip in a state sent to the window, what the clip
	// holds, so a later state may send the clip as its key and this alone
	// while it holds the same, see VideoState.Order.
	Hash string `json:"hash,omitempty"`
}

// Clips lists the clips of every clip set of an episode, in time order.
// The workspace reads it in the state of the video, see State, and calls
// it no more. The walks and the tests ask it.
func (s *FrameFairy) Clips(ctx context.Context, path string) ([]ClipEntry, error) {
	if !s.store.Known(path) {
		return nil, errNotInLibrary
	}
	// A video whose file is gone keeps its clips. Its picture says the
	// file is gone, and the list stays as it was, so nothing is said twice
	// and nothing seems lost. Its crops are fitted to the picture it had,
	// or left as the plan keeps them when the app never saw it.
	info := s.probes.lastOf(path)
	if _, err := s.store.files.Stat(path); err == nil {
		if info, err = s.probe(ctx, path); err != nil {
			return nil, err
		}
	}
	return s.clipsOf(path, s.plansOf(path), info, s.heard(path)), nil
}

// said is the transcript of a video, or nil before there is one, for a
// clip to be called by the words it shows, see engine.Transcript.Named.
func (s *FrameFairy) said(path string) *engine.Transcript {
	t, err := s.transcript(path)
	if err != nil {
		return nil
	}
	return t
}

// heard is every part of a video its transcript has heard, see
// engine.Episode.Heard.
func (s *FrameFairy) heard(path string) [][2]float64 {
	opts := s.store.Settings().options()
	return s.store.machine.Episode(path).Heard(opts.ASRModel, opts.SilenceDB)
}

// clipsOf is the clips of these plans, in time order, their crops fitted
// to the picture info says and what of them is not heard yet by what
// heard says, see entryOf.
func (s *FrameFairy) clipsOf(path string, plans []engine.PlanSummary, info engine.SourceInfo, heard [][2]float64) []ClipEntry {
	out := []ClipEntry{}
	said := s.said(path)
	t, _ := s.words(path)
	uploads := s.uploadViews(path)
	for _, summary := range plans {
		clips := summary.NamedView(said).Clips
		// A removed clip has no card to read ahead, so its captions are
		// laid out only once it is put back.
		var shown []string
		for _, c := range clips {
			if !c.Rejected {
				shown = append(shown, c.ID)
			}
		}
		captions := s.captionsOf(path, summary, t, shown)
		for _, c := range clips {
			entry := s.entryOf(path, summary.Path, c, info, heard)
			entry.Track = captions[c.ID]
			entry.Upload = uploads(summary.Path, c)
			out = append(out, entry)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Start < out[b].Start })
	return out
}

// plansOf lists the plans of an episode, as its engine Episode holds
// them, each read again only when its file changed. It is what the clip
// list, the coverage and the edits over every plan need, and all they
// need: they used to ask engine.Status, which also parses the whole
// transcript, 71 ms on an episode of four hours, for every click.
func (s *FrameFairy) plansOf(path string) []engine.PlanSummary {
	return s.store.machine.Episode(path).Plans()
}

// cropWidth is how wide the crop of a short is in the episode's pixels,
// of a piece that is not rotated.
func (s *FrameFairy) cropWidth(info engine.SourceInfo) int {
	o := s.store.Settings().options()
	cw, _ := engine.CropWindow(info, o.Width, o.Height)
	return cw
}

// entryOf is a clip of the plan at plan as the clip list holds it. A
// rotated piece has its crop on the picture rotated, so its crop is worked
// out on that, see SourceView.TurnedCropWidth.
func (s *FrameFairy) entryOf(path, plan string, c engine.ClipView, info engine.SourceInfo, heard [][2]float64) ClipEntry {
	entry := ClipEntry{ClipView: c, Key: filepath.Base(plan) + "/" + c.ID, Plan: plan}
	// A video never heard has nothing heard of any clip, which says
	// nothing new: its first search hears it.
	if len(heard) > 0 {
		for _, gap := range c.Unheard(heard) {
			entry.Unheard = append(entry.Unheard, [2]float64{gap.Start, gap.End})
		}
	}
	f := s.framingOf(path, clipRef{plan: plan, id: c.ID}, info, c.Segments, c.CropMarks, c.Rotations)
	entry.Framing = f.Name
	if f.Name != "" {
		s.previews.clips.put(f.Name, clipRef{plan: plan, id: c.ID}, nil)
	}
	entry.Segments, entry.CropMarks = f.Segments, f.CropMarks
	entry.CropLefts, entry.Glides = f.CropLefts, f.Glides
	entry.Places = f.Places
	return entry
}

// Framing is how a clip's crop runs over its pieces, for the video preview
// and the clip timeline: the pieces, the keyframes on screen, which steer
// every piece turned the way each was placed, the left edge of each piece's own crop, the
// name its frames are dressed by, and where a glide line is drawn. A
// clip saved and a clip under the hand while an edge or a cut is dragged
// are both sent it, worked out here, so the keyframes, the glide line and
// the crop all follow the hand together, Tim on #778.
type Framing struct {
	// Name is what the video preview asks a frame's dress by, see
	// /frames/dress: the crop, the turn and the keyframe on the frame
	// as this framing has them. Each framing sent is kept by it, see
	// previews.framings. Nothing for a video whose picture the app never
	// saw, whose frames are not dressed.
	Name      string                `json:"name,omitempty"`
	Segments  []engine.SegmentView  `json:"segments"`
	CropMarks []engine.CropMarkView `json:"cropMarks"`
	CropLefts []int                 `json:"cropLefts"`
	// Glides is where the crop glides, over every piece, for the clip
	// timeline to draw, see engine.Glides.
	Glides []engine.GlideSpan `json:"glides"`
	// Places is where the playhead is on the clip, see
	// engine.SourceInfo.Places.
	Places [3]float64 `json:"places"`
	// framed is what the framing's frames are dressed from.
	framed framed
}

// framingOf works out a clip of the video at path's Framing from its
// pieces, the keyframes it shows, each keyframe sent on the frame it
// stands on, see engine.MarksOnFrames, and its rotations, and keeps it by
// its name for the video preview to dress its frames by.
func (s *FrameFairy) framingOf(path string, clip clipRef, info engine.SourceInfo, segments []engine.SegmentView, marks []engine.CropMarkView, rotations []engine.RotationView) Framing {
	f := Framing{Segments: make([]engine.SegmentView, len(segments)), CropMarks: info.MarksOnFrames(marks),
		CropLefts: make([]int, 0, len(segments)), Glides: []engine.GlideSpan{}}
	for i, seg := range segments {
		f.Segments[i] = seg
		f.Segments[i].Up = info.EdgePlayheads(seg.Start, seg.End)
		if info.Width == 0 {
			f.CropLefts = append(f.CropLefts, keptCrop(seg.CropX))
			continue
		}
		upright := info.Rotated(seg.Rotate)
		cw := s.cropWidth(upright)
		f.CropLefts = append(f.CropLefts, engine.ClampCropX(seg.CropX, cw, upright.Width))
	}
	if glides := info.Glides(segments, f.CropMarks); glides != nil {
		f.Glides = glides
	}
	f.Places = info.Places(f.Segments)
	if info.Width > 0 {
		o := s.store.Settings().options()
		f.framed = framed{episode: path, clip: clip, source: info, segments: segments, marks: f.CropMarks,
			rotations: engine.Rotations(rotations), width: o.Width, height: o.Height}
		f.Name = f.framed.name(rotations)
		s.previews.framings.put(f.Name, f.framed, nil)
	}
	return f
}

// keptCrop is a crop as the plan keeps it, for a clip with no picture to
// fit it to.
func keptCrop(x *int) int {
	if x == nil {
		return 0
	}
	return *x
}

// Captions gives the captions of one clip, on the clip's own clock and in
// the look the render draws them in, so the interface can lay them over the
// picture while the clip plays.
func (s *FrameFairy) Captions(path, planPath, clipID string) (*engine.CaptionsView, error) {
	if !s.store.PlanOf(path, planPath) {
		return nil, errNotInLibrary
	}
	t, err := s.words(path)
	if err != nil {
		return nil, err
	}
	summary, err := s.heldPlan(path, planPath)
	if err != nil {
		return nil, err
	}
	look := s.lookOf(path, summary)
	view, err := engine.ClipCaptionsView(summary, clipID, t, look)
	if key, ok := engine.CaptionsKeys(summary, t, look)[clipID]; ok && view != nil {
		// The name the clip list gives them, see captionName.
		view.Track = captionName(path, planPath, key)
	}
	s.previews.tracks.keep(path, view)
	return view, err
}

// captionsOf names the captions of these clips of the plan, by their ID,
// as the video preview draws them over its frames, see ClipEntry.Track
// and captionName, and lays none of them out: the first frame dressed
// with one does. None for a clip whose captions cannot be keyed.
func (s *FrameFairy) captionsOf(path string, summary engine.PlanSummary, t *engine.Transcript, ids []string) map[string]string {
	names := make(map[string]string, len(ids))
	if t == nil || len(t.Words) == 0 || len(ids) == 0 {
		// Nothing transcribed, so no clip has a word to show.
		return names
	}
	look := s.lookOf(path, summary)
	keys := engine.CaptionsKeys(summary, t, look)
	for _, id := range ids {
		key, ok := keys[id]
		if !ok {
			continue
		}
		name := captionName(path, summary.Path, key)
		s.previews.unlaid.put(name, &laying{episode: path, plan: summary.Path, clip: id, key: key}, func(*laying) bool { return true })
		names[id] = name
	}
	return names
}

// ShareOfClip gives the moment of the episode a share of a clip shows, the
// share of the clip as it plays, see engine.ShareTime. The number keys put
// the playhead there.
func (s *FrameFairy) ShareOfClip(path, planPath, clipID string, share float64) (float64, error) {
	if !s.store.PlanOf(path, planPath) {
		return 0, errNotInLibrary
	}
	summary, err := s.heldPlan(path, planPath)
	if err != nil {
		return 0, err
	}
	return engine.ClipShareTime(summary, clipID, share)
}

// captionLook is how the captions of the clips of planPath of the episode
// at path are made, the way a render job makes them: in the style the
// job's options put on the plan, on the episode's frames, see
// engine.ClipDrawing. The video preview once took the style apart from
// the render and the clip off the frames, and lit some words a frame from
// where the short lights them.
//
// The plan is read through the video's Episode, which reads it again only
// when its file changed, since a drag asks for the look on every step.
func (s *FrameFairy) captionLook(path, planPath string) *engine.Look {
	summary, _ := s.heldPlan(path, planPath)
	return s.lookOf(path, summary)
}

// heldPlan is the plan at planPath of the video at path, as the video's
// Episode holds it, read again only when its file changed. What it gives
// is shared and only read.
func (s *FrameFairy) heldPlan(path, planPath string) (engine.PlanSummary, error) {
	return s.store.machine.Episode(path).Plan(planPath)
}

// lookOf is captionLook of a plan already in hand.
func (s *FrameFairy) lookOf(path string, summary engine.PlanSummary) *engine.Look {
	look, err := s.lookIn(s.unprobed.source(path, s.probe), summary)
	if err != nil {
		theLog.line(zerolog.WarnLevel, "captions").Err(err).Msg("the settings' caption look is not one the render takes")
	}
	return look
}

// lookIn is lookOf on the frames of source, a probe already in hand. When
// the settings' look is not one the render takes, it is the plan's own
// look, and the error says why.
func (s *FrameFairy) lookIn(source engine.SourceInfo, summary engine.PlanSummary) (*engine.Look, error) {
	plan := summary.Plan()
	style, err := s.store.Settings().options().CaptionLook(plan)
	if err != nil {
		style = plan.CaptionStyle()
	}
	return &engine.Look{Style: style, Source: source, Fonts: &s.store.machine.Fonts}, err
}

// failedProbes keeps the videos whose frames could not be read, a video
// on a drive that is not plugged in. A drag on the clip timeline asks for
// the captions' look on every step, and such a video was asked of ffprobe
// and warned about on every one of them. It is asked again after a while.
// FrameFairy keeps it. Its zero value is ready.
type failedProbes struct {
	mu    sync.Mutex
	since map[string]time.Time
}

// probeAgain is how long a video whose frames could not be read is left
// before it is asked again.
const probeAgain = 5 * time.Second

// source is what probe says the video at path is, or nothing while it
// cannot be read. The first failure of a stretch is said, with the
// reason.
func (f *failedProbes) source(path string, probe func(context.Context, string) (engine.SourceInfo, error)) engine.SourceInfo {
	f.mu.Lock()
	failed, known := f.since[path]
	f.mu.Unlock()
	if known && time.Since(failed) < probeAgain {
		return engine.SourceInfo{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	source, err := probe(ctx, path)
	f.mu.Lock()
	defer f.mu.Unlock()
	if err != nil {
		if !known {
			theLog.line(zerolog.WarnLevel, "captions").Str("video", filepath.Base(path)).Err(err).
				Msg("the video's frames are not known, so its captions are timed on the plan's clock")
		}
		if f.since == nil {
			f.since = map[string]time.Time{}
		}
		f.since[path] = time.Now()
		return engine.SourceInfo{}
	}
	delete(f.since, path)
	return source
}

// ArrivingCaptions are the captions of a clip on its way, the nth of a
// job, laid out the way they will be once it is written, in the style of
// the clip set it goes into. Nil until the job knows what the clip keeps.
// The workspace draws them on the clip timeline while the crop is placed.
func (s *FrameFairy) ArrivingCaptions(jobID string, n int) (*engine.CaptionsView, error) {
	for _, j := range s.jobs.list() {
		if j.ID != jobID {
			continue
		}
		if !s.store.Known(j.Episode) {
			return nil, errNotInLibrary
		}
		logs := engine.LogsDir(j.Episode)
		plan := filepath.Join(logs, engine.HandPlanName)
		if j.Kind == engine.JobSearch {
			// The search's own record says which pass of its window it
			// is, and so which plan it writes.
			rec := engine.JobRecord{From: j.From, To: j.To}
			if r := engine.ReadSearch(s.store.files, j.Episode); r != nil {
				rec = *r
			}
			duration := rec.To
			if info, err := s.probe(context.Background(), j.Episode); err == nil {
				duration = info.Duration
			}
			plan = rec.PlanPath(j.Episode, duration)
		}
		for _, u := range j.Underway {
			if u.N == n {
				t, err := s.words(j.Episode)
				if err != nil {
					return nil, err
				}
				// The plan the clip goes into may not be written yet, and
				// its captions are then in the plan's own style.
				summary, _ := s.heldPlan(j.Episode, plan)
				view := engine.ArrivingCaptionsView(summary, u, t, s.lookOf(j.Episode, summary))
				s.previews.tracks.keep(j.Episode, view)
				return view, nil
			}
		}
		return nil, nil
	}
	return nil, nil
}

// Fonts are the faces the captions can be written in: the ones that travel
// with the program, then the ones installed on this machine.
func (s *FrameFairy) Fonts() []engine.CaptionFont {
	// Read again, so a font installed while the app runs is in the list.
	s.store.machine.Fonts.Refresh()
	return s.store.machine.Fonts.Caption()
}

// CaptionStart is how the captions look before anybody changes them, and
// the heights they may sit at, which the captions column offers and a
// drag of the captions lands on.
func (s *FrameFairy) CaptionStart() engine.CaptionStart { return engine.StartingCaptions() }

// clipEntry is one clip as it is now, read from its own plan alone. An
// edit answers with it, and it used to be found in the whole clip list,
// which read every plan of the episode and its transcript for one clip.
// An edit is written by the time it answers, so the answer takes its
// number from the clock here, see ClipEntry.Rev.
// answer is a clip as an edit left it, the answer to the edit. Its rev is
// taken first and the video's state is told after it, so a state is sent
// that was read after the answer and is newer than it. Told only before
// the answer, in editMoving, the state could take its rev first, and the
// window, which takes no state older than an edit's answer, would drop it,
// see EpisodeSession.put in frontend/src/lib/session.svelte.ts.
func (s *FrameFairy) answer(ctx context.Context, path, plan, clipID string) (ClipEntry, error) {
	entry, err := s.clipEntry(ctx, path, plan, clipID)
	if err == nil {
		entry.Taken = s.takenNow(path)
	}
	s.told(path)
	return entry, err
}

// takenNow is where I and O make no clip in a video as it is now, see
// taken, for the answer to a hand's edit or press, which the window has
// before the next state of the video.
func (s *FrameFairy) takenNow(path string) *[][2]float64 {
	t := taken(s.plansOf(path), s.videoJobs(path))
	return &t
}

func (s *FrameFairy) clipEntry(ctx context.Context, path, plan, clipID string) (ClipEntry, error) {
	if !s.store.PlanOf(path, plan) {
		return ClipEntry{}, errNotInLibrary
	}
	rev := s.stamp()
	info, err := s.probe(ctx, path)
	if err != nil {
		return ClipEntry{}, err
	}
	summary, err := s.store.machine.Episode(path).Plan(plan)
	if err != nil {
		return ClipEntry{}, err
	}
	for _, c := range summary.NamedView(s.said(path)).Clips {
		if c.ID == clipID {
			entry := s.entryOf(path, plan, c, info, s.heard(path))
			if !c.Rejected {
				t, _ := s.words(path)
				entry.Track = s.captionsOf(path, summary, t, []string{clipID})[clipID]
			}
			entry.Upload = s.uploadViews(path)(plan, c)
			entry.Rev = rev
			return entry, nil
		}
	}
	return ClipEntry{}, fmt.Errorf("the clip %s is not in this video's clips any more: %w", clipID, os.ErrNotExist)
}
