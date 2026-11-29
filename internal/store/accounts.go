package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pklaschka/lieferling/internal/account"
	"github.com/pklaschka/lieferling/internal/config"
	"github.com/pklaschka/lieferling/internal/forge"
	"github.com/pklaschka/lieferling/internal/state"
)

// VariableError is returned by SignIn when a variable provides the token
// for the host: it wins over the Keychain, so storing would change nothing.
type VariableError struct {
	Host, Name string
}

func (e *VariableError) Error() string {
	return "the variable " + e.Name + " is set for " + e.Host + " and wins over the Keychain; change or remove it"
}

// AccessFor reads the releases of repo and says what stands in the way:
// Access, Host, TokenSource and TokenName are set (Access "" when nothing
// an account could change does), Repo, Forge and Error as in the list.
func (s *Store) AccessFor(ctx context.Context, repo string) (Status, error) {
	repo, err := NormalizeRepo(repo)
	if err != nil {
		return Status{}, err
	}
	return s.statusOf(ctx, config.App{Repo: repo}, state.State{}), nil
}

// SignIn checks token on host, against repo's releases when repo is not "",
// and stores it in the Keychain when it works. A token that does not work is
// not stored; the error is then a *forge.AccessError.
func (s *Store) SignIn(ctx context.Context, host, token, repo string) (account.Account, error) {
	host, err := forge.ValidHost(host)
	if err != nil {
		return account.Account{}, err
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return account.Account{}, errors.New("no token given")
	}
	var r *forge.Repo
	if repo != "" {
		parsed, err := forge.ParseRepo(repo)
		if err != nil {
			return account.Account{}, err
		}
		if !strings.EqualFold(parsed.WebHost(), host) {
			return account.Account{}, fmt.Errorf("%s does not live on %s", parsed, host)
		}
		r = &parsed
	}
	if t := s.Forge.Token(host); t.Source == forge.SourceEnv {
		return account.Account{}, &VariableError{Host: host, Name: t.Name}
	}
	check, err := s.accounts().Check(ctx, host, token, r)
	if err != nil {
		return account.Account{}, err
	}
	if check.Access != "" {
		return account.Account{Host: host, Login: check.Login}, &forge.AccessError{Host: host, Access: check.Access}
	}
	if err := s.saveToken(host, token); err != nil {
		return account.Account{}, err
	}
	s.resetAccess(host)
	if err := s.updateAccount(host, func(a *state.Account) {
		*a = state.Account{Login: check.Login, SignedInAt: time.Now().UTC()}
	}); err != nil {
		return account.Account{}, err
	}
	return s.accountOf(ctx, host, nil)
}

// SignOut removes Lieferling's Keychain items for host and forgets the
// account. The result shows what applies now: possibly a borrowed token
// (GitHub CLI, variable), or none.
func (s *Store) SignOut(ctx context.Context, host string) (account.Account, error) {
	host, err := forge.ValidHost(host)
	if err != nil {
		return account.Account{}, err
	}
	if err := s.forgetToken(host); err != nil {
		return account.Account{}, err
	}
	s.resetAccess(host)
	if err := s.updateAccount(host, func(a *state.Account) { *a = state.Account{} }); err != nil {
		return account.Account{}, err
	}
	return s.accountOf(ctx, host, nil)
}

// Accounts lists GitHub, the servers of the apps on the list and every
// server this computer signed in to, with the state of each, GitHub first.
// list is the newest list, for the counts; nil counts nothing.
func (s *Store) Accounts(ctx context.Context, list []Status) ([]account.Account, error) {
	cfg, err := config.Load(s.ConfigPath)
	if err != nil {
		return nil, err
	}
	st, err := state.Load(s.StatePath)
	if err != nil {
		return nil, err
	}
	hosts := []string{forge.GitHubHost}
	add := func(h string) {
		h = strings.ToLower(h)
		if !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	for _, a := range cfg.Apps {
		if r, err := forge.ParseRepo(a.Repo); err == nil {
			add(r.WebHost())
		}
	}
	for h := range st.Accounts {
		add(h)
	}
	slices.Sort(hosts[1:])

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out := make([]account.Account, len(hosts))
	var wg sync.WaitGroup
	for i, h := range hosts {
		wg.Go(func() { out[i] = s.accountIn(ctx, h, st, list) })
	}
	wg.Wait()
	return out, nil
}

// accountOf is one account as Accounts shows it.
func (s *Store) accountOf(ctx context.Context, host string, list []Status) (account.Account, error) {
	st, err := state.Load(s.StatePath)
	if err != nil {
		return account.Account{}, err
	}
	return s.accountIn(ctx, host, st, list), nil
}

func (s *Store) accountIn(ctx context.Context, host string, st state.State, list []Status) account.Account {
	a := account.Account{Host: host, Forge: account.ForgeName(host), Method: account.Method(host), State: account.StateNone}
	for _, app := range list {
		if strings.EqualFold(app.Host, host) {
			a.Apps++
			if app.Access == string(forge.AccessNone) || app.Access == string(forge.AccessExpired) {
				a.Waiting++
			}
		}
	}
	t := s.Forge.Token(host)
	if t.Value == "" {
		return a
	}
	a.State, a.Source = account.StateSignedIn, string(t.Source)
	if t.Source == forge.SourceEnv {
		a.SourceName = t.Name
	}
	rec, known := st.Accounts[host]
	if t.Source == forge.SourceKeychain && known {
		a.Login = rec.Login
		if !rec.InvalidSince.IsZero() {
			a.State, a.InvalidSince = account.StateExpired, rec.InvalidSince.Format(time.RFC3339)
		}
		return a
	}
	// nothing recorded the name of a borrowed token: ask
	login, ok, err := s.accounts().Whoami(ctx, host, t.Value)
	switch {
	case err != nil:
		a.Login = rec.Login
	case !ok:
		a.State = account.StateExpired
		if !rec.InvalidSince.IsZero() {
			a.InvalidSince = rec.InvalidSince.Format(time.RFC3339)
		}
	default:
		a.Login = login
	}
	return a
}

// noteExpired records, for every server that refused its Keychain token in
// list, since when; once, so the overview can say »seit 3. Nov.«.
func (s *Store) noteExpired(list []Status) {
	var hosts []string
	for _, a := range list {
		if a.Access == string(forge.AccessExpired) && a.TokenSource == string(forge.SourceKeychain) && !slices.Contains(hosts, a.Host) {
			hosts = append(hosts, a.Host)
		}
	}
	for _, h := range hosts {
		_ = s.updateAccount(h, func(a *state.Account) {
			if a.InvalidSince.IsZero() {
				a.InvalidSince = time.Now().UTC()
			}
		})
	}
}

// updateAccount changes the record of host in state.json, writing only when
// something changed.
func (s *Store) updateAccount(host string, fn func(*state.Account)) error {
	host = strings.ToLower(host)
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := state.Load(s.StatePath)
	if err != nil {
		return err
	}
	old := st.Accounts[host]
	a := old
	fn(&a)
	if a == old {
		return nil
	}
	st.SetAccount(host, a)
	return state.Save(s.StatePath, st)
}

// resetAccess makes the next request to host look for its token again and
// lets refused icon looks on it be tried again.
func (s *Store) resetAccess(host string) {
	s.Forge.Forget(host)
	s.forgetNoAccess(host)
}

// AccountClient is the client that checks tokens and runs GitHub's device
// flow.
func (s *Store) AccountClient() *account.Client { return s.accounts() }

func (s *Store) accounts() *account.Client {
	if s.Account != nil {
		return s.Account
	}
	return &account.Client{}
}

func (s *Store) saveToken(host, token string) error {
	if s.SaveToken != nil {
		return s.SaveToken(host, token)
	}
	return forge.Store(host, token)
}

func (s *Store) forgetToken(host string) error {
	if s.ForgetToken != nil {
		return s.ForgetToken(host)
	}
	return forge.Forget(host)
}
