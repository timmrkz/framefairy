package engine

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/spf13/afero"

	"framefairy/engine/runlog"
	"framefairy/engine/upload"
)

// theUpload is the clip keptVideo has.
const theUpload = "clips-0-1800.json/01"

// heldAccounts are accounts whose services are the test's own.
type heldAccounts struct {
	noAccounts
	services map[string]upload.Service
}

func (a heldAccounts) Open(ctx context.Context, name string) (upload.Service, error) {
	if s := a.services[name]; s != nil {
		return s, nil
	}
	return a.noAccounts.Open(ctx, name)
}

// notedService notes what it is asked, and answers with fail when it is
// set. during is called while a short is on its way.
type notedService struct {
	asked  []string
	posts  []upload.Post
	body   string
	fail   error
	during func()
	// prepares has it say what it calls an upload before it ends.
	prepares string
}

func (n *notedService) Upload(ctx context.Context, p upload.Post, f upload.File, prepared string, note func(string) error) (upload.Online, error) {
	n.asked, n.posts = append(n.asked, "put "+prepared), append(n.posts, p)
	if n.prepares != "" {
		if err := note(n.prepares); err != nil {
			return upload.Online{}, err
		}
	}
	if n.during != nil {
		n.during()
	}
	if n.fail != nil {
		return upload.Online{ID: "abc", Link: "https://www.youtube.com/shorts/abc"}, n.fail
	}
	if err := ctx.Err(); err != nil {
		return upload.Online{}, err
	}
	body, err := io.ReadAll(io.NewSectionReader(f, 0, f.Size))
	n.body = string(body)
	f.Sent(f.Size)
	return upload.Online{ID: "abc", Link: "https://www.youtube.com/shorts/abc"}, err
}

func (n *notedService) Move(_ context.Context, id string, p upload.Post) error {
	n.asked, n.posts = append(n.asked, "move "+id), append(n.posts, p)
	return n.fail
}

func (n *notedService) Remove(_ context.Context, id, prepared string) error {
	n.asked = append(n.asked, "remove "+id+prepared)
	return n.fail
}

// uploadProject is keptVideo with its clip rendered, on a clock the test
// moves and with YouTube and Instagram of its own.
//
// On the real disk: a short is what ffmpeg wrote.
func uploadProject(t *testing.T) (p *Project, clock *handClock, youtube, instagram *notedService) {
	t.Helper()
	m, source := keptVideo(t)
	clock = &handClock{at: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	youtube, instagram = &notedService{}, &notedService{}
	m.Clock = clock
	m.UseAccounts(heldAccounts{services: map[string]upload.Service{upload.YouTubeName: youtube, upload.InstagramName: instagram}})
	short := filepath.Join(t.TempDir(), "hallo.mp4")
	if err := os.WriteFile(short, []byte("the short"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan := filepath.Join(LogsDir(source), "clips-0-1800.json")
	if err := recordShort(m.Files, plan, Clip{ID: "01", Slug: "hallo"}, short, ""); err != nil {
		t.Fatal(err)
	}
	opts := DefaultOptions()
	opts.ASRModel = "/models/m"
	return NewProject(NewEngine(runlog.New(io.Discard, false, false), m), source, opts), clock, youtube, instagram
}

func (p *Project) theClip() ClipRef {
	return ClipRef{Plan: filepath.Join(p.LogsDir(), "clips-0-1800.json"), ID: "01"}
}

func editUpload(t *testing.T, p *Project, change func(u *Upload)) Upload {
	t.Helper()
	u, err := EditUpload(p.Files, p.Source, theUpload, func(u *Upload) error { change(u); return nil })
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestWhatAServiceStillNeeds(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	day, later := now.Add(24*time.Hour), now.Add(48*time.Hour)
	yt, ig := upload.YouTubeName, upload.InstagramName
	at := func(s UploadSent) map[string]UploadSent { return map[string]UploadSent{yt: s, ig: s} }
	for name, c := range map[string]struct {
		u              Upload
		gone           bool
		youtube, reels UploadStep
	}{
		"never asked":                      {u: Upload{}},
		"asked for now":                    {u: Upload{Asked: true}, youtube: UploadPut, reels: UploadPut},
		"asked for a day":                  {u: Upload{Asked: true, At: day}, youtube: UploadPut, reels: UploadWaits},
		"on its day":                       {u: Upload{Asked: true, At: now}, youtube: UploadPut, reels: UploadPut},
		"not to Instagram":                 {u: Upload{Asked: true, Off: []string{ig}}, youtube: UploadPut},
		"online":                           {u: Upload{Asked: true, Sent: at(UploadSent{ID: "1"})}},
		"online and taken back":            {u: Upload{Sent: at(UploadSent{ID: "1"})}},
		"kept for its day":                 {u: Upload{Asked: true, At: day, Sent: at(UploadSent{ID: "1", At: day})}},
		"another day":                      {u: Upload{Asked: true, At: later, Sent: at(UploadSent{ID: "1", At: day})}, youtube: UploadMove, reels: UploadMove},
		"now after all":                    {u: Upload{Asked: true, Sent: at(UploadSent{ID: "1", At: day})}, youtube: UploadMove, reels: UploadMove},
		"kept and taken back":              {u: Upload{Sent: at(UploadSent{ID: "1", At: day})}, youtube: UploadRemove, reels: UploadRemove},
		"kept and its clip removed":        {u: Upload{Asked: true, At: day, Sent: at(UploadSent{ID: "1", At: day})}, gone: true, youtube: UploadRemove, reels: UploadRemove},
		"failed":                           {u: Upload{Asked: true, Sent: at(UploadSent{Error: "no"})}},
		"failed, and tried again later":    {u: Upload{Asked: true, Sent: at(UploadSent{Error: "no", Retry: day})}, youtube: UploadWaits, reels: UploadWaits},
		"failed, and it is later":          {u: Upload{Asked: true, Sent: at(UploadSent{Error: "no", Retry: now})}, youtube: UploadPut, reels: UploadPut},
		"called off, and nobody knows":     {u: Upload{Sent: at(UploadSent{Prepared: "7"})}, youtube: UploadRemove},
		"prepared, and nobody knows since": {u: Upload{Asked: true, Sent: at(UploadSent{Prepared: "7"})}, youtube: UploadPut, reels: UploadPut},
	} {
		if got := c.u.Next(yt, !c.gone, now); got != c.youtube {
			t.Errorf("%s: YouTube needs %v, want %v", name, got, c.youtube)
		}
		if got := c.u.Next(ig, !c.gone, now); got != c.reels {
			t.Errorf("%s: Instagram needs %v, want %v", name, got, c.reels)
		}
		if got := c.u.Pending(!c.gone, now); got != (c.youtube > UploadWaits || c.reels > UploadWaits) {
			t.Errorf("%s: pending is %v", name, got)
		}
		if at, ok := c.u.Coming(!c.gone, now); ok != (c.reels == UploadWaits || c.youtube == UploadWaits || c.u.Sent[yt].At.After(now)) || ok && !at.After(now) {
			t.Errorf("%s: comes %v, %v", name, at, ok)
		}
	}
}

func TestAShortGoesOnlineAndItsLinkIsKept(t *testing.T) {
	p, _, youtube, instagram := uploadProject(t)
	instagram.fail = errors.New("the account is private")
	editUpload(t, p, func(u *Upload) {
		u.Title, u.Description, u.Seen = "Hallo", "Welt", upload.Private
		u.Ask(time.Time{})
	})
	if err := p.SyncUpload(t.Context(), p.theClip()); err == nil || !strings.Contains(p.LastError(), "The account is private.") {
		t.Errorf("Instagram's no was not said: %v, %q", err, p.LastError())
	}
	if want := (upload.Post{Title: "Hallo", Description: "Welt", Seen: upload.Private}); youtube.body != "the short" || youtube.posts[0] != want {
		t.Errorf("YouTube got %q with %+v", youtube.body, youtube.posts)
	}
	u := p.engine.Episode(p.Source).Uploads()[theUpload]
	if got := u.Sent[upload.YouTubeName]; got.ID != "abc" || got.Link != "https://www.youtube.com/shorts/abc" {
		t.Errorf("YouTube is kept as %+v", got)
	}
	if got := u.Sent[upload.InstagramName]; got.Error != "The account is private." || got.ID != "" {
		t.Errorf("Instagram is kept as %+v", got)
	}
	// Nothing is tried again by itself, and once asked again only what
	// failed.
	if err := p.SyncUpload(t.Context(), p.theClip()); err != nil {
		t.Error(err)
	}
	instagram.fail = nil
	editUpload(t, p, func(u *Upload) { u.Ask(time.Time{}) })
	if err := p.SyncUpload(t.Context(), p.theClip()); err != nil {
		t.Error(err)
	}
	if len(youtube.asked) != 1 || len(instagram.asked) != 2 {
		t.Errorf("YouTube was asked %v, Instagram %v", youtube.asked, instagram.asked)
	}
}

func TestAShortKeptForItsDay(t *testing.T) {
	p, clock, youtube, instagram := uploadProject(t)
	day := clock.Now().Add(24 * time.Hour)
	sync := func() {
		t.Helper()
		if err := p.SyncUpload(t.Context(), p.theClip()); err != nil {
			t.Fatal(err)
		}
	}
	editUpload(t, p, func(u *Upload) { u.Title, u.Seen = "Hallo", upload.Unlisted; u.Ask(day) })
	sync()
	if got := youtube.posts[0]; !got.At.Equal(day) || got.Seen != upload.Public || len(instagram.asked) != 0 {
		t.Errorf("YouTube got %+v, Instagram was asked %v", got, instagram.asked)
	}
	editUpload(t, p, func(u *Upload) { u.Ask(day.Add(time.Hour)) })
	sync()
	editUpload(t, p, (*Upload).Unask)
	sync()
	if want := []string{"put ", "move abc", "remove abc"}; !reflect.DeepEqual(youtube.asked, want) {
		t.Errorf("YouTube was asked %v", youtube.asked)
	}
	if u := ReadUploads(p.Files, p.Source)[theUpload]; len(u.Sent) != 0 || u.Title != "Hallo" {
		t.Errorf("taken back it is %+v", u)
	}
	// Its day comes with the app closed until later.
	editUpload(t, p, func(u *Upload) { u.Off = []string{upload.YouTubeName}; u.Ask(day) })
	clock.tick(30 * time.Hour)
	sync()
	if len(instagram.posts) != 1 || !instagram.posts[0].At.IsZero() {
		t.Errorf("Instagram got %+v", instagram.posts)
	}
}

// The day is taken back while the short is on its way. It ends there, and
// is taken off again, by the one job.
func TestAnUploadTakenBackWhileItRuns(t *testing.T) {
	p, clock, youtube, _ := uploadProject(t)
	youtube.during = func() { editUpload(t, p, (*Upload).Unask) }
	editUpload(t, p, func(u *Upload) { u.Title = "Hallo"; u.Ask(clock.Now().Add(time.Hour)) })
	if err := p.SyncUpload(t.Context(), p.theClip()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"put ", "remove abc"}; !reflect.DeepEqual(youtube.asked, want) {
		t.Errorf("YouTube was asked %v", youtube.asked)
	}
}

// YouTube cannot be reached as the day is taken back. The short must not
// go public because of that, so it is taken off again and again until it
// is, and that is said once.
func TestAShortIsTakenOffHoweverOftenThatFails(t *testing.T) {
	p, clock, youtube, _ := uploadProject(t)
	editUpload(t, p, func(u *Upload) { u.Title = "Hallo"; u.Ask(clock.Now().Add(48 * time.Hour)) })
	sync := func() error { return p.SyncUpload(t.Context(), p.theClip()) }
	if err := sync(); err != nil {
		t.Fatal(err)
	}
	editUpload(t, p, (*Upload).Unask)
	youtube.fail = errors.New("no answer")
	if err := sync(); err == nil {
		t.Error("the failure was not said")
	}
	for range 2 {
		u := ReadUploads(p.Files, p.Source)[theUpload]
		if at, ok := u.Coming(true, clock.Now()); !ok || !at.Equal(clock.Now().Add(tryAgainAfter)) {
			t.Fatalf("tried again at %v, %v", at, ok)
		}
		clock.tick(tryAgainAfter)
		if err := sync(); err != nil {
			t.Errorf("said once more: %v", err)
		}
	}
	youtube.fail = nil
	clock.tick(tryAgainAfter)
	if err := sync(); err != nil {
		t.Error(err)
	}
	if u := ReadUploads(p.Files, p.Source)[theUpload]; len(u.Sent) != 0 || len(youtube.asked) != 5 {
		t.Errorf("%+v, YouTube was asked %v", u, youtube.asked)
	}
}

// YouTube has the short and shows it to nobody. Its link is kept and why
// is said, and no second one goes there.
func TestAShortYouTubeKeepsPrivate(t *testing.T) {
	p, _, youtube, _ := uploadProject(t)
	youtube.fail = upload.ErrKeptPrivate
	editUpload(t, p, func(u *Upload) { u.Title, u.Off = "Hallo", []string{upload.InstagramName}; u.Ask(time.Time{}) })
	if err := p.SyncUpload(t.Context(), p.theClip()); err == nil {
		t.Error("not said")
	}
	got := ReadUploads(p.Files, p.Source)[theUpload].Sent[upload.YouTubeName]
	if got.ID != "abc" || got.Link == "" || got.Error == "" {
		t.Errorf("%+v", got)
	}
}

// The same video is added a second time, with the folder beside it. The
// first one uploads its shorts, so the second has their links and nothing
// to do.
func TestASecondCopyOfAVideoUploadsNothing(t *testing.T) {
	m, source := keptVideo(t)
	clock := &handClock{at: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	m.Clock = clock
	if _, err := EditUpload(m.Files, source, theUpload, func(u *Upload) error {
		u.Title = "Hallo"
		u.Ask(clock.Now().Add(time.Hour))
		u.Sent = map[string]UploadSent{
			upload.YouTubeName:   {ID: "abc", Link: "https://www.youtube.com/shorts/abc", At: clock.Now()},
			upload.InstagramName: {Prepared: "17", Error: "no", Retry: clock.Now()}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	second := "/copies/Folge 12.mp4"
	for from, to := range map[string]string{source: second,
		filepath.Join(LogsDir(source), UploadsName): filepath.Join(LogsDir(second), UploadsName)} {
		body, err := afero.ReadFile(m.Files, from)
		if err != nil {
			t.Fatal(err)
		}
		if err := afero.WriteFile(m.Files, to, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.UploadsBack(second, []string{source}); err != nil {
		t.Fatal(err)
	}
	u := m.Episode(second).Uploads()[theUpload]
	if u.Asked || u.Title != "Hallo" || len(u.Sent) != 1 || u.Sent[upload.YouTubeName].Link == "" {
		t.Errorf("the second copy has %+v", u)
	}
	// Added again on its own it has its day, as long as that is to come.
	if err := m.UploadsBack(source, nil); err != nil {
		t.Fatal(err)
	}
	if u := m.Episode(source).Uploads()[theUpload]; !u.Asked {
		t.Errorf("added again it has %+v", u)
	}
	clock.tick(2 * time.Hour)
	if err := m.UploadsBack(source, nil); err != nil {
		t.Fatal(err)
	}
	if u := m.Episode(source).Uploads()[theUpload]; u.Asked {
		t.Errorf("added again after its day it has %+v", u)
	}
}

// A clip changed after its render says so, and one that shows the same
// does not.
func TestAClipChangedSinceItsRenderSaysSo(t *testing.T) {
	p, _, _, _ := uploadProject(t)
	plan, clips, err := LoadClips(p.Files, p.theClip().Plan)
	if err != nil {
		t.Fatal(err)
	}
	changed := func() bool {
		t.Helper()
		view, err := ReadPlan(p.Files, p.theClip().Plan)
		if err != nil {
			t.Fatal(err)
		}
		return view.Clips[0].Changed
	}
	if changed() {
		t.Error("a short from before this was noted counts as changed")
	}
	view, err := ReadPlan(p.Files, p.theClip().Plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := recordShort(p.Files, p.theClip().Plan, Clip{ID: "01", Slug: "hallo"}, view.Clips[0].Short, madeOf(plan, clips[0])); err != nil {
		t.Fatal(err)
	}
	if changed() {
		t.Error("changed right after its render")
	}
	if err := SetCaptionY(p.Files, p.theClip().Plan, "01", 400); err != nil {
		t.Fatal(err)
	}
	if !changed() {
		t.Error("its captions moved and it says nothing")
	}
}

// The app closes while Instagram posts. What it called the reel is on
// disk by then, and the next upload is handed it.
func TestAnUploadCutOffIsCarriedOn(t *testing.T) {
	p, _, _, instagram := uploadProject(t)
	ctx, quit := context.WithCancel(t.Context())
	instagram.prepares, instagram.during = "17", quit
	editUpload(t, p, func(u *Upload) { u.Title = "Hallo"; u.Off = []string{upload.YouTubeName}; u.Ask(time.Time{}) })
	if err := p.SyncUpload(ctx, p.theClip()); !errors.Is(err, ErrCancelled) {
		t.Fatalf("cut off it ended with %v", err)
	}
	if err := p.SyncUpload(t.Context(), p.theClip()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"put ", "put 17"}; !reflect.DeepEqual(instagram.asked, want) {
		t.Errorf("Instagram was asked %v", instagram.asked)
	}
}

// On the real disk: a rendered short is a file ffmpeg wrote, and the
// project of these tests keeps it there, so taking it away does too.
func TestAShortWithNoFileOrTitleSaysSo(t *testing.T) {
	p, _, youtube, _ := uploadProject(t)
	editUpload(t, p, func(u *Upload) { u.Off = []string{upload.InstagramName}; u.Ask(time.Time{}) })
	if err := p.SyncUpload(t.Context(), p.theClip()); err == nil || !strings.Contains(p.LastError(), "no title") {
		t.Errorf("%v, %q", err, p.LastError())
	}
	view, err := ReadPlan(p.Files, p.theClip().Plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(view.Clips[0].Short); err != nil {
		t.Fatal(err)
	}
	editUpload(t, p, func(u *Upload) { u.Title = "Hallo"; u.Ask(time.Time{}) })
	if err := p.SyncUpload(t.Context(), p.theClip()); err == nil || !strings.Contains(p.LastError(), "Render it again") {
		t.Errorf("%v, %q", err, p.LastError())
	}
	if len(youtube.asked) != 0 {
		t.Errorf("YouTube was asked %v", youtube.asked)
	}
}

// The words come from what the clip shows, stay when a person typed over
// them, and are written once for the same words.
func TestTheTitleAndDescriptionAreWritten(t *testing.T) {
	p, _, _, _ := uploadProject(t)
	var asked []string
	answer := `{"title": "\"Hallo du\"", "description": "Jemand sagt Hallo.\n\n#hallo"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		asked = append(asked, string(body))
		writeLocalStream(w, answer, 9)
	}))
	defer server.Close()
	p.Base.LLMURL = server.URL
	p.engine.network = http.DefaultTransport
	write := func() Upload {
		t.Helper()
		if err := p.WriteUpload(t.Context(), p.theClip()); err != nil {
			t.Fatal(err, p.LastError())
		}
		return p.engine.Episode(p.Source).Uploads()[theUpload]
	}
	want := UploadWords{Title: "Hallo du", Description: "Jemand sagt Hallo.\n\n#hallo"}
	if u := write(); u.UploadWords != want || u.Edited() {
		t.Errorf("%+v", u)
	}
	if len(asked) != 1 || !strings.Contains(asked[0], "hallo welt") {
		t.Errorf("the model was asked %v", asked)
	}
	write()
	if len(asked) != 1 {
		t.Error("the model was asked again for the same words")
	}
	editUpload(t, p, func(u *Upload) { u.Title = "" })
	if u := write(); u.Title != want.Title || len(asked) != 1 {
		t.Errorf("a title taken out became %+v, the model was asked %d times", u, len(asked))
	}
	editUpload(t, p, func(u *Upload) { *u = Upload{Asked: true} })
	if u := write(); u.UploadWords != want {
		t.Errorf("put on a day before it had words it has %+v", u)
	}
	asked = asked[:1]
	editUpload(t, p, func(u *Upload) { u.Title, u.From = "Mine", "other" })
	if u := write(); u.Title != "Mine" || !u.Edited() || *u.Proposed != want {
		t.Errorf("the title typed by hand became %+v", u)
	}
	answer = `I cannot do that.`
	editUpload(t, p, func(u *Upload) { u.From = "other" })
	if err := p.WriteUpload(t.Context(), p.theClip()); err == nil || !strings.Contains(p.LastError(), "without a title") {
		t.Errorf("%v, %q", err, p.LastError())
	}
}

// What was typed and dictated is rewritten whole, keeps its hashtags, and
// can be put back a step at a time. Words changed meanwhile are kept.
func TestADescriptionIsPolished(t *testing.T) {
	p, _, _, _ := uploadProject(t)
	var asked string
	answer := `{"description": "Er brach sich den Arm. Den Gips durften alle bemalen.\n\n#gips"}`
	meanwhile := func() {}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		asked = string(body)
		meanwhile()
		writeLocalStream(w, answer, 9)
	}))
	defer server.Close()
	p.Base.LLMURL = server.URL
	p.engine.network = http.DefaultTransport
	said := "Der Arm gebrochen.\n\n#Gips #kindheit\nalso ähm den Gips haben dann alle bemalt, mehr auf https://example.com/1"
	editUpload(t, p, func(u *Upload) {
		u.Proposed = &UploadWords{Title: "Arm", Description: "Der Arm gebrochen."}
		u.Title, u.Description = "Mein Arm", said
	})
	now := func() Upload { return p.engine.Episode(p.Source).Uploads()[theUpload] }
	if err := p.PolishUpload(t.Context(), p.theClip(), said); err != nil {
		t.Fatal(err, p.LastError())
	}
	if !strings.Contains(asked, "haben dann alle bemalt") || !strings.Contains(asked, `#kindheit\n`) {
		t.Errorf("the model was asked %s", asked)
	}
	polished := "Er brach sich den Arm. Den Gips durften alle bemalen.\n\n#gips #kindheit https://example.com/1"
	if u := now(); u.Description != polished || u.Title != "Mein Arm" || u.Unpolished != said || !u.Edited() {
		t.Errorf("polished %+v", u)
	}
	for _, want := range []UploadWords{{"Mein Arm", said}, {"Arm", "Der Arm gebrochen."}} {
		if editUpload(t, p, (*Upload).PutWordsBack); now().UploadWords != want {
			t.Errorf("put back %+v, want %+v", now().UploadWords, want)
		}
	}
	meanwhile = func() { editUpload(t, p, func(u *Upload) { u.Description = "Mine" }) }
	if err := p.PolishUpload(t.Context(), p.theClip(), "Der Arm gebrochen."); err == nil || now().Description != "Mine" {
		t.Errorf("typed meanwhile: %v, %q", err, now().Description)
	}
	meanwhile = func() {}
	for _, answer = range []string{"No.", `{"description": " "}`, `{"description": 4}`} {
		if err := p.PolishUpload(t.Context(), p.theClip(), "Mine #a"); err == nil || !strings.Contains(p.LastError(), "yours stays") {
			t.Errorf("%s: %v, %q", answer, err, p.LastError())
		}
	}
}

// A name or a hashtag the model dropped comes back as it was, and not as
// somebody else's.
func TestLostMarksComeBackWhole(t *testing.T) {
	for _, c := range []struct{ was, now, want string }{
		{"Mit @annakeller88.", "Mit ihr.", "Mit ihr.\n\n@annakeller88"},
		{"#abitur2024 und #1", "Das Abitur.", "Das Abitur.\n\n#abitur2024"},
		{"Auf https://example.com/1, bis bald", "Bis bald auf https://example.com/1.", "Bis bald auf https://example.com/1."},
		{"(@anna) hallo", "Hallo @anna!", "Hallo @anna!"},
		{"Schreib an a@b.de", "Schreib uns.", "Schreib uns."},
	} {
		if got := keepMarks(c.was, c.now); got != c.want {
			t.Errorf("%q polished to %q gives %q, want %q", c.was, c.now, got, c.want)
		}
	}
}

// A removed video comes back with its links.
func TestTheLinksComeBackWithAVideo(t *testing.T) {
	m, source := keptVideo(t)
	if _, err := EditUpload(m.Files, source, theUpload, func(u *Upload) error {
		u.Sent = map[string]UploadSent{upload.YouTubeName: {ID: "abc", Link: "https://www.youtube.com/shorts/abc"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := m.Keep(source); err != nil {
		t.Fatal(err)
	}
	folderGone(t, m, source)
	if m.Episode(source).Uploads() != nil {
		t.Error("the links are held of a folder that is gone")
	}
	if back, err := m.PutBack(source); !back || err != nil {
		t.Fatal(back, err)
	}
	if got := m.Episode(source).Uploads()[theUpload].Sent[upload.YouTubeName].ID; got != "abc" {
		t.Errorf("the link came back as %q", got)
	}
}

// A file that cannot be read may hold links, so no edit writes over it.
func TestAnUploadsFileThatCannotBeReadIsLeft(t *testing.T) {
	m, source := keptVideo(t)
	path := filepath.Join(LogsDir(source), UploadsName)
	if err := afero.WriteFile(m.Files, path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := EditUpload(m.Files, source, theUpload, func(*Upload) error { return nil }); err == nil {
		t.Error("written over")
	}
	if body, _ := afero.ReadFile(m.Files, path); string(body) != "{" {
		t.Errorf("the file is %q", body)
	}
}

func FuzzUploads(f *testing.F) {
	f.Add([]byte(`{"clips":{"clips.json/01":{"title":"a","proposed":{"title":"b"},"off":["youtube","x"],"at":"2026-12-26T12:00:00Z",` +
		`"sent":{"youtube":{"id":"1","link":"https://www.youtube.com/shorts/1"},"instagram":{"link":"https://example.com","error":"no"}}}}}`))
	f.Fuzz(func(t *testing.T, body []byte) {
		all, err := parseUploads(body)
		if err != nil {
			return
		}
		for _, u := range all {
			if !reflect.DeepEqual(u.tidied(), u) {
				t.Errorf("tidied twice is another: %+v", u)
			}
			for name, s := range u.Sent {
				if s.Link != "" && !upload.OwnLink(name, s.Link) {
					t.Errorf("a link to %s", s.Link)
				}
			}
		}
	})
}

func FuzzUploadWords(f *testing.F) {
	f.Add(`{"title": "a", "description": "b"}`)
	f.Add("```json\n{\"title\": \"„a“\"}\n```")
	f.Fuzz(func(t *testing.T, reply string) {
		words, err := readUploadWords(reply)
		if err != nil {
			return
		}
		title, description := upload.Fit(words.Title, words.Description)
		if words.Title == "" || title != words.Title || description != words.Description {
			t.Errorf("%+v does not fit", words)
		}
	})
}

func FuzzPolish(f *testing.F) {
	f.Add(`{"description": "b\n\n#c"}`, "a #b @c.d https://e.f/g")
	f.Add("{\"description\": \"\"}", "#a #A")
	f.Fuzz(func(t *testing.T, reply, said string) {
		polished, err := readPolish(reply, said)
		if err != nil {
			return
		}
		if _, kept := upload.Kept("", polished); polished == "" || kept != polished {
			t.Errorf("%q does not fit", polished)
		}
	})
}
