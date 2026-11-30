package appbuild

// toolchain says what this machine has for building and running
// framefairy, and how to get what is missing. It changes nothing. make
// runs it before every build for what building needs, after make deps
// installed what it could, and after the build for what running needs.
// make check runs it with -all. It was scripts/check.sh, and moved here so
// the rule of what a build needs is Go with a test.
//
// Go is said, not checked: the Go that runs this is the Go make builds
// with, since make runs it with go run, and a Go older than go.mod asks
// for never gets this far.

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// machine is what toolchain asks of the computer it runs on, so a test
// can be any computer.
type machine struct {
	goos string
	// goVersion is the Go this runs with, runtime.Version().
	goVersion string
	// has gives the path of a program on the search path, empty when it is
	// not there.
	has func(name string) string
	// output runs a program and gives what it wrote, or an error when it
	// failed or is not there.
	output func(name string, args ...string) (string, error)
	// exists says whether a file is there, and runs whether it is a
	// program that may run.
	exists, runs func(path string) bool
	// glob is filepath.Glob.
	glob func(pattern string) []string
	// env is os.Getenv.
	env func(name string) string
	// home is the person's home folder, where the app keeps its models,
	// and exe what a program's name ends in, .exe on Windows.
	home, exe string
}

// thisMachine is the computer this runs on.
func thisMachine(goos string) machine {
	home, _ := os.UserHomeDir()
	exe := ""
	if goos == "windows" {
		exe = ".exe"
	}
	return machine{
		home:      home,
		exe:       exe,
		goos:      goos,
		goVersion: runtime.Version(),
		has: func(name string) string {
			p, err := exec.LookPath(name)
			if err != nil {
				return ""
			}
			return p
		},
		output: func(name string, args ...string) (string, error) {
			out, err := exec.Command(name, args...).Output()
			return strings.TrimSpace(string(out)), err
		},
		exists: func(path string) bool {
			_, err := os.Stat(path)
			return err == nil
		},
		runs: func(path string) bool {
			fi, err := os.Stat(path)
			// Windows keeps no mode that says a file runs: its name does.
			return err == nil && fi.Mode().IsRegular() && (exe != "" || fi.Mode()&0o111 != 0)
		},
		glob: func(pattern string) []string {
			m, _ := filepath.Glob(pattern)
			return m
		},
		env: os.Getenv,
	}
}

// tool is one thing found on the machine, or missing from it.
type tool struct {
	// what is the thing, as said to the person building.
	what string
	ok   bool
	// fix is how to get it.
	fix string
}

// hint is the fix for the system the machine runs.
func (m machine) hint(mac, linux, other string) string {
	switch m.goos {
	case "darwin":
		return mac
	case "linux":
		return linux
	default:
		return other
	}
}

// building finds what a build needs on m, in the order it is said.
func building(m machine) []tool {
	tools := []tool{{what: "Go " + strings.TrimPrefix(m.goVersion, "go"), ok: true}}
	cc, _ := m.output("go", "env", "CC")
	if cc == "" {
		cc = "cc"
	}
	if m.has(cc) != "" {
		tools = append(tools, tool{what: "C compiler (" + cc + ")", ok: true})
	} else {
		tools = append(tools, tool{what: "a C compiler", fix: m.hint("xcode-select --install", "sudo apt install build-essential", "MSYS2 with gcc, see docs/INSTALL.md")})
	}
	tools = append(tools, tool{what: "Node.js, for the app's interface", ok: m.has("npm") != "",
		fix: m.hint("brew install node", "sudo apt install nodejs npm", "winget install OpenJS.NodeJS.LTS")})
	if m.goos == "linux" {
		if _, err := m.output("pkg-config", "--exists", "gtk4", "webkitgtk-6.0"); err != nil {
			tools = append(tools, tool{what: "GTK 4 and WebKitGTK 6, for the app",
				fix: "sudo apt install libgtk-4-dev libwebkitgtk-6.0-dev gstreamer1.0-libav gstreamer1.0-plugins-good"})
		}
		// The speech library travels with the program rather than being
		// found in the Go module cache. On Linux that needs patchelf, on
		// macOS install_name_tool comes with the command line tools.
		tools = append(tools, tool{what: "patchelf, to carry the speech library with the program", ok: m.has("patchelf") != "",
			fix: "sudo apt install patchelf"})
	}
	return tools
}

// besideOrPath is a program beside the programs make builds, or on the
// search path, in the order the programs look, and whose it is: which
// one made a clip is a thing worth knowing.
func besideOrPath(m machine, name string) (path, whose string) {
	beside := m.env("FRAMEFAIRY_BIN")
	if beside == "" {
		beside = "bin"
	}
	if p := filepath.Join(beside, name+m.exe); m.runs(p) {
		return p, "ours, from make"
	}
	return m.has(name), "on the search path"
}

// running finds what running the programs needs on m.
func running(m machine) []tool {
	var tools []tool
	if ff, whose := besideOrPath(m, "ffmpeg"); ff != "" {
		// libass draws the captions. H.264 is not asked of the build:
		// ours has no encoder of its own and reaches for the system's,
		// which is h264_videotoolbox on macOS.
		filters, _ := m.output(ff, "-hide_banner", "-filters")
		tools = append(tools, tool{what: "ffmpeg with libass (" + whose + ")", ok: strings.Contains(filters, " ass "),
			fix: m.hint("make", "see docs/INSTALL.md, step 2", "see docs/INSTALL.md, step 2")})
		encoders, _ := m.output(ff, "-hide_banner", "-encoders")
		if !containsAny(encoders, "h264_videotoolbox", "libx264", "h264_vaapi", "libopenh264") {
			tools = append(tools, tool{what: "an H.264 encoder in that ffmpeg",
				fix: "on macOS h264_videotoolbox comes with the system. On Linux an LGPL build has none yet, see docs/PACKAGING.md"})
		}
	} else {
		tools = append(tools, tool{what: "ffmpeg", fix: m.hint("make", "sudo apt install ffmpeg", "winget install Gyan.FFmpeg")})
	}
	// A local model is only half of the local way: this is what runs it.
	if ls, whose := besideOrPath(m, "llama-server"); ls != "" {
		tools = append(tools, tool{what: "llama-server (" + whose + ")", ok: true})
	} else {
		tools = append(tools, tool{what: "llama-server, which runs a local model",
			fix: m.hint("make", "make llama, see docs/INSTALL.md", "winget install llama.cpp")})
	}
	// The models are the app's to fetch, on its first run, the way a
	// customer gets them. make models is still there for the command line,
	// which has no window to ask in.
	models := filepath.Join(m.home, ".framefairy", "models")
	asr := m.env("FRAMEFAIRY_ASR_MODEL")
	if asr == "" {
		asr = filepath.Join(models, "sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8")
	}
	tools = append(tools, tool{what: "speech model in " + asr, ok: m.exists(filepath.Join(asr, "tokens.txt")),
		fix: "the app fetches it on its first run. For the command line: make models"})
	tools = append(tools, tool{what: "a language model in " + models, ok: len(m.glob(filepath.Join(models, "*.gguf"))) > 0,
		fix: "the app fetches one on its first run, or use an Anthropic API key instead"})
	return tools
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// report writes what was found, only what is missing unless all, and
// says how many things are missing.
func report(out io.Writer, tools []tool, all bool) int {
	missing := 0
	for _, t := range tools {
		if t.ok {
			if all {
				fmt.Fprintf(out, "  ok       %s\n", t.what)
			}
			continue
		}
		missing++
		fmt.Fprintf(out, "  missing  %s\n           %s\n", t.what, t.fix)
	}
	return missing
}

// toolchainCommand is framefairy-release toolchain. With no flag it says
// what a build is missing and fails when anything is, which stops make
// before it builds. With -running it says what running is missing after
// a build, and never fails, since the app fetches what it needs. With
// -all it says everything, building and running, and fails when
// anything is missing, which make check ignores.
func toolchainCommand(args []string, m machine, out io.Writer) error {
	fs := flag.NewFlagSet("toolchain", flag.ContinueOnError)
	all := fs.Bool("all", false, "say everything found, for building and for running")
	run := fs.Bool("running", false, "say only what running the programs is missing, and never fail")
	if err := fs.Parse(args); err != nil {
		return err
	}
	switch {
	case *all:
		fmt.Fprintln(out, "Building")
		missing := report(out, building(m), true)
		fmt.Fprintln(out, "Running")
		missing += report(out, running(m), true)
		if missing > 0 {
			return fmt.Errorf("%d missing, see above", missing)
		}
		fmt.Fprintln(out, "Everything is in place.")
	case *run:
		if report(out, running(m), false) > 0 {
			fmt.Fprintln(out, "The app fetches what it needs on its first run. make check lists everything.")
		}
	default:
		if report(out, building(m), false) > 0 {
			return fmt.Errorf("install the above, then run make again")
		}
	}
	return nil
}
