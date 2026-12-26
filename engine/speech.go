package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"framefairy/engine/runlog"
)

// The speech models somebody can install, and installing one.
//
// No model ships with the app. The speech model is 670 MB, which is not an
// installer, and the app fetches it from whoever published it on first run.
// See docs/PACKAGING.md.
//
// There is one model today and the list is written for more, because the
// moment there are two the question becomes a choice somebody has to make
// and the app has to ask it. One is not a choice, so the app says
// what it is about to do rather than asking.

// SpeechModel is one recogniser that can be installed.
type SpeechModel struct {
	// Name is its folder under the models folder, and the name the engine
	// knows it by.
	Name string `json:"name"`
	// Title is what it is called in the app.
	Title string `json:"title"`
	// About is one line saying what it is for.
	About string `json:"about"`
	// Maker is who made it, the way a list of models says it.
	Maker string `json:"maker"`
	// Languages it covers, in words.
	Languages string `json:"languages"`
	// Download is how much there is to fetch, in bytes, its Files together,
	// and what it takes on disk once it is there. It is said before anything
	// starts, because a download nobody agreed to is a download nobody
	// wanted.
	Download int64 `json:"download"`
	// From is the folder its files are fetched from, at whoever published
	// them rather than us. Nothing is redistributed, so its licence is
	// between the user and whoever published it. It names a revision and
	// never a branch or a release, for the reason LanguageModel.URL gives:
	// a file its maker can replace is one every new installation fails on.
	From string `json:"-"`
	// Files is what the model is made of. The smallest comes first, so a
	// download that stops has the least to check again when it carries on.
	Files []SpeechFile `json:"-"`
	// Recommended marks the one the app offers when nobody has chosen.
	Recommended bool `json:"recommended"`
}

// SpeechFile is one file of a speech model. What arrives over a network is
// untrusted, so a file that is not the one its checksum names is thrown
// away.
type SpeechFile struct {
	Name   string
	Size   int64
	SHA256 string
}

// SpeechModels is every model that can be installed, best first.
func SpeechModels() []SpeechModel {
	return []SpeechModel{{
		Name:      "sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8",
		Title:     "Parakeet TDT 0.6B v3",
		About:     "NVIDIA's recogniser, quantised. Fast on any machine and accurate on speech.",
		Maker:     "NVIDIA",
		Languages: "25 European languages, German and English among them",
		Download:  670_478_772,
		From:      "https://huggingface.co/csukuangfj/sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8/resolve/2bda32ec70b097a55adaa07d9a7173915b43cc78",
		Files: []SpeechFile{
			{"tokens.txt", 93_939, "d58544679ea4bc6ac563d1f545eb7d474bd6cfa467f0a6e2c1dc1c7d37e3c35d"},
			{"joiner.int8.onnx", 6_355_277, "3164c13fc2821009440d20fcb5fdc78bff28b4db2f8d0f0b329101719c0948b3"},
			{"decoder.int8.onnx", 11_845_275, "179e50c43d1a9de79c8a24149a2f9bac6eb5981823f2a2ed88d655b24248db4e"},
			{"encoder.int8.onnx", 652_184_281, "acfc2b4456377e15d04f0243af540b7fe7c992f8d898d751cf134c3a55fd2247"},
		},
		Recommended: true,
	}}
}

// SpeechModelByName finds one by its name.
func SpeechModelByName(name string) (SpeechModel, bool) {
	for _, m := range SpeechModels() {
		if m.Name == name {
			return m, true
		}
	}
	return SpeechModel{}, false
}

// ModelsDir is where models live, ~/.framefairy/models.
func ModelsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "models"
	}
	return filepath.Join(home, ".framefairy", "models")
}

// Installed says whether this model is there and usable. A folder alone is
// not enough: a download interrupted half way leaves one, and the app would
// then start a transcription that fails on the first second of audio.
// tokens.txt is the file the recogniser opens first.
func (m SpeechModel) Installed(dir string) bool {
	if dir == "" {
		dir = ModelsDir()
	}
	return SpeechModelReady(filepath.Join(dir, m.Name))
}

// SpeechModelReady says whether the speech model in dir is there and
// usable: its tokens.txt, the file the recogniser opens first, is there
// and not empty.
func SpeechModelReady(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "tokens.txt"))
	return err == nil && !info.IsDir() && info.Size() > 0
}

// InstallSpeechModel fetches a model through the machine's network,
// reporting as it goes.
//
// It is written to be interrupted. The files land in a folder of their own
// under a part name, and only a complete model is moved into place, so a
// machine that loses power or a person who presses cancel is left with no
// model rather than half of one. What came is kept, and a second try
// carries on from it.
func (mc *Machine) InstallSpeechModel(ctx context.Context, log *runlog.Log, m SpeechModel, dir string) error {
	if dir == "" {
		dir = ModelsDir()
	}
	if m.Installed(dir) {
		return nil
	}
	part := filepath.Join(dir, m.Name+".part")
	final := filepath.Join(dir, m.Name)
	// A file there is no download of this kind, and it would keep every
	// one from starting: the model once came as an archive of that name.
	if info, err := os.Lstat(part); err == nil && !info.IsDir() {
		os.Remove(part)
	}
	if err := os.MkdirAll(part, 0o755); err != nil { //nolint:forbidigo // the models folder
		return err
	}
	// It goes only when nothing came, a folder with files in it stays.
	defer os.Remove(part)

	return log.Step("speech model", func() error {
		before := int64(0)
		for _, f := range m.Files {
			if err := mc.download(ctx, log, wanted{
				url: m.From + "/" + f.Name, size: f.Size, sha256: f.SHA256,
				path: filepath.Join(part, f.Name), what: m.Title,
				before: before, whole: m.Download,
			}); err != nil {
				return err
			}
			before += f.Size
		}
		log.ClearProgress()
		if err := os.RemoveAll(final); err != nil {
			return err
		}
		return os.Rename(part, final)
	})
}

// wanted is one file to download.
type wanted struct {
	url string
	// size is how big it should be, used to report how far the download has
	// come when the server does not say, to know a download that stopped
	// early from one that finished, and to stop one that goes on past it,
	// see downloadRoom.
	size int64
	// sha256 is the checksum it has to have, or empty where none is pinned.
	sha256 string
	// path is where it lands, and what the name to say it by.
	path, what string
	// before is how much of a model of several files came before this one,
	// and whole what they come to together, so how far it has come is said
	// of the model. Both are zero where the file is all there is.
	before, whole int64
}

// download writes the file f names to its path and holds it to its
// checksum. The checksum is taken as the bytes go past rather than by
// reading the file again afterwards. Bytes that turned out to be the wrong
// ones go, so a second try does not carry on from them for ever.
//
// It carries on where a stopped download left off. A language model is up
// to fifteen gigabytes, and one that drops at nine tenths of that should
// not begin again at nothing. What is already in path is what was already
// fetched, so the rest is asked for with a range and the bytes on disk go
// through the checksum first, in order, which leaves the same sum at the
// end as fetching the whole thing in one go. A file that is whole and has
// its checksum is not asked for again.
//
// A server that will not do ranges answers with the whole file instead,
// and then the file is written again from the start. So resuming is an
// improvement where it works and never a way of going wrong.
func (mc *Machine) download(ctx context.Context, log *runlog.Log, f wanted) error {
	have := int64(0)
	if info, err := os.Stat(f.path); err == nil && info.Mode().IsRegular() {
		have = info.Size()
	}
	if f.size > 0 && have >= f.size {
		sum := sha256.New()
		if have == f.size && f.sha256 != "" && hashInto(sum, f.path, have) == nil && f.is(sum) {
			return nil
		}
		have = 0
	}

	// A connection can go quiet without closing, and a download on it
	// would wait for the next byte until Cancel. Every byte that arrives
	// puts the watch back, and one that stays quiet for downloadStall
	// ends the download, with what came kept to carry on from.
	outer := ctx
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var quiet atomic.Bool
	watch := time.AfterFunc(downloadStall, func() {
		quiet.Store(true)
		cancel()
	})
	defer watch.Stop()
	stalled := func(err error) error {
		if quiet.Load() && outer.Err() == nil {
			return renderErr("%s stopped arriving for %s. What came is kept, so trying again carries on from there.",
				f.what, downloadStall)
		}
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.url, nil)
	if err != nil {
		return err
	}
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	res, err := (&http.Client{Transport: mc.transport()}).Do(req)
	if err != nil {
		if e := stalled(nil); e != nil {
			return e
		}
		return renderErr("could not reach %s: %s", f.what, err)
	}
	defer res.Body.Close()
	body := watchedReader{res.Body, func() { watch.Reset(downloadStall) }}
	switch res.StatusCode {
	case http.StatusPartialContent:
		// Carrying on.
	case http.StatusOK:
		// The range was not honoured, so this is the whole file again.
		have = 0
	default:
		return renderErr("%s answered %s", f.url, res.Status)
	}
	// Never more than the model is known to weigh, and a little room. The
	// checksum would refuse anything else in the end, but only after all of
	// it had been written, and a server that never stops sending would have
	// filled the disk first.
	limit := int64(-1)
	if f.size > 0 {
		limit = f.size + downloadRoom(f.size)
		if res.ContentLength > 0 && have+res.ContentLength > limit {
			return renderErr("%s is %s, more than the %s it should be, so it was not fetched.",
				f.what, inMB(have+res.ContentLength), inMB(f.size))
		}
		body.Reader = io.LimitReader(body.Reader, limit-have+1)
	}

	sum := sha256.New()
	var file *os.File
	if have > 0 {
		if file, err = os.OpenFile(f.path, os.O_WRONLY|os.O_APPEND, 0o644); err != nil {
			return err
		}
		// The sum is of the whole file, so what is already on disk goes
		// through it before anything new does.
		if err := hashInto(sum, f.path, have); err != nil {
			file.Close()
			return err
		}
		log.Progress(fmt.Sprintf("carrying on with %s from %s", f.what, inMB(f.before+have)))
	} else if file, err = os.Create(f.path); err != nil {
		return err
	}
	defer file.Close()

	total := res.ContentLength + have
	if res.ContentLength <= 0 {
		total = f.size
	}
	whole := f.whole
	if whole <= 0 {
		whole = f.before + total
	}
	done, err := copyWithProgress(ctx, log, io.MultiWriter(file, sum), body, f.before+have, whole, "fetching")
	done -= f.before
	if err != nil {
		return stalled(err)
	}
	if limit >= 0 && done > limit {
		file.Close()
		os.Remove(f.path)
		return renderErr("%s went on past the %s it should be, so it was stopped and thrown away.",
			f.what, inMB(f.size))
	}
	if total > 0 && done < total {
		return renderErr("%s stopped after %s of %s.", f.what, inMB(done), inMB(total))
	}
	if err := file.Close(); err != nil {
		return err
	}
	if f.sha256 != "" && !f.is(sum) {
		os.Remove(f.path)
		return renderErr("%s did not arrive as expected. %s should be %s and came to %s.",
			f.what, f.url, f.sha256, hex.EncodeToString(sum.Sum(nil)))
	}
	return nil
}

// is says whether sum is the checksum f has to have.
func (f wanted) is(sum hash.Hash) bool {
	return strings.EqualFold(hex.EncodeToString(sum.Sum(nil)), f.sha256)
}

// downloadRoom is how far past its known size a download may go: a hundredth
// of it, and never less than a megabyte. The checksum decides whether it is
// the right file. This only stops one that is plainly not.
func downloadRoom(expect int64) int64 {
	return max(expect/100, 1<<20)
}

// downloadStall is how long a download may go without a byte before it is
// taken for dead. Long enough for a server that is slow to begin, short
// enough that nobody sits in front of a bar that no longer moves.
const downloadStall = time.Minute

// watchedReader calls arrived each time bytes come.
type watchedReader struct {
	io.Reader
	arrived func()
}

func (r watchedReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if n > 0 {
		r.arrived()
	}
	return n, err
}

// hashInto feeds the first n bytes of a file to a checksum.
func hashInto(sum io.Writer, path string, n int64) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = io.Copy(sum, io.LimitReader(file, n))
	return err
}

// copyWithProgress is io.Copy that says how far it has got, about once a
// second. More often than that is a job event a second for no reason, and
// the app redraws for every one of them.
//
// done starts at what was already there, so a download carrying on shows
// how far the file has come rather than how far this attempt has.
func copyWithProgress(ctx context.Context, log *runlog.Log, dst io.Writer, src io.Reader,
	already, total int64, what string) (int64, error) {
	buf := make([]byte, 256*1024)
	done := already
	began := time.Now()
	last := began
	for {
		if err := ctx.Err(); err != nil {
			return done, ErrCancelled
		}
		n, err := src.Read(buf)
		if n > 0 {
			written, werr := dst.Write(buf[:n])
			done += int64(written)
			if werr != nil {
				return done, werr
			}
		}
		if time.Since(last) > time.Second {
			last = time.Now()
			if total > 0 {
				share := float64(done) / float64(total)
				left := runlog.Unknown
				// How fast it arrives is said too: a download that has
				// slowed to a crawl is the one thing a person can do
				// something about, by moving closer to the router.
				speed := ""
				if rate := float64(done-already) / time.Since(began).Seconds(); rate > 0 {
					left = float64(total-done) / rate
					speed = fmt.Sprintf(" at %s a second", inMB(int64(rate)))
				}
				log.ProgressOf(fmt.Sprintf("%s %s of %s%s", what, inMB(done), inMB(total), speed),
					share, left)
			} else {
				log.Progress(fmt.Sprintf("%s, %s", what, inMB(done)))
			}
		}
		if err == io.EOF {
			return done, nil
		}
		if err != nil {
			if ctx.Err() != nil {
				return done, ErrCancelled
			}
			return done, err
		}
	}
}

// inMB says how much has been fetched the way the app says how big a
// download is, in thousands rather than in powers of two, so the numbers
// in one row agree: a model said to be 5.2 GB to fetch arrives as 5.2 GB
// of 5.2 GB, and not 4.8.
func inMB(n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%d MB", n/1e6)
	}
	return fmt.Sprintf("%d KB", n/1e3)
}
