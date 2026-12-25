// Package updates is how the app finds, checks and fetches a newer build of
// itself. The swap is Wails' updater's, pkg/updater: this package is the
// source it reads from, the channel list, and the signing the build
// workflow does on the other end. See docs/UPDATES.md.
//
// A channel is main or one pull request. The build workflow publishes each
// channel's newest build of the app as a zip, and one small public file,
// the channel list, says for every channel which build that is, where it
// is, and its checksum and signature. The app fetches that one file. It
// never asks GitHub's API and has no idea what a pull request is.
//
// The channel list is untrusted: anybody on the way could change it. What
// makes a build safe to install is the signature, made with a key only the
// build workflow holds, over the SHA-256 of the zip. The public half is
// built into the app and Wails' updater checks it before anything is
// unpacked, so a list that points somewhere else can only point at a file
// that fails.
package updates

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// Repository is where the app's code and its builds live.
const Repository = "https://github.com/timmrkz/framefairy"

// ListCopies are the two copies of the channel list, where every
// development build looks for it: files of the release called dev in this
// repository, which the publish workflow writes again whenever a channel
// gets a new build. GitHub cannot replace a release file in one step, so a
// list replaced at one address is missing for a moment, and for as long
// again as GitHub takes to serve the new one. The workflow writes the list
// to the older copy each time and leaves the newer alone, so one is always
// there.
var ListCopies = []string{
	Repository + "/releases/download/dev/channels-a.json",
	Repository + "/releases/download/dev/channels-b.json",
}

// EntriesURL is the folder of the release called dev, where each channel
// has its own entry, channel-<channel>.json, uploaded with its build. The
// list is written from the entries after that, so an entry can be newer
// than the list for a while, see Source.fresher.
const EntriesURL = Repository + "/releases/download/dev/"

// CommitURL is the page of a commit of this repository, or empty when
// what it is given is not a commit.
func CommitURL(commit string) string {
	if !commitPattern.MatchString(commit) {
		return ""
	}
	return Repository + "/commit/" + commit
}

// MaxList is the most a channel list may weigh. A few hundred bytes a
// channel, so this is room for thousands.
const MaxList = 1 << 20

// MaxBuild is the most a build may weigh. The app with ffmpeg, llama-server
// and the speech libraries in it is a few hundred megabytes.
const MaxBuild = 2 << 30

// Build is one channel's newest build, as the channel list has it.
type Build struct {
	// Channel is main or pr- and the number of the pull request.
	Channel string `json:"channel"`
	// Name is what the app shows for the channel: main, or the pull
	// request's number and title.
	Name    string `json:"name"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
	// URL is where the zip is, which holds the app and nothing else.
	URL  string `json:"url"`
	Size int64  `json:"size"`
	// SHA256 is the checksum of the zip, in hex.
	SHA256 string `json:"sha256"`
	// Signature is Ed25519 over the SHA-256 of the zip, the raw 32 bytes,
	// in base64. That is what Wails' updater checks. Sparkle signs the
	// file itself, so the two cannot share a signature.
	Signature string `json:"signature"`
	// Claim is Ed25519 over what the entry says the build is: its channel,
	// version, commit, size and SHA-256 together, see ClaimMessage. The
	// signature above says only that a zip is one of ours, so any zip ever
	// signed could be offered under any channel and any version, an old
	// build of main as the newest, a pull request's as main. With the claim
	// it can only be offered as what it was signed as. An entry without
	// one is refused.
	Claim     string    `json:"claim,omitempty"`
	Published time.Time `json:"published"`
	// Made is when the run that built it was created, which a run made
	// again keeps, and Order is Ed25519 over the claim of the build as it
	// is installed and that time together, see OrderMessage. So a build
	// is known to be newer or older than another of its channel, and an
	// older one, an entry put back or a run of an old commit made again,
	// is never taken in place of a newer one, see Order. An entry without
	// them is refused.
	Made  time.Time `json:"made,omitzero"`
	Order string    `json:"order,omitempty"`
	// Stored is the same build as a zip that stores its files as they
	// are, signed and claimed on its own. An app that knows it installs
	// that zip, put together from its parts and the files it has, or
	// downloaded packed with zstd, see parts.go and whole.go. An app from
	// before it reads only the fields above, and downloads the zip at URL
	// as it always did. Nil for a build published without parts.
	Stored *Stored `json:"stored,omitempty"`
	// Newest is the channel's newest commit when that is not the one this
	// build was made from: a push whose build has not come yet. The build
	// is still the newest there is and can be installed, but it is not
	// what the channel holds now, so the app says so rather than offering
	// it as current. Empty when the build is the newest. It is not signed,
	// like everything else in the entry but the zip.
	Newest string `json:"newest,omitempty"`
	// NewestBuilt is when the build of Newest ended, while it waits for a
	// Mac on GitHub to sign and publish it, zero while it is still being
	// built, so waiting for a Mac does not read as a slow build. Not
	// signed either.
	NewestBuilt time.Time `json:"newestBuilt,omitzero"`
	// Unbuilt is the channel's newest commit when its build ended without
	// one, failed or cancelled, so this build is the one before it and no
	// newer one is coming until the build runs again. Without it the app
	// said Up to date while main's newest commit had no build. Empty when the build is the newest, or the newest
	// commit's build is still on its way, see Newest. Not signed either.
	Unbuilt string `json:"unbuilt,omitempty"`
	// Conflict is true when the channel is a pull request that no longer
	// merges into main. Its build is of the branch as it is, so it can
	// still be installed and tried, and the app says so beside its name.
	// GitHub runs no CI on such a pull request, so a build that works is
	// not yet one that was tested. Not signed either.
	Conflict bool `json:"conflict,omitempty"`
}

// Stored is a build as the zip that stores its files. Its parts are at
// PartsURL and the zip packed with zstd at PackedURL of the build's URL,
// beside the zip there.
type Stored struct {
	Size int64 `json:"size"`
	// SHA256, Signature and Claim are what they are for the build, of
	// this zip.
	SHA256    string `json:"sha256"`
	Signature string `json:"signature"`
	Claim     string `json:"claim"`
	// PackedSize is the size of the zip packed with zstd.
	PackedSize int64 `json:"packedSize"`
}

// AsStored is the build as the zip that stores its files, with that zip's
// size, checksum, signature and claim, when it was published with one.
// That is the zip an app that knows parts installs.
func (b Build) AsStored() (Build, bool) {
	if b.Stored == nil {
		return b, false
	}
	s := b
	s.Size, s.SHA256, s.Signature, s.Claim = b.Stored.Size, b.Stored.SHA256, b.Stored.Signature, b.Stored.Claim
	return s, true
}

// List is the channel list.
type List struct {
	Channels []Build `json:"channels"`
	// Written is when the workflow wrote the list, so the app can tell the
	// newer of its two copies, see ListCopies. Like everything in the
	// list it is untrusted: a copy that claims to be newer can only offer
	// builds that are signed, as any list can.
	Written time.Time `json:"written,omitzero"`
	// Merged and Closed are the pull requests that are not open any more,
	// by their channels, the ones merged and the ones closed without a
	// merge. A pull request leaves Channels when it stops being open, and
	// the app says which of the two became of the one it followed. A pull
	// request on neither, one that ended long ago or a list from before
	// they were written, is said to be not open any more. Untrusted like
	// the rest, and only ever shown.
	Merged []string `json:"merged,omitempty"`
	Closed []string `json:"closed,omitempty"`
	// Waiting are the open pull requests that have no build yet, so one
	// can be followed before its first build is there. A field of its
	// own, since an app from before it leaves out a channel without a
	// build, and reads no field it does not know.
	Waiting []Waiting `json:"waiting,omitempty"`
}

// Waiting is an open pull request with no build yet, as the channel list
// has it. Its first build is still to come, Newest, or its newest commit
// ended without one, Unbuilt, the way Build says both.
type Waiting struct {
	Channel     string    `json:"channel"`
	Name        string    `json:"name"`
	Newest      string    `json:"newest,omitempty"`
	NewestBuilt time.Time `json:"newestBuilt,omitzero"`
	Unbuilt     string    `json:"unbuilt,omitempty"`
	Conflict    bool      `json:"conflict,omitempty"`
}

// read keeps what w says that can be shown, and says whether it is a
// pull request at all.
func (w Waiting) read() (Waiting, bool) {
	if !ValidChannel(w.Channel) || w.Channel == "main" || !shownName(w.Name) {
		return Waiting{}, false
	}
	if !commitPattern.MatchString(w.Newest) {
		w.Newest, w.NewestBuilt = "", time.Time{}
	}
	if w.Newest != "" || !commitPattern.MatchString(w.Unbuilt) {
		w.Unbuilt = ""
	}
	return w, true
}

// WaitingFor is the open pull request channel with no build yet.
func (l List) WaitingFor(channel string) (Waiting, bool) {
	for _, w := range l.Waiting {
		if w.Channel == channel {
			return w, true
		}
	}
	return Waiting{}, false
}

// Highest is the number of the newest pull request the list names at
// all, open, merged or closed. One with a higher number was opened after
// the list was written.
func (l List) Highest() int {
	n := 0
	for _, b := range l.Channels {
		n = max(n, PullNumber(b.Channel))
	}
	for _, w := range l.Waiting {
		n = max(n, PullNumber(w.Channel))
	}
	for _, ch := range append(slices.Clone(l.Merged), l.Closed...) {
		n = max(n, PullNumber(ch))
	}
	return n
}

// Ended says what became of a pull request that is not open any more:
// merged, closed, or empty when the list does not say.
func (l List) Ended(channel string) string {
	switch {
	case slices.Contains(l.Merged, channel):
		return "merged"
	case slices.Contains(l.Closed, channel):
		return "closed"
	}
	return ""
}

// maxEnded is the most pull requests a list names as merged or closed.
// The workflow writes a few hundred at most, and an app reading a list
// does not look through more than this for the one it followed.
const maxEnded = 1000

// pullRequests is the channels of pull requests among names, each once,
// in order, at most maxEnded. Anything else a list says there is left out.
func pullRequests(names []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, n := range names {
		if len(out) == maxEnded {
			break
		}
		if ValidChannel(n) && n != "main" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

var (
	channelPattern = regexp.MustCompile(`^(main|pr-[1-9][0-9]{0,5})$`)
	versionPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]{0,63}$`)
	commitPattern  = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
	sha256Pattern  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// shownName says whether a channel's name can be shown.
func shownName(name string) bool {
	return name != "" && len(name) <= 200 && !strings.ContainsAny(name, "\x00\n\r")
}

// ValidChannel says whether a name is one a channel can have.
func ValidChannel(channel string) bool { return channelPattern.MatchString(channel) }

// Check says what is wrong with a build as the list describes it, or nil.
// It says nothing about whether the zip is really ours: that is the
// signature's job, and it is checked against the file, not the list.
func (b Build) Check() error {
	if !channelPattern.MatchString(b.Channel) {
		return fmt.Errorf("the channel %q is not main or a pull request", b.Channel)
	}
	if !shownName(b.Name) {
		return fmt.Errorf("channel %s has no name that can be shown", b.Channel)
	}
	if !versionPattern.MatchString(b.Version) {
		return fmt.Errorf("channel %s has no version", b.Channel)
	}
	if !commitPattern.MatchString(b.Commit) {
		return fmt.Errorf("channel %s has no commit", b.Channel)
	}
	u, err := url.Parse(b.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" || !strings.HasSuffix(u.Path, ".zip") {
		return fmt.Errorf("channel %s is not a zip on https", b.Channel)
	}
	if b.Size <= 0 || b.Size > MaxBuild {
		return fmt.Errorf("channel %s has a size of %d bytes", b.Channel, b.Size)
	}
	if st := b.Stored; st != nil && (st.Size <= 0 || st.Size > MaxBuild || !sha256Pattern.MatchString(st.SHA256) ||
		st.PackedSize <= 0 || st.PackedSize > packedBound(st.Size) || !isSignature(st.Signature) || !isSignature(st.Claim)) {
		return fmt.Errorf("channel %s has a stored zip of sizes it cannot have, or with no checksum, signature or claim", b.Channel)
	}
	if !sha256Pattern.MatchString(b.SHA256) {
		return fmt.Errorf("channel %s has no checksum", b.Channel)
	}
	if !isSignature(b.Signature) {
		return fmt.Errorf("channel %s has no signature", b.Channel)
	}
	if b.Claim != "" && !isSignature(b.Claim) {
		return fmt.Errorf("channel %s has a claim that is no signature", b.Channel)
	}
	return nil
}

// isSignature says whether text is an Ed25519 signature in base64.
func isSignature(text string) bool {
	sig, err := base64.StdEncoding.DecodeString(text)
	return err == nil && len(sig) == ed25519.SignatureSize
}

// Behind is the channel's newest commit when the build is not made from
// it, or empty. A newest commit that is not a commit is no news, and so is
// one that is the build's own commit, written longer or shorter: the build
// is what the list says, and only what is said about it is dropped.
func (b Build) Behind() string {
	n := b.Newest
	if !commitPattern.MatchString(n) || strings.HasPrefix(n, b.Commit) || strings.HasPrefix(b.Commit, n) {
		return ""
	}
	return n
}

// readNews reads what the list says beside the build, Newest, Unbuilt and
// NewestBuilt, so a commit that is no news is dropped with its time.
func (b *Build) readNews() {
	b.Newest, b.Unbuilt = b.Behind(), b.Failed()
	if b.Newest == "" {
		b.NewestBuilt = time.Time{}
	}
}

// Failed is the channel's newest commit when its build ended without
// one, or empty, read the way Behind reads Newest. A commit on its way is
// never one that failed too, so Newest wins.
func (b Build) Failed() string {
	if b.Behind() != "" {
		return ""
	}
	n := b.Unbuilt
	if !commitPattern.MatchString(n) || strings.HasPrefix(n, b.Commit) || strings.HasPrefix(b.Commit, n) {
		return ""
	}
	return n
}

// Parse reads a channel list. A build the list describes badly is left
// out, so one bad entry does not take every other channel with it. Two
// entries for one channel keep the newer.
func Parse(data []byte) (List, error) {
	if len(data) > MaxList {
		return List{}, errors.New("the channel list is too large")
	}
	var raw List
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&raw); err != nil {
		return List{}, fmt.Errorf("the channel list is not readable: %w", err)
	}
	seen := map[string]int{}
	out := List{Written: raw.Written, Merged: pullRequests(raw.Merged), Closed: pullRequests(raw.Closed)}
	for _, b := range raw.Channels {
		if b.Check() != nil {
			continue
		}
		b.readNews()
		if i, ok := seen[b.Channel]; ok {
			if b.Published.After(out.Channels[i].Published) {
				out.Channels[i] = b
			}
			continue
		}
		seen[b.Channel] = len(out.Channels)
		out.Channels = append(out.Channels, b)
	}
	for _, w := range raw.Waiting {
		if len(out.Waiting) == maxEnded {
			break
		}
		w, ok := w.read()
		if _, twice := out.WaitingFor(w.Channel); !ok || twice {
			continue
		}
		// One with a build is on the list by it.
		if _, built := seen[w.Channel]; !built {
			out.Waiting = append(out.Waiting, w)
		}
	}
	out.Sort()
	return out, nil
}

// Sort puts main first and the pull requests after it, newest first.
func (l *List) Sort() {
	sort.SliceStable(l.Channels, func(i, j int) bool {
		a, b := l.Channels[i].Channel, l.Channels[j].Channel
		if a == "main" || b == "main" {
			return a == "main" && b != "main"
		}
		return PullNumber(a) > PullNumber(b)
	})
	sort.SliceStable(l.Waiting, func(i, j int) bool { return PullNumber(l.Waiting[i].Channel) > PullNumber(l.Waiting[j].Channel) })
}

// PullNumber is the number of the pull request a channel is, 0 for main.
func PullNumber(channel string) int {
	if !ValidChannel(channel) || channel == "main" {
		return 0
	}
	n := 0
	for _, c := range strings.TrimPrefix(channel, "pr-") {
		n = n*10 + int(c-'0')
	}
	return n
}

// VersionOf is a build's version: the engine's, then the channel's tag, main
// or pr and the pull request's number, and the commit shortened the way
// git and GitHub shorten it, so the version says what is in it. Nothing
// orders builds by their version: the app installs whatever build its
// channel has when it is not the one running. The workflows name a build
// by it, and the app a build it makes on this Mac, with HereSuffix after.
func VersionOf(engine, channel, commit string) string {
	return engine + "-" + strings.ReplaceAll(channel, "-", "") + "." + commit[:min(len(commit), 7)]
}

// HereSuffix ends the version of a build the app made on this Mac, see
// updates/build. So GitHub's build of the same commit is another
// build: it is offered in its place, and one that did not start is never
// taken for the other.
const HereSuffix = "-here"

// MadeHere says whether version is of a build the app made on this Mac.
func MadeHere(version string) bool { return strings.HasSuffix(version, HereSuffix) }

// Find returns the build of a channel, if the list has it.
func (l List) Find(channel string) (Build, bool) {
	for _, b := range l.Channels {
		if b.Channel == channel {
			return b, true
		}
	}
	return Build{}, false
}

// Follow is the build of the channel followed: the one picked, or with
// none picked the one the running build came from. A channel that is not
// on the list any more, a pull request merged or closed, is followed by
// nothing until another is picked. It never falls back to main by itself:
// a build downloading that nobody picked, the moment the pull request they
// were following was merged, is a surprise, and choosing what to follow
// next is the person's.
func (l List) Follow(picked, own string) (Build, bool) {
	wanted := Followed(picked, own)
	if wanted == "" {
		return Build{}, false
	}
	return l.Find(wanted)
}

// Followed is the channel followed, whether or not it is still there.
func Followed(picked, own string) string {
	if picked != "" {
		return picked
	}
	return own
}

// Digest is the SHA-256 of what r reads, and how many bytes that was.
func Digest(r io.Reader) ([]byte, int64, error) {
	h := sha256.New()
	n, err := io.Copy(h, r)
	if err != nil {
		return nil, 0, err
	}
	return h.Sum(nil), n, nil
}

// Sign signs a digest the way Wails' updater checks it.
func Sign(key ed25519.PrivateKey, digest []byte) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, digest))
}

// ClaimMessage is what a claim signs: everything an entry says about which
// build it is, one line each, under a first line that says what the message
// is for, so a signature made for anything else can never pass for one.
// The name and the time are not in it: the name is a pull request's title,
// which can change after the build, and neither decides what is installed.
func ClaimMessage(b Build) []byte {
	return fmt.Appendf(nil, "framefairy build claim 1\nchannel %s\nversion %s\ncommit %s\nsize %d\nsha256 %s\n",
		b.Channel, b.Version, b.Commit, b.Size, strings.ToLower(b.SHA256))
}

// SignClaim signs what an entry says the build is.
func SignClaim(key ed25519.PrivateKey, b Build) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, ClaimMessage(b)))
}

// VerifyClaim checks that an entry is signed as the build it says it is.
func VerifyClaim(public ed25519.PublicKey, b Build) error {
	if b.Claim == "" {
		return fmt.Errorf("the build of %s was published without a claim, the signature that "+
			"says which build it is, so it is not installed", b.Channel)
	}
	sig, err := base64.StdEncoding.DecodeString(b.Claim)
	if err != nil || !ed25519.Verify(public, ClaimMessage(b), sig) {
		return fmt.Errorf("the build of %s is not signed as what the channel list says it is, "+
			"so it is not installed", b.Channel)
	}
	return nil
}

// OrderMessage is what an order signs: the claim of the build as it is
// installed, the stored zip when there is one, and when its run was made,
// under a first line of its own, so the time cannot be moved to another
// build and no other signature passes for it.
func OrderMessage(b Build) []byte {
	installed, _ := b.AsStored()
	return fmt.Appendf(nil, "framefairy build order 1\n%smade %s\n",
		ClaimMessage(installed), b.Made.UTC().Format(time.RFC3339))
}

// SignOrder signs when a build was made, with what it is.
func SignOrder(key ed25519.PrivateKey, b Build) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, OrderMessage(b)))
}

// VerifyOrder checks that an entry is signed as made when it says.
func VerifyOrder(public ed25519.PublicKey, b Build) error {
	if b.Order == "" || b.Made.IsZero() {
		return fmt.Errorf("the build of %s was published without the signature that says when "+
			"it was made, so it is not installed", b.Channel)
	}
	sig, err := base64.StdEncoding.DecodeString(b.Order)
	if err != nil || !ed25519.Verify(public, OrderMessage(b), sig) {
		return fmt.Errorf("the build of %s is not signed as made when the channel list says, "+
			"so it is not installed", b.Channel)
	}
	return nil
}

// Verify checks a build's signature against a public key. The app leaves
// this to Wails' updater, which checks the file as it arrives. The
// workflow checks every build it publishes with it, so a key that does
// not match the app's is found before anybody downloads anything.
func Verify(public ed25519.PublicKey, b Build) error {
	digest, err := hex.DecodeString(b.SHA256)
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(b.Signature)
	if err != nil {
		return err
	}
	if !ed25519.Verify(public, digest, sig) {
		return fmt.Errorf("the build of %s is not signed with this key", b.Channel)
	}
	return nil
}

// PublicKey reads a public key as it is kept in the repository: base64 of
// the 32 bytes, on one line. Empty text is no key, which is what a
// repository has before the key is made.
func PublicKey(text string) (ed25519.PublicKey, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	raw, err := base64.StdEncoding.DecodeString(text)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, errors.New("the update key is not 32 bytes of base64")
	}
	return ed25519.PublicKey(raw), nil
}

// PrivateKey reads a private key as it is kept in the workflow's secret:
// base64 of the 32 byte seed.
func PrivateKey(text string) (ed25519.PrivateKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
	if err != nil || len(raw) != ed25519.SeedSize {
		return nil, errors.New("the private update key is not 32 bytes of base64")
	}
	return ed25519.NewKeyFromSeed(raw), nil
}
