package engine

import (
	"errors"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/afero"

	"framefairy/engine/runlog"
)

// Whatever writes for a video writes into its work folder when that is
// there, and never makes it. Each of these made it again: a video removed
// with its files while one of them still ran had its folder back.
//
// On the real disk: a job's log is opened through os.Root, which only the
// disk has, and a short is ffmpeg's to write.
func TestNothingThatWritesForAVideoMakesItsWorkFolder(t *testing.T) {
	t.Parallel()
	source := filepath.Join(t.TempDir(), "ep.mp4")
	if err := afero.WriteFile(disk, source, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	work := WorkDir(source)
	e := NewEngine(runlog.New(io.Discard, false, false), NewMachine(disk))
	for name, write := range map[string]func() error{
		"a job's record": func() error { return WriteJob(disk, source, JobRecord{ID: SearchID, Kind: JobSearch}) },
		"a job's log": func() error {
			f, err := OpenJobLog(source, JobSearch, time.Unix(0, 0))
			if err == nil {
				_ = f.Close()
			}
			return err
		},
		"the label":         func() error { _, err := WriteLabel(disk, source, Label{Text: "Anna", Colour: "#942192"}); return err },
		"the loudness":      func() error { return e.MeasureLevels(t.Context(), source, nil, nil) },
		"a transcription":   func() error { return NewProject(e, source, DefaultOptions()).Transcribe(t.Context()) },
		"the folder itself": func() error { return MakeDir(disk, work) },
		"a folder in it":    func() error { return MakeDir(disk, filepath.Join(work, "out", "a")) },
	} {
		if err := write(); !errors.Is(err, ErrNoWorkFolder) {
			t.Errorf("%s, with the work folder gone, gave %v", name, err)
		}
		if there, _ := afero.Exists(disk, work); there {
			t.Fatalf("%s made the work folder", name)
		}
	}
}

// A run of the command line takes its video in, so it makes the work
// folder, and not before it knows that what it is asked for can be done.
func TestARunOfTheCommandLineMakesTheWorkFolder(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		count int
		made  bool
	}{{"a run", 0, true}, {"one asked for what cannot be", -1, false}} {
		fsys, source := afero.NewMemMapFs(), "/home/tim/ep.mp4"
		if err := afero.WriteFile(fsys, source, []byte("video"), 0o644); err != nil {
			t.Fatal(err)
		}
		opts := DefaultOptions()
		opts.Source, opts.Count = source, c.count
		// No ffmpeg by that name, so the run ends right after.
		opts.FFmpeg, opts.FFprobe = "/nowhere/ffmpeg", "/nowhere/ffprobe"
		if NewEngine(runlog.New(io.Discard, false, false), NewMachine(fsys)).Run(t.Context(), opts) == 0 {
			t.Errorf("%s worked", c.name)
		}
		if there, _ := afero.DirExists(fsys, WorkDir(source)); there != c.made {
			t.Errorf("%s: the work folder is there %v, want %v", c.name, there, c.made)
		}
	}
}
