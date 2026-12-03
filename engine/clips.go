package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/afero"

	"framefairy/engine/num"
	"framefairy/engine/runes"
)

// Segment is one continuous part of the source that ends up in a clip.
type Segment struct {
	Start float64
	End   float64
	// CropX is the left edge of the crop in source pixels. Nil means centred.
	CropX *int
	// Moved means a person placed the crop by hand. The automatic placement
	// is kept in the plan as crop_x_auto.
	Moved bool
	// Auto is where the app placed the crop, on the picture as filmed, the
	// default a person can bring the crop frame back to. Nil means
	// centred, and so it is for a piece turned, whose crop the app centres.
	Auto *int
	// Rotate is how far the piece is rotated, in degrees to the left: 0,
	// 90, 180 or 270, by the stretch of the clip's rotations it lies in.
	// The crop is placed on the picture rotated. The keyframes that steer
	// it are the clip's, see cropTrack.
	Rotate int
}

// Duration of the segment in seconds.
func (s Segment) Duration() float64 { return s.End - s.Start }

// Clip is one short, as the plan describes it.
type Clip struct {
	ID       string
	Slug     string
	Title    string
	Segments []Segment
	// Rotations is the stretches of the video a person rotated, in order,
	// see Rotation. Each piece's Rotate is read from them.
	Rotations []Rotation
	// Rejected clips stay in the plan but are left out of a full render.
	Rejected bool
	// CaptionY is where the captions sit in this clip, as the distance from
	// the bottom of a 1080x1920 frame, when it was placed by hand. Nil means
	// the place the caption style gives.
	CaptionY *float64
	// CaptionTimes are captions moved by hand, where the timing of the
	// words is a little off from what is heard. Each is kept against the
	// word a caption begins or ends on, by that word's key, see saidKey,
	// so it survives the clip's pieces moving, the captions breaking in
	// other places and the silence level moving the word.
	CaptionTimes map[string]CaptionTime
	// RemovedWords are the words the clip does not show, removed in the
	// caption box or with a caption on the clip timeline, see
	// RemovedWords. They are the clip's, and go with it.
	RemovedWords RemovedWords
	// Corrections are what the words of the clip read where they were
	// heard wrong, typed in the caption box, by the millisecond the word
	// heard starts in the episode, see Transcript.Of. They are the clip's,
	// and go with it.
	Corrections map[string]string
	// Thumbnails are the moments of the episode the render takes a picture
	// of the short at, in time order. Only moments inside a kept piece are
	// here: one a trim or a cut left outside stays in the plan and comes
	// back when the piece does.
	Thumbnails []float64
	// CropMarks are the crops placed by hand on frames of the clip, in
	// time order, see CropMark: those inside a kept piece, and the one
	// each edge or cut carries, on the frame it carries it to, see carry.
	CropMarks []CropMark
	// Found is where the clip's outer edges were before anything changed
	// them, start and end in seconds of the episode, so a double-click on an
	// edge can put it back. It is written the first time a clip's pieces
	// change, so a clip that was never changed has none and needs none. Nil
	// when it is not there or not two numbers in order.
	Found *[2]float64
	// PlanID is the training record the clip was proposed in, when it is
	// another than the plan's. A search carried on with Continue asks the
	// model again, with a prompt of its own, and adds what it answers to
	// the plan of the search that stopped. A decision about such a clip
	// belongs to the answer it came from, see RecordDecision. Empty for
	// every other clip, whose record is the plan's.
	PlanID string
}

// MaxThumbnails is how many pictures one clip may ask for.
const MaxThumbnails = 50

// CaptionTime is when a caption that begins on a word is shown, and when a
// caption that ends on a word goes, in seconds of the episode. Either may
// be unset.
type CaptionTime struct {
	Start *float64
	End   *float64
}

// Duration of the finished clip in seconds.
func (c Clip) Duration() float64 {
	lengths := make([]float64, len(c.Segments))
	for i, s := range c.Segments {
		lengths[i] = s.Duration()
	}
	return num.Sum(lengths)
}

// Basename is the name of the clip's files in the episode's work folder,
// its captions and its preview.
func (c Clip) Basename() string {
	if c.Slug != "" {
		return c.ID + "_" + c.Slug
	}
	return c.ID
}

// ShortName is the name of the clip's short, without .mp4: the clip's
// words alone, without its id, or clip for a clip with no words.
func (c Clip) ShortName() string {
	if c.Slug != "" {
		return c.Slug
	}
	return "clip"
}

// Clip ids and slugs become both filenames and ffmpeg filter-graph tokens, so
// they are restricted to a character set that is inert in both. Everything
// else is collapsed to a hyphen rather than rejected, so a plausible-looking
// name still produces a usable file.
var unsafeNameRe = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// SanitiseName restricts a name to letters, digits, hyphen and underscore,
// at most 64 of them. A longer one is cut after its last whole word that
// fits, so it ends on a letter and is the same name when made again: a
// German title spelled out in plain letters grew past 64, was cut in a
// word and could end in a hyphen, which recordOf then refused.
func SanitiseName(value, fallback string) string {
	cleaned := strings.Trim(unsafeNameRe.ReplaceAllString(value, "-"), "-_")
	if len(cleaned) > 64 {
		cut := cleaned[:64]
		if cleaned[64] != '-' {
			if i := strings.LastIndex(cut, "-"); i > 0 {
				cut = cut[:i]
			}
		}
		cleaned = strings.Trim(cut, "-_")
	}
	if cleaned == "" {
		return fallback
	}
	return cleaned
}

// ParseTime accepts seconds as a number, or a timecode string like
// 00:14:23.500.
func ParseTime(value any) (float64, error) {
	bad := func() error { return renderErr("invalid time value: %s", quoteValue(value)) }
	var seconds float64
	switch v := value.(type) {
	case bool, nil:
		return 0, bad()
	case float64, int, json.Number:
		f, ok := num.AsFloat(v)
		if !ok {
			return 0, bad()
		}
		seconds = f
	default:
		text := runes.Trim(num.FormatValue(value))
		if !strings.Contains(text, ":") {
			f, ok := num.Parse(text)
			if !ok {
				return 0, renderErr("not a time: %s", runes.Quote(text))
			}
			seconds = f
		} else {
			parts := strings.Split(strings.ReplaceAll(text, ",", "."), ":")
			if len(parts) > 3 {
				return 0, renderErr("invalid timecode: %s", quoteValue(value))
			}
			numbers := make([]float64, 0, 3)
			for _, p := range parts {
				f, ok := num.Parse(p)
				if !ok {
					return 0, renderErr("invalid timecode: %s", quoteValue(value))
				}
				numbers = append(numbers, f)
			}
			for len(numbers) < 3 {
				numbers = append([]float64{0}, numbers...)
			}
			seconds = float64(numbers[0]*3600) + float64(numbers[1]*60) + numbers[2]
		}
	}
	// NaN and infinity survive parsing and then compare false against
	// everything, which would sail straight through the ordering checks.
	if !num.IsFinite(seconds) || seconds < 0 {
		return 0, bad()
	}
	return seconds, nil
}

// quoteValue writes a value of a plan for an error message, text in quotes.
func quoteValue(v any) string {
	if s, ok := v.(string); ok {
		return runes.Quote(s)
	}
	return num.FormatValue(v)
}

// MaxSegments keeps the filter graph, which travels as a single command line
// argument, well clear of the operating system's argument size limit.
const MaxSegments = 300

// MaxClips is far more clips than a search asks for, and few enough that a
// file claiming a hundred thousand of them does not go on screen as a
// hundred thousand rows.
const MaxClips = 1000

// Plan is a clip plan as read from disk. Raw keeps everything in the file,
// including fields this version does not know about.
type Plan struct {
	Raw map[string]any
}

// CaptionStyle is the plan's caption_style object, or nil.
func (p Plan) CaptionStyle() map[string]any {
	style, _ := p.Raw[keyCaptionStyle].(map[string]any)
	out := map[string]any{}
	for k, v := range style {
		out[k] = v
	}
	return out
}

// PlannedWith is the settings stamp a plan was made under, or nil.
func (p Plan) PlannedWith() map[string]any {
	made, _ := p.Raw[keyPlannedWith].(map[string]any)
	return made
}

func decodeJSON(data []byte, into any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode(into)
}

// MaxEpisodeSeconds is as far into an episode as a plan may point. A
// hundred hours is longer than any episode and short of the numbers a
// broken or invented plan carries.
const MaxEpisodeSeconds = 100 * 3600

// LoadClips reads and validates a clip plan. The plan is treated as untrusted
// input, because it is generated from transcript text.
func LoadClips(fsys afero.Fs, path string) (Plan, []Clip, error) {
	data, err := afero.ReadFile(fsys, path)
	if err != nil {
		return Plan{}, nil, err
	}
	return parseClips(data)
}

// parseClips is LoadClips of the bytes of a plan file.
func parseClips(data []byte) (Plan, []Clip, error) {
	var top any
	if err := decodeJSON(data, &top); err != nil {
		return Plan{}, nil, err
	}
	raw, ok := top.(map[string]any)
	if !ok {
		return Plan{}, nil, renderErr("clip plan must be a JSON object")
	}
	entriesAny, present := raw[keyClips]
	if !present {
		entriesAny = []any{}
	}
	entries, ok := entriesAny.([]any)
	if !ok {
		return Plan{}, nil, renderErr(`"clips" must be a list`)
	}
	if len(entries) > MaxClips {
		return Plan{}, nil, renderErr("the plan holds %d clips, the limit is %d",
			len(entries), MaxClips)
	}

	var clips []Clip
	for i, entryAny := range entries {
		index := i + 1
		entry, ok := entryAny.(map[string]any)
		if !ok {
			return Plan{}, nil, renderErr("clip %d is not an object", index)
		}
		clip, ok, err := readClip(entry, index)
		if err != nil {
			return Plan{}, nil, err
		}
		if ok {
			clips = append(clips, clip)
		}
	}

	// A clip is addressed by its id: every edit the app makes names one.
	// Two clips with the same id would mean edits landing on whichever comes
	// first, quietly, so a plan like that is not a plan.
	named := map[string]int{}
	for i, clip := range clips {
		if first, dup := named[clip.ID]; dup {
			return Plan{}, nil, renderErr("clips %d and %d are both called %s, "+
				"and an edit names the clip it belongs to", first, i+1, runes.Quote(clip.ID))
		}
		named[clip.ID] = i + 1
	}

	// Two clips resolving to the same basename would silently overwrite each
	// other's output, and sanitising makes collisions more likely rather than
	// less. "a/b" and "a-b" both land on "a-b".
	seen := map[string]int{}
	for i, clip := range clips {
		if first, dup := seen[clip.Basename()]; dup {
			return Plan{}, nil, renderErr("clips %d and %d both resolve to the name %s, "+
				"which would overwrite one output", first, i+1, runes.Quote(clip.Basename()))
		}
		seen[clip.Basename()] = i + 1
	}
	return Plan{Raw: raw}, clips, nil
}

// --------------------------------------------------------------------------
// geometry
// --------------------------------------------------------------------------

// validRotate says whether a piece may be rotated by so many degrees: a
// quarter of a circle at a time, the way Preview and Photos rotate.
func validRotate(degrees int) bool {
	return degrees == 0 || degrees == 90 || degrees == 180 || degrees == 270
}

// Rotated is the picture as a piece rotated by so many degrees to the left
// shows it: a quarter turn either way swaps its width and its height.
func (s SourceInfo) Rotated(degrees int) SourceInfo {
	if degrees == 90 || degrees == 270 {
		s.Width, s.Height = s.Height, s.Width
	}
	return s
}

// CropWindow is the source-pixel rectangle that fills the output aspect
// ratio. Height is used in full whenever the source is wider than the target
// ratio, which is always the case cutting 9:16 out of 16:9.
func CropWindow(source SourceInfo, outW, outH int) (int, int) {
	ratio := float64(outW) / float64(outH)
	cropW := num.Round(float64(source.Height) * ratio)
	cropH := source.Height
	if cropW > source.Width {
		cropW = source.Width
		cropH = num.Round(float64(source.Width) / ratio)
	}
	// yuv420p needs even dimensions.
	cropW -= cropW % 2
	cropH -= cropH % 2
	return cropW, cropH
}

// ClampCropX keeps a crop inside the frame and on an even pixel.
func ClampCropX(cropX *int, cropW, sourceW int) int {
	x := (sourceW - cropW) / 2
	if cropX != nil {
		x = *cropX
	}
	x = max(0, min(x, sourceW-cropW))
	return x - x%2
}

func intPtr(n int) *int { return &n }

func itoa(n int) string { return strconv.Itoa(n) }

// readCaptionTimes takes the captions moved by hand out of a plan, which is
// untrusted like the rest of it. A key that is not one of a word said, see
// saidKey, a time that is not a moment of an episode, and anything that is
// not what it should be are left out, and the caption is where the words
// put it.
func readCaptionTimes(raw any) map[string]CaptionTime {
	fields, ok := raw.(map[string]any)
	if !ok || len(fields) == 0 {
		return nil
	}
	out := map[string]CaptionTime{}
	for key, value := range fields {
		if !isSaidKey(key) {
			continue
		}
		edges, ok := value.(map[string]any)
		if !ok {
			continue
		}
		var t CaptionTime
		for name, into := range map[string]**float64{"start": &t.Start, "end": &t.End} {
			v, ok := num.AsFloat(edges[name])
			if ok && num.IsFinite(v) && v >= 0 && v <= MaxEpisodeSeconds {
				*into = &v
			}
		}
		if t.Start != nil || t.End != nil {
			out[key] = t
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// isSaidKey says whether a key is one of a word said: the key of a heard
// word, then which of its words after a slash when it is not the first,
// or from before, the bare millisecond the word starts at on the sound.
// A word is at most 60 characters, so it says at most 30 words.
func isSaidKey(key string) bool {
	base, part, split := strings.Cut(key, "/")
	_, heard, ok := parseWordKey(base)
	if !ok || !split {
		return ok
	}
	n, err := strconv.Atoi(part)
	return heard && err == nil && n >= 1 && n < 30 && strconv.Itoa(n) == part
}

// readThumbnails takes the moments a clip's pictures are taken at out of a
// plan, which is untrusted like the rest of it. A moment is kept only if it
// is a number inside a piece the clip keeps, each once to the millisecond,
// in time order and no more than MaxThumbnails of them. Anything else is
// left out, and the render takes no picture for it.
func readThumbnails(raw any, segments []Segment) []float64 {
	list, ok := raw.([]any)
	if !ok || len(list) == 0 {
		return nil
	}
	seen := map[int64]bool{}
	var out []float64
	for i, item := range list {
		if i >= 4*MaxThumbnails {
			break
		}
		at, ok := num.AsFloat(item)
		if !ok || !num.IsFinite(at) {
			continue
		}
		// Kept to the millisecond, and judged as kept: 0.9996 in a piece
		// that ends at 1 is 1, which is past it.
		at = num.RoundTo(at, 3)
		if !insidePieces(segments, at) {
			continue
		}
		key := int64(math.Round(at * 1000))
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, at)
	}
	sort.Float64s(out)
	if len(out) > MaxThumbnails {
		out = out[:MaxThumbnails]
	}
	return out
}

// readFound takes a clip's first edges out of a plan, which is untrusted:
// two finite numbers, the start before the end, or nothing.
func readFound(raw any) *[2]float64 {
	list, ok := raw.([]any)
	if !ok || len(list) != 2 {
		return nil
	}
	start, ok1 := num.AsFloat(list[0])
	end, ok2 := num.AsFloat(list[1])
	if !ok1 || !ok2 || !num.IsFinite(start) || !num.IsFinite(end) || start < 0 || end <= start {
		return nil
	}
	return &[2]float64{num.RoundTo(start, 3), num.RoundTo(end, 3)}
}

// readClip reads clip number index of a plan, entry, the one reading of a
// clip there is: its pieces, their crop and turns, and the keyframes it
// shows and steers by. It answers false for a clip with no pieces, which
// a plan leaves out.
func readClip(entry map[string]any, index int) (Clip, bool, error) {
	rawSegmentsAny, present := entry[keySegments]
	if !present {
		rawSegmentsAny = []any{}
	}
	rawSegments, ok := rawSegmentsAny.([]any)
	if !ok {
		return Clip{}, false, renderErr(`clip %d: "segments" must be a list`, index)
	}
	if len(rawSegments) > MaxSegments {
		return Clip{}, false, renderErr("clip %d has %d segments, the limit is %d",
			index, len(rawSegments), MaxSegments)
	}
	spans, rerr := readRotations(entry[keyRotations])
	if rerr != nil {
		return Clip{}, false, renderErr("clip %d: %s", index, rerr.Error())
	}
	var segments []Segment
	var uprights []framed
	for _, segAny := range rawSegments {
		seg, ok := segAny.(map[string]any)
		if !ok {
			return Clip{}, false, renderErr("clip %d: segment is not an object", index)
		}
		cropX, err := readCropX(seg, keyCropX)
		if err != nil {
			return Clip{}, false, err
		}
		startAny, okS := seg[keyStart]
		endAny, okE := seg[keyEnd]
		if !okS {
			return Clip{}, false, renderErr(`clip %d: a segment has no "start"`, index)
		}
		if !okE {
			return Clip{}, false, renderErr(`clip %d: a segment has no "end"`, index)
		}
		start, err := ParseTime(startAny)
		if err != nil {
			return Clip{}, false, err
		}
		end, err := ParseTime(endAny)
		if err != nil {
			return Clip{}, false, err
		}
		// A piece that ends where it starts, or before it, cannot be cut
		// out of the episode. ffmpeg would be handed a negative length
		// and fail somewhere far from the cause.
		if end <= start {
			return Clip{}, false, renderErr("clip %d: a segment ends at %s and starts at %s",
				index, num.Fixed(end, 3), num.Fixed(start, 3))
		}
		// A moment in an episode, not an arbitrary number. Anything
		// outside this is a broken plan, and it would reach ffmpeg as a
		// seek nobody can make.
		if start < 0 || end > MaxEpisodeSeconds {
			return Clip{}, false, renderErr("clip %d: a segment lies outside the video, "+
				"which cannot be longer than %d hours", index, MaxEpisodeSeconds/3600)
		}
		// A piece in a stretch a person rotated has its crop on the
		// picture as it stands rotated, kept apart from the crop it
		// has unrotated, see keyCropXTurned.
		_, moved := seg[keyCropXAuto]
		auto := cropX
		if moved {
			if auto, err = readCropX(seg, keyCropXAuto); err != nil {
				return Clip{}, false, err
			}
		}
		uprights = append(uprights, framed{cropX, moved, auto})
		rotate := RotationAt(spans, start)
		if rotate != 0 {
			cropX, moved = nil, false
			if value, present := seg[keyCropXTurned]; present && value != nil {
				n, ok := num.AsInt(value)
				if !ok || !(-1_000_000 < n && n < 1_000_000) {
					return Clip{}, false, renderErr("clip %d: a rotated piece has its crop at %s",
						index, runes.Scrub(quoteValue(value), 40))
				}
				cropX, moved = &n, true
			}
		}
		segments = append(segments, Segment{Start: start, End: end, CropX: cropX, Moved: moved, Rotate: rotate})
	}
	if len(segments) == 0 {
		return Clip{}, false, nil
	}
	oneCrop(segments, uprights)
	// The keyframes on screen are those inside the pieces and the ones
	// an edge or a cut carries, and they are the ones that steer, see
	// carry.
	marks := carried(segments, readCropMarks(entry[keyCropMarks], spans))
	fallback := fmt.Sprintf("%02d", index)
	idValue, present := entry[keyID]
	idText := fallback
	if present {
		idText = num.FormatValue(idValue)
	}
	slugText := ""
	if value, present := entry[keySlug]; present {
		slugText = num.FormatValue(value)
	}
	titleText := ""
	if value, present := entry[keyTitle]; present {
		titleText = num.FormatValue(value)
	}
	rejected, _ := entry[keyRejected].(bool)
	planID := ""
	if value, present := entry[keyPlanID]; present {
		planID = SanitiseName(num.FormatValue(value), "")
	}
	var captionY *float64
	if value, present := entry[keyCaptionY]; present {
		if y, ok := num.AsFloat(value); ok && num.IsFinite(y) {
			snapped := SnapCaptionY(y)
			captionY = &snapped
		}
	}
	return Clip{
		Rejected:     rejected,
		CaptionY:     captionY,
		CaptionTimes: readCaptionTimes(entry[keyCaptionTimes]),
		RemovedWords: readRemovedWords(entry[keyRemovedWords]),
		Corrections:  readCorrections(entry[keyCorrections]),
		Thumbnails:   readThumbnails(entry[keyThumbnails], segments),
		CropMarks:    marks,
		Found:        readFound(entry[keyFound]),
		ID:           SanitiseName(idText, fallback),
		Slug:         SanitiseName(slugText, ""),
		Title:        runes.Scrub(titleText, 200),
		Segments:     segments,
		Rotations:    spans,
		PlanID:       planID,
	}, true, nil
}

// insidePieces says whether a moment of the episode is in the short.
func insidePieces(segments []Segment, at float64) bool {
	for _, s := range segments {
		if at >= s.Start && at < s.End {
			return true
		}
	}
	return false
}

// framed is the crop a piece has as filmed, and whether it was placed by
// hand.
type framed struct {
	cropX *int
	moved bool
	auto  *int
}

// readCropX reads a crop's left edge from a piece of a plan, which is
// untrusted: a number of pixels in range, or nil for none or centred.
func readCropX(seg map[string]any, key string) (*int, error) {
	value, present := seg[key]
	if !present || value == nil {
		return nil, nil
	}
	if text, isText := value.(string); isText {
		if lowered := strings.ToLower(text); lowered == "center" || lowered == "centre" || lowered == "auto" {
			return nil, nil
		}
	}
	n, ok := num.AsInt(value)
	if !ok {
		return nil, fmt.Errorf("invalid %s: %s", key, quoteValue(value))
	}
	if !(-1_000_000 < n && n < 1_000_000) {
		return nil, renderErr("%s out of range: %d", key, n)
	}
	return &n, nil
}

// oneCrop gives every piece of a clip the clip's crop. A clip has one crop
// as filmed, which every piece keeps, turned or not, and one for each way
// a part of it is turned, #396. uprights is each piece's crop as filmed.
// One framed before that has a crop for each camera it shows, and plays
// with the one of the piece framingOf in engine/edit.go names: the first
// placed by hand, or the first.
func oneCrop(segments []Segment, uprights []framed) {
	clip := uprights[0]
	for _, u := range uprights {
		if u.moved {
			clip = u
			break
		}
	}
	first := map[int]int{}
	for i, s := range segments {
		if s.Rotate == 0 {
			segments[i].CropX, segments[i].Moved, segments[i].Auto = clip.cropX, clip.moved, clip.auto
			continue
		}
		if f, ok := first[s.Rotate]; !ok || (s.Moved && !segments[f].Moved) {
			first[s.Rotate] = i
		}
	}
	for i, s := range segments {
		if s.Rotate != 0 {
			f := first[s.Rotate]
			segments[i].CropX, segments[i].Moved = segments[f].CropX, segments[f].Moved
		}
	}
}
