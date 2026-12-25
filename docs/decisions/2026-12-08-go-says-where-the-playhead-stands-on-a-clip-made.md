# Go says where the playhead stands on a clip made with I or O

8 December 2026, for the problem of a clip made with I or O that loses
its card, its frame or its playhead for a frame, in one pull request. It
carries [What a hand did is laid over the video's state](2026-12-03-what-a-hand-did-is-laid-over-the-state.md)
on, and [Every rule of the workspace in Go](2026-11-01-every-rule-of-the-workspace-in-go.md).

## The problem

A clip made with I or O reaches the window as four facts: the card on its
way, its pieces, the clip written and the clip chosen. Three effects in
`Episode.svelte` remember what they saw last and compare it with what
they see now, to put the playhead on the clip and to scroll the list:

- `followingMade` puts the playhead on the card when it is first chosen,
  and at its start while paused, each time its start moves.
- `madeKey` puts the playhead on the clip again once the card is written.
- `pressed` does it when the first state that chooses the card already
  holds the clip written, so no card was ever chosen.

Each was added for one order of those facts, and every order none of
them expected was the next incident: seven in the month before this
record. The architecture review of December 2026 traced them to these
effects. The user's rule is that the window is a dumb display layer.

## What has to hold

1. From the state that chooses the clip made, the playhead is on it,
   whether that state holds its card or the clip written, while the video
   plays or is paused. It is never dimmed.
2. Paused, the playhead goes to the clip's start once its pieces are
   known, not to a guessed start first, and not while a hand has moved
   it since, which pulled the playhead out from under the user's hand.
3. Its card is brought into view, again whenever it moves in the list.
4. Nothing in the window remembers a job's value to compare with the next.

## Five designs

**1. One primitive: the card is a clip.** Go sends the clip on its way
as an entry in `VideoState.clips`, with a field that says it is on its
way. The list, the clip timeline and the video preview read one entry
under one key from the press to the clip written, and Go says where the
playhead stands on it, the way it says where the playhead is on a clip
written. This is what the review proposed. It takes every part that
reads a `ClipEntry` to learn about a clip with no plan, crop or framing,
and the cards of a search with it, which is the work of moving the cards
into Go. Read that way, it is design 2 with the cards moved into Go as
well, and the cards are not needed for this problem. Large.

**2. Every rule in Go: the state says the clip was made.** When I or O
queues a clip, Go chooses its key, as it does now, and remembers that
the clip chosen was made by a press. Every state that says it is chosen
says so too, `VideoState.made`, with where the playhead goes on it while
paused: nothing until its pieces are known, then their start. The
window's `chose`, which already runs once for each clip Go chooses, puts
the playhead on it. One effect seeks to where `made` says, while paused
and while the playhead is where the app put it. The three effects and
`pressed` go.

**3. The gesture's own answer.** The answer to the press carries the key.
The window puts the playhead on that key when the answer comes, in the
press's own function, and the video preview keeps the place by key, so it
holds through the card and the clip written. No effect for rule 1. Rule 2
still needs one that watches the pieces, and the answer and the first
state come in either order, which is what `pressed` was for. Smaller in
the window, but the rule stays there.

**4. One chosen value in the window.** The window joins the clip and the
card chosen into one value by key, so the video preview and the clip
timeline never see a change of clip as the card is written. This removes
`madeKey`. Rules 1 and 2 still need to know the clip was made, so it
adds to 2 or 3 rather than standing alone.

**5. Do less.** Drop the seek to the clip's start, so the playhead stays
where I or O was pressed, which is in the clip. Only rule 1 remains. It
changes what the user sees, and was not asked for.

## Where they meet

Designs 1, 3 and 4 each still need to know that the clip chosen was made
by a press, and only Go knows that in the same state that chooses it.
Design 2 says it there, so no order of facts can show the choice without
it. Design 1 is design 2 with the cards moved into Go too, which is work of
its own.

So: design 2. `VideoState.made` names the clip made with I or O while it
is the clip chosen, and where the playhead goes on it paused while it is
on its way. Once it is written it says nowhere, so an edit of it moves
nothing. Go reads it under the same hold of the lock as the clip chosen. `chose`
puts the playhead on it. One effect, on `made` and the clip written,
seeks while paused and the playhead is the app's, and brings the card
into view. `followingMade`, `madeKey` and `pressed` go, and the video
preview's `claim` takes the key, so it can be called before the clip
chosen reaches it.

## What it costs

Go adds one field to the state, worked out from what it reads for it
already. The window loses two effects and one piece of state, and the
remembered start of the card. Nothing is read or drawn more often.

## Later: a clip written before a state said its pieces

25 December 2026. Written, `made` said nowhere, and a state goes out at
most every quarter of a second. A clip written within that time of the
state with its guessed place was sent as its guess and then as written,
so the window was never told its start: paused, the playhead stayed where
I or O was pressed. Now `made` goes on saying where the clip started as it
was written. An edit still moves nothing, because that start does not
change with one.
