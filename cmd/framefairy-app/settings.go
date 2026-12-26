package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/spf13/afero"

	"framefairy/engine"
	"framefairy/engine/fileio"
)

// Settings are what the settings screen edits. Empty paths mean the same
// defaults the command line uses.
//
// There is no ffmpeg and no llama-server here. They were paths the
// settings could name, and the app ran whatever they named: the app's own
// tools are the only ones it runs now, see tool.Finder. A settings file
// that still names one has it read past and dropped on the next save.
type Settings struct {
	LLMModel string `json:"llmModel"`
	ASRModel string `json:"asrModel"`
	Planner  string `json:"planner"`
	APIModel string `json:"apiModel"`
	// Target is how many clips a search looks for when a number was typed
	// for it, and 0 when it follows the window, see engine.SuggestedCount.
	// It was count, a number every search took whatever its window: a
	// file that still has it is read as following the window.
	Target int `json:"target"`
	// TargetWindow is how long the window was that Target was typed for,
	// in seconds. Target is for that window and no other, see targetFor.
	TargetWindow float64 `json:"targetWindow,omitempty"`
	// TargetVideo is the video Target was typed on. Every window of its
	// length asks for it, on any video, and only the window of the video
	// it was typed on carries it along when Go fits that window, see
	// windowFor. A fit of another video's window took it away.
	TargetVideo string  `json:"targetVideo,omitempty"`
	Min         float64 `json:"min"`
	Max         float64 `json:"max"`
	// The colour of the pill behind the word being spoken, in the framefairy
	// the engine renders. It belongs to the short, not to the app.
	HighlightColour string `json:"highlightColour"`
	// The colour the app itself is picked out in: the chosen clip, the
	// window on the range picker, a button that matters. It belongs to the
	// app, not to the short, so the two are set apart from each other and
	// neither follows the other.
	AppColour string `json:"appColour"`
	// The folder for shorts, empty for next to each episode. Each episode
	// renders into a folder of its own in it, see engine.Options.Shorts.
	OutputDir string `json:"outputDir"`
	// The one folder the training records of every episode go in. Empty
	// means the default, ~/.framefairy/training. It is not kept with an
	// episode, so letting go of a video leaves the records alone.
	TrainingDir string `json:"trainingDir"`
	// Where the captions sit, as the distance from the bottom of a
	// 1080x1920 frame. It belongs to the person, not to an episode: a place
	// that suits one video suits the next one.
	CaptionY float64 `json:"captionY"`
	// UploadAt is the time of the day a short dropped on a day goes online
	// at, like 18:00.
	UploadAt string `json:"uploadAt"`
	// Chosen is true once somebody has answered how clips are found. Until
	// then Planner is a default rather than a decision, and the app asks
	// on the first run instead of guessing on the customer's behalf.
	Chosen bool `json:"chosen"`
}

// defaultColour is what both the app and the word highlight start out as.
// One colour, so an app that has never been touched looks of a piece with
// the framefairy it makes.
const defaultColour = "#942192"

// wasDefaultColour is what the word highlight used to start out as. A
// setting still holding it was never chosen, it was only never changed, so
// it follows the default to the new one.
const wasDefaultColour = "#B4236F"

// defaultUploadAt is the time shorts go online at until it is changed: the
// early evening, when people look at them.
const defaultUploadAt = "18:00"

func defaultSettings() Settings {
	d := engine.DefaultOptions()
	return Settings{Planner: d.Planner, APIModel: d.Model, Min: d.Min,
		Max: d.Max, HighlightColour: defaultColour, AppColour: defaultColour,
		CaptionY: engine.DefaultCaptionY, UploadAt: defaultUploadAt}
}

// tidy fills in what a settings file written by an earlier version does not
// have, and refuses a colour that is not one. What arrives from the
// interface is not to be trusted any more than what arrives from a file.
func (s *Settings) tidy() {
	if strings.EqualFold(s.HighlightColour, wasDefaultColour) {
		s.HighlightColour = defaultColour
	}
	if !engine.LooksLikeColour(s.HighlightColour) {
		s.HighlightColour = defaultColour
	}
	if !engine.LooksLikeColour(s.AppColour) {
		s.AppColour = defaultColour
	}
	if _, err := time.Parse(hourForm, s.UploadAt); err != nil {
		s.UploadAt = defaultUploadAt
	}
}

// options turns the settings into what the engine takes.
func (s Settings) options() engine.Options {
	o := engine.DefaultOptions()
	o.LLMModel = s.LLMModel
	o.ASRModel = s.ASRModel
	if s.Planner != "" {
		o.Planner = s.Planner
	}
	if s.APIModel != "" {
		o.Model = s.APIModel
	}
	if s.Min > 0 {
		o.Min = s.Min
	}
	if s.Max > 0 {
		o.Max = s.Max
	}
	o.HighlightColour = s.HighlightColour
	if s.CaptionY > 0 {
		y := int(engine.SnapCaptionY(s.CaptionY))
		o.MarginV = &y
	}
	o.Shorts = s.OutputDir
	o.TrainingDir = s.TrainingDir
	return o
}

// store keeps the settings and the list of episodes in the user's
// configuration folder. Plain JSON files, no database.
type store struct {
	mu sync.Mutex
	// adding is held by an Add and by the delete of what was written back
	// into the folder of a video let go, see clearLetGo, so the two take
	// turns. It is taken before mu and never under it. The delete waits
	// on the disk for as long as a work folder takes to go, and holding mu
	// for that long held every read of the library and the settings with
	// it. A channel of one, so an Add that waits on it is one a synctest
	// bubble sees waiting.
	adding chan struct{}
	dir    string
	// files is where the library's episodes and their work folders are
	// read and written, the real disk in the app. See engine/files.go.
	files afero.Fs
	// records is where the training records and the timings of past
	// searches are kept, for every engine the app makes and every edit
	// that records. The training folder follows the settings.
	records *engine.Records
	// machine is what every engine the app makes shares for as long as
	// the app runs: these files and records, and what was learned about
	// the machine, see engine.Machine.
	machine  *engine.Machine
	settings Settings
	episodes []string
	// held is why the list of videos is not saved: it could not be read
	// or set aside as the app opened, see openLibrary. Nil is a list read.
	held error
	// untold is what the store has to say about the list of videos as it
	// opened, until the window reads the library, see note.
	untold string
	// looked is closed once the first look at the library, as the app
	// starts, is over, see FrameFairy.lookFirst. Every call that names a
	// video waits for it in Known, so none reads or writes a video deleted
	// outside the app while it was closed before the look lets it go. Nil
	// is a library looked at already, which is what a test has.
	looked chan struct{}
	// changed is told when the settings change. It is told under the
	// store's lock, so it only takes note.
	changed func()
	// standIns, when a test sets it, readies every engine the app makes
	// on this store in place of the speech model the app carries: a
	// stand-in speech model and a stand-in language model, with
	// everything else run as it is, see setUp. It is set before the
	// store is handed to the app.
	standIns func(*engine.Engine, *engine.Options)
}

func openStore() *store {
	return openStoreIn(afero.NewOsFs(), appFolder())
}

// appStore is the store the app runs on, the one openStore opens, on a
// machine that keeps its keys in the keychain, reads them before the
// environment's and reaches the network. A store a test opens does none
// of that.
func appStore() *store {
	st := openStore()
	st.machine.UseSystem()
	st.machine.PreferSavedKeys()
	readGraphics(st.machine)
	probeMedia(st.machine)
	return st
}

// openStoreIn is the store whose settings and library are in dir, with
// everything read and written through files.
func openStoreIn(files afero.Fs, dir string) *store {
	machine := engine.NewMachine(files)
	machine.Said = theLog.said
	machine.Records.Lost = notRecorded
	s := &store{dir: dir, files: files, records: machine.Records, machine: machine, settings: defaultSettings(), adding: make(chan struct{}, 1)}
	if err := s.load("settings.json", &s.settings); err != nil {
		s.keepSettings(err)
	}
	s.openLibrary()
	s.settings.tidy()
	s.apply(s.settings)
	return s
}

// load reads a file of the store into into, and says why when it cannot.
// A file that is not there is no error: a new store starts without it.
func (s *store) load(name string, into any) error {
	data, err := afero.ReadFile(s.files, filepath.Join(s.dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}

// The list of videos or the settings the app cannot read, written by a
// build that keeps them in another shape and opened after a switch on the
// Updates page, are set aside whole under the name asideName gives them,
// never saved over. The list once started the app with no videos and no
// word, and the next video added saved over it. A build that can read a
// list set aside puts its videos back as it opens, see openLibrary. The
// videos and their work folders stay on disk all along.
//
// asideName is the name of the nth file of the store set aside, from 1,
// library.unreadable.json and then library.unreadable-2.json, so one set
// aside earlier is never saved over by the next.
func asideName(file string, n int) string {
	if n == 1 {
		return file + ".unreadable.json"
	}
	return fmt.Sprintf("%s.unreadable-%d.json", file, n)
}

// freeAside is the first name a file of the store is not yet set aside
// under, or "" when a hundred are taken.
func (s *store) freeAside(file string) string {
	for n := 1; n <= 100; n++ {
		if _, err := s.files.Stat(filepath.Join(s.dir, asideName(file, n))); errors.Is(err, fs.ErrNotExist) {
			return asideName(file, n)
		}
	}
	return ""
}

// keepSettings keeps a copy of settings that could not be read in full,
// before what could not be read starts as new and the next change saves
// over them. The settings read are kept, so nothing the app did not
// understand is lost and nothing it did is given up.
func (s *store) keepSettings(why error) {
	name := s.freeAside("settings")
	data, err := afero.ReadFile(s.files, filepath.Join(s.dir, "settings.json"))
	if err == nil && name == "" {
		err = errors.New("no free name to keep a copy under")
	}
	if err == nil {
		err = fileio.WriteAtomic(s.files, filepath.Join(s.dir, name), data)
	}
	if err != nil {
		theLog.line(zerolog.ErrorLevel, "settings").Err(err).Str("why", why.Error()).Msg("the settings could not be read in full, nor kept")
		return
	}
	theLog.line(zerolog.ErrorLevel, "settings").Err(why).Str("aside", name).Msg("the settings could not be read in full, a copy is kept")
	s.tell("Some settings could not be read, so they started as new. The settings as they were are kept beside them as " + name + ".")
}

// tell keeps a sentence to say once the window reads the library, see note.
func (s *store) tell(text string) {
	s.untold = strings.TrimSpace(s.untold + " " + text)
}

// openLibrary reads the list of videos. A list it cannot read is set
// aside and said in the log and, once the window reads the library, in a
// toast, see Library. If it cannot even be set aside, the list is held:
// nothing is saved over it, so a video cannot be added until it is read.
// Lists set aside that this build can read put their videos back, before
// the ones the list has, because they were added first.
func (s *store) openLibrary() {
	var list []string
	if err := s.load("library.json", &list); err != nil {
		s.setAside(err)
	} else {
		s.episodes = list
	}
	s.putAsideBack()
}

// setAside moves a list of videos that could not be read out of the way.
func (s *store) setAside(why error) {
	from := filepath.Join(s.dir, "library.json")
	name := s.freeAside("library")
	err := errors.New("no free name to set it aside under")
	if name != "" {
		err = s.files.Rename(from, filepath.Join(s.dir, name))
	}
	if err != nil {
		s.held = fmt.Errorf("the list of videos could not be read (%v) or set aside (%v), so nothing is added until it can be", why, err)
		theLog.line(zerolog.ErrorLevel, "library").Err(err).Str("why", why.Error()).Msg("the list of videos could not be read or set aside, it is held")
		s.tell("The list of videos could not be read, so the app opened with none. It is kept as it was, and no video can be added until it is read.")
		return
	}
	theLog.line(zerolog.ErrorLevel, "library").Err(why).Str("aside", name).Msg("the list of videos could not be read, it is set aside")
	s.tell("The list of videos could not be read, so the app opened with none. It is kept beside the settings as " + name + ", and a build that can read it puts its videos back.")
}

// putAsideBack puts back the videos of every list set aside that this
// build can read, and lets go of the list. One it cannot read waits for a
// build that can, and the ones that wait move up, so the first is always
// library.unreadable.json and a start with none set aside looks once.
func (s *store) putAsideBack() {
	if s.held != nil {
		return
	}
	if _, err := s.files.Stat(filepath.Join(s.dir, asideName("library", 1))); err != nil {
		return
	}
	var back, read, wait []string
	for n := 1; ; n++ {
		name := asideName("library", n)
		if _, err := s.files.Stat(filepath.Join(s.dir, name)); err != nil {
			break
		}
		var list []string
		if err := s.load(name, &list); err != nil {
			wait = append(wait, name)
			continue
		}
		back = append(back, list...)
		read = append(read, name)
	}
	if len(read) == 0 {
		return
	}
	var list []string
	seen := map[string]bool{}
	for _, p := range append(back, s.episodes...) {
		if !seen[p] {
			seen[p] = true
			list = append(list, p)
		}
	}
	if err := s.save("library.json", list); err != nil {
		theLog.line(zerolog.ErrorLevel, "library").Err(err).Msg("the videos of a list set aside could not be put back")
		return
	}
	s.episodes = list
	for _, name := range read {
		if err := s.files.Remove(filepath.Join(s.dir, name)); err != nil {
			theLog.line(zerolog.WarnLevel, "library").Err(err).Str("aside", name).Msg("a list set aside whose videos are back could not be removed")
		}
	}
	for i, name := range wait {
		if err := s.files.Rename(filepath.Join(s.dir, name), filepath.Join(s.dir, asideName("library", i+1))); err != nil {
			theLog.line(zerolog.WarnLevel, "library").Err(err).Str("aside", name).Msg("a list set aside could not move up")
		}
	}
	theLog.line(zerolog.InfoLevel, "library").Int("videos", len(back)).Strs("aside", read).Msg("the videos of a list set aside are back")
}

// note takes what the store has to tell about the list of videos as it
// opened, once.
func (s *store) note() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.untold
	s.untold = ""
	return t
}

// save writes a file of the store whole and flushed, the way the engine
// writes its own, so a crash never leaves the library half written.
func (s *store) save(name string, value any) error {
	if name == "library.json" && s.held != nil {
		return s.held
	}
	if err := s.files.MkdirAll(s.dir, 0o755); err != nil { //nolint:forbidigo // the settings folder
		return err
	}
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return fileio.WriteAtomic(s.files, filepath.Join(s.dir, name), body)
}

func (s *store) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings
}

// apply puts the settings that live outside the settings where they
// belong. The training folder is read wherever the app records, so it is
// set whenever the settings are read or written.
func (s *store) apply(v Settings) {
	s.records.SetTrainingDir(v.TrainingDir)
}

// UpdateSettings changes the settings in one step: read, change, write,
// all under the store's lock. Reading, changing and writing back as three
// calls lost a change whenever two were made at once, the number of clips
// set in the workspace while the captions were being dragged, say: both
// read the same settings and the second write undid the first.
func (s *store) UpdateSettings(change func(*Settings)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.settings
	change(&v)
	v.tidy()
	s.settings = v
	s.apply(v)
	if s.changed != nil {
		s.changed()
	}
	return s.save("settings.json", v)
}

func (s *store) Episodes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.episodes...)
}

// AddEpisodes puts files in the library, leaving out what is already there,
// and gives back the ones it added.
//
// The library keeps the order the episodes were added in, the newest last.
// It was sorted by path, which lost that order for good: start, youtube and
// end, added in that order, came back as end, start and youtube. How the
// list is shown is the sidebar's choice, by name or by when an episode was
// added, and only the order kept here can say the second.
//
// Everything about an episode lives in a folder named after it without its
// extension, so ep.mp4 and ep.mov side by side would share one: the same
// transcript, the same clip sets, the same rendered names. The second of
// them is not added, and the caller is told which.
func (s *store) AddEpisodes(paths []string) ([]string, error) {
	added, _, err := s.addEpisodes(paths)
	return added, err
}

// addEpisodes is AddEpisodes, and says too which of the videos added are
// new: no work folder before the add and nothing put back into one, so
// a video taken out again because its picture cannot be decoded takes
// with it the folder this add made, and only that one, see checkAdded.
//
// A video removed earlier, its folder deleted by Remove or in Finder, gets
// back the transcript and the clip sets the engine kept of it, under
// whatever name and in whatever folder it is now, see
// engine.Machine.PutBack. That happens here, under adding, so the delete
// of what was written back into the folder of a video let go, clearLetGo,
// runs before it or after the video is in the library, never in between:
// in between it deleted what had just been put back, the video started
// as new, and its new work was then kept over the old. It happens only
// for a video that passed the checks, so a video refused for sharing a
// folder writes nothing into the folder of the other. The store's lock
// is not held while it runs, so the window reads the library meanwhile.
func (s *store) addEpisodes(paths []string) ([]string, map[string]bool, error) {
	s.adding <- struct{}{}
	defer func() { <-s.adding }()
	// A list held, see openLibrary, takes no video: one taken would be in
	// the library until the app quits, with its work folder written to.
	if s.held != nil {
		return nil, nil, s.held
	}
	s.mu.Lock()
	seen := map[string]bool{}
	taken := map[string]string{}
	for _, p := range s.episodes {
		seen[p] = true
		taken[engine.WorkDir(p)] = p
	}
	var clash, take []string
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil || seen[abs] {
			continue
		}
		if why := s.machine.Episode(abs).Linked(); why != "" {
			clash = append(clash, why)
			continue
		}
		if other, used := taken[engine.WorkDir(abs)]; used {
			clash = append(clash, fmt.Sprintf("%s and %s would share the folder %s",
				filepath.Base(abs), filepath.Base(other), filepath.Base(engine.WorkDir(abs))))
			continue
		}
		seen[abs] = true
		taken[engine.WorkDir(abs)] = abs
		take = append(take, abs)
	}
	library := slices.Clone(s.episodes)
	s.mu.Unlock()
	fresh := map[string]bool{}
	for _, abs := range take {
		_, err := s.files.Stat(engine.WorkDir(abs))
		put := s.putBack(abs)
		if err := s.machine.UploadsBack(abs, library); err != nil {
			theLog.line(zerolog.WarnLevel, "uploads").Str("video", filepath.Base(abs)).Err(err).
				Msg("the days of a video added again could not be looked at")
		}
		library = append(library, abs)
		fresh[abs] = err != nil && !put
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var added []string
	for _, abs := range take {
		if err := markAdded(s.files, abs); err != nil {
			clash = append(clash, fmt.Sprintf("the folder %s beside %s cannot be written, %v",
				filepath.Base(engine.WorkDir(abs)), filepath.Base(abs), err))
			continue
		}
		s.episodes = append(s.episodes, abs)
		added = append(added, abs)
	}
	if err := s.save("library.json", s.episodes); err != nil {
		return nil, nil, err
	}
	if len(clash) > 0 {
		return added, fresh, errors.New(strings.Join(clash, ", ") + ", so it cannot be added")
	}
	return added, fresh, nil
}

// putBack puts back what the engine kept of a video being added, and
// says whether it did. One that could not be put back is said in the log
// and added without it.
func (s *store) putBack(video string) bool {
	put, err := s.machine.PutBack(video)
	switch {
	case err != nil:
		theLog.line(zerolog.WarnLevel, "library").Str("video", filepath.Base(video)).Err(err).
			Msg("what was kept of a video added again could not be put back")
	case put:
		theLog.line(zerolog.InfoLevel, "library").Str("video", filepath.Base(video)).
			Msg("the transcript and clips kept of a video added again are put back")
	}
	return put
}

func (s *store) RemoveEpisode(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.episodes[:0]
	for _, p := range s.episodes {
		if p != path {
			kept = append(kept, p)
		}
	}
	s.episodes = kept
	return s.save("library.json", s.episodes)
}

// addedFile marks a work folder as the folder of a video in the library.
// It is written as the video is added, so a video whose folder no longer
// has it had its folder deleted outside the app: Tim deleted one in Finder
// to remove the video, and it stayed in the sidebar with nothing in it.
// The folder alone cannot say so: nothing in the app makes a folder that
// is gone again, see engine.MakeDir, but what is in it can be deleted and
// the folder left, and what the app writes next is then all it holds.
const addedFile = "added.json"

// markAdded writes the mark into the work folder of a video added to the
// library, and makes the folder where there is none.
func markAdded(files afero.Fs, video string) error {
	work, err := engine.MakeWorkDir(files, video)
	if err != nil {
		return err
	}
	file, err := fileio.SafeChildIn(files, work, addedFile)
	if err != nil {
		return err
	}
	if info, err := files.Stat(file); err == nil && info.Mode().IsRegular() {
		return nil
	}
	body, err := json.Marshal(struct {
		Added string `json:"added"`
	}{time.Now().UTC().Format(time.RFC3339)})
	if err != nil {
		return err
	}
	return fileio.WriteAtomic(files, file, body)
}

// marked says whether the work folder of a video carries the mark, and
// gives an error when it cannot tell. Only a mark that is not there, or
// is no file, is a folder without one. A mark that cannot be looked at
// for a moment, on a network share or a drive waking from sleep, is an
// error, and nothing is let go or deleted on it: one failed look once
// took a video out of the library and deleted its transcript and plans.
func marked(files afero.Fs, video string) (bool, error) {
	file, err := fileio.SafeChildIn(files, engine.WorkDir(video), addedFile)
	if err != nil {
		return false, nil
	}
	info, err := files.Stat(file)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.Mode().IsRegular(), nil
}

// deletedOutside says whether a video in the library was deleted outside
// the app: its folder has no mark, and the video is there, or the folder
// it was in is. A video deleted in Finder with its folder, the way Tim
// cleared two of his, leaves the folder they were in behind. A drive
// taken out or a folder moved away takes that folder too, so a video
// whose folder is gone with it is not judged: it says File not found
// until it is back.
func deletedOutside(files afero.Fs, video string) bool {
	ok, err := marked(files, video)
	if err != nil {
		theLog.line(zerolog.WarnLevel, "files").Str("video", filepath.Base(video)).Err(err).
			Msg("the mark of the video's folder could not be looked at, so the video and its folder stay as they are")
		return false
	}
	if ok {
		return false
	}
	info, err := files.Stat(video)
	if err == nil {
		return info.Mode().IsRegular()
	}
	if !os.IsNotExist(err) {
		return false
	}
	dir, err := files.Stat(filepath.Dir(video))
	return err == nil && dir.IsDir()
}

// letGo takes a video whose folder was deleted outside the app out of the
// library, and says whether it did: of two reads of the library at once,
// one lets it go.
func (s *store) letGo(path string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Contains(s.episodes, path) || !deletedOutside(s.files, path) {
		return false, nil
	}
	s.episodes = slices.DeleteFunc(s.episodes, func(p string) bool { return p == path })
	return true, s.save("library.json", s.episodes)
}

// clearLetGo deletes what was written into the folder of a video let go
// after its folder was deleted, unless the video was added again since.
// It holds adding, so an Add of the same video waits for the delete, and
// the mark the Add writes is not deleted with the rest. The store's lock is held
// only to read the library: only an Add puts a video in it, so the
// answer holds for the whole delete.
func (s *store) clearLetGo(path string) (bool, error) {
	s.adding <- struct{}{}
	defer func() { <-s.adding }()
	s.mu.Lock()
	again := slices.Contains(s.episodes, path)
	s.mu.Unlock()
	if again {
		return false, nil
	}
	if ok, err := marked(s.files, path); ok || err != nil {
		if err != nil {
			err = fmt.Errorf("its mark could not be looked at, so nothing was deleted: %w", err)
		}
		return false, err
	}
	// Asked even with no folder there: a deletion the app ended in the
	// middle of left the folder moved aside, out of sight, and goes on
	// here, see fileio.RemoveFolderIn.
	_, err := fileio.LstatIn(s.files, engine.WorkDir(path))
	return err == nil, s.machine.DeleteWork(path)
}

// afterFirstLook waits until the first look at the library is over, see
// looked.
func (s *store) afterFirstLook() {
	if s.looked != nil {
		<-s.looked
	}
}

// Known reports whether a file belongs to an episode in the library: the
// episode itself, something in its work folder, or the short of one of its
// clips wherever it was rendered into. Only those files are served to the
// interface and shown in a folder. Each video says whether a path is its
// own, by where the path really leads, see engine.Episode.Owns and
// engine.Episode.IsShort.
func (s *store) Known(path string) bool {
	s.afterFirstLook()
	episodes := s.Episodes()
	for _, ep := range episodes {
		if s.machine.Episode(ep).Owns(path) {
			return true
		}
	}
	// A short outside every work folder, in the folder the settings name
	// for shorts, is the one file outside them that belongs to an episode.
	// The plans are only looked through for a file that could be one.
	real := fileio.ResolveIn(s.files, path)
	if !strings.EqualFold(filepath.Ext(real), ".mp4") {
		return false
	}
	for _, ep := range episodes {
		if s.machine.Episode(ep).IsShort(real) {
			return true
		}
	}
	return false
}

// PlanOf reports whether plan is a plan of the episode at path: the
// episode in the library, and the plan its own, in its logs folder, see
// engine.Episode.HasPlan. Known alone takes any file of any episode, so a
// plan of one episode given with the path of another would be edited
// against the wrong video, the wrong words and the wrong history.
func (s *store) PlanOf(path, plan string) bool {
	return s.Known(path) && s.machine.Episode(path).HasPlan(plan)
}

// targetFor is the target typed for a window as long as this one, or 0,
// which follows the window, see engine.SuggestedCount. A number typed for
// one window is no number for another: three typed for the six minutes of
// one episode went on asking for three in the half hour of the next, and
// in the first search the app starts by itself when a video is added.
func (s Settings) targetFor(window float64) int {
	if s.Target > 0 && math.Abs(window-s.TargetWindow) < 0.5 {
		return s.Target
	}
	return 0
}

// GetSettings returns the saved settings.
func (s *FrameFairy) GetSettings() Settings { return s.store.Settings() }

// SaveSettings takes what the interface changed in the settings, and only
// that, as JSON keys and their values, and lays it over what is saved. It
// took the whole object once, and whatever the Go side had changed since
// the interface last read it was lost on the next save, unless it was
// carved out by hand, the way Chosen was. Chosen is still never taken from
// the interface: it is not a setting anybody edits, it is the record that
// the one setup question was answered. A key the settings do not have is
// refused, so a misspelt one is not quietly dropped.
func (s *FrameFairy) SaveSettings(changed map[string]json.RawMessage) error {
	delete(changed, "chosen")
	patch, err := json.Marshal(changed)
	if err != nil {
		return err
	}
	// Asked before the settings are, so the queue's lock is never taken
	// under the store's. See languageLocked.
	language, speech := s.languageLocked(), s.speechLocked()
	var bad, refused error
	err = s.store.UpdateSettings(func(set *Settings) {
		next := *set
		dec := json.NewDecoder(bytes.NewReader(patch))
		dec.DisallowUnknownFields()
		if bad = dec.Decode(&next); bad != nil {
			return
		}
		if next.LLMModel != set.LLMModel || next.Planner != set.Planner || next.APIModel != set.APIModel {
			if refused = language; refused != nil {
				return
			}
		}
		if next.ASRModel != set.ASRModel {
			if refused = speech; refused != nil {
				return
			}
		}
		*set = next
	})
	if bad != nil {
		return fmt.Errorf("the settings were not saved: %w", bad)
	}
	if refused != nil {
		return refused
	}
	return err
}
