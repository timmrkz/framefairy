# Packaging and shipping

How framefairy becomes something a person downloads, installs and pays for.
The plan with statuses is phase 5 of [GUI-PLAN.md](GUI-PLAN.md). This page
is the reasoning behind it, so a decision does not have to be made twice.

## What is already solved

There is no JavaScript to ship. `cmd/framefairy-app/main.go` embeds the built
interface with `go:embed`, so the Svelte app is inside the binary. Nothing
needs Node at runtime, and the webview is the system's own: WebKit on macOS,
WebKitGTK on Linux, WebView2 on Windows. That is the whole reason for Wails
and it is the part that is finished.

## Decided

### 1. macOS first, and Apple silicon only

It is the machine that can be tested. Windows and Linux follow once the
shape is proven, and they are a build problem rather than a design problem
by then.

macOS is also the strictest gate, so it teaches the most: a signed
Developer ID build, notarised by Apple, or Gatekeeper refuses to open it.

**Intel Macs are not supported.** The Mac is an Apple silicon machine now,
and building for the one before it costs every binary twice, an x86_64
half of ffmpeg and of llama-server as well as of the app, `lipo` to join
each pair, and a second runner to build them on. None of that is work
towards the product, and an Intel Mac is the wrong machine for this
product anyway: a local model runs from memory and leans on the media
engine, and neither the memory nor the engine is there.

So everything is arm64. The `.app` is not a universal binary, the tools
archive has no Intel half, and the download page says which Mac it is for.

### 2. No language model ships

The download would be 14.4 GB and it wants about 18 GB of free memory. That
is not an installer, and it is not most machines.

So finding clips is a choice the customer makes, once, and the app asks it
plainly:

- **An API key for a model in the cloud**, Anthropic's or OpenAI's.
  Works on any machine, costs per episode, nothing to install. This is the
  path that gets somebody to their first short in minutes. More than one
  company, because nobody should need an account with a particular one to
  use the app.
- **A local model.** Free per run, private, needs the machine for it. The
  app walks them through getting it: four models from three houses, each
  saying what it costs to fetch and what it costs in memory to run, with
  the one this machine should have marked as such. A download nobody agreed
  to is a download nobody wanted, so every figure is said before anything
  starts.

Speech is not part of that choice. Transcription is always local, always
Parakeet, and the speech model is 490 MB, which is a first-run download
nobody has to think about.

**This is built.** The first run is a setup screen, `frontend/src/screens/
Setup.svelte`. It downloads the speech model and a local language model side
by side, each once the person presses Download, and offers only the language
models this machine can hold, with what each costs to fetch and in memory.
The cloud and its key are chosen later in the settings, where the key goes
in the macOS keychain, except on a Mac that can hold no language model,
8 GB, whose setup offers a model in the cloud and its key in place of the
list. Both installers land under a part name and only move
a whole model into place, so a cancel leaves nothing rather than half of
something. See [APP.md](APP.md#the-first-run).

Two things about that list are worth writing down.

**A model is judged by memory, not by disk.** It runs from memory, so a
machine too small for one swaps, and a model that swaps takes minutes to
answer rather than seconds. Each entry says what it needs to run, and the
app reads what the machine has and says whether it fits, is tight, or is
too big. The settings never refuse one: a machine's memory can be read
wrong and it is not the app's place to decide, so they say what they
think before the download rather than after it. The first run offers only
the models that fit, because a new customer has nothing to judge by.

**What a model needs is worked out from how it attends, not from its
file.** It used to be the file and a quarter more, taken from the
eighteen gigabytes always quoted for Gemma 4 26B. That fit Gemma by the
luck of its design and nothing else. Applied to the models added later it
told a 16 GB Mac to install Ministral 3 8B and a 24 GB Mac to install
Qwen3 14B, each as the best for it, and neither fits.

The reason is the cache the context lives in. A layer that looks back
over the whole context keeps a key and a value for every token of it, so
its cache grows with the search. Most of Gemma 4's layers look back over
only the last 1024 tokens, so a longer search costs it almost nothing.
Qwen3 and Ministral have no such layers and pay for every token in every
layer. And every local search asks for at least 32 768 tokens of context,
because the room kept for the answer alone is more than the smallest
context, so this is never a small effect.

So each model in `engine/language.go` carries its shape, read off its
maker's `config.json`, and what it needs is the weights, plus the cache at
the context the first search asks for, plus the checkpoints llama-server
keeps of a window, plus llama.cpp's own working memory. llama-server runs
at log level 4, because its own default leaves the memory out, and from
there it says in the app's log what each of these took.

Measured on an M2 Max with Gemma 4 26B A4B and a search of the first half
hour, at 65 536 tokens of context:

| Part | Took | Worked out |
| --- | --- | --- |
| weights | the file, 13.4 GiB | the file |
| cache | 1 280 + 300 MiB | the same, to the MiB |
| checkpoints of the window | 144 + 200 + 200 MiB | 3 × 200 MiB |
| working memory | 415 + 153 + 1 MiB | 1 GiB, for models not measured |
| **together** | **16.1 GiB** | **16.6 GiB** |

The checkpoints are copies of the window in ordinary memory, so a
following ask that shares the start of the prompt does not read it all
again. llama-server makes one where a user message starts and two near the
end of the prompt, and a search sends one user message, so there are three
however long the episode. A checkpoint holds only what cannot be cut back
to an earlier point: the window, and the state of a recurrent layer, like
the 30 Gated DeltaNet layers of Qwen3.6 35B A3B. That state is the same
size however long the search, 63 MiB for Qwen3.6. A model with neither
keeps none.

macOS let the graphics side of that Mac use 25 559 MiB of its 32 768, and
the model took 15 750 of them. The first search is judged rather than the
longest, and a search of more than about an hour and a half asks for more
than that.

llama-server puts every layer on the graphics side, so a model that needs
more than the share macOS lets it have is too big, whatever the Mac has in
all. The app reads that share from Metal, `recommendedMaxWorkingSetSize`,
and takes the share measured here where Metal does not say, see
`ReadGraphicsWith` on `engine.Machine` and `graphics_darwin.go` in the app.
The longest search a local model may have keeps to the same share. The weights of Qwen3.6 35B A3B
alone are more than a 24 GB Mac's share.

What every Mac is offered, pinned by a test:

| Mac | Offered |
| --- | --- |
| 8 GB | nothing, the setup offers a model in the cloud and its key |
| 16 GB | Gemma 4 12B, tight |
| 18 and 24 GB | Gemma 4 12B |
| 32 GB and up | Gemma 4 26B A4B |

**Every model is pinned and comes from its own maker, or from llama.cpp's
own organisation where the maker publishes no GGUF.** Each address names
the commit its file was read off, never `main`, because a publisher can
replace a file under the same name. The sizes and the checksums are read
off the real files through the Hugging Face API rather than guessed,
which matters: the first one was guessed once and was a gigabyte out.
Nothing on the list is a stranger's quantisation of somebody's model, so
what is fetched is what its maker meant to release, and its licence is
between the customer and that maker. Where a maker publishes no GGUF, as
Alibaba does not for Qwen3.6, the one from llama.cpp's own organisation
on Hugging Face, `ggml-org`, converted from the maker's weights, is the
only other source taken. On top of the checksum the installer checks
that what arrived begins with `GGUF`, because a page saying no, saved
under a model's name, is the thing that gets past everything else.

**A model can be on trial.** Qwen3.6 35B A3B is on the list to be tried
against Gemma 4 26B A4B on real videos. It can be downloaded and chosen
in the settings like any other, and it is never the one a machine is
offered, so the table above holds until a test says it finds better
clips.

**Done: llama-server ships too.** A model is only half of the local way.
llama.cpp's server is what runs it, and for a while nothing shipped one, so
the app downloaded up to 14.4 GB and then said in small text that
llama-server had to be on the machine. A customer has no Homebrew and no
terminal. That was a wall.

Both halves are closed now. The app looks for llama-server the way it looks
for ffmpeg, the one beside the program and no other,
and it does not call itself ready on a machine with a model it cannot run.
And `scripts/build-llama.sh` builds one, from a pinned tag, which `make`
does once and puts in `bin/`, so the llama-server run every day is the one
that ships. llama.cpp is MIT and it is a child process like ffmpeg, so
there is no entitlement to ask for and no licence question to answer.

Two flags in that build are worth knowing about, because both were found
by reading the finished binary rather than by trusting the configure.
`BUILD_SHARED_LIBS` is on by default, which would leave five libraries
beside the program, each needing its own signature and its own search path
inside the bundle. And `LLAMA_OPENSSL` is on by default, which made the
first build name `libssl.so.3` and `libcrypto.so.3` from the machine that
built it. Both off, it is one file that names nothing but the system.

**Done: a download resumes.** A language model is
between five and fifteen gigabytes, and one that failed at nine tenths used
to start again from nothing. It carries on from the part file instead, with
a range request and the checksum fed the bytes already on disk.

**A download never grows past what the model weighs.** The size of every
model is known to the byte beside its checksum, and a download may go a
hundredth past it, never less than a megabyte, and no further. A server
that says the file is bigger is not read from, and one that goes on
sending is stopped and what it sent thrown away. The checksum would have
refused either, but only once all of it was on disk, and a server that
never stops would have filled the disk first. See `downloadRoom` in
`engine/speech.go`.

**A consequence worth having.** Because no model ships, we never
redistribute one. The app fetches a model from whoever published it, the way
`make models` does for the command line, so its licence is between the customer and Google
rather than something we have to carry.

### 3. ffmpeg: an LGPL build, without libx264, encoding through the system

This was the open question and the answer turned out to be smaller than it
looked.

**What is actually GPL.** Not ffmpeg. ffmpeg itself is LGPL. It becomes GPL
only when it is configured with `--enable-gpl`, and that flag is there to
allow GPL-licensed external encoders. In practice, for us, that is exactly
one thing: **libx264**. Everything else the engine asks for is outside it.
libass, which burns in the captions, is ISC licensed and does not force
anything.

So the whole problem is one encoder, and the encoder is the one part every
system already has:

| System | H.264 encoder to use instead |
| --- | --- |
| macOS | `h264_videotoolbox`, Apple's, hardware |
| Windows | `h264_mf`, or NVENC and QSV where they exist |
| Linux | VA-API, or openh264 |

On an M2 Max this is also **faster** than libx264, because it is the media
engine rather than the cores.

**This is built**, by `scripts/build-ffmpeg.sh`. `make` runs it the first
time, because it takes many minutes and its answer changes only when that
script does, and every build after it copies what it left beside the
programs. From then on the development build uses the ffmpeg a customer
will use rather than whatever Homebrew has installed. `make ffmpeg` builds
it again from scratch, for when the script has changed.

Run on Linux, which proves everything but the parts that are Apple's:

| Checked | Result |
| --- | --- |
| `ffmpeg -L` | GNU **Lesser** General Public License |
| libx264 | absent, which is what makes the first line true |
| Size | 24 MB, static, one file with nothing to chase |
| Captions | a real caption file and the bundled face burned in, 41042 pixels of ink |
| H.264 on Linux | **none at all** |

That last row is the open question from above, answered as fact rather than
guess. With no libx264 and nothing detected, an LGPL ffmpeg on Linux cannot
write H.264. macOS is fine, because `--enable-videotoolbox` builds Apple's
encoder in, and that is the one that ships first. Linux needs VA-API or
openh264 added before it can ship at all, and the app says so plainly now:
Preflight refuses with the encoders it looked for.

**What this leaves to do.** Ship that ffmpeg as a plain executable inside
the app bundle. Distributing an unmodified LGPL binary asks for two things: the
licence text travels with it, and the source is available to anyone who
asks. That is a file in the repository and a tarball on a download page. No
lawyer, no ambiguity, no judgement call about where one work ends and
another begins.

**What does not change.** The engine, the command line and the filter graph
all stay as they are. ffmpeg does four separate jobs for us and only one of
them is touched:

| Job | Where |
| --- | --- |
| Render a clip: seek, crop, scale, pad, audio fades, concat, burn in captions, encode | `engine/render.go` |
| Read the episode's shape, frame rate and colour tags | `engine/ffmpeg.go` |
| The grey stream the face finder reads | `engine/analysis.go` |
| Loudness readings for the transcript | `engine/audio.go` |

Only the last line of the render command changes: `-c:v libx264 -crf N`
becomes the system encoder and its own quality setting, because
`-crf` is an x264 idea and does not exist elsewhere. **This is done**, in
`engine/encode.go`. The encoder is chosen at render time from what this
ffmpeg actually has, macOS reaching for `h264_videotoolbox` and falling
back to `libx264`, with `--encoder` to name one instead. Preflight checks
that the chosen encoder exists rather than insisting on libx264.

The media engine can fail to encode: on CI's virtual Mac VideoToolbox
failed a render with -12912 now and then, and a real Mac after sleep
could do the same. A render whose encoder fails in its own words, a line
ffmpeg starts with the encoder's name, is rendered again from the start
with the next encoder in the order that this ffmpeg has. On the Mac that
is the same encoder on the processor, `-require_sw 1`, Apple's own
encoder in macOS, which is slower and just as free of x264, and knows
no quality, so it is asked for a bit rate as generous as the media
engine's quality, about 12 Mb/s for 1080 by 1920 at 30 frames a second,
and then
`libx264` where the ffmpeg has it. The next short tries the media engine
again, and the log keeps a warning with all ffmpeg said. HEVC for HDR
goes the same way. `nextEncoder` in `engine/encode.go`.

The media engine can also hang without a word: on CI's virtual Mac
VideoToolbox's encoder once made no frame for eight minutes. A render on
an encoder with another after it in the order that makes no frame for a
minute is stopped and goes on with the next one the same way, and the
log says so. The last encoder, `libx264` where there is one, is waited
for as long as it takes, since there is nothing to go on with.
`encoderStall` and `stallFor` in `engine/encode.go`.

An HDR episode makes an HDR short, HEVC in 10 bits, see HDR in
[VIDEO-PREVIEW.md](VIDEO-PREVIEW.md). On the Mac that is
`hevc_videotoolbox`, which the ffmpeg we ship has. Elsewhere it is
`libx265`, which is GPL like libx264, so an LGPL ffmpeg on Windows and
Linux says it cannot keep the episode HDR and makes no short. Which
system encoder takes its place there is open, with the H.264 one.

Windows and Linux are deliberately not in that table yet. Windows has
`h264_mf` and Linux has VA-API or openh264, and a guess written there would
render every short made on that system. They go in when those builds are
first made and looked at.

**Checked against ffmpeg's own configure**, release 7.1 and again for
8.1.3, 9.0.2 and 9.1, rather than taken on trust, because the whole
decision rests on it. All four say the same.

`EXTERNAL_LIBRARY_GPL_LIST` is the list of libraries whose use requires
`--enable-gpl`. In full: `avisynth`, `frei0r`, `libcdio`, `libdavs2`,
`libdvdnav`, `libdvdread`, `librubberband`, `libvidstab`, **`libx264`**,
`libx265`, `libxavs`, `libxavs2`, `libxvid`. **libass is not in it.** Its
filters ask only for libass itself: `ass_filter_deps="libass"` and
`subtitles_filter_deps="avformat avcodec libass"`.

Every filter the engine uses is outside the GPL set as well. Checked one by
one against `<name>_filter_deps` in configure: `crop`, `scale`, `pad`,
`afade`, `concat`, `subtitles`, `select`, `fps`, `format`, `setpts`,
`asetpts`, `atrim`, `aformat`, `setsar` and `showinfo`. A near miss worth knowing
about: `cropdetect` **is** GPL and `crop` is not, so a future filter picked
by name without checking is how this comes back. The GPL filters are things
like `delogo`, `eq`, `hqdn3d` and `nnedi`, none of which this engine wants.

**What it may read is cut down to what the app gives it.** The episode is
a file somebody else may have made, and ffmpeg is the part of the app that
reads it. The app hands ffmpeg a path and reads its answers from a pipe,
so `file` and `pipe` are the only ways in and out the build keeps:
`--disable-network`, `--disable-protocols --enable-protocol=file,pipe`.
And none of the formats that are lists of other files, `hls`, `dash`,
`concat`, `imf` and `webm_dash_manifest`, which is how a crafted video has
pulled somebody's own files into what they then publish. The `concat`
filter the engine uses is another thing and stays. `build-ffmpeg.sh`
reads the finished binary back and stops if anything else got in. And it
is kept at the newest release, unless a release changes what the app
relies on: 7.1 had been kept long after 8 and 9 came out without anybody
choosing to, and `scripts/upstream.sh` now says every week when it falls
behind. In December 2026 that is 9.1. It was held at 8.1.3 for a while,
because 9.0 drops the first packet of AAC after a seek whole, which the
macOS tests caught: the loudness measured from a jump no longer lined up
with the same loudness from the start, and a render's sound came up to
21 ms early against its picture after every cut. The engine now seeks a
fifth of a second early and cuts the sound by its timestamps, which lands
on the sample with 8.1 and 9.0 alike.

So one thing is settled and **one thing is still to look at**: whether
`h264_videotoolbox` at a generous quality is visibly worse than
`libx264 -crf`. The product rule is that the picture stays as close to the
original as possible, so this gets looked at on a real render rather than
assumed. The first real renders on the user's Mac, at `-q:v 73` for the default
`--crf 18`, showed blocks in the shadows, so the default asks for 85 now. A short is twenty to thirty seconds, so the bitrate can afford to
be generous. `ffmpeg -L` on the finished build stays the final word on the
licence.

**What this does not fix.** H.264 is covered by patents, and Shorts and
Reels both want H.264, so that does not go away in any version of this. But
using the system's own encoder puts us where every commercial video app on
the Mac already stands, rather than shipping somebody else's encoder inside
a paid product. That is the difference this decision makes. It is a smaller
surface, not a guarantee, and none of this is legal advice.

## Why not the alternatives

**Use Apple's AVFoundation and drop ffmpeg on macOS.** The most native
answer, the smallest download, the fastest encode. It also means writing all
four jobs again in Objective-C, including rasterising the captions with Core
Text instead of libass, at which point a short rendered on a Mac and the
same short rendered on Linux no longer match. It cannot be compiled or run
in a cloud session either, so every round of it would be blind. It is a
project, not a packaging step. The one benefit that matters, encoding with
Apple's encoder, is what the decision above already gets.

**Keep the GPL ffmpeg and ship it as a separate process.** No engineering at
all. It is also what a lawyer would need to look at, which is the thing to
avoid.

**Write the pieces ourselves.** Muxing an MP4 is doable. Rasterising the
captions is doable, because the engine already decides where every word
goes. Decoding an arbitrary podcast video is not, and writing an H.264
encoder is not. Anything built here still bottoms out at a decoder and an
encoder, which is exactly where the difficulty was.

## The words, because three of them get mixed up

**Bundle** is a noun on macOS, not a verb. `framefairy.app` is a folder that
Finder draws as one icon, holding `Contents/MacOS/`,
`Contents/Frameworks/` and `Contents/Info.plist`. It is not an archive and
nothing unpacks it. It **is** the application.

That collides with the other sense already in this repository, where Vite
bundles the interface into `cmd/framefairy-app/dist/app/`. So, one name per
thing: **bundle** here means the `.app`, and what Vite does is **building
the interface**. **Bundler** is a JavaScript word and is not used for
shipping at all.

**Installer** is a program that puts things where they belong. macOS has
two shapes of it and we want the lighter one:

- **`.dmg`**, a disk image, which is barely an installer. It mounts, shows
  the `.app` beside a shortcut to Applications, and the customer drags it
  across. That drag is the installation.
- **`.pkg`**, a real installer that runs scripts and asks for an
  administrator password. It is only needed to write outside the app's own
  folder, and we do not.

So we ship a `.dmg` holding one `.app`.

**Nothing is ever compiled on a customer's machine.** They have no
compiler. We build ffmpeg once, in advance, and the finished binary sits
inside the `.app` like any other file.

## What is where

| Stage | What exists | Where | Who does it |
| --- | --- | --- | --- |
| Source | the repository | GitHub | us |
| Build | `framefairy.app`, signed | a Mac or a CI runner | us, once per release |
| Download | `framefairy-1.0.dmg`, about 90 MB, notarised | a web page | the customer, one click |
| Install | `/Applications/framefairy.app` | their disk | they drag it |
| First run | the models arrive | their disk | the app, with consent |

| Piece | Who builds it | In the download | Ends up |
| --- | --- | --- | --- |
| The app, 19.5 MB, interface embedded | us, at build time | yes | `Contents/MacOS/` |
| sherpa-onnx and onnxruntime, 31 MB | k2-fsa, their release without speech synthesis, because the one in the Go module carries espeak-ng, which is GPL 3. We copy and sign again, see [THIRD_PARTY.md](THIRD_PARTY.md#the-speech-library-without-speech-synthesis) | yes | `Contents/Frameworks/` |
| ffmpeg and ffprobe, about 40 MB | us, once, in advance, static, no libx264 | yes | `Contents/MacOS/` |
| Licence notices | us, from `notices/`, see [THIRD_PARTY.md](THIRD_PARTY.md) | yes | built into the app and shown under **Help → Acknowledgements**, and beside ffmpeg and llama-server |
| The speech model, 490 MB | NVIDIA, we never touch it | no | `~/.framefairy/models/`, first run |
| A language model, 14.4 GB | Google, we never touch it | no | the same place, only if they choose local |
| `llama-server`, 15 MB | us, from llama.cpp, MIT | yes | `Contents/MacOS/`, beside ffmpeg |
| Settings and the episode list | the app | no | `~/Library/Application Support/` |
| An episode's work | the app | no | `<episode>.framefairy/`, beside the video |

## One build, used for development too

The rule is that what the user runs every day and what a customer runs should be
the same thing. Most of it now is, and what is left is exactly where
shipping bugs live:

| | `make run` today | what a customer runs | same? |
| --- | --- | --- | --- |
| Engine and interface | the same code | the same code | yes |
| ffmpeg | ours, LGPL, static, from `bin/` | ours, from `Contents/MacOS/` | yes |
| llama-server | ours, from `bin/` | ours, from `Contents/MacOS/` | yes |
| Which encoder | chosen from what that ffmpeg has | the same | yes |
| Which tool wins | the one beside the program, then `PATH` | the same | yes |
| The speech library | carried beside the program | from `Contents/Frameworks/` | nearly |
| Runs from | `bin/framefairy-app`, bare | `/Applications/framefairy.app` | **no** |
| `Info.plist` and privacy prompts | none, so none appear | present, so they appear | **no** |
| Signature | none | Developer ID, notarised | **no** |

Four of those rows became the same on purpose, in `engine/encode.go`,
`engine/tool/find.go`, `scripts/build-ffmpeg.sh` and `scripts/build-llama.sh`.
The encoder is chosen at render time from what the ffmpeg in hand actually
has, and a tool beside the program always beats the one on the search
path, so the day these land in the bundle they are the ones that run
without another change.

The three that are still different are what batch 5.2 is for: `make run`
building and launching the `.app` rather than a bare binary. The only thing
a customer would then have that the user does not is the signature.

So `make run` builds and launches the `.app` rather than a bare binary.
Then the daily loop exercises the bundled ffmpeg, the relocated libraries,
the `Info.plist` and the privacy prompts, and the only thing a customer has
that the user does not is the signature. A bug in any of it shows up on the day
it is made rather than on the day of a release.

## The blocker to clear first

The binary built today only runs on the machine that built it. sherpa-onnx
ships shared libraries, and its cgo directive writes the Go module cache
path into the executable as the place to find them:

```
RUNPATH  /root/go/pkg/mod/github.com/k2-fsa/sherpa-onnx-go-linux/v2@v2.0.4/lib/x86_64-unknown-linux-gnu
```

Nobody else has that folder, so the app dies before it draws anything.

**This is done**, by `framefairy-release carry-libs`, see `carry.go` in
`internal/appbuild`, and it runs on every build
rather than only when packaging, so what is run every day is what is
shipped. On Linux that needs `patchelf`, which the checks, the cloud setup
and CI now install.

**It was only ever done on Linux.** The macOS half did nothing, on every
macOS build there has been, and the check written to catch exactly that
passed every time. Both halves of the mistake are worth writing down.

The rewriting did nothing because there was nothing to rewrite. On macOS
these libraries already call themselves `@rpath/libsherpa-onnx-c-api.dylib`
and so does everything linking them, so no absolute path is recorded
anywhere and every `install_name_tool -change` was a no-op. The whole
question is the rpath, and cgo bakes one:

```
#cgo LDFLAGS: ... -Wl,-rpath,${SRCDIR}/lib/aarch64-apple-darwin
```

That is the module cache. The two rpaths `carry-libs` added,
`@executable_path` and `@executable_path/../Frameworks`, matched neither
the libraries' real folder, `bin/lib`, nor anything else. The program found
them through the cgo rpath, every time, on the only machine that has it.

And the check missed it because it asked `otool -L`, which lists what a
program needs, not where it looks. The module cache was in `LC_RPATH`,
which `otool -L` never prints. So the check answered no and meant nothing.

Now the rpath list includes the folder the libraries are really in, the
module cache rpath is deleted with `install_name_tool -delete_rpath`, and
the check resolves each `@rpath/` library against each rpath by hand and
fails if one cannot be found or if any rpath names the module cache. It is
the same check for the bundle, `carry-libs -verify`, so `bin/` and
`Frame Fairy.app` are held to one standard.

What it does, per system:

| System | What it needs |
| --- | --- |
| macOS | the `.dylib`s in `Contents/Frameworks`, and `install_name_tool` pointing at `@executable_path/../Frameworks` |
| Linux | the `.so`s beside the binary and the runpath set to `$ORIGIN` |
| Windows | the DLLs beside the `.exe`, which `carry-libs` already does |

It has never been noticed because everyone who has run the app also built
it.

## The tools we ship

**This is built**, as `.github/workflows/tools.yml`.

Two jobs on two different clocks, and keeping them apart is the point.
ffmpeg and llama-server take about half an hour between them and their
answer changes only when we change a build script or take a newer version.
A release that rebuilt them every time would pay that half hour for a
result identical to the last one, and could fail because one of the five
source servers it reaches was having a bad afternoon.

So they are built rarely, started by hand, and what comes out is kept:

| File | What it is |
| --- | --- |
| `framefairy-tools-<system>-<arch>.tar.gz` | ffmpeg, ffprobe, llama-server and their licence texts |
| `...tar.gz.sha256` | its checksum |
| `...manifest.txt` | what each binary is, readable without unpacking anything |
| `framefairy-tools-source.tar.gz` | the source they were built from, once, not per system |

`make tools-archive` makes the same thing on a machine that has already
built both, which is how it is tried before the workflow runs it.

### Why any of this is provable rather than claimed

The whole licence position rests on one sentence: the ffmpeg we ship is
LGPL because it was built without libx264. That is worth nothing unless the
file inside the app can be shown to be the file that was built that way.
Five separate things make that so, and none of them is our word for it.

**The build takes only the source it pins.** Every archive is checked
against its sha256 and every clone against its commit, ffmpeg and
llama.cpp included, both taken from git at the tag's own commit. A file
changed on a mirror or a tag moved stops the build. `scripts/pack-source.sh`
checks the same pins, so the source that travels with the app is provably
the source it was built from.

**The build refuses to produce a wrong answer.** `scripts/build-ffmpeg.sh`
reads the finished binary back and stops if the licence comes out GPL, if
libx264 got in, if libass did not, or if the binary names a library from
the machine that built it. `scripts/build-llama.sh` does the same last
check, and it is how two real leaks were found: an ffmpeg that named
Homebrew's libunibreak, and a llama-server that named the build machine's
OpenSSL.

**The manifest is read off the binaries.** The licence line comes from
`ffmpeg -L` and the configure line from `ffmpeg -buildconf`, both of which
ffmpeg keeps inside itself, so neither can drift from what was really
built the way a copied-out line would.

**Every binary carries a sha256**, and `scripts/verify-tools.sh` compares
the copy inside a built app against the manifest. That is the step that
ties "we build our own ffmpeg" to the file a customer runs.

**GitHub signs each archive** with a build attestation, recording that this
exact file came out of this workflow, from this commit, on a runner nobody
had a shell on. Anyone can check it:

```
gh attestation verify framefairy-tools-macos-arm64.tar.gz --repo timmrkz/framefairy
```

And the LGPL obligation itself, that the source be available: the source
archive holds the upstream releases at the pinned versions and the scripts
that configured them, on the same release page as the binary.

## The icon

One file: `build/icon.png`, square, 1024 by 1024, with transparency. That
is the only thing anybody ever changes. `scripts/make-icon.sh` turns it
into the `.icns` the bundle carries, with `sips` and `iconutil`, which are
on every Mac. The `.icns` is build output and is not in the repository.

An `.icns` is not an image. It is a container holding the same artwork at
ten sizes, from 16 to 1024, and macOS picks which one the Dock, Finder,
Spotlight and the switcher each get. Drawing one size and letting the
system scale it is a different and worse thing.

**The grid, which decides whether it looks right beside the system's own.**
A macOS app icon's rounded square fills about 824 of the 1024, centred, and
the rest is left for the shadow the system draws. An icon that fills its
square comes out visibly larger than every icon next to it in the Dock.
`build/icon.png` is on that grid.

**Looked at rather than guessed.** It was an open question whether macOS 26,
which changed how icons are built and drawn, masks a legacy `.icns` into its
own shape. If it did, an icon on the grid would come out small inside that
mask and the full-bleed one would be the right input. It does not: in the
Dock on macOS 26.6.2 the icon keeps its own shape and stands exactly as tall
as Finder, Terminal and Chrome beside it. So the grid is right and there is
nothing here to decide again.

**The artwork is flat and stays flat.** In the Dock on macOS 26 the icon
has a bright rim along its top edge and shades off towards the bottom, so
it reads as a lit object. None of that is in the file. Measured against the
same screenshot: the purple we ship is `148, 33, 146` everywhere, and what
the Dock draws runs from a two-pixel rim at about twice that brightness,
down through the body, to 57% of it at the bottom. macOS renders the icon
as a material with a light above it, and the Dock adds its own shadow.

So an icon that looks flat next to the Dock is not a mistake to correct.
That depth belongs to macOS. Everywhere else the icon goes, Windows, Linux,
a download page, it is the flat artwork, and depth there has to be drawn.

`build/icon-full-bleed.png` stays, and not for that question. It is the same
artwork filling the whole square, which is what Windows and a web favicon
want, because neither insets the way macOS does. Windows takes a `.ico` and
Linux takes loose PNGs, both from that master, when those builds are first
made.

## Who builds the disk image

**The release job runs on a tag, on a macOS runner**, and downloads the
tools archive rather than building it. In order:

| Step | What happens |
| --- | --- |
| 1 | Build the interface, then the Go binary for arm64. One architecture, no `lipo`, see the first decision above |
| 2 | Assemble `framefairy.app`: `Info.plist`, the icon, the speech libraries into `Contents/Frameworks/` with their paths fixed, ffmpeg, ffprobe and llama-server into `Contents/MacOS/`, and their licence texts into `Contents/Resources/`, because codesign takes anything in `Contents/MacOS/` for code and an app with a text file there goes out unsigned |
| 3 | Sign inside-out with the Developer ID: every library, then the three bundled programs, then the app, with the hardened runtime |
| 4 | Make the `.dmg`, the `.app` beside a shortcut to Applications |
| 5 | Send it to Apple to notarise, wait, and staple the ticket to it |
| 6 | Attach the `.dmg` to the GitHub release |

Only step 5 needs anything secret, and only steps 3 and 5 need the Apple
Developer account. Everything up to step 2 runs on any machine, which means
the `.app` can be built and opened long before there is a certificate to
sign it with. That is what makes it possible to start now.

## How the building works

Wails v3 packages from a `build/` folder of per-platform Taskfiles, driven
by the `wails3` command. We have none of it: no `build/`, no `Taskfile.yml`,
and `make` calls `go build` directly. The templates in Wails v3
cover an `.app` bundle and, if it were wanted, a universal
binary for macOS, an NSIS installer for Windows, and AppImage plus deb and
rpm for Linux, and there is notarisation support in the toolchain. Adopting that layout is the
cheap path, with one edit: their Windows task sets `CGO_ENABLED=0` and
sherpa-onnx needs 1.

**Cross-compiling is not possible.** cgo rules it out, through sherpa-onnx,
through `chrome_darwin.go` linking Cocoa, and through Wails itself. Every
platform needs its own machine, and macOS signing and notarising need a Mac
anyway. CI has runners for all three.

One thing each platform wants that is easy to forget:

- **macOS**: signing is inside-out. Every nested binary is signed first,
  each dylib and each bundled program, and the app around them last. See
  below.
- **Linux**: build against an old glibc, in a container or on the oldest
  supported Ubuntu, or the binary fails on anything older than the machine
  it was built on.

## Signing on macOS, and what entitlements are

An entitlement is a key and a value baked into the code signature. It is
not a file the app reads. The system enforces it and changing one means
signing again.

Two things share the word and only one of them is ours:

- **App Sandbox** confines an app to a container. It is required for the
  Mac App Store, and we are not going there.
- **The hardened runtime** is required for notarisation. This one is ours.

The part worth understanding: under the hardened runtime an entitlement is
mostly permission to **switch a protection back off**, not permission to do
something. Apple turns a set of defences on and each entitlement is an
exception that has to be justified.

| Protection | What it stops | What we need |
| --- | --- | --- |
| Library validation | loading a library signed by another team | nothing. We sign the speech libraries ourselves, which notarisation needs anyway |
| Unsigned executable memory, and JIT | memory that is writable and executable at once | nothing. Neither the app nor ffmpeg does it |
| `DYLD_*` variables | they are ignored | nothing. We do not use them |

**Starting another program is not one of the things it restricts.** A child
process is its own process with its own signature, so running our own
ffmpeg needs no entitlement, and neither does running `llama-server`,
whether it is the one we ship beside ffmpeg or one the customer already had.

### What building our own ffmpeg really costs

- **It is signed with our Developer ID**, before the app around it, and
  notarised with everything else. Mechanical.
- **It is built statically**, and this is the part that matters. A dynamic
  ffmpeg with libass drags in freetype, fribidi and harfbuzz as separate
  libraries. Each one then needs signing, and each one needs its search
  path pointed inside the bundle, which is the sherpa-onnx problem above
  four more times over. A static ffmpeg is one file with nothing to chase.

  Static is right on the licence side too. The ffmpeg command and the
  libraries inside it are one LGPL program, we ship it unmodified and we
  publish the source we built it from, which is the obligation we already
  took on. It would only get complicated if LGPL code were linked into
  **our** binary, and it is not. ffmpeg stays a separate process.
- **No entitlement.**

### What does bite, and it is not an entitlement

macOS privacy prompts. Episodes live in the customer's Desktop, Documents or
Downloads. A file chosen through the open dialog is granted implicitly, but
the app remembers the path and reads it again on the next launch, and that
is the moment macOS asks. The words in that prompt come from purpose
strings in `Info.plist`, `NSDocumentsFolderUsageDescription` and its
siblings for Desktop, Downloads and removable volumes. Leave them out and
somebody who has just paid for the app gets a blank-sounding prompt about
it.

The microphone is the one place a prompt does need an entitlement. Under
the hardened runtime an app that opens the microphone needs
`com.apple.security.device.audio-input` as well as
`NSMicrophoneUsageDescription`, or macOS hands it silence without asking.
Dictate on Report a Problem records, plan row 2.189, so the signing step
adds it: `framefairy-release harden` signs every build to update to with
the Developer ID, the hardened runtime and `build/entitlements.plist`,
see The Developer ID in [UPDATES.md](UPDATES.md). A build made with
`make` keeps its ad hoc signature, with no hardened runtime, and needs
nothing.

## Still open

- **Updates.** A paid desktop app needs a way to update itself, and that
  touches signing on every platform. The research, and the decisions it
  leaves open, are in [UPDATES.md](UPDATES.md). Nothing is decided.
- **Signing costs.** Apple's Developer Program is 99 dollars a year. Windows
  code signing needs a certificate whose key lives on hardware or in a cloud
  signing service, so it is a subscription rather than a one-off.
- **Whether a customer build records training data**, and whether that is a
  setting. Phase 5.7.
- **WebKit's own settings.** The app reaches three settings of WebKit that
  are not Apple's public API, all in `cmd/framefairy-app/refresh_darwin.go`:
  `_features` with `_setEnabled:forFeature:`, which lets the page update at
  the screen's own rate, `_setWindowOcclusionDetectionEnabled:`, which
  keeps a covered app drawn, and the web view's `drawsBackground`, which
  stops it painting white behind the page. Each is asked for by name, and the log
  says when a WebKit no longer has it. That is fine for a build signed and
  notarised outside the App Store. The App Store refuses an app that calls
  WebKit's own API.
- **The licence key.** Last of all, as it always was.
