# Jobs

How the app runs work. Each piece of work is one thing in the code, the
way it is one thing for the person using it.

## Why it is built this way

A person does two things that take time: they ask for clips in a window
of an episode, and they render clips. Each is one piece of work to them,
and each either ends in something they can use or says why not.

Under that there are three steps, each with its own machinery and each
leaving something on disk that stays:

| step | what does it | what it leaves |
| --- | --- | --- |
| **hearing** | the speech model | the transcript, saved as it is heard |
| **finding** | the language model, and the engine framing each clip it names | the clips in the plan, as they land |
| **rendering** | the engine and ffmpeg | the finished shorts, one by one |

A search is hearing and then finding. A render is rendering. Each step can
fail, and each can be cut off by the app closing or the machine going
off, and what it left stays and is carried on from.

The code used to see it another way. The app ran a search as two jobs in
two lanes, a transcription and a Find clips job, and the Find clips job
watched the transcription in the other lane: it read the transcript file
once a second, looked at the transcription job every 20 ms, paused it when
it had heard the window, and started it again when it stopped. Renders
shared a lane with Find clips, so a render waited for a search and a
search for a render. A render lived only in memory, so the app closed
during one lost it with nothing said. And before a search job existed at
all, the interface held the search in memory while the transcript was not
there yet, and decided by itself when to ask for it and where the
transcription was to stop.

One search had its state in three places, each knowing a part of it:

| where | what it kept |
| --- | --- |
| the interface, in memory | a search asked for and not started, where the transcription stops, whether the first search has happened, and seven rules worked out from those |
| the app's Go side | two jobs in two lanes, the stop point of each transcription, which transcriptions a search paused, and thirteen functions that stitched the two jobs together |
| the work folder | `looked`, `search.json`, the transcript, the plans |

Every feature that touched finding clips had to find all three, and the
bugs of those weeks were each a place that was missed: a search asked for
before the transcript was there left no note, because that search only
existed in the interface's memory, and the app closing looked like
Cancel, because nothing could tell the two apart.

## What a job is

A job is one piece of work a person started, or the app started for them:
a **search**, a **clip** made by hand, a **render**, or the whole video
**transcribed** to its end from its menu, or by itself once the video is
added and again once a search or a clip made by hand of it has ended,
`transcribeRest` in `export.go`. It is owned by the
Go side. It has what it was asked for and a step it is in. An episode has
at most one search at a time, and any number of clips and renders.

A search goes **waiting**, **hearing**, **finding**, **done**. A
transcription of the whole video goes **waiting**, **hearing**, **done**,
and its hearing comes last: it gives the lane back to any search or clip
made by hand that asks to hear, and to a model being installed,
anything but another whole video asked after it goes first, and
it waits while a search finds, because it can take an hour and nobody is
waiting on it, see `wholeHearingTurn` in `lanes.go`. Its record is
`transcribe.json`, so an app closed while it hears says so in the
video's menu, and Transcribe video carries it on. Stopped with Stop
transcribing in the menu, it ends the way a search called off with Cancel
does: its record says stopped, what it heard stays, and the menu offers
Transcribe video again, after a restart too. A search or a clip made by
hand of the same video stops it too, and it is refused while they run,
`stopWholeLocked` and `makeWayForTranscribe` in `jobs.go`, the user's
report of 26 October, 12.27. Stopped that way it writes no stop in its
record. Once the search or the clip has ended, done, stopped by hand or
failed anywhere but in its transcription, the transcription carries on
by itself, `searched` in `export.go`. It does not when the transcription
failed or a person stopped it: that waits for Transcribe video. A
transcription the app closing cut off, whatever stopped it, carries on
once the app opens again, `transcribeCutOff` there.

A transcription also hears a part of the video by itself, for the clip
chosen, `hearChosen` in `export.go`, from the state the app
reads of the video. What it hears is said by its record, `Hears` in
`engine/jobs.go`, the one place that tells them apart:

- **A part of the clip not heard yet**, `transcribe-part`, which an edge
  dragged out, a cut put back, an undo or a redo can bring in. Somebody
  waits on its words, so it hears the way a clip made by hand does,
  ahead of everything else.
- **The stretch around a clip made by hand**, `transcribe-around`, so an
  edge dragged out finds its words there already and nobody waits. A
  minute on each side of the clip is kept heard. Once less than 30 s of
  it is heard on either side, both sides are heard to a minute again in
  one go, `engine.ClipAround`. It hears once the clip itself is heard,
  after every clip made by hand and part of a clip, and ahead of the
  searches: it takes the lane back from a search that hears, and does
  not wait while a search finds.

Each keeps a record of its own with the part in `from` and `to`, beside
the whole video's, so they run side by side: the whole video gives them
the lane and carries on once they are heard. A search does not stop
them. One of each is heard at a time, the next once the state is read
after it. A part is not asked for again after the same part failed or
was stopped, and one the app was closed on carries on by itself.

A clip made
by hand goes **waiting**, **hearing** where the transcript does not reach
far enough yet, **framing**, **done**. A render goes **waiting**,
**rendering**, **done**. Waiting is its turn behind
other work. A search whose window has been heard already goes straight
from waiting to finding.

Every job can stop before done in one of two ways:

- **Failed**, with the reason.
- **Stopped**, by Cancel or Stop transcribing. A search, a clip made by
  hand or the whole video heard is in the state `stopped` and says so
  where its work was, with **Continue**, the same way as one the app was
  closed on: what it did stays and it can be carried on, and an empty
  column after Cancel read as work that had vanished. A render called off
  goes, and its Render button carries it on.

A job whose record says it was running when the app starts was
**interrupted**: the app was closed or fell over. Nobody writes that
state. It is what a running job looks like to an app that did not start
it. It says so where its work was, with **Continue**, and so does a
stopped job, after a restart too. Each is a state of its own, `stopped`
and `interrupted`, so nothing has to read the step to tell them apart.
The sidebar gives both the colour of a warning, and a failed search the
colour of an error.

A job that stopped, was interrupted or failed is **settled** once it is
taken care of: Continue carried it on with a new job, a new Search or
Transcribe video took it up, its row was removed, or its video left the
library. It says nothing more, after a restart neither, because its
record goes or the new job's takes its place. A job is **cancelled**
when it is called off and nothing carries it on in this run of the app:
one still waiting in the queue, a render or a download called off, one
running when its video is removed, or work the app is closing on, which
its record brings back as interrupted the next time. Each of the two is a
state of its own, `settled` and `cancelled`.

**There is no Pause.** Pause and Cancel did nearly the same thing under
two names, and Pause only while transcribing. What made pausing worth
having was that it kept what was heard, and every step now keeps what it
left, however it stops. So Cancel is the one way to stop work, and nothing
done is done again:

- A search called off while hearing keeps the transcript it heard. The
  next search hears only what of its window is not heard yet.
- A search called off while finding keeps the clips that landed.
- A render called off keeps the shorts it finished.

Continue carries a job on from what it left. Hearing hears what of the
job's part of the episode is still not heard. Finding asks the model again for the whole window,
because an answer cannot be taken up halfway, and adds the clips still
missing to the ones that landed. Those stay as they are, edits and all,
and a clip of the new answer that keeps mostly their lines is left out.
An answer that was whole before the search stopped was kept, and is used
again without asking. Rendering renders the clips that are not finished
yet.

If using the app shows a pause is missed after all, it is a step that
stops without being called off, and adding it is small.

Two more kinds belong to a short that goes online, see
[UPLOADS.md](UPLOADS.md): the **words** of one clip, its title and its
description, written by the language model in the lane of finding, and an
**upload**. The app starts both by itself for what a person pressed, and
`uploads.json` keeps what was asked for, so neither leaves a record in the
run log: after a restart the app works out again what is still to do.

## Five lanes

The queue has a lane for each step's machinery: **hearing**, **finding**,
**rendering**, **framing** and **uploading**. Each runs one job at a time, and `lanes.go`
hands out the turns in the order they were asked for. A search asks for a
turn in the lane of each step as it comes to it, and lets the last one go.
A render is in the lane of rendering and waits for no search. A clip made
by hand places its crop in the lane of framing, so it waits for no search
either: a search places its own clips' crops in its turn of finding.

One rule is kept in `lanes.go`, where it can be seen: while a search finds,
no search hears, because the speech model and the language model want the
same memory and the same graphics chip, and each is slower for sharing
them. A search that comes to finding takes the lane of hearing back from a
search that hears, which saves what it heard, waits its turn and carries
on after. A job whose turn is taken back says it waits the moment it is,
before the job that took it says anything, so the whole video goes on
hold on the range picker as Search is pressed. The lanes tell the engine,
through the `waits` its `Turn` is given, and the engine writes it, see
Who does what. What the speech model is
still hearing then is waited for and let go, not saved, in
`engine/audio.go`, so what was shown as heard is what is kept, and the
work carries on from there. Hearing waits while a search waits to find
too, and a search asks to find while it still holds the lane of hearing,
letting it go once its ask is in line, see `engine.Turn`. It let go
first, and the whole video waiting behind it heard for a moment in
between, its frame lit up and went dim again, the user's report of 25
October, 14.33. A clip made by hand asks to place its crop the same way.
Work that is not a step of a search, a model
being installed, is neither taken back nor held up. Nor is a search whose language model is in
the cloud: it shares nothing with the speech model, so hearing goes on
beside it, and a video added while it waits for its answer is heard at
once.

And a clip made by hand hears first. Somebody pressed I or O and is
looking at its card, and it hears the minute around the playhead where a
search may hear an hour. So it goes ahead of every search waiting to hear,
takes the lane back from one that hears, the way finding does, and does not
wait for a search that finds: a minute of audio is heard in a second or
two. Clips made by hand hear in the order they were asked for, and the
search carries on after them. That is a kind of turn of its own,
`handHearingTurn`, and nothing else about a clip made by hand is special
in the queue.

Model installs share the lane of the step that needs them: the speech
model the lane of hearing, the language model the lane of finding.

## The record

Every job keeps one record in its episode's work folder, in `jobs/`,
written atomically on every change of step. The search is
`jobs/search.json`, because an episode has one at a time, a clip made by
hand is `jobs/clip-<id>.json` and a render is `jobs/render-<id>.json`. The
code is `engine/jobs.go`. A search writes its record before it does
anything that can be cut off, so one the app closes on the moment it is
asked for still says Interrupted after the restart. It once worked out
which pass of its window it was first, which asks ffmpeg for the
episode's length, and a search the closing cancelled there left no record
and nothing to say.

```json
{
  "id": "search",
  "kind": "search",
  "from": 1800, "to": 3600,
  "count": 12, "min": 20, "max": 30,
  "step": "hearing",
  "asked": "2026-09-26T19:05:00Z",
  "steps": [
    {"step": "waiting", "from": "2026-09-26T19:05:00Z", "to": "2026-09-26T19:05:02Z"},
    {"step": "hearing", "from": "2026-09-26T19:05:02Z"}
  ]
}
```

A render has the plan and the clips instead of the window and the
numbers, and `done`, the clips it has finished, written as each one is.

- `step` is one of `waiting`, `hearing`, `finding`, `framing`,
  `rendering`, `stopped` and `failed`, with `error` beside a failed one. A search
  called off says `stopped`, written as it ends. A job that is done, and a
  render called off, has no record: the transcript, the plans and the
  shorts say what it made.
- How far hearing got is not in the record. The transcript says it, and
  saying it twice is two things that can disagree.
- `steps` is when each step began and ended: how long a search waited for
  its turn, heard and found, and how long a render took. When a job is
  done, its timings are added to `jobs/timings.jsonl` before the record
  goes, with the model that found the clips. They stay on the machine.
  `searchclock.go` goes on timing the model's own parts for the progress
  fill.
- It is read as untrusted, like every file on disk: a record that is not
  one is no record, and a render's plan has to be one of the episode's
  own plans.
- Whether an episode has ever been searched is `Episode.EverSearched`: it has a
  plan or a `jobs/` folder. That took the place of `looked`.

The record is the truth. The app keeps a job nowhere else, and the
interface keeps none at all.

Sending timings home from customers' machines is a separate decision,
made with the packaging: it has to be asked for, and it is worth nothing
without somewhere to send it.

## Who does what

**The engine** has `Project.Search`, which hears and then finds and writes
the record as it goes, and `Project.RenderJob`, which renders clips one at
a time and writes its record the same way. Before each step they ask the
app for their turn in that step's lane. Both come with the job, in its
`engine.Host`: `Turn` hands it its turns, and `Changed` hears every
record it writes. The engine is the only writer of a job's step: a job
says it waits only when the lanes say so, so a search that goes on from
hearing to finding at once is never seen waiting in between. The app
keeps each record it hears as the job the window sees, and adds only the
lane, so the window and the record on disk say the same step. A job that
is done is in no step, and one that failed says failed, and the window
is told either together with how the job ended. `Project.Search` takes the same two
steps as the command line's `Run`, transcribing and then planning. The
command line keeps its flags and its own run, and keeps no records.

**The app** runs every job on a goroutine of its own, in the lanes above.
When it starts, it reads the records of the episodes in its library: a
record in a running step is a job in the list in the state `interrupted`,
one in the step `stopped` a job that is `stopped`, and a failed one a job
that `failed`, with its reason. Adding a video transcribes it to its
end, and places the video's window, the one Search searches:
the first of the windows the video is cut into, see
`engine.SuggestedWindow`, on a round step, and no longer than the model
can read at once, see `engine.Episode.Window`, kept by
`windowFor` in `cmd/framefairy-app/window.go`. Every search starts on
the video's window, and one that found its clips moves the window on
before it says it is done, see `engine.Options.WindowAfter`. Cancel on a search that runs marks its
record stopped as it ends. A new search takes the record of one that
stopped away. A render or a clip made by hand that stopped has only
Continue, see row 2.169 in [GUI-PLAN.md](GUI-PLAN.md). Search on an episode waits for a search that
was just called off to be on its way out first, because both write the
same record. Every job writes its record as it begins, also one called
off before it began, so a job that writes a record begins its work only
once every job of the same record still going when it was added has
written its record, and a search only once they have ended, see
`waitForThoseBefore` in `cmd/framefairy-app/jobs.go`. Those jobs are named
as it is added, under the queue's lock, so a Cancel pressed between Search
and the search being added is waited for too.

Four things wait for jobs to stop: Search after Cancel, removing a video
with its files, clearing a video whose folder was deleted outside the
app, and quitting.
Each goes on the moment the last job it waits for is done, which is
later than its state saying it ended: after that the job still closes
its log in the video's work folder, tells the window and lets go of its
lane, and a removal deletes that folder next. On Windows a folder with
an open file in it cannot be deleted. So a job is waited for until its
goroutine is done, `alive` in `cmd/framefairy-app/jobs.go`, and the queue
tells whoever waits of every change, see `until` there and `wake` in
`internal/wake`, which the lanes, the updates, the engine's model host
and the episode's decoder use too. A job that will not stop is given
`stopWait`, 15 s, and then the removal says so and deletes nothing, and
the app quits anyway. The waits used to look at the list every 20, 50 or
100 ms, so each took up to that much longer than the work.

A render called off with Cancel forgets its record on the job's own
goroutine, in `runJob`, once its work has returned and before it says it
has ended, the point where a search called off notes that it stopped. So nothing
it writes on its way out brings the record back, and the record is gone
by the time the window hears the render ended. It was forgotten by a
goroutine of its own that waited for the render, which told nobody when
it was done.

**The interface** sends what was clicked and shows what it is told. There
is no logic about jobs in TypeScript.

| click | call |
| --- | --- |
| Search | `Search(path, request, press)` |
| Render | `Render(path, request)` |
| Continue, on a search or a render that stopped | `Continue(job, press)` |
| Cancel at the head of the clip list | `StopClipWork(path, press)` |
| Cancel on a render | `CancelJob(job)` |

**Cancel at the head of the clip list takes effect the moment it is
pressed.** Search and Cancel are a person's actions, and Cancel means: stop
the work on the clips of this episode. It used to call off the jobs the
window knew, and between Search and the Go side's answer it knew none, so
it stood greyed out and a press there did nothing. So it names the
episode instead of a job, and needs no answer from Search. The window gives
every press of Search and Continue a name of its own, `press`, and Cancel
names the press it came after. Wails hands every call to a goroutine of
its own, so the two can reach the Go side in either order:

- Cancel first: the queue notes the press as called off, `calledOff`, and
  stops whatever of the episode's clip work runs. The search that press
  asked for arrives next, is called off as it is put in the queue, and
  never takes a turn: `Project.Search` writes its record and returns. It
  ends the way a search Cancel stopped while it ran does, Stopped with
  Continue, after a restart too.
- Search first: the search is in the queue, and Cancel stops it like any
  search that runs.

The note and the queue are read and written under the queue's one lock,
so there is no moment between the two where a search could slip through.
A search the Go side starts by itself, the first one of an episode just
added, has no press, and Cancel stops it as work of the episode.
`TestPathCancelBeforeTheSearchIsAsked` and
`TestNewAndCancelInEitherOrder` hold it, and the walk sequence "Cancel
pressed at once after Search stops the search before it starts" holds the
search's call back on its way to the Go side and presses Cancel in the
first frame the head says it.

It gets the state of every job in one event, `job`, whenever it changes,
and reads the list once as it starts. Everything it shows about work comes
from that: the row the next clip will appear in, Search, Continue and Cancel,
the fill on the range picker, the Render button of a clip, the note of a
job that stopped. While a search runs, the range picker shows its window.

## Clips made by hand

The model is probabilistic and sometimes misses the moment a person wants.
**I** and **O** make a clip at the playhead, the way In and Out mark one in
every video editor: **I** starts it with the sentence the playhead stands
in and grows it forward, **O** ends it with that sentence and grows it
back, for a moment noticed once it has passed. It grows a whole sentence at
a time until it is as long as **Shortest**, never past **Longest** for one
sentence more.

A clip made by hand is not a second kind of clip. It is made by the same
parts, in the same order, as a clip a search makes, and only what differs
between the two is its own:

| part | a search | a clip made by hand |
| --- | --- | --- |
| **hearing** | the transcript up to the end of the window | the transcript up to where the clip can reach, `Longest` and a sentence past the playhead |
| **proposing** | the model names clips | the playhead names one, see `handEntry` |
| **making** | the plan builder shapes each onto sentences, places its crop, gives it an id and writes it | the same |
| **its clip set** | the window's, made anew by each search of it | the episode's clips made by hand, `clips-hand.json`, which grows |
| **searched** | the window is marked searched | nothing is, since no model looked |

So there is one transcript, heard from the start the one way it always
is, and one plan builder, which takes entries from whatever proposed them.
The builder's intake is `propose`: the scanner of the model's answer calls
it for every clip it reads, and a clip made by hand calls it once. The
hearing is `hear`, the step both jobs take, pulled out of the search.
Where a clip came from is a field of its clip set, `planned_with.by`, and
one place reads it: `madeOver`, the part of the episode a set was made
over, which for the clips made by hand is none. That is what keeps them
from marking anything searched and from going when a searched part is
given back, and it replaced a check on the file's name.

A clip set that grows is a builder option, `Grows`, with the ids after the
ones it has, `h01`, `h02`, and so on. Each clip takes its number under the
set's lock as it is written, `addClip`, so two clips made at the same
moment never take the same one.

**It is a job**, like a search and a render: `clip` in `jobs/clip-<id>.json`,
going **waiting**, **hearing** when the transcript does not reach far
enough yet, **framing**, **done**. An episode can make any number at a time,
the way it can render any number, so I and O can be pressed while a search
runs and while other clips are still being made. Framing has a lane of its
own, the fourth, because placing a crop decodes the picture and waits for
neither model: a clip made by hand never waits for a search to finish
finding. A search frames its clips in its own finding turn, as it always
did.

**A clip is on the list from the moment it is on its way.** Every job says
which clips it has on the way, `EventUnderway`, and the job carries the
list as `underway`: where each lies, what it is called once that is known,
and the step it is in. The plan builder keeps it for every job alike, from
the moment a clip is queued to be framed until it is written or let go,
and a clip made by hand is in it from the moment the key is pressed, at
the playhead, before a word of it is known. The clip list shows every clip
on the way in its place in the episode, with the beam round it, as the
Go side says each card shows: the job is sent with its cards, where each
lies, what it says and which of a search's cards wears its fill, see
`cardsOf` in `cmd/framefairy-app/cards.go`. So a clip the
model named and a clip made by hand come in the same way, and a search no
longer shows its clips only once their crops are placed.

Placing the crop is the slow part, seconds a clip, and what a clip keeps
is known before it: the builder cuts the pauses first. So the list says
what it keeps, `Pieces` and the words said in them, the moment the pauses
are cut, and the app lays its captions out from them with the code a
written clip's captions go through, `ArrivingCaptionsView`. A clip on its
way that is chosen is drawn on the clip timeline the way a clip is: its
frame, then its pieces, then its caption blocks coming in one after
another. When it is written, the same blocks stay.

A clip made by hand says how far placing its crop has come, see
`engine/cropwork.go`. The work is twice what the clip keeps in seconds,
once read by ffmpeg and once sampled for faces, and each piece read and
the clip sampled is that much of it done. Between two
of them the share moves on by the clock, at the speed the work has gone so
far, never past the piece in hand. The job holds the progress line while
it does, so the scans inside it neither show their own progress nor clear
it. A search's clips count nothing of their own: the search says how far
it has come as a whole, and one of its cards carries that.

A card hands over to the clip it becomes in one step: it keeps its place
until the list has read the clip, so there is never a gap where it was and
never the two of them at once. It goes in the same assignment that puts
the list on screen, from the first read asked after the clip was written,
whichever read answers first. The event that takes a written clip off the
list also counts it, `written` on the job, so the rows a search holds
open, the number asked for less what it has written and what it has on
the way, come from one event and never add a clip up twice. It said it
had found one more in one event and took the clip off the list in the
next, and between the two the list showed four cards for a search asked
for three. A clip written between two job events, never on the way in
either, holds a row of its own until a read brings it in.

A clip of the answer well off the length is held back and asked for
again, `fit`, and it is on its way like any other from the moment it is
named, its card saying *Fitting to the length*. It keeps its card, a
number given when the model names it, when it goes to be framed. Once the
answer is read to its end, the list says it is whole, `Whole` on the event
and `whole` on the job: every clip still to come has a card, so the list
holds no row open for a clip the model did not name. That row stood in for
the held clips and for the ones never named, with the fill of the whole
search stuck near its end while the cards were framed.

A clip on its way is marked on the range picker and the clip timeline
from the moment its card has its place, where the card says it lies,
breathing the way everything not there yet does, and it keeps its mark
when it is written, because the mark is known by the clip it will be. The
marks came only with the written clip, so the two tracks said where a
clip lay long after its card did.

A search says how many clips it was asked for, `count` on the job, and
the rows it holds open and the target in the workspace follow that number
while it runs, not the one the workspace would ask for now. The first
search of an episode is asked for by the Go side, and the workspace worked
out another number, so the list opened three rows for a search that looked
for six.

A card and its clip are one row of the list. The card says which clip it
will be, `Clip` on `Underway`, the clip set's file name and the id the
builder gave it when it queued it, and the list keeps the card's row for
the clip. They were two rows, the card's going and the clip's coming, and
between the two the list was a row short for an instant, which a list
scrolled down answered by jumping. The cards come from the jobs of the
video's state the workspace keeps, `EpisodeSession.jobs`, the state its
clips come from, so a card leaves the job's list in the very state that
holds its clip. The card was once held until a later state came, first
by an effect a render late, so every card went away, left a row still to
come in its place and slid back open before it became its clip, which at
the end of a search read as the whole list blinking. A clip made by hand is chosen the moment
the key is pressed, as its card, and the card that is chosen stays chosen
as the clip, unless another has been chosen since. It was chosen only once
it landed, so for the seconds it took nothing on the clip timeline said
anything was happening.

A clip whose job was called off with Cancel, cut off by the app closing,
or failed, stays where it would have appeared, still, saying so, and a
click carries it on. Cancel at the head of the clip list stops all the
work that makes clips, the search and every clip made by hand, and each
says Stopped where it is. Continue carries all of them on. That is one
property, `makesClips`: a job that makes clips keeps its record when it is
called off, and a render called off goes. Its
record gives the card back after a restart, `JobRecord.Underway`.

**Not undone by Cmd+Z.** A search's clips are not either: undo takes back
changes to clips, and making one is work, see `LeaveOutNewClips`. A clip
made by hand is taken away the way every clip is, with its trash can, and
put back from there.

**Heard where it is needed.** The transcript is heard in parts, see
[ENGINE.md](ENGINE.md), and a clip made by hand has the part around the
playhead heard, `ClipRequest.reach`, wherever the rest of the transcript
has got to. A search has its window heard the same way, and nothing before
it. An earlier attempt heard the part around the playhead out of turn into
files of its own, islands, and read them into the transcript wherever the
transcription from the start had not come. That was a second transcript
with seams, heard again once the first arrived, and a second speech model
loaded beside the pool. The parts are the one transcript, the way the
loudness is one file with parts since the waveform went where the clip
timeline looks.

## What went away

In the interface: `chosen.asked`, `chosen.held`, `chosen.looked`,
`chosen.warmed`, `lookPending`, `autoLook`, `stillWaiting`, `readyToLook`,
the effects that started a search or held the transcription, and
`shouldLook`, `shouldWarm`, `shouldTranscribe` with their tests, which
became the path tests of the Go side. The Pause button of a transcription.

In the app's Go side: `Transcribe` and `Plan` as calls,
`HoldTranscription`, `holdOf`, `releaseHold`, `waitForTranscript`,
`untilNews`, `pauseTranscriptions`, `carryOn`, `stopped`,
`stopTranscription`, `AskSearch`, `ForgetSearch`,
`transcribeForFirstSearch`, `WarmModel` as a call, the job kinds
`transcribe` and `plan`, and the loop per lane: each job runs on a
goroutine of its own and takes its turns from `lanes.go`.

In the engine: `MarkLooked`, `Looked`, `SearchNote` and its functions,
folded into the record.

## What stayed as it was

What a search finds and how: the prompt, the room a window has, the plans
and their files, the clips as they land, the training records. How a clip
is rendered. Editing a clip, the clip timeline, the range picker's
drawing. The command line and its flags. The look of work in hand.

## How it is tested

The tests before this were mostly tests of the parts, and most of the
parts went away. Deleting them and writing new ones after would have
thrown away what they proved. So the proof came first and stayed:

**Path tests, written against the old code, before anything changed.**
Each one is what a person does, told through a small driver with the
words of the app: add a video, press Search, press Cancel, press Render,
close the app, open it again, press Continue. The driver,
`cmd/framefairy-app/driver_test.go`, is the one place that knows which
calls do that. The tests, in `paths_test.go`, ran green on the old code
and were committed that way. The refactor then changed the driver and
nothing in the tests, and they stayed green through every batch after.
Everything but the two models is real: the queue, the engine, ffmpeg and
the files.

The paths:

- A video added and searched at once, the search going through every
  step to clips in the list, and the transcription carried on after it.
- The app closed while it hears and while it finds, which in a test is a
  new queue reading the same work folders, and the search reported as
  interrupted.
- Continue after that, carrying on from where it was, with nothing heard
  twice.
- Cancel while it hears and while it finds, what was heard kept, and the
  search saying Stopped with Continue, after a restart too. This one
  changed on purpose after the refactor: it said nothing at first.
- A failure while it hears and while it finds, with its reason.
- A render to the end, and one that fails.
- Two episodes at once, and a render while a search runs, under the race
  detector.

Written against the old code, they found one bug on the way: a search
whose speech model could not be loaded said "step failed" instead of why.

Beside them: the engine's own tests of the records and of a search whose
lane is taken back, in `engine/jobs_test.go`, with a fuzz target for
reading a record, the lanes' tests in `lanes_test.go`, and
`steps_test.go`, which does everything the window can do to searches at
once. Writing those found two bugs of the new queue before they shipped: a
job called off at the moment its turn came still ran, and a turn given up
at the moment its lane came free still took it.

The interface's harness has one fake search that goes through the same
steps from the same kind of record, see [The modes](INTERFACE.md#the-modes).

The tests in `jobs_test.go`, `lanes_test.go`, `remove_test.go`,
`steps_test.go`, `store_test.go`, `history_test.go` and `letgo_test.go`
never wait on the clock. They wait on `until`, with no time limit, on a job's
news, on the fake clock of a `testing/synctest` bubble, or on `clearing`,
which is done once clearing a video let go has returned, and a job that
never ends is left to `go test`'s own `-timeout`, `UNITTIMEOUT` in `make
unit`. No other Go test waits on the clock either, and
`make lint` holds every one to it.
`TestTheQueueGoesOnTheMomentAJobStops` holds that each wait of the app
goes on the moment its job stops, and that a job that will not stop is
given `stopWait` and no more. `TestAWaitForJobsGoesOnOnlyOnceTheirWorkIsDone`
holds that none goes on while the job is still on its way out.

## Batches

One pull request, a commit per batch, merged once it has been tested on
the user's machine and works.

1. The design.
2. The path tests and their driver, green on the old code.
3. The records, their timings, `Project.Search` and the render's record
   in the engine.
4. The app runs jobs through them in lanes, reads the records at start,
   asks for the first search when a video is added, and takes the calls
   above. The driver switched over, and the path tests stayed green.
5. The interface switched over, Pause gone, rendering in a lane of its
   own, and the harness to one fake search.
6. What went away, went, and the docs say how it is now.
