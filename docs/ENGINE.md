# How the engine works

The engine in `engine/` does all the work. The command line and the app are
two front ends for it and call the same code. This page explains the ideas
behind it. [CLI.md](CLI.md) and [APP.md](APP.md) explain how to use them.

## Hearing the audio in pieces

The speech model is given the audio in pieces of 15 to 30 s, and the
engine chooses where to cut them, `engine/audio.go`. The model takes any
length it is given, so the length is ours to choose, for two measured
reasons. Its memory grows faster than the length: on top of the 0.9 GB the
model takes, a piece of 15 s takes 0.09 GB more, 60 s 0.4 GB, 4 minutes
1.9 GB and 6 minutes 4.2 GB, while it hears 10 times faster than real time
at 15 s and 4 times at 6 minutes. And a cut inside a word makes the model
hear that word as another word, "Bank" as "Bahn" and "Geruch" as
"Großmutter". So a piece ends at the middle of the quietest 300 ms
between 15 and 30 s. There is no threshold: some moment is always the
quietest, so a cut is never impossible.

That rule was measured against the alternatives over a whole recorded talk
of 18 minutes, 3219 words, scored against the talk's own transcript, clean
and with something under it the whole time:

| | clean | music | street noise | a second voice |
|---|---|---|---|---|
| a cut every 30 s wherever it lands | 123 wrong | 134 | 175 | 723 |
| the quietest 300 ms, the rule | 123 | 112 | 140 | 696 |
| every 30 s, keeping only the words that end 2 s before the cut and starting the next piece before the first word left out | 122 | 137 | 160 | 705 |

Speech is louder than what lies under it, so the quietest moment is still
a gap between words when there is music or traffic, and that is where the
rule is better than cutting blind. Cutting by the model's own word timings
and hearing the seams twice did not beat it and costs 8 percent more
hearing. A second voice talking the whole time costs a fifth of the words
whatever the cut, because the model writes down both speakers. The width
of the quiet moment was measured the same way, over clean, music and
street: 100 ms 393 wrong in all, 200 ms 414, 300 ms 375, 400 ms 375,
600 ms 415. 300 and 400 are the same within what one talk can tell.

How fast it hears was measured on the macOS runner, an Apple M1 with 3
cores, over three minutes of a recorded talk, `scripts/speechbench`:

| | pieces of 15 s | 30 s | 60 s |
|---|---|---|---|
| on the processor, 3 threads | 13.5 times real time | 15.0 | 9.2 |
| on the processor, 6 threads | 5.6 | 6.5 | 6.5 |
| through CoreML, 3 threads | 7.1 | 0.4 | 0.3 |

Pieces of 15 to 30 s are where it is fastest. More threads than the
machine has cores make it more than twice as slow, so the app never asks
for more than the cores it has, and at most 8. Hearing two pieces in one
pass gains nothing that holds. CoreML is slower on the runner and changes
a few words: it compiles the model again for every new length of audio,
and the pieces the app cuts are all of different lengths.

On a real Mac, an M2 Max with 12 cores, over three minutes each of three
parts of one episode, `make speechbench`:

| | pieces of 15 s | 30 s | first piece |
|---|---|---|---|
| on the processor, 4 threads | 38 times real time | 37 | 0.9 s |
| on the processor, 8 threads | 46 | 45 | 0.9 s |
| through CoreML, 8 threads | 24 | 23 | 5.0 s |

CoreML is half as fast here too, needs 5 s before the first piece and
changes up to 20 words in three minutes, so it stays out even with pieces
of one length. Hearing two pieces in one pass gains 3 % at most and changes
words, so it stays out as well. The thread count does not change a single
word.

**Several copies hear side by side.** One copy gains little from more
threads, 38 times real time with 4 and 46 with 8, so most of a big machine
sat idle while it heard. The app now loads several copies of the model,
`asr.Pool`, and each hears the next piece as it finishes one. The pieces
are cut exactly as before, and what they hear is taken in the order it was
said: a piece that is done early waits for the ones before it, so the
transcript and every save of it reach only as far as all of it has been
heard. The end of a part, a pause and the end of the audio each wait for
every piece still being heard. Measured on the same M2 Max, over
ten minutes of an episode, `make speechbench`:

| copies | threads each | real time | an hour takes |
| -----: | -----------: | --------: | ------------: |
|      1 |            8 |     47.3x |          76 s |
|      2 |            4 |     70.1x |          51 s |
|      3 |            3 |     76.2x |          47 s |
|      4 |            2 |     82.6x |          44 s |
|      4 |            3 |     76.5x |          47 s |

The same 1206 words every way. How many copies, with how many threads, is
decided by the machine the app runs on, `asr.Mix`: the threads in all are
its performance cores, where macOS tells them apart, or every core where
the system does not. With 6 or more they go two to a copy, with fewer one
to a copy, which was fastest on the 3 cores of an M1 and the 4 of a cloud
machine too. Every copy holds the model once more, about 0.9 GB, so there
is a copy for every 8 GB of memory, and four at most, the most measured.
Where memory allows fewer copies, each takes more of the threads. On the
M2 Max with 32 GB that is four copies of 2 threads, an hour in about 44 s
where it took 76.

A smaller model was tried against it: NeMo's multilingual FastConformer
transducer, in the same library, with German among its ten languages and
about a fifth of Parakeet's size. On 4 cores it heard twice as fast, 23
times real time where Parakeet heard 11, but it heard "Alles hat ein Ende,
nur die Wurst hat zwei" as "Alice had an end. No divorce hath thy", where
Parakeet wrote it down right. A podcast in German needs the German heard,
so Parakeet stays. Of the other models the library carries, Parakeet v2
hears English only, and Canary and Whisper were not tried: they are a
different kind of model, which writes its answer after hearing rather than
as it hears, and whether they give the word times the captions need, and
how fast they are here, is still to be measured.

### Heard in parts, where it is needed first

The transcript is one file for the whole episode, `logs/words.json` with
its loudness in `logs/words.frames`, and it holds the parts of the episode
heard so far, `parts`, which need not start at the beginning or meet. A
search needs its window heard and a clip made by hand the minute or so
around the playhead, so `LoadTranscript` is asked for a window and hears
only what of it is not heard yet, wherever that is. A playhead near the end
of a four hour episode no longer waits for the hours before it.

What is heard is not only what the file holds. Saving rewrites the whole
transcript, so it happens seconds apart, while every chunk the recogniser
finishes says where it got to. The hearing tells the video's `Episode`
chunk by chunk, `reach`, and `Episode.Reached` joins that with the parts
on disk. It never shrinks, because reading does not unhappen: what a
hearing reached and had not saved when it stopped is still heard. Only a
transcript out of date or a work folder gone starts it over. The app
sends it in the state of the video, with `HeardOf`, `HeardOver` and
`NotHeard` for the window and the parts not heard yet, so the range
picker's edge moves with the work and the workspace counts nothing
itself. See `engine/reached.go`.

A part is read the way the loudness is, `audioFrom`: ffmpeg seeks before
the input to a fifth of a second before the frame, and `atrim` cuts at the
timestamp of the frame. It lands on the sample: read from 4 s on, a tone gated five times a
second reads the same as the whole episode at the same moment, frame for
frame, but for a frame or two a dB apart on an edge of the tone, where a
shift of 10 ms differs on every edge, `TestAPartOfAudioLinesUpWithTheWholeEpisode`.
Before the parts, carrying on counted samples from the start instead, and
the reason given was that a seek lands on the packet and differs by up to
23 ms between builds. With the seek before the input, ffmpeg 8.1 trimmed
what it decoded before the point and landed. ffmpeg 9.0 drops the first
packet after the seek point whole instead, up to 64 ms of 16 kHz AAC,
while its timestamps stay right. The samples in the pipe carry no time,
so the part started late by that much. Cut by timestamp, it lands with
both, and a render's sound does the same, see `soundLead`.

A part that starts before a late picture's first frame is read from the
start of the file instead, because ffmpeg seeks every stream to the key
frame of the picture and a seek there hands back sound from where the
picture starts, up to a tenth of a second out of step. The render reads
that sound the same way, see `leadOf`, and
`TestSoundResumedBeforeALatePictureIsTheSoundThere` holds it.

Each part is read with 3 s of audio on either side, `hearingPad`, so every
word in it is heard whole: audio cut inside a word is heard as another
word. Where two parts meet, `addHeard` keeps each word once. A word belongs
to the part it starts in, and a word of the new part that starts within a
tenth of a second of the neighbour's word across the join is that same word
heard twice, and left out. Two hearings of one part at once each add only
what the other has not, under the file's lock. `TestPartsMeetWithEveryWordOnce`
cuts its parts inside words on purpose and gets every word once.

A transcript written before version 3 ran from the start without a gap and
is read as that one part, up to where carrying on would have started.

The silence level a word is moved onto the sound by comes from the
video's own loudness, measured before its first word is heard and kept
with its transcript as `mean`, see `videoLevel` and `addHeard`. It is the
mean over 30 places of 10 s spread evenly over the video, or over the
whole of a video shorter than that, a few seconds of decoding however
long the video is. It used to be taken again over all that was heard
after every part, so it moved while a video was heard, and with it where
the words already heard start and end, the lines they make and the pauses
the prompt marks. Text already written then changed under the model
reading it, and a clip found early moved its edges. Taken
from the first part saved instead, it depended on how fast the machine
heard, and a slow one that saved room noise alone first found no pause in
that video at all. Measured from the file, the same video has the same
level on every machine, however its hearing is cut into parts.
`TestTheLevelIsTheVideosHoweverItIsHeard` hears one video three ways and
gets one level. A transcript written by an older build keeps the level
that build left in it.

## The loudness of the whole episode

The waveform is the loudness every 10 ms, and the transcription measures it
as it hears. But the transcription hears only what a search or a clip made
by hand needs, so for the rest of the episode there was no waveform until
one reached it. `engine/levels.go` measures it on its own:
`MeasureLevels` decodes the audio and takes the same readings from the same
16 kHz samples, with no speech model, into `logs/levels.frames` and
`logs/levels.json`. Audio decodes at a few hundred times real time, so an
hour takes seconds, but four hours still take the better part of a
minute, and a playhead put near the end waited for all of it. So
`MeasureLevels` runs several ffmpeg at once, half the cores and eight at
most, each from a place of its own, with `-ss` before the input so
ffmpeg seeks rather than decodes its way there. Sound has no key frames,
so any place is a place to start. It is told what the clip timeline
shows, and one ffmpeg measures that first. The others take the longest
work left: a part nobody measures, from its start, or the second half of
what is ahead of another ffmpeg, when that half is longer than 30 s,
`levelsShare`, about what an ffmpeg takes to start. After every read an
ffmpeg asks where the clip timeline looks, and when the view has moved
to a part not measured yet that no other ffmpeg is in, it stops and
starts again there. An ffmpeg out of the view runs at a lower priority,
`tool.Lower`, so it gives way to the hearing, which takes every fast core
while it runs, and with cores to spare it runs as fast as ever. An hour
took 11.7 s with one ffmpeg and 3.3 s with four, measured in a cloud
session. It starts a fifth of a second
early and `atrim` cuts that off by timestamp, `levelsLead`, which is
`soundLead` counted in frames, one number for both: the first
40 ms after a seek came out up to 4 dB off, because a packet of
compressed audio is decoded together with the one before it, and ffmpeg
9 drops the first packet after the seek point whole. A part that ends
between two writes is written when it ends. A run ends where it meets a part
measured already, so nothing is measured twice.

Every read is handed to the video's `LoudnessSchedule`,
`engine/loudnesslook.go`, which holds the loudness the way `Loudness`
lays it out and keeps the levels for zooming out right as each reading
comes. The clip timeline looks at it through `/frames/levels/look` with
its view and the version of what it holds, the way the video preview
looks for a frame, through the same code, `looks` in `engine/looks.go`.
A view the window lacks readings of is answered at once with the bytes
of the view in each level, one not measured yet the moment the
measuring brings some, and a newer look answers the one before as
overtaken. See
[the decision record](decisions/2026-11-21-the-waveform-keeps-up-with-the-hand.md).

What it has is written every half second, frames first and the json
after, which gives the parts measured as frame numbers and, once a run
has reached the end of the audio, how many frames it has. So `ReadLevels`
never hands out a reading the json does not vouch for, and the waveform
grows as it runs. Only the frames measured since the last write are
written, where they belong in the file, and neither file is flushed to
the drive, because the loudness can be measured again: written whole and
flushed each time, four hours were 158 MB written and 104 full flushes,
`F_FULLFSYNC` on macOS, now 5.8 MB and none. Levels of a file that has changed since are none, and a
measuring cut off carries on with the parts it has. Version 1 of the file
ran from the start with no gaps and is measured again. `Levels.Over` lays
these over the transcript's readings, so the waveform has whatever either
has measured. They are the same numbers where both exist.

`Loudness` turns them into what the clip timeline keeps and draws every
view from: a byte a reading, -90 to 0 dB in half decibels, and after
them the loudest of every two, four, eight and so on, for zooming out,
about as long again, after a head that says how to read them. Two hours
are 1.4 MB, made in about 2 ms. `EpisodeStatus.Loudness` is a stamp that
changes whenever the files would give other bytes, which tells the window
to read them again whole, once the measuring has ended. See
[the decision record](decisions/2026-11-18-the-window-holds-the-loudness.md).

## How words get their timing

The recogniser gives every word a start and a duration, on an 80 ms grid. It
can fold a pause into the words around it, so a word after a pause may start
early and a word before one may end late. More often a word before a pause
ends early: the recogniser gives a word's last piece a duration of at most
four of its steps, 320 ms, however long the sound is held. Measured with the
speech model on its own test recordings, 7 of 64 words, nearly all of them
the last word before a pause, ended while their sound went on for 30 to
160 ms more.

The loudness measured every 10 ms corrects all of that. A word stamped inside
a real pause moves forward to where its sound starts. A word stamped just
after an onset moves back onto it. A word running into a pause ends where the
sound stopped, and a word whose sound goes on past its end follows it to
where it stops, however long that is, when it stops before the next word: a
word lasts as long as its sound. Sound that runs on into the next word is left
to that word: it is the next word said early, not this one held. In the user's
episode "ich." ended a sentence and "Also," followed with no pause, and a
word end that followed the sound gave "Also"'s first sound to "ich.", so a
clip starting at "Also" opened its captions with "ich.". The sound stops
where a quiet begins that lasts 150 ms, as long as a word's start needs, or
that runs to the next word. A shorter quiet is a breath inside the word, or
room noise dipping under the floor for a moment, and taken as the end it
would carry the word over the whole pause after it whenever the noise
dipped once. Sound that never stops before the next word, music or room
noise, leaves the recogniser's end the same way. The sound was followed for
0.4 s at most until November 2026. The user dragged a clip's start into a word
whose sound went on longer than that, still to be heard in the waveform,
and the clip no longer said the word, so its caption went. A single quiet
frame at a word start is left alone, because many words begin softly.

A word that ended early was more than a caption that went early. A clip's
pieces keep 0.1 s of air after their last word, so the render cut off the
end of the last word of a piece while it was still being said.

Measured on test audio with known word starts, a typical start ends up 6 ms
off and 9 in 10 are within 15 ms. Inside continuous speech there is no pause
to correct against, so the recogniser's own accuracy applies, which is within
50 ms for 9 words in 10 in the tests so far.

The recogniser's own timings are what gets stored in `words.json`. The
correction is applied on every load, so improving it never needs a new
transcription.

`words.json` carries a version. Version 2 keeps a number apart from the
word before it, where version 1 glued it on, for example "am15." for
"am 15.". A version 1 file is still read as it is, numbers and all, since
an update has to read what an older version wrote. Only a new
transcription splits the numbers.

Transcribing a window that does not start at the beginning, after an
interrupted run carried on or with `--from`, reads its part the way every
part is read, `audioFrom`: a seek before the input and a cut at the
frame's timestamp, see the parts above. It no longer decodes from the
start of the file and counts samples.

## Recipes

A recipe is one way of asking the model for clips, in `engine/recipe.go`:
what it is told, how the transcript is written out for it, what shape its
answer takes, and how that answer is read back. A recipe may number what
it likes, lines or sentences or paragraphs, as long as each thing it
numbers is a run of whole lines. Its answer is turned into runs of lines,
and everything after that is the same for every recipe: the words and
their times, the cuts, the framing and the captions. So the precision of
the captions never depends on what the model was shown, and the model can
be asked in terms of the story while the engine keeps the milliseconds.

| Recipe | What the model reads | What it answers |
| --- | --- | --- |
| `lines` | every line of speech numbered, with its length, the pause before it and its level, see below, and a brief for any video: the heart of a story and its payoff are never cut, the clip starts on the least a stranger needs and ends on the payoff, the length comes after that, at most N clips, and the task said again after the transcript | at most N clips, as runs of lines |
| `heart` | the `lines` brief and transcript, told that a program fits the length so it need not count seconds | at most N clips, each with its heart, the lines never cut, and the runs of lines the story reaches. The engine fits each to the length around the heart, so it is never asked again |
| `heart-opening` | `heart`, with the opening asked for too: the first line a stranger needs, the question or the setup that says who, when and where | at most N clips, each with its opening, its heart and the runs of lines the story reaches. The engine never starts a clip after its opening |
| `heart-lean` | one message from `engine/prompts/heart-lean.txt`: the transcript first, only the words, then the task once with the length in words | as `heart-opening`, without a slug and with a reason of at most twelve words |
| `points` | one message from `engine/prompts/points.txt`: the transcript, only the words, then the task with the length in words | one line a clip without JSON: start, payoff and end, one stretch, the title and the reason. The pauses are left to the engine, which never starts a clip after its start |
| `middle` | one message from `engine/prompts/middle.txt`: the transcript, only the words with `…` before a line after a pause of a second or more, then three sentences with the length in words, nothing of videos, shorts or JSON | one line a story without JSON: a line inside it, its start and its end. The engine never starts it later and never ends it before the line inside it, and ends a story too long earlier. A clip is named after its first words |
| `stories2` | the `lines` brief with the transcript as `stories` writes it | at most N clips, as runs of sentences |
| `stories-edit` | `stories`, then in the same conversation the clips as cut, measured | the same clips again, with the edges moved where the opening or the landing is wrong, the thinking split half and half between the two asks |
| `stories` | a brief for any video, the transcript as sentences in paragraphs, a time at the start of each paragraph, three dots for a pause of a second or more, and the length asked for in words at the speaker's own rate | up to N clips, the strongest first, as runs of sentences |

`middle` is what the app uses, since the user's comparisons of 3 October, see
[PROMPTS.md](PROMPTS.md). `lines` was before it. The others are tried with `--recipe` and
compared with `--compare`, see [CLI.md](CLI.md#trying-other-ways-of-asking).
A sentence in `stories` ends where a line ends one, or once it has run
30 s, and never at a pause alone, since a sentence cut at a pause was a
place for a clip to end mid-sentence. A pause of a second or more inside
a sentence shows as three dots. A paragraph ends before a pause of 1.5 s or
once it has run 45 s. Sentence numbers say nothing of time, and the first
version of `stories`, which gave only the paragraph times, ran 8 of 10
clips far past 30 s. The second says the length in words too, from the
words and seconds of the window: at 2.2 words a second, 20 to 30 s is
about 43 to 65 words. It left sentences out for the first time, and gave
every sentence a run of its own, so every pause between two sentences was
cut and 8 of 12 clips came out short. `stories` leaves the pauses to the
engine, so since the third version runs that follow each other are one
run, `Recipe.Joins`, and the brief says a new run starts only where
something is left out. In `lines` two runs that meet still cut the pause
between them, because there the pauses are the model's.

**Tried and taken out: who speaks.** A `dialogue` recipe once told the
voices apart with two small models through the speech library, pyannote's
segmentation and NVIDIA's TitaNet, and showed the model a paragraph for
every turn with the speaker's letter. On the user's episode, at the same
thinking, it cost 22 s more per 30 minutes (75 against 53) and not one
clip opened differently: the model began the stories where the guest
began telling them either way, and never on the question, though told a
story often starts there. It is in the repository's history.

**Every edge of a clip lands on a sentence**, `engine/edges.go`. Five
searches cut the same story with three different first words and four
different last ones, most of them mid-sentence: the line the model
stopped on ended on a comma and the sentence went on over three more. So
the start, the end and every cut inside a clip move to the nearer place a
sentence begins or ends, when that is at most 8 s away, `sentenceReach`.
Further than that the model's edge stands, since a transcript can go a
while without a full stop. Runs that overlap once they are whole
sentences are one. This is done before a clip is measured, so the length
check sees the clip as it will be cut. An edge moves to the nearer
boundary unless that takes the clip past the longest length asked for,
and then it moves the other way: the model stopped the umbrella story on
the comma of the sentence after its payoff, the nearer boundary ran it to
35 s, and the length limit then cut the payoff out of its middle. Now it
ends on the payoff. A filler word at the start of a
clip goes, unless the line after it goes on in lower case: then it is the
first word of the sentence, "Und" before "irgendein Typ auf dem Schulhof",
and without it the clip would start mid-sentence.

Whatever the recipe, the model sometimes gives one moment twice, a line
apart. A clip that shares more than half the lines of the shorter of the
two with a clip before it is left out and said in the log, and the clips
after it move up, so a slot is never spent on the same moment.

**Clips are fitted to the length by measuring them.** Three runs of the
same prompt gave clips of 10 s on one and of 60 s on another. A model
cannot tell time from line or sentence numbers, and the engine knows it
to the millisecond. So with a local model, a clip under 90 % of the
minimum or over 120 % of the maximum is held back as the answer arrives,
the bounds the log has always flagged. Once the answer is in, the model is
asked once more, in the same conversation, `engine/fit.go`: how long each
held clip runs, how far off it is, and how long each line or sentence six
either side of it lasts. It gives those clips again, shortened by leaving
out what lies between the opening and the payoff, or lengthened with what
belongs to the moment. The model stays loaded for 30 s after its answer,
`fitKeep`, so the second ask shares the first one's start and llama-server
reads only the answer and the new question. The log says how many tokens
of the prompt were new. It answers without thinking: with a thousand
tokens of thought the second ask took 20 to 26 s, most of it thought, for
a question the numbers in it already answer.

Whichever of the two is nearer the length becomes the clip, so a clip is
never lost, and one that ran into another clip keeps its first form. An
answer counts for a clip only when it carries the clip's slug, or stands
in its place under a slug no other clip has, for a model that renamed it.
Asked about the mirror story, Gemma once gave the umbrella story back,
the first clip of its answer. The engine took it for the mirrors by its
place, found it was the umbrella story again, and kept the mirrors at
43 s without a word. Now a clip the answer leaves out, or gives another
clip in place of, is named in the log and asked for once more, alone,
with the request ending in `Give only "…", no other clip.` so the model
does not read the same question twice. After that it stays as it was.
Answering without thinking, the model sometimes gives a clip back
unchanged. Such a clip stays whole, flagged in the log, for a hand to trim
in the app. An automatic cut was tried and taken out again: the engine
cannot tell where the heart of a story is, and on the user's episode it cut
the setup off the mirror story when it cut from the start, and the payoff
out of the umbrella story, twice, when it cut from the middle. A complete
story of 38 s is worth more than one of 19 s without its core.

**`heart` asks once.** The second ask costs the time of writing every
held clip again, and the clips it holds back wait for it, which in the
app was a minute of "Fitting to the length" on four of six cards. Cutting
to the length without asking failed because the engine did not know
where the heart was. So `heart` asks the model to name it, `Recipe.Hearts`,
and `fitToHeart` in `engine/heart.go` fits the clip on whole sentences
as it is shaped: what runs on past the heart goes first, a sentence at a
time, then setup from the start, and never the heart. A step that would
leave the clip further off the length than it was is not taken. A clip
too short takes in the sentence before it, the way I grows a clip made by
hand, and the one after only where there is nothing before it to take,
never into another clip and never past the longest length. A clip whose
heart alone runs past the length stays whole. A heart that cannot be
read leaves the clip as the model kept it. It works the same with a
model in the cloud. The heart is grown to the sentences its lines are in
before the edges are put on sentences, so no edge cuts a line of it:
once a heart ended on a comma and the clip ended there.

The first comparison, on the first 30 minutes of the user's episode with six
clips asked for: `lines` took 88 s, asked twice and still left two clips
off the length, 41 s and 57 s. `heart` took 77 s with its full thinking,
`heart@1024` 36 s and `heart@0` 22 s, all asked once. `heart@1024` found
much the same stories as `lines`, every one within the length. `heart@0`
named whole stories as hearts, so one stayed 55 s, and chose weaker
moments. But `heart` started stories later than `lines`, by the model's
own choice: the umbrella story without "I was a small kid, second, third
grade", the mirror story without the father's art. So `heart-opening`
asks for a third point, the opening, the first line a stranger needs,
and the engine never starts a clip after it, even when it stays long.

Why the prompts look the way they do, what each part costs and the ones
being compared are in [PROMPTS.md](PROMPTS.md). A prompt kept in
`engine/prompts/` is exactly what the model is sent, the system part
where there is one and the request, filled in by `prompt` in
`engine/prompts.go`. `lines`, `heart` and `heart-opening` are kept there
too, held word for word to what they sent before by the prompts in
`engine/testdata/prompts/`. An answer without slugs gets them from its
titles.

A recipe with `Edit`, `stories-edit`, holds back every clip, not only
those off the length, and the second ask is about the edit: where each
clip opens and where it lands, what it leaves out, and its length. The
first ask thinks half the budget and the second the other half, so it
thinks no longer in all. An edit is taken unless it runs further off the
length. The clips appear once the second answer is in, not one by one. The
answer to the second ask is saved in the reply file as `fit`, and the one
to asking once more as `refit`, so a search that reuses the reply is
fitted the same way without asking. The second
ask is not recorded for training. What a person does with the fitted clip
is.

## Lines, cuts and captions

The model reads the transcript as numbered lines. A line ends at a pause of
0.45 s or more, at a sentence end once the line is 2.5 s long, or before it
would pass 14 s. Each line shows its talking time, the pause before it, and
whether it was said noticeably quieter or louder than usual:

```
[17] 1.0s (pause 1.1s) Ich habe immer eine tolle Idee.
[19] 7.1s (pause 0.9s, quieter) bastle ich daran, weil ich da Bock drauf habe.
```

The model answers with runs of lines to keep, `"keep": [[12, 18], [24, 27]]`.
Pauses inside a run stay, material between runs goes, and each cut keeps
`--keep-pause` of air without ever reaching into a word that was left out.
A leading or trailing line holding only hesitation ("äh", "und", "also") is
trimmed off.

What comes out of that is a proposal, not the last word. Every cut a clip
carries is a gap between two of its pieces, and the app can move one, put
one back or make one, through `Reshape` in `engine/shape.go`, which
takes a gesture and makes the same change `ShapeClip` shows while the hand
moves. It goes through `editPlan` like every other edit, so the plan keeps
its shape and its unknown fields. A clip keeps no words, see
[WORDS.md](WORDS.md), so there is nothing else to bring up to date. A piece a cut is made inside becomes two, and both keep
the framing of the piece they came from, so cutting never moves the
picture. A cut swallows any word it touches and then leaves `--keep-pause`
of air on each side that stays, which is why a cut dragged over a pause
takes the whole pause and one dragged over speech takes whole words.

Captions are made of the same words. Where their timing is a little off
from what is heard, a caption is moved by hand: the plan keeps, per clip,
when the caption that begins on a word appears and when the one that ends
on a word goes, in `caption_times` keyed by that word: the key of the
heard word it is made from, the millisecond the recogniser heard it start,
and after a slash which of its words it is when a correction made it
several, `h61200` or `h61200/1`, see `saidKey` in `engine/words.go`. The
silence level, which moves where a word starts on the sound, then moves no
caption off its word. A key from before, the bare millisecond the word
starts on the sound, is still read that way, and the next caption moved in
the clip keeps them all anew, `rekeyCaptionTimes`. `moveCaptions` in `engine/lines.go` puts them there
when captions are built, never over the caption beside them and never
shorter than a tenth of a second, and a timing kept against a word that no
longer begins or ends a caption is left unused.

A clip keeps where its outer edges were before anything changed them in
`found`, two numbers, start and end, written by `editPieces` the first time
its pieces change and never after, and read by `readFound` in
`engine/clips.go`, which takes nothing but two numbers in order. A double-click
on an edge of the clip on the clip timeline trims it back there.

**What is put back takes the clip's crop.** A clip has one crop, and one
for each way a part of it is turned, see Rotation below. Whatever a gesture
brings back, a cut put back or an edge moved out over what the clip leaves
out, is framed like the pieces turned the way it is, `framedBack` in
`engine/shape.go`, so a crop placed by hand comes back with it. Pieces
that meet become one piece again, `meet`, unless a rotation starts or ends
between them, `partedAtTurns`. Two pieces that meet have no cut between
them, so a join or a move there is refused. An edge of the clip dragged
into a cut pushes the cut's near edge ahead like a snow shovel, `shovel`,
with a frame of the clip between them, `leastPiece`, the least a piece
or a cut may hold and the same least a moved cut's edge leaves beside
it, so the edge stays under the hand and both can still be dragged. The
cut's far edge stays where it is, so the cut gets narrower as the edge
goes in, down to a single frame, and once the edge is a frame from its
far side it is gone and the edge goes on into what it took out. A cut
made by hand can be a single frame too, so one frame can be taken out of
a video. Where the frames are not known, the least is `MinCut`. A cut the
edge has gone past goes with the part trimmed off. Only the edge dragged
pushes, and only once it has moved in, so a press or a drag outward moves
no cut. The keyframes the edge and the narrower cut cover are carried as
they are with no cut, see `carry` in `engine/cropmarks.go`. The edge goes
as far as the clip keeps a second, counting each cut ahead of it as
narrow as the edge has pushed it, `cutsAhead`, and where a cut leaves too
little behind it, the edge stops before that cut, `outOf`. The edge of a cut stops
there too: a cut moved takes out no more than the clip has to spare over
its second. Every step of a drag starts from the clip as saved, so a drag
back out puts the cuts back where they were.

A step of a drag costs about the same however long the clip is. Where an edge
lands reads only the words within `landingReach` of the hand, and the
captions from the pause before them, `wordsNear` and `goesNear` in
`engine/shape.go`. Captions start afresh after a pause long enough to
part them, and a caption too short to stand alone that rides on over it
still ends where its words end, so where the captions after the pause
end is the same however they are laid out before it. That makes it the
same landing as one read from every word, which
`TestAnEdgeLandsTheSameReadOnlyNearTheHand` holds. The captions of the
step are laid out again only near what the step changed, and the rest
are taken from the drawing of the step before, `laidNear` in
`engine/captionsnear.go`, moved on the clip's clock by as much as the
clip grew or shrank. The interface says which drawing it has, by its
track, and gets only the captions laid out again, with a `Splice` that
says where they go. Where the captions laid out again do not meet the
ones before as they should, the clip is laid out whole.
`TestCaptionsLaidOutNearAChangeAreTheWholeClipsCaptions` holds that the
two are the same. Every caption of the clip laid out and sent on every
step took 46 ms at a clip an hour long, and the user found the drag slow. What
still grows with the clip is moving the captions after the change on its
clock, every caption of it on a drag of the start: about 0.6 ms more at
a clip an hour long than at one a minute long, in a cloud session. A clip once also kept the
pieces it was found with, `found_segments`, to frame what was put back by
the camera it showed. A clip used to be parted at every camera switch with
a crop for each camera, which the user never saw at work in their own two-camera
podcast. The crop as filmed, `crop_x`, is the whole
clip's, kept on every piece, turned or not, because a part turned back
plays with it. Only the crop on the picture turned, `crop_x_turned`, is
shared by the pieces turned alike alone, and a piece standing as filmed
has none. A plan from before that plays
every piece with the crop of its first piece placed by hand, or of its
first piece where none was, `oneCrop` in `engine/clips.go`, since a crop
a person placed is a decision and one the analysis chose a guess. Its
next change of pieces writes it so and takes `found_segments` away,
`oneFraming` and `framingOf` in `engine/edit.go`. `engine/shots_test.go`
holds the cases, and `FuzzPlanEdits` checks in the plan file after every
edit, rotations among them, that a clip has one crop as filmed and one
for each turn.

Thumbnails are kept per clip in `thumbnails`, the moments of the episode a
picture of the short is taken at. `readThumbnails` in `engine/clips.go`
keeps only numbers inside a kept piece, each once, in time order, at most
50, and `SetThumbnail` in `engine/edit.go` adds, moves and removes one.
`WriteThumbnails` in `engine/render.go` takes each picture from the short
that was just rendered, on the short's own clock through `ClipTime`. See
[THUMBNAILS.md](THUMBNAILS.md).

A caption is a run of up to 38
characters, ending early at a pause or at a sentence end once it has some
substance. It appears when its first word is spoken and stays until the next
caption appears, or until shortly after its last word when a pause follows.
**A cut takes out what lies in it and nothing else.** A pause is measured
in the episode, not in the clip, so a cut in the pause between two
captions leaves them two, and a caption whose hold runs into a cut goes
where the cut begins. They used to be measured on the clip's clock, where
a cut had made the pause short: the user cut most of a pause out by hand and
the two captions around it became one, held over the cut, in the clip
timeline, the video preview and the render alike. A cut over words takes
those words out of the captions and leaves the rest as they were. The last
caption of a clip is held a second past its end, for the frames a render
lands beyond it, only when it is on screen at the end. It used to be held
whatever it was, so trimming the end over the last word made the caption
before it stay to the end, and the user saw two captions turn into one.
Moving words onto a clip's timeline is plain arithmetic, so nothing is
estimated. A clip says a word, and captions it, when it holds more than a
frame of the word's sound, or all of it, `HoldsWord` in `engine/words.go`.
All of it counts however short the word is: several words typed into a
short word share its time, and one may get less than a frame. The
captions left those out, so the words the user typed were gone and the frames
they stood in showed no caption. So dragging an
edge back over a word brings its caption in at the word's last sound, the
first of it the edge reaches, and a word an edge cuts into is shown from
the clip's first frame. A word a cut parts is captioned once, in the piece
that holds the most of it. It used to take the whole word inside the clip
for a caption and the word's middle for the words a clip keeps, and a long
word stayed uncaptioned for half its length while it was plainly heard.

A word keeps its own time at the clip's first and last edge, even where
that lies outside the clip, and is clamped only at a cut. The halves of a
hyphenated word share its time by their letters, so clamped to what an
edge left of it they moved with the edge, and "liebe" was lit while
"grundschul" was still being said. `ShowWords` in `engine/hyphenate.go`
is the one place a word is split for showing, so the halves the captions
light are the halves an edge dragged with shift lands on.

The recogniser's word timings are moved onto the sound when a transcript
is read, `SnapWords` in `engine/audio.go`. A word ends where its last
sound does, when 120 ms or more of silence follow it before the
recogniser's end, and when its sound goes on past that end and stops
before the next word starts, however long after, with a quiet of 150 ms
or one that runs to the next word. A silence with more of the word after it is not the
end: the recogniser hears a compound, or words said as one, as one word,
and "sweet-grundschulliebe" used to be cut off at the breath before
"liebe", which then had no caption and was never lit. The raw timings are
what is saved, so a transcript read again is snapped by the rule of the
day.

A corrected word may hold more than one word. The recogniser sometimes hears
one word where two were said, so a correction like "Und da" for "Und" turns
into two words that share the span the recogniser measured, split by how
long they are. The audio is not read again for this. The recogniser timed
the sound as a whole, and the highlight only has to run over the words
inside that part, which is exactly how they were spoken. It is the same
rule an edited srt file gets, further down. Corrections stay one entry per
recognised word, so writing one word again undoes it.

Each search is saved under the window it was made over, `clips-<from>-<to>.json`,
so passes add up instead of overwriting each other. A window searched again
is the next pass over it, `clips-<from>-<to>-<pass>.json`, with ids that
begin `t<from>-<pass>-`, and the passes before it stay as they are. A search
carried on keeps the pass it began, which its record holds. The model is
only ever shown the window it is asked about, so every search is told which
lines are in clips already, from any pass and from the clips made by hand,
the removed ones too, and asked for other moments, see version 4 in
[TRAINING.md](TRAINING.md). A clip that keeps more than half its lines from
those all the same is left out and said in the log, the same measure as a
moment given twice. A pass that brings nothing new writes a plan with no
clips, so it still counts as a pass. `SearchPasses` cuts the episode into
parts by how many searches have read them, and `Episode.PlaceWindow` puts the
next window where the fewest have been, earliest first, for the app's Search
and for `--next` on the command line alike. A plan
carries the window it was made over in `planned_with`. No part of an
episode is ever taken or given back: any window can be searched, as often
as anyone likes, and a clip goes the way every clip goes, removed from its
row. A plan written before this may still hold `planned_with.removed`, the
parts once given back, which nothing reads any more.

## Captions on the frames they belong to

A short is checked for its timing the way a viewer sees it.
`TestTheShortShowsItsCaptionsWhenItSaysThem` and
`TestTheShortKeepsItsCaptionsOnTheirWordsAcrossCuts` in
`engine/rendertiming_test.go` render a clip of a black episode with a tone
where each word is said, read every frame and the sound back, and check
that each caption and each move of the pill lands on the first frame at
or after the moment the subtitle file gives it, and that each word is
heard within 15 ms of the moment it is shown. One clip has a cut that
does not fall on a frame, the other six pieces none of which is a whole
number of frames long. They found two things, both fixed, and a third
was found later:

- **A frame late, one boundary in three.** ffmpeg's subtitle filter hands
  libass the frame's time in whole milliseconds, worked out in floating
  point and cut down rather than rounded (`vf_subtitles.c`). After the
  concat that joins a clip's pieces the clock counts in microseconds, and
  200000 of them come out as 199.999... ms, so a caption due on the frame
  at 0.20 s showed on the frame after it. Of the 15,000 frames of a ten
  minute short at 25 fps, 4544 read a millisecond early. The render puts
  the clock in microseconds and moves it on half a millisecond while
  libass reads it, and back after, so every frame reads as the millisecond
  it is.
- **A frame too many at every cut, at most frame rates.** A piece went to
  ffmpeg as a start and a length rounded to the millisecond, `-ss` and
  `-t`. A frame at 25 or 50 fps starts on a whole millisecond, but at
  29.97, 23.976, 24, 30 or 60 fps most do not, and the rounded start fell
  a little after its frame as often as before it. That frame was lost and
  the next piece's first frame came in at the end, or the piece got a
  frame more, and its sound ran about 30 ms over its picture, which the
  join filled with silence. After two cuts the sound of a 24 fps episode
  was 42 ms behind its picture. Now a render cuts by frame number, `cutOf` in
  `engine/render.go`: a piece is the frames from the one its start is on
  up to the one before its end. Which frame an edge is on is
  `nearestFrame`, the frame whose start is nearest it and of two equally
  near the later, worked out in whole numbers with no allowance, the only
  place the engine decides it. Every edge is put on the start of that
  frame as it enters the plan, `PieceOnFrames`: the pieces a search or a
  clip made by hand is made of, and the pieces a gesture leaves. No piece
  reaches past the video: it ends where the video does at the latest,
  `End`, the frame after the video's last, the same frame the video
  preview's grid ends on. So the
  frame that holds an edge, which is what the video preview shows, is the
  frame the render cuts on, held to the table of edges and stretches in
  `engine/frameof_test.go`.
  The window looks a moment up where `framewire.Grid.From` says each
  frame holds from, so it counts no frame by a rule of its own. The read starts half a frame before the first
  frame, where no rounding to the microsecond can move it past a frame,
  and runs a frame longer than the piece. The picture keeps the piece's
  number of frames, `trim=end_frame`, and the sound is cut to the sample
  where the first frame starts and where the frame after the last one
  starts, `atrim`, both worked out from the frame numbers.
  `TestARenderCutsOnWholeFrames` in `engine/framecuts_test.go` renders a
  clip of three pieces from episodes at 29.97, 23.976, 24, 30, 60 and 25
  fps, and one at 29.97 in Matroska, which keeps time in milliseconds. The
  picture is a step brighter on every frame and the sound a steady tone,
  and it checks that the short has exactly the frames of its pieces, in
  order and each once, and that the sound is quiet at a cut only for its
  fade and exactly where the picture cuts.
- **Drift at every cut.** A piece becomes a whole number of frames in the
  short, so a piece that was not one came out longer, and its sound with
  it, while the captions added the pieces up as they are. By the sixth
  piece a word was heard 0.10 s after it was shown. Every edge of a plan
  is on a frame's start now, kept to the millisecond, see `PieceOnFrames`
  above. The render takes the clip with each edge on that frame to the
  microsecond, `SourceInfo.OnFrames`, and makes its captions from that
  same clip, so the two add up to the same. A caption edge dragged on the
  clip timeline is moved on that clip's clock too, the one its captions
  are drawn on: read on the plan's clip, an edge dragged onto the caption
  beside stopped short of it by the difference between the two, up to a
  frame for a plan whose pieces are not on frames,
  `TestAnEdgeIsMovedOnTheClockItIsDrawnOn`.

The sound fades for 15 ms at the clip's two ends and at every cut, which
keeps a hard cut from clicking, and nowhere else. Two pieces that meet,
where a rotation starts, are heard straight on: each piece used to fade out and in
as if something were cut, a dip of 30 ms in the middle of a word.
`TestTwoShotsThatMeetRenderWithoutASeam` in `engine/seam_test.go` renders
two shots that meet from a steady tone and a picture a step brighter on
every frame, and checks that no frame is lost or shown twice at the switch
and that the tone neither dips nor jumps there.

The lead of a fifth of a second that each piece's sound is read with,
`soundLead`, also settles the decoder. ffmpeg seeks to the key frame of the
picture at or before the point and decodes the sound from there, and
leaves nothing out ahead of it, though its demuxers know how much Opus
needs, `seek_preroll`, in 8.1 and in 9.0 alike. A decoder that starts
cold is not settled: Opus needs 80 ms of what came before, RFC 7845
section 4.6, and gave about 70% of a steady tone at the start of a piece,
and MP3, which keeps part of a frame in the frames before it, gave
silence for 40 ms. Where the key frame was a frame or less before a piece,
as in footage where every frame is one, or at a camera switch where an
encoder put one, the piece started quiet. Read from a fifth of a second
earlier, more than twice what Opus needs, every codec is settled where
the piece starts, and none needs a case of its own.
`TestEveryPieceIsHeardFromItsFirstMoment` in `engine/preroll_test.go`
renders two cuts and a camera switch from a 29.97 fps episode where every
frame is a key frame, with a steady tone in Opus in MP4 and in Matroska,
and in MP3 where the ffmpeg can make it, and checks that every piece is
at least 90% of the tone from its first moment, after the fade of a cut.
Without the lead, the quietest piece was 66% in Matroska, 83% in MP4 and
silent in MP3.

### What outlives a job

Each program makes one `Machine` in `main`, `engine/machine.go`, and
hands it to every `Engine` it makes. The app makes an engine for every
job, caption and frame stream, and the command line one for its run.
The machine holds the file system, the records, the `tool.Runner`, the
`tool.Finder` with the tools it already checked, and what was learned
about the machine: the encoders and the subtitle filter
of each ffmpeg, by the ffmpeg, the encoder a run names and the system,
and the face detector. It keeps what ffmpeg and ffprobe said, see What
ffmpeg and ffprobe said, kept, the caption blocks libass measured, the
caption files of the video preview, and the news that a transcript grew,
which the job that hears and the search that reads ahead share. It holds
the local model too: the one llama-server the program keeps loaded, in
`engine/modelhost.go`, the client and the keys that reach it, the notes
about the servers this program started, in `engine/leftover.go`, and
the check of a model file in hand. And it holds what the machine says of
its memory, how much it has, how much is free and which other
llama-servers run on it, in `engine/room.go` and `engine/freemem.go`.
Each seam is a field that is empty for the real thing, set by a test on
its own machine: the framing of a clip, empty for
`planBuilder.frame`, how the host starts a server and how long it waits
unused, the client to llama-server, how a server that will not stop is
looked at again, how a leftover server is asked to stop, and the three
facts of memory. An `Engine` keeps what belongs to its one job: the log,
what it spent, the switches of its run, the hearing and the read-ahead.
See [decisions/2026-10-31-running-programs-and-what-outlives-a-job.md](decisions/2026-10-31-running-programs-and-what-outlives-a-job.md).

The machine also gives the one `Episode` of each video,
`Machine.Episode` in `engine/held.go`. The files of a video are the
truth, and the app, the command line, a person in Finder or a sync
service may write them, so an episode keeps each read with the stamp of
the files it came from, their size, time and the number the system gives
each file, `fileio.Stamp`, looks at them on every question, and
reads again only what changed, once however many ask at once. It holds
the transcript, which `Status` and the app read through it, with its
lines weighed and the edges of what is said worked out once for each
read. The transcripts of the last ten videos asked about are kept. What
`Status` says of a transcript, done, the parts heard and where its lines
start and end, is kept for every video, so listing the library lets go
of no transcript, and "no transcript yet" is kept by its stamp as well.
A start of the app reads only the head of each transcript for it,
`readTranscriptHead` in `engine/transcripthead.go`: the file up to its
words, which come last, and how long the loudness beside it is, a few
hundred bytes, by the same rules as a whole read, `transcriptFile.fit`.
Where the lines start and end needs every word snapped to the sound, so
`Status` says it, with whether nobody speaks, only of a transcript the
episode holds, which the app's `State` reads first. See
[decisions/2026-11-21-a-start-reads-the-head-of-each-transcript.md](decisions/2026-11-21-a-start-reads-the-head-of-each-transcript.md).
It holds every plan of the video too, each by its own file's stamp,
`Episode.Plans` and `Episode.Plan`, which the status, the clip list, the
window, the caption look and the word counts of an edit read, and a plan
that does not parse is left out and read again. A video that leaves the
library is let go of, `Machine.Forget`. The
status is asked of the episode, `Episode.Status`, and so are the room
one search can read, `Episode.Room`, and what the window is,
`Episode.Window`, with the settings handed in, for the app and for
`--next` alike: the one a front end kept, fitted to what a search can
read, or where none is kept, the one `Episode.PlaceWindow` places. The
app hands it the window it keeps, the command line none, and a test
walks a video both ways through the same windows. What reads no file,
the window's limits and where it goes after a search, is the settings'
own, `Options.Limits` and `Options.WindowAfter`. The app makes no
`Project` to ask any of it. A view of a clip takes the plan the episode
holds, with the bytes it was read from: a gesture while the hand moves,
`ShapeClip` and `ShapeClipView`, a caption edge, `ShapeCaptionTime`, the
captions of a clip and of one on its way, and a share of a clip, so a
drag reads no file. An edit reads the plan file itself and trusts no
stamp: `editPlan` reads it again under its lock, and `Reshape`,
`SetCaptionTime` and `RemoveCaption` read it with `planClip` before, to
work out the change. The undo's snapshot, `Episode.TakeSnapshot`, asks
the episode which plans there are and reads each from the file for the
same reason. Whether a file is a clip's short, `Episode.IsShort`, asks
the episode for its plans, and `Episode.Shorts` names every short the
plans say was rendered, for the app to watch. Whose a path is, is the episode's to say:
`Episode.Owns` for the video and what is in its work folder, by where
the path really leads, `Episode.HasPlan` for a plan right in its logs
folder, and `Episode.Linked` for a video or work folder that is a link
and owns nothing. See
[decisions/2026-11-03-one-episode-per-video.md](decisions/2026-11-03-one-episode-per-video.md).

### What ffmpeg and ffprobe said, kept

The app makes an engine for every job, every caption it draws and every
video it reads. Each used to ask ffprobe five questions about the episode,
ffmpeg for its filters and a test caption, and both tools for their
versions, though nothing had changed. `engine/probed.go` keeps those
answers on the program's `Machine`, by the path, size and modification
time of the tool and of the file, so a file written again or a tool
replaced is asked again. `Probe`, `pictureStart`, `lastMoment`,
`SubtitleFilter` and `Preflight` ask it first. A probe whose context was stopped is not kept, and no caller can
change what is kept through the `SourceInfo` it was given. What a render
reads of each piece it cuts, how its frames come, `unevenIn`, and in a
file with no index of its key frames where it is read from, `keyBefore`,
is kept the same way, by the piece, so a clip rendered again asks
ffprobe nothing it asked before.

A video's probe outlives the program too: `Probe` writes it to
`logs/probe.json` in the video's work folder, with the stamps of the
video, of the ffprobe that answered and of the build that read its
answer, its revision, and the next start reads it
from there before it asks ffprobe, `engine/probekept.go`. A file whose
stamps do not match, or that says what no probe can say, is not read.
See [decisions/2026-11-19-a-videos-probe-kept-in-its-work-folder.md](decisions/2026-11-19-a-videos-probe-kept-in-its-work-folder.md).

### Frames at their own times

`cutOf` counts frame k at k over the rate after the picture's first
frame. Two kinds of episode do not keep to that, and `Probe` finds both.

- **A picture that starts after its sound**, by an edit list in MP4 or
  MOV or by its first timestamp in Matroska. `SourceInfo.VideoStart` is
  where its first frame begins, against the start of the file, and the
  grid of frames begins there, in `cutOf` and in `OnFrames` alike. A file
  whose picture starts with it has a `VideoStart` of 0 and is cut exactly
  as before. Inside the picture the old grid happened to land on the
  right frames, but a piece that started before the picture did took the
  picture's frames from its first on, so its picture ran ahead of its
  sound by as long as the piece started before the picture, and its sound
  was off too: ffmpeg seeks every stream of a file to the key frame of its
  picture, so sound from before the picture's first frame is not found by
  a seek. The piece's sound was 13 to 34 ms off with the picture a quarter
  of a second late, and 300 ms off with it half a second late.
  That sound is now read from the start of the file, `leadOf`, and a
  piece that starts before the picture holds its first frame there, the
  way the video preview does.
- **Frames at uneven times.** A phone records each frame a little early
  or late, and a screen recorder leaves frames out where nothing moved.
  `Probe` reads the timestamps in four stretches of two seconds across the
  file, `uneven`, and marks it `Variable` when a frame begins off the grid
  of the rate or two frames are not one frame apart, give or take
  `frameHair`, a millisecond. Reading every timestamp would read the
  whole file, gigabytes for an episode of a few hours, at every probe, so
  a render also reads the timestamps of each piece it cuts, from the
  frame before it to the frame after, `unevenPieces`, and cuts a piece
  whose own frames are uneven by their times. The short keeps the file's
  rate then. Counted by number, a piece of such a file
  took as many frames as it should last, whatever time they cover: with
  frames left out, a short of four pieces came out 88 frames long for 86,
  its sound 74 ms longer than its picture and a piece heard 35 ms away
  from what it showed. With a phone's frames it came out 150 frames long
  for 142, and its pieces were heard up to 95 ms away. A piece of a
  variable file is cut by the frames' own times instead, `byTimes`: the
  picture is read from the key frame before it, and ffmpeg's `fps`
  filter, rounding up, gives every frame of the short the frame of the
  episode that holds its moment, the last one to begin at or before it.
  The times are moved in ticks that are whole microseconds and whole
  frames of the rate, 1/3000000 s at 30 a second, since in a phone's
  ticks of 1/600 s the hair is lost in the rounding, and every moment is
  counted from the start of the grid. The video preview shows the same
  frames: `SourceInfo.Grid` names the frames of the short, and the
  episode's decoder makes each of them from the file's frames by the
  same rule, `framewire.Grid`, see [VIDEO-PREVIEW.md](VIDEO-PREVIEW.md),
  step 5. The sound is cut at the same moments as before. A short of
  what OBS records, whose frames begin on Matroska's whole milliseconds,
  showed the frame before for one moment in three where a frame begins
  exactly a hair after its moment. A moment counted from its piece's
  start, rounded to a microsecond, came up to a microsecond early. And
  ffmpeg moves the times read after a seek back by the seek, rounded to
  the stream's ticks, a millisecond in Matroska, which moved such a frame
  a microsecond late. The moments are now counted from the grid's start,
  and every file is read with its own times, `-copyts`, `ownTimes`, and
  each picture and sound counted from its seek by the render itself,
  `onOwnClock`, so nothing ffmpeg rounds moves a frame.
- **Every track starting late.** A recording cut out of a longer one, or
  one written with its start held back, has no track that starts at zero.
  ffmpeg counts from where the earliest track starts, `-ss` included, and
  so does every time in the engine. The video preview counted from the
  movie's own zero, so the two were apart by as long as the earliest
  track was late: 0.476 s in a file ffmpeg wrote with its start held back
  half a second. The video preview reads nothing of the file now, and
  the episode's decoder counts its frames and its sound from where ffmpeg
  does, `TestTheEpisodesDecoderAgreesOnAPictureThatStartsLate`.
- **A file with no index of its key frames.** MPEG-TS, which OBS records
  and camcorders write as .MTS, says nowhere where its key frames are, so
  ffmpeg seeks in it by the times of the packets and lands between two
  key frames. The decoder dropped everything up to the next one, and a
  piece from 0.2 s showed frame 60 for every frame before it, where frame
  5 holds the moment. A render now finds the key frame shown at or before
  each piece, `keyedPieces`, from the packets of the few seconds before
  it, and reads from there, `readFrom`. Counted from the seek by ffmpeg,
  the times of such a file differed between builds, by as much as the sound
  starts before the picture, 21 ms of AAC in MPEG-TS, and a frame with no
  time of its own got one ffmpeg guessed from where the decoder started.
  Read with the file's own times, every frame after a seek has the time
  it has when the file is played from the start, so where the
  decoder starts moves no frame. MPEG-PS, .mpg and .vob, has no index
  either, and is read the same way. It puts several frames in a
  packet stamped with the time of the first, and ffmpeg gives the others
  times of its guessing, and the key frames among them too in MPEG-2
  with B-frames. So the piece is read from the key frame before the last
  one decoded by its start, `keyBefore`, which is shown before the next
  is decoded, however long the decoder holds it back, and a seek lands
  on a packet that carries its own time, `stamped`. A key frame with a
  guessed time and nothing before it had come a frame and a half early
  in the video preview, so the episode's decoder goes to the key frame
  before such a one too. `uneven` takes only the times the file holds,
  lets a gap of whole frames go as long as as many frames with no time
  fill it, and in a file with no index reads each stretch from the key
  frame `keyBefore` finds before it, and takes the frames from that key
  frame on: the frames before it, decoded after frames it never read,
  came half a frame off or a frame apart, and a short of a DVD, of
  MPEG-2 with B-frames in MPEG-PS or in MPEG-TS, came out at 30 frames a
  second for 29.97. A short of a file whose every frame is a key
  frame showed frames from four frames early. Read only from the
  first key frame inside each stretch, a .ts from OBS, a key frame every
  250 frames, had most of its stretches unread, and its frames left out
  went unseen. Every one of these is
  a case of `TestARenderShowsTheFrameThatHoldsEachMoment` and of
  `TestTheVideoPreviewShowsTheFramesOfTheShort`.
- **A file that does not say how long it is.** A Matroska recording cut
  off by a crash, the way OBS leaves one, has no duration and no index,
  and the app took it for 0 seconds long, with one frame in the video
  preview. `Probe` then reads through the file once, `lastMoment`, for
  where its last packet ends.
- **The rate of a short of uneven frames.** The rate ffmpeg reports for
  uneven frames is the finest step they keep to, not how many come a
  second: 50 for the phone's frames above, which average 29.75, so its
  short came out at 50 frames a second. A short of a variable file is
  made at the frames' average rate rounded to the nearest of 24, 25, 30,
  50 and 60, `shortRate`, which was the user's choice: 30 for the phone's and
  for the one with frames left out, which averages about 28. Each frame of the
  short is still the frame that holds its moment. A file whose frames
  keep to their rate keeps its own rate exactly. The edges of a plan are
  put on the frames of the short's rate, the even grid the render counts
  by. The video preview finds the frame that holds an edge by the file's
  own times and ends a piece a frame of the file's most common step
  before its end, so on uneven frames it can be a frame apart from the
  short where a frame of the file begins within a millisecond of an edge,
  and while it plays it shows each frame at its own time where the short
  shows it at the next frame of its rate. That is still open, plan row
  2.155.

`TestARenderShowsTheFrameThatHoldsEachMoment` in
`engine/frametimes_test.go` renders a clip of four pieces from four such
episodes: a phone's frames 0, 8 or 16 ms late in ticks of 1/600 s,
frames left out, and a picture a quarter of a second late in MOV and in
Matroska, with the clip's first piece starting before it, and checks the
short's rate, 30 for the first two and 29.97 for the late ones. Each frame of
the episode carries its number in eight bars, and the tone grows through
every second, so each frame of the short is checked to be the frame that
holds its moment, and each piece to be heard, on the mean of its frames,
within 4 ms of the moments it shows. Before the fix all four failed: 97
frames of 142 wrong from the phone, 39 of 86 with frames left out, and the
20 frames before the picture started in both late files. The frame
queue's tests hold the same rule on frames at uneven times and after an
empty edit, in `mp4.test.ts` and `plan.test.ts`, and two sequences of
the walks hold the app to it, a short against the video preview frame by
frame, see docs/TESTING.md.

## The bouncing word

The word being spoken sits on a reddish purple pill and pops towards the
viewer: the word and its pill are one thing that grows by one scale,
around one centre, the middle of the pill, in every direction alike, to
115 % and back, while every other word stays exactly where it is. The word
stays lit until the next word starts. It is the karaoke "grow" of
Aegisub's templates: a word set on its own centre and scaled up and back
down.

The pop is laid out on the frames of the short, because the frames are
all anybody sees, `popScales` in `engine/highlight.go`. A word starts at
rest on its first frame, reaches 115 % on a frame of its own, and is back
at rest by its last frame, eased like a sine on either side of the peak,
in no more than 220 ms. At 25 fps a long word pops 1.0, 1.075, 1.13,
1.15, 1.13, 1.075, 1.0. A word lit for fewer frames pops in the frames it
has: three frames are rest, 1.15, rest, two are rest and 1.15, and a word
lit for one frame stands at 115 % on that frame. The frame before it
still belongs to the word before and the frame after it to the word
after, so the rise and the settle are the hand-over between them. That
is how karaoke effects deal with a syllable too short for its effect:
`retime("presyl")` and `retime("postsyl")` in Aegisub's kara-templater
run the effect before and after the syllable's own time. Each frame holds its scale from the
hundredth of a second its frame starts in, so libass draws exactly that
scale on that frame, in the short and in the video preview alike. A frame
lands on the word at its own size wherever a click or a step lands, and
the frames after it pop. Above 100 fps two frames can start in one
hundredth, and libass draws the second's scale on both, since an event
of no length draws nothing. `popSpans` writes the caption file and
`PopScale` reads the same spans, so what the video preview says of a
frame is what libass draws on it at any rate, read back from a short at
25, 29.97 and 120 fps.

Before, the pop was a curve in milliseconds, CSS's ease-out over 220 ms,
written as 20 ms pieces, and libass sampled it wherever the frames fell.
The user's recording of a caption at 25 fps showed "Typen" pop fully, "mit"
rise and snap back, "so" and "einem" grow on one frame and settle at
once: whether the peak landed on a frame was chance, a short word was cut
on its way up, and the ease-out dropped most of the way in one frame
after the peak. `TestEveryWordOfAShortPopsOnItsFrames` in
`engine/bounce_test.go` reads every word of a 25 fps short with words lit
for 1 to 10 frames back frame by frame and holds each to `popScales`, and
`TestEveryWordReachesItsPeakOnAFrame` in `engine/pop_test.go` holds the
rule at 24 to 60 fps for every number of frames. At its peak a long word
and its pill reach over the space to the next word for a frame or two,
as in every caption tool. The pill and its word lie over the words
beside them, a layer of their own coming forward, so no letter reaches
into the pill: libass draws the line on layer 2, the pill on 3 and the
word on 4. The user saw the next word's letters drawn over the pill at its
peak. `TestThePillAndItsWordLieOverTheLine` in `engine/pop_test.go`.

An earlier change had made the bounce a few pixels in height only, the pill stretched
up or down to keep off the other line and the word grown 3 pixels a side,
so the user saw the pill move up or down and the word not at all, plan row
2.211. `TestTheWordAndItsPillPopTogether` in `engine/bounce_test.go`
reads the pop back from a short and holds the word and its pill to
`popScales` on every frame, in width and height, around one centre.

At rest the pill is as tall as its line, from the top of the capitals and
the tall letters the face draws to the bottom of the deepest, with 0.10 of
the size over that above and below, the same for every word on the line.
The line is measured by drawing `Hbdfhklgjpqy` on it, `pillLines`, since
libass gives every line of a face the same height. A line with a letter
that reaches further, an accent over a capital, makes room for it too.
Measured with accents, as `ÉÅÁgjpqy` once was, every pill stood high over
its words, and stopped short of the other line on one side only, the
pills of the top line of two stood high and those of the bottom line low,
which the user saw. Whatever a pill gives up on one side to keep off the other
line, it gives up on the other too, so it stays round the middle of its
line. The pill used to open from 0.08
inside its rest on every side and to reach only 0.10 past the tallest
letter of the words themselves, so the first frame of a word, where a
click on the word puts the playhead, showed it hugging the letters, which
the user saw. `TestThePillLeavesRoomRoundItsWord` reads the pill back
from a short, and holds it to at least 0.10 of the size of room round its
word on its first frame and at rest.

libass stands the lines of a caption as close as the face is tall, so
a pill of the whole line and its room reaches into the letters of the
line above or below. The lines stay where libass puts them. The pills of
a line stop instead, all at one height so the pill keeps its height as it
walks along the line: never nearer than 0.04 of the size to the ink of the
other line over the width of the line, `wordsLaid.lineBand` in
`engine/wordframes.go`. Where the letters of the two lines are nearer
than that leaves room for, the tail of a "g" over the dots of an "Ä", the
pill keeps 0.04 of the size over its own letters and touches the other
line. For the few frames of its pop the pill grows over the other line
like it grows over the words beside it. The user saw the "g" of
"wichtig" stand in the pill of "Leute" on the line under it. The
lines moved apart for it for a while, which they did not want, and then the
pill stopped short word by word and jumped as it walked along a line.
`TestThePillAtRestNeverReachesAnotherLine` reads their caption back from a
short and holds the pill at rest clear of the other line's letters.
`TestEveryPillOfALineIsOneHeightAndClearOfTheOther` holds the rule on
where libass puts the words, for their caption and for the one with "Ä".

To place the pill, the tool renders each caption once per word with only that
word visible, which gives the exact position of every word in the finished
line. That costs one extra short ffmpeg pass per clip. The active word is
drawn on its own layer over the line with that word hidden, which is why its
neighbours never move.

The colour is set with `"highlight_colour"` in `caption_style` in
`clips.json`, as `#RRGGBB`, or as `&HAABBGGRR` when the pill is given an
opacity, which is how the captions column of the app puts it. A pill that
lets the picture through is drawn with that alpha. `--highlight-colour` is the colour for a plan that has none. `--no-highlight`, or
`"highlight": 0` in `caption_style`, gives plain captions.

Captions sit 300 pixels above the bottom of a 1080x1920 frame, which keeps
them clear of the bar that Shorts and Reels park over the bottom fifth.
`--margin-v` moves them, for a run and for the plan it writes. A clip can
also carry its own place as `"caption_y"` in `clips.json`, in pixels from the
bottom of that frame, which beats the style. It lands on a step of 40 pixels,
between 120 and 1560. The app does not write it: it keeps one place for every
clip of every episode, and `ClearCaptionY` takes the hand-placed ones off a
plan so they all follow it.

## Captions that fit

A caption is broken into lines that fit inside the frame, which is the frame
less the side margins and the padding of the box. The width is measured from
the font file itself: the advance of every glyph, read out of the face the
program carries. Kerning and shaping are left out, and since kerning almost
always pulls letters closer, the measure comes out a shade wider than what
libass draws, so a line that fits here fits there.

A word too wide for a line on its own gets a caption of its own, so it is
read as two lines of one caption rather than as a third line under the
words around it. It is hyphenated the way TeX hyphenates: Liang's
algorithm, from `github.com/speedata/hyphenation`, over the hyph-utf8
patterns that TeX, LibreOffice and Firefox use, which are in
`engine/hyphenation/`. Like TeX and every word processor it takes the last
break that still fits, so each line is as full as it can be.

German also knows where the parts of a compound join. The Trennmuster
team, who make the German patterns, keep a word list of half a million
words with every joint marked, and their own build learns patterns from it
that break a word only at the joints of the highest rank, which their
documentation names for ragged text. A caption is ragged text, so a joint
that fits comes first: "Suchmaschinenoptimierung" at size 96 in Inter
Black becomes "Suchmaschinen-" and "optimierung", not "Suchmaschinenopti-"
and "mierung". Over the list the joint patterns find 99.7% of the joints
and put 0.1% in the wrong place. A joint never costs a line: where the
only joint that fits would leave a word on three lines that two syllable
breaks fit in two, the two lines win. Those patterns are
`hyph-de-1996-x-major`, MIT like the list.

Each piece gets its share of the time the word was spoken in, so the
highlight runs over both, and a correction made on either piece corrects
the whole word.

Patterns are per language, and the episode's language is written nowhere,
so it is read off the clip's own words by `github.com/abadojack/whatlanggo`,
a port of the franc and whatlang detectors. Which languages ship is decided
by the files in `engine/hyphenation/` and nothing else: a language is found
by the name of its file. None of them is written by hand, `make
hyphenation` writes the folder again from the commits
`scripts/hyphenation.sh` pins. They are the languages the speech model hears
whose patterns may go into a paid app: Bulgarian, Croatian, Danish, Dutch,
English, Estonian, French, German, Greek, Hungarian, Italian, Lithuanian,
Polish, Portuguese, Russian, Slovak, Slovenian, Spanish, Swedish and
Ukrainian. Czech is under the GPL alone, Latvian under the LGPL or GPL, and
Romanian has no licence. Finnish says only "Patterns may be freely
distributed", which grants no more than passing the file on and may mean
free of charge, so two readings found it unclear for a paid app. A word in
any of those four is broken where the line ends.

The notices for the patterns come from `make notices` like every other
notice. It reads the metadata hyph-utf8 writes at the top of each file,
takes the first licence the app may ship of those the file is offered
under, MIT before BSD before the LPPL and the MPL, and fetches the full
text from the SPDX licence list where the file only names it. A file that
writes out terms of its own, which no tool can recognise, counts only once
two readings, one of them independent, found those exact terms allow a
paid app, kept by their SHA-256 in
`notices/gen`, so a changed text is refused until it is read again. A file
offered only under the GPL or the LGPL, or under nothing, stops the
notices, and has to come out of `engine/hyphenation/`.

The size is never changed: it used to come down for the whole clip until
the widest word fitted, and one long word made every caption of the short
a third smaller.

A face the program does not carry cannot be measured, and then `wrap_chars`
decides the breaks, as it always did.

One catch worth knowing: the size in a caption style is not the em square.
libass takes it as the height of the face, its ascent plus its descent, the
way VSFilter did. Inter Black at size 96 is drawn at 79 pixels to the em,
Anton at 55. The app needs the same number to draw the captions in the
picture at the size they will be burned in at, so the engine hands it over
with the captions.

## The caption fonts

Three faces are built into the binary: Inter Black, Anton and Archivo Black.
Before a render the one in use is written into a `fonts` folder next to the
caption file, with its licence, and ffmpeg is pointed at that folder with
`fontsdir`. That folder name is relative, which also keeps every path out of
the filter graph, where colons and backslashes have their own meaning.

So a render needs nothing installed on the machine and a short looks the same
everywhere.

The fonts installed on the machine are offered after them, see
`engine/machinefonts.go`. The programs read the folders the system keeps
fonts in, on macOS `~/Library/Fonts`, `/Library/Fonts`, `/System/Library/Fonts`
and the fonts Font Book downloads, and take every face that has outlines, the
letters and digits of a caption, and a name a style line can hold. A name that
starts with a dot is one of macOS's own interface faces and is left out. A
face of a collection, a `.ttc` that holds a family in one file, is a face of
its own, under its full name, the one Font Book shows. The app reads the
folders as it starts and again as each video opens, so a font installed
while it runs is offered. A read asked for while one runs takes that one,
and a later read opens only the font files that are new or changed since.

The app offers them the way Pages does, in two lists: Font holds the
families and Style the faces of the one picked. Every face says its family
and its style in it, read from the typographic names of its name table and
then the plain ones, so American Typewriter Condensed Bold is the Condensed
Bold of American Typewriter. It says how heavy and how wide it is and
whether it leans too, from OS/2 and head, and a family picked comes in the
face nearest the one it replaces, leaning or not first, then as wide, then
as heavy. A caption style still names one face by its full name. Each name
in the two lists is drawn in its own face, which the app asks of the system
by its PostScript and full names before it asks the program for a copy.

A face of the machine goes the same way as a bundled one. Its copy is written
into the `fonts` folder, measured by the same code and served to the app for
the word being typed, so the video preview, the thumbnails and the short are
drawn from one file. The copy is one face under a name of its own,
`Frame Fairy` and a number, and that is the name the caption file asks
libass for. libass on the Mac sees every installed font as well, and asked
for a family it takes the face nearest to the bold the caption asks for, so
Arial with bold captions came out as Arial Bold, wider than the Arial the
lines were broken for. A name only the copy has finds the copy.

A style that names a face neither has, a font removed from the machine or a
plan from another one, is drawn in Inter Black, and the app says so on the
Font field. `--font` takes the full name of any face the machine has, and a
name it does not have is drawn in Inter Black with a warning.

The srt and ass files written next to a short are output and are never
read back. A word is corrected in the app's caption box, and the next
render makes the captions from the corrected words, see
[WORDS.md](WORDS.md).

## Clip length

The defaults ask for 20 to 30 seconds. A clip over 36 seconds or under 18
gets a warning naming it, so you can adjust it in `clips.json` and render
that clip alone.

The numbered transcript the model reads has one row per line, and the text
of a line is scrubbed before it goes in. A line break inside a word would
otherwise add a row that no line stands behind, and the model's line numbers
would mean something else than the transcript does.

A hand-edited `clips.json` is read as untrusted input. Times may be seconds
or timecodes, every piece has to move forwards, no piece may lie outside an
episode (a hundred hours is the outside), a plan holds at most a thousand
clips, two clips may not share a name, because every edit names the clip it
belongs to, and two clips may not resolve to the same file name. A plan that breaks one of those is refused
with the clip named, before anything is rendered.

Edits of one plan happen one at a time. Each of them reads the file, changes
it and writes it back, and the app has no save button, so an edit landing
while another is being written must not be the one that disappears.

A search is refused before it starts if its lengths cannot be met, a
shortest longer than the longest or no clips at all.

## Framing

**A phone's video stands up first.** A phone stores its picture the way
the sensor lies and says in the file how to turn it upright, the display
matrix. ffmpeg turns it by itself before any filter sees it, so `Probe`
reads that turn, `SourceInfo.Turned`, and reports the picture's size
standing up, and the episode's decoder turns its frames the same way, with
the same filter, `framewire.Rotate`. Before this the engine took a
portrait phone video for a landscape one: the render worked out a
landscape crop and cut it from the portrait picture, and the video
preview showed it on its side.

**A rotated stretch.** A person can rotate the part of a clip between two
cuts a quarter turn to the left at a time, for a phone that was turned
while it recorded, `RotatePart` in `engine/edit.go`. What turns is the
stretch of the video the part shows, kept in the clip as `rotations`, each
`from`, `to` and `deg`, see `Rotation` in `engine/rotation.go`. It runs from
the frame nearest the middle of the cut before the part to the one nearest
the middle of the cut after, and a part at an edge of the clip runs to
that end of the video. A frame is turned by the stretch its start lies
in, `RotationAt`, in the render and in the video preview alike, so cutting,
joining and trimming never touch a rotation. A piece never runs over the
edge of a stretch: a gesture that would make one parts it there,
`partedAtTurns`. The render rotates a piece before it crops it, so the crop
is the shape of the short in the picture rotated. A rotated piece keeps
its crop on the rotated picture as `crop_x_turned`, apart from the one it
has as filmed, which stays as it was. A part turned the way another
part already is takes the crop of that one, since the pieces turned alike
share one. Absent, it stands in the middle. A
crop placed by hand on a rotated part moves every piece of the clip
rotated alike, `rotationOf`, and one placed on the picture as filmed
moves every piece of the clip.
`LoadClips` checks the rotations and refuses a plan whose stretches
overlap or turn by anything but a quarter, and reads every piece's turn
from them. See [ROTATE-AND-FOLLOW.md](ROTATE-AND-FOLLOW.md).

**Keyframes.** A person can put keyframes on frames of a clip,
the way thumbnails are put, each with the crop where it stands on that
frame, `SetCropMark` in `engine/cropmarks.go`. They are kept in the clip as
`crop_marks`, each `at`, the start of its frame, `x`, the left edge of
the crop there, and `glide`, true for a circle, read like thumbnails: a mark that is not a number and a
whole left edge is left out. A mark outside every piece stays in the plan
at its own moment and comes back with its piece. Of those a trim or a cut
covers, the clip shows and steers by the one it carries, `carry`: the start
and a cut carry the latest they cover, on the first frame after them, and
the end the earliest, on the clip's last frame, a mark with `Last` set,
which `MarksOnFrames` sends the window on that frame. A carried circle no
circle beside it joins is carried all the same, `Alone`, until the edge
reaches another keyframe, the user's report of 12 November. Touching a carried mark, `realise`,
writes it where it stands and sets the others it covered `aside`, which
are carried no more until a reshape leaves them inside a piece again,
`unsetAside`. The user agreed the cases. The crop runs on the clip's
clock, `cropTrack`: the frames the short plays, each piece's following on
from the piece before, with nothing of the time a cut took out. Each mark
the clip shows stands on one frame of it, and steers every piece of the
clip turned the way it was placed, so a keyframe holds across a cut the
way the short plays it. No piece holds a mark of its own, so a cut cannot
move one, see
[the decision record](decisions/2026-11-29-the-crop-runs-on-the-clips-clock.md).
A keyframe is a turning point: from its frame on the crop is the
keyframe's until the next one, and before the first it is the piece's
own, `cropRun.at`, on the frames of the clip. A diamond
switches the crop on its frame, so one keyframe where the camera switches is
all a switch takes, the user's ask. From a circle, `glide`, the crop
glides into the next circle, over the whole time between them, by
smoothstep, `cropRun.gliding`. A glide runs only between circles, the user's
rule. A circle that starts a glide, after a diamond or the first, has no
crop of its own: `opened` gives it the crop of the keyframe before it, or
the piece's own, `FromClip`, before an edge or a cut carries anything, and
`SetCrop` refuses a crop placed on it, the user's decision.
`SetCropGlide` turns one kind into the
other. A piece that only switches is cropped by one crop whose left edge
is an expression in the frame, `holdExpr`, nested by halving so a hundred
keyframes stay under the depth ffmpeg takes, every left edge on an even
pixel. A piece whose crop glides is cut two pixels wider on an even pixel,
scaled, and cropped again to the pixel of the short in 4:4:4,
`glideCrop`, with the glide written out for ffmpeg step by step in the
order Go takes it, `cropRun.expr`, so a slow glide moves on every frame
and does not stutter. The video
preview is sent the same, the crop of each frame it draws with that
frame, `SourceInfo.Dress`, its left edge to a hundredth of a pixel
through a glide, which the short's whole pixels never show, and only
draws it. The clip timeline is sent where each glide
runs, `Glides`, and only draws it. A crop placed by hand
on a mark's frame moves that mark, and in a piece the marks steer it is
placed nowhere else, the user's rule, so what moves is the mark lit
under the playhead. A piece no mark steers has the clip's own crop,
placed anywhere in it, `SetCrop`,
on the pieces turned the way the one there is. Automatic
crop removes the marks of that turn, and a rotation removes the marks
of the stretch it turns, since they were placed on a picture of another
shape.

A clip gets one crop, measured across everything it keeps and held still,
so removing a pause never makes the picture jump, and only the keyframes a
person sets move it. Framing decodes only what a clip keeps, and each kept
span once. One ffmpeg run per span hands back small grey frames, one every
0.4 s from its start and the one a tenth of a second before its end, each
with its moment, `readSpan`, and the faces are looked for on those frames.
A span shorter than a quarter of a second is not read. Framing used to
look for camera switches in the same run, part the clip at each one and
measure a crop for each camera, and to compare the frames either side of
a cut to know whether the clip came back to the same camera. The user never
saw a crop change at a camera switch in their own podcast, which has two,
and a clip now has one crop.
Framing decodes on the processor, on every machine. On the user's M2 Max a
clip framed on VideoToolbox took about four times as long, 4.0 s against
1.0 s, one run each and different clips, likely because framing starts a
few short ffmpeg runs and each one sets the system's decoder up again.
The checks, time limits and fallbacks framing had for the system's
decoder went with it: the decoder only ever hung on CI's virtual Mac.
Framing's ffmpeg has no time limit of its own since. Cancel stops it like
any other, and one that does not end is left behind after five seconds. The video preview keeps the graphics
chip, see [VIDEO-PREVIEW.md](VIDEO-PREVIEW.md). The crop
centres on the largest face found. Where too few frames contain a face, it
goes to the part of the frame with the most fine detail, which is whatever
the camera focused on. The built-in face detector looks for faces turned
roughly towards the camera. It takes about 50 milliseconds a frame and a
clip is some sixty frames, so the frames of a clip are looked at on half
the cores at once, the other half left to the speech model, which usually
hears the rest of the episode meanwhile. Each answer lands in its frame's
place, so the framing is the same as one frame after another.

## How much one search can read

A search sends the transcript of its window to the model in one request, and
nothing is ever split into several behind anybody's back. How much one
request holds is a number of tokens, set by the model, so the longest window
is worked out from the model that is going to read it, in `engine/room.go`:

- **A local model** holds what its file says, the `context_length` in the
  GGUF header, and never more than the 262,144 the engine starts
  llama-server with. The five models on offer hold 262,144, except Qwen3 14B
  at 40,960. A model file the engine does not know is taken at 32,768. Off
  that comes the room for the answer, 16,384 tokens at most, with the
  thinking written inside it, and 2,048 more. A token is taken as two and a
  half characters of German, the same rate the context is sized by.
- **A local model also has to fit in the machine's memory**, context and
  all, by the same rule the models are offered by: a context is fine when
  the model still leaves 8 GB of headroom and fits the share of the memory
  a Mac lets its graphics side use, and a model offered as tight,
  because it only fits without the headroom, gets the 65,536 tokens it was
  judged at and no more. A machine that does not say how much memory it
  has gets 65,536 too. llama-server is never started with a larger context
  than this, whatever the rounding up to a power of two would ask for.
  On a 32 GB Mac, Gemma 4 26B is held by its own context, and Ministral 3
  8B by memory, at a little over three hours. Qwen3.6 35B A3B is held by
  memory too, at 189,935 tokens. On a 16 GB Mac, Gemma 4 12B
  and Ministral 3 8B read about 1.3 hours.
- **Through the API** a model holds its context window, less twice the
  answer ceiling, because an answer that thinks through the whole ceiling
  is asked again with twice as much and that has to fit too. What `--budget`
  buys can be less: the budget, less what the usual answer costs, pays for
  so many tokens read. A token is 1.9 characters, or what earlier searches
  on this episode measured.

What the instructions and the ask take comes off the top, and what is left
is the room in characters of numbered transcript. The engine weighs every
line of the transcript in the same characters, written the way the
default recipe writes it, `middle`'s number, pause mark and words, and
counted with the widest line number a window could give it, so a window
that the app adds up as fitting is never one the engine refuses. Past the
end of the transcript a second weighs 20 characters, or 15 percent more
than the episode's own average once there are ten minutes of it,
whichever is more. A half hour of German came to 27,125 characters with
`middle`, 15 a second, where `lines` wrote about 40,000 and a second
weighed 25.

In practice Gemma 4 and Ministral 3 read six hours of German at once, the
API reads any episode with Sonnet, seven hours with Opus and not quite three
with Fable at the default budget of $2, and Qwen3 14B reads about 35
minutes.

The window also has to hold the clips asked for: the count at the shortest
length, one after another. A run that asks for more is refused before it
transcribes. An episode shorter than a clip at its shortest is the one
exception: it has one clip, the whole of it, shaped and framed like any
other, and the model is not asked. Nothing chose it, so nothing about it
is recorded for training. Searched again, it looks only at the clips
still in the list, `PlanOptions.Listed`: with any clip of it there,
however trimmed, the search finds nothing new, and with its clip removed
the search makes it again, since the episode has no other moment to
offer. The clip made again is the removed one made afresh, so the removed
one is taken out of its plan, `DropRemoved`, once the new one is written.
Left in, putting it back or undoing its removal showed the episode twice.
An undo of the removal is then refused as changed since, the way an undo
of anything a search has changed is.

## Planning on your machine

The tool starts `llama-server` with the model, waits until the model has
loaded, sends the transcript and stops the server again. The model's context
is sized to the transcript, about 64,000 tokens for an hour, which keeps
memory use down, and it is never larger than the model holds. The answer is held to the plan's JSON format while it is
written, so it always parses.

The answer is read as it is written, from llama-server and from the API
alike, in `engine/stream.go`. Each clip is taken the moment its closing
brace arrives, by a scanner that only reads objects directly inside the
list named `clips`, so a brace in a title or a sentence before the answer is
read past. What it hands out still goes through every check a whole answer
does. An API answer that breaks off before a word of it arrived is asked
for again. One that breaks off after is not, because what arrived has
already been used.

**A local model that stops answering is given up on.** llama-server says
something all the while it works: how far it has read the prompt after
every batch, then every token of its thought and its answer. So when
nothing comes from it for two minutes, `localStall` in `engine/local.go`,
the search fails with that reason and the server is stopped, so Continue
starts one afresh. A batch is 512 tokens, `promptBatch`, where llama.cpp's
own is 2048: a machine that reads the prompt on its processor alone, as a
Windows or Linux machine without a graphics chip llama.cpp can use will,
has to read fewer than 4.3 tokens a second to be taken for a stalled
model, where 2048 made it 17. Before, such a search waited for good, and with it
every video's transcription, which waits while a local model finds.

**So does an answer from the cloud that goes quiet.** Once its first piece
of thinking or text is heard, a streamed answer that sends nothing for two minutes,
`cloudQuiet` in `engine/api.go`, is given up on and asked for again like
any answer that broke off. A laptop that changed its Wi-Fi or slept
halfway through an answer used to wait for the whole answer's 10 minutes,
four times. The wait for the first piece is still those 10 minutes,
because OpenAI's reasoning models stream none of their thinking, and a
chunk sent before it says nothing about how long the quiet after it
lasts. It is the local model's `watchStall`, in `engine/local.go`,
started at that piece.

**A program that was stopped and does not end is left behind.** ffmpeg on
CI's virtual Mac once ran eight minutes after it was killed. Every program
the engine runs is waited for `tool.LeaveAfter` once its work is called
off, and then left, including one read through a pipe as it runs, the
loudness, the transcription and the video preview's sound, which
`Runner.StartReading` starts: the pipe is closed, so the read ends too.
llama-server is left the same way after it is killed.

**The API is two companies, Anthropic and OpenAI,** in `engine/provider.go`.
The model asked for says which: a `claude-` model is Anthropic's, a `gpt-`
model OpenAI's, and a model nobody has heard of is taken to be Anthropic's,
which is what every model was before there was a choice. Each company has
its own address, written in the code and never derived from any input, its
own key, read from `ANTHROPIC_API_KEY` or `OPENAI_API_KEY` and then the
keychain, where `engine/keys.go` keeps it in an item only the app may
read, through the Security framework on the Mac, never through a command
line, and its own shape of request: Anthropic's Messages with the key in
`x-api-key` and an optional prefilled brace, OpenAI's Chat Completions with
the key as a bearer token, the instructions as a developer message, and
`max_completion_tokens` for the ceiling, which counts the thinking as well.
OpenAI's answer, streamed or plain, is put into the shape of Anthropic's as
it is read, so everything after reading, the retries, the cost, the clips
taken as they arrive, a ceiling spent thinking and given more room, and the
repair of a broken answer, is one path whoever answered. OpenAI keeps its
thinking to itself and only counts it, so a reply that thought and never
answered reads as a thinking block with nothing in it, the way Anthropic's
does. The app offers one model of each by name, Claude Sonnet 5 and
GPT-6 Sol, two of the same price, so the choice is of company rather
than budget. Any other model either company has can be named with `--model`.
The tests stand a fake server in for both, in `engine/provider_test.go`, down
to a whole search on a GPT model from transcript to plan.

**A failure says why in words.** A company's error is
JSON with a message for people inside, and that message is what is said,
never the JSON around it: "Anthropic refused the request: Your credit
balance is too low". A company that is busy on every try, a 429, a 5xx or
Anthropic's 529, says it is busy and to try again in a few minutes, one
that cannot be reached is named with the connection to check, and a key
refused says where to replace it. A video whose file is no longer where
it was added from says where it was and to put it back, `videoGone`,
rather than what ffprobe said about it. These are made with `saidErr`, and a
search says them as they are, without "planning failed" in front, since
the first sentence is what the row of the search shows, the same as
"not enough memory".

**A missing model says the way on of each front end.** A
speech model that is not there, no clip model or several with none
chosen, llama-server stopped by the system while it loads, and a model
that does not fit beside another llama-server: in the app the way on is
the settings, where the models are downloaded and chosen, and on the
command line a command or a flag. The engine makes these with
`twoWays`, which keeps both, `Error` says the app's and `ForCommandLine`
the command line's, which `Run` prints. The app's words never name a
command or a flag, which its person has nowhere to type.

The keys are kept on the program's `engine.Machine`, which reaches the
keychain and the network only once `main` hands it them with `UseSystem`,
so a machine a test makes keeps no key and shows none to a company. The
command line reads the environment first and the keychain after. The
app turns that round with `PreferSavedKeys` on its machine as it starts, so the key saved
in its settings is the one used, and a key left in a terminal's
environment never wins over it. `KeyHint` gives a key in short, its first
twelve characters and its last four, kept as the keychain item's comment
so it is read without the key. `VerifyAPIKey` shows a key to its company
before the app keeps it, by asking for the list of models, through the
same client as every other request that carries a key, which follows no
redirect: Go keeps a header it does not know on a redirect to another
host, and the key is one. A key refused during a search is said in words,
naming where it came from. The
company's own answer is kept in the `logs` folder, as every refused request
is, and in the detail lines of `--verbose`.

A search is three kinds of work that no longer wait on each other, in
`engine/planbuild.go`. The model writes on the graphics side of the
machine, framing decodes video with ffmpeg on the processor, and writing a
clip to the plan is a few kilobytes. So each clip is framed by one of
several framers while the model goes on writing, and written to the plan
the moment it is framed. There are as many framers as a third of the
cores, at least two and at most four: framing the last clips after the
answer took 25 seconds on an M2 Max with two. The first clip is framed on
its own, because it is the one a person waits for and every clip framed
beside it takes a share of the cores, the memory and the system decoder
from it. The others start once it has landed. While a search runs, its
clock owns the progress line, so what ffmpeg reports while it frames a
clip does not take the line from it. The first clip makes the plan, in place of whatever
plan was there for the window, and each after it goes in through
`editPlan`, so an edit the app makes to a clip that has already landed
is kept. A clip that lands in a part removed while it was on its way is
left out, and a plan removed altogether takes no more clips. The plan's
id is decided before the first clip lands, so a decision about a clip made
while the search runs is recorded against the plan it was made about.
Stopping a search keeps what it had written.

How far a search has come is measured, not guessed, in
`engine/searchclock.go`. A search is six parts one after the other:
loading the model, the model reading the transcript, the model thinking,
the model writing its clips, a local model asked again about the clips well
off the length, and the framing still going after that.
Every search that finishes keeps how long each part took, per model, in
`~/.framefairy/speed.json`, set aside when what it measures changes, as
it did when `middle` became the default and thought a fraction as long as
`lines`. A model not timed yet is measured against `middle` on an M2 Max:
27,125 characters read in about 12 seconds, 30 seconds of thought, and
six stories written in a few. The file holds the seconds to load, the transcript characters
read per second, the seconds of thinking and the tokens thought a second,
the seconds per clip, the seconds the model took to answer about each
clip held back, and the seconds of framing after the answer and the
fitting for each round of the framers, which frame up to four clips at
once. The fitting and the framing after it take as long as the clips
they wait on, so they are estimated from how many there are: one clip to
fit until the answer says how many are held back, and the clips not yet
framed when the model stops. One number for each said About 0:05 left
for a minute while the model was asked about four clips. The fitting is
counted from the start of a local search, whether a clip will need it or
not, and a search with nothing to fit steps over it. A search with a
recipe that never asks again, `middle` among them, has no fitting at all.
A local model with a budget is taken to think to it, since every search
of the user's comparisons did and the budget follows the window, and the fill
follows the tokens it has thought rather than the clock. The framing
after the answer counts the clips that will still wait when the model
stops: `middle` writes six in two seconds, so all of them wait, and
counting one put a round of framing on the time left the moment the
answer was in. The time left goes down with the clock, and goes up only
when the estimate has stayed above it for three seconds. It was not counted
at all once, and the fill stood full for as long as the model was asked
about two clips. An estimate that grows once the answer is in never
takes the fill back: the fill waits until the work catches up. While a search runs it holds the
progress line: a step inside it that ends, or ffmpeg done with one clip,
does not clear it, so the fill never goes and comes back. Each
new timing counts half, so one slow search on a busy machine moves the
next estimate without taking it over. The next search reports its share
and the time left against those, about twice a second. Inside a part,
what the work counts beats the clock: llama-server's count of the prompt
it has read, the tokens it has thought against its budget, the clips it
has written, the clips it has given again when asked about them, and the
clips framed. A part that runs past its estimate does not hold the time
left still. It was held at what was left of the estimate, which said
About 0:05 left for a minute. Past the estimate, the time left is worked
out from how fast the part's own count has gone, and a part that counts
nothing, like loading, says no time left until it is over. A local
model this machine has not timed yet is measured against a search timed on
an M2 Max with Gemma 4, which is close enough to say how far it is and is
replaced by the first search that finishes. A model in the cloud listed
in `engine/api.go` is measured against `measuredCloud`, a guess rather than
a measurement, replaced the same way. One written in by hand says what it
is doing without saying how far it is until it has been timed. Claude
Sonnet 5, Opus 5 and Fable 5.1 think by themselves, and are sent
`thinking: {type: "adaptive", display: "summarized"}` so that their thought
arrives as it goes. It costs nothing more, and without it the stream is
silent until the answer begins, so the search could not tell thinking from
hanging. There is no thinking budget in the cloud: these models refuse
one, and `effort` is the only lever, left at its default. A
search against a server that was already running loaded nothing, and
leaves the loading time as it was, one that asked nothing again leaves
the fitting time, and one that had framed every clip by the time the
model stopped leaves the framing time. It was kept as no time at all,
which halved the record on every such search. A record from before the
fitting and the framing were timed per clip measured something else, and
is replaced.

**The speech model is kept loaded too**, the same way, by `KeepSpeech`
beside `KeepModel`, and the same keeper in the app, from the moment the
app opens until it closes. It is loaded first, because a video added is
heard before it is searched. The speech model the program holds is in
`engine/speechhost.go`: every hearing uses the one loaded, several at
once included, since its copies each hear a piece at a time, and the
app's dictation does too. One that nobody holds and that is not the one
kept goes as the last hearing lets go of it, which is how the command
line hears. One is in memory at a time, never two, as with the local
model: a hearing of another waits for the one in use to be let go of,
and a keep gives way to it and is asked again when the hearing ends. Loaded for each hearing,
four copies of it on an M2 Max, it took about 5 s every time, the user's
report of 9 November 2026: a part of a dragged clip of 15 s, heard in
under a second, took 5.7 s, and the stretch around a clip, stopped three
times by those parts, loaded it again each time it carried on. Kept, it
holds about 0.9 GB a copy for as long as the app is open. It is given up
before its files are removed, and the model left is kept again. The time
a load took is in the log, `speech model loaded in`.

**The model is loaded before the search needs it.** Loading took
llama-server about 24 seconds when it was first measured, and 9.0 on
the user's M2 Max on 21 October 2026, 7.4 of them reading the model file,
which is likely the difference between a file the system has to read
from the disk and one it still holds. The running server belongs to the
program rather than to one search, in `engine/modelhost.go`: a search
that finds the model loaded uses it, and one that finds it loading waits
for it. **The app keeps it loaded while it is open**, `KeepModel`, and
`cmd/framefairy-app/keep.go`: it loads it as it opens, if the memory free
then holds it, and again when the settings or an install change the
model, and after every search, which may have put it aside for another,
sized for a window of an hour. A model loaded or loading already is left
at its size. A search of a bigger window loads it again with more, and
that is kept. It is first loaded once a llama-server a crashed run left
behind is stopped, so the two are never in memory together, and it is
given up before its file is removed. So even the first search of a new
video finds it loaded, and its transcript is read into it while it is
heard, see below. Loaded only when a video was added, the model was
still loading for much of the time a window was heard, a half hour in
about 22 seconds on an M2 Max, so little of the transcript could be read
ahead. Kept idle it
costs less than its size: llama.cpp maps the weights from the file and
holds them wired for the graphics chip only for three minutes after the
last use, `keep_alive_s` in `ggml-metal-device.m`, so the system can take
the memory back for another program, and the weights are read from the
disk again at the next ask, not loaded anew. Without the app, a model
loaded ahead waits five minutes for its search, and a search lets go of
it the moment it is done and it stops. The time a load takes is said in
its parts, from the lines llama-server writes as it begins each:
starting, reading the model, making room for the context, warming up and
getting ready to answer, `loadPhases`. One model is in memory at a time, never two, because two do not
fit: an ask that needs another model, or more room, waits for the one in
memory to be let go of and then takes its place. A warm-up gives way to a
model in use instead of waiting, and the search it was for loads the model
when its turn comes. The app stops the model when it closes, also one
that is still loading, and the command line does when it ends. It did
not until 3 October: a search keeps the model 30 seconds after its
answer, the timer that would stop it ended with the program, and every
run left its llama-server behind. A running server is written down, one note a
server in `~/.framefairy/llama-servers/`, with the process that started
it, so one left behind by a run that crashed is stopped the next time the
app or the command line starts, once the program that started it has
gone and if that process is still exactly that server, with the same
port and the same model. A server another program is still using is
left alone. A server killed while it loads says that memory may have run
out, which is what a second model beside one already loaded does on a
32 GB Mac: on 3 October a comparison failed on every side that way, with
a server from an earlier run still holding its model. The server runs one ask at a time (`-np 1`) with
the whole context for it.

**The transcript is read before the search asks.** Reading the prompt
takes the model about 30 seconds for a half hour window on an M2 Max, and
the prompt is mostly the transcript. The first search of a new video is
asked for while its transcript is still being heard, so while it grows,
the model loaded ahead is given what of the window's transcript is
settled to read, every time a part heard is written, and keeps it, in
`engine/readahead.go`. `Project.Search` starts it by itself, beside its
hearing, whenever some of its window is still to be heard. The search
then reads only the rest. What is read
is the start of the search's own prompt, token for token: the transcript
is written out by the search's request, `searchRequest`, from every line
heard but the last, which may still grow, laid out by llama-server with
the model's template, and of its tokens only those the request with one
line more starts with too. A model that looks back over a window, as
Gemma 4 does, cannot go back to an earlier point of what it read without
a checkpoint, so anything else would be read again from the start.
Reading ahead stops once the window is heard, and when the search asks,
a read still under way is called off and what it read is kept: a read
after the ask would take the server back to the start of the search's
prompt, and the question that follows the answer would be read again.
Only the model this program loaded ahead of the search is read into,
only while nobody else holds it, and never one it would have to load:
a search of any video that wants the model while it reads, or another
model, or more room, calls the read off, and has the model as soon as
the read lets go of it. Between a search's answer and its question about
the clips that did not fit, the model is still the search's, so no read
puts its own prompt where the search's was, `saved` on the model held.
A server that runs already,
`--llm-url`, is left alone. Only a request that starts with the
transcript is read ahead of, which of the recipes is `middle`. A line
read is never written out differently once more is heard, because the
silence level is the video's and never moves, see Heard in parts. On
the user's Mac on 8 November, before that, the model read its transcript four
times while a new video was heard, and reading ahead saved nothing,
most likely because the moving level moved its lines. Each search
says in its job's log how much was read ahead of it, and a read that
finds a line written out differently is a warning in the app's log,
which a report carries, because it points at a bug.
The search's line in the log says how much of its prompt was new. Each
read leaves two checkpoints, and llama-server keeps 32 by itself, about
200 MiB each for Gemma 4, so it is told to keep three, the three the
memory a model is judged by holds, `--ctx-checkpoints`.
The server keeps no copies of earlier prompts either, `--cache-ram 0`.
By itself it keeps up to 8 GiB of them, a copy of the slot whenever an
ask keeps less than half of what the slot holds, and since the window
moves on after every search, each search left a copy there until the
app quit, counted nowhere. What a copy saved is read again instead: a
window searched again after another, and a new video's transcript read
ahead when the read gave way to a search of another video.

**A model that does not fit is not started.** Before llama-server starts,
what the model needs at the context it is started with, the same
`NeedsAt` the app offers models by, is held against the memory the system
can give it now, `freemem.go`. On macOS that is read from `vm_stat`: all
of it, less wired memory, where a model sits once Metal has it, and
compressed memory. Files cached count as free, and so does what other
programs hold, because macOS gives both back when a model asks for room,
the first by dropping them and the second by compressing it or moving it
to disk. App memory was counted as used at first, the way Activity
Monitor counts it, and a 32 GB Mac with Chrome open and its memory
pressure green had 12.8 GB "free" for a model of 17. On Linux it is `MemAvailable`. It is checked twice. A search checks
before it transcribes its window, with the context a warm-up reckons for
it, so a search that cannot finish fails at once rather than after
minutes of listening, unless this program already holds a model. And
llama-server is checked again just before it starts. A model that does
not fit ends the search with "not enough memory", two words that fit the
row of the search in the app, without "planning failed" in front. The
rest is read there on hover: how much the model needs, how much is free,
and the llama-servers running by their process numbers, or else to quit
other programs. Before, macOS killed the server while it
loaded, and the search said only that it stopped. A system that does not
say what is free is not checked.

**The local model thinks on a budget.** Left to itself, Gemma 4 thinks
about a half hour window for 12,000 tokens or more before it writes a
word of the answer. On an M2 Max that is four of the five and a half
minutes a search takes, while loading is 24 seconds and reading the
transcript 30. So the request carries `reasoning_budget_tokens`, 2,048 for
a half hour window, which is about 45 seconds: when it runs out,
llama-server closes the thought with a line telling the model to write its
answer, and it does. **The budget follows the window**: weighing a
transcript is work that grows with how much of it there is, not with how
many clips are picked from it, so a window gets the same share of 2,048
tokens as it is of half an hour, never less than 512 and never more than
4,096. A 10 minute window thinks about 680 tokens, some 15 seconds, and
its first clip comes about half a minute sooner. `--think` gives a number
instead, `-1` is no limit and `0` is no thinking. How many clips a search
looks for follows the window too, one for every twelve clip lengths
of a half hour and in proportion to the square root of other windows,
unless `--count` says. Both are in `engine/suggest.go`, with
their cases in `engine/suggest_test.go`. The app sends what
they come to for the video's window, with the window's limits, see
`Options.Limits` in `engine/limits.go`, and whether a search has read
some of it before, `Searched` in `engine/windows.go`, which the title of
Search says.

A run reports how fast the model read and wrote, for instance
`read 38,210 tok at 850 tok/s`. Loading a 14 GB model takes a while, so when
you try several runs in a row, start the server once yourself and point the
tool at it:

```
llama-server -m ~/.framefairy/models/gemma-4-26B_q4_0-it.gguf -c 65536 -ngl 999 --port 8080
framefairy episode.mp4 --llm-url http://127.0.0.1:8080
```

**Every line the server writes goes into the app's log**, from
`llama-server` with its `pid`, through `Machine.Said`, the same way the
video's decoder says its lines, see `engine/said.go`. Its level is
llama.cpp's own mark on the line, `E` an error, `W` a warning and the rest
`debug`, and the time llama.cpp puts before it is left out, since the line
has its own. It runs at log level 4, the first level where llama.cpp says
what it took from memory. Level 5 writes every request and answer whole,
which is the transcript, so a report of a problem would hold it, and a
test holds the level at 4. The description of the model file, its
`print_info` and `llama_model_loader` lines, is left out of a load that
works, because it is the same on every load and every model of the app's
list is held to its SHA256 before it starts. It is said when the load
fails, or when the file is not one the app knows. A server that stops
while it loads quotes its last lines in the error. The command line
shows its errors and warnings, and the rest with `--verbose`.

**A server the engine starts answers only to the engine.** Left to
itself, llama-server answers anybody: every program on the machine, and
every web page in a browser, because it allows any origin, and it lists
what it is working on, which is the transcript being searched. Its port
is on the loopback and new every time, but a page can try every port in a
few seconds. So each server is handed a key of its own when it starts, in
its environment as `LLAMA_API_KEY` and not on its command line, where any
program could read it, and `--no-slots` switches the list off. The key
goes only with a request to the server it was made for, see the keys of `llamaLink`
in `engine/local.go`. A server given with `--llm-url`, started by hand as
above, gets no key and needs none.

## Jobs and their records

A search, the way the app runs one, is `Project.Search` in `jobs.go`: it
hears the episode from where the transcript ends to the end of its window,
and then plans, the same two steps `Run` takes for the command line. A
render is `Project.RenderJob`, one clip at a time. Each keeps one record in
the episode's `jobs/` folder, written atomically as it goes from one step to
the next, and before each step it asks the app for its turn in that step's
lane. Done, the record goes and the job's timings are added to
`jobs/timings.jsonl`. Failed, the record says why. Stopped from outside,
the record stays as it was, which is how an app that starts knows the job
was cut off. What each step made stays however the job ends: the
transcript as far as it was heard, the clips as they landed, the shorts
that were finished. The command line does not keep records. The design is
in [JOBS.md](JOBS.md).

### Where a short went

A short goes into the folder `--out` names, as it is, or into the
episode's own `out/`. The app names a folder for the shorts of every
episode instead, `Options.Shorts`, and there each episode's shorts go into
a folder of their own, named after the episode's file without its
extension, `EpisodeName` in `run.go`: `<Shorts>/<episode>/<slug>.mp4`.
A short is named after its clip's words alone, `ShortName` in `clips.go`,
without the clip's id, which stays in the clip set, the log and the
caption files. A clip with no words is called `clip`.

A clip is called by the words it shows now, `Transcript.Named` in
`clipname.go`: its first words, with its own corrections and without
the words it removed, as many as fit in 60 letters. That one rule gives
the title on its card and the name of its short and its pictures, so a
typo corrected or a start moved renames the clip. The name keeps the
letters and digits of the words in whatever language they are, in lower
case, with a hyphen for each run of anything else, `clipSlug`, so "Über
meine Großmutter" is `über-meine-großmutter.mp4`. The clip's files in the
work folder keep to ASCII, because ffmpeg reads their names in its filter
graph. A clip set keeps the
`title` and the `slug` the clip was found with, and the slug still names
the clip's own files in the work folder. The note of a short keeps the
name it was given as `slug`, `recordShort`, so it is still the clip's
short after the words change. It keeps what the short shows as `made`
too, a short sum of the clip's pieces, crop, words and caption style,
`madeOf`, so the app knows when the clip was changed since. A short of the old words stays where it
is, because it may be posted already, and the next render writes one of
the new words beside it. The rule holds for every clip, so a clip a model
gave a title of its own, or a clip made by hand of more than six words,
is called by its first words too, and a short rendered before the rule
came, whose note has no `slug`, is written again under the new name on
its next render. A render without captions names its short the same way,
from the transcript, and only a video with no transcript keeps the names
of its clip set. A build from before the rule does not find a short
named this way, and writes its own beside it.

Two episodes of the same file name, from two folders, still share that
folder. There a name taken by a file the clip did not write gets a
number, the way Finder gives one, `<slug> 2.mp4`, `shortStem` in
`episode.go`. A short the clip wrote there, still as it was written,
keeps its name, so a render again writes over it and nothing else. The
first picture of a short takes its name too, so no short takes the
pictures of another, which are named after the short and not the clip,
`<name>-1.jpg`. `--out` and `out/` number the same way, because two clips
of one episode, or two episodes in one `--out`, can have the same words.
A clip set from outside `logs/` cannot note its short, so each render of
it takes a name that is free. A preview keeps the id, `<id>_<slug>.mp4`.

A render writes in the clip set where each clip's short went, under
`shorts` by the clip's id, as each short is finished, through `editPlan`:
the folder and the name its path really leads to, and its size and its
modification time in nanoseconds, `recordShort`. `shortOf` in
`episode.go` is the one answer to where a clip's short is: the file the
clip set names, if it is still the size and the time it was written with.
A clip it names nothing for has no short, wherever a file of its name
lies: every render of a clip set in `logs/`, the app's and the command
line's, notes its shorts. The clip list asks `shortOf` for `ClipView.Short`,
which Show in folder opens, and `IsShort` asks it for the app, which shows
or opens no file outside an episode's work folder but a short of one of
its clips.

Whether a clip was rendered is the note alone, `renderedOf`, read as
`ClipView.Rendered` and counted by `Status`. A short is uploaded and then
removed from its folder, and the clip was rendered all the same.

It is written down rather than worked out from the settings because the
settings say where the next short goes, not where the last one went: the
folder can change after a render. The size and the time are written down
because a file of the short's name is not proof that it is the short:
another episode's render with `--out`, or a person, can write over it, and
the clip then took a short it did not make for its own. A short moved,
removed or written over is not the clip's, so the clip has no short to
show, though it still was rendered.
The clip set is untrusted, so it names a folder and a file name that must
be the clip's own name or that with a number, `ownName`, and a link in
that folder counts only when it leads to a file of that name inside it.
It is a field of the clip set and not of the clip, and the undo compares
neither it nor the count of edits, `fieldsOf` in `undo.go`, because a
render is no edit, and a short written into a clip between an edit and
its undo would have made the edit one that cannot be taken back. Only a
clip set in the episode's own `logs/` is written to: a plan file handed to
the command line from elsewhere is read, not changed.

A clip made by hand is `Project.MakeClip` in `handclip.go`, a job of its
own kind that shares everything but what makes it one. It hears through
`hear`, the step a search takes, pulled out of `Search`, as far as the
clip can reach: `Longest` and a sentence past the playhead for I, a
sentence past it for O. The playhead proposes the clip, `handEntry`, from
the sentence the playhead stands in, grown a line at a time to
`Shortest`, and hands it to the plan builder's `propose`, the intake the
model's scanner uses too. The builder shapes, frames and writes it into
`clips-hand.json`, a set that grows, `PlanOptions.Grows`. A clip made by
hand is given its id when it is asked for, `NextHandClipID`, after the
clips of the set and those still on their way, and is written under it,
or under the next free number when the set took that id meanwhile, under
the set's lock. The set
says it was made by hand, `planned_with.by`, and `madeOver` reads that as
made over no part of the episode, so it counts as no search of any part.
Where I and O make a clip at all is `MarkingOf`, from what is heard and
said and how long the video is: I before the last line and O after the
first, wherever that side of the playhead is heard, and neither in the
last or first moments of the video. The app sends it in the video's state.

Every job that makes clips says which it has on the way, `Log.Underway`,
the whole list each time it changes: the builder from the moment a clip is
queued to be framed until it is written or let go, and a clip made by hand
from the moment it is asked for, at the playhead. Every clip on the list
carries the key it will have in the clip list, `Underway.Clip`, from the
moment it is on it: a search's clip has the id of its place in the answer,
a clip held back to be fitted too, see `idOf`, and a clip made by hand the
id it was given. So a card and the clip it becomes have one name, and
whatever keeps something by a clip's key keeps it when the clip is
written. A clip that is written leaves the list in the event that counts
it, before the search says it found one more. The app puts the list on
the job, and a record gives it back after a restart.

## The code

`asr/` wraps the speech recogniser. The native code is there, in the
macOS keychain of `engine/keys_darwin.go`, in the frames decoder of
`cmd/framefairy-frames`, and in the app's `chrome_darwin.go` and
`refresh_darwin.go`. The engine is in `engine/`:

```
  audio.go      reading the audio, word timing, loudness
  transcript.go the transcript file and the speech model location
  transcripthead.go what a transcript file says of itself before its words
  storedwords.go the words of a transcript file, read and written fast
  transcribed.go how far a video is transcribed, for the interface to draw
  reached.go    what is transcribed and not saved yet
  samples.go    the sound as ffmpeg writes it, read into one buffer
  held.go       what a program holds of each video's files, by their stamps
  kept.go       a copy of a video's transcript and clips outside its work
                folder, for when that folder is gone
  owns.go       whose a path is, judged by where it really leads
  words.go      the one list of words an episode says, see WORDS.md
  speech.go     the speech models there are, and installing one
  speechhost.go the speech model, kept loaded between the jobs that want it
  lines.go      lines, cuts and captions, all built from words
  highlight.go  word timings for captions and the bouncing highlight
  recipe.go     ways of asking for clips, and reading the answer back
                into lines. recipe_stories.go is the stories recipe
  recipe_stories2.go the lines brief with the transcript written as stories
  compare.go    one window searched with several recipes, and the report
  windows.go    how many searches have read each part of an episode
  fit.go        clips well off the length asked for again, measured
  heart.go      the heart recipe, and fitting a clip around its heart
  prompts.go    prompts kept as text in prompts/, the lean transcripts, and
                the switches a comparison turns on
  plain.go      the answers one line a clip rather than JSON, of points and middle
  edges.go      every clip edge on a sentence
  select.go     prompt, reply parsing and plan validation
  local.go      planning with llama.cpp on this machine
  language.go   the language models there are, and installing one
  remove_model.go taking a model off the machine again
  leftover.go   a llama-server left behind by an app that crashed
  freemem.go    whether a model fits in the memory free now
  stream.go     answers read as they are written, and each clip taken
                the moment it is whole
  plan.go       building the plan: the prompt, the call, the whole answer
  plankeys.go   the names of a plan's parts, which every read and edit
                of a plan reaches it by
  planbuild.go  clips framed and written as they are proposed
  planindex.go  where each plan record starts, so one is found without
                reading them all
  handclip.go   clips made by hand with I and O
  searchclock.go how far a search has come, against how long it took before
  ended.go      how a search ended, for every front end
  jobs.go       a search and a render as one job each, with their records
                and timings
  undo.go       an edit remembered as the files before and after it, and
                put back clip by clip, so what landed since stays
  analysis.go   framing
  cropwork.go   how far placing the crop of one clip has come
  faces.go      the built-in face detector
  clips.go      the plan file and crop geometry
  clipname.go   what a clip and its short are called, by its first words
  captions.go   srt reading and writing, time formats
  captionsnear.go the captions near what a hand changed, laid out alone
  inkkept.go    where libass puts the ink of each caption block, kept
                between runs
  fonts.go      the caption faces built into the binary
  machinefonts.go  the caption faces installed on the machine
  metrics.go    how wide a caption comes out, read from the font file
  ass.go        the burned-in caption track and its measured boxes
  render.go     filter graph and ffmpeg command per clip
  encode.go     which encoder writes the H.264 in a finished short
  ffmpeg.go     ffmpeg watched as it goes, preflight checks, probing
  files.go      the file system the files of an episode are read and
                written through, the real disk in the programs and memory
                in the tests, and what stays on the disk whatever it is
  tools.go      an ffmpeg and an ffprobe that were chosen, and ffprobe
                looked for beside the ffmpeg
  api.go        the APIs in the cloud, costs and usage
  provider.go   the companies in the cloud, Anthropic and OpenAI, their
                addresses, keys and the models the app offers by name
  keys.go       the keys in the cloud, asked for by company.
                keys_darwin.go keeps them in the macOS keychain, and
                keys_other.go reads them from the environment only
  accounts.go   the accounts at YouTube and Instagram shorts are uploaded
                to. What the services are asked is in upload/
  uploads.go    what a clip says online, when it goes there and where it
                is, in uploads.json, and the steps that bring it there
  uploadwords.go  the title and the description of a clip, written by the
                model that finds clips
  run.go        a run in its steps: prepare, hear, plan, read the plan
                back, render. Run takes them in order for the command
                line and returns an exit code
  doc.go        what the engine is, and its version
  machine.go    what a program keeps for its whole life and hands to every
                engine it makes
  clock.go      the clock work waits on, the system's or a walk's
  said.go       a line a program the engine started wrote, on its way to the
                log
  project.go    one episode driven step by step, as the app does it:
                the same steps as Run, with the window as numbers
  episode.go    status, silences and plan views for the app,
                and the note that an episode has been searched once
  levels.go     the loudness of the whole episode, measured on its own in
                seconds, which is the waveform before the transcription,
                and as the bytes the clip timeline keeps
  loudnesslook.go where the clip timeline looks, answered with the loudness
                of its view as it is measured
  looks.go      a window's ask for what is under the hand, the newest one
                waiting, for frames and loudness alike
  edit.go       plan edits that keep the file as it was written: keep or
                reject, trimming, correcting words, the caption look, moving
                the crop and the caption line by hand and back, and letting
                go of a whole plan
  frames.go     deleting everything made for an episode
  corrections.go what a clip corrects and removes of the words heard
  training.go   training records of plans and decisions
  records.go    what a machine keeps of the work done on it, the training
                records and the timings of past searches
  transcripttext.go the corrected transcript, for Export transcript
  sentences.go  what an episode says as cards of sentences, for reading
  saidsearch.go what is typed, searched in those cards
  removedwords.go the words a clip does not show, kept with the clip
  reach.go      how far a search window may reach, the same sum the
                range picker makes
  label.go      the few words and the colour a person gives a video
  captionlayer.go the captions of the video preview, the short's own
                caption file drawn by libass in the decoder
  hdrcolour.go  caption colours in an HDR short, at the reference white
  episodeframes.go the client of a video's frames decoder,
                cmd/framefairy-frames, over internal/framewire
  schedule.go   which frames of a video the decoder makes for the video
                preview while it stands still, a look, the frames near
                it and what is read ahead, one at a time on the decoder
  windowframes.go which of those frames the window keeps, named in every
                answer
  dress.go      what lies over a frame of a clip: its piece, its turn, its
                crop and the keyframe on it
  safely.go     work on goroutines of its own whose panic becomes its
                error, safely, or its waiter's panic, together
  play.go       what a play of the video preview plays: the program of a
                clip's pieces, once or in a loop, its frames and its sound
                by the render's cut and fade
  playing.go    a play on the decoder, Play, which the schedule gives the
                decoder to, holds while paused and stops for a look
  previewsound.go the sound of a video decoded by ffmpeg, which the tests
                hold the decoder's sound to
  modelcheck.go a downloaded language model checked again before it loads
  licence.go    the licence key, kept with the API keys
  shape.go      what a hand does to a clip on the clip timeline, and what
                it makes of the clip, see WORDS.md
  suggest.go    how long a window is, how many clips a search asks for
                and how long the model may think, when nobody has said
  limits.go     the limits of a window and of what a search is asked for
  room.go       how much one search can read
  readahead.go  the transcript read ahead of a search
  modelhost.go  the local model, kept running between the asks that want it
  probed.go     what ffmpeg can do and what a file holds, asked once a
                process and kept by the file's size and time
  probekept.go  what ffprobe said of a video, kept in its work folder
  rotation.go   the parts of a phone video recorded on its side
  cropmarks.go  keyframes put on frames of a clip, switching or gliding
  hyphenate.go  a caption word too wide for a line, broken the way TeX does
  wordframes.go where the words of a caption stand, as libass draws them
  landing.go    where a step of the arrow keys lands in a word
```

`engine/timed/` is the first part of the engine in a package of its own:
the types every part uses for a moment of a video, `Cue`, `Span`,
`Window`, `Reading` and `FrameSeconds`. `engine/num/` rounds, sums,
reads and writes numbers the same way on every platform, so plans are
reproducible, and `engine/runes/` counts, cuts, trims and quotes text by
its characters. `engine/runlog/` is the log of a run: the timestamped
terminal log, and the same log as events for the app. Every event goes
to the app through one door, the `Sink`, and that door answers for what
an event may carry: a share or a time that is not a number becomes
`runlog.Unknown`, because JSON cannot say NaN and an event nobody can
encode is a job the app stops hearing about altogether. `engine/tool/`
finds, checks and runs the programs the engine calls: our own ffmpeg,
ffprobe and llama-server beside the program, each only once its
SHA-256 matches the one `make` built in, and a `Runner` that runs a
program as an argument list and stops it once its work is called off.
How it stops one is the runner's `Stop` and `Leave`, so a test sets its
own on its own engine. `engine/fileio/` is a path and a file in whatever
file system it is handed: where a path really leads, `SafeChild` for a
name that must stay inside its folder, `WriteAtomic` for a file replaced
in one step, and `Lock`, which keeps edits of one plan or transcript one
at a time, inside the program and across the command line and the app.
None of them imports the rest of the engine, see
[ARCHITECTURE.md](ARCHITECTURE.md).
