package updates

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

// answering serves nothing but an answer with the code.
func answering(t *testing.T, code int) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, http.StatusText(code), code)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// What the check says when neither copy can be had. One that is missing
// may only be on its way, so what the other one answers is the news.
func TestWithNoCopyToReadTheCheckSaysWhy(t *testing.T) {
	t.Parallel()
	gone, busy := answering(t, http.StatusNotFound), answering(t, http.StatusBadGateway)
	client := gone.Client()
	for _, c := range []struct {
		copies []string
		says   string
	}{
		{[]string{gone.URL, gone.URL}, "the channel list answered 404 Not Found"},
		{[]string{gone.URL, busy.URL}, "the channel list answered 502 Bad Gateway"},
		{[]string{busy.URL, gone.URL}, "the channel list answered 502 Bad Gateway"},
	} {
		src := &Source{Copies: c.copies, Client: client}
		if _, err := src.Fetch(context.Background()); err == nil || err.Error() != c.says {
			t.Errorf("got %v, want %s", err, c.says)
		}
	}
}

// A code HTTP does not define says so, rather than leave a space where
// the reason goes. GitHub answered 618 once, and the page
// read "The channel list answered 618 .".
func TestACodeNobodyKnowsSaysSo(t *testing.T) {
	t.Parallel()
	srv := answering(t, 618)
	src := &Source{Copies: []string{srv.URL}, Client: srv.Client()}
	if _, err := src.Fetch(context.Background()); err == nil || err.Error() != "the channel list answered 618, a code HTTP does not define" {
		t.Errorf("got %v", err)
	}
}

// release serves files by name, each answering with what is set for it
// now and 404 when nothing is, the way the release called dev does while
// the workflow replaces one of them. It counts the asks for each.
type release struct {
	mu    sync.Mutex
	files map[string][]byte
	asked map[string]int
}

func serveRelease(t *testing.T) (*release, *httptest.Server) {
	t.Helper()
	r := &release{files: map[string][]byte{}, asked: map[string]int{}}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		data, ok := r.files[req.URL.Path]
		r.asked[req.URL.Path]++
		r.mu.Unlock()
		if !ok {
			http.NotFound(w, req)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(srv.Close)
	return r, srv
}

func (r *release) set(name string, data []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if data == nil {
		delete(r.files, name)
		return
	}
	r.files[name] = data
}

func (r *release) asks(name string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.asked[name]
}

// A list with one channel, main at version, written at a moment.
func writtenList(t *testing.T, key ed25519.PrivateKey, version string, written time.Time) []byte {
	t.Helper()
	data, err := json.Marshal(List{
		Channels: []Build{build(t, key, "main", version, "https://example.com/"+version+".zip", appZip(t, version))},
		Written:  written,
	})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func copiesOf(srv *httptest.Server) *Source {
	return &Source{
		Copies: []string{srv.URL + "/channels-a.json", srv.URL + "/channels-b.json"},
		Client: srv.Client(),
	}
}

func TestTheNewerCopyOfTheListIsRead(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	r, srv := serveRelease(t)
	now := publishedAt
	r.set("/channels-a.json", writtenList(t, key, "0.3.0-main.2", now))
	r.set("/channels-b.json", writtenList(t, key, "0.3.0-main.1", now.Add(-time.Minute)))
	got, err := copiesOf(srv).Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if v := got.Channels[0].Version; v != "0.3.0-main.2" {
		t.Errorf("read %s, want the newer copy's 0.3.0-main.2", v)
	}
	if !got.Written.Equal(now) {
		t.Errorf("written %v, want %v", got.Written, now)
	}
	// And the other way round, so it is not the first address that wins.
	r.set("/channels-a.json", writtenList(t, key, "0.3.0-main.1", now.Add(-time.Minute)))
	r.set("/channels-b.json", writtenList(t, key, "0.3.0-main.2", now))
	if got, err = copiesOf(srv).Fetch(context.Background()); err != nil || got.Channels[0].Version != "0.3.0-main.2" {
		t.Errorf("got %+v, %v", got.Channels, err)
	}
}

// The copy being replaced is missing, for however long GitHub takes, and
// the other one is read at once, with no waiting and no error.
func TestACopyBeingReplacedIsNoGap(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	r, srv := serveRelease(t)
	r.set("/channels-b.json", writtenList(t, key, "0.3.0-main.1", publishedAt))
	src := copiesOf(srv)
	got, err := src.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Channels[0].Version != "0.3.0-main.1" {
		t.Errorf("got %+v", got.Channels)
	}
}

// Checks at once at every step of the workflow writing the list again
// and again, always to the older copy: while that copy is missing and
// once it is back. No check ever fails, and each reads the newest list
// there is. The workflow writes
// once at a time and each writing takes half a minute, far longer than a
// check, so the steps are taken in turn here rather than raced.
func TestChecksAtOnceWhileTheCopiesAreReplaced(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	r, srv := serveRelease(t)
	start := publishedAt
	lists := make([][]byte, 9)
	for i := range lists {
		lists[i] = writtenList(t, key, fmt.Sprintf("0.3.0-main.%d", i), start.Add(time.Duration(i)*time.Second))
	}
	r.set("/channels-a.json", lists[0])
	src := copiesOf(srv)
	checks := func(want int) {
		t.Helper()
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				got, err := src.Fetch(context.Background())
				if err != nil {
					t.Error(err)
					return
				}
				if v, w := got.Channels[0].Version, fmt.Sprintf("0.3.0-main.%d", want); v != w {
					t.Errorf("read %s, want %s", v, w)
				}
			})
		}
		wg.Wait()
	}
	checks(0)
	for i := 1; i < len(lists); i++ {
		name := "/channels-b.json"
		if i%2 == 0 {
			name = "/channels-a.json"
		}
		r.set(name, nil)
		checks(i - 1)
		r.set(name, lists[i])
		checks(i)
	}
}

// Issue #420: Tim picked a pull request two minutes after its newest build
// was published, while the list, written from every entry in a queue all
// builds share, still named the build before. That one was in the cache,
// so the app came back as it at once. The channel's own entry is uploaded
// with its build, so it is read for the channel followed, and a newer
// build there is the one offered.
func TestTheFollowedChannelsOwnEntryIsNewerThanTheList(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	r, srv := serveRelease(t)
	now := publishedAt
	listed := build(t, key, "pr-367", "0.3.0-pr367.5ae00f1", "https://example.com/old.zip", appZip(t, "old"))
	listed.Name, listed.Published, listed.Newest = "#367 Search what was said", now.Add(-time.Hour), "abc4de25c523"
	other := build(t, key, "main", "0.3.0-main.1", "https://example.com/main.zip", appZip(t, "main"))
	list, err := json.Marshal(List{Channels: []Build{other, listed}, Written: now.Add(-2 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	r.set("/channels-a.json", list)
	entry := build(t, key, "pr-367", "0.3.0-pr367.abc4de2", "https://example.com/new.zip", appZip(t, "new"))
	entry.Commit, entry.Published = "abc4de25c523", now.Add(-time.Minute)
	entry.Claim = SignClaim(key, entry)
	data, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	r.set("/channel-pr-367.json", data)

	var seen []Build
	var told [][2]string
	src := copiesOf(srv)
	src.Entries = srv.URL + "/"
	src.Key = key.Public().(ed25519.PublicKey)
	src.Picked = func() string { return "pr-367" }
	src.Seen = func(l List) { seen = l.Channels }
	src.Newer = func(listed, entry Build) { told = append(told, [2]string{listed.Version, entry.Version}) }
	rel, err := src.Check(context.Background(), updater.CheckRequest{CurrentVersion: "0.3.0-pr412.174466c"})
	if err != nil {
		t.Fatal(err)
	}
	if rel == nil || rel.Version != "0.3.0-pr367.abc4de2" {
		t.Fatalf("offered %+v, not the entry's newer build", rel)
	}
	got, _ := (List{Channels: seen}).Find("pr-367")
	if got.Version != entry.Version || got.Name != listed.Name || got.Newest != "" {
		t.Errorf("the page was shown %+v, not the entry's build with the list's name and nothing newer to come", got)
	}
	if m, _ := (List{Channels: seen}).Find("main"); m.Version != other.Version {
		t.Errorf("main became %+v", m)
	}
	if len(told) != 1 || told[0] != [2]string{listed.Version, entry.Version} {
		t.Errorf("told %v", told)
	}
	if n := r.asks("/channel-main.json"); n != 0 {
		t.Errorf("the entry of a channel not followed was read %d times", n)
	}

	// An entry of the build the list has, or an older one, an entry that
	// is gone for a moment while it is replaced, and one that names
	// another channel all leave the list as it is.
	// Only an entry that could not be read or taken is refused, with why,
	// so the log says it: one that is merely not newer is the usual case.
	var refused []error
	src.Refused = func(channel string, why error) {
		if channel != "pr-367" {
			t.Errorf("refused the entry of %q", channel)
		}
		refused = append(refused, why)
	}
	for name, data := range map[string][]byte{
		"older":   mustJSON(t, func() Build { b := entry; b.Published = now.Add(-2 * time.Hour); return b }()),
		"missing": nil,
		"another": mustJSON(t, func() Build { b := entry; b.Channel = "pr-368"; return b }()),
		"broken":  []byte("{"),
	} {
		refused = nil
		r.set("/channel-pr-367.json", data)
		rel, err := src.Check(context.Background(), updater.CheckRequest{CurrentVersion: "0.3.0-pr412.174466c"})
		if err != nil || rel == nil || rel.Version != listed.Version {
			t.Errorf("with an entry %s, offered %+v, %v, not the list's build", name, rel, err)
		}
		if want := name != "older"; (len(refused) == 1) != want || len(refused) > 1 {
			t.Errorf("with an entry %s, refused %v", name, refused)
		}
	}

	// The entry is as untrusted as the list: one whose claim is not of
	// the build it names is not installed.
	forged := entry
	forged.Version = "0.3.0-pr367.fffffff"
	r.set("/channel-pr-367.json", mustJSON(t, forged))
	if rel, err := src.Check(context.Background(), updater.CheckRequest{CurrentVersion: "0.3.0-pr412.174466c"}); err == nil {
		t.Errorf("an entry with a claim of another build was offered: %+v", rel)
	}
}

// When a build was made decides whether it takes the place of one made on
// the Mac, so it is handed on only where the update key signed it.
func TestOnlyASignedTimeSaysWhenABuildWasMade(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	for _, signed := range []bool{true, false} {
		r, srv := serveRelease(t)
		b := build(t, key, "main", "0.3.0-main.1", "https://example.com/main.zip", appZip(t, "main"))
		b.Made = publishedAt
		if signed {
			b.Order = SignOrder(key, b)
		}
		r.set("/channels-a.json", mustJSON(t, List{Channels: []Build{b}, Written: publishedAt}))
		src := copiesOf(srv)
		src.Key = key.Public().(ed25519.PublicKey)
		src.Picked = func() string { return "main" }
		rel, err := src.Check(t.Context(), updater.CheckRequest{CurrentVersion: "0.3.0-main.0"})
		if err != nil || rel == nil {
			t.Fatalf("offered %+v, %v", rel, err)
		}
		made, _ := rel.Metadata["made"].(time.Time)
		if made.Equal(publishedAt) != signed || made.IsZero() == signed {
			t.Errorf("signed %v: made at %v", signed, made)
		}
	}
}

// A pull request followed before its first build is offered that build as
// soon as its own entry is up, though the list still says it has none.
// Until then nothing is offered, and a missing entry is what is expected.
func TestTheFirstBuildOfAPullRequestFollowedIsOffered(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	r, srv := serveRelease(t)
	list := mustJSON(t, build(t, key, "main", "0.3.0-main.1", "https://example.com/main.zip", appZip(t, "main")))
	list = []byte(`{"channels":[` + string(list) + `],"waiting":[{"channel":"pr-367","name":"#367 Search","newest":"abc4de25c523"}]}`)
	r.set("/channels-a.json", list)
	src := copiesOf(srv)
	src.Entries = srv.URL + "/"
	src.Key = key.Public().(ed25519.PublicKey)
	src.Picked = func() string { return "pr-367" }
	src.Refused = func(channel string, why error) { t.Errorf("refused the entry of %s: %v", channel, why) }
	var seen List
	src.Seen = func(l List) { seen = l }
	rel, err := src.Check(context.Background(), updater.CheckRequest{CurrentVersion: "0.3.0-main.1"})
	if err != nil || rel != nil {
		t.Errorf("with no build yet: %+v, %v", rel, err)
	}
	if w, ok := seen.WaitingFor("pr-367"); !ok || w.Newest != "abc4de25c523" {
		t.Errorf("the page was shown %+v", seen)
	}

	entry := build(t, key, "pr-367", "0.3.0-pr367.abc4de2", "https://example.com/new.zip", appZip(t, "new"))
	entry.Commit = "abc4de25c523"
	entry.Claim = SignClaim(key, entry)
	r.set("/channel-pr-367.json", mustJSON(t, entry))
	rel, err = src.Check(context.Background(), updater.CheckRequest{CurrentVersion: "0.3.0-main.1"})
	if err != nil || rel == nil || rel.Version != entry.Version {
		t.Fatalf("with its first build up: %+v, %v", rel, err)
	}
	got, ok := seen.Find("pr-367")
	if _, waits := seen.WaitingFor("pr-367"); !ok || waits || got.Name != "#367 Search" || got.Newest != "" {
		t.Errorf("the page was shown %+v", seen)
	}
}

// The entry of the channel followed is read beside the list, not after
// it, so a slow answer for it adds no time to a check. Here the list is
// not answered until the entry has been asked for.
func TestTheOwnEntryIsReadBesideTheList(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	asked := make(chan struct{})
	var once sync.Once
	list := writtenList(t, key, "0.3.0-main.1", publishedAt)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/channel-main.json" {
			once.Do(func() { close(asked) })
			http.NotFound(w, req)
			return
		}
		select {
		case <-asked:
		case <-req.Context().Done():
			return
		}
		_, _ = w.Write(list)
	}))
	t.Cleanup(srv.Close)
	src := copiesOf(srv)
	src.Entries = srv.URL + "/"
	src.Key = key.Public().(ed25519.PublicKey)
	src.Picked = func() string { return "main" }
	got, err := src.Fetch(context.Background())
	if err != nil {
		t.Fatalf("the list waited for the entry, which was read only after it: %v", err)
	}
	if b, ok := got.Find("main"); !ok || b.Version != "0.3.0-main.1" {
		t.Errorf("read %+v", got)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
