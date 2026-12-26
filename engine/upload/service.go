package upload

import (
	"context"
	"errors"
	"net/url"
	"strings"
)

// Online is a short that is on a service: its id there, and where it is
// watched.
type Online struct {
	ID   string
	Link string
}

// Service is a service shorts go to, signed in to.
type Service interface {
	// Upload puts the short there. A service that posts what it was given
	// in a second step says before that step, to note, what it calls it,
	// and is handed it back as prepared when the upload before this one
	// never said how it ended. So a short is never posted twice.
	Upload(ctx context.Context, p Post, f File, prepared string, note func(prepared string) error) (Online, error)
	// Move changes when a short the service keeps goes public and what it
	// says, and Remove takes one off. Only for a service that Keeps.
	Move(ctx context.Context, id string, p Post) error
	Remove(ctx context.Context, id string) error
}

// Keeps says whether the service of that name keeps a short until its
// day. One that does not has to be given it on the day.
func Keeps(service string) bool { return service == YouTubeName }

// OwnLink says whether link leads to the service's own pages, over https,
// so a link read from a file can be opened.
func OwnLink(service, link string) bool {
	host := map[string]string{YouTubeName: "youtube.com", InstagramName: "instagram.com"}[service]
	u, err := url.Parse(link)
	return err == nil && host != "" && u.Scheme == "https" && strings.TrimPrefix(u.Host, "www.") == host && u.User == nil
}

// The names the services go by, in the files and between Go and the
// interface.
const (
	YouTubeName   = "youtube"
	InstagramName = "instagram"
)

// Channel is YouTube as a Service.
type Channel struct{ YouTube }

// Upload is Service.Upload. YouTube takes a short in one step.
func (c Channel) Upload(ctx context.Context, p Post, f File, _ string, _ func(string) error) (Online, error) {
	id, err := c.YouTube.Upload(ctx, p, f)
	if err != nil {
		return Online{}, err
	}
	return Online{ID: id, Link: ShortLink(id)}, nil
}

// Reels is one Instagram account as a Service.
type Reels struct {
	Instagram
	To Account
}

// Upload is Service.Upload: the reel is made ready, then posted.
func (r Reels) Upload(ctx context.Context, p Post, f File, prepared string, note func(string) error) (Online, error) {
	if prepared != "" {
		id, err := r.Posted(ctx, r.To.ID, prepared, p)
		if err != nil || id != "" {
			return r.online(ctx, id), err
		}
	}
	prepared, err := r.Prepare(ctx, r.To.ID, p, f)
	if err != nil {
		return Online{}, err
	}
	// Written down first: from here on the reel may be out.
	if err := note(prepared); err != nil {
		return Online{}, err
	}
	id, err := r.Post(ctx, r.To.ID, prepared)
	if err != nil {
		if there, _ := r.Posted(ctx, r.To.ID, prepared, p); there != "" {
			return r.online(ctx, there), nil
		}
		return Online{}, err
	}
	return r.online(ctx, id), nil
}

// online is the reel with its link, and with the account's page for a
// reel that is out but whose own link did not come.
func (r Reels) online(ctx context.Context, id string) Online {
	if id == "" {
		return Online{}
	}
	link, err := r.Link(ctx, id)
	if err != nil {
		link = "https://www.instagram.com/"
	}
	return Online{ID: id, Link: link}
}

var errKeepsNone = errors.New("Instagram keeps no short until its day")

// Move is no thing Instagram does.
func (r Reels) Move(context.Context, string, Post) error { return errKeepsNone }

// Remove is no thing Instagram does.
func (r Reels) Remove(context.Context, string) error { return errKeepsNone }
