package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeTrees answers which files two commits differ in from a map, from
// and to joined by "..". A pair it does not know cannot be read.
type fakeTrees map[string][]string

func (f fakeTrees) changed(from, to string) ([]string, error) {
	files, ok := f[from+".."+to]
	if !ok {
		return nil, errNotFound
	}
	return files, nil
}

// source reads no Go, so a change that is not the docs is built.
func (f fakeTrees) source(string) (source, error) { return source{}, errNotFound }

// outputs reads a plan the way the workflow's next steps do.
func outputs(p plan) map[string]string {
	m := map[string]string{}
	for _, kv := range p.outputs {
		m[kv[0]] = kv[1]
	}
	return m
}

const doc = "package engine\n\n// Version is ...\nconst Version = \"0.3.0\"\n"

// atCommit is the engine's doc.go at commit, as GitHub gives it.
func atCommit(commit string) map[string]string {
	return map[string]string{"engine/doc.go@" + commit: doc}
}

// What a push is a build of, and whether it needs one: builds.yml asks
// this before a Mac is started.
//
// On the real disk: the release tool reads the public key from its file in the repository.
func TestWhatAPushBuilds(t *testing.T) {
	release(t)
	commit := "0123456789abcdef0123456789abcdef01234567"
	// Opened a minute before now.
	gh := &fakeGitHub{open: []pull{{number: 7, title: "T", head: commit, branch: "b", created: now.Add(-time.Minute)}}, files: atCommit(commit)}
	gh.put("channel-pr-7.json", []byte(`{"commit":"builtcommit1"}`), now)
	before, after := now.Add(-2*time.Minute).Unix(), now.Add(-time.Minute).Unix()
	trees := fakeTrees{
		"builtcommit1.." + commit: {"engine/run.go"},
	}
	cases := []struct {
		name, event, branch string
		trees               fakeTrees
		want                map[string]string
		action              string
		pushed              int64
	}{
		{"a push to main", "push", "main", trees, map[string]string{
			"build": "true", "channel": "main", "number": "", "sha": commit,
			"version": "0.3.0-main.0123456", "commit": "0123456789ab"}, "", 0},
		{"a push to a pull request's branch that changes the app", "push", "b", trees, map[string]string{
			"build": "true", "channel": "pr-7", "number": "7", "sha": commit,
			"version": "0.3.0-pr7.0123456", "commit": "0123456789ab"}, "", 0},
		{"a push of the docs alone", "push", "b", fakeTrees{"builtcommit1.." + commit: {"README.md"}},
			map[string]string{"build": "false"}, "", 0},
		{"a push of the commit built", "push", "b", fakeTrees{"builtcommit1.." + commit: {}},
			map[string]string{"build": "false"}, "", 0},
		{"a push whose change cannot be read", "push", "b", fakeTrees{}, map[string]string{
			"build": "true", "channel": "pr-7", "number": "7", "sha": commit,
			"version": "0.3.0-pr7.0123456", "commit": "0123456789ab"}, "", 0},
		{"a push to a branch with no pull request", "push", "lonely", trees, map[string]string{"build": "false"}, "", 0},
		{"a pull request that closes", "pull_request", "b", trees, map[string]string{"build": "false"}, "closed", 0},
		// A session pushes its branch and opens the pull request after:
		// the opening builds it, and the push before builds nothing. A
		// push and an opening in the same second, as Dependabot does them,
		// build once, by the opening.
		{"a pull request opened", "pull_request", "b", trees, map[string]string{
			"build": "true", "channel": "pr-7", "number": "7", "sha": commit,
			"version": "0.3.0-pr7.0123456", "commit": "0123456789ab"}, "opened", 0},
		{"a pull request reopened", "pull_request", "b", trees, map[string]string{
			"build": "true", "channel": "pr-7", "number": "7", "sha": commit,
			"version": "0.3.0-pr7.0123456", "commit": "0123456789ab"}, "reopened", 0},
		{"a pull request opened, of the docs alone", "pull_request", "b", fakeTrees{"builtcommit1.." + commit: {"README.md"}},
			map[string]string{"build": "false"}, "opened", 0},
		{"a push before its pull request was opened", "push", "b", trees, map[string]string{"build": "false"}, "", before},
		{"a push in the second its pull request was opened", "push", "b", trees, map[string]string{"build": "false"}, "", after},
		{"a push after its pull request was opened", "push", "b", trees, map[string]string{
			"build": "true", "channel": "pr-7", "number": "7", "sha": commit,
			"version": "0.3.0-pr7.0123456", "commit": "0123456789ab"}, "", now.Unix()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := buildPlan(gh, c.trees, trigger{event: c.event, action: c.action, branch: c.branch, commit: commit, pushed: c.pushed})
			if err != nil {
				t.Fatal(err)
			}
			if got := outputs(p); !equalMaps(got, c.want) {
				t.Errorf("planned %v, want %v", got, c.want)
			}
			if c.want["build"] == "false" && p.notice == "" {
				t.Error("nothing is built, and the run does not say why")
			}
		})
	}
	// An opening that comes after a newer push leaves the build to that
	// push, so it does not stop it and have the older commit published.
	moved := &fakeGitHub{open: []pull{{number: 7, title: "T", head: "newer", branch: "b", created: now.Add(-time.Minute)}}, files: atCommit(commit)}
	if p, err := buildPlan(moved, trees, trigger{event: "pull_request", action: "opened", branch: "b", commit: commit}); err != nil || outputs(p)["build"] != "false" || p.notice == "" {
		t.Errorf("an opening behind a newer push planned %v, %q, %v, want no build and why", outputs(p), p.notice, err)
	}
	// A push its branch has moved past builds nothing, since its build
	// would stop the newer push's. One whose branch was rewritten, or
	// whose standing cannot be read, is built.
	older := "abababababababababababababababababababab"
	ahead := &fakeGitHub{
		main:     commit,
		open:     []pull{{number: 7, title: "T", head: commit, branch: "b", created: now.Add(-time.Hour)}},
		compares: map[string]string{older + "..." + commit: "ahead", "rewritten..." + commit: "diverged"},
		files:    map[string]string{"engine/doc.go@" + older: doc, "engine/doc.go@rewritten": doc, "engine/doc.go@unknown": doc},
	}
	for _, c := range []struct{ name, branch, commit, build string }{
		{"an older push to main", "main", older, "false"},
		{"an older push to a pull request", "b", older, "false"},
		{"a push to main of a commit main does not hold", "main", "rewritten", "true"},
		{"a push to a pull request it rewrote away", "b", "rewritten", "true"},
		{"a push to main GitHub cannot compare", "main", "unknown", "true"},
	} {
		p, err := buildPlan(ahead, trees, trigger{event: "push", branch: c.branch, commit: c.commit, pushed: now.Unix()})
		if err != nil || outputs(p)["build"] != c.build {
			t.Errorf("%s: build %q, %q, %v, want %q", c.name, outputs(p)["build"], p.notice, err, c.build)
		}
	}
	// Until the key is made, nothing is built.
	if err := os.WriteFile(filepath.Join(publicKeyFile), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if p, _ := buildPlan(gh, trees, trigger{event: "push", branch: "main", commit: commit}); outputs(p)["build"] != "false" {
		t.Error("a push was built with no update key in the repository")
	}
}

// A pull request with no build yet is judged against main where it
// branched, so one that only changes code the app does not ship takes no
// Mac, not even for its first build. Every doubt builds.
//
// On the real disk: the release tool reads the public key from its file in the repository.
func TestAPullRequestsFirstBuildIsJudgedAgainstMain(t *testing.T) {
	release(t)
	commit := "0123456789abcdef0123456789abcdef01234567"
	branched := map[string]string{commit: "fedcba9876543210fedcba9876543210fedcba98"}
	cases := []struct {
		name  string
		bases map[string]string
		trees memTrees
		build string
	}{
		{"the release tool alone", branched, memTrees{files: []string{"cmd/framefairy-release/main.go"}, src: shaped}, "false"},
		{"a test alone", branched, memTrees{files: []string{"engine/run_test.go"}, src: shaped}, "false"},
		{"the engine", branched, memTrees{files: []string{"engine/run.go"}, src: shaped}, "true"},
		{"nothing changed against main", branched, memTrees{src: shaped}, "true"},
		{"where it branched cannot be read", nil, memTrees{files: []string{"cmd/framefairy-release/main.go"}, src: shaped}, "true"},
		{"its Go cannot be read", branched, memTrees{files: []string{"cmd/framefairy-release/main.go"}, srcErr: errNotFound}, "true"},
	}
	for _, c := range cases {
		gh := &fakeGitHub{open: []pull{{number: 8, title: "T", head: commit, branch: "c"}}, bases: c.bases, files: atCommit(commit)}
		p, err := buildPlan(gh, c.trees, trigger{event: "push", branch: "c", commit: commit})
		if err != nil {
			t.Fatal(err)
		}
		if got := outputs(p)["build"]; got != c.build {
			t.Errorf("%s: build %q, %s, want %q", c.name, got, p.notice, c.build)
		}
	}
}

// A build older than the one its channel has is not published: a run of
// an old commit, run again, or a tag named main at an old commit of main,
// would otherwise take the newer build away.
//
// On the real disk: the release tool reads the public key from its file in the repository.
func TestAnOlderBuildIsNotPublished(t *testing.T) {
	release(t)
	old, newer := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "cccccccccccccccccccccccccccccccccccccccc"
	gh := &fakeGitHub{
		main:     newer,
		zips:     map[string]int{"1": 1},
		compares: map[string]string{old + "..." + newer: "ahead", old + "...cccccccccccc": "ahead", newer + "..." + newer: "identical"},
		files:    map[string]string{"engine/doc.go@" + old: doc, "engine/doc.go@" + newer: doc},
	}
	gh.put("channel-main.json", []byte(`{"commit":"cccccccccccc"}`), now)
	got, err := publishPlan(gh, "1", "main", old)
	if err != nil || outputs(got)["run"] != "false" || !strings.Contains(got.notice, "newer build") {
		t.Errorf("an older commit of main planned %v, %v, %q", outputs(got), err, got.notice)
	}
	// The commit built already is published again: a rerun of a build
	// that did not reach the page.
	if got, err := publishPlan(gh, "1", "main", newer); err != nil || outputs(got)["run"] != "true" {
		t.Errorf("main's newest commit planned %v, %v", outputs(got), err)
	}
}

// A push whose channel's build cannot be read is built, with a notice
// that says why: a doubt about the build there is never leaves a commit
// without one.
//
// On the real disk: the release tool reads the public key from its file in the repository.
func TestAPushIsBuiltWhenItsBuildCannotBeRead(t *testing.T) {
	release(t)
	commit := "0123456789abcdef0123456789abcdef01234567"
	gh := assetsDown{&fakeGitHub{open: []pull{{number: 7, title: "T", head: commit, branch: "b"}}, files: atCommit(commit)}}
	p, err := buildPlan(gh, fakeTrees{}, trigger{event: "push", branch: "b", commit: commit})
	if err != nil {
		t.Fatal(err)
	}
	if outputs(p)["build"] != "true" || !strings.Contains(p.notice, "could not be read") {
		t.Errorf("planned %v with the notice %q", outputs(p), p.notice)
	}
}

type assetsDown struct{ *fakeGitHub }

func (assetsDown) assets() ([]asset, error) { return nil, errDown }

// What a finished build is published as, from GitHub's record of the run.
//
// On the real disk: the release tool reads the public key from its file in the repository.
func TestWhatABuildIsPublishedAs(t *testing.T) {
	release(t)
	m, p := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	gh := &fakeGitHub{
		main:     m,
		zips:     map[string]int{"1": 1, "2": 0},
		open:     []pull{{number: 7, title: "Fix it\r\nand more", head: p, branch: "b"}},
		compares: map[string]string{m + "..." + m: "identical", p + "..." + p: "identical"},
		files:    map[string]string{"engine/doc.go@" + m: doc, "engine/doc.go@" + p: doc},
	}
	got, err := publishPlan(gh, "1", "main", m)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"run": "true", "channel": "main", "name": "main", "version": "0.3.0-main.aaaaaaa",
		"commit": "aaaaaaaaaaaa", "zip": "app-main-0.3.0-main.aaaaaaa.zip", "bases": "", "room": "0"}; !equalMaps(outputs(got), want) {
		t.Errorf("main's build planned as %v, want %v", outputs(got), want)
	}
	got, err = publishPlan(gh, "1", "b", p)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"run": "true", "channel": "pr-7", "name": "#7 Fix it", "version": "0.3.0-pr7.bbbbbbb",
		"commit": "bbbbbbbbbbbb", "zip": "app-pr-7-0.3.0-pr7.bbbbbbb.zip", "bases": "", "room": "0"}; !equalMaps(outputs(got), want) {
		t.Errorf("a pull request's build planned as %v, want %v", outputs(got), want)
	}
	// Nothing to publish.
	for _, c := range []struct{ name, run, branch string }{
		{"a run that left no build", "2", "main"},
		{"a branch whose pull request closed", "1", "gone"},
	} {
		got, err := publishPlan(gh, c.run, c.branch, m)
		if err != nil || outputs(got)["run"] != "false" || got.notice == "" {
			t.Errorf("%s planned %v, %v, %q", c.name, outputs(got), err, got.notice)
		}
	}
	// A tag named main at a commit main does not hold fails the run, so
	// it says so on the run and on the commit.
	if _, err := publishPlan(gh, "1", "main", p); err == nil || !strings.Contains(err.Error(), "not in main's history") {
		t.Errorf("a tag named main at another commit was planned, %v", err)
	}
}

// The plan reaches the workflow's next steps as one line a value, and a
// title with a line break in it cannot add an output of its own.
//
// On the real disk: GitHub reads the outputs from a file it names.
func TestAPlanIsWrittenOneLineAValue(t *testing.T) {
	t.Parallel()
	var p plan
	p.set("run", "true")
	p.set("name", "#7 Fix it\nrun=false")
	file := filepath.Join(t.TempDir(), "outputs")
	var said strings.Builder
	if err := p.write(&said, file); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if !slices.Equal(lines, []string{"run=true", "name=#7 Fix it run=false"}) {
		t.Errorf("wrote %q", lines)
	}
}

func equalMaps(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}
