package main

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/afero"

	"framefairy/engine"
	"framefairy/engine/fileio"
)

// The interface may only reach the episodes in the library and what belongs
// to them. Every call that takes a path is a way in, so every one of them
// is tried here with a path that is not the library's.

// On the real disk: the tests of links in the library need a library on the disk.
func library(t *testing.T) (*FrameFairy, string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	mine := filepath.Join(home, "ep.mp4")
	if err := os.WriteFile(mine, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := openStore()
	if _, err := st.AddEpisodes([]string{mine}); err != nil {
		t.Fatal(err)
	}
	svc := &FrameFairy{store: st}
	svc.jobs = newQueue(st, func(JobUpdate) {}, func(string) {})
	return svc, mine, home
}

// On the real disk: what is tested is that nothing is written on the disk beside a file outside the library.
func TestNothingOutsideTheLibraryIsTouched(t *testing.T) {
	svc, _, home := library(t)
	ctx := context.Background()
	other := filepath.Join(home, "not-mine.mp4")
	if err := os.WriteFile(other, []byte("someone else's"), 0o644); err != nil {
		t.Fatal(err)
	}

	if status := svc.Episode(other); status.Source != "" {
		t.Errorf("Episode answered for %s: %+v", other, status)
	}
	if _, err := svc.Source(ctx, other); err == nil {
		t.Error("Source answered for a file that is not in the library")
	} else if err.Error() != notInLibrary || !errors.Is(err, fs.ErrNotExist) {
		// It says why, and it is still a file that does not exist to
		// whatever asks that way.
		t.Errorf("Source was refused with %q", err)
	}
	if _, err := svc.Clips(ctx, other); err == nil {
		t.Error("Clips answered for a file that is not in the library")
	}
	if _, err := svc.Sentences(other); err == nil {
		t.Error("Sentences answered for a file that is not in the library")
	}
	if _, err := svc.SearchSaid(other, "eins"); err == nil {
		t.Error("SearchSaid answered for a file that is not in the library")
	}
	rec := httptest.NewRecorder()
	svc.serveFrames(rec, httptest.NewRequest("GET", "/frames/levels?path="+url.QueryEscape(other), nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("/frames/levels answered %d for a file that is not in the library", rec.Code)
	}
	rec = httptest.NewRecorder()
	svc.serveFrames(rec, httptest.NewRequest("GET", "/frames/levels/look?from=0&to=10&has=0&count=0&path="+url.QueryEscape(other), nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("/frames/levels/look answered %d for a file that is not in the library", rec.Code)
	}
	if _, err := svc.State(ctx, other); err == nil {
		t.Error("State answered for a file that is not in the library")
	}
	if _, err := svc.ChooseWindow(ctx, other, 0, 60, 60, true); err == nil {
		t.Error("ChooseWindow answered for a file that is not in the library")
	}
	if _, err := svc.SetSearch(ctx, other, 3, 20, 30, "target"); err == nil {
		t.Error("SetSearch answered for a file that is not in the library")
	}
	if job := svc.search(other, engine.PlanRequest{To: 10}, "", 0); job.State != JobFailed {
		t.Errorf("Search queued %s: %s", other, job.State)
	}
	if job := svc.render(other, engine.RenderRequest{}, nil); job.State != JobFailed {
		t.Errorf("Render queued %s: %s", other, job.State)
	}
	// A plan of another episode is a path of its own, and it is read and
	// written to, so it is checked as well.
	elsewhere := filepath.Join(home, "elsewhere.json")
	if err := os.WriteFile(elsewhere, []byte(`{"clips": []}`), 0o644); err != nil {
		t.Fatal(err)
	}
	mine := svc.store.Episodes()[0]
	if job := svc.render(mine, engine.RenderRequest{Plan: elsewhere}, nil); job.State != JobFailed {
		t.Errorf("Render used a plan outside the library: %s", job.State)
	}
	g := engine.Gesture{Kind: "trim", Edge: "start", From: 1}
	if _, err := svc.Shape(other, elsewhere, "01", g, ""); err == nil {
		t.Error("Shape answered for a file that is not in the library")
	}
	if _, err := svc.Shape(mine, elsewhere, "01", g, ""); err == nil {
		t.Error("Shape read a plan outside the library")
	}
	if _, err := svc.Reshape(ctx, mine, elsewhere, "01", g, [2]float64{}); err == nil {
		t.Error("Reshape wrote a plan outside the library")
	}
	if _, err := svc.Captions(other, elsewhere, "01"); err == nil {
		t.Error("Captions answered for a file that is not in the library")
	}
	if _, err := svc.ShareOfClip(other, elsewhere, "01", 0.5); err == nil {
		t.Error("ShareOfClip answered for a file that is not in the library")
	}
	if _, err := svc.SetLabel(other, "Ben", "#942192"); err == nil {
		t.Error("SetLabel wrote a label for a file that is not in the library")
	}
	if _, err := svc.SetLabel(elsewhere, "Ben", "#942192"); err == nil {
		t.Error("SetLabel wrote a label for a file that is not a video in the library")
	}
	if !fileio.IsFile(afero.NewOsFs(), elsewhere) {
		t.Error("a file outside the library was deleted")
	}
	// Nothing may have been written beside a file that is not an episode.
	if _, err := os.Stat(engine.WorkDir(other)); err == nil {
		t.Errorf("a work folder was made at %s", engine.WorkDir(other))
	}
}

// A link inside a work folder points wherever it likes. What is served has
// to be what it says it is, so the link is followed before it is judged.
//
// On the real disk: what is tested is a link on the disk.
func TestTheFramesRouteDoesNotFollowLinksOutOfTheLibrary(t *testing.T) {
	svc, mine, home := library(t)
	secret := filepath.Join(home, "secret.txt")
	if err := os.WriteFile(secret, []byte("not for the interface"), 0o644); err != nil {
		t.Fatal(err)
	}
	work := engine.WorkDir(mine)
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(work, "clip.mp4")
	if err := os.Symlink(secret, link); err != nil {
		t.Skipf("no symlinks here: %s", err)
	}
	handler := mediaMiddleware(svc)(http.NotFoundHandler())
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/frames/release?path="+url.QueryEscape(link), nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("a link out of the work folder was taken with %d: %q", rec.Code, rec.Body.String())
	}
	if !svc.store.Known(link) {
		return
	}
	t.Error("Known says a link out of the work folder belongs to the episode")
}

// A work folder that is itself a link takes nothing it leads to into the
// library, and neither does a video that is a link. A zip from an editor
// can carry episode.mp4 with an episode.framefairy that leads to the
// home folder, and every file there was the episode's: Known said yes to
// a key in ~/.ssh and the route that served files then served it.
//
// On the real disk: what is tested is a link on the disk.
func TestALinkedWorkFolderOrVideoIsNoEpisode(t *testing.T) {
	svc, mine, home := library(t)
	secret := filepath.Join(home, "secret.txt")
	if err := os.WriteFile(secret, []byte("not for the interface"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Made a link after it was added, the way a folder can change under
	// the app.
	if err := os.Symlink(home, engine.WorkDir(mine)); err != nil {
		t.Skipf("no symlinks here: %s", err)
	}
	if svc.store.Known(secret) {
		t.Error("a file the linked work folder leads to belongs to the episode")
	}
	if svc.store.Known(mine) {
		t.Error("an episode whose work folder is a link is still in the library")
	}
	handler := mediaMiddleware(svc)(http.NotFoundHandler())
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/frames/release?path="+
		url.QueryEscape(filepath.Join(engine.WorkDir(mine), "secret.txt")), nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("a file through the linked work folder was taken with %d", rec.Code)
	}

	// Refused when added, with the reason, the same as a video that is a
	// link itself, and a good one beside them is still added.
	zipped := filepath.Join(home, "zipped.mp4")
	if err := os.WriteFile(zipped, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(home, engine.WorkDir(zipped)); err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(home, "linked.mp4")
	if err := os.Symlink(secret, linked); err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(home, "good.mp4")
	if err := os.WriteFile(good, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	added, err := svc.store.AddEpisodes([]string{zipped, linked, good})
	if len(added) != 1 || added[0] != good {
		t.Errorf("added %v, want only the one that is no link", added)
	}
	if err == nil || !strings.Contains(err.Error(), "zipped.framefairy") || !strings.Contains(err.Error(), "linked.mp4") {
		t.Errorf("the reason was %v", err)
	}
}

// The frames route is for files. A folder of an episode is no video.
//
// On the real disk: the frames route looks at the file on the disk, where the frames decoder reads it.
func TestTheFramesRouteTakesFilesOnly(t *testing.T) {
	svc, mine, _ := library(t)
	work := engine.WorkDir(mine)
	if err := os.MkdirAll(filepath.Join(work, "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	handler := mediaMiddleware(svc)(http.NotFoundHandler())
	for _, path := range []string{work, filepath.Join(work, "logs")} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", "/frames/release?path="+url.QueryEscape(path), nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s was taken with %d: %q", path, rec.Code, rec.Body.String())
		}
	}
}

// The frames route decodes only a file of an episode in the library, and
// only to a size it can make.
//
// On the real disk: the frames decoder reads the episode.
func TestTheFramesRouteServesKnownEpisodesOnly(t *testing.T) {
	svc, mine, _ := library(t)
	work := engine.WorkDir(mine)
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	stranger := filepath.Join(t.TempDir(), "stranger.mp4")
	if err := os.WriteFile(stranger, []byte("not an episode"), 0o644); err != nil {
		t.Fatal(err)
	}
	handler := mediaMiddleware(svc)(http.NotFoundHandler())
	for _, c := range []struct {
		path, size string
		want       int
	}{
		{stranger, "&w=64&h=36", http.StatusNotFound},
		{work, "&w=64&h=36", http.StatusNotFound},
		{"relative.mp4", "&w=64&h=36", http.StatusNotFound},
		{mine, "", http.StatusBadRequest},
		{mine, "&w=64&h=99999", http.StatusBadRequest},
		{mine, "&w=64&h=36", http.StatusBadRequest},
		{mine, "&w=64&h=36&grid=0,0,0,1,50", http.StatusBadRequest},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", "/frames/play?rate=48000&ch=2&pieces=0:1&at=0&path="+url.QueryEscape(c.path)+c.size, nil))
		if rec.Code != c.want {
			t.Errorf("%s%s was answered with %d, want %d: %q", c.path, c.size, rec.Code, c.want, rec.Body.String())
		}
	}
}

// A job that goes wrong in a way nobody planned for must not take the app
// with it. The interface, the other lane and whatever is being transcribed
// all hang on this process staying alive.
func TestAJobThatPanicsOnlyFailsItself(t *testing.T) {
	svc, mine, _ := library(t)
	news := newJobNews()
	svc.jobs = newQueue(svc.store, func(u JobUpdate) { news.heard(u.Job) }, func(string) {})

	bad := svc.jobs.add(mine, "render", "Render", func(context.Context, *engine.Project) (string, error) {
		var clips []string
		return clips[3], nil
	})
	good := svc.jobs.add(mine, "render", "Render", func(context.Context, *engine.Project) (string, error) {
		return "still here", nil
	})
	// Both end, as the window hears it. A lane that died with the panic
	// leaves the job after it queued, and the test hangs until go test's
	// own -timeout, which shows every goroutine.
	var ended map[string]Job
	news.until(func(jobs map[string]Job) bool {
		for _, id := range []string{bad.ID, good.ID} {
			if j, ok := jobs[id]; !ok || j.going() {
				return false
			}
		}
		ended = maps.Clone(jobs)
		return true
	})
	if j := ended[bad.ID]; j.State != JobFailed || !strings.Contains(j.Error, "unexpectedly") {
		t.Errorf("the panicking job ended as %q with the reason %q", j.State, j.Error)
	}
	if j := ended[good.ID]; j.State != JobDone {
		t.Errorf("the job after the one that panicked ended as %q", j.State)
	}
}

// Everything about an episode lives in a folder named after it without its
// extension. Two files that would share one cannot both be in the library,
// or they would share a transcript, clip sets and rendered names.
func TestTwoEpisodesCannotShareAWorkFolder(t *testing.T) {
	svc, eps := memoryLibrary(t, "ep.mp4")
	mine := eps[0]
	twin := filepath.Join(filepath.Dir(mine), "ep.mov")
	if err := afero.WriteFile(svc.store.files, twin, []byte("the same episode, another wrapper"), 0o644); err != nil {
		t.Fatal(err)
	}
	if engine.WorkDir(twin) != engine.WorkDir(mine) {
		t.Skip("work folders are not named after the file here")
	}
	_, err := svc.store.AddEpisodes([]string{twin})
	if err == nil {
		t.Error("the second file was added without a word")
	} else if !strings.Contains(err.Error(), "share the folder") {
		t.Errorf("the reason was %q", err)
	}
	for _, ep := range svc.store.Episodes() {
		if ep == twin {
			t.Fatal("both files are in the library")
		}
	}
}

// A plan is edited only with the episode it belongs to. Both are in the
// library, so being known is not enough: a plan of one episode given with
// the path of another would be edited against the wrong video, the wrong
// words and the wrong history. A file of the episode's own that is not in
// its logs folder is no plan of it either.
func TestAPlanIsOnlyEditedWithItsOwnEpisode(t *testing.T) {
	svc, eps := memoryLibrary(t, "ep.mp4", "theirs.mp4")
	svc.jobs = newQueue(svc.store, func(JobUpdate) {}, func(string) {})
	t.Cleanup(func() { svc.jobs.shutDown() })
	files := svc.store.files
	ctx := context.Background()
	mine, theirs := eps[0], eps[1]
	plan := `{"clips": [{"id": "01", "start": 0, "end": 20, "title": "t"}]}`
	logs := filepath.Join(engine.WorkDir(theirs), "logs")
	notLogs := filepath.Join(engine.WorkDir(mine), "captions")
	for _, dir := range []string{logs, notLogs} {
		if err := files.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, wrong := range []string{
		filepath.Join(logs, "clips-0-600.json"),
		filepath.Join(notLogs, "clips-0-600.json"),
	} {
		if err := afero.WriteFile(files, wrong, []byte(plan), 0o644); err != nil {
			t.Fatal(err)
		}
		g := engine.Gesture{Kind: "trim", Edge: "start", From: 1}
		errs := map[string]error{}
		_, errs["SetWord"] = svc.SetWord(ctx, mine, wrong, "01", "h1000", "word")
		_, errs["RemoveWord"] = svc.RemoveWord(ctx, mine, wrong, "01", "h1000")
		_, errs["RemoveCaption"] = svc.RemoveCaption(ctx, mine, wrong, "01", 1)
		_, errs["SetCrop"] = svc.SetCrop(ctx, mine, wrong, "01", 1, 10)
		errs["SetCaptionStyle"] = svc.SetCaptionStyle(ctx, mine, wrong, "Inter", 60)
		errs["SetCaptionColours"] = svc.SetCaptionColours(ctx, mine, wrong, "#ffffff", 1, "", 0, "", 0)
		errs["SetCaptionSwitch"] = svc.SetCaptionSwitch(ctx, mine, wrong, "text", false)
		_, errs["SetThumbnail"] = svc.SetThumbnail(ctx, mine, wrong, "01", 1, 2)
		_, errs["SetCropMark"] = svc.SetCropMark(ctx, mine, wrong, "01", -1, 2, 100, false)
		_, errs["SetCropGlide"] = svc.SetCropGlide(ctx, mine, wrong, "01", 2, true)
		_, errs["ResetCrop"] = svc.ResetCrop(ctx, mine, wrong, "01", 1)
		_, errs["PutCropBack"] = svc.PutCropBack(ctx, mine, wrong, "01")
		_, errs["CaptionsHead"] = svc.CaptionsHead(mine, wrong, 0)
		errs["PutCaptionsBack"] = svc.PutCaptionsBack(ctx, mine, wrong)
		errs["PutCaptionsAsTheyWere"] = svc.PutCaptionsAsTheyWere(ctx, mine, wrong)
		_, errs["SetCaptionTime"] = svc.SetCaptionTime(ctx, mine, wrong, "01", 1, "start", 1.1, false)
		_, errs["ShapeCaptionTime"] = svc.ShapeCaptionTime(mine, wrong, "01", 1, "start", 1.1, false)
		_, errs["RotatePart"] = svc.RotatePart(ctx, mine, wrong, "01", 1)
		_, errs["RemoveClip"] = svc.RemoveClip(ctx, mine, wrong, "01", true)
		_, errs["Shape"] = svc.Shape(mine, wrong, "01", g, "")
		_, errs["Reshape"] = svc.Reshape(ctx, mine, wrong, "01", g, [2]float64{})
		_, errs["Captions"] = svc.Captions(mine, wrong, "01")
		_, errs["ShareOfClip"] = svc.ShareOfClip(mine, wrong, "01", 0.5)
		for name, err := range errs {
			if err == nil {
				t.Errorf("%s took %s for a plan of %s", name, wrong, mine)
			}
		}
		if job := svc.render(mine, engine.RenderRequest{Plan: wrong}, nil); job.State != JobFailed {
			t.Errorf("Render took %s for a plan of %s: %s", wrong, mine, job.State)
		}
		if got, _ := afero.ReadFile(files, wrong); string(got) != plan {
			t.Errorf("%s was written to: %s", wrong, got)
		}
	}
}
