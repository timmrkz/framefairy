package engine

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/spf13/afero"

	"framefairy/engine/upload"
)

// companyAnswers is a network whose answers are given by the host and the
// path asked, and none for the rest, noting each address asked.
type companyAnswers struct {
	answers map[string]string
	asked   []string
}

func (c *companyAnswers) RoundTrip(r *http.Request) (*http.Response, error) {
	at := r.URL.Host + r.URL.Path
	c.asked = append(c.asked, r.URL.String())
	status, body := http.StatusOK, c.answers[at]
	if body == "" {
		status, body = http.StatusBadRequest, "{}"
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func accountsMachine(answers map[string]string) (*Machine, *memKeys, *companyAnswers) {
	m := NewMachine(afero.NewMemMapFs())
	keys, network := newMemKeys(nil), &companyAnswers{answers: answers}
	m.keys, m.network = keys, network
	m.UseAccounts(newKeptAccounts(m))
	return m, keys, network
}

func accountNamed(t *testing.T, m *Machine, service string) Account {
	t.Helper()
	for _, a := range m.Accounts().List() {
		if a.Service == service {
			return a
		}
	}
	t.Fatalf("no service %s", service)
	return Account{}
}

var googleAnswers = map[string]string{
	"oauth2.googleapis.com/token":                `{"access_token":"hour","refresh_token":"lasting","expires_in":3600}`,
	"youtube.googleapis.com/youtube/v3/channels": `{"items":[{"snippet":{"title":"My channel"}}]}`,
}

// signIn is a person who signs in: the browser comes back to the app.
func signIn(address string) error {
	u, err := url.Parse(address)
	if err != nil {
		return err
	}
	q := u.Query()
	go func() {
		if r, err := http.Get(q.Get("redirect_uri") + "/?code=c&state=" + url.QueryEscape(q.Get("state"))); err == nil {
			r.Body.Close()
		}
	}()
	return nil
}

func TestYouTubeIsConnectedAndTakenAway(t *testing.T) {
	m, keys, network := accountsMachine(googleAnswers)
	accounts := m.Accounts()
	if a := accountNamed(t, m, upload.YouTubeName); a.Connected || !a.Keeps {
		t.Fatalf("%+v", a)
	}
	client := Credentials{ClientID: " 1.apps.googleusercontent.com\n", ClientSecret: " GOCSPX-secret "}
	if err := accounts.Connect(t.Context(), upload.YouTubeName, client, signIn); err != nil {
		t.Fatal(err)
	}
	if a := accountNamed(t, m, upload.YouTubeName); !a.Connected || a.Name != "My channel" {
		t.Errorf("%+v", a)
	}
	// The channel's name is what is read without the secret, and the
	// secret goes nowhere but into the keychain.
	if hint := keys.hint("Frame Fairy: YouTube"); hint != "My channel" {
		t.Errorf("the hint is %q", hint)
	}
	if keys.reads != 0 {
		t.Errorf("the list read the secret %d times", keys.reads)
	}
	for _, address := range network.asked {
		if strings.Contains(address, "GOCSPX") || strings.Contains(address, "lasting") {
			t.Errorf("a secret is in the address %s", address)
		}
	}
	service, err := accounts.Open(t.Context(), upload.YouTubeName)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := accounts.Open(t.Context(), upload.YouTubeName); again == nil || keys.reads != 1 {
		t.Errorf("read %d times for two uploads", keys.reads)
	}
	_ = service
	// Signed in again with nothing typed again.
	if err := accounts.Connect(t.Context(), upload.YouTubeName, Credentials{}, signIn); err != nil {
		t.Error(err)
	}
	if err := accounts.Disconnect(upload.YouTubeName); err != nil {
		t.Fatal(err)
	}
	if a := accountNamed(t, m, upload.YouTubeName); a.Connected || a.Name != "" || len(keys.items) != 0 {
		t.Errorf("%+v, kept %v", a, keys.items)
	}
	if _, err := accounts.Open(t.Context(), upload.YouTubeName); err == nil {
		t.Error("an account taken away still opens")
	}
}

func TestInstagramIsConnectedByAToken(t *testing.T) {
	m, keys, _ := accountsMachine(map[string]string{
		"graph.facebook.com/v26.0/me/assigned_instagram_accounts": `{"data":[{"id":"7","username":"me"}]}`})
	if err := m.Accounts().Connect(t.Context(), upload.InstagramName, Credentials{Token: "EAAtoken\n"}, nil); err != nil {
		t.Fatal(err)
	}
	if a := accountNamed(t, m, upload.InstagramName); !a.Connected || a.Name != "me" || a.Keeps {
		t.Errorf("%+v", a)
	}
	if !strings.Contains(keys.items["Frame Fairy: Instagram"], "EAAtoken") {
		t.Error("the token is not kept")
	}
	reels, err := m.Accounts().Open(t.Context(), upload.InstagramName)
	if r, ok := reels.(upload.Reels); err != nil || !ok || r.To.ID != "7" || r.Token != "EAAtoken" {
		t.Errorf("%+v, %v", reels, err)
	}
}

// What cannot be right is refused before anything is asked, and nothing
// is kept of an account that did not open.
func TestAnAccountThatIsNoneIsNotKept(t *testing.T) {
	never := func(string) error { t.Error("the browser opened"); return nil }
	for _, c := range []struct {
		service string
		c       Credentials
		want    string
	}{
		{upload.YouTubeName, Credentials{}, "client ID"},
		{upload.YouTubeName, Credentials{ClientID: "me@example.com", ClientSecret: "s"}, "client ID"},
		{upload.YouTubeName, Credentials{ClientID: "1.apps.googleusercontent.com"}, "client secret"},
		{upload.InstagramName, Credentials{}, "token"},
		{upload.InstagramName, Credentials{Token: "IGQVJ"}, "EAA"},
		{upload.InstagramName, Credentials{Token: "EAAwrong"}, "opens no Instagram account"},
		{"tiktok", Credentials{}, "no service"},
	} {
		m, keys, _ := accountsMachine(nil)
		err := m.Accounts().Connect(t.Context(), c.service, c.c, never)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %+v: %v", c.service, c.c, err)
		}
		if len(keys.items) != 0 {
			t.Errorf("%s kept %v", c.service, keys.items)
		}
	}
	m, keys, _ := accountsMachine(googleAnswers)
	keys.refuse = true
	if err := m.Accounts().Connect(t.Context(), upload.YouTubeName,
		Credentials{ClientID: "1.apps.googleusercontent.com", ClientSecret: "s"}, signIn); err == nil || !strings.Contains(err.Error(), "no keychain") {
		t.Error(err)
	}
}

// A machine nobody handed accounts, a test's, has the services and no
// account, and reaches none.
func TestAMachineOfATestHasNoAccounts(t *testing.T) {
	m := NewMachine(afero.NewMemMapFs())
	if got := m.Accounts().List(); len(got) != 2 || got[0].Connected || got[1].Connected || got[0].Title != "YouTube" {
		t.Errorf("%+v", got)
	}
	if _, err := m.Accounts().Open(context.Background(), upload.YouTubeName); err == nil || !strings.Contains(err.Error(), "YouTube is not connected") {
		t.Error(err)
	}
}
