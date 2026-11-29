package forge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Source says where a token came from.
type Source string

const (
	SourceNone     Source = ""
	SourceEnv      Source = "env"      // GH_TOKEN, GITHUB_TOKEN, LIEFERLING_TOKEN_<HOST>
	SourceKeychain Source = "keychain" // "Lieferling GitHub", "Lieferling <host>"
	SourceGH       Source = "gh"       // gh auth token
)

// Token is a token and where it came from. Name is the variable for
// SourceEnv and the Keychain item for SourceKeychain.
type Token struct {
	Value  string
	Source Source
	Name   string
}

// GitHubHost is how GitHub is written wherever a host is asked for.
const GitHubHost = "github.com"

// legacyGitHubItem is the Keychain item from when Lieferling was called Elappma.
const legacyGitHubItem = "Elappma GitHub"

// Lookup finds the token for a host; "" and "github.com" mean GitHub. The
// order is: the variable (GH_TOKEN or GITHUB_TOKEN for GitHub,
// LIEFERLING_TOKEN_<HOST> for other servers), then, on macOS, the Keychain
// item (KeychainItem), then, for GitHub, the GitHub CLI's login (gh auth
// token). A token signed in to in Lieferling thereby wins over a borrowed
// one. The zero Token means there is none; public repositories still work.
func Lookup(host string) Token {
	github := isGitHub(host)
	vars := []string{TokenVariable(host)}
	if github {
		vars = []string{"GH_TOKEN", "GITHUB_TOKEN"}
	}
	for _, k := range vars {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return Token{Value: v, Source: SourceEnv, Name: k}
		}
	}
	if keychain() {
		items := []string{KeychainItem(host)}
		if github {
			items = append(items, legacyGitHubItem)
		}
		for _, item := range items {
			if t, err := security(context.Background(), "", "find-generic-password", "-s", item, "-w"); err == nil && t != "" {
				return Token{Value: t, Source: SourceKeychain, Name: item}
			}
		}
	}
	if github {
		if t := commandOutput(ghPath(), "auth", "token"); t != "" {
			return Token{Value: t, Source: SourceGH}
		}
	}
	return Token{}
}

// GitHubToken finds the GitHub token as Lookup does; "" when there is none.
func GitHubToken() string { return Lookup(GitHubHost).Value }

// TokenFor finds the token for a Forgejo or Gitea server as Lookup does;
// "" when there is none.
func TokenFor(host string) string { return Lookup(host).Value }

// TokenVariable is the environment variable Lookup reads for a Forgejo or
// Gitea host (LIEFERLING_TOKEN_CODEBERG_ORG for codeberg.org).
func TokenVariable(host string) string {
	var b strings.Builder
	b.WriteString("LIEFERLING_TOKEN_")
	for _, c := range strings.ToUpper(host) {
		if c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			b.WriteRune(c)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

// KeychainItem is the service name of the Keychain item for host:
// "Lieferling GitHub" or "Lieferling <host>".
func KeychainItem(host string) string {
	if isGitHub(host) {
		return "Lieferling GitHub"
	}
	return "Lieferling " + strings.ToLower(host)
}

func keychainAccount(host string) string {
	if isGitHub(host) {
		return "github"
	}
	return "token"
}

func isGitHub(host string) bool { return host == "" || strings.EqualFold(host, GitHubHost) }

// ValidHost normalizes a host as the forges are addressed: "" and
// "github.com" become "github.com", others are lower-cased and checked.
func ValidHost(host string) (string, error) {
	host = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(host)), "www.")
	if isGitHub(host) {
		return GitHubHost, nil
	}
	if !hostPattern.MatchString(host) {
		return "", fmt.Errorf("%q is not a server name", host)
	}
	return host, nil
}

// ErrNoKeychain is returned by Store and Forget where there is no Keychain.
var ErrNoKeychain = errors.New("storing a token needs the macOS Keychain; set the variable instead")

// ErrBadToken is returned by Store for text that cannot be a token.
var ErrBadToken = errors.New("that does not look like a token")

// tokenPattern is what Store accepts: the characters of GitHub, Forgejo and
// Gitea tokens and of base64, nothing that would need quoting.
var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_.~+/=-]{1,512}$`)

// Store writes the token to the Keychain, replacing an older one. The token
// goes to the security tool on its standard input, never as an argument,
// so no other process can read it from the process list.
func Store(host, token string) error {
	host, err := ValidHost(host)
	if err != nil {
		return err
	}
	if !tokenPattern.MatchString(token) {
		return ErrBadToken
	}
	if !keychain() {
		return ErrNoKeychain
	}
	item := KeychainItem(host)
	line := fmt.Sprintf("add-generic-password -U -s %q -a %s -w %s\n", item, keychainAccount(host), token)
	if _, err := security(context.Background(), line, "-i"); err != nil {
		return fmt.Errorf("writing to the Keychain: %w", err)
	}
	got, err := security(context.Background(), "", "find-generic-password", "-s", item, "-w")
	if err != nil || got != token {
		return errors.New("writing to the Keychain: the token could not be read back")
	}
	return nil
}

// Forget removes Lieferling's Keychain items for host (for GitHub also the
// one from when Lieferling was called Elappma). Removing none is no error.
func Forget(host string) error {
	host, err := ValidHost(host)
	if err != nil {
		return err
	}
	if !keychain() {
		return ErrNoKeychain
	}
	items := []string{KeychainItem(host)}
	if isGitHub(host) {
		items = append(items, legacyGitHubItem)
	}
	for _, item := range items {
		// several items may share the name, with other account names
		for range 5 {
			if _, err := security(context.Background(), "", "delete-generic-password", "-s", item); err != nil {
				break
			}
		}
	}
	return nil
}

// keychain reports whether this system has the macOS Keychain; tests
// replace it.
var keychain = func() bool { return runtime.GOOS == "darwin" }

// security runs /usr/bin/security with args, stdin as its input, and
// returns its trimmed output; tests replace it.
var security = func(ctx context.Context, stdin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/security", args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// ghPath finds the GitHub CLI also when the app is started from Finder, where
// PATH lacks Homebrew's directories.
func ghPath() string {
	if p, err := exec.LookPath("gh"); err == nil {
		return p
	}
	for _, p := range []string{"/opt/homebrew/bin/gh", "/usr/local/bin/gh"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// commandOutput runs a command and returns its trimmed output, "" on any
// failure; tests replace it.
var commandOutput = func(name string, args ...string) string {
	if name == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
