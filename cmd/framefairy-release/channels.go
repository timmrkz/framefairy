package main

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"framefairy/updates"
)

// coming is what became of a channel's newest commit, when that is not
// the one its build was made of.
type coming struct {
	// commit is that commit, empty when the build is of the newest.
	commit string
	// gone says its build ended without one to update to, so none comes
	// until the next push or until it is run again.
	gone bool
	// built is when its build ended, while it waits to be signed and
	// published, zero while it is still being built.
	built time.Time
}

// zipKept is how long GitHub keeps what a build left, retention-days in
// builds.yml. A build that did not go up by then never does.
const zipKept = 3 * 24 * time.Hour

// comingOf is what became of the build of a commit: it failed, it was
// cancelled, its publishing refused it or broke too often, see
// mostBroken, or its zip is gone, and then the list must not say one is on its way, #840.
// Every doubt answers that one is. One whose build ended well waits to be
// signed, which the page once called being built, so a wait for a Mac read
// as a slow build. why says it for the log.
func comingOf(gh gitHub, commit string, now time.Time) (c coming, why string) {
	c.commit = commit
	r, err := gh.buildRun(commit)
	switch {
	case err != nil:
		return c, fmt.Sprintf("the builds of %s cannot be read: %v", commit, err)
	case r.status == "":
		return c, "the build of " + commit + " is not there yet"
	case r.status != "completed":
		return c, "the build of " + commit + " is " + strings.ReplaceAll(r.status, "_", " ")
	case r.conclusion != "success":
		c.gone = true
		return c, "the build of " + commit + " ended as " + strings.ReplaceAll(r.conclusion, "_", " ")
	}
	m, err := gh.ready(commit)
	if err != nil {
		return c, fmt.Sprintf("the statuses of %s cannot be read: %v", commit, err)
	}
	if m.state == "failure" && (m.refused || m.broke >= mostBroken) {
		c.gone = true
		return c, commit + " was not published, see its " + readyContext
	}
	if now.Sub(r.ended) > zipKept {
		c.gone = true
		return c, "the build of " + commit + " was never published, and GitHub has removed its zip"
	}
	c.built = r.ended.UTC()
	return c, "the build of " + commit + " ended well at " + c.built.Format(time.RFC3339) + " and is being signed and published"
}

// said is what the list says of it, the commit in twelve characters, the
// way the app keeps one: the commit on its way and when its build ended,
// or the one that got no build.
func (c coming) said() (newest string, built time.Time, unbuilt string) {
	if c.gone {
		return "", time.Time{}, short(c.commit)
	}
	return short(c.commit), c.built, ""
}

func short(commit string) string { return commit[:min(len(commit), 12)] }

// makeList is the channel list from every channel's entry. Each entry is
// read with the same rules as the app reads the list, and checked against
// the public key, so the list never promises a build no app will take.
// newest holds what became of the newest commit of each channel whose
// build is of an older one, and conflict the pull requests that no longer
// merge into main: the workflow knows both when it writes the list, and
// the entry, written when the build was made, cannot. waiting are the open
// pull requests with no build yet, and gone those that are not open any
// more, for the list to say which were merged. It says what it left out,
// and why, in log.
func makeList(entries map[string][]byte, newest map[string]coming, conflict map[string]bool, waiting []updates.Waiting, gone []endedPull,
	public ed25519.PublicKey, now time.Time, log io.Writer) (updates.List, error) {
	names := make([]string, 0, len(entries))
	for n := range entries {
		names = append(names, n)
	}
	sort.Strings(names)
	var l updates.List
	for _, name := range names {
		var b updates.Build
		if err := json.Unmarshal(entries[name], &b); err != nil {
			fmt.Fprintf(log, "left out %s: %v\n", name, err)
			continue
		}
		if err := b.Check(); err != nil {
			fmt.Fprintf(log, "left out %s: %v\n", name, err)
			continue
		}
		if err := updates.Verify(public, b); err != nil {
			fmt.Fprintf(log, "left out %s: %v\n", name, err)
			continue
		}
		// An entry from before claims were made is kept, for the apps
		// that do not check them yet, and the apps that do leave it alone.
		// One whose claim is there and wrong is no build of ours.
		if b.Claim != "" {
			if err := updates.VerifyClaim(public, b); err != nil {
				fmt.Fprintf(log, "left out %s: %v\n", name, err)
				continue
			}
		}
		// The stored zip is what an app that knows parts installs, so its
		// signature and claim are held the same way.
		if st, ok := b.AsStored(); ok {
			if err := errors.Join(updates.Verify(public, st), updates.VerifyClaim(public, st)); err != nil {
				fmt.Fprintf(log, "left out %s: %v\n", name, err)
				continue
			}
		}
		b.Newest, b.NewestBuilt, b.Unbuilt = newest[b.Channel].said()
		b.Conflict = conflict[b.Channel]
		l.Channels = append(l.Channels, b)
	}
	// When it was written, so the app can tell the newer of the list's
	// two copies, see updates.ListCopies.
	l.Written = now.UTC().Truncate(time.Second)
	l.Merged, l.Closed = endedChannels(gone)
	l.Waiting = waiting
	data, err := json.Marshal(l)
	if err != nil {
		return l, err
	}
	// The same reading the app does, so what is written is what it keeps,
	// and a newest commit that is not one is not written.
	return updates.Parse(data)
}

// endedChannels are the channels of the pull requests that are not open
// any more, merged and closed without a merge, newest first, so the app
// can say whether the one it followed was merged or closed, and not call
// a merged one closed.
func endedChannels(gone []endedPull) (merged, closed []string) {
	gone = slices.Clone(gone)
	slices.SortStableFunc(gone, func(a, b endedPull) int { return b.number - a.number })
	seen := map[int]bool{}
	for _, p := range gone {
		channel := "pr-" + strconv.Itoa(p.number)
		if seen[p.number] || !updates.ValidChannel(channel) {
			continue
		}
		seen[p.number] = true
		if p.merged {
			merged = append(merged, channel)
		} else {
			closed = append(closed, channel)
		}
	}
	return merged, closed
}

// entryChannel is the channel of a file of the release that is a
// channel's entry, channel-<channel>.json, or empty for any other file.
func entryChannel(name string) string {
	channel, ok := strings.CutPrefix(name, "channel-")
	if !ok {
		return ""
	}
	channel, ok = strings.CutSuffix(channel, ".json")
	if !ok || !updates.ValidChannel(channel) {
		return ""
	}
	return channel
}

// writeChannels writes the channel list again from every channel's entry
// in the release dev, and uploads it. publish.yml runs it the moment a
// build starts, so the list says a newer commit is on its way for the
// whole of its build, and whenever a build ends, however it ended. It
// also takes away the entry of a pull request that is not open any more,
// and every zip no entry points at that is over an hour old.
func writeChannels(gh gitHub, t trees, public ed25519.PublicKey, now time.Time, log io.Writer) error {
	all, err := gh.assets()
	if err != nil {
		return err
	}
	entries := map[string][]byte{}
	for _, a := range all {
		if entryChannel(a.name) != "" {
			data, err := gh.download(a)
			if err != nil {
				return err
			}
			entries[a.name] = data
		}
	}
	builtFrom := func(name string) string {
		var b updates.Build
		_ = json.Unmarshal(entries[name], &b)
		return b.Commit
	}
	newest := map[string]coming{}
	conflict := map[string]bool{}
	var waiting []updates.Waiting
	// tell keeps what became of a channel's newest commit.
	tell := func(channel, commit string) {
		c, why := comingOf(gh, commit, now)
		fmt.Fprintf(log, "%s is built from an older commit: %s\n", channel, why)
		newest[channel] = c
	}
	// Only when the open pull requests could be read, or a failure to read
	// them would take every entry away.
	if open, err := gh.pulls(); err != nil {
		fmt.Fprintf(log, "the open pull requests cannot be read, so every entry stays: %v\n", err)
	} else {
		heads := map[string]pull{}
		for _, p := range open {
			heads[fmt.Sprintf("pr-%d", p.number)] = p
		}
		for _, c := range channelsOf(open, log) {
			if _, up := entries["channel-"+c.name+".json"]; !up && c.name != "main" {
				waiting = append(waiting, waitingFor(gh, t, heads[c.name], now, log))
			}
		}
		for _, a := range all {
			channel := entryChannel(a.name)
			if !strings.HasPrefix(channel, "pr-") {
				continue
			}
			p, open := heads[channel]
			// The entry of a pull request that is not open any more goes.
			// GitHub runs nothing for one closed while it conflicts with
			// main, so it kept its entry for good, and the app went on
			// offering it, #24.
			if !open {
				fmt.Fprintf(log, "taking away the entry of %s, which is not open\n", channel)
				if err := gh.remove(a); err != nil {
					return err
				}
				delete(entries, a.name)
				continue
			}
			// One that no longer merges into main is still listed, because
			// its build is of the branch as it is, and the app says it
			// conflicts.
			if c, err := gh.conflicts(p.number); err == nil && c {
				fmt.Fprintf(log, "%s no longer merges into main\n", channel)
				conflict[channel] = true
			}
			// A newer commit than the one built that is built too, by the
			// same rule the build goes by.
			if answer, _ := needsBuild(t, builtFrom(a.name), p.head); answer == needed {
				tell(channel, p.head)
			}
		}
	}
	// main's newest commit, when it is not the one built. Every push to
	// main is built, docs too. Without this the page said main was up to
	// date for three days while every publish of main waited behind one
	// that never started.
	if _, ok := entries["channel-main.json"]; ok {
		if head, err := gh.mainCommit(); err == nil {
			if from := builtFrom("channel-main.json"); from == "" || !strings.HasPrefix(head, from) {
				tell("main", head)
			}
		}
	}
	// When they cannot be read the list says neither, and the app says
	// only that the pull request is not open any more.
	gone, err := gh.endedPulls()
	if err != nil {
		fmt.Fprintf(log, "the pull requests that ended cannot be read: %v\n", err)
	}
	l, err := makeList(entries, newest, conflict, waiting, gone, public, now, log)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	fmt.Fprintf(log, "%s", data)
	if err := uploadList(gh, data, log); err != nil {
		return err
	}
	return removeUnreachable(gh, l, now, log)
}

// waitingFor is what the list says of an open pull request with no build:
// what became of its newest commit, or nothing when it changes nothing the
// app is built from and gets no build. It was not in the list at all, so a
// pull request just opened was missing on the Updates page, and nothing
// said why.
func waitingFor(gh gitHub, t trees, p pull, now time.Time, log io.Writer) updates.Waiting {
	w := updates.Waiting{Channel: fmt.Sprintf("pr-%d", p.number), Name: p.shown()}
	if c, err := gh.conflicts(p.number); err == nil {
		w.Conflict = c
	}
	// By the rule the build goes by, see buildPlan.
	if base, err := gh.mergeBase(p.head); err == nil {
		if answer, why := needsBuild(t, base, p.head); answer != needed && answer != alreadyBuilt {
			fmt.Fprintf(log, "%s has no build and gets none: %s\n", w.Channel, why)
			return w
		}
	}
	c, why := comingOf(gh, p.head, now)
	fmt.Fprintf(log, "%s has no build yet: %s\n", w.Channel, why)
	w.Newest, w.NewestBuilt, w.Unbuilt = c.said()
	return w
}

// uploadList puts the list where the apps read it. GitHub cannot replace
// a release file in one step: the old one is gone for a moment before the
// new one has its name, and every app that checked then was answered 404.
// So the apps read two copies, channels-a.json and channels-b.json, and
// keep the one written last, see ListCopies in updates/updates.go. Only
// the older copy is replaced, so the newer one stays where it is the whole
// time. The workflow writes the list once at a time, and every writing
// takes half a minute, so the copy left alone is never one GitHub is still
// catching up on.
func uploadList(gh gitHub, data []byte, log io.Writer) error {
	all, err := gh.assets()
	if err != nil {
		return err
	}
	_, older := listCopies(all)
	fmt.Fprintf(log, "replacing %s, the older copy of the list\n", older)
	return gh.upload(older, data)
}

// listCopies says which of the two copies of the channel list among the
// release's files was put up last, and which before it or not at all.
func listCopies(all []asset) (newer, older string) {
	copies := map[string]time.Time{}
	for _, a := range all {
		if a.name == "channels-a.json" || a.name == "channels-b.json" {
			copies[a.name] = a.updated
		}
	}
	if copies["channels-b.json"].Before(copies["channels-a.json"]) {
		return "channels-a.json", "channels-b.json"
	}
	return "channels-b.json", "channels-a.json"
}

// removeUnreachable takes away every zip no entry points at, the packed
// zip beside it, the parts of every build that is not a base, and every
// piece and patch no remaining parts name. The bases are the builds a new
// build is patched against, see basesOf: the listed builds and the newest
// few that left the list, whose parts and pieces pack reads to make the
// patches. Only the patches the listed builds name stay, since no app is
// offered any other. Not at once: a publish that runs beside this may
// have uploaded a zip, parts, pieces or patches whose entry this list has
// not seen yet, so only a file over an hour old goes. A piece or patch
// that goes all the same, because a publish found it there and did not
// upload it again, costs the app the piece of that one file, never the
// update, and the next publish that needs it uploads it again.
func removeUnreachable(gh gitHub, l updates.List, now time.Time, log io.Writer) error {
	all, err := gh.assets()
	if err != nil {
		return err
	}
	// What an upload that failed left under its name, empty.
	left, err := gh.leftovers()
	if err != nil {
		return err
	}
	for _, a := range left {
		if now.Sub(a.created) > time.Hour {
			fmt.Fprintf(log, "removing %s, whose upload failed\n", a.name)
			if err := gh.remove(a); err != nil {
				fmt.Fprintf(log, "removing %s failed: %v\n", a.name, err)
			}
		}
	}
	kept, listed := map[string]bool{}, map[string]bool{}
	for _, b := range l.Channels {
		kept[path.Base(b.URL)] = true
		kept[updates.PackedName(path.Base(b.URL))] = true
		listed[updates.PartsName(path.Base(b.URL))] = true
	}
	for _, name := range basesOf(l, all) {
		kept[name] = true
	}
	// The pieces every kept parts file names, and the patches every listed
	// one names. A parts file that cannot be read keeps every piece and
	// patch, since nothing then says which may go.
	named, known := map[string]bool{}, true
	for _, a := range all {
		if !kept[a.name] || !strings.HasSuffix(a.name, ".parts.json") {
			continue
		}
		data, err := gh.download(a)
		var p updates.Parts
		if err == nil {
			err = json.Unmarshal(data, &p)
		}
		if err != nil {
			fmt.Fprintf(log, "reading %s failed, so every piece and patch stays: %v\n", a.name, err)
			known = false
			break
		}
		for _, part := range p.Parts {
			if part.Bytes != nil {
				continue
			}
			named[updates.PieceName(part.SHA256)] = true
			if !listed[a.name] {
				continue
			}
			for _, patch := range part.Patches {
				named[updates.PatchName(patch.From, part.SHA256)] = true
			}
		}
	}
	for _, a := range all {
		build := strings.HasPrefix(a.name, "app-") &&
			(strings.HasSuffix(a.name, ".zip") || strings.HasSuffix(a.name, ".zip.zst") || strings.HasSuffix(a.name, ".parts.json"))
		piece := known && (strings.HasPrefix(a.name, "piece-") && strings.HasSuffix(a.name, ".zst") ||
			strings.HasPrefix(a.name, "patch-") && strings.HasSuffix(a.name, ".bsdiff"))
		if !(build && !kept[a.name]) && !(piece && !named[a.name]) {
			continue
		}
		if now.Sub(a.created) > time.Hour {
			fmt.Fprintf(log, "removing %s\n", a.name)
			if err := gh.remove(a); err != nil {
				fmt.Fprintf(log, "removing %s failed: %v\n", a.name, err)
			}
		}
	}
	return nil
}

// unstick cancels any publish that has waited to enter the environment
// for half an hour. updates has no reviewers and no wait timer, so a
// publish waits there for seconds, but on 7 October one of main waited
// for good. publish never stops half way, so it holds its channel's queue
// while it waits, and every publish of main after it waited behind it and
// was replaced by the next: main stayed on that day's build for three days
// while the page said it was up to date. A wait is not a running job, so
// timeout-minutes does not end it.
func unstick(gh gitHub, now time.Time, log io.Writer) error {
	runs, err := gh.waiting()
	if err != nil {
		return err
	}
	for _, r := range runs {
		if now.Sub(r.created) > 30*time.Minute {
			fmt.Fprintf(log, "::warning::Publish run %s has waited for the environment since %s, so it is cancelled.\n",
				strconv.FormatInt(r.id, 10), r.created.Format(time.RFC3339))
			if err := gh.cancel(r.id); err != nil {
				fmt.Fprintf(log, "cancelling %d failed: %v\n", r.id, err)
			}
		}
	}
	return nil
}
