package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"framefairy/updates/build"
)

// Where updates stand is Go's to say, and the window shows it as sent: the
// line on the Updates page, the dot on Updates in the sidebar, and the
// channel list's names and colour. Only how long ago a time was is the
// window's, since it goes on changing.

// UpdateStanding is the line under the build on the Updates page.
type UpdateStanding struct {
	// Mark is what the line starts with. A dot is work, running or
	// waiting to be picked up: look pulses, new stands still. Something
	// that needs a look is the triangle, warn or err. ok is the check, and
	// idle and off show nothing.
	Mark string `json:"mark"`
	// Head is what it is in a few words, and More what that means.
	Head string `json:"head"`
	More string `json:"more"`
	// Waiting is More while work runs, which Relaunch waits for, empty
	// when More says the same then. The window, which has the jobs, puts
	// the name of the work in place of "the work".
	Waiting string `json:"waiting,omitempty"`
	// Built is when the newest commit's build ended, while it waits to be
	// signed, said after More as how long ago. Zero otherwise.
	Built time.Time `json:"built,omitzero"`
	// Began is when the build being made on this Mac began, said after
	// More as how long it has run, and Took how long the one before took,
	// in milliseconds, which says how long is left, 0 when none was
	// measured. Zero otherwise.
	Began time.Time `json:"began,omitzero"`
	Took  int64     `json:"took,omitempty"`
	// Checked is when the last check ended, said at the end where it
	// counts. Zero otherwise.
	Checked time.Time `json:"checked,omitzero"`
	// Dot is the dot Updates in the sidebar wears, as the classes of
	// app.css's .dot, empty for none. All is well is no dot: the sidebar
	// only speaks when there is something to look at.
	Dot string `json:"dot"`
	// Conflict says the dot of work under way wears the colour of a
	// warning, since the pull request followed conflicts with main.
	Conflict bool `json:"conflict"`
}

// channelName is a channel as it is named: a branch or a pull request by
// its number, never by the pull request's title, which is not what is
// picked and made the list as wide as the window.
func channelName(id string) string {
	if n, ok := strings.CutPrefix(id, "pr-"); ok {
		return "PR #" + n
	}
	return "Branch " + id
}

// following is the channel followed: the one picked, or the one this
// build came from. Empty for a build made on the Mac until a channel is
// chosen.
func (s *UpdateState) following() string {
	for _, c := range []string{s.Picked, s.Follows, s.Gone, s.Channel} {
		if c != "" {
			return c
		}
	}
	return ""
}

// ended is what became of the pull request followed that has gone, in a
// word: merged in the colour of a warning, closed without a merge in the
// colour of an error. One the channel list says neither of is not open.
func (s *UpdateState) ended() (word string, tone ChannelTone) {
	switch s.Ended {
	case "merged":
		return "merged", toneWarn
	case "closed":
		return "closed", toneErr
	}
	return "not open", toneWarn
}

// ChannelTone is the colour of the channel list: none, a warning or an
// error.
type ChannelTone string

const (
	toneNone ChannelTone = ""
	toneWarn ChannelTone = "warn"
	toneErr  ChannelTone = "err"
)

// conflicted says the pull request followed no longer merges into main.
// Its builds still come, but CI does not run on them.
func (s *UpdateState) conflicted() bool {
	f := s.following()
	return slices.ContainsFunc(s.Channels, func(c UpdateChannel) bool { return c.ID == f && c.Conflict })
}

// hasNoBuild says the pull request followed has no build on GitHub yet.
// Its first is still to come, so the page never calls it up to date.
func (s *UpdateState) hasNoBuild() bool {
	f := s.following()
	return slices.ContainsFunc(s.Channels, func(c UpdateChannel) bool { return c.ID == f && c.NoBuild })
}

// runningLabel is the build running as Updates in the sidebar names it:
// the channel it came from, PR #230 or Branch main, and its version only
// when it came from none. The whole version took the row's room and says
// nothing a person picks by. It stays at the head of the Updates page, and
// in the row's title.
func (s *UpdateState) runningLabel() string {
	if s.Channel != "" {
		return channelName(s.Channel)
	}
	return s.Version
}

// see fills in what the window shows of the state: the channel list's
// names, the one followed and its colour, and the standing. State calls
// it on every state it hands out.
func (s *UpdateState) see() {
	for i, c := range s.Channels {
		s.Channels[i].Label = channelName(c.ID)
		switch {
		case c.NoBuild && c.noneComing:
			s.Channels[i].Label += ", no build"
		case c.NoBuild:
			s.Channels[i].Label += ", no build yet"
		case c.Conflict:
			s.Channels[i].Label += ", conflicts"
		}
	}
	s.RunningLabel = s.runningLabel()
	s.Following, s.FollowingLabel, s.Tone = s.following(), "", ""
	if s.Following != "" {
		s.FollowingLabel = channelName(s.Following)
		if s.Gone == s.Following {
			word, _ := s.ended()
			s.FollowingLabel += ", " + word
		}
	}
	switch {
	case s.Phase == "gone":
		_, s.Tone = s.ended()
	case s.conflicted():
		s.Tone = "warn"
	}
	s.Standing = s.standing()
	s.Standing.Conflict = s.conflicted()
	switch s.Standing.Mark {
	case "look":
		s.Standing.Dot = "busy"
	case "new":
		s.Standing.Dot = "ready"
	case "warn", "err":
		s.Standing.Dot = s.Standing.Mark
	}
	if s.Standing.Conflict && (s.Standing.Dot == "busy" || s.Standing.Dot == "ready") {
		s.Standing.Dot += " warn"
	}
}

// size is a download's size in megabytes or kilobytes, metric.
func size(bytes int64) string {
	if bytes >= 1_000_000 {
		return fmt.Sprintf("%.1f MB", float64(bytes)/1_000_000)
	}
	return fmt.Sprintf("%d KB", max(1, (bytes+500)/1000))
}

// stepWords is the step a build on this Mac is at, in what it does.
var stepWords = map[string]string{
	build.StepFetch: "Fetching it from GitHub.",
	build.StepMake:  "Running make.",
	build.StepFirst: "Running make. The first build here makes ffmpeg and llama-server too, which takes longest.",
	build.StepStage: "Putting it beside the app.",
}

// standing is where things stand, in the words of the line under the
// build.
func (s *UpdateState) standing() UpdateStanding {
	if s.Off != "" {
		return UpdateStanding{Mark: "off", Head: "This build does not update itself", More: s.Off}
	}
	name := ""
	if f := s.following(); f != "" {
		name = channelName(f)
	}
	short := func(c string) string { return c[:min(len(c), 7)] }
	// A commit pushed to the channel whose build has not come yet. The
	// build there is is still offered, but never as the newest commit.
	building := short(s.Building)
	// When its build ended, while a Mac on GitHub still has to sign and
	// publish it. Waiting for that Mac is not a slow build.
	var built time.Time
	if building != "" && s.Built.Year() >= 2000 {
		built = s.Built
	}
	// A commit pushed to the channel whose build ended without one,
	// failed or cancelled on GitHub. Nothing newer comes until it is
	// built again, so the build there is is never called up to date.
	unbuilt := short(s.Unbuilt)
	// A build made here runs a commit GitHub may still be building, or did
	// not build. That commit is the newest there is, and no newer one.
	mine := s.Here && s.following() == s.Channel
	mineBuilding := mine && sameCommit(s.Building, s.Commit)
	mineUnbuilt := mine && sameCommit(s.Unbuilt, s.Commit)
	still := ""
	switch {
	case mineBuilding, mineUnbuilt:
	case !built.IsZero():
		still = " " + building + " waits to be signed."
	case building != "":
		still = " " + building + " is being built."
	case unbuilt != "":
		still = " " + unbuilt + " did not build."
	}
	var checked time.Time
	if s.Checked.Year() >= 2000 {
		checked = s.Checked
	}
	here := s.Mode == modeBuild
	// The build of another channel than the one running may be older than
	// it, and GitHub's build of the very commit made on this Mac is the
	// same code, signed. Neither is called newer.
	coming := "A newer build"
	switch {
	case !here && s.Here && s.following() == s.Channel && sameCommit(s.NextCommit, s.Commit):
		coming = "GitHub's build of this commit"
	case name != "" && s.following() != s.Channel:
		coming = "The build of " + name
	}
	switch s.Phase {
	case "checking":
		out := UpdateStanding{Mark: "look", Head: "Looking for a newer build"}
		if here {
			out.Head = "Looking for a newer commit"
		}
		if name != "" {
			out.More = "Of " + name + "."
		}
		return out
	case "downloading":
		part := ""
		if s.Total > 0 {
			part = fmt.Sprintf("%d %% of %s.", s.Written*100/s.Total, size(s.Total))
		}
		return UpdateStanding{Mark: "look", Head: coming + " is downloading", More: strings.TrimSpace(s.Next + ". " + part + still)}
	case "building":
		doing := stepWords[s.Step]
		return UpdateStanding{Mark: "look", Head: "Building the newest commit here",
			More: strings.TrimSpace(short(s.NextCommit) + ". " + doing), Began: s.Began, Took: s.Took}
	case "ready":
		next := s.Next
		if here {
			// A newer commit that did not build while this one waits says
			// so where its build on GitHub would have been said.
			next += ", built on this Mac"
			if s.Problem != "" {
				still = " " + s.Problem
			}
		}
		return UpdateStanding{
			Mark:    "new",
			Head:    coming + " is ready",
			More:    next + ". Relaunch to finish updating, or it goes in when you quit." + still,
			Waiting: next + ". Relaunch once the work is done, or it goes in when you quit." + still,
		}
	case "failed":
		if here {
			return UpdateStanding{Mark: "err", Head: "Nothing was built", More: s.Problem, Checked: checked}
		}
		return UpdateStanding{Mark: "err", Head: "The check did not get through", More: s.Problem, Checked: checked}
	// The channel's newest build went in and did not start, so the build
	// before it was put back. It is not taken by itself again, and the
	// next build of the channel is.
	case "unstarted":
		return UpdateStanding{Mark: "err", Head: "The newest build did not start",
			More: s.Next + ". This build was put back. Check tries it again, and the next one goes in as usual.", Checked: checked}
	case "current":
		what := "build"
		if here {
			what = "commit"
		}
		if mineBuilding || mineUnbuilt {
			out := UpdateStanding{Mark: "ok", Head: "Up to date", More: "This is the newest commit of " + name + ".", Checked: checked}
			switch {
			case mineUnbuilt:
				out.More += " GitHub did not finish its own build of it."
			case !built.IsZero():
				out.More += " GitHub's own build of it waits to be signed."
			default:
				out.More += " GitHub is still making its own build of it."
			}
			if s.conflicted() {
				out.Mark = "warn"
				out.More += " It conflicts with main, so CI has not tested it."
			}
			return out
		}
		none := name + " has no build yet."
		switch {
		case s.hasNoBuild() && !built.IsZero():
			return UpdateStanding{Mark: "look", Head: "Its first build is being signed",
				More: building + " waits for a Mac on GitHub to sign and publish it. " + none, Built: built, Checked: checked}
		case s.hasNoBuild() && building != "":
			return UpdateStanding{Mark: "look", Head: "Its first build is being built", More: building + ". " + none, Checked: checked}
		case s.hasNoBuild() && unbuilt != "":
			return UpdateStanding{Mark: "warn", Head: "The newest commit did not build",
				More: unbuilt + ". GitHub did not finish its build, and " + none + " The next push is built again.", Checked: checked}
		case s.hasNoBuild():
			// The list names the commit of a build on its way, and one that
			// did not build, so here none is coming.
			return UpdateStanding{Mark: "idle", Head: "No build", More: name + " gets no build from GitHub. It changes nothing of the app so far.", Checked: checked}
		case !built.IsZero():
			return UpdateStanding{Mark: "look", Head: "A newer commit is being signed",
				More:  building + " waits for a Mac on GitHub to sign and publish it. This is the build before it, the newest of " + name + " so far.",
				Built: built, Checked: checked}
		case building != "":
			return UpdateStanding{Mark: "look", Head: "A newer commit is being built",
				More: building + ". This is the build before it, the newest of " + name + " so far.", Checked: checked}
		case unbuilt != "":
			return UpdateStanding{Mark: "warn", Head: "The newest commit did not build",
				More: unbuilt + ". GitHub did not finish its build, so this is the build before it, the newest of " + name + ". The next push is built again.", Checked: checked}
		case s.conflicted():
			return UpdateStanding{Mark: "warn", Head: "Up to date",
				More: "This is the newest " + what + " of " + name + ". It conflicts with main, so CI has not tested it.", Checked: checked}
		}
		return UpdateStanding{Mark: "ok", Head: "Up to date", More: "This is the newest " + what + " of " + name + ".", Checked: checked}
	// The pull request followed was merged or closed. Nothing downloads
	// by itself: which channel to follow next is the person's to say.
	case "gone":
		word, tone := s.ended()
		return UpdateStanding{Mark: string(tone), Head: channelName(s.Gone) + " is " + word, More: "Nothing downloads until you choose what to follow next."}
	}
	if name == "" {
		return UpdateStanding{Mark: "idle", Head: "Built on this Mac", More: "It stays as it is until you choose a channel to follow."}
	}
	return UpdateStanding{Mark: "idle", Head: "Not checked yet", More: "It looks when the app starts and every minute."}
}
