# Only taking a video in makes its folder

25 December 2026, for the issue of a removed video whose work folder comes back, in one pull request with two other issues. It builds on [The app in step with its files](2026-11-01-the-app-in-step-with-its-files.md), which stays.

## The problem

The issue, from the architecture review of December:

> A video's parts in the app have no one owner, and reading its state writes files. So removing a video can make its work folder again.

It was read from the code. Before this change it was made to happen: a video is removed with its files while a state of it, asked before, still waits for ffprobe. The removal ends, the state goes on, places the window and keeps it, and the folder is there again with `chosen.json` in it, `TestAStateStillReadAsAVideoIsRemovedMakesNoFolder`.

It is the seventh of its kind in two months: a caption file twice, a draft of a report, the loudness measuring, the clip chosen, and two whose writer was never found. Each fix added one name to one of two lists of what a removal stops, or to the walks' bridge. A part that forgets to join a list brings the folder back.

Two facts are behind all seven:

- **Anything could make the folder.** `MakeDir` made every missing folder down to the one asked for, the work folder among them, and nine places call it. Three more asked for the work folder by name: the clip chosen, the label and a job's log.
- **The folder was emptied where it stood.** A file written meanwhile failed the deletion with "directory not empty", and left half a folder of a video that stayed in the library.

## Five simulations

### 1. Where state lives

The issue's own proposal: one object for each video in the app, made on Add and ended on Remove and quit, with its parts under one context and one wait group.

- Moves: about 16 maps keyed by path into one, in 14 files. Every binding first gets the object and holds it while it works.
- A removal waits for whatever holds the object. A state that waits for ffprobe on a slow drive would hold the removal for as long, or be cut off in the middle of what it writes.
- It covers what is started through the object. The engine's own goroutines, like a caption file made after its request is gone, are the machine's, so they need the list again.

### 2. What changes together

The folder and the right to write into it: a gate in the engine, one for each work folder, that every write goes through and that `DeleteWork` shuts. It is `HoldPreviews`, which the caption files have, for everybody.

- Moves: every write into a work folder, about 40, behind the gate.
- The gate has to stay shut for good after the deletion, so it is a list of the folders that are gone, in memory, which Add has to clear.
- A folder deleted in Finder shuts no gate, so that way back stays open.

### 3. Who may know about whom

Reading only reads: the decisions `State` takes, the window placed, the clip chosen and the transcription started, move to the calls that change something.

- Moves: the window's fitting, `chosenFor` and `hearChosen` out of `State`, and a new moment for each of them, since a state is asked exactly when something changed.
- It closes one of the writers. The loudness and the caption files stay as they are.
- It is worth doing for its own sake one day, and it is no answer to the folder.

### 4. What runs together

The deletion takes the folder away in one step: a rename to a name beside it, and then the deletion there, where nobody looks for it.

- Moves: 15 lines in `RemoveFolderIn`. `HoldPreviews` goes, with its map of folders held and the wait for them, since a caption file made meanwhile finds no folder.
- It ends "directory not empty". On its own it does not keep a writer from making the folder again a moment later.

### 5. What a test has to build

A test should need no list of the writers. The folder itself says whether a video may be written for: a write goes into a work folder that is there, and only taking a video in makes one. The disk answers, and it answers the same for a folder removed in the app, deleted in Finder or gone with its drive.

- Moves: `MakeDir` makes the folders inside a work folder one at a time and never the work folder itself, the way the caption files' own `foldersIn` did, which goes. `MakeWorkDir` is what makes it, called by Add, by the putting back of what was kept, which is part of Add, and by a run of the command line.
- Crosses: nothing. Every writer calls what it called before and gets an error where it got a folder.
- A test that works on a video has to add it first, as the app does.

## What converges

- **The folder is made in one place**, from 5. A new part that asks `MakeDir` keeps the rule without knowing it. One that calls `MkdirAll` would break it, so the linter refuses that in the engine and the app, and a line that makes a folder no video has says whose it is.
- **It goes in one step**, from 4. With 5 it leaves no moment in which a write can bring the folder back or fail its deletion.
- **The lists stay for what they are good for**: a removal still stops the jobs and the loudness, so nothing works on for a video that is gone. What a list forgets now costs a little work done for nothing, and no longer a folder.

Dropped:

- **The object for each video**, from 1. Its reason was the folder, and the folder no longer needs it. The maps by path are many, and moving them together is a change of its own, with a reason of its own to be found first.
- **The gate**, from 2, which is the disk's own answer kept a second time in memory.
- **A state that only reads**, from 3, for the reason given there.

## The decision

Three layers, each using only the ones under it:

1. **Taking a video in and letting it go.** `markAdded` and `PutBack` for the app, `execute` for the command line, make the work folder with `engine.MakeWorkDir`. `DeleteWork` takes it away.
2. **Whatever writes for a video**, the jobs, the plans, the clip chosen, the label, the loudness, the captions and the shorts, asks `engine.MakeDir` for its folder and gets `ErrNoWorkFolder` when the video has none.
3. **The disk**, through `fileio`. `Mkdir` makes no folder in one that is not there, and `RemoveFolderIn` moves a folder aside before it empties it.

## What follows

- A video in the library whose folder is gone gets nothing written until it is let go, which the watch on its folder does at once. A job asked for in that moment fails with "the video's folder is gone".
- A folder whose content was deleted in Finder and which itself was left is still told by its missing mark, let go and cleared, as before.
- An app that ends in the middle of a deletion leaves a hidden folder, `.<video>.framefairy.removing`, beside the video, where it left half a work folder before. The next start finds the video without its folder, lets it go and takes what was left aside away.
- It was wrong if a work folder is ever found that holds no `added.json` and that nobody emptied.
