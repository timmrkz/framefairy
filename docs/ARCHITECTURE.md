# Architecture

Where each kind of thing belongs in Frame Fairy, and what must stay true.
Read it before a change, and put the change where it says. It says
nothing about how a part works inside, that is the part's own doc. Its
shape is [matklad's ARCHITECTURE.md](https://matklad.github.io/2021/02/06/ARCHITECTURE.md.html),
short and only about what rarely changes.

A line is added only for a new kind of thing: a new part, a new home for
state, a new boundary. Such a change is simulated five times first, see
Changing the architecture at the end. A pull request that fixes
code listed under Not to copy removes its line there and rewrites the
rows that name it. `internal/naming` checks that every path the file names exists.

## Bird's eye view

A part may use the parts under it and knows nothing of the parts over
it. That direction is the architecture: it decides where a piece of code
goes. A rule about a video belongs as low as it can go, in the engine,
where both front ends reach it. A rule found higher up, in the app or the
interface, is in the wrong place.

![The app in layers: each part uses only the parts under it](diagrams/app.svg)

Inside the engine, a video goes through the same steps in both front
ends: it is transcribed, searched into a plan of clips,
shaped by a person's gestures, and rendered into shorts. An edit takes
one path through the layers: the interface asks, a binding passes it on,
the engine works out the answer and saves it through `editPlan`, and Go
tells the interface what changed.

### Each part, one level down

The three parts with packages or folders of their own, drawn the same
way. Inside the engine and inside the app's Go side the groups are files
of one package, so nothing holds them apart yet.

![The engine today: one package, over its small ones](diagrams/engine.svg)

![The app's Go side: one package main, over the engine](diagrams/app-go.svg)

![The interface: the app over screens, components and lib](diagrams/interface.svg)

The drawings are plain SVG in `docs/diagrams/`, a box a `rect` with its
texts and a chip a small `rect` with its text, and they follow the
reader's light or dark theme, on a background of their own. A change
that adds a part, moves a box, or changes what a box holds or how it is
reached changes its drawing in the same pull request, as the line it
changes in this file does.
`internal/naming` checks that every path a drawing names exists, written
from the top of the repository, that every drawing shown here is there,
and that a chip which names a file, or something a package declares,
names one that is there. The drawing of the app's Go side names every
file it has.

## Code map

One row for each box of the top drawing that holds code, from the top,
with the boxes one level down under it.

| Layer | Code | Owns | Never holds |
| --- | --- | --- | --- |
| 1 the interface | `frontend/src/App.svelte`, started by `frontend/src/main.ts` | the sidebar and which screen shows | a screen's own layout |
| 1 | `frontend/src/screens/`, `frontend/src/components/` | layout and wiring | logic worth a test, which goes in `frontend/src/lib/` |
| 1 | `frontend/src/lib/` | what the interface keeps of what Go sent and of what the hand is doing, tested with Vitest. `frontend/src/lib/frames/` is the frame queue the video preview plays from | a rule of the engine, or a decision about a video's work. The rules still copied here are under Not to copy |
| 1 the command line | `cmd/framefairy/` | flags into `engine.Run`, and exit codes | a rule of its own |
| 2 the app's Go side | `cmd/framefairy-app/` | the bindings, the job queue and its lanes, the library and the settings, updates, the log | a rule of the engine. A binding asks the engine and passes the answer on |
| 3 | `asr/` | the speech recogniser. It implements `engine.Recognizer`, and each front end hands it to the engine | |
| 3 | `updates/build/` | one commit made into the app on this Mac: which commits there are, by git, its source in a copy of its own, and `make`, see [2026-12-25-a-build-made-on-the-mac.md](decisions/2026-12-25-a-build-made-on-the-mac.md) | which commit is next, or anything of the app that asks for it, which is `building.go` on the app's Go side |
| 3 | `updates/`, `notices/` | finding, checking and fetching a newer build, and the licences of what the app is made of. A build is published in parts, its files by SHA-256, and put together from the running app's files, patches of the files it holds an older copy of, and the pieces it lacks, or downloaded packed with zstd when that fails or weighs less, while the signature stays over the whole zip and Wails checks it, see [2026-11-18-an-update-downloads-only-what-changed.md](decisions/2026-11-18-an-update-downloads-only-what-changed.md) and [2026-11-28-an-update-downloads-the-bytes-that-changed.md](decisions/2026-11-28-an-update-downloads-the-bytes-that-changed.md) | a second check of the zip, which is Wails'. What Wails cannot know it checks itself, by the same key, before anything is fetched: that the entry of the list is signed as the build it says it is, `VerifyClaim`, and that no build made before one already taken is, `VerifyOrder` |
| 4 the engine | `engine/` | every rule about a video: words, clips, edges, windows, captions, crops, rendering, the models, the files of a work folder, the training records | anything about the screen, a binding or a click |
| 4 | `engine.Project` | the steps one video takes, the same for both front ends | a second way to run a step |
| 4 | `engine.Machine` | what a program keeps for its whole life and shares with every `Engine` it makes: the files, the records, the `tool.Runner` and `tool.Finder`, the clock, `engine.Clock`, see [2026-11-13-one-clock-on-the-machine.md](decisions/2026-11-13-one-clock-on-the-machine.md), the keychain, the network, the system's media engine, the face detector and the fonts installed on the machine it was handed, what was learned about the machine, and the one `engine.Episode` of each video, which keeps its own rules, made once in each `main` | what belongs to one job, which stays on its `Engine`, and a rule of its own |
| 4 | `engine/timed/` | the types every part of the engine uses for a moment of a video: a piece of text with its times, a span, a window, a loudness reading, the 10 ms grid of the sound | a function or a rule, and a type only one part uses |
| 4 | `engine/upload/` | what YouTube and Instagram are asked, and what they answer: signing in, a short sent in one go and carried on after a break, moved to another day or taken off, and where it is watched, behind one `upload.Service`, see [2026-12-26-a-short-goes-online-from-its-video.md](decisions/2026-12-26-a-short-goes-online-from-its-video.md) | anything about a video, a clip or the keychain |
| 4 | `engine/runlog/` | the log of a run: timestamped lines in the terminal, the progress line one piece of work can hold, steps with how long they took, and every line and progress as an event, which reaches the app through one `Sink` | a rule of a feature. A job says what happens and the log says it |
| 4 | `engine/tool/` | finding our own ffmpeg, ffprobe and llama-server, each checked against the sum `make` built in, by a `Finder` each program makes once, and running a program as an argument list, stopped once its work is called off, with how it stops held on a `Runner` | anything about a video, and a cache or a seam as a package variable |
| 4 | `engine/fileio/` | a path and a file in whatever `afero.Fs` it is handed: where a path really leads, whether a name stays inside its folder, a file replaced in one step, whether a file changed since it was read, one edit of a file at a time, inside the program and across programs, and a folder deleted in one step and through itself, `RemoveFolderIn`, never through the folder above it. One thing in it works on the real disk, `UnpackTarBz2`, because what it unpacks, the speech library, is read by other programs: whatever unpacks a `.tar.bz2` uses it | anything about a video or a plan, and a cache or a seam as a package variable |
| 4 | `engine/num/` over `engine/runes/` | numbers rounded, summed, read and written the same on every platform, from JSON values too, and text counted, cut, trimmed and quoted by its characters, and scrubbed when it comes from outside | a rule of a feature, and anything about a file of a video |
| 5 the frames decoder | `cmd/framefairy-frames/` | turning a video into the frames, sound and captions of the video preview. The engine starts one for each video | anything but decoding. It is a child process |
| 6 small libraries | `licence/`, `internal/wake/`, `internal/framewire/` | the format of a licence key, how a waiter hears that something changed, and the wire between the engine and the decoder | |

Layer 7, at the edge, holds no code of ours: ffmpeg, llama-server, the
models and the work folders.

Outside the picture, not shipped in the app: `frontend/preview/` holds
the walks, in `frontend/preview/walks/`, which do what a person does
against the real Go side, in Chromium, and at night in WebKit too, see
[decisions/2026-11-05-walks-in-chromium-on-a-push.md](decisions/2026-11-05-walks-in-chromium-on-a-push.md),
and the harness they run in. `train/` and
`cmd/framefairy-train/` read the training records, `cmd/framefairy-release/`
and `licence/signer/` sign builds and keys, `cmd/framefairy-release/`
also answers what the workflows ask of GitHub, a failed run at night
among it, and runs for `make` the steps of the build around the compiler,
which live in `internal/appbuild/`, `licence/dispenser/` is the
licence server, and the rest of `internal/` holds the checks,
stand-ins and fixtures the tests share.

## Where state lives

Every piece of state has one home and one writer. A second copy is a bug
waiting for the day the two disagree.

| State | Home | Writer |
| --- | --- | --- |
| everything about a video | its work folder, `<video>.framefairy/`, the truth the app keeps in step with | the engine, and from outside the app the person in Finder, the command line and a sync service, which `reconcile` in `cmd/framefairy-app/reconcile.go` hears of through the watch on the disk, see the decision record [2026-11-01-the-app-in-step-with-its-files.md](decisions/2026-11-01-the-app-in-step-with-its-files.md) |
| a copy of what a person made of a video, its transcript and its clip sets, for when its work folder is gone | `~/.framefairy/kept/<key>/`, by the video's fingerprint, `engine.EpisodeKey`, so it is found under any name in any folder. It is never read while the work folder has a transcript or a clip set of its own, so the work folder stays the truth, see [the decision record](decisions/2026-11-25-a-removed-videos-work-comes-back.md) | the engine's `Machine.Keep`, from the work folder only and never deleting, which the app calls when the watch sees a transcript or a clip set written, before Remove deletes a folder and as it starts, and the command line after a run. Read only by `Machine.PutBack`, as a video is added |
| the way back from the crop brought to where the app places it, by the arrow in the crop frame's corner | in memory, in the video's record beside its undo steps, `crops` in `cmd/framefairy-app/history.go`, behind a lock of its own, with the name of the clip's framing the click left, while which it holds, see [the decision record](decisions/2026-11-28-go-decides-the-crop-arrow.md) | the app's Go side, `ResetCrop` and `PutCropBack` in `cmd/framefairy-app/cropback.go` |
| the way back from the captions put back as they start out, by the mark at the head of the captions group | in memory, in the video's record beside its undo steps, `captions` in `cmd/framefairy-app/history.go`, behind a lock of its own, while the captions still look as they start out, the same way as the crop's, see The same for the captions in [the decision record](decisions/2026-11-28-go-decides-the-crop-arrow.md) | the app's Go side, `PutCaptionsBack` and `PutCaptionsAsTheyWere` in `cmd/framefairy-app/captionsback.go` |
| what is chosen in a video, its clip and window | in memory, in the video's record beside its undo steps, `picked` in `cmd/framefairy-app/chosen.go`, behind a lock of its own, and written through to `chosen.json` in its work folder, which is read only the first time. Which clip I or O made, `made`, is kept in memory only, while it is the clip chosen | the app's Go side |
| the library and the settings | the app's config folder | the app's Go side |
| an update on trial: the build before it, and the build that last did not start | the folder `update-before` and the file `update-failed.json` in the app's config folder, see [2026-11-28-a-build-that-does-not-start-is-undone.md](decisions/2026-11-28-a-build-that-does-not-start-is-undone.md) | the step that puts a build in place, `install.go`, and the build on trial as it starts and says it started, `trial.go` |
| which copy of the app holds its folder | a lock on `open.lock` in the app's config folder, which the system lets go of as the process ends, see [2026-12-25-one-copy-of-the-app-on-its-folder.md](decisions/2026-12-25-one-copy-of-the-app-on-its-folder.md) | the open app, or the step that puts a build in place, `running.go` |
| how a newer build comes, downloaded or built on this Mac | `updates.json` in the app's config folder, beside the channel followed | the app's Go side, `cmd/framefairy-app/building.go` |
| the source a build on this Mac is made of, and what `make` built of it | a folder of its own in the user's caches, which may be removed at any time, and `source.lock` beside it, which the programs of a build hold | `updates/build/` |
| the models, notes about running servers, the training records | `~/.framefairy/` | the engine, and for the models from outside the app the person in Finder, which `reconcile` hears of through the watch on the models folder and sends to the setup and the settings, see `tellSetup` |
| what a video's files said, as read: its transcript so far and its plans, and what was worked out of a read of a plan | the video's one `engine.Episode`, which `Machine.Episode` gives, `engine/held.go`. It keeps each read with the stamp of the files it was read from, `fileio.Stamp`, and reads again only what changed, whoever wrote it, see the decision record [2026-11-03-one-episode-per-video.md](decisions/2026-11-03-one-episode-per-video.md). What is worked out of a read is kept with it, `PlanSummary.Remember`, and goes with it. What a clip is called by the words it shows is kept with both reads, by everything else it depends on with the transcript's, `Transcript.Named`, because the plan is read again on every edit, and whole with the plan's, `PlanSummary.titles`. So are the cards of what was said made ready to search, by their stamp, `Episode.SaidSearch`, see [the decision record](decisions/2026-11-20-go-answers-the-transcript-search.md) | the engine, as the files are read. Nothing tells it a file changed |
| what a video's hearing has reached and not saved yet, which only grows | its `engine.Episode`, `reached` and `hearing` in `engine/reached.go`, joined with what the transcript holds by `Episode.Reached` | the engine's hearing, chunk by chunk, through `reach` in `Engine.transcribe`. A transcript out of date or a work folder gone starts it over, `Reached` with `restart` |
| what a clip says online, the day it goes there, and its link once it is | `uploads.json` in the logs folder of the video, by the clip's plan and id. Not in the plan, because Undo puts a plan back as it was and a link to a short that is online has to stay. It is kept outside the work folder with the clip sets, see [the decision record](decisions/2026-12-26-a-short-goes-online-from-its-video.md) | the engine's `EditUpload`, `engine/uploads.go`, for a press in the app, for the words the model wrote and for each step of an upload |
| the day the last **One a day** gave each clip, for **Put them back** | `uploading.spread` in `cmd/framefairy-app/uploads.go`, in memory, gone when the app closes | the app's Go side, `SpreadUploads` and `PutSpreadBack` |
| what opens a person's account at YouTube and Instagram | the system's keychain, one item for each service, with the account's name beside it, which is read without the secret | the engine's `Accounts`, `engine/accounts.go`, when a person connects or removes one in the settings |
| what was learned about the machine while a program runs: the encoders and subtitle filter of each ffmpeg, the face detector, the tools already checked | `engine.Machine`, one for each program, in memory | the engine |
| what ffprobe said of a video | `probe.json` in the `logs` folder of its work folder, by the stamps of the video, of the ffprobe that answered and of the program's build, read by `Engine.Probe` before it asks ffprobe and kept on the `engine.Machine` beside every other answer, see [the decision record](decisions/2026-11-19-a-videos-probe-kept-in-its-work-folder.md) | the engine's `Engine.Probe`, only into a logs folder that is there |
| where libass puts the ink of each block of caption words | `~/.framefairy/captions/ink.json`, by a stamp of the ffmpeg that measured and of the faces the program carries, read once a run into `inkCache` on the `engine.Machine` by `measureMany`, see [the decision record](decisions/2026-11-22-the-caption-ink-kept-between-runs.md). Only `Machine.UseSystem` names the file, so a test's machine keeps it in memory | the engine's `measureMany`, after a measuring that added a box |
| what runs now, and the lane each job holds or waits for | the job queue, in memory | the app's Go side |
| the step a job is in, and what it was asked for | its `engine.JobRecord`, on disk and in the job the queue holds, which keeps each record the engine tells it through the job's `engine.Host` | the engine |
| how a job stands beyond its step: that it is stopping, how a search ended, how long removed work has left | the job the queue holds, `Stopping`, `Ended` and `Away` in `cmd/framefairy-app/jobs.go`, and the timer of each removal in the queue, see `removal.go` | the app's Go side |
| the clips the window was last sent, for each video, and the turns of its chosen clip | Go's `videoNews` keeps each clip's hash, `telling.sent` in `cmd/framefairy-app/videostate.go`, and the hash of the turns, `telling.turns`, and the window the clips, `SentClips` in `frontend/src/lib/sent.ts`, held to each other by the hashes, see [the decision record](decisions/2026-11-13-a-state-sends-only-the-clips-that-changed.md) | Go's side as it sends a state, the window's as it makes it whole. `SendWhole` starts both over |
| a video's loudness, which the clip timeline draws | the levels files in the `logs` folder of its work folder, `engine.ReadLevels`, laid over the transcript's, kept between runs. While it is measured, `engine.LoudnessSchedule` in `engine/loudnesslook.go` holds it in memory as the bytes `engine.Loudness` makes. The window keeps a copy whole to draw every view from, `HeldLoudness` in `frontend/src/lib/loudness.ts`, see [the decision record](decisions/2026-11-18-the-window-holds-the-loudness.md) and [how it keeps up with the hand](decisions/2026-11-21-the-waveform-keeps-up-with-the-hand.md) | the engine's measuring. The window reads it whole from `/frames/levels` when a video opens and when the stamp `EpisodeStatus.Loudness` in the video's state changes, and in between is answered with the readings of its view it lacks, `LoudnessLooks`, through `/frames/levels/look` |
| which videos' loudness is being measured, and where the clip timeline of each looks, which is measured first | `measuring` in `cmd/framefairy-app/levels.go`, in memory | the app's Go side: a video added or opened starts one, and a look of the clip timeline moves it |
| when each video's state was last sent and the send that is due | `videoNews` in `cmd/framefairy-app/videostate.go`, in memory | the app's Go side, on every change it is told of, `changed` |
| the steps to undo and redo in a video | in memory, in the video's record, `history` in `cmd/framefairy-app/history.go` | the app's Go side, with each edit |
| what a video's frames come from while it is shown: its decoder, its schedule, the file both read and who holds them | `videoFrames` in `cmd/framefairy-app/frames.go`, one for each video, in memory. `framesOf` looks at the file's stamp with each ask and makes the two again when the file is another, see [the decision record](decisions/2026-12-25-the-video-previews-frames-are-of-one-file.md) | the app's Go side, `previews` |
| the frames the video preview keeps to draw from again, but for the cards' | in the window, `kept` in `frontend/src/lib/frames/app.ts`, which holds the frames the newest answer from the Go side names and no others. Go keeps which they are, `windowFrames` in `engine/windowframes.go`, by frame and size within 192 MB, and plans from it, see [the decision record](decisions/2026-12-08-go-names-the-frames-the-window-keeps.md). The cards' frames the window keeps apart, for as long as their cards are there | the engine's `Schedule`, as it hands frames over, as the window says it shows one it holds and as it asks for one, named in every answer, `Schedule.Keeps`. The window follows the newest naming, `AppFrames.follow` |
| where the sound is while a video plays, which every playhead stands on | `--sound` on each `Playhead.svelte` of the video's workspace, in seconds, so nothing else in the app is worked out again on each refresh | the video preview alone, once a refresh, through the workspace's `Sounding` in `frontend/src/lib/sounding.ts` |
| what is on screen | the interface's stores, and a video's status, clips, coverage, jobs, clip chosen and window in its `EpisodeSession`, `frontend/src/lib/session.svelte.ts`, which keeps the newest `VideoState`, with a hand's pick, move of the window, edit of a clip or press of the video's work laid over it until Go answers it, or ten seconds have passed without an answer, see [the decision record](decisions/2026-12-03-what-a-hand-did-is-laid-over-the-state.md) | from what Go sends, and nothing else. What a hand pressed is kept by the job store until Go answers, see `startJob` |

## The programs that run

One app process holds the interface in the webview, WebKit on a Mac, and
the Go side, with the speech model in the same process. A panic on a
goroutine nothing recovers ends all of it. Wails recovers its
callbacks, a window's event, an event of the app, a call from the
window, and the app's `PanicHandler` logs them. It does not recover the
window's requests for frames, sound, captions and fonts, which
`mediaMiddleware` does. The engine starts the children that do a
video's work: one frames decoder for each video in the video preview,
ffmpeg and ffprobe for a render, a measure or a probe, and llama-server
for the local model, kept loaded. The speech model is no program of its
own: it is loaded into the program that hears, and kept loaded the same
way, `engine/speechhost.go`. The app's Go side starts a few of its
own, for a recording, a report and showing a file in Finder. A cloud
model is reached with the person's own key.

## Where does it go?

What to do today, and what changes once the work named is built.

| I need to | It goes |
| --- | --- |
| decide where an edge, a word or a window lands | the engine: `engine/shape.go` for a gesture, `engine.Episode` and `engine.Options` for a window. The interface asks and draws the answer |
| do something in the workspace when a video's work moves on | nothing in the interface: Go decides what follows and sends it in the video's state, the clip it chose in `cmd/framefairy-app/choose.go`, whether I or O made it and where the playhead goes on it, `madeOf` in `videostate.go`, see [the decision record](decisions/2026-12-08-go-says-where-the-playhead-stands-on-a-clip-made.md), and the window `engine.Episode.Window` placed or fitted, kept in `window.go`, the part of that clip not heard yet and the stretch around it, which it starts hearing by itself in `hearChosen` in `export.go`, the whole video once it is added and its rest once the work on its clips has ended, in `transcribeRest` there, how a search ended, that work is stopping and how long removed work has left, and tells a failure once. The interface draws the newest state, and never waits for work to end to read the video again or keeps a value from before to compare, see [2026-11-01-every-rule-of-the-workspace-in-go.md](decisions/2026-11-01-every-rule-of-the-workspace-in-go.md) |
| show a press of a video's work before Go has answered it | `startJob` or `stopJob` of the job store, `frontend/src/lib/state.svelte.ts`, which keeps the press until Go answers with the job or says the work is stopping. In a video's workspace through its session, `EpisodeSession.start`, which lays the job over the video's state until a state holds it. Never a flag of the control's own |
| give a person time to take something back that Go then does | the job keeps the time, `JobAway` in `cmd/framefairy-app/removal.go`, on the machine's clock, `engine.Clock`, which the bridge hands the walks, and the video's state says how long it is, `VideoState.PutBack`, so the row of work just removed runs down as long before Go answers. The interface draws it, says only that a hand holds it, and keeps no time of its own for it |
| show the interface a new fact about a video | a field of `VideoState` in `cmd/framefairy-app/videostate.go`, or of what it holds, the status and the clip views, which the session keeps. Never a new event of its own or a poll |
| tell the window that something about a video changed | `told` on `*FrameFairy`, or the queue's `moved` for a job, which send the video's state, at most four times a second and always after the last change, one at a time, with at most one more waiting however slow a read is. Nothing else sends it |
| keep what a video's file said, so the next question does not read it again | its `engine.Episode`, by the file's stamp. Never a cache of its own in the app or a package variable |
| keep something between two jobs, a cache or a fact about the machine | a field on `engine.Machine`, in `engine/machine.go`, which a program makes once and hands to every `Engine`. What only the app keeps, a field of `FrameFairy` or of the part of it that uses it, ready as its zero value. Never a package variable, and never a new `Engine` made only to get it. The faces captions can be written in are `Machine.Fonts`, and a `Style` made from them carries them, so code that only has a style measures and installs through the right ones |
| let a test stand in for the system in the app: the keychain, the microphone, ffprobe, a download, Finder | a field of `FrameFairy`, or of the part that uses it, the system's own when it is empty. The test sets it on the app it made and runs beside the others. Never a package variable a test swaps |
| reach the keychain, a company or a model's download from the engine | through `engine.Machine`, whose keys and network are empty in a machine `NewMachine` makes, so it keeps no key and reaches nothing. Its face detector is empty too, so a test's machine frames by what is in focus. Each program hands it the system's with `UseSystem` in `main`, the app through `appStore`, see the decision record [2026-10-31-running-programs-and-what-outlives-a-job.md](decisions/2026-10-31-running-programs-and-what-outlives-a-job.md#the-keys-and-the-network-648). Never a switch on whether a test is running. A part outside the engine that reaches the network, like `updates/`, is handed its client by `main`. llama-server on this machine is reached through the machine too, its client, its keys and the one server it keeps loaded in `engine/modelhost.go`, and so is the speech model it keeps loaded beside it, in `engine/speechhost.go`, by `KeepSpeech` beside `KeepModel` |
| reach YouTube or Instagram | through `Machine.Accounts`, `engine/accounts.go`, which opens an account as an `upload.Service`. A machine `NewMachine` makes has none, and a test hands it its own with `UseAccounts`. What a service is asked is in `engine/upload/` and nowhere else |
| encode or decode through the system's own hardware, VideoToolbox on a Mac | through the machine's `engine.Media`, which `UseSystem` hands it in `main` and which is empty in a machine `NewMachine` makes, so a test's machine encodes and decodes with ffmpeg's own code on the processor. The episode's decoder is told by `-chip`, from `Machine.EpisodeFrames`, the one way to make one outside the engine. Whether to reach the media engine is never decided by `runtime.GOOS` where a video is encoded or decoded. Only `SystemMedia` reads the system, to say which media engine it has, and the decoder knows the chip it may use by its build, `chip_darwin.go`. The checks from outside the app take it away again, `LeaveTheMediaEngine` in the build only they use. See the decision record [2026-11-05-the-systems-media-engine-handed-in.md](decisions/2026-11-05-the-systems-media-engine-handed-in.md) |
| read a file of a video | through the `afero.Fs` the code was given, with `fileio.SafeChildIn` for a path in a work folder. Not `os`. A video's transcript, plans and status, through its `Episode`, and whether a path is the video's own, `Episode.Owns` and `Episode.HasPlan`. A view of a clip, a gesture or its captions, takes the plan the `Episode` holds. An edit reads the file itself, and `editPlan` again under its lock |
| change a plan | `editPlan` in `engine/edit.go` |
| make a folder inside a video's work folder | `engine.MakeDir` in `engine/run.go`, which gives `ErrNoWorkFolder` and makes nothing while the work folder is gone, so nothing that still runs brings back a video that was removed. Only taking a video in makes the work folder itself, with `engine.MakeWorkDir`: adding it, and a run of the command line. Never `MkdirAll`, which golangci-lint refuses in the engine and the app but for folders no video has, see [the decision record](decisions/2026-12-25-only-taking-a-video-in-makes-its-folder.md) |
| notice a change made to a video's files, or to the models, outside the app | `reconcile` in `cmd/framefairy-app/reconcile.go`, which the watch in `watch.go` hands every change to, in a video's folders, its shorts, `Episode.Shorts`, and the models folder, and which runs once as the app starts, `lookFirst`, beside the window being made, and as the library is read. A binding that names a video waits for that first look with `afterFirstLook` in `settings.go`, and never for the watch, which the first look sets after the bindings are answered and which no follow waits behind. Never a check of its own in a binding |
| tell the window something it did not ask for | an event in `cmd/framefairy-app/events.go`, whose type says what it carries, sent through the `emitter` the part was handed by `tellWindow`, and heard by its name in `frontend/src/lib/api.ts`. Never `Emit` with a name written where it is sent. `events_test.go` holds the names to `api.ts` both ways, see the decision record [2026-11-13-the-channel-between-go-and-the-window.md](decisions/2026-11-13-the-channel-between-go-and-the-window.md) |
| let a person dictate into a field | `Dictate` in `frontend/src/lib/dictate.svelte.ts` with the button `Dictate.svelte`, in a field that is a plain textarea, which gives `Listen` its id and its place. The app records one field at a time, and only that field ends its recording | a recording or a microphone button of the field's own |
| play a sound of dictation | `chime` of the microphone the app hands in, `microphone` in `cmd/framefairy-app/listen.go`. The system's microphone plays it through `chimes` in `chime.go`, on speakers opened for that sound once the microphone hands over sound that is not silence, so a Bluetooth headset has changed over before it, see [the decision record](decisions/2026-12-05-the-app-plays-the-sounds-of-dictation.md) | the window. It plays no sound of its own |
| tell the window that the models changed | `tellSetup` in `reconcile.go`, which sends `SetupState` whole on the `setup` event. The setup and the settings take it the way they take the answer of `Setup` |
| start a goroutine that runs code which can panic, like layout of words a person typed | a deferred recover where that work comes in, which turns a panic into that work's error and logs the stack where the work has a log. In the engine that is `safely` for work on a goroutine of its own and `together` for work shared out over several, both in `engine/safely.go`. A goroutine that only waits, counts or hands on gets none, and in the engine it says so in a comment that starts with "No recover". A parser of outside bytes has its fuzz target first |
| say that something went wrong | an error that keeps its kind with `%w`, returned to the caller. The app turns it into a row or a toast, and a job that fails is told once by the queue, a `Notice` from `cmd/framefairy-app/notice.go`, which the interface shows in a toast and never decides. It logs through `theLog`, never `log.Printf`, which forbidigo refuses. An engine the app makes outside a job logs through `engineLog(part, video)` in `cmd/framefairy-app/applog.go`, never to `io.Discard`. An engine is made for each job, and for each ask that needs one outside a job, a probe, a play, captions or a frame's dress. It takes its log then, and what outlives it is on the machine it is handed |
| add a call between the interface and Go | a method on `*FrameFairy` in the file of its kind in `cmd/framefairy-app/`, and its call in `frontend/src/lib/api.ts`. `bindings_test.go` checks the name and the arguments, and the walks' bridge finds the method by the whole name Wails gives it in the app |
| give the interface a new type or field | the Go struct and its interface in `frontend/src/lib/api.ts` in the same change, one interface to a name. `channel_test.go` holds every field of what an event, a call's answer or its argument carries to `api.ts`, both ways |
| give the video preview a new route, a parameter or a field of an answer | a case in `serveFrames` in `cmd/framefairy-app/frames.go`, and what it answers as JSON a named Go struct, with its type in `frontend/src/lib/frames/` in the same change. `frameschannel_test.go` holds the routes the window asks for to those Go answers, every parameter the window sends to one Go reads, and every field of an answer to its type, both ways. Never `map[string]any` for an answer |
| add a setting | a field of `Settings` in `cmd/framefairy-app/settings.go`, changed through `UpdateSettings`. What the engine needs from it reaches it through its options |
| add a kind of work to the queue | a kind in `engine/jobs.go`, started with `addSteps` in `cmd/framefairy-app/jobs.go`, so it gets the lanes, the recover and the record every job has |
| ask for frames, captions or sound of a video in the app | `framesOf` in `cmd/framefairy-app/frames.go`, which gives the video's decoder and its schedule. Never a decoder or a schedule kept from an ask before, which may be of a file that was replaced since |
| choose which frames the video preview's decoder makes while it stands still, and what it reads ahead | `engine.Schedule` in `engine/schedule.go`, one for each video, which the window tells where the hand is on every move through `/frames/look`, also where it keeps the frame itself, and hands what to read ahead through `/frames/ahead`. What the decoder does next is one rule, `plan`, asked after every frame, held to six targets by the simulated drags in `engine/drag_test.go`. No ask waits once the decoder makes nothing, `settle`, held by asks in random order in `engine/waits_test.go`. What may go up while the hand drags is one rule too, `Schedule.shows`, which the planner asks and never copies: the hand's own frame, or one between the picture and the hand, never past it, see [the picture never passes the hand](decisions/2026-12-02-the-picture-never-passes-the-hand.md). While the window draws the frame of a hand at rest it holds, until the window says the frame is painted through `/frames/near`, see [the decision record](decisions/2026-11-19-go-schedules-the-video-previews-frames.md) and [how it keeps up with the hand](decisions/2026-11-20-the-video-preview-keeps-up-with-the-hand.md). The window draws what it is sent and keeps it to draw again | the window. It never chooses a stream, a key frame or an order |
| answer a window that waits on something a hand moves over, frames or loudness | `looks` in `engine/looks.go`, which both `engine.Schedule` and `engine.LoudnessSchedule` hold: the newest look waits, an older one is answered as overtaken, and the answer goes out the moment the work brings what the window lacks. Each schedule keeps its own rule for what to make next, see [the decision record](decisions/2026-11-21-the-waveform-keeps-up-with-the-hand.md) | a schedule of its own kind, never a generic one with the rule handed in: frames and sound make what they make in different ways |
| play the video preview: which frame is drawn where on the play's clock, the cuts and the sound cut and faded at the sample | `engine.Play` in `engine/playing.go` and the program in `engine/play.go`, by the render's own cut and fade, run by the video's `engine.Schedule`, which gives it the decoder while it runs. The window starts one through `/frames/play` and pulls its frames and sound through `/frames/read`, see [the decision record](decisions/2026-11-19-go-plays-the-video-preview.md) | the window. It draws and plays what it is sent where on the clock each is stamped, and works out no frame, cut or fade |
| draw something over a frame of the video preview, its crop, its turn, the keyframe on it or its captions | a field of `engine.FrameDress` in `engine/dress.go`, worked out for the frame the way the render crops and turns it, and sent with the frame and its caption layer in the same answer, `writeDress` in `cmd/framefairy-app/dress.go`, dressed by the name of the clip's framing the request names, which the app keeps for each `Framing` it sends, see [the decision record](decisions/2026-11-25-the-video-preview-draws-what-go-sends.md). The window draws each frame with the dress that came with it | the window. It works out no piece, turn, crop or keyframe of a frame |
| work out the crop of a frame of a clip, held, gliding or switched by its keyframes | `cropTrack` in `engine/cropmarks.go`, built from the clip's pieces and the keyframes it shows, on the clip's clock, the frames the short plays. A piece holds no keyframes of its own, so no reader can take a piece's copy for the keyframe, see [the decision record](decisions/2026-11-29-the-crop-runs-on-the-clips-clock.md) |
| draw something of a video while a hand moves it, like the waveform on the clip timeline | the window keeps the whole of it, as Go sent it, and draws every frame from what it holds. It tells Go where the view is on every move, a look like the video preview's, and Go answers with what the view lacks, when it has it. When to send what is Go's to say. Never a read ahead, a rest timer or an order of answers in the window to hide a call made while the hand moves: that is a fetch policy, which is logic too. One rest timer is left, for the size of the video preview and not for what it shows: `resize` in `frontend/src/lib/frames/queue.ts` asks for a paused frame at its new size once more when the edge of the app has come to rest. It is not the pattern for another. Go makes what drawing needs as data, like the levels for zooming out, see [2026-11-18-the-window-holds-the-loudness.md](decisions/2026-11-18-the-window-holds-the-loudness.md) |
| know a word of the caption box while it is typed, or keep it open while an edit moves the words around it | its key, `WordView.Key` from `partWordKey` in `engine/words.go`. An edit sends the key and what was typed into that one word, `engine.TypeWord` joins it into its heard word as the plan holds it, under the plan's lock, and answers which keys moved, `WordMoves`, by `spliced`, the one rule the words a clip does not show keep to as well. The answer carries the clip and its captions in one. The window sends the edits one after another, each through `EpisodeSession.edit` the way every edit of a clip goes, renames the key of an edit waiting its turn and of the word open by what moved, see [the decision record](decisions/2026-12-02-go-names-the-words-of-the-caption-box.md) | the window. It never works out where a word stands after an edit, or sends what a heard word reads |
| copy a rule of the engine into TypeScript | don't, and no `.cases.json` makes it right. The interface asks Go, or reads the answer from the state. Where it must answer while a hand drags, Go sends what the drag needs as data, see [2026-11-01-every-rule-of-the-workspace-in-go.md](decisions/2026-11-01-every-rule-of-the-workspace-in-go.md) |
| add a check to CI | a make target, which one job of `ci.yml` runs as it stands, `make <target>`. A new kind of file joins one of the filters of its job `changes`, and a file of `frontend/` a Go test reads joins `goread`, which `internal/workflows` holds. Whether Go reaches what the app is built from, for the walks and the build to update to, is worked out of the code by `framefairy-release`, from what the programs the app ships import and what their `go generate` runs, never from a list of folders, so a program the app's build runs is run through `go generate`, see [2026-11-25-the-release-tool-knows-what-the-app-is-built-from.md](decisions/2026-11-25-the-release-tool-knows-what-the-app-is-built-from.md), or is a step in `internal/appbuild/`, which `make` runs through the release tool and which is counted as the app with what it imports, see [2026-11-29-the-build-steps-are-part-of-the-app.md](decisions/2026-11-29-the-build-steps-are-part-of-the-app.md). Never a script that picks, runs or reports tests, see [2026-11-08-one-make-target-per-ci-job.md](decisions/2026-11-08-one-make-target-per-ci-job.md) and BUILD.md. A check that needs a Mac runs on a pull request only for code only a Mac builds, the files the filter `mac` names, and otherwise every night in `mac-nightly.yml`, see [2026-11-20-a-mac-only-for-mac-code.md](decisions/2026-11-20-a-mac-only-for-mac-code.md) |
| add a step to `make`'s build around the compiler: what a machine is missing, a library carried beside a program, the macOS bundle | a `Step` in `internal/appbuild/`, run by `make` as `$(RELEASE) <step>`, the release tool built without cgo, and tested with `go test` against stand-ins for the tools it runs. The release tool counts the package and what it imports as the app, so a change to a step builds the app it makes, and `TestTheAppsBuildRunsOnlyItsSteps` holds the Makefile to it. Never a shell script the Makefile runs, see [2026-11-29-the-build-steps-are-part-of-the-app.md](decisions/2026-11-29-the-build-steps-are-part-of-the-app.md) |
| decide something about a build or an issue in a workflow: which build, whether to publish it, what the channel list says, the issue a workflow keeps | a command of `cmd/framefairy-release`, run in one line of a step, as the signed build `.github/actions/release-tool` brings, in every job, see [2026-11-24-the-release-tool-built-once.md](decisions/2026-11-24-the-release-tool-built-once.md), which knows what it is built from by its own imports and says whether it fits the checkout, so no workflow lists its folders, see [2026-11-25-the-release-tool-keys-itself.md](decisions/2026-11-25-the-release-tool-keys-itself.md), which asks GitHub through the interface in its `github.go`, where a request that fails is asked again, and is tested with `go test` against a stand-in. Never a script, and never more than five lines of shell in a step, see [2026-11-14-update-decisions-in-go.md](decisions/2026-11-14-update-decisions-in-go.md) |
| tell of a run on a schedule that failed on main | its last job, `tell`, which needs every other job and calls `.github/workflows/tell.yml`, which runs `framefairy-release failed`, which opens the workflow's issue or adds the run to it. `internal/workflows` holds every workflow on a schedule to it. Never a mail, a marketplace action or a watcher with a list of names, see [2026-11-21-a-failed-night-tells-of-itself.md](decisions/2026-11-21-a-failed-night-tells-of-itself.md) |
| fake something in a test | the clock, the disk, the models and the system's media engine are handed in, the clock as `Machine.Clock`, or a `func(time.Duration) <-chan time.Time` in a package that has no machine, and in the interface the clock a play runs on and its sound card, `FrameQueue.clock` and `FrameQueue.soundCard`. Use the fakes there are, in `engine/project_test.go` and `internal/standin/`. What the media engine is handed is checked as an argument list against a stand-in ffmpeg, never by running it |
| give a test a video or a sound | a file committed in `internal/fixtures/testdata/`, read with `fixtures.Path`, or copied with `fixtures.Copy` by a test that changes it or writes beside it, or with `fixtures.CopyTo` where nothing can end the test, like a route a walk calls, made by its recipe in `internal/fixtures/fixtures_test.go`. One that is there before a new one, see the decision record [2026-11-01-committed-test-fixtures.md](decisions/2026-11-01-committed-test-fixtures.md). Never made by ffmpeg while the test runs |

## Invariants

What must stay true, and what holds it: a check in CI, or the review,
which reads this file.

1. The engine knows nothing of the layers over it. `engine/` imports
   nothing from `cmd/`, which Go refuses anyway, nor from `asr/`, and
   `engine/runlog/`, `engine/tool/`, `engine/fileio/`, `engine/timed/`,
   `engine/num/` and `engine/runes/` nothing of the rest of the engine.
   `engine/upload/` imports nothing of it either.
   Among them `engine/runlog/` uses `engine/num/` and `engine/runes/`,
   `engine/num/` and `engine/fileio/` use `engine/runes/`, `engine/tool/`
   uses none of them, and none uses one above it. Held by Go's imports,
   which refuse a cycle, and by the review for the rest.
2. One engine, two front ends. A rule lives once, in the engine. Held by
   the review.
3. One word model. What a video says is `Transcript.Words`, and what a
   clip shows is made from it. A clip keeps no words, see
   [WORDS.md](WORDS.md). Held by the review.
4. One drawing of the captions, by libass, from `CaptionTrack`, see
   [CAPTIONS.md](CAPTIONS.md). Held by the review.
5. The files on the disk are the truth about a video, and others than
   the app write them. Go is the one that reads them for the interface,
   and the interface shows what Go sends. A change from outside lands in
   `reconcile` and nowhere else. Held by its design: a video's jobs and
   everything they change reach the window only in its `VideoState`, the
   session keeps the newest, the cards on their way come from the jobs
   of the state the clips come from, each job sent with its cards and
   what they say, `cards.go`, with a job a press just started
   laid over them in the session and nothing merged in the workspace. What
   shows the work of every video, the sidebar, the settings and Updates,
   reads the job store, `frontend/src/lib/state.svelte.ts`, which takes the
   jobs out of the same states, the later of two by its `seq`. The interface
   keeps nothing of a video's work but a press Go has not answered yet. How
   long a row that says what became of something stays on screen, a clip
   removed by hand or a search that found nothing, is the interface's, like
   a toast's: it is how the news is shown, not what happened to the work.
   And by the watch,
   see [the decision record](decisions/2026-11-01-the-app-in-step-with-its-files.md),
   and by the review.
6. A job that goes wrong fails itself, not the app. Held by a recover
   at each place work comes into the Go side: around every job, every
   request of the window in `mediaMiddleware`, every callback of Wails
   through the app's `PanicHandler`, and every goroutine of ours that
   reads what nobody checked. In the engine `internal/recovers` holds
   every goroutine to it: one with no recover fails the test, unless its
   comment says why it needs none. In the app the review does.
7. Nothing is learned twice. What outlives a job is kept, not worked out
   again for each job. Held by `engine.Machine`, which each program
   makes once and hands to every `Engine`, and by `FrameFairy` for what
   only the app keeps.
8. Every path is judged by where it really leads, inside the library.
   Held by `SafeChild` in `engine/fileio/`, each video's
   `engine.Episode`, `Owns` and `HasPlan`, which the store's `Known` and
   `PlanOf` ask, and their tests and fuzz targets.
9. What comes from outside is read by code made for it, never parsed on
   the way: a model answer by the stream readers in `engine/stream.go`,
   `ExtractJSONObject` and `ValidatePlan`, a plan by `LoadClips`, a
   transcript and a job's record by their readers in `engine/transcript.go`
   and `engine/jobs.go`, a path by `SafeChild`. Held by their fuzz
   targets.
10. A test waits on a signal, never on the clock, and stays off the disk.
    Held by forbidigo in `make lint` and by `internal/offdisk`.
11. A test reads its video or sound from a committed fixture, never makes
    one while it runs. Held by `TestNoTestMakesItsOwnFixture` in
    `internal/ffmpegtest`, and by `TestEveryFixtureIsMadeByItsRecipe` in
    `internal/fixtures`.
12. No test reaches the system's media engine. A machine is handed it in
    each program's `main`, and one a test makes has none, so a render,
    framing and the episode's decoder run ffmpeg's own code on the
    processor. Held by `UseSystem` being the one place that hands it, by
    `Machine.EpisodeFrames` being the one way to make the episode's
    decoder outside the engine, and by
    `TestOnlyAMachineHandedTheMediaEngineReachesIt`.
13. A decision is Go, never shell. A workflow step runs a command or
    two, and what it decides, which build, whether to publish it, what
    the list says, is a command of the Go program that owns it, tested
    with `go test`. Held by `TestNoNewShellScript`, which knows every
    script there is, and `TestNoWorkflowStepIsAScript`, which allows a
    step five lines of shell, in `internal/workflows`, see
    [2026-11-14-update-decisions-in-go.md](decisions/2026-11-14-update-decisions-in-go.md).
14. What a Mac does differently is in a file named for the Mac,
    `*_darwin.go` or `*_darwin_test.go`, with its counterpart for the
    other systems in a file built for them, `//go:build !darwin`. In a
    file every system builds, `runtime.GOOS` is only compared with a
    system a Mac and Linux answer alike, or handed on as a value, to a
    function of this module, a field or a return, never used any other
    way. The code that takes it as a value takes the system as a
    parameter, like `SystemMedia`, and its test on Linux hands it
    `"darwin"`. So a pull request that changes a `_darwin` file, or
    `go.mod` or `go.sum`, which bring the modules' code only a Mac
    builds, gets the Go tests on a Mac, and the Mac arm of a function
    that takes the system is tested on Linux. Held by
    `internal/maccode`, see
    [2026-11-20-a-mac-only-for-mac-code.md](decisions/2026-11-20-a-mac-only-for-mac-code.md).

## Boundaries

Where one layer meets another. A change to one of these changes what the
other side relies on, and the pull request says so.

- The bindings on `*FrameFairy` and `frontend/src/lib/api.ts`.
- The events in `cmd/framefairy-app/events.go`, which `api.ts` hears by
  the same names, and which the app and the walks' bridge both wire with
  `tellWindow`.
- The `video` event, `VideoState`, whose `rev` is on the clock of the
  jobs' `seq`, so the window can tell which of two came later. It is the
  one way a video's jobs reach the window, and it holds every job of the
  video there is to say anything about. A state sent leaves out each
  clip the window was sent as it is now, and `onVideoState` in
  `frontend/src/lib/api.ts` makes it whole again, see
  [the decision record](decisions/2026-11-13-a-state-sends-only-the-clips-that-changed.md). The `job` event carries only a
  job of no video, a model being downloaded, see `toWindow`.
- The `notice` event, `Notice`, a failure told once as it happens, which
  is no fact of a video's state.
- The `/frames` routes in `cmd/framefairy-app/frames.go`, which
  `frontend/src/lib/frames/` asks for the video preview's frames, sound,
  captions and loudness, their parameters and their answers.
- The `/upload/picture` route in `cmd/framefairy-app/uploaddays.go`, the
  picture of a short on its day. The window asks only for addresses Go
  sent it, `UploadDue.Picture`.
- `engine.Project`, the steps a front end may take.
- `engine.Episode`, with `engine.Options` handed in, the questions a front end asks of a video's files: its transcript, plans, status, room and window, and whose a path is.
- The files of a work folder and of the config folder, which an older
  and a newer build both read, `chosen.json` and the settings among
  them.
- `internal/framewire` and the decoder's one argument besides the episode, `-chip`, between the decoder and the engine.
- The update feed and the licence key, which the builds of customers
  read.

## Not to copy

Code that breaks this map today. Each has an open issue, found by
searching the issues for its path. A session
copies what it finds nearby, so these are not the pattern for new code.

None today.

No longer among them, because Go sends each as
data and the window only shows it: what lies over a frame of the video
preview, its piece, turn, crop and keyframe, `engine.FrameDress`, sent
with the frame and its captions, which captions a clip's frames are
dressed with, `ClipEntry.Track`, named by what they are made of and
laid out when a frame is first dressed with them, and which clip cards
are read ahead
first, `engine.CardsInOrder`, see
[the decision record](decisions/2026-12-03-go-names-each-clips-captions.md), what of a video is heard,
`VideoState.heard`, how each part of the chosen clip turns,
`VideoState.turns`, how a choice of model stands, `Standing`, where a
caption, a word and a cut are in the video, `CaptionView` and
`PieceView.Part`, where the playhead stands for an edge,
`SegmentView.Up`, which frame holds a moment and where it begins,
`/frames/table`, looked up in `frontend/src/lib/frames/table.ts`, where
the playhead is on a clip, `Framing.places`, where an arrow key lands in
a word, `WordView.land`, what the mark at the head of the captions
group offers, `CaptionsHead`, and what a video's window is,
`engine.Episode.Window`, which both front ends ask. What
`frontend/src/lib/playhead.ts` keeps is the hand's: which gesture put
the playhead where, and what the space bar plays from there.

## Changing the architecture

A change to how the code is organised or designed is worked through five
times before any code, and the five converge on one. It is a change that
decides something this file records: a package, a layer, a home for
state or a boundary added, removed, split or joined, or a type moved
between packages. Rewording a row is not one. Carrying out a design a
decision record already holds is not one either, it names that record.
When in doubt, do the five.

1. **Five simulations.** Each is a candidate design from a principle of
   its own, worked through on the code as it is, as if it were built: the
   layers it gives, what moves where, the names that would cross each new
   boundary, counted from the code and not guessed, the next likely
   changes and what they would touch, and the cost in files and pull
   requests. Five variations of one idea are one simulation. Five
   principles make a good start: who may know about whom, what changes
   together, where state lives, what runs together, and what a test has
   to build.
2. **They converge.** What comes back in most of them is kept, what only
   one needs is dropped or kept for a reason that is said. The final
   candidate is drawn as layers, each using only the ones under it, the
   way `docs/diagrams/` draws them.
3. **It is written down** as a decision record in `docs/decisions/`,
   pushed with the first code of the change, see
   [decisions/README.md](decisions/README.md). A change made over several
   pull requests has one record, in the first, and the others name it.
4. **The review agent gets the record** and reasons through the five
   itself before it reads the verdict, see the review skill.
