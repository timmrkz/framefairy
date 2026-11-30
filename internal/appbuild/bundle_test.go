package appbuild

import (
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"framefairy/internal/machotest"
	"framefairy/internal/standin"
)

// aBin is bin/ as make leaves it before the bundle: the program pointed at
// its libraries, the tools, their licences, the speech library, and the
// icon's source in the repository.
//
// On the real disk: the bundle is made from a folder, as make leaves it.
func aBin(t *testing.T, lib string) (root, bin string) {
	t.Helper()
	root = t.TempDir()
	bin = filepath.Join(root, "bin")
	exe := machotest.Program{
		Links:  []string{"/usr/lib/libSystem.B.dylib", "@rpath/libsherpa-onnx-c-api.dylib"},
		Rpaths: []string{"@executable_path", "@executable_path/../Frameworks", "@executable_path/lib"},
	}
	files := map[string]string{
		filepath.Join(bin, "framefairy-app"):                    string(exe.Bytes()),
		filepath.Join(bin, "LICENSE-ffmpeg.txt"):                "LGPL",
		filepath.Join(bin, "LICENSE-llama.cpp"):                 "MIT",
		filepath.Join(bin, "lib", "libsherpa-onnx-c-api.dylib"): lib,
		filepath.Join(root, "build", "icon.png"):                "png",
	}
	for _, tool := range shippedTools {
		files[filepath.Join(bin, tool)] = tool
	}
	for name, body := range files {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := standin.Write(name, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root, bin
}

// anIcon makes an .icns the way make-icon.sh would.
//
// On the real disk: the bundle copies the icon from a file.
func anIcon(out string) error {
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	return os.WriteFile(out, []byte("icns"), 0o644)
}

// The bundle holds the program, the tools, their licences, the speech
// library and the icon where macOS and the app look for them, says what
// it is in its Info.plist, and is signed and read back.
//
// On the real disk: the bundle is a folder, and codesign is recorded.
func TestTheAppIsBundled(t *testing.T) {
	t.Parallel()
	root, bin := aBin(t, "speech")
	out := filepath.Join(root, "out")
	r := &recorder{}
	app, err := bundleApp(root, bin, out, "0.3.0-pr7.0123456", bundler{run: r.run, icon: anIcon, gomod: "/go/pkg/mod"})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(out, "Frame Fairy.app"); app != want {
		t.Errorf("made %s, want %s", app, want)
	}
	c := filepath.Join(app, "Contents")
	want := map[string]string{
		"Resources/LICENSE-ffmpeg.txt":          "LGPL",
		"Resources/LICENSE-llama.cpp":           "MIT",
		"Frameworks/libsherpa-onnx-c-api.dylib": "speech",
		"Resources/icon.icns":                   "icns",
		"PkgInfo":                               "APPL????",
	}
	for _, tool := range shippedTools {
		want["MacOS/"+tool] = tool
	}
	for name, w := range want {
		if b, err := os.ReadFile(filepath.Join(c, name)); err != nil || string(b) != w {
			t.Errorf("%s holds %q, %v, want %q", name, b, err, w)
		}
	}
	if entries, _ := os.ReadDir(filepath.Join(c, "MacOS")); len(entries) != len(shippedTools)+1 {
		t.Errorf("Contents/MacOS holds %d files, want the program and its tools alone, which codesign takes for code", len(entries))
	}
	plist, err := os.ReadFile(filepath.Join(c, "Info.plist"))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"<string>0.3.0-pr7.0123456</string>", "<key>CFBundleIconFile</key>", "<string>framefairy-app</string>", "<string>com.framefairy.app</string>"} {
		if !strings.Contains(string(plist), w) {
			t.Errorf("the Info.plist has no %s", w)
		}
	}
	signed := []string{
		"codesign -s - -f " + filepath.Join(c, "MacOS", "framefairy-app"),
		"codesign --verify --strict " + app,
	}
	var got []string
	for _, l := range r.ran {
		if slices.Contains(signed, l) {
			got = append(got, l)
		}
	}
	if !slices.Equal(got, signed) {
		t.Errorf("signed %q, want %q in that order", got, signed)
	}
}

// A bundle without an icon to make has none in its Info.plist, and a
// version that is no plain text cannot break the Info.plist.
//
// On the real disk: the bundle is a folder.
func TestABundleWithoutAnIcon(t *testing.T) {
	t.Parallel()
	root, bin := aBin(t, "speech")
	if err := os.Remove(filepath.Join(root, "build", "icon.png")); err != nil {
		t.Fatal(err)
	}
	icon := func(string) error { return errors.New("no icon is made without a source") }
	app, err := bundleApp(root, bin, bin, "dev</string>", bundler{run: (&recorder{}).run, icon: icon})
	if err != nil {
		t.Fatal(err)
	}
	plist, _ := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if strings.Contains(string(plist), "CFBundleIconFile") {
		t.Error("the Info.plist names an icon there is not")
	}
	if !strings.Contains(string(plist), "<string>dev&lt;/string&gt;</string>") {
		t.Errorf("the version is not escaped in %s", plist)
	}
	var read struct {
		XMLName xml.Name `xml:"plist"`
	}
	if err := xml.Unmarshal(plist, &read); err != nil {
		t.Errorf("the Info.plist cannot be read: %v", err)
	}
}

// A bundle that would not work, or would ship what it must not, is not
// made, and says why.
//
// On the real disk: the bundle is a folder.
func TestABundleThatWouldNotWorkIsRefused(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		lib     string
		change  func(bin string) error
		failing []string
		want    string
	}{
		{"no program", "speech", func(bin string) error { return os.Remove(filepath.Join(bin, "framefairy-app")) }, nil, "is not built"},
		{"no ffmpeg", "speech", func(bin string) error { return os.Remove(filepath.Join(bin, "ffmpeg")) }, nil, "no ffmpeg"},
		{"no llama-server", "speech", func(bin string) error { return os.Remove(filepath.Join(bin, "llama-server")) }, nil, "no llama-server"},
		{"espeak-ng in the speech library", "speech espeak-ng", nil, nil, "carries espeak-ng"},
		{"no speech library", "speech", func(bin string) error { return os.RemoveAll(filepath.Join(bin, "lib")) }, nil, "needs libsherpa-onnx-c-api.dylib and cannot find it"},
		{"a signing that fails", "speech", nil, []string{"codesign -s"}, "codesign -s"},
		{"a signature that does not hold", "speech", nil, []string{"codesign --verify"}, "codesign --verify"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			root, bin := aBin(t, c.lib)
			if c.change != nil {
				if err := c.change(bin); err != nil {
					t.Fatal(err)
				}
			}
			_, err := bundleApp(root, bin, bin, "dev", bundler{run: (&recorder{failing: c.failing}).run, icon: anIcon})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
}

// Only a Mac makes a bundle.
func TestABundleIsMadeOnAMacAlone(t *testing.T) {
	t.Parallel()
	if err := bundleCommand([]string{"bin", "bin"}, "linux", nil); err == nil || !strings.Contains(err.Error(), "not a Mac") {
		t.Errorf("Linux said %v", err)
	}
}
