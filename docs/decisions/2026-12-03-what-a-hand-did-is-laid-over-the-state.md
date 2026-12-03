# What a hand did is laid over the video's state

3 December 2026, for the issue of a clip made by hand losing its card
for a frame as it is written, in one pull request. It carries
[A video's state in one session](2026-10-30-a-videos-state-in-one-session.md)
on, and replaces how that record held states back while an edit was
written.

## The problem

The issue, after two fixes that each closed one order:

> The clip on its way and the clip it became are one choice, changed in
> the same update that changes the list, so no frame can show neither.

The user, asking for this round of work:

> Our objective should always be to actually minimize complexity in the
> front end, because its purpose is to just be some type of dumb
> representation layer.

What was found on the code as it is, by reading it:

- The cards on their way are built from two lists merged by id in
  `Episode.svelte`, `wayJobs`: the jobs of the newest state the video's
  session kept, and the jobs of the app-wide store the session lacks.
- The session holds every state back while an edit of a clip is written,
  `holds` and `waiting` in `session.svelte.ts`. The store does not: it
  takes the jobs of every state at once.
- A press of I or O answers with the job alone, which only the store
  takes.
- So while an edit is written, a clip made by hand has its card from the
  store. When the state that holds its clip comes, the store takes the job
  as done and the card goes, while the session still holds that state, and
  its clip is not in the list yet. That is a frame with neither.
- The same happens without an edit for a state older than an edit's
  answer, which the session passes over and the store takes.
- The incidents in the issue trimmed a clip by dragging its edge, which
  saves through `put` and holds nothing. So this order is one found by
  reading, and whether it is the order of those incidents is not known.

## Five simulations

Each worked through on the code as it is, from one principle.

### 1. Who may know about whom

The workspace should know a video's work from one place, the video's
session, and the session from one sender, the Go side. Today it knows
two, and merges them with a rule of its own.

- Moves: the five presses that start a video's work, `Search`, `Render`,
  `Transcribe`, `MakeClip` and `Continue`, answer with the video's state
  read once the job is queued, like the seven calls that already do. The
  session takes it, and the cards come from `session.jobs` alone.
- Names crossing Go to window: 5 calls answer `Job` before and 0 after,
  7 answer `VideoState` before and 12 after.
- Built and measured: a press of O on a video of an hour with 30 clips of
  8 parts, a Go benchmark, five runs each, took 0.017 ms on main and
  0.716 ms with the state read, 43 times as long, before the state of 30
  clips is sent to the window and read there. A cost on every press for
  something the window can say with one job.
- Left over: the session still holds states while an edit is written, so
  a press during an edit is held too. This design needs the next one.

### 2. Where state lives

The session is where the video's state lives in the window. What it shows
should be the newest state, with what a hand did and the Go side has not
answered laid over it, the way a pick and a window put somewhere already
work, `Hand`. An edit of a clip is the one change that holds the whole
state instead, every clip, every job and the status with it, for one
clip's sake. A press is the one change that goes around the session.

- Moves: an edit lays the clip as the hand left it over the newest state,
  by its key, until its write answers. A press lays the job the Go side
  answered with over the state's jobs, until a state kept was read after
  it, which holds the job or has forgotten it. Every state is taken.
  `holds`, `waiting` and `waitingFresh` go, and the merge in the window
  goes with them.
- Names: the window's sources of a video's cards go from 2 to 1. The
  session has 3 fields less and 4 more, the clips and jobs as the state
  sent them and the clips and jobs a hand laid over them. The calls to Go
  stay as they are.
- Cost: `session.svelte.ts`, its test, and the presses in `Episode.svelte`
  calling the session's `start` in place of the store's `startJob`.

### 3. What changes together

A card and its clip change together, so they must come from one update.
Keep the session as it is and make the store change with it: a video with
an open session has its jobs taken by the store only through the session,
so the store holds them back while the session does.

- Moves: the store's own listener skips videos whose session is open, and
  the session passes the held states on once it takes them.
- Names: the store learns which sessions are open, a name from the
  window's app-wide part to one video's part, against the direction the
  layers run in.
- Left over: the merge stays, and so does the press going to the store
  alone. The sidebar lags for as long as an edit is written. And a card
  made during an edit stays as running after its clip is written until
  the edit answers.
- Cost: about 30 lines, and one more rule in the window.

### 4. What runs together

The order on the Go side: a video's news is read at most four times a
second, an edit is written under the plan's lock, and a clip made by hand
is written on its own lane. Order them at the source instead: no state of
a video is sent while an edit of it is being written, and a press of I or
O answers once the next state is sent.

- Moves: `videoNews` waits on the plan's lock, and `MakeClip` waits for
  the news.
- Left over: a state read before an edit and still on its way to the
  window when the hand moves comes after it anyway, so the window keeps a
  rule for it. A press that waits for the news answers up to a quarter of
  a second later.
- Cost: a lock between the news and the edits, and the merge stays.

### 5. What a test has to build

The window builds the cards from jobs, `arriving.ts`, so a test of the
cards has to build jobs, a store, a session and states in the right
order, and every test so far made one order happen and missed the next.
Make the cards something the Go side sends: a list in the state, worked
out in Go from the jobs, the way the clips are. A test of the cards is
then a Go test of the state, and the window draws a list.

- Moves: `arriving.ts`, about 180 lines, and the words of each card move
  to Go. `VideoState` gains the cards. The press still answers with a job,
  so its card shows only with the next state, up to a quarter of a second
  late, unless the press answers with the state, which is simulation 1
  and its cost.
- Names: the window reads 1 list of cards in place of the jobs and 12
  fields of each.
- Left over: it does not keep a card and its clip in one update by itself,
  that still needs the session to take every state. It is the right next
  step for a window that holds no rules, and a change of its own.
- Cost: two pull requests, the cards in Go and the window drawing them.

## What converges

Kept, because it came back in most of them:

- **The cards come from the state the clips come from, and from nothing
  else in the window.** 1, 2 and 5. The merge goes.
- **The session takes every state.** What a hand did and Go has not
  answered is laid over the newest state: a pick, a window, an edit and a
  press alike. 1 and 5 need it, and 2 is it.

Dropped:

- The press answering with the whole state, 1. It does what laying the
  job over does, at 43 times the cost of a press.
- Holding the store back with the session, 3. It keeps the merge, makes
  the store know the sessions, and leaves a done card on screen.
- Ordering the news and the edits on the Go side, 4. The window still
  needs its rule for a state on its way, and the press answers late.
- The cards worked out in Go, 5, for now. It is the next step, logged as
  an issue, and needs the session to take every state first.

## The decision

![The window takes a video's work in one place](../diagrams/interface.svg)

The layers do not change. Inside the window:

- `EpisodeSession` takes every state of its video that is newer than what
  it has and than the newest edit's answer.
- An edit lays its clip over each state until its write answers. An
  answer older than the state on screen, or than a later edit's answer
  that came first, changes nothing.
- `EpisodeSession.start` sends a press through the store's `startJob`,
  and lays the job it answers with over the state's jobs until a state
  read after it is kept.
- The cards on their way are `arriving(session.jobs)`.

The Go side does not change.

## What follows

- It costs nothing a person waits on: no call more, and no state held. A
  state that comes while an edit is written is taken with one clip laid
  over it, where it was held before.
- It buys one source for the cards, three fields and the merge less, and
  no frame with neither for this order.
- It would be wrong if a state taken while an edit is written showed the
  edited clip as it was before the edit, or if a card left before its
  clip came. The session's test plays both orders, and the walk "a clip
  made with O while a thumbnail is written keeps its card until its clip
  comes" plays the second against the real Go side.
