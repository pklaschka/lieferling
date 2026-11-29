package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/pklaschka/lieferling/internal/account"
	"github.com/pklaschka/lieferling/internal/forge"
	"github.com/pklaschka/lieferling/internal/store"
)

// Signing in to GitHub, Forgejo and Gitea, where a private repository fails.

func init() {
	application.RegisterEvent[application.Void]("accounts:changed") // after signing in or out
	application.RegisterEvent[application.Void]("accounts:open")    // from the app menu
}

// LoginCode is what the code dialog shows.
type LoginCode struct {
	UserCode        string `json:"userCode"`
	VerificationURI string `json:"verificationUri"`
	ExpiresIn       int    `json:"expiresIn"` // seconds
}

// the GitHub code waiting for confirmation, one at a time
var (
	loginMu sync.Mutex
	login   *account.DeviceCode
)

// StartLogin asks GitHub for a code the user confirms in the browser.
func (s *AppService) StartLogin(ctx context.Context, host string) (LoginCode, error) {
	if account.Method(host) != account.MethodDevice {
		return LoginCode{}, errors.New("Bei diesem Server meldest du dich mit einem Token an.")
	}
	d, err := s.store.AccountClient().RequestCode(ctx)
	if err != nil {
		return LoginCode{}, deviceError(err)
	}
	loginMu.Lock()
	login = &d
	loginMu.Unlock()
	return LoginCode{UserCode: d.UserCode, VerificationURI: d.VerificationURI, ExpiresIn: int(time.Until(d.ExpiresAt).Seconds())}, nil
}

// AwaitLogin waits until the code from StartLogin was confirmed, then checks
// the token against repo's releases (repo may be "") and stores it.
// Cancelling the call ends the wait; that is no error. The list is fresh
// when it returns.
func (s *AppService) AwaitLogin(ctx context.Context, host, repo string) (account.Account, error) {
	loginMu.Lock()
	d := login
	loginMu.Unlock()
	if d == nil {
		return account.Account{}, errors.New("Es wartet kein Code. Fordere einen neuen an.")
	}
	token, err := s.store.AccountClient().WaitForToken(ctx, *d)
	if ctx.Err() != nil {
		return account.Account{}, nil
	}
	loginMu.Lock()
	if login == d {
		login = nil
	}
	loginMu.Unlock()
	if err != nil {
		return account.Account{}, deviceError(err)
	}
	a, err := s.store.SignIn(ctx, host, token, repo)
	if access, _ := forge.AccessOf(err); access == forge.AccessDenied && repo != "" {
		// signed in, only this repository is out of reach: keep the account
		if _, err2 := s.store.SignIn(ctx, host, token, ""); err2 == nil {
			s.refreshed(ctx)
		}
	}
	if err != nil {
		return a, signInError(err, host, repo, a.Login)
	}
	s.refreshed(ctx)
	return a, nil
}

// Logout signs this Mac out of host: it removes the token Lieferling keeps.
func (s *AppService) Logout(ctx context.Context, host string) (account.Account, error) {
	a, err := s.store.SignOut(ctx, host)
	if err != nil {
		return a, signInError(err, host, "", "")
	}
	s.refreshed(ctx)
	return a, nil
}

// deviceError says in German why the code sign-in did not work.
func deviceError(err error) error {
	switch {
	case errors.Is(err, account.ErrCodeExpired):
		return errors.New("Der Code ist abgelaufen.")
	case errors.Is(err, account.ErrRefused):
		return errors.New("Die Anmeldung wurde im Browser abgelehnt.")
	case errors.Is(err, account.ErrDeviceFlow):
		_, detail, _ := strings.Cut(err.Error(), ": ")
		return fmt.Errorf("GitHub hat die Anmeldung abgelehnt. Das liegt an Lieferling, nicht an dir (GitHub meldet: „%s“).", detail)
	}
	return translate(err)
}

// Accounts lists the servers and whether this Mac is signed in to each.
func (s *AppService) Accounts(ctx context.Context) ([]account.Account, error) {
	s.mu.Lock()
	list := s.last
	s.mu.Unlock()
	accounts, err := s.store.Accounts(ctx, list)
	if err != nil {
		return nil, translate(err)
	}
	return accounts, nil
}

// AccessFor says what stands between Lieferling and repo's releases; the
// window asks after an add or an install failed.
func (s *AppService) AccessFor(ctx context.Context, repo string) (store.Status, error) {
	st, err := s.store.AccessFor(ctx, repo)
	if err != nil {
		return st, translate(err)
	}
	translateAll([]store.Status{st})
	return st, nil
}

// SubmitToken checks a pasted token against repo's releases (repo may be
// "") and stores it in the Keychain. The list is fresh when it returns.
func (s *AppService) SubmitToken(ctx context.Context, host, token, repo string) (account.Account, error) {
	a, err := s.store.SignIn(ctx, host, token, repo)
	if err != nil {
		return a, signInError(err, host, repo, a.Login)
	}
	s.refreshed(ctx)
	return a, nil
}

// OpenLoginPage opens the page where the user creates a token for host,
// or, while a GitHub code waits, the page where it is entered. It builds the
// address itself, so it opens no page the window names.
func (s *AppService) OpenLoginPage(host string) error {
	loginMu.Lock()
	d := login
	loginMu.Unlock()
	if d != nil && account.Method(host) == account.MethodDevice {
		return s.app.Browser.OpenURL(d.VerificationURI)
	}
	page, err := account.TokenPage(host)
	if err != nil {
		return translate(err)
	}
	return s.app.Browser.OpenURL(page)
}

// refreshed is changed done before returning: the window's next step runs
// against the new list.
func (s *AppService) refreshed(ctx context.Context) {
	if list, err := s.store.List(context.WithoutCancel(ctx)); err == nil {
		s.remember(list)
		s.app.Event.Emit("apps:changed", list)
	}
	s.app.Event.Emit("accounts:changed")
}

// signInError says in German why a sign-in did not work.
func signInError(err error, host, repo, login string) error {
	var ve *store.VariableError
	if errors.As(err, &ve) {
		return fmt.Errorf("Für %s ist die Variable %s gesetzt, sie hat Vorrang. Ändere oder entferne sie.", ve.Host, ve.Name)
	}
	if errors.Is(err, forge.ErrBadToken) {
		return errors.New("Das sieht nicht wie ein Token aus. Ist es vollständig kopiert?")
	}
	if errors.Is(err, forge.ErrNoKeychain) {
		return errors.New("Ohne den Schlüsselbund von macOS kann Lieferling kein Token sichern. Setze stattdessen die Variable.")
	}
	access, _ := forge.AccessOf(err)
	name := "dieses Repositorys"
	if r, perr := forge.ParseRepo(repo); repo != "" && perr == nil {
		name = "von " + r.Path()
	}
	switch access {
	case forge.AccessExpired:
		return fmt.Errorf("%s nimmt dieses Token nicht an. Ist es vollständig kopiert?", host)
	case forge.AccessScope:
		return errors.New("Dem Token fehlt das Recht, Repositories zu lesen. Erstelle ein neues und wähle bei „repository“ das Recht „Lesen“.")
	case forge.AccessDenied:
		if login != "" {
			return fmt.Errorf("Das Token gilt, aber das Konto %s darf die Releases %s nicht lesen.", login, name)
		}
		return fmt.Errorf("Das Token gilt, aber das Konto darf die Releases %s nicht lesen.", name)
	}
	return translate(err)
}
