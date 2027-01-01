// Package upload puts a finished short on YouTube and on Instagram, each
// through the service's own API, and gives back where it is. It knows the
// two services and nothing of a clip, of where a key is kept or of when a
// short is due: the engine over it does.
//
// Every address is written here and none is made from what a service or a
// person says, but the two a service names for the file itself, which are
// checked to be its own before a token goes there, see ownAddress.
package upload

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// How much a service takes. YouTube has a title of 100 characters and a
// description of 5000 bytes, which 2000 characters of Japanese or of emoji
// go over. Instagram has one text of 2200 characters, so the title is its
// first line and the description follows after an empty one, and a
// description is as long as leaves room for both. keptLength is how long
// one is kept while it is worked on, more than anybody says in the ten
// minutes a dictation may take, so what is said past the end is still
// there to be polished or shortened.
const (
	TitleLength            = 100
	DescriptionLength      = 2000
	keptLength             = 20000
	youtubeDescriptionSize = 5000
)

// Who sees a short on YouTube, in YouTube's own words. A reel is public.
const (
	Public   = "public"
	Unlisted = "unlisted"
	Private  = "private"
)

// YouTubeTerms is what YouTube has an app that uploads name before it
// does.
const YouTubeTerms = "https://www.youtube.com/t/terms"

// ErrSignedOut is a service that no longer takes the sign-in it was given:
// it was taken back, ran out, or was never one.
var ErrSignedOut = errors.New("not signed in")

// Post is what is said with a short.
type Post struct {
	Title       string
	Description string
	// Seen is who sees it, Public, Unlisted or Private.
	Seen string
	// At is when it goes public, and the zero time for at once.
	At time.Time
}

// File is the short, read as it is sent, and again from where the service
// has it when the line breaks.
type File struct {
	io.ReaderAt
	Size int64
	// Sent is told how much of it is sent so far, nil for nobody.
	Sent func(sent int64)
}

// Net is how a service is reached. Client must follow no redirect, since
// one would take the sign-in along to whatever host it names, and Wait
// waits before a service is asked again, on whoever's clock it is.
type Net struct {
	Client *http.Client
	Wait   func(ctx context.Context, d time.Duration) error
}

// answerLimit is the most of an answer that is read. An answer is a few
// lines of JSON.
const answerLimit = 1 << 20

// stall is how long a file may stand still on its way before the line is
// taken for broken. A whole short may take as long as it takes.
const stall = 2 * time.Minute

// tries is how often a request that may be asked again is asked in all.
const tries = 4

// refusal is a service's no, with its code and why, in words.
type refusal struct {
	status int
	text   string
	// later says it may be another answer later.
	later bool
}

func (r *refusal) Error() string { return r.text }

// transient says whether asking again later may help.
func transient(status int) bool {
	return status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500
}

// errNoAnswer is a service that could not be reached.
var errNoAnswer = errors.New("no answer, check the internet connection")

// Later says whether what failed may work later with nothing changed on
// the short: no line, a service that is busy or takes no more today, or an
// account that has to be connected again.
func Later(err error) bool {
	var no *refusal
	return errors.Is(err, errNoAnswer) || errors.Is(err, ErrSignedOut) || errors.As(err, &no) && no.later
}

// ask sends one request and reads its answer into into, nil for an answer
// nobody reads. Only a request that changes nothing when it is made twice
// is asked again, which again says.
func (n Net) ask(ctx context.Context, again bool, make func() (*http.Request, error),
	refuse func(status int, body []byte) error, into any) (http.Header, error) {
	delay := 2 * time.Second
	for try := 1; ; try++ {
		header, retry, err := n.once(ctx, make, refuse, into)
		if err == nil || !again || !retry || try == tries || ctx.Err() != nil {
			return header, err
		}
		if err := n.Wait(ctx, delay); err != nil {
			return nil, err
		}
		delay *= 2
	}
}

func (n Net) once(ctx context.Context, make func() (*http.Request, error),
	refuse func(status int, body []byte) error, into any) (header http.Header, retry bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	request, err := make()
	if err != nil {
		return nil, false, err
	}
	response, err := n.Client.Do(request.WithContext(ctx))
	if err != nil {
		return nil, true, unreachable(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, answerLimit))
	if err != nil {
		return nil, true, unreachable(err)
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, transient(response.StatusCode), refuse(response.StatusCode, body)
	}
	if into != nil {
		if err := json.Unmarshal(body, into); err != nil {
			return nil, false, errors.New("the answer could not be read")
		}
	}
	return response.Header, false, nil
}

// unreachable is a request that got no answer. The address in the error
// Go gives is left out, since the one a file goes to is as good as a key.
func unreachable(err error) error {
	var at *url.Error
	if errors.As(err, &at) {
		err = at.Err
	}
	return fmt.Errorf("%w: %w", errNoAnswer, err)
}

// ownAddress is an address a service named for the file, checked to be on
// a host of its own, over TLS.
func ownAddress(raw string, own func(host string) bool) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !own(u.Hostname()) {
		return "", errors.New("the service named an address that is not its own")
	}
	return raw, nil
}

// sendFile sends the file from from on, and gives the answer. The line is
// taken for broken once nothing of the file moved for stall.
func (n Net) sendFile(ctx context.Context, method, address string, file File, from int64,
	header http.Header) (status int, answer http.Header, body []byte, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	watch := time.AfterFunc(stall, cancel)
	defer watch.Stop()
	sent := from
	read := io.NewSectionReader(file, from, file.Size-from)
	moving := readerFunc(func(p []byte) (int, error) {
		k, err := read.Read(p)
		if k > 0 {
			watch.Reset(stall)
			sent += int64(k)
			if file.Sent != nil {
				file.Sent(sent)
			}
		}
		return k, err
	})
	var moved io.Reader
	if from < file.Size {
		moved = moving
	}
	request, err := http.NewRequestWithContext(ctx, method, address, moved)
	if err != nil {
		return 0, nil, nil, err
	}
	if moved != nil {
		request.ContentLength = file.Size - from
	}
	for name, values := range header {
		request.Header[name] = values
	}
	response, err := n.Client.Do(request)
	if err != nil {
		return 0, nil, nil, unreachable(err)
	}
	defer response.Body.Close()
	body, err = io.ReadAll(io.LimitReader(response.Body, answerLimit))
	if err != nil {
		return 0, nil, nil, unreachable(err)
	}
	return response.StatusCode, response.Header, body, nil
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// request makes a request that carries a token, and body as JSON when
// there is one.
func request(method, address, token string, body any) func() (*http.Request, error) {
	return func() (*http.Request, error) {
		var reader io.Reader
		if body != nil {
			raw, err := json.Marshal(body)
			if err != nil {
				return nil, err
			}
			reader = bytes.NewReader(raw)
		}
		r, err := http.NewRequest(method, address, reader)
		if err != nil {
			return nil, err
		}
		r.Header.Set("authorization", "Bearer "+token)
		if body != nil {
			r.Header.Set("content-type", "application/json; charset=utf-8")
		}
		return r, nil
	}
}

// Fit is a title and a description the way both services take them: the
// title on one line, neither longer than it may be, and cut between two
// words when it is.
func Fit(title, description string) (string, string) {
	title, description = Kept(title, description)
	description = cut(description, DescriptionLength)
	for len(description) > youtubeDescriptionSize {
		description = cut(description, utf8.RuneCountInString(description)-1)
	}
	return title, description
}

// Kept is a title and a description the way they are kept while a person
// works on them. The description may be longer than a service takes, see
// Fit.
func Kept(title, description string) (string, string) {
	return cut(strings.Join(strings.Fields(printable(title, false)), " "), TitleLength),
		cut(strings.TrimSpace(printable(description, true)), keptLength)
}

// printable is text without the characters nobody can see, and with its
// line breaks only where it may have any.
func printable(text string, lines bool) string {
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\r\n", "\n"), "")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' && lines:
			return r
		case r == '\n' || r == '\t':
			return ' '
		case r < 0x20 || r >= 0x7f && r < 0xa0:
			return -1
		}
		return r
	}, text)
}

// cut is text of at most length characters, ending at a word when one
// ends in its last third.
func cut(text string, length int) string {
	runes := []rune(text)
	if len(runes) <= length {
		return text
	}
	kept := string(runes[:max(0, length)])
	if at := strings.LastIndexAny(kept, " \n"); at > len(kept)*2/3 {
		kept = kept[:at]
	}
	return strings.TrimSpace(kept)
}
