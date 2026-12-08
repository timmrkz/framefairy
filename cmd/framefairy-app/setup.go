package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/afero"

	"framefairy/engine"
	"framefairy/engine/fileio"
	"framefairy/engine/tool"
)

// What a new copy of the app needs before it can turn an episode into
// shorts, and how far along that is.
//
// Two models are needed, one that hears and one that picks the clips, and
// the first run downloads both, side by side, each once somebody presses
// Download. Picking clips can be done in the cloud instead, with a key of
// the person's own, which is chosen later in the settings.
//
// See docs/PACKAGING.md.

// SpeechModelView is one installable model as the interface sees it, which
// is the engine's entry plus whether it is already here.
type SpeechModelView struct {
	engine.SpeechModel
	Installed bool `json:"installed"`
	// InUse marks the one the app hears with: the first one installed,
	// or the first one offered while none is.
	InUse bool `json:"inUse"`
	// Standing is how it stands picked in the list, with no folder named
	// by hand, so the line under the list follows a pick in the frame of
	// the click, see Standing.
	Standing Standing `json:"standing"`
}

// LanguageModelView is the same for a model that finds clips, and it says
// one thing more: whether this machine can hold it. A model runs from
// memory, so a machine too small for one is a machine that swaps, and a
// model that swaps is minutes an answer rather than seconds. Better to say
// so before the download than after it.
type LanguageModelView struct {
	engine.LanguageModel
	Installed bool `json:"installed"`
	// Fit is "fits", "tight", "too big" or "unknown". See engine.Fit.
	Fit string `json:"fit"`
	// Recommended marks the one to offer this machine, which is the
	// largest it can hold. It belongs to the machine and not to the model,
	// which is why it is worked out here rather than written into the
	// catalogue.
	Recommended bool `json:"recommended"`
	// InUse marks the one a search runs on: the model file named in the
	// settings, or with none named the only one there is.
	InUse bool `json:"inUse"`
	// Standing is how the model stands as the one clips are found with,
	// see Standing, so a click on it in the list shows at once whether
	// it can find clips.
	Standing Standing `json:"standing"`
}

// SetupState is what the interface needs to decide whether to ask anything.
type SetupState struct {
	// Speech is every model that can be installed, best first.
	Speech []SpeechModelView `json:"speech"`
	// HasSpeech is true once any of them is installed. Until then nothing
	// can be transcribed, which is the first thing every episode needs.
	HasSpeech bool `json:"hasSpeech"`
	// Language is every model that can find clips on this machine, best
	// first, each saying whether the machine can hold it.
	Language []LanguageModelView `json:"language"`
	// Memory is what this machine has, in bytes, or zero where it would
	// not say. The interface says it out loud beside the models, because a
	// model being called too big is only believable next to the number it
	// was judged against.
	Memory int64 `json:"memory"`
	// Planner is "api" or "local", as the settings have it.
	Planner string `json:"planner"`
	// APIModel is the model in the cloud the settings name, and Provider
	// the company it belongs to.
	APIModel string `json:"apiModel"`
	Provider string `json:"provider"`
	// Providers are the companies whose API can find clips, and Cloud the
	// models of theirs the app offers by name.
	Providers []engine.Provider   `json:"providers"`
	Cloud     []engine.CloudModel `json:"cloud"`
	// Keys says, for each provider, where a key of theirs is found, the
	// keychain or the environment, and is empty when there is none. It
	// never carries a key itself.
	Keys map[string]string `json:"keys"`
	// KeyHints is each key in short, the way the companies list keys,
	// read without the secret. Empty when it cannot be said.
	KeyHints map[string]string `json:"keyHints"`
	// HasKey is true when a key can be found for the provider of the model
	// the settings name.
	HasKey bool `json:"hasKey"`
	// HasLocalModel is true when a language model is on the machine.
	HasLocalModel bool `json:"hasLocalModel"`
	// CloudStanding is how a model in the cloud stands, by the name of
	// its company, see Standing.
	CloudStanding map[string]Standing `json:"cloudStanding"`
	// Speaking is how the speech model in use stands, see Standing.
	Speaking Standing `json:"speaking"`
	// checks are what the standings were judged from, see judge.
	checks choiceChecks
	// HasServer is true when a llama-server can be found and run. A model
	// without one is fifteen gigabytes that answer nothing, so the interface
	// says so before the download rather than after it.
	HasServer bool `json:"hasServer"`
	// Chosen is true once somebody has answered the one question, so the
	// app knows the settings are a decision rather than a default.
	Chosen bool `json:"chosen"`
	// Ready is true when nothing more is needed to make a short.
	Ready bool `json:"ready"`
	// NeedsSetup is true when the app opens on its setup rather than on
	// the workspace, see needsSetup.
	NeedsSetup bool `json:"needsSetup"`
	// Installing is the id of a model install in hand, so the interface,
	// opened again while one runs, picks it up rather than starting a
	// second.
	Installing string `json:"installing,omitempty"`
	// Home is the person's home folder, so the interface writes every path
	// the one way, in full, whatever form it came in.
	Home string `json:"home"`
	// ModelsDir is where the models are kept, said in the info marks of
	// the setup and the settings, from the engine so the interface never
	// types the folder out itself.
	ModelsDir string `json:"modelsDir"`
}

// Setup reports what is still needed. It reads, it never changes anything.
func (s *FrameFairy) Setup(ctx context.Context) SetupState {
	settings := s.store.Settings()
	dir := engine.ModelsDir()

	state := SetupState{Planner: settings.Planner, Chosen: settings.Chosen}
	state.Home, _ = os.UserHomeDir()
	state.ModelsDir = dir
	for _, m := range engine.SpeechModels() {
		view := SpeechModelView{SpeechModel: m, Installed: m.Installed(dir)}
		if view.Installed {
			state.HasSpeech = true
		}
		state.Speech = append(state.Speech, view)
	}
	// A model that needs more than the graphics side may use is too big,
	// whatever the machine has, see engine.GraphicsMemory.
	state.Memory = engine.MachineMemory()
	graphics := engine.GraphicsMemory()
	best, hasBest := engine.RecommendedFor(state.Memory, graphics)
	using := modelInUse(settings)
	for _, m := range engine.LanguageModels() {
		view := LanguageModelView{LanguageModel: m, Installed: m.Installed(dir),
			Fit:         string(m.FitsIn(state.Memory, graphics)),
			Recommended: hasBest && m.Name == best.Name}
		// A model chosen before it is downloaded is still the one chosen,
		// so the list says so, and says as well that it is not here.
		view.InUse = using == m.Name
		if view.Installed {
			state.HasLocalModel = true
		}
		state.Language = append(state.Language, view)
	}
	state.APIModel = settings.APIModel
	if state.APIModel == "" {
		state.APIModel = engine.DefaultModel
	}
	state.Provider = engine.ProviderFor(state.APIModel).Name
	state.Providers = engine.Providers()
	state.Cloud = engine.CloudModels()
	state.Keys = map[string]string{}
	state.KeyHints = map[string]string{}
	// Whether each key is there, without reading any of them. The settings
	// ask this every time they open, and reading a secret is what puts a
	// box from macOS on screen for an app it does not know yet.
	for _, p := range state.Providers {
		if s.store.machine.CheckAPIKey(p) == nil {
			state.Keys[p.Name] = s.store.machine.KeySource(p)
			state.KeyHints[p.Name] = s.store.machine.KeyHint(p)
		}
	}
	state.HasKey = state.Keys[state.Provider] != ""
	state.HasServer = s.store.machine.HasLlamaServer()
	// A model put there by hand counts too. The catalogue is a convenience,
	// not the only way in: somebody who already has a .gguf they like keeps
	// using it.
	if named := settings.LLMModel; named != "" {
		if info, err := os.Stat(named); err == nil && !info.IsDir() {
			state.HasLocalModel = true
		}
	} else if found, err := engine.DefaultLocalModel(); err == nil && found != "" {
		state.HasLocalModel = true
	}
	for _, job := range s.jobs.list() {
		if (job.Kind == "model" || job.Kind == "llm") &&
			(job.State == JobQueued || job.State == JobRunning) {
			state.Installing = job.ID
		}
	}

	s.judge(&state, settings)
	// Ready means a short could be made now: the speech model is here, and
	// the choice that finds clips stands ready. Judged apart from the
	// choice, Ready said yes for a model chosen and not downloaded yet
	// while another was, though a search cannot start until it is.
	state.Ready = state.HasSpeech && state.canPlan()
	state.NeedsSetup = state.needsSetup()
	return state
}

// needsSetup says whether the app opens on its setup: until the one
// question is answered, while no speech model is here, and while the
// local way is chosen with no model on the machine. It asks less than
// Ready does: a key gone missing or a llama-server not found leaves the
// app on the workspace, and the settings say how that choice stands.
func (state *SetupState) needsSetup() bool {
	return !state.Chosen || !state.HasSpeech || (state.Planner == "local" && !state.HasLocalModel)
}

// canPlan says whether the choice of what finds clips can find them now,
// by how it stands, see judge. Without a choice the app does not guess
// on the customer's behalf. A model named by hand that is no model of the
// list stands by its check, and by llama-server, which runs it.
func (state *SetupState) canPlan() bool {
	switch {
	case !state.Chosen:
		return false
	case state.Planner == "api":
		return state.CloudStanding[state.Provider].State == standingOK
	case state.Planner == "local":
		if i := slices.IndexFunc(state.Language, func(m LanguageModelView) bool { return m.InUse }); i >= 0 {
			return state.Language[i].Standing.State == standingOK
		}
		return state.checks.language.OK && state.HasServer
	}
	return false
}

// judge says how each choice of model stands, see Standing.
func (s *FrameFairy) judge(state *SetupState, settings Settings) {
	opts := settings.options()
	listed := opts
	listed.ASRModel = ""
	state.checks = choiceChecks{language: languageCheck(opts), speech: speechCheck(opts), listed: speechCheck(listed),
		named: settings.ASRModel != ""}
	state.judge()
}

// choiceChecks are what the standings of a setup are judged from beside
// the models it lists: the checks of the language model and the speech
// model in use, the speech model's with no folder named, and whether its
// folder is named by hand.
type choiceChecks struct {
	language, speech Check
	// listed is the speech model's check with no folder named, the
	// model the list picks.
	listed Check
	named  bool
}

// judge says how each choice of the setup stands, from the models it
// lists, its keys, whether llama-server is here and its checks. A setup
// changed after it was judged is judged again with it.
func (state *SetupState) judge() {
	state.CloudStanding = map[string]Standing{}
	for _, p := range state.Providers {
		state.CloudStanding[p.Name] = cloudStanding(state.Keys[p.Name] != "")
	}
	for i, m := range state.Language {
		state.Language[i].Standing = hereStanding(m.Installed, m.InUse, state.checks.language, state.HasServer)
	}
	inUse := slices.IndexFunc(state.Speech, func(m SpeechModelView) bool { return m.Installed })
	if inUse < 0 && len(state.Speech) > 0 {
		inUse = 0
	}
	for i := range state.Speech {
		state.Speech[i].InUse = i == inUse
		// The one in use stands by its check, another by being here, the
		// way a language model does, see hereStanding.
		check := Check{OK: true}
		if i == inUse {
			check = state.checks.listed
		}
		state.Speech[i].Standing = speechStanding(check, false, state.Speech[i].Installed)
	}
	if inUse >= 0 {
		state.Speaking = speechStanding(state.checks.speech, state.checks.named, state.Speech[inUse].Installed)
	}
}

// InstallSpeechModel fetches a model and unpacks it, as a job, so it wears
// the same beam and the same fill as every other piece of work and can be
// cancelled the same way.
func (s *FrameFairy) InstallSpeechModel(name string) Job {
	model, ok := engine.SpeechModelByName(name)
	if !ok {
		return s.jobs.refuse("", "model", "Speech model", "there is no speech model called "+name)
	}
	if model.Installed(engine.ModelsDir()) {
		return s.jobs.refuse("", "model", model.Title, model.Title+" is already installed")
	}
	// One at a time. Two installs would write over each other's unpacking
	// folder, and the interface can ask twice by being opened twice.
	return s.jobs.addOnce("", "model", model.Title,
		func(ctx context.Context, p *engine.Project) (string, error) {
			defer s.modelsMade()
			install := s.installSpeech
			if install == nil {
				install = (*engine.Machine).InstallSpeechModel
			}
			if err := install(p.Engine().Machine, ctx, p.Log(), model, engine.ModelsDir()); err != nil {
				return "", err
			}
			// The model just installed is kept loaded, the way the
			// language model is.
			s.keeping.ask()
			return "", nil
		})
}

// InstallLanguageModel fetches a model that can find clips, as a job, the
// same as the speech model and with the same beam and fill.
//
// It runs on the work lane rather than the transcribe lane, because it is
// what finding clips needs: a search queued behind it then waits for the
// model instead of failing on it, and a transcription carries on in the
// other lane meanwhile.
//
// A model the machine cannot hold is still installable. Saying no on
// somebody's behalf is not this app's job, and a machine's memory can be
// read wrong: what the interface does is say what it thinks before the
// download rather than refuse after it.
func (s *FrameFairy) InstallLanguageModel(name string) Job {
	model, ok := engine.LanguageModelByName(name)
	if !ok {
		return s.jobs.refuse("", "llm", "Language model", "there is no language model called "+name)
	}
	if model.Installed(engine.ModelsDir()) {
		return s.jobs.refuse("", "llm", model.Title, model.Title+" is already installed")
	}
	// The model in use before this one arrives stays in use. With none
	// named, one model on the machine is the one in use by being the only
	// one, and a second arriving would take that away without a word: the
	// engine will not guess between two, so every search after the
	// download would fail. Naming the one that was in use keeps things as
	// they were, and Use is how the new one takes over.
	before := modelInUse(s.store.Settings())
	// One at a time, however often it is asked for.
	return s.jobs.addOnce("", "llm", model.Title,
		func(ctx context.Context, p *engine.Project) (string, error) {
			defer s.modelsMade()
			install := s.installLanguage
			if install == nil {
				install = (*engine.Machine).InstallLanguageModel
			}
			if err := install(p.Engine().Machine, ctx, p.Log(), model, engine.ModelsDir()); err != nil {
				return "", err
			}
			// The only model there is may be the one in use now.
			defer s.keeping.ask()
			return "", s.keepInUse(before)
		})
}

// keepInUse names the model that was in use before an install, when the
// settings name none, so the install does not leave two models and no
// choice between them.
func (s *FrameFairy) keepInUse(before string) error {
	if before == "" {
		return nil
	}
	return s.store.UpdateSettings(func(set *Settings) {
		if set.LLMModel == "" {
			set.LLMModel = filepath.Join(engine.ModelsDir(), before)
		}
	})
}

// OpenKeysPage opens the page where a company makes keys, in the browser.
// Only the address written for that company is ever opened, never one the
// interface names.
func (s *FrameFairy) OpenKeysPage(provider string) error {
	p, ok := engine.ProviderNamed(provider)
	if !ok || p.KeysPage == "" {
		return fmt.Errorf("there is no provider called %s", provider)
	}
	if s.app == nil {
		return errors.New("there is no app to open it from")
	}
	return s.app.Browser.OpenURL(p.KeysPage)
}

// SaveAPIKey puts a provider's key in the macOS keychain, which is the only
// place the app ever keeps one. An app opened from Finder has no shell
// environment, so the variable the command line reads is never set, and
// until now there was no way to give the app a key except a terminal
// command in an error message. Each provider's key is kept apart, so
// trying one never costs the other.
//
// An empty key removes the stored one rather than saving nothing.
func (s *FrameFairy) SaveAPIKey(provider, key string) error {
	p, ok := engine.ProviderNamed(provider)
	if !ok {
		return fmt.Errorf("there is no provider called %s", provider)
	}
	if err := s.languageLocked(); err != nil {
		return err
	}
	if err := s.store.machine.VerifyAPIKey(context.Background(), p, key); err != nil {
		return err
	}
	return s.store.machine.StoreAPIKey(p, key)
}

// ChooseCloudModel names the model in the cloud clips are found with, and
// with it the company, whose key is then the one that counts. Any model a
// company has can be named, not only the ones the app offers by name, so
// only what could never be a model's name is refused.
func (s *FrameFairy) ChooseCloudModel(model string) error {
	model = strings.TrimSpace(model)
	if model == "" || len(model) > 100 || strings.ContainsAny(model, " \t\r\n/\\\"") {
		return fmt.Errorf("%q is not the name of a model", model)
	}
	locked := s.languageLocked()
	var refused error
	err := s.store.UpdateSettings(func(set *Settings) {
		if set.APIModel != model && locked != nil {
			refused = locked
			return
		}
		set.APIModel = model
	})
	if refused != nil {
		return refused
	}
	return err
}

// ChoosePlanner records the answer to the one question, so the app knows
// the settings are a decision rather than a default and stops asking.
func (s *FrameFairy) ChoosePlanner(planner string) error {
	if planner != "api" && planner != "local" {
		return os.ErrInvalid
	}
	locked := s.languageLocked()
	var refused error
	err := s.store.UpdateSettings(func(set *Settings) {
		if set.Planner != planner && locked != nil {
			refused = locked
			return
		}
		set.Planner = planner
		set.Chosen = true
	})
	if refused != nil {
		return refused
	}
	return err
}

// modelInUse is the file name of the model a search runs on: the one named
// in the settings, or with none named the only one there is. Empty when
// there is none, or several and none named, which is a search that fails
// until one is chosen.
func modelInUse(settings Settings) string {
	if settings.LLMModel != "" {
		return filepath.Base(settings.LLMModel)
	}
	found, err := engine.DefaultLocalModel()
	if err != nil || found == "" {
		return ""
	}
	return filepath.Base(found)
}

// UseLanguageModel makes a model the one clips are found with, and says
// the path it is found at, so the settings on screen can show it without
// being read again over whatever else was being typed there.
//
// It does not have to be downloaded yet. Choosing a model chooses it: the
// settings name it, the check says it is not here, and a search cannot
// start until it is. Keeping the model before it in use meanwhile made the
// list say one model while the searches ran on another. The download is a
// step of its own, and when it ends the model is already the one named.
//
// Two models on the machine and none named is a search that cannot start,
// because the engine will not guess which one was meant. Installing a
// second model to try it is exactly how that happens, so choosing between
// them is one click on the model rather than a path typed into a field.
func (s *FrameFairy) UseLanguageModel(name string) (string, error) {
	model, ok := engine.LanguageModelByName(name)
	if !ok {
		return "", fmt.Errorf("there is no language model called %s", name)
	}
	path := filepath.Join(engine.ModelsDir(), model.Name)
	locked := s.languageLocked()
	var refused error
	err := s.store.UpdateSettings(func(set *Settings) {
		if set.LLMModel != path && locked != nil {
			refused = locked
			return
		}
		set.LLMModel = path
	})
	if refused != nil {
		return "", refused
	}
	return path, err
}

// A search hears the episode with the speech model and then finds clips
// with the language model, and a clip made by hand hears too. What they
// use stays as it is until they are done, from the hearing on: the
// settings are read again when the finding begins, so a model chosen in
// between would be the one the search found with, and a model removed is
// a file gone from under it. So while one runs, choosing another model,
// another way of finding clips or another key, and removing a model, is
// refused. The settings show the same before they ask, see Settings.svelte.
var (
	errSearching = errors.New("a search is using it. It can be changed once the search is done")
	errHearing   = errors.New("a video is being transcribed with it. It can be removed once that is done")
)

// What a job may hold, see Job.Holds: the language model and the way of
// finding clips with it, and the speech model.
const (
	holdsLanguage = "language"
	holdsSpeech   = "speech"
)

// holdsOf is what a job of this kind holds while it waits or runs. A
// search holds both: it hears, then finds. A clip made by hand and the
// whole video being transcribed only hear, so they hold the speech model
// and nothing else.
func holdsOf(kind string) []string {
	switch kind {
	case engine.JobSearch:
		return []string{holdsLanguage, holdsSpeech}
	case engine.JobClip, engine.JobTranscribe:
		return []string{holdsSpeech}
	}
	return nil
}

// languageLocked says why what finds clips may not change now, or nil.
func (s *FrameFairy) languageLocked() error {
	if s.held(holdsLanguage) {
		return errSearching
	}
	return nil
}

// speechLocked says why the speech model may not change now, or nil.
func (s *FrameFairy) speechLocked() error {
	if s.held(holdsSpeech) {
		return errHearing
	}
	return nil
}

// busyWith says whether a job of one of these kinds is waiting or running.
func (s *FrameFairy) busyWith(kinds ...string) bool {
	for _, job := range s.jobs.list() {
		if (job.State == JobQueued || job.State == JobRunning) && slices.Contains(kinds, job.Kind) {
			return true
		}
	}
	return false
}

// held says whether a job that waits or runs holds this.
func (s *FrameFairy) held(what string) bool {
	for _, job := range s.jobs.list() {
		if (job.State == JobQueued || job.State == JobRunning) && slices.Contains(job.Holds, what) {
			return true
		}
	}
	return false
}

// RemoveLanguageModel takes a model off the machine, to give its room back.
// Not while one is being installed or clips are being found, because
// either may be reading the very file. If it was the one named in the
// settings, the settings no longer name it: a model that is not there is
// nothing to point at.
func (s *FrameFairy) RemoveLanguageModel(name string) error {
	model, ok := engine.LanguageModelByName(name)
	if !ok {
		return fmt.Errorf("there is no language model called %s", name)
	}
	if s.busyWith("llm") {
		return fmt.Errorf("a model is being installed. Remove %s once that is done", model.Title)
	}
	// The guard asked for jobs of a kind called plan, which no job has
	// been since the jobs became steps, so a model in use was taken off
	// the machine under a running search.
	if err := s.languageLocked(); err != nil {
		return err
	}
	// The model kept loaded maps its file, which Windows would then not
	// let go of. It is given up first, and the settings changed below
	// have the model that is left kept again.
	s.store.machine.KeepNone()
	if err := engine.RemoveLanguageModel(model, engine.ModelsDir()); err != nil {
		s.keeping.ask()
		return err
	}
	return s.store.UpdateSettings(func(set *Settings) {
		if set.LLMModel != "" && filepath.Base(set.LLMModel) == model.Name {
			set.LLMModel = ""
		}
	})
}

// RemoveSpeechModel takes a speech model off the machine. Not while one is
// being installed or an episode is being transcribed. Without one, the app
// asks for it again the next time it starts, because nothing can be made
// without it.
func (s *FrameFairy) RemoveSpeechModel(name string) error {
	model, ok := engine.SpeechModelByName(name)
	if !ok {
		return fmt.Errorf("there is no speech model called %s", name)
	}
	if s.busyWith("model") {
		return fmt.Errorf("a model is being installed. Remove %s once that is done", model.Title)
	}
	// The guard asked for a kind called transcribe, which no job has any
	// more.
	if err := s.speechLocked(); err != nil {
		return err
	}
	// The model kept loaded holds its files open, the way the language
	// model's server maps its file. It is given up first, and the model
	// that is left kept again.
	s.store.machine.KeepNoSpeech()
	defer s.keeping.ask()
	return engine.RemoveSpeechModel(model, engine.ModelsDir())
}

// Check is one line of the setup check.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
	// For a tool the app carries: the version it says it is, where it is,
	// and its SHA-256, read again every time the check runs. "There is an
	// ffmpeg" said nothing about which one, see toolCheck.
	Version string `json:"version,omitempty"`
	Path    string `json:"path,omitempty"`
	SHA256  string `json:"sha256,omitempty"`
}

// toolCheck is what the settings say about a tool the app carries. Each
// look reads the file again and compares it with the SHA-256 built into
// the app, so a file changed since it last ran is seen here, not only
// when it is next refused.
func toolCheck(ctx context.Context, tools *tool.Finder, env, name string) Check {
	s := tools.Inspect(ctx, env, name)
	c := Check{Name: name, Version: s.Version, Path: s.Path, SHA256: s.SHA256}
	switch {
	case s.Err != nil:
		c.Detail = s.Err.Error()
	case s.Named:
		c.OK, c.Detail = true, "Named in "+env+", so it runs as named and is not checked."
	default:
		c.OK, c.Detail = true, "The one this app was built with: its SHA-256 matches the one built in."
	}
	return c
}

// CheckSetup looks for the tools and models the engine needs.
func (s *FrameFairy) CheckSetup(ctx context.Context) []Check {
	set := s.store.Settings()
	opts := set.options()
	var out []Check

	e := engine.NewEngine(engineLog("setup", ""), s.store.machine)
	ff := toolCheck(ctx, e.Tools, "FRAMEFAIRY_FFMPEG", "ffmpeg")
	probe := toolCheck(ctx, e.Tools, "FRAMEFAIRY_FFPROBE", "ffprobe")
	// The file is right and it has to work too: an encoder this machine
	// can use and the captions filter.
	if ff.OK && probe.OK {
		if err := e.Preflight(ctx); err != nil {
			ff.OK, ff.Detail = false, err.Error()
		}
	}
	out = append(out, ff, probe)

	out = append(out, fontsCheck(s.store.machine.Fonts.Counts()))

	out = append(out, speechCheck(opts))

	if opts.Planner == "api" {
		// The key of whichever company the model in the settings belongs to.
		p := engine.ProviderFor(opts.Model)
		key := Check{Name: p.Title + " API key"}
		if err := s.store.machine.CheckAPIKey(p); err != nil {
			key.Detail = err.Error()
		} else {
			key.OK, key.Detail = true, "found in the "+s.store.machine.KeySource(p)
		}
		return append(out, key)
	}

	out = append(out, toolCheck(ctx, s.store.machine.Tools, "FRAMEFAIRY_LLAMA_SERVER", "llama-server"))
	return append(out, languageCheck(opts))
}

// speechCheck says whether the speech model is where the settings say
// it is, or in the models folder when they name none.
func speechCheck(opts engine.Options) Check {
	dir := opts.ASRModel
	if dir == "" {
		dir = engine.DefaultModelDir()
	}
	speech := Check{Name: "Speech model", Detail: dir}
	speech.OK = engine.SpeechModelReady(dir)
	if !speech.OK {
		speech.Detail = "not found in " + dir
	}
	return speech
}

// fontsCheck says how many faces captions can be written in. Nothing to
// install: the faces inside the program are written out next to the
// captions before every render, and the machine's own are read where they
// are. The names are the font list's beside the captions, one line here
// and never a wall of a few hundred, which is what Tim saw, 2026-10-27.
func fontsCheck(bundled, machine int) Check {
	return Check{Name: "Caption fonts", OK: true,
		Detail: fmt.Sprintf("%d built in, %d from this machine", bundled, machine)}
}

// languageCheck says whether the local model that finds clips is ready,
// from the settings and the models folder alone, so a test of which model
// is in use runs none of the programs the checks above run, issue #518.
func languageCheck(opts engine.Options) Check {
	lm := Check{Name: "Language model"}
	model := opts.LLMModel
	// Said in the app's own words: the engine's are for the command line,
	// and a flag to pass means nothing to somebody using the app.
	if model == "" {
		switch found := engine.LocalModelFiles(engine.ModelsDir()); len(found) {
		case 0:
			lm.Detail = "None is installed. Download one under Clip model, or use a model in the cloud."
		case 1:
			model = found[0]
		default:
			lm.Detail = fmt.Sprintf("%d are installed and none is in use. Choose the one to find "+
				"clips with under Clip model.", len(found))
		}
	}
	if model != "" {
		lm.OK = fileio.IsFile(afero.NewOsFs(), model)
		lm.Detail = model
		// Chosen and not fetched yet, which is a step still to take rather
		// than a file gone missing.
		if known, ok := engine.LanguageModelByName(filepath.Base(model)); !lm.OK && ok {
			lm.Detail = known.Title + " is not downloaded yet."
		}
	}
	return lm
}
