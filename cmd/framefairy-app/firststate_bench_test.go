package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/afero"

	"framefairy/engine"
)

// How long the first state of a transcribed video with 24 clips takes,
// the state a person waits on when the video is opened: every clip's
// crop and captions are worked out, none is kept yet. A new app for
// each round, set up off the clock. The first frame of the video preview
// is dressed with the chosen clip's captions. The second case adds the
// window's call for them, which the frame waited on before the clip list
// named them, the third the dresser laying them out under the name the
// state gave them, which is what the frame waits on now.
func BenchmarkTheFirstStateOfATranscribedVideo(b *testing.B) {
	b.Run("state", func(b *testing.B) { firstState(b, "") })
	b.Run("state and the chosen clip's captions", func(b *testing.B) { firstState(b, "captions") })
	b.Run("state and the chosen clip's first dress", func(b *testing.B) { firstState(b, "dress") })
}

func firstState(b *testing.B, then string) {
	var words [][3]any
	for at := 0.0; at < 3600; at += 0.4 {
		words = append(words, [3]any{at, at + 0.3, fmt.Sprintf("w%d", len(words))})
	}
	var clips []string
	for i := 1; i <= 24; i++ {
		at := float64(i * 140)
		clips = append(clips, fmt.Sprintf(`{"id": "%02d", "slug": "c%d", "segments": [{"start": %v, "end": %v}, {"start": %v, "end": %v}]}`, i, i, at, at+12, at+14, at+26))
	}
	body := `{"source": "ep.mp4", "clips": [` + strings.Join(clips, ",") + `]}`
	ctx := context.Background()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		svc, eps := memoryLibrary(b, "ep.mp4")
		video := eps[0]
		withJobs(svc)
		svc.probeVideo = func(context.Context, string) (engine.SourceInfo, error) {
			return engine.SourceInfo{Width: 1920, Height: 1080, FPSNum: 25, FPSDen: 1, Duration: 3600}, nil
		}
		if err := afero.WriteFile(svc.store.files, filepath.Join(engine.LogsDir(video), "clips.json"), []byte(body), 0o644); err != nil {
			b.Fatal(err)
		}
		heardEpisode(b, svc, video, 3600, words)
		plan := filepath.Join(engine.LogsDir(video), "clips.json")
		b.StartTimer()
		state, err := svc.State(ctx, video)
		if err != nil {
			b.Fatal(err)
		}
		switch then {
		case "captions":
			if _, err := svc.Captions(video, plan, "01"); err != nil {
				b.Fatal(err)
			}
		case "dress":
			if kept, ok := svc.track(state.Clips[0].Track); !ok || kept.drawing == nil {
				b.Fatal("the chosen clip's captions were not laid out under their name")
			}
		}
	}
}
