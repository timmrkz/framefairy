package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/spf13/afero"

	"framefairy/engine"
	"framefairy/internal/ffmpegtest"
	"framefairy/internal/fixtures"
)

// A video exported again under its name while it is open is the new file
// from the next frame asked for on: no frame of the old one is shown
// beside the new ones, not one kept from before, not one from a decoder
// that still has the old file open. The decoder is the video's one, so
// the one of the old file is closed.
//
// The new file takes the old one's place by a rename, the way an exporter
// that writes beside it does, or is written over it, the way one that
// opens it again does.
//
// Not parallel: library sets the environment the store reads.
//
// On the real disk: the decoder is a program that reads the files.
func TestAVideoReplacedWhileOpenShowsOnlyTheNewFile(t *testing.T) {
	ffmpegtest.Need(t)
	needDecoder(t)
	const w, h, size = 64, 36, 64 * 36 * 4
	for _, how := range []string{"renamed over", "written over"} {
		t.Run(how, func(t *testing.T) {
			svc, mine, _ := library(t)
			fixtures.Copy(t, "small-10s.mp4", mine)
			handler := mediaMiddleware(svc)(http.NotFoundHandler())
			grid := gridOf(t, mine)
			get := func(route string, more url.Values) *httptest.ResponseRecorder {
				q := url.Values{"path": {mine}, "w": {fmt.Sprint(w)}, "h": {fmt.Sprint(h)}, "grid": {grid}}
				for k, v := range more {
					q[k] = v
				}
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, httptest.NewRequest("GET", route+"?"+q.Encode(), nil))
				return rec
			}
			look := func(frame int) string {
				rec := get("/frames/look", url.Values{"frame": {fmt.Sprint(frame)}, "shown": {"-1"}})
				if rec.Code != http.StatusOK || rec.Body.Len() < 8+size {
					t.Fatalf("a look at frame %d answered %d with %d bytes, %v", frame, rec.Code, rec.Body.Len(), rec.Header())
				}
				return rec.Body.String()[8 : 8+size]
			}
			if rec := get("/frames/hold", nil); rec.Code != http.StatusNoContent {
				t.Fatalf("hold answered %d", rec.Code)
			}
			frames := []int{12, 13, 20, 3}
			old := map[int]string{}
			for _, f := range frames {
				old[f] = look(f)
			}
			// The newest naming the window had of the frames it keeps, and
			// the first of the new file, which has to be newer, or the
			// window keeps the old file's frames.
			naming := func(frame int) uint64 {
				rec := get("/frames/look", url.Values{"frame": {fmt.Sprint(frame)}, "shown": {"-1"}, "win": {"w"}, "n": {"1"}})
				n, err := strconv.ParseUint(rec.Header().Get("X-Frames-Keep-N"), 10, 64)
				if err != nil {
					t.Fatalf("a look names no frames to keep, %v", rec.Header())
				}
				return n
			}
			had := naming(frames[0])

			if how == "written over" {
				data, err := os.ReadFile(fixtures.Path(t, "grey-12s.mp4"))
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(mine, data, 0o644); err != nil {
					t.Fatal(err)
				}
			} else {
				beside := mine + ".part"
				fixtures.Copy(t, "grey-12s.mp4", beside)
				if err := os.Rename(beside, mine); err != nil {
					t.Fatal(err)
				}
			}

			if n := naming(frames[0]); n <= had {
				t.Errorf("the new file's frames to keep are naming %d, the window had %d of the old and keeps those", n, had)
			}

			// What a program that never saw the old file shows of the new.
			fresh, again, _ := library(t)
			fixtures.Copy(t, "grey-12s.mp4", again)
			other := mediaMiddleware(fresh)(http.NotFoundHandler())
			for _, f := range frames {
				rec := httptest.NewRecorder()
				other.ServeHTTP(rec, httptest.NewRequest("GET", "/frames/look?"+url.Values{"path": {again}, "w": {fmt.Sprint(w)}, "h": {fmt.Sprint(h)},
					"grid": {grid}, "frame": {fmt.Sprint(f)}, "shown": {"-1"}}.Encode(), nil))
				want := rec.Body.String()[8 : 8+size]
				switch got := look(f); got {
				case want:
				case old[f]:
					t.Errorf("frame %d is the old file's", f)
				default:
					t.Errorf("frame %d is neither the old file's nor the new one's", f)
				}
			}
			// The hold is the video's, so the new decoder stands under it.
			svc.previews.reapOnce(-time.Hour)
			svc.previews.mu.Lock()
			defer svc.previews.mu.Unlock()
			if v := svc.previews.videos[mine]; v == nil || v.decoder == nil || v.held != 1 {
				t.Errorf("the decoder of the new file is not held by who held the old one: %+v", v)
			}
		})
	}
}

// statHeld is the disk, whose look at one file says that it began and waits
// to be let go, the way a network drive that wakes up does.
type statHeld struct {
	afero.Fs
	path         string
	began, letGo chan struct{}
	once         sync.Once
}

func (f *statHeld) Stat(path string) (os.FileInfo, error) {
	if path == f.path {
		f.once.Do(func() { close(f.began) })
		<-f.letGo
	}
	return f.Fs.Stat(path)
}

// A drive that takes long to answer for one video holds up no other: the
// look at the file waits outside the lock every pull of every play takes.
func TestASlowDriveHoldsUpNoOtherVideo(t *testing.T) {
	needDecoder(t)
	slow, quick := "/slow/a.mp4", "/quick/b.mp4"
	files := &statHeld{Fs: afero.NewMemMapFs(), path: slow, began: make(chan struct{}), letGo: make(chan struct{})}
	m := engine.NewMachine(files)
	p := &previews{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _, _ = p.framesOf(m, slow)
	}()
	<-files.began
	// With the lock held by the look at the slow one, this never returns.
	if _, _, err := p.framesOf(m, quick); err != nil {
		t.Error(err)
	}
	close(files.letGo)
	<-done
	p.reapOnce(-time.Hour)
}

// Everything the window does to a video's frames at once while the file
// is replaced under it, again and again: looks, holds and releases from
// several workspaces, and decoders let go of. No ask gets half of a pair,
// none hangs, and once the last file is there it is the one shown.
//
// Not parallel: library sets the environment the store reads.
//
// On the real disk: the decoder is a program that reads the files.
func TestAVideoReplacedUnderEverythingAtOnce(t *testing.T) {
	ffmpegtest.Need(t)
	needDecoder(t)
	svc, mine, _ := library(t)
	files := []string{"small-10s.mp4", "grey-12s.mp4"}
	fixtures.Copy(t, files[0], mine)
	handler := mediaMiddleware(svc)(http.NotFoundHandler())
	grid := gridOf(t, mine)
	get := func(route string, frame int) *httptest.ResponseRecorder {
		q := url.Values{"path": {mine}, "w": {"64"}, "h": {"36"}, "grid": {grid}, "frame": {fmt.Sprint(frame)}, "shown": {"-1"}}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", route+"?"+q.Encode(), nil))
		return rec
	}
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Go(func() {
			for i := range 10 {
				switch (g + i) % 5 {
				case 0:
					get("/frames/hold", 0)
				case 1:
					get("/frames/release", 0)
				case 2:
					svc.previews.reapOnce(-time.Hour)
				default:
					if rec := get("/frames/look", (g*7+i*3)%40); rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
						t.Errorf("a look answered %d, %s", rec.Code, rec.Body.String())
					}
				}
			}
		})
	}
	wg.Go(func() {
		for i := range 5 {
			beside := mine + ".part"
			fixtures.Copy(t, files[(i+1)%2], beside)
			if err := os.Rename(beside, mine); err != nil {
				t.Error(err)
			}
		}
	})
	// A look that never ends is go test's -timeout to end.
	wg.Wait()
	last := get("/frames/look", 30)
	fresh, again, _ := library(t)
	fixtures.Copy(t, files[1], again)
	want := httptest.NewRecorder()
	mediaMiddleware(fresh)(http.NotFoundHandler()).ServeHTTP(want, httptest.NewRequest("GET", "/frames/look?"+url.Values{"path": {again}, "w": {"64"}, "h": {"36"},
		"grid": {grid}, "frame": {"30"}, "shown": {"-1"}}.Encode(), nil))
	if want.Body.Len() < 64*36*4 || last.Body.String() != want.Body.String() {
		t.Errorf("the frame after the last file came is not that file's, %d bytes, %v", last.Body.Len(), last.Header())
	}
}
