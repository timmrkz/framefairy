package appbuild

// bundle puts the built programs into "Frame Fairy.app", the folder Finder
// draws as one icon. It was scripts/bundle-macos.sh, and moved here so the
// shape of the app is Go with a test, the way Speaker Trail moved its own.
//
// This is not only a packaging step. It is what make run starts, so the
// thing run every day and the thing a customer runs are the same shape:
// the same Info.plist, the same privacy prompts, the same ffmpeg and
// llama-server inside the same folder, the same speech libraries found
// the same way. The only thing a customer will have that this does not is
// the signature. A bug in any of the rest then shows up on the day it is
// made rather than on the day of a release.
//
// See docs/PACKAGING.md. Nothing here signs with a Developer ID: the ad
// hoc signature is enough to run on the machine that built it, and a
// build that is published is signed again by publish.yml, see devid.go.

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// AppName is the bundle, and AppProgram the program it opens.
const (
	AppName    = "Frame Fairy.app"
	AppProgram = "framefairy-app"
)

var versionLine = regexp.MustCompile(`(?m)^const Version = "([0-9]+\.[0-9]+\.[0-9]+)"`)

// EngineVersion is the engine's version as engine/doc.go says it, read
// and not run. The bundle and the builds both say it.
func EngineVersion(doc []byte) (string, error) {
	m := versionLine.FindSubmatch(doc)
	if m == nil {
		return "", errors.New("engine/doc.go says no version")
	}
	return string(m[1]), nil
}

// infoPlist is the app's Info.plist. %[1]s is the version, escaped, and
// %[2]s the icon's key, or nothing.
//
// The purpose strings are the words macOS puts in the prompt when the app
// reads a folder it has not been let into. An app with none of them gets a
// prompt with a blank reason, which is what somebody who has just paid for
// it would see. They say what the app does with the folder, because that
// is the question being asked.
const infoPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key>
	<string>Frame Fairy</string>
	<key>CFBundleDisplayName</key>
	<string>Frame Fairy</string>
	<key>CFBundleExecutable</key>
	<string>framefairy-app</string>
	<key>CFBundleIdentifier</key>
	<string>com.framefairy.app</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>CFBundleShortVersionString</key>
	<string>%[1]s</string>
	<key>CFBundleVersion</key>
	<string>%[1]s</string>
%[2]s	<key>LSMinimumSystemVersion</key>
	<string>13.0</string>
	<key>LSApplicationCategoryType</key>
	<string>public.app-category.video</string>
	<key>NSHighResolutionCapable</key>
	<true/>
	<!-- Full screen reaches the top of the display. Without this macOS
	     keeps a band of black across the top of a full screen window, as
	     wide as the whole display and 29 points tall, which is the safe
	     area it leaves clear of a MacBook's camera housing. Measured off
	     a screenshot: pure black, and nothing the app paints is black,
	     the darkest of its own being #16171A.
	     The window's own bar is what ends up under the housing, and it
	     carries one word at the far left, so there is nothing there for
	     the housing to cover. -->
	<key>NSPrefersDisplaySafeAreaLayoutGuide</key>
	<false/>
	<key>NSSupportsAutomaticGraphicsSwitching</key>
	<true/>
	<!-- framefairy:// links open the app. The Unlock button on the
	     thank-you page and in the letter with the keys is one, carrying
	     the key, see docs/LICENCE.md. -->
	<key>CFBundleURLTypes</key>
	<array>
		<dict>
			<key>CFBundleURLName</key>
			<string>com.framefairy.app.unlock</string>
			<key>CFBundleURLSchemes</key>
			<array>
				<string>framefairy</string>
			</array>
		</dict>
	</array>
	<key>NSDesktopFolderUsageDescription</key>
	<string>Frame Fairy opens the episodes you keep on the Desktop and writes each one's clips in a folder beside the video.</string>
	<key>NSDocumentsFolderUsageDescription</key>
	<string>Frame Fairy opens the episodes you keep in Documents and writes each one's clips in a folder beside the video.</string>
	<key>NSDownloadsFolderUsageDescription</key>
	<string>Frame Fairy opens the episodes you keep in Downloads and writes each one's clips in a folder beside the video.</string>
	<!-- Asked the first time Dictate is pressed on Report a Problem.
	     Without it macOS ends an app that opens the microphone. -->
	<key>NSMicrophoneUsageDescription</key>
	<string>Frame Fairy writes down what you say about a problem, on this Mac, so you can send it in a report.</string>
	<key>NSRemovableVolumesUsageDescription</key>
	<string>Frame Fairy opens the episodes you keep on an external disk and writes each one's clips in a folder beside the video.</string>
</dict>
</plist>
`

// iconKey names the icon in the Info.plist.
const iconKey = "\t<key>CFBundleIconFile</key>\n\t<string>icon</string>\n"

// InfoPlist is the Info.plist of a build of version, with the icon or
// without.
func InfoPlist(version string, icon bool) []byte {
	var v bytes.Buffer
	_ = xml.EscapeText(&v, []byte(version))
	key := ""
	if icon {
		key = iconKey
	}
	return fmt.Appendf(nil, infoPlist, v.String(), key)
}

// shippedTools are the tools that go beside the program, which is the
// only place engine/tool/find.go takes them from.
var shippedTools = []string{"ffmpeg", "ffprobe", "llama-server", "framefairy-frames"}

// bundler is what bundleApp asks of the Mac, so a test can be one.
type bundler struct {
	// run runs codesign.
	run runner
	// icon makes the .icns at out from build/icon.png.
	icon func(out string) error
	// gomod is the Go module cache, which the program must not look in.
	gomod string
}

// bundleApp makes out/Frame Fairy.app of the programs, the tools and the
// speech library in bin, as version. root is the repository, where
// build/icon.png is.
func bundleApp(root, bin, out, version string, b bundler) (string, error) {
	exe := filepath.Join(bin, AppProgram)
	if info, err := os.Stat(exe); err != nil || info.Mode()&0o111 == 0 {
		return "", fmt.Errorf("%s is not built. Run make first", exe)
	}
	// A bundle without one of the tools is not made: the app would have
	// no ffmpeg or no llama-server at all, since it runs no other. It used
	// to be made anyway, with a line saying it would look on the search
	// path, which on a customer's Mac has none of them.
	for _, tool := range shippedTools {
		if info, err := os.Stat(filepath.Join(bin, tool)); err != nil || info.Mode()&0o111 == 0 {
			return "", fmt.Errorf("no %s in %s, and the app runs no other. Build it with make", tool, bin)
		}
	}

	app := filepath.Join(out, AppName)
	contents := filepath.Join(app, "Contents")
	if err := os.RemoveAll(app); err != nil {
		return "", err
	}
	for _, d := range []string{"MacOS", "Resources", "Frameworks"} {
		if err := os.MkdirAll(filepath.Join(contents, d), 0o755); err != nil {
			return "", err
		}
	}
	inApp := filepath.Join(contents, "MacOS", AppProgram)
	for _, p := range append([]string{AppProgram}, shippedTools...) {
		if err := copyFile(filepath.Join(bin, p), filepath.Join(contents, "MacOS", p), 0o755); err != nil {
			return "", err
		}
	}
	// Their licence texts travel with them. LGPL asks for it and MIT asks
	// for it. They go in Resources, not beside the programs: codesign
	// takes everything in Contents/MacOS for code to be signed, so a text
	// file there made the signing fail, the app went out unsigned, and
	// macOS would not open it at all.
	licences, err := filepath.Glob(filepath.Join(bin, "LICENSE-*"))
	if err != nil {
		return "", err
	}
	for _, l := range licences {
		if !isFile(l) {
			continue
		}
		if err := copyFile(l, filepath.Join(contents, "Resources", filepath.Base(l)), 0o644); err != nil {
			return "", err
		}
	}

	// The speech libraries. carry-libs has already pointed the program at
	// @executable_path/../Frameworks, which from Contents/MacOS is this
	// folder, so copying them here is the whole of it. And never one with
	// espeak-ng in it, which is GPL 3: carry-libs puts sherpa-onnx's
	// release without speech synthesis in bin/lib, and this is the last
	// place that can say no. See docs/THIRD_PARTY.md.
	libs, err := filepath.Glob(filepath.Join(bin, "lib", "*.dylib"))
	if err != nil {
		return "", err
	}
	var gpl []string
	for _, lib := range libs {
		to := filepath.Join(contents, "Frameworks", filepath.Base(lib))
		if err := copyFile(lib, to, 0o755); err != nil {
			return "", err
		}
		data, err := os.ReadFile(to)
		if err != nil {
			return "", err
		}
		if bytes.Contains(data, []byte("espeak-ng")) {
			gpl = append(gpl, "  "+to)
		}
	}
	if gpl != nil {
		return "", fmt.Errorf("a speech library in the bundle carries espeak-ng:\n%s\n  See docs/THIRD_PARTY.md", strings.Join(gpl, "\n"))
	}

	// The icon, built from build/icon.png by sips and iconutil, see
	// scripts/make-icon.sh, which also explains why that PNG is inset
	// rather than filling its square.
	icon := isFile(filepath.Join(root, "build", "icon.png"))
	if icon {
		icns := filepath.Join(root, ".build", "icon.icns")
		if err := b.icon(icns); err != nil {
			return "", err
		}
		if err := copyFile(icns, filepath.Join(contents, "Resources", "icon.icns"), 0o644); err != nil {
			return "", err
		}
	}
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), InfoPlist(version, icon), 0o644); err != nil {
		return "", err
	}
	// Four bytes that say the same as CFBundlePackageType. Old, still read
	// by some of Finder, and it costs a line.
	if err := os.WriteFile(filepath.Join(contents, "PkgInfo"), []byte("APPL????"), 0o644); err != nil {
		return "", err
	}

	// The copy loses the signature on some systems, so it is made again,
	// ad hoc. Signing the program signs the bundle it is the program of. A
	// signing that fails leaves an app macOS refuses to open, with nothing
	// to say why, so it stops the build here, and the bundle is read back
	// as macOS will read it. It was allowed to fail quietly once, and a
	// build nobody could open was published as an update.
	_, _ = b.run("codesign", "--remove-signature", inApp)
	for _, args := range [][]string{
		{"-s", "-", "-f", inApp},
		{"--verify", "--strict", app},
	} {
		if _, err := b.run("codesign", args...); err != nil {
			return "", err
		}
	}

	// And read back, because everything above is a copy, and a bundle
	// that is wrong looks exactly like one that is right until somebody
	// else opens it: does every speech library the program needs resolve
	// inside the bundle, and does it still look in the Go module cache of
	// the machine that built it. carry-libs asks it the same way of bin/.
	if err := verified("darwin", inApp, b.gomod, b.run); err != nil {
		return "", err
	}
	return app, nil
}

// makeIcon runs scripts/make-icon.sh, which stays a script: it only runs
// sips and iconutil, the way Speaker Trail kept its own.
func makeIcon(out string) error {
	cmd := exec.Command("/bin/sh", "scripts/make-icon.sh", out)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("scripts/make-icon.sh: %w", err)
	}
	return nil
}

// bundleCommand is make app's last step on a Mac, run from the
// repository's top, on goos, the system it runs on.
func bundleCommand(args []string, goos string, say io.Writer) error {
	if len(args) != 2 {
		return errors.New("usage: framefairy-release bundle BINDIR OUTDIR")
	}
	if goos != "darwin" {
		return errors.New("a .app is a macOS thing and this is not a Mac")
	}
	// The version lives in one place and is read from it, so a bundle can
	// never claim a version the program does not.
	doc, err := os.ReadFile(filepath.Join("engine", "doc.go"))
	if err != nil {
		return err
	}
	version, err := EngineVersion(doc)
	if err != nil {
		return err
	}
	gomod, err := goModCache()
	if err != nil {
		return err
	}
	app, err := bundleApp(".", args[0], args[1], version, bundler{run: buildTools, icon: makeIcon, gomod: gomod})
	if err != nil {
		return err
	}
	var size int64
	_ = filepath.WalkDir(app, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				size += info.Size()
			}
		}
		return nil
	})
	fmt.Fprintf(say, "%s\n  version %s, %.0f MB\n", app, version, float64(size)/1e6)
	for _, d := range []string{"MacOS", "Frameworks"} {
		entries, _ := os.ReadDir(filepath.Join(app, "Contents", d))
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		fmt.Fprintf(say, "  in Contents/%s: %s\n", d, strings.Join(names, " "))
	}
	return nil
}
