package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/afero"

	"framefairy/engine"
	"framefairy/engine/fileio"
	"framefairy/engine/upload"
	"framefairy/internal/fixtures"
)

// notedUploads is a service that takes everything and notes it. stops,
// when set, has an upload wait until it is called off, told here.
type notedUploads struct {
	mu    sync.Mutex
	asked []string
	stops chan struct{}
	// link is where the short is then, one at YouTube when none is given.
	link string
}

func (n *notedUploads) note(what string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.asked = append(n.asked, what)
}

func (n *notedUploads) all() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return strings.Join(n.asked, ", ")
}

func (n *notedUploads) Upload(ctx context.Context, p upload.Post, f upload.File, _ string, _ func(string) error) (upload.Online, error) {
	n.note("put " + p.Title)
	if n.stops != nil {
		n.stops <- struct{}{}
		<-ctx.Done()
		return upload.Online{}, ctx.Err()
	}
	if _, err := io.Copy(io.Discard, io.NewSectionReader(f, 0, f.Size)); err != nil {
		return upload.Online{}, err
	}
	return upload.Online{ID: "1", Link: cmp.Or(n.link, "https://www.youtube.com/shorts/1")}, nil
}

func (n *notedUploads) Move(_ context.Context, _ string, p upload.Post) error {
	n.note("move " + p.Title)
	return nil
}

func (n *notedUploads) Remove(_ context.Context, _, _ string) error {
	n.note("remove")
	return nil
}

// newAccounts are YouTube and Instagram with nobody signed in yet.
func newAccounts() *standInAccounts {
	return &standInAccounts{services: map[string]upload.Service{upload.YouTubeName: &notedUploads{}, upload.InstagramName: &notedUploads{link: "https://www.instagram.com/reel/1/"}}}
}

// uploadsApp is a video with two clips, the first rendered, YouTube and
// Instagram connected, on a clock held at noon on 26 December.
//
// On the real disk: a short is what ffmpeg wrote.
func uploadsApp(t *testing.T) (s *FrameFairy, video, plan string, clock *walkTime, youtube, instagram *notedUploads) {
	t.Helper()
	s, video, _ = library(t)
	if err := os.MkdirAll(engine.LogsDir(video), 0o755); err != nil {
		t.Fatal(err)
	}
	plan, _ = renderedShort(t, video)
	s.jobs.uploads = s.uploadJobEnded
	clock = newWalkTime()
	clock.held, clock.heldAt = true, time.Date(2026, 12, 26, 12, 20, 0, 0, time.UTC)
	s.store.machine.Clock = clock
	s.probeVideo = func(context.Context, string) (engine.SourceInfo, error) {
		return engine.SourceInfo{Width: 1920, Height: 1080, Duration: 60, FPSNum: 25, FPSDen: 1}, nil
	}
	youtube, instagram = &notedUploads{}, &notedUploads{}
	s.store.machine.UseAccounts(&standInAccounts{names: map[string]string{upload.YouTubeName: "Mine", upload.InstagramName: "mine"},
		services: map[string]upload.Service{upload.YouTubeName: youtube, upload.InstagramName: instagram}})
	t.Cleanup(func() { s.stopAll() })
	return s, video, plan, clock, youtube, instagram
}

// quiet waits until every job is over, with what it started once it was.
func (q *queue) quiet() {
	q.until(func(jobs []*Job) bool {
		return !slices.ContainsFunc(jobs, func(j *Job) bool { return j.going() || j.alive })
	}, nil)
}

// one gives what a call answered with, or fails the test.
func one(t *testing.T) func(ClipEntry, error) *UploadView {
	return func(c ClipEntry, err error) *UploadView {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return c.Upload
	}
}

func now(t *testing.T, s *FrameFairy, video, plan, id string) *UploadView {
	t.Helper()
	return one(t)(s.clipEntry(t.Context(), video, plan, id))
}

func TestAShortIsUploadedOnAPress(t *testing.T) {
	s, video, plan, _, youtube, instagram := uploadsApp(t)
	ctx, title := t.Context(), "The title"
	if v := now(t, s, video, plan, "01"); v != nil {
		t.Errorf("before anything %+v", v)
	}
	v := one(t)(s.ChangeUpload(ctx, video, plan, "01", UploadChange{Title: &title}))
	if v.Stand != standReady || v.Title != title || !v.Places[0].On || !v.Places[1].On || v.When != "" {
		t.Errorf("before the press %+v", v)
	}
	if v = one(t)(s.ChangeUpload(ctx, video, plan, "01", UploadChange{Service: upload.InstagramName})); v.Places[1].On {
		t.Errorf("switched off %+v", v)
	}
	one(t)(s.Upload(ctx, video, plan, "01"))
	s.jobs.quiet()
	v = now(t, s, video, plan, "01")
	if v.Stand != standOnline || v.Places[0].Link == "" || v.Places[0].On || v.When != "Today, 12:20" {
		t.Errorf("online %+v", v)
	}
	if youtube.all() != "put The title" || instagram.all() != "" {
		t.Errorf("YouTube was asked %s, Instagram %s", youtube.all(), instagram.all())
	}
	// To Instagram after all: the switch alone uploads nothing.
	if v = one(t)(s.ChangeUpload(ctx, video, plan, "01", UploadChange{Service: upload.InstagramName, On: true})); v.Stand != standReady {
		t.Errorf("switched on %+v", v)
	}
	s.jobs.quiet()
	if instagram.all() != "" {
		t.Error("the switch uploaded it")
	}
	one(t)(s.Upload(ctx, video, plan, "01"))
	s.jobs.quiet()
	if v = now(t, s, video, plan, "01"); v.Stand != standOnline || youtube.all() != "put The title" || instagram.all() != "put The title" {
		t.Errorf("%+v, YouTube was asked %s, Instagram %s", v, youtube.all(), instagram.all())
	}
	// And to YouTube once more, asked for by its switch.
	one(t)(s.ChangeUpload(ctx, video, plan, "01", UploadChange{Service: upload.YouTubeName, On: true}))
	one(t)(s.Upload(ctx, video, plan, "01"))
	s.jobs.quiet()
	if youtube.all() != "put The title, put The title" {
		t.Errorf("YouTube was asked %s", youtube.all())
	}
	if _, err := s.Upload(ctx, video, plan, "01"); err == nil {
		t.Error("a short online everywhere is uploaded again")
	}
}

func TestAShortWaitsForItsDay(t *testing.T) {
	s, video, plan, clock, youtube, instagram := uploadsApp(t)
	heard := make(chan string, 100)
	s.tell = toldOn(heard)
	ctx, title := t.Context(), "The title"
	one(t)(s.ChangeUpload(ctx, video, plan, "01", UploadChange{Title: &title}))
	v := one(t)(s.UploadOn(ctx, video, plan, "01", "2026-12-28"))
	s.jobs.quiet()
	if v = now(t, s, video, plan, "01"); v.Stand != standScheduled || v.When != "Mon 28 Dec, 18:00" {
		t.Errorf("on its day %+v", v)
	}
	if youtube.all() != "put The title" || instagram.all() != "" {
		t.Errorf("YouTube was asked %s, Instagram %s", youtube.all(), instagram.all())
	}
	days, err := s.UploadDays(video, 0)
	if err != nil || len(days.Days) != 14 || !days.Days[0].Today || len(days.Days[2].Items) != 1 {
		t.Fatalf("%+v, %v", days, err)
	}
	if due := days.Days[2].Items[0]; due.Title != title || due.Time != "18:00" || !due.Mine || due.Picture == "" {
		t.Errorf("on the day stands %+v", due)
	}
	// Dropped on another day it keeps its time, and YouTube follows.
	hour := "09:00"
	one(t)(s.ChangeUpload(ctx, video, plan, "01", UploadChange{Time: &hour}))
	s.jobs.quiet()
	if v = one(t)(s.UploadOn(ctx, video, plan, "01", "2026-12-27")); v.When != "Sun 27 Dec, 09:00" {
		t.Errorf("dropped on another day %+v", v)
	}
	s.jobs.quiet()
	if youtube.all() != "put The title, move The title, move The title" {
		t.Errorf("YouTube was asked %s", youtube.all())
	}
	// The app is open as its day comes.
	for len(heard) > 0 {
		<-heard
	}
	clock.run(21 * time.Hour)
	<-heard
	s.jobs.quiet()
	if instagram.all() != "put The title" {
		t.Errorf("Instagram was asked %s", instagram.all())
	}
	if v = now(t, s, video, plan, "01"); v.Stand != standOnline || v.When != "Today, 09:00" {
		t.Errorf("once its day came %+v", v)
	}
}

// On the real disk: the plan notes a short, which is what ffmpeg wrote.
//
// noteShort has the plan say that a clip has the short of the first one,
// with more in its note, and gives what puts the plan back.
func noteShort(t *testing.T, plan, id string, more map[string]any) func() {
	t.Helper()
	was, err := os.ReadFile(plan)
	if err != nil {
		t.Fatal(err)
	}
	write := func(body []byte) {
		if err := fileio.WriteAtomic(afero.NewOsFs(), plan, body); err != nil {
			t.Fatal(err)
		}
	}
	var file map[string]any
	numbers := json.NewDecoder(bytes.NewReader(was))
	numbers.UseNumber()
	if err := numbers.Decode(&file); err != nil {
		t.Fatal(err)
	}
	shorts := file["shorts"].(map[string]any)
	note := maps.Clone(shorts["01"].(map[string]any))
	maps.Copy(note, more)
	shorts[id] = note
	body, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	write(body)
	return func() { write(was) }
}

// A clip is put back after its day came. Nobody asked for it to be public
// now, so nothing goes online.
func TestAClipPutBackAfterItsDayIsNotUploaded(t *testing.T) {
	s, video, plan, clock, youtube, instagram := uploadsApp(t)
	ctx := t.Context()
	one(t)(s.UploadOn(ctx, video, plan, "01", "2026-12-27"))
	s.jobs.quiet()
	if got := s.Episode(video).Scheduled; got != 1 {
		t.Errorf("%d shorts scheduled", got)
	}
	remove := func(gone bool) {
		if _, err := s.RemoveClip(ctx, video, plan, "01", gone); err != nil {
			t.Fatal(err)
		}
		s.jobs.quiet()
	}
	remove(true)
	clock.run(48 * time.Hour)
	s.jobs.quiet()
	remove(false)
	if v := now(t, s, video, plan, "01"); v.Stand != standReady || v.When != "" || youtube.all() != "put eins, remove" || instagram.all() != "" {
		t.Errorf("%+v, YouTube was asked %s, Instagram %s", v, youtube.all(), instagram.all())
	}
}

// The day comes while nobody is signed in to Instagram. It says so, and
// the reel goes as soon as the account is back.
func TestAReelWaitsForItsAccount(t *testing.T) {
	s, video, plan, clock, _, instagram := uploadsApp(t)
	one(t)(s.UploadOn(t.Context(), video, plan, "01", "2026-12-27"))
	s.jobs.quiet()
	if err := s.DisconnectAccount(upload.InstagramName); err != nil {
		t.Fatal(err)
	}
	clock.run(48 * time.Hour)
	s.jobs.quiet()
	if v := now(t, s, video, plan, "01"); v.Stand != standFailed || v.Places[1].Error == "" || !v.Asked {
		t.Errorf("with no account %+v", v)
	}
	if err := s.ConnectAccount(upload.InstagramName, engine.Credentials{}); err != nil {
		t.Fatal(err)
	}
	s.jobs.quiet()
	if v := now(t, s, video, plan, "01"); v.Stand != standOnline || instagram.all() != "put eins" {
		t.Errorf("once connected %+v, Instagram was asked %s", v, instagram.all())
	}
}

// The clip is not what its short shows any more, so it is rendered again
// first. That fails here, and the old short does not go in its place.
func TestAChangedClipIsRenderedAgainFirst(t *testing.T) {
	s, video, plan, _, youtube, _ := uploadsApp(t)
	noteShort(t, plan, "01", map[string]any{"made": "before the change"})
	if v := one(t)(s.Upload(t.Context(), video, plan, "01")); v.Stand != standWaiting {
		t.Errorf("while it is rendered %+v", v)
	}
	s.jobs.quiet()
	if jobs := s.jobs.list(); len(jobs) != 1 || jobs[0].Kind != engine.JobRender {
		t.Errorf("the jobs are %+v", jobs)
	}
	if v := now(t, s, video, plan, "01"); v.Stand != standReady || youtube.all() != "" {
		t.Errorf("%+v, YouTube was asked %s", v, youtube.all())
	}
}

// The app closed while a clip was rendered for its upload. Opened again
// that render goes on, and no second one beside it.
func TestARenderCutOffGoesOnForItsUpload(t *testing.T) {
	s, video, plan, _, _, _ := uploadsApp(t)
	if err := engine.WriteJob(s.store.files, video, engine.JobRecord{ID: "render-1", Kind: engine.JobRender, Plan: plan, Clips: []string{"02"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.EditUpload(s.store.files, video, "clips.json/02", func(u *engine.Upload) error { u.Ask(time.Time{}); return nil }); err != nil {
		t.Fatal(err)
	}
	s.restoreJobs([]string{video})
	s.followAllUploads()
	s.jobs.quiet()
	if jobs := s.jobs.list(); len(jobs) != 1 || jobs[0].State != JobFailed {
		t.Errorf("the jobs are %+v", jobs)
	}
	if v := now(t, s, video, plan, "02"); v.Asked {
		t.Errorf("still asked for once the render failed: %+v", v)
	}
}

// toldOn is a window that hands on what it is told of the uploads.
type toldOn chan string

func (c toldOn) Emit(name string, _ ...any) bool {
	if name == string(uploadsEvent) {
		c <- name
	}
	return false
}

func TestAShortIsTakenOffItsDay(t *testing.T) {
	s, video, plan, _, youtube, _ := uploadsApp(t)
	ctx, title := t.Context(), "The title"
	one(t)(s.ChangeUpload(ctx, video, plan, "01", UploadChange{Title: &title}))
	one(t)(s.UploadOn(ctx, video, plan, "01", "2026-12-28"))
	s.jobs.quiet()
	one(t)(s.TakeUploadBack(ctx, video, plan, "01"))
	s.jobs.quiet()
	if v := now(t, s, video, plan, "01"); v.Stand != standReady || v.When != "" || youtube.all() != "put The title, remove" {
		t.Errorf("%+v, YouTube was asked %s", v, youtube.all())
	}
	// Removed with a day it is taken off too, and put back it is there
	// again.
	one(t)(s.UploadOn(ctx, video, plan, "01", "2026-12-28"))
	s.jobs.quiet()
	for _, gone := range []bool{true, false} {
		if _, err := s.RemoveClip(ctx, video, plan, "01", gone); err != nil {
			t.Fatal(err)
		}
		s.jobs.quiet()
	}
	if got := youtube.all(); got != "put The title, remove, put The title, remove, put The title" {
		t.Errorf("YouTube was asked %s", got)
	}
}

func TestAnUploadIsCalledOff(t *testing.T) {
	s, video, plan, _, youtube, instagram := uploadsApp(t)
	youtube.stops = make(chan struct{})
	ctx, title := t.Context(), "The title"
	one(t)(s.ChangeUpload(ctx, video, plan, "01", UploadChange{Title: &title}))
	one(t)(s.Upload(ctx, video, plan, "01"))
	<-youtube.stops
	if v := now(t, s, video, plan, "01"); v.Stand != standUploading {
		t.Errorf("on its way %+v", v)
	}
	one(t)(s.TakeUploadBack(ctx, video, plan, "01"))
	s.jobs.quiet()
	if v := now(t, s, video, plan, "01"); v.Stand != standReady || instagram.all() != "" {
		t.Errorf("called off %+v, Instagram was asked %s", v, instagram.all())
	}
}

// A clip with no short is rendered first. This one cannot be, and then it
// is on no day either.
func TestAClipIsRenderedBeforeItIsUploaded(t *testing.T) {
	s, video, plan, _, youtube, _ := uploadsApp(t)
	v := one(t)(s.UploadOn(t.Context(), video, plan, "02", "2026-12-28"))
	if v.Stand != standWaiting {
		t.Errorf("while it is rendered %+v", v)
	}
	s.jobs.quiet()
	jobs := s.jobs.list()
	if jobs[0].Kind != engine.JobRender || jobs[0].State != JobFailed {
		t.Fatalf("first came %+v", jobs[0].JobRecord)
	}
	if v = now(t, s, video, plan, "02"); v.Stand != standReady || youtube.all() != "" {
		t.Errorf("%+v, YouTube was asked %s", v, youtube.all())
	}
}

func TestOneADay(t *testing.T) {
	s, video, plan, _, youtube, _ := uploadsApp(t)
	ctx := t.Context()
	if days, err := s.UploadDays(video, 0); err != nil || days.Free != 1 || days.Spread {
		t.Fatalf("%+v, %v", days, err)
	}
	if err := s.SetUploadTime("20:00"); err != nil {
		t.Fatal(err)
	}
	if err := s.SpreadUploads(ctx, video); err != nil {
		t.Fatal(err)
	}
	s.jobs.quiet()
	days, err := s.UploadDays(video, 0)
	if err != nil || days.Free != 0 || !days.Spread || len(days.Days[1].Items) != 1 || days.Days[1].Items[0].Time != "20:00" {
		t.Errorf("%+v, %v", days, err)
	}
	// A short rendered since has no day, so the button gives it one again.
	noted := noteShort(t, plan, "02", map[string]any{"slug": "eins"})
	if days, err = s.UploadDays(video, 0); err != nil || days.Free != 1 || days.Spread {
		t.Errorf("with a new short %+v, %v", days, err)
	}
	noted()
	if err := s.PutSpreadBack(ctx, video); err != nil {
		t.Fatal(err)
	}
	s.jobs.quiet()
	if v := now(t, s, video, plan, "01"); v.Stand != standReady || youtube.all() != "put eins, remove" {
		t.Errorf("%+v, YouTube was asked %s", v, youtube.all())
	}
}

// Without a model the title is the one in the clip list, and the failure
// is told.
func TestAShortIsUploadedWithoutAModel(t *testing.T) {
	s, video, plan, _, youtube, _ := uploadsApp(t)
	heardEpisode(t, s, video, 60, [][3]any{{10.1, 10.5, "eins"}, {20.1, 20.6, "zwei"}})
	var told []Notice
	s.jobs.notice = func(n Notice) { told = append(told, n) }
	one(t)(s.OpenUpload(t.Context(), video, plan, "01"))
	one(t)(s.Upload(t.Context(), video, plan, "01"))
	s.jobs.quiet()
	if got := strings.ToLower(youtube.all()); got != "put eins" {
		t.Errorf("YouTube was asked %s", got)
	}
	if len(told) != 1 || told[0].Kind != jobWords {
		t.Errorf("told %+v", told)
	}
}

// A description is polished by the model, which stops when a person types
// on. What it said before comes back first, then the words proposed. A
// press of Upload waits for a polish under way.
func TestADescriptionIsPolishedOnAPress(t *testing.T) {
	s, video, plan, _, youtube, _ := uploadsApp(t)
	ctx := t.Context()
	heardEpisode(t, s, video, 60, [][3]any{{10.1, 10.5, "eins"}, {20.1, 20.6, "zwei"}})
	model := newModel(t)
	s.store.standIns = func(_ *engine.Engine, o *engine.Options) { o.LLMURL = model.server.URL }
	if err := s.store.UpdateSettings(func(s *Settings) { s.Planner = "local" }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PolishUpload(ctx, video, plan, "01"); err == nil {
		t.Error("nothing was polished")
	}
	one(t)(s.OpenUpload(ctx, video, plan, "01"))
	s.jobs.quiet()
	const polished = "Der Arm ist in Gips, und die Ausrede glaubt niemand."
	proposed, said := now(t, s, video, plan, "01").Description, "Eine Ausrede, die niemand glaubt. also ähm der Arm"
	one(t)(s.ChangeUpload(ctx, video, plan, "01", UploadChange{Description: &said}))
	if v := one(t)(s.PolishUpload(ctx, video, plan, "01")); !v.Polishing || v.Polished || v.Description != said {
		t.Errorf("pressed %+v", v)
	}
	s.jobs.quiet()
	if v := now(t, s, video, plan, "01"); v.Polishing || !v.Polished || v.Description != polished {
		t.Errorf("polished %+v", v)
	}
	for _, want := range []string{said, proposed} {
		if v := one(t)(s.ChangeUpload(ctx, video, plan, "01", UploadChange{Back: true})); v.Description != want || v.Polished {
			t.Errorf("put back %+v, want %q", v, want)
		}
	}

	var told []Notice
	s.jobs.notice = func(n Notice) { told = append(told, n) }
	model.hangs(true)
	asked := model.asking()
	one(t)(s.PolishUpload(ctx, video, plan, "01"))
	<-asked
	if v := one(t)(s.ChangeUpload(ctx, video, plan, "01", UploadChange{Description: &said})); v.Polishing || v.Description != said {
		t.Errorf("typed while it was polished %+v", v)
	}
	s.jobs.quiet()
	if len(told) != 0 {
		t.Errorf("told %+v", told)
	}
	asked = model.asking()
	one(t)(s.PolishUpload(ctx, video, plan, "01"))
	<-asked
	one(t)(s.Upload(ctx, video, plan, "01"))
	if youtube.all() != "" {
		t.Errorf("YouTube was asked %s before the polish was done", youtube.all())
	}
	model.hangs(false)
	s.jobs.quiet()
	if v := now(t, s, video, plan, "01"); v.Stand != standOnline || v.Description != polished {
		t.Errorf("uploaded %+v", v)
	}
}

// An upload that waits for a polish is taken back when there is none: a
// letter typed meanwhile, or a model that fails. It went online with half
// a word, or with what was dictated.
func TestAnUploadIsTakenBackWithItsPolish(t *testing.T) {
	s, video, plan, _, youtube, _ := uploadsApp(t)
	ctx := t.Context()
	heardEpisode(t, s, video, 60, [][3]any{{10.1, 10.5, "eins"}, {20.1, 20.6, "zwei"}})
	model := newModel(t)
	s.store.standIns = func(_ *engine.Engine, o *engine.Options) { o.LLMURL = model.server.URL }
	if err := s.store.UpdateSettings(func(s *Settings) { s.Planner = "local" }); err != nil {
		t.Fatal(err)
	}
	one(t)(s.OpenUpload(ctx, video, plan, "01"))
	s.jobs.quiet()
	model.hangs(true)
	said, typed := "also ähm der Arm", "also ähm der Arm,"
	waiting := func(day string) {
		one(t)(s.ChangeUpload(ctx, video, plan, "01", UploadChange{Description: &said, Day: &day}))
		asked := model.asking()
		one(t)(s.PolishUpload(ctx, video, plan, "01"))
		<-asked
		one(t)(s.Upload(ctx, video, plan, "01"))
	}
	waiting("")
	// The words as they stand, saved again, change nothing.
	if v := one(t)(s.ChangeUpload(ctx, video, plan, "01", UploadChange{Description: &said})); !v.Polishing || !v.Asked {
		t.Errorf("saved again %+v", v)
	}
	if v := one(t)(s.ChangeUpload(ctx, video, plan, "01", UploadChange{Description: &typed})); v.Polishing || v.Asked || v.Stand != standReady {
		t.Errorf("typed while it waited %+v", v)
	}
	s.jobs.quiet()
	waiting("")
	model.fails(true)
	model.hangs(false)
	s.jobs.quiet()
	if v := now(t, s, video, plan, "01"); v.Asked || v.Description != said || youtube.all() != "" {
		t.Errorf("the polish failed: %+v, YouTube was asked %s", v, youtube.all())
	}
}

// A description too long for a service is kept whole and does not go
// online cut short. One the app closed on is there when it is opened.
func TestALongDescriptionIsKeptWhole(t *testing.T) {
	s, video, plan, _, youtube, _ := uploadsApp(t)
	ctx := t.Context()
	long := strings.TrimSpace(strings.Repeat("der Arm in Gips ", 200))
	if err := s.KeepUploadDraft(video, plan, "01", long); err != nil {
		t.Fatal(err)
	}
	if v := now(t, s, video, plan, "01"); v.Description != "" {
		t.Errorf("a draft is the description already: %q", v.Description)
	}
	if v := one(t)(s.OpenUpload(ctx, video, plan, "01")); v.Description != long {
		t.Errorf("%d characters of %d came back", len(v.Description), len(long))
	}
	s.jobs.quiet()
	if _, err := s.Upload(ctx, video, plan, "01"); err == nil || !strings.Contains(err.Error(), "has 3199 characters") || youtube.all() != "" {
		t.Errorf("a description too long went online: %v, %s", err, youtube.all())
	}
	if err := s.KeepUploadDraft("/elsewhere.mp4", plan, "01", long); err == nil {
		t.Error("a draft of a video that is not in the library was kept")
	}
}

// A clip put on a day before it has a title gets one, once. The words were
// written and not taken, so they were written again without end.
func TestAShortPutOnADayGetsItsTitle(t *testing.T) {
	s, video, plan, _, youtube, _ := uploadsApp(t)
	heardEpisode(t, s, video, 60, [][3]any{{10.1, 10.5, "eins"}, {20.1, 20.6, "zwei"}})
	model := newModel(t)
	s.store.standIns = func(_ *engine.Engine, o *engine.Options) { o.LLMURL = model.server.URL }
	if err := s.store.UpdateSettings(func(s *Settings) { s.Planner = "local" }); err != nil {
		t.Fatal(err)
	}
	one(t)(s.UploadOn(t.Context(), video, plan, "01", "2026-12-28"))
	s.jobs.quiet()
	if v := now(t, s, video, plan, "01"); v.Stand != standScheduled || v.Title != "Ein Arm in Gips" || youtube.all() != "put Ein Arm in Gips" {
		t.Errorf("%+v, YouTube was asked %s", v, youtube.all())
	}
}

func TestADayAndATimeOfAShort(t *testing.T) {
	s, _, _, _, _, _ := uploadsApp(t)
	at := time.Date(2026, 12, 26, 19, 20, 0, 0, time.UTC)
	is := func(s string) *string { return &s }
	for _, c := range []struct {
		day, hour *string
		want      string
	}{
		{is("2026-12-27"), nil, "2026-12-27 18:00"},
		{is("2026-12-26"), nil, "2026-12-26 20:00"},
		{nil, is("21:00"), "2026-12-26 21:00"},
		{is("2026-12-25"), nil, ""},
		{is("2028-12-25"), nil, ""},
		{is("tomorrow"), nil, ""},
	} {
		got, err := s.uploadTime(&engine.Upload{}, c.day, c.hour, at)
		if err != nil && c.want != "" || err == nil && got.Format(dayForm+" "+hourForm) != c.want {
			t.Errorf("%+v: %v, %v", c, got, err)
		}
	}
}

// On the real disk: the picture is what ffmpeg read from the short.
func TestThePictureOfAShort(t *testing.T) {
	s, video, plan, _, _, _ := uploadsApp(t)
	body, err := os.ReadFile(fixtures.Path(t, "beats.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	renderedShort(t, video, body...)
	for _, c := range []struct {
		at   string
		code int
	}{
		{picturePath + "?video=" + video + "&plan=" + plan + "&clip=01", 200},
		{picturePath + "?video=" + video + "&plan=" + plan + "&clip=02", 404},
		{picturePath + "?video=" + video + "&plan=/etc/passwd&clip=01", 404},
	} {
		w := httptest.NewRecorder()
		s.servePicture(w, httptest.NewRequest("GET", c.at, nil))
		if w.Code != c.code || c.code == 200 && !strings.HasPrefix(w.Body.String(), "\xff\xd8") {
			t.Errorf("%s: %d, %d bytes", c.at, w.Code, w.Body.Len())
		}
	}
}
