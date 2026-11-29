package main

// conflicts tells a pull request that no longer merges into main so, in a
// comment that names the files in conflict, once for each commit of it
// and each commit of main it fails to merge into. GitHub sends no event
// when a pull request starts to conflict, and runs no CI on one, so
// without the comment nothing wakes the session that owns it. A comment
// can get lost on its way to the session, #796, so the next push to main
// that still leaves the pull request in conflict tells it again.
//
// After a push to main every open pull request into main is tried, and
// after a push to another branch, the pull request of that branch, at the
// commit pushed. git merge-tree merges in memory, without a checkout of
// either side, and no code of the pull request runs. A pull request from
// a fork is left alone, since pulls lists none.
//
// It was a loop in shell in conflicts.yml, the last decision about
// building and updating that was not here. See When main moves in
// docs/WORKFLOW.md.

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
)

// checkout is what telling needs of git, in a checkout of main, so a test
// can stand in for it.
type checkout interface {
	// main is the commit of main checked out.
	main() (string, error)
	// fetch brings a commit of the pull request into the checkout.
	fetch(commit string) error
	// merge merges commit into main in memory and names the files in
	// conflict, none when it merges.
	merge(commit string) ([]string, error)
}

// conflictsCommand is framefairy-release conflicts.
func conflictsCommand(args []string, gh gitHub, log io.Writer) error {
	fs := flag.NewFlagSet("conflicts", flag.ContinueOnError)
	branch := fs.String("branch", "", "the branch pushed, empty after a push to main")
	pushed := fs.String("pushed", "", "the commit pushed to it, which the pull request may not show as its head yet")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if (*branch == "") != (*pushed == "") {
		return errors.New("conflicts needs -branch and -pushed together, or neither after a push to main")
	}
	return tellConflicts(gh, gitCheckout{}, *branch, *pushed, log)
}

// tellConflicts tries each pull request that the push concerns and
// comments on each one that no longer merges and was not told about this
// pair of commits yet. A pull request it cannot try is a warning in the
// log, and the others are still tried.
func tellConflicts(gh gitHub, g checkout, branch, pushed string, log io.Writer) error {
	pulls, err := gh.pulls()
	if err != nil {
		return err
	}
	base, err := g.main()
	if err != nil {
		return err
	}
	for _, p := range pulls {
		if p.base != "main" {
			continue
		}
		head := p.head
		if branch != "" {
			if p.branch != branch {
				continue
			}
			head = pushed
		}
		if err := g.fetch(head); err != nil {
			fmt.Fprintf(log, "::warning::#%d: could not fetch it: %v\n", p.number, err)
			continue
		}
		files, err := g.merge(head)
		if err != nil {
			fmt.Fprintf(log, "::warning::#%d: git merge-tree could not merge it: %v\n", p.number, err)
			continue
		}
		if len(files) == 0 {
			fmt.Fprintf(log, "#%d at %s merges\n", p.number, shortCommit(head))
			continue
		}
		said, err := gh.comments(p.number)
		if err != nil {
			fmt.Fprintf(log, "::warning::#%d: could not read its comments: %v\n", p.number, err)
			continue
		}
		if strings.Contains(said, conflictMark(head, base)) {
			fmt.Fprintf(log, "#%d at %s conflicts, told already\n", p.number, shortCommit(head))
			continue
		}
		fmt.Fprintf(log, "#%d at %s conflicts, telling it\n", p.number, shortCommit(head))
		if err := gh.comment(p.number, conflictComment(head, base, files)); err != nil {
			fmt.Fprintf(log, "::warning::#%d: could not comment: %v\n", p.number, err)
		}
	}
	return nil
}

// conflictMark is the hidden mark a comment carries. It holds both
// commits, so a new commit of either tells the pull request again, and a
// run stopped halfway never tells it twice about the same two.
func conflictMark(head, base string) string {
	return "<!-- conflicts " + head + " " + base + " -->"
}

// conflictComment says what is so and asks nothing: a session reads it as
// news and checks on GitHub itself.
func conflictComment(head, base string, files []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "This pull request at %s no longer merges into main at %s. These files conflict:\n\n", shortCommit(head), shortCommit(base))
	for _, f := range files {
		fmt.Fprintf(&b, "- `%s`\n", f)
	}
	b.WriteString("\n" + conflictMark(head, base))
	return b.String()
}

func shortCommit(commit string) string { return commit[:min(len(commit), 7)] }

// objectID is a commit or a tree, in SHA-1 or SHA-256.
var objectID = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// mergeTreeFiles reads what git merge-tree --write-tree --name-only
// --no-messages wrote and how it exited. 0 is a merge, 1 and a tree is a
// conflict and the files after the tree, and anything else is git unable
// to try.
func mergeTreeFiles(out string, code int) ([]string, error) {
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	switch {
	case code == 0:
		return nil, nil
	case code == 1 && objectID.MatchString(lines[0]):
		var files []string
		for _, l := range lines[1:] {
			if l != "" {
				files = append(files, l)
			}
		}
		if len(files) == 0 {
			return nil, errors.New("git merge-tree says it conflicts and names no file")
		}
		return files, nil
	default:
		return nil, fmt.Errorf("exit %d: %s", code, strings.TrimSpace(out))
	}
}

// gitCheckout is checkout with the real git, in the checkout of main.
type gitCheckout struct {
	// dir is the checkout, the working directory when empty.
	dir string
}

// run runs git in the checkout and gives what it wrote, and its exit code
// when it ran and failed.
func (g gitCheckout) run(args ...string) (string, int, error) {
	var out, errOut bytes.Buffer
	cmd := exec.Command("git", args...)
	cmd.Dir = g.dir
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out.String(), exit.ExitCode(), fmt.Errorf("git: %w: %s", err, strings.TrimSpace(errOut.String()))
	}
	return out.String(), 0, err
}

func (g gitCheckout) main() (string, error) {
	out, _, err := g.run("rev-parse", "HEAD")
	return strings.TrimSpace(out), err
}

func (g gitCheckout) fetch(commit string) error {
	_, _, err := g.run("fetch", "-q", "origin", commit)
	return err
}

func (g gitCheckout) merge(commit string) ([]string, error) {
	out, code, err := g.run("merge-tree", "--write-tree", "--name-only", "--no-messages", "HEAD", commit)
	if err != nil && code == 0 {
		return nil, err
	}
	return mergeTreeFiles(out, code)
}
