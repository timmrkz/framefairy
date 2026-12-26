package upload

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/oauth2"
)

// Signing in to Google the way a program on a person's machine does, RFC
// 8252: the browser opens Google's own page, and Google sends it back to
// a port of this machine with a code, which only the program that asked
// can turn into a token, by PKCE.

// googleScope is what is asked for: YouTube, and nothing else of the
// account. The narrower one for uploads alone can neither say which
// channel it is, nor move or take off a short that waits for its day.
const googleScope = "https://www.googleapis.com/auth/youtube"

var googleEndpoint = oauth2.Endpoint{
	AuthURL:   "https://accounts.google.com/o/oauth2/v2/auth",
	TokenURL:  "https://oauth2.googleapis.com/token",
	AuthStyle: oauth2.AuthStyleInParams,
}

// GoogleClient is the person's own OAuth client, of the kind Desktop app,
// from their own Google Cloud project.
type GoogleClient struct {
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

func (c GoogleClient) config(back string) *oauth2.Config {
	return &oauth2.Config{ClientID: c.ID, ClientSecret: c.Secret, Endpoint: googleEndpoint,
		RedirectURL: back, Scopes: []string{googleScope}}
}

// signedInPage is what the browser shows once the person is back. It says
// nothing that came with the request.
const signedInPage = `<!doctype html><html lang="en"><meta charset="utf-8"><title>%[1]s</title>` +
	`<style>html{color-scheme:dark;background:#161616;color:#eee;font:15px/1.5 -apple-system,system-ui,sans-serif}` +
	`body{display:grid;place-content:center;min-height:100vh;margin:0;text-align:center}</style>` +
	`<h1>%[1]s</h1><p>%[2]s</p></html>`

// SignIn has the person sign in, in the browser open opens, and gives the
// token that later ones are made from. It waits until they are back or ctx
// ends.
func (n Net) SignIn(ctx context.Context, c GoogleClient, open func(address string) error) (string, error) {
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("no port for the browser to come back to: %w", err)
	}
	config := c.config("http://" + listener.Addr().String())
	state, verifier := rand.Text(), oauth2.GenerateVerifier()

	type answer struct{ code, refused string }
	back := make(chan answer, 1)
	server := &http.Server{ReadHeaderTimeout: 10 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			// Any program and any web page of this machine can knock here.
			// Only who was sent by the page just opened knows the state.
			if r.Method != http.MethodGet || r.URL.Path != "/" ||
				subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
				http.NotFound(w, r)
				return
			}
			got := answer{code: q.Get("code"), refused: q.Get("error")}
			title, text := "Signed in", "You can close this page and go back to the app."
			if got.code == "" {
				title, text = "Not signed in", "Go back to the app to try again."
			}
			w.Header().Set("content-type", "text/html; charset=utf-8")
			w.Header().Set("connection", "close")
			_, _ = fmt.Fprintf(w, signedInPage, title, text)
			select {
			case back <- got:
			default:
			}
		})}
	served := make(chan struct{})
	// No recover: this only hands requests on, and net/http recovers what
	// answers them.
	go func() {
		defer close(served)
		_ = server.Serve(listener)
	}()
	defer func() {
		// The page the browser is being sent is let through first.
		closing, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		if server.Shutdown(closing) != nil {
			_ = server.Close()
		}
		<-served
	}()

	// A sign-in that is asked for again gives a token for later only with
	// consent asked for again as well.
	if err := open(config.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.S256ChallengeOption(verifier),
		oauth2.SetAuthURLParam("prompt", "consent"))); err != nil {
		return "", fmt.Errorf("the browser did not open: %w", err)
	}
	var got answer
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case got = <-back:
	}
	if got.code == "" {
		if got.refused == "access_denied" {
			return "", errors.New("the sign-in was called off in the browser")
		}
		return "", errors.New("Google refused the sign-in: " + said(got.refused))
	}
	token, err := config.Exchange(context.WithValue(ctx, oauth2.HTTPClient, n.Client), got.code, oauth2.VerifierOption(verifier))
	if err != nil {
		return "", googleRefused(err)
	}
	if token.RefreshToken == "" {
		return "", errors.New("Google gave no lasting sign-in. Remove the app at myaccount.google.com/connections, then try again")
	}
	return token.RefreshToken, nil
}

// Tokens gives a token good for the next request, made from the lasting
// one a sign-in gave, and only as often as one runs out.
func (n Net) Tokens(c GoogleClient, lasting string) func(ctx context.Context) (string, error) {
	held := make(chan *oauth2.Token, 1)
	held <- nil
	return func(ctx context.Context) (string, error) {
		var last *oauth2.Token
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case last = <-held:
		}
		defer func() { held <- last }()
		if last.Valid() {
			return last.AccessToken, nil
		}
		fresh, err := c.config("").TokenSource(context.WithValue(ctx, oauth2.HTTPClient, n.Client),
			&oauth2.Token{RefreshToken: lasting}).Token()
		if err != nil {
			return "", googleRefused(err)
		}
		last = fresh
		return last.AccessToken, nil
	}
}

// googleRefused is why Google gave no token, in words.
func googleRefused(err error) error {
	var no *oauth2.RetrieveError
	if !errors.As(err, &no) {
		var at *url.Error
		if errors.As(err, &at) {
			return unreachable(err)
		}
		return fmt.Errorf("Google gave no sign-in: %w", err)
	}
	switch no.ErrorCode {
	case "invalid_grant":
		return fmt.Errorf("Google does not take the sign-in any more, connect YouTube again in the settings: %w", ErrSignedOut)
	case "invalid_client", "unauthorized_client":
		return errors.New("Google does not know this client ID and secret. Copy both again from your Google project")
	}
	if transient(no.Response.StatusCode) {
		return errors.New("Google is busy. Try again in a few minutes")
	}
	return errors.New("Google gave no sign-in: " + said(no.ErrorCode+" "+no.ErrorDescription))
}
