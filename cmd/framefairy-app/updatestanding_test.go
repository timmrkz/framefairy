package main

import (
	"testing"
	"time"

	"framefairy/updates/build"
)

// Ported from FrameFairy's updates.test.ts, where the window worked it
// out, with Frame Fairy's version numbers, its run as the work Relaunch
// waits for, and its sizes in metric units. The times a check was made or
// a build ended are given and said by the window, so they are checked as
// fields here.

func standingAt(change func(*UpdateState)) UpdateState {
	s := UpdateState{
		Version:  "0.1.0-pr400.102dc91",
		Commit:   "102dc91",
		Channel:  "pr-400",
		Channels: []UpdateChannel{{ID: "main"}, {ID: "pr-400"}},
		Phase:    "current",
	}
	if change != nil {
		change(&s)
	}
	s.see()
	return s
}

var inConflict = []UpdateChannel{{ID: "main"}, {ID: "pr-400", Conflict: true}}

var noBuildYet = []UpdateChannel{{ID: "main"}, {ID: "pr-400", NoBuild: true}}

// Tim followed a pull request that closed, and the Updates
// page wore the warning while the sidebar showed nothing. Every mark the
// page shows gives the sidebar a dot in the page's colour, and only all
// well gives none.
func TestEveryMarkGivesTheSidebarItsDot(t *testing.T) {
	gone := []UpdateChannel{{ID: "main"}}
	for _, c := range []struct {
		name      string
		change    func(*UpdateState)
		mark, dot string
	}{
		{"a pull request followed that closed", func(s *UpdateState) { s.Phase, s.Gone, s.Ended, s.Channels = "gone", "pr-400", "closed", gone }, "err", "err"},
		{"a pull request followed that was merged", func(s *UpdateState) { s.Phase, s.Gone, s.Ended, s.Channels = "gone", "pr-400", "merged", gone }, "warn", "warn"},
		{"a pull request followed that is not open", func(s *UpdateState) { s.Phase, s.Gone, s.Channels = "gone", "pr-400", gone }, "warn", "warn"},
		{"up to date on a pull request in conflict", func(s *UpdateState) { s.Channels = inConflict }, "warn", "warn"},
		{"a check that did not get through", func(s *UpdateState) { s.Phase, s.Problem = "failed", "No network." }, "err", "err"},
		{"a build that did not start", func(s *UpdateState) { s.Phase, s.Next = "unstarted", "0.1.0-pr400.abcdef0" }, "err", "err"},
		{"a newer build ready", func(s *UpdateState) { s.Phase, s.Next = "ready", "0.1.0-pr400.abcdef0" }, "new", "ready"},
		{"a newer build ready on a pull request in conflict", func(s *UpdateState) { s.Phase, s.Channels = "ready", inConflict }, "new", "ready warn"},
		{"looking for a newer build", func(s *UpdateState) { s.Phase = "checking" }, "look", "busy"},
		{"a newer build downloading", func(s *UpdateState) { s.Phase, s.Total, s.Written = "downloading", 100, 50 }, "look", "busy"},
		{"a newer commit being built", func(s *UpdateState) { s.Building = "abcdef0123" }, "look", "busy"},
		{"a newer commit being signed", func(s *UpdateState) {
			s.Building, s.Built = "abcdef0123", time.Date(2026, 12, 2, 15, 21, 0, 0, time.UTC)
		}, "look", "busy"},
		{"a newer commit that did not build", func(s *UpdateState) { s.Unbuilt = "abcdef0123" }, "warn", "warn"},
		{"downloading on a pull request in conflict", func(s *UpdateState) { s.Phase, s.Channels = "downloading", inConflict }, "look", "busy warn"},
		{"a build being made on this Mac", func(s *UpdateState) { s.Phase, s.Mode = "building", modeBuild }, "look", "busy"},
		{"a pull request whose first build is being built", func(s *UpdateState) { s.Building, s.Channels = "abcdef0123", noBuildYet }, "look", "busy"},
		{"a pull request with no build yet", func(s *UpdateState) { s.Channels = noBuildYet }, "idle", ""},
		{"up to date", nil, "ok", ""},
		{"built on this Mac", func(s *UpdateState) { s.Channel, s.Phase = "", "" }, "idle", ""},
		{"not checked yet", func(s *UpdateState) { s.Phase = "" }, "idle", ""},
		{"a build that does not update itself", func(s *UpdateState) { s.Off = "Made by make." }, "off", ""},
	} {
		st := standingAt(c.change).Standing
		if st.Mark != c.mark || st.Dot != c.dot {
			t.Errorf("%s: mark %q dot %q, want %q and %q", c.name, st.Mark, st.Dot, c.mark, c.dot)
		}
	}
}

// The words of the line under the build, one case for each way things
// stand, so a walk of the Updates page reads them once and does not hold
// every wording itself.
func TestTheLineUnderTheBuild(t *testing.T) {
	checked := time.Date(2026, 11, 13, 9, 29, 50, 0, time.UTC)
	built := time.Date(2026, 12, 2, 15, 21, 0, 0, time.UTC)
	for _, c := range []struct {
		name       string
		change     func(*UpdateState)
		head, more string
		waiting    string
		built      bool
		checked    bool
	}{
		{"looking", func(s *UpdateState) { s.Phase = "checking" }, "Looking for a newer build", "Of PR #400.", "", false, false},
		{"downloading half", func(s *UpdateState) {
			s.Phase, s.Next, s.Total, s.Written = "downloading", "0.1.0-pr400.abcdef0", 2_000_000, 1_000_000
		}, "A newer build is downloading", "0.1.0-pr400.abcdef0. 50 % of 2.0 MB.", "", false, false},
		{"ready", func(s *UpdateState) { s.Phase, s.Next = "ready", "0.1.0-pr400.abcdef0" }, "A newer build is ready",
			"0.1.0-pr400.abcdef0. Relaunch to finish updating, or it goes in when you quit.",
			"0.1.0-pr400.abcdef0. Relaunch once the work is done, or it goes in when you quit.", false, false},
		{"ready with a newer commit building", func(s *UpdateState) { s.Phase, s.Next, s.Building = "ready", "0.1.0-pr400.abcdef0", "0123456789" }, "A newer build is ready",
			"0.1.0-pr400.abcdef0. Relaunch to finish updating, or it goes in when you quit. 0123456 is being built.",
			"0.1.0-pr400.abcdef0. Relaunch once the work is done, or it goes in when you quit. 0123456 is being built.", false, false},
		{"failed", func(s *UpdateState) { s.Phase, s.Problem, s.Checked = "failed", "No network.", checked }, "The check did not get through", "No network.", "", false, true},
		{"did not start", func(s *UpdateState) { s.Phase, s.Next, s.Checked = "unstarted", "0.1.0-pr400.abcdef0", checked }, "The newest build did not start",
			"0.1.0-pr400.abcdef0. This build was put back. Check tries it again, and the next one goes in as usual.", "", false, true},
		{"a newer commit building", func(s *UpdateState) { s.Building, s.Checked = "0123456789", checked }, "A newer commit is being built",
			"0123456. This is the build before it, the newest of PR #400 so far.", "", false, true},
		{"a newer commit building, with Go's zero time for built", func(s *UpdateState) { s.Building, s.Built, s.Checked = "0123456789", time.Time{}, checked }, "A newer commit is being built",
			"0123456. This is the build before it, the newest of PR #400 so far.", "", false, true},
		// Twenty minutes of waiting for a Mac read as a build that slow.
		{"a newer commit built", func(s *UpdateState) { s.Building, s.Built, s.Checked = "0123456789", built, checked }, "A newer commit is being signed",
			"0123456 waits for a Mac on GitHub to sign and publish it. This is the build before it, the newest of PR #400 so far.", "", true, true},
		{"ready with a newer commit built", func(s *UpdateState) {
			s.Phase, s.Next, s.Building, s.Built = "ready", "0.1.0-pr400.abcdef0", "0123456789", built
		}, "A newer build is ready",
			"0.1.0-pr400.abcdef0. Relaunch to finish updating, or it goes in when you quit. 0123456 waits to be signed.",
			"0.1.0-pr400.abcdef0. Relaunch once the work is done, or it goes in when you quit. 0123456 waits to be signed.", false, false},
		{"a newer commit that did not build", func(s *UpdateState) {
			s.Follows, s.Channel, s.Unbuilt, s.Checked = "main", "main", "8cb63457a5f4", checked
		}, "The newest commit did not build",
			"8cb6345. GitHub did not finish its build, so this is the build before it, the newest of Branch main. The next push is built again.", "", false, true},
		{"ready with a newer commit that did not build", func(s *UpdateState) { s.Phase, s.Next, s.Unbuilt = "ready", "0.1.0-pr400.abcdef0", "0123456789" }, "A newer build is ready",
			"0.1.0-pr400.abcdef0. Relaunch to finish updating, or it goes in when you quit. 0123456 did not build.",
			"0.1.0-pr400.abcdef0. Relaunch once the work is done, or it goes in when you quit. 0123456 did not build.", false, false},
		{"up to date in conflict", func(s *UpdateState) { s.Channels = inConflict }, "Up to date", "This is the newest build of PR #400. It conflicts with main, so CI has not tested it.", "", false, false},
		{"up to date", func(s *UpdateState) { s.Follows, s.Channel, s.Checked = "main", "main", checked }, "Up to date", "This is the newest build of Branch main.", "", false, true},
		// The build of another channel may be older than the one running, so
		// it is not called newer.
		{"another channel's build ready", func(s *UpdateState) { s.Phase, s.Next, s.Picked = "ready", "0.1.0-main.abcdef0", "main" }, "The build of Branch main is ready",
			"0.1.0-main.abcdef0. Relaunch to finish updating, or it goes in when you quit.",
			"0.1.0-main.abcdef0. Relaunch once the work is done, or it goes in when you quit.", false, false},
		{"GitHub's build of the commit made here ready", func(s *UpdateState) {
			s.Phase, s.Here, s.Next, s.NextCommit = "ready", true, "0.1.0-pr400.102dc91", "102dc91ee3a7"
		}, "GitHub's build of this commit is ready",
			"0.1.0-pr400.102dc91. Relaunch to finish updating, or it goes in when you quit.",
			"0.1.0-pr400.102dc91. Relaunch once the work is done, or it goes in when you quit.", false, false},
		// The commit running is the newest there is, whatever GitHub made of
		// it so far. The page called it a newer one.
		{"the commit made here still building on GitHub", func(s *UpdateState) {
			s.Here, s.Commit, s.Building, s.Checked = true, "102dc91ee3a7", "102dc91ee3a7", checked
		}, "Up to date", "This is the newest commit of PR #400. GitHub is still making its own build of it.", "", false, true},
		{"the commit made here waiting to be signed on GitHub", func(s *UpdateState) {
			s.Here, s.Commit, s.Building, s.Built, s.Checked = true, "102dc91ee3a7", "102dc91ee3a7", built, checked
		}, "Up to date", "This is the newest commit of PR #400. GitHub's own build of it waits to be signed.", "", false, true},
		{"the commit made here did not build on GitHub", func(s *UpdateState) {
			s.Here, s.Commit, s.Unbuilt, s.Channels, s.Checked = true, "102dc91ee3a7", "102dc91ee3a7", noBuildYet, checked
		}, "Up to date", "This is the newest commit of PR #400. GitHub did not finish its own build of it.", "", false, true},
		{"a commit newer than the one made here building on GitHub", func(s *UpdateState) {
			s.Here, s.Commit, s.Building, s.Checked = true, "102dc91ee3a7", "0123456789", checked
		}, "A newer commit is being built", "0123456. This is the build before it, the newest of PR #400 so far.", "", false, true},
		{"looking, built here", func(s *UpdateState) { s.Phase, s.Mode = "checking", modeBuild }, "Looking for a newer commit", "Of PR #400.", "", false, false},
		{"building here", func(s *UpdateState) {
			s.Phase, s.Mode, s.NextCommit, s.Step = "building", modeBuild, "0123456789", build.StepFirst
		}, "Building the newest commit here", "0123456. Running make. The first build here makes ffmpeg and llama-server too, which takes longest.", "", false, false},
		{"building here again", func(s *UpdateState) {
			s.Phase, s.Mode, s.NextCommit, s.Step, s.Took = "building", modeBuild, "0123456789", build.StepMake, 90_000
		}, "Building the newest commit here", "0123456. Running make.", "", false, false},
		{"ready, built here", func(s *UpdateState) { s.Phase, s.Mode, s.Next = "ready", modeBuild, "0.1.0-pr400.abcdef0-here" }, "A newer build is ready",
			"0.1.0-pr400.abcdef0-here, built on this Mac. Relaunch to finish updating, or it goes in when you quit.",
			"0.1.0-pr400.abcdef0-here, built on this Mac. Relaunch once the work is done, or it goes in when you quit.", false, false},
		{"failed, built here", func(s *UpdateState) {
			s.Phase, s.Mode, s.Problem, s.Checked = "failed", modeBuild, "0123456 did not build. Try again builds it again.", checked
		}, "Nothing was built", "0123456 did not build. Try again builds it again.", "", false, true},
		{"up to date, built here", func(s *UpdateState) { s.Mode, s.Checked = modeBuild, checked }, "Up to date", "This is the newest commit of PR #400.", "", false, true},
		{"no build yet, being built", func(s *UpdateState) { s.Channels, s.Building, s.Checked = noBuildYet, "0123456789", checked }, "Its first build is being built",
			"0123456. PR #400 has no build yet.", "", false, true},
		{"no build yet, being signed", func(s *UpdateState) {
			s.Channels, s.Building, s.Built, s.Checked = noBuildYet, "0123456789", built, checked
		}, "Its first build is being signed", "0123456 waits for a Mac on GitHub to sign and publish it. PR #400 has no build yet.", "", true, true},
		{"no build yet, did not build", func(s *UpdateState) { s.Channels, s.Unbuilt, s.Checked = noBuildYet, "0123456789", checked }, "The newest commit did not build",
			"0123456. GitHub did not finish its build, and PR #400 has no build yet. The next push is built again.", "", false, true},
		{"no build yet", func(s *UpdateState) { s.Channels, s.Checked = noBuildYet, checked }, "No build",
			"PR #400 gets no build from GitHub. It changes nothing of the app so far.", "", false, true},
		{"closed", func(s *UpdateState) { s.Phase, s.Gone, s.Ended = "gone", "pr-400", "closed" }, "PR #400 is closed", "Nothing downloads until you choose what to follow next.", "", false, false},
		{"merged", func(s *UpdateState) { s.Phase, s.Gone, s.Ended = "gone", "pr-400", "merged" }, "PR #400 is merged", "Nothing downloads until you choose what to follow next.", "", false, false},
		{"not open", func(s *UpdateState) { s.Phase, s.Gone = "gone", "pr-400" }, "PR #400 is not open", "Nothing downloads until you choose what to follow next.", "", false, false},
		{"built on this Mac", func(s *UpdateState) { s.Channel, s.Phase = "", "" }, "Built on this Mac", "It stays as it is until you choose a channel to follow.", "", false, false},
		{"not checked yet", func(s *UpdateState) { s.Phase = "" }, "Not checked yet", "It looks when the app starts and every minute.", "", false, false},
		{"off", func(s *UpdateState) { s.Off = "Made by make." }, "This build does not update itself", "Made by make.", "", false, false},
	} {
		st := standingAt(c.change).Standing
		if st.Head != c.head || st.More != c.more || st.Waiting != c.waiting || st.Built.IsZero() == c.built || st.Checked.IsZero() == c.checked {
			t.Errorf("%s: %+v", c.name, st)
		}
	}
}

// The channel list names a channel by what it is, a pull request that no
// longer merges or has gone says so, and the list wears the colour of
// what became of the one followed.
func TestTheChannelListSaysWhatTheChannelsAre(t *testing.T) {
	s := standingAt(func(s *UpdateState) { s.Channels = inConflict })
	if s.Channels[0].Label != "Branch main" || s.Channels[1].Label != "PR #400, conflicts" || s.Following != "pr-400" || s.Tone != "warn" {
		t.Errorf("in conflict: %+v, following %q, tone %q", s.Channels, s.Following, s.Tone)
	}
	s = standingAt(func(s *UpdateState) {
		s.Phase, s.Gone, s.Ended, s.Channels = "gone", "pr-400", "closed", []UpdateChannel{{ID: "main"}}
	})
	if s.Following != "pr-400" || s.FollowingLabel != "PR #400, closed" || s.Tone != "err" {
		t.Errorf("closed: following %q %q, tone %q", s.Following, s.FollowingLabel, s.Tone)
	}
	s = standingAt(func(s *UpdateState) { s.Picked = "main" })
	if s.Following != "main" || s.FollowingLabel != "Branch main" || s.Tone != "" {
		t.Errorf("picked main: following %q %q, tone %q", s.Following, s.FollowingLabel, s.Tone)
	}
}

// Updates in the sidebar names the build running by its channel, and by
// its version only when it came from none. The whole version took the
// row's room and named nothing a person picks by.
func TestTheSidebarNamesTheChannelRunning(t *testing.T) {
	for _, c := range []struct {
		channel, picked, want string
	}{
		{"pr-400", "", "PR #400"},
		{"main", "pr-400", "Branch main"},
		{"", "", "0.1.0-pr400.102dc91"},
	} {
		if s := standingAt(func(s *UpdateState) { s.Channel, s.Picked = c.channel, c.picked }); s.RunningLabel != c.want {
			t.Errorf("a build of %q with %q picked is named %q, want %q", c.channel, c.picked, s.RunningLabel, c.want)
		}
	}
}
