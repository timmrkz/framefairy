package workflows

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"gopkg.in/yaml.v3"

	"framefairy/internal/appbuild"
)

// The files GitHub runs: every workflow and the setup the CI jobs share.
//
// On the real disk: what is read is the repository's own workflows.
func actionFiles(t *testing.T) []string {
	t.Helper()
	root := filepath.Join("..", "..", ".github")
	found, err := gitHubRuns(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	files := make([]string, len(found))
	for i, f := range found {
		files[i] = filepath.Join(root, filepath.FromSlash(f))
	}
	return files
}

// gitHubRuns lists what GitHub runs in a .github folder, a workflow or a
// composite action, each named either way GitHub reads it, .yml or .yaml.
func gitHubRuns(github fs.FS) ([]string, error) {
	var files []string
	for _, glob := range []string{"workflows/*.yml", "workflows/*.yaml", "actions/*/action.yml", "actions/*/action.yaml"} {
		found, err := fs.Glob(github, glob)
		if err != nil {
			return nil, err
		}
		files = append(files, found...)
	}
	if !slices.ContainsFunc(files, func(f string) bool { return strings.HasPrefix(f, "workflows/") }) {
		return nil, errors.New("found no workflow in .github/workflows")
	}
	return files, nil
}

// A composite action named action.yaml is run by GitHub as one named
// action.yml is, so every rule reads it too.
func TestEveryNameGitHubRunsIsRead(t *testing.T) {
	t.Parallel()
	github := fstest.MapFS{
		"workflows/ci.yml":               {},
		"workflows/nightly.yaml":         {},
		"actions/prepare/action.yml":     {},
		"actions/setup/action.yaml":      {},
		"actions/setup/README.md":        {},
		"actions/setup/inner/action.yml": {},
		"workflows/notes.txt":            {},
	}
	got, err := gitHubRuns(github)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	want := []string{"actions/prepare/action.yml", "actions/setup/action.yaml", "workflows/ci.yml", "workflows/nightly.yaml"}
	if !slices.Equal(got, want) {
		t.Errorf("read %q, want %q", got, want)
	}
	if _, err := gitHubRuns(fstest.MapFS{"actions/prepare/action.yml": {}}); err == nil {
		t.Error("a .github folder with no workflow passed")
	}
}

// Every workflow reads as YAML. Most of them run only on main, at night or
// by hand, so a broken one would otherwise be seen only after the merge.
//
// On the real disk: what is read is the repository's own workflows.
func TestEveryWorkflowReads(t *testing.T) {
	t.Parallel()
	for _, f := range actionFiles(t) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := yaml.Unmarshal(b, &doc); err != nil {
			t.Errorf("%s does not read as YAML: %v", filepath.Base(f), err)
			continue
		}
		if doc["jobs"] == nil && doc["runs"] == nil {
			t.Errorf("%s has no jobs", filepath.Base(f))
		}
	}
}

var (
	uses = regexp.MustCompile(`^\s*-?\s*uses:\s*(\S+)(.*)$`)
	// A commit, and its full version beside it, the way Dependabot moves
	// the two together.
	pinned    = regexp.MustCompile(`^[\w.-]+/[\w./-]+@[0-9a-f]{40}$`)
	versioned = regexp.MustCompile(`^\s+# v\d+\.\d+\.\d+\s*$`)
)

// Every action is pinned to a commit, with its full version in the comment
// beside it: a tag can be moved to other code, a commit cannot. Ours, by
// their path, are the exception.
//
// On the real disk: what is read is the repository's own workflows.
func TestEveryActionIsPinned(t *testing.T) {
	t.Parallel()
	for _, f := range actionFiles(t) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			m := uses.FindStringSubmatch(line)
			if m == nil || strings.HasPrefix(m[1], "./") || strings.HasPrefix(m[1], "docker://") {
				continue
			}
			if !pinned.MatchString(m[1]) || !versioned.MatchString(m[2]) {
				t.Errorf("%s:%d: pin %s to a commit and name its full version, like @<commit> # v7.0.2", filepath.Base(f), i+1, strings.TrimSpace(line))
			}
		}
	}
}

// Node is pinned once, in the CI image's FROM node: line, which
// Dependabot moves within its major, and every job takes it from there
// through .github/actions/node. .node-version was a second pin before,
// which Dependabot cannot move, so it held the image's back too.
// scripts/cloud-setup.sh keeps a version of its own, with its sum, of the
// same major, so a cloud session tests the interface with the Node CI does.
//
// On the real disk: what is read is the repository's own files.
func TestNodeIsPinnedOnce(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")
	if _, err := os.Stat(filepath.Join(root, ".node-version")); err == nil {
		t.Error(".node-version is back, a second pin of Node beside the CI image's, which Dependabot cannot move")
	}
	docker, err := os.ReadFile(filepath.Join(root, "docker", "ci", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^FROM node:((\d+)\.\d+\.\d+)-\S+@sha256:[0-9a-f]{64} `).FindSubmatch(docker)
	if m == nil {
		t.Fatal("docker/ci/Dockerfile has no FROM node:X.Y.Z-...@sha256: line, the one pin of Node")
	}
	major := string(m[2])
	setup, err := os.ReadFile(filepath.Join(root, "scripts", "cloud-setup.sh"))
	if err != nil {
		t.Fatal(err)
	}
	cloud := "none"
	if m := regexp.MustCompile(`(?m)^NODE_VERSION=(\d+)\.`).FindSubmatch(setup); m != nil {
		cloud = string(m[1])
	}
	if cloud != major {
		t.Errorf("scripts/cloud-setup.sh installs Node %s, and the CI image pins Node %s: raise it to that major, with its sum", cloud, major)
	}
	for _, f := range actionFiles(t) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(filepath.Dir(f)) == "node" {
			continue
		}
		if regexp.MustCompile(`actions/setup-node@`).Match(b) {
			t.Errorf("%s sets up Node itself: take it from ./.github/actions/node, which reads the one pin", filepath.Base(f))
		}
	}
	var node struct {
		Runs struct {
			Steps []struct {
				Uses string         `yaml:"uses"`
				With map[string]any `yaml:"with"`
			} `yaml:"steps"`
		} `yaml:"runs"`
	}
	readYAML(t, filepath.Join(root, ".github", "actions", "node", "action.yml"), &node)
	setups := 0
	for _, s := range node.Runs.Steps {
		if !strings.HasPrefix(s.Uses, "actions/setup-node@") {
			continue
		}
		setups++
		if v := fmt.Sprint(s.With["node-version"]); v != "${{ steps.pinned.outputs.version }}" {
			t.Errorf(".github/actions/node sets up Node %s, not the version its step pinned reads from the CI image", v)
		}
	}
	if setups != 1 {
		t.Errorf(".github/actions/node sets up Node %d times, want once", setups)
	}
}

// The CI image brings the Go that go.mod names, so a job in it downloads
// none. .github/actions/prepare takes the image's Go only when it is that
// version, so an image moved on to the next Go without go.mod, which
// Dependabot proposes, would quietly bring back setup-go's download to
// every job.
//
// On the real disk: what is read is the repository's own go.mod and CI image.
func TestTheCIImageBringsTheGoOfGoMod(t *testing.T) {
	t.Parallel()
	mod, err := os.ReadFile(filepath.Join("..", "..", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	want := "none"
	if m := regexp.MustCompile(`(?m)^go (\d+\.\d+)`).FindSubmatch(mod); m != nil {
		want = string(m[1])
	}
	docker, err := os.ReadFile(filepath.Join("..", "..", "docker", "ci", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	image := "none"
	if m := regexp.MustCompile(`(?m)^FROM golang:(\d+\.\d+)[.-]`).FindSubmatch(docker); m != nil {
		image = string(m[1])
	}
	if image != want {
		t.Errorf("the CI image brings Go %s, and go.mod names %s", image, want)
	}
}

// Every job builds with the Go the CI image pins, the one Dependabot
// raises. go.mod names only 1.27, and setup-go reading it took whatever
// patch release of 1.27 the runner had, older than the image's, so
// govulncheck scanned and the release tool was built with a Go that
// still had holes the image's had not.
//
// On the real disk: what is read is the repository's own workflows.
func TestEveryJobTakesTheGoOfTheCIImage(t *testing.T) {
	t.Parallel()
	for _, f := range actionFiles(t) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if regexp.MustCompile(`^\s*go-version-file:`).MatchString(line) {
				t.Errorf("%s:%d: setup-go takes its Go from a file, not the one the CI image pins: use .github/actions/prepare, or read the FROM golang: line of docker/ci/Dockerfile the way it does", f, i+1)
			}
		}
	}
}

// The CI image carries the checkers at the versions the Makefile and
// security.yml need, and CI refuses to fetch one the image lacks. So a
// version raised in one place and not the other turns the lint red on the
// pull request that raises it, here, rather than after the merge.
//
// On the real disk: what is read is the repository's own Makefile, CI
// image and workflow.
func TestTheCIImageCarriesTheCheckersCIRuns(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")
	file := func(name ...string) string {
		b, err := os.ReadFile(filepath.Join(append([]string{root}, name...)...))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	docker := file("docker", "ci", "Dockerfile")
	carries := map[string]string{}
	for _, m := range regexp.MustCompile(`/opt/ci-tools/([a-z-]+)-(\d+\.\d+\.\d+)/`).FindAllStringSubmatch(docker, -1) {
		carries[m[1]] = m[2]
	}
	if !regexp.MustCompile(`(?m)^ENV FRAMEFAIRY_CI_TOOLS=/opt/ci-tools$`).MatchString(docker) {
		t.Error("the CI image does not say where its checkers are, ENV FRAMEFAIRY_CI_TOOLS=/opt/ci-tools")
	}
	makefile := file("Makefile")
	security := file(".github", "workflows", "security.yml")
	find := func(text, pattern string) string {
		if m := regexp.MustCompile(pattern).FindStringSubmatch(text); m != nil {
			return m[1]
		}
		return "none"
	}
	for _, need := range []struct{ tool, where, version string }{
		{"golangci-lint", "the Makefile", find(makefile, `(?m)^GOLANGCI_LINT_VERSION := (\S+)$`)},
		{"zizmor", "the Makefile", find(makefile, `(?m)^ZIZMOR_VERSION := (\S+)$`)},
		{"osv-scanner", "security.yml", find(security, `osv-scanner-(\d+\.\d+\.\d+)/osv-scanner`)},
	} {
		if got, ok := carries[need.tool]; !ok || got != need.version {
			if !ok {
				got = "none"
			}
			t.Errorf("%s needs %s %s, and the CI image carries %s", need.where, need.tool, need.version, got)
		}
	}
}

// The CI image carries the archive of the speech library that carry.go
// pins for Linux, of the version go.mod names, with the same sum. The
// build takes it from the image and fetches none, see fromImage in
// internal/appbuild, so a version or a sum raised in one place and not
// the other turns the lint red on the pull request that raises it,
// rather than the build after the merge.
//
// On the real disk: what is read is the repository's own go.mod, CI
// image and build step.
func TestTheCIImageCarriesTheSpeechLibraryTheBuildPins(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")
	file := func(name ...string) string {
		b, err := os.ReadFile(filepath.Join(append([]string{root}, name...)...))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	find := func(text, pattern string) string {
		if m := regexp.MustCompile(pattern).FindStringSubmatch(text); m != nil {
			return m[1]
		}
		return "none"
	}
	version := find(file("go.mod"), `(?m)^\s*github\.com/k2-fsa/sherpa-onnx-go-linux/v2 (v\S+)`)
	sum := find(file("internal", "appbuild", "carry.go"), `"linux/amd64":\s*\{"linux-x64",\s*"([0-9a-f]{64})"`)
	if version == "none" || sum == "none" {
		t.Fatalf("go.mod names the speech module's version %s and carry.go pins the sum %s for Linux: read neither, this test compares nothing", version, sum)
	}
	name := "sherpa-onnx-" + version + "-linux-x64-shared-no-tts-lib.tar.bz2"
	docker := file("docker", "ci", "Dockerfile")
	carried := find(docker, `(?m)^\s*fetch `+regexp.QuoteMeta(name)+` \S+ \\\n\s*([0-9a-f]{64})`)
	if carried != sum {
		t.Errorf("carry.go pins %s for %s, and the CI image carries it with the sum %s", sum, name, carried)
	}
	if !strings.Contains(docker, "/opt/ci-tools/"+name) {
		t.Errorf("the CI image does not keep %s in /opt/ci-tools, where the build looks", name)
	}
}

// buildsPrograms is a make command that builds the programs, and with
// them carries the speech library beside them: make alone, all, app or
// outside.
var buildsPrograms = regexp.MustCompile(`(?m)^\s*make(\s+(all|app|outside)\b|\s*$|\s+[A-Z_]+=)`)

// A Mac job that builds the programs asks the shared setup for the
// archive of the speech library they carry. A Mac runs in no image, and
// without the archive in the Actions cache the build fetched it from
// GitHub's release pages on every run, so a download that failed failed
// a pull request for nothing in it.
//
// On the real disk: what is read is the repository's own workflows.
func TestAMacBuildFindsTheSpeechLibraryInTheCache(t *testing.T) {
	t.Parallel()
	builds := 0
	for _, f := range actionFiles(t) {
		if !strings.Contains(filepath.ToSlash(f), "/workflows/") {
			continue
		}
		var wf struct {
			Jobs map[string]struct {
				RunsOn any         `yaml:"runs-on"`
				Steps  []cacheStep `yaml:"steps"`
			} `yaml:"jobs"`
		}
		readYAML(t, f, &wf)
		for name, j := range wf.Jobs {
			if !strings.Contains(fmt.Sprint(j.RunsOn), "macos") {
				continue
			}
			build, asks := false, false
			for _, s := range j.Steps {
				build = build || buildsPrograms.MatchString(s.Run)
				asks = asks || (s.Uses == "./.github/actions/prepare" && fmt.Sprint(s.With["speech"]) == "true")
			}
			if build {
				builds++
				if !asks {
					t.Errorf("%s %s builds the programs on a Mac and does not ask ./.github/actions/prepare for speech: true, so it downloads the speech library on every run", filepath.Base(f), name)
				}
			}
		}
	}
	if builds == 0 {
		t.Error("no Mac job builds the programs, so this test checks nothing: has the make command changed?")
	}
}

// read is a path a Go test names to read a file of the interface or the
// docs, relative to the repository's root however many ../ lead there.
var read = regexp.MustCompile(`"(?:\.\./)*((?:frontend|docs)/[^"]+)"`)

// A pull request starts the Go tests only when it changes Go, by the
// filters of the job changes in ci.yml, and Go is no file of frontend/
// and none of the docs. So a Go test that reads one would not run on the
// pull request that changes it, and main would find out after the merge.
// Every file of the interface a Go test reads is in the filter goread,
// beside go, and only the tests that make lint runs read the docs, since
// make lint runs on every pull request. The walks, which read
// frontend/preview, start on a change to the interface.
//
// On the real disk: what is read is the repository's own tests and CI.
func TestWhatAGoTestReadsStartsIt(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")
	b, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var ci struct {
		Jobs map[string]struct {
			Steps []struct {
				ID   string            `yaml:"id"`
				With map[string]string `yaml:"with"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(b, &ci); err != nil {
		t.Fatal(err)
	}
	var filters map[string][]string
	for _, s := range ci.Jobs["changes"].Steps {
		if s.ID == "filter" {
			if err := yaml.Unmarshal([]byte(s.With["filters"]), &filters); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(filters["goread"]) == 0 {
		t.Fatal("ci.yml's job changes has no filter goread, so this test reads it wrong")
	}
	starts := func(file string) bool {
		for _, p := range filters["goread"] {
			for _, glob := range braces(p) {
				if ok, _ := path.Match(glob, file); ok {
					return true
				}
			}
		}
		return false
	}
	lint := map[string]bool{"internal/workflows": true, "internal/naming": true}
	found := 0
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) && p != root {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		pkg := filepath.ToSlash(filepath.Dir(rel))
		for _, m := range read.FindAllStringSubmatch(string(src), -1) {
			file := m[1]
			found++
			switch {
			case lint[pkg], strings.HasPrefix(file, "frontend/preview/"):
			case strings.HasPrefix(file, "docs/"):
				t.Errorf("%s reads %s, and a pull request of the docs starts no Go test: read it in a test make lint runs, LINTPKGS", rel, file)
			case !starts(file):
				t.Errorf("%s reads %s, which ci.yml's filter goread leaves out: a pull request that changes it starts no Go test. Add it there", rel, file)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if found == 0 {
		t.Fatal("no Go test reads a file of the interface, so this test reads them wrong")
	}
}

// The speech model is downloaded from one address everywhere: by the app,
// by hand after the install guide, and by the speech benchmark, which would
// otherwise measure another model than the one the app runs.
//
// On the real disk: what is read is the repository's own files.
func TestTheSpeechModelHasOneAddress(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile(filepath.Join("..", "..", "engine", "speech.go"))
	if err != nil {
		t.Fatal(err)
	}
	from := regexp.MustCompile(`From:\s+"(https://[^"]+)"`).FindAllStringSubmatch(string(src), -1)
	if len(from) == 0 {
		t.Fatal("engine/speech.go names no address, so this test reads it wrong")
	}
	for _, file := range []string{"docs/INSTALL.md", ".github/workflows/speechbench.yml"} {
		b, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), from[0][1]+"/{") {
			t.Errorf("%s does not download the speech model from the app's address, %s", file, from[0][1])
		}
	}
}

// braces spells out a glob's one {a,b} the way the filter reads it.
func braces(glob string) []string {
	i, j := strings.Index(glob, "{"), strings.Index(glob, "}")
	if i < 0 || j < i {
		return []string{glob}
	}
	var out []string
	for _, alt := range strings.Split(glob[i+1:j], ",") {
		out = append(out, glob[:i]+alt+glob[j+1:])
	}
	return out
}

// No workflow runs on pull_request_target, and conflicts.yml hears every
// push from main's own copy of it. pull_request_target runs main's
// workflow for a stranger's pull request with a token that writes, so one
// step that reads the pull request's code hands that token over, which is
// why GitHub blocks it in a public repository. pull_request runs on no
// pull request that conflicts. So conflicts.yml runs on a push to main,
// and on a push to any other branch through builds.yml, whose start GitHub
// reports to main's copy. A push to a branch must not start it directly,
// because then the branch's own copy, code nobody has reviewed, would get
// the token that comments.
//
// On the real disk: what is read is the repository's own workflows.
func TestNoPullRequestTarget(t *testing.T) {
	t.Parallel()
	names := map[string]string{}
	seen, waitsOn := false, ""
	for _, f := range actionFiles(t) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(f)
		var wf struct {
			Name string `yaml:"name"`
			On   any    `yaml:"on"`
		}
		if err := yaml.Unmarshal(b, &wf); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		names[name] = wf.Name
		// The events are a word, a list or a map.
		events := map[string]any{}
		switch on := wf.On.(type) {
		case string:
			events[on] = nil
		case []any:
			for _, e := range on {
				events[fmt.Sprint(e)] = nil
			}
		case map[string]any:
			events = on
		}
		if _, ok := events["pull_request_target"]; ok {
			t.Errorf("%s runs on pull_request_target, which hands a token that writes to a stranger's pull request: use pull_request, or workflow_run as conflicts.yml does", name)
		}
		if name != "conflicts.yml" {
			continue
		}
		seen = true
		push, _ := events["push"].(map[string]any)
		if b, _ := push["branches"].([]any); len(push) != 1 || len(b) != 1 || b[0] != "main" {
			t.Errorf("%s runs on a push to %v, where only main may start it: a branch's own copy would get the token that comments", name, events["push"])
		}
		run, _ := events["workflow_run"].(map[string]any)
		builds, _ := run["workflows"].([]any)
		types, _ := run["types"].([]any)
		if len(builds) != 1 || len(types) != 1 || types[0] != "requested" {
			t.Errorf("%s does not start when builds.yml starts, so a pull request that starts to conflict on its own push is never told", name)
			continue
		}
		waitsOn = fmt.Sprint(builds[0])
	}
	if !seen {
		t.Error("found no conflicts.yml, so nothing tells a pull request that it conflicts")
	}
	if waitsOn != "" && waitsOn != names["builds.yml"] {
		t.Errorf("conflicts.yml waits on the workflow %q, but builds.yml is called %q", waitsOn, names["builds.yml"])
	}
}

// publish.yml reads a branch's build before it signs it, and the reading
// runs in a step of its own that holds no secret and no token: the zip is
// code nobody has reviewed, and nothing needs the update key, the
// Developer ID or a token that writes until it has passed. The step that
// signs, and every step that holds a secret, the Developer ID's included,
// come after it, and run only when it passed.
//
// On the real disk: what is read is the repository's own workflows.
func TestTheBuildIsCheckedBeforeTheKeyIsThere(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "publish.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]struct {
			Env   map[string]string `yaml:"env"`
			Steps []struct {
				ID   string            `yaml:"id"`
				Name string            `yaml:"name"`
				If   string            `yaml:"if"`
				Env  map[string]string `yaml:"env"`
				Run  string            `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	signed := false
	for job, j := range wf.Jobs {
		checked := ""
		for _, s := range j.Steps {
			switch {
			case strings.Contains(s.Run, "framefairy-release check"):
				checked = s.ID
				held := func(v string) bool { return strings.Contains(v, "secrets.") || strings.Contains(v, "github.token") }
				for k, v := range j.Env {
					if held(v) {
						t.Errorf("publish.yml's %s job holds %s in every step, the check of the build too", job, k)
					}
				}
				for k, v := range s.Env {
					if held(v) {
						t.Errorf("%q holds %s while it reads the build", s.Name, k)
					}
				}
			case strings.Contains(s.Run, "framefairy-release sign") || holdsASecret(s.Env):
				signed = signed || strings.Contains(s.Run, "framefairy-release sign")
				if checked == "" {
					t.Errorf("%q signs a build or holds a key, and no step before it checked the build, or the check has no id to be asked by", s.Name)
				} else if want := "steps." + checked + ".outcome == 'success'"; strings.TrimSpace(s.If) != want {
					t.Errorf("%q runs if %s, where only if: %s says it holds no key for a build the check did not pass", s.Name, s.If, want)
				}
			}
		}
	}
	if !signed {
		t.Error("found no step in publish.yml that runs framefairy-release sign")
	}
}

// holdsASecret says whether a step's environment holds a secret.
func holdsASecret(env map[string]string) bool {
	for _, v := range env {
		if strings.Contains(v, "secrets.") {
			return true
		}
	}
	return false
}

// A job that shares its concurrency group with another job can be
// cancelled by GitHub before it starts: a group keeps one job waiting and
// cancels the one before. So such a job only does what the next one in
// the group does again, like writing the channel list, and never marks a
// commit, by GitHub's statuses or by framefairy-release publish or
// not-published, which mark one. A cancelled list in publish.yml took the
// Ready to update to of two pull requests with it.
//
// On the real disk: what is read is the repository's own workflows.
func TestNoJobInASharedQueueMarksACommit(t *testing.T) {
	t.Parallel()
	for _, f := range actionFiles(t) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var wf struct {
			Jobs map[string]struct {
				Concurrency any `yaml:"concurrency"`
				Steps       []struct {
					Name string `yaml:"name"`
					Run  string `yaml:"run"`
				} `yaml:"steps"`
			} `yaml:"jobs"`
		}
		if err := yaml.Unmarshal(b, &wf); err != nil {
			t.Fatal(err)
		}
		// The group is a word, or a map with a group in it.
		group := func(c any) string {
			if m, ok := c.(map[string]any); ok {
				return fmt.Sprint(m["group"])
			}
			if c == nil {
				return ""
			}
			return fmt.Sprint(c)
		}
		jobs := map[string]int{}
		for _, j := range wf.Jobs {
			if g := group(j.Concurrency); g != "" {
				jobs[g]++
			}
		}
		for name, j := range wf.Jobs {
			if jobs[group(j.Concurrency)] < 2 {
				continue
			}
			for _, s := range j.Steps {
				if strings.Contains(s.Run, "/statuses/") || marks.MatchString(s.Run) {
					t.Errorf("%s: the job %s shares the queue %s, where GitHub can cancel it before it starts, and %q marks a commit, which nothing marks again", filepath.Base(f), name, group(j.Concurrency), s.Name)
				}
			}
		}
	}
}

// The commands of framefairy-release that mark a commit.
var marks = regexp.MustCompile(`framefairy-release (publish|not-published)(\s|$)`)

// publishJobs are publish.yml's jobs, see its head for what each does.
//
// On the real disk: what is read is the repository's own workflow.
func publishJobs(t *testing.T) map[string]publishJob {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "publish.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]publishJob `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"announce", "plan", "signing", "publish", "rebuild", "list", "again"} {
		if _, ok := wf.Jobs[name]; !ok {
			t.Fatalf("publish.yml has no job called %s, see docs/decisions/2026-12-25-publishing-that-tries-again.md", name)
		}
	}
	return wf.Jobs
}

type publishJob struct {
	If          string            `yaml:"if"`
	Needs       any               `yaml:"needs"`
	Environment string            `yaml:"environment"`
	Permissions map[string]string `yaml:"permissions"`
	Concurrency struct {
		Group  string `yaml:"group"`
		Cancel bool   `yaml:"cancel-in-progress"`
	} `yaml:"concurrency"`
	Strategy struct {
		FailFast *bool `yaml:"fail-fast"`
	} `yaml:"strategy"`
	Steps []publishStep `yaml:"steps"`
}

type publishStep struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name"`
	If   string `yaml:"if"`
	Run  string `yaml:"run"`
}

// stepRunning is where the step that runs a framefairy-release command
// stands in the job, -1 when none does.
func stepRunning(steps []publishStep, command string) int {
	return slices.IndexFunc(steps, func(s publishStep) bool {
		return regexp.MustCompile(`framefairy-release ` + command + `(\s|$)`).MatchString(s.Run)
	})
}

// publish.yml signs only what builds.yml built on a push, and only a
// commit the channel's own history holds. GitHub starts it for a run of
// any workflow with the name it waits on, and a tag pushed with the name
// main gives a record that reads like a push to main, at any commit. So
// publish-next, which checks both, see next.go, comes before the build
// is read or signed, and every step that reads or signs a build runs only
// when publish-next named one.
//
// On the real disk: what is read is the repository's own workflows.
func TestOnlyACommitOfTheChannelIsPublished(t *testing.T) {
	t.Parallel()
	steps := publishJobs(t)["publish"].Steps
	next := stepRunning(steps, "publish-next")
	if next < 0 {
		t.Fatal("publish never asks publish-next what to publish, so a tag named main is signed as main's build")
	}
	if id := steps[next].ID; id == "" {
		t.Fatal("publish-next's step has no id to be asked by")
	}
	for _, command := range []string{"check", "sign", "harden", "publish"} {
		if i := stepRunning(steps, command); i >= 0 && i < next {
			t.Errorf("publish runs %s before it asks publish-next what to publish", command)
		}
	}
	if i := stepRunning(steps, "check"); i < 0 || !strings.Contains(steps[i].If, "steps."+steps[next].ID+".outputs.run == 'true'") {
		t.Error("the check of the build runs whether or not publish-next named one")
	}
}

// A publish that fails says so on the commit that was built, whatever
// failed, so the pull request shows why, the list stops saying a build is
// coming, and the next run knows whether to try it again. The step that
// says so comes after every step that publishes, so it hears each of them.
//
// On the real disk: what is read is the repository's own workflows.
func TestAFailedPublishMarksItsCommit(t *testing.T) {
	t.Parallel()
	steps := publishJobs(t)["publish"].Steps
	marks := stepRunning(steps, "not-published")
	if marks < 0 || !strings.Contains(steps[marks].If, "failure()") {
		t.Fatal("publish has no step that marks the commit when a step before it failed")
	}
	// A retry marks its commit Being published, so one cancelled half way
	// says it is not, or the mark stands for good. A first
	// publish cancelled stays unmarked, so the next run tries it again.
	if !strings.Contains(steps[marks].If, "(cancelled() && steps.which.outputs.again == 'true')") {
		t.Errorf("the step that marks a failed publish runs on %q, which marks no retry cancelled half way, or marks a first publish cancelled", steps[marks].If)
	}
	for _, command := range []string{"publish-next", "check", "harden", "pack", "sign", "publish"} {
		if i := stepRunning(steps, command); i > marks {
			t.Errorf("%s runs after the step that marks a failed publish, which so never hears of it", command)
		}
	}
}

// A run of publish.yml in which a job failed starts one more by itself, so
// what it did not publish does not wait for the next build to end. Only a
// run a build's end started does, or a failure that stays would start run
// after run for good.
//
// On the real disk: what is read is the repository's own workflows.
func TestAFailedPublishIsFollowedByOneMoreRun(t *testing.T) {
	t.Parallel()
	again := publishJobs(t)["again"]
	// A plan its time limit ended is cancelled to GitHub, not failed, and
	// so is a publish no Mac took in time.
	if want := "!cancelled() && github.event_name == 'workflow_run' && (failure() || needs.plan.result == 'cancelled' || needs.publish.result == 'cancelled')"; strings.Join(strings.Fields(again.If), " ") != want {
		t.Errorf("again runs on %q, want %q", again.If, want)
	}
	if got := fmt.Sprint(again.Needs); got != "[plan publish]" {
		t.Errorf("again hears of %s, want both the job that names the channels and those that publish", got)
	}
	if stepRunning(again.Steps, "publish-again") < 0 || again.Permissions["actions"] != "write" {
		t.Errorf("again starts no run: its steps are %v and its token may %v", again.Steps, again.Permissions)
	}
}

// Every command a workflow or an action gives framefairy-release is one
// it has. Some run only after a failure, so a misspelt one would show on
// the worst day.
//
// On the real disk: what is read is the repository's own workflows and code.
func TestEveryCommandAWorkflowRunsExists(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("..", "..", "cmd", "framefairy-release", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	has := map[string]bool{}
	for _, c := range regexp.MustCompile(`(?m)^\tcase ("[a-z-]+"(?:, "[a-z-]+")*):$`).FindAllStringSubmatch(string(b), -1) {
		for name := range strings.SplitSeq(c[1], ", ") {
			has[strings.Trim(name, `"`)] = true
		}
	}
	for step := range appbuild.Steps {
		has[step] = true
	}
	ran := map[string]bool{}
	for _, f := range actionFiles(t) {
		var wf struct {
			Jobs map[string]struct {
				Steps []publishStep `yaml:"steps"`
			} `yaml:"jobs"`
			Runs struct {
				Steps []publishStep `yaml:"steps"`
			} `yaml:"runs"`
		}
		readYAML(t, f, &wf)
		var script strings.Builder
		for _, s := range wf.Runs.Steps {
			script.WriteString(s.Run + "\n")
		}
		for _, j := range wf.Jobs {
			for _, s := range j.Steps {
				script.WriteString(s.Run + "\n")
			}
		}
		for _, c := range regexp.MustCompile(`(?m)^[^#\n]*?framefairy-release"? ([a-z][a-z-]*)(?:\s|$)`).FindAllStringSubmatch(script.String(), -1) {
			ran[c[1]] = true
			if !has[c[1]] {
				t.Errorf("%s runs framefairy-release %s, which it does not have", filepath.Base(f), c[1])
			}
		}
	}
	for _, want := range []string{"publish-again", "publish-next", "build-again", "channels"} {
		if !ran[want] {
			t.Errorf("no workflow runs %s, so this test reads them wrong or it is not needed any more", want)
		}
	}
}

// Every end of a build looks at every channel, and a run can be started
// for what is left, by the job again or by hand. None runs by the clock. A
// build of another repository's branch runs nothing.
//
// On the real disk: what is read is the repository's own workflows.
func TestEveryEndOfABuildLooksAtEveryChannel(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "publish.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		On map[string]struct {
			Types []string `yaml:"types"`
		} `yaml:"on"`
	}
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(maps.Keys(wf.On)); !slices.Equal(got, []string{"workflow_dispatch", "workflow_run"}) {
		t.Errorf("publish.yml starts on %v, want a build and a start by hand or by the job again", got)
	}
	if got := wf.On["workflow_run"].Types; !slices.Equal(got, []string{"requested", "completed"}) {
		t.Errorf("publish.yml starts on a build %v, want its start, for the list, and its end", got)
	}
	// Whole, so the check of the repository holds for every event: a
	// parenthesis lost would leave it on one of them.
	want := "github.event_name == 'workflow_dispatch' || (github.event.action == 'completed' && " +
		"github.event.workflow_run.head_repository.full_name == github.repository)"
	if got := strings.Join(strings.Fields(publishJobs(t)["plan"].If), " "); got != want {
		t.Errorf("plan runs on %q, want %q", got, want)
	}
}

// Each channel that waits is published in a job of its own, at the same
// time as the others, in a queue of its own that is never stopped half
// way, so two builds of one channel never go up at once. Only that job
// enters the environment that holds the keys.
//
// On the real disk: what is read is the repository's own workflow.
func TestEveryChannelIsPublishedBesideTheOthers(t *testing.T) {
	t.Parallel()
	jobs := publishJobs(t)
	publish, plan := jobs["publish"], jobs["plan"]
	if c := publish.Concurrency; !strings.Contains(c.Group, "matrix.channel") || c.Cancel {
		t.Errorf("publish runs in the queue %q, stopped half way %v, want one queue a channel, never stopped", c.Group, c.Cancel)
	}
	if fmt.Sprint(publish.Needs) != "plan" {
		t.Errorf("publish needs %v, want plan", publish.Needs)
	}
	// A matrix of nothing fails, so a run that finds nothing starts none.
	if strings.TrimSpace(publish.If) != "needs.plan.outputs.channels != '[]'" {
		t.Errorf("publish runs if %q, want only when plan named a channel", publish.If)
	}
	if f := publish.Strategy.FailFast; f == nil || *f {
		t.Error("publish does not say fail-fast: false, so one channel's failure cancels the others'")
	}
	for name, j := range jobs {
		if name != "publish" && j.Environment != "" {
			t.Errorf("%s runs in the environment %s, where the keys are, and signs nothing", name, j.Environment)
		}
	}
	if plan.Concurrency.Group != "" {
		t.Errorf("plan waits on the queue %s, and writes nothing", plan.Concurrency.Group)
	}
	for k, v := range plan.Permissions {
		if v == "write" {
			t.Errorf("plan can write %s, and writes nothing", k)
		}
	}
}

// A build runs once more by itself only when it was builds.yml's own, by a
// push or an opening of this repository, after its first try, and the list
// is written after, so it says the build is coming again.
//
// On the real disk: what is read is the repository's own workflow.
func TestALostBuildIsMadeOnceMore(t *testing.T) {
	t.Parallel()
	jobs := publishJobs(t)
	rebuild := jobs["rebuild"]
	for _, want := range []string{
		"github.event.workflow_run.run_attempt == 1",
		"(github.event.workflow_run.event == 'push' || github.event.workflow_run.event == 'pull_request')",
		"github.event.workflow_run.path == '.github/workflows/builds.yml'",
		"github.event.workflow_run.head_repository.full_name == github.repository",
	} {
		if !strings.Contains(rebuild.If, want) {
			t.Errorf("rebuild runs without %s", want)
		}
	}
	if stepRunning(rebuild.Steps, "build-again") < 0 || rebuild.Permissions["actions"] != "write" {
		t.Errorf("rebuild runs nothing again: its steps are %v and its token may %v", rebuild.Steps, rebuild.Permissions)
	}
	if got := fmt.Sprint(jobs["list"].Needs); got != "[plan publish rebuild]" {
		t.Errorf("list comes after %s, want every job that changes what it says", got)
	}
}

// No package of the interface runs code of its own while it is installed.
// frontend/.npmrc says so for every npm ci and npm install in frontend/, in
// make, in CI and by hand. An install script runs before anybody has read
// the release it came with, which is how the npm worms of 2026 spread.
//
// On the real disk: what is read is the repository's own npm settings.
func TestNoPackageRunsCodeWhenInstalled(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("..", "..", "frontend", ".npmrc"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^\s*ignore-scripts\s*=\s*true\s*$`).Match(b) {
		t.Error("frontend/.npmrc does not say ignore-scripts=true, so npm ci runs every package's install script")
	}
}

// dependabotConfig is what the tests below read of .github/dependabot.yml.
type dependabotConfig struct {
	Groups  map[string]any `yaml:"multi-ecosystem-groups"`
	Updates []struct {
		Ecosystem   string   `yaml:"package-ecosystem"`
		Directory   string   `yaml:"directory"`
		Directories []string `yaml:"directories"`
		Group       string   `yaml:"multi-ecosystem-group"`
		Patterns    []string `yaml:"patterns"`
		Allow       []struct {
			Type string `yaml:"dependency-type"`
		} `yaml:"allow"`
		Ignore []struct {
			Name     string   `yaml:"dependency-name"`
			Types    []string `yaml:"update-types"`
			Versions []string `yaml:"versions"`
		} `yaml:"ignore"`
	} `yaml:"updates"`
}

// readDependabot reads the repository's Dependabot settings.
//
// On the real disk: what is read is the repository's own Dependabot settings.
func readDependabot(t *testing.T) dependabotConfig {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "dependabot.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var config dependabotConfig
	if err := yaml.Unmarshal(b, &config); err != nil {
		t.Fatal(err)
	}
	return config
}

// Dependabot moves the one pin of Node, within its major: what it ignores
// of the CI image's Node is new majors and nothing else. It ignored every
// update while .node-version was a second pin.
//
// On the real disk: what is read is the repository's own Dependabot settings.
func TestDependabotMovesNodeWithinItsMajor(t *testing.T) {
	t.Parallel()
	found := false
	for _, u := range readDependabot(t).Updates {
		if u.Ecosystem != "docker" {
			continue
		}
		for _, ig := range u.Ignore {
			if ig.Name != "node" {
				continue
			}
			found = true
			if !slices.Equal(ig.Types, []string{"version-update:semver-major"}) || len(ig.Versions) > 0 {
				t.Errorf("dependabot.yml holds back Node's %v %v, want only version-update:semver-major", ig.Types, ig.Versions)
			}
		}
	}
	if !found {
		t.Error("dependabot.yml's docker entry ignores no major of Node, so Dependabot proposes ones that are not the long-term support line")
	}
}

// Dependabot reads every action of ours that uses somebody else's, so no
// pin in them is left behind. It reads only the folders it is given, and
// the release tool's was missing.
//
// On the real disk: what is read is the repository's own actions and Dependabot settings.
func TestDependabotReadsEveryActionOfOurs(t *testing.T) {
	t.Parallel()
	var reads []string
	for _, u := range readDependabot(t).Updates {
		if u.Ecosystem == "github-actions" {
			reads = append(reads, u.Directories...)
		}
	}
	for _, f := range actionFiles(t) {
		folder := filepath.Dir(f)
		if filepath.Base(folder) == "workflows" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if want := "/.github/actions/" + filepath.Base(folder); regexp.MustCompile(`uses:\s+[^.\s]`).Match(b) && !slices.Contains(reads, want) {
			t.Errorf("dependabot.yml's github-actions entry does not read %s, so the actions it pins never move", want)
		}
	}
}

// Dependabot moves every Go module, the ones go.mod marks indirect too.
// Without allow: dependency-type: all it moves only the modules go.mod
// requires by name, and golang.org/x/text kept a known flaw for months.
//
// On the real disk: what is read is the repository's own Dependabot settings.
func TestDependabotMovesEveryGoModule(t *testing.T) {
	t.Parallel()
	found := false
	for _, u := range readDependabot(t).Updates {
		if u.Ecosystem != "gomod" || u.Group != "" {
			continue
		}
		found = true
		all := false
		for _, a := range u.Allow {
			all = all || a.Type == "all"
		}
		if !all {
			t.Error("dependabot.yml's gomod entry does not allow dependency-type all, so the indirect modules never move")
		}
	}
	if !found {
		t.Fatal("dependabot.yml has no gomod entry of its own, so this test reads it wrong")
	}
}

// Dependabot moves Wails, the Go module and @wailsio/runtime together, in
// one pull request, and never one without the other. The build fails when
// the two differ, see notices/gen. Wails was left out of Dependabot
// altogether before, and sat on a beta with published security advisories.
//
// On the real disk: what is read is the repository's own Dependabot settings.
func TestDependabotMovesWailsInOnePullRequest(t *testing.T) {
	t.Parallel()
	config := readDependabot(t)
	wails := map[string]string{"gomod": "github.com/wailsapp/wails/v3", "npm": "@wailsio/runtime"}
	group := map[string]string{}
	for _, u := range config.Updates {
		name, ok := wails[u.Ecosystem]
		if !ok {
			continue
		}
		if u.Group != "" {
			for _, p := range u.Patterns {
				if p == name {
					group[u.Ecosystem] = u.Group
				}
			}
			continue
		}
		ignored := false
		for _, i := range u.Ignore {
			ignored = ignored || i.Name == name
		}
		if !ignored {
			t.Errorf("dependabot.yml's %s entry for %s does not ignore %s, so it can come without its other half", u.Ecosystem, u.Directory, name)
		}
	}
	if group["gomod"] == "" || group["npm"] == "" || group["gomod"] != group["npm"] {
		t.Errorf("dependabot.yml moves Wails in the groups %q for Go and %q for npm, want one multi-ecosystem group for both", group["gomod"], group["npm"])
	}
	if _, ok := config.Groups[group["gomod"]]; !ok && group["gomod"] != "" {
		t.Errorf("dependabot.yml names the group %q, which multi-ecosystem-groups does not define", group["gomod"])
	}
}

// Dependabot opens no pull request that changes a file under .github/
// for any ecosystem but the actions: GitHub answers "invalid or
// unauthorized changes", and the update fails in its log, where nobody
// reads it. The CI image's Dockerfile lay under .github/ and got no
// update for a month that way.
//
// On the real disk: what is read is the repository's own Dependabot settings.
func TestDependabotMovesNothingUnderGitHubButTheActions(t *testing.T) {
	t.Parallel()
	updates := readDependabot(t).Updates
	if len(updates) == 0 {
		t.Fatal("dependabot.yml has no updates, so this test reads it wrong")
	}
	for _, u := range updates {
		if u.Ecosystem == "github-actions" {
			continue
		}
		for _, d := range append([]string{u.Directory}, u.Directories...) {
			// Dependabot reads a directory with or without its leading slash.
			if p := strings.TrimPrefix(d, "/"); p == ".github" || strings.HasPrefix(p, ".github/") {
				t.Errorf("dependabot.yml's %s entry reads %s, under .github/, where GitHub refuses its pull requests: move the files out of .github/", u.Ecosystem, d)
			}
		}
	}
}

// CI tests only the newest commit of a branch, main as well. A run left to
// finish for a commit already outdated, often with a Mac job still waiting
// in the Mac queue, held the newest commit of main back each time pull
// requests were merged one after another.
//
// On the real disk: what is read is the repository's own workflows.
func TestCIStopsTheRunOfAnOutdatedCommit(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Concurrency struct {
			Group  string `yaml:"group"`
			Cancel any    `yaml:"cancel-in-progress"`
		} `yaml:"concurrency"`
	}
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(wf.Concurrency.Group, "github.ref") {
		t.Errorf("ci.yml queues its runs in %q, not one queue per branch", wf.Concurrency.Group)
	}
	if wf.Concurrency.Cancel != true {
		t.Errorf("ci.yml says cancel-in-progress: %v, so a newer commit waits for the run of an older one", wf.Concurrency.Cancel)
	}
}

// A push takes two Mac jobs at most, see A Mac only for what is
// different on a Mac in CLAUDE.md: the Go tests on a Mac in ci.yml, when
// it changed code only a Mac builds, and the build to update to in
// builds.yml. The account runs five Mac jobs at once for every branch
// together, and when a push took three, two pushes close together filled
// the queue. A Mac named in a matrix and one in a workflow a job calls
// count too.
//
// On the real disk: what is read is the repository's own workflows.
func TestAPushTakesTwoMacJobs(t *testing.T) {
	t.Parallel()
	var macs []string
	for _, f := range actionFiles(t) {
		if !strings.Contains(filepath.ToSlash(f), "/workflows/") {
			continue
		}
		var wf struct {
			On map[string]any `yaml:"on"`
		}
		readYAML(t, f, &wf)
		_, push := wf.On["push"]
		_, pr := wf.On["pull_request"]
		if push || pr {
			macs = append(macs, macJobs(t, f)...)
		}
	}
	if len(macs) != 2 {
		t.Errorf("a push or a pull request starts %d Mac jobs, %v, where it should take two at most: the Go tests when the Mac's code changed, and the build to update to", len(macs), macs)
	}
}

// macJobs names the Mac jobs a run of the workflow at path starts: one
// for each job on a Mac, one for each Mac in a job's matrix, and the
// Mac jobs of a workflow of this repository a job calls.
//
// On the real disk: what is read is the repository's own workflows.
func macJobs(t *testing.T, path string) []string {
	t.Helper()
	var wf struct {
		Jobs map[string]struct {
			RunsOn   any    `yaml:"runs-on"`
			Uses     string `yaml:"uses"`
			Strategy struct {
				Matrix any `yaml:"matrix"`
			} `yaml:"strategy"`
		} `yaml:"jobs"`
	}
	readYAML(t, path, &wf)
	var macs []string
	for name, j := range wf.Jobs {
		name = filepath.Base(path) + " " + name
		switch {
		case strings.HasPrefix(j.Uses, "./.github/workflows/"):
			macs = append(macs, macJobs(t, filepath.Join("..", "..", j.Uses))...)
		case strings.Contains(fmt.Sprint(j.RunsOn), "${{"):
			for range countMacs(j.Strategy.Matrix) {
				macs = append(macs, name)
			}
		case strings.Contains(fmt.Sprint(j.RunsOn), "macos"):
			macs = append(macs, name)
		}
	}
	return macs
}

// countMacs counts the values of a matrix that name a Mac.
func countMacs(v any) int {
	switch v := v.(type) {
	case string:
		if strings.Contains(v, "macos") {
			return 1
		}
	case []any:
		n := 0
		for _, e := range v {
			n += countMacs(e)
		}
		return n
	case map[string]any:
		n := 0
		for k, e := range v {
			if k != "exclude" {
				n += countMacs(e)
			}
		}
		return n
	}
	return 0
}

// readYAML reads the workflow at path into v.
//
// On the real disk: what is read is the repository's own workflows.
func readYAML(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(b, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// What only a Mac can tell runs every night on main, and by hand on any
// branch: every Go test on a Mac and the app opened from outside. No
// workflow a push or a pull request starts opens the app from outside,
// since it would take a Mac on every push for code most pushes never
// touch.
//
// On the real disk: what is read is the repository's own workflows.
func TestWhatOnlyAMacTellsRunsEveryNight(t *testing.T) {
	t.Parallel()
	type workflow struct {
		On   map[string]any `yaml:"on"`
		Jobs map[string]struct {
			RunsOn any `yaml:"runs-on"`
			Steps  []struct {
				Run string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	runsOnAMac := func(wf workflow, command string) bool {
		for _, j := range wf.Jobs {
			if !strings.Contains(fmt.Sprint(j.RunsOn), "macos") {
				continue
			}
			for _, s := range j.Steps {
				if strings.HasPrefix(s.Run, command) {
					return true
				}
			}
		}
		return false
	}
	for _, f := range actionFiles(t) {
		if !strings.Contains(filepath.ToSlash(f), "/workflows/") {
			continue
		}
		var wf workflow
		readYAML(t, f, &wf)
		_, push := wf.On["push"]
		_, pr := wf.On["pull_request"]
		if (push || pr) && runsOnAMac(wf, "make outside") {
			t.Errorf("%s opens the app from outside on a push", filepath.Base(f))
		}
	}
	var night workflow
	readYAML(t, filepath.Join("..", "..", ".github", "workflows", "mac-nightly.yml"), &night)
	for _, on := range []string{"schedule", "workflow_dispatch"} {
		if _, ok := night.On[on]; !ok {
			t.Errorf("mac-nightly.yml does not run on %s", on)
		}
	}
	for _, command := range []string{"make unit", "make outside"} {
		if !runsOnAMac(night, command) {
			t.Errorf("mac-nightly.yml does not run %s on a Mac", command)
		}
	}
}

// A pull request runs the Go tests on a Mac when it changes code only a
// Mac builds, and only then. internal/maccode keeps every such file of
// ours named *_darwin.go or *_darwin_test.go, and the modules' own come in
// through go.mod and go.sum, so the filter mac of the job changes looks
// for exactly those. It is one pattern, since the filter needs every line
// of it to match.
//
// On the real disk: what is read is the repository's own workflows.
func TestThePullRequestsMacTestsFollowItsMacCode(t *testing.T) {
	t.Parallel()
	var wf struct {
		Jobs map[string]struct {
			If    string `yaml:"if"`
			Steps []struct {
				ID   string         `yaml:"id"`
				With map[string]any `yaml:"with"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	readYAML(t, filepath.Join("..", "..", ".github", "workflows", "ci.yml"), &wf)
	if got := wf.Jobs["macos"].If; got != "needs.changes.outputs.mac == 'true'" {
		t.Errorf("the job macos runs if %q, not when the filter mac matched", got)
	}
	for _, s := range wf.Jobs["changes"].Steps {
		if s.ID != "filter" {
			continue
		}
		var filters map[string][]string
		if err := yaml.Unmarshal([]byte(fmt.Sprint(s.With["filters"])), &filters); err != nil {
			t.Fatal(err)
		}
		if got := filters["mac"]; !slices.Equal(got, []string{"{**/*_darwin*.go,go.mod,go.sum}"}) {
			t.Errorf("the filter mac is %q, not the files internal/maccode keeps the Mac's code in", got)
		}
		return
	}
	t.Error("ci.yml has no step filter in its job changes")
}

// A workflow that runs on a schedule runs where nobody waits on it, so
// when it fails on main it tells of itself: its last job, tell, needs
// every other job, runs only when one of them failed on main, and calls
// tell.yml, the one place that has framefairy-release open the
// workflow's issue or add the run to it. A run by hand on a branch is its
// session's to read, and a run that was stopped is no failure. See
// failed.go in cmd/framefairy-release.
//
// On the real disk: what is read is the repository's own workflows.
func TestAScheduledRunThatFailsTellsOfItself(t *testing.T) {
	t.Parallel()
	type workflow struct {
		On          map[string]any    `yaml:"on"`
		Permissions map[string]string `yaml:"permissions"`
		Jobs        map[string]struct {
			Needs       any               `yaml:"needs"`
			If          string            `yaml:"if"`
			Uses        string            `yaml:"uses"`
			Permissions map[string]string `yaml:"permissions"`
			Steps       []struct {
				Run string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	root := filepath.Join("..", "..", ".github", "workflows")
	var tellYML workflow
	readYAML(t, filepath.Join(root, "tell.yml"), &tellYML)
	told := false
	for _, j := range tellYML.Jobs {
		for _, s := range j.Steps {
			told = told || strings.HasPrefix(s.Run, "framefairy-release failed ")
		}
	}
	if _, called := tellYML.On["workflow_call"]; !called || !told {
		t.Error("tell.yml is not a workflow to call that runs framefairy-release failed")
	}
	scheduled := 0
	for _, f := range actionFiles(t) {
		if !strings.Contains(filepath.ToSlash(f), "/workflows/") {
			continue
		}
		var wf workflow
		readYAML(t, f, &wf)
		if _, ok := wf.On["schedule"]; !ok {
			continue
		}
		scheduled++
		name := filepath.Base(f)
		tell, ok := wf.Jobs["tell"]
		if !ok {
			t.Errorf("%s runs on a schedule and has no job tell, so a failure on main reaches nobody", name)
			continue
		}
		var needs []string
		switch n := tell.Needs.(type) {
		case string:
			needs = []string{n}
		case []any:
			for _, x := range n {
				needs = append(needs, fmt.Sprint(x))
			}
		}
		for job := range wf.Jobs {
			if job != "tell" && !slices.Contains(needs, job) {
				t.Errorf("%s: tell does not need %s, so its failure is told by nobody", name, job)
			}
		}
		if want := "failure() && github.ref == 'refs/heads/main'"; tell.If != want {
			t.Errorf("%s: tell runs if %q, want %q", name, tell.If, want)
		}
		if tell.Uses != "./.github/workflows/tell.yml" {
			t.Errorf("%s: tell uses %q, not tell.yml", name, tell.Uses)
		}
		// A called workflow may ask for no more than its caller grants,
		// or the run fails before any job starts and tells nobody.
		for what, may := range tellYML.Permissions {
			if tell.Permissions[what] != may {
				t.Errorf("%s: tell grants %s %q, tell.yml asks for %q", name, what, tell.Permissions[what], may)
			}
		}
	}
	if scheduled < 4 {
		t.Errorf("found %d workflows on a schedule, fewer than the four there are", scheduled)
	}
}

// A publish stuck before the environment is cancelled whatever the step
// before did. unstick comes after channels in both jobs that write the
// list, and a step runs only when every step before it passed unless its
// if says otherwise. So a list that failed to write once left a stuck
// publish waiting until the next build ended.
//
// On the real disk: what is read is the repository's own workflow.
func TestAStuckPublishIsCancelledWhateverTheListDid(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "publish.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]struct {
			Steps []struct {
				If  string `yaml:"if"`
				Run string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	found := 0
	for name, job := range wf.Jobs {
		for _, s := range job.Steps {
			if !strings.Contains(s.Run, "framefairy-release unstick") {
				continue
			}
			found++
			if strings.TrimSpace(s.If) != "${{ !cancelled() }}" {
				t.Errorf("unstick in the job %s runs only when every step before it passed, its if is %q", name, s.If)
			}
		}
	}
	if found == 0 {
		t.Fatal("publish.yml runs no framefairy-release unstick")
	}
}
