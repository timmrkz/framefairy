package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"

	"framefairy/updates"
	"framefairy/updates/build"
)

const (
	pushed      = "9f8e7d6c5b4a39281706f5e4d3c2b1a098765432"
	runningHere = "1111111c5b4a39281706f5e4d3c2b1a098765432"
	laterCommit = "2222222c5b4a39281706f5e4d3c2b1a098765432"
	// inGitHub is the commit of every build channelServer publishes.
	inGitHub = "abc1234c5b4a39281706f5e4d3c2b1a098765432"
)

// fakeBuilder is a builder that runs nothing: it answers what git says as
// it is told, and a build, or the failure it is told. hold, when set,
// keeps each build in hand until it is closed, and started hears each
// build begin.
type fakeBuilder struct {
	mu sync.Mutex
	// newest is the commit every channel is at, none when git does not
	// answer. pulls are the pull requests git names, and ours those on a
	// branch of the repository, pr-20 alone when both are nil.
	newest      string
	pulls, ours []string
	fail        error
	built       []string
	hold        chan struct{}
	started     chan string
	// stopped is why a build held in hand ended before it was let go.
	stopped error
	// step is told the steps of a build, the way the real one tells them.
	step func(string)
}

func (f *fakeBuilder) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *fakeBuilder) Heads(context.Context) (build.Heads, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.newest == "" {
		return build.Heads{}, errors.New("git did not answer")
	}
	pulls, ours := f.pulls, f.ours
	if pulls == nil {
		pulls, ours = []string{"pr-20"}, []string{"pr-20"}
	}
	h := build.Heads{Main: f.newest, Pulls: map[string]string{}, Ours: map[string]bool{}}
	for _, p := range pulls {
		h.Pulls[p] = f.newest
	}
	for _, p := range ours {
		h.Ours[p] = true
	}
	return h, nil
}

func (f *fakeBuilder) Build(ctx context.Context, channel, commit string) (build.Built, error) {
	f.mu.Lock()
	f.built = append(f.built, commit)
	hold, started, fail, step := f.hold, f.started, f.fail, f.step
	f.mu.Unlock()
	if step != nil {
		step(build.StepFetch)
		step(build.StepMake)
	}
	if started != nil {
		started <- commit
	}
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			f.set(func() { f.stopped = ctx.Err() })
			return build.Built{}, ctx.Err()
		}
	}
	if fail != nil {
		return build.Built{}, fail
	}
	return build.Built{
		// A folder that is never made, so tidying it away removes nothing.
		App:     filepath.Join("/nonexistent-framefairy-test", build.StagePrefix+"1", "Frame Fairy.app"),
		Version: updates.VersionOf("0.4.0", channel, commit) + updates.HereSuffix,
		Commit:  commit,
	}, nil
}

func (f *fakeBuilder) builds() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.built)
}

// buildingAs is an updating that follows channel and builds here, running
// a build of runningHere, with the builder f.
func buildingAs(t *testing.T, cs *channelServer, f *fakeBuilder, channel string) *updating {
	t.Helper()
	c, _ := testUpdating(t, cs, false, channel, "")
	c.loadMode = func() (UpdateMode, int64) { return modeBuild, 0 }
	c.canBuild(f)
	c.state.Commit = runningHere
	return c
}

// madeHere is an updating from GitHub that runs a build made here of the
// commit running, on the channel own, with stored picked.
func madeHere(t *testing.T, cs *channelServer, f *fakeBuilder, own, stored, commit string) *updating {
	t.Helper()
	c, _ := testUpdating(t, cs, false, own, stored)
	if f != nil {
		c.canBuild(f)
	}
	c.state.Commit, c.state.Here = commit, true
	cleanStaged(t, c)
	return c
}

func channelIDs(s UpdateState) string {
	var ids []string
	for _, ch := range s.Channels {
		id := ch.ID
		if ch.NoBuild {
			id += "?"
		}
		ids = append(ids, id)
	}
	return strings.Join(ids, " ")
}

func TestANewerCommitIsBuiltHereAndReady(t *testing.T) {
	cs := newChannelServer(t)
	cs.publish(t, [3]string{"pr-20", "0.4.0-pr20.1111111", "twenty"})
	f := &fakeBuilder{newest: pushed}
	c := buildingAs(t, cs, f, "pr-20")
	var took time.Duration
	c.saveTook = func(d time.Duration) error { took = d; return nil }
	var phases []string
	c.emit = func(s UpdateState) {
		if s.Phase != "" && (len(phases) == 0 || phases[len(phases)-1] != s.Phase) {
			phases = append(phases, s.Phase)
		}
	}
	c.checkNow()
	s := c.State()
	if s.Phase != "ready" || s.Next != "0.4.0-pr20.9f8e7d6-here" || s.NextCommit != pushed || s.Step != "" {
		t.Fatalf("after the build: %+v", s)
	}
	if strings.Join(phases, " ") != "checking building ready" || !slices.Equal(f.builds(), []string{pushed}) {
		t.Errorf("went through %v, built %v", phases, f.builds())
	}
	if took <= 0 {
		t.Error("how long the build took was not kept")
	}
	// Relaunch puts the build made here in place, the way it does a
	// download.
	var from string
	c.install = func(_, staged, _ string, _ bool) error { from = staged; return nil }
	c.app = inApplications
	if err := c.Restart(); err != nil || from == "" || from != c.staged() || !stagedIn(filepath.Dir(from)) {
		t.Errorf("Relaunch: %v, put in %q", err, from)
	}
}

func TestTheCommitRunningIsNotBuiltAgain(t *testing.T) {
	cs := newChannelServer(t)
	cs.publish(t, [3]string{"main", "0.4.0-main.1111111", "main"})
	f := &fakeBuilder{newest: runningHere}
	c := buildingAs(t, cs, f, "main")
	c.checkNow()
	if s := c.State(); s.Phase != "current" || len(f.builds()) != 0 {
		t.Errorf("%+v, built %v", s, f.builds())
	}
}

// A commit whose build failed is built again only by Check, not by every
// look the app takes by itself, which would take the processor every
// minute for a commit that does not build. The next commit is built.
func TestABuildThatFailedIsNotMadeAgainByItself(t *testing.T) {
	cs := newChannelServer(t)
	cs.publish(t, [3]string{"main", "0.4.0-main.1111111", "main"})
	f := &fakeBuilder{newest: pushed, fail: errors.New("make stopped: exit status 2: src/lib/runs.ts(214,7): error TS2322")}
	c := buildingAs(t, cs, f, "main")
	c.checkNow()
	s := c.State()
	if s.Phase != "failed" || s.Problem != "9f8e7d6 did not build. Try again builds it again." || !strings.Contains(s.Detail, "TS2322") {
		t.Fatalf("after a failed build: %+v", s)
	}
	c.check()
	if len(f.builds()) != 1 || c.State().Phase != "failed" {
		t.Errorf("a look by itself built again: %v, %+v", f.builds(), c.State())
	}
	c.checkNow()
	if len(f.builds()) != 2 {
		t.Errorf("Check did not build again: %v", f.builds())
	}
	f.set(func() { f.newest, f.fail = laterCommit, nil })
	c.check()
	if s := c.State(); s.Phase != "ready" || s.NextCommit != laterCommit || s.Problem != "" {
		t.Errorf("the next commit was not built: %+v", s)
	}
}

// A fetch that fails says nothing about the commit, so every look tries
// again by itself. One dropped connection was kept as a commit that does
// not build, and Build on this Mac stood still until Check.
func TestACommitThatDidNotArriveIsFetchedAgainByItself(t *testing.T) {
	cs := newChannelServer(t)
	cs.publish(t, [3]string{"main", "0.4.0-main.1111111", "main"})
	for _, why := range []error{fmt.Errorf("%w: exit status 128: fatal: early EOF", build.ErrNotFetched), build.ErrBusy} {
		f := &fakeBuilder{newest: pushed, fail: why}
		c := buildingAs(t, cs, f, "main")
		c.check()
		if s := c.State(); s.Phase != "failed" || !strings.Contains(s.Problem, "tried again by itself") || s.Detail == "" {
			t.Fatalf("after %v: %+v", why, s)
		}
		f.set(func() { f.fail = nil })
		c.check()
		if s := c.State(); s.Phase != "ready" || s.NextCommit != pushed || s.Problem != "" {
			t.Errorf("the look after %v: %+v, built %v", why, s, f.builds())
		}
	}
}

// Whether this Mac can build is found out before the first look, which may
// have to build, and not on the way to the window.
func TestTheToolsAreLookedForBeforeTheFirstLook(t *testing.T) {
	cs := newChannelServer(t)
	cs.publish(t, [3]string{"main", "0.4.0-main.1111111", "main"})
	c, _ := testUpdating(t, cs, false, "main", "")
	c.loadMode = func() (UpdateMode, int64) { return modeBuild, 0 }
	f := &fakeBuilder{newest: pushed, started: make(chan string, 1)}
	c.tools = func() { c.canBuild(f) }
	c.start()
	if got := <-f.started; got != pushed || c.State().Mode != modeBuild {
		t.Errorf("the first look built %s, by the way %q", got, c.State().Mode)
	}
}

// While a commit does not arrive, the page says so and stays as it is,
// look after look, until make has it. It went to Building and back every
// minute.
func TestThePageStaysWhileACommitDoesNotArrive(t *testing.T) {
	cs := newChannelServer(t)
	cs.publish(t, [3]string{"main", "0.4.0-main.1111111", "main"})
	f := &fakeBuilder{newest: pushed, fail: fmt.Errorf("%w: exit status 128: fatal: early EOF", build.ErrNotFetched)}
	c := buildingAs(t, cs, f, "main")
	c.check()
	said := c.State()
	var phases []string
	c.emit = func(s UpdateState) {
		if len(phases) == 0 || phases[len(phases)-1] != s.Phase+" "+s.Problem {
			phases = append(phases, s.Phase+" "+s.Problem)
		}
	}
	c.check()
	c.check()
	if want := []string{"failed " + said.Problem}; !slices.Equal(phases, want) {
		t.Errorf("two looks went through %q, want %q", phases, want)
	}
	// It arrives, and make is said the moment it starts.
	f.set(func() { f.fail, f.step = nil, c.stepped })
	phases = nil
	c.check()
	if want := []string{"failed " + said.Problem, "building ", "ready "}; !slices.Equal(phases, want) {
		t.Errorf("the look that fetched it went through %q, want %q", phases, want)
	}
}

// When this build was made is when its program was, which GitHub's build
// is held against, see newerThanHere.
//
// On the real disk: the program that runs is the test's own.
func TestTheAppKnowsWhenItWasMade(t *testing.T) {
	c := newUpdating(updater.New(quietHost{}), nil, memoryStore(), nil, nil)
	t.Cleanup(c.shutDown)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(exe)
	if err != nil || !c.madeAt.Equal(info.ModTime()) {
		t.Errorf("made at %v, want %v, %v", c.madeAt, info.ModTime(), err)
	}
}

// Check with the way that builds asks git at once and waits for the list
// no longer than a look by itself does. It read the list to the end
// first, for most of a minute while GitHub hung.
func TestCheckBuildsHereWithoutReadingTheListFirst(t *testing.T) {
	cs := newChannelServer(t)
	cs.publish(t, [3]string{"main", "0.4.0-main.1111111", "main"})
	f := &fakeBuilder{newest: runningHere}
	c := buildingAs(t, cs, f, "main")
	c.checkNow()
	if n := cs.hits.Load(); n != 1 {
		t.Errorf("Check read the list %d times, want only the look's own", n)
	}
}

// A build made here that went in and did not start is not made again by
// itself, only by Check.
func TestABuildMadeHereThatDidNotStartIsMadeAgainOnlyByHand(t *testing.T) {
	cs := newChannelServer(t)
	cs.publish(t, [3]string{"main", "0.4.0-main.1111111", "main"})
	f := &fakeBuilder{newest: pushed}
	c := buildingAs(t, cs, f, "main")
	c.failed = func() string { return "0.4.0-main.9f8e7d6-here" }
	c.check()
	if s := c.State(); s.Phase != "unstarted" || s.Next != "0.4.0-main.9f8e7d6-here" || len(f.builds()) != 0 {
		t.Errorf("a look by itself: %+v, built %v", s, f.builds())
	}
	c.checkNow()
	if s := c.State(); s.Phase != "ready" || len(f.builds()) != 1 {
		t.Errorf("Check: %+v, built %v", s, f.builds())
	}
}

// A pull request is built only while its newest commit is on a branch of
// this repository, which a fork's never is, whatever the channel list
// says and whatever it was before. Right after a push GitHub moves the
// branch first and the pull request a moment later, so a look the app
// takes by itself leaves the page as it stands.
func TestAPullRequestFromAForkIsNotBuilt(t *testing.T) {
	cs := newChannelServer(t)
	cs.publish(t, [3]string{"pr-20", "0.4.0-pr20.1111111", "twenty"})
	f := &fakeBuilder{newest: runningHere}
	c := buildingAs(t, cs, f, "pr-20")
	c.checkNow()
	if s := c.State(); s.Phase != "current" {
		t.Fatalf("on a branch of ours: %+v", s)
	}
	f.set(func() { f.newest, f.pulls, f.ours = pushed, []string{"pr-20"}, []string{} })
	c.check()
	if s := c.State(); s.Phase != "current" || len(f.builds()) != 0 {
		t.Errorf("a look by itself: %+v, built %v", s, f.builds())
	}
	c.checkNow()
	if s := c.State(); s.Phase != "failed" || s.Problem != "There is nothing to build for PR #20." || len(f.builds()) != 0 {
		t.Errorf("Check: %+v, built %v", s, f.builds())
	}
}

// GitHub's Actions and API are what may be down, and the channel list is
// written by the first with the second. A pull request opened after the
// list was written is known by git alone, and is listed and built here,
// while an old one git still names, closed long ago, and a fork's are not.
func TestAPullRequestOnlyGitKnowsIsBuiltHere(t *testing.T) {
	cs := newChannelServer(t)
	cs.closed = []string{"pr-40"}
	cs.waiting = []updates.Waiting{{Channel: "pr-41", Name: "#41 Waits"}}
	cs.publish(t, [3]string{"main", "0.4.0-main.1111111", "main"}, [3]string{"pr-20", "0.4.0-pr20.1111111", "twenty"})
	f := &fakeBuilder{newest: pushed, pulls: []string{"pr-7", "pr-20", "pr-42", "pr-43"}, ours: []string{"pr-7", "pr-20", "pr-43"}}
	c := buildingAs(t, cs, f, "main")
	c.checkNow()
	if got := channelIDs(c.State()); got != "main pr-43 pr-41 pr-20" {
		t.Errorf("built here, the page lists %s", got)
	}
	if err := c.Follow("pr-43"); err != nil {
		t.Fatal(err)
	}
	s := waitDone(t, c, "pr-43 ready", func(s UpdateState) bool { return s.Phase == "ready" && s.Follows == "pr-43" })
	if s.Next != "0.4.0-pr43.9f8e7d6-here" {
		t.Errorf("%+v", s)
	}
}

// With no channel list at all, and nothing read before, git alone is
// enough to build what is followed.
func TestTheNewestCommitIsBuiltWhileTheListIsDown(t *testing.T) {
	cs := newChannelServer(t)
	cs.status = http.StatusServiceUnavailable
	f := &fakeBuilder{newest: pushed}
	c := buildingAs(t, cs, f, "pr-20")
	c.checkNow()
	if s := c.State(); s.Phase != "ready" || s.Next != "0.4.0-pr20.9f8e7d6-here" || channelIDs(s) != "main pr-20" || s.Gone != "" {
		t.Errorf("%+v", s)
	}
}

// A pull request the list says was merged is not built any more, though
// its branch still stands.
func TestAPullRequestThatWasMergedIsNotBuilt(t *testing.T) {
	cs := newChannelServer(t)
	cs.merged = []string{"pr-20"}
	cs.publish(t, [3]string{"main", "0.4.0-main.1111111", "main"})
	f := &fakeBuilder{newest: pushed}
	c := buildingAs(t, cs, f, "pr-20")
	c.checkNow()
	if s := c.State(); s.Phase != "gone" || s.Ended != "merged" || len(f.builds()) != 0 {
		t.Errorf("%+v, built %v", s, f.builds())
	}
}

// Picking the way keeps it and looks at once, the new way, and a Mac
// without what a build needs is refused it.
func TestTheWayIsKeptAndLooksAtOnce(t *testing.T) {
	cs := newChannelServer(t)
	cs.publish(t, [3]string{"main", "0.4.0-main.1111111", "main"})
	c, _ := testUpdating(t, cs, false, "main", "")
	c.cfg.CurrentVersion = "0.4.0-main.1111111"
	c.state.Commit = runningHere
	kept := modeGitHub
	c.saveMode = func(m UpdateMode) error { kept = m; return nil }
	if err := c.SetMode(modeBuild); err == nil {
		t.Error("a Mac with no builder took the way that builds")
	}
	c.canBuild(&fakeBuilder{newest: pushed})
	if err := c.SetMode("nonsense"); err == nil {
		t.Error("SetMode took a way that is none")
	}
	if err := c.SetMode(modeBuild); err != nil {
		t.Fatal(err)
	}
	if s := c.State(); s.Mode != modeBuild || kept != modeBuild {
		t.Errorf("mode %q, kept %q", s.Mode, kept)
	}
	waitDone(t, c, "ready", func(s UpdateState) bool { return s.Phase == "ready" })
	if err := c.SetMode(modeGitHub); err != nil {
		t.Fatal(err)
	}
	s := waitDone(t, c, "from GitHub", func(s UpdateState) bool { return s.Phase != "checking" })
	if s.Mode != modeGitHub || kept != modeGitHub || s.Phase == "ready" && updates.MadeHere(s.Next) {
		t.Errorf("back to GitHub: kept %q, %+v", kept, s)
	}
}

// Another channel or the other way picked while a build runs stops it,
// and what it would have made is never shown.
func TestAPickStopsTheBuildInHand(t *testing.T) {
	cs := newChannelServer(t)
	cs.publish(t, [3]string{"main", "0.4.0-main.1111111", "main"}, [3]string{"pr-20", "0.4.0-pr20.1111111", "twenty"})
	f := &fakeBuilder{newest: pushed, hold: make(chan struct{}), started: make(chan string, 2)}
	c := buildingAs(t, cs, f, "main")
	go c.checkNow()
	<-f.started
	if s := c.State(); s.Phase != "building" || s.Step != build.StepFetch || s.NextCommit != pushed || s.Began.IsZero() {
		t.Errorf("while building: %+v", s)
	}
	f.set(func() { f.hold = nil })
	if err := c.Follow("pr-20"); err != nil {
		t.Fatal(err)
	}
	s := waitDone(t, c, "pr-20 ready", func(s UpdateState) bool { return s.Phase == "ready" && s.Follows == "pr-20" })
	if s.Next != "0.4.0-pr20.9f8e7d6-here" {
		t.Errorf("%+v", s)
	}
}

// Quitting while a build is made here ends the build before the app is
// gone, make and all it started with it, and starts no other.
func TestQuittingEndsTheBuildInHand(t *testing.T) {
	cs := newChannelServer(t)
	cs.publish(t, [3]string{"main", "0.4.0-main.1111111", "main"})
	f := &fakeBuilder{newest: pushed, hold: make(chan struct{}), started: make(chan string, 2)}
	c := buildingAs(t, cs, f, "main")
	go c.checkNow()
	<-f.started
	c.quitting()
	f.mu.Lock()
	stopped := f.stopped
	f.mu.Unlock()
	if !errors.Is(stopped, context.Canceled) {
		t.Errorf("the build in hand was still running when the app had closed down: %v", stopped)
	}
	c.checkNow()
	if got := f.builds(); len(got) != 1 {
		t.Errorf("built %v", got)
	}
}

// GitHub's builds of a channel lag behind its commits, by minutes when
// Actions waits. A build made here is of a commit that may be newer than
// any of them, so from GitHub it is replaced only by GitHub's build of
// the channel's newest commit, as git names it, or of the very commit it
// was made from: the same code, signed with the Developer ID, so macOS
// keeps the app's permissions. A build made here was once replaced by
// GitHub's build of the commit before.
//
// On the real disk: an update is unpacked on the disk, where it is run from.
func TestABuildMadeHereIsReplacedOnlyByTheNewestCommitsBuild(t *testing.T) {
	for _, c := range []struct {
		name, running, newest string
		noGit                 bool
		// made is when the run of GitHub's build was made, against when the
		// build running was, and zero for an entry that does not say.
		made  time.Duration
		taken bool
	}{
		{name: "GitHub has built an older commit", running: runningHere, newest: pushed},
		{name: "GitHub has built the newest commit", running: runningHere, newest: inGitHub, taken: true},
		{name: "GitHub has built the commit made here", running: inGitHub, newest: pushed, taken: true},
		{name: "git does not answer", running: runningHere},
		// In an outage the list names no commit to come, since GitHub did
		// not say what the newest is, and that is no answer.
		{name: "git says the build running is the newest", running: runningHere, newest: runningHere},
		{name: "the same, and GitHub's build was made before", running: runningHere, newest: runningHere, made: -time.Second},
		{name: "no git, and GitHub's build was made before", running: runningHere, noGit: true, made: -time.Second},
		{name: "no git, and GitHub's build was made after", running: runningHere, noGit: true, made: time.Second, taken: true},
		// The newest commit changes only the docs, so GitHub never builds
		// it, and no build is ever of the newest commit.
		{name: "a newest commit GitHub does not build", running: runningHere, newest: pushed, made: time.Second, taken: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			cs := newChannelServer(t)
			if c.made != 0 {
				cs.made = map[string]time.Time{"0.4.0-main.abc1234": testNow.Add(c.made)}
			}
			cs.publish(t, [3]string{"main", "0.4.0-main.abc1234", "main"})
			f := &fakeBuilder{newest: c.newest}
			if c.noGit {
				f = nil
			}
			u := madeHere(t, cs, f, "main", "", c.running)
			u.madeAt = testNow
			u.checkNow()
			s := u.State()
			if c.taken && (s.Phase != "ready" || s.Next != "0.4.0-main.abc1234") {
				t.Errorf("GitHub's build was not taken: %+v", s)
			}
			if !c.taken && (s.Phase != "current" || u.staged() != "") {
				t.Errorf("the build made here was replaced: %+v, staged %q", s, u.staged())
			}
			if f != nil && len(f.builds()) != 0 {
				t.Errorf("built %v in the way from GitHub", f.builds())
			}
		})
	}
}

// A build made here holds its place only on its own channel. Picking
// another gets the build GitHub has of that one at once, though its
// newest commit is still being built.
//
// On the real disk: an update is unpacked on the disk, where it is run from.
func TestPickingAnotherChannelLeavesTheBuildMadeHereAtOnce(t *testing.T) {
	cs := newChannelServer(t)
	cs.publish(t, [3]string{"main", "0.4.0-main.abc1234", "main"}, [3]string{"pr-20", "0.4.0-pr20.abc1234", "twenty"})
	u := madeHere(t, cs, &fakeBuilder{newest: pushed}, "pr-20", "", runningHere)
	if err := u.Follow("main"); err != nil {
		t.Fatal(err)
	}
	s := waitDone(t, u, "the look to end", func(s UpdateState) bool { return s.Phase != "checking" && s.Phase != "downloading" })
	if s.Phase != "ready" || s.Next != "0.4.0-main.abc1234" || s.Standing.Head != "The build of Branch main is ready" {
		t.Errorf("the build there is was not taken: %+v", s)
	}
}

// GitHub's build that is ready on a build made here of the same channel
// stays ready when a newer commit is pushed, also after the way or the
// channel was turned over and back. main's ready build was once lost
// that way, and quitting installed nothing.
//
// On the real disk: an update is unpacked on the disk, where it is run from.
func TestAPushLeavesTheBuildThatIsReady(t *testing.T) {
	const first = "0.4.0-main.abc1234"
	cs := newChannelServer(t)
	cs.publish(t, [3]string{"main", first, "one"})
	f := &fakeBuilder{newest: inGitHub}
	u := madeHere(t, cs, f, "main", "", runningHere)
	u.check()
	staged := u.staged()
	f.set(func() { f.newest = pushed })
	u.check()
	if s := u.State(); s.Phase != "ready" || s.Next != first || staged == "" || u.staged() != staged {
		t.Errorf("after a push: %+v, staged %q, was %q", s, u.staged(), staged)
	}
	for _, turn := range []func() error{
		func() error { return errors.Join(u.SetMode(modeBuild), u.SetMode(modeGitHub)) },
		func() error { return errors.Join(u.Follow("pr-20"), u.Follow("main")) },
	} {
		if err := turn(); err != nil {
			t.Fatal(err)
		}
		if s := waitDone(t, u, "the look to end", func(s UpdateState) bool { return s.Phase == "ready" || s.Phase == "current" }); s.Phase != "ready" || s.Next != first {
			t.Errorf("there and back: %+v", s)
		}
	}
}

func TestTwoCommitsAreOneWhenEitherIsShortened(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{pushed, pushed, true},
		{pushed, pushed[:7], true},
		{pushed[:12], pushed, true},
		{pushed, runningHere, false},
		{"", "", false},
		{pushed[:6], pushed, false},
	} {
		if got := sameCommit(c.a, c.b); got != c.same {
			t.Errorf("sameCommit(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

// A newer commit that does not build while an older build made here is
// ready leaves that one ready, and the line under it says so. A look that
// could not reach GitHub says that only until one does.
func TestANewerCommitThatDoesNotBuildIsSaidBesideTheReadyOne(t *testing.T) {
	cs := newChannelServer(t)
	cs.publish(t, [3]string{"pr-20", "0.4.0-pr20.1111111", "twenty"})
	f := &fakeBuilder{newest: pushed}
	c := buildingAs(t, cs, f, "pr-20")
	c.checkNow()
	f.set(func() { f.newest, f.fail = laterCommit, errors.New("make: *** [app] Error 2") })
	c.check()
	const said = "2222222 did not build. Check builds it again."
	if s := c.State(); s.Phase != "ready" || s.NextCommit != pushed || s.Problem != said || !strings.HasSuffix(s.Standing.More, said) {
		t.Errorf("after the newer commit failed: %+v", s)
	}
	f.set(func() { f.newest = "" })
	c.check()
	if s := c.State(); s.Phase != "ready" || !strings.HasPrefix(s.Problem, "Could not reach GitHub") {
		t.Errorf("with GitHub out of reach: %+v", s)
	}
	f.set(func() { f.newest = laterCommit })
	c.check()
	if s := c.State(); s.Problem != said || len(f.builds()) != 2 {
		t.Errorf("with GitHub answering again: %+v, built %v", s, f.builds())
	}
}

// A pull request GitHub makes no build of, one that changes nothing of the
// app, is not said to get one: not in the list, and not when it is
// followed.
//
// On the real disk: what is picked is kept in a file.
func TestAPullRequestThatGetsNoBuildSaysSo(t *testing.T) {
	cs := newChannelServer(t)
	cs.waiting = []updates.Waiting{{Channel: "pr-21", Name: "#21 Bump the go group"}}
	cs.publish(t, [3]string{"main", "0.4.0-main.1", "main"})
	c, _ := testUpdating(t, cs, false, "main", "")
	cleanStaged(t, c)
	if err := c.Follow("pr-21"); err != nil {
		t.Fatal(err)
	}
	s := waitDone(t, c, "the look to end", func(s UpdateState) bool { return s.Phase != "checking" })
	if s.Phase != "current" || s.Standing.Head != "No build" || s.Channels[1].Label != "PR #21, no build" {
		t.Errorf("a pull request that gets no build: %+v", s)
	}
}

// A pull request with no build yet is on the list and can be followed.
// Its first build goes in by itself once it is there.
//
// On the real disk: an update is unpacked on the disk, where it is run from.
func TestAPullRequestWithNoBuildYetIsFollowed(t *testing.T) {
	cs := newChannelServer(t)
	cs.waiting = []updates.Waiting{{Channel: "pr-21", Name: "#21 New", Newest: "9f8e7d6c5b4a"}}
	cs.publish(t, [3]string{"main", "0.4.0-main.1", "main"})
	c, _ := testUpdating(t, cs, false, "main", "")
	cleanStaged(t, c)
	if err := c.Follow("pr-21"); err != nil {
		t.Fatal(err)
	}
	s := waitDone(t, c, "the look to end", func(s UpdateState) bool { return s.Phase != "checking" })
	if s.Phase != "current" || channelIDs(s) != "main pr-21?" || s.Gone != "" || s.Follows != "pr-21" ||
		s.Standing.Head != "Its first build is being built" || s.Channels[1].Label != "PR #21, no build yet" {
		t.Errorf("before its first build: %+v", s)
	}
	cs.waiting = nil
	cs.publish(t, [3]string{"main", "0.4.0-main.1", "main"}, [3]string{"pr-21", "0.4.0-pr21.9f8e7d6", "new"})
	c.check()
	if s := c.State(); s.Phase != "ready" || s.Next != "0.4.0-pr21.9f8e7d6" {
		t.Errorf("with its first build there: %+v", s)
	}
}
