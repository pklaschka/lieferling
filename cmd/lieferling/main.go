// Command lieferling manages apps installed from GitHub, Forgejo and Gitea
// releases.
//
//	lieferling list                         apps on the list, installed and newest version
//	lieferling add <repo> [--prerelease]    put a repository on the list
//	lieferling install <repo>[@<version>] [--accept-sender] [--accept-digest sha256:…]  install the newest or the given version (adds it to the list if needed)
//	lieferling update [<repo>...] [--accept-sender] [--accept-digest sha256:…]  update the given apps, or every app with an update
//	lieferling verify <repo> [--strict] [--json]  check the newest package at customs, install nothing
//	lieferling policy [<repo>] [standard|strict|off|default] [--workflow <file>|none]  show or set the customs policy
//	lieferling open <repo>                  start the installed app
//	lieferling channel <repo> stable|prerelease
//	lieferling remove <repo> [--uninstall]  take it off the list (and off this computer)
//	lieferling export [<file>]              write the list as a catalog (to stdout without a file)
//	lieferling import <file|url|-> [--dry-run]  add the apps of a catalog to the list
//	lieferling login [<host>] [--repo <repo>] [--token]  sign this computer in (GitHub without a host)
//	lieferling logout [<host>]              remove the token Lieferling stored
//	lieferling paths                        where the shared and the local files are
//
// <repo> is owner/name for GitHub, host/owner/name for a Forgejo or Gitea
// server (codeberg.org/owner/name), or the repository's URL. Private
// repositories need a token: lieferling login stores one in the Keychain;
// GH_TOKEN, LIEFERLING_TOKEN_<HOST> and a GitHub CLI login work too.
//
// Every package goes through a customs check before it is installed (see
// package verify). A package that fails is not installed, and the command
// exits with 3. When only the sender changed, install and update ask on a
// terminal; --accept-sender accepts the new sender without asking.
// --accept-digest installs a package although another computer saw a
// different one for the same version.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strings"

	"github.com/pklaschka/lieferling/internal/pick"
	"github.com/pklaschka/lieferling/internal/store"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, store.New(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "lieferling:", err)
		os.Exit(exitCode(err))
	}
}

// exitCode is 2 for a usage error, 3 when customs stopped a package, else 1.
func exitCode(err error) int {
	switch {
	case errors.Is(err, errUsage):
		return 2
	case isHeld(err):
		return 3
	}
	return 1
}

var errUsage = errors.New("usage")

func usage() error {
	return fmt.Errorf("%w: lieferling list | add <repo> [--prerelease] | install <repo>[@<version>] [--accept-sender] [--accept-digest sha256:…] | update [<repo>...] [--accept-sender] [--accept-digest sha256:…] | verify <repo> [--strict] [--json] | policy [<repo>] [standard|strict|off|default] [--workflow <file>|none] | open <repo> | channel <repo> stable|prerelease | remove <repo> [--uninstall] | export [<file>] | import <file|url|-> [--dry-run] | login [<host>] [--repo <repo>] [--token] | logout [<host>] | paths", errUsage)
}

func run(ctx context.Context, s *store.Store, args []string, out io.Writer) error {
	if len(args) == 0 {
		return usage()
	}
	cmd, rest := args[0], args[1:]
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	prerelease := fs.Bool("prerelease", false, "follow release candidates too")
	uninstall := fs.Bool("uninstall", false, "also remove the app from this computer")
	dryRun := fs.Bool("dry-run", false, "only show what importing would add")
	acceptSender := fs.Bool("accept-sender", false, "install even when the sender changed")
	acceptDigest := fs.String("accept-digest", "", "install this package although another computer saw a different one")
	strict := fs.Bool("strict", false, "verify by the strict policy")
	asJSON := fs.Bool("json", false, "print the customs report as JSON")
	workflow := fs.String("workflow", "", "the workflow that must have built the app (release.yml), or none")
	repoFlag := fs.String("repo", "", "check the token against this repository's releases")
	withToken := fs.Bool("token", false, "sign in with a pasted token")
	if err := fs.Parse(reorder(rest)); err != nil {
		return fmt.Errorf("%w: %v", errUsage, err)
	}
	pos := fs.Args()
	workflowSet := false
	fs.Visit(func(f *flag.Flag) { workflowSet = workflowSet || f.Name == "workflow" })
	if *acceptDigest != "" && !digestFlag.MatchString(*acceptDigest) {
		return fmt.Errorf("%w: --accept-digest takes the full digest, sha256: and 64 hex digits, as lieferling verify prints it", errUsage)
	}
	acc := store.Accept{Digest: strings.ToLower(*acceptDigest)}
	// flags that only one command reads are an error elsewhere, not ignored
	only := map[string][]string{"accept-digest": {"install", "update", "upgrade"}, "workflow": {"policy"}, "strict": {"verify"}, "json": {"verify"}, "repo": {"login"}, "token": {"login"}}
	var misplaced error
	fs.Visit(func(f *flag.Flag) {
		if cmds, ok := only[f.Name]; ok && !slices.Contains(cmds, cmd) {
			misplaced = fmt.Errorf("%w: --%s only works with %s", errUsage, f.Name, strings.Join(cmds, ", "))
		}
	})
	if misplaced != nil {
		return misplaced
	}

	switch cmd {
	case "list", "ls":
		return listApps(ctx, s, out)

	case "add":
		if len(pos) != 1 {
			return usage()
		}
		st, err := s.Add(ctx, pos[0], channel(*prerelease))
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Added %s (%s, newest %s: %s). Install it with: lieferling install %s\n", st.Repo, st.Channel, st.Latest, st.Asset, st.Repo)
		return nil

	case "install":
		if len(pos) != 1 {
			return usage()
		}
		repo, version := store.SplitVersion(pos[0])
		if *prerelease {
			if _, err := s.Add(ctx, repo, pick.Prerelease); err != nil {
				return err
			}
		}
		acc.Version = version
		return install(ctx, s, repo, acc, *acceptSender, out)

	case "update", "upgrade":
		if acc.Digest != "" && len(pos) != 1 {
			return fmt.Errorf("%w: --accept-digest names one package; give exactly one repository", errUsage)
		}
		return updateApps(ctx, s, pos, acc, *acceptSender, out)

	case "verify":
		if len(pos) != 1 {
			return usage()
		}
		return verifyApp(ctx, s, pos[0], *strict, *asJSON, out)

	case "policy":
		return policy(s, pos, *workflow, workflowSet, out)

	case "open":
		if len(pos) != 1 {
			return usage()
		}
		return s.Open(ctx, pos[0])

	case "channel":
		if len(pos) != 2 {
			return usage()
		}
		if err := s.SetChannel(pos[0], pos[1]); err != nil {
			return err
		}
		fmt.Fprintf(out, "%s now follows %s.\n", pos[0], pos[1])
		return nil

	case "remove", "rm":
		if len(pos) != 1 {
			return usage()
		}
		if err := s.Remove(ctx, pos[0], *uninstall); err != nil {
			return err
		}
		fmt.Fprintf(out, "Removed %s from the list.\n", pos[0])
		return nil

	case "export":
		if len(pos) > 1 {
			return usage()
		}
		file := ""
		if len(pos) == 1 && pos[0] != "-" {
			file = pos[0]
		}
		return exportCatalog(s, file, out)

	case "import":
		if len(pos) != 1 {
			return usage()
		}
		return importCatalog(ctx, s, pos[0], *dryRun, out)

	case "login", "logout":
		if len(pos) > 1 {
			return usage()
		}
		host := ""
		if len(pos) == 1 {
			host = pos[0]
		}
		if cmd == "logout" {
			return logout(ctx, s, host, out)
		}
		return login(ctx, s, host, *repoFlag, *withToken, out)

	case "paths":
		fmt.Fprintf(out, "shared (synced): %s\nthis computer:   %s\n", s.ConfigPath, s.StatePath)
		return nil

	case "help", "-h", "--help":
		fmt.Fprintln(out, strings.TrimSpace(help))
		return nil
	}
	return usage()
}

func channel(prerelease bool) string {
	if prerelease {
		return pick.Prerelease
	}
	return pick.Stable
}

var digestFlag = regexp.MustCompile(`^(?i)sha256:[0-9a-f]{64}$`)

// valueFlags take a value as the next argument ("--workflow release.yml").
var valueFlags = map[string]bool{"workflow": true, "accept-digest": true, "repo": true}

// reorder moves flags before the positional arguments, so that
// "lieferling add owner/name --prerelease" works as well. A flag in
// valueFlags keeps the next argument unless it is written with "=".
func reorder(args []string) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			pos = append(pos, a)
			continue
		}
		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		if valueFlags[name] && i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	return append(flags, pos...)
}

const help = `
lieferling manages apps installed from GitHub, Forgejo and Gitea releases.

  lieferling list                         apps on the list, installed and newest version
  lieferling add <repo> [--prerelease]    put a repository on the list
  lieferling install <repo>[@<version>] [--accept-sender] [--accept-digest sha256:…]
                                          install the newest release of the app's channel,
                                          or the given version (also an older one or a
                                          pre-release); adds the app to the list if needed
  lieferling update [<repo>...] [--accept-sender] [--accept-digest sha256:…]
                                          update the given apps, or every app with an update
  lieferling verify <repo> [--strict] [--json]
                                          check the newest package at customs, install nothing
  lieferling policy                       show the customs policy, exceptions and workflows
  lieferling policy standard|strict       set the customs policy for all apps
  lieferling policy <repo> standard|strict|off|default [--workflow <file>|none]
                                          set an exception (default removes it) or the
                                          workflow that must have built the app
  lieferling open <repo>                  start the installed app
  lieferling channel <repo> stable|prerelease
  lieferling remove <repo> [--uninstall]  take it off the list (and off this computer)
  lieferling export [<file>]              write the list as a catalog (to stdout without a file)
  lieferling import <file|url|-> [--dry-run]
                                          add the apps of a catalog to the list
  lieferling login [<host>] [--repo <repo>] [--token]
                                          sign this computer in to GitHub (without a
                                          host) or a Forgejo or Gitea server; --repo
                                          checks the token against that repository
  lieferling logout [<host>]              remove the token Lieferling stored
  lieferling paths                        where the shared and the local files are

<repo> is owner/name for GitHub, host/owner/name for a Forgejo or Gitea server
(such as codeberg.org/owner/name), or the repository's URL.

Private repositories need an account: lieferling login asks for a token (or,
on GitHub, a code to confirm in the browser), checks it and keeps it in the
Keychain of this Mac. A token is read from the terminal or the first line of
stdin (echo "$TOKEN" | lieferling login codeberg.org), never from an argument.
Lieferling looks for tokens in this order:
  GitHub          GH_TOKEN or GITHUB_TOKEN, the Keychain item "Lieferling GitHub",
                  a GitHub CLI login (gh auth login)
  Forgejo, Gitea  LIEFERLING_TOKEN_<HOST> (LIEFERLING_TOKEN_CODEBERG_ORG), the
                  Keychain item "Lieferling <host>"

A catalog is a JSON file with a list of repositories (what export writes), a
JSON array, or plain text with one repository per line. import takes a file, an
https URL or - for stdin; it adds the apps that are not on the list yet and
leaves the others as they are. It installs nothing.

Before installing, Lieferling checks the package at customs: the SHA-256 of
the download against what the forge lists, a checksum file in the release
(SHA256SUMS, checksums.txt, <file>.sha256) and what your other computers saw
for the same version; and the app's bundle ID and team ID against the last
version. A package that fails is not installed and the command exits with 3.
If the release has a build attestation on GitHub, Lieferling checks with
Sigstore that it was built in the app's own repository (and, with --workflow, by
that workflow). When only the sender changed, install and update ask;
--accept-sender accepts the new sender without asking. When another computer saw
a different package for the same version, --accept-digest with the digest
lieferling verify prints installs this one anyway.

Policies: standard (the default) checks what is available. strict also
requires a checksum from the forge or the release and a confirmed build
attestation, and holds a sender change. off, for one app only, checks nothing.
lieferling verify exits with 0 when the package would be installed, 3 when it
would be held or needs a question.

The list of apps is shared through iCloud Drive (Lieferling/config.json); what is
installed is recorded on each computer.`
