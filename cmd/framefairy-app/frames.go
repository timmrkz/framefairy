package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"

	"framefairy/engine"
	"framefairy/engine/fileio"
	"framefairy/engine/runes"
	"framefairy/internal/framewire"
)

// The picture of the episode, decoded on the Go side by the episode's
// decoder, see engine.EpisodeFrames. The page starts a play, pulls its
// frames and its sound a few at a time and closes them. ffmpeg decodes only
// as far as the page has pulled, a few frames ahead: WebKit takes whatever
// a response writes without ever pushing back, so one long response would
// have let ffmpeg decode the whole episode into memory while the page
// stood paused. A play paused gives the decoder back and keeps the rest, so
// it goes on at once.
//
//	/frames/look?path=<episode>&frame=<frame>&w=<width>&h=<height>&grid=<grid>&shown=<frame>&win=<window>&n=<sent>[&move=1][&kept=1]
//	                                 the frame for where the hand is, see
//	                                 serveLook and engine.Schedule
//	/frames/near?path=<episode>&frame=<frame>&w=<width>&h=<height>&grid=<grid>&win=<window>&n=<sent>
//	                                 the frames kept around a place the
//	                                 window does not hold, see serveNear
//	/frames/ahead?path=<episode>&w=<width>&h=<height>&grid=<grid>&frames=<frame>,...&cards=<frame>,...&has=<frame>,...&win=<window>&n=<sent>[&held=1]
//	                                 what to read while the hand rests,
//	                                 answered by the frames read that the
//	                                 window does not hold, see serveAhead
//	/frames/play?...                 a play of a clip, its pictures and its
//	/frames/play/go?...              sound as two streams, and what changes
//	/frames/play/hold?...            it while it plays, see servePlay and
//	/frames/play/loop?...            the routes beside it in play.go
//	/frames/play/take?...
//	/frames/table?path=<episode>     the moment each frame of the video
//	                                 holds from and the moment it begins,
//	                                 which the window looks a moment up
//	                                 in, see serveTable
//	/frames/read?id=<id>&n=<frames>  frames, see writeFrames
//	/frames/close?id=<id>
//	/frames/levels?path=<episode>  the loudness, see serveLoudness
//	/frames/levels/look?path=<episode>&from=<seconds>&to=<seconds>&has=<version>&count=<readings>&win=<window>&n=<sent>
//	                                 the loudness of the clip timeline's
//	                                 view, see serveLoudnessLook
//
// Every answer to a look, a near and an ahead names the frames the
// window keeps, X-Frames-Keep, as runs, 33-52,90, with X-Frames-Keep-N,
// which grows with every change: the window keeps the frames of the
// newest it has had and no others, see engine.Keeps.
//
// The sound of every episode comes the same way, from the episode's
// decoder, see engine.EpisodeFrames.Sound, read by the rule the render and
// the transcription read it by: a stream of it is read like a stream of
// frames, each frame engine.SoundChunk moments of it.
//
// previews are the streams of the video preview, one set for the app,
// which FrameFairy keeps, and the captions drawn over them. Its zero value
// is ready. The episode's decoder is found by the finder of the app's
// machine, so it is checked once for the program, as ffmpeg is.
type previews struct {
	mu   sync.Mutex
	open map[string]*preview
	// The decoder of each video a frame was asked of, see videoFrames.
	videos map[string]*videoFrames
	// Started with the first stream, it closes the ones nobody pulls.
	reaping bool
	// tracks are the caption views the window was given, framings the
	// framings of the clips it was given, clips the clip each framing of
	// the clip list is of, turns the framing R turns each part of a clip
	// to, by the clip's framing, and layers counts the caption layers
	// drawn, see captions.go and dress.go. unlaid are the captions of the
	// clip list, named before they are laid out, see captionName.
	tracks   tracks
	unlaid   recent[*laying]
	framings recent[framed]
	clips    recent[clipRef]
	turns    recent[map[int]string]
	layers   layerTally
	// within gives the context a request for captions runs in, see
	// captionsWithin. Nil in the app. A test hands in its own, to end a
	// request's time at once, never by the clock.
	within func(context.Context) (context.Context, context.CancelFunc)
}

// videoFrames is what the frames of one video come from, one for each
// video: its decoder, see engine.EpisodeFrames, and the schedule that
// decides the frames of the video preview while it stands still, see
// serveLook. The two are of one file as it was when they were made, and
// are made again once the file is another, see framesOf: the decoder keeps
// the file open and the schedule keeps frames of it, and a video exported
// again under its name showed the old one's frames beside the new.
//
// One whose video is open in the video preview is held, by how many
// times, and is never closed for standing unused: a click after an hour
// paused finds it as ready as the first. One nobody holds is closed once
// it has stood unused.
type videoFrames struct {
	decoder *engine.EpisodeFrames
	sched   *engine.Schedule
	// file is the file the two read, see fileio.Stamp.
	file string
	held int
}

// close closes the decoder and its schedule for good, on a goroutine of
// its own, since a decoder takes a moment to stop. A request that still
// has them ends with ErrFramesClosed, and the next gets the new ones.
func (v *videoFrames) close() {
	sched, decoder := v.sched, v.decoder
	v.sched, v.decoder = nil, nil
	if decoder == nil {
		return
	}
	go func() {
		sched.Close()
		decoder.Retire()
	}()
}

// A stream that nobody has pulled from for this long is closed, and at
// most this many of a kind are open at once, the least recently pulled
// closed first. A play has one of frames and one of sound, and a play
// taking over from it two more for a moment.
const (
	previewIdle = 20 * time.Second
	previewMost = 6
)

type previewFrame struct {
	at float64
	// stamp is what is written after at, where the stream has more to
	// say of each frame, see servePlay.
	stamp []float64
	data  []byte
	// dressed is what a play's picture is dressed with, see dresser.
	dressed *dressed
	// rest, where it is set, says a play stands at its end, and is no
	// frame, as long as it answers true, see engine.PlayAsk.Waits.
	rest func() bool
}

type preview struct {
	// "play" for a play's frames, "playsound" for its sound, see
	// servePlay. At most previewMost of a kind are open.
	kind   string
	frames chan previewFrame
	// rest is sent on where a play stands at its end, see previewFrame.
	rest chan func() bool
	stop context.CancelFunc
	// When it was last pulled from, as unix nanoseconds.
	pulled atomicTime
	// Closed when ffmpeg has stopped, with why in err.
	done chan struct{}
	err  error
	// How the frames code their brightness, said with every pull that has
	// a frame, see framewire.Picture. Nil for sound.
	light func() framewire.Light
	// Takes back a frame once nothing reads it, see start.
	give func([]byte)
	// The play whose frames or sound it is, see servePlay, and the video
	// it plays.
	play    *engine.Play
	episode string
	// dresser dresses a play's pictures, each written with its dress, see
	// writeDress. Nil for sound.
	dresser *dresser
}

type atomicTime struct {
	mu sync.Mutex
	t  time.Time
}

func (a *atomicTime) set(t time.Time) {
	a.mu.Lock()
	a.t = t
	a.mu.Unlock()
}

func (a *atomicTime) get() time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.t
}

// serveFrames answers the requests for the video preview's streams, its
// captions and its decoder.
func (s *FrameFairy) serveFrames(w http.ResponseWriter, r *http.Request) {
	st, p := s.store, &s.previews
	q := r.URL.Query()
	switch r.URL.Path {
	case "/frames/play":
		p.servePlay(st, w, r, s.answerDresser(r))
	case "/frames/play/go":
		p.servePlayGo(w, r)
	case "/frames/play/hold":
		p.servePlayHold(w, r)
	case "/frames/play/loop":
		p.servePlayLoop(w, r)
	case "/frames/play/take":
		s.servePlayTake(w, r)
	case "/frames/look":
		p.serveLook(st, w, r, s.answerDresser(r))
	case "/frames/near":
		p.serveNear(st, w, r, s.answerDresser(r))
	case "/frames/ahead":
		p.serveAhead(st, w, r, s.answerDresser(r))
	case "/frames/read":
		stream := p.get(q.Get("id"))
		if stream == nil {
			http.NotFound(w, r)
			return
		}
		n, _ := strconv.Atoi(q.Get("n"))
		writeFrames(w, r, stream, min(max(n, 1), 16))
	case "/frames/dress":
		s.serveDress(w, r)
	case "/frames/table":
		s.serveTable(w, r)
	case "/frames/captions/words":
		s.serveWordFrames(w, r)
	case "/frames/levels":
		s.serveLoudness(w, r)
	case "/frames/levels/look":
		s.serveLoudnessLook(w, r)
	case "/frames/close":
		p.close(q.Get("id"))
		w.WriteHeader(http.StatusNoContent)
	case "/frames/hold", "/frames/release":
		path := q.Get("path")
		if !episodeFile(st, path) {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/frames/release" {
			p.release(path)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if err := p.hold(st.machine, path); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

// serveLook answers where the hand is on a paused video preview with a
// frame, see engine.Schedule: frame is the frame of the grid under the
// hand, move says the hand moves over it, and shown is the frame on
// screen, or -1. The answer is the frame as writeFrames writes one, with
// X-Frames-Exact where it is the frame of the place and not one on the
// way, X-Frames-Kept where nothing was decoded for it, and X-Frames-Near
// where frames around it are worth asking for, see serveNear. A look a
// newer one took the place of is answered with no content, and so is one
// with kept, whose window holds the frame of the place at this size: it
// only says where the hand is, for the frames around it to be read. One
// the decoder failed has X-Frames-Error and no frame.
func (p *previews) serveLook(st *store, w http.ResponseWriter, r *http.Request, d *dresser) {
	q := r.URL.Query()
	path, hand, ok := handArgs(st, w, r, true)
	if !ok {
		return
	}
	shown, err := strconv.Atoi(q.Get("shown"))
	if err != nil || shown < 0 || shown >= hand.Grid.Count {
		shown = -1
	}
	hand.Shown, hand.Moving, hand.Has = shown, q.Get("move") == "1", q.Get("kept") == "1"
	frame := hand.Frame
	dec, sched, err := p.framesOf(st.machine, path)
	if err != nil {
		w.Header().Set("X-Frames-Error", runes.Scrub(err.Error(), 300))
		w.WriteHeader(http.StatusOK)
		return
	}
	seen, err := sched.Look(r.Context(), hand)
	// Written, or not, the picture goes back for the decoder's next
	// frames, see engine.Schedule.Give.
	defer sched.Give(seen.Picture)
	keeps(w, sched)
	switch {
	case errors.Is(err, engine.ErrOvertaken), errors.Is(err, engine.ErrShown):
		w.WriteHeader(http.StatusNoContent)
		return
	case r.Context().Err() != nil:
		if err == nil {
			sched.Lost([]engine.Seen{seen})
		}
		return
	case err != nil:
		if !errors.Is(err, engine.ErrFramesClosed) {
			theLog.line(zerolog.WarnLevel, "files").Str("video", filepath.Base(path)).Int("frame", frame).Err(err).Msg("a look failed")
		}
		w.Header().Set("X-Frames-Error", runes.Scrub(err.Error(), 300))
		w.WriteHeader(http.StatusOK)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	if seen.Exact {
		w.Header().Set("X-Frames-Exact", "1")
	}
	if seen.Kept {
		w.Header().Set("X-Frames-Kept", "1")
	}
	if seen.Exact && sched.HasNear(hand) {
		w.Header().Set("X-Frames-Near", "1")
	}
	sched.Lost(writeSeen(r.Context(), w, dec.Light(), []engine.Seen{seen}, d))
}

// keeps names in an answer the frames the window keeps, see
// engine.Keeps, before its frames are written.
func keeps(w http.ResponseWriter, sched *engine.Schedule) {
	k := sched.Keeps()
	w.Header().Set("X-Frames-Keep-N", strconv.FormatUint(k.N, 10))
	w.Header().Set("X-Frames-Keep", k.Text())
}

// serveTable answers with the video's table of frames, see
// framewire.WriteTable: where each frame holds from and where it begins,
// on the grid the engine counts the video's frames on, so the window
// finds the frame that holds a moment, and the moment a frame stands
// for, by looking it up, and counts no frame by a rule of its own.
func (s *FrameFairy) serveTable(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if !episodeFile(s.store, path) {
		http.NotFound(w, r)
		return
	}
	info, err := s.probe(r.Context(), path)
	grid := info.Grid()
	if err != nil || !grid.Valid() {
		http.Error(w, "the frames of the video cannot be read", http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(16*grid.Count))
	_ = framewire.WriteTable(w, grid)
}

// give hands the pictures of frames a schedule sent back to it, once
// they are written or could not be: the window's end of the answer
// copies them before Write returns, see writeFrames.
func give(sched *engine.Schedule, seen []engine.Seen) {
	for _, f := range seen {
		sched.Give(f.Picture)
	}
}

// writeSeen writes frames a schedule sent, each as writeFrames writes
// one, in the light the decoder reads them in, dressed as d says. It
// returns the frames it could not write whole, which the window does
// not keep, see engine.Schedule.Lost.
func writeSeen(ctx context.Context, w http.ResponseWriter, light framewire.Light, seen []engine.Seen, d *dresser) []engine.Seen {
	if light != framewire.SDR {
		w.Header().Set("X-Frames-Light", string(light))
	}
	head := make([]byte, 8)
	for i, f := range seen {
		binary.LittleEndian.PutUint64(head, math.Float64bits(f.At))
		_, err := w.Write(head)
		if err == nil {
			_, err = w.Write(f.Picture)
		}
		if err == nil {
			err = writeDress(w, d.dress(ctx, 0, f.Frame, f.At))
		}
		if err != nil {
			return seen[i:]
		}
	}
	return nil
}

// handArgs reads the episode, the size, the grid and, with frame, the
// frame of a request about the hand, and answers a request that names a
// file outside the library, or a size, grid or frame it cannot have.
func handArgs(st *store, w http.ResponseWriter, r *http.Request, frame bool) (string, engine.Hand, bool) {
	q := r.URL.Query()
	path := q.Get("path")
	if !episodeFile(st, path) {
		http.NotFound(w, r)
		return "", engine.Hand{}, false
	}
	width, _ := strconv.Atoi(q.Get("w"))
	height, _ := strconv.Atoi(q.Get("h"))
	if width < 2 || height < 2 || width > 7680 || height > 4320 {
		http.Error(w, "frames need a width and a height", http.StatusBadRequest)
		return "", engine.Hand{}, false
	}
	grid, ok := framewire.ReadGrid(q.Get("grid"))
	if !ok {
		http.Error(w, "frames need the grid they count on", http.StatusBadRequest)
		return "", engine.Hand{}, false
	}
	hand := engine.Hand{Grid: grid, W: width &^ 1, H: height &^ 1, Shown: -1, Sent: sentOf(q)}
	if frame {
		f, err := strconv.Atoi(q.Get("frame"))
		if err != nil || f < 0 || f >= grid.Count {
			http.Error(w, "a look needs a frame of the grid", http.StatusBadRequest)
			return "", engine.Hand{}, false
		}
		hand.Frame = f
	}
	return path, hand, true
}

// sentOf reads where a request stands among what its window sent, see
// engine.Sent: the window's name, at most 64 characters, and how many it
// had sent. A request without them stands nowhere.
func sentOf(q url.Values) engine.Sent {
	win := q.Get("win")
	n, err := strconv.ParseUint(q.Get("n"), 10, 64)
	if win == "" || len(win) > 64 || err != nil {
		return engine.Sent{}
	}
	return engine.Sent{Window: win, N: n}
}

// frameList reads a list of frames of the grid, "1,2,3", leaving out what
// is no frame of it, and no more than most.
func frameList(text string, grid framewire.Grid, most int) []int {
	var out []int
	for f := range strings.SplitSeq(text, ",") {
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 || n >= grid.Count {
			continue
		}
		if out = append(out, n); len(out) == most {
			break
		}
	}
	return out
}

// serveNear answers with the frames kept around a place the hand rests on
// that the window does not hold, once the decoder has read them, each as
// writeFrames writes one. See engine.Schedule.Near.
func (p *previews) serveNear(st *store, w http.ResponseWriter, r *http.Request, d *dresser) {
	path, hand, ok := handArgs(st, w, r, true)
	if !ok {
		return
	}
	dec, sched, err := p.framesOf(st.machine, path)
	if err != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	near := sched.Near(r.Context(), hand)
	defer give(sched, near)
	if r.Context().Err() != nil {
		sched.Lost(near)
		return
	}
	keeps(w, sched)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	sched.Lost(writeSeen(r.Context(), w, dec.Light(), near, d))
}

// serveAhead hands the schedule what to read while the hand rests, see
// engine.Ahead, and answers once it is read with the frames the window
// does not hold, each as writeFrames writes one, with no content when a
// newer ask took its place, and with X-Frames-Error when the decoder
// could not be opened.
func (p *previews) serveAhead(st *store, w http.ResponseWriter, r *http.Request, d *dresser) {
	path, hand, ok := handArgs(st, w, r, false)
	if !ok {
		return
	}
	q := r.URL.Query()
	dec, sched, err := p.framesOf(st.machine, path)
	if err != nil {
		w.Header().Set("X-Frames-Error", runes.Scrub(err.Error(), 300))
		w.WriteHeader(http.StatusOK)
		return
	}
	// The cards come in the order the clip list shows them, with the
	// places of the chosen clip and of the card under the pointer among
	// them, see engine.CardsInOrder.
	chosen, hovered := placeIn(q.Get("chosen")), placeIn(q.Get("hovered"))
	ahead := engine.Ahead{Grid: hand.Grid, W: hand.W, H: hand.H,
		Frames: frameList(q.Get("frames"), hand.Grid, 16),
		Cards:  cardList(q.Get("cards"), hand.Grid, chosen, hovered),
		Has:    frameList(q.Get("has"), hand.Grid, 512), Held: q.Get("held") == "1", Sent: hand.Sent}
	seen, err := sched.Ahead(r.Context(), ahead)
	defer give(sched, seen)
	keeps(w, sched)
	switch {
	case errors.Is(err, engine.ErrOvertaken):
		w.WriteHeader(http.StatusNoContent)
	case r.Context().Err() != nil:
		sched.Lost(seen)
	case err != nil:
		w.Header().Set("X-Frames-Error", runes.Scrub(err.Error(), 300))
		w.WriteHeader(http.StatusOK)
	default:
		sched.Lost(writeSeen(r.Context(), w, dec.Light(), seen, d))
	}
}

// cardList reads the first frames of the clips on the cards, in the
// order the clip list shows them, and gives at most 256 of them in the
// order they are read, see engine.CardsInOrder. A frame that is no frame
// of the grid keeps its place, so the places of the chosen clip and of
// the card under the pointer still count from the list as shown, and is
// left out after.
func cardList(text string, grid framewire.Grid, chosen, hovered int) []int {
	var cards []int
	for f := range strings.SplitSeq(text, ",") {
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 || n >= grid.Count {
			n = -1
		}
		cards = append(cards, n)
	}
	var out []int
	for _, f := range engine.CardsInOrder(cards, chosen, hovered) {
		if f >= 0 && len(out) < 256 {
			out = append(out, f)
		}
	}
	return out
}

// placeIn is a place in a list as a request names it, -1 for none or
// one that is no number.
func placeIn(v string) int {
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return -1
	}
	return n
}

// answerDresser is what dresses the frames of a look, a near or an
// ahead, as the request's dress words say, see /frames/dress, and the
// frames of the cards of an ahead each as its clip says, by the framing,
// the track and the key at the same place in cardFramings, cardTracks
// and the cardKeys as its frame in cards. A framing the app does not know, forgotten since it was
// sent, sends its frames bare. Have is the tag of the layer of captions
// on screen, which is not sent again.
func (s *FrameFairy) answerDresser(r *http.Request) *dresser {
	q := r.URL.Query()
	path := q.Get("path")
	width, _ := strconv.Atoi(q.Get("w"))
	height, _ := strconv.Atoi(q.Get("h"))
	ask, err := s.readDress(path, q, width, height)
	if err != nil {
		theLog.line(zerolog.DebugLevel, "files").Str("video", filepath.Base(path)).Err(err).Msg("frames sent bare")
	}
	d := newDresser(s, ask, q.Get("have"))
	cards := strings.Split(q.Get("cards"), ",")
	framings := strings.Split(q.Get("cardFramings"), ",")
	tracks := strings.Split(q.Get("cardTracks"), ",")
	keys := q["cardKeys"]
	if q.Get("cards") == "" || len(framings) != len(cards) || len(tracks) != len(cards) || len(keys) != len(cards) {
		return d
	}
	d.cards = map[int]*dressAsk{}
	for i, c := range cards {
		frame, err := strconv.Atoi(c)
		if err != nil || framings[i] == "" {
			continue
		}
		card := url.Values{}
		for _, k := range dressWords {
			if q.Has(k) {
				card.Set(k, q.Get(k))
			}
		}
		card.Del("on")
		card.Del("typing")
		card.Del("part")
		card.Set("framing", framings[i])
		card.Del("track")
		if tracks[i] != "" {
			card.Set("track", tracks[i])
		}
		card.Set("dressKey", keys[i])
		if a, err := s.readDress(path, card, width, height); err == nil && a != nil {
			d.cards[frame] = a
		}
	}
	return d
}

// start runs ffmpeg for a stream. It decodes a frame and waits until the
// page has pulled it before it decodes the next, so the channel holds one.
// Streams of sound and of frames are counted apart, so that seeks of a
// play, each with a sound stream of its own, never close the frames the
// video preview is drawing, nor frames the sound. give, where it is not
// nil, takes back a frame once it is written to the page or dropped, for
// the decoder to read a later one into, see engine.EpisodeFrames.Give.
// startStamped starts a stream, of a play's frames or of its sound, see
// servePlay. Each frame says more of itself than where it starts, see
// previewFrame.stamp.
func (p *previews) startStamped(kind string, light func() framewire.Light,
	give func([]byte), run func(ctx context.Context, got func(previewFrame) error) error) (string, *preview) {
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	id := hex.EncodeToString(raw[:])
	ctx, stop := context.WithCancel(context.Background())
	if give == nil {
		give = func([]byte) {}
	}
	s := &preview{kind: kind, frames: make(chan previewFrame), rest: make(chan func() bool), stop: stop, done: make(chan struct{}), light: light, give: give}
	s.pulled.set(time.Now())
	p.mu.Lock()
	if p.open == nil {
		p.open = map[string]*preview{}
	}
	for {
		oldest, n := "", 0
		for k, o := range p.open {
			if o.kind != kind {
				continue
			}
			n++
			if oldest == "" || o.pulled.get().Before(p.open[oldest].pulled.get()) {
				oldest = k
			}
		}
		if n < previewMost {
			break
		}
		theLog.line(zerolog.DebugLevel, "files").Str("stream", oldest[:6]).Int("open", n).Msg("the stream is closed to make room")
		p.open[oldest].stop()
		delete(p.open, oldest)
	}
	p.open[id] = s
	if !p.reaping {
		p.reaping = true
		go p.reap()
	}
	p.mu.Unlock()
	go func() {
		defer close(s.done)
		err := streamSafely(func() error {
			return run(ctx, func(f previewFrame) error {
				// A frame or a chunk of sound is handed over in a buffer of
				// its own, see engine.EpisodeFrames.Stream, and kept as it
				// is until it is written to the page, see writeFrames, or
				// dropped here. A play standing at its end says so to the
				// next pull alone, see writeFrames.
				if f.rest != nil {
					select {
					case s.rest <- f.rest:
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				select {
				case s.frames <- f:
					return nil
				case <-ctx.Done():
					s.give(f.data)
					return ctx.Err()
				}
			})
		})
		// Stopped from here, whatever ffmpeg said as it was killed, or the
		// episode's decoder closed under it: the page asks another stream.
		if ctx.Err() != nil || errors.Is(err, engine.ErrFramesClosed) {
			err = context.Canceled
		} else if err != nil {
			theLog.line(zerolog.WarnLevel, "files").Str("stream", id[:6]).Err(err).Msg("the stream failed")
		}
		s.err = err
	}()
	return id, s
}

// streamSafely runs a stream and turns a panic into the stream's error.
// A stream reads a video nobody has checked, on a goroutine of its own
// that outlives the request that started it, so the recover around that
// request, see mediaMiddleware, does not reach it, and a panic in it
// ended the whole app, issue #604. The page asks another stream, as it does for one that
// failed.
func streamSafely(run func() error) (err error) {
	defer func() {
		if caught := recover(); caught != nil {
			theLog.line(zerolog.ErrorLevel, "files").Str("stack", string(debug.Stack())).Msgf("the stream stopped unexpectedly: %v", caught)
			err = fmt.Errorf("the stream stopped unexpectedly: %v", caught)
		}
	}()
	return run()
}

func (p *previews) get(id string) *preview {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.open[id]
	if s != nil {
		s.pulled.set(time.Now())
	}
	return s
}

func (p *previews) close(id string) {
	p.mu.Lock()
	s := p.open[id]
	delete(p.open, id)
	p.mu.Unlock()
	if s != nil {
		s.stop()
	}
}

// episodeFile says whether path is an episode of the library, a file.
func episodeFile(st *store, path string) bool {
	if path == "" || !filepath.IsAbs(path) || !st.Known(path) {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// hold starts the episode's decoder of the episode at path, with its
// cursors opened, as the episode opens in the video preview, and keeps it
// until release. The frame queue holds it for as long as it has the
// episode, see AppFrames in lib/frames/app.ts.
func (p *previews) hold(m *engine.Machine, path string) error {
	d, _, err := p.framesOf(m, path)
	if err != nil {
		return err
	}
	p.mu.Lock()
	v := p.video(path)
	v.held++
	held := v.held
	p.mu.Unlock()
	err = d.Ready()
	level := zerolog.DebugLevel
	if err != nil {
		level = zerolog.WarnLevel
	}
	theLog.line(level, "files").Str("video", filepath.Base(path)).Int("held", held).Err(err).Msg("the decoder is held")
	return err
}

// release lets go of a hold. The decoder is then closed once it has stood
// unused, see reap, or at once when more than decodersSpare stand unheld.
func (p *previews) release(path string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	v := p.videos[path]
	if v == nil {
		return
	}
	v.held = max(v.held-1, 0)
	if v.held == 0 {
		// Its workspace is asleep, so no play is coming: the decoder
		// keeps running for a while, the frames it kept need not.
		if v.decoder != nil {
			v.decoder.LetFramesGo()
			v.sched.LetFramesGo()
		} else {
			delete(p.videos, path)
		}
	}
	theLog.line(zerolog.DebugLevel, "files").Str("video", filepath.Base(path)).Int("held", v.held).Msg("the decoder is let go")
	p.spare()
}

// decodersSpare is how many decoders nobody holds are kept running for an
// episode that comes back. The app keeps ten workspaces and builds them as
// it starts, each holding its decoder until it is asleep, so without a
// bound ten programs stood running for a minute after the app started.
const decodersSpare = 2

// spare closes the decoders nobody holds beyond decodersSpare, the one
// unused longest first. Under the lock.
func (p *previews) spare() {
	for {
		oldest, longest, free := "", time.Duration(-1), 0
		for path, v := range p.videos {
			if v.held > 0 {
				continue
			}
			free++
			if idle := v.decoder.Idle(); idle > longest {
				oldest, longest = path, idle
			}
		}
		if free <= decodersSpare {
			return
		}
		v := p.videos[oldest]
		delete(p.videos, oldest)
		theLog.line(zerolog.DebugLevel, "files").Str("video", filepath.Base(oldest)).Int("unheld", free).Msg("the decoder is closed to make room")
		v.close()
	}
}

// framesOf is the decoder of the video at path and its schedule, see
// videoFrames, made by a hold or with the first frame asked for, and made
// again when the file is another than the one they read. The file is
// looked at with every ask, so the first frame after it was replaced is
// already the new file's, whether or not the watch on its folder said so.
// A file gone keeps what there is.
//
// The decoder ships beside the app, as ffmpeg does, and an app
// without it says so the way it says a missing ffmpeg: there is no second
// way to the frames. The finder of machine m finds it, and it decodes
// on m, see engine.Media.
func (p *previews) framesOf(m *engine.Machine, path string) (*engine.EpisodeFrames, *engine.Schedule, error) {
	program, err := m.Tools.Find("FRAMEFAIRY_FRAMES", "framefairy-frames")
	if err != nil {
		return nil, nil, err
	}
	// Before the lock, which every pull of every play takes: a drive
	// waking up answers late, and held up the videos on other drives.
	info, gone := m.Files.Stat(path)
	p.mu.Lock()
	defer p.mu.Unlock()
	v := p.video(path)
	var before *engine.Schedule
	if gone == nil {
		if file := fileio.Stamp(info); file != v.file {
			if v.decoder != nil {
				theLog.line(zerolog.DebugLevel, "files").Str("video", filepath.Base(path)).Msg("the decoder is closed, the file is another now")
				before = v.sched
				v.close()
			}
			v.file = file
		}
	}
	if v.decoder == nil {
		// On the store's machine, which appStore hands the system's media
		// engine, so the app's decoder decodes on the graphics chip and a
		// test's on the processor.
		v.decoder = m.EpisodeFrames(program, path)
		v.sched = engine.NewSchedule(v.decoder)
		if before != nil {
			v.sched.Follows(before)
		}
		if !p.reaping {
			p.reaping = true
			go p.reap()
		}
	}
	return v.decoder, v.sched, nil
}

// video is the one videoFrames of the video at path. Under the lock.
func (p *previews) video(path string) *videoFrames {
	if p.videos == nil {
		p.videos = map[string]*videoFrames{}
	}
	v := p.videos[path]
	if v == nil {
		v = &videoFrames{}
		p.videos[path] = v
	}
	return v
}

func (p *previews) reap() {
	for {
		time.Sleep(previewIdle / 4)
		if !p.reapOnce(previewIdle) {
			return
		}
	}
}

// reapOnce closes the streams nobody has pulled for idle, and the decoders
// nobody holds that have stood unused for three times that. It says
// whether any is left. Once none is, the reaping ends, and the next
// stream or decoder starts it again, so a set of streams the app or a
// test is done with leaves nothing running.
func (p *previews) reapOnce(idle time.Duration) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for path, v := range p.videos {
		if v.held == 0 && v.decoder.Idle() > 3*idle {
			delete(p.videos, path)
			theLog.line(zerolog.DebugLevel, "files").Str("video", filepath.Base(path)).Msgf("the decoder is closed, unused for %.0f s", v.decoder.Idle().Seconds())
			v.close()
		}
	}
	for id, s := range p.open {
		if time.Since(s.pulled.get()) > idle {
			theLog.line(zerolog.DebugLevel, "files").Str("stream", id[:6]).Msgf("the stream is closed, not pulled for %.0f s", time.Since(s.pulled.get()).Seconds())
			s.stop()
			delete(p.open, id)
		}
	}
	if len(p.videos) == 0 && len(p.open) == 0 {
		p.reaping = false
		return false
	}
	return true
}

// writeFrames answers a pull: the next frame once ffmpeg has it, and up to
// n in all, as many as are there by then without waiting for more. Each is
// where it goes, 8 bytes, a float64 in little endian, then its stamp, 8
// bytes for each number, then the frame in colours, RGBA with 8 bits each
// and an opaque alpha, or a chunk of sound, see servePlay, and a picture
// of a play then with its dress, see writeDress. A stream that
// has ended answers with no frame and X-Frames-End, and with the reason
// when it failed. So does a play standing at its end, which goes on once
// a change of the clip is taken in, see engine.PlayAsk.Waits.
func writeFrames(w http.ResponseWriter, r *http.Request, s *preview, n int) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	head := make([]byte, 8)
	// A frame is given back once it is written, or could not be: the
	// window's end of the answer copies what it is given before Write
	// returns, so nothing reads the frame after. Wails does so in Write of
	// internal/assetserver/webview/responsewriter_darwin_shared.go, with
	// NSData's dataWithBytes, and its Linux and Windows writers copy too.
	// No test can see it, so an update of Wails checks it, see Keeping up
	// in docs/BUILD.md.
	put := func(f previewFrame) bool {
		defer s.give(f.data)
		binary.LittleEndian.PutUint64(head, math.Float64bits(f.at))
		if _, err := w.Write(head); err != nil {
			return false
		}
		for _, v := range f.stamp {
			binary.LittleEndian.PutUint64(head, math.Float64bits(v))
			if _, err := w.Write(head); err != nil {
				return false
			}
		}
		if _, err := w.Write(f.data); err != nil {
			return false
		}
		return s.dresser == nil || writeDress(w, f.dressed) == nil
	}
	for waiting := true; waiting; {
		select {
		case f := <-s.frames:
			// HDR frames are 10 bits a colour in the file's own curve, and
			// the page draws them as such, see framewire.Picture.
			if s.light != nil {
				if light := s.light(); light != framewire.SDR {
					w.Header().Set("X-Frames-Light", string(light))
				}
			}
			if !put(f) {
				return
			}
			waiting = false
		case rests := <-s.rest:
			// The play stands at its end, and goes on with a change of
			// the clip, see servePlayTake: the page pulls again then. Told
			// after a change was taken in, it goes on already.
			if !rests() {
				continue
			}
			w.Header().Set("X-Frames-End", "1")
			w.WriteHeader(http.StatusOK)
			return
		case <-s.done:
			w.Header().Set("X-Frames-End", "1")
			if errors.Is(s.err, context.Canceled) {
				// Stopped here, to make room or after standing unused, not
				// at the end of the episode: the page asks another stream.
				w.Header().Set("X-Frames-Closed", "1")
			} else if s.err != nil {
				w.Header().Set("X-Frames-Error", runes.Scrub(s.err.Error(), 300))
			}
			w.WriteHeader(http.StatusOK)
			return
		case <-r.Context().Done():
			return
		}
	}
	// The rest of what was asked for, as long as ffmpeg keeps up: a frame
	// it is still decoding is waited for a moment, since the page asked
	// for it, and not longer.
	for i := 1; i < n; i++ {
		select {
		case f := <-s.frames:
			if !put(f) {
				return
			}
		case <-time.After(15 * time.Millisecond):
			return
		case <-s.done:
			return
		case <-r.Context().Done():
			return
		}
	}
}
