package main

import (
	"crypto/ed25519"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"framefairy/updates"
)

// The channel list, written from what the release dev holds and what
// GitHub says of the open pull requests and main, the way publish.yml
// writes it as a build starts and when it ends.
//
// On the real disk: the release tool reads the zips and the entries it signs as files.
func TestTheChannelListIsWrittenFromWhatGitHubSays(t *testing.T) {
	private := release(t)
	public := private.Public().(ed25519.PublicKey)
	entry := func(channel, name string) []byte {
		data, err := os.ReadFile(signed(t, channel, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	head7 := "7777777777777777777777777777777777777777"
	mainHead := "9999999999999999999999999999999999999999"
	gh := &fakeGitHub{
		main:  mainHead,
		open:  []pull{{number: 7, title: "T", head: head7, branch: "b"}, {number: 8, title: "No build yet", head: "8", branch: "c"}},
		dirty: map[int]bool{7: true},
		// pr-9 was merged, so the app it followed says merged, not closed.
		ended: []endedPull{{number: 9, merged: true}, {number: 6, merged: false}},
		runs: map[string]buildRun{
			head7: {status: "in_progress"},
			// main's newest build failed, so none is coming, #840.
			mainHead: {status: "completed", conclusion: "failure"},
			"8":      {status: "queued"},
		},
	}
	old := now.Add(-2 * time.Hour)
	gh.put("channel-main.json", entry("main", "main"), old)
	gh.put("channel-pr-7.json", entry("pr-7", "#7 T"), old)
	gh.put("channel-pr-9.json", entry("pr-9", "#9 Closed"), old)
	gh.put("main.zip", []byte("zip"), old)
	gh.put("pr-7.zip", []byte("zip"), old)
	gh.put("app-pr-9-old.zip", []byte("zip"), old)
	gh.put("app-pr-7-new.zip", []byte("zip"), now.Add(-10*time.Minute))
	gh.put("channels-a.json", []byte("{}"), now.Add(-time.Hour))
	gh.put("channels-b.json", []byte("{}"), old)
	trees := fakeTrees{"abc1234def56.." + head7: {"engine/run.go"}}

	if err := writeChannels(gh, trees, public, now, io.Discard); err != nil {
		t.Fatal(err)
	}

	{
		name := "channels-b.json"
		l, err := updates.Parse(gh.data[name])
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var channels []string
		for _, b := range l.Channels {
			channels = append(channels, b.Channel)
		}
		if strings.Join(channels, " ") != "main pr-7" {
			t.Errorf("%s lists %v, want main and pr-7, and not pr-9, which closed", name, channels)
		}
		if b, _ := l.Find("pr-7"); b.Newest != head7[:12] || !b.Conflict {
			t.Errorf("%s says pr-7 has %q coming and conflicts %v, want %s and true", name, b.Newest, b.Conflict, head7[:12])
		}
		if b, _ := l.Find("main"); b.Newest != "" || b.Unbuilt != mainHead[:12] {
			t.Errorf("%s says main has %q coming and %q failed, want its newest build, which failed", name, b.Newest, b.Unbuilt)
		}
		if l.Ended("pr-9") != "merged" || l.Ended("pr-6") != "closed" {
			t.Errorf("%s says pr-9 %q and pr-6 %q, want merged and closed", name, l.Ended("pr-9"), l.Ended("pr-6"))
		}
		if !l.Written.Equal(now) {
			t.Errorf("%s says it was written at %v", name, l.Written)
		}
	}
	if _, ok := gh.release["channel-pr-9.json"]; ok {
		t.Error("the entry of pr-9, which is not open, is still there")
	}
	// Only the older copy is replaced, so the newer one stays where an app
	// reads it the whole time.
	if string(gh.data["channels-a.json"]) != "{}" {
		t.Error("channels-a.json, the newer copy, was replaced")
	}
	// A zip no entry points at goes after an hour, not before.
	if _, ok := gh.release["app-pr-9-old.zip"]; ok {
		t.Error("a zip nobody can reach, two hours old, is still there")
	}
	for _, kept := range []string{"app-pr-7-new.zip", "main.zip", "pr-7.zip"} {
		if _, ok := gh.release[kept]; !ok {
			t.Errorf("%s was taken away", kept)
		}
	}
}

// A build that ended well says since when it waits to be signed and
// published, so the app does not call it being built: a wait for a Mac was
// read as a build that slow.
//
// On the real disk: the release tool reads the zips and the entries it signs as files.
func TestTheListSaysHowFarMainsNewestCommitHasCome(t *testing.T) {
	private := release(t)
	entry, err := os.ReadFile(signed(t, "main", "main"))
	if err != nil {
		t.Fatal(err)
	}
	head := strings.Repeat("9", 40)
	ended := now.Add(-15 * time.Minute)
	for _, c := range []struct {
		run             buildRun
		newest, unbuilt string
		built           time.Time
	}{
		{buildRun{status: "in_progress"}, head[:12], "", time.Time{}},
		{buildRun{status: "completed", conclusion: "cancelled"}, "", head[:12], time.Time{}},
		{buildRun{status: "completed", conclusion: "success", ended: ended}, head[:12], "", ended},
	} {
		gh := &fakeGitHub{main: head, runs: map[string]buildRun{head: c.run}}
		gh.put("channel-main.json", entry, now)
		if err := writeChannels(gh, fakeTrees{}, private.Public().(ed25519.PublicKey), now, io.Discard); err != nil {
			t.Fatal(err)
		}
		l, err := updates.Parse(gh.data["channels-a.json"])
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := l.Find("main"); b.Newest != c.newest || b.Unbuilt != c.unbuilt || !b.NewestBuilt.Equal(c.built) {
			t.Errorf("a build %+v: newest %q built %v, unbuilt %q, want %q, %v, %q", c.run, b.Newest, b.NewestBuilt, b.Unbuilt, c.newest, c.built, c.unbuilt)
		}
	}
}

// An open pull request with no build is in the list too, by its number and
// title, with the commit its first build is made of, or that this build
// failed, or neither when it only changes the docs and gets none. It was
// missing on the Updates page, and nothing said why. One of a branch that
// is another pull request's already has no build to come, so it is left
// out.
//
// On the real disk: the release tool reads the public key from its file in the repository.
func TestTheListHoldsOpenPullRequestsWithNoBuild(t *testing.T) {
	private := release(t)
	ended := now.Add(-time.Minute)
	commit := func(c string) string { return strings.Repeat(c, 40) }
	gh := &fakeGitHub{
		// GitHub lists the newest first, so the branch c is 64's.
		open: []pull{
			{number: 65, title: "Built, not yet signed", head: commit("5"), branch: "e"},
			{number: 64, title: "Its build failed", head: commit("3"), branch: "c"},
			{number: 63, title: "The same branch again", head: commit("3"), branch: "c"},
			{number: 62, title: "Only the docs", head: commit("2"), branch: "b"},
			{number: 61, title: "Being built\nand a second line", head: commit("1"), branch: "a"},
		},
		dirty: map[int]bool{61: true},
		runs: map[string]buildRun{
			commit("1"): {status: "in_progress"},
			commit("3"): {status: "completed", conclusion: "failure"},
			commit("5"): {status: "completed", conclusion: "success", ended: ended},
		},
		bases: map[string]string{},
	}
	trees := fakeTrees{}
	for _, p := range gh.open {
		gh.bases[p.head] = "ba5e"
		trees["ba5e.."+p.head] = []string{"engine/run.go"}
	}
	trees["ba5e.."+commit("2")] = []string{"README.md"}
	if err := writeChannels(gh, trees, private.Public().(ed25519.PublicKey), now, io.Discard); err != nil {
		t.Fatal(err)
	}
	l, err := updates.Parse(gh.data["channels-a.json"])
	if err != nil {
		t.Fatal(err)
	}
	want := []updates.Waiting{
		{Channel: "pr-65", Name: "#65 Built, not yet signed", Newest: commit("5")[:12], NewestBuilt: ended},
		{Channel: "pr-64", Name: "#64 Its build failed", Unbuilt: commit("3")[:12]},
		{Channel: "pr-62", Name: "#62 Only the docs"},
		{Channel: "pr-61", Name: "#61 Being built", Newest: commit("1")[:12], Conflict: true},
	}
	if !slices.Equal(l.Waiting, want) {
		t.Errorf("the list says\n%+v\nwant\n%+v", l.Waiting, want)
	}
}

// What an upload that failed left behind goes once it is an hour old. A
// younger one may be an upload that is going on.
//
// On the real disk: the release tool reads the public key from its file in the repository.
func TestAnUploadThatFailedIsClearedAway(t *testing.T) {
	private := release(t)
	gh := &fakeGitHub{left: []asset{
		{name: "piece-old.zst", created: now.Add(-2 * time.Hour)},
		{name: "piece-new.zst", created: now.Add(-time.Minute)},
	}}
	if err := writeChannels(gh, fakeTrees{}, private.Public().(ed25519.PublicKey), now, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(gh.did, "remove piece-old.zst") || slices.Contains(gh.did, "remove piece-new.zst") {
		t.Errorf("did %v, want only the one two hours old removed", gh.did)
	}
}

// When the open pull requests cannot be read, every entry stays: a
// failure to read them would otherwise take every pull request away.
//
// On the real disk: the release tool reads the zips and the entries it signs as files.
func TestTheListKeepsEveryEntryWhenThePullRequestsCannotBeRead(t *testing.T) {
	private := release(t)
	data, err := os.ReadFile(signed(t, "pr-7", "#7 T"))
	if err != nil {
		t.Fatal(err)
	}
	gh := &pullsDown{fakeGitHub: &fakeGitHub{}}
	gh.put("channel-pr-7.json", data, now)
	if err := writeChannels(gh, fakeTrees{}, private.Public().(ed25519.PublicKey), now, io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, ok := gh.release["channel-pr-7.json"]; !ok {
		t.Error("pr-7's entry was taken away because the open pull requests could not be read")
	}
}

type pullsDown struct{ *fakeGitHub }

func (pullsDown) pulls() ([]pull, error) { return nil, errDown }

// A signed build goes up before its entry, so no app is offered a build
// it cannot download yet, #420, and a pull request's commit is marked the
// moment its entry is up, #839.
//
// On the real disk: the release tool reads the zip and the entry from files.
func TestAPublishedBuildIsMarkedOnceItsEntryIsUp(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	zip, entry := filepath.Join(dir, "app.zip"), filepath.Join(dir, "entry.json")
	for _, f := range []string{zip, entry} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gh := &fakeGitHub{}
	if err := publish(gh, zip, "app-pr-7-v.zip", "", entry, "pr-7", "c7", false, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := publish(gh, zip, "app-main-v.zip", "", entry, "main", "cm", false, io.Discard); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"upload app-pr-7-v.zip", "upload channel-pr-7.json", "mark c7 success: On the Updates page as pr-7 ",
		// main's commits carry no mark: main is followed, not tested.
		"upload app-main-v.zip", "upload channel-main.json",
	}
	if !slices.Equal(gh.did, want) {
		t.Errorf("did\n  %s\nwant\n  %s", strings.Join(gh.did, "\n  "), strings.Join(want, "\n  "))
	}
}

// A build that is not published says why on its commit, whatever failed.
func TestABuildNotPublishedSaysWhy(t *testing.T) {
	t.Parallel()
	gh := &fakeGitHub{}
	refusal := "the build could read input meant for other apps ...:\n  Frame Fairy.app/Contents/MacOS/framefairy-app: imports _CGWindowListCreateImage\n  other\n"
	for _, c := range []struct{ refusal, want string }{
		{refusal, "Not signed: Frame Fairy.app/Contents/MacOS/framefairy-app: imports _CGWindowListCreateImage"},
		{"FRAMEFAIRY_UPDATE_KEY is not set\n", "Not signed: FRAMEFAIRY_UPDATE_KEY is not set"},
		{"", "Not published: a step of its publishing failed, see the run"},
	} {
		gh.did = nil
		if err := notPublished(gh, "c", []byte(c.refusal), "https://run"); err != nil {
			t.Fatal(err)
		}
		if want := "mark c failure: " + c.want + " https://run"; len(gh.did) != 1 || gh.did[0] != want {
			t.Errorf("marked %q, want %q", gh.did, want)
		}
	}
}

// A publish that waits half an hour to enter its environment is
// cancelled, and one that waits less is left alone.
func TestAPublishStuckBeforeItsEnvironmentIsCancelled(t *testing.T) {
	t.Parallel()
	gh := &fakeGitHub{stuck: []waitingRun{
		{id: 1, created: now.Add(-31 * time.Minute)},
		{id: 2, created: now.Add(-29 * time.Minute)},
	}}
	if err := unstick(gh, now, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(gh.did, []string{"cancel 1"}) {
		t.Errorf("did %v, want only run 1 cancelled", gh.did)
	}
}
