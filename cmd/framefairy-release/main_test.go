package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"framefairy/internal/appbuild"
	"framefairy/updates"
)

// This program signs what every app installs, so what it signs has to be
// what the app takes, and what it refuses has to stay refused. Nothing here
// makes a key: on a Mac that would put a private half on the clipboard.

// release is a folder shaped like the repository, as far as this program
// reads it, with a key in it, and FRAMEFAIRY_UPDATE_KEY set to its private
// half. It returns the key.
//
// On the real disk: the release tool reads the public key from its file in the repository.
func release(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(publicKeyFile), 0o755); err != nil {
		t.Fatal(err)
	}
	pub := base64.StdEncoding.EncodeToString(public)
	if err := os.WriteFile(publicKeyFile, []byte(pub+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FRAMEFAIRY_UPDATE_KEY", base64.StdEncoding.EncodeToString(private.Seed()))
	return private
}

// signed signs a zip for a channel and returns where its entry was written.
//
// On the real disk: the release tool reads the zip and writes the entry as files.
func signed(t *testing.T, channel, name string) string {
	t.Helper()
	zip := filepath.Join(t.TempDir(), "app.zip")
	if err := os.WriteFile(zip, zipped(t, theApp(channel)), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), channel+".json")
	err := sign([]string{"-zip", zip, "-channel", channel, "-name", name, "-version", "0.1.0-main.abc1234",
		"-commit", "abc1234def56", "-url", "https://example.com/" + channel + ".zip", "-out", out})
	if err != nil {
		t.Fatalf("signing %s: %v", channel, err)
	}
	return out
}

// On the real disk: the entry is a file the release tool wrote.
func readBuild(t *testing.T, path string) updates.Build {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var b updates.Build
	if err := json.Unmarshal(data, &b); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestASignedBuildIsOneTheAppTakes(t *testing.T) {
	private := release(t)
	b := readBuild(t, signed(t, "main", "main"))
	if err := b.Check(); err != nil {
		t.Fatalf("the entry does not pass the app's own check: %v", err)
	}
	if err := updates.Verify(private.Public().(ed25519.PublicKey), b); err != nil {
		t.Fatalf("the signature does not hold: %v", err)
	}
	sum := sha256.Sum256(zipped(t, theApp("main")))
	if b.SHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("the checksum is %s, not the zip's", b.SHA256)
	}
}

func TestALongTitleIsShortened(t *testing.T) {
	release(t)
	b := readBuild(t, signed(t, "pr-58", "#58 "+strings.Repeat("ä", 300)))
	if n := len([]rune(b.Name)); n != 100 || !strings.HasSuffix(b.Name, "…") {
		t.Errorf("the name is %d characters: %q", n, b.Name)
	}
}

func TestAKeyThatIsNotThePairIsRefused(t *testing.T) {
	release(t)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	t.Setenv("FRAMEFAIRY_UPDATE_KEY", base64.StdEncoding.EncodeToString(other.Seed()))
	if _, _, err := keys(); err == nil {
		t.Fatal("a private key that is not the public key's half was taken")
	}
	t.Setenv("FRAMEFAIRY_UPDATE_KEY", "")
	if _, _, err := keys(); err == nil {
		t.Fatal("signing went ahead with no key at all")
	}
}

// On the real disk: the release tool reads the public key from its file.
func TestAnEmptyPublicKeyIsRefused(t *testing.T) {
	release(t)
	if err := os.WriteFile(publicKeyFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := keys(); err == nil {
		t.Fatal("a build was signed for a public key no app carries")
	}
}

// On the real disk: the public key the release tool keeps is a file.
func TestANewKeyIsNotMadeOverAnOldOne(t *testing.T) {
	release(t)
	before, _ := os.ReadFile(publicKeyFile)
	if err := makeKey(); err == nil {
		t.Fatal("a new key was made over the one every build trusts")
	}
	if after, _ := os.ReadFile(publicKeyFile); string(after) != string(before) {
		t.Error("the public key was changed")
	}
}

// On the real disk: the release tool reads the entries and writes the list as files.
func TestTheListLeavesOutWhatNoAppWouldTake(t *testing.T) {
	private := release(t)
	good := signed(t, "main", "main")
	pr := signed(t, "pr-58", "#58 Small things")

	// An entry signed with another key, the way a leaked or old key
	// would sign one.
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	forged := readBuild(t, pr)
	forged.Channel = "pr-59"
	digest, _ := hex.DecodeString(forged.SHA256)
	forged.Signature = updates.Sign(other, digest)
	forgedPath := filepath.Join(t.TempDir(), "forged.json")
	data, _ := json.Marshal(forged)
	if err := os.WriteFile(forgedPath, data, 0o644); err != nil {
		t.Fatal(err)
	}

	entries := map[string][]byte{}
	for _, f := range []string{good, pr, forgedPath} {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		entries[filepath.Base(f)] = data
	}
	l, err := makeList(entries, map[string]coming{"pr-58": {commit: "0123456789abcdef"}}, map[string]bool{"pr-58": true}, nil, nil,
		private.Public().(ed25519.PublicKey), time.Now(), io.Discard) //nolint:forbidigo // when the list says it was written, waits on nothing
	if err != nil {
		t.Fatalf("the app cannot read the list: %v", err)
	}
	var channels []string
	for _, b := range l.Channels {
		channels = append(channels, b.Channel)
	}
	if strings.Join(channels, " ") != "main pr-58" {
		t.Errorf("the list holds %v, want main and pr-58 and not the forged pr-59", channels)
	}
	if b, _ := l.Find("pr-58"); b.Newest != "0123456789ab" {
		t.Errorf("pr-58's newest commit is %q", b.Newest)
	}
	// A pull request that no longer merges into main is still listed, and
	// says so. Main never does.
	if b, _ := l.Find("pr-58"); !b.Conflict {
		t.Error("pr-58 no longer merges into main, and the list does not say so")
	}
	if b, _ := l.Find("main"); b.Conflict {
		t.Error("main is said to conflict with itself")
	}
	// When it was written, so the app can tell the newer of the list's two
	// copies.
	if age := time.Since(l.Written); l.Written.IsZero() || age < 0 || age > time.Minute { //nolint:forbidigo // reads when the list was written, waits on nothing
		t.Errorf("the list says it was written at %v", l.Written)
	}
}

// The list says which pull requests that are not open any more were
// merged and which closed, newest first and each once, so the app does
// not call a merged one closed.
func TestTheListSaysWhichPullRequestsWereMerged(t *testing.T) {
	t.Parallel()
	merged, closed := endedChannels([]endedPull{{46, true}, {50, true}, {46, true}, {12, false}, {0, false}})
	if got := strings.Join(merged, " "); got != "pr-50 pr-46" {
		t.Errorf("merged %q, want pr-50 pr-46", got)
	}
	if got := strings.Join(closed, " "); got != "pr-12" {
		t.Errorf("closed %q, want pr-12", got)
	}
}

// The Makefile runs the release tool only for the steps of the app's
// build, which the app is counted as built from, see buildSteps, and for
// the update key, which builds nothing. A step make ran that lived
// anywhere else in the tool would change the app with no build to follow.
//
// On the real disk: what this reads is the module's own Makefile and
// source.
func TestTheAppsBuildRunsOnlyItsSteps(t *testing.T) {
	t.Parallel()
	if _, err := os.Stat(filepath.Join("..", "..", buildSteps)); err != nil {
		t.Fatalf("the steps of the build are not in %s: %v", buildSteps, err)
	}
	makefile, err := os.ReadFile(filepath.Join("..", "..", "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(makefile), "\nRELEASE = CGO_ENABLED=0 $(GO) run ./cmd/framefairy-release\n") {
		t.Fatal("the Makefile's RELEASE is no longer this tool")
	}
	ran := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?:\$\(RELEASE\)|run \./cmd/framefairy-release) (\S+)`).FindAllStringSubmatch(string(makefile), -1) {
		ran[m[1]] = true
		if _, step := appbuild.Steps[m[1]]; !step && m[1] != "key" {
			t.Errorf("the Makefile runs framefairy-release %s, which is no step of the build in %s", m[1], buildSteps)
		}
	}
	for name := range appbuild.Steps {
		if !ran[name] {
			t.Errorf("the step %s is never run by the Makefile", name)
		}
	}
}
