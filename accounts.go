package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/pklaschka/lieferling/internal/account"
	"github.com/pklaschka/lieferling/internal/forge"
	"github.com/pklaschka/lieferling/internal/store"
)

// Signing in to GitHub, Forgejo and Gitea, where a private repository fails.

func init() {
	application.RegisterEvent[application.Void]("accounts:changed") // after signing in or out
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

// OpenLoginPage opens the page where the user creates a token for host.
// It builds the address itself from the checked host, so it opens no page
// the window names.
func (s *AppService) OpenLoginPage(host string) error {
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
