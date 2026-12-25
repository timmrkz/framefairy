package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"

	"framefairy/internal/appbuild"
	"framefairy/updates"
)

// A plan is what a workflow needs to know to go on: whether to build or
// publish, and what. It is written as the step's outputs, one name and
// one value a line, and said in a line of its own when there is nothing
// to do.
type plan struct {
	outputs [][2]string
	notice  string
}

func (p *plan) set(name, value string) {
	// One line a value: a title can hold anything.
	value = strings.NewReplacer("\r", " ", "\n", " ").Replace(value)
	p.outputs = append(p.outputs, [2]string{name, value})
}

// write appends the outputs to the file GitHub reads them from, and says
// the notice where the run shows it.
func (p plan) write(out io.Writer, outputs string) error {
	if p.notice != "" {
		fmt.Fprintf(out, "::notice::%s\n", strings.Join(strings.Fields(p.notice), " "))
	}
	if outputs == "" {
		return errors.New("GITHUB_OUTPUT is not set, so there is nowhere to say the plan")
	}
	f, err := os.OpenFile(outputs, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	for _, kv := range p.outputs {
		if _, err := fmt.Fprintf(f, "%s=%s\n", kv[0], kv[1]); err != nil {
			f.Close()
			return err
		}
		fmt.Fprintf(out, "%s: %s\n", kv[0], kv[1])
	}
	return f.Close()
}

// hasKey says whether the repository holds the public half of the update
// key. Until it does, nothing is built or published.
func hasKey() bool {
	text, err := os.ReadFile(publicKeyFile)
	return err == nil && strings.TrimSpace(string(text)) != ""
}

// engineVersion is the engine's version as engine/doc.go says it, read
// and not run, the same way the bundle reads it.
var engineVersion = appbuild.EngineVersion

// versionOf is a build's version, see updates.VersionOf.
func versionOf(engine, channel, commit string) string {
	return updates.VersionOf(engine, channel, commit)
}

// pullOf is the open pull request of a branch, if it has one.
func pullOf(gh gitHub, branch string) (pull, bool, error) {
	all, err := gh.pulls()
	if err != nil {
		return pull{}, false, err
	}
	for _, p := range all {
		if p.branch == branch {
			return p, true, nil
		}
	}
	return pull{}, false, nil
}

// shown is what the list calls the pull request: its number and the
// first line of its title.
func (p pull) shown() string {
	title, _, _ := strings.Cut(p.title, "\n")
	return fmt.Sprintf("#%d %s", p.number, strings.TrimSpace(title))
}

// builtCommit is the commit a channel's build was made from, as its entry
// in the release says, or empty when it has none.
func builtCommit(gh gitHub, channel string) (string, error) {
	all, err := gh.assets()
	if err != nil {
		return "", err
	}
	for _, a := range all {
		if a.name == "channel-"+channel+".json" {
			return entryCommit(gh, a)
		}
	}
	return "", nil
}

// entryCommit is the commit an entry of the release says its build was
// made from, empty when it cannot be read as one.
func entryCommit(gh gitHub, a asset) (string, error) {
	data, err := gh.download(a)
	if err != nil {
		return "", err
	}
	var b updates.Build
	if err := json.Unmarshal(data, &b); err != nil {
		return "", nil
	}
	return b.Commit, nil
}

// trigger is what started a run of builds.yml, as GitHub says it.
type trigger struct {
	event  string // push or pull_request
	action string // for a pull request: opened, reopened or closed
	branch string // the branch pushed, or the pull request's
	commit string // the commit pushed, or the pull request's newest
	// pushed is when a push happened, in seconds since 1970, as GitHub's
	// record of it says, 0 when it does not say.
	pushed int64
}

// buildPlan says what a run of builds.yml is a build of, and whether it
// needs one. A push to main is built. A pull request of a branch of this
// repository is built by its push or by its opening, never by both: a
// session pushes its branch and opens the pull request after, so that
// push found no pull request and the pull request had no build until its
// next push. Building on the opening as well once built one commit twice
// when Dependabot pushed and opened in the same second, and the second
// build stopped the first. So a push builds only for a pull request
// opened before it, and the opening builds the rest, the way Speaker
// Trail decides it. Either is not built when its build is of the same
// files, or it only changes what the app is not built from. Anything
// else, a closed pull request among them, builds nothing. The version is
// read from GitHub at the commit, not from the checkout, because the
// opening of a pull request checks out the merge with main, see
// builds.yml.
func buildPlan(gh gitHub, t trees, r trigger) (plan, error) {
	var p plan
	no := func(why string) (plan, error) {
		p.notice = why
		p.set("build", "false")
		return p, nil
	}
	opening := r.event == "pull_request" && (r.action == "opened" || r.action == "reopened")
	if r.event != "push" && !opening {
		return no("Only a push or the opening of a pull request builds. A pull request that closes builds nothing.")
	}
	if !hasKey() {
		return no("No update key yet, so nothing is built to update to. See docs/UPDATES.md, The keys.")
	}
	commit := r.commit
	channel, number := "main", ""
	if r.branch == "main" && !opening {
		if head, err := gh.mainCommit(); err == nil && movedPast(gh, commit, head) {
			return no("main has moved past this push, to " + head + ", whose own push builds it.")
		}
	}
	if r.branch != "main" || opening {
		pr, ok, err := pullOf(gh, r.branch)
		if err != nil {
			return p, err
		}
		if !ok {
			return no(r.branch + " has no open pull request, so it has no channel to build for.")
		}
		channel, number = fmt.Sprintf("pr-%d", pr.number), fmt.Sprint(pr.number)
		// A push whose branch moved on before its build started builds
		// nothing: its build would stop the newer push's, which is of the
		// same channel, and leave the older commit to be published.
		if !opening && movedPast(gh, commit, pr.head) {
			return no(fmt.Sprintf("Pull request %s has moved past this push, to %s, whose own push builds it.", number, pr.head))
		}
		// A doubt builds: a push whose time is not known is built.
		if !opening && r.pushed > 0 && !pr.created.IsZero() && pr.created.Unix() >= r.pushed {
			return no(fmt.Sprintf("Pull request %s was opened at or after this push, so its opening builds it.", number))
		}
		// A push after the opening builds its own newer commit, and an
		// opening that came late to it would stop that build and leave
		// the older commit to be published.
		if opening && pr.head != "" && pr.head != commit {
			return no(fmt.Sprintf("Pull request %s has a newer commit, %s, which its push builds.", number, pr.head))
		}
		// main is always built. A pull request's commit that is built
		// already, or only changes the docs, tests or code the app does
		// not ship against its build, is not, and the user gets no restart for
		// nothing.
		// A build that cannot be read is no build, so a doubt builds, the
		// way every doubt in needsBuild does.
		from, err := builtCommit(gh, channel)
		if err != nil {
			p.notice = "The build there is could not be read, so this commit is built: " + err.Error()
			from = ""
		} else if from == "" {
			// A pull request with no build yet is measured against main
			// where it branched, so one that changes nothing the app is
			// built from takes no Mac at all, not even once. A doubt
			// builds.
			if base, err := gh.mergeBase(commit); err == nil {
				if answer, why := needsBuild(t, base, commit); answer != needed && answer != alreadyBuilt {
					return no("The pull request has no build yet, and against main where it branched: " + why)
				}
			}
		}
		if answer, why := needsBuild(t, from, commit); answer != needed {
			return no(why)
		}
	}
	doc, err := gh.fileAt("engine/doc.go", commit)
	if err != nil {
		return p, fmt.Errorf("the engine's version at %s cannot be read: %w", commit, err)
	}
	engine, err := engineVersion(doc)
	if err != nil {
		return p, err
	}
	p.set("build", "true")
	p.set("channel", channel)
	p.set("number", number)
	p.set("sha", commit)
	p.set("version", versionOf(engine, channel, commit))
	p.set("commit", commit[:min(len(commit), 12)])
	return p, nil
}

// movedPast says whether head is a newer commit than commit, of which
// it holds the history. A doubt says no, so a doubt builds.
func movedPast(gh gitHub, commit, head string) bool {
	if head == "" || head == commit {
		return false
	}
	status, err := gh.compare(commit, head)
	return err == nil && status == "ahead"
}

// publishPlan says what a finished build is, for publish.yml, from
// GitHub's record of the run and nothing the build wrote: which channel,
// which version, which commit. A run that left no zip is a commit that
// needed no build, and there is nothing to publish. A branch whose pull
// request closed has no channel any more. The commit has to be one its
// channel's history holds, see held.
func publishPlan(gh gitHub, run, branch, commit string) (plan, error) {
	var p plan
	no := func(why string) (plan, error) {
		p.notice = why
		p.set("run", "false")
		return p, nil
	}
	zips, err := gh.builds(run)
	if err != nil {
		return p, err
	}
	if zips == 0 {
		return no("The run left no build, so there is nothing to publish.")
	}
	if !hasKey() {
		return no("No update key yet, so nothing is published. See docs/UPDATES.md, The keys.")
	}
	channel, name, head := "main", "main", ""
	if branch != "main" {
		pr, ok, err := pullOf(gh, branch)
		if err != nil {
			return p, err
		}
		if !ok {
			return no(branch + " has no open pull request any more, so its build has no channel.")
		}
		channel, head = fmt.Sprintf("pr-%d", pr.number), pr.head
		name = pr.shown()
	}
	if err := held(gh, channel, commit, head); err != nil {
		return p, err
	}
	// A run of an older commit, run again, or a tag named main at an old
	// commit of main, would put an older build in place of the newer one.
	if built, err := builtCommit(gh, channel); err == nil && built != "" && !strings.HasPrefix(commit, built) {
		if status, err := gh.compare(commit, built); err == nil && status == "ahead" {
			return no(fmt.Sprintf("%s has a newer build already, of %s, so this older one is not published.", channel, built))
		}
	}
	doc, err := gh.fileAt("engine/doc.go", commit)
	if err != nil {
		return p, fmt.Errorf("the engine's version at %s cannot be read: %w", commit, err)
	}
	engine, err := engineVersion(doc)
	if err != nil {
		return p, err
	}
	version := versionOf(engine, channel, commit)
	p.set("run", "true")
	p.set("channel", channel)
	p.set("name", name)
	p.set("version", version)
	p.set("commit", commit[:min(len(commit), 12)])
	p.set("zip", "app-"+channel+"-"+version+".zip")
	planBases(gh, &p, channel)
	return p, nil
}

// refusal is an error that says a build itself is not fit to publish.
// Trying it again finds the same, so its commit says so and it is left
// alone. Any other error is GitHub's, mostly, and says nothing of the
// build.
type refusal struct{ error }

// unreadable is an error met while the build's zip was read: a refusal
// when what the zip holds cannot be read, and not when the runner's disk
// failed under it.
func unreadable(err error) error {
	if _, disk := errors.AsType[*fs.PathError](err); disk || err == nil {
		return err
	}
	return refusal{err}
}

// held says whether a build of commit belongs to its channel: main's
// history holds it, or the history of the pull request's newest commit,
// head. GitHub reports a tag pushed with the name main, or with a pull
// request's branch, as a push to that branch, at any commit, so the
// record of the run alone is not enough.
func held(gh gitHub, channel, commit, head string) error {
	if channel == "main" {
		var err error
		if head, err = gh.mainCommit(); err != nil {
			return fmt.Errorf("main's commit cannot be read, so %s is not known to be main's: %w", commit, err)
		}
	}
	if head == "" {
		return fmt.Errorf("say the newest commit of %s, so %s can be compared with it", channel, commit)
	}
	status, err := gh.compare(commit, head)
	if err != nil {
		return fmt.Errorf("%s cannot be compared with %s's newest commit, so it is not known to be %s's: %w", commit, channel, channel, err)
	}
	if status == "identical" || status == "ahead" {
		return nil
	}
	if channel == "main" {
		return refusal{fmt.Errorf("%s is not in main's history, so it is not signed as main's build. A tag named main may have been pushed: look at the tags of the repository", commit)}
	}
	// A branch rewritten after the push, as Dependabot does when it
	// rebases, is the usual reason. Its newer push builds by itself.
	return refusal{fmt.Errorf("%s is not in the history of %s's newest commit, %s, so it is not published for it", commit, channel, head)}
}

// decodeBase64Lines reads base64 the way GitHub sends a file, broken
// into lines.
func decodeBase64Lines(s string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(strings.NewReplacer("\n", "", "\r", "").Replace(s))
}

// planCommand runs buildPlan, publishWaiting for publish-waiting, or
// publishNext for publish-next, from the flags a workflow step gives, and
// writes the plan where GitHub reads it.
func planCommand(name string, args []string, gh gitHub) error {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	event := fs.String("event", "", "the event that started the run, push or pull_request")
	action := fs.String("action", "", "for a pull request, opened, reopened or closed")
	pushed := fs.Int64("pushed", 0, "for a push, when it happened, in seconds since 1970")
	branch := fs.String("branch", "", "the branch pushed, or the pull request's")
	commit := fs.String("commit", "", "the commit built")
	retry := fs.Bool("retry", false, "for publish-waiting and publish-next, try again a build that was refused before too")
	channel := fs.String("channel", "", "for publish-next, the channel to publish for, main or pr-N")
	_ = fs.Parse(args)
	var p plan
	var err error
	switch {
	case name == "publish-waiting":
		p, err = publishWaiting(gh, *retry, time.Now(), os.Stdout)
	case name == "publish-next":
		p, err = publishNext(gh, *channel, *retry, time.Now(), os.Stdout)
	case *commit == "":
		return errors.New("say which commit with -commit")
	default:
		p, err = buildPlan(gh, gitTrees{gh}, trigger{event: *event, action: *action, branch: *branch, commit: *commit, pushed: *pushed})
	}
	if err != nil {
		return err
	}
	return p.write(os.Stdout, os.Getenv("GITHUB_OUTPUT"))
}
