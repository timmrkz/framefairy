# The app's log

How the app keeps a record of what it did, so that a fault on a customer's
Mac is found by reading what happened, not by asking them to try again.
Plan rows 2.185, where the first log came in, 2.188, which is this design,
and R.8, the report a customer sends.

## What a customer does

Nothing beforehand. A customer who runs into a problem clicks **Bugs**
in the sidebar, and the app writes one file with everything we need.
They send it to us. The steps are below, and they do not ask the customer
to switch anything on first or to do the same thing again.

So the detail has to be there already when the fault happens. A fault
like start.mp4's, a picture that never came, raised no error at all. The
only thing that found it was the record of each step a frame takes. A log
that writes errors only, with the steps behind a switch, would have held
nothing. The customer would have had to turn the switch on, make it
happen again and send the log, which is the round trip this log is there
to save.

So every line, the steps included, is always written, and what keeps the
disk free is a cap, not a switch. The log is at most 10 MB of lines in
use and three older files compressed beside it, a few MB more. That
holds many hours of work. It is never more, whatever happens.

Settings shows the log in an area of its own, Logs: where it is, how
many files with the older ones, their size and their lines, sent again
while Settings is open as lines are written, at most once a second.
Each file is read once, and the file in use from where it was read last,
so keeping up costs the lines written since. It shows it in
Finder, and its trash can removes every file of it after asking, the
next line starting a new log that says how many files, bytes and lines
went. Plan row 2.245. Under it are the last five toasts the app showed,
read back from the lines the window marked `"toast":true`, newest
first, a toast said again once, where it was said last, with Report on
each.

The report window has one field, for what happened, screenshots
attached under it, and **Report**. The report is one zip file on the
Desktop, shown in Finder:

- what the person wrote, `what-happened.txt`
- the pictures attached, as `pictures/1.png` and on, each written again
  as PNG so nothing else the file held travels
- the screen recordings attached, as `recordings/1.mov` and on, under
  the ending they came with, each copied stream by stream without its
  metadata, chapters or tracks of data
- the log and its older files, unpacked, in `logs/`
- the trace lines of the last while, which are kept in memory, see
  Levels below, `logs/recent-frames.log`
- the build, the macOS version, the chip, the memory, the run of the
  app, and the file name of the video that was in front, `about.json`
- the settings, which hold no keys: those are in the keychain,
  `settings.json`

Every name inside the zip is written one way, in small letters with a
hyphen between words, an older file of the log too:
`app-2026-10-09-10-00-00.000.log`. The user found `Pictures` and
`What happened.txt` beside `logs` and `about.json`. Only the zip and the
folder in it are called `Frame Fairy report` and the time, the way macOS
names a screenshot, since that is the name a person sees on the Desktop.

It never holds the video, its transcript or its captions. That leaves
out the jobs folder of a video too, since what a search sent the model
is the video's words. A search's start and end, and why it failed, are
in the log, and so is every warning a job gives as it goes, a `warn`
line of `jobs` with the job's own words: a clip that could not be
framed, or a model that could not be loaded ahead of a search. Paths under the
home folder are written as `~`, so the Mac's user name does not travel.
The customer sees what is in it before sending: Finder shows the zip, and
the zip holds plain text and the pictures they attached.

Where reports are sent is still open, see R.8. Until there is an address,
the customer attaches the zip to an email.

## The library

[zerolog](https://github.com/rs/zerolog) writes the lines, and
[lumberjack](https://github.com/natefinch/lumberjack) keeps the file to
its size. Both are MIT licensed and widely used. Nothing of our own does
either job. The hand-written rotation of 2.185 goes.

| | zerolog | zap | log/slog |
| --- | --- | --- | --- |
| Speed and allocations | fastest, none per line | close behind, few | slower, some per line |
| Fields on every line of a part | `With()` | `With()` | `With()` |
| Levels | trace to panic | debug to fatal | debug to error |
| What it adds to the build | itself, its two small modules are in already | itself and Uber's multierr | nothing, it is Go's |
| Takes lines from code that speaks slog | `zerolog.NewSlogHandler` | `zapslog` | is it |

zerolog it is. All three would carry this log, which is a few lines a
second at most. What tips it to zerolog: it allocates nothing per line,
so the steps of a play cost nothing measurable while the play runs. It
brings only itself into the build, since the two modules it needs are in
it already, and it has a trace level below debug for lines that come
with every frame. Since 1.35 it also takes slog's lines. Wails, the
library that runs the app's window, logs through slog, and its lines go
the way every other line goes, into the same file, where Settings hears
of them as they come. A panic Wails catches is an `error` line
from `wails` with its `stack`, and the app goes on.

What a library or net/http says through Go's standard log is a `warn`
line from `app`, since nobody reads the standard error of a Mac app
opened from Finder. Our own code never writes there, which the lint in
`.golangci.yml` holds. An engine the app makes outside a job, to draw
captions, read frames, measure the loudness, probe a video, keep the
model, check the setup or read a recording, writes through `engineLog`:
each line at its level, a detail at `debug`, under its part and the
video.

## What a line holds

Each line is one JSON object, so it can be filtered by any field rather
than read with the eye:

```json
{"level":"debug","time":"2026-10-10T22:41:07.512+02:00","run":"9f3a01","from":"window","video":"start.mp4","act":"a41","msg":"video preview: the first frame and sound are in, waiting for the sound card"}
```

| Field | What it is |
| --- | --- |
| `time` | the moment, to the millisecond, with the Mac's offset from UTC |
| `level` | `error`, `warn`, `info`, `debug` or `trace` |
| `run` | one start of the app, so a restart is seen and two runs never mix |
| `from` | the part that wrote it: `app`, `window`, `files`, `decoder`, `schedule`, `llama-server`, `jobs`, `edits`, `updates`, `levels`, `model`, `setup`, `report`, `captions`, `training`, `wails` |
| `video` | the video it is about, by file name, where there is one |
| `act` | what the person did that led to it, see below |
| `msg` | what happened, in words |

Other fields come where they mean something: `stream` for the frames,
`job` for a search or a render, `clip`, `edge`, `word`, `at` and
`reset` for an edit to a clip, a word by when it starts and never by what
it reads, `removed` for a word corrected to nothing, `out` and `back` for
how many words a caption edge took out and put back, `ms` for how long
something took,
`status`, `bytes` and `said` for a call, `pid` for a line a program
the app started wrote, the decoder or llama-server, `build` when the app
starts,
`plans`, `clips` and `cards` for the cards of what was said, how many
and never what they read.

### Acts

What the person did is the thread a fault is followed by. Each act is a
line at `info` with a short id of its own: a video picked, added or
removed, play, pause, a jump of the playhead, a search started, a cut, a
render. Everything that act sets off carries its id, in the window, on
the Go side and in the decoder. The window tells the Go side of each act
the moment it happens, before the calls it makes for it, and the Go
side's lines carry the act it was told of last. A search or a render
keeps the act that asked for it, so its end, minutes later, is still
read with the click that started it.

So the report of a picture that never came reads as: the person picked
start.mp4, act a41. Then every line with `act=a41`: the workspace
opening, the stream from 46.064 s, the decoder's first frame at
46.124 s, and the queue still waiting for 46.084 s three seconds later.
Before acts, the lines of start.mp4 had to be matched up by time and by
guesswork.

### Levels

| Level | What it is for |
| --- | --- |
| `error` | something failed: a decoder that stopped, ffmpeg's errors, a call that failed, an exception in the window |
| `warn` | something went wrong and the app carried on: a play that has not started after 3 s, a call slower than 150 ms, an act that took over 150 ms to reach the screen, an edit of the clips that took over 100 ms |
| `info` | the acts, the app starting, a video opening, a job starting and ending |
| `debug` | the steps between: a stream opened, a first frame, the sound card's state, a decoder held and let go |
| `trace` | lines that come with every frame or every pull |

Everything from `debug` up is always written, see above. `trace` lines
go to memory instead of the file: the last 8000, about an hour of a
play, a few MB at most. A report carries them as
`logs/recent-frames.log`. A play that stutters is found by the pattern
over every frame, and that is exactly what happened just before the
person reported it, so nobody has to switch anything on beforehand and
do it all again. An early version had a **Detailed Log** switch in the
Help menu for this. The user took it out: a menu tick that changes nothing
on screen is a switch nobody can judge, and the one moment it is
needed is the moment it is too late to tick it.

### Lag

Lag is said where it is felt. An act that took over 150 ms from the hand
to the first frame drawn after it is a `window` line, which says how much
of that time the window was still busy with something else before it
heard the act: most of it means work in the window, little of it means
work the window waited on. A call to the Go side slower than 150 ms is a
`window` line `calls: ... took N ms`. An edit of the clips that took over
100 ms is an `edits` line, `an edit of the clips was slow`, with where its
time went in ms: `waited` for the edit before it of the same video,
`before` reading the files as they were, `edit` the edit itself with its
writes to the disk, and `after` reading them again. Plan row 2.242.
There is no line for a window that stood still with nothing pressed: a
timer that looked for it four times a second wrote almost nothing but
WebKit holding an app behind another to once a second.

When the app goes out of sight and comes back is a `window` line too,
`the app went out of sight` and `the app came back into sight` with
`away_ms`, from what macOS tells the window, so a glance in Mission
Control at a covered app is two lines a second or two apart. Coming
back also says what WebKit's processes used of the processor while the
app was away, in ms, `web_cpu_ms` for the page and `gpu_cpu_ms` for its
drawing, which is what keeping a covered app drawn costs. Either is left
out where WebKit does not say which process it is.

As each window opens, a `window` line with `window` set to `app` or
`report` says whether its web view stopped painting white behind the
page, a warning when that WebKit has no such setting.

```sh
# what took long enough to be felt
jq -c 'select(.msg | test("reach the screen|took [0-9]+ ms|was slow"))' app.log
```

### Captions

The captions of the video preview come as a layer for every frame shown,
so their lines are counted, not written one by one. Their part is
`captions`.

- The layers drawn are one line once the frames stop for 2 s: `caption
  layers drawn, those slower than a frame counted`, with `drawn`, `slow`
  and `slowest_ms`. It is `debug` when any layer was slower than a frame
  and `trace` when none was.
- A request for a layer that fails is a `warn` once, with its status and
  what the Go side answered. The same failure again within 10 s is not
  written, and the next line about it says how many times it came
  since. A layer that comes is no line at all.
- What the preview's engine says while it makes a caption file goes into
  the same log: how long the file took, why the words could not be
  measured, with ffmpeg's exit code, and a file with no pill while the
  highlight is on, which is a `warn`.
- The window gives up on a layer when it did not come twice, and on the
  lifted word when it did not come once, and says so once for each,
  `captions: a layer did not come` or `captions: the word lifted out did
  not come`, with the reason.
- A video whose frames cannot be read, on a drive that is not plugged
  in, is a `warn` once, `the video's frames are not known`. A drag on the
  clip timeline asks for the captions' look on every step, and the video
  is asked again only after 5 s, so a drag is not one ffprobe and one
  warning a step.
- A panic while drawing the captions or placing their words is an
  `error` with its stack, `the window's request stopped unexpectedly`,
  as is a panic in any request for frames, sound or fonts. A request
  that panics after its answer began is cut short where it stopped, and
  its line says so with the `status` and `bytes` that went out. A panic while
  the caption file is laid out, which outlives the request, is an
  `error` from `captions`, and the engine's stack follows it as a `debug`
  line.

## Reading a report

The log is JSON lines, read with [jq](https://jqlang.org). For example:

```sh
# every error and warning
jq -c 'select(.level == "error" or .level == "warn")' app.log
# everything one act set off
jq -c 'select(.act == "a41")' app.log
# the last run's lines about one video
jq -c 'select(.video == "start.mp4")' app.log
```

## The steps

1. Done. zerolog and lumberjack in place of the hand-written log: JSON
   lines, the levels above, `run`, `from` and `video`, and Wails's own
   lines, from info up, in the same file. Its debug lines are one for
   every request the window makes, which `files` has lines for already.
2. Done. Acts: every click and every key that is not typing is an act,
   named by the control it was on and never by words of the video. The
   window tells the Go side at once, so the Go side's lines carry the
   act the person is at, and a job keeps the act that asked for it
   however long it runs. Its start and end are lines of `jobs`.
3. Done. Report a Problem and the zip above, in a window of its own
   that **Bugs** opens since 2.244, with pictures. It is R.8 without
   the address. Its lines are `report`'s: the window opening, brought
   forward and closed, with how it closed, `window` for its red button
   or Cmd+W, `report` once a report is made and `app` with the app's
   window, each picture or recording attached or left out with the
   reason, a recording with its ending and length, and what ffmpeg said
   when it could not copy one, removed and put back, a draft kept from before, and the
   report made with how many characters and pictures, never what was
   written.
4. Under way, plan row 2.189. **Dictate** beside the field: the person
   says what happened, and the speech model on the machine writes it
   into the field while they talk, to be corrected there, see Report a
   Problem in
   [APP.md](APP.md). Its lines are `listen`'s, with the number of the
   `recording` and, like a job, the act that started it. They say how
   long it was, how many words, how many passes of the speech model and
   the slowest, never what was said. Every pass is a `trace` line, and a
   pass slower than the words should appear is a `warn`, once. Questions
   from the model about what is missing come after.

The Updates page writes lines of `updates`: a channel picked, the build
a check found for it and the build running when that is the newest,
the build ready for Relaunch, a check or a download that failed with
the reason, and the channel's own entry when it was newer than the list
and offered in its place, with both versions, or, at `debug`, why it
was not taken when it could not be read or was refused. Before this nothing of it
reached the log, so a pick that came back as the build before could not
be told apart from one that found nothing newer.
