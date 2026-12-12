# Go says what each card on its way shows

9 December 2026, for the clip list's cards on their way, which the window
still worked out from the jobs. It carries
[Go says where the playhead stands on a clip made with I or O](2026-12-08-go-says-where-the-playhead-stands-on-a-clip-made.md)
on, whose design 1 this is the rest of.

## The problem

A clip on its way into the clip list, from a search or from I and O, is
shown as a card. The window builds every card from the jobs it is sent,
in `lib/arriving.ts`: its key, where it lies, what it says, how far it
has come, whether it stopped and why. The words come from
`lib/steps.ts`. The clip list then works out three more things:

- the place each card of a running search keeps, by remembering the
  order the cards came in, `places` in `ClipList.svelte`,
- the one card that wears the search's fill, by remembering which card
  had it, `Carrier` in `lib/arriving.ts`,
- and the workspace draws a card chosen on the clip timeline from its
  pieces or the span Go guessed, `wayPieces` in `Episode.svelte`.

And the workspace reads the search, the clips made by hand, the render
and the transcription from the app's job store, while the cards come
from the video's session, two lists that can disagree for a frame.

Each is a rule, and two keep memory of what they saw before. The user's
rule is that the window is a dumb display layer, and that moving logic
to Go makes the window and its tests smaller.

The user, on the pull request before this one:

> If this is a redesign and if functionality is moved over to the
> backend and consolidated in other places, why is not more code removed
> from the front end?

## What has to hold

1. A card shows in the frame the answer to its press lands, not one
   state later.
2. Every card says what it says now, in the same words as the row of
   its search.
3. A running search's cards keep the places they came into, written or
   not, and one of them wears the search's fill.
4. A press the Go side has not answered yet, Stopping, Remove or Put
   back, shows at once, as it does now.
5. The window loses the rules, and the code and the tests with them.

## Five designs

**1. The cards on the job.** Each job Go sends carries its cards as they
are to be drawn, `Job.cards`, worked out as the job is sent, and its own
line, `Job.line`, the words of its step. A search's job also says the
keys of its clips in the order they came, so the list keeps their
places. The answer to a press is a job, so its card comes with it, rule
1. The window lays its presses over each card and draws it.

**2. The cards in the video's state.** `VideoState.coming`, a list built
as the state is read. Rule 1 fails: the answer to a press is a job, so
its card waits for the next state, up to a quarter second, or the answer
grows a state of its own.

**3. The card is a clip.** Each card is a `ClipEntry` with a field that
says it is on its way. Everything that reads a clip learns about a clip
with no plan, crop or framing. The list still needs the places and the
fill. Large for what it removes.

**4. Go sends the whole list.** The rows in order, clips, cards, rows
still to come and the row that says how a search ended. The window
draws them. The furthest move, but a trim the hand makes changes the
order before Go has answered it, so the list would have to lay the
hand's edits over Go's order, which is a rule again. The rows still to
come depend on the count the settings ask for, which would move with
them, a change of its own beside this one.

**5. Only the words.** Go sends each card's line, and the window keeps
building the cards, the places and the fill. Little goes.

## Where they meet

Rule 1 rules out 2 and leaves 3 large. 4 brings back a rule in the
window for the hand's edits, and moves the rows still to come, which are
not cards. 5 leaves the memory in the window. Design 1 holds every rule,
and 4 can follow it later for the rows that are not cards.

So: design 1. `cardsOf` in `cmd/framefairy-app/cards.go` works out a
job's cards as it is sent, with `Job.MarshalJSON`, so every way a job
reaches the window carries them. `lineOf` there writes the words of a
step for every job Go has, Stopping included once a job is told to
stop. The window says a step only for a press Go has not answered yet:
Transcribing or Finding clips the moment Search or Continue is pressed,
and Stopping the moment Cancel is. A search's job keeps `named`, the keys of
its clips in the order they came. `Carrier`, the places the clip list
kept, `wayPieces` and the words in `lib/steps.ts` go. What stays in the
window, in `lib/arriving.ts`, is what a hand pressed and Go has not
answered: Stopping, and Continue and Remove with its time. A job goes
to the window once, as its cards, never as its list of clips on the way
too.

The workspace reads every job of its video from the session, the list
the cards come from, `searchOf`, `clipsOf`, `activeOf` and
`transcriptionOf` in `lib/state.svelte.ts`. The app's job store keeps
the presses and what the sidebar shows.

## What it costs

A job sent carries its cards, a few fields for each clip on its way, up
to four times a second while work runs, in place of its list of clips
on the way. A video's state sent while a search runs with three
clips on its way takes about 8.8 µs more in Go,
`BenchmarkAStateSentWhileASearchRuns`, most of it the encoder handing
each job to `MarshalJSON` and checking what it answers. The window does
as much as before: what it no longer works out it now parses. The workspace's rows follow the
video's state, which comes at most four times a second, as the cards
already did.
