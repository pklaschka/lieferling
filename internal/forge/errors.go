package forge

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// ErrNotFound is returned when something is not there: an empty
// repository's tree, a file. A repository whose releases cannot be read is
// an *AccessError, which also matches ErrNotFound for errors.Is.
var ErrNotFound = errors.New("repository or release not found (private repositories need a token)")

// ErrNoForge is returned for a host that does not serve the Forgejo/Gitea API.
var ErrNoForge = errors.New("does not answer like a Forgejo or Gitea server")

// ErrBadRepo is returned by ParseRepo for anything it cannot read.
var ErrBadRepo = errors.New("is not a repository (owner/name, host/owner/name or its URL)")

// Access says why a repository's releases could not be read, when an
// account could change that.
type Access string

const (
	AccessNone    Access = "none"    // no token for this server
	AccessDenied  Access = "denied"  // a valid token whose account may not read the releases
	AccessExpired Access = "expired" // the server refused the token itself
	AccessScope   Access = "scope"   // the token lacks the right to read repositories
)

// AccessError is an answer that an account, or another one, could change.
type AccessError struct {
	Host   string // github.com, codeberg.org
	Access Access
	Status int // the HTTP status
}

func (e *AccessError) Error() string {
	switch e.Access {
	case AccessDenied:
		return "the account on " + e.Host + " has no access to this repository's releases"
	case AccessExpired:
		return e.Host + " no longer accepts the token"
	case AccessScope:
		return "the token for " + e.Host + " may not read repositories (it needs read:repository)"
	}
	return "not found; if the repository is private, Lieferling needs an account on " + e.Host + " (lieferling login " + e.Host + ")"
}

// Is makes errors.Is(err, ErrNotFound) true for the kinds that came from a
// 404, as before there were kinds.
func (e *AccessError) Is(target error) bool {
	return target == ErrNotFound && e.Status == http.StatusNotFound
}

// AccessOf returns the kind and host of an access error in err's chain, or
// "", "".
func AccessOf(err error) (Access, string) {
	var ae *AccessError
	if errors.As(err, &ae) {
		return ae.Access, ae.Host
	}
	return "", ""
}

// statusError is where an HTTP answer becomes an error: nil for success, an
// *AccessError when an account could make a difference, and for any other
// failure an error that names who answered ("GitHub" or the host) and
// quotes the start of the body. host is the server as a host name
// (github.com for GitHub), sent whether a token went with the request. It
// leaves closing the body to the caller.
func statusError(who, host string, sent bool, resp *http.Response) error {
	code := resp.StatusCode
	if code < 300 {
		return nil
	}
	access := func(a Access) error { return &AccessError{Host: host, Access: a, Status: code} }
	switch code {
	case http.StatusNotFound:
		if sent {
			return access(AccessDenied)
		}
		return access(AccessNone)
	case http.StatusUnauthorized:
		if sent {
			return access(AccessExpired)
		}
		return access(AccessNone)
	case http.StatusForbidden:
		if sent && !rateLimited(resp) {
			if isGitHub(host) {
				return access(AccessDenied) // single sign-on, restricted OAuth apps
			}
			return access(AccessScope)
		}
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	return fmt.Errorf("%s answered %s: %s", who, resp.Status, strings.TrimSpace(string(body)))
}

func rateLimited(resp *http.Response) bool {
	return resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != ""
}
