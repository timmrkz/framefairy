package main

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"framefairy/engine"
	"framefairy/engine/fileio"
)

// ---------------------------------------------------------------------------
// The days the shorts go online on, in the clip timeline
//
// The shorts of every video are on them, because they share the account,
// and those of the video on screen are told apart.
// ---------------------------------------------------------------------------

// daysShown is how many days the clip timeline shows, and daysOffered how
// many the list of days in the Upload panel offers.
const (
	daysShown   = 14
	daysOffered = 28
)

// UploadDays is the days from one on.
type UploadDays struct {
	Days []UploadDay `json:"days"`
	// At is the time a clip dropped on a day goes online at.
	At string `json:"at"`
	// Free is how many rendered shorts of the video have no day and are
	// not online, for One a day, and Spread that the last press of it can
	// be put back: there is none left to give a day, and each is still on
	// the day it was given.
	Free   int  `json:"free"`
	Spread bool `json:"spread"`
}

// UploadDay is one day.
type UploadDay struct {
	Date string `json:"date"`
	// Label is how it reads, and Short without the month, which only the
	// first day shown and the first of a month say.
	Label string `json:"label"`
	Short string `json:"short"`
	Today bool   `json:"today,omitempty"`
	// Past is a day over, which takes no short.
	Past  bool        `json:"past,omitempty"`
	Items []UploadDue `json:"items"`
}

// UploadDue is a short on a day.
type UploadDue struct {
	Video string `json:"video"`
	Plan  string `json:"plan"`
	Clip  string `json:"clip"`
	Key   string `json:"key"`
	Title string `json:"title"`
	// Name is what its video is called, and Mine that it is the one on
	// screen.
	Name  string `json:"name"`
	Mine  bool   `json:"mine,omitempty"`
	Time  string `json:"time"`
	Stand string `json:"stand"`
	// Picture is where its picture is, nothing before it is rendered.
	Picture string `json:"picture,omitempty"`

	at time.Time
}

// UploadChoice is a row of a list to pick from.
type UploadChoice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// UploadChoices are the lists of the Upload panel.
type UploadChoices struct {
	Days  []UploadChoice `json:"days"`
	Times []UploadChoice `json:"times"`
}

// UploadChoices gives the days and the times a short can be given.
func (s *FrameFairy) UploadChoices() UploadChoices {
	now := s.theClock().Now()
	c := UploadChoices{Days: []UploadChoice{{"", "Now"}}, Times: make([]UploadChoice, 24)}
	for i := range daysOffered {
		day := dayAfter(now, i)
		c.Days = append(c.Days, UploadChoice{day.Format(dayForm), dayWords(day, now)})
	}
	for i := range c.Times {
		at := time.Date(2000, 1, 1, i, 0, 0, 0, time.UTC).Format(hourForm)
		c.Times[i] = UploadChoice{at, at}
	}
	return c
}

// dayAfter is noon of the day n days after now's, so a night an hour
// shorter never skips one.
func dayAfter(now time.Time, n int) time.Time {
	return time.Date(now.Year(), now.Month(), now.Day()+n, 12, 0, 0, 0, now.Location())
}

// UploadDays is the days from days after today on, with the shorts of
// every video on them. path is the video on screen.
func (s *FrameFairy) UploadDays(path string, from int) (UploadDays, error) {
	if !s.store.Known(path) {
		return UploadDays{}, errNotInLibrary
	}
	now := s.theClock().Now()
	from = min(max(from, -365), 365)
	out := UploadDays{Days: make([]UploadDay, daysShown), At: s.store.Settings().UploadAt}
	on := map[string]*UploadDay{}
	for i := range out.Days {
		day := dayAfter(now, from+i)
		d := &out.Days[i]
		*d = UploadDay{Date: day.Format(dayForm), Label: dayWords(day, now), Short: day.Format("Mon 2"),
			Today: from+i == 0, Past: from+i < 0, Items: []UploadDue{}}
		if d.Today || i == 0 || day.Day() == 1 {
			d.Short = d.Label
		}
		on[d.Date] = d
	}
	for _, due := range s.uploadsOf(s.store.Episodes()) {
		if d := on[due.at.Format(dayForm)]; d != nil {
			due.Mine = due.Video == path
			d.Items = append(d.Items, due)
		}
	}
	for i := range out.Days {
		slices.SortStableFunc(out.Days[i].Items, func(a, b UploadDue) int { return a.at.Compare(b.at) })
	}
	out.Free = len(s.freeShorts(path))
	out.Spread = out.Free == 0 && s.spreadStands(path)
	return out, nil
}

// uploadsOf is every short of the videos that is on a day, asked for or
// online.
func (s *FrameFairy) uploadsOf(videos []string) []UploadDue {
	var out []UploadDue
	now := s.theClock().Now()
	for _, video := range videos {
		all := s.store.machine.Episode(video).Uploads()
		if len(all) == 0 {
			continue
		}
		jobs := s.jobs.list()
		for _, summary := range s.plansOf(video) {
			for _, c := range summary.NamedView(s.said(video)).Clips {
				key := engine.ClipRef{Plan: summary.Path, ID: c.ID}.Key()
				u, ok := all[key]
				if !ok || !u.Asked && len(u.Sent) == 0 {
					continue
				}
				v := s.uploadView(u, summary.Path, c, jobs)
				if v.Day == "" || c.Rejected && v.Stand != standOnline && !v.Asked {
					continue
				}
				at, err := time.ParseInLocation(dayForm+" "+hourForm, v.Day+" "+v.Time, now.Location())
				if err != nil {
					continue
				}
				out = append(out, UploadDue{Video: video, Plan: summary.Path, Clip: c.ID, Key: key,
					Title: cmp.Or(v.Title, c.Title), Name: videoName(video), Time: v.Time, Stand: v.Stand,
					Picture: s.pictureOf(video, summary.Path, c), at: at})
			}
		}
	}
	return out
}

// freeShorts is the clips of a video that are rendered and were never
// asked to be online, in the order they are spoken.
func (s *FrameFairy) freeShorts(path string) []engine.ClipRef {
	type at struct {
		ref   engine.ClipRef
		start float64
	}
	var free []at
	all := s.store.machine.Episode(path).Uploads()
	for _, summary := range s.plansOf(path) {
		for _, c := range summary.NamedView(nil).Clips {
			ref := engine.ClipRef{Plan: summary.Path, ID: c.ID}
			if u := all[ref.Key()]; !c.Rejected && c.Short != "" && !u.Asked && len(u.Sent) == 0 {
				free = append(free, at{ref, c.Start})
			}
		}
	}
	slices.SortStableFunc(free, func(a, b at) int { return cmp.Compare(a.start, b.start) })
	refs := make([]engine.ClipRef, len(free))
	for i, f := range free {
		refs[i] = f.ref
	}
	return refs
}

// spreadStands says whether every short the last One a day gave a day is
// still on it, and the day still to come.
func (s *FrameFairy) spreadStands(path string) bool {
	s.uploads.mu.Lock()
	spread := s.uploads.spread[path]
	s.uploads.mu.Unlock()
	now := s.theClock().Now()
	all := s.store.machine.Episode(path).Uploads()
	for key, at := range spread {
		if u := all[key]; !u.Asked || !u.At.Equal(at) || !at.After(now) {
			return false
		}
	}
	return len(spread) > 0
}

// SpreadUploads is One a day: every rendered short of the video that has
// no day gets one of its own, from tomorrow on, where no short of any
// video is.
func (s *FrameFairy) SpreadUploads(ctx context.Context, path string) error {
	if !s.store.Known(path) {
		return errNotInLibrary
	}
	taken := map[string]bool{}
	for _, due := range s.uploadsOf(s.store.Episodes()) {
		taken[due.at.Format(dayForm)] = true
	}
	now := s.theClock().Now()
	spread := map[string]time.Time{}
	defer func() {
		s.uploads.mu.Lock()
		if s.uploads.spread == nil {
			s.uploads.spread = map[string]map[string]time.Time{}
		}
		s.uploads.spread[path] = spread
		s.uploads.mu.Unlock()
		s.uploadsChanged(path)
	}()
	n := 1
	for _, ref := range s.freeShorts(path) {
		for taken[dayAfter(now, n).Format(dayForm)] {
			n++
		}
		if _, err := s.UploadOn(ctx, path, ref.Plan, ref.ID, dayAfter(now, n).Format(dayForm)); err != nil {
			return err
		}
		n++
		spread[ref.Key()] = engine.ReadUploads(s.store.files, path)[ref.Key()].At
	}
	return nil
}

// PutSpreadBack takes the days One a day gave last away again, those that
// have not come yet.
func (s *FrameFairy) PutSpreadBack(ctx context.Context, path string) error {
	if !s.store.Known(path) {
		return errNotInLibrary
	}
	s.uploads.mu.Lock()
	spread := s.uploads.spread[path]
	delete(s.uploads.spread, path)
	s.uploads.mu.Unlock()
	var failed error
	for _, summary := range s.plansOf(path) {
		for _, c := range summary.NamedView(nil).Clips {
			ref := engine.ClipRef{Plan: summary.Path, ID: c.ID}
			if _, given := spread[ref.Key()]; given {
				_, err := s.TakeUploadBack(ctx, path, ref.Plan, ref.ID)
				failed = cmp.Or(failed, err)
			}
		}
	}
	return failed
}

// SetUploadTime sets the time a clip dropped on a day goes online at.
func (s *FrameFairy) SetUploadTime(at string) error {
	if _, err := time.Parse(hourForm, at); err != nil {
		return errors.New("that is not a time")
	}
	return s.store.UpdateSettings(func(set *Settings) { set.UploadAt = at })
}

// ---------------------------------------------------------------------------
// The picture of a short on its day
// ---------------------------------------------------------------------------

const (
	picturePath = "/upload/picture"
	// pictureHeight is twice what a day shows, for a screen with two
	// pixels to a point.
	pictureHeight = 234
	// picturesKept is how many are kept, a month of them.
	picturesKept = 64
)

// pictures are the pictures of shorts read lately, one read at a time.
type pictures struct {
	mu   sync.Mutex
	kept map[string][]byte
	keys []string
}

// pictureOf is where the picture of a clip's short is. It names the file
// by its stamp, so a short rendered again has another.
func (s *FrameFairy) pictureOf(video, plan string, c engine.ClipView) string {
	if c.Short == "" {
		return ""
	}
	info, err := s.store.files.Stat(c.Short)
	if err != nil {
		return ""
	}
	return picturePath + "?" + url.Values{"video": {video}, "plan": {plan}, "clip": {c.ID}, "as": {fileio.Stamp(info)}}.Encode()
}

// servePicture answers with the picture of a short, only of a clip of a
// video in the library, found by its plan and never by a path.
func (s *FrameFairy) servePicture(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	video, plan := q.Get("video"), q.Get("plan")
	if !s.store.PlanOf(video, plan) {
		http.NotFound(w, r)
		return
	}
	summary, err := s.heldPlan(video, plan)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	clips := summary.NamedView(nil).Clips
	i := slices.IndexFunc(clips, func(c engine.ClipView) bool { return c.ID == q.Get("clip") })
	if i < 0 || clips[i].Short == "" {
		http.NotFound(w, r)
		return
	}
	body, err := s.pictures.get(strings.Join([]string{clips[i].Short, q.Get("as")}, "\n"), func() ([]byte, error) {
		e := engine.NewEngine(engineLog("uploads", video), s.store.machine)
		jobOptions(s.store, e)
		return e.ShortPicture(r.Context(), clips[i].Short, pictureHeight)
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "max-age=86400")
	_, _ = w.Write(body)
}

func (p *pictures) get(key string, read func() ([]byte, error)) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if body, ok := p.kept[key]; ok {
		return body, nil
	}
	body, err := read()
	if err != nil {
		return nil, err
	}
	if p.kept == nil {
		p.kept = map[string][]byte{}
	}
	if len(p.keys) >= picturesKept {
		delete(p.kept, p.keys[0])
		p.keys = p.keys[1:]
	}
	p.kept[key], p.keys = body, append(p.keys, key)
	return body, nil
}
