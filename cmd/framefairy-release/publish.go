package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"framefairy/updates"
)

// publish uploads a signed build and its entry to the release dev, and
// marks a pull request's commit ready to update to.
//
// The zip goes up first and the entry only once it is there, because the
// app reads the entry of the channel it follows and would be offered a
// build it cannot download yet.
//
// The commit is marked here, the moment the entry is up, and not when the
// list is written: the list shares its queue with the lists of other
// runs, GitHub keeps one waiting job a queue and cancels the one before,
// and a cancelled list took the mark with it. The app reads the entry of
// the channel it follows, so the build is there to update to once the
// entry is up, whenever the list follows.
//
// A build pack wrote, in the folder packed, also uploads what an app that
// knows parts downloads: every piece the release does not hold yet, then
// the zip, the stored zip packed with zstd and the parts, then the entry.
// The stored zip itself is never uploaded, see pack.go. A piece is named
// by the SHA-256 of the file it holds, so one that is there already is the
// same file and stays.
//
// The patches go up last, so a build is on the Updates page without
// waiting for them. Its parts name them already, and an app that finds one
// missing takes that file's piece instead. So a patch that does not go up
// is a warning and no failure.
func publish(gh gitHub, zipPath, zipName, packed, entryPath, channel, commit string, again bool, log io.Writer) error {
	zip, err := os.ReadFile(zipPath)
	if err != nil {
		return err
	}
	entry, err := os.ReadFile(entryPath)
	if err != nil {
		return err
	}
	var parts []byte
	var patches []string
	if packed != "" {
		if parts, patches, err = uploadPieces(gh, packed); err != nil {
			return err
		}
	}
	if err := gh.upload(zipName, zip); err != nil {
		return err
	}
	if parts != nil {
		whole, err := os.ReadFile(filepath.Join(packed, packedWhole))
		if err != nil {
			return err
		}
		if err := gh.upload(updates.PackedName(zipName), whole); err != nil {
			return err
		}
		if err := gh.upload(updates.PartsName(zipName), parts); err != nil {
			return err
		}
	}
	if err := gh.upload("channel-"+channel+".json", entry); err != nil {
		return err
	}
	// This workflow runs from main, so its checks show on main's commit
	// and not on the pull request. The pull request learns its build is
	// ready from a status on the commit that was built. main's commits
	// carry no mark, but for one whose publish failed and is tried again,
	// which publish-next marked Being published: it says it is up.
	if channel != "main" || again {
		if err := gh.setReady(commit, "success", "On the Updates page as "+channel, ""); err != nil {
			return err
		}
	}
	for _, name := range patches {
		file, err := os.ReadFile(filepath.Join(packed, name))
		if err == nil {
			err = gh.uploadNew(name, file)
		}
		if err != nil {
			fmt.Fprintf(log, "::warning::%s did not go up, so an app takes the piece of that file instead: %v\n", name, err)
		}
	}
	return nil
}

// uploadPieces uploads every piece of the build pack wrote to packed that
// the release does not hold yet, and hands back its parts and the names of
// the patches the release lacks. A patch is named by the two files it goes
// between, so one that is there already is the same patch.
//
// The same file is not always the same size packed: a newer zstd package
// packs it into other bytes. The app refuses a piece of another size than
// the parts say, so the parts handed back name what the release holds, see
// sizedAs.
func uploadPieces(gh gitHub, packed string) (parts []byte, patches []string, err error) {
	data, err := os.ReadFile(filepath.Join(packed, partsFile))
	if err != nil {
		return nil, nil, err
	}
	var p updates.Parts
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, nil, err
	}
	all, err := gh.assets()
	if err != nil {
		return nil, nil, err
	}
	there := map[string]int64{}
	for _, a := range all {
		there[a.name] = a.size
	}
	if sizedAs(&p, there) {
		if data, err = json.Marshal(p); err != nil {
			return nil, nil, err
		}
	}
	lacks := func(name string) bool {
		_, ok := there[name]
		there[name] = 0
		return !ok
	}
	for _, part := range p.Parts {
		if part.Bytes != nil {
			continue
		}
		for _, patch := range part.Patches {
			if name := updates.PatchName(patch.From, part.SHA256); lacks(name) {
				patches = append(patches, name)
			}
		}
		name := updates.PieceName(part.SHA256)
		if !lacks(name) {
			continue
		}
		file, err := os.ReadFile(filepath.Join(packed, name))
		if err != nil {
			return nil, nil, err
		}
		if err := gh.uploadNew(name, file); err != nil {
			return nil, nil, err
		}
	}
	return data, patches, nil
}

// sizedAs gives every piece and patch the release holds already the size
// it has there, and says whether one had another. A patch that then weighs
// no less than its piece goes, since the app takes no parts with one.
func sizedAs(p *updates.Parts, there map[string]int64) bool {
	changed := false
	sized := func(size *int64, name string) {
		if n := there[name]; n > 0 && n != *size {
			*size, changed = n, true
		}
	}
	for i := range p.Parts {
		part := &p.Parts[i]
		if part.Bytes != nil {
			continue
		}
		sized(&part.Packed, updates.PieceName(part.SHA256))
		for j := range part.Patches {
			sized(&part.Patches[j].Size, updates.PatchName(part.Patches[j].From, part.SHA256))
		}
		part.Patches = slices.DeleteFunc(part.Patches, func(pt updates.Patch) bool { return pt.Size >= part.Packed })
	}
	return changed
}

// refusedMark starts what a commit whose build was refused says. The next
// run reads it, see ready of restGitHub: any other failure is a publish
// that broke, and is tried again.
const refusedMark = "Not signed: "

// notPublished marks a commit whose build was not published, whatever
// failed: the check or the signer refused it, or a step on the way went
// wrong. The pull request shows why on the commit, and the channel list
// reads the mark, see comingOf.
// refusal is what check or sign wrote when they refused, if anything.
func notPublished(gh gitHub, commit string, refusal []byte, run string) error {
	why := "Not published: a step of its publishing failed, see the run"
	if text := strings.TrimSpace(string(refusal)); text != "" {
		why = refusedMark + firstFinding(text)
	}
	return gh.setReady(commit, "failure", why[:min(len(why), 140)], run)
}

// firstFinding is the first thing a refusal names, the first indented
// line of the list check gives, or its first line.
func firstFinding(text string) string {
	s := bufio.NewScanner(strings.NewReader(text))
	first := ""
	for s.Scan() {
		line := s.Text()
		if first == "" {
			first = line
		}
		if strings.HasPrefix(line, "  ") {
			return strings.TrimSpace(line)
		}
	}
	return strings.TrimPrefix(first, "framefairy-release: ")
}

// refused keeps why a command refused a build in the file a later step
// reads, as well as saying it. Only a refusal is kept: a missing
// certificate, a full disk or Apple's time-stamp server not answering says
// nothing about the build, so its publish broke and is tried again. Every
// error but the last of those was kept, and the build was given up for good.
func refused(file string, err error, w io.Writer) error {
	if file == "" || !isRefusal(err) {
		return err
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "%v\n", err)
	if werr := os.WriteFile(file, b.Bytes(), 0o644); werr != nil {
		fmt.Fprintf(w, "the refusal could not be kept in %s: %v\n", file, werr)
	}
	return err
}
