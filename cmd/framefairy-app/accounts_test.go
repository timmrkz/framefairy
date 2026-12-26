package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"framefairy/engine"
	"framefairy/engine/upload"
)

// standInAccounts are accounts no service is behind: one is connected by
// what is typed for it, YouTube once the person signed in in the browser,
// and what is uploaded is noted.
type standInAccounts struct {
	mu    sync.Mutex
	names map[string]string
	// services are what Open hands out, by name.
	services map[string]upload.Service
	// refuse is why the next Connect is refused.
	refuse error
	// waits, when set, has YouTube's sign-in wait until it is called off,
	// told here that it does.
	waits chan struct{}
}

func (a *standInAccounts) List() []engine.Account {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := (&engine.Machine{}).Accounts().List()
	for i := range out {
		out[i].Name, out[i].Connected = a.names[out[i].Service], a.names[out[i].Service] != ""
	}
	return out
}

func (a *standInAccounts) Connect(ctx context.Context, service string, _ engine.Credentials, open func(string) error) error {
	if a.refuse != nil {
		return a.refuse
	}
	if service == upload.YouTubeName {
		if err := open("https://accounts.google.com/"); err != nil {
			return err
		}
		if a.waits != nil {
			a.waits <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.names == nil {
		a.names = map[string]string{}
	}
	a.names[service] = "Mine"
	return nil
}

func (a *standInAccounts) Disconnect(service string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.names, service)
	return nil
}

func (a *standInAccounts) Open(_ context.Context, service string) (upload.Service, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.names[service] == "" {
		return nil, errors.New(service + " is not connected.")
	}
	return a.services[service], nil
}

func TestTheSettingsConnectAnAccount(t *testing.T) {
	s := emptyMachine(t)
	accounts := &standInAccounts{}
	s.store.machine.UseAccounts(accounts)
	var opened []string
	s.browser = func(address string) error { opened = append(opened, address); return nil }
	heard := &heardWindow{}
	s.tell = heard
	if got := s.Accounts(); len(got) != 2 || got[0].Connected {
		t.Fatalf("%+v", got)
	}
	if err := s.ConnectAccount(upload.YouTubeName, engine.Credentials{}); err != nil {
		t.Fatal(err)
	}
	if got := s.Accounts(); !got[0].Connected || got[0].Name != "Mine" || got[1].Connected {
		t.Errorf("%+v", got)
	}
	if err := s.DisconnectAccount(upload.YouTubeName); err != nil || s.Accounts()[0].Connected {
		t.Errorf("still connected, %v", err)
	}
	if !slices.Equal(heard.names, []string{"uploads", "uploads"}) {
		t.Errorf("the window was told %v", heard.names)
	}
	accounts.refuse = errors.New("no")
	if err := s.ConnectAccount(upload.InstagramName, engine.Credentials{}); err == nil {
		t.Error("a refusal was not said")
	}
	if err := s.OpenAccountPage(upload.InstagramName); err != nil {
		t.Error(err)
	}
	if err := s.OpenAccountPage("tiktok"); err == nil {
		t.Error("a service that is not there had a page")
	}
	if !slices.Equal(opened, []string{"https://accounts.google.com/", "https://developers.facebook.com/apps"}) {
		t.Errorf("opened %v", opened)
	}
	if err := s.browse("file:///etc/passwd"); err == nil || !strings.Contains(err.Error(), "web") {
		t.Errorf("a file was opened: %v", err)
	}
}

// A person closes the page in the browser. Cancel ends the wait, a second
// Connect does too, and neither is a failure.
func TestASignInIsCalledOff(t *testing.T) {
	s := emptyMachine(t)
	accounts := &standInAccounts{waits: make(chan struct{})}
	s.store.machine.UseAccounts(accounts)
	s.browser = func(string) error { return nil }
	done := make(chan error)
	connect := func() {
		go func() { done <- s.ConnectAccount(upload.YouTubeName, engine.Credentials{}) }()
		<-accounts.waits
	}
	connect()
	s.CancelConnecting()
	if err := <-done; err != nil {
		t.Error(err)
	}
	connect()
	connect()
	if err := <-done; err != nil {
		t.Error(err)
	}
	s.CancelConnecting()
	if err := <-done; err != nil {
		t.Error(err)
	}
	if s.Accounts()[0].Connected {
		t.Error("connected without a sign-in")
	}
}
