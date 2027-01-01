package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"unicode"

	"framefairy/engine/upload"
)

// ---------------------------------------------------------------------------
// The accounts shorts are uploaded to
//
// One account for each service, the person's own, reached with what they
// were given there: the client ID and secret of their own Google project
// and a sign-in in the browser for YouTube, and a token of their own Meta
// app for Instagram. There is no server of ours in between, and no app of
// ours at Google or Meta: a short goes from this machine to the service.
//
// What opens an account is kept the way a key to a model is, in the
// keychain, see keys.go, one item for each service, with the account's
// name beside it where it is read without the secret. It is never in a
// file, a log or the settings.
// ---------------------------------------------------------------------------

// Account is a service shorts can be uploaded to, and the account there
// when one is connected.
type Account struct {
	// Service is how the code knows it, upload.YouTubeName, and Title how
	// a person does.
	Service string `json:"service"`
	Title   string `json:"title"`
	// Connected is whether an account is, and Name what it is called.
	Connected bool   `json:"connected"`
	Name      string `json:"name"`
	// Keeps is whether the service keeps a short until its day, so the app
	// need not be open then.
	Keeps bool `json:"keeps"`
	// KeysAt is where a person gets what connects it, as it is said.
	KeysAt string `json:"keysAt"`
}

// Credentials are what a person types to connect an account: the client
// ID and the client secret for YouTube, and the token for Instagram.
type Credentials struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
	Token        string `json:"token"`
}

// Accounts are the accounts of the machine. A machine NewMachine makes has
// none, so a test never reaches a person's channel. UseSystem hands it
// the ones in the keychain.
type Accounts interface {
	// List is every service, connected or not. It reads no secret.
	List() []Account
	// Connect connects an account and keeps it. A service with a sign-in
	// of its own opens its page with open.
	Connect(ctx context.Context, service string, c Credentials, open func(address string) error) error
	Disconnect(service string) error
	// Open is the service, ready to be asked.
	Open(ctx context.Context, service string) (upload.Service, error)
}

// Accounts are the accounts shorts can be uploaded to, none but their
// services on a machine that was handed none.
func (m *Machine) Accounts() Accounts {
	if m.accounts == nil {
		return noAccounts{}
	}
	return m.accounts
}

// UseAccounts hands the machine its accounts: UseSystem the ones in the
// keychain, and a test its own.
func (m *Machine) UseAccounts(a Accounts) { m.accounts = a }

type service struct {
	name, title string
	// item is the keychain item, see Provider.Item.
	item string
	// keysPage is where what connects it is made, see Provider.KeysPage.
	keysPage, keysAt string
}

// services are the services shorts can be uploaded to, in the order they
// are shown. Nothing changes the table, see providers.
var services = []service{
	{upload.YouTubeName, "YouTube", "Frame Fairy: YouTube", "https://console.cloud.google.com/auth/clients", "console.cloud.google.com"},
	{upload.InstagramName, "Instagram", "Frame Fairy: Instagram", "https://developers.facebook.com/apps", "developers.facebook.com"},
}

func serviceNamed(name string) (service, bool) {
	for _, s := range services {
		if s.name == name {
			return s, true
		}
	}
	return service{}, false
}

// AccountPage is where a person gets what connects a service. Only the
// addresses written in the table are ever opened.
func AccountPage(name string) (string, bool) {
	s, ok := serviceNamed(name)
	return s.keysPage, ok
}

func (s service) account(connected bool, name string) Account {
	return Account{Service: s.name, Title: s.title, Connected: connected, Name: name,
		Keeps: upload.Keeps(s.name), KeysAt: s.keysAt}
}

func noService(name string) error { return renderErr("there is no service called %s", name) }

type noAccounts struct{}

func (noAccounts) List() []Account {
	out := make([]Account, len(services))
	for i, s := range services {
		out[i] = s.account(false, "")
	}
	return out
}

func (noAccounts) Connect(context.Context, string, Credentials, func(string) error) error {
	return errNoKeychain
}
func (noAccounts) Disconnect(string) error { return nil }
func (noAccounts) Open(_ context.Context, name string) (upload.Service, error) {
	return nil, notConnected(name)
}

func notConnected(name string) error {
	title := name
	if s, ok := serviceNamed(name); ok {
		title = s.title
	}
	return saidErr("%s is not connected. Connect it in the settings.", title)
}

// keptAccounts are the accounts in the machine's keychain, reached over
// the machine's network.
type keptAccounts struct {
	m *Machine
	// mu guards what was asked before: whether each account is there, for
	// the state of a video asks four times a second, and the service made
	// ready, which holds the token of the hour.
	mu    sync.Mutex
	known map[string]Account
	ready map[string]upload.Service
	// turn counts the changes, so a service made ready from a secret read
	// before one is not kept after it.
	turn int
}

func newKeptAccounts(m *Machine) *keptAccounts {
	return &keptAccounts{m: m, known: map[string]Account{}, ready: map[string]upload.Service{}}
}

// accountSecret is what an account's keychain item holds.
type accountSecret struct {
	// Client and Lasting open YouTube: the client, and the token later
	// ones are made from.
	Client  upload.GoogleClient `json:"client,omitzero"`
	Lasting string              `json:"lasting,omitempty"`
	// Token and To open Instagram.
	Token string         `json:"token,omitempty"`
	To    upload.Account `json:"to,omitzero"`
}

func (a *keptAccounts) List() []Account {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]Account, len(services))
	for i, s := range services {
		known, ok := a.known[s.name]
		if !ok {
			keys := a.m.keyStore()
			if known = s.account(keys.has(s.item), ""); known.Connected {
				known.Name = keys.hint(s.item)
			}
			a.known[s.name] = known
		}
		out[i] = known
	}
	return out
}

// forget has an account asked about again.
func (a *keptAccounts) forget(name string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.turn++
	delete(a.known, name)
	delete(a.ready, name)
}

// net is how the services are reached: over the machine's network, with
// no redirect followed, see companies, and with no limit on the whole of
// a request, since a short takes as long as the line does. A line that
// stands still is given up on by the upload itself.
func (a *keptAccounts) net() upload.Net {
	client := a.m.companies()
	client.Timeout = 0
	return upload.Net{Client: client, Wait: a.m.wait}
}

func (a *keptAccounts) secret(ctx context.Context, s service) (accountSecret, error) {
	var kept accountSecret
	raw, ok := a.m.keyStore().get(ctx, s.item)
	if !ok || json.Unmarshal([]byte(raw), &kept) != nil {
		return accountSecret{}, notConnected(s.name)
	}
	return kept, nil
}

func (a *keptAccounts) Connect(ctx context.Context, name string, c Credentials, open func(string) error) error {
	s, ok := serviceNamed(name)
	if !ok {
		return noService(name)
	}
	c.ClientID, c.ClientSecret, c.Token = strings.TrimSpace(c.ClientID), strings.TrimSpace(c.ClientSecret), strings.TrimSpace(c.Token)
	var kept accountSecret
	var called string
	var err error
	if name == upload.YouTubeName {
		kept, called, err = a.youtube(ctx, s, c, open)
	} else {
		kept, called, err = a.instagram(ctx, c)
	}
	if err != nil {
		return accountErr(err)
	}
	body, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	defer a.forget(name)
	if err := a.m.keyStore().set(s.item, string(body), called); err != nil {
		if errors.Is(err, errNoKeychain) {
			return renderErr("this machine has no keychain to keep the account in.")
		}
		return renderErr("the keychain did not take the account: %s", err)
	}
	return nil
}

func (a *keptAccounts) youtube(ctx context.Context, s service, c Credentials, open func(string) error) (accountSecret, string, error) {
	// Signing in again needs no client typed again.
	if c.ClientID == "" && c.ClientSecret == "" {
		if kept, err := a.secret(ctx, s); err == nil {
			c.ClientID, c.ClientSecret = kept.Client.ID, kept.Client.Secret
		}
	}
	if !strings.HasSuffix(c.ClientID, ".apps.googleusercontent.com") || !keyIsSane(c.ClientID) {
		return accountSecret{}, "", renderErr("that is not a client ID. It ends in .apps.googleusercontent.com.")
	}
	if !keyIsSane(c.ClientSecret) {
		return accountSecret{}, "", renderErr("that is not a client secret.")
	}
	net := a.net()
	kept := accountSecret{Client: upload.GoogleClient{ID: c.ClientID, Secret: c.ClientSecret}}
	var err error
	if kept.Lasting, err = net.SignIn(ctx, kept.Client, open); err != nil {
		return accountSecret{}, "", err
	}
	called, err := upload.YouTube{Net: net, Token: net.Tokens(kept.Client, kept.Lasting)}.Channel(ctx)
	return kept, called, err
}

func (a *keptAccounts) instagram(ctx context.Context, c Credentials) (accountSecret, string, error) {
	if !keyIsSane(c.Token) {
		return accountSecret{}, "", renderErr("that is not a token.")
	}
	if strings.HasPrefix(c.Token, "IG") {
		return accountSecret{}, "", renderErr("this token cannot upload a file from this machine. " +
			"Make one with Unified login, it starts with EAA.")
	}
	to, err := upload.Instagram{Net: a.net(), Token: c.Token}.Account(ctx)
	return accountSecret{Token: c.Token, To: to}, to.Name, err
}

// Disconnect takes an account off this machine. What was uploaded stays
// where it is.
func (a *keptAccounts) Disconnect(name string) error {
	s, ok := serviceNamed(name)
	if !ok {
		return noService(name)
	}
	a.m.keyStore().remove(s.item)
	a.forget(name)
	return nil
}

func (a *keptAccounts) Open(ctx context.Context, name string) (upload.Service, error) {
	s, ok := serviceNamed(name)
	if !ok {
		return nil, noService(name)
	}
	a.mu.Lock()
	ready, turn := a.ready[name], a.turn
	a.mu.Unlock()
	if ready != nil {
		return ready, nil
	}
	// Read with no lock held, since the keychain may ask the person first.
	kept, err := a.secret(ctx, s)
	if err != nil {
		return nil, err
	}
	if name == upload.YouTubeName {
		net := a.net()
		ready = upload.Channel{YouTube: upload.YouTube{Net: net, Token: net.Tokens(kept.Client, kept.Lasting)}}
	} else {
		ready = upload.Reels{Instagram: upload.Instagram{Net: a.net(), Token: kept.Token}, To: kept.To}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.turn == turn {
		a.ready[name] = ready
	}
	return ready, nil
}

// accountErr is an error of the services as the app says one, a sentence.
func accountErr(err error) error {
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}
	said := []rune(sentence(err.Error()))
	return saidErr("%s", string(unicode.ToUpper(said[0]))+string(said[1:]))
}
