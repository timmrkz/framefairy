package engine

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/spf13/afero"

	"framefairy/engine/fileio"
	"framefairy/engine/num"
	"framefairy/engine/runes"
	"framefairy/engine/timed"
)

// Options are everything a run can be told. The command line fills these in,
// and a GUI can fill in the same struct.
type Options struct {
	Source         string
	ClipsPath      string
	Replan         bool
	PlanOnly       bool
	TranscribeOnly bool
	// ASRModel is the speech model folder. Empty means the default location.
	ASRModel string

	Count     int
	Min       float64
	Max       float64
	From      string
	To        string
	MaxPause  *float64
	KeepPause float64
	SilenceDB *float64
	Context   string
	// Recipe is how the model is asked for clips, by name. Empty is
	// DefaultRecipe. See recipe.go.
	Recipe string
	// Compare names recipes to search the same window with, one after the
	// other, and to write a report on. It is the command line's to act
	// on, see Engine.Compare. Run itself leaves it alone.
	Compare []string
	// Experiment keeps a search apart even with the default recipe: its
	// plan in a folder of its own, nothing rendered and nothing recorded.
	// A comparison asks for it. Any other recipe is always an experiment.
	Experiment bool
	// Variant is the name a comparison gives this search, stories@1024 say,
	// and the folder its plan goes in. Empty is the recipe's own name.
	Variant string
	// Switches change what a recipe asked from a prompt file shows the
	// model, see PromptSwitches. A comparison sets them from a side's name.
	Switches PromptSwitches

	// Planner is "local", the default, or "api".
	Planner   string
	LLMModel  string
	LLMServer string
	LLMURL    string
	Model     string
	MaxTokens int
	// Think is the most a local model may think, in tokens, negative for
	// no limit.
	Think int
	// Seed makes a local model's answer the same every time it is given
	// the same prompt. 0 leaves it to chance, as llama-server does.
	Seed int
	// Temperature is how freely a local model picks its words, nil for
	// llama-server's own, 0.8.
	Temperature *float64
	Budget      float64
	Prefill     bool

	FFmpeg  string
	FFprobe string

	NoCaptions bool
	Clip       []string
	// Out is the folder the shorts go into, as named, `--out` on the
	// command line. Empty is the episode's own out folder.
	Out string
	// Shorts is a folder for the shorts of many episodes, the one the app's
	// settings name. Each episode's shorts go into a folder of their own in
	// it, named after the episode's file, and a name taken there by a file
	// the clip did not write gets a number, see shortStem. Out comes first.
	Shorts          string
	Width           int
	Height          int
	NoUpscale       bool
	CRF             int
	Preset          string
	Encoder         string
	AudioBitrate    string
	Preview         bool
	Font            string
	FontSize        int
	MarginV         *int
	RefreshCaptions bool
	// ExactPlan never falls back to another plan file when the one for this
	// window is missing, it makes the plan instead. The app sets it, and
	// the command line with --next.
	ExactPlan bool
	// Pass is which search of the window this is, see PassName. 0 and 1
	// are the first.
	Pass int
	// CarryOn plans again over a plan that is there, adding to it, see
	// PlanRequest.CarryOn.
	CarryOn bool
	// Next searches the window the app would place on the episode now,
	// where the fewest searches have been, as the next pass over it, see
	// Episode.Window. --from and --to name a window by hand instead.
	Next bool
	// Taken are the parts of the episode clips were proposed for already.
	// The model is told to leave them, see PlanOptions.Taken.
	Taken []timed.Window
	// Listed are the parts of Taken whose clips are not removed, see
	// PlanOptions.Listed.
	Listed []timed.Window
	// Removed are the clips of the episode that were removed. An episode
	// shorter than a clip whose clip is made again has them taken out of
	// their plans, see DropRemoved.
	Removed []ClipRef
	// NoRecord stops training records from being written.
	NoRecord bool
	// TrainingDir is the one folder the records go in. Empty means the
	// default, ~/.framefairy/training. The program puts it in the engine's
	// Records before anything runs, see cmd/framefairy.
	TrainingDir     string
	HighlightColour string
	NoHighlight     bool
	DryRun          bool

	// wrote hears from the search what it wrote, for a comparison, see
	// searchWrote.
	wrote *searchWrote
}

// DefaultOptions are the defaults the command line documents.
func DefaultOptions() Options {
	return Options{
		Min: 20, Max: 30, KeepPause: 0.10, Planner: "local",
		Model: DefaultModel, MaxTokens: 48000, Think: ThinkForWindow, Budget: 2.00,
		Width: 1080, Height: 1920, CRF: 18, Preset: "slow", AudioBitrate: "256k",
	}
}

// WorkDir is where a run keeps everything for one episode, next to the
// source.
func WorkDir(source string) string {
	base := filepath.Base(source)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	return filepath.Join(filepath.Dir(source), stem+workSuffix)
}

// workSuffix ends the name of every work folder, see WorkDir.
const workSuffix = ".framefairy"

// ErrNoVideoFolder says the folder a video is in is not there: moved,
// renamed or on a drive taken out.
var ErrNoVideoFolder = errors.New("the folder the video is in is not there")

// ErrNoWorkFolder says a video's work folder is not there: the video was
// removed with its files, its folder was deleted outside the app, or it is
// where the video is no longer.
var ErrNoWorkFolder = errors.New("the video's folder is gone")

// MakeWorkDir makes the work folder of a video where there is none, and
// hands back its path. It is the only way a work folder is made, and only
// what takes a video in calls it: adding one in the app, and a run of the
// command line, which is told its video each time. Whatever works on the
// video afterwards writes into the folder that is there, see MakeDir, so a
// video removed with its files stays gone whatever still ran on it.
//
// It never makes the folder the video is in. A folder renamed in Finder
// while the app was closed was made again under its old name, empty but
// for the work folder, so it could not be renamed back, and the video was
// then taken for one deleted outside the app. A drive taken out would have
// been the same.
func MakeWorkDir(fsys afero.Fs, source string) (string, error) {
	work := WorkDir(source)
	if info, err := fsys.Stat(filepath.Dir(work)); err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s: %w", strings.TrimSuffix(filepath.Base(work), workSuffix), ErrNoVideoFolder)
	}
	if err := fsys.Mkdir(work, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	return work, nil
}

// MakeDir makes a folder inside a video's work folder, with the folders
// between the two, and never the work folder itself: without it the error
// is ErrNoWorkFolder. It is how every folder of a video's work is made, its
// jobs, its logs, its captions and its plans. They are made one at a time,
// each inside one that is there, so a work folder that goes at any moment
// stays gone, where making a folder with everything above it brought it
// back. A folder outside any work folder, like the shorts' or one the
// command line was given, is made with those above it.
func MakeDir(fsys afero.Fs, dir string) error {
	dir = filepath.Clean(dir)
	var inside []string
	work := dir
	for !strings.HasSuffix(filepath.Base(work), workSuffix) {
		up := filepath.Dir(work)
		if up == work {
			return fsys.MkdirAll(dir, 0o755) //nolint:forbidigo // no work folder, the folder shorts go in
		}
		inside = append(inside, filepath.Base(work))
		work = up
	}
	gone := fmt.Errorf("%s: %w", strings.TrimSuffix(filepath.Base(work), workSuffix), ErrNoWorkFolder)
	// Looked at first for a folder that needs none inside it. A folder that
	// goes after this look is still never made: the disk makes no folder in
	// one that is not there.
	if _, err := fsys.Stat(work); errors.Is(err, fs.ErrNotExist) {
		return gone
	} else if err != nil {
		return err
	}
	at := work
	for _, name := range slices.Backward(inside) {
		at = filepath.Join(at, name)
		if err := fsys.Mkdir(at, 0o755); errors.Is(err, fs.ErrNotExist) {
			return gone
		} else if err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return nil
}

// EpisodeName is the episode's file name without its extension, the name
// of the folder its shorts go into inside the folder for shorts. A name
// that would be no folder of its own keeps its extension.
func EpisodeName(source string) string {
	base := filepath.Base(source)
	if stem := strings.TrimSuffix(base, filepath.Ext(base)); stem != "" && stem != "." && stem != ".." {
		return stem
	}
	return base
}

// shortsFolder is the folder an episode's shorts are rendered into: the
// one --out names, as it is, or a folder of the episode's own name in the
// folder the app's settings name for shorts, so the shorts of two
// episodes never meet there, or the out folder in the episode's work
// folder when neither is set. Where a short goes in it is shortStem's.
func shortsFolder(out, shorts, source string) (string, error) {
	switch {
	case out != "":
		return out, nil
	case shorts != "":
		return fileio.SafeChild(shorts, EpisodeName(source))
	default:
		return filepath.Join(WorkDir(source), "out"), nil
	}
}

// Run executes one complete run and returns the process exit code: 0 when
// it worked, 130 when it was interrupted, and 1 with the reason as the last
// line of the log otherwise. What went wrong is an error from execute, and
// only here, for the command line, does it become a number and a line.
func (e *Engine) Run(ctx context.Context, opts Options) int {
	err := e.execute(ctx, opts)
	switch {
	case err == nil:
		return 0
	case errors.Is(err, ErrCancelled):
		return 130
	}
	e.Log.Error("%s", ForCommandLine(err))
	return 1
}

// A run, one episode and one set of options, in the steps it takes.
// prepare checks what was asked for and finds the episode, its window and
// its plan. hear makes the transcript of the window, plan asks for clips,
// clips reads the plan back, and render makes the shorts. execute takes
// them in order for the command line, and Project takes the one it asks
// for, with the window as numbers, see project.go.
type runner struct {
	e    *Engine
	opts Options
	// logsDir is where the episode's records go, and outDir and
	// captionDir where its shorts and their captions go.
	logsDir, outDir, captionDir string
	source                      SourceInfo
	rs                          RenderSettings
	// window is the part of the episode asked for, nil for all of it, and
	// span is that part or the whole episode.
	window *timed.Window
	span   timed.Window
	// planPath is the plan this run reads or writes.
	planPath   string
	experiment bool
	// plannedNow says the run made its plan itself, so nobody has seen its
	// clips yet.
	plannedNow bool
}

// execute is one complete run, and says what went wrong as an error, kept
// as the kind it is, so the app and the command line hear the same thing
// and the app is not left reading the last line of a log.
func (e *Engine) execute(ctx context.Context, opts Options) error {
	ask, err := askedWindow(opts)
	if err != nil {
		return err
	}
	if opts.Next {
		if ask != nil || opts.ClipsPath != "" {
			return errors.New("--next places the window itself and searches it, so it takes no --from, --to or --clips")
		}
		if ask, opts, err = e.nextSearch(ctx, opts); err != nil {
			return err
		}
	}
	// The command line is told its video each time, so a run takes it in,
	// the way adding a video does in the app.
	if err := checked(e.Files, opts); err != nil {
		return err
	}
	if _, err := MakeWorkDir(e.Files, opts.Source); err != nil {
		return fmt.Errorf("cannot create %s: %w", WorkDir(opts.Source), err)
	}
	r, err := e.prepare(ctx, opts, ask)
	if err != nil {
		return err
	}
	if r.opts.TranscribeOnly {
		return r.hear(ctx)
	}
	// A model that cannot be loaded fails the run before the transcript
	// is made for it.
	if r.plansNow() {
		if err := r.e.roomBeforeSearch(r.opts, r.span.End-r.span.Start); err != nil {
			return err
		}
	}
	plan, clips, err := r.planned(ctx)
	if err != nil || clips == nil {
		return err
	}
	return r.finish(ctx, plan, clips)
}

// planned is the plan of the run and its clips: the plan given, or the one
// for the window, made first when there is none or a new one is asked for.
func (r *runner) planned(ctx context.Context) (Plan, []Clip, error) {
	if r.plansNow() {
		if err := r.plan(ctx); err != nil {
			return Plan{}, nil, err
		}
		r.plannedNow = true
	}
	return r.clips()
}

// plansNow says whether the run makes its plan: when there is none yet,
// when a new one is asked for, and when a search that stopped is carried
// on with clips still missing. A search carried on kept only what it found
// before it stopped, so Continue found nothing more and said the search
// was done, issue #881. One whose clips had all landed has nothing to ask
// the model for, and asking would cost a paid call or minutes of the
// machine to throw the whole answer away.
func (r *runner) plansNow() bool {
	if r.opts.ClipsPath != "" {
		return false
	}
	if r.opts.Replan || !fileio.Exists(r.e.Files, r.planPath) {
		return true
	}
	return r.opts.CarryOn && !r.planHolds()
}

// planHolds says whether the plan there holds the clips asked for.
func (r *runner) planHolds() bool {
	_, clips, err := LoadClips(r.e.Files, r.planPath)
	return err == nil && len(clips) >= r.opts.Count
}

// finish is the end of a run with its clips: nothing more for a plan asked
// for on its own or an experiment, and the shorts for anything else.
func (r *runner) finish(ctx context.Context, plan Plan, clips []Clip) error {
	opts, log, planPath, experiment := r.opts, r.e.Log, r.planPath, r.experiment
	if opts.PlanOnly {
		log.Info("plan only, nothing rendered. Edit %s and run again.", planPath)
		return nil
	}
	// An experiment is there to be compared, not published. Rendering it
	// would put its shorts beside the episode's own.
	if experiment {
		log.Info("an experiment with the %s recipe, nothing rendered. The plan is %s.",
			opts.Recipe, planPath)
		return nil
	}
	return r.render(ctx, plan, clips)
}

// forSpan is the options for a window of the episode: how many clips to
// look for and how long to think follow the window, unless they were
// given. See suggest.go.
func (opts Options) forSpan(span timed.Window) Options {
	if opts.Count == 0 {
		opts.Count = SuggestedCount(span.End-span.Start, opts.Min, opts.Max)
	}
	if opts.Think == ThinkForWindow {
		opts.Think = SuggestedThink(span.End - span.Start)
	}
	return opts
}

// askedWith is what of a run's options the model is asked with. The plan
// a run makes is asked with these and what the run knows besides, and the
// transcript read ahead of a search is written out with the same, so what
// is read ahead is the start of what the search asks, see readahead.go.
func askedWith(opts Options) PlanOptions {
	return PlanOptions{
		Count: opts.Count, MinLen: opts.Min, MaxLen: opts.Max, Context: opts.Context,
		MaxTokens: opts.MaxTokens, Budget: opts.Budget, MaxPause: opts.MaxPause,
		KeepPause: opts.KeepPause, Pass: opts.Pass, Taken: opts.Taken, Listed: opts.Listed,
		Recipe: opts.Recipe, Switches: opts.Switches,
	}
}

// nextSearch is the window --next asks for and the options its search
// runs with: the window the app would place on the episode now, from what
// was searched of it and what one search can read of what is heard, see
// Episode.Window, and the next pass over it, told what the passes
// before it proposed, the way a search in the app is.
func (e *Engine) nextSearch(ctx context.Context, opts Options) (*timed.Window, Options, error) {
	source, err := e.Probe(ctx, opts.Source)
	if err != nil {
		return nil, opts, err
	}
	if source.Duration <= 0 {
		return nil, opts, fmt.Errorf("%s reports no duration, so there is no audio to work with", opts.Source)
	}
	p := NewProject(e, opts.Source, opts)
	// Asked of the video's Episode, the way the app asks it.
	ep := e.Episode(opts.Source)
	// The command line keeps no window, so it asks for the one nobody kept.
	placed, _ := ep.Window(p.Base, ep.Room(p.Base), source.Duration, nil, false, nil)
	req := PlanRequest{From: placed.Start, To: placed.End}
	if req.Pass, err = p.nextPass(ctx, req); err != nil {
		return nil, opts, err
	}
	window, err := p.planWindow(ctx, req)
	if err != nil {
		return nil, opts, err
	}
	window = inMilliseconds(window)
	opts, _ = p.asPass(opts, window, req.Pass)
	return window, opts, nil
}

// askedWindow is the window --from and --to ask for: nil when neither is
// given, and an end at infinity when only the start is.
func askedWindow(opts Options) (*timed.Window, error) {
	if opts.From == "" && opts.To == "" {
		return nil, nil
	}
	ask := &timed.Window{Start: 0, End: math.Inf(1)}
	var err error
	if opts.From != "" {
		if ask.Start, err = ParseTime(opts.From); err != nil {
			return nil, err
		}
	}
	if opts.To != "" {
		if ask.End, err = ParseTime(opts.To); err != nil {
			return nil, err
		}
	}
	return ask, nil
}

// checked says what is wrong with what a run is asked for, before it
// writes anything.
func checked(files afero.Fs, opts Options) error {
	if !fileio.Exists(files, opts.Source) {
		return videoGone(opts.Source)
	}
	if opts.Planner != "local" && opts.Planner != "api" {
		return errors.New("the planner must be local or api")
	}
	// A shortest longer than the longest leaves nothing a clip could be, and
	// the model would be asked for clips between thirty and twenty seconds.
	if opts.Max > 0 && opts.Min > opts.Max {
		return fmt.Errorf("the shortest clip cannot be longer than the longest: %s over %s",
			trimFloat(opts.Min), trimFloat(opts.Max))
	}
	// No count is the count the window suggests, see SuggestedCount.
	if opts.Count < 0 {
		return errors.New("a search has to look for at least one clip")
	}
	for _, dim := range []struct {
		name  string
		value int
	}{{"width", opts.Width}, {"height", opts.Height}} {
		if dim.value < 16 || dim.value > 8192 || dim.value%2 != 0 {
			return fmt.Errorf("the %s must be an even number between 16 and 8192", dim.name)
		}
	}
	return nil
}

// prepare checks what a run is asked for, finds the episode and the part
// of it asked for, ask, nil for all of it, and the plan the run reads or
// writes. An end at infinity is the end of the episode.
func (e *Engine) prepare(ctx context.Context, opts Options, ask *timed.Window) (*runner, error) {
	log := e.Log
	e.Prefill = opts.Prefill
	e.UseTools(opts.FFmpeg, opts.FFprobe)

	if err := checked(e.Files, opts); err != nil {
		return nil, err
	}

	work := WorkDir(opts.Source)
	outDir, err := shortsFolder(opts.Out, opts.Shorts, opts.Source)
	if err != nil {
		return nil, err
	}
	captionDir := filepath.Join(work, "captions")
	if err := MakeDir(e.Files, work); err != nil {
		return nil, err
	}

	e.SkipCaptions = opts.NoCaptions
	e.WantEncoder = opts.Encoder
	log.Info("%s", filepath.Base(opts.Source))

	if err := e.Preflight(ctx); err != nil {
		return nil, e.fail(ctx, err)
	}

	source, err := e.Probe(ctx, opts.Source)
	if err != nil {
		if ctx.Err() != nil {
			return nil, e.fail(ctx, ctx.Err())
		}
		if inWords(err) {
			return nil, err
		}
		return nil, fmt.Errorf("cannot read %s: %w", opts.Source, err)
	}

	rs := opts.RenderSettings()
	if opts.Preview && opts.Out == "" {
		outDir = filepath.Join(work, "preview")
	}

	turned := ""
	if source.Turned != 0 {
		turned = fmt.Sprintf(", stood up by the file's turn of %d", source.Turned)
	}
	log.Info("source: %dx%d @ %s fps, %s min%s", source.Width, source.Height,
		num.Fixed(source.FPS(), 3), num.Fixed(source.Duration/60, 1), turned)

	// Working a long episode in passes. Only the audio inside the window is
	// transcribed and sent, and the plan for each window is kept in its own
	// file so the passes accumulate instead of overwriting each other.
	var window *timed.Window
	span := timed.Window{Start: 0, End: source.Duration}
	if ask != nil {
		startAt, endAt := ask.Start, ask.End
		if math.IsInf(endAt, 1) {
			endAt = source.Duration
		}
		if source.Duration > 0 {
			endAt = math.Min(endAt, source.Duration)
		}
		if endAt <= startAt {
			return nil, errors.New("the end of the window must be later than its start, and its start inside the video")
		}
		window = &timed.Window{Start: startAt, End: endAt}
		span = *window
		log.Info("window %s to %s", HMS(startAt), HMS(endAt))
	}
	if span.End <= span.Start {
		return nil, fmt.Errorf("%s reports no duration, so there is no audio to work with", opts.Source)
	}
	opts = opts.forSpan(span)

	// The clip plan is something the tool produces, not something you
	// write. A saved plan is reused so hand edits survive, and --replan
	// starts over. The plan and the proof are both records of a run rather
	// than things you publish, so they live with the other records.
	logsDir := filepath.Join(work, "logs")
	planName := "clips.json"
	if window != nil {
		planName = PassName(window, opts.Pass)
	}
	planPath := opts.ClipsPath
	if planPath == "" {
		planPath = PlanFor(work, opts.folder(), opts.Experiment, planName)
	}

	// Plans written by an early version sat in the work directory itself.
	// They are moved rather than ignored, so a plan you are happy with is not
	// quietly replaced by a paid-for new one.
	if opts.ClipsPath == "" {
		stale, _ := afero.Glob(e.Files, filepath.Join(work, "clips*.json"))
		sort.Strings(stale)
		for _, old := range stale {
			if !fileio.IsFile(e.Files, old) {
				continue
			}
			moved := filepath.Join(logsDir, filepath.Base(old))
			if fileio.Exists(e.Files, moved) {
				continue
			}
			if err := MakeDir(e.Files, logsDir); err != nil {
				continue
			}
			if err := e.Files.Rename(old, moved); err == nil {
				log.Info("moved %s into logs/", filepath.Base(old))
			}
		}
	}

	// A plan made with --from/--to is saved under the window's name, so a
	// later run without those flags would not find it and would quietly buy
	// another one. Planning costs money, so an existing plan is looked for
	// before that happens rather than after.
	experiment := opts.Experiment || IsExperiment(opts.Recipe)
	if opts.ClipsPath == "" && !fileio.Exists(e.Files, planPath) && !opts.Replan && !opts.TranscribeOnly &&
		!opts.ExactPlan && !experiment {
		matches, _ := afero.Glob(e.Files, filepath.Join(logsDir, "clips*.json"))
		var existing []string
		for _, m := range matches {
			if fileio.IsFile(e.Files, m) {
				existing = append(existing, m)
			}
		}
		sort.Strings(existing)
		if len(existing) == 1 {
			planPath = existing[0]
			log.Info("using the existing plan %s", filepath.Base(planPath))
		} else if len(existing) > 1 {
			names := make([]string, len(existing))
			for i, candidate := range existing {
				names[i] = filepath.Base(candidate)
			}
			return nil, fmt.Errorf("no %s, but several plans exist in %s: %s. Choose one with --clips, "+
				"or repeat the --from and --to it was made with. Add --replan to make a new one",
				planName, logsDir, strings.Join(names, ", "))
		}
	}

	return &runner{e: e, opts: opts, logsDir: logsDir, outDir: outDir, captionDir: captionDir,
		source: source, rs: rs, window: window, span: span, planPath: planPath,
		experiment: experiment}, nil
}

// transcript is the transcript of the run's window, heard where it was not.
func (r *runner) transcript(ctx context.Context) (*Transcript, error) {
	e, opts, source, span, logsDir := r.e, r.opts, r.source, r.span, r.logsDir
	transcript, err := e.LoadTranscript(ctx, opts.Source, span, source.Duration, logsDir, speechModel(opts),
		opts.SilenceDB)
	if err != nil {
		if ctx.Err() != nil {
			return nil, e.fail(ctx, err)
		}
		// One already in a person's words, a speech model that is not
		// there, says so as it is in the row of the search.
		if inWords(err) {
			return nil, err
		}
		return nil, fmt.Errorf("transcription failed: %w", err)
	}
	return transcript, nil
}

// speechModel is the folder of the speech model a run hears with.
func speechModel(opts Options) string {
	if opts.ASRModel == "" {
		return DefaultModelDir()
	}
	return opts.ASRModel
}

// searchLines are the lines a search asks about, from the transcript of
// its window, with the loudness of each line only for a recipe that
// writes it, see Recipe.Loudness. The transcript read ahead of a search
// is made of the same, see readahead.go.
func searchLines(t *Transcript, opts Options) []Line {
	var levels []timed.Reading
	if (PlanOptions{Recipe: opts.Recipe}).recipe().Loudness {
		levels = t.Levels()
	}
	return BuildLines(t.Words, levels, opts.MaxPause)
}

// hear makes the transcript of the window and writes it out to be read.
func (r *runner) hear(ctx context.Context) error {
	log, window, logsDir := r.e.Log, r.window, r.logsDir
	transcript, err := r.transcript(ctx)
	if err != nil {
		return err
	}
	name := strings.TrimSuffix(TranscriptName(window), ".json") + ".srt"
	readable := filepath.Join(logsDir, name)
	if err := WriteTranscriptSRT(transcript, readable); err != nil {
		return fmt.Errorf("cannot write %s: %w", readable, err)
	}
	log.OK("transcript written to %s", readable)
	return nil
}

// plan asks the model for clips in the window and writes them to the plan.
func (r *runner) plan(ctx context.Context) error {
	e, opts, log, source, span, window := r.e, r.opts, r.e.Log, r.source, r.span, r.window
	logsDir, planPath, experiment := r.logsDir, r.planPath, r.experiment
	outW, outH := r.rs.OutW, r.rs.OutH
	var err error
	// An episode shorter than a clip at its shortest has one clip in it,
	// the whole of it, and no model is needed to say so. Refused, a
	// fifteen second episode failed its first search and had no clip at
	// all.
	whole := source.Duration > 0 && source.Duration < opts.Min
	// Transcription takes minutes, so a missing key is reported before it
	// rather than after. A saved reply can make the key unnecessary, so
	// with one around this is only a warning.
	var local *LocalModel
	if opts.Planner == "local" && !whole {
		local, err = r.e.resolveLocal(opts)
		if err != nil {
			return err
		}
	}
	if opts.Planner == "api" && !whole {
		if _, err := r.e.ReadAPIKey(ctx, ProviderFor(opts.Model)); err != nil {
			saved, _ := afero.Glob(r.e.Files, filepath.Join(logsDir, "reply-*.json"))
			if len(saved) == 0 || opts.Replan {
				return err
			}
			log.Warn("no API key found. Planning only works if a saved reply matches.")
		}
	}
	// Clips at their shortest, one after another, have to fit in the
	// window, or the model is asked for more than is there. This is
	// the same sum the app holds its settings to, see Holds.
	if !whole && !Holds(span, opts.Count, opts.Min) {
		return fmt.Errorf("%d clips of at least %ss need %s, and the window is %s. Ask for fewer "+
			"clips, shorter ones, or a longer window", opts.Count, trimFloat(opts.Min),
			HMS(float64(opts.Count)*opts.Min), HMS(span.End-span.Start))
	}
	transcript, err := r.transcript(ctx)
	if err != nil {
		return err
	}
	lines := searchLines(transcript, opts)
	if len(lines) == 0 {
		return ErrNoSpeech
	}
	e.SummariseLines(transcript, lines, span)
	count := opts.Count
	if whole {
		count = 1
	}
	asked := askedWith(opts)
	asked.Count, asked.Whole, asked.Model, asked.OutW, asked.OutH = count, whole, plannerName(opts), outW, outH
	asked.LogDir, asked.Window, asked.Fresh, asked.Local = logsDir, window, opts.Replan, local
	asked.Record, asked.PlanPath, asked.wrote = !opts.NoRecord && !experiment, planPath, opts.wrote
	// The one clip of a short episode made again is the clip that was
	// removed, made afresh. The removed one goes as it is written, or
	// putting it back or undoing its removal would show the episode twice.
	if whole {
		asked.Replaces = opts.Removed
	}
	asked.CarryOn = opts.CarryOn && !opts.Replan
	plan, err := e.BuildPlan(ctx, opts.Source, source, lines, asked)
	if err != nil {
		return e.planFailed(ctx, err)
	}
	// Each clip was written to the plan the moment it was framed, so
	// there is nothing left to write.
	log.OK("plan written to %s with %d clip(s)", planPath, len(plan.Clips))
	return nil
}

// clips reads the plan back, and says when it was made with other
// settings than these. No clips and no error is a window searched again
// that held nothing new.
func (r *runner) clips() (Plan, []Clip, error) {
	opts, log, planPath := r.opts, r.e.Log, r.planPath
	if !fileio.Exists(r.e.Files, planPath) {
		return Plan{}, nil, fmt.Errorf("clip plan not found: %s", planPath)
	}

	plan, clips, err := LoadClips(r.e.Files, planPath)
	if opts.ClipsPath == "" && !r.plannedNow && err == nil {
		made := plan.PlannedWith()
		var differs []string
		for _, check := range []struct {
			name  string
			value float64
		}{{"count", float64(opts.Count)}, {"min", opts.Min}, {"max", opts.Max}} {
			if raw, present := made[check.name]; present {
				if was, ok := num.AsFloat(raw); !ok || was != check.value {
					shown := num.FormatValue(raw)
					if ok {
						shown = trimFloat(was)
					}
					differs = append(differs, fmt.Sprintf("%s was %s, now %s",
						check.name, shown, trimFloat(check.value)))
				}
			}
		}
		if model, present := made["model"]; present && model != nil && num.FormatValue(model) != plannerName(opts) {
			differs = append(differs, fmt.Sprintf("model was %s, now %s", num.FormatValue(model), plannerName(opts)))
		}
		if len(differs) > 0 {
			log.Warn("the saved plan was made with different settings:")
			for _, d := range differs {
				log.Warn("    %s", d)
			}
			log.Warn("it is being reused as is. Add --replan to choose again with the "+
				"current ones, or delete %s", filepath.Base(planPath))
		} else if len(made) == 0 {
			log.Detail("the saved plan predates settings stamping")
		}
	}
	if err != nil {
		return Plan{}, nil, fmt.Errorf("clip plan is invalid: %w", err)
	}
	if len(clips) == 0 && r.plannedNow && len(opts.Taken) > 0 && opts.PlanOnly {
		// A window searched again that held nothing new, see BuildPlan.
		return plan, nil, nil
	}
	if len(clips) == 0 {
		return Plan{}, nil, errors.New("clip plan contains no clips")
	}

	return plan, clips, nil
}

// render makes the shorts of the clips, all of them but the rejected ones,
// or the ones asked for.
func (r *runner) render(ctx context.Context, plan Plan, clips []Clip) error {
	e, opts, log, source := r.e, r.opts, r.e.Log, r.source
	outDir, captionDir, logsDir, rs := r.outDir, r.captionDir, r.logsDir, r.rs
	outW, outH := rs.OutW, rs.OutH
	if len(opts.Clip) == 0 {
		var kept []Clip
		for _, c := range clips {
			if c.Rejected {
				log.Info("%s is marked rejected, skipped", c.Basename())
			} else {
				kept = append(kept, c)
			}
		}
		if len(kept) == 0 {
			return errors.New("every clip in the plan is marked rejected")
		}
		clips = kept
	} else {
		wanted := map[string]bool{}
		for _, c := range opts.Clip {
			wanted[c] = true
		}
		var picked []Clip
		for _, c := range clips {
			if wanted[c.ID] || wanted[c.Basename()] {
				picked = append(picked, c)
			}
		}
		if len(picked) == 0 {
			names := make([]string, 0, len(wanted))
			for name := range wanted {
				names = append(names, name)
			}
			sort.Strings(names)
			return fmt.Errorf("no clip matched %s", runes.QuoteList(names))
		}
		clips = picked
	}

	style, err := opts.CaptionLook(plan)
	if err != nil {
		return err
	}
	if missing := r.e.Fonts.Style(style).Missing; missing != "" {
		log.Warn("%s is not a font on this machine, the captions are drawn in %s", runes.Scrub(missing, 64), DefaultFont)
	}

	cropW, cropH := CropWindow(source, outW, outH)
	if opts.NoUpscale {
		log.Info("crop %dx%d, native, no resampling", cropW, cropH)
	} else {
		factor := float64(outW) / float64(cropW)
		direction := "downscale"
		if factor > 1 {
			direction = "upscale"
		}
		log.Info("crop %dx%d -> %dx%d (%sx %s)", cropW, cropH, outW, outH,
			num.Fixed(factor, 2), direction)
	}

	// Every clip that cannot be made is said on its own line as it is
	// found, and the run ends with how many and the first reason.
	failures := 0
	var first error
	failed := func(err error) {
		log.Warn("%s", err)
		if first == nil {
			first = err
		}
		failures++
	}
	for _, clip := range clips {
		for _, seg := range clip.Segments {
			if seg.End <= seg.Start {
				failed(fmt.Errorf("%s: segment end is not after start", clip.Basename()))
			}
		}
		last := clip.Segments[len(clip.Segments)-1]
		if source.Duration != 0 && last.End > source.Duration+0.5 {
			failed(fmt.Errorf("%s: segment runs past the end of the source", clip.Basename()))
		}
	}
	if failures > 0 {
		return failedClips(failures, len(clips), first)
	}

	// The captions are made from the words the episode says, the same words
	// the app shows, see ClipCaptions. Without a transcript there are none.
	// A short is named by those words with captions or without, see
	// Transcript.Named.
	said, heard := &Transcript{}, &Transcript{}
	t, err := SavedTranscript(r.e.Files, opts.Source, logsDir, opts.ASRModel, opts.SilenceDB)
	if err == nil && t != nil {
		said = t
	}
	if !opts.NoCaptions {
		if err != nil {
			log.Warn("there is no transcript to make captions from, so the clips get none")
		}
		heard = said
	}

	own := filepath.Dir(fileio.ResolvePath(r.planPath)) == fileio.ResolvePath(logsDir)
	cueMap := map[string][]LaidCaption{}
	for _, planned := range clips {
		// Rendered on the source's frames, and captioned on them too, see
		// ClipDrawing.
		drawing := ClipDrawing(style, planned, heard, source, &r.e.Fonts)
		clip := drawing.Clip
		cues := drawing.Laid
		cueMap[clip.Basename()] = cues
		started := time.Now()
		log.Info("%s: %ss, %d segment(s), %d cues", clip.Basename(),
			num.Fixed(clip.Duration(), 1), len(clip.Segments), len(cues))
		// A preview, which the plan never notes, keeps the clip's id. A
		// short is named by the words the clip shows now, see
		// Transcript.Named.
		named := clip
		named.Title, named.Slug = said.Named(clip)
		stem := clip.Basename()
		if !opts.Preview {
			stem = shortStem(outDir, plan, named)
		}
		path, err := e.renderShort(ctx, clip, opts.Source, source, outDir, stem, cues, rs,
			drawing.Style, captionDir, opts.DryRun)
		if err != nil {
			if ctx.Err() != nil {
				return e.fail(ctx, ctx.Err())
			}
			failed(fmt.Errorf("%s failed: %w", clip.Basename(), err))
			continue
		}
		// The pictures belong to the short, so they are taken from it and
		// only from one that is meant to be kept.
		if !opts.DryRun && !opts.Preview {
			if err := e.WriteThumbnails(ctx, clip, path); err != nil {
				if ctx.Err() != nil {
					return e.fail(ctx, ctx.Err())
				}
				failed(fmt.Errorf("%s: %w", clip.Basename(), err))
				continue
			}
			if n := len(clip.Thumbnails); n > 0 {
				log.Info("%s: %d thumbnail(s)", clip.Basename(), n)
			}
			// The plan says where the short went, so the clip knows it is
			// rendered wherever that was, see shortOf. Only a plan of the
			// episode's own: a plan file handed to the command line from
			// elsewhere is the person's, and is read, not written.
			if own {
				if err := recordShort(r.e.Files, r.planPath, named, path, madeOf(plan, planned)); err != nil {
					failed(fmt.Errorf("%s: could not note where the short went: %w", clip.Basename(), err))
					continue
				}
			}
			r.recordRendered(plan, planned)
		}
		if !opts.DryRun {
			size := 0.0
			if info, err := os.Stat(path); err == nil {
				size = float64(info.Size()) / 1_000_000
			}
			log.OK("%s  %s MB  in %ss", filepath.Base(path), num.Fixed(size, 1),
				num.Fixed(time.Since(started).Seconds(), 1))
		}
	}

	if !opts.DryRun {
		proof := filepath.Join(logsDir, "proof.txt")
		_ = MakeDir(e.Files, logsDir)
		// The shorts are what ffmpeg writes, so their folder is on the disk.
		_ = MakeDir(afero.NewOsFs(), outDir)
		if err := writeProof(e.Files, proof, clips, cueMap); err != nil {
			log.Warn("could not write %s: %s", proof, err)
		}
		log.Info("proof: %s", proof)

		made := len(clips) - failures
		cost := ""
		if e.Calls.Requests > 0 {
			cost = fmt.Sprintf(", about $%s spent across %d API call(s)",
				num.Fixed(e.Calls.Spent, 2), e.Calls.Requests)
		}
		if failures > 0 {
			log.Warn("finished with %d failure(s), %d clip(s) in %s%s", failures, made, outDir, cost)
		} else {
			log.OK("done: %d clip(s) in %s%s", made, outDir, cost)
		}
	}
	if failures > 0 {
		return failedClips(failures, len(clips), first)
	}
	return nil
}

// recordRendered records a clip whose short was made, the strongest sign
// there is that it was right, as it was rendered. Only one that was asked
// for by its id, as every short of the app is: a command that names none
// renders every clip there is, which says nothing about any of them, and
// a run that made its plan itself was asked before anyone saw the clip.
func (r *runner) recordRendered(plan Plan, clip Clip) {
	if r.opts.NoRecord || r.plannedNow || len(r.opts.Clip) == 0 {
		return
	}
	if err := r.e.Records.decided(plan, clip, DecisionRendered, nil); err != nil {
		r.e.Log.Warn("could not record the render of %s for training: %s", clip.Basename(), err)
	}
}

// failedClips is the end of a run in which some clips could not be made:
// the one reason when there is one, and how many and the first when there
// are more.
func failedClips(failures, of int, first error) error {
	if failures == 1 {
		return first
	}
	return fmt.Errorf("%d of %d clips failed, the first: %w", failures, of, first)
}

// resolveLocal finds the local model and server before anything slow starts.
func (e *Engine) resolveLocal(opts Options) (*LocalModel, error) {
	m := &LocalModel{Server: opts.LLMServer, Model: opts.LLMModel, URL: opts.LLMURL,
		Think: opts.Think, Seed: opts.Seed, Temperature: opts.Temperature}
	if m.URL != "" {
		return m, nil
	}
	if m.Model == "" {
		found, err := DefaultLocalModel()
		if err != nil {
			return nil, err
		}
		m.Model = found
	}
	if _, err := os.Stat(m.Model); err != nil {
		return nil, renderErr("the language model %s cannot be read: %s", m.Model, err)
	}
	if _, err := e.serverToRun(m.Server); err != nil {
		return nil, err
	}
	return m, nil
}

// plannerName identifies what makes the plan, for the saved-reply key and
// the settings stamp.
func plannerName(opts Options) string {
	if opts.Planner == "api" {
		return opts.Model
	}
	if opts.LLMURL != "" {
		return "local:" + opts.LLMURL
	}
	model := opts.LLMModel
	if model == "" {
		model, _ = DefaultLocalModel()
	}
	return "local:" + filepath.Base(model)
}

func trimFloat(v float64) string {
	return fmt.Sprintf("%g", v)
}

// clipStyle is the caption look for one clip: the plan's look, with the
// caption line moved when it was placed by hand on that clip.
func clipStyle(style map[string]any, clip Clip) map[string]any {
	if clip.CaptionY == nil {
		return style
	}
	out := make(map[string]any, len(style)+1)
	for key, value := range style {
		out[key] = value
	}
	out["margin_v"] = *clip.CaptionY
	return out
}

// CaptionLook is the caption style the render puts on the clips of plan:
// the plan's own, with what the options set on top. The app takes the
// video preview's captions from it too, see Look, so the short and the
// video preview are never made in two styles.
func (o Options) CaptionLook(plan Plan) (map[string]any, error) {
	style := plan.CaptionStyle()
	if o.Font != "" {
		style["font"] = o.Font
	}
	if o.FontSize != 0 {
		style["size"] = float64(o.FontSize)
	}
	if o.MarginV != nil {
		style["margin_v"] = float64(*o.MarginV)
	}
	if o.HighlightColour != "" {
		if highlightColour(o.HighlightColour, "") == "" {
			return nil, errors.New("the highlight colour must look like #942192")
		}
		// A plan given a highlight colour of its own, in the captions
		// column of the app, keeps it. This is the colour for the rest.
		if _, own := style["highlight_colour"]; !own {
			style["highlight_colour"] = o.HighlightColour
		}
	}
	if o.NoHighlight {
		style["highlight"] = 0.0
	}
	return style, nil
}

func writeProof(fsys afero.Fs, path string, clips []Clip, cueMap map[string][]LaidCaption) error {
	lines := []string{"Render proof", strings.Repeat("=", 60), ""}
	for _, clip := range clips {
		lines = append(lines, fmt.Sprintf("[%s]  %ss  %d segment(s)", clip.Basename(),
			num.Fixed(clip.Duration(), 1), len(clip.Segments)))
		if clip.Title != "" {
			lines = append(lines, "  title: "+clip.Title)
		}
		for i, seg := range clip.Segments {
			crop := "centred"
			if seg.CropX != nil {
				crop = fmt.Sprintf("x=%d", *seg.CropX)
			}
			lines = append(lines, fmt.Sprintf("  %d. %9s - %9s  (%5ss, %s)", i+1,
				num.Fixed(seg.Start, 3), num.Fixed(seg.End, 3), num.Fixed(seg.Duration(), 2), crop))
		}
		if cues := cueMap[clip.Basename()]; len(cues) > 0 {
			texts := make([]string, len(cues))
			for i, c := range cues {
				texts[i] = c.Text
			}
			lines = append(lines, fmt.Sprintf("  captions: %d cues", len(cues)),
				"  text: "+strings.Join(texts, " "))
		} else {
			lines = append(lines, "  captions: none")
		}
		lines = append(lines, "")
	}
	return afero.WriteFile(fsys, path, []byte(strings.Join(lines, "\n")), 0o644)
}

// Interrupted is the message shown when a run is stopped with ctrl-c.
const Interrupted = "interrupted. Anything already finished is kept, whatever was in " +
	"progress is discarded, and the clips a search had already found stay in its plan."

// fail is a run that ended on err: ErrCancelled when it was interrupted,
// said so in the log, and err itself otherwise.
func (e *Engine) fail(ctx context.Context, err error) error {
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		e.Log.ClearProgress()
		e.Log.Warn(Interrupted)
		return ErrCancelled
	}
	return err
}

// planFailed is a search that ended on err.
func (e *Engine) planFailed(ctx context.Context, err error) error {
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return e.fail(ctx, err)
	}
	// A model that does not fit, and anything else already said in a
	// person's words, says so as it is: its first sentence is what the
	// row of the search shows, see ErrNoRoom and saidErr.
	if errors.Is(err, ErrNoRoom) || inWords(err) {
		return err
	}
	return fmt.Errorf("planning failed: %w", err)
}

// folder is what an experiment's plan folder is named after: the name a
// comparison gave the search, or its recipe.
func (opts Options) folder() string {
	if opts.Variant != "" {
		return opts.Variant
	}
	return opts.Recipe
}
