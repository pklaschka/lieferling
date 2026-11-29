package forge

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// fakeKeychain replaces the security tool and the GitHub CLI for a test.
type fakeKeychain struct {
	items map[string]string // service name -> token
	calls [][]string
	stdin []string
	gh    string
}

func useFakeKeychain(t *testing.T, items map[string]string) *fakeKeychain {
	t.Helper()
	k := &fakeKeychain{items: items}
	oldSec, oldKC, oldCmd := security, keychain, commandOutput
	t.Cleanup(func() { security, keychain, commandOutput = oldSec, oldKC, oldCmd })
	keychain = func() bool { return true }
	commandOutput = func(name string, args ...string) string {
		if len(args) > 0 && args[0] == "auth" {
			return k.gh
		}
		return ""
	}
	security = func(_ context.Context, stdin string, args ...string) (string, error) {
		k.calls = append(k.calls, args)
		if stdin != "" {
			k.stdin = append(k.stdin, stdin)
		}
		switch args[0] {
		case "-i":
			// add-generic-password -U -s "<item>" -a <acct> -w <token>
			_, rest, _ := strings.Cut(stdin, `-s "`)
			item, rest, _ := strings.Cut(rest, `"`)
			_, tok, _ := strings.Cut(rest, "-w ")
			k.items[item] = strings.TrimSpace(tok)
			return "", nil
		case "find-generic-password":
			if v, ok := k.items[args[2]]; ok {
				return v, nil
			}
		case "delete-generic-password":
			if _, ok := k.items[args[2]]; ok {
				delete(k.items, args[2])
				return "", nil
			}
		}
		return "", errors.New("not found")
	}
	for _, v := range []string{"GH_TOKEN", "GITHUB_TOKEN", "LIEFERLING_TOKEN_CODEBERG_ORG"} {
		t.Setenv(v, "")
	}
	return k
}

func TestLookupOrder(t *testing.T) {
	k := useFakeKeychain(t, map[string]string{})
	if got := Lookup("codeberg.org"); got != (Token{}) {
		t.Errorf("nothing: %+v", got)
	}
	k.gh = "from-gh"
	if got := Lookup(""); got != (Token{Value: "from-gh", Source: SourceGH}) {
		t.Errorf("gh: %+v", got)
	}
	k.items["Elappma GitHub"] = "legacy"
	if got := Lookup("github.com"); got.Value != "legacy" || got.Source != SourceKeychain {
		t.Errorf("legacy item before gh: %+v", got)
	}
	k.items["Lieferling GitHub"] = "keychain"
	if got := Lookup("github.com"); got != (Token{Value: "keychain", Source: SourceKeychain, Name: "Lieferling GitHub"}) {
		t.Errorf("keychain: %+v", got)
	}
	t.Setenv("GITHUB_TOKEN", "env")
	if got := Lookup("github.com"); got != (Token{Value: "env", Source: SourceEnv, Name: "GITHUB_TOKEN"}) {
		t.Errorf("env: %+v", got)
	}
	k.items["Lieferling codeberg.org"] = "cb"
	if got := Lookup("codeberg.org"); got.Value != "cb" || got.Source != SourceKeychain {
		t.Errorf("host keychain: %+v", got)
	}
	if got := Lookup("git.example.com"); got.Value != "" {
		t.Errorf("gh is for GitHub only: %+v", got)
	}
}

func TestStoreKeepsTokenOffTheCommandLine(t *testing.T) {
	k := useFakeKeychain(t, map[string]string{})
	if err := Store("codeberg.org", "abc_123"); err != nil {
		t.Fatal(err)
	}
	for _, c := range k.calls {
		if strings.Contains(strings.Join(c, " "), "abc_123") {
			t.Errorf("token in arguments: %v", c)
		}
	}
	if want := "add-generic-password -U -s \"Lieferling codeberg.org\" -a token -w abc_123\n"; len(k.stdin) != 1 || k.stdin[0] != want {
		t.Errorf("stdin %q", k.stdin)
	}
	if err := Store("", "gho_x"); err != nil || !strings.Contains(k.stdin[1], `-s "Lieferling GitHub" -a github`) {
		t.Errorf("github: %v %q", err, k.stdin)
	}
	for _, bad := range []string{"a b", `a"b`, "a\nb", ""} {
		if err := Store("codeberg.org", bad); !errors.Is(err, ErrBadToken) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	// a write that does not stick
	security = func(context.Context, string, ...string) (string, error) { return "other", nil }
	if err := Store("codeberg.org", "abc"); err == nil {
		t.Error("read-back mismatch passed")
	}
}

func TestForget(t *testing.T) {
	k := useFakeKeychain(t, map[string]string{"Lieferling GitHub": "a", "Elappma GitHub": "b", "Lieferling codeberg.org": "c"})
	if err := Forget("github.com"); err != nil {
		t.Fatal(err)
	}
	if len(k.items) != 1 || k.items["Lieferling codeberg.org"] != "c" {
		t.Errorf("left %v", k.items)
	}
	if err := Forget("github.com"); err != nil {
		t.Errorf("nothing to remove: %v", err)
	}
}

func TestClientTokenCache(t *testing.T) {
	n := 0
	c := &Client{Lookup: func(host string) Token { n++; return Token{Value: host} }}
	c.Token("")
	c.Token("github.com")
	if n != 1 {
		t.Errorf("looked %d times", n)
	}
	c.Forget("")
	if c.Token("GitHub.com").Value != "github.com" || n != 2 {
		t.Errorf("after forget: %d", n)
	}
}

func TestStatusError(t *testing.T) {
	for _, tc := range []struct {
		host   string
		code   int
		sent   bool
		header string
		want   Access
		is404  bool
	}{
		{"github.com", 404, false, "", AccessNone, true},
		{"github.com", 404, true, "", AccessDenied, true},
		{"github.com", 401, true, "", AccessExpired, false},
		{"codeberg.org", 401, false, "", AccessNone, false},
		{"github.com", 403, true, "", AccessDenied, false},
		{"codeberg.org", 403, true, "", AccessScope, false},
		{"github.com", 403, true, "X-RateLimit-Remaining", "", false},
		{"github.com", 403, false, "", "", false},
		{"github.com", 500, true, "", "", false},
	} {
		resp := &http.Response{StatusCode: tc.code, Status: http.StatusText(tc.code), Header: http.Header{}, Body: http.NoBody}
		if tc.header != "" {
			resp.Header.Set(tc.header, "0")
		}
		err := statusError("x", tc.host, tc.sent, resp)
		if a, _ := AccessOf(err); a != tc.want || err == nil || errors.Is(err, ErrNotFound) != tc.is404 {
			t.Errorf("%+v: %v (%q)", tc, err, a)
		}
	}
}
