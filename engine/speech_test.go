package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"framefairy/engine/runlog"

	"github.com/spf13/afero"
)

// modelServer serves the files of a model, ranges and all, and counts what
// it was asked for, so the whole install runs without reaching the real
// internet.
type modelServer struct {
	*httptest.Server
	mu    sync.Mutex
	files map[string][]byte
	asked []string
}

func serving(t *testing.T, files map[string][]byte) *modelServer {
	t.Helper()
	s := &modelServer{files: files}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		s.mu.Lock()
		body, ok := s.files[name]
		s.asked = append(s.asked, strings.TrimSpace(name+" "+r.Header.Get("Range")))
		s.mu.Unlock()
		if !ok {
			http.Error(w, "gone", http.StatusNotFound)
			return
		}
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(body))
	}))
	t.Cleanup(s.Close)
	return s
}

// gives has the server give body for a file from now on, and forgets what
// it was asked for.
func (s *modelServer) gives(name string, body []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files[name], s.asked = body, nil
}

func (s *modelServer) askedFor() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.asked)
}

// testModel is a speech model of three files, as from a server.
func testModel(from string) (SpeechModel, map[string][]byte) {
	files := map[string][]byte{
		"joiner.int8.onnx":  []byte("a small file"),
		"encoder.int8.onnx": bytes.Repeat([]byte("not really a model "), 5000),
		"tokens.txt":        []byte("a 0\nb 1\n"),
	}
	m := SpeechModel{Name: "test-model", Title: "Test", From: from}
	for _, name := range []string{"joiner.int8.onnx", "encoder.int8.onnx", "tokens.txt"} {
		size := int64(len(files[name]))
		m.Files = append(m.Files, SpeechFile{name, size, fmt.Sprintf("%x", sha256.Sum256(files[name]))})
		m.Download += size
	}
	return m, files
}

func quietLog() *runlog.Log { return runlog.New(io.Discard, false, false) }

// online is a machine handed the network, for a test whose download
// comes from a server of its own.
func online() *Machine {
	m := NewMachine(afero.NewMemMapFs())
	m.network = http.DefaultTransport
	return m
}

// On the real disk: the speech model lands in the folder the speech library loads.
func TestInstallingASpeechModel(t *testing.T) {
	t.Run("its files arrive and it is usable", func(t *testing.T) {
		dir := t.TempDir()
		_, files := testModel("")
		s := serving(t, files)
		m, _ := testModel(s.URL)
		if m.Installed(dir) {
			t.Fatal("said it was there before anything happened")
		}
		// Installing again does nothing and does not fetch.
		for range 2 {
			if err := online().InstallSpeechModel(context.Background(), quietLog(), m, dir); err != nil {
				t.Fatal(err)
			}
		}
		if !m.Installed(dir) {
			t.Fatal("installed and then said it was not there")
		}
		if got, want := s.askedFor(), []string{"joiner.int8.onnx", "encoder.int8.onnx", "tokens.txt"}; !slices.Equal(got, want) {
			t.Errorf("fetched %q, want each file once, %q", got, want)
		}
		for name, want := range files {
			if got, err := os.ReadFile(filepath.Join(dir, m.Name, name)); err != nil || !bytes.Equal(got, want) {
				t.Errorf("%s is not the file that was served: %d bytes, %v", name, len(got), err)
			}
		}
		// Nothing half finished is left lying about.
		if entries, _ := os.ReadDir(dir); len(entries) != 1 {
			t.Errorf("left %v, want the model and nothing else", entries)
		}
	})

	// What arrives over a network is untrusted, and a maker can put another
	// file where the one the app was tested with was.
	t.Run("a file that was replaced is refused, and a second try works", func(t *testing.T) {
		dir := t.TempDir()
		_, files := testModel("")
		right := files["encoder.int8.onnx"]
		s := serving(t, files)
		m, _ := testModel(s.URL)
		s.gives("encoder.int8.onnx", bytes.ToUpper(right))
		if err := online().InstallSpeechModel(context.Background(), quietLog(), m, dir); err == nil {
			t.Fatal("took a file with the wrong checksum")
		}
		if m.Installed(dir) {
			t.Error("a model with a wrong file was installed")
		}
		s.gives("encoder.int8.onnx", right)
		if err := online().InstallSpeechModel(context.Background(), quietLog(), m, dir); err != nil {
			t.Fatal(err)
		}
		// The wrong bytes went, and the file that was right was kept.
		if got, want := s.askedFor(), []string{"encoder.int8.onnx", "tokens.txt"}; !slices.Equal(got, want) {
			t.Errorf("the second try fetched %q, want %q", got, want)
		}
	})

	t.Run("a stopped download carries on in the file it stopped in", func(t *testing.T) {
		dir := t.TempDir()
		_, files := testModel("")
		s := serving(t, files)
		m, _ := testModel(s.URL)
		part := filepath.Join(dir, m.Name+".part")
		if err := os.Mkdir(part, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, have := range map[string]int{"joiner.int8.onnx": len(files["joiner.int8.onnx"]), "encoder.int8.onnx": 1000} {
			if err := os.WriteFile(filepath.Join(part, name), files[name][:have], 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := online().InstallSpeechModel(context.Background(), quietLog(), m, dir); err != nil {
			t.Fatal(err)
		}
		if got, want := s.askedFor(), []string{"encoder.int8.onnx bytes=1000-", "tokens.txt"}; !slices.Equal(got, want) {
			t.Errorf("fetched %q, want only what was missing, %q", got, want)
		}
		if got, _ := os.ReadFile(filepath.Join(dir, m.Name, "encoder.int8.onnx")); !bytes.Equal(got, files["encoder.int8.onnx"]) {
			t.Error("the file carried on with is not the file that was served")
		}
	})

	t.Run("a server that says no leaves nothing behind", func(t *testing.T) {
		dir := t.TempDir()
		s := serving(t, nil)
		m, _ := testModel(s.URL)
		if err := online().InstallSpeechModel(context.Background(), quietLog(), m, dir); err == nil {
			t.Fatal("took a 404 for a model")
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("left %v behind", entries)
		}
	})

	// Cancel has to leave no model rather than half of one, because half a
	// model looks installed and fails on the first second of audio.
	t.Run("cancelling between two files leaves no model", func(t *testing.T) {
		dir := t.TempDir()
		ctx, stop := context.WithCancel(context.Background())
		_, files := testModel("")
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/joiner.int8.onnx" {
				stop()
				<-r.Context().Done()
				return
			}
			_, _ = w.Write(files["joiner.int8.onnx"])
		}))
		defer s.Close()
		m, _ := testModel(s.URL)
		if err := online().InstallSpeechModel(ctx, quietLog(), m, dir); err == nil {
			t.Fatal("a cancelled install reported success")
		}
		if m.Installed(dir) {
			t.Error("a cancelled install left a model")
		}
	})
}

// How far a download has come is said of the whole model, so it only ever
// grows: said of each file, it would run full and start again with the next.
//
// It runs in a bubble, on a network that takes two seconds for every read,
// because progress is said once a second.
//
// On the real disk: the speech model lands in the folder the speech library loads.
func TestTheProgressOfASpeechModelIsOfAllItsFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		model, files := testModel("http://models")
		m := NewMachine(afero.NewMemMapFs())
		m.network = slowly(files)
		var shares []float64
		log := quietLog()
		log.SetSink(func(ev runlog.Event) {
			if ev.Kind == runlog.EventProgress && ev.Fraction >= 0 {
				shares = append(shares, ev.Fraction)
			}
		})
		if err := m.InstallSpeechModel(context.Background(), log, model, dir); err != nil {
			t.Fatal(err)
		}
		// The first of the files is a hundredth of the model and less.
		if len(shares) < 2 || shares[0] > 0.01 || shares[len(shares)-1] != 1 || !slices.IsSorted(shares) {
			t.Errorf("the shares said were %v, want nearly nothing after the first file, then growing to 1", shares)
		}
	})
}

// slowly is a network that serves files and takes two seconds for every
// read of one, on the bubble's clock.
type slowly map[string][]byte

func (s slowly) RoundTrip(r *http.Request) (*http.Response, error) {
	body := s[strings.TrimPrefix(r.URL.Path, "/")]
	return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(body)),
		Body: io.NopCloser(slowReader{bytes.NewReader(body)})}, nil
}

type slowReader struct{ io.Reader }

func (r slowReader) Read(p []byte) (int, error) {
	time.Sleep(2 * time.Second) //nolint:forbidigo // synctest bubble
	return r.Reader.Read(p)
}

// The list is what the app offers, so it has to be offerable: every
// entry needs the words a person reads before agreeing to a download, and
// exactly one is the one to reach for when nobody has chosen.
func TestEverySpeechModelCanBeOffered(t *testing.T) {
	models := SpeechModels()
	if len(models) == 0 {
		t.Fatal("no speech models at all")
	}
	recommended := 0
	seen := map[string]bool{}
	for _, m := range models {
		if m.Name == "" || m.Title == "" || m.About == "" || m.Languages == "" {
			t.Errorf("%q cannot be shown: %+v", m.Name, m)
		}
		// A commit, and not a branch or a release, whose files can change.
		if !regexp.MustCompile(`^https://huggingface\.co/[^/]+/[^/]+/resolve/[0-9a-f]{40}$`).MatchString(m.From) {
			t.Errorf("%s is not fetched over https from one revision: %q", m.Name, m.From)
		}
		// Untrusted input. A file with no checksum is a file nothing checks.
		total := int64(0)
		for _, f := range m.Files {
			if f.Name == "" || f.Size <= 0 || len(f.SHA256) != 64 {
				t.Errorf("%s has a file nothing checks: %+v", m.Name, f)
			}
			total += f.Size
		}
		// Fetched by hand it lands straight in its folder, and tokens.txt
		// says it is there.
		if last := m.Files[len(m.Files)-1].Name; last != "tokens.txt" {
			t.Errorf("%s has its %s last, so a download by hand that stops looks installed", m.Name, last)
		}
		// Without this the app cannot say what the download costs, and
		// a download nobody agreed to is a download nobody wanted.
		if total == 0 || m.Download != total {
			t.Errorf("%s says it is %d bytes and its files come to %d", m.Name, m.Download, total)
		}
		if seen[m.Name] {
			t.Errorf("%s is listed twice", m.Name)
		}
		seen[m.Name] = true
		if m.Recommended {
			recommended++
		}
		if found, ok := SpeechModelByName(m.Name); !ok || found.Name != m.Name {
			t.Errorf("%s cannot be found by name", m.Name)
		}
	}
	if recommended != 1 {
		t.Errorf("%d models are recommended, want exactly 1", recommended)
	}
	if _, ok := SpeechModelByName("no-such-model"); ok {
		t.Error("found a model that does not exist")
	}
}

// The one in the catalogue has to be the one the rest of the app already
// looks for, or the app downloads a model and then says none is installed.
func TestTheRecommendedModelIsTheOneTheAppLooksFor(t *testing.T) {
	var recommended SpeechModel
	for _, m := range SpeechModels() {
		if m.Recommended {
			recommended = m
		}
	}
	if want := filepath.Base(DefaultModelDir()); recommended.Name != want {
		t.Errorf("the catalogue installs %s and the engine opens %s", recommended.Name, want)
	}
}

// A speech model folder is ready once its tokens.txt is there and not
// empty. The app checked the same thing its own way and took an empty
// file, which a download cut short leaves, for a model.
//
// On the real disk: the speech library loads the model folder, so it is looked at on the disk.
func TestASpeechModelIsReadyByItsTokens(t *testing.T) {
	dir := t.TempDir()
	if SpeechModelReady(dir) {
		t.Error("an empty folder is ready")
	}
	tokens := filepath.Join(dir, "tokens.txt")
	if err := os.WriteFile(tokens, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if SpeechModelReady(dir) {
		t.Error("an empty tokens.txt is ready")
	}
	if err := os.WriteFile(tokens, []byte("a 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !SpeechModelReady(dir) {
		t.Error("a model with its tokens is not ready")
	}
}
