# A build made on the Mac

In 27 words: the button that checks for updates gets a second half. Its
icon turns the app from downloading GitHub's build to building the
channel's newest commit on this Mac.

## The problem

The user, 24 December 2026, about two other apps of theirs whose updaters
grew out of this one: "Could you figure out what the differences are
between the update mechanism that we implemented here and then implement
all of the changes that make the update mechanism better and faster and
more reliable [...] What I definitely want is that feature of building
commits on my machine with the dual button switches and all of the
interface changes that were made."

Read in the code as it was:

- **Everything goes through GitHub's Actions.** While they are down or
  slow there is no newer build at all, though the commit is there and the
  Mac the app runs on could build it.
- **The window worked out where updates stand.** `updates.svelte.ts` held
  the words of every state, the mark, the sidebar's dot and the names of
  the channels, a second place that had to know every phase Go has.
- **A state could be shown out of order.** An answer to a click and an
  event sent after it can arrive the other way round.
- **A pull request without a build was not on the list**, so nothing said
  that its first build was on its way or had failed.

## Five simulations

### 1. Who may know about whom: a second updater

A page of its own, Build, with its own state, job and progress.

- Layers: a new part beside `updating` on the app's Go side, and a new
  screen. Names that cross: a second state, a second event, 4 calls.
- Next changes: whatever changes about a build that is ready, how it is
  kept, goes in on quit or waits for a search, changes twice.
- Cost: two places that each think they decide which build comes next.
  Quitting with one ready in each has no right answer.

### 2. What changes together: one updater, two ways to get a build

`updating` looks, holds the build that is ready and offers Relaunch, as
before. Only the getting differs: a download through Wails' updater, or
`updates/build`, a package that asks git which commits there are, fetches
one and runs `make` in a copy of its own.

- Layers: `updates/build` beside `updates/` on layer 3, knowing nothing of
  the app. Names that cross: `Builder.Heads` and `Builder.Build`, and one
  binding, `SetUpdateMode`.
- Next changes: a new step of the build stays in `updates/build`. A new
  state is one more phase in Go and nothing in the window.
- Cost: every rule about which build is newer has to hold for a build
  that carries no signed order.

### 3. Where state lives: the way kept per channel

The way updates come is a property of the channel followed, so main can
come from GitHub while one pull request is built here.

- Layers: as 2. Names that cross: as 2, and the way in every channel of the
  list.
- Cost: the icon would turn over by itself when another channel is picked,
  which reads as the app changing its mind. The Mac is what can or cannot
  build, not the channel.

### 4. What runs together: always build here as well

The app starts the download and the build at once, and takes whichever is
whole first.

- Layers: as 2. Names that cross: none, no button either.
- Cost: every push to the channel takes the processor of the Mac for
  minutes, beside a search that needs it, and runs a pull request's build
  scripts nobody asked to run. Dropped.

### 5. What a test has to build: a program of its own

`framefairy build-app` builds a commit and leaves the app in a folder, and
the app runs it.

- Layers: a command of the command line. Names that cross: its flags and its
  output, read as text.
- Cost: easy to test by hand, but progress, stopping and what went wrong
  all cross as text, and the app has to ship or find a second program.

## What converges

- The build itself knows nothing of the app: 2, 3 and 5.
- One place decides which build goes in next: 2, 3 and 4.
- It asks git and never GitHub's API, which is what may be down: all five.
- The person picks it, since it runs what a pull request says: 1, 2, 3
  and 5.

## The decision

Number 2.

```
window   Split.svelte      the word half does the work, the icon half turns it over
         Updates.svelte    shows what Go says, and counts how long ago it was
app      updating          looks, holds the build that is ready, puts it in on quit
         building.go       which commit is next, and whether it is newer than the one running
         updatestanding.go every word, mark, dot and name the window shows
updates  updates/build     git, make and the finished app, for one commit
         updates/          the channel list, the download, the order of the builds
```

- **It is offered only where it can work.** The app looks once for git, make,
  Go, Node and Homebrew's Python, and for Xcode's command line tools. With
  one missing there is no icon.
- **The copy it builds in is its own**, in the user's caches. It keeps what
  `make` built, ffmpeg and llama-server above all, so only the first build
  is long. The programs of the app are built again each time.
- **One build at a time in the copy**, by a lock on a file every program of
  the build is handed open. An app that crashed leaves its build running,
  and the next one waits for that to end.
- **A build made here says so.** Its version ends in `-here`. GitHub's build
  of the same commit takes its place later, and any newer one does, never
  an older one.
- **A commit that did not build is not built again by itself**, only by
  Check, so a broken commit does not take the processor every minute.
- **Where updates stand is Go's to say.** The window keeps only how long
  ago a time was and which work Relaunch waits for. Every state carries a
  number, and the window leaves one older than what it shows.

## What follows

- **It is less checked than a build from GitHub.** It has not been through
  `check`, and carries neither the update key's signature nor the Developer
  ID. What stands in their place is that this Mac made it, from a commit
  fetched over HTTPS that only who may push to the repository can put
  there. Only pull requests on a branch of the repository are offered,
  never one from a fork. It runs the build scripts of that commit with
  nothing of the app's environment, but as the user, as `make` in a
  checkout does. So it is off until it is picked.
- macOS knows a program by its signature, so after a build made here it
  may ask again for the microphone and the keychain, and once more after
  going back to GitHub's.
- It takes room in the caches for the copy and what `make` built, not
  measured yet on a Mac.
- It was wrong if the icon is never turned, or if a build made here ever
  keeps a newer one from GitHub away.
