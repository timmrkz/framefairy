# The app plays the sounds of dictation

Where the two sounds of dictation are played, the notes going up as the
microphone opens and going down as it stops. Go plays them, on the
speakers the system chose, opened once the microphone has given its
first sound, and the stop sound goes out before the microphone is let
go of. The window plays no sound.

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
  can, by the first sound it hands over, which comes after it.

## Five simulations

### 1. Who may know about whom: the window keeps the sound, Go says when

Go sends an event when the microphone hands over its first sound, and
the window plays the start sound then, through the context it has.

- Layers: window, `Listen` in `listen.go`, the microphone.
- What moves: one event, `live`, in `events.go` and `api.ts`.
- Crossing: the event name and nothing it carries.
- Next changes: a third sound, or a sound for another part, touches
  both sides.
- Cost: about 20 lines in Go and 20 in the window.
- Against it: a Web Audio context in a webview is opened on the route
  the system had when it was woken, the press. Whether it follows the
  route the headset changed to is the webview's, and nothing in the
  app could see it. And when to play is a rule, which the window keeps
  none of.

### 2. What changes together: the sound belongs to the microphone

The microphone the app already hands in, `microphone` in `listen.go`,
gains `chime(sound) <-chan bool`. The system's microphone opens the
speakers the system chose once its own first sound comes in, and plays
what is asked for on them. `stop` lets go of both once the sounds are
played.

- Layers: window, `Listen` and `recording`, the microphone with
  `start`, `chime`, `stop`, miniaudio.
- What moves: the sounds out of `chime.ts` into `chime.go`, made the
  same way, two sine notes a fifth apart. The window drops its sound.
- Crossing: nothing new between Go and the window. One method on the
  microphone, which every test double already implements.
- Next changes: a new sound is one call of `chime`. Another device the
  sound should go to is the microphone's to choose.
- Cost: one new file, about 270 lines with its tests, and about 60
  lines less in the window.

### 3. Where state lives: one device both ways

The microphone opens a duplex device in miniaudio, capture and playback
on one clock, and the sounds are mixed into its playback side.

- Layers: as 2, with one device.
- What moves: as 2.
- Crossing: as 2.
- Against it: the playback side opens with the microphone, on the way
  the headset had before it changed, so the start sound faces the same
  change it does now. A duplex device also paces both sides together,
  so a headset that records at 16 kHz and plays at 48 kHz makes
  miniaudio convert on one side, and a speaker that fails takes the
  microphone with it.

### 4. What runs together: the speakers opened with the recording

As 2, with the speakers opened beside the microphone in `start`, at the
press, and the start sound queued until the microphone picks up sound.

- Against it: the speakers are then opened on the old way and moved by
  Core Audio as the headset changes, which is the change the sound was
  lost in. It holds the speakers through a dictation that never picked up sound.

### 5. What a test has to build: the sounds on the machine

A speaker on `engine.Machine`, beside the clock and the media engine,
which the app hands the system's and a test a fake.

- Layers: window, `Listen`, `engine.Machine.Speaker`, miniaudio.
- Crossing: a new field on the machine, and an interface the engine
  holds for something only the app does.
- Against it: the command line has no dictation, so the engine would
  carry a part it never uses. The speaker would not know when the
  microphone picked up sound, so `Listen` would have to wait for that and hand it
  on, which 2 gets by keeping both in one part.

## What converges

In four of five:

- **Go plays the sounds**, not the window (2, 3, 4, 5). Only 1 keeps
  them in the window, and only by having Go tell it when.
- **The start sound waits for the microphone's first sound** (1, 2, 4,
  5): it is the one sign in the app that the headset has changed over.
- **The stop sound is played before the microphone is let go of** (all
  five), which is why it was heard before.

In one only, and dropped:

- A duplex device (3): it opens on the old way too, and ties the
  speakers to the microphone's clock.
- A speaker on the engine's machine (5): the engine would carry a part
  only the app uses.

Decided here: the speakers are opened once the microphone picks up sound, not
at the press (2 over 4). Opening them then costs the time a device
takes to open, once per dictation, on a goroutine of its own, so
neither the press nor the first words wait for it.

## The decision

![The app's Go side](../diagrams/app-go.svg)

From the bottom up:

1. **miniaudio**, through `malgo`: the microphone the system chose, and
   the speakers it chose, each a device of its own.
2. **the microphone**, `systemMicrophone` in
   `cmd/framefairy-app/chime.go`: `start` opens the microphone, and once
   it has handed over its first sound opens the speakers. `chime` queues
   a sound and answers whether it was played. `stop` answers at once and
   lets go of the speakers and the microphone once the sounds asked for
   have played, or after a second, for speakers that have gone.
3. **the recording**, `Listen` and `hush` in
   `cmd/framefairy-app/listen.go`: asks for the start sound once the
   microphone is open, and for the stop sound before it stops it, and
   logs each sound that played.
4. **the window**: shows that dictation runs, and plays nothing.

## What follows

- It buys a start sound on the way the headset holds while dictating,
  and one part that knows when a sound goes out. The window loses its
  sound and the press no longer has to wake one.
- It costs a second device opened for every dictation, on a goroutine
  of its own, and the start sound now comes once the microphone has
  picked up sound rather than with Go's answer. Neither was timed, a cloud
  session has no sound device. Read from the code: through the Mac's
  own speakers the wait is the microphone's first block of sound.
- It would be wrong if the start sound is still not heard through
  Bluetooth headphones: then the headset's first sound comes before its
  playback is ready, and the start sound has to wait longer, for which
  the log says how long after the press each sound played.
