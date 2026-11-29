package store

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pklaschka/lieferling/internal/account"
	"github.com/pklaschka/lieferling/internal/config"
	"github.com/pklaschka/lieferling/internal/forge"
	"github.com/pklaschka/lieferling/internal/icon"
	"github.com/pklaschka/lieferling/internal/state"
)

// privateForgejo serves me/app, whose releases only the token "good" may
// read, and whose code nobody may read (release-only access).
func privateForgejo(t *testing.T) (*Store, string, map[string]string) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "token ")
		switch r.URL.Path {
		case "/api/v1/version":
			w.Write([]byte(`{"version":"11.0.0"}`))
		case "/api/v1/user":
			switch tok {
			case "good", "other":
				w.Write([]byte(`{"login":"zuri"}`))
			default:
				w.WriteHeader(401)
			}
		case "/api/v1/repos/me/app/releases":
			switch tok {
			case "good":
				w.Write([]byte(`[{"tag_name":"v1.0.0","assets":[{"name":"App-1.0.0-arm64.dmg","browser_download_url":"https://example.invalid/x"}]}]`))
			case "":
				http.NotFound(w, r)
			case "other":
				http.NotFound(w, r)
			default:
				w.WriteHeader(401)
			}
		case "/api/v1/repos/me/app":
			w.Write([]byte(`{"default_branch":"main"}`))
		case "/api/v1/repos/me/app/git/trees/main":
			w.WriteHeader(403) // no code access
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "https://")
	keychain := map[string]string{}
	dir := t.TempDir()
	s := &Store{
		ConfigPath: filepath.Join(dir, "config.json"),
		StatePath:  filepath.Join(dir, "state.json"),
		CacheDir:   filepath.Join(dir, "icons"),
		Installer:  &fakeInstaller{foreign: map[string]string{}},
		Account:    &account.Client{HTTP: srv.Client()},
		GOOS:       "darwin", GOARCH: "arm64",
		SaveToken:   func(h, tok string) error { keychain[h] = tok; return nil },
		ForgetToken: func(h string) error { delete(keychain, h); return nil },
	}
	s.Forge = &forge.Client{
		GitHub: &forge.GitHub{},
		Lookup: func(h string) forge.Token {
			if v, ok := keychain[h]; ok {
				return forge.Token{Value: v, Source: forge.SourceKeychain, Name: "Lieferling " + h}
			}
			return forge.Token{}
		},
	}
	s.Forge.Gitea = &forge.Gitea{HTTP: srv.Client(), Token: func(h string) string { return s.Forge.Token(h).Value }}
	return s, host, keychain
}

func TestSignInWhereItFails(t *testing.T) {
	s, host, keychain := privateForgejo(t)
	ctx := context.Background()
	repo := host + "/me/app"

	_, err := s.Add(ctx, repo, "")
	if a, h := forge.AccessOf(err); a != forge.AccessNone || h != host {
		t.Fatalf("add without account: %v", err)
	}
	st, err := s.AccessFor(ctx, repo)
	if err != nil || st.Access != "none" || st.Host != host || st.TokenSource != "" {
		t.Errorf("AccessFor: %+v %v", st, err)
	}

	for tok, want := range map[string]forge.Access{"bad": forge.AccessExpired, "other": forge.AccessDenied} {
		if _, err := s.SignIn(ctx, host, tok, repo); func() forge.Access { a, _ := forge.AccessOf(err); return a }() != want {
			t.Errorf("%s: %v", tok, err)
		}
		if len(keychain) != 0 {
			t.Fatalf("a token that does not work was stored: %v", keychain)
		}
	}

	a, err := s.SignIn(ctx, host, " good\n", repo)
	if err != nil || a.State != account.StateSignedIn || a.Login != "zuri" || a.Source != "keychain" {
		t.Fatalf("SignIn: %+v %v", a, err)
	}
	if keychain[host] != "good" {
		t.Errorf("stored %v", keychain)
	}
	if _, err := s.Add(ctx, repo, ""); err != nil {
		t.Errorf("add after signing in: %v", err)
	}
	stt, _ := state.Load(s.StatePath)
	if stt.Accounts[host].Login != "zuri" || stt.Accounts[host].SignedInAt.IsZero() {
		t.Errorf("state %+v", stt.Accounts)
	}

	// release-only access: no icon, no error, and not asked again
	if _, err := s.Icon(ctx, repo); !errors.Is(err, icon.ErrNone) {
		t.Errorf("icon without code access: %v", err)
	}
	if c, err := s.loadIcon(repo); err != nil || !c.NoAccess {
		t.Errorf("cached %+v %v", c, err)
	}
	s.resetAccess(host)
	if _, err := s.loadIcon(repo); err == nil {
		t.Error("refused look kept after signing in again")
	}

	accounts, err := s.Accounts(ctx, []Status{{Host: host}, {Host: "github.com", Access: "none"}})
	if err != nil || len(accounts) != 2 || accounts[0].Host != "github.com" || accounts[0].Waiting != 1 ||
		accounts[1].Host != host || accounts[1].Apps != 1 || accounts[1].Login != "zuri" {
		t.Errorf("Accounts: %+v %v", accounts, err)
	}

	a, err = s.SignOut(ctx, host)
	if err != nil || a.State != account.StateNone || len(keychain) != 0 {
		t.Errorf("SignOut: %+v %v %v", a, err, keychain)
	}
	if stt, _ := state.Load(s.StatePath); len(stt.Accounts) != 0 {
		t.Errorf("record left: %+v", stt.Accounts)
	}
}

func TestExpiredTokenIsNoted(t *testing.T) {
	s, host, keychain := privateForgejo(t)
	ctx := context.Background()
	if _, err := s.SignIn(ctx, host, "good", host+"/me/app"); err != nil {
		t.Fatal(err)
	}
	if err := config.Update(s.ConfigPath, func(c *config.Config) error {
		c.Apps = append(c.Apps, config.App{Repo: host + "/me/app"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	keychain[host] = "revoked"
	s.Forge.Forget(host)
	list, err := s.List(ctx)
	if err != nil || list[0].Access != "expired" || list[0].TokenSource != "keychain" {
		t.Fatalf("%+v %v", list, err)
	}
	first := func() string {
		stt, _ := state.Load(s.StatePath)
		return stt.Accounts[host].InvalidSince.String()
	}()
	s.List(ctx)
	stt, _ := state.Load(s.StatePath)
	if stt.Accounts[host].InvalidSince.IsZero() || stt.Accounts[host].InvalidSince.String() != first {
		t.Errorf("InvalidSince %v (first %v)", stt.Accounts[host].InvalidSince, first)
	}
	accounts, _ := s.Accounts(ctx, list)
	if accounts[1].State != account.StateExpired || accounts[1].InvalidSince == "" || accounts[1].Waiting != 1 {
		t.Errorf("%+v", accounts[1])
	}
}

func TestSignInRefusesWhenAVariableWins(t *testing.T) {
	s, host, keychain := privateForgejo(t)
	s.Forge.Lookup = func(string) forge.Token {
		return forge.Token{Value: "x", Source: forge.SourceEnv, Name: "LIEFERLING_TOKEN_X"}
	}
	var ve *VariableError
	if _, err := s.SignIn(context.Background(), host, "good", ""); !errors.As(err, &ve) || ve.Name != "LIEFERLING_TOKEN_X" {
		t.Errorf("%v", err)
	}
	if len(keychain) != 0 {
		t.Error("stored anyway")
	}
}
