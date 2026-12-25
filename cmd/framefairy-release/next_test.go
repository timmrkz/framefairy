package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Every run of publish.yml looks at every channel and names each whose
// newest finished build is not up yet, whichever build's end ran it, so a
// run GitHub dropped loses nothing the next run does not do. Each channel
// named is then published in a job of its own, at the same time as the
// others.
//
// On the real disk: the release tool reads the public key from its file in the repository.
func TestEveryRunPublishesEveryBuildStillWaiting(t *testing.T) {
	release(t)
	m, p7, p8 := strings.Repeat("a", 40), strings.Repeat("7", 40), strings.Repeat("8", 40)
	made := time.Date(2026, 12, 16, 13, 40, 0, 0, time.UTC)
	gh := &fakeGitHub{
		main: m,
		open: []pull{{number: 8, title: "Eight", head: p8, branch: "c"}, {number: 7, title: "Seven", head: p7, branch: "b"}},
		done: map[string]buildRun{
			"main": {id: "10", commit: m, created: made},
			"b":    {id: "17", commit: p7, created: made},
			"c":    {id: "18", commit: p8, created: made},
		},
		zips:     map[string]int{"10": 1, "17": 1, "18": 1},
		compares: map[string]string{m + "..." + m: "identical", p7 + "..." + p7: "identical", p8 + "..." + p8: "identical"},
		files:    map[string]string{"engine/doc.go@" + m: doc, "engine/doc.go@" + p7: doc, "engine/doc.go@" + p8: doc},
	}
	// main's build is up, so the pull requests are left, by number.
	gh.put("channel-main.json", []byte(`{"commit":"`+m[:12]+`"}`), now)
	got, err := publishWaiting(gh, false, now, io.Discard)
	if err != nil || outputs(got)["channels"] != `["pr-7","pr-8"]` {
		t.Errorf("named %v, %v, want pr-7 and pr-8", outputs(got), err)
	}
	// Each channel's builds are read knowing what is up, so the build
	// that is up is not asked what it left.
	if want := map[string]string{"main": m[:12], "b": "", "c": ""}; !equalMaps(gh.up, want) {
		t.Errorf("the builds were read knowing %v is up, want %v", gh.up, want)
	}
	// Each channel's job publishes its own build, and nothing else.
	got, err = publishNext(gh, "pr-7", false, now, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"run": "true", "channel": "pr-7", "name": "#7 Seven", "version": "0.3.0-pr7.7777777",
		"commit": p7[:12], "zip": "app-pr-7-0.3.0-pr7.7777777.zip", "bases": "", "room": "0",
		"from": "17", "sha": p7, "made": "2026-12-16T13:40:00Z"}; !equalMaps(outputs(got), want) {
		t.Errorf("planned %v, want %v", outputs(got), want)
	}
	if got, err := publishNext(gh, "pr-8", false, now, io.Discard); err != nil || outputs(got)["channel"] != "pr-8" {
		t.Errorf("planned %v, %v, want pr-8", outputs(got), err)
	}
	// main's job, from a run that named it before its build went up,
	// finds it up and publishes nothing.
	if got, err := publishNext(gh, "main", false, now, io.Discard); err != nil || outputs(got)["run"] != "false" || got.notice == "" {
		t.Errorf("with main's build up, planned %v, %v, %q", outputs(got), err, got.notice)
	}
	// Once every one is up, no channel is named.
	gh.put("channel-pr-7.json", []byte(`{"commit":"`+p7[:12]+`"}`), now)
	gh.put("channel-pr-8.json", []byte(`{"commit":"`+p8[:12]+`"}`), now)
	got, err = publishWaiting(gh, false, now, io.Discard)
	if err != nil || outputs(got)["channels"] != `[]` || got.notice == "" {
		t.Errorf("with every build up, named %v, %v, %q", outputs(got), err, got.notice)
	}
	if _, err := publishNext(gh, "", false, now, io.Discard); err == nil {
		t.Error("publish-next with no channel said nothing failed")
	}
}

// GitHub runs few Macs at once, so none is asked for when a job that will
// publish the same build is on its way to one, or began after the build was
// done. By hand with retry one is, since such a job leaves a refused build
// alone.
//
// On the real disk: the release tool reads the public key from its file in the repository.
func TestNoMacIsAskedForWhenOneIsOnItsWay(t *testing.T) {
	release(t)
	p7, ended := strings.Repeat("7", 40), now.Add(-time.Hour)
	for _, c := range []struct {
		name  string
		jobs  []publishJob
		retry bool
		named bool
	}{
		{"none under way", nil, false, true},
		{"one that waits for a Mac", []publishJob{{channel: "pr-7"}}, false, false},
		{"one that began after the build ended", []publishJob{{"pr-7", ended.Add(time.Second)}}, false, false},
		{"one that began before the build ended", []publishJob{{"pr-7", ended.Add(-time.Second)}}, false, true},
		{"one of another channel", []publishJob{{channel: "main"}}, false, true},
		{"one that waits, and a retry", []publishJob{{channel: "pr-7"}}, true, true},
	} {
		gh := &fakeGitHub{
			open:     []pull{{number: 7, title: "Seven", head: p7, branch: "b"}},
			done:     map[string]buildRun{"b": {id: "17", commit: p7, ended: ended}},
			underWay: c.jobs,
		}
		got, err := publishWaiting(gh, c.retry, now, io.Discard)
		if named := outputs(got)["channels"] == `["pr-7"]`; err != nil || named != c.named {
			t.Errorf("%s: named %v, %v, want pr-7 named %v", c.name, outputs(got), err, c.named)
		}
	}
}

// A build that was refused, and says so on its commit, is left alone: a
// refusal comes out the same every time, and trying it on every run would
// cost each a minute and a red mark. Started by hand with retry, a run
// tries it again.
//
// On the real disk: the release tool reads the public key from its file in the repository.
func TestARefusedBuildIsTriedAgainOnlyWhenAsked(t *testing.T) {
	release(t)
	m, p7 := strings.Repeat("a", 40), strings.Repeat("7", 40)
	gh := &fakeGitHub{
		main:     m,
		open:     []pull{{number: 7, title: "Seven", head: p7, branch: "b"}},
		done:     map[string]buildRun{"main": {id: "10", commit: m}, "b": {id: "17", commit: p7}},
		zips:     map[string]int{"10": 1, "17": 1},
		readies:  map[string]string{m: "failure"},
		compares: map[string]string{m + "..." + m: "identical", p7 + "..." + p7: "identical"},
		files:    map[string]string{"engine/doc.go@" + m: doc, "engine/doc.go@" + p7: doc},
	}
	if got, err := publishWaiting(gh, false, now, io.Discard); err != nil || outputs(got)["channels"] != `["pr-7"]` {
		t.Errorf("without retry, named %v, %v, want main's refused build left alone", outputs(got), err)
	}
	if got, err := publishNext(gh, "main", false, now, io.Discard); err != nil || outputs(got)["run"] != "false" {
		t.Errorf("without retry, main's job planned %v, %v, want nothing", outputs(got), err)
	}
	if got, err := publishWaiting(gh, true, now, io.Discard); err != nil || outputs(got)["channels"] != `["main","pr-7"]` {
		t.Errorf("with retry, named %v, %v, want main tried again", outputs(got), err)
	}
	if got, err := publishNext(gh, "main", true, now, io.Discard); err != nil || outputs(got)["channel"] != "main" {
		t.Errorf("with retry, main's job planned %v, %v, want main", outputs(got), err)
	}
}

// One brief failure at GitHub was final: a publish that broke was marked
// like a refused build, and every run after it left the build alone until
// somebody pushed or started a retry by hand. A build whose publish broke
// is tried again by the next runs, without being asked. In a burst three
// tries are over in minutes, so after the third it rests for an hour, and
// is tried again after that however often it broke. A build that was
// really refused is not.
//
// On the real disk: the release tool reads the public key from its file in the repository.
func TestABuildWhosePublishBrokeIsTriedAgain(t *testing.T) {
	release(t)
	m := strings.Repeat("a", 40)
	gh := &fakeGitHub{
		main:     m,
		done:     map[string]buildRun{"main": {id: "10", commit: m}},
		zips:     map[string]int{"10": 1},
		compares: map[string]string{m + "..." + m: "identical"},
		files:    map[string]string{},
	}
	at := now
	waits := func(want bool, when string) {
		t.Helper()
		got, err := publishWaiting(gh, false, at, io.Discard)
		if (outputs(got)["channels"] == `["main"]`) != want || err != nil {
			t.Fatalf("%s, named %v, %v, want main tried again: %v", when, outputs(got), err, want)
		}
	}
	// GitHub cannot give the engine's version, which is no fault of the
	// build: the job fails, so its run is followed by another.
	if got, err := publishNext(gh, "main", false, now, io.Discard); err == nil || got.runs() {
		t.Fatalf("a publish that could not read GitHub planned %v, %v, want it failed", outputs(got), err)
	}
	if gh.readies[m] != "failure" {
		t.Errorf("the commit says %q, so the app waits for the build for good, want failure", gh.readies[m])
	}
	if got := gh.marks[m][0].Description; !strings.HasPrefix(got, "Not published: the engine's version at ") {
		t.Errorf("the commit says %q, want why it is not published", got)
	}
	waits(true, "after the publish broke once")
	// The next try gets further, and a step on the way fails.
	gh.files["engine/doc.go@"+m] = doc
	for _, broke := range []struct {
		times string
		again bool
	}{{"twice", true}, {"three times", false}} {
		got, err := publishNext(gh, "main", false, now, io.Discard)
		if err != nil || !got.runs() || outputs(got)["again"] != "true" {
			t.Fatalf("before it broke %s, planned %v, %v, want main, tried again", broke.times, outputs(got), err)
		}
		waits(true, "while it is published again")
		// A job that died half way never said how it ended. The next one
		// takes the mark over, or main's would stay Being published.
		if got, err := publishNext(gh, "main", false, now, io.Discard); err != nil || outputs(got)["again"] != "true" {
			t.Fatalf("after a job that died half way, planned %v, %v, want main, tried again", outputs(got), err)
		}
		if err := notPublished(gh, m, nil, "run"); err != nil {
			t.Fatal(err)
		}
		waits(broke.again, "after the publish broke "+broke.times)
	}
	at = now.Add(59 * time.Minute)
	waits(false, "59 minutes after it broke three times")
	at = now.Add(time.Hour)
	waits(true, "an hour after it broke three times")
	// Its next failure starts the hour again.
	gh.at = at
	if err := notPublished(gh, m, nil, "run"); err != nil {
		t.Fatal(err)
	}
	waits(false, "after it broke a fourth time")
	at = now.Add(2 * time.Hour)
	waits(true, "an hour after it broke a fourth time")
	at = now
	if got, err := publishNext(gh, "main", true, now, io.Discard); err != nil || !got.runs() {
		t.Errorf("by hand with retry, planned %v, %v, want main", outputs(got), err)
	}

	// A refusal stands from the first time on, whatever broke before.
	gh.marks = nil
	if err := notPublished(gh, m, nil, "run"); err != nil {
		t.Fatal(err)
	}
	if err := notPublished(gh, m, []byte("it reads the screen"), "run"); err != nil {
		t.Fatal(err)
	}
	waits(false, "once the build is refused")
}

// A build whose publish failed, tried again by hand, says on its commit
// that it is being published the moment its job takes it, so a list
// written meanwhile, by another pull request's build, says it is coming
// and not that it failed. Once it is up, the mark says so, on
// main's commit too. A build published the first time is marked nothing
// before it is up.
//
// On the real disk: the release tool reads the public key from its file in the repository.
func TestABuildTriedAgainIsComingWhileItIsPublished(t *testing.T) {
	release(t)
	m, p7 := strings.Repeat("a", 40), strings.Repeat("7", 40)
	gh := &fakeGitHub{
		main:     m,
		open:     []pull{{number: 7, title: "Seven", head: p7, branch: "b"}},
		done:     map[string]buildRun{"main": {id: "10", commit: m}, "b": {id: "17", commit: p7}},
		zips:     map[string]int{"10": 1, "17": 1},
		readies:  map[string]string{m: "failure"},
		compares: map[string]string{m + "..." + m: "identical", p7 + "..." + p7: "identical"},
		files:    map[string]string{"engine/doc.go@" + m: doc, "engine/doc.go@" + p7: doc},
	}
	if got, err := publishNext(gh, "main", true, now, io.Discard); err != nil || outputs(got)["channel"] != "main" || outputs(got)["again"] != "true" {
		t.Fatalf("with retry, main's job planned %v, %v, want main, tried again", outputs(got), err)
	}
	// Pending is what the app reads as a build coming, see comingOf.
	if gh.readies[m] != "pending" {
		t.Errorf("while the retry runs, main's commit says %q, want pending", gh.readies[m])
	}
	if got, err := publishNext(gh, "pr-7", false, now, io.Discard); err != nil || outputs(got)["channel"] != "pr-7" {
		t.Fatalf("pr-7's job planned %v, %v, want pr-7", outputs(got), err)
	}
	if got, _ := publishNext(gh, "pr-7", false, now, io.Discard); outputs(got)["again"] != "" {
		t.Errorf("a build published the first time is planned as tried again, %v", outputs(got))
	}
	if gh.readies[p7] != "" {
		t.Errorf("a build published the first time is marked %q before it is up", gh.readies[p7])
	}
	dir := t.TempDir()
	zip, entry := filepath.Join(dir, "app.zip"), filepath.Join(dir, "entry.json")
	for _, f := range []string{zip, entry} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := publish(gh, zip, "app-main-v.zip", "", entry, "main", m, true, io.Discard); err != nil {
		t.Fatal(err)
	}
	if gh.readies[m] != "success" {
		t.Errorf("once main's retried build is up, its commit says %q, want success", gh.readies[m])
	}
}

// Two open pull requests of one branch: the builds are the first's, and
// the second is no channel of its own, or the first's build would be
// published again on every run.
//
// On the real disk: the release tool reads the public key from its file in the repository.
func TestABranchIsTheChannelOfOnePullRequest(t *testing.T) {
	release(t)
	p := strings.Repeat("7", 40)
	gh := &fakeGitHub{
		open:     []pull{{number: 9, title: "Nine", head: p, branch: "b"}, {number: 5, title: "Five", head: p, branch: "b"}},
		done:     map[string]buildRun{"b": {id: "17", commit: p}},
		zips:     map[string]int{"17": 1},
		compares: map[string]string{p + "..." + p: "identical"},
		files:    map[string]string{"engine/doc.go@" + p: doc},
	}
	got, err := publishWaiting(gh, false, now, io.Discard)
	if err != nil || outputs(got)["channels"] != `["pr-9"]` {
		t.Errorf("named %v, %v, want pr-9 alone, the pull request pullOf finds", outputs(got), err)
	}
	if got, err := publishNext(gh, "pr-5", false, now, io.Discard); err != nil || outputs(got)["run"] != "false" {
		t.Errorf("pr-5's job planned %v, %v, want nothing", outputs(got), err)
	}
}

// A channel's finished build is not published when one of a newer commit
// is up already, or when its channel's history does not hold it. The one
// it does not hold is marked on its commit, so it is left alone from then
// on.
//
// On the real disk: the release tool reads the public key from its file in the repository.
func TestOnlyANewerBuildOfTheChannelIsPublished(t *testing.T) {
	release(t)
	old, m, tag, p7 := strings.Repeat("0", 40), strings.Repeat("a", 40), strings.Repeat("9", 40), strings.Repeat("7", 40)
	gh := &fakeGitHub{
		main: m,
		open: []pull{{number: 7, title: "Seven", head: p7, branch: "b"}},
		// main's newest finished build is of an older commit than the one
		// up, and pull request 7's of a commit main has as a tag.
		done:     map[string]buildRun{"main": {id: "10", commit: old}, "b": {id: "17", commit: tag}},
		zips:     map[string]int{"10": 1, "17": 1},
		compares: map[string]string{old + "..." + m[:12]: "ahead", tag + "..." + p7: "diverged"},
		files:    map[string]string{"engine/doc.go@" + tag: doc},
	}
	gh.put("channel-main.json", []byte(`{"commit":"`+m[:12]+`"}`), now)
	if got, err := publishWaiting(gh, false, now, io.Discard); err != nil || outputs(got)["channels"] != `["pr-7"]` {
		t.Errorf("named %v, %v, want main's older build left out", outputs(got), err)
	}
	if got, err := publishNext(gh, "main", false, now, io.Discard); err != nil || outputs(got)["run"] != "false" {
		t.Errorf("main's job planned %v, %v, want nothing published", outputs(got), err)
	}
	if got, err := publishNext(gh, "pr-7", false, now, io.Discard); err != nil || outputs(got)["run"] != "false" {
		t.Errorf("pr-7's job planned %v, %v, want nothing published", outputs(got), err)
	}
	if m, _ := gh.ready(tag); !m.refused {
		t.Errorf("the commit pull request 7 does not hold was not marked refused: %v", gh.did)
	}
}

// A run that cannot read the open pull requests, or a branch's builds,
// fails, rather than say there is nothing to publish.
//
// On the real disk: the release tool reads the public key from its file in the repository.
func TestPublishingFailsWhenGitHubCannotBeRead(t *testing.T) {
	release(t)
	if _, err := publishWaiting(&fakeGitHub{down: true}, false, now, io.Discard); err == nil {
		t.Error("with GitHub down, publish-waiting said nothing failed")
	}
	if _, err := publishNext(&fakeGitHub{down: true}, "main", false, now, io.Discard); err == nil {
		t.Error("with GitHub down, publish-next said nothing failed")
	}
}

// A pull request from the branch of one that was closed takes none of that
// one's builds, which say the other's number inside: the app would be
// offered a build it is never at, and Relaunch again and again. Its own is
// made once it is open.
//
// On the real disk: the release tool reads the public key from its file in the repository.
func TestAPullRequestTakesNoBuildOfTheOneBeforeOnItsBranch(t *testing.T) {
	release(t)
	c := strings.Repeat("7", 40)
	opened := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	gh := &fakeGitHub{
		main:     strings.Repeat("a", 40),
		open:     []pull{{number: 11, title: "Again", head: c, branch: "b", created: opened}},
		zips:     map[string]int{"17": 1},
		compares: map[string]string{c + "..." + c: "identical"},
		files:    map[string]string{"engine/doc.go@" + c: doc},
	}
	for made, want := range map[time.Time]string{opened.Add(-time.Second): `[]`, opened: `["pr-11"]`} {
		gh.done = map[string]buildRun{"b": {id: "17", commit: c, created: made}}
		if got, err := publishWaiting(gh, false, now, io.Discard); err != nil || outputs(got)["channels"] != want {
			t.Errorf("a build made %v before it opened: named %v, %v, want %s", opened.Sub(made), outputs(got), err, want)
		}
	}
}
