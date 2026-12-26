// Command app is the desktop app for framefairy. It drives the same engine as the
// command line.
package main

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"net/http"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"framefairy/engine"
	"framefairy/engine/runlog"
	"framefairy/notices"
	"framefairy/updates"
)

// dist/app/ holds the interface that make builds from frontend/. It is not
// in the repository. dist/.keep is, so this compiles before the first build.
// dist/licences.json is the licence of every Go module and interface
// package the app is built with, which make has notices/gen write through
// go generate, from the top of the repository, where it reads go.mod and
// the interface. Run through go generate, the release tool sees that the
// app is built with it, see cmd/framefairy-release/reach.go.
//
//go:generate go -C ../.. run ./notices/gen -built cmd/framefairy-app/dist/licences.json
//go:embed all:dist
var dist embed.FS

// interfaceHandler serves the built interface, or a page that says how to
// build it.
func interfaceHandler() http.Handler {
	built, err := fs.Sub(dist, "dist/app")
	if err == nil {
		if _, err = fs.Stat(built, "index.html"); err == nil {
			return application.AssetFileServerFS(built)
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, notBuiltPage)
	})
}

const notBuiltPage = `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><title>Frame Fairy</title>
<style>body{font-family:-apple-system,system-ui,sans-serif;background:#16171a;color:#ebe8e3;
margin:0;display:grid;place-items:center;height:100vh}main{max-width:32rem;padding:2rem}
code{background:#262930;padding:2px 6px;border-radius:4px}</style></head>
<body><main><h1>The interface is not built</h1>
<p>This program was built without its interface. Build it with <code>make</code> from the
top of the repository, which builds the interface first, then start <code>bin/framefairy-app</code>.</p>
</main></body></html>`

func main() {
	// Started by the build before, to see that the system loads this
	// program and every library it links, before it goes in, see
	// trial.go. Getting here is all it asks.
	if os.Getenv(envLoadCheck) == "1" {
		os.Exit(0)
	}
	// Started again to put a new build in place once the app has quit,
	// on quit and on Relaunch, see install.go.
	installIfAsked()
	// One copy at a time from here on, before anything in the app's folder
	// is read or written, see running.go. One opened while a build went in
	// opens that build and ends.
	calls := called()
	program, _ := os.Executable()
	stayed := inPlace(program)
	lock, lockErr := onlyCopy(appFolder(), func(pid int) bool { return gone(pid, installGrace) })
	if errors.Is(lockErr, errHeld) {
		leaveToTheFirst(appFolder())
	}
	theLog.started()
	if lockErr != nil {
		// A disk that takes no lock keeps nobody from the app.
		theLog.line(zerolog.WarnLevel, "app").Err(lockErr).Msg("the app's folder could not be locked, so a second copy could open on it")
	}
	if app := runningApp(); app != "" && !stayed() && openInstead(lock, app, launchApp) {
		os.Exit(0)
	}
	go func() {
		for range calls {
			comeForward()
		}
	}()
	// A build on trial counts its start, and one that did not say it
	// started twice puts the build before back and ends here, before it
	// reads the app's files, see trial.go.
	if undoIfUnstarted(lock) {
		os.Exit(0)
	}
	st := appStore()
	// The fonts installed on the Mac are offered for captions beside ours,
	// see appStore. Their folders are read once now, so the Font list
	// opens at once.
	go st.machine.Fonts.Refresh()

	var app *application.App
	svc := &FrameFairy{store: st, lock: lock, keeping: newKeeping()}
	// The model is kept loaded while the app is open, and kept again
	// when the settings change it or a search ends, see keep.go. It is
	// first loaded once a server the last run left behind is stopped,
	// below.
	st.changed = svc.keeping.ask
	svc.newReport()
	// What the Go side tells the window goes through Wails' events, once
	// the app is made, see events.go.
	svc.tellWindow(emitterFunc(func(name string, data ...any) bool {
		return app != nil && app.Event.Emit(name, data...)
	}))
	// The log as Settings shows it, while Settings is open, as lines are
	// written, about once a second at most. See watch in applog.go.
	go theLog.watch(func(st LogStatus) { appLogEvent.to(svc.tell, st) },
		func() <-chan time.Time { return time.After(time.Second) })
	// What changes in the folders of the videos, whoever changed it, is
	// looked at as it happens, see reconcile.go. It comes once every field
	// it can reach is set, since the watch hands a change on from a
	// goroutine of its own from the first look on. The first look at every
	// video waits until the app's window is made, see lookFirst, and every
	// call that names a video waits for it.
	st.looked = make(chan struct{})
	svc.watchTheDisk()
	// Nothing the app started outlives it: a model loaded or still loading
	// is stopped and no other is loaded, and the jobs are stopped, and with
	// them any ffmpeg they run. On macOS app.Run never returns: Cmd+Q ends
	// the process from inside Cocoa once the shutdown hooks have run, so
	// this has to be one of them. Code after app.Run only runs on the other
	// systems, and left a llama-server behind on every Mac that quit during
	// a search.
	quit := sync.OnceFunc(func() { svc.closeDown() })
	// What Cmd+Q does, see quit.go. The hook above stays for whatever
	// ends the app without asking, a signal from the terminal among them.
	leave := &leaving{
		asked: func() bool { return svc.updates.relaunchingNow() },
		say:   func(what string) { quitEvent.to(svc.tell, what) },
		stop:  quit,
		quit:  func() { app.Quit() },
	}

	app = application.New(application.Options{
		Name:        "Frame Fairy",
		Description: "Turns a long video into vertical shorts",
		Services:    []application.Service{application.NewService(svc)},
		Assets: application.AssetOptions{
			Handler: interfaceHandler(),
			Middleware: func(next http.Handler) http.Handler {
				return probeMiddleware(mediaMiddleware(svc))(reportMiddleware(svc.report)(next))
			},
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		OnShutdown: quit,
		ShouldQuit: leave.shouldQuit,
		// What Wails says goes into the app's log. Its debug lines are one
		// for every request the window makes, which the log has its own
		// lines for, see logged.
		Logger: theLog.slog("wails", zerolog.InfoLevel),
		// A panic Wails catches, in a window's event, an event of the app
		// or a call from the window, goes into the app's log and the app
		// goes on. Without a handler of ours Wails ends the app, issue
		// #604. The window's requests for frames, sound and fonts Wails
		// does not recover, see mediaMiddleware.
		PanicHandler: wailsPanicked,
	})
	svc.app = app
	svc.leave = leave
	// Only once Wails is up, as it always was: Relaunch went through
	// Wails' helper, which put the build in place inside application.New.
	// It now goes through installIfAsked like a quit, see trial.go, which
	// never gets here either.
	go func() {
		now := time.Now()
		tidyUpdates(os.TempDir(), now)
		if exe, err := os.Executable(); err == nil {
			tidyUpdates(stagingFolder(exe), now)
		}
	}()
	// A framefairy:// link, from a browser, a mail or any other app, when
	// the app is started by it and when it is already running.
	app.Event.OnApplicationEvent(events.Common.ApplicationLaunchedWithUrl, func(e *application.ApplicationEvent) {
		probeLink()
		svc.openedWith(e.Context().URL())
	})
	svc.updates = newUpdating(app.Updater, app.Quit, st, svc.jobs.closeIfIdle, func(u UpdateState) {
		updatesEvent.to(svc.tell, u)
	})
	app.Menu.Set(appMenu(app, svc.tell, func() {
		svc.updates.pressCheck()
		go svc.updates.checkNow()
		showUpdatesEvent.to(svc.tell)
	}))
	// The commit of the build on the Updates page is a link, so a right
	// click on it offers what a right click on a link offers in Safari.
	// It is drawn as a button, and without this the webview would offer
	// nothing a link needs.
	if commit := updates.CommitURL(buildCommit); commit != "" {
		link := app.ContextMenu.New()
		link.Add("Open Link").OnClick(func(*application.Context) { _ = svc.OpenCommit() })
		link.Add("Copy Link").OnClick(func(*application.Context) { app.Clipboard.SetText(commit) })
		app.ContextMenu.Add("commit", link)
	}

	svc.window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             mainWindow,
		Title:            "Frame Fairy",
		Width:            1280,
		Height:           820,
		MinWidth:         960,
		MinHeight:        640,
		BackgroundColour: behindThePage(),
		URL:              "/",
		Mac:              macWindow(),
		// A video dropped anywhere on the app is added, the way Add adds
		// one. The window marks where a drop lands, the whole app once
		// the setup is done, see App.svelte, and says what came of it.
		EnableFileDrop: true,
	})
	svc.window.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		files := e.Context().DroppedFiles()
		// Deciding whether a picture can be decoded takes a moment for
		// each video, which is not the window's to wait on.
		go func() { droppedEvent.to(svc.tell, svc.dropFiles(files)) }()
	})
	svc.chrome = watchChrome(svc.tell, svc.window, "app")
	freeRefresh(svc.window)
	keepDrawing(svc.window)
	darkBehind(svc.window, "app")
	watchSight(svc.window)
	// Only in the build the checks from outside the app use, see
	// probe_outside.go.
	startProbe(svc)
	svc.window.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		leave.closing()
		svc.report.closeWindow("app")
	})
	svc.report.make = func(closed func()) (front, shut func()) {
		return openReportWindow(app, svc.window, svc.report, closed, func(w *application.WebviewWindow) {
			svc.reportChrome.Store(watchChrome(svc.tell, w, "report"))
		})
	}

	// The first look at the library runs beside the window being made and
	// its page loading, and the calls that name a video wait for it.
	go svc.lookFirst()

	// A llama-server the last run left behind, because it crashed or was
	// killed, is stopped before this run loads a model of its own.
	if st.machine.StopLeftoverServer() {
		theLog.line(zerolog.InfoLevel, "model").Msg("stopped a llama-server the last run of the app left behind")
	}
	go svc.keeping.run(st)
	svc.keeping.ask()
	svc.updates.start()
	err := app.Run()
	quit()
	if err != nil {
		theLog.line(zerolog.ErrorLevel, "app").Err(err).Msg("the app stopped")
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// mediaMiddleware serves the captions' faces and the frames and sound of
// an episode, see previews. Nothing serves the bytes of a file to the
// page: the video preview reads nothing of the file itself, see
// docs/VIDEO-PREVIEW.md, step 5. Only files that belong to an episode in
// the library are decoded.
func mediaMiddleware(s *FrameFairy) application.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Wails serves each request on a goroutine of its own with no
			// recover, and a frame, a sound, a caption or a font is our
			// code over a video or a word nobody checked. A panic in one
			// ended the whole app. Now it fails that request, issue #604.
			// Once the answer for frames or sound has begun, its status is
			// gone and the reason would be read as frames or sound, so it
			// is cut short instead, issue #859. Wails cannot fail an answer
			// that began, and a panic passed on, even http.ErrAbortHandler,
			// would end the app. Only those answers are written a piece at
			// a time, and the log records them already, see logged: a font
			// is written whole, and Wails recovers the window's calls before
			// they answer.
			var rec *recorded
			if strings.HasPrefix(r.URL.Path, "/frames/") {
				rec = &recorded{ResponseWriter: w}
			}
			defer func() {
				if caught := recover(); caught != nil {
					line := theLog.line(zerolog.ErrorLevel, "files").Str("path", r.URL.Path).Str("stack", string(debug.Stack()))
					if rec != nil && rec.status != 0 {
						line.Int("status", rec.status).Int64("bytes", rec.bytes).
							Msgf("the window's request stopped unexpectedly, its answer cut short: %v", caught)
						return
					}
					line.Msgf("the window's request stopped unexpectedly: %v", caught)
					http.Error(w, fmt.Sprintf("the request stopped unexpectedly: %v", caught), http.StatusInternalServerError)
				}
			}()
			if r.URL.Path == "/font" {
				// The interface writes the word being typed in the same face
				// as the render: one built into the program, or the copy of
				// one installed on the machine. Only a face of that list is
				// served, found by its name, never by a path.
				data, ok := s.store.machine.Fonts.Bytes(r.URL.Query().Get("name"))
				if !ok {
					http.NotFound(w, r)
					return
				}
				kind := "font/ttf"
				if bytes.HasPrefix(data, []byte("OTTO")) {
					kind = "font/otf"
				}
				w.Header().Set("Content-Type", kind)
				w.Header().Set("Cache-Control", "max-age=86400")
				_, _ = w.Write(data)
				return
			}
			if r.URL.Path == picturePath {
				s.servePicture(w, r)
				return
			}
			if rec != nil {
				logged(rec, r, s.serveFrames)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// notInLibrary is what a call is told when it names a file that does not
// belong to an episode in the library. The interface only ever names files
// it was given, so this is the last line rather than the first.
const notInLibrary = "this file does not belong to a video in the library"

// errNotInLibrary is notInLibrary as the error a call returns. It says
// what happened, where os.ErrNotExist said "file does not exist" about a
// file that may well exist, and it is still a file that does not exist to
// errors.Is, so nothing that asks that way changes.
var errNotInLibrary error = libraryError{}

type libraryError struct{}

func (libraryError) Error() string { return notInLibrary }

func (libraryError) Is(target error) bool { return target == fs.ErrNotExist }

// FrameFairy is everything the interface can ask for.
type FrameFairy struct {
	app *application.App
	// What the window is told through, see tellWindow.
	tell emitter
	// The app's only window, kept so the bar can ask macOS where it put
	// the title bar and its buttons, and the watch that follows them.
	window *application.WebviewWindow
	chrome *chromeWatch
	// The same for the report window, the one made last, see bugs.go.
	reportChrome atomic.Pointer[chromeWatch]
	store        *store
	jobs         *queue
	// The loudness of each episode, measured from the moment it is
	// added, which is the waveform, see levels.go.
	levels *measuring
	// news sends a video's state to the window as its work goes on, see
	// videostate.go.
	news *videoNews
	// watch hears what changes in the folders of the videos in the
	// library, whoever changed it, and hands it to reconcile, see
	// watch.go. reconciling keeps reconcile to one at a time, and away
	// from a Remove that is deleting a video's folder, so the app's own
	// deletion is never taken for one made outside it.
	watch       *watching
	reconciling sync.Mutex
	// setupNews sends what the setup and the settings show of the
	// models to the window when the models folder changed outside the
	// app, see reconcile.go, and setupSent is what it sent last, kept
	// under reconciling.
	setupNews func(SetupState)
	setupSent *SetupState
	// The lock on the app's folder, held until the app has ended, see
	// running.go. nil in a test.
	lock *folderLock
	// Finding and installing a newer build of the app, see updates.go.
	updates *updating
	// What Cmd+Q does, see quit.go.
	leave *leaving
	// The recording of a dictation, see listen.go.
	listening listening
	// The report window and the draft of a report, see bugs.go.
	report *reporting
	// The local model kept loaded while the app is open, see keep.go.
	keeping *keeping
	mu      sync.Mutex
	// toldOld is the videos whose old corrections.json was looked for, so
	// it is looked for and said once, see oldCorrections.
	toldOld sync.Map
	// histories are the undo and redo of each episode, see history.go.
	histories map[string]*history
	// clearing counts the clearLetGo calls under way. Wait returns once
	// every one started has returned, whether it deleted what was written
	// back or gave up, see clearLetGo.
	clearing sync.WaitGroup
	// quitting is set under clearMu once the app is on its way out, see
	// stopAll. From then on a video let go is cleared where it is let go,
	// since no clearLetGo may start on clearing while it is waited for.
	clearMu  sync.Mutex
	quitting bool
	// link is what became of the last framefairy:// link, waiting for
	// the settings, see licence.go.
	link *LicenceLink
	// probes are what each video was probed as last, unprobed the videos
	// that could not be read lately, and previews the streams of the video
	// preview, see probe, lookOf and serveFrames.
	probes   probed
	unprobed failedProbes
	previews previews
	// probeVideo stands in for ffprobe in tests, see probe.
	probeVideo func(ctx context.Context, path string) (engine.SourceInfo, error)
	// licences stands in for the keychain of the app's machine in tests,
	// see keys.
	licences keychain
	// reportFolder is where a report is put, the Desktop when it is
	// empty, and showReport how it is shown, in Finder when it is empty,
	// see ReportProblem. A test hands in its own.
	reportFolder func() string
	showReport   func(path string) error
	// installSpeech and installLanguage install a model through the
	// machine's network when they are empty, see InstallSpeechModel. The
	// bridge a walk drives hands in its own, so a walk never downloads a
	// model.
	installSpeech   func(m *engine.Machine, ctx context.Context, log *runlog.Log, model engine.SpeechModel, dir string) error
	installLanguage func(m *engine.Machine, ctx context.Context, log *runlog.Log, model engine.LanguageModel, dir string) error
	// connecting is the sign-in of an account under way, see accounts.go.
	connecting connecting
	// uploads is when the next short is due, see uploads.go, and pictures
	// the pictures of shorts on their days, see uploaddays.go.
	uploads  uploading
	pictures pictures
	// browser stands in for the person's browser in tests, see browse.
	browser func(address string) error
	// clipboard stands in for the system's in tests, see copyText.
	clipboard func(string) bool
	// saveBox stands in for the system's save box in tests, see saveAs.
	saveBox func(name string) (string, error)
	// frameLate, when set, says a video's first frame is late, and Add
	// takes the video without it then as well as after firstFrameWait of
	// the clock, see undecodable. A test sets it, so it waits for no
	// limit of the clock.
	frameLate <-chan struct{}
	// whenChecked, when set, is told of each video just added whose picture
	// is there, before its transcription starts, see checkAdded. A test
	// presses Search there, the way a person can the moment the video is
	// in, so the search it is about goes first by its own order and not
	// by how quickly the speech stand-in got to the video.
	whenChecked func(video string)
	// firstAnswered, when set, is told once the first look at the
	// library has answered the window, before it sets the watch, see
	// lookFirst. A test makes a call of the window there, so it comes
	// before the watch is set by its own order and not by chance.
	firstAnswered func()
	// checking holds each video just added whose picture is still being
	// checked, see addEpisodes and stopCheck.
	checkMu  sync.Mutex
	checking map[string]*check
	// naming is held while a clip made by hand is given its id and queued,
	// so two pressed at once never take the same one, see makeClip.
	naming sync.Mutex
	// now is the time of day an edit is timed by, time.Now unless a test
	// hands in a clock it moves, see clock.
	now func() time.Time
}

// clock is the time of day, from now when a test handed one in.
func (s *FrameFairy) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// Updates says which build is running, which channel it follows and how far
// a newer build has come. See docs/UPDATES.md.
// Asking also reads the channel list, at most once a minute, so the
// settings can offer the channels before the app has looked by itself.
func (s *FrameFairy) Updates() UpdateState {
	s.updates.saidStarted()
	go s.updates.refreshList()
	return s.updates.State()
}

// FollowChannel picks the channel to update from, main or a pull request,
// looks at once, and answers with where updates stand for it.
func (s *FrameFairy) FollowChannel(channel string) (UpdateState, error) {
	if err := s.updates.Follow(channel); err != nil {
		return UpdateState{}, err
	}
	return s.updates.State(), nil
}

// SetUpdateMode picks how a newer build comes, downloaded from GitHub or
// built on this Mac, looks at once that way, and answers with where updates
// stand. See building.go.
func (s *FrameFairy) SetUpdateMode(mode UpdateMode) (UpdateState, error) {
	if err := s.updates.SetMode(mode); err != nil {
		return UpdateState{}, err
	}
	return s.updates.State(), nil
}

// CheckForUpdates reads the channel list again and looks for a newer build
// now, and downloads or builds it. It answers at once with a check under
// way.
func (s *FrameFairy) CheckForUpdates() UpdateState {
	s.updates.pressCheck()
	go s.updates.checkNow()
	return s.updates.State()
}

// OpenCommit opens the commit the running build was made from, on
// GitHub, in the browser. Only that commit, never one the interface names.
func (s *FrameFairy) OpenCommit() error {
	u := updates.CommitURL(buildCommit)
	if u == "" {
		return errors.New("this build was made on this Mac and has no commit")
	}
	return s.browse(u)
}

// StayOpen is the question Cmd+Q asked taken away, with Escape or a click,
// so the next Cmd+Q asks again rather than quitting.
func (s *FrameFairy) StayOpen() {
	if s.leave != nil {
		s.leave.stay()
	}
}

// RestartToUpdate quits into the build that is ready.
func (s *FrameFairy) RestartToUpdate() error { return s.updates.Restart() }

// Platform is darwin, windows or linux.
func (s *FrameFairy) Platform() string { return runtime.GOOS }

// Licences is the notice of every piece of other people's work the app is
// made of or brings with it, for Acknowledgements in the Help menu.
func (s *FrameFairy) Licences() ([]notices.Notice, error) {
	built, err := builtNotices()
	if err != nil {
		return nil, err
	}
	return notices.All(built)
}

// LicenceText is one of the texts a notice names. Only the texts built
// into the app can be read this way, whatever name is asked for.
func (s *FrameFairy) LicenceText(name string) (string, error) {
	built, err := builtNotices()
	if err != nil {
		return "", err
	}
	return notices.Text(built, name)
}

// builtNotices are the notices make wrote of the Go modules and the
// interface's packages this build has, see notices/gen. A program built
// without make has none, and says so in the log.
func builtNotices() (notices.Built, error) {
	raw, err := dist.ReadFile("dist/licences.json")
	if err != nil {
		theLog.line(zerolog.WarnLevel, "app").Err(err).Msg("built without the licences of its modules and packages, run make")
		return notices.Built{}, nil
	}
	return notices.ReadBuilt(raw)
}

// Chrome says where macOS put its own furniture in a window, "app" or
// "report", or all zeros where the system draws its own title bar. The
// interface asks once and is told again on the window's event, see
// chromeEvent, whenever the answer changes.
func (s *FrameFairy) Chrome(window string) Chrome {
	c := s.chrome
	if window == "report" {
		c = s.reportChrome.Load()
	}
	if c == nil {
		return Chrome{}
	}
	return c.measure()
}

// behindThePage is the colour of both of the app's windows, the page's own
// background, --ink-0 in app.css. It shows wherever the page is not drawn:
// while a window grows, along the side that grows, until WebKit draws the
// page at its new size, and in the sliver between the window's rounded
// corner and the web view's. The growing side is the one a person sees, a
// band as wide as the hand moved, so it wears the colour of the workspace
// around it. The sliver at the top corners then lies in the bar, --ink-1,
// the way the one at the bottom corners lay in the workspace before.
func behindThePage() application.RGBA {
	return application.NewRGB(0x16, 0x17, 0x1a)
}

// macWindow is how both of the app's windows, the app and Report a
// Problem, sit on a Mac.
func macWindow() application.MacWindow {
	return application.MacWindow{
		// Hidden, not HiddenInset. The difference is one flag inside
		// them, UseToolbar, and it is the whole reason the app did not
		// look like a Mac's.
		//
		// A toolbar makes the title bar taller and macOS then insets
		// the three buttons further to centre them in it. Measured
		// against Terminal, VS Code and Chrome in the same screenshot,
		// all at the same scale: their close button sits 16, 17 and 20
		// points below their top edge and 16, 18 and 20 points in from
		// their left. Ours sat at 26 and 26. Six to ten points out in
		// both directions, every time, which is exactly
		// the amount that reads as wrong without being nameable.
		//
		// Without the toolbar macOS lays out an ordinary title bar and
		// puts the buttons where it puts everybody's, which is
		// Terminal's 16 and 16. The bar's height follows by itself,
		// because the app measures it rather than choosing it.
		TitleBar: application.MacTitleBarHidden,
		// No InvisibleTitleBarHeight. A window is dragged by its bar,
		// which says so to Wails' page side, --wails-draggable in
		// Bar.svelte, so only a press the page itself gets can start a
		// drag. Wails' invisible title bar watches every press in the
		// app instead, the ones macOS takes to resize the window by its
		// top edge too, and starts a drag of its own beside the resize.
		// The window then jumps between the two while its top edge is
		// dragged. Wails leaves out only a press near the left or right
		// edge, for the top corners. What the strip gave beyond the bar:
		// a window behind another dragged by its bar in one motion. Now
		// the first press brings it forward, since WebKit gives a page
		// the first click on a window that is not in front only over a
		// selection.
	}
}

// openReportWindow makes the report window, beside the app's window, with
// the app's own page showing Report a Problem alone, see main.ts. It gives
// what brings it forward and what closes it, and calls closed once it is
// gone. Files dropped on it are attached to the report, see bugs.go.
func openReportWindow(app *application.App, main *application.WebviewWindow, report *reporting, closed func(), watch func(*application.WebviewWindow)) (front, shut func()) {
	x, y := 0, 0
	start := application.WindowCentered
	if main != nil {
		b := main.Bounds()
		at := image.Rect(b.X, b.Y, b.X+b.Width, b.Y+b.Height)
		work := at
		if screen, err := main.GetScreen(); err == nil && screen != nil {
			wa := screen.WorkArea
			work = image.Rect(wa.X, wa.Y, wa.X+wa.Width, wa.Y+wa.Height)
		}
		p := beside(at, work, reportWidth, reportHeight)
		x, y, start = p.X, p.Y, application.WindowXY
	}
	w := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "report",
		Title:            "Report a Problem",
		Width:            reportWidth,
		Height:           reportHeight,
		MinWidth:         reportMinWidth,
		MinHeight:        reportMinHeight,
		InitialPosition:  start,
		X:                x,
		Y:                y,
		BackgroundColour: behindThePage(),
		URL:              "/?window=report",
		Mac:              macWindow(),
		// Pictures dropped anywhere on it are attached, see bugs.go.
		EnableFileDrop: true,
	})
	w.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		files := e.Context().DroppedFiles()
		go report.dropped(files)
	})
	w.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) { closed() })
	darkBehind(w, "report")
	// Its own title bar, measured on its own, before the page can ask.
	watch(w)
	w.Show()
	w.Focus()
	return func() { w.Show(); w.Focus() }, func() { w.Close() }
}
