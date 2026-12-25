# The video preview's frames are of one file

25 December 2026, for the issue of a video exported again under its name while it is open, in one pull request with two other issues. It builds on [The app in step with its files](2026-11-01-the-app-in-step-with-its-files.md), [One episode per video](2026-11-03-one-episode-per-video.md) and [Go names the frames the window keeps](2026-12-08-go-names-the-frames-the-window-keeps.md), which stay.

## The problem

The issue, from the architecture review of December:

> A video exported again under the same name while it is open shows old and new frames mixed in the video preview, while the render uses the new file.

It was read from the code. Before this change it was made to happen, with the real decoder:

- A video open in the video preview is replaced by another, by a rename and by writing over it. Every frame looked at before is still the old file's, and so is a frame next to them, in both ways of replacing it, `TestAVideoReplacedWhileOpenShowsOnlyTheNewFile`.
- In the app itself, driven against the real Go side, the paused picture and three steps either way with the arrow keys all stayed the old file's, the walk "a video exported again under its name while it is open shows only the new picture".

Three things hold the old file, and each has a life of its own:

| what | where | lets go of the old file |
| --- | --- | --- |
| the decoder's open cursors, up to three of picture and two of sound | `engine.EpisodeFrames` | when it stands unused for a minute with nobody holding it |
| the frames kept, up to 192 MB, by grid, size and frame | `engine.Schedule` | the same, by a third map keyed by the decoder |
| the frames the window keeps, up to 192 MB, and the cards' | `AppFrames` in the window | when the workspace goes to sleep |

`previews` in the app keeps the first two in three maps beside each other, the decoders by path, the holds by path and the schedules by decoder. Everything else that is read from a video, its probe, its transcript, its loudness, already goes by the file's stamp, `fileio.Stamp`.

## Five simulations

### 1. Where state lives

The issue's own proposal: the decoder and the schedule hang off the video's `engine.Episode`, which has the file's stamp and is let go by `Machine.Forget`.

- Moves: `decoder`, `schedule`, `closeDecoder`, `hold`, `release`, `spare`, `reap` and `decodersSpare`, about 150 lines, into the engine. How many decoders may stand for workspaces that sleep, and how long, is the app's rule about its ten workspaces, so it would be handed in or left behind.
- Crosses: 5 names from the app to the engine, hold, release, the frames, the bound and the reaper, where 3 cross now, `EpisodeFrames`, `NewSchedule` and their two closes.
- `Episode` holds reads, which are values that anybody may drop. A decoder is a program that has to be stopped. The machine's one lock, which every read of a transcript takes, would guard starting and stopping programs too.
- The window's frames stay as they are, so it does not fix the picture on screen by itself.

### 2. What changes together

The decoder, its schedule and the file they read change together and are never apart, so they are one record, `videoFrames`, one for each video in `previews`, with the holds. Every ask for frames looks at the file's stamp first and makes the pair again when it is another.

- Moves: three maps become one of records. `schedule` and `closeDecoder` go, since the schedule is made with its decoder.
- Crosses: nothing new. `framesOf` answers with both, where two calls did, with a moment between them in which a decoder could be closed and then given a schedule nobody would close.
- Cost: one `stat` for each request, beside the one that checks the file is there.
- The window's frames stay as they are, as in 1.

### 3. Who may know about whom

The decoder knows its file, and nobody else has to. `framefairy-frames`, or `EpisodeFrames` around it, looks at the stamp before each cursor is taken and opens the file again.

- Moves: nothing in the app. The schedule has to hear of it to drop its frames, one name back from the decoder to the schedule, and the window from the schedule.
- A frame kept needs no decoder, so the schedule would look at the stamp as well. Two places ask the same question and can get two answers.

### 4. What runs together

`reconcile` already hears of every change of a video's files. It tells `previews`, which closes the pair, and the window.

- Moves: one call in `reconcile`.
- What it leaves: the watch is a hint. It comes a moment late, and on a drive that says nothing it comes when the app is brought to the front. Until then the old and the new mix, which is the issue with a shorter life. The one-episode record chose stamps over hints for the same reason.

### 5. What a test has to build

A test should be able to say which file a frame is of. Every request and every answer carries the file's stamp, the way they carry the grid, and a request for another file than there is now is refused.

- Moves: the window sends the stamp of the source it read with each of nine routes, and Go checks it.
- It is the strictest: the window can never put up a frame of a file it did not read. It costs a field on nine routes and a new way for each of them to fail.
- What it shows: the window has a picture it read, `source`, and everything it draws, the queue, the table of frames and the kept frames, is of that reading. When the file is another, the reading is another.

## What converges

- **The pair is one thing, made of one file.** In 1, 2, 3 and 5. The record of 2 holds it, in the app, because how many decoders stand is the app's rule and because a program to stop is no read to drop.
- **The stamp decides, looked at with each ask.** In 1, 2, 3 and 5. The hint of 4 only brings the news to the window sooner.
- **The window's queue is of one reading of the source.** From 5, and needed by 1, 2 and 3. The state says which file the video is, the source says which file it was read from, and when they differ the window reads the source again and opens a new queue, as it does when a workspace wakes.

Dropped:

- **The stamp on every route**, from 5. Between the moment the file is replaced and the window's new queue, Go already answers from the new file alone. The window lets go of the old file's frames with the first answer from the new file, because the new schedule's namings of what the window keeps are newer than any of the old one's, `Schedule.Follows`. What can stand from before is the picture on screen, until the next frame is asked for, and the frames on the clip cards, until the new queue.
- **The decoder on the `Episode`**, from 1. It is the better home the day the command line plays a video. Nothing else asks for it.

## The decision

Three layers, each using only the ones under it:

1. **The window.** A `FrameQueue` is of one reading of the source. `Episode.svelte` reads the source again when the state's `file` is another than the source's, and `Player.svelte` opens a queue for it. Where the drive tells the app nothing of its changes, the app reads its library as it is brought to the front, and the workspace reads its video again when the library names another file.
2. **The video's frames**, `videoFrames` in `cmd/framefairy-app/frames.go`, one for each video: the decoder, its schedule, the stamp of the file both read, and how many workspaces hold it. `framesOf` gives them, and makes them again when the stamp is another.
3. **The decoder and the schedule**, as before. A decoder closed for a new one is retired, `EpisodeFrames.Retire`, so a request that still has it ends rather than start the old program again.

## What follows

- A file still being written is another file each time it is looked at. An MP4 or MOV cannot be read before it is whole, so the video preview keeps what it shows until the last write, and frames asked for meanwhile do not come.
- It was wrong if the log says "the file is another now" of a video nobody replaced, which a drive that numbers its files anew on each look would bring.
