package upload

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// call is one request a service was sent.
type call struct {
	method, address, auth string
	header                http.Header
	body                  []byte
}

// service answers requests in the order they come, each by the next of
// its answers, and keeps what it was sent. A test runs beside no network.
type service struct {
	t       *testing.T
	answers []func(r *http.Request, body []byte) (*http.Response, error)
	calls   []call
	waited  []time.Duration
}

func (s *service) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
		r.Body.Close()
	}
	s.calls = append(s.calls, call{r.Method, r.URL.String(), r.Header.Get("authorization"), r.Header, body})
	if len(s.calls) > len(s.answers) {
		s.t.Fatalf("one request more than expected: %s %s", r.Method, r.URL)
	}
	return s.answers[len(s.calls)-1](r, body)
}

// net reaches the service, and only notes how long it would have waited.
func (s *service) net() Net {
	return Net{Client: &http.Client{Transport: s,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		Wait: func(ctx context.Context, d time.Duration) error {
			s.waited = append(s.waited, d)
			return ctx.Err()
		}}
}

func says(status int, body string, header ...string) func(*http.Request, []byte) (*http.Response, error) {
	return func(r *http.Request, _ []byte) (*http.Response, error) {
		h := http.Header{}
		for i := 0; i+1 < len(header); i += 2 {
			h.Set(header[i], header[i+1])
		}
		return &http.Response{StatusCode: status, Header: h, Request: r, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
}

func breaks(*http.Request, []byte) (*http.Response, error) {
	return nil, errors.New("connection reset by peer")
}

func served(t *testing.T, answers ...func(*http.Request, []byte) (*http.Response, error)) *service {
	return &service{t: t, answers: answers}
}

func (s *service) all() {
	s.t.Helper()
	if len(s.calls) != len(s.answers) {
		s.t.Errorf("%d requests, want %d", len(s.calls), len(s.answers))
	}
}

const theFile = "0123456789"

func file(sent *[]int64) File {
	f := File{ReaderAt: strings.NewReader(theFile), Size: int64(len(theFile))}
	if sent != nil {
		f.Sent = func(n int64) { *sent = append(*sent, n) }
	}
	return f
}

func youtube(s *service) YouTube {
	return YouTube{Net: s.net(), Token: func(context.Context) (string, error) { return "the-token", nil }}
}

// noon is when YouTube's clock says an upload began.
const noon = "Sat, 26 Dec 2026 12:00:00 GMT"

func unnoted(string) error { return nil }

const session = "https://youtube.googleapis.com/resumable/upload/youtube/v3/videos?upload_id=abc"

func TestAShortGoesToYouTube(t *testing.T) {
	s := served(t, says(200, "", "location", session, "date", noon), says(200, `{"id":"Ab_-9"}`))
	var sent []int64
	id, err := youtube(s).Upload(t.Context(), Post{Title: "a <b>", Description: "one\ntwo", Seen: Unlisted}, file(&sent), unnoted)
	if err != nil || id != "Ab_-9" {
		t.Fatalf("got %q, %v", id, err)
	}
	s.all()
	var asked struct {
		Snippet struct{ Title, Description, CategoryID string }
		Status  struct {
			PrivacyStatus           string
			PublishAt               *string
			SelfDeclaredMadeForKids *bool
		}
	}
	if err := json.Unmarshal(s.calls[0].body, &asked); err != nil {
		t.Fatal(err)
	}
	if asked.Snippet.Title != "a ‹b›" || asked.Snippet.Description != "one\ntwo" || asked.Snippet.CategoryID != "22" {
		t.Errorf("said %+v", asked.Snippet)
	}
	if asked.Status.PrivacyStatus != "private" || asked.Status.PublishAt != nil || asked.Status.SelfDeclaredMadeForKids == nil {
		t.Errorf("seen %+v", asked.Status)
	}
	if h := s.calls[0].header; h.Get("x-upload-content-length") != "10" || s.calls[0].auth != "Bearer the-token" {
		t.Errorf("begun with %v", h)
	}
	if s.calls[1].address != session || string(s.calls[1].body) != theFile {
		t.Errorf("sent %q to %s", s.calls[1].body, s.calls[1].address)
	}
	if len(sent) == 0 || sent[len(sent)-1] != 10 {
		t.Errorf("told of %v", sent)
	}
	if ShortLink(id) != "https://www.youtube.com/shorts/Ab_-9" {
		t.Error(ShortLink(id))
	}
}

// The short is there before anybody is told, and before anybody sees it:
// what finds it is noted first, and it goes public once its id is known.
func TestAShortIsPublicOnceItIsKnown(t *testing.T) {
	s := served(t, says(200, "", "location", session, "date", noon), says(200, `{"id":"x"}`), says(200, `{"status":{"privacyStatus":"public"}}`),
		says(200, "", "location", session, "date", noon), says(200, `{"id":"y"}`), says(200, `{"status":{"privacyStatus":"private"}}`))
	var noted string
	note := func(what string) error {
		if len(s.calls) != 1 {
			t.Error("noted after the file went")
		}
		noted = what
		return nil
	}
	p := Post{Title: "a title", Seen: Public}
	online, err := (Channel{youtube(s)}).Upload(t.Context(), p, file(nil), "", note)
	if err != nil || online.ID != "x" || noted != "2026-12-26T12:00:00Z a title" {
		t.Errorf("%+v, %v, noted %q", online, err, noted)
	}
	if got := string(s.calls[2].body); s.calls[2].method != http.MethodPut || !strings.Contains(got, `"privacyStatus":"public"`) {
		t.Errorf("made public with %s", got)
	}
	// YouTube has it, and shows it to nobody.
	online, err = (Channel{youtube(s)}).Upload(t.Context(), p, file(nil), "", unnoted)
	if !errors.Is(err, ErrKeptPrivate) || online.ID != "y" {
		t.Errorf("kept private it is %+v, %v", online, err)
	}
	s.all()
}

// An upload was cut off once YouTube had the file. The next one goes on
// with that short, and one called off takes it off again. A short of that
// title from before, or one that is public, is another.
func TestAnUploadCutOffIsNotSentTwice(t *testing.T) {
	const began = "2026-12-26T12:00:00Z a title"
	channel := says(200, `{"items":[{"contentDetails":{"relatedPlaylists":{"uploads":"UU1"}}}]}`)
	item := func(id, title, at, seen string) string {
		return `{"snippet":{"title":"` + title + `","publishedAt":"` + at + `","resourceId":{"videoId":"` + id + `"}},"status":{"privacyStatus":"` + seen + `"}}`
	}
	others := item("a", "another", "2026-12-26T12:01:00Z", Private) + "," + item("b", "a title", "2026-12-26T12:01:00Z", Public) + "," +
		item("c", "a title", "2026-12-25T12:01:00Z", Private)
	left := says(200, `{"items":[`+others+","+item("mine", "a title", "2026-12-26T12:01:00Z", Private)+`]}`)

	s := served(t, channel, left, says(200, `{"status":{"privacyStatus":"public"}}`))
	online, err := (Channel{youtube(s)}).Upload(t.Context(), Post{Title: "changed since", Seen: Public}, file(nil), began, unnoted)
	if err != nil || online.ID != "mine" || !strings.Contains(string(s.calls[2].body), "changed since") {
		t.Errorf("%+v, %v", online, err)
	}
	s.all()

	s = served(t, channel, left, says(204, ""), channel, says(200, `{"items":[`+others+`]}`), channel, says(404, `{}`))
	for range 3 {
		if err := (Channel{youtube(s)}).Remove(t.Context(), "", began); err != nil {
			t.Error(err)
		}
	}
	if !strings.HasSuffix(s.calls[2].address, "videos?id=mine") {
		t.Errorf("taken off with %s", s.calls[2].address)
	}
	s.all()
}

func TestWhatMayWorkLater(t *testing.T) {
	for want, errs := range map[bool][]error{
		true: {unreachable(io.ErrUnexpectedEOF), youtubeRefused(503, nil), youtubeRefused(401, nil),
			youtubeRefused(403, []byte(`{"error":{"errors":[{"reason":"quotaExceeded"}]}}`))},
		false: {youtubeRefused(400, nil), ErrKeptPrivate},
	} {
		for _, err := range errs {
			if Later(err) != want {
				t.Errorf("%v may work later: %v", err, !want)
			}
		}
	}
}

func TestADayMakesAShortPrivateUntilThen(t *testing.T) {
	at := time.Date(2027, 1, 3, 18, 0, 0, 0, time.FixedZone("", 3600))
	got := statusOf(Post{Seen: Public, At: at})
	if got.PrivacyStatus != Private || got.PublishAt != "2027-01-03T17:00:00Z" {
		t.Errorf("%+v", got)
	}
}

// A line that breaks halfway goes on from where YouTube has it, not from
// the start and not as a second video.
func TestABrokenLineGoesOnFromWhereYouTubeIs(t *testing.T) {
	s := served(t, says(200, "", "location", session, "date", noon), breaks,
		says(308, "", "range", "bytes=0-3"), says(503, ""), says(308, "", "range", "bytes=0-6"), says(201, `{"id":"x"}`))
	id, err := youtube(s).Upload(t.Context(), Post{Title: "t"}, file(nil), unnoted)
	if err != nil || id != "x" {
		t.Fatalf("got %q, %v", id, err)
	}
	s.all()
	for i, want := range map[int][2]string{2: {"bytes */10", ""}, 3: {"bytes 4-9/10", "456789"},
		4: {"bytes */10", ""}, 5: {"bytes 7-9/10", "789"}} {
		if got := [2]string{s.calls[i].header.Get("content-range"), string(s.calls[i].body)}; got != want {
			t.Errorf("request %d: %v, want %v", i, got, want)
		}
	}
}

// Only the answer was lost: YouTube gives it again when it is asked how
// much it has, and the short is not sent twice.
func TestALostAnswerIsAskedForAgain(t *testing.T) {
	s := served(t, says(200, "", "location", session, "date", noon), breaks, says(200, `{"id":"x"}`))
	if id, err := youtube(s).Upload(t.Context(), Post{Title: "t"}, file(nil), unnoted); err != nil || id != "x" {
		t.Fatalf("got %q, %v", id, err)
	}
	s.all()
}

func TestALineThatStaysDownIsGivenUpOn(t *testing.T) {
	s := served(t, says(200, "", "location", session, "date", noon), breaks, breaks, breaks, breaks)
	_, err := youtube(s).Upload(t.Context(), Post{Title: "t"}, file(nil), unnoted)
	if err == nil || strings.Contains(err.Error(), "upload_id") {
		t.Fatalf("got %v", err)
	}
	s.all()
	if len(s.waited) != 3 || s.waited[2] <= s.waited[0] {
		t.Errorf("waited %v", s.waited)
	}
}

// The file and the token go to YouTube alone, whatever address the answer
// names.
func TestTheFileGoesToTheServiceAlone(t *testing.T) {
	for _, address := range []string{"", "http://youtube.googleapis.com/x", "https://evil.example/x",
		"https://googleapis.com.evil.example/x", "https://evilgoogleapis.com/", "https://a@youtube.googleapis.com/", "https://youtube.googleapis.com:8443/"} {
		s := served(t, says(200, "", "location", address, "date", noon))
		if _, err := youtube(s).Upload(t.Context(), Post{Title: "t"}, file(nil), unnoted); err == nil {
			t.Errorf("%q was taken", address)
		}
		s.all()
	}
	s := served(t, says(200, `{"id":"1","uri":"https://rupload.facebook.com.evil.example/x"}`))
	if _, err := (Instagram{Net: s.net(), Token: "EAA"}).Prepare(t.Context(), "7", Post{}, file(nil)); err == nil {
		t.Error("an address of somebody else was taken")
	}
	s.all()
}

func TestAWaitingShortIsMovedAndTakenOff(t *testing.T) {
	s := served(t, says(200, `{}`), says(204, ""), says(404, `{}`), says(403, `{"error":{"message":"no"}}`))
	y := youtube(s)
	if err := y.Move(t.Context(), "id1", Post{Title: "another", At: time.Unix(0, 0)}); err != nil {
		t.Error(err)
	}
	if got := string(s.calls[0].body); !strings.Contains(got, `"publishAt":"1970-01-01T00:00:00Z"`) || !strings.Contains(got, `"title":"another"`) {
		t.Errorf("moved with %s", got)
	}
	if y.Remove(t.Context(), "id1") != nil || y.Remove(t.Context(), "gone") != nil {
		t.Error("one taken off already is taken off")
	}
	if y.Remove(t.Context(), "id2") == nil {
		t.Error("a no is no yes")
	}
	s.all()
}

// What YouTube says no with is said in words a person can act on.
func TestYouTubesNoInWords(t *testing.T) {
	for _, c := range []struct {
		status    int
		body      string
		want      string
		signedOut bool
	}{
		{403, `{"error":{"message":"The request cannot be completed","errors":[{"reason":"quotaExceeded"}]}}`, "tomorrow", false},
		{401, `{"error":{"message":"Invalid Credentials"}}`, "settings", true},
		{400, `{"error":{"message":"Something\nodd"}}`, "Something odd", false},
		{418, "<html>", "418", false},
		{503, "", "busy", false},
	} {
		err := youtubeRefused(c.status, []byte(c.body))
		if !strings.Contains(err.Error(), c.want) || errors.Is(err, ErrSignedOut) != c.signedOut {
			t.Errorf("%d %s: %v", c.status, c.body, err)
		}
	}
}

func TestTheChannelIsNamed(t *testing.T) {
	s := served(t, says(200, `{"items":[{"snippet":{"title":"My channel"}}]}`), says(200, `{}`))
	if name, err := youtube(s).Channel(t.Context()); err != nil || name != "My channel" {
		t.Errorf("%q, %v", name, err)
	}
	if _, err := youtube(s).Channel(t.Context()); err == nil {
		t.Error("an account without a channel was taken")
	}
	s.all()
}

const uri = "https://rupload.facebook.com/ig-api-upload/v26.0/1"

func TestAShortBecomesAReel(t *testing.T) {
	s := served(t, says(200, `{"id":"1","uri":"`+uri+`"}`), says(200, `{"success":true}`),
		says(200, `{"status_code":"IN_PROGRESS"}`), says(200, `{"status_code":"FINISHED"}`),
		says(200, `{"id":"99"}`), says(200, `{"permalink":"https://www.instagram.com/reel/abc/"}`))
	i := Instagram{Net: s.net(), Token: "EAA"}
	p := Post{Title: "the title", Description: "the caption"}
	prepared, err := i.Prepare(t.Context(), "7", p, file(nil))
	if err != nil || prepared != "1" {
		t.Fatalf("got %q, %v", prepared, err)
	}
	id, err := i.Post(t.Context(), "7", prepared)
	if err != nil || id != "99" {
		t.Fatalf("got %q, %v", id, err)
	}
	link, err := i.Link(t.Context(), id)
	if err != nil || link != "https://www.instagram.com/reel/abc/" {
		t.Fatalf("got %q, %v", link, err)
	}
	s.all()
	if !bytes.Contains(s.calls[0].body, []byte(`"caption":"the title\n\nthe caption"`)) {
		t.Errorf("made with %s", s.calls[0].body)
	}
	if c := s.calls[1]; c.auth != "OAuth EAA" || c.header.Get("file_size") != "10" || c.header.Get("offset") != "0" || string(c.body) != theFile {
		t.Errorf("sent %q with %v", c.body, c.header)
	}
	if !strings.HasSuffix(s.calls[4].address, "/7/media_publish") || !bytes.Contains(s.calls[4].body, []byte(`"1"`)) {
		t.Errorf("posted at %s with %s", s.calls[4].address, s.calls[4].body)
	}
	for _, c := range s.calls {
		if strings.Contains(c.address, "EAA") {
			t.Errorf("the token is in the address %s", c.address)
		}
	}
}

// Posting is asked for once. When its answer is lost, what became of it is
// asked, so nothing is ever posted twice.
func TestAReelIsNeverPostedTwice(t *testing.T) {
	s := served(t, breaks, says(200, `{"status_code":"PUBLISHED"}`),
		says(200, `{"data":[{"id":"5","caption":"another"},{"id":"6","caption":"mine"}]}`))
	i := Instagram{Net: s.net(), Token: "EAA"}
	if _, err := i.Post(t.Context(), "7", "1"); err == nil {
		t.Fatal("no answer is no yes")
	}
	if id, err := i.Posted(t.Context(), "7", "1", Post{Description: "mine"}); err != nil || id != "6" {
		t.Errorf("found %q, %v", id, err)
	}
	s.all()
	for _, c := range []struct {
		status int
		body   string
		failed bool
	}{{200, `{"status_code":"FINISHED"}`, false}, {400, `{"error":{"code":100}}`, false}, {200, `{"status_code":"ERROR"}`, false},
		{401, `{}`, true}} {
		s := served(t, says(c.status, c.body))
		if id, err := (Instagram{Net: s.net()}).Posted(t.Context(), "7", "1", Post{}); id != "" || (err != nil) != c.failed {
			t.Errorf("%s: %q, %v", c.body, id, err)
		}
	}
}

// The account's own upload, from the file to the link, with what it is
// called noted before it is posted, and an answer lost on the way.
func TestReelsUpload(t *testing.T) {
	ready := []func(*http.Request, []byte) (*http.Response, error){
		says(200, `{"id":"1","uri":"`+uri+`"}`), says(200, `{}`), says(200, `{"status_code":"FINISHED"}`)}
	link := says(200, `{"permalink":"https://www.instagram.com/reel/abc/"}`)
	published := says(200, `{"status_code":"PUBLISHED"}`)
	newest := says(200, `{"data":[{"id":"99","caption":"mine"}]}`)
	for name, c := range map[string]struct {
		before  string
		answers []func(*http.Request, []byte) (*http.Response, error)
		noted   string
	}{
		"posted":                        {"", append(ready, says(200, `{"id":"99"}`), link), "1"},
		"the answer to the post lost":   {"", append(ready, breaks, published, newest, link), "1"},
		"the app gone as it was posted": {"0", []func(*http.Request, []byte) (*http.Response, error){published, newest, link}, ""},
		"prepared and never posted": {"0", append([]func(*http.Request, []byte) (*http.Response, error){
			says(200, `{"status_code":"EXPIRED"}`)}, append(ready, says(200, `{"id":"99"}`), link)...), "1"},
	} {
		s := served(t, c.answers...)
		noted := ""
		to := Reels{Instagram: Instagram{Net: s.net(), Token: "EAA"}, To: Account{ID: "7"}}
		got, err := to.Upload(t.Context(), Post{Description: "mine"}, file(nil), c.before, func(p string) error { noted = p; return nil })
		if err != nil || got != (Online{ID: "99", Link: "https://www.instagram.com/reel/abc/"}) || noted != c.noted {
			t.Errorf("%s: %+v, %v, noted %q", name, got, err, noted)
		}
		s.all()
	}
	// What it is called could not be written down, so it is not posted.
	s := served(t, ready...)
	if _, err := (Reels{Instagram: Instagram{Net: s.net()}}).Upload(t.Context(), Post{}, file(nil), "", func(string) error { return errors.New("full") }); err == nil {
		t.Error("posted without a note")
	}
	s.all()
}

func TestAReelInstagramCannotUseSaysWhy(t *testing.T) {
	s := served(t, says(200, `{"id":"1","uri":"`+uri+`"}`), says(200, `{}`), says(200, `{"status_code":"ERROR","status":"Error: too short"}`))
	_, err := (Instagram{Net: s.net()}).Prepare(t.Context(), "7", Post{}, file(nil))
	if err == nil || !strings.Contains(err.Error(), "too short") {
		t.Error(err)
	}
	if _, err := (Instagram{}).Prepare(t.Context(), "7", Post{}, File{Size: instagramSize + 1}); err == nil {
		t.Error("a short too large was sent")
	}
}

func TestTheAccountOfAToken(t *testing.T) {
	for name, c := range map[string]struct {
		answers []func(*http.Request, []byte) (*http.Response, error)
		want    string
		err     string
	}{
		"given to it": {[]func(*http.Request, []byte) (*http.Response, error){
			says(200, `{"data":[{"id":"7","username":"me"}]}`)}, "me", ""},
		"of a page": {[]func(*http.Request, []byte) (*http.Response, error){
			says(400, `{"error":{"code":100}}`), says(200, `{"data":[{},{"instagram_business_account":{"id":"8","username":"page"}}]}`)}, "page", ""},
		"named in it": {[]func(*http.Request, []byte) (*http.Response, error){
			says(400, `{"error":{"code":100}}`), says(200, `{"data":[]}`),
			says(200, `{"data":{"granular_scopes":[{"scope":"other","target_ids":["1"]},{"scope":"instagram_basic","target_ids":["../x","9"]}]}}`),
			says(200, `{"id":"9","username":"named"}`)}, "named", ""},
		"none": {[]func(*http.Request, []byte) (*http.Response, error){
			says(200, `{"data":[]}`), says(200, `{"data":[]}`), says(200, `{}`)}, "", "opens no Instagram account"},
		"not taken": {[]func(*http.Request, []byte) (*http.Response, error){
			says(400, `{"error":{"code":190,"message":"Invalid OAuth access token"}}`)}, "", "not signed in"},
	} {
		s := served(t, c.answers...)
		a, err := Instagram{Net: s.net(), Token: "EAA"}.Account(t.Context())
		if a.Name != c.want || (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: %+v, %v", name, a, err)
		}
		s.all()
	}
}

func TestInstagramsNoInWords(t *testing.T) {
	for body, want := range map[string]string{
		`{"error":{"code":9,"message":"limit"}}`:                       "tomorrow",
		`{"error":{"code":200,"message":"permissions"}}`:               "instagram_content_publish",
		`{"error":{"code":1,"message":"a","error_user_msg":"Better"}}`: "Better",
		`{"debug_info":{"message":"Bad file"}}`:                        "Bad file",
		``:                                                             "400",
	} {
		if err := instagramRefused(400, []byte(body)); !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", body, err)
		}
	}
}

func TestTitlesAndDescriptionsFit(t *testing.T) {
	long := strings.Repeat("word ", 60)
	title, description := Fit(" a\n b\x00\t"+long, strings.Repeat("ä", 3000))
	if n := utf8.RuneCountInString(title); n > TitleLength || !strings.HasPrefix(title, "a b word") || !strings.HasSuffix(title, "word") {
		t.Errorf("%d %q", n, title)
	}
	if utf8.RuneCountInString(description) != DescriptionLength {
		t.Error(utf8.RuneCountInString(description))
	}
	if _, d := Fit("", strings.Repeat("語", 3000)); len(d) > youtubeDescriptionSize || !utf8.ValidString(d) {
		t.Error(len(d))
	}
	if _, d := Fit("", "one\r\n\r\ntwo\n"); d != "one\n\ntwo" {
		t.Errorf("%q", d)
	}
}
