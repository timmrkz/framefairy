package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/afero"

	"framefairy/engine/num"
	"framefairy/engine/runes"
	"framefairy/engine/timed"
)

// SummariseLines reports what the transcript looks like before any token is
// spent.
func (e *Engine) SummariseLines(t *Transcript, lines []Line, window timed.Window) {
	pauses, marked := 0, 0
	for _, line := range lines {
		if line.GapBefore >= splitPause {
			pauses++
		}
		if line.GapBefore >= 0.7 || math.Abs(line.Level) >= 3.0 {
			marked++
		}
	}
	talking := make([]float64, len(t.Words))
	for i, w := range t.Words {
		talking[i] = w.End - w.Start
	}
	covered := math.Max(window.End-window.Start, 1.0)
	e.Log.Info("%s words in %s speech lines, %s pauses below %s dB, %s lines carrying a delivery note",
		num.Thousands(len(t.Words)), num.Thousands(len(lines)), num.Thousands(pauses), num.Fixed(t.Floor, 0), num.Thousands(marked))
	e.Log.Detail("%s min of words in %s min of audio",
		num.Fixed(num.Sum(talking)/60, 1), num.Fixed(covered/60, 1))
}

// PlanOptions are the choices that shape a plan.
type PlanOptions struct {
	Count      int
	MinLen     float64
	MaxLen     float64
	Context    string
	Model      string
	OutW, OutH int
	MaxTokens  int
	Budget     float64
	LogDir     string
	Window     *timed.Window
	MaxPause   *float64
	KeepPause  float64
	Fresh      bool
	// Recipe is how the model is asked, by name. Empty is DefaultRecipe.
	Recipe string
	// Switches change what a recipe asked from a prompt file shows the
	// model, see PromptSwitches.
	Switches PromptSwitches
	// Record appends new model answers to the episode's training records.
	Record bool
	// Local plans on this machine instead of through the API.
	Local *LocalModel
	// Whole makes the one clip of an episode shorter than a clip at its
	// shortest out of all of it, without asking the model, see wholeClip.
	Whole bool
	// PlanPath is where each clip is written the moment it is framed. The
	// first one replaces whatever plan was there.
	PlanPath string
	// By is who proposes the clips, stamped on the clip set as
	// planned_with.by: empty for the model, ByHand for I and O.
	By string
	// CarryOn adds to the plan at PlanPath, when it is there, the clips
	// still missing from a search that stopped: the clips in it stay as
	// they are, edits and all, a clip that keeps mostly their lines is
	// left out the way a taken one is, and only as many are added as make
	// up Count with them. What the model is asked is the same as the
	// first time, so an answer that was saved whole is used again.
	CarryOn bool
	// Grows is a clip set that is added to rather than made anew: each
	// clip goes in beside the ones there, and takes the next id after
	// theirs. The clips made by hand are one such set.
	Grows bool
	// ID is the id the one clip of a clip made by hand is written under,
	// given the moment it is asked for, so its card has the name of the
	// clip it becomes from the start, see NextHandClipID. Empty, the id
	// is the next in the set.
	ID string
	// IDPrefix begins every id in the clip set. A search of a window uses
	// t<start>-, see newPlanBuilder, so its clips' files never meet those
	// of another window's.
	IDPrefix string
	// Pass is which search of the window this is, see PassName. A later
	// pass numbers its clips t<start>-<pass>-, so they never meet the
	// files of an earlier pass over the same window.
	Pass int
	// Taken are the parts of the episode clips were proposed for already,
	// by an earlier search or by hand. The lines inside them are named to
	// the model as lines to leave, and a clip that is mostly those lines
	// all the same is left out, see takenLines.
	Taken []timed.Window
	// Listed are the parts of Taken whose clips are still in the list,
	// not removed. An episode shorter than a clip has one moment only, so
	// any clip of it in the list is its clip, and it is made again once
	// that was removed, see wholeClip.
	Listed []timed.Window
	// Replaces are the removed clips the clip being made is again: the
	// one clip of an episode shorter than a clip, made after it was
	// removed. They are taken out of their plans just before that clip is
	// written, so no read of the plans ever finds both, and the clip list
	// never shows the episode as a clip and as a removed one to put back.
	Replaces []ClipRef
	// wrote hears what the search wrote, see searchWrote.
	wrote *searchWrote
}

// ByHand is the clip set made with I and O, see PlanOptions.By.
const ByHand = "hand"

// The plan as written to disk. Field order never changes, so a plan reads
// the same whichever version of the app wrote it.

// PlanFile is a complete clips.json.
type PlanFile struct {
	Source      string      `json:"source"`
	PlanID      string      `json:"plan_id,omitempty"`
	PlannedWith PlannedWith `json:"planned_with"`
	Clips       []PlanClip  `json:"clips"`
}

// PlannedWith stamps the settings a plan was made under, so a later run can
// notice that a reused plan was made differently.
type PlannedWith struct {
	Count int        `json:"count"`
	Min   num.Float  `json:"min"`
	Max   num.Float  `json:"max"`
	Model string     `json:"model"`
	From  *num.Float `json:"from"`
	To    *num.Float `json:"to"`
	// By is who proposed the clips, see PlanOptions.By.
	By string `json:"by,omitempty"`
}

// PlanClip is one clip in clips.json.
type PlanClip struct {
	ID       string        `json:"id"`
	Slug     string        `json:"slug"`
	Title    string        `json:"title"`
	Reason   string        `json:"reason"`
	Keep     [][2]int      `json:"keep"`
	Segments []PlanSegment `json:"segments"`
	// PlanID is the training record the clip was proposed in, when it is
	// another than the plan's: a clip a search carried on added to the
	// plan of the search that stopped, see Clip.PlanID.
	PlanID string `json:"plan_id,omitempty"`
}

// PlanSegment is one segment in clips.json. CropX holds a pixel offset or
// the word "center".
type PlanSegment struct {
	Start num.Float `json:"start"`
	End   num.Float `json:"end"`
	CropX any       `json:"crop_x"`
}

// MarshalPlan writes a plan indented by two spaces, with every character
// as itself rather than escaped, the way every plan so far was written.
func MarshalPlan(plan any) ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(plan); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// takenSentence names the lines that are clips already.
func takenSentence(taken [][2]int) string {
	names := takenNames(taken)
	if len(taken) == 1 && taken[0][0] == taken[0][1] {
		return fmt.Sprintf("Line %s is in a clip already. Find other moments, and do not keep it.", names)
	}
	return fmt.Sprintf("Lines %s are in clips already. Find other moments, and keep none of those lines.", names)
}

// takenNames names runs of lines as in 3-7, 9 and 12.
func takenNames(taken [][2]int) string {
	if len(taken) == 0 {
		return ""
	}
	runs := make([]string, len(taken))
	for i, r := range taken {
		runs[i] = strconv.Itoa(r[0])
		if r[1] > r[0] {
			runs[i] += "-" + strconv.Itoa(r[1])
		}
	}
	if n := len(runs); n > 1 {
		return strings.Join(runs[:n-1], ", ") + " and " + runs[n-1]
	}
	return runs[0]
}

type savedReply struct {
	Parsed json.RawMessage `json:"parsed"`
	Text   *string         `json:"text"`
	// Fit is the answer to the clips that did not fit the length, asked
	// for again, so a reused reply is fitted the same way. Refit is the
	// answer to asking once more about the ones Fit left out.
	Fit   *string `json:"fit"`
	Refit *string `json:"refit"`
}

// fitKeep is how long the model stays loaded after the answer, for the
// clips that do not fit the length to be asked for again while it still
// holds the transcript.
const fitKeep = 30 * time.Second

// searchRequest is what a search asks the model about these lines: the
// recipe it asks with, the units it numbers and the request. The
// transcript read ahead of a search is written out the same way, see
// readahead.go.
func searchRequest(lines []Line, opts PlanOptions) (Recipe, [][2]int, string) {
	recipe := opts.recipe()
	units := recipe.units(lines)
	return recipe, units, recipe.Request(lines, units, opts)
}

// BuildPlan turns the transcript into a complete plan in memory.
func (e *Engine) BuildPlan(ctx context.Context, sourcePath string, source SourceInfo,
	lines []Line, opts PlanOptions) (*PlanFile, error) {
	if opts.Whole {
		return e.wholeClip(ctx, sourcePath, source, lines, opts)
	}
	recipe, units, prompt := searchRequest(lines, opts)

	// A reply that has been paid for is reused rather than bought again. If a
	// later stage crashes, or you simply re-run with the same transcript, the
	// API is not called a second time. Another recipe asks something else,
	// so it is another reply, and what it tells the model is part of the
	// question. The lines recipe keeps the fingerprint it always had, so
	// the replies saved before recipes existed are still found.
	asked := opts.Model + "\x00" + prompt
	if recipe.Name != linesRecipe.Name {
		asked = opts.Model + "\x00" + recipe.Name + "\x00" + recipe.System + "\x00" + prompt
	}
	sum := sha256.Sum256([]byte(asked))
	fingerprint := hex.EncodeToString(sum[:])[:16]
	cachePath := ""
	if opts.LogDir != "" {
		if err := MakeDir(e.Files, opts.LogDir); err != nil {
			return nil, err
		}
		cachePath = filepath.Join(opts.LogDir, "reply-"+fingerprint+".json")
	}

	reply, haveReply, fresh := "", false, false
	var savedFits []string
	var how *localAnswer
	if cachePath != "" {
		if _, err := e.Files.Stat(cachePath); err == nil {
			if opts.Fresh {
				e.Log.Detail("--replan: ignoring the saved reply and asking again")
			} else if data, err := afero.ReadFile(e.Files, cachePath); err == nil {
				var saved savedReply
				var probe map[string]json.RawMessage
				if json.Unmarshal(data, &saved) == nil && json.Unmarshal(data, &probe) == nil {
					if _, ok := probe["parsed"]; ok {
						reply, haveReply = string(saved.Parsed), true
					} else if saved.Text != nil {
						reply, haveReply = *saved.Text, true
					}
					if saved.Fit != nil {
						savedFits = append(savedFits, *saved.Fit)
						if saved.Refit != nil {
							savedFits = append(savedFits, *saved.Refit)
						}
					}
				}
				if haveReply {
					e.Log.OK("reusing the saved reply for this transcript, no API call")
				}
			}
		}
	}

	// A window longer than the model can read in one request is refused
	// before anything is loaded or paid for. The app never draws one, and
	// the command line hears why, see room.go.
	if !haveReply {
		if err := e.windowFits(lines, opts); err != nil {
			return nil, err
		}
	}

	// Clips are taken from the answer as it is written. Each is checked,
	// framed and written to the plan while the model writes the next, so
	// the first clip is there long before the last.
	build := e.newPlanBuilder(ctx, sourcePath, source, lines, units, opts,
		e.planIDFor(opts, fingerprint, !haveReply))
	defer build.stop()
	// A local model can be asked again about the clips that do not fit the
	// length, and a reused reply brings the answer it had to that.
	// One that names the heart of every clip is fitted to the length by
	// the engine, and never asked again.
	build.fits = opts.Local != nil && (!haveReply || len(savedFits) > 0) && !recipe.Hearts
	var scanner clipScanner
	var lineScan lineScanner
	plain := recipe.Plain
	listen := &Listener{Text: func(piece string) {
		// An answer without JSON is read a line at a time, each line a
		// clip, into the object a JSON answer gives.
		if plain != nil {
			for _, line := range lineScan.feed(piece) {
				if clip, ok := plain.Clip(line); ok {
					build.take(clip)
				}
			}
			return
		}
		for _, raw := range scanner.feed(piece) {
			build.take(raw)
		}
	}}
	// The prompt of the first ask is the search's own. The asks about
	// the clips off the length have listeners of their own, see fitAsk.
	listen.Prompt = func(path string) {
		opts.wrote.note(func(w *wroteFiles) { w.prompt = path })
	}
	if haveReply {
		listen.text(reply)
	} else {
		// A model is going to be asked, so the search has parts that take
		// time, and the clock says how far it has come through them.
		budget := -1
		if opts.Local != nil {
			budget = opts.Local.Think
		}
		// A search carried on takes only the clips still missing, and the
		// clock times those.
		clock := newSearchClock(e.Log, e.Clock, e.Records, opts.Model, opts.Local != nil, runes.Len(prompt),
			max(opts.Count-build.had, 1), budget)
		// Set before the clock runs, so nothing reads it while it is set.
		clock.now.NoFit, clock.now.Had = !build.fits, build.had
		go clock.run() // No recover: reportSafely has it.
		defer clock.stop()
		build.clock = clock
		listen = clock.listen(listen)
	}

	if !haveReply && opts.Local != nil {
		err := e.Log.Step("choosing and condensing on this machine", func() error {
			local := *opts.Local
			local.Keep = fitKeep
			// A recipe that edits in a second ask thinks half as long in
			// each, so it thinks no longer in all.
			if recipe.Edit && local.Think > 0 {
				local.Think /= 2
			}
			answer, err := e.CallLocal(ctx, local, recipe, prompt, len(units), opts.Count,
				opts.MaxTokens, opts.LogDir, listen)
			if err == nil {
				reply, how = answer.Content, answer
			}
			return err
		})
		if err != nil {
			return nil, build.failed(err)
		}
		build.answered()
		how.Content = ""
		if saveReply(e.Files, cachePath, reply, how) {
			opts.wrote.note(func(w *wroteFiles) { w.answer = cachePath })
		}
		haveReply, fresh = true, true
	}

	if !haveReply {
		// These checks only matter when a request is actually going to be
		// sent. A cached run costs nothing.
		estimate, outEstimate, measured := estimateUsage(e.Files, opts.LogDir, runes.Len(prompt), "plan")
		facts := FactsFor(opts.Model)
		sourceNote := "estimated"
		if measured {
			sourceNote = "from past runs"
		}
		likely := 0.0
		costNote := ""
		if facts.Priced {
			likely = float64(float64(estimate)/1e6*facts.PriceIn) +
				float64(float64(outEstimate)/1e6*facts.PriceOut)
			costNote = ", roughly $" + num.Fixed(likely, 2)
		}
		e.Log.Info("transcript: %s lines, %s characters", num.Thousands(len(lines)), num.Thousands(runes.Len(prompt)))
		e.Log.Info("expecting about %s tokens in and %s out (%s)%s",
			num.Thousands(estimate), num.Thousands(outEstimate), sourceNote, costNote)
		if !measured {
			e.Log.Detail("most of the output is the model thinking before it answers, " +
				"which is billed as output")
		}

		// Two more limits, for two more reasons. The model's context was
		// checked with the window, and here are its maximum output and your
		// wallet.
		if opts.MaxTokens > facts.MaxOutput {
			return nil, renderErr("--max-tokens %s is above %s's limit of %s output tokens.",
				num.Thousands(opts.MaxTokens), opts.Model, num.Thousands(facts.MaxOutput))
		}
		if facts.Priced && likely > opts.Budget {
			return nil, renderErr("this call would cost about $%s, over your $%s limit. "+
				"Raise it with --budget if that is fine.", num.Fixed(likely, 2), num.Fixed(opts.Budget, 2))
		}

		err := e.Log.Step("choosing and condensing", func() error {
			var err error
			system := recipe.System
			if system == "" {
				system = noSystem
			}
			// A prefilled brace is the start of a JSON answer, and an
			// answer without JSON would begin with it too.
			if plain != nil && e.Prefill {
				e.Prefill = false
			}
			reply, err = e.CallAPIWithHeadroom(ctx, prompt, opts.Model, opts.MaxTokens,
				opts.LogDir, "plan", system, listen)
			return err
		})
		if err != nil {
			return nil, build.failed(err)
		}
		build.answered()
		if saveReply(e.Files, cachePath, reply, nil) {
			opts.wrote.note(func(w *wroteFiles) { w.answer = cachePath })
		}
		fresh = true
	}

	// The whole answer is read once more when it is done. Every clip in it
	// has normally been taken by now. This catches what the scanner could
	// not see, an answer that only parses once it is salvaged, and says
	// what was wrong with the clips that were left out.
	whole := reply
	if plain != nil {
		whole = plain.answer(reply)
	}
	data, note, err := ExtractJSONObject(whole, "clips")
	switch {
	case err != nil && build.count() > 0:
		// The clips taken as the answer arrived are whole and checked. What
		// is left of it cannot be read, and a repair would only be asked to
		// guess at it.
		e.Log.Warn("the end of the answer could not be read. The %d clip(s) before it are kept.",
			build.count())
		data = nil
	case err != nil && (opts.Local != nil || plain != nil):
		// A repair is asked for JSON, and an answer without it has
		// nothing a repair could put right.
		return nil, build.failed(renderErr("%s The prompt and the answer are in %s.", err, opts.LogDir))
	case err != nil:
		e.Log.Warn("%s", err)
		if opts.LogDir != "" {
			e.Log.Warn("the raw reply is in %s", opts.LogDir)
		}
		var repaired string
		stepErr := e.Log.Step("repairing the reply", func() error {
			var err error
			repaired, err = e.RepairJSON(ctx, reply, opts.Model, opts.LogDir)
			return err
		})
		if stepErr != nil {
			return nil, build.failed(stepErr)
		}
		data, note, err = ExtractJSONObject(repaired, "clips")
		if err != nil {
			return nil, build.failed(renderErr("%s The prompt and every reply are in %s, so nothing is "+
				"lost. Inspect them, or write the plan by hand.", err, opts.LogDir))
		}
		note = strings.TrimLeft(note+", after a repair call", ", ")
	}
	if note != "" {
		e.Log.Warn("the reply needed salvaging: %s", note)
	}
	if data != nil {
		raw, problems, err := ValidatePlan(data, units)
		if err != nil && build.count() == 0 {
			return nil, build.failed(err)
		}
		for i, problem := range problems {
			if i >= 6 {
				break
			}
			e.Log.Warn("in the model's answer: %s", problem)
		}
		build.rest(raw)
	}
	// Every clip of the answer is on its way now, held back to be fitted
	// or with the framers, so nothing more will be named.
	build.answerWhole()

	if held := build.holding(); len(held) > 0 {
		var ask func(string, int) (string, error)
		switch {
		case len(savedFits) > 0:
			asks := 0
			ask = func(string, int) (string, error) {
				if asks == len(savedFits) {
					return "", errors.New("the saved reply has no answer to asking once more")
				}
				asks++
				return savedFits[asks-1], nil
			}
		case fresh && opts.Local != nil:
			asks := 0
			ask = func(request string, count int) (string, error) {
				var answer *localAnswer
				step := fmt.Sprintf("fitting %d clip(s) to the length", count)
				// A fit answers without thinking. With it, the thought was
				// most of the 20 seconds it took, for a question the numbers
				// in it already answer. An edit is a judgement, and gets the
				// other half of the thinking.
				local := *opts.Local
				local.Think = 0
				if recipe.Edit {
					step = fmt.Sprintf("editing %d clip(s)", count)
					local.Think = opts.Local.Think / 2
					if opts.Local.Think < 0 {
						local.Think = DefaultThink / 2
					}
				}
				// The clock counts the clips given again, so the fill moves
				// while the model writes them rather than standing still.
				listen := build.clock.fitAsk(count)
				err := e.Log.Step(step, func() error {
					var err error
					answer, err = e.CallLocalAgain(ctx, local, recipe, prompt, reply, request,
						len(units), count, max(local.Think, 0)+1024+256*count, opts.LogDir, listen)
					return err
				})
				if err != nil {
					return "", err
				}
				key := "fit"
				if asks > 0 {
					key = "refit"
				}
				asks++
				saveFit(e.Files, cachePath, key, answer.Content, answer)
				return answer.Content, nil
			}
		}
		build.fit(ask)
		if build.clock != nil {
			build.clock.fitted(ask != nil)
		}
	}
	if build.clock != nil {
		build.clock.fitted(false)
	}

	clips, entries, ids, err := build.finish()
	if err != nil {
		return nil, err
	}
	if build.clock != nil {
		build.clock.finish(len(clips) > 0)
	}
	e.Log.OK("%d candidate clip(s) proposed, %d kept", len(entries), len(clips))
	if len(clips) == 0 && len(build.taken) > 0 {
		// A window searched again can hold nothing but the moments its
		// clips have. That is an answer, not a failure: the search is
		// kept as a plan with no clips, so it counts as a pass and Search
		// moves on rather than asking about the same window again.
		if err := build.none(); err != nil {
			return nil, err
		}
		e.Log.OK("no moments beyond the clips there are")
		return &PlanFile{Source: filepath.Base(sourcePath), PlanID: build.planID,
			PlannedWith: build.stamp, Clips: []PlanClip{}}, nil
	}
	if len(clips) == 0 {
		return nil, renderErr("no usable clips came back from the model")
	}
	proposed := map[string][][2]float64{}
	for _, c := range clips {
		for _, seg := range c.Segments {
			proposed[c.ID] = append(proposed[c.ID], [2]float64{float64(seg.Start), float64(seg.End)})
		}
	}
	span := timed.Window{Start: 0, End: source.Duration}
	if opts.Window != nil {
		span = *opts.Window
	}
	planID := e.recordPlan(opts, sourcePath, span, lines, prompt, fingerprint, fresh, entries, ids,
		proposed, build.planID)
	if err := build.settle(planID); err != nil {
		return nil, err
	}
	if opts.Local == nil {
		e.Log.Info("planning used %d API request(s) over %d HTTP attempt(s)",
			e.Calls.Requests, e.Calls.Attempts)
	}
	return &PlanFile{Source: filepath.Base(sourcePath), PlanID: planID, PlannedWith: build.stamp,
		Clips: clips}, nil
}

// saveReply keeps an answer so the same transcript is never planned twice.
// It is stored parsed when it parses, so the file is readable rather than one
// long escaped line. It says whether the answer was written.
func saveReply(fsys afero.Fs, cachePath, reply string, how *localAnswer) bool {
	if cachePath == "" {
		return false
	}
	// How the model got to its answer goes beside it, where there is
	// anything to say: the tokens it read, thought and wrote, and how fast.
	extra := ""
	if how != nil {
		if told, err := json.MarshalIndent(how, "  ", "  "); err == nil {
			extra = ",\n  \"how\": " + string(told)
		}
	}
	var body []byte
	if json.Valid([]byte(reply)) {
		var indented bytes.Buffer
		if json.Indent(&indented, []byte(reply), "  ", "  ") == nil {
			body = []byte("{\n  \"parsed\": " + indented.String() + extra + "\n}")
		}
	}
	// An answer without JSON keeps how it was got too, which the
	// comparison reads.
	if body == nil {
		saved := map[string]any{"text": reply}
		if how != nil {
			saved["how"] = how
		}
		body, _ = MarshalPlan(saved)
	}
	return afero.WriteFile(fsys, cachePath, body, 0o644) == nil
}

// saveFit adds the answer about the clips that did not fit to the saved
// reply, under key, where a search that reuses the reply finds it.
func saveFit(fsys afero.Fs, cachePath, key, fit string, how *localAnswer) {
	if cachePath == "" {
		return
	}
	data, err := afero.ReadFile(fsys, cachePath)
	if err != nil {
		return
	}
	var saved map[string]json.RawMessage
	if json.Unmarshal(data, &saved) != nil {
		return
	}
	value, _ := json.Marshal(fit)
	saved[key] = value
	// How the model got to it goes beside it, as with the first answer, so
	// a comparison counts every ask and what it took.
	if how != nil {
		told := *how
		told.Content = ""
		if body, err := json.Marshal(told); err == nil {
			saved[key+"_how"] = body
		}
	}
	if body, err := json.MarshalIndent(saved, "", "  "); err == nil {
		_ = afero.WriteFile(fsys, cachePath, body, 0o644)
	}
}

// windowFits says whether the transcript of a window fits in one request to
// the model that is going to read it.
func (m *Machine) windowFits(lines []Line, opts PlanOptions) error {
	room := m.planRoom(opts)
	recipe := opts.recipe()
	have := runes.Len(recipe.Request(lines, recipe.units(lines), opts)) - runes.Len(recipe.Request(nil, nil, opts))
	if have <= room.Chars {
		return nil
	}
	if room.By == "budget" {
		return renderErr("the transcript of this window is %s characters, and a search within "+
			"the $%s budget reads at most %s. Choose a shorter window, or raise the budget with --budget.",
			num.Thousands(have), num.Fixed(opts.Budget, 2), num.Thousands(room.Chars))
	}
	name := opts.Model
	if opts.Local != nil && opts.Local.Model != "" {
		name = filepath.Base(opts.Local.Model)
	}
	return renderErr("the transcript of this window is %s characters, and %s reads at most %s "+
		"at once. Choose a shorter window.", num.Thousands(have), name, num.Thousands(room.Chars))
}

// wholeClip is the one clip of an episode shorter than a clip at its
// shortest: every line of it, shaped, framed and written by the plan
// builder the way every clip is, so its edges still lose their filler and
// its long pauses are still cut. Nobody chose it, so there is no answer
// to record and nothing to train on.
func (e *Engine) wholeClip(ctx context.Context, sourcePath string, source SourceInfo,
	lines []Line, opts PlanOptions) (*PlanFile, error) {
	if len(lines) == 0 {
		return nil, ErrNoSpeech
	}
	opts.Count = 1
	// The episode is the one moment there is. A clip of it still in the
	// list, however it was trimmed, is the clip, and a search finds
	// nothing new. One removed is no answer to a search asked for since,
	// which is asking for it again, and the removed one goes as it is
	// written, see PlanOptions.Replaces.
	listed := len(opts.Listed) > 0
	opts.Taken = nil
	build := e.newPlanBuilder(ctx, sourcePath, source, lines, nil, opts, "")
	defer build.stop()
	if listed {
		// The same answer as a window of a long episode with nothing
		// beyond its clips, see BuildPlan.
		if err := build.none(); err != nil {
			return nil, err
		}
		e.Log.OK("the episode is shorter than a clip and its clip is in the list, so there is nothing new")
		return &PlanFile{Source: filepath.Base(sourcePath), PlanID: build.planID,
			PlannedWith: build.stamp, Clips: []PlanClip{}}, nil
	}
	all := [2]int{1, len(lines)}
	build.propose(PlanEntry{Keep: [][2]int{all}, Heart: all})
	clips, _, _, err := build.finish()
	if err != nil {
		return nil, err
	}
	if len(clips) == 0 && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(clips) == 0 {
		return nil, renderErr("there is nothing to make a clip of in this video")
	}
	e.Log.OK("the episode is shorter than a clip at its shortest, so it is the clip")
	return &PlanFile{Source: filepath.Base(sourcePath), PlannedWith: build.stamp, Clips: clips}, nil
}
