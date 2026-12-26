package engine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/afero"

	"framefairy/engine/fileio"
	"framefairy/engine/upload"
)

// ---------------------------------------------------------------------------
// What a clip says online, when it goes there, and where it is
//
// uploads.json in the logs folder of a video holds it for each of its
// clips. It is beside the plans and not in them, because Undo puts a plan
// back as it was, and a link to a short that is online must not go with
// it. See docs/decisions/2026-12-26-a-short-goes-online-from-its-video.md.
//
// A press writes down what is wanted, Upload.Asked and Upload.At. Next
// says what is still missing for that at a service, and SyncUpload does
// it. So a sync that was cut off is carried on by the next one, and one
// with nothing to do does nothing.
// ---------------------------------------------------------------------------

// UploadsName is the file in the logs folder.
const UploadsName = "uploads.json"

// uploadsMost is the most of the file that is read, far over what
// thousands of clips take.
const uploadsMost = 16 << 20

// UploadWords are the title and the description of a clip online.
type UploadWords struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
}

// Upload is one clip's.
type Upload struct {
	UploadWords
	// Proposed is what the model wrote for it, and From what of the clip's
	// words it was written from, in short, see WriteUpload.
	Proposed *UploadWords `json:"proposed,omitempty"`
	From     string       `json:"from,omitempty"`
	// Unpolished is the description from before it was polished, which it
	// can go back to, see PolishUpload.
	Unpolished string `json:"unpolished,omitempty"`
	// Draft is the description as it is being typed and dictated, kept as
	// the words come and used for nothing until it is taken as the
	// description. One the app closed on is taken as the panel is opened
	// again, see TakeDraft.
	Draft string `json:"draft,omitempty"`
	// Off is the services it does not go to, by name.
	Off []string `json:"off,omitempty"`
	// Seen is who sees it on YouTube, see upload.Public. On a day it is
	// public, whatever this says.
	Seen string `json:"seen,omitempty"`
	// Asked says a person wants it online, and At from when, nothing for
	// at once.
	Asked bool      `json:"asked,omitempty"`
	At    time.Time `json:"at,omitzero"`
	// Away says the clip was removed while it was asked for, see Back.
	Away bool `json:"away,omitempty"`
	// Sent is how it stands at each service, by name.
	Sent map[string]UploadSent `json:"sent,omitempty"`
}

// UploadSent is how a clip stands at one service.
type UploadSent struct {
	// ID and Link are the short there, once it is, and At when it goes
	// public there, or was put there when that was at once.
	ID   string    `json:"id,omitempty"`
	Link string    `json:"link,omitempty"`
	At   time.Time `json:"at,omitzero"`
	// Words are the ones it has there, so words changed before its day
	// are changed there too.
	Words UploadWords `json:"words,omitzero"`
	// Again says a person wants a short that is online uploaded once more.
	// Until that is done, ID and Link are the one that is there.
	Again bool `json:"again,omitempty"`
	// Prepared is what an upload that never said how it ended is found by
	// there, see upload.Service.
	Prepared string `json:"prepared,omitempty"`
	// Error is why the last try failed. Nothing is tried again until it is
	// asked for again, unless Retry says from when it is tried again by
	// itself.
	Error string    `json:"error,omitempty"`
	Retry time.Time `json:"retry,omitzero"`
}

// tryAgainAfter is how long after a try that failed the next one comes by
// itself.
const tryAgainAfter = 10 * time.Minute

// Online says whether the short is there by now the way it was asked for,
// rather than kept for its day.
func (s UploadSent) Online(now time.Time) bool { return s.ID != "" && !s.At.After(now) }

// Edited says whether the words are a person's rather than the proposed
// ones.
func (u Upload) Edited() bool {
	if u.Proposed == nil {
		return u.UploadWords != UploadWords{}
	}
	return u.UploadWords != *u.Proposed
}

// PutWordsBack goes back a step: to the description from before it was
// polished, and else to the words proposed.
func (u *Upload) PutWordsBack() {
	switch {
	case u.Unpolished != "":
		u.Description, u.Unpolished = u.Unpolished, ""
	case u.Proposed != nil:
		u.UploadWords = *u.Proposed
	}
}

// TakeDraft makes the description the one that was being typed or dictated
// as the app closed. What is online stays as it went.
func (u *Upload) TakeDraft(now time.Time) {
	if u.Draft == "" {
		return
	}
	online := func(sent UploadSent) bool { return sent.Online(now) }
	if !slices.ContainsFunc(slices.Collect(maps.Values(u.Sent)), online) {
		u.Description = u.Draft
	}
	u.Draft = ""
}

// Goes is the words as they go online. A description too long for a
// service is cut there and not here.
func (u Upload) Goes() UploadWords {
	title, description := upload.Fit(u.Title, u.Description)
	return UploadWords{Title: title, Description: description}
}

// TooLong says whether the description would be cut.
func (u Upload) TooLong() bool { return u.Goes().Description != u.Description }

// To says whether the clip goes to a service.
func (u Upload) To(service string) bool { return !slices.Contains(u.Off, service) }

// UploadStep is what a service still needs for a clip to be there as it
// was asked for.
type UploadStep int

const (
	// UploadNothing is that it stands as asked, or that its last try
	// failed and nobody asked again.
	UploadNothing UploadStep = iota
	// UploadWaits is that it is given to the service on its day, or tried
	// again after a while, and not before.
	UploadWaits
	UploadPut
	UploadMove
	UploadRemove
)

// Next is what the service still needs at now. wanted is whether the clip
// is one a person has, and false for one that was removed.
func (u Upload) Next(service string, wanted bool, now time.Time) UploadStep {
	wanted = wanted && u.Asked && u.To(service)
	sent := u.Sent[service]
	online := sent.Online(now)
	left := sent.Prepared != "" && upload.Keeps(service)
	switch {
	case sent.Error != "" && sent.Retry.IsZero():
		return UploadNothing
	case sent.Retry.After(now):
		return UploadWaits
	case !wanted && (left || sent.ID != "" && !online):
		return UploadRemove
	case online && !sent.Again:
		return UploadNothing
	case sent.ID != "" && !online:
		if sent.At.Equal(u.At) && sent.Words == u.Goes() {
			return UploadNothing
		}
		return UploadMove
	case !wanted:
		return UploadNothing
	case u.At.After(now) && !upload.Keeps(service):
		return UploadWaits
	}
	return UploadPut
}

// Pending says whether Next has something to do now at any service.
func (u Upload) Pending(wanted bool, now time.Time) bool {
	return slices.ContainsFunc(services, func(s service) bool {
		return u.Next(s.name, wanted, now) > UploadWaits
	})
}

// Sends says whether the short itself is still to be sent to a service,
// and whether that is now.
func (u Upload) Sends(wanted bool, now time.Time) (sends, atOnce bool) {
	for _, s := range services {
		sent := u.Sent[s.name]
		step := u.Next(s.name, wanted, now)
		if sent.ID == "" || sent.Again {
			sends = sends || step == UploadPut || step == UploadWaits
			atOnce = atOnce || step == UploadPut
		}
	}
	return sends, atOnce
}

// Coming is when the clip is next given to a service or goes public at
// one, and false when nothing of it is still to come.
func (u Upload) Coming(wanted bool, now time.Time) (at time.Time, ok bool) {
	for _, s := range services {
		on := u.Sent[s.name].At
		if u.Next(s.name, wanted, now) == UploadWaits {
			on = u.At
			if again := u.Sent[s.name].Retry; again.After(now) {
				on = again
			}
		}
		if on.After(now) && (!ok || on.Before(at)) {
			at, ok = on, true
		}
	}
	return at, ok
}

// Ask says a person wants it online from at on, the zero time for now. A
// try that failed is tried again.
func (u *Upload) Ask(at time.Time) {
	u.Asked, u.At = true, at
	u.tryAgain()
}

// Unask takes that back: what is not public yet does not become so. A
// short that is public stays.
func (u *Upload) Unask() {
	u.Asked, u.At = false, time.Time{}
	u.tryAgain()
}

// NotNow takes back what was to go online at once and has not gone. A
// short with a day keeps it.
func (u *Upload) NotNow(now time.Time) {
	if _, atOnce := u.Sends(true, now); atOnce {
		u.Unask()
	}
}

// Kept says whether a service keeps the short for a day still to come.
func (u Upload) Kept(now time.Time) bool {
	for _, sent := range u.Sent {
		if sent.ID != "" && !sent.Online(now) {
			return true
		}
	}
	return false
}

// Scheduled says whether it goes online on a day still to come.
func (u Upload) Scheduled(now time.Time) bool {
	return u.Asked && !u.Away && u.At.After(now) || u.Kept(now)
}

// Back is a clip, or its video, that was away and is there again. A day
// that came meanwhile is no wish any more: a short nobody thinks of now
// would be public at once.
func (u *Upload) Back(now time.Time) {
	u.Away = false
	if u.Asked && !u.At.After(now) {
		u.Unask()
	}
}

// Copied is what a second copy of a video starts with, while the first is
// in the library: the words and the links, and nothing still to do, which
// the first one does.
func (u *Upload) Copied(now time.Time) {
	u.Asked, u.At, u.Away = false, time.Time{}, false
	for name, sent := range u.Sent {
		sent.Prepared, sent.Error, sent.Again, sent.Retry = "", "", false, time.Time{}
		if !sent.Online(now) {
			sent = UploadSent{}
		}
		u.send(name, sent)
	}
}

// Reconnected has what failed for want of an account tried again now.
func (u *Upload) Reconnected() {
	for name, sent := range u.Sent {
		if !sent.Retry.IsZero() {
			sent.Error, sent.Retry = "", time.Time{}
			u.send(name, sent)
		}
	}
}

// Switch is the switch of a service: the clip goes there or not. A short
// that is online there already goes there once more. What was to be online
// at once and is waits for the next press, so a switch uploads nothing.
func (u *Upload) Switch(service string, on bool, now time.Time) {
	if u.Asked && !u.At.After(now) {
		u.Asked, u.At = false, time.Time{}
	}
	if sent := u.Sent[service]; sent.Online(now) {
		sent.Again = on
		u.send(service, sent)
		if on {
			u.Off = slices.DeleteFunc(slices.Clone(u.Off), func(name string) bool { return name == service })
		}
		return
	}
	u.Off = slices.DeleteFunc(slices.Clone(u.Off), func(name string) bool { return name == service })
	if !on {
		u.Off = append(u.Off, service)
	}
}

func (u *Upload) tryAgain() {
	for name, s := range u.Sent {
		s.Error, s.Retry = "", time.Time{}
		u.send(name, s)
	}
}

// send keeps how it stands at a service, and nothing of one it never was
// at.
func (u *Upload) send(service string, s UploadSent) {
	if s == (UploadSent{}) {
		delete(u.Sent, service)
		return
	}
	if u.Sent == nil {
		u.Sent = map[string]UploadSent{}
	}
	u.Sent[service] = s
}

// tidied is an upload as the app can use it. The file is untrusted, like
// a plan: a synced folder, a copy from another machine.
func (u Upload) tidied() Upload {
	u.Title, u.Description = upload.Kept(u.Title, u.Description)
	_, u.Draft = upload.Kept("", u.Draft)
	if u.Proposed != nil {
		p := *u.Proposed
		p.Title, p.Description = upload.Fit(p.Title, p.Description)
		u.Proposed = &p
	}
	if _, u.Unpolished = upload.Kept("", u.Unpolished); u.Unpolished == u.Description {
		u.Unpolished = ""
	}
	u.Off = slices.DeleteFunc(slices.Clone(u.Off), func(name string) bool {
		_, ok := serviceNamed(name)
		return !ok
	})
	if !slices.Contains([]string{upload.Public, upload.Unlisted, upload.Private}, u.Seen) {
		u.Seen = upload.Public
	}
	sent := map[string]UploadSent{}
	for _, s := range services {
		at, ok := u.Sent[s.name]
		if !ok || (at.ID == "" && at.Prepared == "" && at.Error == "") {
			continue
		}
		if at.ID == "" || !upload.OwnLink(s.name, at.Link) {
			at.Link = ""
		}
		at.Error = scrubbed(at.Error)
		if at.Error == "" {
			at.Retry = time.Time{}
		}
		at.Words.Title, at.Words.Description = upload.Fit(at.Words.Title, at.Words.Description)
		sent[s.name] = at
	}
	u.Sent = sent
	return u
}

func scrubbed(text string) string {
	if len(text) > 500 {
		text = strings.ToValidUTF8(text[:500], "")
	}
	return strings.Join(strings.Fields(text), " ")
}

// ReadUploads is what the file of a video says of its clips, by
// ClipRef.Key, and nothing when there is none that can be read.
func ReadUploads(fsys afero.Fs, source string) map[string]Upload {
	out, _ := readUploads(fsys, source)
	return out
}

func readUploads(fsys afero.Fs, source string) (map[string]Upload, error) {
	path, err := fileio.SafeChildIn(fsys, LogsDir(source), UploadsName)
	if err != nil {
		return nil, err
	}
	info, err := fsys.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]Upload{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > uploadsMost {
		return nil, renderErr("%s cannot be read", UploadsName)
	}
	body, err := afero.ReadFile(fsys, path)
	if err != nil {
		return nil, err
	}
	return parseUploads(body)
}

func parseUploads(body []byte) (map[string]Upload, error) {
	var file struct {
		Clips map[string]Upload `json:"clips"`
	}
	if err := json.Unmarshal(body, &file); err != nil {
		return nil, renderErr("%s cannot be read: %s", UploadsName, err)
	}
	out := make(map[string]Upload, len(file.Clips))
	for key, u := range file.Clips {
		out[key] = u.tidied()
	}
	return out, nil
}

// Uploads is what is said online of the video's clips, by ClipRef.Key,
// read again only when the file changed. Shared and only read.
func (ep *Episode) Uploads() map[string]Upload {
	info, err := ep.m.Files.Stat(filepath.Join(LogsDir(ep.source), UploadsName))
	if err != nil {
		return nil
	}
	got, err := held(ep, &ep.uploads, fileio.Stamp(info), nil, func() (map[string]Upload, error) {
		return readUploads(ep.m.Files, ep.source)
	})
	if err != nil {
		return nil
	}
	return got
}

// EditUpload changes what is said online of one clip, and gives it as it
// is then. A file that is there and cannot be read is left as it is,
// because it may hold the only links there are.
func EditUpload(fsys afero.Fs, source, key string, change func(u *Upload) error) (Upload, error) {
	logs := LogsDir(source)
	path, err := fileio.SafeChildIn(fsys, logs, UploadsName)
	if err != nil {
		return Upload{}, err
	}
	if err := MakeDir(fsys, logs); err != nil {
		return Upload{}, err
	}
	defer fileio.Lock(fsys, path)()
	all, err := readUploads(fsys, source)
	if err != nil {
		return Upload{}, err
	}
	u, ok := all[key]
	if !ok {
		u.Seen = upload.Public
	}
	if err := change(&u); err != nil {
		return Upload{}, err
	}
	u = u.tidied()
	all[key] = u
	body, err := json.MarshalIndent(map[string]any{"clips": all}, "", "  ")
	if err != nil {
		return Upload{}, err
	}
	return u, fileio.WriteAtomic(fsys, path, body)
}

// UploadsBack is told of a video that is added, with what its clips say
// online there already: from its folder, or put back by PutBack. others
// are the videos in the library. See Upload.Back and Upload.Copied.
func (m *Machine) UploadsBack(source string, others []string) error {
	now := m.Clock.Now()
	var change func(u *Upload)
	for key := range m.Episode(source).Uploads() {
		if change == nil {
			change = func(u *Upload) { u.Back(now) }
			if slices.ContainsFunc(others, func(other string) bool { return other != source && m.SameVideo(source, other) }) {
				change = func(u *Upload) { u.Copied(now) }
			}
		}
		if _, err := EditUpload(m.Files, source, key, func(u *Upload) error { change(u); return nil }); err != nil {
			return err
		}
	}
	return nil
}

// clipOf is a clip of one of the project's plans.
func (p *Project) clipOf(ref ClipRef) (Clip, error) {
	read, err := p.engine.Episode(p.Source).Plan(ref.Plan)
	if err != nil {
		return Clip{}, err
	}
	for _, c := range read.clips {
		if c.ID == ref.ID {
			return c, nil
		}
	}
	return Clip{}, renderErr("no clip %s in the plan", ref.ID)
}

// SyncUpload has a clip online as it was asked for, one service after the
// other, and says how far each upload is in the log's progress. What a
// service refuses is kept at that service, UploadSent.Error, and the others go
// on. The first of those is the error it returns.
func (p *Project) SyncUpload(ctx context.Context, ref ClipRef) error {
	return p.step(ctx, func() error {
		var refused error
		for _, s := range services {
			// What is asked for can change while a short is on its way, so
			// it is looked at again after each step, until nothing is left.
			for {
				did, err := p.syncAt(ctx, ref, s)
				if ctx.Err() != nil {
					return ErrCancelled
				}
				if err != nil && refused == nil {
					refused = err
				}
				if !did || err != nil {
					break
				}
			}
		}
		return refused
	})
}

// syncAt takes the next step at one service, and says whether there was
// one.
func (p *Project) syncAt(ctx context.Context, ref ClipRef, s service) (bool, error) {
	key := ref.Key()
	read, err := p.engine.Episode(p.Source).ReadPlan(ref.Plan)
	if err != nil {
		return false, err
	}
	i := slices.IndexFunc(read.Clips, func(c ClipView) bool { return c.ID == ref.ID })
	wanted := i >= 0 && !read.Clips[i].Rejected
	all, err := readUploads(p.Files, p.Source)
	if err != nil {
		return false, err
	}
	u, now := all[key], p.engine.Clock.Now()
	step := u.Next(s.name, wanted, now)
	if step <= UploadWaits {
		return false, nil
	}
	sent := u.Sent[s.name]
	keep := func(change func(at *UploadSent)) error {
		change(&sent)
		_, err := EditUpload(p.Files, p.Source, key, func(u *Upload) error {
			u.send(s.name, sent)
			return nil
		})
		return err
	}
	goes := u.Goes()
	post := upload.Post{Title: goes.Title, Description: goes.Description, Seen: u.Seen}
	if u.At.After(now) {
		post.At, post.Seen = u.At, upload.Public
	}
	later := false
	do := func() error {
		to, err := p.engine.Accounts().Open(ctx, s.name)
		if err != nil {
			later = true
			return err
		}
		switch step {
		case UploadMove:
			if err := to.Move(ctx, sent.ID, post); err != nil {
				return err
			}
			if post.At.IsZero() {
				post.At = now
			}
			return keep(func(at *UploadSent) { at.At, at.Words = post.At, goes })
		case UploadRemove:
			if sent.Prepared != "" {
				// What an upload cut off left there, beside a short that
				// is there already when it went once more.
				if err := to.Remove(ctx, "", sent.Prepared); err != nil {
					return err
				}
				return keep(func(at *UploadSent) { at.Prepared = "" })
			}
			if err := to.Remove(ctx, sent.ID, ""); err != nil {
				return err
			}
			recordEdit(p.Files, p.engine.Records, ref.Plan, ref.ID, DecisionUnpublished, nil)
			return keep(func(at *UploadSent) { *at = UploadSent{} })
		}
		if post.Title == "" {
			return saidErr("The short has no title yet. Write one, then upload it again.")
		}
		short := read.Clips[i].Short
		if short == "" {
			return saidErr("The short is no longer in its folder. Render it again, then upload it.")
		}
		// The short is what ffmpeg wrote, so it is on the disk, see files.go.
		file, err := os.Open(short)
		if err != nil {
			return err
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			return err
		}
		size := max(info.Size(), 1)
		online, err := to.Upload(ctx, post, upload.File{ReaderAt: file, Size: info.Size(), Sent: func(n int64) {
			p.engine.Log.ProgressOf(s.title, float64(n)/float64(size), 0)
		}}, sent.Prepared, func(prepared string) error {
			return keep(func(at *UploadSent) { at.Prepared = prepared })
		})
		private := errors.Is(err, upload.ErrKeptPrivate)
		if err != nil && !private {
			return err
		}
		p.engine.Log.OK("the short is on %s", s.title)
		if post.Seen == upload.Public && !private {
			// Everybody sees it, or will on its day.
			recordEdit(p.Files, p.engine.Records, ref.Plan, ref.ID, DecisionPublished, nil)
		}
		since := post.At
		if since.IsZero() {
			since = p.engine.Clock.Now()
		}
		return cmp.Or(keep(func(at *UploadSent) {
			*at = UploadSent{ID: online.ID, Link: online.Link, At: since, Words: goes}
		}), err)
	}
	verb := map[UploadStep]string{UploadPut: "uploading to ", UploadMove: "changing the short on ", UploadRemove: "taking the short off "}[step]
	err = p.engine.Log.Step(verb+s.title, do)
	if err == nil || ctx.Err() != nil {
		return true, err
	}
	// A short that has a day is not given up on for want of a line, and
	// one that has to come off a service never is. One a person waits for
	// is, because it would go online when they no longer do.
	var retry time.Time
	if step == UploadRemove || (later || upload.Later(err)) && !u.At.IsZero() {
		retry = p.engine.Clock.Now().Add(tryAgainAfter)
	}
	err = accountErr(err)
	again := !sent.Retry.IsZero() && sent.Error == err.Error()
	if kept := keep(func(at *UploadSent) { at.Error, at.Retry = err.Error(), retry }); kept != nil {
		return true, kept
	}
	if again {
		// Said the first time.
		return false, nil
	}
	return true, err
}

// ShortPicture is a picture of the short at that path, height pixels high,
// as a JPEG: the frame half a second in, once it is under way.
func (e *Engine) ShortPicture(ctx context.Context, short string, height int) ([]byte, error) {
	body, _ := e.Runner.Bytes(ctx, "", e.FFmpeg, "-hide_banner", "-loglevel", "error", "-ss", "0.5", "-i", short,
		"-frames:v", "1", "-an", "-vf", fmt.Sprintf("scale=-2:%d,%s", height, thumbnailColours), "-q:v", "4",
		"-c:v", "mjpeg", "-f", "image2pipe", "-")
	if len(body) == 0 {
		return nil, renderErr("no picture could be read from %s", filepath.Base(short))
	}
	return body, nil
}
