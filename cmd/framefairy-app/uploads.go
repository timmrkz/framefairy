package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rs/zerolog"

	"framefairy/engine"
	"framefairy/engine/upload"
)

// ---------------------------------------------------------------------------
// A clip's short going online
//
// What a person wants is written into the uploads of the video,
// engine/uploads.go: the words, the services, the day, and that it is to
// go. followUploads then starts what is next for it, and is called
// whenever that may have changed: a press, a job that ended, a file
// written from outside, the app opened, and the clock for a day that
// comes. It keeps nothing of its own but the time it looks again.
// ---------------------------------------------------------------------------

// The jobs of an upload. They keep no record, because uploads.json says
// what is still to do.
const (
	jobWords  = "words"
	jobPolish = "polish"
	jobUpload = "upload"
)

const (
	dayForm  = "2006-01-02"
	hourForm = "15:04"
	// lookAgain is the longest the app waits before it looks for a day
	// that came. A clock that slept with the Mac is that late at most.
	lookAgain = time.Minute
)

// uploading is what the app keeps of the uploads between two looks.
type uploading struct {
	mu sync.Mutex
	// next is, for each video, when a short of it is due or goes public.
	next map[string]time.Time
	stop func() bool
	// spread is the day each clip was given by the last One a day, by
	// video, see SpreadUploads.
	spread map[string]map[string]time.Time
}

// UploadView is what a clip says online and how it stands there.
type UploadView struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	// Edited says the words are not the ones proposed any more, so there
	// is something to put back, and Writing that they are being written.
	Edited  bool `json:"edited,omitempty"`
	Writing bool `json:"writing,omitempty"`
	// Polishing says the description is being rewritten, and Polished that
	// it was, so what goes back first is the one from before.
	Polishing bool `json:"polishing,omitempty"`
	Polished  bool `json:"polished,omitempty"`
	// Day and Time are when it goes online, nothing for at once, and When
	// is that in words. Once it is online it is when that was.
	Day  string `json:"day,omitempty"`
	Time string `json:"time,omitempty"`
	When string `json:"when,omitempty"`
	Seen string `json:"seen"`
	// Stand is how it stands in all, one of the stands below, and Places
	// at each service.
	Stand  string        `json:"stand"`
	Places []UploadPlace `json:"places"`
	// Asked says there is something to take back: it has a day, or is
	// still at a service that shows it on one.
	Asked bool `json:"asked,omitempty"`
}

// UploadPlace is a clip at one service.
type UploadPlace struct {
	Service string `json:"service"`
	Title   string `json:"title"`
	// Account is the name of the account it goes to.
	Account string `json:"account,omitempty"`
	// On is the switch: it goes there. Of a short that is online, that it
	// goes there once more.
	On    bool   `json:"on"`
	Stand string `json:"stand"`
	// Link is where it is, which OpenLink opens.
	Link  string `json:"link,omitempty"`
	Error string `json:"error,omitempty"`
}

// How an upload stands, of one service and in all.
const (
	// standUnconnected is no account to upload to.
	standUnconnected = "unconnected"
	// standReady is that nothing was asked for yet.
	standReady = "ready"
	// standWaiting is asked for, and something else is done first.
	standWaiting   = "waiting"
	standUploading = "uploading"
	// standScheduled is that all is done and its day is still to come.
	standScheduled = "scheduled"
	standOnline    = "online"
	standFailed    = "failed"
)

// theClock is the machine's clock.
func (s *FrameFairy) theClock() engine.Clock { return s.machine().Clock }

// ofClip says whether a job is about that clip of a plan. A render of no
// clip by name is of all of them.
func (j *Job) ofClip(plan, id string) bool {
	return j.Plan == plan && (slices.Contains(j.Clips, id) || j.Kind == engine.JobRender && len(j.Clips) == 0)
}

// clipJob is the newest job of the kind that is about the clip and has
// not ended.
func clipJob(jobs []Job, kind, plan, id string) *Job {
	for i := range slices.Backward(jobs) {
		j := &jobs[i]
		if j.Kind == kind && j.ofClip(plan, id) && j.going() {
			return j
		}
	}
	return nil
}

// uploadViews gives the view of each clip of a video, read once for all
// of them.
func (s *FrameFairy) uploadViews(path string) func(plan string, c engine.ClipView) *UploadView {
	all := s.store.machine.Episode(path).Uploads()
	if len(all) == 0 {
		return func(string, engine.ClipView) *UploadView { return nil }
	}
	jobs := s.videoJobs(path)
	return func(plan string, c engine.ClipView) *UploadView {
		u, ok := all[engine.ClipRef{Plan: plan, ID: c.ID}.Key()]
		if !ok {
			return nil
		}
		return s.uploadView(u, plan, c, jobs)
	}
}

// uploadView is how a clip stands online.
func (s *FrameFairy) uploadView(u engine.Upload, plan string, c engine.ClipView, jobs []Job) *UploadView {
	now := s.theClock().Now()
	v := &UploadView{Title: u.Title, Description: u.Description, Seen: u.Seen,
		Edited: u.Proposed != nil && u.Edited(), Asked: u.Asked || u.Kept(now), Writing: clipJob(jobs, jobWords, plan, c.ID) != nil,
		Polishing: polishing(jobs, plan, c.ID) != nil, Polished: u.Unpolished != ""}
	at, since := u.At, time.Time{}
	job := clipJob(jobs, jobUpload, plan, c.ID)
	stands := map[string]int{}
	for _, a := range s.machine().Accounts().List() {
		sent := u.Sent[a.Service]
		p := UploadPlace{Service: a.Service, Title: a.Title, Account: a.Name, On: u.To(a.Service), Link: sent.Link, Error: sent.Error}
		next := u.Next(a.Service, !c.Rejected, now)
		online := sent.Online(now)
		if sent.At.After(now) && at.IsZero() {
			// Taken off its day, and the service does not know yet.
			at = sent.At
		}
		switch {
		case sent.Error != "":
			p.Stand = standFailed
		case next > engine.UploadWaits && job != nil && job.State == JobRunning:
			p.Stand = standUploading
		case next > engine.UploadWaits:
			p.Stand = standWaiting
		case online:
			p.Stand, p.On = standOnline, sent.Again
			if since.IsZero() || sent.At.Before(since) {
				since = sent.At
			}
		case sent.ID != "" || next == engine.UploadWaits:
			p.Stand = standScheduled
		case !a.Connected:
			p.Stand, p.On = standUnconnected, false
		default:
			p.Stand = standReady
		}
		if p.On || p.Stand != standReady {
			stands[p.Stand]++
		}
		if online && p.On {
			stands[standReady]++
		}
		v.Places = append(v.Places, p)
	}
	v.Stand = standReady
	for _, stand := range []string{standUploading, standWaiting, standFailed, standReady, standScheduled, standOnline, standUnconnected} {
		if stands[stand] > 0 {
			v.Stand = stand
			break
		}
	}
	if !at.After(now) {
		at = since
	}
	if !at.IsZero() {
		at = at.In(now.Location())
		v.Day, v.Time = at.Format(dayForm), at.Format(hourForm)
		v.When = dayWords(at, now) + ", " + v.Time
	}
	return v
}

// dayWords is a day the way the app writes one, Today for today.
func dayWords(at, now time.Time) string {
	if at.Format(dayForm) == now.Format(dayForm) {
		return "Today"
	}
	return at.Format("Mon 2 Jan")
}

// writeWords has the title and the description of a clip written, unless
// they were written from what it says now or are being written.
func (s *FrameFairy) writeWords(path string, ref engine.ClipRef) {
	if s.store.machine.Episode(path).UploadWritten(ref, s.said(path)) {
		return
	}
	s.uploads.mu.Lock()
	defer s.uploads.mu.Unlock()
	if clipJob(s.jobs.list(), jobWords, ref.Plan, ref.ID) != nil {
		return
	}
	s.queueWords(path, ref)
}

func (s *FrameFairy) queueWords(path string, ref engine.ClipRef) {
	s.jobs.queueFor(path, jobWords, "Writing the title", ref.Plan, []string{ref.ID}, false,
		func(ctx context.Context, p *engine.Project) (string, error) { return "", p.WriteUpload(ctx, ref) })
}

// followUploads starts what is next for every short of a video that is
// asked to be online, and has the clock wake it for the next day that
// comes, or the next try.
func (s *FrameFairy) followUploads(path string) {
	if s.jobs == nil || !s.store.Known(path) {
		return
	}
	var render []engine.ClipRef
	defer func() {
		for _, ref := range render {
			s.renderFor(path, ref)
		}
	}()
	s.uploads.mu.Lock()
	defer s.uploads.mu.Unlock()
	defer s.wakeForUploadsLocked()
	if s.uploads.next == nil {
		s.uploads.next = map[string]time.Time{}
	}
	delete(s.uploads.next, path)
	all := s.store.machine.Episode(path).Uploads()
	if len(all) == 0 {
		return
	}
	now := s.theClock().Now()
	jobs := s.jobs.list()
	for _, summary := range s.plansOf(path) {
		for _, c := range summary.NamedView(nil).Clips {
			ref := engine.ClipRef{Plan: summary.Path, ID: c.ID}
			u, ok := all[ref.Key()]
			if !ok {
				continue
			}
			if away := c.Rejected && u.Asked; away != u.Away {
				// A clip removed keeps its day until that comes, so one put
				// back in time has it again.
				var err error
				if u, err = s.changeUpload(path, ref, func(u *engine.Upload) error {
					if u.Away = away; !away {
						u.Back(now)
					}
					return nil
				}); err != nil {
					continue
				}
			}
			if at, ok := u.Coming(!c.Rejected, now); ok {
				if next, set := s.uploads.next[path]; !set || at.Before(next) {
					s.uploads.next[path] = at
				}
			}
			// A clip with no short is rendered at once, one changed since on
			// its day.
			sends, atOnce := u.Sends(!c.Rejected, now)
			unmade := sends && c.Short == "" || atOnce && c.Changed
			if !unmade && !u.Pending(!c.Rejected, now) || clipJob(jobs, jobUpload, ref.Plan, ref.ID) != nil {
				continue
			}
			if !c.Rejected && u.Asked {
				switch {
				case clipJob(jobs, engine.JobRender, ref.Plan, ref.ID) != nil, clipJob(jobs, jobWords, ref.Plan, ref.ID) != nil,
					polishing(jobs, ref.Plan, ref.ID) != nil:
					// Its end is followed too.
					continue
				case unmade:
					render = append(render, ref)
					continue
				case u.Title == "":
					s.queueWords(path, ref)
					continue
				}
			}
			s.jobs.queueFor(path, jobUpload, "Uploading", ref.Plan, []string{ref.ID}, false,
				func(ctx context.Context, p *engine.Project) (string, error) { return "", p.SyncUpload(ctx, ref) })
		}
	}
}

// renderFor renders a clip for its upload, or carries on the render of it
// that was cut off. One that cannot start ends the upload with it.
func (s *FrameFairy) renderFor(path string, ref engine.ClipRef) {
	var j Job
	jobs := s.jobs.list()
	i := slices.IndexFunc(jobs, func(j Job) bool {
		return j.Kind == engine.JobRender && !j.Preview && j.State == JobInterrupted && j.ofClip(ref.Plan, ref.ID)
	})
	if i >= 0 {
		j = s.Continue(jobs[i].ID, "")
	} else {
		j = s.Render(path, engine.RenderRequest{Plan: ref.Plan, Clips: []string{ref.ID}})
	}
	if j.State == JobFailed {
		_, _ = s.changeUpload(path, ref, func(u *engine.Upload) error { u.Unask(); return nil })
		s.uploadsChanged(path)
	}
}

// wakeForUploadsLocked has the clock look again when the next day comes.
// uploads.mu is held.
func (s *FrameFairy) wakeForUploadsLocked() {
	if s.uploads.stop != nil {
		s.uploads.stop()
		s.uploads.stop = nil
	}
	wait := lookAgain
	now := s.theClock().Now()
	for _, at := range s.uploads.next {
		wait = min(wait, max(0, at.Sub(now)))
	}
	if len(s.uploads.next) > 0 {
		s.uploads.stop = s.theClock().AfterFunc(wait, s.uploadsDue)
	}
}

// uploadsDue looks at the videos a day has come for.
func (s *FrameFairy) uploadsDue() {
	s.uploads.mu.Lock()
	now := s.theClock().Now()
	var due []string
	for path, at := range s.uploads.next {
		if !at.After(now) {
			due = append(due, path)
			delete(s.uploads.next, path)
		}
	}
	s.wakeForUploadsLocked()
	s.uploads.mu.Unlock()
	for _, path := range due {
		s.followUploads(path)
		s.uploadsChanged(path)
	}
}

// uploadsChanged tells the window that a short of the video has another
// day or place, in its state and in the days of every video.
func (s *FrameFairy) uploadsChanged(path string) {
	s.told(path)
	uploadsEvent.to(s.tell)
}

// followAllUploads takes up what was still to do as the app closed, and
// what became due since.
func (s *FrameFairy) followAllUploads() {
	for _, path := range s.store.Episodes() {
		s.followUploads(path)
	}
}

// uploadJobEnded is told when a render or a job of an upload has ended. A
// short just rendered goes online when that was asked for. One that could
// not be rendered has nothing to go online, so it is not asked for any
// more.
func (s *FrameFairy) uploadJobEnded(j Job) {
	path := j.Episode
	failed := j.State == JobFailed && j.Kind == jobUpload
	if j.Kind == jobWords {
		// Without words of the model it goes with the title it has in the
		// clip list. With none at all, nothing more can be done for it.
		failed = s.store.machine.Episode(path).Uploads()[engine.ClipRef{Plan: j.Plan, ID: j.Clips[0]}.Key()].Title == ""
	}
	if failed {
		// Said where it failed. What is tried again by itself is, on the
		// clock.
		s.uploads.mu.Lock()
		if s.uploads.next == nil {
			s.uploads.next = map[string]time.Time{}
		}
		s.uploads.next[path] = s.theClock().Now().Add(lookAgain)
		s.wakeForUploadsLocked()
		s.uploads.mu.Unlock()
		s.uploadsChanged(path)
		return
	}
	if j.Kind == engine.JobRender && !j.Preview && j.State != JobDone && !s.leaving() {
		s.renderGivenUp(j)
	}
	s.followUploads(path)
	s.uploadsChanged(path)
}

// renderGivenUp takes back what was to go online as soon as a render
// ended that did not end well. The short from before the clip was changed
// is not what was asked for.
func (s *FrameFairy) renderGivenUp(j Job) {
	summary, err := s.heldPlan(j.Episode, j.Plan)
	if err != nil {
		return
	}
	now := s.theClock().Now()
	all := s.store.machine.Episode(j.Episode).Uploads()
	for _, c := range summary.NamedView(nil).Clips {
		ref := engine.ClipRef{Plan: j.Plan, ID: c.ID}
		u := all[ref.Key()]
		sends, atOnce := u.Sends(!c.Rejected, now)
		if !j.ofClip(j.Plan, c.ID) || !(sends && c.Short == "" || atOnce && c.Changed) {
			continue
		}
		_, _ = s.changeUpload(j.Episode, ref, func(u *engine.Upload) error { u.Unask(); return nil })
	}
}

// leaving says whether the app is on its way out.
func (s *FrameFairy) leaving() bool {
	s.clearMu.Lock()
	defer s.clearMu.Unlock()
	return s.quitting
}

// changeUpload changes what a clip says online and says so in the log.
func (s *FrameFairy) changeUpload(path string, ref engine.ClipRef, change func(u *engine.Upload) error) (engine.Upload, error) {
	u, err := engine.EditUpload(s.store.files, path, ref.Key(), change)
	if err != nil {
		theLog.line(zerolog.WarnLevel, "uploads").Str("video", filepath.Base(path)).Str("clip", ref.Key()).Err(err).
			Msg("the upload of a clip could not be changed")
	}
	return u, err
}

// uploadEdit is changeUpload as a person asks for it: of a clip of the
// video, followed, and answered with the clip as it is then. then is what
// is done once it is written down and before it is followed.
func (s *FrameFairy) uploadEdit(ctx context.Context, path, plan, clipID string, change func(u *engine.Upload) error, then ...func()) (ClipEntry, error) {
	if !s.store.PlanOf(path, plan) {
		return ClipEntry{}, errNotInLibrary
	}
	if _, err := s.changeUpload(path, engine.ClipRef{Plan: plan, ID: clipID}, change); err != nil {
		return ClipEntry{}, err
	}
	for _, do := range then {
		do()
	}
	s.followUploads(path)
	s.uploadsChanged(path)
	return s.answer(ctx, path, plan, clipID)
}

// OpenUpload is the Upload panel opened on a clip: its words are written
// if they are not yet, and a description the app closed on is taken up.
func (s *FrameFairy) OpenUpload(ctx context.Context, path, plan, clipID string) (ClipEntry, error) {
	entry, err := s.uploadEdit(ctx, path, plan, clipID, func(u *engine.Upload) error { u.TakeDraft(s.theClock().Now()); return nil })
	if err != nil {
		return entry, err
	}
	s.writeWords(path, engine.ClipRef{Plan: plan, ID: clipID})
	return s.answer(ctx, path, plan, clipID)
}

// UploadChange is what a person changed in the Upload panel, nil for what
// they did not.
type UploadChange struct {
	Title       *string `json:"title"`
	Description *string `json:"description"`
	// Back puts the words back a step, see engine.Upload.PutWordsBack.
	Back bool `json:"back"`
	// Service is the service whose switch is now On.
	Service string `json:"service"`
	On      bool   `json:"on"`
	// Day is a day, or nothing for Now, and Time a time of the day.
	Day  *string `json:"day"`
	Time *string `json:"time"`
	Seen *string `json:"seen"`
}

// KeepUploadDraft keeps the description of a clip as it is being typed and
// dictated, so an app that closes meanwhile loses none of it. Nothing goes
// online with it, see engine.Upload.Draft.
func (s *FrameFairy) KeepUploadDraft(path, plan, clipID, text string) error {
	if !s.store.PlanOf(path, plan) {
		return errNotInLibrary
	}
	_, err := s.changeUpload(path, engine.ClipRef{Plan: plan, ID: clipID}, func(u *engine.Upload) error { u.Draft = text; return nil })
	return err
}

// ChangeUpload changes the words, the places or the day of a clip's
// short. One on its way to a day follows at once.
func (s *FrameFairy) ChangeUpload(ctx context.Context, path, plan, clipID string, c UploadChange) (ClipEntry, error) {
	now := s.theClock().Now()
	// What is being polished is not what it says any more.
	was := s.store.machine.Episode(path).Uploads()[engine.ClipRef{Plan: plan, ID: clipID}.Key()].Description
	// An upload that waits for the polish is taken back before the polish is
	// stopped, or the end of it would send the short with words half typed.
	stops := (c.Back || c.Description != nil && *c.Description != was) && polishing(s.jobs.list(), plan, clipID) != nil
	stop := func() {
		if stops {
			s.stopPolish(plan, clipID)
		}
	}
	return s.uploadEdit(ctx, path, plan, clipID, func(u *engine.Upload) error {
		if stops {
			u.NotNow(now)
		}
		if c.Description != nil || c.Back {
			u.Draft = ""
		}
		if c.Title != nil {
			u.Title = *c.Title
		}
		if c.Description != nil {
			u.Description = *c.Description
		}
		if c.Back {
			u.PutWordsBack()
		}
		if c.Seen != nil {
			u.Seen = *c.Seen
		}
		if c.Service != "" {
			u.Switch(c.Service, c.On, now)
		}
		if c.Day == nil && c.Time == nil {
			return nil
		}
		if c.Day != nil && *c.Day == "" {
			// Now is not a day it waits for, so it waits for a press.
			u.Unask()
			return nil
		}
		at, err := s.uploadTime(u, c.Day, c.Time, now)
		if err == nil {
			u.At = at
		}
		return err
	}, stop)
}

// PolishUpload has the description of a clip rewritten so that it reads
// well, by the model that finds clips.
func (s *FrameFairy) PolishUpload(ctx context.Context, path, plan, clipID string) (ClipEntry, error) {
	if !s.store.PlanOf(path, plan) {
		return ClipEntry{}, errNotInLibrary
	}
	ref := engine.ClipRef{Plan: plan, ID: clipID}
	said := s.store.machine.Episode(path).Uploads()[ref.Key()].Description
	if said == "" {
		return ClipEntry{}, errors.New("there is no description to polish yet")
	}
	s.uploads.mu.Lock()
	if polishing(s.jobs.list(), plan, clipID) == nil {
		s.jobs.queueFor(path, jobPolish, "Polishing the description", plan, []string{clipID}, false,
			func(ctx context.Context, p *engine.Project) (string, error) {
				err := p.PolishUpload(ctx, ref, said)
				if err != nil && (ctx.Err() == nil || s.leaving()) {
					// An upload that waits for the polished words is taken back
					// before this job ends, or its end would send the others.
					// A polish that was stopped was stopped by words typed, see
					// ChangeUpload.
					_, _ = s.changeUpload(path, ref, func(u *engine.Upload) error { u.NotNow(s.theClock().Now()); return nil })
				}
				return "", err
			})
	}
	s.uploads.mu.Unlock()
	return s.answer(ctx, path, plan, clipID)
}

// polishing is the job that polishes the description of a clip and was not
// called off.
func polishing(jobs []Job, plan, id string) *Job {
	if j := clipJob(jobs, jobPolish, plan, id); j != nil && !j.Stopping {
		return j
	}
	return nil
}

func (s *FrameFairy) stopPolish(plan, clipID string) {
	if j := polishing(s.jobs.list(), plan, clipID); j != nil {
		s.jobs.cancel(j.ID)
	}
}

// uploadTime is the day and the time picked for a short, each as it was
// when it was not picked. A day picked first gets the time shorts go
// online at, and a time that is over today the next full hour.
func (s *FrameFairy) uploadTime(u *engine.Upload, day, hour *string, now time.Time) (time.Time, error) {
	was := now
	if u.At.After(now) {
		was = u.At.In(now.Location())
	}
	onDay, atHour := was.Format(dayForm), was.Format(hourForm)
	if was.Equal(now) {
		atHour = s.store.Settings().UploadAt
	}
	if day != nil {
		onDay = *day
	}
	if hour != nil {
		atHour = *hour
	}
	at, err := time.ParseInLocation(dayForm+" "+hourForm, onDay+" "+atHour, now.Location())
	switch {
	case err != nil:
		return time.Time{}, errors.New("that is not a day and a time")
	case at.After(now.AddDate(1, 0, 0)):
		return time.Time{}, errors.New("a short can be given a day within the next year")
	case at.After(now):
		return at, nil
	case onDay < now.Format(dayForm):
		return time.Time{}, errors.New("that day is over")
	}
	return now.Truncate(time.Minute).Add(time.Duration(60-now.Minute()) * time.Minute), nil
}

// Upload is the press of Upload now or Schedule. A clip with no short yet
// is rendered first.
func (s *FrameFairy) Upload(ctx context.Context, path, plan, clipID string) (ClipEntry, error) {
	return s.askUpload(ctx, path, plan, clipID, func(u *engine.Upload, now time.Time) error {
		if !u.At.After(now) {
			u.At = time.Time{}
		}
		return nil
	})
}

// UploadOn gives a clip's short that day, at the time it has or the one
// shorts go online at, a clip dropped on a day.
func (s *FrameFairy) UploadOn(ctx context.Context, path, plan, clipID, day string) (ClipEntry, error) {
	return s.askUpload(ctx, path, plan, clipID, func(u *engine.Upload, now time.Time) error {
		at, err := s.uploadTime(u, &day, nil, now)
		u.At = at
		return err
	})
}

// askUpload asks for a clip's short to be online from when set says.
func (s *FrameFairy) askUpload(ctx context.Context, path, plan, clipID string, set func(u *engine.Upload, now time.Time) error) (ClipEntry, error) {
	_, err := s.clipEntry(ctx, path, plan, clipID)
	if err != nil {
		return ClipEntry{}, err
	}
	now := s.theClock().Now()
	accounts := s.machine().Accounts().List()
	ask := func(u *engine.Upload) error {
		if err := set(u, now); err != nil {
			return err
		}
		if u.TooLong() {
			return fmt.Errorf("the description has %d characters, and YouTube and Instagram take %d. Polish makes it shorter",
				utf8.RuneCountInString(u.Description), upload.DescriptionLength)
		}
		to, online := 0, false
		for _, a := range accounts {
			if sent := u.Sent[a.Service]; sent.Online(now) && !sent.Again {
				online = true
				continue
			}
			if !a.Connected {
				// An account connected later is not a reason to upload an
				// old short.
				u.Switch(a.Service, false, now)
			} else if u.To(a.Service) {
				to++
			}
		}
		if to == 0 && online {
			return errors.New("this short is online already")
		}
		if to == 0 {
			return errNowhere
		}
		u.Ask(u.At)
		return nil
	}
	return s.uploadEdit(ctx, path, plan, clipID, ask)
}

var errNowhere = errors.New("switch on YouTube or Instagram first, or connect one in the settings")

// TakeUploadBack is Cancel while a short is on its way, and Remove from
// schedule. What is public already stays.
func (s *FrameFairy) TakeUploadBack(ctx context.Context, path, plan, clipID string) (ClipEntry, error) {
	if !s.store.PlanOf(path, plan) {
		return ClipEntry{}, errNotInLibrary
	}
	if _, err := s.changeUpload(path, engine.ClipRef{Plan: plan, ID: clipID}, func(u *engine.Upload) error { u.Unask(); return nil }); err != nil {
		return ClipEntry{}, err
	}
	if j := clipJob(s.jobs.list(), jobUpload, plan, clipID); j != nil {
		s.jobs.cancel(j.ID)
	}
	s.followUploads(path)
	s.uploadsChanged(path)
	return s.answer(ctx, path, plan, clipID)
}

// OpenLink opens a clip's short at a service, in the browser: the link the
// service gave, and only if it leads there.
func (s *FrameFairy) OpenLink(path, plan, clipID, service string) error {
	if !s.store.PlanOf(path, plan) {
		return errNotInLibrary
	}
	link := engine.ReadUploads(s.store.files, path)[engine.ClipRef{Plan: plan, ID: clipID}.Key()].Sent[service].Link
	if !upload.OwnLink(service, link) {
		return errors.New("there is no link to this short")
	}
	return s.browse(link)
}

// OpenTerms opens what an upload has to keep to, which the Upload panel
// names, in the browser.
func (s *FrameFairy) OpenTerms() error { return s.browse(upload.YouTubeTerms) }

// writesUploads says whether one of the paths is what a video's clips say
// online.
func writesUploads(video string, changed []string) bool {
	return slices.Contains(changed, filepath.Join(engine.LogsDir(video), engine.UploadsName))
}

// videoName is what a video is called beside a short of it.
func videoName(path string) string {
	name := filepath.Base(path)
	return strings.TrimSuffix(name, filepath.Ext(name))
}
