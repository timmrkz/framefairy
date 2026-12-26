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

// The Instagram API of the Graph API, version 26, as Meta's own docs and
// examples describe it, read in December 2026. Meta keeps a version for
// two years.
const instagramAPI = "https://graph.facebook.com/v26.0/"

// Instagram takes a reel of 3 seconds to 15 minutes and at most 300 MB.
const instagramSize = 300 << 20

// Instagram is the Instagram one token opens, a lasting one of a system
// user in the person's own Meta app.
type Instagram struct {
	Net
	Token string
}

// Account is an Instagram account a token can post to.
type Account struct {
	ID   string `json:"id"`
	Name string `json:"username"`
}

// get reads one address of the API.
func (i Instagram) get(ctx context.Context, what string, into any) error {
	_, err := i.ask(ctx, true, request(http.MethodGet, instagramAPI+what, i.Token, nil), instagramRefused, into)
	return err
}

// Account finds the account the token posts to: the one its system user
// was given, or the one the token itself names, or the one of the
// person's Facebook Page.
func (i Instagram) Account(ctx context.Context) (Account, error) {
	var given struct {
		Data []Account `json:"data"`
	}
	first := i.get(ctx, "me/assigned_instagram_accounts?fields=id,username", &given)
	if errors.Is(first, ErrSignedOut) {
		return Account{}, first
	}
	for _, a := range given.Data {
		if plainID(a.ID) {
			return a, nil
		}
	}
	var pages struct {
		Data []struct {
			Account *Account `json:"instagram_business_account"`
		} `json:"data"`
	}
	second := i.get(ctx, "me/accounts?fields=instagram_business_account{id,username}", &pages)
	for _, page := range pages.Data {
		if page.Account != nil && plainID(page.Account.ID) {
			return *page.Account, nil
		}
	}
	if a, ok := i.named(ctx); ok {
		return a, nil
	}
	for _, err := range []error{first, second} {
		var no *refusal
		if err != nil && !errors.As(err, &no) {
			return Account{}, err
		}
	}
	return Account{}, errors.New("this token opens no Instagram account. Make it again for your account, " +
		"with instagram_basic and instagram_content_publish")
}

// named is the account the token's own permissions name.
func (i Instagram) named(ctx context.Context) (Account, bool) {
	var about struct {
		Data struct {
			Scopes []struct {
				Scope   string   `json:"scope"`
				Targets []string `json:"target_ids"`
			} `json:"granular_scopes"`
		} `json:"data"`
	}
	if i.get(ctx, "debug_token?input_token="+url.QueryEscape(i.Token), &about) != nil {
		return Account{}, false
	}
	for _, s := range about.Data.Scopes {
		if s.Scope != "instagram_content_publish" && s.Scope != "instagram_basic" {
			continue
		}
		for _, id := range s.Targets {
			var a Account
			if plainID(id) && i.get(ctx, id+"?fields=id,username", &a) == nil && a.ID == id {
				return a, true
			}
		}
	}
	return Account{}, false
}

// Prepare gives the short to Instagram and waits until it is ready to be
// posted. It gives the name Instagram knows it by until then, which Post
// posts and Posted asks about.
func (i Instagram) Prepare(ctx context.Context, account string, p Post, file File) (string, error) {
	if file.Size > instagramSize {
		return "", errors.New("Instagram takes a reel of at most 300 MB, and this short is larger")
	}
	var made struct {
		ID  string `json:"id"`
		URI string `json:"uri"`
	}
	if _, err := i.ask(ctx, true, request(http.MethodPost, instagramAPI+account+"/media", i.Token, map[string]any{
		"media_type": "REELS", "upload_type": "resumable", "caption": caption(p), "share_to_feed": true,
	}), instagramRefused, &made); err != nil {
		return "", err
	}
	if !plainID(made.ID) {
		return "", errors.New("Instagram took the short but did not say what it is called")
	}
	address, err := ownAddress(made.URI, func(host string) bool { return host == "rupload.facebook.com" })
	if err != nil {
		return "", err
	}
	delay := 2 * time.Second
	for try := 1; ; try++ {
		status, _, body, err := i.sendFile(ctx, http.MethodPost, address, file, 0, http.Header{
			"Authorization": {"OAuth " + i.Token}, "Content-Type": {"application/octet-stream"},
			"Offset": {"0"}, "File_size": {strconv.FormatInt(file.Size, 10)}})
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err == nil && status == http.StatusOK {
			break
		}
		if err == nil {
			err = instagramRefused(status, body)
			if !transient(status) {
				return "", err
			}
		}
		if try == tries {
			return "", err
		}
		if err := i.Wait(ctx, delay); err != nil {
			return "", err
		}
		delay *= 2
	}
	return made.ID, i.ready(ctx, made.ID)
}

// readyAsks is how often Instagram is asked whether it has worked a reel
// through, 5 seconds after the first time and 30 at most between two, so
// for ten minutes. A short of half a minute takes it a few seconds.
const readyAsks = 24

func (i Instagram) ready(ctx context.Context, prepared string) error {
	delay := 5 * time.Second
	for range readyAsks {
		state, why, err := i.state(ctx, prepared)
		if err != nil {
			return err
		}
		switch state {
		case "FINISHED", "PUBLISHED":
			return nil
		case "ERROR", "EXPIRED":
			if why == "" {
				why = "it gave no reason"
			}
			return errors.New("Instagram could not use the short: " + why)
		}
		if err := i.Wait(ctx, delay); err != nil {
			return err
		}
		delay = min(delay*3/2, 30*time.Second)
	}
	return errors.New("Instagram is still working on the short after ten minutes. Try again")
}

func (i Instagram) state(ctx context.Context, prepared string) (state, why string, err error) {
	var now struct {
		Code   string `json:"status_code"`
		Status string `json:"status"`
	}
	if err := i.get(ctx, prepared+"?fields=status_code,status", &now); err != nil {
		return "", "", err
	}
	return now.Code, said(now.Status), nil
}

// Post posts what Prepare made ready, and gives the reel's id. It is
// asked once and never again, since a second time would be a second reel:
// when the answer is lost, Posted says what became of it.
func (i Instagram) Post(ctx context.Context, account, prepared string) (string, error) {
	var posted struct {
		ID string `json:"id"`
	}
	if _, err := i.ask(ctx, false, request(http.MethodPost, instagramAPI+account+"/media_publish", i.Token,
		map[string]any{"creation_id": prepared}), instagramRefused, &posted); err != nil {
		return "", err
	}
	if !plainID(posted.ID) {
		return "", errors.New("Instagram posted the reel but did not say where")
	}
	return posted.ID, nil
}

// Posted finds the reel that came of what Prepare made ready, and gives
// nothing when it was never posted. The API keeps no way from one to the
// other, so the reel is the newest one that says what p says.
func (i Instagram) Posted(ctx context.Context, account, prepared string, p Post) (string, error) {
	state, _, err := i.state(ctx, prepared)
	var no *refusal
	if errors.As(err, &no) && !transient(no.status) {
		return "", nil
	}
	if err != nil || state != "PUBLISHED" {
		return "", err
	}
	var newest struct {
		Data []struct {
			ID      string `json:"id"`
			Caption string `json:"caption"`
		} `json:"data"`
	}
	if err := i.get(ctx, account+"/media?fields=id,caption&limit=10", &newest); err != nil {
		return "", err
	}
	for _, m := range newest.Data {
		if m.Caption == caption(p) && plainID(m.ID) {
			return m.ID, nil
		}
	}
	return "", errors.New("Instagram has posted this short already. Look for it in the Instagram app")
}

// caption is the one text a reel has: the title on a line of its own, and
// the description under it.
func caption(p Post) string {
	return cut(strings.TrimSpace(p.Title+"\n\n"+p.Description), DescriptionLength)
}

// Link is where a reel is watched.
func (i Instagram) Link(ctx context.Context, id string) (string, error) {
	var at struct {
		Permalink string `json:"permalink"`
	}
	if err := i.get(ctx, id+"?fields=permalink", &at); err != nil {
		return "", err
	}
	return ownAddress(at.Permalink, func(host string) bool {
		return host == "www.instagram.com" || host == "instagram.com"
	})
}

// instagramRefused is Instagram's no in words, from the Graph API or from
// where the file goes, which each say it their own way.
func instagramRefused(status int, body []byte) error {
	var answer struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Said    string `json:"error_user_msg"`
		} `json:"error"`
		File struct {
			Message string `json:"message"`
		} `json:"debug_info"`
	}
	_ = json.Unmarshal(body, &answer)
	no := &refusal{status: status, later: transient(status)}
	words := answer.Error.Said
	if words == "" {
		words = answer.Error.Message
	}
	if words == "" {
		words = answer.File.Message
	}
	switch {
	case answer.Error.Code == 190 || status == http.StatusUnauthorized:
		return fmt.Errorf("Instagram does not take the token any more, paste a new one in the settings: %w", ErrSignedOut)
	case answer.Error.Code == 9:
		no.text = "Instagram takes no more posts on this account today. Try again tomorrow"
	case answer.Error.Code == 10 || answer.Error.Code >= 200 && answer.Error.Code < 300:
		no.text = "this token may not post to Instagram. Make it again with instagram_basic and instagram_content_publish"
	case transient(status) || answer.Error.Code == 4 || answer.Error.Code == 17 || answer.Error.Code == 32:
		no.text = "Instagram is busy. Try again in a few minutes"
	case words != "":
		no.text = "Instagram refused: " + said(words)
	default:
		no.text = fmt.Sprintf("Instagram refused, with code %d", status)
	}
	return no
}
