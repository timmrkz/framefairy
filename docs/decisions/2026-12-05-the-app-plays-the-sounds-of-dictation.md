# The app plays the sounds of dictation

Where the two sounds of dictation are played, the notes going up as the
microphone opens and going down as it stops. Go plays them, each on
speakers of its own, opened once the microphone has handed over its
first sound that is not silence and closed once the sound has played, and the stop sound goes out
before the microphone is let go of. The window plays no sound.

## The problem

Through Bluetooth headphones the start sound was never heard, while the
stop sound was. The user, in a report:

> So I was wearing my phones. I clicked on the dictate icons. I didn't
> hear anything.

In 30 words: headphones that record change how they carry sound as
their microphone opens. The window played the start sound on the old
way, during the change, so it was lost.

What was measured on the code as it was:

- The window played both sounds through a Web Audio context it woke on
  the press, `frontend/src/lib/chime.ts`, and the start sound once Go
  answered that the microphone was open.
- The log of the user's report said the microphone and the speakers were
  one device, its microphone at 16 kHz, and the start sound 203 ms on
  its way out. A Bluetooth headset that opens its microphone leaves
  high-quality playback, A2DP, for the headset profile, HFP, which
  carries both ways at 16 kHz, and what is played while it changes over
  is dropped.
- The stop sound was played while the microphone was still open, so on
  the way the headset already held, and it was heard.
- The window cannot know when the change is over. Only the microphone
  can, by the first sound it hands over that is not silence, which comes
  after it.

## Five simulations

### 1. Who may know about whom: the window keeps the sound, Go says when

Go sends an event when the microphone hands over its first sound, and
the window plays the start sound then, through the context it has.

- Layers: window, `Listen` in `listen.go`, the microphone.
- What moves: one event, `live`, in `events.go` and `api.ts`.
- Crossing: the event name and nothing it carries.
- Next changes: a third sound touches both sides.
- Cost: about 20 lines in Go and 20 in the window.
- Against it: a Web Audio context in a webview is opened on the route
  the system had when it was woken, the press. Whether it follows the
  route the headset changed to is the webview's, and nothing in the
  app could see it. And when to play is a rule, which the window keeps
  none of.

### 2. What changes together: the sound belongs to the microphone

The microphone the app already hands in, `microphone` in `listen.go`,
gains `chime(sound) <-chan bool`. The system's microphone opens the
speakers the system chose once its own first sound comes in, keeps them
open, and plays a queue of the sounds asked for on them. `stop` lets go
of both once the queue is played.

- Layers: window, `Listen` and `recording`, the microphone with
  `start`, `chime`, `stop`, miniaudio.
- What moves: the sounds out of `chime.ts` into Go, made the same way,
  two sine notes a fifth apart. The window drops its sound.
- Crossing: nothing new between Go and the window. One method on the
  microphone, which every test double already implements.
- Cost: about 270 lines with its tests, and about 60 lines less in the
  window.
- Against it: the queue, the speakers and whether they are open are
  shared with the speakers' callback behind one lock. This was the
  first version built, and the review found it could close the
  speakers while holding the lock their callback waits on, which
  never returns. It had no test, because nothing stood in for the
  speakers.

### 3. Where state lives: one device both ways

The microphone opens a duplex device in miniaudio, capture and playback
on one clock, and the sounds are mixed into its playback side.

- Layers: as 2, with one device.
- Against it: the playback side opens with the microphone, on the way
  the headset had before it changed, so the start sound faces the same
  change it does now. A duplex device also paces both sides together,
  so a headset that records at 16 kHz and plays at 48 kHz makes
  miniaudio convert on one side, and a speaker that fails takes the
  microphone with it.

### 4. What runs together: speakers for each sound

As 2, but each sound opens speakers of its own once the microphone has
picked up sound and the sound before it is over, plays, and closes
them. `stop` waits for the sounds asked for, at most a second each,
before it lets go of the microphone.

- Layers: as 2.
- What moves: as 2, without the queue.
- Crossing: as 2.
- Next changes: a new sound of dictation is one call of `chime`.
- Cost: the time speakers take to open, once for each sound, on a
  goroutine of its own, so nothing a person waits on waits for it. The
  stop sound starts that much later after Stop.
- For it: nothing is shared with the speakers' callback but the sound
  and how far it has played, which only the callback touches. No lock
  is held while speakers open or close.

### 5. What a test has to build: the speakers handed in

As 2 or 4, with the speakers behind a small interface, opened with a
function that fills each block and closed, which miniaudio implements
and a test stands in for. The rules of when a sound plays live in a
part of their own, `chimes`, which a test drives in a synctest bubble,
from several goroutines at once.

- Layers: the recording, the microphone, `chimes`, `speakers`,
  miniaudio.
- Crossing: `speakers.open(fill) (close, error)`.
- Cost: one interface and a stand-in for it in the tests.
- For it: every order of asking, picking up sound and stopping is
  tried with the race detector, which 2 could not do.

## What converges

In four of five:

- **Go plays the sounds**, not the window (2, 3, 4, 5).
- **The start sound waits for the microphone's first sound** (1, 2, 4,
  5): it is the one sign in the app that the headset has changed over.
  The user's reports later showed it has to be the first sound that is
  not silence, see What follows.
- **The stop sound is played before the microphone is let go of** (all
  five), which is why it was heard before.

Kept from one each, because they make the others safe:

- Speakers for each sound (4): no queue and no lock shared with the
  speakers' callback, so the hang of 2 cannot happen.
- The speakers handed in (5): the rules of when a sound plays are
  tested on their own, from several goroutines at once.

Dropped:

- Speakers held open with a queue (2): the hang, and no test.
- A duplex device (3): it opens on the old way too, and ties the
  speakers to the microphone's clock.

## Two more, from the user's reports

Candidates 4 and 5 grew out of 2, after its review. Two designs from
principles of their own came up only once the user's reports showed the
headset takes about a second to change over.

- **The Mac's own microphone while the headphones play**, from what the
  person hears: record through the Mac's microphone, so the headphones
  never change over, keep their sound and play the start sound at once.
  Against it: the microphone is the one the system chose, which is the
  person's choice in their settings, and the app would overrule it. A
  headset's microphone is near the mouth, the Mac's may be across the
  room. Whether to offer it is the user's to decide, as a feature of its
  own, not part of this fix.
- **The sound before the microphone**, from what comes first: play the
  start sound on the way the headphones have, and open the microphone
  once it has played and its time on the way out has passed, about
  0.4 s through Bluetooth. Against it: every recording starts that much
  later, through the Mac's speakers too, where nothing changes over, and
  the headset still takes its second to change over after it, while the
  sound has already said the person can talk. The user was offered it on
  a card and chose to wait for sound that is not silence.

## The decision

![The app's Go side](../diagrams/app-go.svg)

From the bottom up:

1. **miniaudio**, through `malgo`: the microphone the system chose, and
   the speakers it chose, each a device of its own.
2. **the speakers**, `speakers` in `cmd/framefairy-app/chime.go`,
   opened with a function that fills each block, and `systemSpeakers`,
   which opens them through miniaudio.
3. **the sounds**, `chimes` there: `chime` plays a sound once the
   microphone has handed over its first sound that is not silence, and
   the sound before it is
   over, on speakers opened for it alone and closed once it has played
   or after a second. `halt` plays nothing more, and `wait` returns
   once every sound asked for is over.
4. **the microphone**, `systemMicrophone` in
   `cmd/framefairy-app/listen.go`: hands its `chimes` what it took, and
   they keep to the first sound that is not silence. `stop` answers at
   once and lets go of the microphone once its sounds are over. Every
   context and device of miniaudio is set up and let go of under one
   lock of the listening, `audio`, because miniaudio does not allow two
   at once.
5. **the recording**, `Listen` and `hush` there: asks for the start
   sound once the microphone is open, and for the stop sound before it
   stops it, and logs each sound that played.
6. **the window**: shows that dictation runs, and plays nothing.

## What follows

- It buys a start sound on the way the headset holds while dictating,
  and one part that knows when a sound goes out. The window loses its
  sound and the press no longer has to wake one.
- It costs speakers opened for each sound, on a goroutine of their own,
  the microphone held until the stop sound has played, at most a second
  after Stop, and a start sound that comes once the microphone has
  picked up sound rather than with Go's answer. None of it was timed, a
  cloud session has no sound device. Read from the code: through the
  Mac's own speakers the wait is the microphone's first block of sound
  and the time speakers take to open.
- The first build waited for the microphone's first block, and the
  user's next report showed the start sound still lost. The headset's
  microphone handed over its first block 35 ms after the press, too soon
  for a headset to have changed over, and the start sound played 243 to
  391 ms after the press. A microphone that is there always picks up a
  little noise, so a block of nothing but zeros is the system filling in
  while the headset changes over. The sounds now wait for the first block
  that is not silence, and the log says when it came, `sounding`, beside
  the first block, `first`.
- It would be wrong if the start sound is still not heard through
  Bluetooth headphones: then the headset's first sound comes before its
  playback is ready, and the start sound has to wait longer, for which
  the log says how long after the press each sound played.
