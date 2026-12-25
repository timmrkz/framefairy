// Package build makes a build of the app on the Mac it runs on, from a
// channel's newest commit, for the way of Updates that builds rather than
// downloads. It knows git, make and a folder, and nothing of the app, the
// page or Wails' updater: the app asks it which commits there are and for
// a build of one, and puts that build in place the way it puts a
// downloaded one. See docs/UPDATES.md, Built on this Mac, and
// docs/decisions/2026-12-25-a-build-made-on-the-mac.md.
//
// It never asks GitHub's API, which is what it is there to get round. Git
// says which commits the branches and the pull requests are at, and which
// of them are this repository's own, see Heads.
//
// The copy of the code it builds from is a folder of its own that can
// always be fetched again, in the user's caches, so a backup of the app's
// folder never carries it. Every build fetches one commit into it,
// shallow, and checks it out over what was there, so what make built
// before, ffmpeg, llama-server, the interface's packages and Go's cache, is
// built again only where it changed.
//
// A build here never passes through the update key. It is trusted because
// this Mac made it, from a commit git fetched over HTTPS from the
// repository, and that a branch of the repository holds.
package build

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/afero"

	"framefairy/internal/appbuild"
	"framefairy/updates"
)

// Runner starts a program in a folder with the environment given, and
// returns what it wrote to its output and its errors together. The app
// starts real programs, a test answers from a table.
type Runner interface {
	Run(ctx context.Context, dir string, env []string, program string, args ...string) ([]byte, error)
}

// Steps a build goes through, in order, which Builder.Step is told as each
// starts, so the page says what is happening.
const (
	StepFetch = "fetch"
	StepMake  = "make"
	// StepFirst is make on the first build, which makes everything.
	StepFirst = "first"
	StepStage = "stage"
)

// StagePrefix starts the name of every folder a build is staged in, beside
// the app. The step that puts a build in place takes only a folder named
// so, or one Wails' updater unpacked.
const StagePrefix = "framefairy-build-"

// The system's programs a build starts, each by its full path. A name
// alone is looked up on the search path, and a program of the same name put
// earlier on it would run in its place, with the app's rights. On a Mac git
// and make are Xcode's command line tools, and XcodeSelect says whether
// those are there.
const (
	gitProgram  = "/usr/bin/git"
	makeProgram = "/usr/bin/make"
	// niceProgram starts make below the work a person waits on.
	niceProgram = "/usr/bin/nice"
	XcodeSelect = "/usr/bin/xcode-select"
)

// Builder builds the app from a channel's newest commit.
type Builder struct {
	// Repo is the repository's address, updates.Repository in the app.
	Repo string
	// Dir is the copy of the code, made on the first build.
	Dir string
	// Beside is the folder a build is staged in, the one the app is in,
	// so it goes in by a rename.
	Beside string
	// Env is all the environment git and make run with, see Env.
	Env []string
	Run Runner
	Fs  afero.Fs
	// Move puts what is at one path at another, across volumes too.
	Move func(from, to string) error
	// Hold takes the copy for one build and says how to let go of it, or
	// ErrBusy when the programs of another still run in it: one the app
	// left behind when it crashed or was force quit goes on by itself, and
	// two builds in one folder mix. Nil holds nothing.
	Hold func() (letGo func(), err error)
	// Step is told each step as it starts. Nil tells nobody.
	Step func(step string)

	// One build at a time in the copy: a build that was stopped can take
	// a moment to end, and the next must not fetch under it.
	mu sync.Mutex
}

// Built is a build made here, staged beside the app.
type Built struct {
	// App is the staged bundle, in a folder of its own named StagePrefix
	// and more.
	App     string
	Version string
	Commit  string
	// First says the copy of the code was made for it, so make built
	// everything, ffmpeg and llama-server included, which takes many
	// minutes, and says nothing about how long the next takes.
	First bool
}

// DownloadedPath is where the build is staged, the way Wails' updater
// names the build it holds, so the app holds either the same way.
func (b Built) DownloadedPath() string { return b.App }

// Env is the environment a build runs with: where programs are looked
// for, and of the app's own only what a program needs to find its home
// and speak the language. A pull request's own build scripts run with it,
// so nothing else the app was started with is handed to them. git asks no
// password and reads no settings of the person, which could send it to
// another address or have it start another program.
//
// Go fetches the Go the commit's go.mod names, when the one on this Mac is
// older, the way it fetches the modules: from Go's own server, checked
// against Go's public list of checksums, and kept with them. The Makefile
// asks for none by itself, and a build would stop on every Mac whose
// Homebrew is behind go.mod.
func Env(own []string) []string {
	env := []string{
		"PATH=" + strings.Join(folders, ":"),
		"GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GOTOOLCHAIN=auto",
	}
	for _, kv := range own {
		name, _, _ := strings.Cut(kv, "=")
		switch name {
		case "HOME", "USER", "LOGNAME", "TMPDIR", "LANG", "LC_ALL", "LC_CTYPE":
			env = append(env, kv)
		}
	}
	return env
}

// folders are where a build's programs are, Homebrew's on Apple silicon
// and on Intel, Go's own installer's, and the system's. An app opened
// from Finder has only the system's on its path.
var (
	homebrew = []string{"/opt/homebrew/bin", "/usr/local/bin"}
	folders  = append(slices.Clone(homebrew), "/usr/local/go/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin")
)

// Heads is what git says of the repository now.
type Heads struct {
	// Main is main's newest commit.
	Main string
	// Pulls is the newest commit of every pull request git holds, by its
	// channel, closed ones too, since git does not say which are open.
	Pulls map[string]string
	// Ours is those whose newest commit is one a branch of this
	// repository is at. Only who may push to the repository puts a commit
	// there, so a fork's pull request is never among them, whatever it
	// holds, and it is asked again on every look and never remembered: a
	// fork's pull request could be at one of our commits for a moment and
	// at its own the next. One of ours can miss for the moments between a
	// push and GitHub moving the pull request after it.
	Ours map[string]bool
}

// Newest is the commit to build a channel from, or why there is none.
func (h Heads) Newest(channel string) (string, error) {
	if channel == "main" {
		if h.Main == "" {
			return "", errors.New("GitHub has no branch main")
		}
		return h.Main, nil
	}
	commit := h.Pulls[channel]
	switch {
	case commit == "":
		return "", fmt.Errorf("GitHub has no pull request %d", updates.PullNumber(channel))
	case !h.Ours[channel]:
		return "", ErrNotOurs
	}
	return commit, nil
}

// ErrNotOurs is a pull request whose newest commit no branch of this
// repository is at, so it is not built.
var ErrNotOurs = errors.New("the newest commit of the pull request is on no branch of this repository")

// Heads asks GitHub's git server for every branch and every pull request
// in one small answer, which it gives while Actions and the API do not.
func (b *Builder) Heads(ctx context.Context) (Heads, error) {
	// A server that takes the request and never answers kept Check waiting
	// for as long as a build may take.
	ctx, cancel := context.WithTimeout(ctx, headsWait)
	defer cancel()
	out, err := b.Run.Run(ctx, "", b.Env, gitProgram, "ls-remote", b.Repo, "refs/heads/*", "refs/pull/*/head")
	if err != nil {
		return Heads{}, fmt.Errorf("git could not ask GitHub for the newest commits: %w: %s", err, Last(out))
	}
	h := readHeads(out)
	if h.Main == "" {
		return Heads{}, errors.New("GitHub's git server named no branch main")
	}
	return h, nil
}

// headsWait is how long GitHub's git server has to name the commits, which
// it does in about a second.
const headsWait = 20 * time.Second

// fullCommit is a commit as git writes it whole.
var fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// readHeads reads what git ls-remote said, which GitHub's answer is: a
// line of a commit, a tab and a ref, for each ref.
func readHeads(out []byte) Heads {
	h := Heads{Pulls: map[string]string{}, Ours: map[string]bool{}}
	branches := map[string]bool{}
	for line := range strings.SplitSeq(string(out), "\n") {
		commit, ref, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok || !fullCommit.MatchString(commit) {
			continue
		}
		if strings.HasPrefix(ref, "refs/heads/") {
			branches[commit] = true
			if ref == "refs/heads/main" {
				h.Main = commit
			}
			continue
		}
		number, ok := strings.CutPrefix(ref, "refs/pull/")
		number, head := strings.CutSuffix(number, "/head")
		if n, err := strconv.Atoi(number); ok && head && err == nil {
			if channel := "pr-" + strconv.Itoa(n); updates.ValidChannel(channel) {
				h.Pulls[channel] = commit
			}
		}
	}
	for channel, commit := range h.Pulls {
		if branches[commit] {
			h.Ours[channel] = true
		}
	}
	return h
}

// Build fetches commit into the copy, builds the app from it with make,
// and stages the bundle beside the app. It is that commit and no other,
// the one Heads found, since that is the one known to be ours.
func (b *Builder) Build(ctx context.Context, channel, commit string) (Built, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !updates.ValidChannel(channel) {
		return Built{}, fmt.Errorf("%q is not a channel", channel)
	}
	if !fullCommit.MatchString(commit) {
		return Built{}, fmt.Errorf("%q is not a commit", commit)
	}
	if b.Hold != nil {
		letGo, err := b.Hold()
		if err != nil {
			return Built{}, err
		}
		defer letGo()
	}
	// Whether anything was ever built here, before the copy is made.
	before, _ := afero.DirExists(b.Fs, filepath.Join(b.Dir, ".build", "llama", "bin"))
	b.step(StepFetch)
	if err := b.fetch(ctx, commit); err != nil {
		return Built{}, err
	}
	doc, err := afero.ReadFile(b.Fs, filepath.Join(b.Dir, "engine", "doc.go"))
	if err != nil {
		return Built{}, fmt.Errorf("the commit has no engine/doc.go: %w", err)
	}
	engine, err := appbuild.EngineVersion(doc)
	if err != nil {
		return Built{}, err
	}
	version := updates.VersionOf(engine, channel, commit) + updates.HereSuffix

	if before {
		b.step(StepMake)
	} else {
		b.step(StepFirst)
	}
	// What the build before left goes first. make builds a file again
	// only when one it is made from is newer, and neither a version said
	// on its command line nor a file a commit took away is: the app came
	// out as the commit before, version and all. Go's own cache still
	// holds what did not change, so this costs the links and the interface.
	for _, old := range []string{"bin", filepath.Join(".build", "frames"), filepath.Join("cmd", "framefairy-app", "dist", "app")} {
		if err := b.Fs.RemoveAll(filepath.Join(b.Dir, old)); err != nil {
			return Built{}, fmt.Errorf("what the build before left could not be removed: %w", err)
		}
	}
	// The same channel and commit builds.yml stamps. The version says it
	// was made here. make installs with Homebrew only what Tools checks
	// is there, so here it never does.
	out, err := b.Run.Run(ctx, b.Dir, b.Env, niceProgram, "-n", "10", makeProgram, "app",
		"BUILD_VERSION="+version, "BUILD_CHANNEL="+channel, "BUILD_COMMIT="+commit[:12])
	if err != nil {
		return Built{}, fmt.Errorf("make stopped: %w: %s", err, Last(out))
	}

	b.step(StepStage)
	staged, err := b.stage()
	if err != nil {
		return Built{}, err
	}
	return Built{App: staged, Version: version, Commit: commit, First: !before}, nil
}

// fetch brings commit into the copy and checks it out over what was
// there. The copy is made on the first build: an empty repository, since
// one commit at a time is all a build needs. When git fails in a copy
// made before, and the build was not called off, the copy's .git is made
// again and the commit fetched once more. Whatever git left there that
// stops it, a lock clearLocks did not know of or a file a power cut cut
// short, then never stops every build after. What was checked out and
// what make built from it stay, so it costs one shallow fetch.
func (b *Builder) fetch(ctx context.Context, commit string) error {
	gitDir := filepath.Join(b.Dir, ".git")
	made, _ := afero.DirExists(b.Fs, gitDir)
	err := b.fetchInto(ctx, commit, made)
	if err == nil || !made || ctx.Err() != nil {
		return err
	}
	if rmErr := b.Fs.RemoveAll(gitDir); rmErr != nil {
		return err
	}
	return b.fetchInto(ctx, commit, false)
}

// fetchInto is one try of fetch, in the copy made before when made says
// so, or in one it makes.
func (b *Builder) fetchInto(ctx context.Context, commit string, made bool) error {
	// Git works in the copy's own .git and nowhere else. When that one is
	// broken, git looks for one in the folders above, and a home folder
	// kept in git would be checked out over and cleaned in its place.
	env := append(slices.Clone(b.Env), "GIT_CEILING_DIRECTORIES="+filepath.Dir(b.Dir))
	git := func(args ...string) ([]byte, error) {
		return b.Run.Run(ctx, b.Dir, env, gitProgram, args...)
	}
	if made {
		if err := b.clearLocks(); err != nil {
			return err
		}
	} else {
		if err := b.Fs.MkdirAll(b.Dir, 0o700); err != nil {
			return fmt.Errorf("the copy of the code could not be made: %w", err)
		}
		if out, err := git("init", "--quiet"); err != nil {
			return fmt.Errorf("the copy of the code could not be made: %w: %s", err, Last(out))
		}
	}
	// A fetch now and then tidies the copy with git gc, which by itself
	// goes on in the background, out of the build's process group and
	// past the end of the fetch, holding its locks. In the foreground it
	// ends with the fetch, or is stopped with the build.
	// One that brings not a byte for half a minute is given up.
	if out, err := git("-c", "gc.autoDetach=false", "-c", "maintenance.autoDetach=false",
		"-c", "http.lowSpeedLimit=1", "-c", "http.lowSpeedTime=30",
		"fetch", "--quiet", "--no-tags", "--depth=1", b.Repo, commit); err != nil {
		return fmt.Errorf("%w: %w: %s", ErrNotFetched, err, Last(out))
	}
	if out, err := git("checkout", "--quiet", "--force", "--detach", commit); err != nil {
		return fmt.Errorf("git could not check out the commit: %w: %s", err, Last(out))
	}
	// What another commit had and this one does not goes too. A checkout
	// takes away the files git knows of, and a copy whose .git was made
	// again knows none, so a Go file that was deleted was still built in.
	// What .gitignore names stays, llama-server and the packages.
	if out, err := git("clean", "--quiet", "-ffd"); err != nil {
		return fmt.Errorf("git could not tidy the copy: %w: %s", err, Last(out))
	}
	out, err := git("rev-parse", "HEAD")
	if got := string(bytes.TrimSpace(out)); err != nil || got != commit {
		return fmt.Errorf("git checked out %q and not %s: %w", Last(out), commit, errors.Join(err, errOther))
	}
	return nil
}

// ErrNotFetched is a commit that did not get here, the network's fault and
// not the commit's, so it is worth another try. A commit that came and did
// not build is not.
var ErrNotFetched = errors.New("git could not fetch the commit")

// ErrBusy is a copy another build still runs in. That build ends by itself,
// so it is worth another try.
var ErrBusy = errors.New("a build begun before still runs")

// errOther is a checkout of another commit than the one asked for.
var errOther = errors.New("it is another commit")

// clearLocks removes every lock a git that ended halfway left in the
// copy. Git takes a lock by making a file named for what it changes with
// .lock after, index.lock or shallow.lock, and stops on one that is there,
// whoever left it. A build that is stopped kills its git, and the lock it
// held stays: every build after stopped on it. Every git in the copy runs
// under mu and Hold, which are held here, gc included, see fetchInto, and
// one that was stopped was killed. Only files in .git are git's locks: a lock
// among the code checked out is the code's own.
func (b *Builder) clearLocks() error {
	var stale []string
	err := afero.Walk(b.Fs, filepath.Join(b.Dir, ".git"), func(path string, info fs.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() && strings.HasSuffix(info.Name(), ".lock") {
			stale = append(stale, path)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("the copy of the code could not be read: %w", err)
	}
	for _, path := range stale {
		if err := b.Fs.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("a lock git left in the copy of the code could not be removed: %w", err)
		}
	}
	return nil
}

// stage moves the bundle make built into a folder of its own beside the
// app.
func (b *Builder) stage() (string, error) {
	built := filepath.Join(b.Dir, "bin", appbuild.AppName)
	if ok, _ := afero.DirExists(b.Fs, built); !ok {
		return "", fmt.Errorf("make built no %s", appbuild.AppName)
	}
	dir, err := afero.TempDir(b.Fs, b.Beside, StagePrefix)
	if err != nil {
		return "", fmt.Errorf("there is no room beside the app for the build: %w", err)
	}
	app := filepath.Join(dir, appbuild.AppName)
	if err := b.Move(built, app); err != nil {
		_ = b.Fs.RemoveAll(dir)
		return "", fmt.Errorf("the build could not be put beside the app: %w", err)
	}
	return app, nil
}

func (b *Builder) step(s string) {
	if b.Step != nil {
		b.Step(s)
	}
}

// Last is the last line a program wrote that says something, which is
// where make and git say what went wrong, cut to a length a page shows.
func Last(out []byte) string {
	lines := strings.Split(strings.TrimSpace(strings.ToValidUTF8(string(out), "?")), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		// make's own last words only say that a target failed, and the
		// reason is the line before them. go run says no more of a program
		// that failed than how it ended.
		if line == "" || strings.HasPrefix(line, "make: ***") || strings.HasPrefix(line, "make[") || strings.HasPrefix(line, "exit status ") {
			continue
		}
		if r := []rune(line); len(r) > 300 {
			line = string(r[:300])
		}
		return line
	}
	return ""
}

// ErrNoTools is what Tools says when a program the build needs is not on
// this Mac.
var ErrNoTools = errors.New("a program the build needs is missing")

// Tools says whether the programs a build runs are there: git and make,
// and Go, Node with npm and Homebrew's Python, what scripts/tools.sh would
// otherwise install with Homebrew, so with them there make never starts it.
// The Python macOS brings is too old for what builds ffmpeg, so it does
// not count. Xcode's
// command line tools are the app's own question, since on a Mac git and
// make are stubs that only offer to install them when they are not there.
func (b *Builder) Tools() error {
	for _, program := range []string{gitProgram, makeProgram} {
		if !b.runnable(program) {
			return fmt.Errorf("%w: %s", ErrNoTools, program)
		}
	}
	for _, tool := range []struct {
		name string
		in   []string
	}{{"go", folders}, {"node", folders}, {"npm", folders}, {"python3", homebrew}} {
		if !slices.ContainsFunc(tool.in, func(dir string) bool { return b.runnable(filepath.Join(dir, tool.name)) }) {
			return fmt.Errorf("%w: %s", ErrNoTools, tool.name)
		}
	}
	return nil
}

// runnable says whether path is a file that may be run.
func (b *Builder) runnable(path string) bool {
	fi, err := b.Fs.Stat(path)
	return err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0
}
