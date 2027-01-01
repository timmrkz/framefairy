package upload

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The YouTube Data API, version 3, as Google's own description of it at
// www.googleapis.com/discovery/v1/apis/youtube/v3/rest says, read on 26
// December 2026.
const (
	youtubeAPI    = "https://youtube.googleapis.com/youtube/v3/"
	youtubeUpload = "https://youtube.googleapis.com/resumable/upload/youtube/v3/videos"
	// youtubeCategory is People & Blogs. A video has to have a category,
	// and a clip of people talking is one of these.
	youtubeCategory = "22"
)

// YouTube is one channel's YouTube, reached with Token, which gives a
// token good for the next request, and ErrSignedOut when there is none.
type YouTube struct {
	Net
	Token func(ctx context.Context) (string, error)
}

// Channel is the name of the channel signed in to.
func (y YouTube) Channel(ctx context.Context) (string, error) {
	token, err := y.Token(ctx)
	if err != nil {
		return "", err
	}
	var list struct {
		Items []struct {
			Snippet struct {
				Title string `json:"title"`
			} `json:"snippet"`
		} `json:"items"`
	}
	if _, err := y.ask(ctx, true, request(http.MethodGet, youtubeAPI+"channels?part=snippet&mine=true", token, nil),
		youtubeRefused, &list); err != nil {
		return "", err
	}
	if len(list.Items) == 0 {
		return "", errors.New("this Google account has no YouTube channel. Make one at youtube.com, then sign in again")
	}
	return printable(list.Items[0].Snippet.Title, false), nil
}

// video is a video the way the API takes one.
type video struct {
	ID      string        `json:"id,omitempty"`
	Snippet *videoSnippet `json:"snippet,omitempty"`
	Status  videoStatus   `json:"status"`
}

type videoSnippet struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	CategoryID  string `json:"categoryId"`
}

type videoStatus struct {
	PrivacyStatus string `json:"privacyStatus"`
	PublishAt     string `json:"publishAt,omitempty"`
	MadeForKids   bool   `json:"selfDeclaredMadeForKids"`
}

// statusOf is who sees a post and from when. YouTube keeps one that goes
// public later private until then.
func statusOf(p Post) videoStatus {
	if !p.At.IsZero() {
		return videoStatus{PrivacyStatus: Private, PublishAt: p.At.UTC().Format(time.RFC3339)}
	}
	switch p.Seen {
	case Unlisted, Private:
		return videoStatus{PrivacyStatus: p.Seen}
	}
	return videoStatus{PrivacyStatus: Public}
}

// noAngles writes the two characters YouTube refuses in a title and a
// description as the ones that look like them.
var noAngles = strings.NewReplacer("<", "‹", ">", "›")

func snippetOf(p Post) *videoSnippet {
	return &videoSnippet{Title: noAngles.Replace(p.Title), Description: noAngles.Replace(p.Description), CategoryID: youtubeCategory}
}

// ErrKeptPrivate is a short YouTube has and shows to nobody else, though
// it was told to. It did that with the uploads of every Google project it
// had not looked at, and whether it still does only its answer says.
var ErrKeptPrivate = errors.New("YouTube has the short and keeps it private. Make it public in YouTube Studio")

// Upload puts the short on YouTube, seen by nobody else yet, and gives its
// id. The file goes in one piece, and carries on from where YouTube has it
// when the line breaks. note is told what begun finds it by before the
// file goes.
func (y YouTube) Upload(ctx context.Context, p Post, file File, note func(string) error) (string, error) {
	token, err := y.Token(ctx)
	if err != nil {
		return "", err
	}
	body := video{Status: videoStatus{PrivacyStatus: Private}, Snippet: snippetOf(p)}
	begin := request(http.MethodPost, youtubeUpload+"?uploadType=resumable&part=snippet,status", token, body)
	header, err := y.ask(ctx, true, func() (*http.Request, error) {
		r, err := begin()
		if err == nil {
			r.Header.Set("x-upload-content-type", "video/mp4")
			r.Header.Set("x-upload-content-length", strconv.FormatInt(file.Size, 10))
		}
		return r, err
	}, youtubeRefused, nil)
	if err != nil {
		return "", err
	}
	session, err := ownAddress(header.Get("location"), func(host string) bool {
		return host == "googleapis.com" || strings.HasSuffix(host, ".googleapis.com")
	})
	if err != nil {
		return "", err
	}
	// By YouTube's clock, which the videos on the channel go by too.
	since, err := http.ParseTime(header.Get("date"))
	if err != nil {
		return "", errors.New("YouTube's answer could not be read")
	}
	if err := note(since.UTC().Format(time.RFC3339) + " " + body.Snippet.Title); err != nil {
		return "", err
	}
	return y.send(ctx, session, file)
}

// begun is the id of the short an upload that never said how it ended left
// on the channel, and nothing when YouTube never had all of it: the private
// one of that title among the newest, there since that upload began.
func (y YouTube) begun(ctx context.Context, prepared string) (string, error) {
	from, title, _ := strings.Cut(prepared, " ")
	since, err := time.Parse(time.RFC3339, from)
	if err != nil {
		return "", nil
	}
	token, err := y.Token(ctx)
	if err != nil {
		return "", err
	}
	var channels struct {
		Items []struct {
			ContentDetails struct {
				RelatedPlaylists struct {
					Uploads string `json:"uploads"`
				} `json:"relatedPlaylists"`
			} `json:"contentDetails"`
		} `json:"items"`
	}
	if _, err := y.ask(ctx, true, request(http.MethodGet, youtubeAPI+"channels?part=contentDetails&mine=true", token, nil),
		youtubeRefused, &channels); err != nil {
		return "", err
	}
	if len(channels.Items) == 0 {
		return "", nil
	}
	var newest struct {
		Items []struct {
			Snippet struct {
				Title       string    `json:"title"`
				PublishedAt time.Time `json:"publishedAt"`
				ResourceID  struct {
					VideoID string `json:"videoId"`
				} `json:"resourceId"`
			} `json:"snippet"`
			Status struct {
				PrivacyStatus string `json:"privacyStatus"`
			} `json:"status"`
		} `json:"items"`
	}
	list := url.Values{"part": {"snippet,status"}, "maxResults": {"50"},
		"playlistId": {channels.Items[0].ContentDetails.RelatedPlaylists.Uploads}}
	_, err = y.ask(ctx, true, request(http.MethodGet, youtubeAPI+"playlistItems?"+list.Encode(), token, nil), youtubeRefused, &newest)
	var no *refusal
	if errors.As(err, &no) && no.status == http.StatusNotFound {
		// A channel nothing was uploaded to yet has no such list.
		return "", nil
	}
	if err != nil {
		return "", err
	}
	for _, v := range newest.Items {
		id := v.Snippet.ResourceID.VideoID
		if v.Snippet.Title == title && v.Status.PrivacyStatus == Private && !v.Snippet.PublishedAt.Before(since) && plainID(id) {
			return id, nil
		}
	}
	return "", nil
}

// send sends the file to its session until YouTube has all of it. When
// the line breaks it asks how much YouTube has and goes on from there,
// and gives up once tries requests in a row brought it no further.
func (y YouTube) send(ctx context.Context, session string, file File) (string, error) {
	from, delay, asking := int64(0), 2*time.Second, false
	for stuck := 0; ; {
		part, header := file, http.Header{"Content-Type": {"video/mp4"}}
		switch {
		case asking:
			part = File{ReaderAt: file, Size: from}
			header.Set("content-range", fmt.Sprintf("bytes */%d", file.Size))
		case from > 0:
			header.Set("content-range", fmt.Sprintf("bytes %d-%d/%d", from, file.Size-1, file.Size))
		}
		status, got, body, err := y.sendFile(ctx, http.MethodPut, session, part, from, header)
		switch {
		case ctx.Err() != nil:
			return "", ctx.Err()
		case err == nil && (status == http.StatusOK || status == http.StatusCreated):
			// Also when only its answer was lost: asked how much it has,
			// YouTube then gives the answer again.
			return uploadedID(body)
		case err == nil && status == http.StatusPermanentRedirect:
			have := receivedTo(got.Get("range"), file.Size)
			if have > from {
				stuck, delay = 0, 2*time.Second
			}
			from, asking = have, false
			continue
		case err == nil && !transient(status):
			return "", youtubeRefused(status, body)
		case err == nil:
			err = youtubeRefused(status, body)
		}
		if stuck++; stuck == tries {
			return "", err
		}
		if err := y.Wait(ctx, delay); err != nil {
			return "", err
		}
		delay *= 2
		asking = true
	}
}

// receivedTo is where to go on from by YouTube's word of what it has,
// "bytes=0-1023", and the start when it has none or says something else.
func receivedTo(have string, size int64) int64 {
	last, ok := strings.CutPrefix(have, "bytes=0-")
	if !ok {
		return 0
	}
	n, err := strconv.ParseInt(last, 10, 64)
	if err != nil || n < 0 || n >= size-1 {
		return 0
	}
	return n + 1
}

func uploadedID(body []byte) (string, error) {
	var done video
	if json.Unmarshal(body, &done) != nil || !plainID(done.ID) {
		return "", errors.New("YouTube took the short but did not say where it is. Look for it in YouTube Studio before you upload it again")
	}
	return done.ID, nil
}

// plainID says whether an id a service gave is one, letters, figures and
// the two marks YouTube uses, since it becomes part of a link.
func plainID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// ShortLink is where a short on YouTube is watched.
func ShortLink(id string) string { return "https://www.youtube.com/shorts/" + id }

// Move changes when a short that is not public yet goes public, at once
// too, and what it says.
func (y YouTube) Move(ctx context.Context, id string, p Post) error {
	token, err := y.Token(ctx)
	if err != nil {
		return err
	}
	var is video
	want := statusOf(p)
	_, err = y.ask(ctx, true, request(http.MethodPut, youtubeAPI+"videos?part=snippet,status", token,
		video{ID: id, Status: want, Snippet: snippetOf(p)}), youtubeRefused, &is)
	if err == nil && want.PrivacyStatus != Private && is.Status.PrivacyStatus == Private {
		return ErrKeptPrivate
	}
	return err
}

// Remove takes a short off YouTube. One that is not there any more is
// taken off already.
func (y YouTube) Remove(ctx context.Context, id string) error {
	token, err := y.Token(ctx)
	if err != nil {
		return err
	}
	_, err = y.ask(ctx, true, request(http.MethodDelete, youtubeAPI+"videos?id="+url.QueryEscape(id), token, nil),
		youtubeRefused, nil)
	var no *refusal
	if errors.As(err, &no) && no.status == http.StatusNotFound {
		return nil
	}
	return err
}

// youtubeRefused is YouTube's no in words. Its answer names a reason, and
// the ones a person can do something about are said in ours.
func youtubeRefused(status int, body []byte) error {
	var answer struct {
		Error struct {
			Message string `json:"message"`
			Errors  []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &answer)
	reason := ""
	if len(answer.Error.Errors) > 0 {
		reason = answer.Error.Errors[0].Reason
	}
	no := &refusal{status: status, later: transient(status)}
	switch reason {
	case "quotaExceeded", "dailyLimitExceeded":
		no.later = true
		no.text = "YouTube takes no more uploads from this Google project today. Try again tomorrow"
	case "uploadLimitExceeded":
		no.later = true
		no.text = "YouTube takes no more uploads on this channel today. Try again tomorrow"
	case "youtubeSignupRequired":
		no.text = "this Google account has no YouTube channel. Make one at youtube.com, then sign in again"
	case "accessNotConfigured":
		no.text = "the YouTube Data API is not enabled in your Google project. Enable it there, then try again"
	case "invalidTitle":
		no.text = "YouTube does not take this title"
	case "invalidDescription":
		no.text = "YouTube does not take this description"
	case "invalidPublishAt":
		no.text = "YouTube does not take this day and time"
	}
	switch {
	case no.text != "":
	case status == http.StatusUnauthorized:
		return fmt.Errorf("YouTube does not take the sign-in any more, connect it again in the settings: %w", ErrSignedOut)
	case transient(status):
		no.text = "YouTube is busy. Try again in a few minutes"
	case answer.Error.Message != "":
		no.text = "YouTube refused: " + said(answer.Error.Message)
	default:
		no.text = fmt.Sprintf("YouTube refused, with code %d", status)
	}
	return no
}

// said is a service's own words, on one line and no longer than a toast
// can hold.
func said(text string) string {
	return cut(strings.Join(strings.Fields(printable(text, false)), " "), 300)
}
