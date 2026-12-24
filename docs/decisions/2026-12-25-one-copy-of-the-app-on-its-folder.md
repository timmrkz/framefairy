# One copy of the app on its folder

In 28 words: the app locks its folder first of all. A second copy brings
the first forward and ends, and no build goes in under an app that is
open.

## The problem

The user, 24 December 2026: "implement all of the changes that make the
update mechanism better and faster and more reliable". This is one of
them, read in the code as it was:

- **A build could go in under an open app.** The step that puts a build in
  place waits for the process that quit, and then starts the new program
  once to see that it loads, which takes seconds. An app opened again in
  that time had its bundle moved from under it, and went on with the
  llama-server and the libraries of another build. The undo of a build that
  did not start had the same hole.
- **Two copies wrote over each other.** macOS brings the running app forward
  when the same app is opened again, but not when it is started from
  another place, by `make run` or another `.app`. The store reads
  `library.json` once and writes it whole from memory, so each save of one
  copy takes back what the other saved.

## Five simulations

### 1. Who may know about whom: Wails' single instance

Wails has `SingleInstance`: a locked file in the temporary folder, and a
message to the first copy.

- Layers: unchanged. Names that cross: none.
- What moves: the log, the trial of a build and the store are opened before
  `application.New`, so what it is made of would move over them.
- Cost: few lines. But macOS clears files of the temporary folder nobody
  touched for some days, and an app left open longer loses its lock with
  the file. It says a name is taken, not a folder, and the step that moves
  the bundle knows nothing of it.

### 2. What changes together: the store refuses

Opening the store takes the lock.

- Layers: unchanged. Names that cross: closing a store, wherever one is
  opened, in most tests twice on one folder in memory.
- Cost: the most, and the log and the trial come before the store and stay
  open to both copies.

### 3. Where state lives and how long: a lock as long as the process

`main` locks a file in the app's folder first of all and holds it until the
process ends. The system lets go of it however that happens. The step that
moves the bundle takes the same lock.

- Layers: only the app's Go side. Names that cross: none.
- Next changes: whatever else comes into the folder is held by it too.
- Cost: one file of about 200 lines, and the system's own lock, `flock`.

### 4. What runs together: both copies run and share

Every save reads the file again under a lock, changes it and writes it.

- Layers: unchanged. Names that cross: none.
- What moves: every read of the settings and the library goes to the disk.
- Cost: two copies that transcribe the same video at once, which nobody
  asked for, and it says nothing about the bundle.

### 5. What a test has to build: the process id in a file

The open app writes its process id, and whoever comes looks whether it
runs.

- Layers: as 3. Names that cross: none.
- Cost: testable with a text file. But a copy that crashed leaves its id
  behind, the system gives that number to another program later, and every
  start after that is refused.

## What converges

- One copy, not two that share: 1, 2, 3 and 5.
- A lock the system holds, so a crash leaves nothing behind: 1, 2 and 3.
- On the folder, since the folder is what is hurt: 2, 3, 4 and 5.
- Before the first file of the folder is opened: only 3.

## The decision

Number 3.

```
the app       main.go      onlyCopy, first of all that main does in the folder
the step      install.go   aloneIn, while it moves the bundle
the undo      trial.go     the same
all three     running.go   the lock, what its holder says it is, the refused copy
the system    open.lock in the app's folder, let go of as the process ends
```

One holds the folder at a time, and writes into the file what it is and its
process. What a start does depends on the holder:

- **An open app** is called forward with a signal, and the second copy ends.
  It writes nothing, not even the log. The signal is `SIGCONT`, which does
  nothing to a program that does not listen for it.
- **An app on its way out** is waited for, up to a minute, so an app opened
  right after quitting opens.
- **A build going in** is waited for too, and the app then opens the build
  that went in.
- **None of them in time** is an alert that says which it is.

With a copy open the step moves nothing, and that copy finds the build
again. A disk that takes no lock is a line in the log, and the app opens
and updates as before. A build on trial that cannot be undone goes on
starting: ending it would leave no app that opens at all.

## What follows

- `make run` while the app is open brings the open app forward and says in
  the terminal to quit it first.
- Relaunch waits for as long as the app takes to quit. It gave up after a
  minute, and an app slower than that ended with no app open.
- A start opens and locks one file more.
- It was wrong if the app does not open while no copy of it runs, or if a
  new build does not come up after Relaunch.
