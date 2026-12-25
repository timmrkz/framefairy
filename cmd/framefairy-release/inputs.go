package main

// The app must never read keys typed into other apps, or watch the screen
// or the camera, issue #369, and never runs anything as the root user or
// with administrator rights, issue #751. macOS asks the person before any
// of that works, so what is checked here is that a build never asks: a
// build that can is refused before it is signed, and no app installs a
// build that is not signed, see updates.Verify. check runs from main, see
// publish.yml, so these lists are main's, and a branch that changes them
// changes nothing about how its own build is judged. It runs in a step of
// its own, before the step that holds the update key: what it reads is a
// branch's build, bytes nobody has reviewed, and nothing needs the key
// until the reading is done.
//
// What this cannot catch is code that hides the name it looks up, built
// from pieces at run time. Then macOS is the wall that holds: none of
// these inputs works without the person allowing it in System Settings.

import (
	"archive/zip"
	"bytes"
	"debug/macho"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// watching are the functions and the Objective-C classes that read input
// meant for other apps or watch the screen or the camera. Each is refused
// as an import, and as text anywhere in a program, which catches one looked
// up by name at run time, with dlsym or NSClassFromString.
// RegisterEventHotKey is not one of them: Wails links it for global
// shortcuts, which take only the keys they are registered for, and the app
// registers none, see TestWhatCouldWatchInputIsFound.
var watching = []string{
	// Every key and click of every app, with Input Monitoring. AppKit's
	// global monitor and Carbon's event monitor are the same reach through
	// the frameworks the app links anyway. A local monitor, which Wails
	// uses, sees only what is sent to the app itself.
	"CGEventTapCreate", "CGEventTapCreateForPid", "CGRequestListenEventAccess",
	"addGlobalMonitorForEventsMatchingMask", "GetEventMonitorTarget",
	"IOHIDManagerOpen", "IOHIDDeviceRegisterInputValueCallback",
	// Other apps' windows and what is typed into them, with Accessibility.
	"AXIsProcessTrusted", "AXIsProcessTrustedWithOptions", "AXUIElementCreateSystemWide",
	// The screen, with Screen Recording.
	"CGWindowListCreateImage", "CGDisplayStreamCreate", "SCStream", "SCShareableContent",
	// The camera.
	"AVCaptureDevice",
}

// raising are the ways a program on a Mac gets administrator rights, or
// runs something as the root user: the Authorization calls that ask for
// an administrator's password, a helper installed to run as root with
// SMJobBless or as a daemon of SMAppService, AppleScript's "with
// administrator privileges", and sudo. Each is refused the way watching
// is, as an import and as text anywhere in a program.
//
// Some look alike and stay. SMAppService's mainAppService, which Wails
// links to open the app at login, runs it as the person. setuid and
// setgid, which Go's own os/exec imports on every Mac, and seteuid like
// them, only ever give rights up, unless the program was started with
// more than the person's, which a file of the build marked set-user-ID
// would be, see setID. sudo
// is named by its path, because "sudo" is a word inside Go's own runtime,
// its sudog.
var raising = []string{
	"AuthorizationExecuteWithPrivileges", "AuthorizationCreate", "AuthorizationCopyRights",
	"SMJobBless", "daemonServiceWithPlistName",
	"with administrator privileges", "/usr/bin/sudo",
}

// setID are the bits of a file's mode that make whatever runs it run as
// the file's owner or group, root's when it was installed by root.
const setID = fs.ModeSetuid | fs.ModeSetgid

// linked are the libraries each program of the app links, by the name of
// its file. A library not on its list, ScreenCaptureKit, AVFoundation or
// IOKit for the keyboard's own reports, fails until the list is changed on
// main, in a pull request that says why. A program not on the list fails
// the same way.
//
// The app links CoreServices since Wails 3.1.0: a global shortcut on a
// letter finds the key that types it in the keyboard layout in use, with
// UCKeyTranslate and LMGetKbdType. They read the layout's table and see
// no key that is pressed.
//
// The app links Metal to ask how much memory the graphics side of a Mac
// may use at once, recommendedMaxWorkingSetSize, so a local model is
// judged by what llama-server can keep there. It draws nothing with it.
//
// The app links ServiceManagement and UniformTypeIdentifiers weakly, as
// Wails 3.1.0 does: SMAppService to open an app at login as the person,
// see raising, and UTType to name the kinds of file a dialog takes.
// Neither reads input.
var linked = map[string][]string{
	"framefairy-app": {
		"/System/Library/Frameworks/AppKit.framework/Versions/C/AppKit",
		"/System/Library/Frameworks/Carbon.framework/Versions/A/Carbon",
		"/System/Library/Frameworks/Cocoa.framework/Versions/A/Cocoa",
		"/System/Library/Frameworks/CoreFoundation.framework/Versions/A/CoreFoundation",
		"/System/Library/Frameworks/CoreServices.framework/Versions/A/CoreServices",
		"/System/Library/Frameworks/CoreGraphics.framework/Versions/A/CoreGraphics",
		"/System/Library/Frameworks/Foundation.framework/Versions/C/Foundation",
		"/System/Library/Frameworks/Metal.framework/Versions/A/Metal",
		"/System/Library/Frameworks/QuartzCore.framework/Versions/A/QuartzCore",
		"/System/Library/Frameworks/Security.framework/Versions/A/Security",
		"/System/Library/Frameworks/ServiceManagement.framework/Versions/A/ServiceManagement",
		"/System/Library/Frameworks/UniformTypeIdentifiers.framework/Versions/A/UniformTypeIdentifiers",
		"/System/Library/Frameworks/WebKit.framework/Versions/A/WebKit",
		"/usr/lib/libSystem.B.dylib", "/usr/lib/libobjc.A.dylib", "/usr/lib/libresolv.9.dylib",
		"@rpath/libonnxruntime.dylib", "@rpath/libsherpa-onnx-c-api.dylib",
	},
	"framefairy-frames": {
		"/System/Library/Frameworks/ApplicationServices.framework/Versions/A/ApplicationServices",
		"/System/Library/Frameworks/AudioToolbox.framework/Versions/A/AudioToolbox",
		"/System/Library/Frameworks/CoreAudio.framework/Versions/A/CoreAudio",
		"/System/Library/Frameworks/CoreFoundation.framework/Versions/A/CoreFoundation",
		"/System/Library/Frameworks/CoreMedia.framework/Versions/A/CoreMedia",
		"/System/Library/Frameworks/CoreServices.framework/Versions/A/CoreServices",
		"/System/Library/Frameworks/CoreText.framework/Versions/A/CoreText",
		"/System/Library/Frameworks/CoreVideo.framework/Versions/A/CoreVideo",
		"/System/Library/Frameworks/Security.framework/Versions/A/Security",
		"/System/Library/Frameworks/VideoToolbox.framework/Versions/A/VideoToolbox",
		"/usr/lib/libSystem.B.dylib", "/usr/lib/libiconv.2.dylib", "/usr/lib/libresolv.9.dylib", "/usr/lib/libz.1.dylib",
	},
	"ffmpeg":  ffmpegLinks,
	"ffprobe": ffmpegLinks,
	"llama-server": {
		"/System/Library/Frameworks/Accelerate.framework/Versions/A/Accelerate",
		"/System/Library/Frameworks/CoreFoundation.framework/Versions/A/CoreFoundation",
		"/System/Library/Frameworks/Foundation.framework/Versions/C/Foundation",
		"/System/Library/Frameworks/Metal.framework/Versions/A/Metal",
		"/System/Library/Frameworks/MetalKit.framework/Versions/A/MetalKit",
		"/usr/lib/libSystem.B.dylib", "/usr/lib/libc++.1.dylib", "/usr/lib/libobjc.A.dylib",
	},
	"libonnxruntime.dylib": {
		"/System/Library/Frameworks/CoreFoundation.framework/Versions/A/CoreFoundation",
		"/System/Library/Frameworks/CoreML.framework/Versions/A/CoreML",
		"/System/Library/Frameworks/Foundation.framework/Versions/C/Foundation",
		"/usr/lib/libSystem.B.dylib", "/usr/lib/libc++.1.dylib", "/usr/lib/libiconv.2.dylib", "/usr/lib/libobjc.A.dylib",
	},
	"libsherpa-onnx-c-api.dylib": {
		"/usr/lib/libSystem.B.dylib", "/usr/lib/libc++.1.dylib", "@rpath/libonnxruntime.dylib",
	},
	"libsherpa-onnx-cxx-api.dylib": {
		"/usr/lib/libSystem.B.dylib", "/usr/lib/libc++.1.dylib", "@rpath/libonnxruntime.dylib", "@rpath/libsherpa-onnx-c-api.dylib",
	},
}

var ffmpegLinks = []string{
	"/System/Library/Frameworks/ApplicationServices.framework/Versions/A/ApplicationServices",
	"/System/Library/Frameworks/AudioToolbox.framework/Versions/A/AudioToolbox",
	"/System/Library/Frameworks/CoreAudio.framework/Versions/A/CoreAudio",
	"/System/Library/Frameworks/CoreFoundation.framework/Versions/A/CoreFoundation",
	"/System/Library/Frameworks/CoreMedia.framework/Versions/A/CoreMedia",
	"/System/Library/Frameworks/CoreServices.framework/Versions/A/CoreServices",
	"/System/Library/Frameworks/CoreText.framework/Versions/A/CoreText",
	"/System/Library/Frameworks/CoreVideo.framework/Versions/A/CoreVideo",
	"/System/Library/Frameworks/VideoToolbox.framework/Versions/A/VideoToolbox",
	"/usr/lib/libSystem.B.dylib", "/usr/lib/libiconv.2.dylib", "/usr/lib/libz.1.dylib",
}

// asks are the reasons Info.plist may give the person for what the app
// asks to reach: the four folders a video is opened from, and the
// microphone, for Dictate on Report a Problem. A new one, the camera or
// the screen, fails.
var asks = []string{
	"NSDesktopFolderUsageDescription", "NSDocumentsFolderUsageDescription",
	"NSDownloadsFolderUsageDescription", "NSRemovableVolumesUsageDescription",
	"NSMicrophoneUsageDescription",
}

// entitled are the entitlements a program may be signed with: the
// microphone, for Dictate, and nothing else. Above all not the camera,
// Apple events, or what lets other code into the app, library validation
// turned off, the dyld environment or get-task-allow.
var entitled = []string{"com.apple.security.device.audio-input"}

// mostUnpacked is the most the files of a build may hold together once
// they are unpacked. Every file is read whole and all of them at once, so
// a zip that says it holds more would fill the runner's memory before a
// single file was judged. A build holds about 160 MB today. Go's zip
// reader fails a file that unpacks to more than it says it holds, so the
// sizes the zip says are the sizes read.
const mostUnpacked = 4 << 30

// checkInputs reads every file of the zip and says everything in it that
// could read input meant for other apps, watch the screen or the camera,
// or ask for administrator rights.
func checkInputs(zipPath string) error {
	z, err := zip.OpenReader(zipPath)
	if err != nil {
		return unreadable(fmt.Errorf("the build is not a zip: %w", err))
	}
	defer z.Close()
	var total uint64
	for _, f := range z.File {
		total += f.UncompressedSize64
		if total > mostUnpacked || total < f.UncompressedSize64 {
			return refusal{fmt.Errorf("the build says it unpacks to more than %d GB, so it is not read and not signed", mostUnpacked>>30)}
		}
	}
	// Each file is unpacked and read on its own goroutine: unpacking is
	// most of the time, and the programs of the app are five of about the
	// same size.
	type read struct {
		found []string
		err   error
	}
	reads := make([]read, len(z.File))
	var wg sync.WaitGroup
	for i, f := range z.File {
		if f.Mode()&setID != 0 {
			reads[i].found = append(reads[i].found, f.Name+": runs as its owner, set-user-ID or set-group-ID")
		}
		if f.FileInfo().IsDir() {
			continue
		}
		wg.Go(func() {
			r, err := f.Open()
			if err != nil {
				reads[i].err = unreadable(fmt.Errorf("%s: %w", f.Name, err))
				return
			}
			data, err := io.ReadAll(r)
			r.Close()
			if err != nil {
				reads[i].err = unreadable(fmt.Errorf("%s: %w", f.Name, err))
				return
			}
			for _, p := range inputsOf(f.Name, data) {
				reads[i].found = append(reads[i].found, f.Name+": "+p)
			}
		})
	}
	wg.Wait()
	var found []string
	for _, r := range reads {
		if r.err != nil {
			return r.err
		}
		found = append(found, r.found...)
	}
	if len(found) > 0 {
		return refusal{fmt.Errorf("the build could read input meant for other apps, watch the screen or the camera, or ask for administrator rights, so it is not signed. If that is meant, the lists in cmd/framefairy-release/inputs.go change on main first, in a pull request that says why:\n  %s", strings.Join(found, "\n  "))}
	}
	return nil
}

// inputsOf says what in one file of the build could read input or ask
// for administrator rights, or nothing. Every file's bytes are read for
// the names, whatever the file is: a script the app runs through /bin/sh
// can say "with administrator privileges" as well as a program can.
func inputsOf(name string, data []byte) []string {
	var found []string
	for _, n := range slices.Concat(watching, raising) {
		if bytes.Contains(data, []byte(n)) {
			found = append(found, "names "+n)
		}
	}
	if path.Base(name) == "Info.plist" {
		keys, err := plistKeys(data)
		if err != nil {
			return append(found, fmt.Sprintf("cannot be read: %v", err))
		}
		for _, k := range keys {
			if strings.HasPrefix(k, "NS") && strings.HasSuffix(k, "UsageDescription") && !slices.Contains(asks, k) {
				found = append(found, "asks for "+k)
			}
		}
		return found
	}
	files, err := archesOf(data)
	if err != nil {
		// Its libraries, imports and entitlements cannot be read, and
		// macOS's loader may still run it.
		return append(found, err.Error())
	}
	for _, a := range files {
		found = append(found, machoInputs(path.Base(name), a.f, a.data)...)
	}
	slices.Sort(found)
	return slices.Compact(found)
}

// startsLikeAProgram says whether data starts with one of the numbers a
// Mach-O file starts with, a program, a library or a universal file of
// them, either way round. A universal file is 0xcafebabe, which a Java
// class starts with too. A build of the app holds none, and one that is
// refused for it is a build that needs a look.
func startsLikeAProgram(data []byte) bool {
	if len(data) < 4 {
		return false
	}
	for _, magic := range []uint32{macho.Magic32, macho.Magic64, macho.MagicFat, 0xcafebabf} {
		if binary.BigEndian.Uint32(data) == magic || binary.LittleEndian.Uint32(data) == magic {
			return true
		}
	}
	return false
}

// machoInputs says what one program, or one architecture of it, imports,
// links or is entitled to that could read input or ask for administrator
// rights.
func machoInputs(base string, f *macho.File, data []byte) []string {
	var found []string
	syms, err := f.ImportedSymbols()
	if err != nil {
		found = append(found, fmt.Sprintf("its imports cannot be read: %v", err))
	}
	for _, s := range syms {
		bare := strings.TrimPrefix(strings.TrimPrefix(s, "_"), "OBJC_CLASS_$_")
		if slices.Contains(watching, bare) || slices.Contains(raising, bare) {
			found = append(found, "imports "+s)
		}
	}
	libs, err := linkedLibraries(f)
	if err != nil {
		found = append(found, fmt.Sprintf("its libraries cannot be read: %v", err))
	}
	known, ok := linked[base]
	for _, l := range libs {
		if !ok {
			found = append(found, "is a program the list of linked libraries does not know, and links "+l)
		} else if !slices.Contains(known, l) {
			found = append(found, "links "+l)
		}
	}
	keys, err := entitlements(f, data)
	if err != nil {
		found = append(found, fmt.Sprintf("its signature cannot be read: %v", err))
	}
	for _, k := range keys {
		if !slices.Contains(entitled, k) {
			found = append(found, "is entitled to "+k)
		}
	}
	return found
}

// entitlements are the keys of what the program was signed as entitled
// to, from the code signature codesign writes into it, or none when it
// was signed without any or not at all. They are the XML blob, slot 5.
func entitlements(f *macho.File, data []byte) ([]string, error) {
	blob, err := signatureBlob(f, data, 5, 0xfade7171)
	if err != nil || blob == nil {
		return nil, err
	}
	return plistKeys(blob[8:])
}

// signatureBlob is the blob in one slot of the code signature codesign
// writes into a program, header and all, or nil when the program has no
// signature or nothing in that slot. The signature is a blob of blobs,
// big-endian whatever the program is.
func signatureBlob(f *macho.File, data []byte, slot, magic uint32) ([]byte, error) {
	const codeSignature = 0x1d
	be := binary.BigEndian
	for _, l := range f.Loads {
		raw := l.Raw()
		if len(raw) < 16 || f.ByteOrder.Uint32(raw) != codeSignature {
			continue
		}
		off, size := uint64(f.ByteOrder.Uint32(raw[8:])), uint64(f.ByteOrder.Uint32(raw[12:]))
		if off+size > uint64(len(data)) || size < 12 {
			return nil, errors.New("it reaches past the end of the file")
		}
		sig := data[off : off+size]
		if be.Uint32(sig) != 0xfade0cc0 {
			return nil, errors.New("it is no blob of blobs")
		}
		count := uint64(be.Uint32(sig[8:]))
		if 12+8*count > size {
			return nil, errors.New("its index reaches past its end")
		}
		for i := range count {
			kind, at := be.Uint32(sig[12+8*i:]), uint64(be.Uint32(sig[16+8*i:]))
			if kind != slot {
				continue
			}
			if at+8 > size || be.Uint32(sig[at:]) != magic {
				return nil, fmt.Errorf("its slot %d is not where its index says", slot)
			}
			end := at + uint64(be.Uint32(sig[at+4:]))
			if end > size || end < at+8 {
				return nil, fmt.Errorf("its slot %d reaches past its end", slot)
			}
			return sig[at:end], nil
		}
	}
	return nil, nil
}

// arch is one architecture of a program with its own bytes: the offsets
// inside one, like where its signature is, count from the start of its
// slice.
type arch struct {
	f    *macho.File
	data []byte
}

// archesOf are the architectures of a program, one for a thin one, or
// none for a file that is no program. A file that starts like a program
// but cannot be read as one is an error, because macOS's loader may still
// run it.
func archesOf(data []byte) ([]arch, error) {
	if fat, err := macho.NewFatFile(bytes.NewReader(data)); err == nil {
		var files []arch
		for _, a := range fat.Arches {
			end := uint64(a.Offset) + uint64(a.Size)
			if end > uint64(len(data)) {
				return nil, fmt.Errorf("its %v part reaches past the end of the file", a.Cpu)
			}
			files = append(files, arch{a.File, data[a.Offset:end]})
		}
		return files, nil
	}
	f, err := macho.NewFile(bytes.NewReader(data))
	if err == nil {
		return []arch{{f, data}}, nil
	}
	if startsLikeAProgram(data) {
		return nil, fmt.Errorf("starts like a program but cannot be read as one: %v", err)
	}
	return nil, nil
}

// bundleID is what the app is, to macOS, and what it is signed as.
const bundleID = "com.framefairy.app"

// insideApp says whether a name in the build's zip lies inside the .app,
// the one entry at its top.
func insideApp(name string) bool {
	clean := path.Clean(name)
	return filepath.IsLocal(clean) && !strings.Contains(name, "\\") &&
		(clean == appName || strings.HasPrefix(clean, appName+"/"))
}

// tidy sorts what was found and says each once.
func tidy(found []string) []string {
	if len(found) == 0 {
		return nil
	}
	slices.Sort(found)
	return slices.Compact(found)
}

// plistKeys are the keys of the dictionary at the top of a property list
// in XML, which is how Info.plist and the entitlements are written.
// Comments are no keys.
func plistKeys(data []byte) ([]string, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = false
	var keys []string
	depth := 0
	for {
		t, err := d.Token()
		if err == io.EOF {
			return keys, nil
		}
		if err != nil {
			return nil, err
		}
		switch e := t.(type) {
		case xml.StartElement:
			depth++
			// plist, then dict, then the dictionary's own keys.
			if e.Name.Local == "key" && depth == 3 {
				var k string
				if err := d.DecodeElement(&k, &e); err != nil {
					return nil, err
				}
				keys = append(keys, strings.TrimSpace(k))
				depth--
			}
		case xml.EndElement:
			depth--
		}
	}
}

// dylibLoads are the load commands that name a library a program links:
// LC_LOAD_DYLIB, and LC_LOAD_WEAK_DYLIB, LC_REEXPORT_DYLIB,
// LC_LAZY_LOAD_DYLIB and LC_LOAD_UPWARD_DYLIB, which Go's
// ImportedLibraries skips. A library linked weakly loads all the same
// when the Mac has it, so each is held to the list.
var dylibLoads = []uint32{0xc, 0x80000018, 0x8000001f, 0x20, 0x80000023}

// linkedLibraries are the names of the libraries a program links, by any
// of dylibLoads, in the order of its load commands. A name is read from
// where its command says it starts to its first zero.
func linkedLibraries(f *macho.File) ([]string, error) {
	var libs []string
	for _, l := range f.Loads {
		raw := l.Raw()
		if len(raw) < 12 || !slices.Contains(dylibLoads, f.ByteOrder.Uint32(raw)) {
			continue
		}
		at := f.ByteOrder.Uint32(raw[8:])
		if at < 12 || at >= uint32(len(raw)) {
			return libs, fmt.Errorf("a library's name starts at %d, outside its load command of %d bytes", at, len(raw))
		}
		name, _, _ := bytes.Cut(raw[at:], []byte{0})
		libs = append(libs, string(name))
	}
	return libs, nil
}
