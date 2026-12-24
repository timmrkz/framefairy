package main

import (
	"slices"
	"strings"
	"testing"
)

// A build that got no machine, or whose machine went silent, is run again
// by itself, once, while its commit is still the newest of its branch. One
// that failed of itself, or that a newer push stopped, is left as it is:
// run again, it would stop the newer push's build.
func TestABuildThatLostItsMachineIsRunAgainOnce(t *testing.T) {
	t.Parallel()
	const run = "https://github.com/o/r/actions/runs/5"
	unrun, lost := job{name: "build", unrun: true}, job{name: "build", lost: true, late: true}
	for _, c := range []struct {
		name, branch, commit string
		attempt              int
		jobs                 []job
		again                bool
	}{
		{"no machine took it", "main", "m2", 1, []job{unrun}, true},
		{"its machine went silent", "main", "m2", 1, []job{lost}, true},
		{"a pull request's newest commit", "b", "p2", 1, []job{lost}, true},
		{"its second try", "main", "m2", 2, []job{lost}, false},
		{"it failed of itself", "main", "m2", 1, []job{{name: "build"}}, false},
		{"another job of it failed of itself", "main", "m2", 1, []job{lost, {name: "tool"}}, false},
		{"it ran out of its time", "main", "m2", 1, []job{{name: "build", late: true}}, false},
		{"no job failed", "main", "m2", 1, nil, false},
		{"main moved on", "main", "m1", 1, []job{lost}, false},
		{"its pull request moved on", "b", "p1", 1, []job{lost}, false},
		{"its pull request closed", "c", "p2", 1, []job{lost}, false},
	} {
		gh := &fakeGitHub{main: "m2", open: []pull{{number: 7, head: "p2", branch: "b"}}, jobs: map[int64][]job{5: c.jobs}}
		var log strings.Builder
		if err := buildAgain(gh, c.branch, run, c.commit, c.attempt, &log); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := slices.Contains(gh.did, "rerun 5"); got != c.again || log.Len() == 0 {
			t.Errorf("%s: run again %v, want %v, and said %q", c.name, got, c.again, log.String())
		}
	}
	gh := &fakeGitHub{main: "m2", jobs: map[int64][]job{5: {lost}}, down: true}
	if err := buildAgain(gh, "main", run, "m2", 1, &strings.Builder{}); err == nil {
		t.Error("with GitHub down, nothing was said to have failed")
	}
	if err := buildAgain(gh, "main", "no address", "m2", 1, &strings.Builder{}); err == nil {
		t.Error("an address that names no run was taken")
	}
}
