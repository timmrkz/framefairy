package main

import (
	"slices"
	"testing"

	"github.com/spf13/afero"

	"framefairy/engine"
)

// The episode may come before or after the flags, and a list of clips is
// read however it is spaced.

func TestTheEpisodeMayComeAnywhere(t *testing.T) {
	for _, argv := range [][]string{
		{"ep.mp4", "--keep", "01,04", "--reject=02"},
		{"--keep", "01,04", "ep.mp4", "--reject=02"},
		{"--keep", "01,04", "--reject=02", "ep.mp4"},
	} {
		episode, rest := splitArgs(argv)
		if episode != "ep.mp4" {
			t.Errorf("%v: the episode is %q", argv, episode)
		}
		if want := []string{"--keep", "01,04", "--reject=02"}; !slices.Equal(rest, want) {
			t.Errorf("%v: the flags are %v, want %v", argv, rest, want)
		}
	}
}

func TestAListOfClipsIsReadHoweverItIsSpaced(t *testing.T) {
	if got := ids(" 01, 04,,07 "); !slices.Equal(got, []string{"01", "04", "07"}) {
		t.Errorf("got %v", got)
	}
	if got := ids(""); len(got) != 0 {
		t.Errorf("nothing was read as %v", got)
	}
}

// mark fails when its decision could not be recorded, a training folder on
// a drive that is not there. It said "recorded in" and the folder before.
func TestAMarkThatIsNotRecordedFails(t *testing.T) {
	t.Parallel()
	memory := afero.NewMemMapFs()
	plan := "/home/tim/ep.framefairy/logs/clips.json"
	if err := afero.WriteFile(memory, plan, []byte(`{"plan_id": "p-1", "clips": [
  {"id": "01", "slug": "eins", "segments": [{"start": 1, "end": 9}]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	args := []string{"/home/tim/ep.mp4", "--plan", plan, "--reject", "01"}
	dir := "/home/tim/.framefairy/training"
	if err := markOn(memory, engine.NewRecords(afero.NewReadOnlyFs(memory), dir, dir+"/speed.json"), args); err == nil {
		t.Error("a decision that was not recorded was said to be")
	}
	if err := markOn(memory, engine.NewRecords(memory, dir, dir+"/speed.json"), args); err != nil {
		t.Errorf("a decision that was recorded failed: %v", err)
	}
	if ok, _ := afero.Exists(memory, dir+"/decisions.jsonl"); !ok {
		t.Error("nothing was recorded")
	}
}
