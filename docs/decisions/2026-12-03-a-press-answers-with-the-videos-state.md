# A press answers with the video's state

3 December 2026, for the issue of a clip made while the video plays
losing its card for a frame as it is written, in one pull request. It
carries [A video's state in one session](2026-10-30-a-videos-state-in-one-session.md)
to the presses that start a video's work, and replaces how that record
held states back while an edit was written.

## The problem

The issue, after two fixes that each closed one order:

> The clip on its way and the clip it became are one choice, changed in
> the same update that changes the list, so no frame can show neither.

The user, asking for this change, after the window had again grown a rule
of its own:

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
  its clip is not in the list yet. That is the frame with neither.
- The press itself is the other way in: a job that only the store has is
  a card the state the clips come from knows nothing of. ARCHITECTURE.md
  says the cards on their way come from the jobs of the state the clips
  come from, and the merge breaks it.

The window has four ways a video's work reaches it: the states Go sends,
the answers of the seven calls that already answer with the state
(`State`, `ChooseClip`, `ChooseWindow`, `PlaceWindow`, `SetSearch`,
`RemoveWork`, `PutWorkBack`), the answers of the five presses that start
work (`Search`, `Render`, `Transcribe`, `MakeClip`, `Continue`), which
answer with a job, and the edits of a clip, which answer with the clip.

## Five simulations

Each worked through on the code as it is, from one principle.

### 1. Who may know about whom

The workspace should know a video's work from one place, the video's
session, and the session from one sender, the Go side. Today the
workspace knows two, and merges them with a rule of its own.

- Moves: the five presses answer with the video's state read after the
  job is queued, like the seven calls that already do. The store's
  `startJob` takes the state, and the session takes it with it. The
  cards come from `session.jobs` alone, and the merge goes.
- Names crossing Go to window: 5 calls answer `Job` before and 0 after,
  7 answer `VideoState` before and 12 after. Sources of a video's jobs the
  cards read: 2 before, 1 after.
- Left over: the session still holds states while an edit is written, so
  the press answer of a clip made during an edit is held too, and its
  card shows only once the edit answers. A click that does not show at
  once breaks a rule of the interface. So this design needs the next one.
- Cost: 5 Go methods, their bindings, 7 calls in the window, the preview's
  stand-in for the Go side.

### 2. Where state lives

The session is where the video's state lives in the window. What it shows
should be the newest state, with what a hand did and the Go side has not
answered on top of it, the way a pick and a window put somewhere already
work, `Hand`. An edit of a clip is the one change that holds the whole
state instead, every clip, every job and the status with it, for one
clip's sake.

- Moves: an edit lays the clip as the hand left it over the newest state,
  by its key, until its write answers. Every state that comes meanwhile is
  taken, with the clip laid over it. `holds`, `waiting` and
  `waitingFresh` go. The rule that no state read before an edit's answer is
  taken after it, `floor`, stays. An answer older than the state on screen
  changes nothing, because the state already holds it.
- Names: 3 fields of the session go, 2 come, the clips as the state sent
  them and the clips a hand changed.
- Left over: with nothing held, the store and the session take the same
  states, so the merge takes nothing from the store that the session has
  not. But a press still answers with a job only the store takes, so the
  merge stays for the frames between a press and the next state.
- Cost: `session.svelte.ts` and its test.

### 3. What changes together

A card and its clip change together, so they must come from one update.
Keep the session as it is and make the store change with it: a video with
an open session has its jobs taken by the store only through the session,
so the store holds them back while the session does.

- Moves: the store's own listener skips videos whose session is open, and
  `take` in the session passes the held states on once it takes them.
- Names: the store learns which sessions are open, a new name from the
  window's app-wide part to one video's part, against the direction the
  layers run in.
- Left over: the merge stays, and so does the press answering with a job.
  The sidebar, which reads the store, lags behind for as long as an edit
  is written. And a card made during an edit shows from the press, but
  stays as running after its clip is written until the edit answers.
- Cost: the smallest diff, about 30 lines, and one more rule in the
  window.

### 4. What runs together

The order on the Go side: a video's news is read at most four times a
second, an edit is written under the plan's lock, and a clip made by hand
is written on its own lane. Order them at the source instead: no state of
a video is sent while an edit of it is being written, and a press of I or
O waits for the next state before it answers.

- Moves: `videoNews` waits on the plan's lock, and `MakeClip` answers once
  its state is sent.
- Left over: a state read before an edit and still on its way to the
  window when the hand moves comes after it anyway, so the window keeps a
  rule for it either way. A press that waits for the news answers up to a
  quarter of a second later, and a click that shows late is the problem
  `startJob` exists for.
- Cost: a lock between the news and the edits, the lane of a clip made by
  hand waiting on it, and the merge stays.

### 5. What a test has to build

The bug needs four things at once to show: a clip being edited, a clip
made by hand, its job ending, and a state held back. Every test of it so
far made one order happen and the next order was the one that failed.
Make the frame with neither impossible to build: one list for the cards
and one for the clips, from the same object, so no test can put them out
of step.

- Moves: what 1 and 2 move. A test of the session then needs a store, one
  state with the card and one with the clip, and an edit in between, and
  checks that every state taken shows the card or the clip. The walk
  holds an edit's answer while a clip made by hand is written.
- Also tried: the cards worked out in Go, a list in the state in place of
  `arriving.ts`. It removes the window's last rule about jobs, but it is
  a second change of its own, about 180 lines of the window and the text
  of every card moved to Go, and it is not what keeps the card and the
  clip in one update. Kept as a next step, not done here.
- Cost: what 1 and 2 cost, and their tests.

## What converges

Kept, because it came back in most of them:

- **The cards come from the state the clips come from, and nothing else.**
  1, 2 and 5. The merge in the window goes.
- **A press answers with the video's state**, the way every other call
  that changes a video does. 1 and 5. The five presses, not only I, O and
  Continue: `asked` in the window sends Search and Continue alike, and two
  shapes of answer for one kind of call would be a rule to know.
- **The session takes every state.** What a hand did and Go has not
  answered is laid over the newest state, for an edit as for a pick and a
  window. 2 and 5, and 1 needs it.

Dropped:

- Holding the store back with the session, 3. It keeps the merge, makes
  the store know the sessions, and leaves a done card on screen.
- Ordering the news and the edits on the Go side, 4. The window still
  needs its rule for a state on its way, and the press answers late.
- The cards worked out in Go, from 5. Worth doing, as a change of its
  own.

## The decision

![The window takes a video's work in one place](../diagrams/interface.svg)

The layers do not change. Inside the window:

- `EpisodeSession` takes every state of its video that is newer than what
  it has and than the newest edit's answer. An edit lays its clip over
  each until its write answers.
- `JobStore.startJob` sends a press and takes the state it answers with.
  The session's `start` does the same and keeps the state too.
- The cards on their way are `arriving(session.jobs)`.

On the Go side, `Search`, `Render`, `Transcribe`, `MakeClip` and
`Continue` queue the job as before and answer with `State` read after it.
The queueing itself keeps its name in lower case, `search`, `render`,
`transcribeWhole`, `makeClip` and `carryOn`, which the tests and the
probe call.

## What follows

- It costs one read of the video's state for each press. Measured with
  `BenchmarkTheStateOfAVideoWithAChosenClip`, about 0.2 ms with two parts
  and 0.3 ms with eight, against a press that waited on the queue's lock
  before as well. The card shows in the frame the answer lands in, as the
  job did.
- It buys one source for the cards, three fields less in the session, and
  the frame with neither gone for this order and for the press.
- It would be wrong if a state taken while an edit is written showed the
  edited clip as it was before the edit. The session's test plays that
  order, and the walk plays it against the real Go side.
