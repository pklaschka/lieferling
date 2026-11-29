// Package account signs this computer in to the servers apps come from:
// it checks a token against a repository's releases, asks who a token
// belongs to, and runs GitHub's device flow. It knows nothing of the
// Keychain, the list or the window; internal/store joins those.
package account

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/pklaschka/lieferling/internal/forge"
)

// GitHubClientID is the client ID of Lieferling's OAuth App. Empty means no
// app is registered and GitHub signs in with a pasted token. A build can set
// it with -ldflags "-X github.com/pklaschka/lieferling/internal/account.GitHubClientID=…".
var GitHubClientID = ""

// githubScope is what the device flow asks for: reading private
// repositories needs repo, the narrowest scope an OAuth App has for that.
const githubScope = "repo"

// Methods of signing in.
const (
	MethodDevice = "device" // a code confirmed in the browser (GitHub)
	MethodToken  = "token"  // a token the user creates and pastes
)

// Method is how host signs in: "device" only for GitHub with a client ID.
func Method(host string) string {
	if isGitHub(host) && GitHubClientID != "" {
		return MethodDevice
	}
	return MethodToken
}

// TokenPage is the page where the user creates a token for host. On GitHub
// it is a fine-grained token prepared with the rights Lieferling reads
// with; Forgejo and Gitea cannot prepare theirs.
func TokenPage(host string) (string, error) {
	host, err := forge.ValidHost(host)
	if err != nil {
		return "", err
	}
	if host == forge.GitHubHost {
		return "https://github.com/settings/personal-access-tokens/new?name=Lieferling" +
			"&description=Releases+lesen+f%C3%BCr+Lieferling&contents=read&attestations=read", nil
	}
	return "https://" + host + "/user/settings/applications", nil
}

// States of an account.
const (
	StateSignedIn = "signedIn"
	StateNone     = "none"
	StateExpired  = "expired"
)

// Account is one server in the overview of accounts.
type Account struct {
	Host         string `json:"host"`         // github.com, codeberg.org
	Forge        string `json:"forge"`        // GitHub, Codeberg, or the host
	State        string `json:"state"`        // "signedIn", "none", "expired"
	Login        string `json:"login"`        // "" when the token may not say
	Source       string `json:"source"`       // "", "env", "keychain", "gh"
	SourceName   string `json:"sourceName"`   // the variable, for "env"
	Method       string `json:"method"`       // "device" or "token"
	Apps         int    `json:"apps"`         // apps on the list from this server
	Waiting      int    `json:"waiting"`      // of those, the ones waiting for an account
	InvalidSince string `json:"invalidSince"` // RFC 3339, "" when unknown
}

// ForgeName is how the overview names host: GitHub, Codeberg, or the host.
func ForgeName(host string) string {
	switch {
	case isGitHub(host):
		return "GitHub"
	case strings.EqualFold(host, "codeberg.org"):
		return "Codeberg"
	}
	return host
}

// Client makes the requests. The zero value talks to the real servers.
type Client struct {
	HTTP      *http.Client
	GitHubAPI string // default https://api.github.com
	GitHubWeb string // default https://github.com
	ClientID  string // default GitHubClientID
	// Sleep waits between polls; tests replace it.
	Sleep func(ctx context.Context, d time.Duration) error
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *Client) githubAPI() string {
	if c.GitHubAPI != "" {
		return strings.TrimRight(c.GitHubAPI, "/")
	}
	return "https://api.github.com"
}

func (c *Client) githubWeb() string {
	if c.GitHubWeb != "" {
		return strings.TrimRight(c.GitHubWeb, "/")
	}
	return "https://github.com"
}

func (c *Client) clientID() string {
	if c.ClientID != "" {
		return c.ClientID
	}
	return GitHubClientID
}

func (c *Client) sleep(ctx context.Context, d time.Duration) error {
	if c.Sleep != nil {
		return c.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func isGitHub(host string) bool { return host == "" || strings.EqualFold(host, forge.GitHubHost) }
