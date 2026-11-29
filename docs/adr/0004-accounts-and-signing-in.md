# ADR 0004: Accounts and signing in (#28)

- **Status:** Accepted
- **Date:** 2026-11-29
- **Decider:** Zuri

## Context

A private repository on the list fails today with one sentence for everything: `repository or release not found (private repositories need a token)`. Getting a token to Lieferling means a terminal: an environment variable, `gh auth login`, or `security add-generic-password`. Issue #28 turns that into signing in **where it fails**: the parcel's problem line names the missing account and offers »Anmelden …«. GitHub is one click and a confirmation in the browser; Forgejo and Gitea are two guided steps. The owner's comment sets the priority (ease of use first) and adds a case: on Forgejo an account can be given read access to a repository's **releases only**, so Lieferling must get by without the code.

Binding points from the issue:

- Signing in starts at the problem, not in a settings window. One way per server, no choice of methods.
- One sentence says what Lieferling may do: read releases.
- After signing in, what the user wanted happens by itself: the list reloads, a waiting install starts.
- What already works stays invisible: a user signed in through `gh` or a variable never sees a sign-in dialog.
- Nothing is synced. The account is per Mac and the dialogs say so.
- The UI follows the mockups `28-1-anmelden-am-paketschein.png`, `28-2-github-code.png`, `28-3-forgejo-token.png`, `28-4-konten.png`.

**Decided by the owner on 2026-11-29:** GitHub signs in through an **OAuth App with the device flow**, scope `repo`, the client ID baked in as a constant. The owner registers the app and supplies the client ID later. While the constant is empty, GitHub uses the same paste-a-token dialog as Forgejo.

### What the code looks like today

- `forge.New()` reads the GitHub token once (`GitHubToken()`: variable, `gh`, Keychain). `Gitea` reads per host through a `tokenCache` that never forgets. Neither knows where a token came from.
- `statusError` maps 404 to `ErrNotFound` and everything else to a quoted answer. It does not know whether a token was sent.
- `store.Status.Error` is English text; `translate.go` swaps known substrings for German ones. The window has nothing machine-readable.
- `store.repoIcon` asks for the repository's tree and a file. Only `ErrNotFound` counts as "no icon"; a 403 is an error.
- A row whose releases cannot be read is in state `failed` and has no main button. `AppService.Add` rejects with a text; the add strip and the link dialog print it under the strip (`showAddError`).
- `features/commandline.ts` is the one place with "work while the dialog is open, cancellable": the binding call's promise has `cancel()`, which cancels the Go context.
- The app is built with `CGO_ENABLED=0 -tags purego`. Keychain access is the `security` tool.

## Evidence gathered for this ADR

Read on 2026-11-29 from the Gitea source (`go-gitea/gitea`, branch `main`, through `raw.githubusercontent.com`). `codeberg.org`, `forgejo.org` and `docs.gitea.com` are not reachable from this session, so every Forgejo statement below is an inference from the shared code base and is listed again under "What could not be verified here".

- **The token page cannot be prefilled.** `templates/shared/user/access_tokens.tmpl` renders the scope radios with a fixed `checked` on »No access« and the name field empty; `routers/web/user/setting/applications.go` reads no query parameter. The page is `https://<host>/user/settings/applications`.
- **Releases are their own permission.** `routers/api/v1/api.go`: the group `/repos/{owner}/{repo}` answers 404 when the account has access to no unit of the repository (`repoAssignment`: `!HasAnyUnitAccessOrPublicAccess()`); the group `/releases` is guarded by `mustEnableUnit(unit.TypeReleases)`, which answers 404 unless the account can read the releases unit. `GET /releases` needs nothing else. So an account whose team may read only releases gets 200 on releases, and Gitea can do this too (through organization teams with per-unit permissions).
- **Code endpoints answer 403, not 404.** `git/trees`, `raw` and `contents` sit behind `reqRepoReader(unit.TypeCode)`: `403 "user should have specific read permission …"`. `GET /repos/{owner}/{repo}` itself answers 200 with any unit access. That is the path `Gitea.Tree` takes today, and where the icon lookup breaks.
- **Scopes.** The whole `/repos` group needs the token scope `read:repository`; a token without it gets `403 "token does not have at least one of required scope(s) …"`. `GET /api/v1/user` needs **`read:user`** and answers 403 without it. `GET /api/v1/user/repos` needs both.
- **An invalid token** is answered with 401 by `apiAuth` (`"invalid username, password or token"`) on every API route. Whether older servers and Forgejo do the same on every route is not verified; the check below does not rely on it.
- **Downloads.** `browser_download_url` is the web route `/{owner}/{repo}/releases/download/{tag}/{file}`, which accepts token authentication (`webAuth.AllowBasic, webAuth.AllowOAuth2`). This is what `Gitea.Download` already uses.
- **`/api/v1/version`** needs no scope.

From knowledge of GitHub, not from a run (`docs.github.com` is not reachable):

- Device flow: `POST https://github.com/login/device/code` and `POST https://github.com/login/oauth/access_token`, details below. The OAuth App must have »Enable Device Flow« ticked. Tokens of an OAuth App (`gho_…`) do not expire; GitHub revokes them after a year without use or when the user revokes the app.
- A private repository without access answers 404; a bad token answers 401 also for public repositories; 403 is a rate limit (`X-RateLimit-Remaining: 0` or `Retry-After`), SAML single sign-on, or an organization that restricts OAuth apps.
- Fine-grained tokens can be prepared by URL (`https://github.com/settings/personal-access-tokens/new?name=…&contents=read`); announced in 2025, to be confirmed by hand.

## Decision

1. **A machine-readable reason.** `forge` returns an `*AccessError` with a kind (`none`, `denied`, `expired`, `scope`) and the host. `store.Status` carries it as `access` and `host`. The window composes the sentence and the button from those; it never parses text.
2. **One token lookup, with its source, cached in the client and forgettable.** `forge.Lookup(host)` returns value and source. `forge.Client` owns the only cache; `Client.Forget(host)` drops an entry after signing in or out. `forge.New()` no longer reads anything at start.
3. **Precedence: variable, Keychain, GitHub CLI.** This swaps the last two (today: variable, `gh`, Keychain). An account the user signed in to in Lieferling must win over a borrowed one, or signing in with a second account would change nothing while `gh` is logged in. See "Token sources".
4. **Keychain through `security -i`,** with the command on stdin, so the secret never appears in a process's arguments. Read back after writing.
5. **GitHub: OAuth App, device flow, scope `repo`** (decided by the owner). One variable, `account.GitHubClientID`, chooses: empty means the token dialog, set means the device flow. Nothing else branches on it.
6. **Forgejo and Gitea: a guided token dialog.** The token is checked against the *releases* of the repository that failed, and only then stored. The dialog names the one scope needed (`read:repository`); it cannot prefill the server's page.
7. **Releases are enough.** The icon lookup treats every access error as "no icon" and asks again after a week, not a day.
8. **The window owns "what the user wanted".** A sign-in is started with an optional `resume` function (retry the add, run the install). The backend's part is to have the fresh list out before the sign-in call returns.
9. **The core stays in `internal/`.** `internal/account` talks to the servers (device flow, token check, who am I). `internal/store` joins it with the Keychain, the list and `state.json`. `accounts.go` in the app and two commands in `cmd/lieferling` are thin layers.
10. **Three stacked PRs.** Delivery 1 needs no registered app and already covers Forgejo with release-only access. Delivery 3 (discovering own repositories) is specified in outline and recommended to wait; see its section.

### Options considered

**GitHub sign-in** (decided, recorded for the reasoning):

| | (a) OAuth App, device flow | (b) GitHub App, device flow | (c) paste a fine-grained token |
|---|---|---|---|
| Steps for the user | one click, confirm in the browser | the same, plus installing the app on every account and organization whose repositories should be readable | create a token on GitHub, choose repositories and permission, paste |
| What the token can do | scope `repo`: read and write on every repository the user can reach | only repositories where the app is installed, only »Contents: read« | exactly what the user ticks |
| Lifetime | does not expire | 8 hours with a refresh token, unless expiry is switched off in the app | set by the user, at most a year |
| Needs a registered app | yes | yes | no |

(a) is the only one that keeps "one click". Its price is the broad scope, which the dialog must not hide (see "Wording"). (b) is finer but adds the installation step per organization and refresh-token handling. (c) is the fallback while no client ID exists and stays reachable from the command line (`lieferling login --token`).

If the owner later moves to (b): the endpoints and the polling are the same. Set the client ID, send no scope, switch off »Expire user authorization tokens« in the app (or add a refresh, about half a day), and let the `denied` sentence link to the app's installation page. That is the whole difference in code.

**Writing to the Keychain:**

- *`security add-generic-password -w <token>`.* The secret is in `argv` and visible in `ps` to every process of every user for the moment the tool runs. Rejected.
- *`-w` as the last option, which prompts.* The prompt reads from the terminal, not from a pipe. Not usable from an app.
- *Security.framework through purego or cgo.* The build has no cgo; a purego binding to `SecItemAdd` with CoreFoundation dictionaries is a hundred lines of unsafe code for one call. An item created by the app itself would also be bound to the app's code signature, which is ad hoc and changes with every update: macOS would ask again after each update (the issue's risk "Schlüsselbund-Dialoge").
- ***`security -i`, command on stdin (chosen).*** `argv` is `security -i`; the line `add-generic-password -U -s "…" -a … -w <token>` goes through the pipe. The item is created by `/usr/bin/security`, the same tool that reads it, so reading never prompts whatever Lieferling's signature is. The token is restricted to `[A-Za-z0-9_.~+/=-]{1,512}` before it is written into the line, so nothing needs quoting. Because the exit status of `security -i` for a failed line is not something to rely on, `Store` reads the item back and compares.

**Where the pending install lives:** in the backend (as the issue sketched: the service continues a waiting install) or in the window. The row's progress, the `busy` set and the customs dialogs are driven by `install()` in `features/install.ts`; a backend-started install would need all of that mirrored through events. Chosen: the window keeps a `resume` function for the one sign-in that is open.

**How the add strip learns the reason:** `AppService.Add` rejects with a text. Changing it to return a status for failures would change the contract `add.ts` and `deeplink.ts` rely on. Chosen: a new call `AccessFor(repo)` that the window makes after a failed add or install. It costs one more request, only on failure.

## Deliveries

| | Contents | Days |
|---|---|---|
| 1 | `AccessError` and `Status.access`; token lookup with source, cache and `Forget`; Keychain `Store`/`Forget`; icon lookup without code access; »Anmelden …« in the problem line and under the add strip; the token dialog with the check against releases; list reload and resume. GitHub uses the token dialog (client ID empty). | 4 |
| 2 | Device flow and the code dialog; the overview »Konten auf diesem Mac« with sign out and renew; the app menu entry; `lieferling login` / `logout`; README, screenshots, `DESIGN.md`. | 4 |
| 3 | Discovering own repositories into the import pick list. | 2 |

Each is one PR, each stacked on the one before, each releasable alone. Delivery 2 can be merged before the client ID exists: with the constant empty the device flow code is dead but tested, and setting the constant is a one-line PR.

## Token sources

### Lookup and precedence (`internal/forge/token.go`)

```go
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

// Lookup finds the token for a host; "" and "github.com" mean GitHub.
func Lookup(host string) Token

// KeychainItem is the service name of the Keychain item for host:
// "Lieferling GitHub" or "Lieferling <host>".
func KeychainItem(host string) string

// Store writes the token to the Keychain, replacing an older one.
func Store(host, token string) error

// Forget removes Lieferling's Keychain items for host. Removing none is no error.
func Forget(host string) error

// ErrNoKeychain is returned by Store and Forget where there is no Keychain.
var ErrNoKeychain = errors.New("storing a token needs the macOS Keychain; set the variable instead")
```

Order:

| | GitHub | Forgejo, Gitea |
|---|---|---|
| 1 | `GH_TOKEN`, `GITHUB_TOKEN` | `LIEFERLING_TOKEN_<HOST>` |
| 2 | Keychain »Lieferling GitHub«, then »Elappma GitHub« | Keychain »Lieferling *host*« |
| 3 | `gh auth token` | |

`GitHubToken()` and `TokenFor(host)` stay as one-line wrappers (`Lookup(…).Value`), so nothing else changes.

Why the swap of 2 and 3 is safe: whoever has both a Keychain item and a `gh` login put the item there for Lieferling. The one case that gets worse is a stale item shadowing a working `gh` login; the row then says the token no longer works and offers »Erneuern …«, and signing out in the overview removes the item, after which `gh` applies again.

### Keychain details

- Account names stay what the README documents: `-a github` for GitHub, `-a token` for a host, so `-U` updates an item the user made by hand.
- Write: `security -i` with stdin `add-generic-password -U -s "Lieferling codeberg.org" -a token -w <token>\n`. The host matches `hostPattern`, the token the pattern above; anything else is refused before the tool starts. Then `find-generic-password -s … -w` must return the same token.
- Forget: `security delete-generic-password -s <item>` (no secret involved, plain arguments), repeated while it succeeds, at most five times, in case there are items with other account names. For GitHub both »Lieferling GitHub« and »Elappma GitHub« are removed; otherwise signing out would appear not to work.
- The tool runs through one package variable (`var security = func(ctx context.Context, stdin string, args ...string) (string, error)`), so tests can replace it. Timeout five seconds, as `commandOutput` has now.

### The cache (`internal/forge/forge.go`)

```go
type Client struct {
	GitHub *GitHub
	Gitea  *Gitea

	tokens tokenCache // the only one; Gitea's own goes away
}

// Token is the token for host ("" or "github.com": GitHub), looked up once.
func (c *Client) Token(host string) Token

// Forget drops what is remembered for host; the next request looks again.
func (c *Client) Forget(host string)
```

`tokenCache` stores `Token` and gains `forget(host)`. `New()` wires both forges to the client:

```go
func New() *Client {
	c := &Client{}
	c.GitHub = &GitHub{TokenFunc: func() string { return c.Token("").Value }}
	c.Gitea = &Gitea{Token: func(host string) string { return c.Token(host).Value }}
	return c
}
```

`GitHub` keeps its field `Token string` (tests set it) and gains `TokenFunc func() string`, used when `Token` is empty. `internal/forge/attestations.go` must read the token the same way as `request` does. Start-up no longer runs `gh` and `security`; the first list does, once per host, under the cache's lock.

### What the window shows for each source

| Source | Overview detail | Button | Problem line when the token fails |
|---|---|---|---|
| Keychain | »zuri · im Schlüsselbund · 2 Apps« | »Abmelden« | »Erneuern …« |
| GitHub CLI | »pklaschka · über die GitHub-CLI · 3 Apps« | none; the note »Abmelden mit `gh auth logout`« | »Anmelden …« (the new Keychain token wins) |
| Variable | »pklaschka · über die Variable `GH_TOKEN` · 3 Apps« | none; the note »Kommt aus einer Variable« | no button; the sentence names the variable |

Signing out removes Lieferling's Keychain items and nothing else. The mockup shows »Abmelden« next to a `gh` account; a button that cannot do what it says is worse than none, so a borrowed account gets the note instead. If `gh` is also logged in, signing out of a Keychain account leaves the row »Angemeldet · über die GitHub-CLI«, which is the truth.

## Errors

### `internal/forge/errors.go`

```go
// Access says why a repository's releases could not be read.
type Access string

const (
	AccessNone    Access = "none"    // no token for this server
	AccessDenied  Access = "denied"  // a valid token whose account may not read this repository's releases
	AccessExpired Access = "expired" // the server refused the token itself
	AccessScope   Access = "scope"   // the token lacks the right to read repositories
)

// AccessError is an answer that an account, or another one, could change.
type AccessError struct {
	Host   string // github.com, codeberg.org
	Access Access
	Status int    // the HTTP status
}

func (e *AccessError) Error() string
// Is makes errors.Is(err, ErrNotFound) true for the 404 kinds, as before.
func (e *AccessError) Is(target error) bool

// AccessOf returns the kind and host of an access error in err's chain, or "", "".
func AccessOf(err error) (Access, string)
```

`statusError(who string, resp *http.Response)` becomes `statusError(who, host string, sent bool, resp *http.Response)`; `sent` says whether a token went with the request.

| Status | Token sent | Result |
|---|---|---|
| 404 | no | `none` |
| 404 | yes | `denied` |
| 401 | yes | `expired` |
| 401 | no | `none` (a server that requires signing in) |
| 403 | yes, GitHub, not a rate limit | `denied` (single sign-on, restricted OAuth apps) |
| 403 | yes, Forgejo/Gitea | `scope` |
| 403 | rate limit (`X-RateLimit-Remaining: 0` or `Retry-After`), or no token | as today: `"<who> answered 403 …"` |
| other ≥ 300 | | as today |

Messages (English, for the command line and `translate.go`):

- `none`: `not found; if the repository is private, Lieferling needs an account on <host> (lieferling login <host>)`
- `denied`: `the account on <host> has no access to this repository's releases`
- `expired`: `<host> no longer accepts the token`
- `scope`: `the token for <host> may not read repositories (it needs read:repository)`

`Gitea.Releases` keeps its special path: on 404 it first asks `isForge`, and only a real forge yields the access error. `ErrNotFound` stays as a sentinel for "this thing is not there" (an empty repository's tree) and for `errors.Is`; its text is no longer what a missing repository prints, so `TestForgejo` in `store_test.go` (it matches on the text) changes to `errors.Is` or to `forge.AccessOf`.

"Access, but no release" needs no new error: releases answer 200 and `pick.Release` finds nothing, which is today's `no release in the stable channel`. With `access` empty the window knows the account is fine.

### `internal/store/list.go`

```go
type Status struct {
	…
	Error string `json:"error"`
	// Access says why the releases could not be read, when an account could
	// change that: "none", "denied", "expired" or "scope". "" otherwise.
	Access string `json:"access"`
	// Host is the server the repository lives on: github.com, codeberg.org.
	Host string `json:"host"`
	// TokenSource is where the token for Host came from when Access is set:
	// "", "env", "keychain" or "gh"; TokenName names the variable for "env".
	TokenSource string `json:"tokenSource"`
	TokenName   string `json:"tokenName"`
	…
}
```

`statusOf` sets `Host` from `r.WebHost()` and, when `Releases` fails, `Access` from `forge.AccessOf(err)` and the source from `s.Forge.Token(host)` (cached, no new lookup). `Error` keeps its text for the command line. #29 adds fields to the same struct; keep these four together directly under `Error` so the two diffs do not touch the same lines.

`List` also notes when a token stopped working: after the statuses are in, every host with `Access == "expired"` whose record in `state.json` has no `invalidSince` gets today's date, in one write, only when something changed (see "state").

### Icon lookup (`internal/store/icon.go`)

- `repoIcon`: an `*AccessError` from `Tree` or `File` (any kind) counts as `icon.ErrNone`, like `ErrNotFound`. No error reaches the window.
- `cached` gains `NoAccess bool`. A lookup that ended on an access error is kept for `repoIconFresh` (seven days) instead of `noIconFresh` (one day).
- `Store.resetAccess(host)` (called after signing in or out) calls `Forge.Forget(host)` and deletes the cached entries with `NoAccess` for repositories on that host, so a new account gets its icons at the next look.

The issue's picture says the code "is never asked for". Lieferling cannot know that a repository gives no code access without asking once. What this delivers: one request a week that is refused, silently. After installing, the icon comes from the bundle as it does now.

## `internal/state`: what this Mac knows about its accounts

```go
// Account is what this computer remembers about a server it signed in to.
type Account struct {
	Login        string    `json:"login,omitempty"`
	SignedInAt   time.Time `json:"signedInAt,omitempty"`
	InvalidSince time.Time `json:"invalidSince,omitempty"` // when the server first refused the token
}

type State struct {
	…
	Accounts map[string]Account `json:"accounts,omitempty"` // by host: "github.com", "codeberg.org"
}
```

No token is ever written here. The record gives the overview a name without a request, the date for »Token seit 3. Nov. ungültig«, and the hosts to list when no app from them is on the list any more. Writes go through `store` under `s.mu`, like every other state write.

## `internal/account` (new)

Talks to the servers. Imports `forge` for `Repo`, `Access` and the host pattern; knows nothing of the store, the Keychain or the window.

```go
// GitHubClientID is the client ID of Lieferling's OAuth App. Empty means no
// app is registered and GitHub signs in with a pasted token. A build can set
// it with -ldflags "-X github.com/pklaschka/lieferling/internal/account.GitHubClientID=…".
var GitHubClientID = ""

// githubScope is what the device flow asks for.
const githubScope = "repo"

// Method is how host signs in: "device" or "token".
func Method(host string) string // "device" only for github.com with a client ID

// TokenPage is the page where the user creates a token for host.
func TokenPage(host string) (string, error)

// Account is one server in the overview.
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

// Client makes the requests. The zero value talks to the real servers.
type Client struct {
	HTTP      *http.Client
	GitHubAPI string // default https://api.github.com
	GitHubWeb string // default https://github.com
	ClientID  string // default GitHubClientID
	// Sleep waits between polls; tests replace it.
	Sleep func(ctx context.Context, d time.Duration) error
}
```

### The token check

```go
// Check is the result of trying a token.
type Check struct {
	Login  string       // "" when the token may not read the user
	Access forge.Access // "" when the releases could be read
}

// Check tries token on host. With a repository it reads that repository's
// releases; without one it only asks whether the token works.
func (c *Client) Check(ctx context.Context, host, token string, repo *forge.Repo) (Check, error)

// Whoami returns the login name. ok is false when the server refuses the
// token (401). A token that works but may not read the user gives "", true.
func (c *Client) Whoami(ctx context.Context, host, token string) (login string, ok bool, err error)
```

With a repository, Forgejo and Gitea (`Authorization: token <t>`):

1. `GET https://<host>/api/v1/repos/<owner>/<name>/releases?limit=1`
   - 200: access is there (also with an empty list). Go to 3.
   - 401: `expired` (here: the token is wrong or revoked).
   - 403: `scope`.
   - 404: go to 2.
2. `GET https://<host>/api/v1/user`
   - 401: `expired`.
   - 200 or 403: the token is good, so the 404 means `denied`. Keep the login from a 200.
3. `GET https://<host>/api/v1/user` for the name: 200 gives the login; 403 (no `read:user`) leaves it empty. Not an error.

A 404 on releases from a host that does not answer `/api/v1/version` is `forge.ErrNoForge`, as in `Gitea.Releases`.

GitHub (`Authorization: Bearer <t>`): `GET /repos/<owner>/<name>/releases?per_page=1` with the same table (403 is `denied` unless it is a rate limit), then `GET /user` for the login. `/user` works with any valid token.

Without a repository (overview, command line): `Whoami`; on Forgejo and Gitea additionally `GET /api/v1/repos/search?limit=1`, where 403 means `scope`.

The check hits the **releases** endpoint, never the repository itself, so an account with release-only access passes.

### The device flow (`device.go`)

```go
// DeviceCode is a sign-in the user has to confirm in the browser.
type DeviceCode struct {
	UserCode        string        // WDJB-MJHT
	VerificationURI string        // https://github.com/login/device
	ExpiresAt       time.Time
	Interval        time.Duration
	deviceCode      string
}

func (c *Client) RequestCode(ctx context.Context) (DeviceCode, error)
// WaitForToken polls until the user confirmed, refused, or the code expired.
func (c *Client) WaitForToken(ctx context.Context, d DeviceCode) (string, error)

var (
	ErrCodeExpired = errors.New("the code expired before it was confirmed")
	ErrRefused     = errors.New("the sign-in was refused in the browser")
	ErrDeviceFlow  = errors.New("GitHub does not offer the device flow for this app")
)
```

1. **Request.** `POST <GitHubWeb>/login/device/code`, form body `client_id=<id>&scope=repo`, `Accept: application/json`. Answer: `device_code`, `user_code`, `verification_uri`, `expires_in` (900), `interval` (5). `verification_uri` must be `https://github.com/…` (or under `GitHubWeb` in tests); anything else is an error, because the app is about to open it.
2. **Poll.** Wait `interval`, then `POST <GitHubWeb>/login/oauth/access_token`, form body `client_id`, `device_code`, `grant_type=urn:ietf:params:oauth:grant-type:device_code`, `Accept: application/json`. The answer is 200 either way; the field `error` decides:
   - `authorization_pending`: wait `interval` and ask again.
   - `slow_down`: use the answer's `interval` if it has one, else add five seconds; then go on.
   - `expired_token`: `ErrCodeExpired`.
   - `access_denied`: `ErrRefused`.
   - `device_flow_disabled`, `incorrect_client_credentials`, `unsupported_grant_type`, `incorrect_device_code`: `ErrDeviceFlow`, with GitHub's `error_description` attached. These are faults of the app's registration, not of the user.
   - no `error` and an `access_token`: done.
3. **Limits.** Never poll faster than the interval; never wait on the server longer than `ExpiresAt` (stop with `ErrCodeExpired` locally). A network error during a poll is not fatal: wait and try again until the code expires.
4. **Cancel.** `ctx` ends the wait at once and returns `ctx.Err()`. Nothing has to be told to GitHub; an unconfirmed code just expires.

## `internal/store/accounts.go` (new)

`Store` gains the field `Accounts *account.Client` (`New()` sets `&account.Client{}`).

```go
// Accounts lists the servers of the apps on the list, GitHub, and every
// server this computer signed in to, with the state of each. list is the
// newest list, for the counts; nil counts nothing.
func (s *Store) Accounts(ctx context.Context, list []Status) ([]account.Account, error)

// AccessFor reads the releases of repo and says what stands in the way:
// Status.Access, Host, TokenSource and TokenName are set, the rest is empty.
func (s *Store) AccessFor(ctx context.Context, repo string) (Status, error)

// SignIn checks token on host, against repo's releases when repo is not "",
// and stores it in the Keychain when it works. A token that does not is not
// stored; the error is an *forge.AccessError.
func (s *Store) SignIn(ctx context.Context, host, token, repo string) (account.Account, error)

// SignOut removes Lieferling's Keychain items for host and forgets the account.
func (s *Store) SignOut(ctx context.Context, host string) (account.Account, error)
```

- `host` is normalized once (`"" → github.com`, lower case, checked against `hostPattern`; `forge` exports `func ValidHost(string) (string, error)` for it). `repo`, when given, must live on `host`.
- `SignIn`: `Accounts.Check`; on `Access != ""` return the `AccessError`; else `forge.Store`, then `resetAccess(host)`, then record `Login` and `SignedInAt` and clear `InvalidSince` in `state.json`. A variable that is set for the host still wins over the Keychain; `SignIn` refuses in that case with a sentence that names the variable, because storing would change nothing.
- `SignOut`: `forge.Forget`, `resetAccess(host)`, delete the state record. The returned account shows what applies now (possibly `gh` or nothing).
- `Accounts`: hosts are `github.com`, the host of every app in the config, and the keys of `State.Accounts`, sorted with GitHub first. For each: `Forge.Token(host)`. No token: `none`. A Keychain token: the login from the state record; `expired` when `InvalidSince` is set. A borrowed token (`gh`, variable): `Whoami` now, all hosts in parallel with a five-second limit, because nothing recorded the name and the overview is opened rarely; a 401 there is `expired`. `Waiting` counts apps of the host whose `Access` is `none` or `expired`.

## `accounts.go` in the app (new, next to `links.go`)

```go
// LoginCode is what the code dialog shows.
type LoginCode struct {
	UserCode        string `json:"userCode"`
	VerificationURI string `json:"verificationUri"`
	ExpiresIn       int    `json:"expiresIn"` // seconds
}

// Accounts lists the servers and whether this Mac is signed in to each.
func (s *AppService) Accounts(ctx context.Context) ([]account.Account, error)

// AccessFor says what stands between Lieferling and repo's releases; the
// window asks after an add or an install failed.
func (s *AppService) AccessFor(ctx context.Context, repo string) (store.Status, error)

// SubmitToken checks a pasted token against repo's releases (repo may be "")
// and stores it. The list is fresh when it returns.
func (s *AppService) SubmitToken(ctx context.Context, host, token, repo string) (account.Account, error)

// OpenLoginPage opens the page where the user creates a token for host, or,
// while a code is waiting, the page where it is entered.
func (s *AppService) OpenLoginPage(host string) error

// StartLogin asks GitHub for a code. (Delivery 2)
func (s *AppService) StartLogin(ctx context.Context, host string) (LoginCode, error)

// AwaitLogin waits until the code from StartLogin was confirmed, then checks
// and stores the token like SubmitToken. Cancelling the call ends the wait. (Delivery 2)
func (s *AppService) AwaitLogin(ctx context.Context, host, repo string) (account.Account, error)

// Logout signs this Mac out of host. (Delivery 2)
func (s *AppService) Logout(ctx context.Context, host string) (account.Account, error)
```

The issue sketched `Login(host, repo)`. It is two calls here because the window needs the code before the wait begins, and the wait must be one cancellable call (`promise.cancel()`, as `InstallCommandLine` is).

- The waiting `account.DeviceCode` is kept in `AppService` under `s.mu` (`s.login`), one at a time; `StartLogin` replaces it. `AwaitLogin` without one is an error.
- After a successful `SubmitToken`, `AwaitLogin` or `Logout`: `s.store.List`, `s.remember`, emit `apps:changed` with the list, emit `accounts:changed`, **then** return. This is `changed` done synchronously (a helper `refreshed(ctx)`), so the window's `resume` runs against the new list.
- `OpenLoginPage` builds the URL itself from the validated host (`account.TokenPage`, or the waiting code's `VerificationURI`) and calls `s.app.Browser.OpenURL`. It does not go through `OpenURL`/`knownHost`, because the host of a repository that could not be added is not on the list yet.
- Errors are German sentences made in this file from `forge.AccessOf` and the `account` errors, not through `translate`'s substring table (see "Wording"). A cancelled `AwaitLogin` returns the zero account and no error.

Events, registered in a second `init()` in `accounts.go` so that `service.go` is not touched:

```go
application.RegisterEvent[application.Void]("accounts:changed") // after signing in or out
application.RegisterEvent[application.Void]("accounts:open")    // from the app menu
```

`translate.go` gets the four `AccessError` sentences for `Status.Error` and for errors that pass through `Add` and `Install` (the window shows its own sentence when `access` is set, but the tray notification and anything that prints `Error` should still be German).

`main.go` (Delivery 2): in the app menu, directly after »Kommandozeilen-Tool installieren …«, `m.Add("Konten …")`, whose click shows the window and emits `accounts:open`, exactly like `commandItem`.

`service.go` itself does not change: `Status` carries the new fields through `Apps` as they are.

## Frontend

New files; the shared ones get the smallest possible edits, because #29 works on `row.ts`, `index.html`, `service.go` and `styles/index.css` at the same time.

| File | Change |
|---|---|
| `features/signin.ts` (new, Delivery 1) | the problem line with its button, the button under the add strip, the token dialog, `signIn()`, resume; in Delivery 2 the code dialog |
| `features/accounts.ts` (new, Delivery 2) | the overview |
| `styles/accounts.css` (new) | steps, code box, account rows, the problem line's button |
| `styles/index.css` | one line: `@import "./accounts.css";` after `commandline.css` |
| `index.html` | one button inside `p.problem` in `#row`; one button after `#add-error`; three dialogs and one template, all inserted together directly before `<template id="manifest-item">` |
| `backend.ts` | one export line: `export type {Account} from "../bindings/…/internal/account/models";` and `LoginCode` from the app's models |
| `main.ts` | `setupSignIn()` and `setupAccounts()` after `setupCommandLine()` |
| `features/add.ts` | `onAddFailed(fn)` and a call to it in the `catch` (below) |
| `features/deeplink.ts` | the same call in its `catch` |
| `features/install.ts` | `onInstallFailed(fn)` and a call in the `catch` |
| `features/row.ts` | **nothing** |

`row.ts` stays untouched because `rowSection` is a map: `setupSignIn()` registers `"problem"` again and thereby replaces the registration `row.ts` makes at import. `showRowError` keeps working for every other feature.

### Hooks in `add.ts` and `install.ts`

Same shape as `onInstalled`, so the dependency points one way:

```ts
// add.ts
type AddFailure = (repo: string, retry: () => void) => void;
export function onAddFailed(fn: AddFailure): void;
export function addFailed(repo: string, retry: () => void): void; // deeplink.ts calls it too

// install.ts
export function onInstallFailed(fn: (repo: string, o: InstallOptions) => void): void;
```

In `add.ts` the retry is `() => addForm.requestSubmit()` (the field still holds the value, the form is only reset on success). In `deeplink.ts` the part after the confirmation (add, then install) becomes a local function, and that function is the retry.

### `features/signin.ts`

```ts
export interface SignInRequest {
  host: string;        // github.com, codeberg.org
  repo?: string;       // the repository that failed; the token is checked against it
  resume?: () => void; // what the user wanted, run after the list is fresh
}

// signIn opens the right dialog for the host and resolves true once the
// account is stored. One at a time: a second call while a dialog is open
// ends the first with false (that is what ask does).
export function signIn(req: SignInRequest): Promise<boolean>;

export function setupSignIn(): void;
```

Which dialog opens:

1. Delivery 1: always the token dialog.
2. Delivery 2: the `method` of the host's entry in `Accounts()` decides (`device` opens the code dialog). `signin.ts` reads `Accounts()` once at start-up and again on `accounts:changed` and keeps the answer in a module variable; a host that is not listed (a repository that could not be added yet) signs in by token, which is right for every host but GitHub, and GitHub is always listed.

**The problem section.** `rowSection("problem", {setup, fill})`:

- `fill`: with `app.access` empty, `showRowError(row, app.error)` and hide the button. Otherwise write the sentence from the table below into the `span`, show the line, and show or hide the button.
- `setup`: one click listener on the button: `signIn({host: app.host, repo: app.repo, resume: wanted.has(repo) ? () => install(repo) : undefined})`.
- `wanted` is a `Set<string>` of repositories whose install failed for lack of access: `onInstallFailed` calls `AppService.AccessFor(repo)`; when `access` is set it adds the repository, replaces the row's error text with the access sentence and shows the button. The entry is removed when the install runs or the row disappears.

**Under the add strip.** `onAddFailed(repo, retry)` calls `AccessFor(repo)`. When `access` is set and a button applies, it replaces the text in `#add-error` with the sentence for the strip and shows `#add-signin`; its click runs `signIn({host, repo, resume: retry})`. Any new submit or input hides the button again.

**Sentences** (the host as written in `Status.host`; `{host}` is `github.com` or `codeberg.org`):

| `access` | Source | Problem line | Button |
|---|---|---|---|
| `none` | | »{host} kennt dich auf diesem Mac noch nicht. Für private Repositories braucht Lieferling ein Konto.« (mockup) | »Anmelden …« |
| `denied` | Keychain, `gh` | »Dein Konto bei {host} darf die Releases dieses Repositorys nicht lesen.« | »Anderes Konto …« |
| `denied` | variable | the same, plus »Das Token kommt aus der Variable {name}.« | none |
| `expired` | Keychain | »{host} nimmt das Token nicht mehr an.« | »Erneuern …« |
| `expired` | `gh` | »Die Anmeldung der GitHub-CLI gilt nicht mehr.« | »Anmelden …« |
| `expired` | variable | »{host} nimmt das Token aus der Variable {name} nicht mehr an.« | none |
| `scope` | Keychain | »Das Token für {host} darf keine Repositories lesen.« | »Erneuern …« |
| `scope` | variable | the same, plus the variable | none |

Under the add strip, `none` reads: »Nicht gefunden. Ist das Repository privat, braucht Lieferling ein Konto bei {host}.« A mistyped name lands here too, so the sentence must not claim the repository exists.

The right-hand column of a row with `access` set keeps »Kein Release erreichbar« and no main button, as in the mockup.

### Markup (`index.html`)

In `#row`, inside the existing `p.problem`, after the `span`:

```html
<button type="button" class="button problem-action" hidden>Anmelden …</button>
```

After `#add-error`:

```html
<button type="button" id="add-signin" class="button" hidden>Anmelden …</button>
```

The token dialog (Delivery 1). It is a real form, not `method="dialog"`, because submitting must not close it:

```html
<dialog id="signin-token" aria-labelledby="token-title" aria-describedby="token-intro">
  <form novalidate>
    <h2 id="token-title"></h2>                    <!-- Bei codeberg.org anmelden -->
    <p id="token-intro"></p>
    <ol class="steps">
      <li>
        <div><b>Token erstellen</b><span class="step-note"></span></div>
        <button type="button" class="button" data-open-page>Seite öffnen</button>
      </li>
      <li>
        <label for="token-input"><b>Token hier einfügen</b></label>
        <input id="token-input" name="token" type="password" required autocomplete="off"
               autocapitalize="off" spellcheck="false" aria-describedby="token-error token-keep">
      </li>
    </ol>
    <p class="field-error" id="token-error" role="alert" data-show="failed"></p>
    <p id="token-keep">Das Token bleibt im Schlüsselbund dieses Macs und wird nicht synchronisiert.</p>
    <div class="dialog-actions">
      <button type="button" class="button" data-close>Abbrechen</button>
      <button type="submit" class="button ink">Prüfen und sichern</button>
    </div>
  </form>
</dialog>
```

The code dialog (Delivery 2):

```html
<dialog id="signin-code" aria-labelledby="code-title" aria-describedby="code-intro">
  <form method="dialog">
    <h2 id="code-title">Bei GitHub anmelden</h2>
    <p id="code-intro" data-show="waiting">Der Code liegt in der Zwischenablage. Füge ihn im Browser ein und erlaube Lieferling, deine Releases zu lesen.</p>
    <p class="code-box" data-show="waiting">
      <output class="user-code selectable"></output>
      <button type="button" class="button" data-copy>Kopieren</button>
    </p>
    <p class="code-wait" role="status" data-show="starting waiting">
      <span class="dots" aria-hidden="true"><i></i><i></i><i></i></span>
      <span class="code-wait-text"></span>      <!-- Code wird angefordert … / Wartet auf deine Bestätigung im Browser … -->
    </p>
    <p class="field-error" role="alert" data-show="failed"></p>
    <div class="dialog-actions">
      <button value="cancel" class="button">Abbrechen</button>
      <button type="button" class="button ink" data-open-page data-show="waiting">Browser erneut öffnen</button>
      <button type="button" class="button ink" data-retry data-show="failed">Neuer Code</button>
    </div>
  </form>
</dialog>
```

The overview (Delivery 2):

```html
<dialog id="accounts" aria-labelledby="accounts-title" aria-describedby="accounts-note">
  <form method="dialog">
    <h2 id="accounts-title">Konten auf diesem Mac</h2>
    <p id="accounts-note">Für öffentliche Repositories brauchst du kein Konto.</p>
    <p class="accounts-wait" data-show="loading">Konten werden gelesen …</p>
    <p class="field-error" role="alert" data-show="failed"></p>
    <ul class="accounts-list" data-show="ready"></ul>
    <div class="dialog-actions">
      <button value="done" class="button ink">Fertig</button>
    </div>
  </form>
</dialog>

<template id="account-row">
  <li>
    <div class="account-who">
      <span class="account-host"></span>
      <span class="account-tag"></span>          <!-- Angemeldet / Kein Konto / Abgelaufen -->
      <span class="account-detail"></span>
    </div>
    <button type="button" class="button account-action"></button>
    <span class="account-hint" hidden></span>
  </li>
</template>
```

### The token dialog's behaviour

States through `setDialogState`: `idle`, `checking`, `failed`.

- Open: fill title and texts for the host, clear the field and the error, `setDialogState(dialog, "idle")`, `const answer = ask(dialog)`, focus »Seite öffnen«.
- »Seite öffnen«: `AppService.OpenLoginPage(host)`; then focus the token field, because that is where the user returns to.
- Submit: an empty field shows »Füge das Token ein.« and stays. Otherwise state `checking`: the submit button gets `aria-busy` and the text »Wird geprüft …«, field and buttons except »Abbrechen« are disabled. `const p = AppService.SubmitToken(host, token.trim(), repo ?? "")`.
  - Success: clear the field, `dialog.close("ok")`.
  - Failure: state `failed`, the error under the steps, the field selected and focused. The token was not stored.
- »Abbrechen«, Esc: `p?.cancel()`, clear the field, close. `ask` resolves `""`.
- `signIn` resolves `true` for `"ok"`, shows `note("Bei {host} angemeldet")` and calls `resume?.()`. The list is already fresh, because `SubmitToken` returns after `apps:changed`.

Texts:

| | Forgejo, Gitea | GitHub without a client ID |
|---|---|---|
| Title | »Bei {host} anmelden« | »Bei GitHub anmelden« |
| Intro | »Lieferling braucht ein Zugriffstoken, das Releases lesen darf. Zugriff auf den Code ist nicht nötig.« (mockup) | »Lieferling braucht ein Zugriffstoken, das Releases lesen darf. Bei GitHub heißt das Recht „Contents: Read-only“.« |
| Step 1 note | »Öffnet {host}. Wähle dort bei „repository“ das Recht „Lesen“.« | »Öffnet GitHub mit dem passenden Recht. Wähle dort noch die Repositories aus.« |

The mockup's step 1 note is »Öffnet codeberg.org mit den passenden Rechten«. The server's page cannot be prefilled (see the evidence), so that sentence would promise something that does not happen; the replacement names the one scope. On GitHub the page can be prepared: `https://github.com/settings/personal-access-tokens/new?name=Lieferling&description=…&contents=read&attestations=read` (`attestations` for the customs check of private repositories, see ADR 0003).

Errors in the dialog, from `forge.AccessOf` in `accounts.go`:

- `expired`: »{host} nimmt dieses Token nicht an. Ist es vollständig kopiert?«
- `scope`: »Dem Token fehlt das Recht, Repositories zu lesen. Erstelle ein neues und wähle bei „repository“ das Recht „Lesen“.«
- `denied`, with a login: »Das Token gilt, aber das Konto {login} darf die Releases von {owner}/{name} nicht lesen.« Without: »Das Token gilt, aber das Konto darf die Releases von {owner}/{name} nicht lesen.«
- `ErrNoForge`: the sentence `translate.go` already has.
- a variable in the way: »Für {host} ist die Variable {name} gesetzt; sie hat Vorrang. Ändere oder entferne sie.«
- anything else (network): the text as it is.

### The code dialog's behaviour (Delivery 2)

States: `starting`, `waiting`, `failed`.

1. Open with `starting` (»Code wird angefordert …«), `ask(dialog)`.
2. `StartLogin(host)`. On failure: `failed` with the sentence, »Neuer Code« tries again.
3. On success: write the code, `Clipboard.SetText(code)`, state `waiting` (»Wartet auf deine Bestätigung im Browser …«), then `OpenLoginPage(host)`. Clipboard first, so the code is there when the browser comes to the front. If the clipboard fails, the intro loses its first sentence (»Füge diesen Code im Browser ein …«); the code is on screen either way.
4. `const p = AppService.AwaitLogin(host, repo ?? "")`.
   - Success: `dialog.close("ok")`; the dialog closes by itself, as the issue asks.
   - Failure: `failed`. Sentences: `ErrCodeExpired` »Der Code ist abgelaufen.«; `ErrRefused` »Die Anmeldung wurde im Browser abgelehnt.«; `ErrDeviceFlow` »GitHub hat die Anmeldung abgelehnt. Das liegt an Lieferling, nicht an dir: {description}«; an `AccessError` from the check after signing in (the account works, the repository is not readable) as in the token dialog. In the last case the token **is** stored: the user signed in successfully, only this repository is out of reach, and the row then says `denied`.
5. »Kopieren«: copies again, the button reads »Kopiert« for 1.8 s (as in `commandline.ts`).
6. »Browser erneut öffnen«: `OpenLoginPage(host)`.
7. »Abbrechen«, Esc, or a second `signIn`: `p.cancel()` in the dialog's `close` listener, as `cancelCommand` does. With the second place that needs "work while the dialog is open", the pattern is still two short listeners; it does not move to `lib/dialog.ts` yet.

The three dots are CSS only and stand still under `prefers-reduced-motion`.

### The overview's behaviour (Delivery 2)

- Opened by `accounts:open` (app menu »Konten …«). States: `loading`, `ready`, `failed`. `Accounts()` on open and on `accounts:changed`.
- One row per account from the template. Tag: »Angemeldet« (delivered green), »Kein Konto«, »Abgelaufen« (both express red), set like `.channel-tag`.
- Detail line, parts joined with » · «:
  - `signedIn`: login (left out when empty), the source (»im Schlüsselbund«, »über die GitHub-CLI«, »über die Variable {name}«), »{n} Apps« (»1 App«; left out for 0).
  - `none`: »{n} Apps warten auf eine Anmeldung« / »1 App wartet auf eine Anmeldung« (mockup); with `waiting` 0: »Kein privates Repository auf der Liste«.
  - `expired`: login, »Token seit {3. Nov.} ungültig« (`Intl.DateTimeFormat("de", {day: "numeric", month: "short"})`); without a date »Token ungültig«.
- Button: `none` → »Anmelden …« (class `ink`); `expired` with a Keychain token → »Erneuern …«; `signedIn` from the Keychain → »Abmelden«. A borrowed account has no button; `.account-hint` shows »Abmelden mit `gh auth logout`« or »Kommt aus einer Variable«.
- »Anmelden …« and »Erneuern …« call `signIn({host})` without a repository. The sign-in dialog replaces the overview on screen (the overview is closed first, so two modal dialogs never stack) and the overview opens again when `signIn` resolves, whatever the answer.
- »Abmelden«: no confirmation; it is undone by signing in again and removes nothing but the token. `Logout(host)`, then the row shows what applies now.
- Before Delivery 2 there is no overview; »Erneuern …« in a row opens the token dialog, which replaces the Keychain item.

### CSS (`styles/accounts.css`)

Only tokens that exist (`--stock`, `--cut`, `--ink-2`, `--express`, `--delivered`, `--radius`, `--mono`, the steps).

- `.problem` becomes a row with the button at the end: `.problem:has(.problem-action:not([hidden])) { align-items: center; padding-block: 0.5rem; }`, `.problem-action { margin-inline-start: auto; flex: none; }`. These rules live in `accounts.css`, not `parcel.css`.
- `.steps`: the boxed two-step list of the mockup, numbers from a counter, a dashed rule between the steps, the button at the end of step 1.
- `.code-box`: dashed border, the code in the mono face with wide tracking at the size of a tracking number, »Kopieren« beside it.
- `.accounts-list`: boxed, dashed rules between rows, the host in mono.
- The three dialogs are wider than the default: `inline-size: min(34rem, calc(100vw - 2rem))`.
- At the window's minimum width (520 px) the problem line's button wraps under the text.

`DESIGN.md` gets a short entry for the step list, the code box and the account tags (Delivery 2).

### Wording rules

- The account is always »auf diesem Mac«.
- No sentence says the *token* can only read releases. On Forgejo the token carries »repository: Lesen« and the restriction to releases comes from the account's rights; on GitHub the scope `repo` is far broader than what Lieferling uses. The dialogs say what Lieferling *does* (»deine Releases zu lesen«) and what it *needs*, not what the token is limited to.
- GitHub's own consent page will say that Lieferling gets full control of private repositories. The code dialog's intro is taken from the mockup as it is; whether it should add a sentence about that is an open question below.

## Command line (Delivery 2)

```
lieferling login [<host>] [--repo <repo>] [--token]   sign this computer in (GitHub without a host)
lieferling logout [<host>]                            remove the token Lieferling stored
```

- `login` with `account.Method(host) == "device"` and no `--token`: prints `Open https://github.com/login/device and enter the code WDJB-MJHT`, tries to open the browser on macOS (`open`), waits, and on success prints `Signed in to github.com as pklaschka.` Ctrl-C cancels (the context from `signal.NotifyContext`).
- Otherwise: prints the token page and the scope to choose, then reads the token: from a terminal without echo (`golang.org/x/term`, already in `go.sum`, becomes a direct dependency), from a pipe as the first line of stdin (`echo "$TOKEN" | lieferling login codeberg.org`). The token is never an argument.
- `--repo` checks against that repository's releases, like the dialog. Without it the token is only tried.
- When a variable or `gh` already provides a token, `login` says so first (`github.com already works through the GitHub CLI (pklaschka).`) and goes on only for a Keychain sign-in the user asked for explicitly with `--token` or by confirming on a terminal.
- `logout`: `Signed out of codeberg.org.`, or `No token stored for codeberg.org.`; if a variable or `gh` still provides one, a second line says so.
- Exit codes as usual: 2 for usage, 1 for failure. `--repo` and `--token` join `only` and `valueFlags` (`repo`).
- Two branches in `run`, functions `login` and `logout` in a new `cmd/lieferling/accounts.go`. Help text, the usage line and the package comment replace the `security add-generic-password` lines with `lieferling login`.

README (Delivery 2): the chapter "Private repositories" starts with signing in from the app and `lieferling login`, then the precedence list in its new order, then the manual Keychain commands as a fallback. A short section "Distributing an app that is not open source" describes the Forgejo way: a team with read access to releases only, a `lieferling://` link, sign in, install. New screenshots of the problem line and the dialogs.

## Tests (`go test ./internal/... ./cmd/...`)

`internal/forge`:

- `statusError`: the table above, row by row, including the rate-limit 403 staying a plain error, and `errors.Is(err, ErrNotFound)` for the 404 kinds.
- `Lookup`: precedence with `t.Setenv` and a fake `security`/`gh` (package variables): variable over Keychain over `gh`; the legacy item; the source and name returned.
- `Store`: the stdin line for a host and for GitHub; no token in the arguments; refusal of a token with a space, a quote or a newline; failure when the read-back differs. `Forget`: both GitHub items, the repeat, "not found" is no error.
- `Client.Token` caches; `Forget` makes the next call look again.

`internal/account`, with `httptest.NewTLSServer` and `srv.Client()` (the pattern of `TestForgejo`) for Forgejo, `httptest.NewServer` and `GitHubAPI`/`GitHubWeb` for GitHub:

- `Check`, Forgejo: 200 with releases; 200 with `[]`; 401; 403; 404 then `/user` 200 (denied, login kept); 404 then `/user` 401 (expired); 404 then `/user` 403 (denied, no login); 200 then `/user` 403 (ok, no login); 404 on a server without `/api/v1/version` (`ErrNoForge`). The handler asserts that **no** request goes to `/api/v1/repos/<owner>/<name>` without `/releases`, and that the token only goes to the host.
- `Check`, GitHub: 200, 401, 404, 403 with and without `X-RateLimit-Remaining: 0`.
- `RequestCode`: form fields and `Accept`; a `verification_uri` on another host is refused.
- `WaitForToken`, with `Sleep` replaced by a recorder: pending, pending, token (two waits of the interval); `slow_down` with and without `interval` in the answer (the next wait is longer); `expired_token`; `access_denied`; `device_flow_disabled`; a network error between two polls; local expiry without an answer from the server; a cancelled context returns at once.
- `Method`: empty client ID gives `token` for GitHub; a set one gives `device`; other hosts always `token`.

`internal/store`:

- `status` sets `Access`, `Host` and `TokenSource` for each kind; `Error` keeps a text.
- `List` writes `InvalidSince` once and not again.
- Icon: the tree answers 403 → `icon.ErrNone`, cached with `NoAccess`, not asked again within a week; `resetAccess` removes it. `TestIconFromRepository` gains this case; the Forgejo case uses a server where the repository answers 200 and `git/trees` 403.
- `SignIn`: a good token is stored (fake `security`), the cache forgets, the state records the login; a bad one is not stored; a set variable refuses. `SignOut` removes and reports what applies afterwards.
- `Accounts`: hosts from the list, from the state and GitHub; counts; `expired` from the record.

`cmd/lieferling`: `login` reading the token from a pipe, `logout`, the usage errors, the misplaced flags.

Frontend: `npm run build` (`tsc`), regenerated bindings, screenshots against the four mockups in light and dark and at 520 px.

## Hand checks on a Mac

Nothing below can run on the Linux CI.

Delivery 1:

1. **`security -i`.** After `Store`, `ps` during the call shows no token; the item exists with the right service and account; a second `Store` updates it (`-U`); a wrong line makes the read-back fail. Check that reading the item from the app, from the command line, and after updating Lieferling never prompts.
2. **Codeberg, private repository.** Add it without an account: the strip offers »Anmelden …«. Create a token with only »repository: Lesen«, paste, »Prüfen und sichern«: the dialog closes, the add goes through. Confirm the two labels on the server's page read as the dialog says (»repository«, »Lesen«), in German and English.
3. **A token without the scope,** a mistyped token, a token of an account without access: the three sentences.
4. **Release-only access** on a Forgejo server (an organization team with read on releases and nothing else): the token check passes, the list shows the release, the install works, the icon request is refused silently and the icon appears after installing. Note what the server answers on `git/trees` and on the download. Repeat on a Gitea server if one is at hand. This is the check the issue asks for before building on it.
5. **An invalid token on Forgejo:** which status do `/api/v1/repos/…/releases` and `/api/v1/version` give? (Decides nothing in the code, but confirms the 401 row of the table.)
6. **A row that fails,** then »Anmelden …«: the row reloads by itself. A `lieferling://install/…` link to a private repository: after signing in, the add and the install run without another click.
7. **GitHub with the client ID empty:** the token dialog, the prepared fine-grained token page (do the URL parameters still work?), a private repository installs.
8. **A user with `gh` logged in** sees no sign-in anywhere; with `gh` logged in to an account without access, »Anderes Konto …« leads to a working sign-in.
9. Keyboard only and VoiceOver through the token dialog; the problem line at 520 px.

Delivery 2 (the device flow checks need the client ID):

10. **The device flow** against GitHub: the code is in the clipboard, the browser opens, confirming closes the dialog within one interval. Then: cancel while waiting; refuse in the browser; let a code expire (15 minutes); »Browser erneut öffnen«; switch the network off for a minute while waiting.
11. **An organization with SAML single sign-on or OAuth app restrictions:** the row says `denied`, not a raw 403.
12. **The overview:** each of the three source kinds, »Abmelden« with and without `gh` behind it, »Erneuern …« after revoking a token on the server, the date. The menu entry with the window closed.
13. `lieferling login` on a terminal (no echo), through a pipe, with the device flow; `logout`.

## Order of work

**Delivery 1**, branch from `main`, PR `feat: sign in where a private repository fails (#28, Lieferung 1)`:

1. `forge`: `Token`, `Lookup`, the new order, `Store`, `Forget`, the client's cache, `AccessError`, `statusError`, tests. Fix `TestForgejo`. (Day 1)
2. `state.Account`; `store`: the `Status` fields, `InvalidSince` in `List`, the icon change, `accounts.go` with `AccessFor`, `SignIn`, `resetAccess`; `account.Check`, `Whoami`, `Method`, `TokenPage`; tests. (Day 2)
3. `accounts.go` in the app (`AccessFor`, `SubmitToken`, `OpenLoginPage`, `Accounts`), `translate.go`, bindings. (Day 3)
4. Window: `signin.ts`, the hooks, markup, `accounts.css`. Hand checks 1 to 9. (Day 3 to 4)

**Delivery 2**, branch from Delivery 1, PR `feat: GitHub sign-in, accounts overview, login and logout commands (#28, Lieferung 2)`:

1. `account/device.go` with tests; `StartLogin`, `AwaitLogin`, `Logout`. (Day 1)
2. The code dialog; `signIn` chooses by method. (Day 2)
3. `store.Accounts` in full, `SignOut`, the overview, the menu entry. (Day 3)
4. Command line, README, `DESIGN.md`, screenshots, hand checks. (Day 4)

The client ID arrives as its own commit whenever the owner has registered the app: `fix: set the GitHub client ID`, plus hand check 10.

If time runs short, cut in this order: the `InvalidSince` date (show »Token ungültig«), the `NoAccess` week (a day is fine), `--repo` on the command line. Do not cut the read-back in `Store`, the releases-only check, or the rule that a failed token is not stored.

## Delivery 3: discovering own repositories

Outline:

- `account.Client.Repositories(ctx, host, token) ([]Candidate, error)`.
  - GitHub: one GraphQL query per hundred repositories (`viewer.repositories(first: 100, affiliations: [OWNER, COLLABORATOR, ORGANIZATION_MEMBER], orderBy: PUSHED_AT)` with `latestRelease { releaseAssets(first: 30) { nodes { name } } }`), at most three pages. REST would cost one request per repository.
  - Forgejo, Gitea: `GET /api/v1/user/repos?limit=50`, keep those with `release_counter > 0`, then one releases request each, six at a time.
- `store.Discover(ctx, host)` keeps the candidates whose newest release has something `pick.Asset` would install here, and returns `PlanImport(catalog.Catalog{Name: "Deine Repositories bei GitHub", Apps: …})`.
- `AppService.DiscoverRepos(ctx, host) (*store.ImportPlan, error)`; the window passes the plan to the existing `importPlan` (exported from `catalog.ts`). Entry point: a line »Eigene Repositories durchsehen …« in the »Katalog« menu, shown when an account exists. Nothing is installed; the user ticks.

**Is it worth doing now? No, not as part of this push.** Reasons:

- `PRODUCT.md` describes one person with a handful of apps. Adding five repositories by name takes a minute, once, and the list then syncs to every Mac. Catalogs already cover "many at once".
- On Forgejo and Gitea, `/user/repos` needs `read:user` on top of `read:repository`. That is a second box to tick in the token dialog for every user, for a feature few will use, and it weakens "Lieferling needs one right".
- It adds a GraphQL client for one call.
- Nothing in Deliveries 1 and 2 has to change for it later: it needs a token (`Forge.Token`), the pick list and `PlanImport`, all of which exist.

Recommendation: ship 1 and 2, use them for a while, and open Delivery 3 as its own issue if the wish is still there. If the owner wants it now regardless, do GitHub only first (one day): the scope `repo` already covers it and no dialog changes.

## Answers to the issue's open questions

- **GitHub: which sign-in?** Decided: OAuth App, device flow, scope `repo`; the token dialog while no client ID is set.
- **Overview in the app menu or the title bar?** App menu (»Lieferling → Konten …«), next to the command line item. It is the exception, not the way in; the title bar stays as it is.
- **Mark a `gh` token as borrowed?** Yes, by naming the source (»über die GitHub-CLI«) and offering no »Abmelden« for it.
- **A README section on distributing a closed app?** Yes, short, in Delivery 2.

## Consequences

- Start-up gets faster by two subprocess calls; the first list pays them.
- For a user with both a Keychain item and a `gh` login, the Keychain item now wins. The release notes say so.
- A token is checked before it is stored, so a sign-in costs two or three requests. A failed add or install costs one more (`AccessFor`).
- `state.json` gains `accounts`. An older Lieferling on the same Mac drops the field when it rewrites the file; the only loss is the name and the date in the overview.
- The scope `repo` gives Lieferling's token far more than Lieferling uses. It lives in the login Keychain, readable by `/usr/bin/security` and so by any process of the user, exactly as a `gh` token is. This is the trade the owner chose for one-click sign-in.
- Lieferling contacts `github.com` (not only `api.github.com`) during a GitHub sign-in.
- The window's sentences for access problems are composed in `signin.ts`, the ones for failed sign-ins in `accounts.go`. Two places, as with the customs wording.
- On Windows and Linux `Store` returns `ErrNoKeychain`; signing in from the app is a macOS feature until a credential store exists there. Variables keep working everywhere.
- Servers reached over plain http or under a sub-path remain unsupported, as before.

## Open points

1. **The precedence swap** (Keychain before `gh`). The issue says the order stays. Recommendation: swap, for the reason under "Decision" 3. If the owner wants the old order, »Anderes Konto …« must be hidden while `gh` provides the token; that is the only other change.
2. **»Abmelden« for a borrowed account.** The mockup shows the button next to a `gh` account. Recommendation: no button, a note instead.
3. **A sentence about the scope `repo` in the code dialog,** such as »GitHub zeigt dabei mehr Rechte an, als Lieferling nutzt: Lieferling liest nur Releases.« Recommendation: add it under the code box; GitHub's consent page will otherwise contradict the dialog.
4. **`read:user` on Forgejo and Gitea.** Without it the overview shows no account name. Recommendation: do not ask for it; show the host alone.
5. **Step 1's note in the token dialog** differs from the mockup because the page cannot be prefilled. If hand check 2 shows that Forgejo (unlike Gitea) can, the mockup's sentence comes back for Forgejo.
6. **Delivery 3:** wait, as recommended above?

## What could not be verified here

- Everything about Forgejo itself: the token page, its labels, the scope names, the status codes for an invalid token, a missing scope and release-only access. The statements come from Gitea's current source and the shared history of the two; hand checks 2 to 5 settle them and come before the code is called done.
- Release-only access end to end on either server, including what the download route answers.
- GitHub's device flow answers, the 403 variants, and the fine-grained token URL parameters: from knowledge of the API, not from a run. Hand checks 7, 10 and 11.
- `security -i`: that it reads the command from a pipe, takes `-w` with a value there, and how it reports a failed line. Hand check 1 comes first in Delivery 1 for that reason; the fallback, if it does not work, is a purego call to `SecItemAdd`, and passing the token as an argument stays ruled out.
- That the Wails binding's `cancel()` cancels the Go context of `AwaitLogin` the way it does for `InstallCommandLine` (same mechanism, not re-tested), and that `app.Browser.OpenURL` and the frontend `Clipboard.SetText` behave in a modal dialog as they do elsewhere.
