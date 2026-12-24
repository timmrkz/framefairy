package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
)

// A build to update to that GitHub let down is run once more by itself.
// GitHub ends a job no runner took after about 15 minutes, and one whose
// machine went silent at its time limit, and calls both cancelled. The
// commit then had no build until somebody ran it again by hand.

// buildAgain runs a build once more when the only trouble of its run was a
// job no runner took or whose machine went silent, see unrun and lost in
// github.go. Only after its first try, and only while the commit is still
// the newest of main or of an open pull request: a build run again stops
// the one of a newer push, since the two share their place in builds.yml.
// A build that failed of itself, or that a newer push stopped, is left as
// it is. One a person stopped while it waited for a machine looks the same
// to GitHub as one no machine took, so it runs once more too.
func buildAgain(gh gitHub, branch, runURL, commit string, attempt int, log io.Writer) error {
	run, err := runNumber(runURL)
	if err != nil {
		return err
	}
	if attempt > 1 {
		fmt.Fprintf(log, "This was try %d of the build, so it is not run again.\n", attempt)
		return nil
	}
	jobs, err := gh.failedJobs(run)
	if err != nil {
		return err
	}
	if len(jobs) == 0 || slices.ContainsFunc(jobs, func(j job) bool { return !j.lost && !j.unrun }) {
		fmt.Fprintln(log, "Every job had its machine to the end, so nothing is run again.")
		return nil
	}
	newest, err := isNewest(gh, branch, commit)
	if err != nil {
		return err
	}
	if !newest {
		fmt.Fprintf(log, "%s is not the newest commit of main or of an open pull request any more, so nothing is run again.\n", short(commit))
		return nil
	}
	names := make([]string, 0, len(jobs))
	for _, j := range jobs {
		names = append(names, j.name)
	}
	if err := gh.rerunFailed(run); err != nil {
		return fmt.Errorf("GitHub did not run %s again: %w", strings.Join(names, ", "), err)
	}
	fmt.Fprintf(log, "::notice::GitHub gave %s no machine, or lost it, so the build runs once more.\n", strings.Join(names, ", "))
	return nil
}

// isNewest says whether commit is the newest of branch, which is main or
// the branch of an open pull request of this repository.
func isNewest(gh gitHub, branch, commit string) (bool, error) {
	if branch == "main" {
		newest, err := gh.mainCommit()
		return newest == commit, err
	}
	pulls, err := gh.pulls()
	return slices.ContainsFunc(pulls, func(p pull) bool { return p.branch == branch && p.head == commit }), err
}

func buildAgainCommand(args []string, gh gitHub, log io.Writer) error {
	fs := flag.NewFlagSet("build-again", flag.ContinueOnError)
	branch := fs.String("branch", "", "the branch the build was of")
	run := fs.String("run", "", "the address of the run that ended")
	commit := fs.String("commit", "", "the commit it built")
	attempt := fs.Int("attempt", 0, "which try of the run it was")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *branch == "" || *run == "" || *commit == "" || *attempt < 1 {
		return errors.New("build-again needs -branch, -run, -commit and -attempt")
	}
	return buildAgain(gh, *branch, *run, *commit, *attempt, log)
}
