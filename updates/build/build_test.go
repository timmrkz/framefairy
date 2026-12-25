package build

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/spf13/afero"

	"framefairy/internal/appbuild"
	"framefairy/updates"
)

const (
	repo   = "https://github.com/timmrkz/framefairy"
	commit = "3f2a9c1e5b7d9f0a1c2e4b6d8f0a2c4e6b8d0f1a"
	later  = "9999999e5b7d9f0a1c2e4b6d8f0a2c4e6b8d0f1a"
	dir    = "/caches/source"
	beside = "/Applications"
)

// fakeRun answers each program from what the test says, and plays what a
// real run leaves behind in the files: the copy git checks out and the
// bundle make builds.
type fakeRun struct {
	fs afero.Fs
	mu sync.Mutex
	// ran is every program started, its folder, name and arguments.
	ran []string
	// fail names a program whose run fails, with what it says.
	fail, said string
	// other is the commit git checks out whatever it was asked for.
	other string
	// killed makes the next fetch end the way a fetch killed halfway
	// does: its lock is left in the copy and it says why it ended.
	killed bool
	// lazy makes make build nothing where a bundle is there already, the
	// way the real one takes what it finds to be new.
	lazy bool
}

func (f *fakeRun) Run(_ context.Context, dir string, env []string, program string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	name := filepath.Base(program)
	if name == "nice" {
		name, args = filepath.Base(args[2]), args[3:]
	}
	for len(args) > 1 && args[0] == "-c" {
		args = args[2:]
	}
	f.ran = append(f.ran, strings.TrimSpace(dir+" "+name+" "+strings.Join(args, " ")))
	if name == f.fail || (len(args) > 0 && name+" "+args[0] == f.fail) {
		return []byte(f.said), errors.New("exit status 2")
	}
	in := func(parts ...string) string { return filepath.Join(append([]string{dir}, parts...)...) }
	switch {
	case name == "git" && args[0] == "init":
		return nil, f.fs.MkdirAll(in(".git"), 0o700)
	case name == "git" && args[0] == "fetch":
		// Git takes each lock by making its file, and stops on one that
		// is there, whoever left it.
		for _, lock := range []string{"shallow.lock", "index.lock", "refs/heads/main.lock"} {
			if ok, _ := afero.Exists(f.fs, in(".git", lock)); ok {
				return []byte("fatal: Unable to create '" + in(".git", lock) + "': File exists.\n"), errors.New("exit status 128")
			}
		}
		if ok, _ := afero.Exists(f.fs, in(".git", "objects", "cut-short")); ok {
			return []byte("error: object file is empty\nfatal: loose object is corrupt\n"), errors.New("exit status 128")
		}
		if f.killed {
			f.killed = false
			return nil, errors.Join(errors.New("signal: killed"), afero.WriteFile(f.fs, in(".git", "shallow.lock"), nil, 0o600))
		}
		return nil, nil
	case name == "git" && args[0] == "checkout":
		return nil, afero.WriteFile(f.fs, in("engine", "doc.go"), []byte("package engine\n\nconst Version = \"0.4.0\"\n"), 0o600)
	case name == "git" && args[0] == "rev-parse":
		if f.other != "" {
			return []byte(f.other + "\n"), nil
		}
		return []byte(f.fetched() + "\n"), nil
	case name == "make":
		app := in("bin", appbuild.AppName)
		if ok, _ := afero.DirExists(f.fs, app); ok && f.lazy {
			return []byte("make: Nothing to be done for 'app'.\n"), nil
		}
		return nil, errors.Join(
			f.fs.MkdirAll(in(".build", "llama", "bin"), 0o700),
			afero.WriteFile(f.fs, filepath.Join(app, "says"), []byte(args[1]), 0o600))
	}
	return nil, nil
}

// fetched is the commit asked for last. f.mu is held.
func (f *fakeRun) fetched() string {
	for _, r := range slices.Backward(f.ran) {
		if strings.Contains(r, " git fetch ") {
			return r[len(r)-40:]
		}
	}
	return ""
}

func builder(t *testing.T) (*Builder, *fakeRun, *[]string) {
	t.Helper()
	fs := afero.NewMemMapFs()
	if err := fs.MkdirAll(beside, 0o755); err != nil {
		t.Fatal(err)
	}
	run := &fakeRun{fs: fs}
	var steps []string
	return &Builder{Repo: repo, Dir: dir, Beside: beside, Env: Env(nil), Run: run, Fs: fs, Move: moveIn(fs),
		Step: func(s string) { steps = append(steps, s) }}, run, &steps
}

// moveIn renames a folder in fs file by file, since a folder renamed in
// afero's memory leaves its files behind.
func moveIn(fs afero.Fs) func(from, to string) error {
	return func(from, to string) error {
		data, err := afero.ReadFile(fs, filepath.Join(from, "says"))
		if err != nil {
			return err
		}
		return errors.Join(afero.WriteFile(fs, filepath.Join(to, "says"), data, 0o600), fs.RemoveAll(from))
	}
}

func (b *Builder) inCopy(t *testing.T, name string) {
	t.Helper()
	if err := afero.WriteFile(b.Fs, filepath.Join(b.Dir, name), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (b *Builder) has(name string) bool {
	ok, _ := afero.Exists(b.Fs, filepath.Join(b.Dir, name))
	return ok
}

func TestABuildFetchesMakesAndStagesBesideTheApp(t *testing.T) {
	b, run, steps := builder(t)
	got, err := b.Build(t.Context(), "pr-171", commit)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != "0.4.0-pr171.3f2a9c1-here" || got.Commit != commit || !got.First {
		t.Errorf("built %+v", got)
	}
	if filepath.Dir(filepath.Dir(got.App)) != beside || !strings.HasPrefix(filepath.Base(filepath.Dir(got.App)), StagePrefix) ||
		filepath.Base(got.App) != "Frame Fairy.app" || got.DownloadedPath() != got.App {
		t.Errorf("staged at %q", got.App)
	}
	if ok, _ := afero.DirExists(b.Fs, got.App); !ok {
		t.Errorf("nothing is at %s", got.App)
	}
	want := []string{
		dir + " git init --quiet",
		dir + " git fetch --quiet --no-tags --depth=1 " + repo + " " + commit,
		dir + " git checkout --quiet --force --detach " + commit,
		dir + " git clean --quiet -ffd",
		dir + " git rev-parse HEAD",
		dir + " make app BUILD_VERSION=0.4.0-pr171.3f2a9c1-here BUILD_CHANNEL=pr-171 BUILD_COMMIT=" + commit[:12],
	}
	if !slices.Equal(run.ran, want) {
		t.Errorf("ran\n%s\nwant\n%s", strings.Join(run.ran, "\n"), strings.Join(want, "\n"))
	}
	if !slices.Equal(*steps, []string{StepFetch, StepFirst, StepStage}) {
		t.Errorf("steps %q", *steps)
	}
}

// make takes a bundle that is there for new when only the version said on
// its command line changed, so the bundle of the build before is gone
// before make starts. The app was the commit before, under its old name.
func TestTheSecondBuildIsOfItsOwnCommitInTheSameCopy(t *testing.T) {
	b, run, _ := builder(t)
	run.lazy = true
	if _, err := b.Build(t.Context(), "main", commit); err != nil {
		t.Fatal(err)
	}
	// A build whose stage did not get through leaves its bundle in bin.
	if err := afero.WriteFile(b.Fs, filepath.Join(dir, "bin", appbuild.AppName, "says"), []byte("the build before"), 0o600); err != nil {
		t.Fatal(err)
	}
	b.inCopy(t, filepath.Join("cmd", "framefairy-app", "dist", "app", "index.html"))
	got, err := b.Build(t.Context(), "main", later)
	if err != nil {
		t.Fatal(err)
	}
	if says, _ := afero.ReadFile(b.Fs, filepath.Join(got.App, "says")); string(says) != "BUILD_VERSION=0.4.0-main.9999999-here" {
		t.Errorf("the second build is %q", says)
	}
	if b.has(filepath.Join("cmd", "framefairy-app", "dist", "app", "index.html")) {
		t.Error("the interface of the build before is still there for make to take")
	}
	if got.First {
		t.Error("the second build says it is the first")
	}
	if n := strings.Count(strings.Join(run.ran, "\n"), "git init"); n != 1 {
		t.Errorf("the copy was made %d times, want once", n)
	}
}

// A build called off mid-fetch by a pick of another channel has its git
// killed, which leaves shallow.lock in the copy, and every build after
// stopped on it, Try again too.
func TestALockAKilledGitLeftDoesNotStopTheNextBuild(t *testing.T) {
	b, run, _ := builder(t)
	if _, err := b.Build(t.Context(), "main", commit); err != nil {
		t.Fatal(err)
	}
	run.killed = true
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := b.Build(ctx, "main", commit); err == nil {
		t.Fatal("a fetch that was killed made a build")
	}
	if !b.has(".git/shallow.lock") {
		t.Fatal("the killed fetch left no lock, so this test proves nothing")
	}
	if _, err := b.Build(t.Context(), "pr-171", commit); err != nil {
		t.Fatalf("the build after a killed fetch: %v", err)
	}
	if n := strings.Count(strings.Join(run.ran, "\n"), "git init"); n != 1 {
		t.Errorf("the copy was made %d times, want once", n)
	}
}

// Every lock git leaves is cleared, wherever in the copy's .git it is,
// and nothing else there is touched.
func TestOnlyGitsLocksAreCleared(t *testing.T) {
	b, _, _ := builder(t)
	if _, err := b.Build(t.Context(), "main", commit); err != nil {
		t.Fatal(err)
	}
	locks := []string{".git/index.lock", ".git/shallow.lock", ".git/refs/heads/main.lock", ".git/objects/info/commit-graph.lock"}
	// A lock among the code checked out is the code's own.
	kept := []string{".git/config", ".git/shallow", ".git/refs/heads/main", ".git/objects/pack/pack-1.pack", "vendored/other.lock"}
	for _, name := range append(slices.Clone(locks), kept...) {
		b.inCopy(t, name)
	}
	if _, err := b.Build(t.Context(), "main", commit); err != nil {
		t.Fatalf("the build with locks left in the copy: %v", err)
	}
	for _, name := range locks {
		if b.has(name) {
			t.Errorf("%s is still there", name)
		}
	}
	for _, name := range kept {
		if !b.has(name) {
			t.Errorf("%s was removed", name)
		}
	}
}

// A copy git cannot fetch into, here one with an object a power cut left
// empty, is made again. A build that was called off says nothing about
// the copy, which stays.
func TestACopyGitFailsInIsMadeAgain(t *testing.T) {
	for _, calledOff := range []bool{false, true} {
		b, run, _ := builder(t)
		if _, err := b.Build(t.Context(), "main", commit); err != nil {
			t.Fatal(err)
		}
		b.inCopy(t, ".git/objects/cut-short")
		b.inCopy(t, "node_modules/kept")
		ctx, cancel := context.WithCancel(t.Context())
		if calledOff {
			cancel()
		}
		run.ran = nil
		_, err := b.Build(ctx, "main", commit)
		cancel()
		if (err != nil) != calledOff {
			t.Errorf("called off %v: %v", calledOff, err)
		}
		if again := slices.Contains(run.ran, dir+" git init --quiet"); again == calledOff {
			t.Errorf("called off %v: the copy was made again: %v", calledOff, again)
		}
		if !b.has("node_modules/kept") {
			t.Error("what make built went with the copy's .git")
		}
	}
}

// Only the commit found to be ours is built. A git that comes back with
// another one is no build.
func TestACheckoutOfAnotherCommitIsNotBuilt(t *testing.T) {
	b, run, _ := builder(t)
	run.other = later
	if got, err := b.Build(t.Context(), "main", commit); !errors.Is(err, errOther) {
		t.Errorf("built %+v, %v", got, err)
	}
	if strings.Contains(strings.Join(run.ran, "\n"), " make ") {
		t.Error("make ran on another commit")
	}
}

func TestABuildThatFailsSaysWhatTheProgramSaid(t *testing.T) {
	for program, said := range map[string]string{
		"git fetch": "fatal: unable to access 'https://github.com/': Could not resolve host: github.com\n",
		"make":      "src/lib/runs.ts(214,7): error TS2322: Type 'string' is not assignable to type 'number'.\nmake: *** [interface] Error 2\n",
	} {
		b, run, _ := builder(t)
		run.fail, run.said = program, said
		_, err := b.Build(t.Context(), "pr-171", commit)
		first, _, _ := strings.Cut(said, "\n")
		if err == nil || !strings.Contains(err.Error(), first) {
			t.Errorf("%s: the error %v does not say %q", program, err, first)
		}
		if dirs, _ := afero.ReadDir(b.Fs, beside); len(dirs) != 0 {
			t.Errorf("%s: a failed build left %d folders beside the app", program, len(dirs))
		}
	}
}

// Only a fetch that failed is the network's fault, which the app tries
// again by itself. A commit that came and did not build is not, nor is a
// copy that could not be made.
func TestOnlyAFetchThatFailedIsWorthAnotherTry(t *testing.T) {
	for program, want := range map[string]bool{"git fetch": true, "git init": false, "git checkout": false, "git clean": false, "make": false} {
		b, run, _ := builder(t)
		run.fail, run.said = program, "fatal: early EOF\n"
		_, err := b.Build(t.Context(), "main", commit)
		if err == nil || errors.Is(err, ErrNotFetched) != want || !strings.Contains(err.Error(), "early EOF") {
			t.Errorf("%s failing says %v, want worth another try %v", program, err, want)
		}
	}
}

// While programs of a build before still run in the copy, nothing is
// started in it, not even git, and the copy is let go of once a build has
// ended, well or not.
func TestABuildLeavesACopyThatIsHeldAlone(t *testing.T) {
	b, run, _ := builder(t)
	held := 0
	b.Hold = func() (func(), error) { return nil, ErrBusy }
	if _, err := b.Build(t.Context(), "main", commit); !errors.Is(err, ErrBusy) || len(run.ran) != 0 {
		t.Errorf("a copy that is held: %v, ran %q", err, run.ran)
	}
	b.Hold = func() (func(), error) { held++; return func() { held-- }, nil }
	if _, err := b.Build(t.Context(), "main", commit); err != nil || held != 0 {
		t.Errorf("a copy that is free: %v, held %d times after", err, held)
	}
	run.fail = "make"
	if _, err := b.Build(t.Context(), "main", later); err == nil || held != 0 {
		t.Errorf("a build that fails: %v, held %d times after", err, held)
	}
}

// A git server that takes the request and never answers is given up, so
// Check never waits on it for as long as a build may take.
func TestAGitServerThatNeverAnswersIsGivenUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &Builder{Repo: repo, Run: silent{}}
		if _, err := b.Heads(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("a server that never answers says %v", err)
		}
	})
}

// silent is a program that runs until it is stopped.
type silent struct{}

func (silent) Run(ctx context.Context, _ string, _ []string, _ string, _ ...string) ([]byte, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestABuildIsOfACommitOnly(t *testing.T) {
	b, run, _ := builder(t)
	for _, bad := range []string{"", "3f2a9c1", "--upload-pack=x", strings.Repeat("g", 40)} {
		if _, err := b.Build(t.Context(), "main", bad); err == nil {
			t.Errorf("Build took %q as a commit", bad)
		}
	}
	if _, err := b.Build(t.Context(), "pr-1/../x", commit); err == nil {
		t.Error("Build took a channel that is none")
	}
	if len(run.ran) != 0 {
		t.Errorf("ran %q for nothing that is a build", run.ran)
	}
}

type runFunc func(program string, args ...string) ([]byte, error)

func (f runFunc) Run(_ context.Context, _ string, _ []string, program string, args ...string) ([]byte, error) {
	return f(program, args...)
}

// Git's server names every pull request there ever was, forks' too, so
// only one whose newest commit a branch of the repository is at is built.
// A fork's pull request may name any commit it likes, and is never at a
// branch's unless it holds just what the branch does.
func TestOnlyAPullRequestOnABranchOfOursIsBuilt(t *testing.T) {
	const fork = "0f0f0f0e5b7d9f0a1c2e4b6d8f0a2c4e6b8d0f1a"
	b, _, _ := builder(t)
	var asked []string
	b.Run = runFunc(func(program string, args ...string) ([]byte, error) {
		asked = append([]string{program}, args...)
		return []byte(commit + "\trefs/heads/main\n" + later + "\trefs/heads/some/branch\n" +
			later + "\trefs/pull/171/head\n" + fork + "\trefs/pull/172/head\n" +
			"nonsense\n" + "abc\trefs/pull/173/head\n" + fork + "\trefs/pull/171/merge\n"), nil
	})
	h, err := b.Heads(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{gitProgram, "ls-remote", repo, "refs/heads/*", "refs/pull/*/head"}; !slices.Equal(asked, want) {
		t.Errorf("asked %q", asked)
	}
	for channel, want := range map[string]string{"main": commit, "pr-171": later} {
		if got, err := h.Newest(channel); got != want || err != nil {
			t.Errorf("%s is at %q, %v", channel, got, err)
		}
	}
	if got, err := h.Newest("pr-172"); got != "" || !errors.Is(err, ErrNotOurs) {
		t.Errorf("a fork's pull request is built from %q, %v", got, err)
	}
	if got, err := h.Newest("pr-173"); got != "" || err == nil {
		t.Errorf("a pull request git does not name is built from %q", got)
	}

	b.Run = runFunc(func(string, ...string) ([]byte, error) { return []byte("nonsense\n"), nil })
	if _, err := b.Heads(t.Context()); err == nil {
		t.Error("an answer without main was taken")
	}
	b.Run = runFunc(func(string, ...string) ([]byte, error) {
		return []byte("fatal: no network\n"), errors.New("exit status 128")
	})
	if _, err := b.Heads(t.Context()); err == nil || !strings.Contains(err.Error(), "no network") {
		t.Errorf("git failing says %v", err)
	}
}

// A pull request's own build scripts run here, so nothing the app was
// started with goes to them but what a program needs to run at all, and
// git takes no setting that could send it elsewhere.
func TestABuildIsHandedNothingOfTheAppsOwn(t *testing.T) {
	env := Env([]string{"HOME=/Users/someone", "LANG=de_DE.UTF-8", "EXA_API_KEY=secret", "GIT_SSH_COMMAND=evil", "PATH=/evil", "DYLD_INSERT_LIBRARIES=/evil"})
	all := strings.Join(env, "\n")
	for _, bad := range []string{"secret", "evil"} {
		if strings.Contains(all, bad) {
			t.Errorf("the environment holds %q:\n%s", bad, all)
		}
	}
	for _, want := range []string{"HOME=/Users/someone", "LANG=de_DE.UTF-8", "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"} {
		if !slices.Contains(env, want) {
			t.Errorf("the environment has no %s", want)
		}
	}
}

// go.mod names Go to the patch, and a Mac has the one Homebrew brought
// some day. make asks Go for no other than that one, GOTOOLCHAIN=local, so
// a build stopped at once on a Mac a patch behind. make takes the word of
// the environment, so every commit there is builds, its Makefile as it was.
func TestABuildFetchesTheGoItsCommitNames(t *testing.T) {
	var said []string
	for _, kv := range Env([]string{"GOTOOLCHAIN=local"}) {
		if v, ok := strings.CutPrefix(kv, "GOTOOLCHAIN="); ok {
			said = append(said, v)
		}
	}
	if !slices.Equal(said, []string{"auto"}) {
		t.Errorf("GOTOOLCHAIN is said as %q, want auto once", said)
	}
}

func TestLastIsTheLineThatSaysWhy(t *testing.T) {
	for out, want := range map[string]string{
		"":                             "",
		"one\ntwo\n":                   "two",
		"why\nmake: *** [app] Error 2": "why",
		"why\nexit status 1\nmake: *** [toolchain] Error 1": "why",
		"why\nmake[1]: Leaving\n\n":                         "why",
		strings.Repeat("x", 400):                            strings.Repeat("x", 300),
	} {
		if got := Last([]byte(out)); got != want {
			t.Errorf("Last(%q) = %q, want %q", out, got, want)
		}
	}
}

func TestToolsNamesTheProgramMissing(t *testing.T) {
	b, _, _ := builder(t)
	put := func(path string, mode os.FileMode) {
		t.Helper()
		if err := afero.WriteFile(b.Fs, path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := b.Fs.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{gitProgram, makeProgram, "/opt/homebrew/bin/go", "/opt/homebrew/bin/node", "/usr/bin/python3"} {
		put(path, 0o755)
	}
	if err := b.Tools(); !errors.Is(err, ErrNoTools) || !strings.HasSuffix(err.Error(), ": npm") {
		t.Fatalf("Tools = %v, want npm missing", err)
	}
	put("/usr/bin/npm", 0o644)
	if err := b.Tools(); err == nil {
		t.Error("a file that is no program was taken for npm")
	}
	put("/usr/bin/npm", 0o755)
	if err := b.Tools(); !errors.Is(err, ErrNoTools) || !strings.HasSuffix(err.Error(), ": python3") {
		t.Errorf("Tools = %v, want macOS's own Python not to count", err)
	}
	put("/usr/local/bin/python3", 0o755)
	if err := b.Tools(); err != nil {
		t.Errorf("Tools = %v with every program there", err)
	}
}

// What git ls-remote says is GitHub's answer, read by code made for it:
// whatever it holds, every commit read is a whole one of a channel, only
// one a branch is at is ours, and nothing panics.
func FuzzReadHeads(f *testing.F) {
	f.Add([]byte(commit + "\trefs/heads/main\n" + commit + "\trefs/pull/7/head\n"))
	f.Add([]byte(commit + "\trefs/pull/007/head\r\n\n" + commit + "\trefs/heads/main"))
	f.Add([]byte("zz\trefs/heads/main\n\t\n"))
	f.Fuzz(func(t *testing.T, out []byte) {
		h := readHeads(out)
		if h.Main != "" && !fullCommit.MatchString(h.Main) {
			t.Errorf("main is at %q", h.Main)
		}
		for channel, at := range h.Pulls {
			if !fullCommit.MatchString(at) || !updates.ValidChannel(channel) {
				t.Errorf("%q is at %q", channel, at)
			}
		}
		for channel := range h.Ours {
			if h.Pulls[channel] == "" || !strings.Contains(string(out), h.Pulls[channel]+"\trefs/heads/") {
				t.Errorf("%q is taken for ours", channel)
			}
		}
	})
}
