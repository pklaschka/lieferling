package account

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/pklaschka/lieferling/internal/forge"
)

// Check is the result of trying a token.
type Check struct {
	Login  string       // "" when the token may not read the user
	Access forge.Access // "" when the releases could be read
}

// Check tries token on host. With a repository it reads that repository's
// releases, never the repository itself, so an account that may read only
// the releases passes; without one it only asks whether the token works.
// Errors are for failures that say nothing about the token (network, a
// host that is no forge).
func (c *Client) Check(ctx context.Context, host, token string, repo *forge.Repo) (Check, error) {
	host, err := forge.ValidHost(host)
	if err != nil {
		return Check{}, err
	}
	if repo == nil {
		login, ok, err := c.Whoami(ctx, host, token)
		if err != nil {
			return Check{}, err
		}
		if !ok {
			return Check{Access: forge.AccessExpired}, nil
		}
		if !isGitHub(host) {
			code, err := c.status(ctx, host, token, c.api(host)+"/repos/search?limit=1")
			if err != nil {
				return Check{}, err
			}
			if code == http.StatusForbidden {
				return Check{Login: login, Access: forge.AccessScope}, nil
			}
		}
		return Check{Login: login}, nil
	}

	var releases string
	if isGitHub(host) {
		releases = c.api(host) + "/repos/" + url.PathEscape(repo.Owner) + "/" + url.PathEscape(repo.Name) + "/releases?per_page=1"
	} else {
		releases = c.api(host) + "/repos/" + url.PathEscape(repo.Owner) + "/" + url.PathEscape(repo.Name) + "/releases?limit=1"
	}
	resp, err := c.get(ctx, host, token, releases)
	if err != nil {
		return Check{}, err
	}
	resp.Body.Close()
	switch code := resp.StatusCode; {
	case code < 300:
		login, _, err := c.Whoami(ctx, host, token)
		if err != nil {
			login = "" // the name is a nicety
		}
		return Check{Login: login}, nil
	case code == http.StatusUnauthorized:
		return Check{Access: forge.AccessExpired}, nil
	case code == http.StatusForbidden:
		if resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != "" {
			return Check{}, fmt.Errorf("%s is limiting requests; try again in a few minutes", host)
		}
		if isGitHub(host) {
			return Check{Access: forge.AccessDenied}, nil
		}
		return Check{Access: forge.AccessScope}, nil
	case code == http.StatusNotFound:
		if !isGitHub(host) && !c.isForge(ctx, host) {
			return Check{}, fmt.Errorf("%s %w", host, forge.ErrNoForge)
		}
		login, ok, err := c.Whoami(ctx, host, token)
		if err != nil {
			return Check{}, err
		}
		if !ok {
			return Check{Access: forge.AccessExpired}, nil
		}
		return Check{Login: login, Access: forge.AccessDenied}, nil
	default:
		return Check{}, fmt.Errorf("%s answered %s", host, resp.Status)
	}
}

// Whoami returns the login name. ok is false when the server refuses the
// token (401). A token that works but may not read the user gives "", true.
func (c *Client) Whoami(ctx context.Context, host, token string) (login string, ok bool, err error) {
	resp, err := c.get(ctx, host, token, c.api(host)+"/user")
	if err != nil {
		return "", false, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return "", false, nil
	case resp.StatusCode == http.StatusOK:
		var u struct {
			Login string `json:"login"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&u); err != nil {
			return "", true, nil
		}
		return u.Login, true, nil
	case resp.StatusCode == http.StatusForbidden:
		return "", true, nil // the token may not read the user (no read:user)
	}
	return "", false, fmt.Errorf("%s answered %s", host, resp.Status)
}

func (c *Client) api(host string) string {
	if isGitHub(host) {
		return c.githubAPI()
	}
	return "https://" + host + "/api/v1"
}

func (c *Client) get(ctx context.Context, host, token, rawURL string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	if isGitHub(host) {
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		req.Header.Set("Authorization", "Bearer "+token)
	} else {
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Authorization", "token "+token)
	}
	return c.http().Do(req)
}

func (c *Client) status(ctx context.Context, host, token, rawURL string) (int, error) {
	resp, err := c.get(ctx, host, token, rawURL)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}

// isForge asks for the server's version, which every Forgejo and Gitea
// server answers without a token.
func (c *Client) isForge(ctx context.Context, host string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+"/api/v1/version", nil)
	if err != nil {
		return false
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var v struct {
		Version string `json:"version"`
	}
	return resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&v) == nil && v.Version != ""
}
