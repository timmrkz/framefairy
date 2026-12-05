# Go names each clip's captions

How the frame of a clip card is dressed with its captions when it is
read ahead. Go names the captions of every clip in the clip list, beside
its framing, and puts the cards in the order they are read. The window
builds one ask per card from what Go sent, and asks for no captions to
dress a frame.

## The problem

A clip card clicked now and then drew its captions a moment after its
picture. The review of the pull request that fixed the last case said
the same kind of fix had been made four times, each a card clicked that
drew its captions or its crop after the click, and asked for the cause
to go.

In 30 words: the window asked each card's captions one at a time, and
read each card's frame first without captions, then again with them. A
click between the two drew the captions late.

What was read from the code as it is:

- `readAhead` in `Episode.svelte` ordered the cards by the card under
  the pointer and the distance from the chosen one, and asked
  `Captions` for one card at a time. Until a card's answer came, its
  ask had no track, so its frame was read and kept bare. With 24 cards,
  the last card waited for 23 calls before it.
- `AppFrames.cards` kept each card's frame by a key built from the ask,
  dropped it when the key changed, and read it again. Two asks for one
  card crossed on their way back, so `keepCard` checks the key of every
  frame that comes.
- A clicked clip's frame waited for the window's `Captions` call before
  it went up, `captionsDue` and `readyAt` in `Player.svelte` and
  `captioned` in `queue.ts`, because its ask needed the track from that
  answer.
- Go already sends each clip's framing in the clip list,
  `ClipEntry.Framing`, so the crop of a card's frame never waited.
  Only the captions did.

## Five simulations

The five were worked through by the session that made the change, on
the code as it is, and 3 to 5 again after the review of the change found
two of the first five were not designs of their own.

### 1. Who may know about whom

Go owns the cards. The window says which card the pointer is on, Go
orders the cards from the clip list it sent, reads their frames bare,
keeps them in the schedule and dresses each when a click asks for it.

- The window keeps no card frame, no card ask and no card key. `cards`,
  `cardKept`, `keepCard` and the card parameters of `/frames/ahead` go.
- Counted: about 90 lines out of the window. The Go side gains a card
  list per window, and the schedule keeps dressed frames by clip.
- Weak: a click then waits for a look, a dress and a frame sent, where
  today it is drawn from the window's memory in the same frame. A
  click answered in its frame is a rule of the interface skill, and the
  issue that started the read ahead was a click that took half a
  second. The order of the cards is the clip list's order as shown,
  which only the window has.

### 2. What changes together

A clip's captions change when the clip does, so they travel with it.
The clip list names each clip's captions, `ClipEntry.Track`, beside
`ClipEntry.Framing`, and the window builds every ask, a card's and the
chosen clip's, with the one function it has, `askOf`.

- The captions loop in `readAhead` goes, so does the wait for the
  captions of a clip just picked. One ask per card, complete from the
  first.
- Counted: `ClipEntry` gains one field. In the window about 220 lines
  go and 80 come. Go lays out the captions of every clip of the list,
  0.3 ms a clip, so it needs to keep them by what they are made of.
- Weak: the window still keeps each card's frame by a key, the echo of
  its ask, because a kept frame needs to say what it was dressed for.

### 3. When the work runs

Laying out captions is the one cost here, about 0.3 ms a clip. It
should run when a frame first needs it, not when a video's state is
read. The clip list names each clip's captions by what they are made
of, the key of `engine.CaptionsKeys`, and Go lays a card's captions out
when the dresser first meets that key.

- Opening a video costs what it cost before: a key is about 1 µs a
  clip.
- Weak: every other name of captions in the window is the name of the
  drawing, `CaptionsView.Track`: the `Captions` answer, a drag's
  reshaped captions, a colour being drafted, the key of the word
  frames. A key beside it is a second name for the same captions, and
  a click on a card would dress its frame again when the two differ.
  Making every name a key is a change to all of them. The layout lands
  on the path of a card's first frame instead.

### 4. What a click shows

A click shows more than the picture: the captions on the clip timeline,
the words of the caption box, the colours in the left column. All of
it should come with the read ahead. Go answers `/frames/ahead` with each
card's frames and its captions view, which it has laid out to dress
them.

- The clip timeline and the caption box draw a clicked card's captions
  in its frame, as the video preview does.
- Weak: one answer then carries frames and JSON both, and the window
  keeps a view for each card again, the cache this change takes away.
  Every read ahead sends every card's view, a few kilobytes each,
  where the clip list sends a name. The caption box asks `Captions` on
  a click anyway, for the keys of its words.

### 5. What runs together

The read ahead is one request, so everything it needs is resolved in
it. The window names each card by its clip, Go looks the clip up when
`/frames/ahead` comes, finds its framing and its captions and dresses
the frame.

- The window sends clip keys, not asks. Go resolves framing and track
  per card in `answerDresser`.
- With the clip list naming every clip's captions, as in 2, the chosen
  clip's ask takes its track from the clip list too, so the dress Go
  builds for a card echoes the key the window builds for the click.
- Weak: the window still builds the chosen clip's ask, with the colours
  being drafted, so the cards' asks would be built in Go and the
  chosen one in the window, two builders of one thing. Sending asks
  keeps one, `askOf`.

## What converges

Four of five put the name of a card's captions in Go's hands before
the frame is asked for, so one ask is complete. Four of five keep the
frame in the window, where a click draws it in its frame. Two of five
move the order of the cards to Go, and nothing in the others argues
against it: it is a fetch policy, and the clip list already sends the
cards' frames by number.

Dropped: Go keeping the frames, 1, for the click it slows. Naming
captions by a key and laying them out when drawn, 3, for the second
name it gives the same captions, though it is the way to make opening a
video as quick as before. The read ahead carrying each card's view, 4,
for the cache it brings back. Resolving the asks in Go, 5, for the
second builder of an ask.

Kept: the name of each clip's captions in the clip list, 2, kept by
what they are made of, so a transcript read again as the rest of the
video is transcribed lays out nothing again, and an edit lays out one
clip.

## The decision

Go names each clip's captions in the clip list, and orders the cards.

```
window      Episode.svelte   the cards in list order, chosen, hovered
            Player.svelte    askOf(clip): framing and track of the clip
            frames/app.ts    one ask per card, frames kept by the echo of the ask
-------------------------------------------------------------------------
app         views.go         ClipEntry.Track, captionsOf, previews.captioned
            frames.go        /frames/ahead: cardList, the cards in the order read
-------------------------------------------------------------------------
engine      episode.go       CaptionsKeys, ClipCaptionsView
            schedule.go      CardsInOrder, Ahead
```

## What follows

- Buys: one ask per card, dressed whole from the first. No `Captions`
  call for the cards, none for a click to wait on. About 140 lines fewer
  in the window, the order of the cards in Go, and the read ahead off
  the Not to copy list.
- Costs: every read of a video's state works out the key of every
  clip's captions, about 1 µs a clip measured on a cloud session, and
  lays out the captions of a clip whose key changed, about 0.3 ms,
  side by side. The first state of a video lays out all of them, about
  6 ms more for 24 clips on a cloud session. A removed clip is not laid
  out. The clip timeline, the caption box and the colours show a
  clicked card's captions when `Captions` answers, a moment after its
  picture, where they came at once for a card read ahead. Until then
  they show none, never another clip's.
- Wrong if: a card clicked still draws its captions after its picture,
  which the walk of picked cards counts, or the state of a video with
  many clips is measured slower where a person waits on it.

## Simulated again: the first picture no later

The user asked why the design kept opened a video slower, and what the
best design would be. Measured fairly, the first picture of a video with
its captions waited on main for the video's state and the window's call
for the chosen clip's captions, 7.4 ms for 24 clips on a cloud session,
and with the decision above for the state alone, 10.3 ms. The 2.9 ms
between is the captions of the 23 clips nobody looks at yet, laid out
before the state is answered. A clip with a corrected word cost 0.9 ms of
it, because its words were made again for the whole video, and now
costs what any clip costs, 0.13 ms, see `Transcript.around`. The five
designs were worked through again with one more must: the first picture
no later than on main, and every card still asked once, whole.

### 1. Who may know about whom

The window says which cards it reads ahead, so Go lays out their
captions when the read ahead comes and answers each card's name with its
frames.

- Opening costs nothing more: the state names the chosen clip's
  captions only.
- Weak: the window builds each card's ask, and the ask needs the name,
  which comes only with the answer to it. The window would keep a frame
  under an ask it did not send, and a click would build another.

### 2. What changes together

The design above, with the layout made cheaper: the words around a clip
only, and fewer allocations.

- No new part. A clip with a correction is laid out as quickly as any.
- Weak: it never reaches zero, and it grows with the clips. About 2.9 ms
  for 23 clips is left on a cloud session, after the cheaper words.

### 3. When the work runs

The state lays out the chosen clip's captions, and the rest on a
goroutine of their own, and sends the video's state again when they are
laid out, the way the state is sent as work goes on.

- The first picture waits for one clip, as it did on main.
- Weak: until the second state comes, a card has no name. A card read
  ahead then is read bare and read again, and a card clicked then draws
  its captions late, the bug this change takes away, in a window of a
  few milliseconds a walk can meet.

### 4. What a click shows

A saved clip's captions are named by what they are made of, the key of
`engine.CaptionsKeys`, everywhere a saved clip's captions are named: the
clip list and the window's call for a clip's captions. The drawing under
that name is laid out the first time a frame is dressed with it, the
chosen clip's for the first picture, each card's in the read ahead.
Captions in the hand, a drag or a word being moved, keep the name of
their drawing.

- Opening costs the keys, 22 µs for 24 clips. The first picture waits
  for one clip's layout in the dresser instead of a call from the
  window, and every card has its name from the first state.
- Weak: a drag let go hands the window the drawing's name, and the
  clip list the key, so the frame is dressed once more with the same
  captions. Go keeps a table from each key to the clip it lays out.

### 5. What runs together

The captions are laid out with what changes them: when a plan is read
again or the words of a clip change, on a goroutine, so a state finds
them laid out.

- An edit lays out its clip before the state asks for it.
- Weak: a video opened for the first time since the app started has
  nothing laid out, so its first state either waits, as in 2, or names
  nothing, as in 3.

### What converges

Only 4 keeps the first picture as quick as on main and names every card
from the first state. 3 is as quick but has cards without names for a
moment, 1 needs the name before the ask that brings it, 5 falls back to 2
or 3 on opening, and 2 is the slower design itself. Four of five agree
the captions of the clips nobody looks at should not be laid out before
the state is answered. Kept besides: the words around a clip, from 2,
which no design argues against.

### The decision, again

A saved clip's captions are named by what they are made of. The clip
list names each clip's captions by its key, and so does the answer to
the window's call for a clip's captions, so a card, a clicked clip and
the chosen clip are dressed under one name. Naming lays nothing out. A
name the clip list gives is kept with how to lay it out, and the
dresser lays it out the first time a frame asks for it, once, however
many frames ask at the same moment, from the words and the plan as they
are then. A clip with no word said in it has no name, and its frames go
up bare. The keys are kept with the read of the plan, for the read of
the transcript and the look they were worked out for, the way a read
keeps what is worked out of it, so a state read again works none out.
The review of the change found that variant of 4, which the five above
had not named.

```
window      unchanged        one ask per card, the track the clip list names
-------------------------------------------------------------------------
app         views.go         captionsOf names each clip, captionName
            captions.go      previews.track: kept, or laid out on first dress
-------------------------------------------------------------------------
engine      episode.go       CaptionsKeys, ClipCaptionsView
            words.go         Transcript.around, the words around a clip
```

### What follows now

- Buys: the first picture of a video waits for the state and one
  clip's layout, as on main, and every card still has its name from the
  first state. The state no longer lays out a clip, and a video's state
  read again lays out nothing. Measured on a cloud session, 24 clips,
  the Go work the first picture waits on took 10 % less than on main,
  and a `/frames/dress` once the window's call for the captions came
  back is gone.
- Costs too: the key of a clip's captions holds the language of the
  video's words, which the first state now reads before the clip list,
  about 1.3 ms. It is read on a goroutine of its own beside the rest of
  the state, and the first state still came 0.4 ms later than on main,
  the clip list before the picture. Every state after it costs the same
  as on main, within the spread.
- Costs: a drag let go dresses its frame once more, because the drawing
  in the hand had the drawing's name and the saved clip has its key,
  the same captions under two names for one frame. Go keeps the newest
  512 names, each with the clip and the key it was given for and no
  words, and lays one out from the words as they are when a frame asks.
  A name a frame asks for after an edit changed its clip's words dresses
  that frame bare, until the clip list names the new captions.
- Wrong if: a card clicked draws its captions after its picture, or the
  first picture of a video is measured slower than on main.
