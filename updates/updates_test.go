package updates

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

func testKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// An app in a zip, the way the workflow packs one.
func appZip(t *testing.T, says string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	// With Unix modes, the way ditto writes them. A folder with no mode
	// of its own unpacks as one nobody but root can enter.
	for _, dir := range []string{"Frame Fairy.app/", "Frame Fairy.app/Contents/", "Frame Fairy.app/Contents/MacOS/"} {
		h := &zip.FileHeader{Name: dir}
		h.SetMode(os.ModeDir | 0o755)
		if _, err := w.CreateHeader(h); err != nil {
			t.Fatal(err)
		}
	}
	h := &zip.FileHeader{Name: "Frame Fairy.app/Contents/MacOS/framefairy-app", Method: zip.Deflate}
	h.SetMode(0o755)
	f, err := w.CreateHeader(h)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write([]byte(says))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// publishedAt is when a test's builds were published and its lists written.
// Nothing here reads the clock, so the tests read it neither.
var publishedAt = time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)

func build(t *testing.T, key ed25519.PrivateKey, channel, version, url string, data []byte) Build {
	t.Helper()
	digest, size, err := Digest(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	b := Build{
		Channel: channel, Name: channel, Version: version, Commit: "abc1234",
		URL: url, Size: size, SHA256: hex.EncodeToString(digest),
		Signature: Sign(key, digest), Published: publishedAt,
	}
	b.Claim = SignClaim(key, b)
	return b
}

func listJSON(t *testing.T, builds ...Build) []byte {
	t.Helper()
	data, err := json.Marshal(List{Channels: builds})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestParseKeepsGoodBuildsAndSortsThem(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	zipped := appZip(t, "x")
	good := func(ch string) Build {
		return build(t, key, ch, "0.3.0-"+ch+".1", "https://example.com/"+ch+".zip", zipped)
	}
	older := good("pr-18")
	older.Published = older.Published.Add(-time.Hour)
	older.Version = "0.3.0-pr18.0"
	bad := good("pr-7")
	bad.URL = "http://example.com/pr-7.zip"
	odd := good("pr-9")
	odd.Channel = "../pr-9"
	list, err := Parse(listJSON(t, good("pr-5"), older, good("main"), bad, good("pr-18"), odd, good("pr-20")))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, b := range list.Channels {
		got = append(got, b.Channel+" "+b.Version)
	}
	want := []string{"main 0.3.0-main.1", "pr-20 0.3.0-pr-20.1", "pr-18 0.3.0-pr-18.1", "pr-5 0.3.0-pr-5.1"}
	if strings.Join(got, ", ") != strings.Join(want, ", ") {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A push whose build has not come yet is named beside the build there is.
// What is not a newer commit is dropped, and the build stays either way,
// because it can still be installed.
func TestParseKeepsANewerCommitOnlyWhenItIsOne(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	zipped := appZip(t, "x")
	for newest, want := range map[string]string{
		"":                "",
		"def5678":         "def5678",
		"def5678abcd":     "def5678abcd",
		"abc1234":         "",
		"abc1234ef":       "",
		"abc12":           "",
		"DEF5678":         "",
		"def5678\nsay hi": "",
		"../../evil":      "",
	} {
		b := build(t, key, "pr-3", "0.3.0-pr3.abc1234", "https://example.com/a.zip", zipped)
		b.Newest = newest
		list, err := Parse(listJSON(t, b))
		if err != nil {
			t.Fatal(err)
		}
		if len(list.Channels) != 1 {
			t.Fatalf("%q: the build went with it", newest)
		}
		if got := list.Channels[0].Newest; got != want {
			t.Errorf("%q: kept %q, want %q", newest, got, want)
		}
	}
}

// The newest commit whose build failed is kept only when it is a commit
// other than the build's own, and never beside one still being built.
func TestParseKeepsAFailedCommitOnlyWhenItIsOne(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	zipped := appZip(t, "x")
	for _, c := range []struct{ newest, unbuilt, want string }{
		{"", "", ""},
		{"", "def5678", "def5678"},
		{"", "abc1234", ""},
		{"", "abc12", ""},
		{"", "def5678\nsay hi", ""},
		{"", "../../evil", ""},
		{"fed9876", "def5678", ""},
	} {
		b := build(t, key, "main", "0.3.0-main.abc1234", "https://example.com/a.zip", zipped)
		b.Newest, b.Unbuilt = c.newest, c.unbuilt
		list, err := Parse(listJSON(t, b))
		if err != nil {
			t.Fatal(err)
		}
		if len(list.Channels) != 1 {
			t.Fatalf("%q: the build went with it", c.unbuilt)
		}
		if got := list.Channels[0].Unbuilt; got != c.want {
			t.Errorf("%q beside %q: kept %q, want %q", c.unbuilt, c.newest, got, c.want)
		}
	}
}

// An open pull request with no build yet is on the list by its name and
// what its first build is up to. One that has a build is there by that,
// and what is no pull request is left out.
func TestParseKeepsPullRequestsWithNoBuild(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	built := build(t, key, "pr-3", "0.3.0-pr3.abc1234", "https://example.com/a.zip", appZip(t, "x"))
	data, err := json.Marshal(List{Channels: []Build{built}, Merged: []string{"pr-8"}, Waiting: []Waiting{
		{Channel: "pr-4", Name: "#4 Four", Newest: "def5678", Unbuilt: "def5678"},
		{Channel: "pr-4", Name: "#4 Twice"},
		{Channel: "pr-12", Name: "#12 Twelve", Newest: "../../evil", NewestBuilt: publishedAt, Unbuilt: "def5678", Conflict: true},
		{Channel: "pr-3", Name: "#3 Built"},
		{Channel: "main", Name: "main"},
		{Channel: "../pr-9", Name: "#9"},
		{Channel: "pr-10", Name: "#10\nsay hi"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	list, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	want := []Waiting{
		{Channel: "pr-12", Name: "#12 Twelve", Unbuilt: "def5678", Conflict: true},
		{Channel: "pr-4", Name: "#4 Four", Newest: "def5678"},
	}
	if !slices.Equal(list.Waiting, want) {
		t.Errorf("kept %+v, want %+v", list.Waiting, want)
	}
	if n := list.Highest(); n != 12 {
		t.Errorf("the newest pull request the list names is %d", n)
	}
	if n := (List{Merged: []string{"pr-8"}}).Highest(); n != 8 {
		t.Errorf("a merged one counts as %d", n)
	}
}

// The version names the channel and the commit, and says when it was
// made here, so it is never the version of GitHub's build.
func TestAVersionNamesItsCommit(t *testing.T) {
	t.Parallel()
	v := VersionOf("0.4.2", "pr-171", "3f2a9c1e5b7d")
	if v != "0.4.2-pr171.3f2a9c1" || MadeHere(v) || !MadeHere(v+HereSuffix) || !versionPattern.MatchString(v+HereSuffix) {
		t.Errorf("the version is %q", v)
	}
}

func TestParseRefusesWhatIsNotAList(t *testing.T) {
	t.Parallel()
	for _, data := range []string{"", "[]", "{", `{"channels": 3}`} {
		if _, err := Parse([]byte(data)); err == nil {
			t.Errorf("%q was read as a list", data)
		}
	}
	if _, err := Parse(bytes.Repeat([]byte(" "), MaxList+1)); err == nil {
		t.Error("a list over the limit was read")
	}
}

// A pull request that was merged goes from the list, and a build that
// followed it follows nothing until another channel is picked. It never
// falls back to main by itself.
func TestFollowNeverFallsBackToMain(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	zipped := appZip(t, "x")
	list := List{Channels: []Build{
		build(t, key, "main", "1", "https://example.com/main.zip", zipped),
		build(t, key, "pr-20", "2", "https://example.com/pr-20.zip", zipped),
	}}
	for _, c := range []struct{ picked, own, want string }{
		{"pr-20", "", "pr-20"},
		{"pr-18", "", ""},
		{"pr-18", "main", ""},
		{"", "pr-20", "pr-20"},
		{"", "pr-18", ""},
		{"", "", ""},
		{"main", "pr-20", "main"},
	} {
		b, ok := list.Follow(c.picked, c.own)
		if ok != (c.want != "") || b.Channel != c.want {
			t.Errorf("picked %q, own %q: followed %q, want %q", c.picked, c.own, b.Channel, c.want)
		}
	}
	if got := Followed("", "pr-18"); got != "pr-18" {
		t.Errorf("followed %q", got)
	}
}

// A pull request that is not open any more is said to be merged or closed,
// as the list has it. The page called a merged pull request closed,
// because the list only ever said that it had gone. What is not a pull
// request is left out, and one the list says nothing about is not open.
func TestTheListSaysWhichPullRequestsWereMerged(t *testing.T) {
	t.Parallel()
	list, err := Parse([]byte(`{"channels": [], "merged": ["pr-46", "main", "../pr-9", "pr-46"], "closed": ["pr-12", "pr-x"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(list.Merged, " "); got != "pr-46" {
		t.Errorf("merged %q, want pr-46 alone", got)
	}
	if got := strings.Join(list.Closed, " "); got != "pr-12" {
		t.Errorf("closed %q, want pr-12 alone", got)
	}
	for channel, want := range map[string]string{"pr-46": "merged", "pr-12": "closed", "pr-7": "", "main": ""} {
		if got := list.Ended(channel); got != want {
			t.Errorf("%s ended %q, want %q", channel, got, want)
		}
	}
	// The list is untrusted and may be a megabyte: what it names is read
	// once and kept up to maxEnded. How long that takes is
	// BenchmarkParseALongList's to say, not a deadline's.
	list, err = Parse(longList())
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Merged) != maxEnded {
		t.Errorf("kept %d merged, want %d", len(list.Merged), maxEnded)
	}
}

// longList is a list naming 40000 merged pull requests, 30000 of them
// different, far past maxEnded.
func longList() []byte {
	var many []string
	for i := range 40000 {
		many = append(many, fmt.Sprintf("pr-%d", i%30000+1))
	}
	data, _ := json.Marshal(map[string]any{"channels": []any{}, "merged": many})
	return data
}

// How long a check takes to read a list naming far more pull requests
// than it keeps, about 7 ms on a 4-core cloud session.
func BenchmarkParseALongList(b *testing.B) {
	data := longList()
	for b.Loop() {
		if _, err := Parse(data); err != nil {
			b.Fatal(err)
		}
	}
}

func TestSignAndVerify(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	b := build(t, key, "main", "1", "https://example.com/main.zip", appZip(t, "x"))
	if err := Verify(key.Public().(ed25519.PublicKey), b); err != nil {
		t.Error(err)
	}
	other := testKey(t)
	if err := Verify(other.Public().(ed25519.PublicKey), b); err == nil {
		t.Error("a build verified against somebody else's key")
	}
}

func TestKeysRoundTrip(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	seed := key.Seed()
	priv, err := PrivateKey(" " + b64(seed) + "\n")
	if err != nil || !priv.Equal(key) {
		t.Fatalf("private key: %v", err)
	}
	pub, err := PublicKey(b64(key.Public().(ed25519.PublicKey)) + "\n")
	if err != nil || !pub.Equal(key.Public()) {
		t.Fatalf("public key: %v", err)
	}
	if pub, err := PublicKey("\n"); pub != nil || err != nil {
		t.Error("an empty file is a key")
	}
	if _, err := PublicKey("not a key"); err == nil {
		t.Error("text that is not a key was read as one")
	}
}

// An updater with nothing to show it to.
type quietHost struct {
	mu     sync.Mutex
	events []string
}

func (h *quietHost) Emit(name string, _ ...any) bool {
	h.mu.Lock()
	h.events = append(h.events, name)
	h.mu.Unlock()
	return false
}
func (h *quietHost) OnEvent(string, func(any)) func()                      { return func() {} }
func (h *quietHost) OpenWindow(updater.WindowOptions) updater.WindowHandle { return nil }
func (h *quietHost) Quit()                                                 {}

type served struct {
	list  []byte
	zip   []byte
	extra int
	// half, when there is one, holds the build back half way until it is
	// closed, so a test can look at a download while it is on its way.
	half chan struct{}
	// zips counts the times the build was asked for.
	zips atomic.Int32
}

func serve(t *testing.T, s *served) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dev/channels.json":
			_, _ = w.Write(s.list)
		case "/dev/app.zip":
			s.zips.Add(1)
			rest := s.zip
			if s.half != nil {
				_, _ = w.Write(rest[:len(rest)/2])
				w.(http.Flusher).Flush()
				<-s.half
				rest = rest[len(rest)/2:]
			}
			_, _ = w.Write(rest)
			if s.extra > 0 {
				_, _ = w.Write(make([]byte, s.extra))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newUpdater(t *testing.T, src *Source, current string, key ed25519.PrivateKey) *updater.Updater {
	t.Helper()
	u := updater.New(&quietHost{})
	err := u.Init(updater.Config{
		CurrentVersion: current,
		Providers:      []updater.Provider{src},
		PublicKey:      key.Public().(ed25519.PublicKey),
		Window:         updater.WindowNone,
	})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// The whole way, as the app goes it: read the list, pick the channel,
// download, check the signature, unpack the app.
//
// On the real disk: an update is a program that is downloaded, kept and run.
func TestAnUpdateArrivesUnpacked(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	s := &served{zip: appZip(t, "pull request 20")}
	srv := serve(t, s)
	s.list = listJSON(t,
		build(t, key, "main", "0.3.0-main.4", srv.URL+"/dev/main.zip", appZip(t, "main")),
		build(t, key, "pr-20", "0.3.0-pr20.9", srv.URL+"/dev/app.zip", s.zip),
	)
	var seen List
	var progressed int64
	src := &Source{
		Copies: []string{srv.URL + "/dev/channels.json"}, Client: srv.Client(), Own: "main",
		Picked:   func() string { return "pr-20" },
		Seen:     func(l List) { seen = l },
		Progress: func(w, _ int64) { progressed = w },
	}
	u := newUpdater(t, src, "0.3.0-main.4", key)
	rel, err := u.Check(context.Background())
	if err != nil || rel == nil {
		t.Fatalf("check: %v, %v", rel, err)
	}
	if rel.Version != "0.3.0-pr20.9" || len(seen.Channels) != 2 {
		t.Errorf("offered %s from a list of %d", rel.Version, len(seen.Channels))
	}
	if err := u.DownloadAndInstall(context.Background()); err != nil {
		t.Fatal(err)
	}
	if progressed != int64(len(s.zip)) {
		t.Errorf("progress stopped at %d of %d", progressed, len(s.zip))
	}
	staged := u.DownloadedPath()
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(staged)) })
	if filepath.Base(staged) != "Frame Fairy.app" {
		t.Fatalf("staged %s", staged)
	}
	program := filepath.Join(staged, "Contents", "MacOS", "framefairy-app")
	got, err := os.ReadFile(program)
	if err != nil || string(got) != "pull request 20" {
		t.Errorf("the app in it says %q, %v", got, err)
	}
	// A program that lost its mode on the way would not start.
	if info, err := os.Stat(program); err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("the program unpacked as %v, %v", info.Mode(), err)
	}
}

// The build running is the channel's build, so there is nothing to do.
func TestTheSameBuildIsNoUpdate(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	s := &served{zip: appZip(t, "main")}
	srv := serve(t, s)
	s.list = listJSON(t, build(t, key, "main", "0.3.0-main.4", srv.URL+"/dev/app.zip", s.zip))
	src := &Source{Copies: []string{srv.URL + "/dev/channels.json"}, Client: srv.Client(), Own: "main"}
	rel, err := newUpdater(t, src, "0.3.0-main.4", key).Check(context.Background())
	if err != nil || rel != nil {
		t.Errorf("offered %v, %v", rel, err)
	}
}

// Sideways is allowed: a build that is older by its number is still
// installed when it is the channel's.
func TestAnOlderNumberIsStillOffered(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	s := &served{zip: appZip(t, "pr 5")}
	srv := serve(t, s)
	s.list = listJSON(t, build(t, key, "pr-5", "0.3.0-pr5.1", srv.URL+"/dev/app.zip", s.zip))
	src := &Source{Copies: []string{srv.URL + "/dev/channels.json"}, Client: srv.Client(), Picked: func() string { return "pr-5" }}
	rel, err := newUpdater(t, src, "0.3.0-pr20.9", key).Check(context.Background())
	if err != nil || rel == nil || rel.Version != "0.3.0-pr5.1" {
		t.Errorf("offered %v, %v", rel, err)
	}
}

// A build signed with any other key is refused before it is unpacked.
func TestABuildSignedByAnybodyElseIsRefused(t *testing.T) {
	t.Parallel()
	ours, theirs := testKey(t), testKey(t)
	s := &served{zip: appZip(t, "not ours")}
	srv := serve(t, s)
	s.list = listJSON(t, build(t, theirs, "main", "9.9.9", srv.URL+"/dev/app.zip", s.zip))
	src := &Source{Copies: []string{srv.URL + "/dev/channels.json"}, Client: srv.Client(), Own: "main"}
	u := newUpdater(t, src, "0.3.0-main.4", ours)
	if rel, err := u.Check(context.Background()); err != nil || rel == nil {
		t.Fatalf("check: %v, %v", rel, err)
	}
	if err := u.DownloadAndInstall(context.Background()); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Errorf("installed a build signed by somebody else: %v", err)
	}
	if u.DownloadedPath() != "" {
		t.Error("something was staged")
	}
}

// A zip swapped on the server after it was signed fails its checksum.
func TestASwappedZipIsRefused(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	s := &served{}
	srv := serve(t, s)
	signed := appZip(t, "signed")
	s.list = listJSON(t, build(t, key, "main", "9.9.9", srv.URL+"/dev/app.zip", signed))
	s.zip = appZip(t, "swapped")
	src := &Source{Copies: []string{srv.URL + "/dev/channels.json"}, Client: srv.Client(), Own: "main"}
	u := newUpdater(t, src, "0.3.0-main.4", key)
	if _, err := u.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := u.DownloadAndInstall(context.Background()); err == nil {
		t.Error("a swapped zip was installed")
	}
}

// A server that sends more than the list promised is cut off.
func TestADownloadLargerThanPromisedStops(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	s := &served{zip: appZip(t, "x"), extra: 1 << 20}
	srv := serve(t, s)
	s.list = listJSON(t, build(t, key, "main", "9.9.9", srv.URL+"/dev/app.zip", s.zip))
	src := &Source{Copies: []string{srv.URL + "/dev/channels.json"}, Client: srv.Client(), Own: "main"}
	u := newUpdater(t, src, "0.3.0-main.4", key)
	if _, err := u.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := u.DownloadAndInstall(context.Background()); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Errorf("got %v", err)
	}
}

// A list that is missing, for example while the first build is still
// being made, is an error to show, not a crash.
func TestAMissingListIsAnError(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	srv := serve(t, &served{})
	src := &Source{Copies: []string{srv.URL + "/nowhere.json"}, Client: srv.Client()}
	if _, err := newUpdater(t, src, "1", key).Check(context.Background()); err == nil {
		t.Error("no error")
	}
}

// When the newest commit was built is kept only beside a newest commit
// the list keeps.
func TestParseKeepsWhenTheNewestWasBuiltOnlyBesideIt(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	zipped := appZip(t, "x")
	built := time.Date(2026, 12, 2, 15, 21, 0, 0, time.UTC)
	for newest, want := range map[string]time.Time{"def5678": built, "abc1234": {}, "": {}} {
		b := build(t, key, "pr-3", "0.3.0-pr3.abc1234", "https://example.com/a.zip", zipped)
		b.Newest, b.NewestBuilt = newest, built
		list, err := Parse(listJSON(t, b))
		if err != nil {
			t.Fatal(err)
		}
		if got := list.Channels[0].NewestBuilt; !got.Equal(want) {
			t.Errorf("beside %q: kept %v, want %v", newest, got, want)
		}
	}
}

// The channel list comes off the network, so nothing in it may crash the
// app, and whatever is kept passes Check.
func FuzzParse(f *testing.F) {
	f.Add([]byte(`{"channels":[{"channel":"main","name":"main","version":"0.3.0-main.1","commit":"abc1234","url":"https://example.com/a.zip","size":10,"sha256":"` + strings.Repeat("a", 64) + `","signature":"` + b64(make([]byte, 64)) + `"}]}`))
	f.Add([]byte(`{"channels":[{"channel":"pr-0"},{"channel":"pr-1","published":"x"}]}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"channels":[{"channel":"main","name":"main","version":"0.3.0-main.1","commit":"abc1234","url":"https://example.com/a.zip","stored":{"size":12,"sha256":"` + strings.Repeat("b", 64) + `","signature":"` + b64(make([]byte, 64)) + `","claim":"` + b64(make([]byte, 64)) + `","packedSize":4},"size":10,"sha256":"` + strings.Repeat("a", 64) + `","signature":"` + b64(make([]byte, 64)) + `"}]}`))
	f.Add([]byte(`{"channels":[{"channel":"pr-3","name":"#3","version":"0.3.0-pr3.abc1234","commit":"abc1234","newest":"def5678","url":"https://example.com/a.zip","size":10,"sha256":"` + strings.Repeat("a", 64) + `","signature":"` + b64(make([]byte, 64)) + `"}]}`))
	f.Add([]byte(`{"channels":[{"channel":"main","name":"main","version":"0.3.0-main.1","commit":"abc1234","url":"https://example.com/a.zip","stored":{"size":12,"sha256":"` + strings.Repeat("b", 64) + `","signature":"!!","claim":"","packedSize":4},"size":10,"sha256":"` + strings.Repeat("a", 64) + `","signature":"` + b64(make([]byte, 64)) + `"}]}`))
	f.Add([]byte(`{"channels":[],"merged":["pr-46","main","pr-46","../pr-9"],"closed":["pr-12","pr-0","pr-12"]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		list, err := Parse(data)
		if err != nil {
			return
		}
		// What a list says of the pull requests that ended is only ever
		// shown, so it holds nothing but pull requests, each once.
		for _, ended := range [][]string{list.Merged, list.Closed} {
			if len(ended) > maxEnded {
				t.Fatalf("kept %d pull requests that ended, more than %d", len(ended), maxEnded)
			}
			once := map[string]bool{}
			for _, ch := range ended {
				if !ValidChannel(ch) || ch == "main" || once[ch] {
					t.Fatalf("kept %q among the pull requests that ended", ch)
				}
				once[ch] = true
			}
		}
		seen := map[string]bool{}
		for _, b := range list.Channels {
			if err := b.Check(); err != nil {
				t.Fatalf("kept a build that fails its check: %v", err)
			}
			if seen[b.Channel] {
				t.Fatalf("channel %s twice", b.Channel)
			}
			seen[b.Channel] = true
			if b.Newest != "" && (!commitPattern.MatchString(b.Newest) || strings.HasPrefix(b.Newest, b.Commit)) {
				t.Fatalf("kept %q as a newer commit than %q", b.Newest, b.Commit)
			}
			if b.Newest == "" && !b.NewestBuilt.IsZero() {
				t.Fatalf("kept when %v was built beside no newer commit", b.NewestBuilt)
			}
			if b.Unbuilt != "" && (b.Newest != "" || !commitPattern.MatchString(b.Unbuilt) || strings.HasPrefix(b.Unbuilt, b.Commit)) {
				t.Fatalf("kept %q as a failed commit of %q", b.Unbuilt, b.Commit)
			}
			if st := b.Stored; st != nil && (st.PackedSize <= 0 || st.PackedSize > packedBound(st.Size) || st.Size <= 0 || st.Size > MaxBuild) {
				t.Fatalf("kept a stored zip of %d bytes, %d packed", st.Size, st.PackedSize)
			}
			if _, err := Release(b); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func TestCommitURLOnlyNamesACommit(t *testing.T) {
	t.Parallel()
	if got := CommitURL("a1b2c3d4e5f6"); got != "https://github.com/timmrkz/framefairy/commit/a1b2c3d4e5f6" {
		t.Errorf("got %q", got)
	}
	for _, c := range []string{"", "abc", "../../evil", "A1B2C3D", "a1b2c3d?x=1", "a1b2c3d/../x"} {
		if got := CommitURL(c); got != "" {
			t.Errorf("%q gave %q", c, got)
		}
	}
}

// The claim says which build an entry is: its channel, version, commit,
// size and checksum, all at once. Change any of them and it no longer
// holds, and an entry without one is not taken by an app that checks.
func TestAClaimSaysWhichBuild(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	public := key.Public().(ed25519.PublicKey)
	b := build(t, key, "pr-5", "0.3.0-pr5.1", "https://example.com/pr-5.zip", appZip(t, "x"))
	if err := VerifyClaim(public, b); err != nil {
		t.Fatalf("the claim made for it does not hold: %v", err)
	}
	for name, change := range map[string]func(*Build){
		"another channel": func(b *Build) { b.Channel = "main" },
		"another version": func(b *Build) { b.Version = "9.9.9" },
		"another commit":  func(b *Build) { b.Commit = "fedcba9" },
		"another size":    func(b *Build) { b.Size++ },
		"another zip":     func(b *Build) { b.SHA256 = strings.Repeat("0", 64) },
		"no claim":        func(b *Build) { b.Claim = "" },
	} {
		c := b
		change(&c)
		if err := VerifyClaim(public, c); err == nil {
			t.Errorf("%s: the claim still held", name)
		}
	}
	// What the claim leaves out is only shown, never installed by.
	c := b
	c.Name, c.URL, c.Published = "a new title", "https://example.com/elsewhere.zip", b.Published.Add(time.Hour)
	if err := VerifyClaim(public, c); err != nil {
		t.Errorf("a new title or address broke the claim: %v", err)
	}
	if err := VerifyClaim(testKey(t).Public().(ed25519.PublicKey), b); err == nil {
		t.Error("a claim held against somebody else's key")
	}
}

// A build signed for one channel, offered as another: a pull request's
// build put in main's place, with a newer number. Its zip is ours, so the
// signature over the zip alone lets it through. The claim does not.
func TestABuildOfferedAsAnotherIsRefused(t *testing.T) {
	t.Parallel()
	key := testKey(t)
	s := &served{zip: appZip(t, "pull request 5")}
	srv := serve(t, s)
	b := build(t, key, "pr-5", "0.3.0-pr5.1", srv.URL+"/dev/app.zip", s.zip)
	b.Channel, b.Name, b.Version = "main", "main", "0.3.0-main.99"
	s.list = listJSON(t, b)

	// An app from before claims takes it, which is the hole.
	before := &Source{Copies: []string{srv.URL + "/dev/channels.json"}, Client: srv.Client(), Own: "main"}
	if rel, err := newUpdater(t, before, "0.3.0-main.4", key).Check(context.Background()); err != nil || rel == nil {
		t.Fatalf("without the claim checked it was not even offered, so this proves nothing: %v, %v", rel, err)
	}

	src := &Source{Copies: []string{srv.URL + "/dev/channels.json"}, Client: srv.Client(), Own: "main",
		Key: key.Public().(ed25519.PublicKey)}
	u := newUpdater(t, src, "0.3.0-main.4", key)
	rel, err := u.Check(context.Background())
	if err == nil || rel != nil {
		t.Fatalf("a pull request's build was offered as main: %v, %v", rel, err)
	}
	if !strings.Contains(err.Error(), "not signed as what the channel list says") {
		t.Errorf("refused for another reason: %v", err)
	}
	if s.zips.Load() != 0 {
		t.Error("the build was downloaded before it was refused")
	}
}
