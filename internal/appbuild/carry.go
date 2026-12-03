package appbuild

// carry-libs carries the speech library next to a program and points the
// program at it. make runs it right after it builds each program that
// links the speech library. It was scripts/carry-libs.sh and
// scripts/speech-libs.sh, and moved here so what makes a build run on
// another machine is Go with a test, the way Speaker Trail moved its copy.
//
// sherpa-onnx ships shared libraries rather than an archive, and its cgo
// directive writes the Go module cache path into the program as the place
// to find them:
//
//	RUNPATH /Users/tim/go/pkg/mod/github.com/k2-fsa/sherpa-onnx-go-macos/v2@v2.0.1/lib/...
//
// Nobody else has that folder, so the program dies before it draws
// anything. It went unnoticed while everyone who ran the app also built
// it. See docs/PACKAGING.md.
//
// It is done on every build rather than only when packaging, so what is
// run every day is what is shipped. It is the same job on each system and
// three different tools: install_name_tool on a Mac, patchelf on Linux,
// and on Windows the libraries only go beside the program.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/elf"
	"debug/macho"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"framefairy/engine/fileio"
)

// speechPin is one archive of sherpa-onnx's release built without speech
// synthesis: its platform in the archive's name, its SHA-256, and the
// library in it that is read back for espeak-ng.
type speechPin struct {
	platform, sum, lib string
}

// speechPins are the archives checked so far, by Go's name for the
// system, for the version go.mod names, v2.0.1. A new version of the
// module needs its sums here, read from the release: until then its
// archive is not the file that was checked, and the build stops.
var speechPins = map[string]speechPin{
	"darwin/arm64": {"osx-arm64", "ac5594ad237db56ec4a6c4b3fc48700441b33a07bb71c235f35530a52a93f2e3", "libsherpa-onnx-c-api.dylib"},
	"linux/amd64":  {"linux-x64", "ce437357915491e6f2754b52bec7dcf62ff6fc6aaed9cdcd66f17807bbaef374", "libsherpa-onnx-c-api.so"},
}

// getter downloads url to the file path, so a test can be the network.
type getter func(url, path string) error

// getHTTP downloads over the network, for at most ten minutes, as curl
// --max-time 600 did.
func getHTTP(url, path string) error {
	c := http.Client{Timeout: 10 * time.Minute}
	r, err := c.Get(url)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", url, r.Status)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r.Body)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

// fromImage is a getter that takes the archive from tools, the folder the
// CI image keeps what CI would download in, by the name url ends in, and
// downloads nothing. The build job fetched the archive from GitHub's
// release pages on every run, and a download that failed failed a pull
// request for nothing in it, issue #1064. An archive the image lacks
// fails the build with where to add it, the way make refuses to fetch a
// checker the image lacks, see FRAMEFAIRY_CI_TOOLS in the Makefile. Its
// sum is checked all the same, by speechLibs.
func fromImage(tools string) getter {
	return func(url, path string) error {
		name := url[strings.LastIndex(url, "/")+1:]
		from, err := os.Open(filepath.Join(tools, name))
		if err != nil {
			return fmt.Errorf("%s is not in the CI image, add it in docker/ci/Dockerfile: %w", name, err)
		}
		defer from.Close()
		to, err := os.Create(path)
		if err != nil {
			return err
		}
		_, err = io.Copy(to, from)
		if closeErr := to.Close(); err == nil {
			err = closeErr
		}
		return err
	}
}

// speechLibs gives the folder holding the speech libraries to ship,
// fetching them into dir the first time.
//
// The sherpa-onnx Go module brings prebuilt libraries, and they have
// espeak-ng compiled into them, for speech synthesis. espeak-ng is GPL 3,
// and a GPL 3 library shipped inside a closed, paid app is what that
// licence does not allow, whether the app ever calls it or not. The app
// never synthesises speech. sherpa-onnx publishes the same release built
// without speech synthesis, the -no-tts archives. There every synthesis
// function is still there and only says "TTS is not enabled", so the Go
// module works against them unchanged: the program is built against the
// module's libraries as ever, and these are the ones that go beside it.
// Both were compared function by function, and the Go module calls
// nothing these do not have.
//
// The archive is pinned by its SHA-256, and what is inside is read back:
// a library that still carries espeak-ng is refused. See
// docs/THIRD_PARTY.md.
func speechLibs(dir, version string, pin speechPin, get getter, say io.Writer) (string, error) {
	name := fmt.Sprintf("sherpa-onnx-%s-%s-shared-no-tts-lib", version, pin.platform)
	out := filepath.Join(dir, name, "lib")
	lib := filepath.Join(out, pin.lib)
	stamp := filepath.Join(dir, name+".ok")

	// The library unpacked is checked on every build against the SHA-256
	// it had then, which the stamp holds. One sum of one library is a
	// fraction of a second. It used to be a file test, so a library
	// changed after it was unpacked went into the program unseen. One that
	// no longer matches is unpacked again from the archive, which is
	// checked first.
	if want, err := os.ReadFile(stamp); err == nil {
		if got, err := sumOfFile(lib); err == nil && got == strings.TrimSpace(string(want)) {
			return out, nil
		}
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	archive := filepath.Join(dir, name+".tar.bz2")
	if got, _ := sumOfFile(archive); got != pin.sum {
		fmt.Fprintf(say, "Getting the speech library without speech synthesis, %s\n", name)
		url := fmt.Sprintf("https://github.com/k2-fsa/sherpa-onnx/releases/download/%s/%s.tar.bz2", version, name)
		if err := getTo(url, archive, get); err != nil {
			return "", err
		}
	}
	got, err := sumOfFile(archive)
	if err != nil {
		return "", err
	}
	if got != pin.sum {
		_ = os.Remove(archive)
		return "", fmt.Errorf("%s.tar.bz2 is not the file that was checked.\n  expected %s\n  got      %s", name, pin.sum, got)
	}

	if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
		return "", err
	}
	if err := fileio.UnpackTarBz2(context.Background(), archive, dir); err != nil {
		return "", fmt.Errorf("%s.tar.bz2: %w", name, err)
	}
	data, err := os.ReadFile(lib)
	if err != nil {
		return "", fmt.Errorf("%s.tar.bz2 holds no %s", name, pin.lib)
	}
	// Read back rather than trusted by its name.
	if bytes.Contains(data, []byte("espeak-ng")) {
		return "", fmt.Errorf("%s still carries espeak-ng", lib)
	}
	sum := sha256.Sum256(data)
	if err := os.WriteFile(stamp, []byte(hex.EncodeToString(sum[:])+"\n"), 0o644); err != nil {
		return "", err
	}
	return out, nil
}

// sumOfFile is the SHA-256 of a file, in hex.
func sumOfFile(name string) (string, error) {
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// getTo downloads url to the file to, through a file beside it, so a
// download that breaks off leaves nothing under the name. It is tried
// three times, as curl --retry 2 did.
func getTo(url, to string, get getter) error {
	part := to + ".part"
	var err error
	for range 3 {
		if err = get(url, part); err == nil {
			return os.Rename(part, to)
		}
	}
	_ = os.Remove(part)
	return err
}

// runner runs a program and gives back what it wrote, both streams.
type runner func(name string, args ...string) ([]byte, error)

// buildTools runs the tools carry-libs uses. On a Mac each is the Mac's
// own, by its full path, never one found through PATH. patchelf and ldd
// are found on Linux's search path, where apt puts them.
func buildTools(name string, args ...string) ([]byte, error) {
	path := name
	switch name {
	case "strip", "install_name_tool", "codesign":
		path = "/usr/bin/" + name
	case "patchelf", "ldd":
	default:
		return nil, fmt.Errorf("%s is no tool carry-libs runs", name)
	}
	out, err := exec.Command(path, args...).CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

// carryLibs copies the libraries in ship to libdir and points program at
// them there, wherever the program is moved, on goos. On Windows they go
// beside the program instead. from is the
// module's folder, the one cgo pointed the program at.
func carryLibs(goos, program, libdir, from, ship string, run runner) error {
	if goos == "windows" {
		// Windows looks for a DLL beside the program and on PATH, and in
		// no folder a program names, so they go beside it.
		libdir = filepath.Dir(program)
	}
	if err := os.MkdirAll(libdir, 0o755); err != nil {
		return err
	}
	old, err := os.ReadDir(libdir)
	if err != nil {
		return err
	}
	for _, e := range old {
		if strings.HasPrefix(e.Name(), "libsherpa-onnx-") || strings.HasPrefix(e.Name(), "libonnxruntime") {
			if err := os.RemoveAll(filepath.Join(libdir, e.Name())); err != nil {
				return err
			}
		}
	}
	shipped, err := os.ReadDir(ship)
	if err != nil {
		return err
	}
	for _, e := range shipped {
		if !e.Type().IsRegular() || goos == "windows" && !strings.EqualFold(filepath.Ext(e.Name()), ".dll") {
			continue
		}
		// Writable, since the module cache's are not and each is
		// rewritten below.
		if err := copyFile(filepath.Join(ship, e.Name()), filepath.Join(libdir, e.Name()), 0o755); err != nil {
			return err
		}
	}
	here, err := filepath.Abs(filepath.Dir(program))
	if err != nil {
		return err
	}
	there, err := filepath.Abs(libdir)
	if err != nil {
		return err
	}
	switch goos {
	case "darwin":
		return carryOnMac(program, libdir, from, here != there, run)
	case "linux":
		// One step on Linux. $ORIGIN is the folder the program is in, read
		// at load time, so it survives being moved.
		rpath := "$ORIGIN"
		if here != there {
			rpath += "/" + filepath.Base(there)
		}
		if _, err := run("patchelf", "--set-rpath", rpath, program); err != nil {
			return fmt.Errorf("%w\n  patchelf points the program at its libraries: sudo apt install patchelf", err)
		}
	}
	// Windows keeps the DLLs beside the program and needs no rewriting.
	return nil
}

// carryOnMac rewrites program and the libraries in libdir to find each
// other through @rpath.
func carryOnMac(program, libdir, from string, apart bool, run runner) error {
	libs, err := filepath.Glob(filepath.Join(libdir, "*.dylib"))
	if err != nil {
		return err
	}
	slices.Sort(libs)

	// Most of what follows is allowed to fail quietly, as it was in the
	// script, because most of it changes nothing: install_name_tool says
	// so as an error. What counts is read back by verifyLibs after.
	try := func(name string, args ...string) { _, _ = run(name, args...) }

	// Two halves on macOS. Each library says what it calls itself, and
	// that name is what anything linking it records, so the name has to
	// be made relative first. Then the program is told where to look.
	for _, lib := range libs {
		// Each library loses its local symbols, strip -x, which nothing
		// loads it by: a tenth of what onnxruntime weighs in an update.
		// Its exported symbols, the ones a program links by, stay. The
		// signature it breaks is made again below.
		try("codesign", "--remove-signature", lib)
		if _, err := run("strip", "-x", lib); err != nil {
			return err
		}
		try("install_name_tool", "-id", "@rpath/"+filepath.Base(lib), lib)
		// A library that calls another one records the same path.
		for _, other := range libs {
			try("install_name_tool", "-change", filepath.Join(from, filepath.Base(other)), "@rpath/"+filepath.Base(other), lib)
		}
	}
	for _, other := range libs {
		try("install_name_tool", "-change", filepath.Join(from, filepath.Base(other)), "@rpath/"+filepath.Base(other), program)
	}

	// Where @rpath means. Relative to the program, so it can be moved
	// anywhere. Three shapes: beside the program, in a folder beside it,
	// which is what bin/lib is, and Contents/Frameworks for a bundle.
	try("install_name_tool", "-add_rpath", "@executable_path", program)
	try("install_name_tool", "-add_rpath", "@executable_path/../Frameworks", program)
	if apart {
		try("install_name_tool", "-add_rpath", "@executable_path/"+filepath.Base(libdir), program)
	}
	// And the one that kept the mistake invisible. cgo links the program
	// with an rpath of the module cache folder the libraries were built
	// into, so whatever else is wrong, the program finds them there and
	// runs perfectly on the machine that built it, the only machine where
	// that folder exists. The libraries call themselves @rpath/something,
	// and so does everything that links them, so every -change above
	// changes nothing on macOS. The whole question is the rpath, so the
	// module cache comes out of it.
	try("install_name_tool", "-delete_rpath", from, program)

	// Every rewrite above breaks the signature, so it is made again. Ad
	// hoc here, because the real Developer ID signing happens later over
	// the whole bundle.
	for _, f := range append([]string{program}, libs...) {
		try("codesign", "--remove-signature", f)
		try("codesign", "-s", "-", "-f", f)
	}
	return nil
}

// copyFile copies the file from to to, with mode.
func copyFile(from, to string, mode os.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	// OpenFile does not change the mode of a file that was there before.
	return os.Chmod(to, mode)
}

// verifyLibs reads a program back, rather than hoping, and says what
// would keep it from running on another machine: a library it needs that
// is under none of the places it looks, or a place it looks that is the
// module cache of the machine that built it, gomod.
//
// Every rewrite in carryLibs may fail quietly, and a run where they all
// failed looks exactly like a run where none of them was needed. And on
// macOS nothing records an absolute path: the libraries call themselves
// @rpath/something and the program records that, so the question that
// decides is whether each library it needs resolves under its rpaths. It
// used to be asked of otool -L, whose answer was always yes, while the
// module cache sat in LC_RPATH, which otool -L does not print.
func verifyLibs(goos, program, gomod string, run runner) ([]string, error) {
	switch goos {
	case "darwin":
		return verifyMac(program, gomod)
	case "linux":
		return verifyLinux(program, gomod, run)
	}
	return nil, nil
}

// machoArches are the architectures of a Mac program, one for a thin one.
func machoArches(data []byte) ([]*macho.File, error) {
	if fat, err := macho.NewFatFile(bytes.NewReader(data)); err == nil {
		var files []*macho.File
		for _, a := range fat.Arches {
			files = append(files, a.File)
		}
		return files, nil
	}
	f, err := macho.NewFile(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return []*macho.File{f}, nil
}

// sortedOnce is found in order, each name once, or nil for none.
func sortedOnce(found []string) []string {
	if len(found) == 0 {
		return nil
	}
	slices.Sort(found)
	return slices.Compact(found)
}

func verifyMac(program, gomod string) ([]string, error) {
	data, err := os.ReadFile(program)
	if err != nil {
		return nil, err
	}
	arches, err := machoArches(data)
	if err != nil {
		return nil, fmt.Errorf("%s is no Mac program: %w", program, err)
	}
	dir, err := filepath.Abs(filepath.Dir(program))
	if err != nil {
		return nil, err
	}
	var found []string
	for _, a := range arches {
		var rpaths []string
		for _, l := range a.Loads {
			if r, ok := l.(*macho.Rpath); ok {
				rpaths = append(rpaths, r.Path)
			}
		}
		libs, err := a.ImportedLibraries()
		if err != nil {
			return nil, fmt.Errorf("the libraries of %s cannot be read: %w", program, err)
		}
		for _, need := range libs {
			base, ok := strings.CutPrefix(need, "@rpath/")
			if !ok {
				continue
			}
			if !slices.ContainsFunc(rpaths, func(rp string) bool { return isFile(filepath.Join(rpathDir(rp, dir), base)) }) {
				found = append(found, fmt.Sprintf("needs %s and cannot find it", base))
			}
		}
		for _, rp := range rpaths {
			if gomod != "" && strings.Contains(rp, gomod) {
				found = append(found, "still looks in the build machine's module cache, which exists on no other machine: "+rp)
			}
		}
	}
	return sortedOnce(found), nil
}

// verifyLinux asks ldd, which resolves $ORIGIN against the real program,
// so this is the same question asked of the loader itself, and reads the
// program's own RUNPATH for the module cache.
func verifyLinux(program, gomod string, run runner) ([]string, error) {
	f, err := elf.Open(program)
	if err != nil {
		return nil, fmt.Errorf("%s is no Linux program: %w", program, err)
	}
	defer f.Close()
	var found []string
	for _, tag := range []elf.DynTag{elf.DT_RPATH, elf.DT_RUNPATH} {
		paths, _ := f.DynString(tag)
		for _, p := range paths {
			if gomod != "" && strings.Contains(p, gomod) {
				found = append(found, "still looks in the build machine's module cache, which exists on no other machine: "+p)
			}
		}
	}
	out, err := run("ldd", program)
	if err != nil {
		return nil, err
	}
	for _, l := range strings.Split(string(out), "\n") {
		if strings.Contains(l, "not found") {
			found = append(found, "needs "+strings.TrimSpace(l))
		}
	}
	return sortedOnce(found), nil
}

// rpathDir is the folder an rpath names for a program in dir.
func rpathDir(rp, dir string) string {
	if rest, ok := strings.CutPrefix(rp, "@executable_path"); ok {
		return dir + rest
	}
	if rest, ok := strings.CutPrefix(rp, "@loader_path"); ok {
		return dir + rest
	}
	return rp
}

func isFile(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.Mode().IsRegular()
}

// verified is verifyLibs as an error, or nil when nothing was found.
func verified(goos, program, gomod string, run runner) error {
	found, err := verifyLibs(goos, program, gomod, run)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return nil
	}
	return fmt.Errorf("%s %s.\n  It would run here and nowhere else. See docs/PACKAGING.md", program, strings.Join(found, ", and "))
}

// goModCache is where the go command keeps modules.
func goModCache() (string, error) {
	out, err := exec.Command("go", "env", "GOMODCACHE").Output()
	if err != nil {
		return "", fmt.Errorf("go env GOMODCACHE: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// speechModule is the Go module whose libraries a program is linked
// against on goos, and the folder of them inside it for goarch.
func speechModule(goos, goarch string) (module, triple string) {
	switch goos {
	case "darwin":
		triple = "x86_64-apple-darwin"
		if goarch == "arm64" {
			triple = "aarch64-apple-darwin"
		}
		return "github.com/k2-fsa/sherpa-onnx-go-macos/v2", triple
	case "linux":
		triple = "x86_64-unknown-linux-gnu"
		if goarch == "arm64" {
			triple = "aarch64-unknown-linux-gnu"
		}
		return "github.com/k2-fsa/sherpa-onnx-go-linux/v2", triple
	}
	return "github.com/k2-fsa/sherpa-onnx-go-windows/v2", "x86_64-pc-windows-gnu"
}

// moduleDir is a module's folder and version, downloaded if it is not
// there, which go build has done before this runs.
func moduleDir(module string) (dir, version string, err error) {
	out, err := exec.Command("go", "mod", "download", "-json", module).Output()
	if err != nil {
		return "", "", fmt.Errorf("go mod download %s: %w", module, err)
	}
	var m struct{ Dir, Version string }
	if err := json.Unmarshal(out, &m); err != nil {
		return "", "", err
	}
	if m.Dir == "" || m.Version == "" {
		return "", "", fmt.Errorf("go mod download says nothing of %s", module)
	}
	return m.Dir, m.Version, nil
}

// carryLibsCommand is make's step after it builds a program that links
// the speech library, and with -verify alone the check of a program in
// the bundle, on goos and goarch, the system it runs on.
func carryLibsCommand(args []string, goos, goarch string) error {
	verifyOnly := len(args) == 2 && args[0] == "-verify"
	if !verifyOnly && len(args) != 2 {
		return errors.New("usage: framefairy-release carry-libs PROGRAM LIBDIR\n       framefairy-release carry-libs -verify PROGRAM")
	}
	program := args[0]
	if verifyOnly {
		program = args[1]
	}
	if !isFile(program) {
		return fmt.Errorf("no such program: %s", program)
	}
	cache, err := goModCache()
	if err != nil {
		return err
	}
	if verifyOnly {
		return verified(goos, program, cache, buildTools)
	}
	libdir := args[1]
	module, triple := speechModule(goos, goarch)
	dir, version, err := moduleDir(module)
	if err != nil {
		return err
	}
	from := filepath.Join(dir, "lib", triple)
	if _, err := os.Stat(from); err != nil {
		return fmt.Errorf("no speech library at %s\n  run make once so the module is downloaded", from)
	}
	// The script carried the module's libraries whenever fetching these
	// failed, and the bundle then refused them for espeak-ng. Now only a
	// system with no pin carries them, and a failed fetch stops here.
	ship := from
	if pin, ok := speechPins[goos+"/"+goarch]; ok {
		get := getHTTP
		if tools := os.Getenv("FRAMEFAIRY_CI_TOOLS"); tools != "" {
			get = fromImage(tools)
			fmt.Fprintf(os.Stderr, "carry-libs: the speech library comes from the CI image, %s\n", tools)
		}
		if ship, err = speechLibs(filepath.Join(".build", "speech"), version, pin, get, os.Stderr); err != nil {
			return err
		}
	} else if goos != "windows" {
		// Nothing ships from here yet. The module's own libraries do for
		// running on this machine, and they are not fit to give to anybody.
		fmt.Fprintf(os.Stderr, "carry-libs: no speech library without espeak-ng is pinned for %s/%s, so this build carries the module's, which is not fit to ship. See docs/THIRD_PARTY.md.\n", goos, goarch)
	}
	if err := carryLibs(goos, program, libdir, from, ship, buildTools); err != nil {
		return err
	}
	return verified(goos, program, cache, buildTools)
}
