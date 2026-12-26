# Third-party notices

Frame Fairy is made with other people's work: Go and the modules compiled
into the app, the packages its interface is built from, the speech runtime,
ffmpeg and llama-server with the libraries inside them, the caption fonts,
code taken into the engine by hand, and the models the app fetches. Almost
all of it may be used in a paid product on one condition, that its
copyright notice and licence text go with every copy. A link is not that:
the text itself goes.

## Where the notices are

In two places, by who knows them. Each notice names the piece of work,
its version, its licence, where it comes from, where it is in Frame Fairy
and anything the licence asks to be said besides its text, and the texts
go with it. The app has both built in and shows them together under
**Help → Acknowledgements**, which is where apps keep them.

- **The Go modules and the interface's packages** are written by the
  build, into `cmd/framefairy-app/dist/licences.json`, and never kept in
  the repository. Their list, versions and texts change with every
  Dependabot update, and only the build knows them for certain, so the
  build writes them each time, from what it really compiles and bundles.
- **Everything else** is in `notices/`: `notices/notices.json` and
  `notices/texts/`. These are pieces whose versions are pinned by hand and
  move only in a pull request that builds them anyway.

The one thing only a person can decide is which licences a paid app may
ship. That list is `allowed` in `notices/licence/licence.go`, and the
build stops on any module or package under another, or under a licence
it cannot tell from its text. A licence is added there only after reading
it, never to get a build through.

Before, the list, versions and texts of the modules and packages were
a copy in `notices/`, and every Dependabot update made it stale:

![Before: Dependabot moves a version, the committed copy still names the old one, CI goes red, and a session builds ffmpeg and llama-server to write a new copy](images/notices-before.svg)

Now the build reads them and checks them against the allowed licences,
which are all that is committed:

![Now: make reads the modules and packages the app is built from and each one's licence file, checks it against the allowed licences, and writes the notices beside the app. Only a licence not on the list stops the build](images/notices-after.svg)

| Part | What |
| --- | --- |
| The app | Go, the Go modules compiled into the app, and pigo and pico, whose face detector and face data the engine carries |
| The app's interface | the npm packages in the interface bundle |
| Speech recognition | the sherpa-onnx Go bindings and ONNX Runtime with its own third-party notices |
| ffmpeg | ffmpeg, FreeType, FriBidi, HarfBuzz and libass |
| llama-server | llama.cpp and the eight small libraries inside the server |
| Caption fonts | Inter, Anton and Archivo Black, under the SIL Open Font Licence |
| The app, hyphenation | the hyph-utf8 hyphenation patterns of 20 languages, each under the licence its own header offers that a paid app may ship |
| Fetched by the app | the speech model, credited as CC BY 4.0 asks, and the language models |

## How they are made, and kept complete

Every build of the app writes the notices of its modules and packages with
`notices/gen -built`, after the interface and before the app:

- `go list -deps` of `framefairy-app`, `framefairy` and
  `framefairy-frames` for the system it builds for, and each module's own
  licence file from the module cache. Where `go.mod` replaces a module, the
  replacement's version and text are the ones taken.
- `cmd/framefairy-app/dist/packages.json`, which the interface build
  writes, see `frontend/vite.config.ts`: the folder of every package the
  bundle took code from, and each package's version and licence from that
  folder. A copy a package carries in its own `node_modules` is noticed as
  itself.

Nothing in `notices/` is written by hand except `notices/kept/`, the two
notices no module brings: pigo and pico. `make notices` writes the rest
with `notices/gen`, from what the programs are really built from:

- the Go toolchain, at the version `go.mod` pins
- the source trees in `.build/` that `make` builds ffmpeg and llama-server
  from, at the versions their build scripts pin
- the hyphenation patterns in `engine/hyphenation/`, from the metadata at
  the top of each file: its language, version and source, and the first of
  the licences it is offered under that a paid app may ship, MIT before
  BSD before the LPPL and the MPL. Its text is the top of the file, with
  the full licence from the SPDX licence list where the file only names
  it. Terms a file writes out itself, which no tool can name, count only
  once two readings, one of them independent, found they allow a paid
  app, kept by their SHA-256 in `notices/gen`, so
  a changed text is refused until it is read again. The GPL, the LGPL and
  no licence at all are refused
- the few texts nothing on disk holds, fetched from their makers: ONNX
  Runtime's licence and third-party notices at the version the speech
  library carries, and the texts of CC BY 4.0 and Apache 2.0 from the
  SPDX licence list

It refuses what it cannot place, a package with no licence file or a
licence it cannot name, rather than write a notice that says less than the
licence asks.

It writes everything at the end, so a step that fails leaves `notices/`
as it was.

These checks keep both complete:

- The build of the app stops when a module or a package is under a
  licence that is not allowed, or one it cannot tell, and says which file
  to read. It also stops when the Wails runtime in the interface is not
  the version of the Wails module, since its notice is that module's text.
- `TestEveryModuleTheProgramsCompileMayShip` does the same for every
  module the programs compile on macOS, Linux and Windows, since a build
  only sees its own system.
- `TestTheToolsNoticesAreForTheVersionsBuilt` fails when ffmpeg, one of its
  four libraries or llama.cpp is pinned to another version than its notice.
- `TestEveryHyphenationFileHasANotice` fails when a pattern file is in
  `engine/hyphenation/` without a notice, or a notice is left for one that
  is gone.

## Shipped beside the program: ffmpeg and llama-server

Two programs travel with `framefairy` rather than inside it. Both are
separate processes, started and stopped like any other, and nothing from
either is compiled into the `framefairy` binary. We build both ourselves,
from source, so what ships is a build we can describe rather than one
somebody else made.

**ffmpeg and ffprobe**, LGPL 2.1, https://ffmpeg.org

ffmpeg is LGPL until it is configured with `--enable-gpl`, and that flag
exists to allow GPL-licensed external encoders. The only one anybody wants
is libx264, and ours is built without it: the H.264 encoder comes from the
system instead, `h264_videotoolbox` on macOS. The build refuses to finish
if the result comes out GPL or if libx264 got in, and the finished binary
reports both facts about itself:

```
ffmpeg -L          the licence
ffmpeg -buildconf  the configure line it was built with
```

Shipping an unmodified LGPL binary asks for two things and we do both. The
licence text travels with it, as `LICENSE-ffmpeg.txt`, together with the
notices of the four libraries built into it. And the source it
was built from is published as `framefairy-tools-source.tar.gz` on the same
release as the binary, holding the upstream archives at the pinned versions,
each checked against the sha256 or the commit the build pins, and the
script that configured them.

It is built by `scripts/build-ffmpeg.sh`, which also carries the versions
of the four libraries inside it: freetype, fribidi, harfbuzz and libass.
libass is ISC and is not in ffmpeg's GPL list, which is checked against
ffmpeg's own configure in [PACKAGING.md](PACKAGING.md).

**llama-server**, MIT, https://github.com/ggml-org/llama.cpp

What runs a language model on the user's own machine. MIT asks for its
notice to travel with every copy, and it does, as `LICENSE-llama.cpp`,
together with the notices of the eight small libraries llama.cpp builds
into the server. It
is built by `scripts/build-llama.sh` from a pinned tag, without OpenSSL and
without the web interface, neither of which we use.

**How a copy is checked.** Every release of these carries a manifest with
the sha256 of each binary, and `scripts/verify-tools.sh` compares the copy
inside a built app against it. Each archive is also signed by GitHub with a
build attestation, so anyone can check where it came from without taking
our word for it:

```
gh attestation verify <the archive> --repo timmrkz/framefairy
```

## Not included: the models

No speech model and no language model ships. The app fetches them from
whoever published them, on its first run and with consent, so their
licences are between the user and their makers. They are credited under
**Acknowledgements** all the same, and the speech model with what CC BY 4.0 asks
for: its maker, its licence and what was changed, which is that the
sherpa-onnx project converted it to ONNX and quantised it to int8.

## The speech library, without speech synthesis

The sherpa-onnx libraries as published in the Go modules,
`sherpa-onnx-go-macos`, `-linux` and `-windows`, have espeak-ng compiled
into them, for speech synthesis. espeak-ng is GPL 3, and a licence applies
to what is shipped, not to what is called, so a GPL 3 library inside a
closed, paid app is what that licence does not allow, even though Frame
Fairy never synthesises speech.

sherpa-onnx publishes every release a second time without speech
synthesis, the `-no-tts` archives, and that is what travels beside the app.
`framefairy-release carry-libs` fetches it, pinned by sha256, refuses a
library that still carries espeak-ng, and puts it
into `bin/lib`, from where `make app` takes it into the bundle, which checks
once more. The program is still built against the module's libraries.
That works because in the release without synthesis every synthesis
function is still there and only says "TTS is not enabled": both libraries
export the same functions, compared one by one, and the Go module calls
nothing the one we ship lacks. A German and an English recording were
transcribed through it word for word.

What it is built from besides sherpa-onnx is under **Speech recognition**
in Acknowledgements: kaldi-native-fbank, kaldi-decoder, kaldi-hmm-gmm,
kaldi_native_io, kaldifst, OpenFst, simple-sentencepiece, KISS FFT,
utf8proc, hclust-cpp with fastcluster, JSON for Modern C++ and Eigen, which
is MPL 2.0 and says where its source is.

Pinned for Apple silicon and for Linux on x86. Windows has no pin yet and
carries the module's libraries, which is fine for running and not for
shipping.
