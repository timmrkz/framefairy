package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"framefairy/engine/runes"
	"framefairy/engine/runlog"
	"framefairy/engine/timed"
)

// The default recipe is middle with the pauses marked, Tim's choice of
// 4 October, and its answer is the one PromptVersion names. lines asks
// exactly what it always asked, so a saved reply of it is found again.
func TestTheDefaultRecipeIsMiddleWithThePauses(t *testing.T) {
	r, err := RecipeNamed("")
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "middle" || r.Version != PromptVersion || r.Plain == nil {
		t.Fatalf("the default recipe is %s, version %d", r.Name, r.Version)
	}
	lines := []Line{speech(0, 0, "Was", "ist", "deine", "erste", "Erinnerung?"),
		speech(4, 1.5, "Erste", "Erinnerung?")}
	request := r.Request(lines, nil, PlanOptions{Count: 2, MaxLen: 30})
	if !strings.Contains(request, "[2] … Erste Erinnerung?") {
		t.Errorf("the default recipe does not mark the pause:\n%s", request)
	}
	old, _ := RecipeNamed("lines")
	if old.System != SystemPrompt || old.Version != 4 || old.Schema(2, 3) != planSchema(2, 3) {
		t.Error("lines asks something new")
	}
	if !IsExperiment("lines") || IsExperiment("middle") || IsExperiment("") {
		t.Error("only a recipe other than middle is an experiment")
	}
}

func TestAnUnknownRecipeIsRefusedByName(t *testing.T) {
	if _, err := RecipeNamed("nonsense"); err == nil {
		t.Fatal("a recipe that does not exist was taken")
	}
	// Options that name one anyway are searched with the default, rather
	// than with nothing. The name is refused where it is given.
	if got := (PlanOptions{Recipe: "nonsense"}).recipe().Name; got != DefaultRecipe {
		t.Errorf("got %s", got)
	}
}

// A recipe may number runs of lines, sentences say. What the model answers
// in those numbers is read back into the lines they stand for.
func TestAnAnswerInUnitsBecomesLines(t *testing.T) {
	// Three units over seven lines: 1-2, 3-5, 6-7.
	units := [][2]int{{0, 1}, {2, 4}, {5, 6}}
	answer := map[string]any{"slug": "a", "title": "t", "reason": "r",
		"keep": []any{[]any{1, 1}, []any{3, 3}}}
	entry, problems, ok := readEntry(answer, 1, units)
	if !ok || len(problems) > 0 {
		t.Fatalf("not read: %v", problems)
	}
	if got := fmt.Sprint(entry.Keep); got != "[[1 2] [6 7]]" {
		t.Errorf("units 1 and 3 became lines %s", got)
	}
	// A unit that does not exist is not a line either.
	answer["keep"] = []any{[]any{1, 4}}
	if _, _, ok := readEntry(answer, 1, units); ok {
		t.Error("unit 4 of 3 was taken")
	}
}

// Stories leaves the pauses to the engine, so sentences that follow each
// other are one run, however the model wrote them. Lines keeps the model's
// word: two runs that meet cut the pause between them.
func TestSentencesThatFollowEachOtherAreOneRun(t *testing.T) {
	if got := fmt.Sprint(joinRuns([][2]int{{318, 318}, {319, 319}, {320, 322}, {325, 326}, {327, 327}})); got != "[[318 322] [325 327]]" {
		t.Errorf("joined %s", got)
	}
	stories, _ := RecipeNamed("stories")
	lines, _ := RecipeNamed("lines")
	if !stories.Joins || lines.Joins {
		t.Error("stories must join runs and lines must not")
	}
}

func speech(start, gap float64, words ...string) Line {
	var cues []timed.Cue
	at := start
	for _, w := range words {
		cues = append(cues, timed.Cue{Start: at, End: at + 0.3, Text: w})
		at += 0.4
	}
	return Line{Cues: cues, GapBefore: gap}
}

// Sentences are runs of whole lines, one after the other, with none left
// out, ending where a line ends a sentence and never at a pause alone.
func TestStoriesNumbersSentences(t *testing.T) {
	lines := []Line{
		speech(0, 0, "Als", "ich", "klein", "war,"),
		speech(2, 0.5, "stand", "meine", "Oma", "in", "der", "Tür."),
		speech(5, 0.3, "Sie", "hatte", "einen", "Korb"),
		speech(8, 1.4, "und", "ich", "wusste", "es."),
	}
	for i := range lines {
		lines[i].Index = i + 1
	}
	// "Sie hatte einen Korb" and, after a pause, "und ich wusste es." are
	// one sentence. The pause shows inside it.
	units := sentenceUnits(lines)
	if got := fmt.Sprint(units); got != "[[0 1] [2 3]]" {
		t.Fatalf("sentences %s", got)
	}
	written := writeSentences(lines, units)
	want := "(0:00) [1] Als ich klein war, stand meine Oma in der Tür. [2] Sie hatte einen Korb … und ich wusste es."
	if written != want {
		t.Errorf("written as\n%s\nnot\n%s", written, want)
	}
}

// The model cannot tell time from sentence numbers, so the stories recipe
// says the length in words, at the rate the speaker talks.
func TestStoriesSaysTheLengthInWords(t *testing.T) {
	var lines []Line
	for i := range 10 {
		// Five words in two seconds, every three seconds: 5/3 a second.
		lines = append(lines, speech(float64(i)*3, 1, "eins", "zwei", "drei", "vier", "fünf."))
		lines[i].Index = i + 1
	}
	lines[len(lines)-1].Cues[4].End = 30
	request := storiesRequest(lines, sentenceUnits(lines), PlanOptions{Count: 2, MinLen: 20, MaxLen: 30})
	if want := "about 1.7 words a second, so 20 to 30 seconds is about 33 to 50 words."; !strings.Contains(request, want) {
		t.Errorf("the request has no %q:\n%s", want, request)
	}
	// Too little speech to tell says nothing of it.
	if short := storiesRequest(lines[:1], [][2]int{{0, 0}}, PlanOptions{Count: 1}); strings.Contains(short, "words a second") {
		t.Errorf("a rate from two seconds:\n%s", short)
	}
}

// A search with another recipe is an experiment. Its plan goes in a folder
// of its own, the episode's plan and captions are left alone, nothing is
// rendered and nothing is recorded for training.
//
// On the real disk: ffmpeg reads the episode the search hears.
func TestAnExperimentKeepsToItself(t *testing.T) {
	t.Parallel()
	source := testEpisode(t, "40")
	var heard, asked int32
	server := fakeModel(t, &asked)
	defer server.Close()
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(disk))
	e.OpenRecognizer = func(string) (Recognizer, error) { return fakeRecognizer{&heard}, nil }
	records := ownRecords(e)

	base := DefaultOptions()
	base.LLMURL = server.URL
	base.ASRModel = t.TempDir()
	base.Recipe = "stories"
	p := addedProject(t, e, source, base)
	ctx := context.Background()

	captions := filepath.Join(p.WorkDir(), "captions")
	if err := os.MkdirAll(captions, 0o755); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(captions, "01.srt")
	if err := os.WriteFile(kept, []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	plan, err := p.Plan(ctx, PlanRequest{Count: 1})
	if err != nil {
		t.Fatalf("plan: %v %s", err, p.LastError())
	}
	if want := filepath.Join(p.WorkDir(), "experiments", "stories", "clips.json"); plan != want {
		t.Errorf("the plan is %s, not %s", plan, want)
	}
	if _, err := os.Stat(plan); err != nil {
		t.Errorf("no plan was written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(p.LogsDir(), "clips.json")); !os.IsNotExist(err) {
		t.Error("the experiment wrote the episode's own plan")
	}
	if _, err := os.Stat(kept); err != nil {
		t.Error("the experiment set the episode's captions aside")
	}
	if n := 0; records.readRecords(filepath.Join(records.TrainingDir(), "plans.jsonl"), func([]byte) { n++ }) == nil && n > 0 {
		t.Errorf("the experiment was recorded for training")
	}
	if asked != 1 {
		t.Errorf("the model was asked %d times", asked)
	}
}

// A comparison searches the same window once with each recipe, each as an
// experiment, the default recipe included, and writes a report that holds
// every one of them.
//
// On the real disk: ffmpeg reads the episode the searches hear.
func TestAComparisonReportsEveryRecipe(t *testing.T) {
	t.Parallel()
	source := testEpisode(t, "40")
	var heard, asked int32
	server := fakeModel(t, &asked)
	defer server.Close()
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(disk))
	e.OpenRecognizer = func(string) (Recognizer, error) { return fakeRecognizer{&heard}, nil }

	opts := DefaultOptions()
	opts.Source = source
	opts.LLMURL = server.URL
	opts.ASRModel = t.TempDir()
	opts.Count = 1
	opts.Replan = true
	runs, report, err := e.Compare(context.Background(), opts, []string{"lines", "stories"})
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 || asked != 2 {
		t.Fatalf("%d runs, the model asked %d times", len(runs), asked)
	}
	for _, run := range runs {
		if run.Failed != "" || len(run.Clips) != 1 || run.PromptChars == 0 {
			t.Errorf("%s: %+v", run.Recipe, run)
		}
		dir := filepath.Join(WorkDir(source), "experiments", run.Recipe)
		if filepath.Dir(run.Plan) != dir {
			t.Errorf("%s's plan is %s", run.Recipe, run.Plan)
		}
		// Each recipe keeps what it asked and what came back, and the
		// next one does not write over it.
		prompt, err := os.ReadFile(filepath.Join(dir, "prompt.txt"))
		if err != nil || runes.Len(string(prompt)) != run.PromptChars {
			t.Errorf("%s kept no prompt of its own: %v", run.Recipe, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "reply.json")); err != nil {
			t.Errorf("%s kept no reply: %v", run.Recipe, err)
		}
	}
	body, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## lines", "## stories", "### 1. Erste"} {
		if !bytes.Contains(body, []byte(want)) {
			t.Errorf("the report has no %q:\n%s", want, body)
		}
	}
	if _, err := os.Stat(filepath.Join(WorkDir(source), "logs", "clips.json")); !os.IsNotExist(err) {
		t.Error("the comparison wrote the episode's own plan")
	}
}

// A side of a comparison keeps the prompt its search wrote, though the file
// looks as it did before. Two sides that differ only in thinking send the
// same request, so the second writes a prompt exactly as long as the
// first, and a disk's coarse clock can stamp both with the same time. A
// comparison that judged by a file's time and length then kept no prompt
// for the second side, #395. The stand-in model sets the time back by
// hand, so no clock decides what this test sees.
//
// On the real disk: ffmpeg reads the episode the searches hear.
func TestASideKeepsThePromptItWroteThoughItLooksUnchanged(t *testing.T) {
	t.Parallel()
	source := testEpisode(t, "40")
	prompt := filepath.Join(WorkDir(source), "logs", "plan-prompt.txt")
	var heard int32
	var mu sync.Mutex
	var asks int
	var first os.FileInfo
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages       []chatMessage
			ResponseFormat json.RawMessage `json:"response_format"`
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		mu.Lock()
		defer mu.Unlock()
		// Only the first ask of a side writes the plan's prompt. An ask
		// about the clips off the length writes a prompt of its own.
		if len(request.Messages) <= 2 {
			asks++
			info, err := os.Stat(prompt)
			switch {
			case err != nil:
				t.Errorf("ask %d: no prompt was written before it: %v", asks, err)
			case asks == 1:
				first = info
			case info.Size() != first.Size():
				t.Errorf("the two sides wrote prompts of %d and %d bytes, so this is not the case it is about",
					first.Size(), info.Size())
			default:
				if err := os.Chtimes(prompt, first.ModTime(), first.ModTime()); err != nil {
					t.Error(err)
				}
			}
		}
		answer := "1 1 1\n"
		if len(request.ResponseFormat) > 0 {
			answer = `{"clips": [{"slug": "erste", "title": "Erste", "reason": "Test", "keep": [[1, 1]]}]}`
		}
		writeLocalStream(w, answer, 7)
	}))
	defer server.Close()
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(disk))
	e.OpenRecognizer = func(string) (Recognizer, error) { return fakeRecognizer{&heard}, nil }

	opts := DefaultOptions()
	opts.Source = source
	opts.LLMURL = server.URL
	opts.ASRModel = t.TempDir()
	opts.Count = 1
	opts.Replan = true
	runs, _, err := e.Compare(context.Background(), opts, []string{"lines@1024", "lines@2048"})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	asked := asks
	mu.Unlock()
	if len(runs) != 2 || asked != 2 {
		t.Fatalf("%d runs, the model asked %d times", len(runs), asked)
	}
	for _, run := range runs {
		if run.PromptChars == 0 {
			t.Errorf("%s kept no prompt, though its search wrote one", run.Recipe)
		}
		kept, err := os.ReadFile(filepath.Join(WorkDir(source), "experiments", run.Recipe, "prompt.txt"))
		if err != nil || runes.Len(string(kept)) != run.PromptChars {
			t.Errorf("%s kept no copy of its prompt: %v", run.Recipe, err)
		}
		if run.Plan == "" {
			t.Errorf("%s has no plan, though its search wrote one", run.Recipe)
		}
	}
}

// A comparison in which every search failed has nothing to report, and says
// so rather than pointing at a report of failures.
//
// On the real disk: ffmpeg reads the episode the searches hear.
func TestAComparisonOfFailuresIsAFailure(t *testing.T) {
	t.Parallel()
	source := testEpisode(t, "40")
	var heard int32
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(disk))
	e.OpenRecognizer = func(string) (Recognizer, error) { return fakeRecognizer{&heard}, nil }

	opts := DefaultOptions()
	opts.Source = source
	opts.ASRModel = t.TempDir()
	opts.LLMModel = filepath.Join(t.TempDir(), "missing.gguf")
	opts.Count = 1
	opts.Replan = true
	runs, report, err := e.Compare(context.Background(), opts, []string{"lines", "stories"})
	if err == nil || report != "" {
		t.Fatalf("a comparison of two failures was written to %q", report)
	}
	if len(runs) != 2 || runs[0].Failed == "" || runs[1].Failed == "" {
		t.Errorf("runs %+v", runs)
	}
	if matches, _ := filepath.Glob(filepath.Join(WorkDir(source), "experiments", "compare-*.md")); len(matches) > 0 {
		t.Errorf("a report was written: %v", matches)
	}
}

// A side of a comparison may be a recipe thinking for a set number of
// tokens. The same recipe then runs twice, each in a folder of its own,
// and the model is told the budget of each.
//
// On the real disk: ffmpeg reads the episode the searches hear.
func TestAComparisonOfThinkingBudgets(t *testing.T) {
	t.Parallel()
	if v, err := ParseVariant("stories@1024"); err != nil || v.Recipe != "stories" || v.Think == nil || *v.Think != 1024 {
		t.Errorf("stories@1024 read as %+v %v", v, err)
	}
	if v, err := ParseVariant("lines"); err != nil || v.Think != nil {
		t.Errorf("lines read as %+v %v", v, err)
	}
	if v, err := ParseVariant("stories@1024~0.3"); err != nil || *v.Think != 1024 || v.Temperature == nil || *v.Temperature != 0.3 {
		t.Errorf("stories@1024~0.3 read as %+v %v", v, err)
	}
	if v, err := ParseVariant("lines~0"); err != nil || v.Think != nil || v.Temperature == nil || *v.Temperature != 0 {
		t.Errorf("lines~0 read as %+v %v", v, err)
	}
	for _, bad := range []string{"stories@", "stories@viel", "stories@-2", "@1024", "nonsense@1024",
		"stories~", "stories~warm", "stories~3", "stories~-1", "stories~NaN"} {
		if _, err := ParseVariant(bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}

	source := testEpisode(t, "40")
	var mu sync.Mutex
	var budgets, seeds []float64
	var temperatures []any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request map[string]any
		_ = json.NewDecoder(r.Body).Decode(&request)
		if messages, _ := request["messages"].([]any); len(messages) <= 2 {
			mu.Lock()
			budgets = append(budgets, request["reasoning_budget_tokens"].(float64))
			seed, _ := request["seed"].(float64)
			seeds = append(seeds, seed)
			temperatures = append(temperatures, request["temperature"])
			mu.Unlock()
		}
		writeLocalStream(w, `{"clips": [{"slug": "erste", "title": "Erste", "reason": "Test", "keep": [[1, 1]]}]}`, 7)
	}))
	defer server.Close()
	var heard int32
	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(disk))
	e.OpenRecognizer = func(string) (Recognizer, error) { return fakeRecognizer{&heard}, nil }
	opts := DefaultOptions()
	opts.Source = source
	opts.LLMURL = server.URL
	opts.ASRModel = t.TempDir()
	opts.Count = 1
	opts.Replan = true
	runs, report, err := e.Compare(context.Background(), opts, []string{"stories", "stories@1024~0.3"})
	if err != nil {
		t.Fatal(err)
	}
	// The recipe without a number thinks what its window, the whole 20 s
	// episode, suggests.
	if fmt.Sprint(budgets) != fmt.Sprintf("[%d 1024]", SuggestedThink(20)) {
		t.Errorf("the model was told to think %v", budgets)
	}
	// Both sides draw with the same seed, and only the second is told a
	// temperature.
	if fmt.Sprint(seeds) != "[1 1]" || fmt.Sprint(temperatures) != "[<nil> 0.3]" {
		t.Errorf("seeds %v, temperatures %v", seeds, temperatures)
	}
	for _, run := range runs {
		if want := filepath.Join(WorkDir(source), "experiments", run.Recipe); filepath.Dir(run.Plan) != want {
			t.Errorf("%s's plan is %s", run.Recipe, run.Plan)
		}
	}
	body, _ := os.ReadFile(report)
	for _, want := range []string{"## stories\n", "## stories@1024~0.3", "thinking at most 1,024 tokens",
		"at a temperature of 0.3", "Seed 1, temperature llama-server's own"} {
		if !bytes.Contains(body, []byte(want)) {
			t.Errorf("the report has no %q:\n%s", want, body)
		}
	}
}

// lines, since version 3, and stories2 ask with the brief put right:
// nothing about one kind of show, no "exactly" against "fewer is better",
// what must never be cut, and the task again after the transcript.
func TestTheBriefIsPutRight(t *testing.T) {
	lines := []Line{speech(0, 0, "Was", "ist", "das?"), speech(2, 0.4, "Ein", "Schirm.")}
	for i := range lines {
		lines[i].Index = i + 1
	}
	opts := PlanOptions{Count: 3, MinLen: 20, MaxLen: 30}
	for _, name := range []string{"lines", "stories2"} {
		r, err := RecipeNamed(name)
		if err != nil {
			t.Fatal(err)
		}
		request := r.Request(lines, r.units(lines), opts)
		all := strings.ToLower(r.System + request)
		for _, gone := range []string{"founder", "guest", "exactly the number", "exactly 3", "matters more than being brief"} {
			if strings.Contains(all, gone) {
				t.Errorf("%s still says %q", name, gone)
			}
		}
		if !strings.Contains(r.System, "It is never cut") {
			t.Errorf("%s does not say what is never cut", name)
		}
		after := request[strings.Index(request, "Transcript:"):]
		if !strings.Contains(after, "That is the whole transcript. Find up to 3 clips") {
			t.Errorf("%s does not say the task after the transcript:\n%s", name, request)
		}
	}
	l, _ := RecipeNamed("lines")
	if !strings.Contains(l.Request(lines, l.units(lines), opts), AnnotateLines(lines)) {
		t.Error("lines no longer writes every line with its time, pause and level")
	}
	if l.Version != 4 {
		t.Error("the brief changed, so its version has to")
	}
}

// louderAndQuieter is a minute of speech in sentences of six words, the
// third of every three said louder and the second quieter, with a pause
// of a second after every fourth sentence.
func louderAndQuieter() *Transcript {
	frames := make([]float32, 6000)
	for i := range frames {
		frames[i] = -70
	}
	var words []timed.Cue
	at := 0.5
	for sentence := 0; at < 58; sentence++ {
		level := []float32{-25, -32, -15}[sentence%3]
		for w := range 6 {
			text := "wort"
			if w == 5 {
				text = "ende."
			}
			words = append(words, timed.Cue{Start: at, End: at + 0.3, Text: text})
			for f := int(at * 100); f < int((at+0.3)*100); f++ {
				frames[f] = level
			}
			at += 0.35
		}
		at += 0.3
		if sentence%4 == 3 {
			at += 1
		}
	}
	floor := -50.0
	return fromStored(words, frames, 0, -25, &floor)
}

// A search measures the loudness of its window only for a recipe that
// writes it, and no recipe asks anything else for it: what each one
// asks is what it asked with the loudness of every line measured.
func TestEveryRecipeAsksWhatItAskedWithTheLoudnessMeasured(t *testing.T) {
	t.Parallel()
	tr := louderAndQuieter()
	measured := BuildLines(tr.Words, tr.Levels(), nil)
	if !strings.Contains(AnnotateLines(measured), "louder") || !strings.Contains(AnnotateLines(measured), "quieter") {
		t.Fatalf("the test needs lines louder and quieter than the rest:\n%s", AnnotateLines(measured))
	}
	opts := PlanOptions{Count: 2, MinLen: 20, MaxLen: 30}
	for _, name := range RecipeNames() {
		r, err := RecipeNamed(name)
		if err != nil {
			t.Fatal(err)
		}
		lines := searchLines(tr, Options{Recipe: name})
		got, want := r.Request(lines, r.units(lines), opts), r.Request(measured, r.units(measured), opts)
		if got != want {
			t.Errorf("%s asks something else without the loudness:\n%s\nwant:\n%s", name, got, want)
		}
		if r.Transcript != nil && r.Transcript(lines, opts) != r.Transcript(measured, opts) {
			t.Errorf("%s writes its transcript otherwise without the loudness", name)
		}
		if r.Loudness != strings.Contains(want, "louder") {
			t.Errorf("%s says it writes the loudness %v, and its request does: %v", name, r.Loudness, !r.Loudness)
		}
	}
}
