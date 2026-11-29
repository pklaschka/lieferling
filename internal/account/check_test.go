package account

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pklaschka/lieferling/internal/forge"
)

// forgejo serves a Forgejo API where releases answers rel and /user answers
// user; it fails the test when anything asks for the repository itself.
func forgejo(t *testing.T, rel, user int) (*Client, string) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/version":
			w.Write([]byte(`{"version":"11.0.0"}`))
			return
		case "/api/v1/repos/me/app/releases":
			if r.Header.Get("Authorization") != "token tok" {
				t.Errorf("releases without the token")
			}
			w.WriteHeader(rel)
			w.Write([]byte(`[]`))
			return
		case "/api/v1/user":
			w.WriteHeader(user)
			w.Write([]byte(`{"login":"zuri"}`))
			return
		case "/api/v1/repos/search":
			w.Write([]byte(`{}`))
			return
		}
		t.Errorf("unexpected request %s", r.URL.Path)
		w.WriteHeader(500)
	}))
	t.Cleanup(srv.Close)
	return &Client{HTTP: srv.Client()}, strings.TrimPrefix(srv.URL, "https://")
}

func TestCheckForgejo(t *testing.T) {
	for _, tc := range []struct {
		rel, user int
		want      Check
	}{
		{200, 200, Check{Login: "zuri"}},
		{200, 403, Check{}},
		{401, 200, Check{Access: forge.AccessExpired}},
		{403, 200, Check{Access: forge.AccessScope}},
		{404, 200, Check{Login: "zuri", Access: forge.AccessDenied}},
		{404, 403, Check{Access: forge.AccessDenied}},
		{404, 401, Check{Access: forge.AccessExpired}},
	} {
		c, host := forgejo(t, tc.rel, tc.user)
		got, err := c.Check(context.Background(), host, "tok", &forge.Repo{Host: host, Owner: "me", Name: "app"})
		if err != nil || got != tc.want {
			t.Errorf("releases %d, user %d: %+v, %v", tc.rel, tc.user, got, err)
		}
	}
}

func TestCheckNoForge(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	c := &Client{HTTP: srv.Client()}
	host := strings.TrimPrefix(srv.URL, "https://")
	_, err := c.Check(context.Background(), host, "tok", &forge.Repo{Host: host, Owner: "me", Name: "app"})
	if err == nil || !strings.Contains(err.Error(), forge.ErrNoForge.Error()) {
		t.Errorf("got %v", err)
	}
}

func TestCheckGitHub(t *testing.T) {
	for _, tc := range []struct {
		rel     int
		limited bool
		want    Check
		fails   bool
	}{
		{200, false, Check{Login: "octo"}, false},
		{401, false, Check{Access: forge.AccessExpired}, false},
		{404, false, Check{Login: "octo", Access: forge.AccessDenied}, false},
		{403, false, Check{Access: forge.AccessDenied}, false},
		{403, true, Check{}, true},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer tok" {
				t.Errorf("no token on %s", r.URL.Path)
			}
			switch r.URL.Path {
			case "/repos/me/app/releases":
				if tc.limited {
					w.Header().Set("X-RateLimit-Remaining", "0")
				}
				w.WriteHeader(tc.rel)
			case "/user":
				w.Write([]byte(`{"login":"octo"}`))
			default:
				t.Errorf("unexpected %s", r.URL.Path)
			}
		}))
		c := &Client{GitHubAPI: srv.URL}
		got, err := c.Check(context.Background(), "", "tok", &forge.Repo{Owner: "me", Name: "app"})
		srv.Close()
		if (err != nil) != tc.fails || got != tc.want {
			t.Errorf("%d: %+v, %v", tc.rel, got, err)
		}
	}
}

func TestCheckWithoutRepo(t *testing.T) {
	c, host := forgejo(t, 200, 401)
	if got, err := c.Check(context.Background(), host, "tok", nil); err != nil || got.Access != forge.AccessExpired {
		t.Errorf("%+v %v", got, err)
	}
	c, host = forgejo(t, 200, 200)
	if got, err := c.Check(context.Background(), host, "tok", nil); err != nil || got != (Check{Login: "zuri"}) {
		t.Errorf("%+v %v", got, err)
	}
}

func TestMethodAndTokenPage(t *testing.T) {
	old := GitHubClientID
	t.Cleanup(func() { GitHubClientID = old })
	GitHubClientID = ""
	if Method("github.com") != MethodToken || Method("codeberg.org") != MethodToken {
		t.Error("without a client ID everything is a token")
	}
	GitHubClientID = "Iv1.x"
	if Method("") != MethodDevice || Method("codeberg.org") != MethodToken {
		t.Error("with a client ID GitHub uses the device flow")
	}
	if p, _ := TokenPage("Codeberg.org"); p != "https://codeberg.org/user/settings/applications" {
		t.Error(p)
	}
	if p, _ := TokenPage(""); !strings.HasPrefix(p, "https://github.com/settings/personal-access-tokens/new?") {
		t.Error(p)
	}
	if _, err := TokenPage("evil.com/x"); err == nil {
		t.Error("bad host accepted")
	}
}
