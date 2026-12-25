package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeGitHub answers what a test says GitHub knows, and keeps the release
// dev in memory. A commit missing from a map is one GitHub has nothing
// on. down makes every call fail, the way they do when GitHub is down.
type fakeGitHub struct {
	mu       sync.Mutex
	main     string
	shorts   map[string]string   // a shortened commit to its whole name
	compares map[string]string   // base...head to GitHub's word
	bases    map[string]string   // a commit to main's commit it branched from
	done     map[string]buildRun // a branch's newest build that ended well and left one
	up       map[string]string   // a branch to the commit finished was told is up
	readies  map[string]string   // a commit's Ready to update to, a failure a refusal unless marks says otherwise
	marks    map[string][]status // the ones set through the fake, newest first
	runs     map[string]buildRun // a commit's newest build
	ended    []endedPull
	dirty    map[int]bool
	stuck    []waitingRun
	underWay []publishJob
	open     []pull
	zips     map[string]int // a run of builds.yml to the builds it left
	files    map[string]string
	release  map[string]asset
	data     map[string][]byte
	at       time.Time       // when a mark is set, now for zero
	left     []asset         // the empty files of uploads that failed
	jobs     map[int64][]job // a run to its jobs that failed
	issues   map[string]int  // the open issues a workflow opened, by title
	said     map[int]string  // the comments of an issue or a pull request
	down     bool
	// What was done, in order, for the tests to read.
	did []string
	ids int64
}

// noWait stands in for the pauses before GitHub is asked again.
func noWait(time.Duration) {}

var errDown = errors.New("GitHub is down")

func (f *fakeGitHub) failing() error {
	if f.down {
		return errDown
	}
	return nil
}

func (f *fakeGitHub) mainCommit() (string, error) { return f.main, f.failing() }

func (f *fakeGitHub) commit(short string) (string, error) {
	if s, ok := f.shorts[short]; ok {
		return s, f.failing()
	}
	return "", errors.Join(f.failing(), errNotFound)
}

func (f *fakeGitHub) compare(base, head string) (string, error) {
	return f.compares[base+"..."+head], f.failing()
}

func (f *fakeGitHub) mergeBase(head string) (string, error) {
	if b, ok := f.bases[head]; ok {
		return b, f.failing()
	}
	return "", errNotFound
}

func (f *fakeGitHub) finished(branch, published string) (buildRun, bool, error) {
	f.mu.Lock()
	if f.up == nil {
		f.up = map[string]string{}
	}
	f.up[branch] = published
	f.mu.Unlock()
	r, ok := f.done[branch]
	return r, ok, f.failing()
}

func (f *fakeGitHub) ready(commit string) (mark, error) {
	if set := f.marks[commit]; len(set) > 0 {
		return markOf(set), f.failing()
	}
	return mark{state: f.readies[commit], refused: f.readies[commit] == "failure"}, f.failing()
}

func (f *fakeGitHub) setReady(commit, state, description, target string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readies == nil {
		f.readies = map[string]string{}
	}
	if f.marks == nil {
		f.marks = map[string][]status{}
	}
	at := f.at
	if at.IsZero() {
		at = now
	}
	f.marks[commit] = append([]status{{Context: readyContext, State: state, Description: description, Created: at}}, f.marks[commit]...)
	f.readies[commit] = state
	f.did = append(f.did, fmt.Sprintf("mark %s %s: %s %s", commit, state, description, target))
	return f.failing()
}

func (f *fakeGitHub) pulls() ([]pull, error) { return f.open, f.failing() }

func (f *fakeGitHub) builds(run string) (int, error) { return f.zips[run], f.failing() }

func (f *fakeGitHub) fileAt(name, commit string) ([]byte, error) {
	if d, ok := f.files[name+"@"+commit]; ok {
		return []byte(d), f.failing()
	}
	return nil, errNotFound
}

func (f *fakeGitHub) assets() ([]asset, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var all []asset
	for _, a := range f.release {
		all = append(all, a)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].name < all[j].name })
	return all, f.failing()
}

func (f *fakeGitHub) leftovers() ([]asset, error) { return f.left, f.failing() }

func (f *fakeGitHub) startPublish() error {
	f.did = append(f.did, "start publish.yml")
	return f.failing()
}

func (f *fakeGitHub) download(a asset) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.data[a.name], f.failing()
}

// put is a file in the release, made at a time the test says.
func (f *fakeGitHub) put(name string, data []byte, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.release == nil {
		f.release, f.data = map[string]asset{}, map[string][]byte{}
	}
	f.ids++
	f.release[name] = asset{id: f.ids, name: name, size: int64(len(data)), created: at, updated: at}
	f.data[name] = data
}

// now is when the fake says a file is uploaded.
var now = time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)

func (f *fakeGitHub) upload(name string, data []byte) error {
	if err := f.failing(); err != nil {
		return err
	}
	f.put(name, data, now)
	f.mu.Lock()
	f.did = append(f.did, "upload "+name)
	f.mu.Unlock()
	return nil
}

func (f *fakeGitHub) uploadNew(name string, data []byte) error {
	f.mu.Lock()
	_, there := f.release[name]
	f.mu.Unlock()
	if there {
		return f.failing()
	}
	return f.upload(name, data)
}

func (f *fakeGitHub) remove(a asset) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.release, a.name)
	delete(f.data, a.name)
	f.did = append(f.did, "remove "+a.name)
	return f.failing()
}

func (f *fakeGitHub) failedJobs(run int64) ([]job, error) { return f.jobs[run], f.failing() }

func (f *fakeGitHub) rerunFailed(run int64) error {
	f.did = append(f.did, fmt.Sprintf("rerun %d", run))
	return f.failing()
}

func (f *fakeGitHub) buildRun(commit string) (buildRun, error) { return f.runs[commit], f.failing() }

func (f *fakeGitHub) endedPulls() ([]endedPull, error) { return f.ended, f.failing() }

func (f *fakeGitHub) conflicts(number int) (bool, error) { return f.dirty[number], f.failing() }

func (f *fakeGitHub) waiting() ([]waitingRun, error) { return f.stuck, f.failing() }

func (f *fakeGitHub) publishing() ([]publishJob, error) { return f.underWay, f.failing() }

func (f *fakeGitHub) cancel(run int64) error {
	f.did = append(f.did, fmt.Sprint("cancel ", run))
	return f.failing()
}

func (f *fakeGitHub) openIssue(title string) (int, error) { return f.issues[title], f.failing() }

func (f *fakeGitHub) newIssue(title, body string, labels []string) (int, error) {
	if err := f.failing(); err != nil {
		return 0, err
	}
	if f.issues == nil {
		f.issues = map[string]int{}
	}
	f.ids++
	f.issues[title] = int(f.ids)
	f.did = append(f.did, fmt.Sprintf("open #%d %q %v\n%s", f.ids, title, labels, body))
	return int(f.ids), nil
}

func (f *fakeGitHub) comment(number int, body string) error {
	f.did = append(f.did, fmt.Sprintf("comment #%d\n%s", number, body))
	if f.said == nil {
		f.said = map[int]string{}
	}
	f.said[number] += body + "\n"
	return f.failing()
}

func (f *fakeGitHub) comments(number int) (string, error) { return f.said[number], f.failing() }

func (f *fakeGitHub) editIssue(number int, body string) error {
	f.did = append(f.did, fmt.Sprintf("edit #%d %s", number, body))
	return f.failing()
}

func (f *fakeGitHub) closeIssue(number int, why string) error {
	for title, n := range f.issues {
		if n == number {
			delete(f.issues, title)
		}
	}
	f.did = append(f.did, fmt.Sprintf("close #%d %s", number, why))
	return f.failing()
}

// A build is published for main or a pull request only when that
// channel's history holds its commit. A tag named main, pushed at any
// commit, reads to GitHub like a push to main.
func TestOnlyACommitItsChannelHoldsIsPublished(t *testing.T) {
	t.Parallel()
	gh := &fakeGitHub{
		main: "m2",
		compares: map[string]string{
			"m1...m2": "ahead", "m2...m2": "identical", "x...m2": "diverged",
			"p1...p2": "ahead", "p2...p2": "identical", "old...p2": "diverged",
		},
	}
	cases := []struct {
		name, channel, commit, head string
		refused                     string
	}{
		{"main's newest commit", "main", "m2", "", ""},
		{"an older commit of main, built late", "main", "m1", "", ""},
		{"a tag called main at another commit", "main", "x", "", "is not in main's history"},
		// main is always read from GitHub, whatever head is said.
		{"a tag called main that names its own commit as main's", "main", "x", "x", "is not in main's history"},
		{"a pull request's newest commit", "pr-7", "p2", "p2", ""},
		{"an older commit of a pull request", "pr-7", "p1", "p2", ""},
		{"a commit the pull request rewrote away", "pr-7", "old", "p2", "is not in the history of pr-7's newest commit"},
		{"a pull request with no newest commit said", "pr-7", "p2", "", "say the newest commit"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := held(gh, c.channel, c.commit, c.head)
			switch {
			case c.refused == "" && err != nil:
				t.Errorf("refused: %v", err)
			case c.refused != "" && (err == nil || !strings.Contains(err.Error(), c.refused)):
				t.Errorf("said %v, want it refused because it %s", err, c.refused)
			}
		})
	}
	down := &fakeGitHub{down: true}
	for _, channel := range []string{"main", "pr-7"} {
		if err := held(down, channel, "m2", "m2"); err == nil {
			t.Errorf("with GitHub down, %s's build was taken as %s's", channel, channel)
		}
	}
}

// A build that ended without one is no longer said to be coming, so the
// Updates page stops saying "A newer commit is being built", #840, and one
// whose publish broke is, until it broke mostBroken times. Every doubt
// says it is coming, which is how it was before.
func TestABuildThatEndedIsNotComing(t *testing.T) {
	t.Parallel()
	well := buildRun{status: "completed", conclusion: "success", ended: now}
	broke := status{Context: readyContext, State: "failure", Description: "Not published: a step of its publishing failed, see the run", Created: now}
	refused := status{Context: readyContext, State: "failure", Description: refusedMark + "it reads the screen", Created: now}
	going := status{Context: readyContext, State: "pending", Created: now}
	old := well
	old.ended = now.Add(-zipKept - time.Minute)
	for _, c := range []struct {
		name  string
		run   buildRun
		marks []status
		gone  bool
		built bool
	}{
		{"a build that failed", buildRun{status: "completed", conclusion: "failure"}, nil, true, false},
		{"a build cancelled by hand", buildRun{status: "completed", conclusion: "cancelled"}, nil, true, false},
		{"a build that timed out", buildRun{status: "completed", conclusion: "timed_out"}, nil, true, false},
		{"a build still running", buildRun{status: "in_progress"}, nil, false, false},
		{"a build waiting for a runner", buildRun{status: "queued"}, nil, false, false},
		{"a commit with no build yet", buildRun{}, nil, false, false},
		{"a build that ended well, being published", well, nil, false, true},
		{"a build that was refused", well, []status{refused}, true, false},
		{"a build whose publish broke once", well, []status{broke}, false, true},
		{"a build published again", well, []status{going, broke, broke}, false, true},
		{"a build whose zip GitHub has removed", old, nil, true, false},
		{"a build whose publish broke three times", well, []status{broke, broke, broke}, true, false},
	} {
		gh := &fakeGitHub{runs: map[string]buildRun{"c": c.run}, marks: map[string][]status{"c": c.marks}}
		if got, why := comingOf(gh, "c", now); got.gone != c.gone || got.built.IsZero() == c.built {
			t.Errorf("%s: said gone %v, built %v, %s, want %v, %v", c.name, got.gone, got.built, why, c.gone, c.built)
		}
	}
	if got, _ := comingOf(&fakeGitHub{down: true}, "c", now); got.gone {
		t.Error("with GitHub down, a build was said to have ended")
	}
}

// What the release tool asks GitHub's REST API, and how it reads the
// answers, against a server that answers the way GitHub does, so the
// fake the other tests use stands for something real.
func TestGitHubIsAskedWhatTheToolNeeds(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var heard []string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		heard = append(heard, strings.TrimSpace(r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("Content-Type")+" "+string(body)))
		mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer t" && !strings.HasPrefix(r.URL.Path, "/stored/") {
			http.Error(w, "no token", http.StatusUnauthorized)
			return
		}
		answer := map[string]string{
			"/repos/o/r/git/ref/heads/main": `{"object":{"sha":"m2"}}`,
			"/repos/o/r/commits/abc":        `{"sha":"abcdef"}`,
			"/repos/o/r/compare/m1...m2":    `{"status":"ahead"}`,
			// Refused now, after a publish that broke, both newest first.
			"/repos/o/r/commits/c/statuses": `[{"context":"build","state":"success"},{"context":"Ready to update to","state":"failure","description":"Not signed: it reads the screen"},` +
				`{"context":"Ready to update to","state":"pending","description":"Being published again"},` +
				`{"context":"Ready to update to","state":"failure","description":"Not published: a step of its publishing failed, see the run","created_at":"2026-11-14T12:00:00Z"},{"context":"build","state":"failure"}]`,
			"/repos/o/r/actions/workflows/builds.yml/runs": `{"workflow_runs":[` +
				`{"id":4,"event":"schedule","head_sha":"x","status":"completed","conclusion":"cancelled","head_repository":{"full_name":"o/r"}},` +
				`{"id":9,"event":"push","head_sha":"y","status":"completed","conclusion":"success","head_repository":{"full_name":"fork/r"}},` +
				`{"id":5,"event":"push","head_sha":"c","status":"completed","conclusion":"success","created_at":"2026-11-14T10:00:00Z","updated_at":"2026-11-14T10:05:00Z","head_repository":{"full_name":"o/r"}}]}`,
			"/repos/o/r/pulls/7":                            `{"mergeable_state":"dirty"}`,
			"/repos/o/r/actions/workflows/publish.yml/runs": `{"workflow_runs":[{"id":44,"created_at":"2026-11-14T10:00:00Z"}]}`,
			"/repos/o/r/pulls": `[{"number":7,"title":"T","created_at":"2026-11-14T10:00:00Z","base":{"ref":"main"},"head":{"ref":"b","sha":"h","repo":{"full_name":"o/r"}}},` +
				`{"number":8,"title":"F","head":{"ref":"b","sha":"f","repo":{"full_name":"fork/r"}}},` +
				`{"number":9,"title":"G","head":{"ref":"g","sha":"g","repo":null}}]`,
			"/repos/o/r/actions/runs/5/artifacts": `{"artifacts":[{"name":"build","expired":false},{"name":"build","expired":true},{"name":"logs","expired":false}]}`,
			"/repos/o/r/contents/engine/doc.go":   `{"encoding":"base64","content":"Y29uc3QgVmVyc2lv\nbiA9ICIwLjMuMCIK\n"}`,
			"/repos/o/r/releases/tags/dev":        `{"id":1,"upload_url":"` + srv.URL + `/uploads/1/assets{?name,label}","assets":[{"id":3,"name":"channel-main.json","size":8,"created_at":"2026-11-14T10:00:00Z","updated_at":"2026-11-14T11:00:00Z"}]}`,
			"/repos/o/r/actions/runs/6/jobs": `{"jobs":[{"name":"unit","conclusion":"failure","html_url":"u"},{"name":"outside","conclusion":"timed_out","html_url":"o"},` +
				`{"name":"image","conclusion":"success","html_url":"i"},{"name":"late","conclusion":null,"html_url":"l"},` +
				// As GitHub leaves a job its time limit ended.
				`{"name":"linux","conclusion":"cancelled","html_url":"s","runner_id":1000090812,"steps":[{"name":"Set up job","status":"completed"},{"name":"prepare","status":"in_progress"}]},` +
				// Each with one sign of a runner, so each sign counts.
				`{"name":"begun","conclusion":"cancelled","html_url":"b","runner_id":1000090813,"steps":[]},` +
				`{"name":"stepped","conclusion":"cancelled","html_url":"t","runner_id":0,"steps":[{"name":"Set up job"}]},` +
				// As GitHub leaves a job no machine took.
				`{"name":"app","conclusion":"cancelled","html_url":"a","runner_id":0,"runner_name":"","steps":[]}]}`,
			"/repos/o/r/issues": `[{"number":20,"title":"Nightly on a Mac failed on main","pull_request":{}},{"number":21,"title":"Nightly on a Mac failed"},` +
				`{"number":22,"title":"Nightly on a Mac failed on main"}]`,
			"/repos/o/r/issues/7/comments": `[{"body":"first"},{"body":"<!-- conflicts h m2 -->"}]`,
			"/stored/3":                    `an entry`,
		}[r.URL.Path]
		if r.URL.Path == "/repos/o/r/pulls" && r.URL.Query().Get("state") == "closed" {
			answer = `[{"number":5,"merged_at":"2026-11-29T10:00:00Z"},{"number":4,"merged_at":null}]`
		}
		switch {
		case r.URL.Path == "/repos/o/r/releases/assets/3" && r.Method == http.MethodGet:
			http.Redirect(w, r, srv.URL+"/stored/3", http.StatusFound)
		case r.URL.Path == "/repos/o/r/issues" && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"number":23}`))
		case r.URL.Path == "/uploads/1/assets":
			w.WriteHeader(http.StatusCreated)
			_, _ = fmt.Fprintf(w, `{"id":4,"name":%q}`, r.URL.Query().Get("name"))
		case r.Method != http.MethodGet:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte("{}"))
		case answer == "":
			http.NotFound(w, r)
		default:
			_, _ = w.Write([]byte(answer))
		}
	}))
	t.Cleanup(srv.Close)
	gh := &restGitHub{api: srv.URL, repo: "o/r", token: "t", client: srv.Client(), release: devBuilds, wait: noWait}

	check := func(what string, got, want any, err error) {
		t.Helper()
		if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s read as %v, %v, want %v", what, got, err, want)
		}
	}
	m, err := gh.mainCommit()
	check("main's commit", m, "m2", err)
	c, err := gh.commit("abc")
	check("a shortened commit", c, "abcdef", err)
	s, err := gh.compare("m1", "m2")
	check("the compare", s, "ahead", err)
	became, err := gh.ready("c")
	check("Ready to update to", became, mark{state: "failure", refused: true, broke: 1, last: now}, err)
	// Only a run of a push or an opening, of this repository, that left
	// a build. A run of a schedule, or of a fork, says nothing of a
	// channel.
	r, ok, err := gh.finished("b", "")
	check("a branch's newest finished build", fmt.Sprint(r.id, " ", r.commit, " ", r.created.Format(time.RFC3339), " ", ok), "5 c 2026-11-14T10:00:00Z true", err)
	// A run of the commit that is up already is taken as it is: what it
	// left is not asked for.
	mu.Lock()
	heard = nil
	mu.Unlock()
	r, ok, err = gh.finished("b", "c")
	check("a branch's newest build, the one that is up", fmt.Sprint(r.id, " ", r.commit, " ", ok), "5 c true", err)
	mu.Lock()
	if want := []string{"GET /repos/o/r/actions/workflows/builds.yml/runs?branch=b&per_page=10&status=success"}; !slices.Equal(heard, want) {
		t.Errorf("for the build that is up GitHub heard %q, want %q", heard, want)
	}
	mu.Unlock()
	ps, err := gh.pulls()
	check("the open pull requests of this repository", ps, []pull{{number: 7, title: "T", head: "h", branch: "b", base: "main", created: time.Date(2026, 11, 14, 10, 0, 0, 0, time.UTC)}}, err)
	said, err := gh.comments(7)
	check("what a pull request was told", strings.Contains(said, "first") && strings.Contains(said, conflictMark("h", "m2")), true, err)
	es, err := gh.endedPulls()
	check("the pull requests that ended, and which were merged", es, []endedPull{{number: 5, merged: true}, {number: 4, merged: false}}, err)
	d, err := gh.conflicts(7)
	check("a conflict", d, true, err)
	w, err := gh.waiting()
	check("the publish runs that wait", len(w), 1, err)
	last, err := gh.buildRun("c")
	check("a commit's newest build", fmt.Sprint(last.status, " ", last.conclusion, " ", last.ended.Format(time.RFC3339)), "completed success 2026-11-14T10:05:00Z", err)
	n, err := gh.builds("5")
	check("the builds a run left", n, 1, err)
	doc, err := gh.fileAt("engine/doc.go", "c")
	check("a file at a commit", string(doc), "const Version = \"0.3.0\"\n", err)
	as, err := gh.assets()
	check("the release's files", len(as), 1, err)
	check("the size of a file of the release", as[0].size, int64(8), err)
	b, err := gh.download(as[0])
	check("a file of the release, where it is stored", string(b), "an entry", err)
	js, err := gh.failedJobs(6)
	check("the jobs of a run that failed, ran out of time, lost their machine or found no runner", js, []job{{name: "unit", url: "u"}, {name: "outside", url: "o", late: true}, {name: "linux", url: "s", late: true, lost: true},
		{name: "begun", url: "b", late: true}, {name: "stepped", url: "t", late: true}, {name: "app", url: "a", unrun: true}}, err)
	mu.Lock()
	asked := heard[len(heard)-1]
	mu.Unlock()
	if !strings.Contains(asked, "actions/runs/6/jobs") {
		t.Errorf("the jobs were asked for as %q", asked)
	}
	// A pull request of the same title is no issue, and nor is one whose
	// title only starts the same.
	i, err := gh.openIssue("Nightly on a Mac failed on main")
	check("the open issue of that title a workflow opened", i, 22, err)
	mu.Lock()
	asked = heard[len(heard)-1]
	mu.Unlock()
	if want := "GET /repos/o/r/issues?creator=github-actions%5Bbot%5D&page=1&per_page=100&state=open"; asked != want {
		t.Errorf("the open issues were asked for as %q, want %q, only those a workflow opened", asked, want)
	}
	if _, err := gh.compare("x", "y"); !errors.Is(err, errNotFound) {
		t.Errorf("a compare GitHub had no answer to said %v", err)
	}

	heard = nil
	for _, err := range []error{
		gh.setReady("c", "success", "On the Updates page as pr-7", ""),
		gh.upload("channel-main.json", []byte("new")),
		gh.comment(22, "Failed again"),
		gh.editIssue(22, "Now"),
		gh.closeIssue(22, "Done"),
		gh.rerunFailed(6),
		gh.startPublish(),
		gh.cancel(44),
	} {
		if err != nil {
			t.Error(err)
		}
	}
	want := []string{
		`POST /repos/o/r/statuses/c application/json {"context":"Ready to update to","description":"On the Updates page as pr-7","state":"success"}`,
		// The release was read for its files above, and an upload goes
		// by that read. The file of the same name goes only once the new
		// one is there.
		`POST /uploads/1/assets?name=next-channel-main.json application/json new`,
		`DELETE /repos/o/r/releases/assets/3`,
		`PATCH /repos/o/r/releases/assets/4 application/json {"name":"channel-main.json"}`,
		`POST /repos/o/r/issues/22/comments application/json {"body":"Failed again"}`,
		`PATCH /repos/o/r/issues/22 application/json {"body":"Now"}`,
		`POST /repos/o/r/issues/22/comments application/json {"body":"Done"}`,
		`PATCH /repos/o/r/issues/22 application/json {"state":"closed","state_reason":"completed"}`,
		`POST /repos/o/r/actions/runs/6/rerun-failed-jobs`,
		`POST /repos/o/r/actions/workflows/publish.yml/dispatches application/json {"ref":"main"}`,
		`POST /repos/o/r/actions/runs/44/cancel`,
		`POST /repos/o/r/issues application/json {"body":"B","labels":["tests"],"title":"T"}`,
	}
	if n, err := gh.newIssue("T", "B", []string{"tests"}); err != nil || n != 23 {
		t.Errorf("a new issue read as #%d, %v, want #23", n, err)
	}
	if !slices.Equal(heard, want) {
		t.Errorf("GitHub heard\n  %s\nwant\n  %s", strings.Join(heard, "\n  "), strings.Join(want, "\n  "))
	}
}

// saying is GitHub giving each address, with its status when it asks for
// one, the answer written for it.
func saying(t *testing.T, answers map[string]string) *restGitHub {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer, ok := answers[strings.TrimPrefix(r.URL.Path, "/repos/o/r/")+"?"+r.URL.Query().Get("status")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)
	return &restGitHub{api: srv.URL, repo: "o/r", client: srv.Client(), release: devBuilds, wait: noWait}
}

// The jobs that publish a channel and have not ended, of every run that has
// not, each run once, and when each got its machine. GitHub gives a job
// that waits for one a start too.
func TestThePublishesUnderWayAreReadFromTheirJobs(t *testing.T) {
	t.Parallel()
	got, err := saying(t, map[string]string{
		"actions/workflows/publish.yml/runs?queued":      `{"workflow_runs":[{"id":1}]}`,
		"actions/workflows/publish.yml/runs?in_progress": `{"workflow_runs":[{"id":1},{"id":2}]}`,
		"actions/workflows/publish.yml/runs?pending":     `{"workflow_runs":[]}`,
		"actions/runs/1/jobs?": `{"jobs":[{"name":"plan","status":"in_progress","runner_id":5,"started_at":"2026-12-02T15:00:00Z"},` +
			`{"name":"Publish main","status":"queued","runner_id":0,"started_at":"2026-12-02T15:00:00Z"},` +
			`{"name":"Publish pr-5","status":"completed","runner_id":6,"started_at":"2026-12-02T15:00:00Z"}]}`,
		"actions/runs/2/jobs?": `{"jobs":[{"name":"Publish pr-6","status":"in_progress","runner_id":7,"started_at":"2026-12-02T15:21:00Z"}]}`,
	}).publishing()
	if want := []publishJob{{channel: "main"}, {"pr-6", time.Date(2026, 12, 2, 15, 21, 0, 0, time.UTC)}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("under way are %+v, %v, want %+v", got, err, want)
	}
}

// main is built by a push and by nothing else. A pull request opened from
// main into another branch gives a run GitHub says is of main, at main's
// newest commit, which built the merge with that other branch. Published as
// main's it would hand everybody on main whatever that branch holds.
func TestAPullRequestOpenedFromMainIsNeverMain(t *testing.T) {
	t.Parallel()
	run := func(id int, event, branch string) string {
		return fmt.Sprintf(`{"id":%d,"event":%q,"head_branch":%q,"head_sha":"m2","status":"completed","conclusion":"success","head_repository":{"full_name":"o/r"}}`, id, event, branch)
	}
	gh := saying(t, map[string]string{
		"actions/workflows/builds.yml/runs?success": `{"workflow_runs":[` + run(9, "pull_request", "main") + `,` + run(5, "push", "main") + `]}`,
		"actions/workflows/builds.yml/runs?":        `{"workflow_runs":[` + run(9, "pull_request", "main") + `]}`,
		"actions/runs/9/artifacts?":                 `{"artifacts":[{"name":"build","expired":false}]}`,
		"actions/runs/5/artifacts?":                 `{"artifacts":[{"name":"build","expired":false}]}`,
	})
	if r, ok, err := gh.finished("main", ""); err != nil || !ok || r.id != "5" {
		t.Errorf("main's newest build is run %s, %v, %v, want the push's, 5", r.id, ok, err)
	}
	if r, err := gh.buildRun("m2"); err != nil || r.status != "" {
		t.Errorf("the build of main's commit is said to be %+v, %v, want none", r, err)
	}
}

// Builds are published side by side, so two publishes can upload the same
// piece or patch at the same moment. GitHub refuses the second upload of
// a name. The file there is the same file, named by what it holds, so
// the refusal is no failure, and a piece another publish just uploaded is
// never taken away to be uploaded again.
func TestAPieceUploadedBesideIsNoFailure(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var heard []string
	listed := ""
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		heard = append(heard, r.Method+" "+r.URL.RequestURI())
		switch {
		case r.URL.Path == "/repos/o/r/releases/tags/dev":
			_, _ = w.Write([]byte(`{"id":1,"upload_url":"` + srv.URL + `/uploads/1/assets{?name,label}","assets":[` + listed + `]}`))
		case r.Method == http.MethodPost && r.URL.Query().Get("name") == "piece-raced.zst":
			// The publish beside it got there first.
			listed = `{"id":4,"name":"piece-raced.zst","state":"uploaded"},{"id":5,"name":"piece-going-up.zst","state":"starter"}`
			http.Error(w, `{"errors":[{"code":"already_exists"}]}`, http.StatusUnprocessableEntity)
		case r.Method == http.MethodPost && r.URL.Query().Get("name") != "piece-raced.zst":
			http.Error(w, `{"message":"no"}`, http.StatusUnprocessableEntity)
		default:
			w.WriteHeader(http.StatusCreated)
		}
	}))
	t.Cleanup(srv.Close)
	gh := &restGitHub{api: srv.URL, repo: "o/r", token: "t", client: srv.Client(), release: devBuilds, wait: noWait}

	if err := gh.uploadNew("piece-raced.zst", []byte("p")); err != nil {
		t.Errorf("a piece another publish uploaded a moment before failed the upload: %v", err)
	}
	if err := gh.uploadNew("piece-raced.zst", []byte("p")); err != nil {
		t.Errorf("a piece the release holds failed the upload: %v", err)
	}
	// One the other publish is still uploading is as good as there.
	gh.track("piece-going-up.zst", nil)
	if err := gh.uploadNew("piece-going-up.zst", []byte("p")); err != nil {
		t.Errorf("a piece on its way up beside this one failed the upload: %v", err)
	}
	if err := gh.uploadNew("piece-refused.zst", []byte("p")); err == nil {
		t.Error("a piece GitHub refused, and that is not there, said nothing failed")
	}
	want := []string{
		"GET /repos/o/r/releases/tags/dev", "POST /uploads/1/assets?name=piece-raced.zst", "GET /repos/o/r/releases/tags/dev",
		// Held already, as the read after the refusal said: neither
		// taken away nor uploaded again, and nothing asked.
		"POST /uploads/1/assets?name=piece-going-up.zst", "GET /repos/o/r/releases/tags/dev",
	}
	// Refused and not there, it is tried again: the read may lag behind
	// the publish that took the name. Each try is a read after the
	// refusal and one after the pause.
	const post, read = "POST /uploads/1/assets?name=piece-refused.zst", "GET /repos/o/r/releases/tags/dev"
	want = append(want, post, read, read, post, read, read, post, read, read, post, read)
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(heard, want) {
		t.Errorf("GitHub heard\n  %s\nwant\n  %s", strings.Join(heard, "\n  "), strings.Join(want, "\n  "))
	}
}

// A publish uploads ten files or so, and each upload read the release
// before it, so a burst of publishes spent its rate limit on reading one
// release again and again. The release is read once and kept up by the
// uploads and removals themselves. Another job's upload of a name is not
// in what is kept: GitHub refuses the upload, and the release is read
// again for it.
func TestTheReleaseIsReadOncePerJob(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var heard []string
	listed := `{"id":3,"name":"channel-main.json"}`
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		name := r.URL.Query().Get("name")
		heard = append(heard, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+name))
		w.Header().Set("X-RateLimit-Limit", "1000")
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(1000-len(heard)))
		w.Header().Set("X-RateLimit-Resource", "core")
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Date(2026, 12, 19, 14, 32, 0, 0, time.UTC).Unix(), 10))
		switch {
		case r.URL.Path == "/repos/o/r/releases/tags/dev":
			_, _ = w.Write([]byte(`{"id":1,"upload_url":"` + srv.URL + `/uploads/1/assets{?name,label}","assets":[` + listed + `]}`))
		case r.Method == http.MethodPost && name == "channel-pr-7.json" && !strings.Contains(listed, `"id":8`):
			// Another publish of pr-7 put its entry up after the read.
			listed += `,{"id":8,"name":"channel-pr-7.json"}`
			http.Error(w, `{"errors":[{"code":"already_exists"}]}`, http.StatusUnprocessableEntity)
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = fmt.Fprintf(w, `{"id":%d,"name":%q}`, 10+len(heard), name)
		case r.Method == http.MethodPatch:
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(srv.Close)
	gh := &restGitHub{api: srv.URL, repo: "o/r", token: "t", client: srv.Client(), release: devBuilds, wait: noWait}

	for _, err := range []error{
		gh.uploadNew("piece-a.zst", []byte("a")),
		gh.uploadNew("patch-a.zst", []byte("p")),
		gh.upload("b.zip", []byte("z")),
		// Uploaded by this job a moment ago, so it is taken away by the
		// id GitHub gave it.
		gh.upload("b.zip", []byte("z2")),
		gh.upload("channel-main.json", []byte("e")),
		gh.upload("channel-pr-7.json", []byte("e7")),
		// The file that took the name is known by its own id.
		gh.upload("channel-pr-7.json", []byte("e8")),
	} {
		if err != nil {
			t.Error(err)
		}
	}
	want := []string{
		"GET /repos/o/r/releases/tags/dev",
		"POST /uploads/1/assets piece-a.zst",
		"POST /uploads/1/assets patch-a.zst",
		"POST /uploads/1/assets b.zip",
		"POST /uploads/1/assets next-b.zip",
		"DELETE /repos/o/r/releases/assets/14",
		"PATCH /repos/o/r/releases/assets/15",
		"POST /uploads/1/assets next-channel-main.json",
		"DELETE /repos/o/r/releases/assets/3",
		"PATCH /repos/o/r/releases/assets/18",
		"POST /uploads/1/assets channel-pr-7.json",
		"GET /repos/o/r/releases/tags/dev",
		"POST /uploads/1/assets next-channel-pr-7.json",
		"DELETE /repos/o/r/releases/assets/8",
		"PATCH /repos/o/r/releases/assets/23",
		"POST /uploads/1/assets next-channel-pr-7.json",
		"DELETE /repos/o/r/releases/assets/23",
		"PATCH /repos/o/r/releases/assets/26",
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(heard, want) {
		t.Errorf("GitHub heard\n  %s\nwant\n  %s", strings.Join(heard, "\n  "), strings.Join(want, "\n  "))
	}
	// The job's log ends on what it asked, so a burst can be measured.
	if got, want := gh.spent(), "Asked GitHub 18 times. 982 of 1000 left of the core rate limit until 14:32 UTC."; got != want {
		t.Errorf("the tool ended on %q, want %q", got, want)
	}
}

// publish-next reads the release for its bases in a goroutine of its
// own, beside its other calls, so the release cached is reached from
// several goroutines at once: reads, uploads and removals together, each
// with the race detector watching, and every upload still lands.
func TestTheReleaseCachedIsSharedSafely(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var up []string
	next := int64(10)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/repos/o/r/releases/tags/dev":
			_, _ = w.Write([]byte(`{"id":1,"upload_url":"` + srv.URL + `/uploads/1/assets{?name,label}","assets":[{"id":3,"name":"channel-main.json"}]}`))
		case r.Method == http.MethodPost:
			next++
			up = append(up, r.URL.Query().Get("name"))
			w.WriteHeader(http.StatusCreated)
			_, _ = fmt.Fprintf(w, `{"id":%d,"name":%q}`, next, r.URL.Query().Get("name"))
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(srv.Close)
	gh := &restGitHub{api: srv.URL, repo: "o/r", token: "t", client: srv.Client(), release: devBuilds, wait: noWait}

	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			if _, err := gh.assets(); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if err := gh.uploadNew(fmt.Sprintf("piece-%d.zst", i), []byte("p")); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if err := gh.upload(fmt.Sprintf("app-%d.zip", i), []byte("z")); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if err := gh.remove(asset{id: int64(100 + i), name: fmt.Sprintf("old-%d.zip", i)}); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() { _ = gh.spent() })
	}
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if len(up) != 16 {
		t.Errorf("GitHub was given %d files, want the 16 uploaded: %v", len(up), up)
	}
}

// releaseServer is GitHub's release dev, kept in memory. fails says of a
// request, by its method and how many of that method came before it,
// whether GitHub answers it with a 502. An upload that fails leaves an
// empty file of its name behind, as GitHub says it may.
type releaseServer struct {
	mu    sync.Mutex
	url   string
	fails func(method string, before int) bool
	heard map[string]int
	files []devAsset
	data  map[int64]string
	// left is how many requests GitHub says are left, nothing when empty.
	left string
	ids  int64
	// gone is each request after which the release had no whole
	// channel-main.json.
	gone []string
}

func (s *releaseServer) add(name, state, data string) devAsset {
	s.ids++
	a := devAsset{ID: s.ids, Name: name, State: state, Size: int64(len(data))}
	s.files, s.data[a.ID] = append(s.files, a), data
	return a
}

// held is what the release holds, whole files with their content.
func (s *releaseServer) held() map[string]string {
	held := map[string]string{}
	for _, a := range s.files {
		held[a.Name] = s.data[a.ID]
		if !a.whole() {
			held[a.Name] = a.State
		}
	}
	return held
}

func (s *releaseServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.left != "" {
		w.Header().Set("X-RateLimit-Remaining", s.left)
	}
	body, _ := io.ReadAll(r.Body)
	name := r.URL.Query().Get("name")
	failed := s.fails(r.Method, s.heard[r.Method])
	s.heard[r.Method]++
	id, _ := strconv.ParseInt(r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:], 10, 64)
	at := slices.IndexFunc(s.files, func(a devAsset) bool { return a.ID == id })
	named := func(name string) bool {
		return slices.ContainsFunc(s.files, func(a devAsset) bool { return a.Name == name })
	}
	defer func() {
		if held := s.held()["channel-main.json"]; held != "old" && held != "new" {
			s.gone = append(s.gone, r.Method)
		}
	}()
	switch {
	case r.Method == http.MethodPost && named(name):
		http.Error(w, `{"errors":[{"code":"already_exists"}]}`, http.StatusUnprocessableEntity)
	case failed:
		if r.Method == http.MethodPost {
			s.add(name, "starter", "")
		}
		http.Error(w, "upstream", http.StatusBadGateway)
	case r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(devRelease{ID: 1, UploadURL: s.url + "/uploads/1/assets{?name,label}", Assets: s.files})
	case r.Method == http.MethodPost:
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(s.add(name, "uploaded", string(body)))
	case at < 0:
		http.NotFound(w, r)
	case r.Method == http.MethodDelete:
		s.files = slices.Delete(s.files, at, at+1)
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPatch:
		var to struct{ Name string }
		if json.Unmarshal(body, &to) != nil || named(to.Name) {
			http.Error(w, `{"errors":[{"code":"already_exists"}]}`, http.StatusUnprocessableEntity)
			return
		}
		s.files[at].Name = to.Name
		_ = json.NewEncoder(w).Encode(s.files[at])
	}
}

// A request to GitHub that fails while a build goes up is tried again,
// and until the new entry is there the old one stays, so main or a pull
// request never goes off the Updates page for a failed upload. The upload
// deleted the old entry first and was tried once, so one 502 left the
// channel with no build until its next push.
func TestAFailedUploadLeavesTheOldEntry(t *testing.T) {
	t.Parallel()
	const entry = "channel-main.json"
	first := func(method string) func(string, int) bool {
		return func(m string, before int) bool { return m == method && before == 0 }
	}
	always := func(method string) func(string, int) bool {
		return func(m string, _ int) bool { return m == method }
	}
	for _, c := range []struct {
		name  string
		fails func(string, int) bool
		up    bool
		waits []time.Duration
		held  map[string]string
		// gone are the requests that left the release with no entry.
		gone []string
	}{
		{"nothing fails", func(string, int) bool { return false }, true, nil,
			map[string]string{entry: "new"}, []string{"DELETE"}},
		{"the upload fails once", first("POST"), true, pauses[:1],
			map[string]string{entry: "new"}, []string{"DELETE"}},
		{"every upload fails", always("POST"), false, pauses,
			map[string]string{entry: "old", "next-" + entry: "starter"}, nil},
		{"the old entry cannot be deleted", always("DELETE"), false, pauses,
			map[string]string{entry: "old", "next-" + entry: "new"}, nil},
		// The one moment there is no entry, and the next try ends it.
		{"the new entry cannot take the name", always("PATCH"), true, pauses[:1],
			map[string]string{entry: "new"}, []string{"DELETE", "PATCH", "GET", "DELETE"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := &releaseServer{fails: c.fails, heard: map[string]int{}, data: map[int64]string{}}
			s.add(entry, "uploaded", "old")
			srv := httptest.NewServer(s)
			t.Cleanup(srv.Close)
			s.url = srv.URL
			var waits []time.Duration
			gh := &restGitHub{api: srv.URL, repo: "o/r", token: "t", client: srv.Client(), release: devBuilds,
				wait: func(d time.Duration) { waits = append(waits, d) }}
			if err := gh.upload(entry, []byte("new")); (err == nil) != c.up {
				t.Errorf("the upload ended with %v, want it up: %v", err, c.up)
			}
			if !slices.Equal(waits, c.waits) {
				t.Errorf("it paused %v, want %v", waits, c.waits)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if held := s.held(); !maps.Equal(held, c.held) {
				t.Errorf("the release holds %q, want %q", held, c.held)
			}
			if !slices.Equal(s.gone, c.gone) {
				t.Errorf("the release had no entry after %q, want only after %q", s.gone, c.gone)
			}
		})
	}
}

// GitHub names the file it made of an upload by a number, which the new
// entry takes its name by. An answer without one leaves the old entry
// where it is, or it would go with nothing to put in its place.
func TestAnUploadGitHubDoesNotNameReplacesNothing(t *testing.T) {
	t.Parallel()
	s := &releaseServer{fails: func(string, int) bool { return false }, heard: map[string]int{}, data: map[int64]string{}}
	s.add("channel-main.json", "uploaded", "old")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
			return
		}
		s.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	gh := &restGitHub{api: srv.URL, repo: "o/r", token: "t", client: srv.Client(), release: devBuilds, wait: noWait}
	s.url = srv.URL
	if err := gh.upload("channel-main.json", []byte("new")); err == nil {
		t.Error("the upload passed, though GitHub named no file")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if held := s.held(); held["channel-main.json"] != "old" || len(s.gone) != 0 {
		t.Errorf("the release holds %q and had no entry after %q, want the old entry throughout", held, s.gone)
	}
}

// Replacing a file takes three requests, and one that runs into GitHub's
// rate limit after the second leaves the channel with no build for up to
// an hour. So with few requests left the old entry stays and the publish
// fails, to be tried again.
func TestAnEntryIsNotReplacedWithFewRequestsLeft(t *testing.T) {
	t.Parallel()
	for left, up := range map[string]bool{"49": false, "50": true} {
		s := &releaseServer{fails: func(string, int) bool { return false }, heard: map[string]int{}, data: map[int64]string{}, left: left}
		s.add("channel-main.json", "uploaded", "old")
		srv := httptest.NewServer(s)
		t.Cleanup(srv.Close)
		s.url = srv.URL
		gh := &restGitHub{api: srv.URL, repo: "o/r", token: "t", client: srv.Client(), release: devBuilds,
			wait: func(time.Duration) { t.Error("it paused, though the limit does not come back in seconds") }}
		err := gh.upload("channel-main.json", []byte("new"))
		s.mu.Lock()
		want := map[bool]string{false: "old", true: "new"}[up]
		if held := s.held(); (err == nil) != up || !maps.Equal(held, map[string]string{"channel-main.json": want}) {
			t.Errorf("with %s requests left the upload ended with %v and the release holds %q, want the %s entry alone", left, err, held, want)
		}
		s.mu.Unlock()
	}
}

// GitHub answers 503 for minutes now and then, and drops a connection. A
// publish of those minutes used to fail on its first request.
// A request that reads, or that may as well arrive twice, is tried again
// after a pause. One that would make a second issue or comment is not,
// and neither is one GitHub answered with a no.
func TestARequestThatBreaksIsTriedAgain(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		// answers are what GitHub answers first, 0 for a connection it
		// drops, 200 for an answer cut off half way, and then it answers
		// well.
		answers []int
		ask     func(*restGitHub) error
		ok      bool
		asked   int
	}{
		{"a read", []int{503, 0, 502}, func(g *restGitHub) error { _, err := g.mainCommit(); return err }, true, 4},
		{"a read cut off half way", []int{200}, func(g *restGitHub) error { _, err := g.mainCommit(); return err }, true, 2},
		{"a file cut off half way", []int{200}, func(g *restGitHub) error { _, err := g.download(asset{id: 3, name: "a"}); return err }, true, 2},
		{"a read that breaks for good", []int{503, 503, 503, 503}, func(g *restGitHub) error { _, err := g.mainCommit(); return err }, false, 4},
		{"a read of what is not there", []int{404}, func(g *restGitHub) error { _, err := g.mainCommit(); return err }, false, 1},
		{"a read past the rate limit", []int{403}, func(g *restGitHub) error { _, err := g.mainCommit(); return err }, false, 1},
		{"a file of the release", []int{502}, func(g *restGitHub) error { _, err := g.download(asset{id: 3, name: "a"}); return err }, true, 2},
		{"a file taken away", []int{502}, func(g *restGitHub) error { return g.remove(asset{id: 3}) }, true, 2},
		{"a commit's mark", []int{502}, func(g *restGitHub) error { return g.setReady("c", "success", "", "") }, true, 2},
		{"a run started", []int{502}, func(g *restGitHub) error { return g.startPublish() }, true, 2},
		{"an issue opened", []int{502}, func(g *restGitHub) error { _, err := g.newIssue("T", "B", nil); return err }, false, 1},
		{"a comment", []int{0}, func(g *restGitHub) error { return g.comment(1, "B") }, false, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			asked, bodies := 0, map[string]bool{}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				body, _ := io.ReadAll(r.Body)
				bodies[string(body)] = true
				asked++
				if asked > len(c.answers) {
					_, _ = w.Write([]byte(`{}`))
					return
				}
				switch status := c.answers[asked-1]; status {
				case 0:
				case http.StatusOK:
					w.Header().Set("Content-Length", "100")
					_, _ = w.Write([]byte(`{`))
					w.(http.Flusher).Flush()
				default:
					w.WriteHeader(status)
					return
				}
				panic(http.ErrAbortHandler)
			}))
			t.Cleanup(srv.Close)
			// Go itself asks again when a connection it had used before
			// drops, which is not what is counted here.
			srv.Config.SetKeepAlivesEnabled(false)
			var waits []time.Duration
			gh := &restGitHub{api: srv.URL, repo: "o/r", token: "t", client: srv.Client(), release: devBuilds,
				wait: func(d time.Duration) { waits = append(waits, d) }}
			if err := c.ask(gh); (err == nil) != c.ok {
				t.Errorf("ended with %v, want it done: %v", err, c.ok)
			}
			mu.Lock()
			defer mu.Unlock()
			if asked != c.asked || !slices.Equal(waits, pauses[:c.asked-1]) {
				t.Errorf("asked %d times with the pauses %v, want %d with %v", asked, waits, c.asked, pauses[:c.asked-1])
			}
			if len(bodies) != 1 {
				t.Errorf("the tries said different things: %v", bodies)
			}
		})
	}
}

// A request GitHub never answers held a job for five minutes, as long as
// publish.yml's job plan may take in all. One that only reads has a limit
// of its own. An upload does not, it may be large.
func TestARequestThatReadsHasALimit(t *testing.T) {
	t.Parallel()
	limited := map[string]bool{}
	gh := &restGitHub{api: "http://github.test", repo: "o/r", release: devBuilds, wait: noWait,
		client: &http.Client{Transport: answering(func(r *http.Request) *http.Response {
			_, limited[r.Method+" "+r.URL.Path] = r.Context().Deadline()
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"id":4,"name":"a.zip"}`))}
		})}}
	_, readErr := gh.assets()
	_, fileErr := gh.download(asset{id: 3, name: "a"})
	if err := errors.Join(readErr, fileErr, gh.upload("a.zip", []byte("z"))); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"GET /repos/o/r/releases/tags/dev": true, "GET /repos/o/r/releases/assets/3": true, "POST /repos/o/r/": false}
	if !maps.Equal(limited, want) {
		t.Errorf("the requests with a limit are %v, want %v", limited, want)
	}
}

// answering stands in for the network.
type answering func(*http.Request) *http.Response

func (a answering) RoundTrip(r *http.Request) (*http.Response, error) { return a(r), nil }

// The release is read after the pause and not before it, so a piece the
// publish beside this one finished meanwhile is seen, and never taken away
// as what our own failed upload left.
func TestAPieceFinishedDuringThePauseStays(t *testing.T) {
	t.Parallel()
	s := &releaseServer{fails: func(m string, before int) bool { return m == "POST" && before == 0 }, heard: map[string]int{}, data: map[int64]string{}}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	s.url = srv.URL
	gh := &restGitHub{api: srv.URL, repo: "o/r", token: "t", client: srv.Client(), release: devBuilds,
		wait: func(time.Duration) {
			s.mu.Lock()
			defer s.mu.Unlock()
			// The empty file there was the other publish's, on its way.
			s.files[0].State, s.data[s.files[0].ID] = "uploaded", "theirs"
		}}
	if err := gh.uploadNew("piece-a.zst", []byte("ours")); err != nil {
		t.Error(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if held, want := s.held(), map[string]string{"piece-a.zst": "theirs"}; !maps.Equal(held, want) {
		t.Errorf("the release holds %q, want %q", held, want)
	}
}

// An entry is another file to GitHub each time it is replaced, and the
// release's list may name the one before for half a minute. The
// one that took its name is read. One that was taken away for good is not
// waited for.
func TestAnEntryReplacedWhileItIsReadIsReadAnew(t *testing.T) {
	t.Parallel()
	entry := func(id int64, name string) devAsset { return devAsset{ID: id, Name: name, State: "uploaded"} }
	const name = "channel-main.json"
	for _, c := range []struct {
		what string
		// lists are the release's files each time it is read, the last one
		// from then on.
		lists [][]devAsset
		want  string
		reads int
	}{
		{"the list is late", [][]devAsset{{entry(3, name)}, {entry(4, name)}}, "new", 2},
		{"the new one has no name yet", [][]devAsset{{entry(4, "next-"+name)}, {entry(4, name)}}, "new", 2},
		{"the list stays late", [][]devAsset{{entry(3, name)}}, "", len(pauses)},
		{"it was taken away", [][]devAsset{{entry(5, "channel-pr-7.json")}}, "", 1},
	} {
		t.Run(c.what, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			reads := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch r.URL.Path {
				case "/repos/o/r/releases/tags/dev":
					_ = json.NewEncoder(w).Encode(devRelease{ID: 1, Assets: c.lists[min(reads, len(c.lists)-1)]})
					reads++
				case "/repos/o/r/releases/assets/4":
					_, _ = w.Write([]byte("new"))
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(srv.Close)
			gh := &restGitHub{api: srv.URL, repo: "o/r", token: "t", client: srv.Client(), release: devBuilds, wait: noWait}
			got, err := gh.download(asset{id: 3, name: name})
			if string(got) != c.want || (c.want == "") != errors.Is(err, errNotFound) {
				t.Errorf("read %q, %v, want %q", got, err, c.want)
			}
			mu.Lock()
			defer mu.Unlock()
			if reads != c.reads {
				t.Errorf("the release was read %d times, want %d", reads, c.reads)
			}
		})
	}
}

// A piece whose upload failed is tried again too, and the empty file the
// failure left is not taken for the piece. Neither is one an earlier run
// left, when the release is asked what it holds.
func TestAnEmptyFileOfAFailedUploadIsNoPiece(t *testing.T) {
	t.Parallel()
	s := &releaseServer{fails: func(m string, before int) bool { return m == "POST" && before == 0 }, heard: map[string]int{}, data: map[int64]string{}}
	s.add("piece-b.zst", "starter", "")
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	s.url = srv.URL
	gh := &restGitHub{api: srv.URL, repo: "o/r", token: "t", client: srv.Client(), release: devBuilds, wait: noWait}
	if all, err := gh.assets(); err != nil || len(all) != 0 {
		t.Errorf("the release's files read as %v, %v, want none, since the one there is empty", all, err)
	}
	if left, err := gh.leftovers(); err != nil || len(left) != 1 || left[0].name != "piece-b.zst" {
		t.Errorf("the empty files read as %v, %v, want piece-b.zst", left, err)
	}
	for _, name := range []string{"piece-a.zst", "piece-b.zst"} {
		if err := gh.uploadNew(name, []byte("p")); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if held, want := s.held(), map[string]string{"piece-a.zst": "p", "piece-b.zst": "p"}; !maps.Equal(held, want) {
		t.Errorf("the release holds %q, want %q", held, want)
	}
}
