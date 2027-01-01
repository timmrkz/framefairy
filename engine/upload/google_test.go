package upload

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// browser does what a person's browser does with the page Google opens:
// it comes back to the app's port with whatever answer gives, asked from
// the address the app opened. It runs beside SignIn, the way one does.
func browser(t *testing.T, came chan<- int, answers ...func(asked url.Values) string) func(string) error {
	return func(address string) error {
		u, err := url.Parse(address)
		if err != nil {
			return err
		}
		if u.Host != "accounts.google.com" {
			t.Errorf("opened %s", u.Host)
		}
		asked := u.Query()
		go func() {
			for _, answer := range answers {
				r, err := http.Get(asked.Get("redirect_uri") + "/" + answer(asked))
				if err != nil {
					came <- 0
					continue
				}
				_, _ = io.Copy(io.Discard, r.Body)
				r.Body.Close()
				came <- r.StatusCode
			}
		}()
		return nil
	}
}

func TestSigningInToGoogle(t *testing.T) {
	s := served(t, says(200, `{"access_token":"a","refresh_token":"lasting","expires_in":3600}`, "content-type", "application/json"))
	came := make(chan int, 4)
	var asked url.Values
	lasting, err := s.net().SignIn(t.Context(), GoogleClient{ID: "id", Secret: "secret"}, browser(t, came,
		// A page or a program that only guessed the port gets nothing.
		func(url.Values) string { return "?code=stolen&state=guessed" },
		func(url.Values) string { return "favicon.ico" },
		func(q url.Values) string {
			asked = q
			return "?code=right&state=" + url.QueryEscape(q.Get("state"))
		}))
	if err != nil || lasting != "lasting" {
		t.Fatalf("got %q, %v", lasting, err)
	}
	if a, b, c := <-came, <-came, <-came; a != 404 || b != 404 || c != 200 {
		t.Errorf("the browser was answered %d, %d, %d", a, b, c)
	}
	if asked.Get("access_type") != "offline" || asked.Get("code_challenge_method") != "S256" ||
		asked.Get("scope") != googleScope || !strings.HasPrefix(asked.Get("redirect_uri"), "http://127.0.0.1:") {
		t.Errorf("asked %v", asked)
	}
	sent, _ := url.ParseQuery(string(s.calls[0].body))
	if sent.Get("code") != "right" || sent.Get("code_verifier") == "" || sent.Get("client_secret") != "secret" {
		t.Errorf("exchanged with %v", sent)
	}
}

func TestASignInThatDoesNotCome(t *testing.T) {
	came := make(chan int, 1)
	no := func(q url.Values) string { return "?error=access_denied&state=" + url.QueryEscape(q.Get("state")) }
	if _, err := served(t).net().SignIn(t.Context(), GoogleClient{}, browser(t, came, no)); err == nil || !strings.Contains(err.Error(), "called off") {
		t.Error(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	if _, err := served(t).net().SignIn(ctx, GoogleClient{}, func(string) error { cancel(); return nil }); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if _, err := served(t).net().SignIn(t.Context(), GoogleClient{}, func(string) error { return errors.New("no browser") }); err == nil {
		t.Error("a browser that did not open was waited for")
	}
}

func TestATokenIsMadeOnceWhileItLasts(t *testing.T) {
	json := []string{"content-type", "application/json"}
	s := served(t, says(200, `{"access_token":"a","expires_in":3600}`, json...), says(400, `{"error":"invalid_grant"}`, json...),
		says(401, `{"error":"invalid_client"}`, json...))
	token := s.net().Tokens(GoogleClient{ID: "id"}, "lasting")
	for range 3 {
		if got, err := token(t.Context()); err != nil || got != "a" {
			t.Fatalf("got %q, %v", got, err)
		}
	}
	if len(s.calls) != 1 {
		t.Errorf("asked %d times", len(s.calls))
	}
	if _, err := s.net().Tokens(GoogleClient{}, "taken back")(t.Context()); !errors.Is(err, ErrSignedOut) {
		t.Error(err)
	}
	if _, err := s.net().Tokens(GoogleClient{}, "x")(t.Context()); err == nil || errors.Is(err, ErrSignedOut) || !strings.Contains(err.Error(), "client ID") {
		t.Error(err)
	}
}
