package appbuild

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// fakeMachine is a computer on goos with the programs in path on its
// search path, each answering output with what answers holds for its
// arguments, and the files in files.
func fakeMachine(goos string, path []string, answers map[string]string, files ...string) machine {
	return machine{
		goos:      goos,
		goVersion: "go1.27.1",
		has: func(name string) string {
			if slices.Contains(path, name) {
				return "/usr/bin/" + name
			}
			return ""
		},
		output: func(name string, args ...string) (string, error) {
			answer, ok := answers[name+" "+strings.Join(args, " ")]
			if !ok {
				return "", errors.New("exit status 1")
			}
			return answer, nil
		},
		exists: func(p string) bool { return slices.Contains(files, p) },
		runs:   func(p string) bool { return slices.Contains(files, p) },
		glob: func(pattern string) []string {
			var m []string
			for _, f := range files {
				if strings.HasSuffix(pattern, "*.gguf") && strings.HasPrefix(f, strings.TrimSuffix(pattern, "*.gguf")) && strings.HasSuffix(f, ".gguf") {
					m = append(m, f)
				}
			}
			return m
		},
		env:  func(string) string { return "" },
		home: "/home/t",
	}
}

// What a Mac answers when it has everything a build needs.
var macAnswers = map[string]string{"go env CC": "clang"}

// A build stops before it starts, with how to fix it, on a machine that
// misses any one thing a build needs, and goes ahead in silence on one
// that has them all.
func TestABuildNeedsEverythingItNeeds(t *testing.T) {
	t.Parallel()
	linux := map[string]string{"go env CC": "gcc", "pkg-config --exists gtk4 webkitgtk-6.0": ""}
	for _, c := range []struct {
		name string
		m    machine
		// fix is what is said for what is missing, empty when nothing is.
		fix string
	}{
		{"a Mac with everything", fakeMachine("darwin", []string{"clang", "npm"}, macAnswers), ""},
		{"a Mac without a C compiler", fakeMachine("darwin", []string{"npm"}, macAnswers), "xcode-select --install"},
		{"a Mac without Node.js", fakeMachine("darwin", []string{"clang"}, macAnswers), "brew install node"},
		{"a Go that names no compiler looks for cc", fakeMachine("darwin", []string{"cc", "npm"}, nil), ""},
		{"Linux with everything", fakeMachine("linux", []string{"gcc", "npm", "patchelf"}, linux), ""},
		{"Linux without GTK", fakeMachine("linux", []string{"gcc", "npm", "patchelf"}, macAnswers), "libwebkitgtk-6.0-dev"},
		{"Linux without patchelf", fakeMachine("linux", []string{"gcc", "npm"}, linux), "sudo apt install patchelf"},
		{"Windows without Node.js", fakeMachine("windows", []string{"gcc"}, linux), "winget install OpenJS.NodeJS.LTS"},
	} {
		var out strings.Builder
		err := toolchainCommand(nil, c.m, &out)
		if c.fix == "" {
			if err != nil || out.Len() != 0 {
				t.Errorf("%s: want silence before a build, got %v and %q", c.name, err, out.String())
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: the build went ahead, said %q", c.name, out.String())
		}
		if !strings.Contains(out.String(), "missing") || !strings.Contains(out.String(), c.fix) {
			t.Errorf("%s: want %q said for what is missing, got %q", c.name, c.fix, out.String())
		}
		if strings.Contains(out.String(), "  ok ") {
			t.Errorf("%s: before a build only what is missing is said, got %q", c.name, out.String())
		}
	}
}

// After a build, what running needs is said, ours before the search
// path, and it never stops make, since the app fetches what it needs.
func TestRunningSaysWhatTheAppWillFetch(t *testing.T) {
	t.Parallel()
	models := "/home/t/.framefairy/models"
	ours := map[string]string{
		"go env CC":                         "clang",
		"bin/ffmpeg -hide_banner -filters":  " T.. ass               V->V       Render ASS subtitles",
		"bin/ffmpeg -hide_banner -encoders": " V....D h264_videotoolbox",
	}
	everything := fakeMachine("darwin", []string{"clang", "npm"}, ours,
		"bin/ffmpeg", "bin/llama-server", models+"/sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8/tokens.txt", models+"/gemma.gguf")
	var out strings.Builder
	if err := toolchainCommand([]string{"-running"}, everything, &out); err != nil || out.Len() != 0 {
		t.Errorf("a machine with everything: want silence, got %v and %q", err, out.String())
	}
	out.Reset()
	if err := toolchainCommand([]string{"-all"}, everything, &out); err != nil {
		t.Errorf("make check failed on a machine with everything: %v", err)
	}
	for _, want := range []string{"ok       Go 1.27.1", "ok       ffmpeg with libass (ours, from make)", "ok       llama-server (ours, from make)", "Everything is in place."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("want %q in %q", want, out.String())
		}
	}

	// Homebrew's ffmpeg, without libass, and nothing else.
	bare := fakeMachine("darwin", []string{"clang", "npm", "ffmpeg"}, map[string]string{"go env CC": "clang", "ffmpeg -hide_banner -filters": "nothing"})
	out.Reset()
	if err := toolchainCommand([]string{"-running"}, bare, &out); err != nil {
		t.Errorf("what running misses stopped make: %v", err)
	}
	for _, want := range []string{
		"missing  ffmpeg with libass (on the search path)",
		"missing  an H.264 encoder in that ffmpeg",
		"missing  llama-server, which runs a local model",
		"missing  speech model",
		"missing  a language model in " + models,
		"The app fetches what it needs on its first run.",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("want %q in %q", want, out.String())
		}
	}
	out.Reset()
	if err := toolchainCommand([]string{"-all"}, bare, &out); err == nil || strings.Contains(out.String(), "Everything is in place.") {
		t.Errorf("make check on a bare machine said %v and %q, want what is missing", err, out.String())
	}
}

// On Windows our ffmpeg and llama-server end in .exe, and are still ours.
func TestOursAreFoundOnWindowsByTheirNames(t *testing.T) {
	t.Parallel()
	m := fakeMachine("windows", nil, map[string]string{"bin/ffmpeg.exe -hide_banner -filters": " T.. ass "}, "bin/ffmpeg.exe", "bin/llama-server.exe")
	m.exe = ".exe"
	var out strings.Builder
	// The building half misses everything on this machine, which is not
	// what this is about.
	_ = toolchainCommand([]string{"-all"}, m, &out)
	for _, want := range []string{"ok       ffmpeg with libass (ours, from make)", "ok       llama-server (ours, from make)"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("want %q in %q", want, out.String())
		}
	}
}
