package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// fakeCheckout stands in for git in a checkout of main: which commits
// conflict with it, and which git cannot try.
type fakeCheckout struct {
	base      string
	conflicts map[string][]string // commit to its files in conflict
	broken    map[string]bool     // commits git cannot try
}

func (f *fakeCheckout) main() (string, error)     { return f.base, nil }
func (f *fakeCheckout) fetch(commit string) error { return nil }
func (f *fakeCheckout) merge(commit string) ([]string, error) {
	if f.broken[commit] {
		return nil, errors.New("exit 128: fatal: bad object")
	}
	return f.conflicts[commit], nil
}

// told are the comments a pull request was given, in order.
func told(gh *fakeGitHub, number int) []string {
	var out []string
	for _, d := range gh.did {
		if body, ok := strings.CutPrefix(d, "comment #"+strconv.Itoa(number)+"\n"); ok {
			out = append(out, body)
		}
	}
	return out
}

const (
	mainA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	mainB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	pr1   = "1111111111111111111111111111111111111111"
	pr2   = "2222222222222222222222222222222222222222"
	pr3   = "3333333333333333333333333333333333333333"
)

// After a push to main, every pull request into main that no longer
// merges is told, with the files that conflict, and the one that merges
// and the one into another branch are not.
func TestAPushToMainTellsEachPullRequestThatConflicts(t *testing.T) {
	t.Parallel()
	gh := &fakeGitHub{open: []pull{
		{number: 44, branch: "drafts", head: pr1, base: "main"},
		{number: 46, branch: "flat", head: pr2, base: "main"},
		{number: 50, branch: "stacked", head: pr3, base: "drafts"},
	}}
	g := &fakeCheckout{base: mainA, conflicts: map[string][]string{pr1: {"Makefile", "engine/run.go"}, pr3: {"Makefile"}}}
	var log strings.Builder
	if err := tellConflicts(gh, g, "", "", &log); err != nil {
		t.Fatal(err)
	}
	if len(told(gh, 46)) != 0 || len(told(gh, 50)) != 0 {
		t.Errorf("told a pull request that merges, or one into another branch: %v", gh.did)
	}
	got := told(gh, 44)
	if len(got) != 1 {
		t.Fatalf("#44 was told %d times, want once", len(got))
	}
	want := "This pull request at 1111111 no longer merges into main at aaaaaaa. These files conflict:\n\n" +
		"- `Makefile`\n- `engine/run.go`\n\n<!-- conflicts " + pr1 + " " + mainA + " -->"
	if got[0] != want {
		t.Errorf("#44 was told\n%s\nwant\n%s", got[0], want)
	}
	if !strings.Contains(log.String(), "#46 at 2222222 merges") {
		t.Errorf("the log does not say #46 merges:\n%s", log.String())
	}
}

// One comment lost on its way to the session is not the last it hears:
// the same two commits tell a pull request once, a new commit of main or
// of the pull request tells it again.
func TestAConflictIsToldAgainWhenMainMoves(t *testing.T) {
	t.Parallel()
	gh := &fakeGitHub{open: []pull{{number: 44, branch: "drafts", head: pr1, base: "main"}}}
	g := &fakeCheckout{base: mainA, conflicts: map[string][]string{pr1: {"Makefile"}, pr3: {"Makefile"}}}
	tell := func(branch, pushed string) {
		t.Helper()
		if err := tellConflicts(gh, g, branch, pushed, &strings.Builder{}); err != nil {
			t.Fatal(err)
		}
	}
	tell("", "")
	tell("", "")
	if n := len(told(gh, 44)); n != 1 {
		t.Fatalf("the same two commits told #44 %d times, want once", n)
	}
	g.base = mainB
	tell("", "")
	got := told(gh, 44)
	if len(got) != 2 {
		t.Fatalf("a new commit of main told #44 %d times in all, want twice", len(got))
	}
	if !strings.Contains(got[1], "<!-- conflicts "+pr1+" "+mainB+" -->") {
		t.Errorf("the second comment does not mark the new main: %s", got[1])
	}
	tell("drafts", pr3)
	if n := len(told(gh, 44)); n != 3 {
		t.Fatalf("a new commit of #44 told it %d times in all, want three", n)
	}
}

// After a push to a branch only that branch's pull request is tried, at
// the commit pushed, which GitHub may not show as its head yet.
func TestAPushToABranchTriesItsPullRequestAtTheCommitPushed(t *testing.T) {
	t.Parallel()
	gh := &fakeGitHub{open: []pull{
		{number: 44, branch: "drafts", head: pr1, base: "main"},
		{number: 46, branch: "flat", head: pr2, base: "main"},
	}}
	g := &fakeCheckout{base: mainA, conflicts: map[string][]string{pr2: {"go.mod"}, pr3: {"Makefile"}}}
	if err := tellConflicts(gh, g, "drafts", pr3, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	if len(told(gh, 46)) != 0 {
		t.Errorf("a push to drafts told #46, whose branch was not pushed")
	}
	if got := told(gh, 44); len(got) != 1 || !strings.Contains(got[0], "at 3333333 ") {
		t.Errorf("#44 was not told at the commit pushed: %q", got)
	}
}

// A pull request git cannot try is a warning, and the rest are still
// tried.
func TestAPullRequestGitCannotTryLeavesTheOthers(t *testing.T) {
	t.Parallel()
	gh := &fakeGitHub{open: []pull{
		{number: 44, branch: "drafts", head: pr1, base: "main"},
		{number: 46, branch: "flat", head: pr2, base: "main"},
	}}
	g := &fakeCheckout{base: mainA, broken: map[string]bool{pr1: true}, conflicts: map[string][]string{pr2: {"Makefile"}}}
	var log strings.Builder
	if err := tellConflicts(gh, g, "", "", &log); err != nil {
		t.Fatal(err)
	}
	if len(told(gh, 44)) != 0 {
		t.Errorf("#44, which git could not try, was told it conflicts")
	}
	if !strings.Contains(log.String(), "::warning::#44: git merge-tree could not merge it") {
		t.Errorf("no warning for #44:\n%s", log.String())
	}
	if n := len(told(gh, 46)); n != 1 {
		t.Errorf("#46 was told %d times after #44 failed, want once", n)
	}
}

func TestMergeTreeFiles(t *testing.T) {
	t.Parallel()
	tree := "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
	for _, c := range []struct {
		name  string
		out   string
		code  int
		files []string
		fails bool
	}{
		{"merges", tree + "\n", 0, nil, false},
		{"conflicts", tree + "\nMakefile\nengine/run.go\n", 1, []string{"Makefile", "engine/run.go"}, false},
		{"sha-256", strings.Repeat("c", 64) + "\nMakefile\n", 1, []string{"Makefile"}, false},
		{"no tree", "fatal: refusing to merge unrelated histories\n", 1, nil, true},
		{"no file", tree + "\n", 1, nil, true},
		{"git failed", "fatal: bad object\n", 128, nil, true},
	} {
		files, err := mergeTreeFiles(c.out, c.code)
		if (err != nil) != c.fails || !slices.Equal(files, c.files) {
			t.Errorf("%s: got %q, %v, want %q, fails %v", c.name, files, err, c.files, c.fails)
		}
	}
}

// The real git merges a branch that merges and names the file of one that
// does not, the way the workflow runs it, in a checkout of main.
//
// On the real disk: git merge-tree is the program under test, and it
// reads a repository on the disk.
func TestGitMergeTreeNamesTheFilesInConflict(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	write("Makefile", "walks:\n\tnode walks.mjs\n")
	write("README.md", "Frame Fairy\n")
	git("add", ".")
	git("commit", "-q", "-m", "first")
	git("checkout", "-q", "-b", "clean")
	write("README.md", "Frame Fairy, on a Mac\n")
	git("commit", "-q", "-am", "readme")
	clean := git("rev-parse", "HEAD")
	git("checkout", "-q", "-b", "conflicting", "main")
	write("Makefile", "walks:\n\tnode walks.mjs clips.mjs\n")
	git("commit", "-q", "-am", "clips")
	conflicting := git("rev-parse", "HEAD")
	git("checkout", "-q", "main")
	write("Makefile", "walks:\n\tnode walks.mjs updates.mjs\n")
	git("commit", "-q", "-am", "updates")

	g := gitCheckout{dir: dir}
	if files, err := g.merge(clean); err != nil || len(files) != 0 {
		t.Errorf("a branch that merges: %q, %v", files, err)
	}
	if files, err := g.merge(conflicting); err != nil || !slices.Equal(files, []string{"Makefile"}) {
		t.Errorf("a branch that conflicts: %q, %v, want Makefile", files, err)
	}
	if _, err := g.merge(strings.Repeat("0", 40)); err == nil {
		t.Error("a commit that is not there merged")
	}
}
