package main

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"framefairy/internal/appbuild"
	"framefairy/internal/machotest"
)

// The app never reads keys meant for other apps or watches the screen or
// the camera, issue #369, and a build that could is never signed. These
// make the programs of a build by hand, as small as macOS's own loader
// would read them, with what each test needs in them.

// program is a 64-bit arm64 Mach-O program: the libraries it links, the
// functions and classes it imports, text anywhere in it, and the
// entitlements it is signed with, as the XML codesign writes, or none.
type program struct {
	// cpu is arm64 when it is 0.
	cpu   uint32
	links []string
	// dylibs are libraries linked weakly, re-exported, lazily or upward.
	dylibs   []machotest.Dylib
	rpaths   []string
	imports  []string
	text     string
	entitled string
	// signed puts a code directory with flags and team in the signature.
	signed bool
	// cms, when set, is the CMS a developer's signature carries, in its
	// slot after the others.
	cms   []byte
	flags uint32
	team  string
	// ident is what it is signed as, com.framefairy.app when unsaid.
	ident string
}

// bytes lays the program out, see machotest.
func (p program) bytes() []byte {
	return p.made().Bytes()
}

func (p program) made() machotest.Program {
	return machotest.Program{
		CPU: p.cpu, Links: p.links, Dylibs: p.dylibs, Rpaths: p.rpaths, Imports: p.imports, Text: p.text, Entitled: p.entitled,
		Signed: p.signed, CMS: p.cms, Flags: p.flags, Team: p.team, Ident: p.ident,
	}
}

// fat wraps programs in a universal file, see machotest.
func fat(ps ...program) []byte {
	made := make([]machotest.Program, len(ps))
	for i, p := range ps {
		made[i] = p.made()
	}
	return machotest.Fat(made...)
}

// app is the app's own program as it links today, which may link what it
// does and nothing more, two of them weakly, as main's build does.
var app = program{
	links: []string{
		"/System/Library/Frameworks/Cocoa.framework/Versions/A/Cocoa",
		"/System/Library/Frameworks/WebKit.framework/Versions/A/WebKit",
		"/usr/lib/libSystem.B.dylib",
		"@rpath/libonnxruntime.dylib",
	},
	dylibs: []machotest.Dylib{
		{Cmd: machotest.LoadWeakDylib, Name: "/System/Library/Frameworks/ServiceManagement.framework/Versions/A/ServiceManagement"},
		{Cmd: machotest.LoadWeakDylib, Name: "/System/Library/Frameworks/UniformTypeIdentifiers.framework/Versions/A/UniformTypeIdentifiers"},
	},
	imports: []string{"_NSClassFromString", "_OBJC_CLASS_$_NSEvent", "_RegisterEventHotKey", "_dlsym"},
	text:    "AudioUnit",
}

// mic is the app signed with the microphone, the one entitlement it may
// have.
var mic = func() program {
	p := app
	p.entitled = plistHead + "<key>com.apple.security.device.audio-input</key><true/>\n</dict>\n</plist>\n"
	return p
}()

// adhoc is the app signed ad hoc, with no entitlement, which is how the
// build signs it.
var adhoc = func() program {
	p := app
	p.entitled = plistHead + "</dict>\n</plist>\n"
	return p
}()

const plistHead = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
`

func TestWhatCouldWatchInputIsFound(t *testing.T) {
	with := func(change func(p *program)) []byte {
		p := app
		p.links = slices.Clone(app.links)
		p.dylibs = slices.Clone(app.dylibs)
		p.imports = slices.Clone(app.imports)
		change(&p)
		return p.bytes()
	}
	cases := []struct {
		name, file string
		data       []byte
		want       []string
	}{
		{"the app as it is", "framefairy-app", app.bytes(), nil},
		{"a tap on every key", "framefairy-app", with(func(p *program) { p.imports = append(p.imports, "_CGEventTapCreate") }),
			[]string{"imports _CGEventTapCreate", "names CGEventTapCreate"}},
		{"the camera", "framefairy-app", with(func(p *program) { p.imports = append(p.imports, "_OBJC_CLASS_$_AVCaptureDevice") }),
			[]string{"imports _OBJC_CLASS_$_AVCaptureDevice", "names AVCaptureDevice"}},
		// AppKit's monitor of every app's keys, a selector, so it is only
		// ever text, and Carbon's, through frameworks the app links.
		{"a global monitor of keys", "framefairy-app", with(func(p *program) { p.text += "addGlobalMonitorForEventsMatchingMask:handler:" }),
			[]string{"names addGlobalMonitorForEventsMatchingMask"}},
		{"Carbon's monitor of keys", "framefairy-app", with(func(p *program) { p.imports = append(p.imports, "_GetEventMonitorTarget") }),
			[]string{"imports _GetEventMonitorTarget", "names GetEventMonitorTarget"}},
		// Looked up by name while it runs, with NSClassFromString.
		{"the screen, by name", "framefairy-app", with(func(p *program) { p.text += "SCShareableContent" }),
			[]string{"names SCShareableContent"}},
		{"another app's windows, by name", "ffmpeg", with(func(p *program) { p.links, p.dylibs = nil, nil; p.text = "AXUIElementCreateSystemWide" }),
			[]string{"names AXUIElementCreateSystemWide"}},
		{"a framework not on the list", "framefairy-app",
			with(func(p *program) {
				p.links = append(p.links, "/System/Library/Frameworks/ScreenCaptureKit.framework/Versions/A/ScreenCaptureKit")
			}),
			[]string{"links /System/Library/Frameworks/ScreenCaptureKit.framework/Versions/A/ScreenCaptureKit"}},
		{"a program the list does not know", "watcher", program{links: []string{"/usr/lib/libSystem.B.dylib"}}.bytes(),
			[]string{"is a program the list of linked libraries does not know, and links /usr/lib/libSystem.B.dylib"}},
		// macOS loads a library linked weakly when the Mac has it, so it
		// is held to the list as a strong link is, and so is every other
		// load command that names a library.
		{"a framework not on the list, linked weakly", "framefairy-app",
			with(func(p *program) {
				p.dylibs = append(p.dylibs, machotest.Dylib{Cmd: machotest.LoadWeakDylib, Name: "/System/Library/Frameworks/AVFoundation.framework/Versions/A/AVFoundation"})
			}),
			[]string{"links /System/Library/Frameworks/AVFoundation.framework/Versions/A/AVFoundation"}},
		{"frameworks not on the list, re-exported, lazily and upward", "framefairy-app",
			with(func(p *program) {
				p.dylibs = append(p.dylibs,
					machotest.Dylib{Cmd: machotest.ReexportDylib, Name: "/System/Library/Frameworks/IOKit.framework/Versions/A/IOKit"},
					machotest.Dylib{Cmd: machotest.LazyLoadDylib, Name: "/System/Library/Frameworks/ScreenCaptureKit.framework/Versions/A/ScreenCaptureKit"},
					machotest.Dylib{Cmd: machotest.LoadUpwardDylib, Name: "/System/Library/Frameworks/AVFoundation.framework/Versions/A/AVFoundation"},
				)
			}),
			[]string{
				"links /System/Library/Frameworks/AVFoundation.framework/Versions/A/AVFoundation",
				"links /System/Library/Frameworks/IOKit.framework/Versions/A/IOKit",
				"links /System/Library/Frameworks/ScreenCaptureKit.framework/Versions/A/ScreenCaptureKit",
			}},
		{"a program the list does not know", "watcher", program{links: []string{"/usr/lib/libSystem.B.dylib"}}.bytes(),
			[]string{"is a program the list of linked libraries does not know, and links /usr/lib/libSystem.B.dylib"}},
		{"the microphone, entitled", "framefairy-app",
			with(func(p *program) {
				p.entitled = plistHead + "<key>com.apple.security.device.audio-input</key><true/>\n</dict>\n</plist>\n"
			}), nil},
		{"the camera, entitled", "framefairy-app",
			with(func(p *program) {
				p.entitled = plistHead + "<key>com.apple.security.device.audio-input</key><true/>\n" +
					"<key>com.apple.security.device.camera</key><true/>\n</dict>\n</plist>\n"
			}),
			[]string{"is entitled to com.apple.security.device.camera"}},
		{"other code let in, entitled", "framefairy-app",
			with(func(p *program) {
				p.entitled = plistHead + "<key>com.apple.security.cs.disable-library-validation</key><true/>\n</dict>\n</plist>\n"
			}),
			[]string{"is entitled to com.apple.security.cs.disable-library-validation"}},
		// A universal program is read for every architecture.
		{"a universal program, one architecture with a tap", "framefairy-app",
			fat(app, program{cpu: 0x01000007, links: app.links, imports: []string{"_IOHIDManagerOpen"}}),
			[]string{"imports _IOHIDManagerOpen", "names IOHIDManagerOpen"}},
		// Each architecture's signature is read from its own slice.
		{"a signed universal program, the microphone entitled", "framefairy-app",
			fat(mic, program{cpu: 0x01000007, links: app.links, entitled: mic.entitled}), nil},
		{"a signed universal program, one architecture with the camera", "framefairy-app",
			fat(mic, program{cpu: 0x01000007, links: app.links, entitled: plistHead +
				"<key>com.apple.security.device.camera</key><true/>\n</dict>\n</plist>\n"}),
			[]string{"is entitled to com.apple.security.device.camera"}},
		{"the folders and the microphone asked for", "Frame Fairy.app/Contents/Info.plist",
			[]byte(plistHead + "<key>NSDesktopFolderUsageDescription</key><string>x</string>\n" +
				"<key>NSMicrophoneUsageDescription</key><string>x</string>\n" +
				"<!-- <key>NSCameraUsageDescription</key> -->\n</dict>\n</plist>\n"), nil},
		{"the camera asked for", "Frame Fairy.app/Contents/Info.plist",
			[]byte(plistHead + "<key>NSMicrophoneUsageDescription</key><string>x</string>\n" +
				"<key>NSCameraUsageDescription</key><string>x</string>\n</dict>\n</plist>\n"),
			[]string{"asks for NSCameraUsageDescription"}},
		// A key deeper in the dictionary is no reason Info.plist gives.
		{"a key inside another", "Frame Fairy.app/Contents/Info.plist",
			[]byte(plistHead + "<key>CFBundleURLTypes</key><array><dict><key>NSScreenCaptureUsageDescription</key><string>x</string></dict></array>\n</dict>\n</plist>\n"),
			nil},
		// Any file is read for the names, since the app could hand one to
		// a program that runs it.
		{"a file that is no program", "Frame Fairy.app/Contents/Resources/LICENSE", []byte("CGEventTapCreate is named here"),
			[]string{"names CGEventTapCreate"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := inputsOf(c.file, c.data)
			if !slices.Equal(got, c.want) {
				t.Errorf("found %q, want %q", got, c.want)
			}
		})
	}
}

// The app never runs anything as the root user or with administrator
// rights, issue #751, and a build that could ask for them is never signed.
func TestWhatCouldAskForAdministratorRightsIsFound(t *testing.T) {
	with := func(change func(p *program)) []byte {
		p := app
		p.links = slices.Clone(app.links)
		p.dylibs = slices.Clone(app.dylibs)
		p.imports = slices.Clone(app.imports)
		change(&p)
		return p.bytes()
	}
	cases := []struct {
		name, file string
		data       []byte
		want       []string
	}{
		{"an administrator's password asked for", "framefairy-app",
			with(func(p *program) { p.imports = append(p.imports, "_AuthorizationExecuteWithPrivileges") }),
			[]string{"imports _AuthorizationExecuteWithPrivileges", "names AuthorizationExecuteWithPrivileges"}},
		{"a right asked of the system", "framefairy-app",
			with(func(p *program) { p.imports = append(p.imports, "_AuthorizationCreate", "_AuthorizationCopyRights") }),
			[]string{"imports _AuthorizationCopyRights", "imports _AuthorizationCreate",
				"names AuthorizationCopyRights", "names AuthorizationCreate"}},
		{"a helper installed to run as root", "llama-server",
			with(func(p *program) { p.links, p.dylibs = nil, nil; p.imports = []string{"_SMJobBless"} }),
			[]string{"imports _SMJobBless", "names SMJobBless"}},
		// An Objective-C method is called by its name, so it is only ever
		// text in the program.
		{"a daemon of SMAppService, by name", "framefairy-app",
			with(func(p *program) { p.text += "daemonServiceWithPlistName:" }),
			[]string{"names daemonServiceWithPlistName"}},
		{"AppleScript as an administrator", "ffmpeg",
			with(func(p *program) {
				p.links, p.dylibs = nil, nil
				p.text = `do shell script "x" with administrator privileges`
			}),
			[]string{"names with administrator privileges"}},
		{"sudo", "framefairy-frames",
			with(func(p *program) { p.links, p.dylibs = nil, nil; p.text = "/usr/bin/sudo" }),
			[]string{"names /usr/bin/sudo"}},
		// A script is no program, and the app could still run it through
		// /bin/sh.
		{"a script that asks as an administrator", "Frame Fairy.app/Contents/Resources/helper.sh",
			[]byte("#!/bin/sh\nosascript -e 'do shell script \"x\" with administrator privileges'\n"),
			[]string{"names with administrator privileges"}},
		{"a script that runs sudo", "Frame Fairy.app/Contents/Resources/helper.sh",
			[]byte("#!/bin/sh\n/usr/bin/sudo true\n"),
			[]string{"names /usr/bin/sudo"}},
		// What the app links today and looks alike: Go's os/exec imports
		// setuid and setgid, which only give rights up, Wails opens the
		// app at login as the person with mainAppService, and Go's
		// runtime keeps its sudog.
		{"what the app links today", "framefairy-app",
			with(func(p *program) {
				p.imports = append(p.imports, "_setuid", "_setgid", "_OBJC_CLASS_$_SMAppService")
				p.text += "mainAppService runtime.adjustsudogs sudogcache"
			}), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := inputsOf(c.file, c.data)
			if !slices.Equal(got, c.want) {
				t.Errorf("found %q, want %q", got, c.want)
			}
		})
	}
}

// A file that starts like a program but that Go cannot read as one hides
// its libraries, imports and entitlements, and macOS's loader may still
// run it, so it is refused. A file that starts like nothing is read for
// names and nothing more, the way a licence or the icon is.
func TestAFileThatStartsLikeAProgramButIsNoneIsFound(t *testing.T) {
	t.Parallel()
	torn := app.bytes()[:40]
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"a program cut short", torn, "starts like a program but cannot be read as one"},
		{"a 32-bit program of nothing", append([]byte{0xce, 0xfa, 0xed, 0xfe}, make([]byte, 12)...), "starts like a program but cannot be read as one"},
		{"a universal file of nothing", append([]byte{0xca, 0xfe, 0xba, 0xbe}, 0, 0, 0, 9), "starts like a program but cannot be read as one"},
		{"a 64-bit universal file, which Go cannot read", append([]byte{0xca, 0xfe, 0xba, 0xbf}, 0, 0, 0, 1), "starts like a program but cannot be read as one"},
		{"a licence", []byte("GNU LESSER GENERAL PUBLIC LICENSE\n"), ""},
		{"a file shorter than a magic number", []byte{0xcf, 0xfa}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := inputsOf("Frame Fairy.app/Contents/Resources/thing", c.data)
			if c.want == "" {
				if got != nil {
					t.Errorf("found %q in a file that is no program", got)
				}
				return
			}
			if len(got) != 1 || !strings.HasPrefix(got[0], c.want) {
				t.Errorf("found %q, want one finding that %s", got, c.want)
			}
		})
	}
}

// Every file of a build is read whole, all at once, so a zip that says
// it unpacks to more than mostUnpacked is refused before anything is
// read. It says so in a few bytes: the size is only what its header says.
//
// On the real disk: the release tool reads the build as a zip file.
func TestABuildThatSaysItIsTooBigIsNotRead(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, data := range theApp("main") {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	// A stored file whose header says it holds 5 GB, and holds 4 bytes.
	f, err := w.CreateRaw(&zip.FileHeader{Name: "Frame Fairy.app/Contents/Resources/bomb", Method: zip.Store,
		CompressedSize64: 4, UncompressedSize64: 5 << 30})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("bomb")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(t.TempDir(), "app.zip")
	if err := os.WriteFile(zipPath, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	err = checkInputs(zipPath)
	if err == nil || !strings.Contains(err.Error(), "unpacks to more than 4 GB") {
		t.Errorf("a build that says it holds 5 GB said %v", err)
	}
}

// A program marked set-user-ID or set-group-ID runs with its owner's
// rights, root's once it is installed by root, so a build that carries
// one is refused, whatever the program is.
//
// On the real disk: the release tool reads the build as a zip file.
func TestABuildWithAProgramThatRunsAsItsOwnerIsNotSigned(t *testing.T) {
	for _, mode := range []fs.FileMode{0o755 | fs.ModeSetuid, 0o755 | fs.ModeSetgid} {
		t.Run(mode.String(), func(t *testing.T) {
			var b bytes.Buffer
			w := zip.NewWriter(&b)
			for name, data := range theApp("main") {
				h := &zip.FileHeader{Name: name, Method: zip.Deflate}
				h.SetMode(0o644)
				if strings.HasSuffix(name, "/framefairy-app") {
					h.SetMode(mode)
				}
				f, err := w.CreateHeader(h)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := f.Write(data); err != nil {
					t.Fatal(err)
				}
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			zipPath := filepath.Join(t.TempDir(), "app.zip")
			if err := os.WriteFile(zipPath, b.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
			err := checkInputs(zipPath)
			if err == nil || !strings.Contains(err.Error(), "Frame Fairy.app/Contents/MacOS/framefairy-app: runs as its owner, set-user-ID or set-group-ID") {
				t.Errorf("a build whose app is %v said %v", mode, err)
			}
		})
	}
}

// What bundle writes as the app's Info.plist asks for nothing but the
// folders and the microphone, so a pull request that adds a reason for
// the camera or the screen fails here, before its build is refused.
func TestTheShippedInfoPlistAsksForNoInput(t *testing.T) {
	t.Parallel()
	for _, icon := range []bool{false, true} {
		plist := appbuild.InfoPlist("0.3.0-pr7.0123456", icon)
		keys, err := plistKeys(plist)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(keys, "NSMicrophoneUsageDescription") {
			t.Fatalf("read %q from it, which is not the app's Info.plist", keys)
		}
		if got := inputsOf("Frame Fairy.app/Contents/Info.plist", plist); got != nil {
			t.Errorf("the app's Info.plist %s", strings.Join(got, ", "))
		}
	}
}

// zipped is a zip of files, by name.
func zipped(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		f, err := w.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(files[n]); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// theApp is a build of the app for a channel that watches nothing.
func theApp(channel string) map[string][]byte {
	return map[string][]byte{
		"Frame Fairy.app/Contents/MacOS/framefairy-app": app.bytes(),
		"Frame Fairy.app/Contents/Info.plist": []byte(plistHead +
			"<key>CFBundleName</key><string>Frame Fairy " + channel + "</string>\n</dict>\n</plist>\n"),
	}
}

// A build that could watch input fails the check the workflow runs
// before it signs, see TestTheBuildIsCheckedBeforeTheKeyIsThere in
// internal/workflows, so no entry is written for it and no app is
// offered it.
//
// On the real disk: the release tool reads the zip as a file.
func TestABuildThatCouldWatchInputFailsTheCheck(t *testing.T) {
	t.Parallel()
	files := theApp("main")
	watcher := app
	watcher.imports = append(slices.Clone(app.imports), "_CGWindowListCreateImage")
	files["Frame Fairy.app/Contents/MacOS/framefairy-app"] = watcher.bytes()
	zipPath := filepath.Join(t.TempDir(), "app.zip")
	if err := os.WriteFile(zipPath, zipped(t, files), 0o644); err != nil {
		t.Fatal(err)
	}
	err := check([]string{"-zip", zipPath})
	if err == nil || !strings.Contains(err.Error(), "Frame Fairy.app/Contents/MacOS/framefairy-app: imports _CGWindowListCreateImage") {
		t.Errorf("checking a build that imports CGWindowListCreateImage said %v", err)
	}
	// The app as it is passes.
	clean := filepath.Join(t.TempDir(), "app.zip")
	if err := os.WriteFile(clean, zipped(t, theApp("main")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := check([]string{"-zip", clean}); err != nil {
		t.Errorf("checking the app as it is said %v", err)
	}
}

// A branch's build is bytes nobody has reviewed, and the names of the
// libraries it links are read by hand from its load commands, so whatever
// a program holds is read without a panic.
func FuzzInputsOf(f *testing.F) {
	f.Add(app.bytes())
	f.Add(program{links: app.links, dylibs: []machotest.Dylib{{Cmd: machotest.LoadWeakDylib, Name: "/usr/lib/libz.1.dylib"}}}.bytes())
	f.Add(fat(app, program{cpu: 0x01000007, dylibs: []machotest.Dylib{{Cmd: machotest.ReexportDylib, Name: "x"}}}))
	f.Fuzz(func(t *testing.T, data []byte) {
		_ = inputsOf("framefairy-app", data)
	})
}
