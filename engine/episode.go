package engine

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/maphash"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"weak"

	"github.com/spf13/afero"

	"framefairy/engine/fileio"
	"framefairy/engine/num"
	"framefairy/engine/runes"
	"framefairy/engine/runlog"
	"framefairy/engine/timed"
)

// VideoExtensions are the files the app takes as videos: what Add's box
// offers, what a drop on the app takes, what ScanFolder finds and what
// the app tells a person it takes. This list is the one place that says
// so in code, and Which files are videos in docs/APP.md the one place in
// words. TestVideosAreNamedOnce holds both to it.
var VideoExtensions = []string{".mp4", ".mov", ".m4v", ".mkv"}

// VideoPattern is VideoExtensions as the filter of a file box.
func VideoPattern() string { return videoPattern(VideoExtensions) }

func videoPattern(exts []string) string {
	parts := make([]string, len(exts))
	for i, ext := range exts {
		parts[i] = "*" + ext
	}
	return strings.Join(parts, ";")
}

// VideoNames is VideoExtensions the way a person reads them, the endings
// without their dots and the last joined with or.
func VideoNames() string { return videoNames(VideoExtensions) }

func videoNames(exts []string) string {
	names := make([]string, len(exts))
	for i, ext := range exts {
		names[i] = strings.TrimPrefix(ext, ".")
	}
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " or " + names[last]
}

// PlanSummary describes one plan file without its words.
type PlanSummary struct {
	Path  string  `json:"path"`
	Name  string  `json:"name"`
	From  float64 `json:"from"`
	To    float64 `json:"to"` // zero for a whole-episode plan
	Clips int     `json:"clips"`
	Model string  `json:"model"`
	// By is who proposed the clips, see PlanOptions.By.
	By       string    `json:"by,omitempty"`
	Modified time.Time `json:"modified"`
	// plan and clips are the plan as it was read for the summary, so what
	// asks where its clips' shorts are does not read it a second time, and
	// data the bytes they were parsed from, for what reads the plan in its
	// own order, a gesture, and the undo's snapshot. ordered is the plan
	// read in its own order, read once when it is first asked for, see
	// orderedClips. All are shared and only read.
	plan    Plan
	clips   []Clip
	data    []byte
	ordered func() ([]*object, error)
	// saidFrom is what the cards of the plan's clips are made of, see
	// saidFrom, worked out once for each read.
	saidFrom func() string
	// said is what Said laid out last, kept with the read, see Said.
	said *keptSaid
	// kept is what was worked out of this read and kept with it, see
	// Remember.
	kept *keptAnswers
	// titled is what the clips are called by the words they show, kept
	// with the read, see titles.
	titled *keptTitles
}

// Remember is what work makes of this read of the plan, kept with the
// read under key, so it is worked out once for each read and not again on
// every state of the video while work runs. A plan read again is a new
// read and keeps nothing. What is kept is shared and only read. A
// summary made without a place to keep answers works it out every time.
func (s PlanSummary) Remember(key string, work func() (any, error)) (any, error) {
	if s.kept == nil {
		return work()
	}
	s.kept.mu.Lock()
	defer s.kept.mu.Unlock()
	if v, ok := s.kept.answers[key]; ok {
		return v, nil
	}
	v, err := work()
	if err != nil {
		return nil, err
	}
	if s.kept.answers == nil {
		s.kept.answers = map[string]any{}
	}
	s.kept.answers[key] = v
	return v, nil
}

// keptAnswers are what Remember kept of one read of a plan.
type keptAnswers struct {
	mu      sync.Mutex
	answers map[string]any
}

// orderedClips are the clips of the plan in its own order, the way an
// edit reads them, see editPlan. They are read once for the summary, not
// on every step of a drag, where reading every clip of a plan of 80 was
// half the time of a step, #801. They are shared and only read: what
// changes a clip changes a copy, see cloneObject.
func (s PlanSummary) orderedClips() ([]*object, error) {
	if s.ordered == nil {
		return readOrderedClips(s.data)
	}
	return s.ordered()
}

// readOrderedClips reads the clips of a plan in its own order.
func readOrderedClips(data []byte) ([]*object, error) {
	value, err := decodeOrdered(data)
	if err != nil {
		return nil, err
	}
	top, _ := value.(*object)
	if top == nil {
		return nil, renderErr("clip plan must be a JSON object")
	}
	var clips []*object
	if list, ok := top.values[keyClips].([]any); ok {
		for _, item := range list {
			if c, ok := item.(*object); ok {
				clips = append(clips, c)
			}
		}
	}
	return clips, nil
}

// Over is the part of the episode the clip set was made over, see
// madeOver.
func (s PlanSummary) Over(duration float64) timed.Window {
	return madeOver(s.From, s.To, s.To > s.From, s.By, duration)
}

// EpisodeStatus is what the library shows for one episode. It is read from
// the files on disk only, so it is cheap.
type EpisodeStatus struct {
	Source string `json:"source"`
	Name   string `json:"name"`
	// File is which file the video is now, see fileio.Stamp, so the window
	// sees a video replaced under its name. Nothing for one that is missing.
	File    string `json:"file"`
	Missing bool   `json:"missing"`
	// Transcribed means a whole-episode transcript matches the file as it
	// is now. Stale means one exists but the file has changed since.
	Transcribed bool `json:"transcribed"`
	// Covered is how far the transcript reaches from the start without a
	// gap, in seconds, finished or not, and Heard every part it has heard,
	// from and to, which need not start at the beginning or meet: a clip
	// made by hand has the part it needs heard first.
	Covered float64      `json:"covered"`
	Heard   [][2]float64 `json:"heard"`
	// Said is from the start of the first line heard to the end of the
	// last, nil while no word is: the edges handEntry goes by, of the
	// words as they are placed on the sound, not as the recogniser timed
	// them. I after the last line and O before the first make no clip, so
	// where the parts around the playhead are heard the app offers
	// neither there, see MarkingOf. It and Speechless are said only of a
	// transcript the episode holds, which the app's State reads first:
	// the library, which shows neither, reads only the head of each
	// transcript, see Episode.heardSoFar.
	Said *[2]float64 `json:"said,omitempty"`
	// Speechless says the whole video is transcribed and nobody speaks in
	// it: no clip can be found in it, which the clip list says for as long
	// as it is true, #831.
	Speechless bool `json:"speechless,omitempty"`
	// Measured is how many seconds of the loudness are measured, which is
	// the waveform, MeasuredParts which, from and to, and MeasuredAll says
	// all of it. It runs ahead of the transcript, where the clip timeline
	// looks first, see levels.go.
	Measured      float64      `json:"measured"`
	MeasuredParts [][2]float64 `json:"measuredParts"`
	MeasuredAll   bool         `json:"measuredAll"`
	// Silent says all of the loudness is measured and nothing in it is
	// loud enough to draw, so the clip timeline says No sound over its
	// flat line, which on its own read as an empty clip timeline, #831.
	Silent bool `json:"silent,omitempty"`
	// Loudness changes whenever what Loudness gives for the episode does:
	// as more is measured, and as more is heard while the measuring has
	// not reached the end, since the transcript's loudness lies under the
	// parts not measured yet, see Levels.Over. The clip timeline reads the
	// loudness again when it changes, and only then.
	Loudness        string        `json:"loudness"`
	TranscriptStale bool          `json:"transcriptStale"`
	Plans           []PlanSummary `json:"plans"`
	Rendered        int           `json:"rendered"`
	Previews        int           `json:"previews"`
	// Work says whether the episode's work folder is there at all. It is
	// gone when the episode has just been added, and when someone has
	// deleted it by hand, and then there is nothing of the episode to keep
	// or to throw away.
	Work bool `json:"work"`
	// EverSearched says whether anyone has ever searched this episode for
	// clips, see EverSearched.
	EverSearched bool `json:"everSearched"`
	// Label is the words and the colour a person gave the video in the
	// sidebar, nil when it has none, see Label.
	Label *Label `json:"label,omitempty"`
	// Stands is how the video stands with its work, which only the app
	// knows: the app sets it, see standing in
	// cmd/framefairy-app/videostate.go, and the engine leaves it empty.
	Stands string `json:"stands"`
	// Scheduled is how many of its shorts go online on a day still to
	// come, which the app sets too.
	Scheduled int `json:"scheduled,omitempty"`
	// Transcript is how far the video is transcribed, TranscriptWhole and
	// the rest, see transcribed.go.
	Transcript string `json:"transcript"`
}

// HeardIn is every part of a video of duration seconds that is heard, from
// and to: Heard, or all of it once the video is transcribed, whose last
// part ends where the words do and not always where the video does.
func (s EpisodeStatus) HeardIn(duration float64) [][2]float64 {
	if s.Transcribed {
		return [][2]float64{{0, duration}}
	}
	return s.Heard
}

// Status is the episode's state as its files say it now. silenceDB is the
// floor the words are placed on the sound with, Options.SilenceDB, nil for
// the one worked out from the episode. What the transcript has heard and
// the plans are what the episode holds, see Episode.heardSoFar and
// Episode.Plans.
func (ep *Episode) Status(asrModelDir string, silenceDB *float64) EpisodeStatus {
	fsys, source := ep.m.Files, ep.source
	st := EpisodeStatus{Source: source, Name: filepath.Base(source), Heard: [][2]float64{}}
	info, err := fsys.Stat(source)
	if err != nil {
		st.Missing = true
		st.Transcript = st.transcript()
		return st
	}
	st.File = fileio.Stamp(info)
	work := WorkDir(source)
	logs := filepath.Join(work, "logs")

	whole := filepath.Join(logs, TranscriptName(nil))
	if t, err := ep.heardSoFar(asrModelDir, silenceDB); err == nil {
		// Copies, so nothing the status is handed on to changes what is held.
		st.Transcribed, st.Heard = t.done, append([][2]float64{}, t.heard...)
		if said := t.said; said != nil {
			span := *said
			st.Said = &span
		}
		st.Speechless = t.lined && t.done && t.said == nil
		if len(st.Heard) > 0 && st.Heard[0][0] <= 0.005 {
			st.Covered = st.Heard[0][1]
		}
	} else if errors.Is(err, ErrNoTranscript) && fileio.Exists(fsys, whole) {
		st.TranscriptStale = true
	}
	if file, _, ok := readLevelsFile(fsys, source); ok {
		st.MeasuredParts, st.MeasuredAll, st.Silent = partSeconds(file.Parts), file.Done, file.silent()
	}
	for _, p := range st.MeasuredParts {
		st.Measured += p[1] - p[0]
	}
	st.Loudness = loudnessStamp(st.MeasuredAll, st.Heard)
	st.Plans = ep.Plans()
	for _, plan := range st.Plans {
		for _, c := range plan.clips {
			if renderedOf(plan.plan, c) {
				st.Rendered++
			}
		}
	}
	st.Previews = countFiles(filepath.Join(work, "preview"), ".mp4")
	st.Work = fileio.Exists(fsys, work)
	st.EverSearched = ep.everSearched(st.Plans)
	st.Label = ReadLabel(fsys, source)
	st.Transcript = st.transcript()
	return st
}

// loudnessStamp is EpisodeStatus.Loudness, which tells the window to read
// the loudness again whole: whether every part is measured, and the parts
// heard until then, which Levels.Over lays over what is not measured. What
// the measuring brings reaches the window through its looks, see
// LoudnessSchedule, so a part measured changes nothing here: it made the
// window read 3 MB again for every half second of measuring, #968.
func loudnessStamp(all bool, heard [][2]float64) string {
	if all {
		return "measured"
	}
	var b strings.Builder
	b.WriteString("heard")
	for _, p := range heard {
		fmt.Fprintf(&b, " %.2f-%.2f", p[0], p[1])
	}
	return b.String()
}

// saidOf is from the start of the first line to the end of the one that
// ends last, nil for none: where handEntry finds a line after the
// playhead and one before it.
func saidOf(lines []Line) *[2]float64 {
	if len(lines) == 0 {
		return nil
	}
	span := [2]float64{lines[0].Start(), lines[0].End()}
	for _, l := range lines[1:] {
		span[1] = math.Max(span[1], l.End())
	}
	return &span
}

// EverSearched says whether this episode has ever been searched for clips: it
// has a clip set made over a part of it, see madeOver, or a search has kept
// its record or its timings, see jobs.go. It stays true after the clips are
// removed again, because the timings stay, and the app searches by itself
// only for an episode nobody has searched. Clips made by hand search
// nothing. Deleting the work folder makes the episode new.
func (ep *Episode) EverSearched() bool { return ep.everSearched(ep.Plans()) }

// everSearched is EverSearched with the episode's plans read already.
func (ep *Episode) everSearched(plans []PlanSummary) bool {
	fsys, source := ep.m.Files, ep.source
	for _, plan := range plans {
		if w := plan.Over(0); w.End > w.Start {
			return true
		}
	}
	if ReadSearch(fsys, source) != nil {
		return true
	}
	for _, t := range ReadTimings(fsys, source) {
		if t.Kind == JobSearch {
			return true
		}
	}
	return false
}

// PlanSummaries lists the plan files in a logs folder, newest first. Files
// that do not parse are left out.
func PlanSummaries(fsys afero.Fs, logs string) []PlanSummary {
	matches, _ := afero.Glob(fsys, filepath.Join(logs, "clips*.json"))
	var out []PlanSummary
	for _, m := range matches {
		if s, err := summaryOf(fsys, m); err == nil {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Modified.After(out[b].Modified) })
	return out
}

// summaryOf reads one plan file into its summary, with the plan and its
// clips kept, so whoever lists the plans can show them without reading
// any of them again.
func summaryOf(fsys afero.Fs, m string) (PlanSummary, error) {
	info, err := fsys.Stat(m)
	if err != nil {
		return PlanSummary{}, err
	}
	if !info.Mode().IsRegular() {
		return PlanSummary{}, fmt.Errorf("%s is not a file", filepath.Base(m))
	}
	data, err := afero.ReadFile(fsys, m)
	if err != nil {
		return PlanSummary{}, err
	}
	plan, clips, err := parseClips(data)
	if err != nil {
		return PlanSummary{}, err
	}
	s := PlanSummary{Path: m, Name: filepath.Base(m), Clips: len(clips),
		Modified: info.ModTime(), plan: plan, clips: clips, data: data,
		said: &keptSaid{}, kept: &keptAnswers{}, titled: &keptTitles{},
		ordered:  sync.OnceValues(func() ([]*object, error) { return readOrderedClips(data) }),
		saidFrom: sync.OnceValue(func() string { return saidFrom(clips) })}
	made := plan.PlannedWith()
	if v, ok := num.AsFloat(made[keyFrom]); ok {
		s.From = v
	}
	if v, ok := num.AsFloat(made[keyTo]); ok {
		s.To = v
	}
	if v, ok := made["model"].(string); ok {
		s.Model = v
	}
	if v, ok := made["by"].(string); ok {
		s.By = v
	}
	return s, nil
}

func countFiles(dir, ext string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.Type().IsRegular() && strings.EqualFold(filepath.Ext(name), ext) &&
			!strings.EqualFold(filepath.Ext(strings.TrimSuffix(name, filepath.Ext(name))), partial) {
			n++
		}
	}
	return n
}

// ScanFolder lists the episodes in a folder, not its subfolders.
func ScanFolder(m *Machine, dir, asrModelDir string) ([]EpisodeStatus, error) {
	entries, err := afero.ReadDir(m.Files, dir)
	if err != nil {
		return nil, err
	}
	var out []EpisodeStatus
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Mode().IsRegular() || strings.HasPrefix(name, ".") || !IsVideo(name) {
			continue
		}
		out = append(out, m.Episode(filepath.Join(dir, name)).Status(asrModelDir, nil))
	}
	return out, nil
}

// IsVideo reports whether a file name has one of the video extensions.
func IsVideo(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	for _, v := range VideoExtensions {
		if ext == v {
			return true
		}
	}
	return false
}

// --------------------------------------------------------------------------
// reading the transcript
// --------------------------------------------------------------------------

// ErrNoTranscript says the episode has not been transcribed yet, or its
// transcript is for an older version of the file or another speech model. It
// is a state every episode starts in, not a failure, so what only reads the
// transcript answers with nothing instead of passing it on.
var ErrNoTranscript = errors.New("this video has no current transcript yet")

// Transcript returns the whole-episode transcript from the cache. It never
// transcribes, so it returns ErrNoTranscript if Transcribe has not run.
func (p *Project) Transcript() (*Transcript, error) {
	return SavedTranscript(p.Files, p.Source, p.LogsDir(), p.Base.ASRModel, p.Base.SilenceDB)
}

// heldTranscript is the transcript of the episode as the machine holds
// it, read from its files only when they changed since it was last read,
// see Episode.Transcript. It is shared and only read.
func (p *Project) heldTranscript() (*TranscriptRead, error) {
	return p.engine.Episode(p.Source).Transcript(p.Base.ASRModel, p.Base.SilenceDB)
}

// SavedTranscript reads the words already heard of an episode, as far as
// hearing it has got, as they were heard. A clip's corrections are its
// own, see Transcript.Of. It never transcribes, and
// returns ErrNoTranscript when there is nothing heard yet.
func SavedTranscript(fsys afero.Fs, source, logsDir, modelDir string, silenceDB *float64) (*Transcript, error) {
	stamp, err := stampOf(fsys, source)
	if err != nil {
		return nil, err
	}
	t, _, err := readSaved(fsys, stamp, logsDir, modelName(modelDir), silenceDB)
	return t, err
}

// readSaved is SavedTranscript of the video stamp names, heard by model,
// and the file it was read from.
func readSaved(fsys afero.Fs, stamp sourceStamp, logsDir, model string, silenceDB *float64) (*Transcript,
	transcriptFile, error) {
	file, words, frames, ok := readTranscriptFile(fsys, filepath.Join(logsDir, TranscriptName(nil)), stamp, model)
	if !ok {
		return nil, file, ErrNoTranscript
	}
	t := fromStored(words, frames, float64(file.From), float64(file.Mean), silenceDB)
	t.Heard = file.heard()
	return t, file, nil
}

// modelName is the name a transcript keeps of the speech model in
// modelDir, the default one when it is empty.
func modelName(modelDir string) string {
	if modelDir == "" {
		modelDir = DefaultModelDir()
	}
	return filepath.Base(filepath.Clean(modelDir))
}

// Duration of the transcript in seconds.
func (t *Transcript) Duration() float64 {
	return float64(len(t.Frames)) * timed.FrameSeconds
}

// Silences are the parts quieter than the floor that last at least
// minimum seconds. Dragging a cut snaps to them.
func (t *Transcript) Silences(minimum float64) []timed.Span {
	var out []timed.Span
	floor := float32(t.Floor)
	start := -1
	flush := func(end int) {
		if start >= 0 && float64(end-start)*timed.FrameSeconds >= minimum {
			out = append(out, timed.Span{Start: t.Start + float64(start)*timed.FrameSeconds,
				End: t.Start + float64(end)*timed.FrameSeconds})
		}
		start = -1
	}
	for i, level := range t.Frames {
		if level < floor {
			if start < 0 {
				start = i
			}
		} else {
			flush(i)
		}
	}
	flush(len(t.Frames))
	return out
}

// WordsBetween are the words that lie inside a part.
func (t *Transcript) WordsBetween(from, to float64) []timed.Cue {
	first := sort.Search(len(t.Words), func(i int) bool { return t.Words[i].End > from })
	var out []timed.Cue
	for _, w := range t.Words[first:] {
		if w.Start >= to {
			break
		}
		out = append(out, w)
	}
	return out
}

// --------------------------------------------------------------------------
// reading a plan
// --------------------------------------------------------------------------

// ClipView is one candidate as the app shows it.
type ClipView struct {
	ID       string        `json:"id"`
	Slug     string        `json:"slug"`
	Basename string        `json:"basename"`
	Title    string        `json:"title"`
	Reason   string        `json:"reason"`
	Duration float64       `json:"duration"`
	Start    float64       `json:"start"`
	End      float64       `json:"end"`
	Segments []SegmentView `json:"segments"`
	// Rotations is the stretches of the video a person rotated, see
	// Rotation, which the video preview turns its frames by.
	Rotations []RotationView `json:"rotations"`
	Rejected  bool           `json:"rejected"`
	// Rendered says the clip was rendered, by the plan's record alone, see
	// renderedOf, so it stays when the short is uploaded and removed from
	// its folder.
	Rendered bool `json:"rendered"`
	// Short is where the clip's short is now, or "" when it is not there
	// any more, see shortOf. Show in folder needs a file that is there.
	Short string `json:"short,omitempty"`
	// Changed says the clip or its captions are not the ones the short
	// shows any more, see madeOf. False when the plan does not know.
	Changed bool   `json:"changed,omitempty"`
	Preview string `json:"preview,omitempty"`
	// CaptionY is where the caption line of this clip sits, as the distance
	// from the bottom of a 1080x1920 frame, when it was placed by hand.
	CaptionY float64 `json:"captionY"`
	// CaptionYMoved means the caption line was placed by hand.
	CaptionYMoved bool `json:"captionYMoved"`
	// Thumbnails are the moments of the episode the render takes a picture
	// of the short at, in time order.
	Thumbnails []float64 `json:"thumbnails"`
	// CropMarks are the crops placed by hand on frames of the clip, in
	// time order, see CropMark.
	CropMarks []CropMarkView `json:"cropMarks"`
	// Found is where the clip's outer edges were before anything changed
	// them, start and end, which a double-click on an edge puts it back to.
	// A clip never changed is where it was found.
	Found [2]float64 `json:"found"`
}

// SegmentView is one kept part of the source.
type SegmentView struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	CropX *int    `json:"cropX"`
	// Moved means the crop was placed by hand.
	Moved bool `json:"moved"`
	// Rotate is how far a person rotated the piece, in degrees to the left,
	// and the crop is on the picture rotated, see Segment.Rotate.
	Rotate int `json:"rotate"`
	// Part is the part of the clip the piece is in, see PieceView.Part.
	Part int `json:"part"`
	// Up is where the playhead stands for the piece's opening edge and for
	// its closing edge, see SourceInfo.EdgePlayheads. Only what knows the
	// video's frames fills it in.
	Up [2]float64 `json:"up"`
	// Auto is where the app placed the crop, see Segment.Auto. The window
	// is not sent it: each frame's dress says where the app places its
	// crop, see FrameDress.Auto.
	Auto *int `json:"-"`
}

// WordView is one word. In a caption it also says which word of the
// episode it stands for: Said is when that word starts in the episode, and
// Whole is all of it, for a word the captions show in halves or a
// correction that reads as several words. Part is, for a correction that
// reads as several words, which of them this is, counted from nought, so
// one of them can be corrected or removed without the others. These three
// stay in Go, for what removes a caption, and the window is sent Key
// instead. Room is how
// many characters may be typed for it in the caption box, the rest of the
// whole word taken off, so a correction is never one the engine refuses.
type WordView struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	// At and Until are where a word of a caption starts and ends on the
	// episode's clock. A word is known by At, to the millisecond, and
	// never by Start on the clip's clock, which every cut before it moves:
	// known by that, the word under the playhead was a new word on every
	// answer while a cut before it was dragged, and the caption block on
	// the clip timeline and the pill in the video preview popped over and
	// over with the playhead standing still, found by the user.
	At    float64 `json:"at,omitempty"`
	Until float64 `json:"until,omitempty"`
	// Land is where a step of the arrow keys lands on the word, and Since
	// where it begins as a place to land on, -1 for a word that is no
	// place of its own, see LandOn.
	Land  float64  `json:"land"`
	Since float64  `json:"since"`
	Text  string   `json:"text"`
	Said  *float64 `json:"-"`
	Whole string   `json:"-"`
	Part  *int     `json:"-"`
	Room  int      `json:"room,omitempty"`
	// Key is the name of the word in the caption box, see partWordKey,
	// for a word that can be corrected, and Says what it reads there,
	// all of it for a word the captions show in halves. The box knows a
	// word by its key and sends it with what was typed, see TypeWord, so
	// it needs nothing of the heard word the word belongs to. An edit of
	// a heard word moves the keys of the words after the one edited, and
	// says how, see WordMoves, so a word kept open in the box goes on
	// being the same word.
	Key  string `json:"key,omitempty"`
	Says string `json:"says,omitempty"`
}

// typingRoom is how many characters may be typed for part of whole, nil for
// all of it, so the word it makes is still at most wordMost. The others
// keep a space each between them.
func typingRoom(whole string, part *int) int {
	if part == nil {
		return wordMost
	}
	fields := strings.Fields(whole)
	if *part < 0 || *part >= len(fields) {
		return wordMost
	}
	others := utf8.RuneCountInString(strings.Join(fields, " ")) - utf8.RuneCountInString(fields[*part])
	return max(0, wordMost-others)
}

// PlanView is a plan with everything the candidates screen needs.
type PlanView struct {
	Summary PlanSummary `json:"summary"`
	Clips   []ClipView  `json:"clips"`
}

// ReadPlan loads a plan for display.
func ReadPlan(fsys afero.Fs, path string) (*PlanView, error) {
	s, err := summaryOf(fsys, path)
	if err != nil {
		return nil, err
	}
	return s.View(), nil
}

// View is the plan of a summary as the interface shows it, made from what
// the summary has read already. Listing an episode's clips read every plan
// once to list them and then every plan again, for each of them, to show
// it: 156 ms on an episode of four hours with 24 plans, for every edit,
// where reading each plan once takes 2.5.
func (s PlanSummary) View() *PlanView {
	return s.NamedView(nil)
}

// NamedView is View with each clip called by the words it shows now, from
// the transcript t, see Transcript.Named. The clip list is made this way,
// so a card's title follows its clip's words. With no transcript a clip
// is called what its plan says.
func (s PlanSummary) NamedView(t *Transcript) *PlanView {
	plan, clips := s.plan, s.clips
	path := s.Path
	view := &PlanView{Summary: s}
	if ok, _ := filepath.Match("clips*.json", s.Name); !ok {
		view.Summary = PlanSummary{Path: path, Name: s.Name}
	}

	extras := map[string]map[string]any{}
	if list, ok := plan.Raw[keyClips].([]any); ok {
		for i, item := range list {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			fallback := twoDigits(i + 1)
			id := fallback
			if value, present := entry[keyID]; present {
				id = num.FormatValue(value)
			}
			extras[SanitiseName(id, fallback)] = entry
		}
	}
	work := filepath.Dir(filepath.Dir(path))
	titles := s.titles(t)
	for i, c := range clips {
		title := titles[i]
		v := ClipView{ID: c.ID, Slug: c.Slug, Basename: c.Basename(), Title: title,
			Duration: num.RoundTo(c.Duration(), 3), Start: c.Segments[0].Start,
			End: c.Segments[len(c.Segments)-1].End, Rejected: c.Rejected,
			CaptionYMoved: c.CaptionY != nil, Thumbnails: c.Thumbnails}
		if v.Thumbnails == nil {
			v.Thumbnails = []float64{}
		}
		v.Found = [2]float64{v.Start, v.End}
		if c.Found != nil {
			v.Found = *c.Found
		}
		if c.CaptionY != nil {
			v.CaptionY = *c.CaptionY
		}
		if extra := extras[c.ID]; extra != nil {
			if reason, ok := extra[keyReason].(string); ok {
				v.Reason = runes.Scrub(reason, 300)
			}
		}
		v.CropMarks = CropMarkViews(c.CropMarks)
		v.Rotations = RotationViews(c.Rotations)
		v.Segments = SegmentViews(c.Segments)
		v.Rendered = renderedOf(plan, c)
		if v.Short = shortOf(plan, c); v.Short != "" {
			rec, _ := recordOf(plan, c)
			v.Changed = rec.made != "" && rec.made != madeOf(plan, c)
		}
		if prev := filepath.Join(work, "preview", v.Basename+".mp4"); fileio.IsFile(disk, prev) {
			v.Preview = prev
		}
		view.Clips = append(view.Clips, v)
	}
	return view
}

// titles is what each clip of the plan is called by the words it shows in
// t, see Transcript.Named, kept with the read of the plan for the
// transcript it was worked out from. The clip list is made on every read of
// a video's state, four times a second while work runs, and naming every
// clip again doubled the time it takes.
func (s PlanSummary) titles(t *Transcript) []string {
	if s.titled != nil {
		if kept, ok := s.titled.get(t); ok {
			return kept
		}
	}
	titles := make([]string, len(s.clips))
	for i, c := range s.clips {
		titles[i], _ = t.Named(c)
	}
	if s.titled != nil {
		s.titled.set(t, titles)
	}
	return titles
}

// keptTitles is what the clips of one read of a plan are called in the
// transcript t. The transcript is held weakly, the way keptSaid holds it.
type keptTitles struct {
	mu     sync.Mutex
	t      weak.Pointer[Transcript]
	titles []string
}

// get is the titles kept for t, shared and only read.
func (k *keptTitles) get(t *Transcript) ([]string, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.titles == nil || k.t != weak.Make(t) {
		return nil, false
	}
	return k.titles, true
}

func (k *keptTitles) set(t *Transcript, titles []string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.t, k.titles = weak.Make(t), titles
}

// SegmentViews are a clip's pieces as the window is sent them, each with
// its part.
func SegmentViews(segments []Segment) []SegmentView {
	parts := pieceViews(segments)
	out := make([]SegmentView, 0, len(segments))
	for i, s := range segments {
		out = append(out, SegmentView{s.Start, s.End, s.CropX, s.Moved, s.Rotate, parts[i].Part, [2]float64{}, s.Auto})
	}
	return out
}

// shortOf is where a clip's short is, or "" when it has none there now.
// It is the one answer to that: what the app may show or open asks it.
// Whether the clip was rendered at all is renderedOf's to say.
//
// The plan says where each clip was last rendered, see recordShort,
// because the folder the settings name for shorts can change after a
// render, and two episodes can have clips of the same name, so the folder
// the settings name now says nothing about this clip. A clip the plan
// says nothing of has no short. A plan is untrusted, so the file is always the clip's own name or that
// with a number, and a link in the folder is the short only when it leads
// to a file of that name inside it. A short written over since, by
// another episode's render or by hand, is not the one the clip wrote, and
// is not its short.
func shortOf(plan Plan, c Clip) string {
	rec, ok := recordOf(plan, c)
	if !ok {
		return ""
	}
	short, err := fileio.SafeChild(rec.folder, rec.name)
	if err != nil || filepath.Base(short) != rec.name {
		return ""
	}
	info, err := os.Stat(short)
	if err != nil || !info.Mode().IsRegular() || !rec.still(info) {
		return ""
	}
	return short
}

// Shorts is the path of every short the plans say was rendered of the
// episode, whether it is still there or not, each once, sorted, so the
// app can watch them: a short deleted or moved in Finder is then gone
// from its clip at once, see shortOf. Each is the path on the disk, by
// where its folder leads, the way shortOf names it. The shorts are
// watched and not their folders, because a folder can be any folder,
// the Desktop with a thousand files, and every file in a folder watched
// costs the Mac a file descriptor, and every file ffmpeg writes there
// would be heard while it renders.
func (ep *Episode) Shorts() []string {
	var out []string
	for _, plan := range ep.Plans() {
		for _, c := range plan.clips {
			rec, ok := recordOf(plan.plan, c)
			if !ok {
				continue
			}
			short, err := fileio.SafeChild(rec.folder, rec.name)
			if err == nil && !slices.Contains(out, short) {
				out = append(out, short)
			}
		}
	}
	slices.Sort(out)
	return out
}

// renderedOf says whether a clip was rendered. It is the plan's record
// alone, see recordShort, and not the file: a short is uploaded and then
// removed from its folder, or written over by hand, and the clip was
// rendered all the same. Where the short is now is shortOf's to say.
func renderedOf(plan Plan, c Clip) bool {
	_, ok := recordOf(plan, c)
	return ok
}

// shortRecord is what a plan says of a clip's short, see recordShort.
type shortRecord struct {
	folder, name string
	// called is the clip's name the short was named by.
	called         string
	size, modified int64
	// made is what the short shows, see madeOf.
	made string
}

// still says whether a file is the one the record was written for.
func (r shortRecord) still(info os.FileInfo) bool {
	return info.Size() == r.size && info.ModTime().UnixNano() == r.modified
}

// recordOf reads what the plan says of a clip's short, if it says
// anything that can be used. A plan is untrusted: the folder must be a
// whole path and the name one the clip's short can have, see ownName, by
// the name the render gave the clip, see recordShort, or for a record
// that does not say, the name its plan gives it.
func recordOf(plan Plan, c Clip) (shortRecord, bool) {
	shorts, _ := plan.Raw[keyShorts].(map[string]any)
	rec, _ := shorts[c.ID].(map[string]any)
	folder, _ := rec[keyFolder].(string)
	name, _ := rec[keyName].(string)
	called, _ := rec[keySlug].(string)
	if called == "" || called != clipSlug(called) {
		called = c.ShortName()
	}
	made, _ := rec[keyMade].(string)
	size, sized := wholeNumber(rec[keySize])
	modified, stamped := wholeNumber(rec[keyModified])
	if filepath.IsAbs(folder) && ownName(called, name) && sized && stamped {
		return shortRecord{folder: folder, name: name, called: called, size: size, modified: modified, made: made}, true
	}
	return shortRecord{}, false
}

// wholeNumber is a whole number as a plan holds it, see decodeJSON.
func wholeNumber(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	return i, err == nil
}

// ownName says whether a file name is one the short of a clip called
// called can have: its name, or that with a number as shortStem gives it,
// slug 2.mp4.
func ownName(called, name string) bool {
	stem, ok := strings.CutSuffix(name, ".mp4")
	if !ok {
		return false
	}
	if stem == called {
		return true
	}
	n, ok := strings.CutPrefix(stem, called+" ")
	return ok && n != "" && n[0] != '0' && len(n) <= 4 && strings.Trim(n, "0123456789") == ""
}

// IsShort says whether a file is the short of a clip of an episode,
// wherever it was rendered into, judged by where the path really leads. A
// short in the folder the settings name for shorts belongs to its episode
// as much as one in the work folder does, and nothing else in that folder
// does, not even a file of the same name another episode wrote.
func (ep *Episode) IsShort(path string) bool {
	if ep.Linked() != "" {
		return false
	}
	// A short is what ffmpeg wrote, so it is on the disk and its path is
	// resolved there, whatever fsys the plans are read from, see files.go.
	real := fileio.ResolvePath(path)
	for _, plan := range ep.Plans() {
		for _, c := range plan.clips {
			if short := shortOf(plan.plan, c); short != "" && short == real {
				return true
			}
		}
	}
	return false
}

// shortStem is the name, without .mp4, a clip's short takes in the folder
// it is rendered into. Two clips of the same words can meet there, so a
// name can be taken by a short this clip did not write. Then the short
// gets a number the way Finder gives one, slug 2, slug 3, and never writes
// over the other. A short the clip wrote there, still as it was written,
// keeps its name, so a render again writes over it and nothing else. A
// name is taken by a short or by the first picture of one, so no short
// takes the pictures of another either.
func shortStem(dir string, plan Plan, c Clip) string {
	// A short of the clip's old words is left to them, see recordShort.
	if rec, ok := recordOf(plan, c); ok && rec.called == c.ShortName() && fileio.ResolvePath(rec.folder) == fileio.ResolvePath(dir) {
		if info, err := os.Stat(filepath.Join(rec.folder, rec.name)); err == nil && rec.still(info) {
			return strings.TrimSuffix(rec.name, ".mp4")
		}
	}
	taken := func(name string) bool {
		_, err := os.Lstat(filepath.Join(dir, name))
		return err == nil
	}
	stem := c.ShortName()
	for n := 2; n <= 9999 && (taken(stem+".mp4") || taken(thumbnailName(stem, 1))); n++ {
		stem = fmt.Sprintf("%s %d", c.ShortName(), n)
	}
	return stem
}

// madeOf is what a render of the clip shows, in short: its pieces, its
// crop, its words and how they look. Two that differ make two shorts.
func madeOf(plan Plan, c Clip) string {
	pieces := slices.Clone(c.Segments)
	for i := range pieces {
		// Who placed the crop, and where the app would have, is on no
		// picture.
		pieces[i].Moved, pieces[i].Auto = false, nil
	}
	body, err := json.Marshal([]any{pieces, c.Rotations, c.CropMarks, c.CaptionY, c.CaptionTimes, c.RemovedWords,
		c.Corrections, plan.CaptionStyle()})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:8])
}

// recordShort writes in a plan where a clip's short was rendered, see
// shortOf: the folder and the name its path really leads to, and the
// size and the modification time it was written with.
//
// The clip c is called what the short was named by, see Transcript.Named,
// and the record keeps that name, so the short is still the clip's own
// once the clip's words change, see recordOf, until the next render names
// it anew. The clip itself is left as it is: noting a short is no edit,
// and an edit before it is still undone after it.
//
// made is what the short shows, see madeOf, as the render read it.
func recordShort(fsys afero.Fs, planPath string, c Clip, short, made string) error {
	// The short is what ffmpeg wrote, so it is on the disk, see files.go.
	real := fileio.ResolvePath(short)
	info, err := os.Stat(real)
	if err != nil {
		return err
	}
	clipID := c.ID
	return editPlan(fsys, planPath, func(top *object, _ []*object) error {
		shorts, ok := top.values[keyShorts].(*object)
		if !ok {
			shorts = newObject()
		}
		rec := newObject()
		rec.set(keyFolder, filepath.Dir(real))
		rec.set(keyName, filepath.Base(real))
		rec.set(keySlug, c.ShortName())
		rec.set(keySize, info.Size())
		rec.set(keyModified, info.ModTime().UnixNano())
		rec.set(keyMade, made)
		shorts.set(clipID, rec)
		top.set(keyShorts, shorts)
		return nil
	})
}

// CaptionLineView is one line of a caption, with the words it is made of.
type CaptionLineView struct {
	Words []WordView `json:"words"`
}

// CaptionView is one caption on the clip's own clock, in the lines the
// render draws it in.
type CaptionView struct {
	Start float64           `json:"start"`
	End   float64           `json:"end"`
	Lines []CaptionLineView `json:"lines"`
	// From and To are where the caption appears and goes on the episode's
	// clock, which the clip timeline draws it by, see EpisodeTime and
	// EpisodeEnd.
	From float64 `json:"from"`
	To   float64 `json:"to"`
	// Up is where the playhead stands for its start and for its end: the
	// first frame of the episode drawn with it up, a frame into its first
	// word where it begins on one, so the word is lit, and the last frame
	// drawn with it up. Pressing an edge of the caption, or an edge
	// dragged, puts the playhead there, see captionUp.
	Up [2]float64 `json:"up"`
	// First and Last are when the word the caption begins on and the word
	// it ends on start in the episode, a word removed among them, which is
	// what a caption moved by hand is kept against, see Caption.Opens.
	First float64 `json:"first"`
	Last  float64 `json:"last"`
	// StartMoved and EndMoved say the caption appears or goes other than
	// where all its words put it: moved by hand, or drawn in with a word
	// taken out at that edge. Either is put back, see SetCaptionTime.
	StartMoved bool `json:"startMoved,omitempty"`
	EndMoved   bool `json:"endMoved,omitempty"`
}

// CaptionStyleView is the caption look with every measure as a share of the
// frame height, which is how the render scales it too. The app can then
// draw the captions over a picture of any size.
type CaptionStyleView struct {
	Font string `json:"font"`
	// Missing is the face the style asks for when this machine has no such
	// face, and Font is then the one the captions are drawn in instead.
	Missing string `json:"missing,omitempty"`
	// Size is the em size to draw at, which is not the size in the caption
	// style: libass takes that as the height of the face, ascent plus
	// descent, while a browser takes a font size as the em square.
	Size float64 `json:"size"`
	// LineHeight is the space from one line to the next, as a share of the
	// em size.
	LineHeight float64 `json:"lineHeight"`
	// ChosenSize is the size the caption style asks for, which is what the
	// size control shows. It is also the size drawn at: a word too wide for
	// the frame is hyphenated rather than made smaller.
	ChosenSize float64 `json:"chosenSize"`
	Bold       bool    `json:"bold"`
	// Weight and Thicken are how libass draws the face at that bold, see
	// Thickening: the browser draws the face at its own weight and grows
	// the letters by Thicken of the em, so the word typed is as heavy and
	// as wide as libass draws it. A browser fakes bold its own way, and on
	// the Mac a word typed in Archivo Black came out lighter and narrower.
	Weight          int     `json:"weight"`
	Thicken         float64 `json:"thicken"`
	MarginV         float64 `json:"marginV"`
	MarginH         float64 `json:"marginH"`
	PadX            float64 `json:"padX"`
	PadY            float64 `json:"padY"`
	Radius          float64 `json:"radius"`
	Primary         string  `json:"primary"`
	Box             string  `json:"box"`
	Highlight       bool    `json:"highlight"`
	HighlightColour string  `json:"highlightColour"`
	// Text and BoxOn are the switches in the captions column: captions at
	// all, and the box behind them. Box keeps its colour either way, which
	// is what the column shows.
	Text  bool `json:"text"`
	BoxOn bool `json:"boxOn"`
}

// CaptionsView is one clip's captions with the look to draw them in.
type CaptionsView struct {
	Captions []CaptionView    `json:"captions"`
	Style    CaptionStyleView `json:"style"`
	// Track names what the captions were made from, see Drawing: the
	// video preview asks for the captions libass draws by it, see
	// Engine.PreviewCaptions, so they are the short's and not a copy of them.
	Track string `json:"track"`
	// Moved is, in the answer to an edit in the caption box, which words
	// of the captions before it these words name by another key, see
	// TypeWord, so a word kept open there follows its word as these
	// captions are drawn.
	Moved   WordMoves `json:"moved,omitempty"`
	drawing *CaptionDrawing
	// Pieces are the clip's pieces the captions were made for. The clip's
	// clock is those pieces with the cuts taken out, so the captions are
	// put back in the episode by them and by no others. A clip that was
	// changed has new pieces before it has new captions, and its captions
	// read by the new pieces jumped to another place and back.
	Pieces []PieceView `json:"pieces"`
	// Splice, on the captions of a step of a drag, says that Captions are
	// only the captions laid out again near what the hand changed, and
	// how the rest are taken from the captions of the clip as it was, see
	// laidNear. Without it, Captions are all of them.
	Splice *Splice `json:"splice,omitempty"`
}

// CaptionDrawing is what a clip's captions are drawn from, by libass, in
// the short and in the video preview alike: the captions laid out in
// lines, their style, and the clip, whose frames say when each is drawn,
// see SourceInfo.CaptionMoment.
type CaptionDrawing struct {
	Laid  []LaidCaption
	Style map[string]any
	Clip  Clip
	// heard and laidIn are the transcript the words came from, see
	// Transcript.source, and the style the captions were laid out in, so
	// a step of a drag knows the captions it can take from this drawing,
	// see laidNear. splice is how such a step made Laid from that
	// drawing's, was, and named is the drawing's name once worked out,
	// see name. heard does not keep the transcript alive: the app keeps
	// hundreds of drawings, and while a video is being heard its
	// transcript is read again as a new one every few seconds.
	heard  weak.Pointer[Transcript]
	laidIn Style
	splice *Splice
	was    *CaptionDrawing
	named  string
	// inHand is a drawing of captions the hand still shapes, a step of a
	// drag, which the video preview only ever shows still, see
	// previewTrackAt.
	inHand bool
}

// InHand says whether d is the drawing of a step of a drag, see inHand.
func (d *CaptionDrawing) InHand() bool { return d.inHand }

// Drawing is what the captions of a view were made from.
func (v *CaptionsView) Drawing() *CaptionDrawing { return v.drawing }

// ClipCaptionsView gives the captions of one clip of a plan, on the clip's
// own clock, in the lines and the look the render uses. It is what the app
// draws over the picture, made by ClipCaptions like the render's, so that
// nothing about captions is decided twice.
func ClipCaptionsView(s PlanSummary, clipID string, t *Transcript, look *Look) (*CaptionsView, error) {
	clip, err := s.clip(clipID)
	if err != nil {
		return nil, err
	}
	return captionsView(s.plan, clip, t, look), nil
}

// CaptionsKeys say, by the clip's ID, everything the captions of each
// clip of a plan are laid out from: the clip as the plan holds it, the
// plan's own look of captions, the look, the language and the words its
// captions can read. Two with the same key are the same captions. A clip with
// no word said in it has no key. The app names every clip's captions by
// its key on every read of a video's state, see ClipEntry.Track, and lays
// them out only when a frame is first dressed with them: a transcript
// read again as the rest of the video is transcribed changes no word of a
// clip transcribed already, and an edit changes one clip. Nil when they
// cannot be said. A key holds for one run of the program, the way the
// app keeps it, and is no name to write down. The map is kept for the
// next call with the same reads, so it is not to be changed.
func CaptionsKeys(s PlanSummary, t *Transcript, look *Look) map[string]string {
	at, ok := look.key()
	if !ok || t == nil {
		return nil
	}
	// The keys are worked out once for each read of the plan, read of the
	// transcript and look, and kept with the plan's read: a video's state
	// is read up to four times a second while work runs, and names them
	// each time.
	kept, err := s.Remember("captions keys", func() (any, error) { return &captionsKeys{}, nil })
	if err != nil {
		return nil
	}
	k := kept.(*captionsKeys)
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.keys != nil && k.t == t && k.at == at {
		return k.keys
	}
	keys, err := captionsKeysOf(s, t, at)
	if err != nil {
		return nil
	}
	k.t, k.at, k.keys = t, at, keys
	return keys
}

// captionsKeys are the keys of a read of a plan's captions, for the read
// of the transcript and the look they were worked out for last.
type captionsKeys struct {
	mu   sync.Mutex
	t    *Transcript
	at   string
	keys map[string]string
}

// captionsKeysOf works the keys of CaptionsKeys out.
func captionsKeysOf(s PlanSummary, t *Transcript, at string) (map[string]string, error) {
	// The plan's part is written once for each read of it, whatever the
	// transcript: each clip as the plan holds it, and the plan's own look
	// of captions, which every clip shares, as one sum.
	kept, err := s.Remember("captions keys of the plan", func() (any, error) {
		style, err := json.Marshal(s.plan.CaptionStyle())
		if err != nil {
			return nil, err
		}
		clips := make([][]byte, len(s.clips)+1)
		clips[len(s.clips)] = binary.LittleEndian.AppendUint64(nil, maphash.Bytes(captionsSeed, style))
		for i, clip := range s.clips {
			if clips[i], err = json.Marshal(clip); err != nil {
				return nil, err
			}
		}
		return clips, nil
	})
	if err != nil {
		return nil, err
	}
	plan := kept.([][]byte)
	head := append(append(append(append([]byte(at), 0), t.Language()...), 0), plan[len(s.clips)]...)
	keys := make(map[string]string, len(s.clips))
	b := make([]byte, 0, 8192)
	for i, clip := range s.clips {
		if len(spanWords(clip, t.Words)) == 0 {
			// No word said in it, so no caption: nothing to name.
			continue
		}
		b = append(append(append(b[:0], head...), plan[i]...), 0)
		// Every word the clip's captions can read, from a little before
		// its first piece to a little after its last, see nearClip: a few
		// words more than it says change its key a little more often, and
		// they are read without making a list of them.
		for _, w := range nearClip(clip, t.Words) {
			b = binary.LittleEndian.AppendUint64(b, math.Float64bits(w.Start))
			b = binary.LittleEndian.AppendUint64(b, math.Float64bits(w.End))
			b = append(append(b, w.Text...), 0)
		}
		keys[clip.ID] = strconv.FormatUint(maphash.Bytes(captionsSeed, b), 36)
	}
	return keys, nil
}

// captionsSeed is what the keys of captions are summed with, one for each
// run of the program, which is as long as a key is kept, see CaptionsKeys.
var captionsSeed = maphash.MakeSeed()

// spanWords are the words of the episode from the start of a clip's first
// piece to the end of its last, the words Said looks among.
func spanWords(clip Clip, words []timed.Cue) []timed.Cue {
	if len(clip.Segments) == 0 {
		return nil
	}
	from, to := clip.Segments[0].Start, clip.Segments[len(clip.Segments)-1].End
	first := sort.Search(len(words), func(i int) bool { return words[i].End > from })
	last := first + sort.Search(len(words)-first, func(i int) bool { return words[first+i].Start >= to })
	return words[first:last]
}

// ClipShareTime is the moment of the episode a share of one clip shows,
// see ShareTime.
func ClipShareTime(s PlanSummary, clipID string, share float64) (float64, error) {
	clip, err := s.clip(clipID)
	if err != nil {
		return 0, err
	}
	return ShareTime(clip, share), nil
}

// ShapedView is what a gesture makes of a clip, with the captions the clip
// would have, for the clip timeline and the video preview while the hand
// moves. Nothing is written.
type ShapedView struct {
	Shaped
	Captions *CaptionsView `json:"captions"`
}

// ShapeClipView works out what a gesture makes of a clip and its captions,
// see ShapeClip.
//
// was is the drawing of the clip's captions as the interface shows them,
// before the hand took hold, or nil. The captions the gesture leaves as
// they were are taken from it, and only those near what it changed are
// laid out again and sent, see laidNear.
func ShapeClipView(s PlanSummary, clipID string, g Gesture, t *Transcript, keepPause float64,
	look *Look, was *CaptionDrawing) (*ShapedView, error) {
	// The clip's own words are made once, here: the gesture, where the
	// captions go and the captions themselves each made them again, a copy
	// of every word of the video each time a clip has a correction.
	if clip, err := s.clip(clipID); err == nil {
		t = t.Of(clip)
	}
	shaped, err := ShapeClip(s, clipID, g, t, keepPause, look.fonts())
	if err != nil {
		return nil, err
	}
	view := captionsViewFrom(was, s.plan, shaped.Clip, t, look)
	view.drawing.inHand = true
	return &ShapedView{Shaped: shaped, Captions: view}, nil
}

// ShapeCaptionTime works out the captions of a clip with the edge of one
// where the hand has it, the words it crosses taken out or put back, and
// writes nothing. It is what SetCaptionTime saves when the hand lets go,
// see moveCaptionEdge.
func ShapeCaptionTime(s PlanSummary, clipID string, word float64, edge string, at float64,
	toWords bool, t *Transcript, look *Look) (*CaptionsView, error) {
	clip, err := s.clip(clipID)
	if err != nil {
		return nil, err
	}
	// The clip's own words are made once, see ShapeClipView.
	t = t.Of(clip)
	moved, err := moveCaptionEdge(s.plan, clip, word, edge, at, toWords, t, look)
	if err != nil {
		return nil, err
	}
	view := captionsView(moved.plan, moved.clip, t, look)
	view.drawing.inHand = true
	return view, nil
}

// planClip finds one clip of a plan, read from its file, for an edit,
// which reads the plan as it is under editPlan's lock. A view takes the
// plan its video's Episode holds, see PlanSummary.clip.
func planClip(fsys afero.Fs, planPath, clipID string) (Plan, Clip, error) {
	plan, clips, err := LoadClips(fsys, planPath)
	if err != nil {
		return Plan{}, Clip{}, err
	}
	clip, err := findIn(clips, clipID, planPath)
	return plan, clip, err
}

// clip finds one clip of the summary's plan, by its id or its file name.
func (s PlanSummary) clip(clipID string) (Clip, error) {
	return findIn(s.clips, clipID, s.Path)
}

// findIn finds the clip of clips with the id or the file name clipID.
func findIn(clips []Clip, clipID, planPath string) (Clip, error) {
	for _, c := range clips {
		if c.ID == clipID || c.Basename() == clipID {
			return c, nil
		}
	}
	return Clip{}, fmt.Errorf("no clip %s in %s", runes.Scrub(clipID, 60), filepath.Base(planPath))
}

// Look is how the captions of a clip are made: the caption style the
// render puts on the clips, see Options.CaptionLook, and the frames of the
// episode the short is made of, which they are timed on, see ClipDrawing.
// A nil Look is the plan's own style on no frames.
type Look struct {
	Style  map[string]any
	Source SourceInfo
	// Fonts are the faces the captions are measured and drawn in, the
	// machine's, see Machine.Fonts. The app always sets it, so the caption
	// box measures a face of the machine the way the short draws it.
	// Empty, the bundled ones alone, which only a test wants.
	Fonts *Fonts
}

// key says what l lays captions out by, the style, the video and the
// faces as they were read last, so two looks with the same key lay out
// the same. false when it cannot be said, and then nothing is kept.
func (l *Look) key() (string, bool) {
	if l == nil {
		return "", true
	}
	style, err := json.Marshal(l.Style)
	if err != nil {
		return "", false
	}
	return fmt.Sprintf("%s\x00%+v\x00%p\x00%d", style, l.Source, l.Fonts, l.Fonts.generation()), true
}

// lookOnly are the parts of a caption style that change how the captions
// look and never which words a caption holds or when it shows: the
// colours and the height. A style that differs only in these lays the
// captions out the same, so the cards of what was said stay as they were,
// see layoutKey.
var lookOnly = []string{"primary", "outline_colour", "back_colour", "highlight_colour", "margin_v"}

// layoutKey is key without lookOnly: two looks with the same layoutKey
// lay the captions out in the same words at the same times, whatever
// colour or height they are drawn in.
func (l *Look) layoutKey() (string, bool) {
	if l == nil {
		return "", true
	}
	style := maps.Clone(l.Style)
	for _, k := range lookOnly {
		delete(style, k)
	}
	return (&Look{Style: style, Source: l.Source, Fonts: l.Fonts}).key()
}

// fonts are the faces of l, the bundled ones when l has none.
func (l *Look) fonts() *Fonts {
	if l == nil {
		return nil
	}
	return l.Fonts
}

// source is the video the captions of l are timed on, nothing known of
// it when l is nil.
func (l *Look) source() SourceInfo {
	if l == nil {
		return SourceInfo{}
	}
	return l.Source
}

// drawing is what the captions of clip of plan are drawn from in l, made
// from was where a gesture changed the clip, see clipDrawingFrom.
func (l *Look) drawing(was *CaptionDrawing, plan Plan, clip Clip, t *Transcript) *CaptionDrawing {
	if l == nil || l.Style == nil {
		var source SourceInfo
		if l != nil {
			source = l.Source
		}
		return clipDrawingFrom(was, plan.CaptionStyle(), clip, t, source, l.fonts())
	}
	return clipDrawingFrom(was, l.Style, clip, t, l.Source, l.Fonts)
}

// captionStyle is the plan's own look for the captions of clip, which is
// how a gesture tells the words its edges land on, see ShowWords.
func captionStyle(plan Plan, clip Clip) map[string]any {
	return clipStyle(plan.CaptionStyle(), clip)
}

// ClipDrawing is what the captions of clip are drawn from, in style, made
// of the words of t on the frames of source: the one way they are made,
// for the short and for the video preview alike. The clip is put on the
// frames the render cuts on, see OnFrames, and its own caption line is
// taken, see clipStyle. The video preview once made its captions from the
// clip as the plan has it, a fraction of a millisecond off the frames at
// 29.97 frames a second, and lit a word a frame earlier or later than the
// short on about a third of the clips of several pieces.
func ClipDrawing(style map[string]any, clip Clip, t *Transcript, source SourceInfo, fonts *Fonts) *CaptionDrawing {
	return clipDrawingFrom(nil, style, clip, t, source, fonts)
}

// clipDrawingFrom is ClipDrawing for a clip a gesture changed, which takes
// the captions the change left as they were from was, the drawing of the
// clip before it, see laidNear. was may be nil.
func clipDrawingFrom(was *CaptionDrawing, style map[string]any, clip Clip, t *Transcript, source SourceInfo,
	fonts *Fonts) *CaptionDrawing {
	clip = source.OnFrames(clip)
	style = clipStyle(style, clip)
	s := fonts.Style(style)
	d := &CaptionDrawing{Style: style, Clip: clip, heard: weak.Make(t.source()), laidIn: s}
	if laid, cut, ok := laidNear(was, clip, t, s); ok {
		d.Laid, d.splice, d.was = laid, &cut, was
		return d
	}
	d.Laid = ClipCaptions(clip, t, s)
	return d
}

// ArrivingCaptionsView is the captions of a clip on its way, from the
// pieces the plan builder says it keeps and the words said in them, laid
// out the way a written clip's are, in the style of the clip set it goes
// into. It is nil until the builder has them.
func ArrivingCaptionsView(s PlanSummary, u runlog.Underway, t *Transcript,
	look *Look) *CaptionsView {
	if len(u.Pieces) == 0 {
		return nil
	}
	var clip Clip
	for _, p := range u.Pieces {
		clip.Segments = append(clip.Segments, Segment{Start: p[0], End: p[1]})
	}
	if len(Said(clip, t.Words)) == 0 {
		return nil
	}
	return captionsView(s.plan, clip, t, look)
}

func captionsView(plan Plan, clip Clip, t *Transcript, look *Look) *CaptionsView {
	return captionsViewFrom(nil, plan, clip, t, look)
}

// captionsViewFrom is captionsView for a clip a gesture changed, from was,
// the drawing of its captions before, see ShapeClipView. was may be nil.
func captionsViewFrom(was *CaptionDrawing, plan Plan, clip Clip, t *Transcript, look *Look) *CaptionsView {
	return clipCaptionsView(was, plan, clip, t.around(clip).Of(clip), look)
}

// clipCaptionsView is captionsViewFrom from the clip's own words, see Of.
func clipCaptionsView(was *CaptionDrawing, plan Plan, clip Clip, t *Transcript, look *Look) *CaptionsView {
	drawing := look.drawing(was, plan, clip, t)
	clip, laid := drawing.Clip, drawing.Laid
	s := look.fonts().Style(drawing.Style)

	// The render authors every measure against a 1920 pixel tall frame and
	// scales by the real height.
	const authored = 1920.0
	em := s.fonts.Scale(s.Font)
	weight, thicken := s.fonts.Thickening(s.Font, s.Bold)
	pieces := pieceViews(clip.Segments)
	view := &CaptionsView{Captions: []CaptionView{}, Pieces: pieces, Style: CaptionStyleView{
		Font: s.Font, Missing: s.Missing, Size: s.Size * em / authored, LineHeight: 1 / em,
		ChosenSize: s.Size, Bold: s.Bold != 0, Weight: weight, Thicken: thicken,
		MarginV: s.MarginV / authored, MarginH: s.MarginH / authored,
		PadX: s.BoxPadX / authored, PadY: s.BoxPadY / authored,
		Radius: s.Radius / authored, Primary: WebColour(s.Primary),
		Box: WebColour(s.BackColour), Highlight: s.Highlight,
		HighlightColour: s.HighlightWeb(), Text: s.Text, BoxOn: s.Box,
	}}
	view.drawing = drawing
	view.Track = view.drawing.name()
	// Kept, so a step of a drag made from this drawing is named without
	// going over all of its captions again, see name. Set before the
	// drawing is handed on, so nothing reads it while it is written. The
	// drawing it was made from is let go then: each step of a drag held
	// the one before, and a long drag held every one of them.
	drawing.named, drawing.was = view.Track, nil
	if s.BorderStyle != 3 && s.BorderStyle != 4 {
		view.Style.Box = "rgba(0, 0, 0, 0)"
	}
	// Only the captions laid out again, on a step of a drag, with the
	// words said in them.
	words := t.Words
	if cut := drawing.splice; cut != nil {
		view.Splice = cut
		laid = laid[cut.Head : cut.Head+cut.fresh]
		// A step that laid nothing out again, an edge snapped back to the
		// word it was on, says no word.
		words = nil
		if len(laid) > 0 {
			words = t.WordsBetween(EpisodeTime(clip, laid[0].Start)-1, EpisodeTime(clip, laid[len(laid)-1].End)+1)
		}
	}
	said := Said(clip, words)
	for _, c := range laid {
		item := CaptionView{Start: c.Start, End: c.End, Lines: []CaptionLineView{},
			From: EpisodeTime(clip, c.Start), To: EpisodeEnd(clip, math.Min(c.End, clipLength(clip))),
			Up: look.source().captionUp(clip, c)}
		if len(c.Words) > 0 {
			item.First, item.Last = c.Opens, c.Closes
			item.StartMoved, item.EndMoved = c.startMoved, c.endMoved
		}
		for _, line := range c.Lines {
			row := CaptionLineView{Words: []WordView{}}
			for _, w := range line {
				word := WordView{Start: w.Start, End: w.End, Text: runes.Scrub(w.Text, 200),
					At: wordAt(clip, w.Start), Until: EpisodeEnd(clip, w.End)}
				// The word of the episode it stands for, the one a correction
				// in the caption box is kept against, and all of it.
				if at, ok := SaidWord(clip, said, (w.Start+w.End)/2); ok {
					if heard, ok := t.HeardAt(at.Start); ok {
						start := heard.Start
						word.Said, word.Whole = &start, runes.Scrub(heard.Text, 200)
						if len(strings.Fields(heard.Text)) > 1 {
							part := t.PartOf(heard, at)
							word.Part = &part
						}
						word.Room = typingRoom(heard.Text, word.Part)
						part, says := 0, strings.Fields(word.Whole)
						if word.Part != nil {
							part = *word.Part
						}
						word.Key = partWordKey(t.keyOf(heard), part)
						if part < len(says) {
							word.Says = says[part]
						}
					}
				}
				row.Words = append(row.Words, word)
			}
			item.Lines = append(item.Lines, row)
		}
		view.Captions = append(view.Captions, item)
	}
	var spans [][2]float64
	for _, c := range view.Captions {
		for _, l := range c.Lines {
			for _, w := range l.Words {
				spans = append(spans, [2]float64{w.At, w.Until})
			}
		}
	}
	land, since := LandOn(spans, look.source().frameLength(), false)
	n := 0
	for _, c := range view.Captions {
		for _, l := range c.Lines {
			for k := range l.Words {
				l.Words[k].Land, l.Words[k].Since = land[n], since[n]
				n++
			}
		}
	}
	return view
}

// captionUp is where the playhead stands for the start and the end of a
// caption of a clip, see CaptionView.Up. A word starts between two frames,
// and the frame that holds its start begins before it, where the caption
// is not up yet: the user saw nothing in the video preview to snap to, and
// the caption before it on pressing the edge. So a caption that begins on
// its first word is stood a frame into it, or half way into a word too
// short for that. Never before the first frame of the short that starts
// at or after the hundredth the caption file puts its start on.
func (s SourceInfo) captionUp(clip Clip, c LaidCaption) [2]float64 {
	frame := s.frameLength()
	into := c.Start
	if len(c.Lines) > 0 && len(c.Lines[0]) > 0 {
		if w := c.Lines[0][0]; math.Abs(w.Start-c.Start) < 1e-6 {
			into = math.Min(w.Start+frame, (w.Start+w.End)/2)
		}
	}
	// On the episode's frames, which the short's are, so a caption the
	// clip took over from before a change of its pieces stands where it
	// stood, see Splice.
	first := s.frameStartHolding(EpisodeTime(clip, into))
	if appears := EpisodeTime(clip, c.Start) - 0.005; s.FPSNum > 0 && s.FPSDen > 0 && s.keptAt(s.frameHolding(appears)) < appears {
		first = math.Max(first, s.keptAt(s.frameHolding(appears)+1))
	}
	end := EpisodeEnd(clip, math.Min(c.End, clipLength(clip)))
	return [2]float64{first, s.frameBefore(end)}
}

// frameLength is how long a frame of the video lasts, in seconds, or a
// frame at 30 a second where the rate is not known.
func (s SourceInfo) frameLength() float64 {
	if s.FPSNum > 0 && s.FPSDen > 0 {
		return float64(s.FPSDen) / float64(s.FPSNum)
	}
	return 1 / 30.0
}

// frameBefore is the start of the last frame before the one that holds a
// moment, where the playhead stands for something that ends there.
func (s SourceInfo) frameBefore(at float64) float64 {
	if s.FPSNum <= 0 || s.FPSDen <= 0 {
		return num.RoundTo(at, 3)
	}
	return s.keptAt(max(s.frameHolding(at)-1, 0))
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + itoa(n)
	}
	return itoa(n)
}
