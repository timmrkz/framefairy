# Go names the words of the caption box

How the caption box knows which word is which while a person types.
Go gives every word it draws a name, takes an edit by that name and
the text typed into that one word, and answers which names the edit
moved. The window works nothing out about words.

## The problem

A nightly walk saw a word vanish from the caption box, and on the Mac a
word clicked right after typing in another lost its caret. The first
fix kept all of it in the window. The user, 2 December, on that fix:

> For [this] pull request, is it on purpose that there are no changes
> required in the engine? Is it actually architecturally right that the
> fixes here are only supposed to happen in the front end?

And then:

> Please get an architecture simulation for this first.

Their standing rule, 1 November: the front end should just ask and get
an answer, and all of the rules belong in the engine and Go.

In 30 words: the window names caption words itself and builds the whole
heard word it sends. So it has to predict how Go will move the words,
the same rule Go already keeps.

What was measured on the code as it is:

- `Player.svelte` keyed each drawn word by its place and moment. A save
  of the word before the clicked one moved it, Svelte drew it anew, and
  the caret was lost.
- The first fix keys a word by heard start, text and how often that
  text came before, and keeps what it sent, `sent`, with the number of
  words the edit added. A word opened during a save works out where it
  will stand, `after`, the part plus that number, and `follow` and
  `openPart` move the caret there. That is a copy of the prefix and
  suffix rule in `keepParts` in `engine/corrections.go`. The day
  `keepParts` changes, the window is wrong and no Go test sees it.
- The window also joins the typed word into the whole heard word,
  `withPart`, and sends the whole. Go writes the whole over what the
  plan holds. Read from the code by two of the simulations, not run: a
  second word of the same heard word saved before the first save's
  answer comes back sends a stale whole, and the first edit is lost.
  "ja war noch", then "noch" made "nochmal" before the answer, writes
  "war nochmal". The same timing with Backspace removes the wrong part.
  This is on main too.
- `follow` sets the open word back to what Go sent, so a letter typed
  before the answer is lost. `grow` counts a word put back beside a
  removed neighbour as a word added, though the whole does not change.
- Wails handles each call on a goroutine of its own, so two saves can
  reach Go's lock in either order.

## Five simulations

Each was run by an agent of its own, from the same brief, on the code
of the first fix. The full texts are kept beside the pull request's
thread. These are their summaries.

### 1. Who may know about whom

The window must know what to show and how much may be typed. It needs
no idea that a heard word has parts, or how they move. Go needs which
word an edit is about and what was typed. It needs no idea that a word
is open.

- An opaque id per word, made of the heard key, the part and the whole
  the part was read from, `h61200/1/war noch`. `SetWord` and
  `RemoveWord` take it and the text typed into that one word. Go joins
  it into the whole as the plan holds it now, under the lock of
  `editPlan`. When the whole changed since the id was made, Go moves
  the part by the rule pulled out of `keepParts`, `partsMoved`.
- The answer is `{clip, moved}`, old id to new id. The window renames
  its open word by it.
- Counted: the caption box reads 3 fields to correct a word instead of
  4, and holds no word rule instead of 4. About 105 code lines in its
  correction path, against 155 in the first fix and 100 on main.
- Weak: the id carries the person's text, so it may never be logged
  and needs a fuzz target. A stale id is resolved by a guess.

### 2. What changes together

Splitting the parts of a heard word and where each part stands after
it are one rule, so they live in one function.

- `WordView` carries `ID`, the key Go already keeps for a word said,
  `h61200` or `h61200/2`. `partsMoved` is the rule `keepParts` has
  inline. `editClipWords` compares the corrections before and after and
  returns the moves, so every word edit gets them without code of its
  own.
- `CaptionsView` carries a stamp of the clip's corrections, and each
  answer names the two stamps it moves between, so answers that arrive
  out of order are followed in order by a chain in a small
  `lib/wordnames.ts`.
- Counted: `WordView` 11 fields to 12, the caption box reads 4 instead
  of 6. About 88 lines of word identity in `Player.svelte` become about
  30, plus 25 in the new file.
- Weak: the chain is state in the window. Changing the engine's
  signatures touches 38 test calls.

### 3. Where state lives

Five pieces of state exist while a word is typed: which word is which,
the words as Go answered them, the edit in flight, where a word stands
after an edit, and the open word with its caret and text. Each gets one
owner.

- Which word is which and where it stands after an edit are Go's: the
  key `RemovedWords` already uses, and `moved` in the answer. The edit
  in flight is the window's existing ticket. The open word, caret and
  text are the window's.
- A new `TypeWord` in the engine joins the typed word into the whole
  and calls `SetWordText` or `RemoveWord` unchanged, so their 46 test
  calls stay.
- Counted: `WordView` JSON 11 fields to 10, as `said`, `whole` and
  `part` leave it. `RemoveWord` 5 arguments to 4. `Player.svelte` 5
  pieces of state to 4, 3 effects to 2, 15 functions to 11.
- Weak: `moved` is applied in the order answers arrive. The typed text
  is kept beside the node for the moment the node is redrawn.
- Found: Go spells a part key two ways, `partKey` with `/0` and
  `saidKey` without.

### 4. What runs together

Designed from the order of events. The fault is not the caret: the
window reads and rewrites the whole heard word from a copy that may be
stale, and two such writes race.

- Go resolves the word and applies the edit in one step, under the
  lock `editClipWords` already holds. Typing never waits.
- Ids that no other edit changes, a heard key and a serial, kept in
  memory on the video's `engine.Episode`, so two edits of different
  words commute. Two edits of the same word in flight carry the
  window's ticket, and the older is answered as overtaken.
- Counted: about 110 code lines in the correction path of
  `Player.svelte`, against 127 on main and 186 in the first fix.
  `fixing` from 8 fields and a nested one to 4.
- Weak: a new home for state in Go, with a lock and a lifetime. A
  ticket is ordering after all.

### 5. What a test has to build

Two halves, each proven where it can be seen. Which word the clicked
word is after an edit is a rule about corrections, proven by a Go table
test over a plan in memory. That the caret stays in the clicked word is
the browser's, proven by one walk.

- `MovedWords` answers, for each heard word whose text changed, where
  each old part now stands. `SetWord` gains a `part`, so `withPart`
  moves to Go. The window keeps a map of its nodes by `said/part`, which
  `moved` re-points.
- Six table rows with literal wants, among them two words of the same
  text, a removed part and a word typed back beside a removed
  neighbour, each also checked against the captions laid out after the
  edit. The random caption edit test gains one rule.
- One walk, which holds the answer of `SetWord` on purpose, instead of
  hoping the next click lands while the save is in flight.
- Weak: the window keeps a map of nodes. Answers out of order are not
  covered.

## What converges

In all five:

- **Go joins the typed word into the whole**, under the lock, from the
  whole as the plan holds it now. `withPart` leaves the window, and the
  lost update goes with it.
- **One rule for where parts move**, pulled out of `keepParts` and
  used by both.
- **The window drops** `sent`, `after`, `follow`, `openPart`,
  `withPart`, `wordCount` and the count of words with the same text.
- **The arithmetic is proven in Go**, by table tests over a plan in
  memory. A walk proves only the caret, with the save held on purpose.

In four of five:

- **Go names each word** by the key it already keeps, and **the answer
  to an edit says which names moved.** Simulation 4 makes names that
  never move instead, at the price of a new home for state in Go.
  Dropped, because only it needs that state, and the key Go keeps
  already names every word but the later parts of the one heard word
  being edited.

In one only, and dropped:

- Text inside the name (1): it would have to stay out of every log.
- Stamps and a chain of moves in the window (2), and a ticket per word
  (4): both answer two edits of one heard word in flight at once.
  The simpler answer is below, edits sent one after another.
- A map of nodes kept by the window (5): Go's name serves as the key.

Left open by all, and decided here: answers out of order. Two edits of
different heard words do not touch each other's names, so their order
does not matter. Two edits of the same heard word do. The window sends
its word edits one at a time, each once the one before it is answered,
so the name it sends is always renamed by every move before it, and an
edit whose word an edit before it took out is not sent. Each goes
through the edit every change of a clip takes, `EpisodeSession.edit`,
which lets go of one with no answer and holds back the states read
before it. That is plumbing, the way the window already keeps only the
newest answer, and no rule about words.

## The decision

![The caption box over Go's names for its words](../diagrams/app.svg)

From the bottom up:

1. **engine**, `engine/corrections.go`: `spliced(n, part, typed int)`,
   where each word of a heard word stands once typed words took the
   place of one of them. `keepParts` uses it. It is worked out from the
   edit, which says which word changed, never guessed from the words
   before and after by a prefix and a suffix, which two words of the
   same text fool and which took the word typed into as one taken out.
   A word edit takes a word's key and the text typed into that one
   word, joins it into the whole as the plan holds it, and returns the
   moves of that heard word's keys, `TypeWord`. It is the one word edit
   the engine has. `engine/episode.go`: every correctable `WordView`
   carries `Key`, spelled the way `saidKey` spells the words a caption
   edge is kept on, with no `/0` for the first word, so a word typed in
   after another moves no key.
2. **app's Go side**, `cmd/framefairy-app/words.go`: `SetWord(path,
   plan, clip, key, typed)` and `RemoveWord(path, plan, clip, key)`
   answer the clip and its captions in one, and the captions say the
   moves.
3. **interface**: `Episode.svelte` sends word edits one at a time,
   through `EpisodeSession.edit`, and hands the moves to the caption
   box. `Player.svelte` keys each drawn
   word by Go's key, renames its open word by the moves and keeps its
   caret. It sends a key and what was typed, nothing more.

Each layer uses only the ones under it. No layer is added, and no new
home for state: the names are the keys the plan already keeps.

## What follows

- **Cost**: one pull request, the one that had the first fix, with a
  commit for the engine and one for the bindings and the window, which
  change together, since a call and its place in `api.ts` are held to
  each other. Roughly 150 lines of Go, 150 of Go tests, and the window back
  to about the size it had on main.
- **It buys**: one copy of the rule, an edit that cannot overwrite
  another, and the arithmetic tested in milliseconds without a browser.
  The walk shrinks to what only a browser shows.
- **Performance**: the same, reasoned and not timed. Go compares the
  few words of one heard word on each save. A second save waits for the
  first's answer before it is sent, tens of milliseconds at most, while
  the person goes on typing.
- **Next changes**: a click that moves the playhead to its word reads
  `Land`, which Go already sends, and touches nothing here. Undo can
  answer the moves with the same `spliced`.
- **It was wrong if** the window again has to know how many words an
  edit made, or a Go change to how parts move needs a change in the
  window to keep the caret where it was.
