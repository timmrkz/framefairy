# Installing what framefairy needs

The command line and the app need the same tools and models. They only need
installing once per machine, and wiping the repository does not remove them.

On macOS, `make` does all of this page by itself, and `make check` shows
what is still missing. The models are not on it at all any more: the app
fetches the speech model and the language model on its first run, the way a
customer gets them, and `make models` is left for the command line, which
has nowhere to ask. The steps below are the same work by hand, for
every system.

## 1. A C compiler and Go

The speech recogniser is a native library, so building needs a C compiler
next to Go 1.27 or newer. The command line, the app and the training tool
share one module and one Go version.

That library travels with the program rather than being found in the Go
module cache, which exists on no machine but the one that built it. Doing
that needs `patchelf` on Linux. macOS uses `install_name_tool`, which comes
with the command line tools, and Windows keeps the DLLs beside the program
and needs no rewriting.

| System | Commands |
| --- | --- |
| macOS | `xcode-select --install` and `brew install go` |
| Windows | `winget install GoLang.Go` and `winget install MSYS2.MSYS2`, then in the MSYS2 UCRT64 shell `pacman -S mingw-w64-ucrt-x86_64-gcc` and add `C:\msys64\ucrt64\bin` to PATH |
| Debian, Ubuntu | `sudo apt install build-essential patchelf`, and Go 1.27 from go.dev, since the distribution's Go is older |

## 2. ffmpeg, with libass and an H.264 encoder

`framefairy` checks both at startup, before anything is spent.

`make` builds one for you, from source, and puts it in `bin/` beside the
programs, which is the only place they take it from: never the search
path. It is built without libx264, which would make it GPL, and encodes
through the system's own encoder instead, VideoToolbox. That is the one a
customer gets, so it is the one worth running. `make ffmpeg` builds it again
from scratch, and a build that fails stops `make`. Why it is built this way
is in [PACKAGING.md](PACKAGING.md). The programs run it only once it is
checked to be the file whose SHA-256 `make` built into them.

Any other ffmpeg works on the command line too, named with `--ffmpeg PATH`
or `FRAMEFAIRY_FFMPEG`, as long as it has libass and one of the H.264
encoders `h264_videotoolbox`, `libx264`, `h264_vaapi` or `libopenh264`. An
ffmpeg with libx264 is fine to run on your own machine, it is only not one
we may ship. The app takes no other.

**macOS.** Homebrew's default `ffmpeg` is a slim build without libass.
`ffmpeg-full` has it and installs beside the slim one:
`--ffmpeg /opt/homebrew/opt/ffmpeg-full/bin/ffmpeg`.

**Windows.** `winget install Gyan.FFmpeg`

**Debian, Ubuntu.** `sudo apt install ffmpeg`. Fedora's own `ffmpeg-free`
leaves out libx264, so use the RPM Fusion package there.

## 3. The speech model

NVIDIA's Parakeet TDT 0.6B v3, a download of 670 MB.
It covers 25 European languages, German and English among them.

```
curl -fL --fail-early --create-dirs --remote-name-all \
  --output-dir ~/.framefairy/models/sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8 \
  "https://huggingface.co/csukuangfj/sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8/resolve/2bda32ec70b097a55adaa07d9a7173915b43cc78/{joiner.int8.onnx,decoder.int8.onnx,encoder.int8.onnx,tokens.txt}"
```

That is the folder where the tool looks by default. The address names one
revision, so its files never change, and they are the ones the app
downloads. Put it elsewhere and pass `--asr-model DIR`,
or set `FRAMEFAIRY_ASR_MODEL`.

## 4. llama.cpp and a language model

The moments are chosen by a language model running on your machine through
llama.cpp's `llama-server`.

`make` builds one for you, from source, and puts it in `bin/` beside the
programs, the only place they take it from. That is the one a customer
gets, so it is the one worth running. `make llama` builds it again from
scratch.

If you would rather use one you already have, name it with
`--llm-server PATH` on the command line, or `FRAMEFAIRY_LLAMA_SERVER`.

| System | If you want your own instead |
| --- | --- |
| macOS | `brew install llama.cpp` |
| Windows | `winget install llama.cpp` |
| Linux | a prebuilt `llama-server` from https://github.com/ggml-org/llama.cpp/releases, on PATH |

The tested model is Google's Gemma 4 26B A4B in its official 4-bit version,
a 14.4 GB download that needs about 18 GB of free memory while it runs:

```
mkdir -p ~/.framefairy/models
curl -L -o ~/.framefairy/models/gemma-4-26B_q4_0-it.gguf \
  https://huggingface.co/google/gemma-4-26B-A4B-it-qat-q4_0-gguf/resolve/d1c082be9cf3c8a514acf63b8761f4b41935842e/gemma-4-26B_q4_0-it.gguf
```

The tool uses the only `.gguf` file in `~/.framefairy/models`. With several,
choose one with `--llm-model FILE`. Any model llama.cpp can run works, so a
machine with less memory can use a smaller Gemma 4 from Google's collection
at https://huggingface.co/collections/google/gemma-4-qat-q4-0, at some cost in
the quality of the choices.

The Claude API remains available with `--planner api`, see step 6.

## 5. For the app only

The app needs the system web view, which macOS and Windows already
have. Linux needs the development packages for it:

```
sudo apt install libgtk-4-dev libwebkitgtk-6.0-dev gstreamer1.0-libav gstreamer1.0-plugins-good
```

Building the app also needs Node.js, for its interface:

| System | Commands |
| --- | --- |
| macOS | `brew install node` |
| Windows | `winget install OpenJS.NodeJS.LTS` |
| Debian, Ubuntu | `sudo apt install nodejs npm` |

## 6. The API key, only for the API planner

A model in the cloud is Anthropic's or OpenAI's, and each has its own key.
On macOS, paste it into the app's settings, under **Finding clips**, which
keeps it in the keychain in an item only Frame Fairy may read. Do not add it
with the `security` command: an item made that way can be read by anything
that runs the same command, without being asked. The app moves a key it
finds kept that way into an item of its own the first time it uses it, and
removes the old one.

`ANTHROPIC_API_KEY` and `OPENAI_API_KEY` work on every system. The command
line reads them first, which is how it is given a key. The app reads a key
saved in its settings first, and the variables only when none is saved. On Windows and
Linux they are currently the only option. Get an
Anthropic key from the Claude Platform at platform.claude.com under
Settings, then API keys, and an OpenAI key at platform.openai.com under API
keys. The app asks for the key of the model it is set to and keeps each in
the keychain for you.

## 7. Before the first build

Once, after unpacking or after a dependency changed, let Go resolve the
modules and write `go.sum`:

```
go mod tidy
```

The first build of either program downloads the speech library for your system into Go's
module cache.

The build needs Go's C support switched on. Go switches it off by itself when
it finds no C compiler, and the build then fails with "build constraints
exclude all Go files" for a `sherpa-onnx-go` package. Check with
`go env CGO_ENABLED`, which must print `1`. If it prints `0`, install the
compiler from step 1, or clear a saved setting with `go env -u CGO_ENABLED`,
or put `CGO_ENABLED=1` in front of the build command once.

The same shows up in an editor on its own. VS Code's Go extension runs the
language server with its own environment, so it can have C support off while
your terminal has it on. `asr.go` is then full of red, every `sherpa` name is
unknown, and `make` in the terminal works. The repository carries
`.vscode/settings.json` with `CGO_ENABLED=1` for that reason. After pulling
it, run "Go: Restart Language Server" from the command palette.

- **macOS and Linux:** a built program loads the library from that cache, so
  it keeps working when you move it, for instance with
  `sudo mv framefairy /usr/local/bin/`. Running `go clean -modcache` breaks it
  until you build again.
- **Windows:** copy `onnxruntime.dll`, `sherpa-onnx-c-api.dll` and
  `sherpa-onnx-cxx-api.dll` from
  `%USERPROFILE%\go\pkg\mod\github.com\k2-fsa\sherpa-onnx-go-windows\v2@v2.0.4\lib\x86_64-pc-windows-gnu`
  next to the `.exe` you built.

Because of the native library, each platform is built on that platform, or
in CI with one machine per platform. Bundling the library and the model with
the app belongs to the packaging step later.
