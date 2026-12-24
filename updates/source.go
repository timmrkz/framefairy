package updates

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"slices"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

// Source is what Wails' updater reads releases from. It reads the channel
// list and offers the build of the channel being followed whenever that
// build is not the one running, newer or not. Moving from one pull request
// to another is a step sideways rather than up, and a channel's version
// only ever says which build it is, not whether it is better.
type Source struct {
	// Copies are the addresses of the copies of the channel list, see
	// ListCopies.
	Copies []string
	Client *http.Client
	// Own is the channel the running build came from, empty for a build
	// made by make.
	Own string
	// Picked says which channel was picked in the app, if any.
	Picked func() string
	// Seen is told every list read, so the app can show the channels.
	Seen func(List)
	// Progress is told how far a download has come.
	Progress func(written, total int64)
	// Key is the public key the build's claim is checked against, see
	// Build.Claim. A build is offered to the updater only once the entry
	// is signed as the build it says it is. Nil checks no claim, which is
	// only for the tests of what does not depend on it.
	Key ed25519.PublicKey
	// Order keeps when the newest build of each channel taken was made,
	// and refuses one made before it, see order.go. Nil refuses nothing.
	Order *Order
	// Cache is the folder the builds already downloaded are kept in, so
	// a channel picked again has its build at once. Empty keeps nothing.
	// See cache.go.
	Cache string
	// Entries is the folder each channel's own entry is in, as
	// channel-<channel>.json, read for the channel followed, see fresher.
	// Empty reads the list alone.
	Entries string
	// Newer is told when the followed channel's own entry is of a newer
	// build than the list's, and is offered in its place.
	Newer func(listed, entry Build)
	// Refused is told when the followed channel's own entry could not be
	// read or was not taken, and why. An entry of the build the list has
	// already, the usual case, is not refused.
	Refused func(channel string, why error)
	// Behind is told when what GitHub serves of the running build's own
	// channel is a build made before the newest this app took of it.
	// GitHub may serve an older copy of a file of the release for a while
	// after it is replaced, so a build just taken was followed by a check
	// that failed. Check offers nothing then, the way it does when the
	// list names the build running.
	Behind func(listed Build, newest time.Time)
	// App is the folder of the running app, Frame Fairy.app, whose files
	// a build put together from its parts takes when they are the same,
	// see assemble.go. Nil downloads every piece.
	App fs.FS
	// Pieced is told how a build was put together from its parts, or why
	// it could not be and was downloaded whole.
	Pieced func(Pieced)

	// fetches are the builds on their way into the cache, by SHA-256, see
	// fetch.go.
	fetchMu sync.Mutex
	fetches map[string]*fetching
}

// statusError is a channel list that answered anything but 200.
type statusError struct {
	code   int
	status string
}

func (e *statusError) Error() string { return "the channel list answered " + e.status }

// Name implements updater.Provider.
func (s *Source) Name() string { return "channels" }

// Fetch reads the channel list, the newer of its two copies.
func (s *Source) Fetch(ctx context.Context) (List, error) {
	// The entry of the channel followed is read beside the list, not
	// after it, so it adds no time to a check. Its read ends with Fetch,
	// so a list that failed takes no entry read on with it.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	entry := s.readEntry(ctx)
	list, err := s.fetchCopies(ctx)
	if err != nil {
		return List{}, err
	}
	list = s.fresher(list, <-entry)
	s.prune(list)
	if s.Seen != nil {
		s.Seen(list)
	}
	return list, nil
}

// ownEntry is the followed channel's own entry as it was read, see
// readEntry. An empty channel is no entry to read.
type ownEntry struct {
	channel string
	data    []byte
	err     error
}

// readEntry starts reading the followed channel's own entry, and hands it
// over on the channel it returns once it is read.
func (s *Source) readEntry(ctx context.Context) <-chan ownEntry {
	out := make(chan ownEntry, 1)
	picked := ""
	if s.Picked != nil {
		picked = s.Picked()
	}
	wanted := Followed(picked, s.Own)
	if s.Entries == "" || !ValidChannel(wanted) {
		out <- ownEntry{}
		return out
	}
	go func() {
		data, err := s.read(ctx, s.Entries+"channel-"+wanted+".json")
		out <- ownEntry{wanted, data, err}
	}()
	return out
}

// fresher is the list with the followed channel's own entry in the place
// of the list's, when the entry is of a newer build. The publish workflow
// uploads a build and then its entry, and writes the list from every
// entry only after that, in one queue that every build of every channel
// shares. On 20 October the list took two minutes to follow a build of a
// pull request, and Tim picked it in between: the list still named the
// build before, which was kept in the cache, so the app came back as that
// at once, issue #420. The entry is as untrusted as the list and is
// checked the same way, its claim among it before it is installed. An
// entry that cannot be read, or is of the build the list has or an older
// one, leaves the list as it is.
func (s *Source) fresher(list List, entry ownEntry) List {
	if entry.channel == "" {
		return list
	}
	wanted := entry.channel
	at := slices.IndexFunc(list.Channels, func(b Build) bool { return b.Channel == wanted })
	waiting, waits := list.WaitingFor(wanted)
	if at < 0 && !waits {
		return list
	}
	refuse := func(why error) List {
		if s.Refused != nil {
			s.Refused(wanted, why)
		}
		return list
	}
	if entry.err != nil {
		// A pull request with no build yet has no entry either.
		var status *statusError
		if waits && errors.As(entry.err, &status) && status.code == http.StatusNotFound {
			return list
		}
		return refuse(entry.err)
	}
	var b Build
	if err := json.Unmarshal(entry.data, &b); err != nil {
		return refuse(fmt.Errorf("the entry is not a build: %w", err))
	}
	if err := b.Check(); err != nil {
		return refuse(err)
	}
	if b.Channel != wanted {
		return refuse(fmt.Errorf("the entry is of the channel %q", b.Channel))
	}
	if waits {
		// Its first build is up, and the list has yet to say so.
		at, list.Channels = len(list.Channels), append(slices.Clone(list.Channels), Build{
			Channel: wanted, Name: waiting.Name, Newest: waiting.Newest, NewestBuilt: waiting.NewestBuilt,
			Unbuilt: waiting.Unbuilt, Conflict: waiting.Conflict,
		})
		list.Waiting = slices.DeleteFunc(slices.Clone(list.Waiting), func(w Waiting) bool { return w.Channel == wanted })
	}
	listed := list.Channels[at]
	if !waits && !b.Published.After(listed.Published) {
		return list
	}
	// What only the list knows stays: the pull request's title now, the
	// newer commit still to come, with when it was built, or whose build
	// failed, unless it is this build's, and whether it merges.
	b.Name, b.Newest, b.NewestBuilt, b.Unbuilt, b.Conflict = listed.Name, listed.Newest, listed.NewestBuilt, listed.Unbuilt, listed.Conflict
	b.readNews()
	if s.Newer != nil {
		s.Newer(listed, b)
	}
	list.Channels = slices.Clone(list.Channels)
	list.Channels[at] = b
	list.Sort()
	return list
}

// fetchCopies reads both copies of the list at once and keeps the one
// written last. The workflow replaces only the older copy each time it
// writes the list, so the other is there the whole time, however long
// GitHub takes to serve the new one: a list replaced at one address was
// missing for a moment each time, and an app that checked then said the
// check did not get through, retries and all. An error only when neither
// copy could be read, and then not that one is missing when the other
// says more: a copy is missing whenever it is being replaced.
func (s *Source) fetchCopies(ctx context.Context) (List, error) {
	if len(s.Copies) == 0 {
		return List{}, errors.New("the channel list has no copies")
	}
	lists := make([]List, len(s.Copies))
	errs := make([]error, len(s.Copies))
	var wg sync.WaitGroup
	for i, addr := range s.Copies {
		wg.Go(func() { lists[i], errs[i] = s.fetch(ctx, addr) })
	}
	wg.Wait()
	best := -1
	for i := range lists {
		if errs[i] == nil && (best < 0 || lists[i].Written.After(lists[best].Written)) {
			best = i
		}
	}
	if best < 0 {
		for _, err := range errs {
			var status *statusError
			if !errors.As(err, &status) || status.code != http.StatusNotFound {
				return List{}, err
			}
		}
		return List{}, errs[0]
	}
	return lists[best], nil
}

func (s *Source) fetch(ctx context.Context, addr string) (List, error) {
	data, err := s.read(ctx, addr)
	if err != nil {
		return List{}, err
	}
	return Parse(data)
}

// read reads a file of the release, a copy of the list or an entry, no
// more than MaxList of it, so Parse can tell one that is too large.
func (s *Source) read(ctx context.Context, addr string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("the channel list could not be fetched: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &statusError{code: resp.StatusCode, status: statusOf(resp)}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxList+1))
	if err != nil {
		return nil, fmt.Errorf("the channel list could not be read: %w", err)
	}
	return data, nil
}

// Check implements updater.Provider.
func (s *Source) Check(ctx context.Context, req updater.CheckRequest) (*updater.Release, error) {
	list, err := s.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	picked := ""
	if s.Picked != nil {
		picked = s.Picked()
	}
	b, ok := list.Follow(picked, s.Own)
	if !ok || b.Version == req.CurrentVersion {
		return nil, nil
	}
	// A build with a stored zip is installed as that zip, so that is
	// whose claim says which build it is.
	installed, _ := b.AsStored()
	if s.Key != nil {
		if err := VerifyClaim(s.Key, installed); err != nil {
			return nil, err
		}
		// Never a build of a channel made before one already taken.
		if s.Order != nil {
			if err := s.Order.Take(s.Key, b); err != nil {
				// What GitHub serves of the running build's own channel
				// has not caught up with a build this app took: nothing
				// newer is there, and the check did get through. The
				// older build is still not installed.
				var older *OlderError
				if errors.As(err, &older) && b.Channel == s.Own {
					if s.Behind != nil {
						s.Behind(b, older.Newest)
					}
					return nil, nil
				}
				return nil, err
			}
		}
	}
	// When it was made says nothing unless it is signed.
	if s.Key == nil || VerifyOrder(s.Key, b) != nil {
		b.Made = time.Time{}
	}
	return Release(b)
}

// Release is a build as Wails' updater takes it. A build with a stored
// zip is that zip, put together from its parts or downloaded packed, see
// fetch.go, and Wails checks that zip's signature.
func Release(b Build) (*updater.Release, error) {
	if err := b.Check(); err != nil {
		return nil, err
	}
	meta := map[string]any{"url": b.URL, "commit": b.Commit, "made": b.Made}
	if st, ok := b.AsStored(); ok {
		meta["parts"], meta["packed"], meta["packedSize"] = PartsURL(b.URL), PackedURL(b.URL), b.Stored.PackedSize
		b = st
	}
	digest, err := hex.DecodeString(b.SHA256)
	if err != nil {
		return nil, err
	}
	sig, err := base64.StdEncoding.DecodeString(b.Signature)
	if err != nil {
		return nil, err
	}
	u, _ := url.Parse(b.URL)
	return &updater.Release{
		Version:     b.Version,
		Channel:     b.Channel,
		Name:        b.Name,
		PublishedAt: b.Published,
		Artifact: updater.Artifact{
			// The extension is what tells the updater to unpack it.
			Filename: path.Base(u.Path),
			Filetype: "zip",
			Size:     b.Size,
		},
		Verification: &updater.Verification{
			DigestAlgo:    "sha256",
			Digest:        digest,
			SignatureAlgo: "ed25519",
			Signature:     sig,
		},
		Metadata: meta,
	}, nil
}

// Download implements updater.Provider. A build kept in the cache is
// handed over at once. Any other goes into the cache first, and from there
// to the updater, so a download that is waited for no more still arrives,
// see fetch.go.
func (s *Source) Download(ctx context.Context, r *updater.Release, dst io.Writer, onProgress func(written, total int64)) error {
	where, _ := r.Metadata["url"].(string)
	if where == "" {
		return errors.New("the build has no address")
	}
	report := func(written, total int64) {
		onProgress(written, total)
		if s.Progress != nil {
			s.Progress(written, total)
		}
	}
	sum := ""
	if r.Verification != nil {
		sum = hex.EncodeToString(r.Verification.Digest)
	}
	total := r.Artifact.Size
	if found, err := s.fromCache(sum, total, dst, report); found {
		return err
	}
	// A build with parts is the stored zip, which is not at its address:
	// that is the zip an app from before parts downloads.
	from := from{whole: where}
	from.parts, _ = r.Metadata["parts"].(string)
	from.packed, _ = r.Metadata["packed"].(string)
	from.packedSize, _ = r.Metadata["packedSize"].(int64)
	if from.parts != "" {
		from.whole = ""
	}
	if from.packedSize <= 0 {
		from.packed = ""
	}
	if f := s.fetchOf(sum, from, total); f != nil {
		return s.await(ctx, f, sum, dst, report)
	}
	// With no cache to put a build together in, it is downloaded straight
	// to the updater, packed when it is published packed.
	if from.packed != "" {
		return s.unpackWhole(ctx, from.packed, from.packedSize, total, writerSink{dst}, func(got int64) { report(got, from.packedSize) })
	}
	if from.whole == "" {
		return errors.New("the build has neither a packed zip nor a zip at its address")
	}
	return s.stream(ctx, where, total, writerSink{dst}, func(written int64) { report(written, total) })
}

func (s *Source) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return http.DefaultClient
}
