package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"golang.org/x/term"

	"github.com/pklaschka/lieferling/internal/account"
	"github.com/pklaschka/lieferling/internal/forge"
	"github.com/pklaschka/lieferling/internal/store"
)

// readSecret reads a token from the terminal without echo; tests replace it.
var readSecret = func() (string, error) {
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	return string(b), err
}

// openBrowser opens a page on macOS; elsewhere the user opens it.
var openBrowser = func(url string) {
	if runtime.GOOS == "darwin" {
		_ = exec.Command("open", url).Start()
	}
}

// login signs this computer in to host: with a code confirmed in the
// browser on GitHub (when Lieferling has an OAuth App), else with a token
// read from the terminal or the first line of stdin. The token is never an
// argument.
func login(ctx context.Context, s *store.Store, host, repo string, withToken bool, out io.Writer) error {
	host, err := forge.ValidHost(host)
	if err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}
	if t := s.Forge.Token(host); t.Source == forge.SourceEnv || t.Source == forge.SourceGH && !withToken {
		who := "the GitHub CLI"
		if t.Source == forge.SourceEnv {
			who = "the variable " + t.Name
		}
		if name, ok, err := s.AccountClient().Whoami(ctx, host, t.Value); err == nil && ok {
			if name != "" {
				who += " (" + name + ")"
			}
			fmt.Fprintf(out, "%s already works through %s.\n", host, who)
			if t.Source == forge.SourceGH {
				fmt.Fprintln(out, "To store another account for Lieferling, run lieferling login --token.")
			}
			return nil
		}
		if t.Source == forge.SourceEnv {
			return fmt.Errorf("%s no longer accepts the token in %s, which wins over the Keychain: change or remove it", host, t.Name)
		}
	}

	var token string
	if account.Method(host) == account.MethodDevice && !withToken {
		c := s.AccountClient()
		d, err := c.RequestCode(ctx)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Open %s and enter the code %s\n", d.VerificationURI, d.UserCode)
		openBrowser(d.VerificationURI)
		fmt.Fprintln(out, "Waiting for you to confirm in the browser (Ctrl-C cancels) …")
		if token, err = c.WaitForToken(ctx, d); err != nil {
			return err
		}
	} else {
		page, _ := account.TokenPage(host)
		if host == forge.GitHubHost {
			fmt.Fprintf(out, "Create a token that may read the repository's contents:\n  %s\n", page)
		} else {
			fmt.Fprintf(out, "Create a token with the scope read:repository (\"repository: Read\"):\n  %s\n", page)
		}
		if token, err = readToken(out); err != nil {
			return err
		}
	}
	a, err := s.SignIn(ctx, host, token, repo)
	if err != nil {
		return err
	}
	if a.Login != "" {
		fmt.Fprintf(out, "Signed in to %s as %s.\n", host, a.Login)
	} else {
		fmt.Fprintf(out, "Signed in to %s.\n", host)
	}
	return nil
}

func readToken(out io.Writer) (string, error) {
	var token string
	if isTerminal() {
		fmt.Fprint(out, "Paste the token (it is not shown): ")
		t, err := readSecret()
		fmt.Fprintln(out)
		if err != nil {
			return "", err
		}
		token = t
	} else {
		line, err := bufio.NewReader(stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		token = line
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return "", errors.New("no token given")
	}
	return token, nil
}

// logout removes the token Lieferling keeps for host and says what still
// applies.
func logout(ctx context.Context, s *store.Store, host string, out io.Writer) error {
	host, err := forge.ValidHost(host)
	if err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}
	had := s.Forge.Token(host).Source == forge.SourceKeychain
	a, err := s.SignOut(ctx, host)
	if err != nil {
		return err
	}
	if had {
		fmt.Fprintf(out, "Signed out of %s.\n", host)
	} else {
		fmt.Fprintf(out, "No token stored for %s.\n", host)
	}
	switch forge.Source(a.Source) {
	case forge.SourceGH:
		fmt.Fprintf(out, "%s still works through the GitHub CLI (gh auth logout signs that out).\n", host)
	case forge.SourceEnv:
		fmt.Fprintf(out, "%s still works through the variable %s.\n", host, a.SourceName)
	}
	return nil
}
