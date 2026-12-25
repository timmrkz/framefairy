package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
)

// A channel to publish for: main, or an open pull request and its branch.
type channelOf struct {
	name, branch string
	// number is the pull request's, 0 for main.
	number int
	// opened is when the pull request was opened, zero for main.
	opened time.Time
}

// waitingBuild is a channel's newest finished build that is not up yet.
type waitingBuild struct {
	channel channelOf
	run     buildRun
	// again says its publish failed before, or never said how it ended,
	// and is tried again, so its commit still carries that mark.
	again bool
}

// publishWaiting looks at every channel, main and each open pull request,
// and names those whose newest finished build is not up yet, for
// publish.yml to publish each of them at the same time, in a job of its
// own. It does not matter which build's end ran it, or how many runs
// GitHub dropped before it, since each run looks at all of them. It
// reads and writes nothing else, so the job it runs in holds no key and no
// token that can write. A build that was refused, and says so on its
// commit, is left out: a refusal comes out the same every time, and
// trying it on every run would cost each run a minute and a red mark. It
// is tried again when publish.yml is started by hand with retry, or by
// the channel's next push. One whose publish broke is named again, see
// leftAlone. See
// docs/decisions/2026-12-25-publishing-that-tries-again.md.
//
// A channel whose publish job has no Mac yet is left out: that job asks
// what to publish once it has one, so it takes the newest build by itself.
// So is one whose job began after this build ended, which has seen it.
// GitHub runs five Macs at once for the whole account, so none is asked
// for to find that there is nothing left to do. Should such a job never
// finish, the next run looks again.
func publishWaiting(gh gitHub, retry bool, now time.Time, log io.Writer) (plan, error) {
	var p plan
	waiting, err := waitingBuilds(gh, retry, "", now, log)
	if err != nil {
		return p, err
	}
	var jobs []publishJob
	// A job under way was not asked to take what was refused, so with
	// retry nothing is left to it.
	if len(waiting) > 0 && !retry {
		if jobs, err = gh.publishing(); err != nil {
			// A Mac too many, never a build too few.
			fmt.Fprintf(log, "::warning::The publishes under way cannot be read: %v\n", err)
		}
	}
	names := []string{}
	for _, w := range waiting {
		if slices.ContainsFunc(jobs, func(j publishJob) bool {
			return j.channel == w.channel.name && (j.began.IsZero() || w.run.ended.Before(j.began))
		}) {
			fmt.Fprintf(log, "%s: a publish of it is under way and takes this build\n", w.channel.name)
			continue
		}
		names = append(names, w.channel.name)
	}
	list, _ := json.Marshal(names)
	p.set("channels", string(list))
	if len(names) == 0 {
		p.notice = "Every channel's newest finished build is up or on its way there, so there is nothing to publish."
	}
	return p, nil
}

// publishNext says which build of one channel to publish now: its newest
// finished build, when that is not up yet. publish.yml runs it in each
// channel's own job, once that job holds the channel's queue, so it reads
// again what publishWaiting read before: a job of an earlier run may have
// put the build up in the meantime, or a newer build of the channel may
// have finished, and the job then publishes that one. One build is
// published a job, so the steps that hold a key stay apart from the one
// that reads the build.
func publishNext(gh gitHub, channel string, retry bool, now time.Time, log io.Writer) (plan, error) {
	var p plan
	if !hasKey() {
		p.notice = "No update key yet, so nothing is published. See docs/UPDATES.md, The keys."
		p.set("run", "false")
		return p, nil
	}
	if channel == "" {
		return p, errors.New("say which channel with -channel")
	}
	waiting, err := waitingBuilds(gh, retry, channel, now, log)
	if err != nil {
		return p, err
	}
	for _, w := range waiting {
		next, err := publishPlan(gh, w.run.id, w.channel.branch, w.run.commit)
		if err != nil && !isRefusal(err) {
			// GitHub could not be read. Marked as broken, so the app does
			// not wait on it for good, and the job fails, so the run is
			// followed by another.
			why := "Not published: " + err.Error()
			if merr := gh.setReady(w.run.commit, "failure", why[:min(len(why), 140)], ""); merr != nil {
				fmt.Fprintf(log, "saying so on %s failed: %v\n", w.run.commit, merr)
			}
			return p, fmt.Errorf("%s of %s is not published: %w", w.run.commit, w.channel.name, err)
		}
		if err != nil {
			// Said on its commit, so it is left alone from now on.
			fmt.Fprintf(log, "%s: %s is not published: %v\n", w.channel.name, w.run.commit, err)
			if err := notPublished(gh, w.run.commit, []byte(err.Error()), ""); err != nil {
				fmt.Fprintf(log, "saying so on %s failed: %v\n", w.run.commit, err)
			}
			continue
		}
		if !next.runs() {
			fmt.Fprintf(log, "%s: %s\n", w.channel.name, next.notice)
			continue
		}
		if w.again {
			// The commit still says its publish failed, and every list
			// written while this one runs would say so. It
			// says Being published until the publish ends, well or not,
			// and again tells the steps after this one to say which.
			if err := gh.setReady(w.run.commit, "pending", "Being published again", ""); err != nil {
				fmt.Fprintf(log, "saying on %s that it is published again failed: %v\n", w.run.commit, err)
			}
			next.set("again", "true")
		}
		next.set("from", w.run.id)
		next.set("sha", w.run.commit)
		// When the run that built it was made, which a run made again
		// keeps, signed as the build's order, see updates.Order.
		next.set("made", w.run.created.UTC().Format(time.RFC3339))
		return next, nil
	}
	p.notice = channel + "'s newest finished build is up, or it has none, so there is nothing to publish."
	p.set("run", "false")
	return p, nil
}

func isRefusal(err error) bool {
	_, ok := errors.AsType[refusal](err)
	return ok
}

// publishAgain starts a run of publish.yml after one that broke, so what
// it did not publish is tried again now, and not only when the next build
// of any channel ends. publish.yml runs it only for a run a build's end
// started, never for the run this starts, so one failure is followed by
// one more run and GitHub being down never by a chain of them.
func publishAgain(gh gitHub, log io.Writer) error {
	if err := gh.startPublish(); err != nil {
		return fmt.Errorf("publish.yml could not be started again, so what is not up waits for the next end of a build: %w", err)
	}
	fmt.Fprintln(log, "::notice::A job of this run failed, so publish.yml is started once more.")
	return nil
}

// runs says whether a plan says to publish.
func (p plan) runs() bool {
	return slices.Contains(p.outputs, [2]string{"run", "true"})
}

// A build whose publish broke is tried again by every run, up to
// mostBroken times. After that a run tries it only when the last try is
// brokenRest old: in a burst of builds three tries are over in minutes,
// and an outage at GitHub or Apple may last longer, while a build that
// breaks every time costs no more than a minute and a red mark an hour.
const (
	mostBroken = 3
	brokenRest = time.Hour
)

// leftAlone says why a run started at now does not publish a build whose
// commit has the mark m, or nothing when it does.
func leftAlone(m mark, now time.Time) string {
	switch {
	case m.state != "failure":
	case m.refused:
		return "was refused, so it waits for the channel's next push, or for publish.yml started by hand with retry"
	case m.broke >= mostBroken && now.Sub(m.last) < brokenRest:
		return fmt.Sprintf("broke %d times, so the first run after %s tries it again", m.broke, m.last.Add(brokenRest).UTC().Format("15:04 UTC"))
	}
	return ""
}

// channelsOf are main and the open pull requests, main first and then by
// number. A branch's builds are of the pull request pullOf finds for it,
// the first GitHub lists. A second pull request of the same branch has no
// build of its own, and taking it as one would publish the first's build
// again on every run.
func channelsOf(open []pull, log io.Writer) []channelOf {
	channels := []channelOf{{name: "main", branch: "main"}}
	seen := map[string]bool{"main": true}
	for _, p := range open {
		if seen[p.branch] {
			fmt.Fprintf(log, "pr-%d: its branch %s is another channel's, whose builds it is\n", p.number, p.branch)
			continue
		}
		seen[p.branch] = true
		channels = append(channels, channelOf{name: fmt.Sprintf("pr-%d", p.number), branch: p.branch, number: p.number, opened: p.created})
	}
	slices.SortStableFunc(channels, func(a, b channelOf) int { return cmp.Compare(a.number, b.number) })
	return channels
}

// waitingBuilds are the channels' newest finished builds that are not up
// yet, main first, then the pull requests by number, with retry those
// refused before too. With only, it reads that channel alone.
func waitingBuilds(gh gitHub, retry bool, only string, now time.Time, log io.Writer) ([]waitingBuild, error) {
	open, err := gh.pulls()
	if err != nil {
		return nil, err
	}
	channels := channelsOf(open, log)
	if only != "" {
		channels = slices.DeleteFunc(channels, func(c channelOf) bool { return c.name != only })
	}
	built, err := builtCommits(gh, channels)
	if err != nil {
		return nil, err
	}
	var waiting []waitingBuild
	var unread error
	for _, c := range channels {
		r, ok, err := gh.finished(c.branch, built[c.name])
		if err != nil {
			// It holds up no other channel, and the next run looks again.
			err = fmt.Errorf("the builds of %s cannot be read: %w", c.branch, err)
			fmt.Fprintf(log, "::warning::%v\n", err)
			unread = errors.Join(unread, err)
			continue
		}
		if !ok {
			continue
		}
		// A pull request's own builds are made after it opened, see
		// buildPlan. One made before is of a pull request that was closed
		// and came from the same branch, and it says that one's number
		// inside, so the app would never be at the build it is offered.
		if !r.created.IsZero() && r.created.Before(c.opened) {
			fmt.Fprintf(log, "%s: the build of %s, run %s, was made before it was opened, for another pull request\n", c.name, r.commit, r.id)
			continue
		}
		from := built[c.name]
		if from != "" && strings.HasPrefix(r.commit, from) {
			continue
		}
		// A build that is up already of a newer commit stays: one of an
		// older commit, run again, never takes its place.
		if from != "" {
			if status, err := gh.compare(r.commit, from); err == nil && status == "ahead" {
				fmt.Fprintf(log, "%s: %s is up already, which is newer than %s\n", c.name, from, r.commit)
				continue
			}
		}
		m, err := gh.ready(r.commit)
		if err != nil {
			fmt.Fprintf(log, "%s: what became of the publish of %s cannot be read: %v\n", c.name, r.commit, err)
		}
		if why := leftAlone(m, now); why != "" && !retry {
			fmt.Fprintf(log, "%s: the publish of %s %s. See its Ready to update to\n", c.name, r.commit, why)
			continue
		}
		fmt.Fprintf(log, "%s: the build of %s, run %s, is not up yet\n", c.name, r.commit, r.id)
		waiting = append(waiting, waitingBuild{channel: c, run: r, again: m.state == "failure" || m.state == "pending"})
	}
	if len(waiting) == 0 {
		// So the run does not say all is up when nobody knows.
		return nil, unread
	}
	return waiting, nil
}

// builtCommits are the commits each of the channels' builds was made
// from, as their entries in the release say. It reads no other entry: one
// of a pull request that closed may be taken away while this runs.
func builtCommits(gh gitHub, channels []channelOf) (map[string]string, error) {
	all, err := gh.assets()
	if err != nil {
		return nil, err
	}
	built := map[string]string{}
	for _, a := range all {
		channel := entryChannel(a.name)
		if !slices.ContainsFunc(channels, func(c channelOf) bool { return c.name == channel }) {
			continue
		}
		commit, err := entryCommit(gh, a)
		if err != nil {
			return nil, err
		}
		built[channel] = commit
	}
	return built, nil
}
