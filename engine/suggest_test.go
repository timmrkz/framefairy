package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"framefairy/engine/num"
	"framefairy/engine/runlog"
)

func TestSuggestedWindow(t *testing.T) {
	for _, c := range []struct{ Duration, Window float64 }{
		{300, 300},
		{600, 600},
		{900, 600},
		{1200, 600},
		{1500, 600},
		{1800, 600},
		{2700, 900},
		{3600, 900},
		{5400, 1200},
		{7200, 1200},
		// The video of #594, 2:40:10, whose windows were 23 minutes.
		{9609.664, 1800},
		{14400, 1800},
		{8 * 3600, 1800},
	} {
		if got := SuggestedWindow(c.Duration); math.Abs(got-c.Window) > 0.5 {
			t.Errorf("an episode of %s: windows of %s, want %s", HMS(c.Duration), HMS(got), HMS(c.Window))
		}
	}
}

// A window is a length a person reads at a glance, whatever the
// episode's length, and none is shorter than the least.
func TestSuggestedWindowsAreRoundLengths(t *testing.T) {
	for d := leastWindow + 1.0; d < 6*3600; d += 37 {
		w := SuggestedWindow(d)
		if !slices.Contains(windowLengths, w) {
			t.Fatalf("%s: windows of %s", HMS(d), HMS(w))
		}
	}
}

func TestSuggestedCount(t *testing.T) {
	for _, c := range []struct {
		Window, Least, Most float64
		Count               int
	}{
		{60, 20, 30, 1},
		{300, 20, 30, 2},
		{350, 20, 30, 3},
		{600, 20, 30, 3},
		{900, 20, 30, 4},
		{1200, 20, 30, 5},
		{1800, 20, 30, 6},
		{3600, 20, 30, 8},
		{1800, 45, 60, 3},
	} {
		if got := SuggestedCount(c.Window, c.Least, c.Most); got != c.Count {
			t.Errorf("%s at %s to %s s: %d clips, want %d", HMS(c.Window), trimFloat(c.Least),
				trimFloat(c.Most), got, c.Count)
		}
	}
}

func TestSuggestedThink(t *testing.T) {
	for _, c := range []struct {
		Window float64
		Think  int
	}{
		{60, 512},
		{600, 683},
		{900, 1024},
		{1200, 1365},
		{1800, 2048},
		{3600, 4096},
		{14400, 4096},
	} {
		if got := SuggestedThink(c.Window); got != c.Think {
			t.Errorf("%s: %d tokens, want %d", HMS(c.Window), got, c.Think)
		}
	}
}

// A search given no count and no thinking budget looks for the clips its
// window suggests and thinks what its window suggests, and says so in its
// plan.
//
// On the real disk: a search runs ffmpeg on the episode.
func TestASearchTakesWhatItsWindowSuggests(t *testing.T) {
	t.Parallel()
	source := testEpisode(t, "40")
	var heard int32
	var mu sync.Mutex
	var budgets []float64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request map[string]any
		_ = json.NewDecoder(r.Body).Decode(&request)
		if b, ok := request["reasoning_budget_tokens"].(float64); ok {
			mu.Lock()
			budgets = append(budgets, b)
			mu.Unlock()
		}
		writeLocalStream(w, "1 1 1\n", 7)
	}))
	defer server.Close()

	e := NewEngine(runlog.New(&bytes.Buffer{}, false, false), NewMachine(disk))
	e.OpenRecognizer = func(string) (Recognizer, error) { return fakeRecognizer{&heard}, nil }
	base := DefaultOptions()
	if base.Count != 0 || base.Think != ThinkForWindow {
		t.Fatalf("the defaults are %d clips and %d tokens", base.Count, base.Think)
	}
	base.LLMURL = server.URL
	base.ASRModel = t.TempDir()
	base.Min, base.Max = 5, 10
	p := addedProject(t, e, source, base)
	path, err := p.Plan(context.Background(), PlanRequest{From: 0, To: 30})
	if err != nil {
		t.Fatalf("plan: %v %s", err, p.LastError())
	}
	plan, _, err := LoadClips(disk, path)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := num.AsFloat(plan.PlannedWith()["count"]); int(got) != SuggestedCount(30, 5, 10) {
		t.Errorf("the plan asked for %v clips", plan.PlannedWith()["count"])
	}
	mu.Lock()
	defer mu.Unlock()
	if len(budgets) == 0 || int(budgets[0]) != SuggestedThink(30) {
		t.Errorf("the model was given %v tokens to think, want %d", budgets, SuggestedThink(30))
	}
}
