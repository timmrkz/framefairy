package main

// Build on this Mac, the second way a newer build comes, picked by the
// icon of the button on Updates. Everything else works as it does for a
// build from GitHub: the app looks every minute and on Check, gets the
// channel's newest commit by itself, holds it ready and offers Relaunch.
// Only the getting differs, a build made here in place of a download, by
// updates/build. It is there for when GitHub's Actions or its API are down
// or slow, so it asks neither: git's own server says which commits there
// are. See docs/UPDATES.md, Built on this Mac, and
// docs/decisions/2026-12-25-a-build-made-on-the-mac.md.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
	"github.com/spf13/afero"
	"github.com/wailsapp/wails/v3/pkg/updater"

	"framefairy/updates"
	"framefairy/updates/build"
)

// UpdateMode is how a newer build comes: from GitHub, downloaded, or
// built on this Mac from the channel's newest commit.
type UpdateMode string

const (
	modeGitHub UpdateMode = ""
	modeBuild  UpdateMode = "build"
)

// staged is a build that is ready, an updater that downloaded it or a
// build made here, by where it is unpacked.
type staged interface{ DownloadedPath() string }

// localBuilder is build.Builder, or a test's.
type localBuilder interface {
	Heads(ctx context.Context) (build.Heads, error)
	Build(ctx context.Context, channel, commit string) (build.Built, error)
}

// setUpBuilds gives the app its builder, when this build updates itself
// and the Mac has what a build needs. A Mac without Xcode's command line
// tools, Go, Node and Homebrew's Python offers no build here.
func (c *updating) setUpBuilds(exe string) {
	if c.u == nil {
		return
	}
	caches, err := os.UserCacheDir()
	if err != nil {
		return
	}
	programs := &grouped{}
	b := &build.Builder{
		Repo:   updates.Repository,
		Dir:    filepath.Join(caches, "FrameFairy", "source"),
		Beside: filepath.Dir(bundleOf(exe)),
		Env:    build.Env(os.Environ()),
		Run:    programs,
		Hold:   func() (func(), error) { return programs.hold(filepath.Join(caches, "FrameFairy", "source.lock")) },
		Fs:     afero.NewOsFs(),
		Move:   move,
		Step:   c.stepped,
	}
	if b.Tools() != nil || !xcodeThere() {
		return
	}
	c.canBuild(b)
}

// grouped starts a build's programs, git and make, see its Run for each
// system. The copy they work in is held by a lock on a file every one of
// them is handed open, so the lock is free only once the last of them has
// ended, also when the app crashed or was force quit and they went on.
type grouped struct {
	held atomic.Pointer[os.File]
}

// hold takes the lock on the file at path for one build, or says
// build.ErrBusy at once while programs of another run.
func (g *grouped) hold(path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil { //nolint:forbidigo // the app's own folder
		return nil, fmt.Errorf("the copy of the code could not be held: %w", err)
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("the copy of the code could not be held: %w", err)
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		if errors.Is(err, errHeld) {
			return nil, build.ErrBusy
		}
		return nil, fmt.Errorf("the copy of the code could not be held: %w", err)
	}
	g.held.Store(f)
	return func() {
		g.held.Store(nil)
		_ = unlockFile(f)
		_ = f.Close()
	}, nil
}

// xcodeThere says whether Xcode's command line tools are installed, which
// git and make on a Mac are only stubs for without them.
func xcodeThere() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, build.XcodeSelect, "-p").Run() == nil
}

// canBuild takes the builder, and the way of updating kept from before.
// Without one the way is GitHub's, whatever was kept.
func (c *updating) canBuild(b localBuilder) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.builder = b
	c.state.CanBuild = true
	if c.loadMode != nil && c.own != "" {
		c.state.Mode, c.took = c.loadMode()
	}
}

// stepped says which step a build is at, on the page. A build that began
// unsaid is said from make on, see checkBuild.
func (c *updating) stepped(step string) {
	c.change(func(s *UpdateState) {
		if step != build.StepFetch && c.unsaid != nil {
			c.unsaid(s)
			c.unsaid = nil
		}
		if s.Phase == "building" {
			s.Step = step
		}
	})
}

// SetMode picks how a newer build comes, keeps the pick and looks at once
// the new way. It ends whatever the way before had in hand, so a slow
// download or a build is never waited out.
func (c *updating) SetMode(mode UpdateMode) error {
	if mode != modeGitHub && mode != modeBuild {
		return fmt.Errorf("%q is no way to update", mode)
	}
	if c.u == nil {
		return errors.New(c.state.Off)
	}
	c.mu.Lock()
	can := c.builder != nil
	c.mu.Unlock()
	if mode == modeBuild && !can {
		return errors.New("this Mac cannot build the app: it needs Xcode's command line tools, Go, Node and Homebrew's Python")
	}
	c.picking.Lock()
	defer c.picking.Unlock()
	if c.saveMode != nil {
		if err := c.saveMode(mode); err != nil {
			return err
		}
	}
	c.newRound()
	c.change(func(s *UpdateState) {
		s.Mode = mode
		s.Phase = "checking"
		s.Problem, s.Detail, s.Step = "", "", ""
		s.Next, s.NextName, s.NextCommit, s.Written, s.Total = "", "", "", 0, 0
		c.listLocked(s)
		if updates.Followed(s.Picked, c.own) == "" {
			s.Phase = ""
		}
	})
	theLog.line(zerolog.InfoLevel, "updates").Str("mode", string(mode)).Msg("the way updates come was picked, and a newer build is looked for")
	if updates.Followed(c.picked(), c.own) != "" && !c.loop() {
		go c.check()
	}
	return nil
}

// sameCommit says whether two commits are one, either shortened.
func sameCommit(a, b string) bool {
	n := min(len(a), len(b))
	return n >= 7 && a[:n] == b[:n]
}

// newerThanHere says whether GitHub's build rel may take the place of the
// build running, when that was made on this Mac. A build of another
// channel always may: the person picked it to be on it. GitHub's build of
// the commit running always may too: it is the same code, signed with the
// Developer ID, so macOS keeps the app's permissions, which a build made
// here does not.
//
// On its own channel, a build made here is of a commit GitHub may not
// have built yet, and a build published before may be older. Which came
// first only git knows, so GitHub's build of another commit is taken only
// when it is of the channel's newest commit, as GitHub's git server names
// it. Until then the build made here stays.
//
// The newest commit may be one GitHub does not build, a change to the docs
// alone, and then no build is ever of it. So GitHub's build is taken too
// when its run was made after the build here was, as its signed order
// says: what was pushed since is newer. The app stayed on the build made
// here and said it was up to date.
//
// What the channel list leaves out is never taken for an answer. It names
// no commit to come also when GitHub did not say what the newest is, and
// that is when builds are made here.
//
// A yes holds for as long as the app runs: the app never goes back to an
// older build of a channel, see updates.Order, so every later one is
// newer too. Asked again after a push, the answer would be no, and the
// build that was ready would be thrown away.
func (c *updating) newerThanHere(ctx context.Context, rel *updater.Release) bool {
	c.mu.Lock()
	here, running, b, passed := c.state.Here, c.state.Commit, c.builder, c.passedHere
	madeAt := c.madeAt
	c.mu.Unlock()
	if !here || rel.Channel != c.own || passed {
		return true
	}
	commit, _ := rel.Metadata["commit"].(string)
	made, _ := rel.Metadata["made"].(time.Time)
	if !sameCommit(commit, running) && (madeAt.IsZero() || !made.After(madeAt)) {
		if b == nil {
			return false
		}
		heads, err := b.Heads(ctx)
		if err != nil {
			return false
		}
		if head, err := heads.Newest(c.own); err != nil || !sameCommit(head, commit) {
			return false
		}
	}
	c.mu.Lock()
	c.passedHere = true
	c.mu.Unlock()
	return true
}

// listLocked says in s which channels the page lists, and what is known
// of the one followed, from the channel list and, built here, from what
// git says. c.mu is held.
//
// Built here, a pull request git holds and the channel list does not know
// yet is listed too, since the list is written by a workflow, which is
// what may be down. Git does not say which pull requests are open, so
// only one opened after the list was written is, by its number.
func (c *updating) listLocked(s *UpdateState) {
	here := s.Mode == modeBuild
	if !c.listRead && (!here || c.heads.Main == "") {
		return
	}
	var chans []UpdateChannel
	has := func(id string) bool {
		return slices.ContainsFunc(chans, func(ch UpdateChannel) bool { return ch.ID == id })
	}
	for _, b := range c.list.Channels {
		chans = append(chans, UpdateChannel{ID: b.Channel, Name: b.Name, Version: b.Version, Conflict: b.Conflict})
	}
	for _, w := range c.list.Waiting {
		chans = append(chans, UpdateChannel{ID: w.Channel, Name: w.Name, Conflict: w.Conflict, NoBuild: !here,
			noneComing: w.Newest == "" && w.Unbuilt == ""})
	}
	followed := updates.Followed(s.Picked, c.own)
	if here {
		if !has("main") {
			chans = append(chans, UpdateChannel{ID: "main", Name: "main"})
		}
		highest := c.list.Highest()
		for id := range c.heads.Ours {
			if n := updates.PullNumber(id); n > highest {
				chans = append(chans, UpdateChannel{ID: id, Name: "Pull request " + strconv.Itoa(n)})
			}
		}
		// With no list read, nothing says the one followed has gone.
		if !c.listRead && followed != "" && !has(followed) {
			chans = append(chans, UpdateChannel{ID: followed, Name: followed})
		}
	}
	slices.SortStableFunc(chans, func(a, b UpdateChannel) int {
		if (a.ID == "main") != (b.ID == "main") {
			if a.ID == "main" {
				return -1
			}
			return 1
		}
		return updates.PullNumber(b.ID) - updates.PullNumber(a.ID)
	})
	s.Channels = chans
	s.Follows, s.Gone, s.Ended, s.Building, s.Unbuilt, s.Built = "", "", "", "", "", time.Time{}
	switch {
	case followed == "":
		return
	case !has(followed):
		s.Gone, s.Ended = followed, c.list.Ended(followed)
		return
	}
	s.Follows = followed
	if here {
		// What GitHub builds says nothing here.
		return
	}
	if b, ok := c.list.Find(followed); ok {
		s.Building, s.Built, s.Unbuilt = b.Newest, b.NewestBuilt, b.Unbuilt
	} else if w, ok := c.list.WaitingFor(followed); ok {
		s.Building, s.Built, s.Unbuilt = w.Newest, w.NewestBuilt, w.Unbuilt
	}
}

// checkBuild is a look built here: the channel's newest commit, as
// GitHub's git server names it, built when it is not the one running. The
// channel list is read beside it, for what git does not say: the names,
// whether a pull request has ended and whether it conflicts. It is never
// asked what to trust and never waited for long, since it may be what is
// down. was is the phase before the look.
func (c *updating) checkBuild(ctx context.Context, round int, hand bool, was string, mine func(func(*UpdateState))) {
	channel := updates.Followed(c.picked(), c.own)
	fail := func(problem string, err error) {
		if hand || was != "failed" {
			theLog.line(zerolog.WarnLevel, "updates").Str("channel", channel).Err(err).Msg("the build here could not be made")
		}
		mine(func(s *UpdateState) {
			if s.Phase != "ready" {
				s.Phase = "failed"
			}
			s.Problem, s.Detail, s.Step = problem, plainUpdateError(err), ""
			s.Checked = time.Now()
		})
	}
	listed := make(chan struct{})
	go func() {
		defer close(listed)
		ctx, cancel := context.WithTimeout(ctx, listWait)
		defer cancel()
		if _, err := c.src.Fetch(ctx); err != nil && ctx.Err() == nil {
			theLog.line(zerolog.DebugLevel, "updates").Err(err).Msg("the channel list could not be read, so git alone says which commits there are")
		}
	}()
	heads, err := c.builder.Heads(ctx)
	<-listed
	if ctx.Err() == context.Canceled {
		return
	}
	if err != nil {
		fail("Could not reach GitHub. Check your internet connection.", err)
		return
	}
	var gone bool
	mine(func(s *UpdateState) {
		c.heads = heads
		c.listLocked(s)
		gone = s.Gone != ""
	})
	if gone {
		c.drop(round)
		mine(func(s *UpdateState) { s.Checked = time.Now() })
		return
	}
	commit, err := heads.Newest(channel)
	if errors.Is(err, build.ErrNotOurs) && !hand && was != "" {
		// GitHub moves a pull request a moment after the push to its
		// branch. The next look finds it there.
		mine(func(s *UpdateState) { s.Checked = time.Now() })
		return
	}
	if err != nil {
		fail("There is nothing to build for "+channelName(channel)+".", err)
		return
	}
	c.mu.Lock()
	running := c.state.Commit
	mineNow := c.round == round
	swap := mineNow && c.state.Phase == "ready"
	have := swap && sameCommit(c.state.NextCommit, commit)
	failedHere, why := c.builtFailed.commit == commit, c.builtFailed.why
	again := !hand && (was == "failed" || swap) && c.unfetched == commit
	c.unfetched = ""
	c.mu.Unlock()
	switch {
	case sameCommit(running, commit):
		c.drop(round)
		mine(func(s *UpdateState) {
			s.Phase, s.Next, s.NextName, s.NextCommit, s.Written, s.Total, s.Step = "current", "", "", "", 0, 0, ""
			s.Problem, s.Detail = "", ""
			s.Checked = time.Now()
		})
		return
	case have:
		mine(func(s *UpdateState) { s.Problem, s.Detail, s.Checked = "", "", time.Now() })
		return
	case failedHere && !hand:
		mine(func(s *UpdateState) {
			notBuilt(s, commit, why)
			s.Checked = time.Now()
		})
		return
	}
	// A build of this commit that went in and did not start is not made
	// again by itself, the way a download of it is not taken again.
	if !hand && c.failed != nil && strings.HasSuffix(c.failed(), updates.VersionOf("", channel, commit)+updates.HereSuffix) {
		c.drop(round)
		mine(func(s *UpdateState) {
			s.Phase, s.Next, s.NextName, s.NextCommit, s.Step = "unstarted", c.failed(), "", commit, ""
			s.Checked = time.Now()
		})
		return
	}
	theLog.line(zerolog.InfoLevel, "updates").Str("channel", channel).Str("commit", commit).Msg("the channel's newest commit is built here")
	began := time.Now()
	begin := func(s *UpdateState) {
		if !swap {
			s.Phase, s.Next, s.NextName, s.NextCommit, s.Step = "building", "", "", commit, build.StepFetch
			s.Written, s.Total = 0, 0
			s.Began, s.Took = began, c.took
		}
		s.Problem, s.Detail = "", ""
	}
	mine(func(s *UpdateState) {
		s.Checked = time.Now()
		// A commit that did not arrive is fetched again on every look, and
		// the page keeps saying so until it does. It went from failed to
		// building and back every minute.
		if again {
			c.unsaid = func(s *UpdateState) {
				if c.round == round {
					begin(s)
				}
			}
			return
		}
		c.unsaid = nil
		begin(s)
	})
	built, err := c.builder.Build(ctx, channel, commit)
	if err != nil {
		if ctx.Err() == context.Canceled {
			return
		}
		problem := ""
		switch {
		case errors.Is(err, build.ErrNotFetched):
			problem = "The newest commit could not be fetched from GitHub. It is tried again by itself."
		case errors.Is(err, build.ErrBusy):
			problem = "A build begun before the app was opened again is still running. This one is tried again by itself."
		}
		if problem != "" {
			// Not the commit's fault, so the next look tries again by
			// itself. It was kept as a commit that does not build, and one
			// dropped connection stopped every look after.
			c.mu.Lock()
			c.unfetched = commit
			c.mu.Unlock()
			fail(problem, err)
			return
		}
		why := plainUpdateError(err)
		c.mu.Lock()
		c.builtFailed.commit, c.builtFailed.why = commit, why
		c.mu.Unlock()
		theLog.line(zerolog.WarnLevel, "updates").Str("channel", channel).Str("commit", commit).Err(err).Msg("the build here failed")
		mine(func(s *UpdateState) { notBuilt(s, commit, why) })
		return
	}
	took := time.Since(began)
	theLog.line(zerolog.InfoLevel, "updates").Str("channel", channel).Str("build", built.Version).Str("file", built.App).
		Dur("took", took).Msg("the build made here is ready for Relaunch")
	// How long it took is how long the next is said to take. The first
	// builds everything, ffmpeg and llama-server too, and says nothing of
	// the next.
	if !built.First {
		c.picking.Lock()
		if c.saveTook != nil {
			if err := c.saveTook(took); err != nil {
				theLog.line(zerolog.WarnLevel, "updates").Err(err).Msg("how long the build took could not be kept")
			}
		}
		c.picking.Unlock()
	}
	var gives staged
	c.change(func(s *UpdateState) {
		if !built.First {
			c.took = took.Milliseconds()
		}
		if c.round != round {
			gives = built
			return
		}
		gives, c.held = c.held, built
		c.builtFailed.commit, c.builtFailed.why = "", ""
		if c.relaunching || c.leaving {
			gives = nil
		}
		s.Phase, s.Next, s.NextName, s.NextCommit, s.Step = "ready", built.Version, "", built.Commit, ""
		s.Problem, s.Detail = "", ""
	})
	unstage(gives)
}

// listWait is how long a look built here waits for the channel list.
const listWait = 10 * time.Second

// notBuilt says in s that the build of commit made here failed, and why.
// A build that is ready still is, and the line under it says the newer
// commit did not build. Every look that finds the commit still the newest
// says it. Check, or Try again with nothing ready, builds it again.
func notBuilt(s *UpdateState, commit, why string) {
	again := "Check"
	if s.Phase != "ready" {
		s.Phase, s.Step = "failed", ""
		again = "Try again"
	}
	s.Problem, s.Detail = commit[:min(len(commit), 7)]+" did not build. "+again+" builds it again.", why
}
