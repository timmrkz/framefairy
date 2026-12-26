package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/rs/zerolog"

	"framefairy/engine"
)

// ---------------------------------------------------------------------------
// The accounts shorts are uploaded to, in the settings
//
// The engine keeps them, see engine/accounts.go. Here is only what the
// settings press: connect, stop waiting for the browser, remove.
// ---------------------------------------------------------------------------

// connecting is the sign-ins under way, one for each service. A person
// who closed the page in the browser presses Connect again, and the first
// one is over.
type connecting struct {
	mu   sync.Mutex
	stop map[string]context.CancelFunc
}

// begin ends the sign-in under way at the service and gives the next one
// its context.
func (c *connecting) begin(ctx context.Context, service string) (context.Context, context.CancelFunc) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if stop := c.stop[service]; stop != nil {
		stop()
	}
	if c.stop == nil {
		c.stop = map[string]context.CancelFunc{}
	}
	ctx, stop := context.WithCancel(ctx)
	c.stop[service] = stop
	return ctx, stop
}

// end ends every sign-in under way.
func (c *connecting) end() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, stop := range c.stop {
		stop()
	}
}

// Accounts are the services shorts can be uploaded to, each with the
// account connected there.
func (s *FrameFairy) Accounts() []engine.Account { return s.machine().Accounts().List() }

// ConnectAccount connects an account with what was typed for it, and
// answers once the service took it. For YouTube that is after a sign-in
// in the browser, however long the person takes, or until
// CancelConnecting. A sign-in called off is no failure and changes
// nothing.
func (s *FrameFairy) ConnectAccount(service string, with engine.Credentials) error {
	ctx, stop := s.connecting.begin(context.Background(), service)
	defer stop()
	err := s.machine().Accounts().Connect(ctx, service, with, s.browse)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	if err != nil {
		return err
	}
	// What waited for the account goes now.
	for _, path := range s.store.Episodes() {
		for key := range s.store.machine.Episode(path).Uploads() {
			if _, err := engine.EditUpload(s.store.files, path, key, func(u *engine.Upload) error { u.Reconnected(); return nil }); err != nil {
				theLog.line(zerolog.WarnLevel, "uploads").Str("video", filepath.Base(path)).Err(err).
					Msg("what waited for an account could not be tried again")
			}
		}
		s.followUploads(path)
	}
	s.accountsChanged()
	return nil
}

// accountsChanged tells the window, and every video with a clip that says
// where it goes.
func (s *FrameFairy) accountsChanged() {
	uploadsEvent.to(s.tell)
	for _, path := range s.store.Episodes() {
		if len(s.store.machine.Episode(path).Uploads()) > 0 {
			s.told(path)
		}
	}
}

// CancelConnecting stops waiting for the sign-in in the browser.
func (s *FrameFairy) CancelConnecting() { s.connecting.end() }

// DisconnectAccount takes an account off this machine. What was uploaded
// to it stays there.
func (s *FrameFairy) DisconnectAccount(service string) error {
	if err := s.machine().Accounts().Disconnect(service); err != nil {
		return err
	}
	s.accountsChanged()
	return nil
}

// OpenAccountPage opens the page where what connects a service is made,
// in the browser. Only the pages the engine has written down.
func (s *FrameFairy) OpenAccountPage(service string) error {
	page, ok := engine.AccountPage(service)
	if !ok {
		return fmt.Errorf("there is no service called %s", service)
	}
	return s.browse(page)
}

// browse opens a page in the person's browser. Its address comes from the
// Go side, never from the window.
func (s *FrameFairy) browse(address string) error {
	if !strings.HasPrefix(address, "https://") {
		return errors.New("only a page on the web is opened")
	}
	if s.browser != nil {
		return s.browser(address)
	}
	if s.app == nil {
		return errors.New("there is no app to open it from")
	}
	return s.app.Browser.OpenURL(address)
}
