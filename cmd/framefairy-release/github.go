package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// gitHub is everything the release tool asks of GitHub, as the workflows
// run it. The tests hand in a fake, so they need no network and no token.
type gitHub interface {
	// mainCommit is the commit main is at now, read as refs/heads/main.
	mainCommit() (string, error)
	// commit is the whole commit a shortened one names.
	commit(short string) (string, error)
	// compare is GitHub's word for how head stands to base: identical,
	// ahead when head has base in its history, behind or diverged.
	compare(base, head string) (string, error)
	// mergeBase is the commit of main a commit branched from.
	mergeBase(head string) (string, error)
	// finished is the newest run of builds.yml of a branch of this
	// repository that ended well and left a build, by a push or by the
	// opening of a pull request, and false when none of its newest runs
	// did. A run of published, the commit the channel's entry names, is
	// taken as it is, without asking what it left: its build is up.
	finished(branch, published string) (buildRun, bool, error)
	// buildRun is the newest run of builds.yml for the commit, by a push
	// or by the opening of a pull request, empty when it has none.
	buildRun(commit string) (buildRun, error)
	// ready is what became of the commit's publish, as its Ready to update
	// to says, empty when it has none.
	ready(commit string) (mark, error)
	// setReady sets the commit's Ready to update to.
	setReady(commit, state, description, target string) error
	// pulls are the open pull requests from this repository's own
	// branches. A fork's are left out: a fork can have a branch of the
	// same name.
	pulls() ([]pull, error)
	// conflicts says whether an open pull request no longer merges into
	// main. GitHub works it out after a push, and says nothing until then.
	conflicts(number int) (bool, error)
	// endedPulls are the newest pull requests that are not open any more,
	// and whether each was merged.
	endedPulls() ([]endedPull, error)
	// builds is how many builds a run of builds.yml left, as artifacts
	// called build that have not expired.
	builds(run string) (int, error)
	// fileAt is a file of the repository at a commit.
	fileAt(name, commit string) ([]byte, error)
	// assets are the files of the release dev, none when there is no
	// such release yet.
	assets() ([]asset, error)
	// leftovers are the empty files uploads that failed left there.
	leftovers() ([]asset, error)
	// download is the content of a file of the release, of the one that
	// took its name when it is not there any more.
	download(a asset) ([]byte, error)
	// upload puts a file into the release dev, in place of one of the
	// same name, which goes only once the new one is up, and makes the
	// release first if there is none.
	upload(name string, data []byte) error
	// uploadNew uploads a file named by what it holds, unless the release
	// holds it already, see uploadNew of restGitHub.
	uploadNew(name string, data []byte) error
	// remove takes a file away from the release.
	remove(a asset) error
	// waiting are the runs of publish.yml that wait to enter the
	// environment updates, and since when.
	waiting() ([]waitingRun, error)
	// publishing are the jobs of publish.yml that publish a channel and
	// have not ended.
	publishing() ([]publishJob, error)
	// cancel stops a run of a workflow.
	cancel(run int64) error
	// failedJobs are the jobs of a run that failed, those that ran out of
	// time, marked late, those whose machine went silent, marked lost, and
	// those GitHub never gave a runner, marked unrun.
	failedJobs(run int64) ([]job, error)
	// startPublish starts a run of publish.yml, which looks at every
	// channel and does what is left to do.
	startPublish() error
	// rerunFailed runs a run's failed and cancelled jobs once more, in a
	// second try of the same run, with the jobs that need them.
	rerunFailed(run int64) error
	// openIssue is the number of the open issue with exactly this title
	// that a workflow opened, 0 when there is none.
	openIssue(title string) (int, error)
	// newIssue opens an issue and gives its number.
	newIssue(title, body string, labels []string) (int, error)
	// comment adds a comment to an issue or a pull request.
	comment(number int, body string) error
	// comments are the bodies of an issue's or a pull request's comments,
	// one after the other.
	comments(number int) (string, error)
	// editIssue writes an issue's body again.
	editIssue(number int, body string) error
	// closeIssue closes an issue as done, with a comment that says why.
	closeIssue(number int, why string) error
}

type job struct {
	name, url string
	// unrun is a job GitHub cancelled because no runner took it, which
	// ran no step: the arm64 Macs, some nights.
	unrun bool
	// late is a job cut off while it ran, by its time limit,
	// timeout-minutes, or with its runner, which GitHub calls cancelled
	// too, with the steps it ran.
	late bool
	// lost is a job whose machine went silent: the job has ended and a step
	// of it is still in progress, since nobody told GitHub how the step
	// went. A job stopped by its limit or by a newer push ends its steps.
	lost bool
}

type pull struct {
	number      int
	title, head string
	branch      string
	// base is the branch it would merge into.
	base string
	// created is when it was opened.
	created time.Time
}

type endedPull struct {
	number int
	merged bool
}

type asset struct {
	id      int64
	name    string
	size    int64
	created time.Time
	updated time.Time
}

// buildRun is a run of builds.yml as GitHub records it.
type buildRun struct {
	id                 string
	commit             string
	status, conclusion string
	// created is when the run was made, which a run made again keeps, and
	// ended when it last changed, which for one that is over is its end.
	created, ended time.Time
}

// publishJob is a job of publish.yml that publishes a channel, and when it
// got its machine, zero while it waits for one.
type publishJob struct {
	channel string
	began   time.Time
}

type waitingRun struct {
	id      int64
	created time.Time
}

// mark is what a commit's Ready to update to says of its publish.
type mark struct {
	// state is the newest: pending, success or failure.
	state string
	// refused says the newest is a refusal: the build itself was found not
	// fit to publish, which every try finds again.
	refused bool
	// broke counts the publishes of the commit that broke, a step that
	// failed for another reason, mostly GitHub's, and last is when the
	// newest of them did.
	broke int
	last  time.Time
}

// status is one status of a commit, as GitHub gives it.
type status struct {
	Context     string    `json:"context"`
	State       string    `json:"state"`
	Description string    `json:"description"`
	Created     time.Time `json:"created_at"`
}

// markOf reads a commit's mark from its statuses, the newest first.
func markOf(all []status) mark {
	var m mark
	for _, s := range all {
		if s.Context != readyContext {
			continue
		}
		refused := s.State == "failure" && strings.HasPrefix(s.Description, refusedMark)
		if m.state == "" {
			m.state, m.refused = s.State, refused
		}
		if s.State == "failure" && !refused {
			m.broke++
			if m.last.IsZero() {
				m.last = s.Created
			}
		}
	}
	return m
}

// restGitHub asks GitHub's REST API, as the token and the repository in
// the workflow's environment allow. Its files are those of one release,
// dev unless it says another.
type restGitHub struct {
	api, repo, token string
	client           *http.Client
	release          releaseInfo
	// wait is the pause before what failed is tried again, time.Sleep for
	// nil, see pauses.
	wait func(time.Duration)

	// mu holds read, the release as this program last read it and as its
	// own uploads and removals changed it since, and what was asked. A command runs in one
	// job, and an upload reads the release from here, so a publish of
	// ten files reads it once and not ten times. What another job did
	// meanwhile is not in it: an upload GitHub refuses reads the release
	// again, see put.
	mu   sync.Mutex
	read *devRelease
	// changed counts the uploads and removals, so a read that was on its
	// way while one happened is not kept in place of what it changed.
	changed int
	used    spend
}

// spend is what the program asked of GitHub, for the line a command ends
// on: how many requests it sent, and what GitHub last said was left of
// the rate limit they count against. The workflows share that limit, so
// the line in each job's log is how a burst is measured.
type spend struct {
	asked             int
	limit, left, kind string
	reset             time.Time
}

// note counts a request and keeps what its answer said of the limit. An
// answer from where a file is stored says nothing of it.
func (g *restGitHub) note(resp *http.Response) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.used.asked++
	if resp == nil || resp.Header.Get("X-RateLimit-Remaining") == "" {
		return
	}
	g.used.limit = resp.Header.Get("X-RateLimit-Limit")
	g.used.left = resp.Header.Get("X-RateLimit-Remaining")
	g.used.kind = resp.Header.Get("X-RateLimit-Resource")
	if at, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
		g.used.reset = time.Unix(at, 0).UTC()
	}
}

// spent says what the program asked of GitHub, or nothing when it asked
// nothing.
func (g *restGitHub) spent() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	u := g.used
	if u.asked == 0 {
		return ""
	}
	line := fmt.Sprintf("Asked GitHub %d times.", u.asked)
	if u.left != "" {
		line += fmt.Sprintf(" %s of %s left of the %s rate limit until %s.", u.left, u.limit, u.kind, u.reset.Format("15:04 UTC"))
	}
	return line
}

// releaseInfo is a release the tool keeps files in, and how it is made
// when there is none yet.
type releaseInfo struct {
	tag, title, body string
}

// devBuilds is the release dev, the builds to update to.
var devBuilds = releaseInfo{
	tag: "dev", title: "Builds to update to",
	body: "The builds of main and of each open pull request, for the app to update itself to while it is being made. Not for customers. See docs/UPDATES.md.",
}

// toolBuilds is the release release-tool, main's signed build of this
// tool, see .github/workflows/release-tool.yml.
var toolBuilds = releaseInfo{
	tag: "release-tool", title: "Release tool",
	body: "The build of framefairy-release the workflows run, see .github/workflows/release-tool.yml.",
}

// gitHubFromEnv is GitHub as the workflow hands it over: GH_TOKEN and
// GH_REPO, which every job that runs the tool sets.
func gitHubFromEnv() *restGitHub {
	api := os.Getenv("GITHUB_API_URL")
	if api == "" {
		api = "https://api.github.com"
	}
	repo := os.Getenv("GH_REPO")
	if repo == "" {
		repo = os.Getenv("GITHUB_REPOSITORY")
	}
	return &restGitHub{api: api, repo: repo, token: os.Getenv("GH_TOKEN"),
		client: &http.Client{Timeout: 5 * time.Minute}, release: devBuilds}
}

// toolReleaseFromEnv is GitHub as gitHubFromEnv, with the release
// release-tool in place of dev.
func toolReleaseFromEnv() *restGitHub {
	g := gitHubFromEnv()
	g.release = toolBuilds
	return g
}

// errNotFound is GitHub's 404, which for a release or a file means it is
// not there yet.
var errNotFound = errors.New("not found")

// errRefused is GitHub's 422, which for an upload means the release holds
// a file of that name already.
var errRefused = errors.New("refused")

// errBroke is GitHub not answering, or answering that something of its
// own went wrong, a 5xx. Both are mostly over within minutes, and a
// publish that gave up on its first request lost the build.
var errBroke = errors.New("GitHub did not answer as it should")

// pauses are the pauses before what failed at GitHub is tried again.
// After the last one the command fails.
var pauses = []time.Duration{2 * time.Second, 10 * time.Second, 30 * time.Second}

// readsWithin is how long GitHub has to answer a request that only reads.
// One it never answers is then tried again. The client's own limit is
// long enough for a large upload, and as long as publish.yml's job plan
// may take in all.
const readsWithin = 30 * time.Second

func (g *restGitHub) pause(d time.Duration, why error) {
	fmt.Printf("::warning::Trying again in %v: %v\n", d, why)
	if g.wait == nil {
		time.Sleep(d)
		return
	}
	g.wait(d)
}

// steady runs ask, and again while GitHub breaks. Only for what may reach
// GitHub twice, since a request that broke may have been done all the
// same.
func (g *restGitHub) steady(ask func() error) error {
	for _, d := range pauses {
		err := ask()
		if !errors.Is(err, errBroke) {
			return err
		}
		g.pause(d, err)
	}
	return ask()
}

// call sends one request to the repository's part of the API, or to a
// whole address when where starts with https, and reads the answer into
// v when v is not nil. A request that reads, changes or deletes is steady.
// A POST makes something, an issue twice when it is sent twice, so it is
// sent once, and whoever may send it again says so.
func (g *restGitHub) call(method, where string, body []byte, kind string, v any) error {
	if method == http.MethodPost {
		return g.once(method, where, body, kind, v)
	}
	return g.steady(func() error { return g.once(method, where, body, kind, v) })
}

func (g *restGitHub) once(method, where string, body []byte, kind string, v any) error {
	if g.repo == "" {
		return errors.New("GH_REPO is not set")
	}
	if !strings.HasPrefix(where, "https://") && !strings.HasPrefix(where, "http://") {
		where = g.api + "/repos/" + g.repo + "/" + where
	}
	ctx := context.Background()
	if method == http.MethodGet {
		var done context.CancelFunc
		ctx, done = context.WithTimeout(ctx, readsWithin)
		defer done()
	}
	req, err := http.NewRequestWithContext(ctx, method, where, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if kind != "" {
		req.Header.Set("Content-Type", kind)
	}
	if g.token != "" {
		req.Header.Set("Authorization", "Bearer "+g.token)
	}
	resp, err := g.client.Do(req)
	g.note(resp)
	if err != nil {
		return fmt.Errorf("%w (%w)", err, errBroke)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("%s %s: %w", method, where, errNotFound)
	}
	if resp.StatusCode/100 != 2 {
		said, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		err := fmt.Errorf("GitHub answered %s to %s %s: %s", resp.Status, method, where, bytes.TrimSpace(said))
		if resp.StatusCode == http.StatusUnprocessableEntity {
			err = fmt.Errorf("%w (%w)", err, errRefused)
		}
		if resp.StatusCode >= 500 {
			err = fmt.Errorf("%w (%w)", err, errBroke)
		}
		return err
	}
	if v == nil {
		return nil
	}
	said, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("the answer to %s %s was cut off: %w (%w)", method, where, err, errBroke)
	}
	if b, ok := v.(*[]byte); ok {
		*b = said
		return nil
	}
	return json.Unmarshal(said, v)
}

func (g *restGitHub) get(where string, v any) error {
	return g.call(http.MethodGet, where, nil, "", v)
}

func (g *restGitHub) mainCommit() (string, error) {
	var ref struct {
		Object struct{ SHA string } `json:"object"`
	}
	// refs/heads/main by its whole name: a tag called main is the very
	// thing the check of a commit's channel is for.
	err := g.get("git/ref/heads/main", &ref)
	return ref.Object.SHA, err
}

func (g *restGitHub) commit(short string) (string, error) {
	var c struct{ SHA string }
	err := g.get("commits/"+url.PathEscape(short), &c)
	return c.SHA, err
}

func (g *restGitHub) compare(base, head string) (string, error) {
	var c struct{ Status string }
	err := g.get("compare/"+url.PathEscape(base)+"..."+url.PathEscape(head), &c)
	return c.Status, err
}

func (g *restGitHub) mergeBase(head string) (string, error) {
	var c struct {
		MergeBase struct {
			SHA string `json:"sha"`
		} `json:"merge_base_commit"`
	}
	if err := g.get("compare/main..."+url.PathEscape(head), &c); err != nil {
		return "", err
	}
	if c.MergeBase.SHA == "" {
		return "", fmt.Errorf("GitHub names no commit of main that %s branched from", head)
	}
	return c.MergeBase.SHA, nil
}

// runs are the runs of builds.yml GitHub lists for the query, newest
// first, that built a push or the opening of a pull request of a branch of
// this repository. A fork's pull request, or a workflow started some other
// way, can run builds.yml at the same commit, and says nothing about a
// channel.
//
// main is built by a push and by nothing else. A pull request opened from
// main into another branch gives a run GitHub says is of main, at main's
// newest commit, but which builds the merge with that other branch. Whoever
// can push a branch would say what is signed and offered as main.
func (g *restGitHub) runs(q url.Values) ([]buildRun, error) {
	var got struct {
		Runs []struct {
			ID         int64     `json:"id"`
			Event      string    `json:"event"`
			Branch     string    `json:"head_branch"`
			HeadSHA    string    `json:"head_sha"`
			Status     string    `json:"status"`
			Conclusion string    `json:"conclusion"`
			Created    time.Time `json:"created_at"`
			Updated    time.Time `json:"updated_at"`
			HeadRepo   struct {
				FullName string `json:"full_name"`
			} `json:"head_repository"`
		} `json:"workflow_runs"`
	}
	if err := g.get("actions/workflows/builds.yml/runs?"+q.Encode(), &got); err != nil {
		return nil, err
	}
	var all []buildRun
	for _, r := range got.Runs {
		if r.HeadRepo.FullName != g.repo || r.Event != "push" && (r.Event != "pull_request" || r.Branch == "main") {
			continue
		}
		all = append(all, buildRun{id: strconv.FormatInt(r.ID, 10), commit: r.HeadSHA, status: r.Status,
			conclusion: r.Conclusion, created: r.Created, ended: r.Updated})
	}
	return all, nil
}

func (g *restGitHub) buildRun(commit string) (buildRun, error) {
	// A run made again is still one run.
	all, err := g.runs(url.Values{"head_sha": {commit}, "per_page": {"10"}})
	if err != nil || len(all) == 0 {
		return buildRun{}, err
	}
	return all[0], nil
}

func (g *restGitHub) finished(branch, published string) (buildRun, bool, error) {
	// The newest few: a commit that needed no build ends well and leaves
	// none, and the build before it is the branch's newest.
	all, err := g.runs(url.Values{"branch": {branch}, "status": {"success"}, "per_page": {"10"}})
	if err != nil {
		return buildRun{}, false, err
	}
	for _, r := range all {
		// What the run left is one request more, for every channel on
		// every publish run, and most of them find the build that is up.
		if published != "" && strings.HasPrefix(r.commit, published) {
			return r, true, nil
		}
		n, err := g.builds(r.id)
		if err != nil {
			return buildRun{}, false, err
		}
		if n > 0 {
			return r, true, nil
		}
	}
	return buildRun{}, false, nil
}

func (g *restGitHub) ready(commit string) (mark, error) {
	// Every status the commit was given, newest first.
	var all []status
	if err := g.get("commits/"+url.PathEscape(commit)+"/statuses?per_page=100", &all); err != nil {
		return mark{}, err
	}
	return markOf(all), nil
}

// readyContext is the name of the status a pull request reads to know
// its build is on the Updates page.
const readyContext = "Ready to update to"

func (g *restGitHub) setReady(commit, state, description, target string) error {
	fields := map[string]string{"state": state, "context": readyContext, "description": description}
	// Only an address: GitHub's statuses take a link or none.
	if target != "" {
		fields["target_url"] = target
	}
	body, _ := json.Marshal(fields)
	// The newest mark is the one that counts, so the same one twice says
	// the same. One broken publish may then count as several, which costs
	// the build an hour, see leftAlone.
	return g.steady(func() error {
		return g.once(http.MethodPost, "statuses/"+url.PathEscape(commit), body, "application/json", nil)
	})
}

func (g *restGitHub) pulls() ([]pull, error) {
	var all []pull
	for page := 1; ; page++ {
		var got []struct {
			Number  int
			Title   string
			Created time.Time `json:"created_at"`
			Head    struct {
				Ref, SHA string
				Repo     *struct {
					FullName string `json:"full_name"`
				}
			}
			Base struct{ Ref string }
		}
		if err := g.get("pulls?state=open&per_page=100&page="+strconv.Itoa(page), &got); err != nil {
			return nil, err
		}
		for _, p := range got {
			if p.Head.Repo == nil || p.Head.Repo.FullName != g.repo {
				continue
			}
			all = append(all, pull{number: p.Number, title: p.Title, head: p.Head.SHA, branch: p.Head.Ref, base: p.Base.Ref, created: p.Created})
		}
		if len(got) < 100 {
			return all, nil
		}
	}
}

func (g *restGitHub) builds(run string) (int, error) {
	var a struct {
		Artifacts []struct {
			Name    string
			Expired bool
		}
	}
	if err := g.get("actions/runs/"+url.PathEscape(run)+"/artifacts?per_page=100", &a); err != nil {
		return 0, err
	}
	n := 0
	for _, x := range a.Artifacts {
		if x.Name == "build" && !x.Expired {
			n++
		}
	}
	return n, nil
}

func (g *restGitHub) conflicts(number int) (bool, error) {
	var p struct {
		State string `json:"mergeable_state"`
	}
	err := g.get("pulls/"+strconv.Itoa(number), &p)
	// dirty is GitHub's word for a pull request with a merge conflict.
	return p.State == "dirty", err
}

// endedPulls reads the two hundred pull requests closed last, newest
// first. One of them that is a fork's says nothing about a channel and is
// read all the same: no fork's pull request has a channel of its own.
func (g *restGitHub) endedPulls() ([]endedPull, error) {
	var all []endedPull
	for page := 1; page <= 2; page++ {
		var got []struct {
			Number int
			Merged *time.Time `json:"merged_at"`
		}
		if err := g.get("pulls?state=closed&sort=updated&direction=desc&per_page=100&page="+strconv.Itoa(page), &got); err != nil {
			return nil, err
		}
		for _, p := range got {
			all = append(all, endedPull{number: p.Number, merged: p.Merged != nil})
		}
		if len(got) < 100 {
			break
		}
	}
	return all, nil
}

func (g *restGitHub) fileAt(name, commit string) ([]byte, error) {
	var f struct {
		Content  string
		Encoding string
	}
	if err := g.get("contents/"+name+"?ref="+url.QueryEscape(commit), &f); err != nil {
		return nil, err
	}
	if f.Encoding != "base64" {
		return nil, fmt.Errorf("%s at %s came as %q", name, commit, f.Encoding)
	}
	return decodeBase64Lines(f.Content)
}

// a release as GitHub gives it.
type devRelease struct {
	ID        int64      `json:"id"`
	UploadURL string     `json:"upload_url"`
	Assets    []devAsset `json:"assets"`
}

// devAsset is a file of a release as GitHub gives it.
type devAsset struct {
	ID      int64     `json:"id"`
	Name    string    `json:"name"`
	State   string    `json:"state"`
	Size    int64     `json:"size"`
	Created time.Time `json:"created_at"`
	Updated time.Time `json:"updated_at"`
}

// whole says whether the file is all there. An upload that failed at
// GitHub, a 502, may leave an empty file of its name, in the state
// starter, which holds the name until it is deleted.
func (a devAsset) whole() bool { return a.State == "" || a.State == "uploaded" }

// current reads the release from GitHub, every time, and keeps it for
// the uploads after it.
func (g *restGitHub) current() (devRelease, error) {
	g.mu.Lock()
	before := g.changed
	g.mu.Unlock()
	var r devRelease
	err := g.get("releases/tags/"+url.PathEscape(g.release.tag), &r)
	g.mu.Lock()
	defer g.mu.Unlock()
	// A read on its way while this program uploaded or removed a file
	// may or may not hold the change, so it is not kept, and the next
	// upload reads again.
	if err != nil || g.changed != before {
		g.read = nil
		return r, err
	}
	g.read = &devRelease{ID: r.ID, UploadURL: r.UploadURL, Assets: slices.Clone(r.Assets)}
	return r, nil
}

// cached is the release as it was last read and changed since, read from
// GitHub only when it was not read yet.
func (g *restGitHub) cached() (devRelease, error) {
	g.mu.Lock()
	if g.read != nil {
		r := devRelease{ID: g.read.ID, UploadURL: g.read.UploadURL, Assets: slices.Clone(g.read.Assets)}
		g.mu.Unlock()
		return r, nil
	}
	g.mu.Unlock()
	return g.current()
}

// track changes the release cached: the file named goes, and up, after
// an upload, comes in its place. An upload whose answer did not name the
// file leaves nothing to go by, so the next upload reads again.
func (g *restGitHub) track(name string, up *devAsset) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.changed++
	if g.read == nil {
		return
	}
	g.read.Assets = slices.DeleteFunc(g.read.Assets, func(a devAsset) bool { return a.Name == name })
	if up == nil {
		return
	}
	if up.ID == 0 || up.Name != name {
		g.read = nil
		return
	}
	g.read.Assets = append(g.read.Assets, *up)
}

func (g *restGitHub) assets() ([]asset, error) {
	r, err := g.current()
	if errors.Is(err, errNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r.files(true), nil
}

func (g *restGitHub) leftovers() ([]asset, error) {
	r, err := g.cached()
	if errors.Is(err, errNotFound) {
		return nil, nil
	}
	return r.files(false), err
}

// files are the files of the release that are all there, or those that
// are not, see whole.
func (r devRelease) files(whole bool) []asset {
	all := make([]asset, 0, len(r.Assets))
	for _, a := range r.Assets {
		if a.whole() == whole {
			all = append(all, asset{id: a.ID, name: a.Name, size: a.Size, created: a.Created, updated: a.Updated})
		}
	}
	return all
}

func (g *restGitHub) download(a asset) ([]byte, error) {
	data, err := g.fetch(a)
	for _, d := range pauses {
		if !errors.Is(err, errNotFound) {
			break
		}
		// A publish beside this one took the file away and put a new one
		// in its place, which GitHub's list of the release says up to half
		// a minute late. The new one is another file to GitHub, so it is
		// looked for by its name.
		g.pause(d, err)
		r, lost := g.current()
		if lost != nil {
			return nil, lost
		}
		on := func(name string) int {
			return slices.IndexFunc(r.Assets, func(b devAsset) bool { return b.Name == name && b.whole() })
		}
		if i := on(a.name); i >= 0 {
			a.id = r.Assets[i].ID
			data, err = g.fetch(a)
		} else if on(swapPrefix+a.name) < 0 {
			// Taken away for good, by the job that writes the list.
			break
		}
	}
	return data, err
}

// fetch reads the file a names, steady.
func (g *restGitHub) fetch(a asset) (data []byte, err error) {
	err = g.steady(func() (err error) { data, err = g.fetchOnce(a); return err })
	return data, err
}

func (g *restGitHub) fetchOnce(a asset) ([]byte, error) {
	ctx, done := context.WithTimeout(context.Background(), readsWithin)
	defer done()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.api+"/repos/"+g.repo+"/releases/assets/"+strconv.FormatInt(a.id, 10), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/octet-stream")
	if g.token != "" {
		req.Header.Set("Authorization", "Bearer "+g.token)
	}
	// GitHub answers with a redirect to where the file is stored, and Go
	// leaves the token behind when it follows one to another host.
	resp, err := g.client.Do(req)
	g.note(resp)
	if err != nil {
		return nil, fmt.Errorf("%w (%w)", err, errBroke)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("GitHub answered %s to the download of %s", resp.Status, a.name)
		switch {
		case resp.StatusCode == http.StatusNotFound:
			err = fmt.Errorf("%w (%w)", err, errNotFound)
		case resp.StatusCode >= 500:
			err = fmt.Errorf("%w (%w)", err, errBroke)
		}
		return nil, err
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("the download of %s was cut off: %w (%w)", a.name, err, errBroke)
	}
	return data, nil
}

// upload puts a file in the release in place of the one of the same
// name, see send.
func (g *restGitHub) upload(name string, data []byte) error { return g.send(name, data, true) }

// uploadNew uploads a file named by what it holds, a piece or a patch,
// unless the release holds it already. Builds are published side by
// side, so another publish may upload the same file at the same moment:
// GitHub refuses the second upload of a name, and the file there is the
// same file, so neither is taken away and the refusal is no failure.
// Only when the two were packed by different zstd packages is it another
// size than data. The parts then name a size the release does not have,
// and an app without the file downloads the build's packed zip instead.
func (g *restGitHub) uploadNew(name string, data []byte) error { return g.send(name, data, false) }

// send uploads a file, and again after a pause when that failed. Every try
// after the first goes by the release read anew, which shows what the
// failed one left there and what another job did meanwhile.
func (g *restGitHub) send(name string, data []byte, replace bool) error {
	for try := 0; ; try++ {
		err := g.put(name, data, replace)
		if err == nil || errors.Is(err, errScarce) {
			return err
		}
		// The name is taken by the publish beside this one, which may
		// still be uploading it, so it need not be whole yet.
		if !replace && errors.Is(err, errRefused) && g.holds(name, false) {
			return nil
		}
		if try == len(pauses) {
			return err
		}
		g.pause(pauses[try], err)
		if g.holds(name, true) && !replace {
			return nil
		}
	}
}

// holds says whether the release, read anew, has a file of the name, and
// with whole one that is all there.
func (g *restGitHub) holds(name string, whole bool) bool {
	r, err := g.current()
	return err == nil && slices.ContainsFunc(r.Assets, func(a devAsset) bool {
		return a.Name == name && (a.whole() || !whole)
	})
}

// errScarce is few requests left of GitHub's rate limit.
var errScarce = errors.New("too few requests are left of GitHub's rate limit to replace a file")

// scarce says whether GitHub's rate limit may end within the few requests
// a file is replaced with, which would leave the release with neither the
// old one nor the new, for as long as the limit lasts, up to an hour.
// Other jobs count against the same limit, so it asks for a margin.
func (g *restGitHub) scarce() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	left, err := strconv.Atoi(g.used.left)
	return err == nil && left < 50
}

// swapPrefix starts the name a file goes up under while the one it
// replaces is still there. Nothing reads a file of such a name, and one a
// failed upload left is taken away by the next upload of the name, or by
// the job that writes the list, see removeUnreachable.
const swapPrefix = "next-"

// put uploads a file to the release, made first when there is none. With
// replace it takes the place of a file of the same name. GitHub cannot do
// that in one step, so it goes up under a name of its own first, and only
// once it is there does the old one go and the new one take the name: a
// failed upload leaves the old file as it was. put goes by the release
// cached, so an upload is one request, three with a file to replace. Each
// is sent once: send tries again from the top, by what is there then.
func (g *restGitHub) put(name string, data []byte, replace bool) error {
	r, err := g.cached()
	if errors.Is(err, errNotFound) {
		body, _ := json.Marshal(map[string]any{
			"tag_name": g.release.tag, "target_commitish": "main", "name": g.release.title,
			"prerelease": true, "make_latest": "false", "body": g.release.body,
		})
		if err := g.call(http.MethodPost, "releases", body, "application/json", nil); err != nil {
			// Made by a run beside this one, which is as good.
			if r, err = g.current(); err != nil {
				return err
			}
		} else if r, err = g.current(); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	var old *asset
	for _, a := range r.Assets {
		switch {
		case a.Name == name && a.whole():
			if !replace {
				return nil
			}
			old = &asset{id: a.ID, name: a.Name}
		case a.Name == name || a.Name == swapPrefix+name:
			// What an upload that failed left.
			if err := g.removeOnce(asset{id: a.ID, name: a.Name}); err != nil {
				return err
			}
		}
	}
	if old == nil {
		_, err := g.post(r, name, data)
		return err
	}
	if g.scarce() {
		return errScarce
	}
	up, err := g.post(r, swapPrefix+name, data)
	if err != nil {
		return err
	}
	if up.ID == 0 {
		return fmt.Errorf("GitHub did not say which file it made of %s", swapPrefix+name)
	}
	if err := g.removeOnce(*old); err != nil {
		return err
	}
	return g.rename(up, name)
}

// post uploads a file to the release r under a name nothing there has,
// and hands back what GitHub made of it, empty when it did not say.
func (g *restGitHub) post(r devRelease, name string, data []byte) (devAsset, error) {
	at, _, _ := strings.Cut(r.UploadURL, "{")
	kind := "application/octet-stream"
	switch path.Ext(name) {
	case ".json":
		kind = "application/json"
	case ".zip":
		kind = "application/zip"
	}
	var said []byte
	if err := g.call(http.MethodPost, at+"?name="+url.QueryEscape(name), data, kind, &said); err != nil {
		return devAsset{}, err
	}
	var up devAsset
	if json.Unmarshal(said, &up) != nil || up.ID == 0 {
		up = devAsset{}
	}
	g.track(name, &up)
	return up, nil
}

// rename gives a file of the release another name.
func (g *restGitHub) rename(a devAsset, name string) error {
	body, _ := json.Marshal(map[string]string{"name": name})
	if err := g.once(http.MethodPatch, "releases/assets/"+strconv.FormatInt(a.ID, 10), body, "application/json", nil); err != nil {
		return err
	}
	g.track(a.Name, nil)
	a.Name = name
	g.track(name, &a)
	return nil
}

func (g *restGitHub) remove(a asset) error {
	return g.steady(func() error { return g.removeOnce(a) })
}

func (g *restGitHub) removeOnce(a asset) error {
	err := g.once(http.MethodDelete, "releases/assets/"+strconv.FormatInt(a.id, 10), nil, "", nil)
	if errors.Is(err, errNotFound) {
		err = nil
	}
	if err == nil {
		g.track(a.name, nil)
	}
	return err
}

func (g *restGitHub) waiting() ([]waitingRun, error) {
	var runs struct {
		Runs []struct {
			ID      int64     `json:"id"`
			Created time.Time `json:"created_at"`
		} `json:"workflow_runs"`
	}
	if err := g.get("actions/workflows/publish.yml/runs?status=waiting&per_page=100", &runs); err != nil {
		return nil, err
	}
	all := make([]waitingRun, 0, len(runs.Runs))
	for _, r := range runs.Runs {
		all = append(all, waitingRun{id: r.ID, created: r.Created})
	}
	return all, nil
}

// publishJobName is what publish.yml calls the job that publishes a
// channel, before the channel's name.
const publishJobName = "Publish "

func (g *restGitHub) publishing() ([]publishJob, error) {
	var all []publishJob
	seen := map[int64]bool{}
	// A run whose publish job waits for a runner is queued, or in
	// progress once a job of it ran, and one that waits for the channel's
	// queue is pending, so all three are asked. Few runs of publish.yml
	// are unfinished at a time, so one page each holds them.
	for _, status := range []string{"queued", "in_progress", "pending"} {
		var runs struct {
			Runs []struct {
				ID int64 `json:"id"`
			} `json:"workflow_runs"`
		}
		if err := g.get("actions/workflows/publish.yml/runs?status="+status+"&per_page=100", &runs); err != nil {
			return nil, err
		}
		for _, r := range runs.Runs {
			if seen[r.ID] {
				continue
			}
			seen[r.ID] = true
			var jobs struct {
				Jobs []struct {
					Name     string    `json:"name"`
					Status   string    `json:"status"`
					RunnerID int64     `json:"runner_id"`
					Started  time.Time `json:"started_at"`
				} `json:"jobs"`
			}
			if err := g.get("actions/runs/"+strconv.FormatInt(r.ID, 10)+"/jobs?per_page=100", &jobs); err != nil {
				return nil, err
			}
			for _, j := range jobs.Jobs {
				channel, ok := strings.CutPrefix(j.Name, publishJobName)
				if !ok || j.Status == "completed" {
					continue
				}
				// GitHub gives a job that waits a start too, so only one
				// with a runner has begun.
				p := publishJob{channel: channel}
				if j.RunnerID != 0 {
					p.began = j.Started
				}
				all = append(all, p)
			}
		}
	}
	return all, nil
}

func (g *restGitHub) cancel(run int64) error {
	return g.call(http.MethodPost, "actions/runs/"+strconv.FormatInt(run, 10)+"/cancel", nil, "", nil)
}

func (g *restGitHub) failedJobs(run int64) ([]job, error) {
	var jobs struct {
		Jobs []struct {
			Name       string  `json:"name"`
			Conclusion *string `json:"conclusion"`
			URL        string  `json:"html_url"`
			RunnerID   *int64  `json:"runner_id"`
			Steps      []struct {
				Status string `json:"status"`
			} `json:"steps"`
		} `json:"jobs"`
	}
	// latest leaves out the tries before a job was run again.
	if err := g.get("actions/runs/"+strconv.FormatInt(run, 10)+"/jobs?filter=latest&per_page=100", &jobs); err != nil {
		return nil, err
	}
	var failed []job
	for _, j := range jobs.Jobs {
		lost := false
		for _, s := range j.Steps {
			lost = lost || s.Status == "in_progress"
		}
		switch {
		case j.Conclusion == nil:
		case *j.Conclusion == "failure":
			failed = append(failed, job{name: j.Name, url: j.URL, lost: lost})
		// No runner took it, so it has no runner and ran no step. GitHub
		// gives up after about 15 minutes and calls it cancelled.
		case *j.Conclusion == "cancelled" && (j.RunnerID == nil || *j.RunnerID == 0) && len(j.Steps) == 0:
			failed = append(failed, job{name: j.Name, url: j.URL, unrun: true})
		// It ran and was cut off, mostly by its time limit. A run somebody stopped
		// does not reach failed, see tell in the nightly workflows.
		case *j.Conclusion == "cancelled" || *j.Conclusion == "timed_out":
			failed = append(failed, job{name: j.Name, url: j.URL, late: true, lost: lost})
		}
	}
	return failed, nil
}

func (g *restGitHub) startPublish() error {
	// A run too many finds nothing left to do.
	return g.steady(func() error {
		return g.once(http.MethodPost, "actions/workflows/publish.yml/dispatches", []byte(`{"ref":"main"}`), "application/json", nil)
	})
}

func (g *restGitHub) rerunFailed(run int64) error {
	return g.call(http.MethodPost, "actions/runs/"+strconv.FormatInt(run, 10)+"/rerun-failed-jobs", nil, "", nil)
}

// workflowAuthor is who an issue a workflow opens with its own token
// belongs to. Only its issues are looked through, so an issue a person
// gave the same title is never written into.
const workflowAuthor = "github-actions[bot]"

func (g *restGitHub) openIssue(title string) (int, error) {
	for page := 1; ; page++ {
		var got []struct {
			Number int
			Title  string
			Pull   *struct{} `json:"pull_request"`
		}
		q := url.Values{"state": {"open"}, "creator": {workflowAuthor}, "per_page": {"100"}, "page": {strconv.Itoa(page)}}
		if err := g.get("issues?"+q.Encode(), &got); err != nil {
			return 0, err
		}
		for _, i := range got {
			if i.Pull == nil && i.Title == title {
				return i.Number, nil
			}
		}
		if len(got) < 100 {
			return 0, nil
		}
	}
}

func (g *restGitHub) newIssue(title, body string, labels []string) (int, error) {
	fields, _ := json.Marshal(map[string]any{"title": title, "body": body, "labels": labels})
	var made struct{ Number int }
	err := g.call(http.MethodPost, "issues", fields, "application/json", &made)
	return made.Number, err
}

func (g *restGitHub) comment(number int, body string) error {
	fields, _ := json.Marshal(map[string]string{"body": body})
	return g.call(http.MethodPost, "issues/"+strconv.Itoa(number)+"/comments", fields, "application/json", nil)
}

func (g *restGitHub) comments(number int) (string, error) {
	var all strings.Builder
	for page := 1; ; page++ {
		var got []struct{ Body string }
		if err := g.get("issues/"+strconv.Itoa(number)+"/comments?per_page=100&page="+strconv.Itoa(page), &got); err != nil {
			return "", err
		}
		for _, c := range got {
			all.WriteString(c.Body + "\n")
		}
		if len(got) < 100 {
			return all.String(), nil
		}
	}
}

func (g *restGitHub) editIssue(number int, body string) error {
	fields, _ := json.Marshal(map[string]string{"body": body})
	return g.call(http.MethodPatch, "issues/"+strconv.Itoa(number), fields, "application/json", nil)
}

func (g *restGitHub) closeIssue(number int, why string) error {
	if err := g.comment(number, why); err != nil {
		return err
	}
	fields, _ := json.Marshal(map[string]string{"state": "closed", "state_reason": "completed"})
	return g.call(http.MethodPatch, "issues/"+strconv.Itoa(number), fields, "application/json", nil)
}
