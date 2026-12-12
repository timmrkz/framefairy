package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/spf13/afero"

	"framefairy/engine"
	"framefairy/engine/runlog"
)

// BenchmarkAStateSentWhileASearchRuns is what a person's window is sent up
// to four times a second while a search runs: the video's state with its
// clips and the search with three clips on their way.
func BenchmarkAStateSentWhileASearchRuns(b *testing.B) {
	svc, mine := memoryLibrary(b, "ep.mp4")
	video := mine[0]
	withJobs(svc)
	plan := filepath.Join(engine.LogsDir(video), "clips.json")
	if err := afero.WriteFile(svc.store.files, plan, []byte(historyPlan), 0o644); err != nil {
		b.Fatal(err)
	}
	heardEpisode(b, svc, video, 30, [][3]any{{10.1, 10.4, "eins"}, {10.5, 10.9, "zwei"}, {11.0, 11.4, "drei"}})
	state, err := svc.State(context.Background(), video)
	if err != nil {
		b.Fatal(err)
	}
	search := Job{ID: "s", Episode: video, Label: "find clips", State: JobRunning, Lane: LaneFinding, Progress: &runlog.Event{Kind: runlog.EventProgress, Fraction: 0.6, Remaining: 20}}
	search.Kind, search.Step = engine.JobSearch, engine.StepFinding
	for n := 1; n <= 3; n++ {
		key := "clips.json/0" + string(rune('0'+n))
		search.Underway = append(search.Underway, runlog.Underway{N: n, Start: float64(n * 100), End: float64(n*100 + 25), Title: "Ein Moment", Step: engine.StepFraming, Clip: key, Pieces: [][2]float64{{float64(n * 100), float64(n*100 + 10)}, {float64(n*100 + 12), float64(n*100 + 25)}}})
	}
	state.Jobs = []Job{search}
	for b.Loop() {
		if _, err := json.Marshal(state); err != nil {
			b.Fatal(err)
		}
	}
}
