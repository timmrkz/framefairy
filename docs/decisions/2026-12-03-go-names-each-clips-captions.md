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
the code as it is.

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

### 3. Where state lives

The captions of a clip are state Go has: the plan, the transcript and
the look. A kept card frame is state the window has, because it draws
from it. Each stays where it is used.

- Go keeps the name of each clip's captions by what they are made of,
  so the clip list names them on every read of a video's state without
  laying them out again. The window keeps its frames and the echo of
  the ask each came with, as it does for every frame of the video
  preview.
- The same design as 2, with the keeping made explicit: a key of what
  the captions are laid out from, `engine.CaptionsKeys`, and the name
  kept by it in the app, `previews.captioned`, beside `previews.tracks`.
- Weak: a third recent in `previews`.

### 4. What runs together

The read ahead is one request, so everything it needs is resolved in
it. The window names each card by its clip, Go looks the clip up when
`/frames/ahead` comes, lays out its captions and dresses the frame.

- The window sends clip keys, not asks. Go resolves framing and track
  per card in `answerDresser`.
- Weak: the chosen clip's ask still names a track, from the window's
  `Captions` call, and a card's dress must carry the same key as that
  ask, or the click dresses the frame again. Go would have to build the
  window's key, `keyOf`, a rule in two languages. The other way, asking
  by clip and not by track, gives a key that does not change when the
  captions do, so a frame dressed with old captions would pass as new.

### 5. What a test has to build

A test of the read ahead should need a clip list and a request, not a
window with its captions calls held behind a gate.

- With 2, a Go test checks that every clip in a video's state names
  the captions `Captions` gives, and that a word corrected names new
  ones. A table test checks the order of the cards. The walk that held
  the `Captions` call to see a frame wait for it now checks the frame
  does not wait.
- With 1 or 4, the tests would need a schedule and a dresser together
  to see a card come dressed.

## What converges

Four of five put the captions of a card in Go's hands before the frame
is asked for, so one ask is complete. Three of five keep the frame in
the window, where a click draws it in its frame. Two of five move the
order of the cards to Go, and nothing in the others argues against it:
it is a fetch policy, and the clip list already sends the cards' frames
by number.

Dropped: Go keeping the frames, 1, for the click it slows. Resolving
the captions in the request, 4, for the key it would copy into Go.

Kept from 3: the name of each clip's captions is kept by what they are
made of, so a transcript read again as the rest of the video is
transcribed lays out nothing again, and an edit lays out one clip.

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
  lays out the captions of a clip whose key changed, about 0.3 ms. The
  words of the caption box come with `Captions` a moment after a click,
  where they came at once for a card read ahead.
- Wrong if: a card clicked still draws its captions after its picture,
  which the walk of picked cards counts, or the state of a video with
  many clips is measured slower where a person waits on it.
