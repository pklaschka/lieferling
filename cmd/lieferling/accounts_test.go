package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pklaschka/lieferling/internal/account"
	"github.com/pklaschka/lieferling/internal/forge"
	"github.com/pklaschka/lieferling/internal/store"
)

func loginStore(t *testing.T) (*store.Store, string, map[string]string) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := r.Header.Get("Authorization") == "token good"
		switch r.URL.Path {
		case "/api/v1/user":
			if !ok {
				w.WriteHeader(401)
				return
			}
			w.Write([]byte(`{"login":"zuri"}`))
		case "/api/v1/repos/search":
			w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	keychain := map[string]string{}
	dir := t.TempDir()
	s := &store.Store{
		ConfigPath:  filepath.Join(dir, "config.json"),
		StatePath:   filepath.Join(dir, "state.json"),
		Account:     &account.Client{HTTP: srv.Client()},
		SaveToken:   func(h, tok string) error { keychain[h] = tok; return nil },
		ForgetToken: func(h string) error { delete(keychain, h); return nil },
		Forge: &forge.Client{GitHub: &forge.GitHub{}, Gitea: &forge.Gitea{}, Lookup: func(h string) forge.Token {
			if v, ok := keychain[h]; ok {
				return forge.Token{Value: v, Source: forge.SourceKeychain}
			}
			return forge.Token{}
		}},
	}
	return s, strings.TrimPrefix(srv.URL, "https://"), keychain
}

func TestLoginFromAPipe(t *testing.T) {
	s, host, keychain := loginStore(t)
	oldTerm, oldIn := isTerminal, stdin
	t.Cleanup(func() { isTerminal, stdin = oldTerm, oldIn })
	isTerminal = func() bool { return false }

	stdin = strings.NewReader("bad\n")
	var out bytes.Buffer
	err := run(context.Background(), s, []string{"login", host}, &out)
	if a, _ := forge.AccessOf(err); a != forge.AccessExpired || len(keychain) != 0 {
		t.Errorf("bad token: %v %v", err, keychain)
	}

	stdin = strings.NewReader("good\n")
	out.Reset()
	if err := run(context.Background(), s, []string{"login", host}, &out); err != nil {
		t.Fatal(err)
	}
	if keychain[host] != "good" || !strings.Contains(out.String(), "Signed in to "+host+" as zuri.") ||
		!strings.Contains(out.String(), "/user/settings/applications") || strings.Contains(out.String(), "good") {
		t.Errorf("%q %v", out.String(), keychain)
	}

	s.Forge.Forget(host)
	out.Reset()
	if err := run(context.Background(), s, []string{"logout", host}, &out); err != nil || out.String() != "Signed out of "+host+".\n" || len(keychain) != 0 {
		t.Errorf("logout: %v %q", err, out.String())
	}
	out.Reset()
	if err := run(context.Background(), s, []string{"logout", host}, &out); err != nil || out.String() != "No token stored for "+host+".\n" {
		t.Errorf("logout again: %v %q", err, out.String())
	}
}

func TestLoginUsage(t *testing.T) {
	s, _, _ := loginStore(t)
	for _, args := range [][]string{
		{"login", "a", "b"},
		{"add", "me/app", "--token"},
		{"list", "--repo", "me/app"},
		{"login", "not a host"},
	} {
		if err := run(context.Background(), s, args, &bytes.Buffer{}); !errors.Is(err, errUsage) {
			t.Errorf("%v: %v", args, err)
		}
	}
}
