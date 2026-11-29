# ADR 0005: Delivery note and shipment history (#29)

- **Status:** Proposed
- **Date:** 2026-11-29
- **Decider:** Zuri

## Context

Issue #29: a row with an update shows a collapsible line »Lieferschein · N Releases seit 1.4.0« with the release notes of everything between the installed and the newest version; after an update the line becomes »Geliefert · 1.6.2 heute um 10:42 [Neu]« and shows what arrived plus the »Sendungsverlauf« of this Mac. The mockups `29-1` to `29-4` fix the look. ADR 0001 prepared the seams (`rowSection`, `store/notes.go`, `store.record`) and left one question open: how untrusted Markdown reaches the DOM of a web view that can call `Install`.

What the code gives us today:

- `forge.Release` has `PublishedAt` and `HTMLURL`, no `Body`. Both clients fetch one page (`per_page=30`), and `store.statusOf` already has that page in hand for every app.
- `state.State` has `Apps` and `Held`; `store.record` is the only writer of an installation. `state.Delete` runs on `remove`.
- `AppService.OpenURL` opens only `https` links to `github.com` or to the host of an app on the list.
- Notifications exist: `updateChecker.check` in `main.go` sends »Update verfügbar« with `Name Latest`.
- `go.mod` has no Markdown library. The page has no Content-Security-Policy.
- #28 (accounts) is being built in parallel and touches `forge` (tokens, errors), `service.go`, `translate.go`, the problem line in `#row` and new dialogs.

Measured for this ADR (Go 1.27.0, `-ldflags "-s -w"`, linux/amd64): `github.com/yuin/goldmark v1.8.7` has no dependencies of its own and adds about 1.0 MB to a binary that parses and walks the tree. A scratch run confirmed that its tree keeps raw HTML as separate `HTMLBlock`/`RawHTML` nodes (so they can be skipped while the Markdown between `<details>` tags survives), that an image is an `Image` node with its alt text as children, and that `Linkify` turns bare URLs into `AutoLink` nodes.

## Decision

1. **No HTML string crosses the Wails boundary.** Go parses the Markdown with goldmark and sends a small tree of typed nodes; the frontend builds DOM nodes from a fixed `switch` with `createElement` and `textContent`. No sanitizer, no `innerHTML`, no `bluemonday`.
2. **One new dependency:** `github.com/yuin/goldmark`, imported only by `internal/notes`. The frontend gains none.
3. **Inline, as in the mockups:** a `<details data-section="notes">` in the row, loaded on first open.
4. **History lives in `state.json`** per repository, newest last, at most 20 entries, seeded in memory from `Apps` on load.
5. **»Geliefert« is derived, not remembered:** a row is in that mode when its newest history entry is younger than the window's start. Nothing extra is stored, an install from the command line shows up too, and it ends with the next app start by construction.
6. **Two stacked PRs:** core and command line, then the window.

### Options considered for the HTML question

| | A: goldmark → HTML → bluemonday → `innerHTML` | **B: goldmark → node tree → DOM built in TS** | C: own Markdown subset parser | D: Markdown library in the frontend |
|---|---|---|---|---|
| New dependencies | goldmark, bluemonday (+ douceur, gorilla/css) | goldmark | none | a runtime dep (ruled out) |
| What must be right for safety | the allowlist, and that WebKit parses the string the way the sanitizer did (mutation XSS) | a `switch` over 12 node types that never sets an attribute except a checked `href` | our own parser | the library and a sanitizer |
| Markdown fidelity | full | full for the allowed elements | poor | full |
| Code | ~30 lines Go, 1 line TS | ~120 lines Go, ~40 lines TS | ~300 lines Go | n/a |

B wins: the dangerous step (text becoming markup) does not exist, so there is nothing to keep in sync with the browser's parser, and it costs one dependency instead of four. The price is a renderer of our own for the handful of elements the issue allows anyway.

### Open questions of the issue, decided (Zuri may overrule)

| Question | Decision |
|---|---|
| Inline or dialog? | Inline. It matches the mockups and the customs note; the box scrolls on its own beyond `min(24rem, 60vh)`. |
| »Zuletzt geliefert« in the menu for apps without an update? | Not in this issue. The data is there (`lieferling history`, `AppService.DeliveryNote`); a menu entry is a small follow-up once the inline line has been lived with. |
| Read `CHANGELOG.md` when a release body is empty? | No. Mapping file sections to versions is guesswork; the empty state links to the forge instead. |
| Keep »Achtung« updates out of »Alle aktualisieren«? | No, only mark them. The guess is a heuristic, and a silent exception would make the button unpredictable. |
| Trim auto-generated notes? | Drop the paragraph »**Full Changelog**: …« and HTML comments; shorten a bare link to a pull request or issue of the same repository to `#123`. Everything else stays (»What's Changed«, »New Contributors«). A body that is empty after that counts as no notes. |
| Links in notes | Kept as links only when `https` and on the repository's own web host (what `OpenURL` would open anyway); otherwise the link text stays as plain text. |
| Notification | Exists, so it is in scope (PR 2): with exactly one update the body gets the first line of its notes. |

## Core (PR 1)

### `internal/forge`

`Body string \`json:"body"\`` on `Release`; the same field on `giteaRelease`, copied in `release()`. Nothing else (keeps clear of #28).

### `internal/notes` (new; the only importer of goldmark)

```go
// Node is one element of rendered notes. T is one of:
// blocks  "p" "h" "ul" "ol" "li" "pre"
// inlines "text" "strong" "em" "code" "a" "br"
type Node struct {
    T    string `json:"t"`
    Text string `json:"text,omitempty"` // text, code, pre
    Href string `json:"href,omitempty"` // a
    Kids []Node `json:"kids,omitempty"`
}

type Release struct {
    Version     string `json:"version"`
    Tag         string `json:"tag"`
    PublishedAt string `json:"publishedAt"` // RFC 3339 or ""
    URL         string `json:"url"`
    Prerelease  bool   `json:"prerelease"`
    Breaking    bool   `json:"breaking"`
    Body        []Node `json:"body"` // empty: no notes
    Cut         bool   `json:"cut"`  // the body was longer than the limit
}

// Between returns the releases newer than from and not newer than to, newest
// first, as the channel sees them (drafts never; pre-releases only in the
// prerelease channel, except the release to itself).
func Between(releases []forge.Release, from, to, channel string) []forge.Release
// Breaking guesses whether rel breaks something for a user coming from prev.
func Breaking(prev string, rel forge.Release) bool
// Render parses a release body. repo decides which links survive.
func Render(body string, repo forge.Repo) (nodes []Node, cut bool)
// Text prints nodes as plain text for the command line; Teaser is the first
// line of prose (first paragraph or list item, headings skipped, 120 runes).
func Text(nodes []Node) string
func Teaser(nodes []Node) string
// Describe is Between + Breaking + Render for store.Notes.
func Describe(releases []forge.Release, from, to, channel string, repo forge.Repo) []Release
```

Rules:

- **`Between`:** with two semantic versions, compare with `pick.Newer`. If either is not one, fall back to the list's order: from the position of `to` up to, not including, the position of `from`; if `from` is not on the page, only `to`. `from == ""` gives only `to`. Only the page of 30 is known; older gaps are simply not counted (see Consequences).
- **`Breaking`:** true when the major version is higher than `prev`'s (both valid semver; `0.x` minors do not count), or the body contains the word `BREAKING` in capitals, or a line starts (after list markers) with a Conventional Commit header ending in `!:` (`^\w+(\([^)]*\))?!:`). `prev` is the next older release in the range, `from` for the oldest.
- **`Render`:** cut the body at the last line break before 32 KiB (`cut = true`); goldmark with `Linkify`, `Strikethrough`, `TaskList`, no `WithUnsafe`. Walk the tree: `Heading` of any level → `h`; `Paragraph`/`TextBlock` → `p`; lists → `ul`/`ol`/`li`; code blocks → `pre`; `CodeSpan` → `code`; `Emphasis` level 1/2 → `em`/`strong`; hard break → `br`; `Link`/`AutoLink` → `a` or its children (link rule above); `Image` → its alt text; `HTMLBlock`, `RawHTML`, `ThematicBreak` → nothing; anything unknown (blockquote, strikethrough, task box) → its children in place. Nesting deeper than 6 is flattened. Adjacent text nodes are merged.

### `internal/state`

```go
// Delivery is one version this computer received.
type Delivery struct {
    Version string    `json:"version"`
    Tag     string    `json:"tag"`
    At      time.Time `json:"at"`
}
// in State:
History map[string][]Delivery `json:"history,omitempty"` // oldest first, at most 20

func (s *State) Deliver(repo string, d Delivery) // no-op when the newest entry has the same tag
func (s *State) HistoryOf(repo string) []Delivery // newest first, a copy
```

- **Migration:** `Load` seeds, in memory, `History[repo] = [{Version, Tag, InstalledAt}]` for every entry of `Apps` without history. It is written with the next `Save`; no version field, no migration step, idempotent. Older Lieferling versions ignore the unknown key but drop it when they save, which only loses history.
- `store.record` calls `st.Deliver(app.Repo, …)` next to `st.Set` (one line). Reinstalling the same version adds nothing. `state.Delete` also deletes the history: the app left this Mac.

### `internal/store`

New file `notes.go`; `list.go` gets four fields and two calls.

```go
// in Status
ReleasesBehind int    `json:"releasesBehind"` // releases between installed and latest, 0 without update
Breaking       bool   `json:"breaking"`       // one of them looks breaking
DeliveredAt    string `json:"deliveredAt"`    // RFC 3339: when the installed version arrived here; "" if not by Lieferling
Previous       string `json:"previous"`       // the version it replaced, "" for a first install

type Delivery struct {
    Version string `json:"version"`
    Tag     string `json:"tag"`
    From    string `json:"from"`  // RFC 3339
    Until   string `json:"until"` // "" for the installed version
}

type Notes struct {
    Repo     string          `json:"repo"`
    From     string          `json:"from"` // exclusive; "" when there was nothing before
    To       string          `json:"to"`
    Releases []notes.Release `json:"releases"` // newest first
    URL      string          `json:"url"`      // the release's page for one release, else <repo>/releases
    History  []Delivery      `json:"history"`  // newest first, as History returns it
}

// Notes describes the releases after from up to to. With both empty it picks:
// installed → latest when there is an update, else previous → installed,
// else the latest release alone.
func (s *Store) Notes(ctx context.Context, repo, from, to string) (Notes, error)
func (s *Store) History(repo string) ([]Delivery, error)
```

- `statusOf`, after `UpdateAvailable` is set: `out.ReleasesBehind, out.Breaking = behind(releases, out)` (in `notes.go`; uses `notes.Between` and `notes.Breaking`, no rendering, no extra request).
- `status`: `out.DeliveredAt, out.Previous = delivered(st, a.Repo)` (in `notes.go`), from the two newest history entries.
- `Notes` fetches the releases again (one request per opened note; no cache in the core). When `to` is older than `from` (a downgrade through #31) the range is `to` alone.

### Command line

- `lieferling notes <repo>`: header `feldspur 1.4.0 -> 1.6.2 (3 releases)`, then per release `1.6.0  2026-11-02  (looks breaking)` and `notes.Text` indented by two spaces; `(no notes)` for an empty body; last line the URL.
- `lieferling history [<repo>]`: a table `REPO VERSION FROM UNTIL` (dates as `2006-01-02`, `now` for the installed version); without a repository, every app on the list that has history.
- Both go into `commands.go`/`main.go` (`usage`, the `switch`) and the README's command list. English output, exit code 2 on a usage error as elsewhere.

## Window (PR 2)

### `service.go`, `main.go`

- `func (s *AppService) DeliveryNote(ctx context.Context, repo, from, to string) (store.Notes, error)`: `store.Notes`, errors through `translate`. No new event.
- `updateChecker.check`: when exactly one update is announced, call `store.Notes(ctx, repo, "", "")` and, if the newest release has a teaser, send the body `Name Latest` + `\n` + teaser. Any error keeps today's body.

### Markup, files

`frontend/index.html`: one block in `#row`, placed **after** the customs `<details>` (away from the problem line #28 edits) and moved above it with `order` in `notes.css`; templates `#notes-release` and `#notes-stop` next to `#customs-line`.

```html
<details class="notes" data-section="notes" hidden>
  <summary>
    <span class="notes-label"></span>   <!-- Lieferschein | Geliefert -->
    <span class="notes-summary"></span> <!-- 3 Releases seit 1.4.0 | 1.6.2 heute um 10:42 -->
    <span class="notes-tag" hidden></span> <!-- Achtung (data-tone="stop") | Neu (data-tone="done") -->
    <svg class="icon chevron" aria-hidden="true"><use href="#i-chevron"/></svg>
  </summary>
  <div class="notes-box">
    <p class="notes-status" role="status"></p>      <!-- loading, empty, error -->
    <button type="button" class="text-button notes-retry" hidden>Erneut versuchen</button>
    <ol class="notes-releases" tabindex="0"></ol>   <!-- scrolls; li: version, date, tag | body -->
    <p class="notes-history" hidden><span class="notes-label">Sendungsverlauf</span> …</p>
    <p class="notes-foot"><span class="notes-source"></span> <a class="notes-link"></a></p>
  </div>
</details>
```

New: `features/notes.ts` (`setupNotes()`, called in `main.ts` after `setupCustoms()`), `styles/notes.css` (imported after `customs.css`). `backend.ts` re-exports `Notes`, `Delivery` and the `notes` models. `notes.css` carries its own label, tag and box rules instead of editing `customs.css`; folding both into shared classes is a later `refactor:` once #28 and #29 are in.

### Behaviour (`features/notes.ts`)

- `fill` (runs on every list refresh, must not rebuild an open note):
  - `delivered = app.previous && Date.parse(app.deliveredAt) >= sessionStart - (app.self ? 120_000 : 0)`. `sessionStart` is `Date.now()` at module load; the two minutes of grace let Lieferling show its own delivery after it relaunched.
  - mode `pending` when `app.updateAvailable` (wins over `delivered`): label »Lieferschein«, summary `plural(n, "Release", "Releases") + " seit " + installed`, tag »Achtung« when `app.breaking`; range `installed → latest`.
  - mode `delivered`: label »Geliefert«, summary `1.6.2 heute um 10:42` (`Intl.DateTimeFormat("de")`; »gestern«/date when not today), tag »Neu«; range `previous → installed`.
  - otherwise `hidden`. The line is never opened automatically.
  - key = `repo|from|to`. A changed key drops the cached result and, if the note is open, loads again.
- `setup`: a `toggle` listener per element; on open without a result for the key, load.
- States, as `data-state` on the `<details>`:

  | State | Shown |
  |---|---|
  | `idle` | summary only |
  | `loading` | »Lieferschein wird geladen …«, box `aria-busy="true"` |
  | `ready` | releases newest first: version (mono), date (`12. Nov. 2026`), »Achtung« tag per release, body; »… gekürzt« under a body with `cut`; a release without body shows »Keine Notizen.« in `--ink-2`; in mode `delivered` the line »Sendungsverlauf« with the newest five entries (`1.6.2 seit heute`, `1.4.0 3. Okt. bis heute`) |
  | `empty` | every body empty: »Zu diesen Releases gibt es keine Notizen.« and the link, on one line (mockup `29-4`) |
  | `error` | »Die Release-Notizen ließen sich nicht laden.« + `errorText(err)`, button »Erneut versuchen« |

  Footer in `ready`: »Aus den Release-Notizen von `<repo>`« and »Auf `<forge>` ansehen« (`notes.url`, through `OpenURL`). A late answer for an old key is dropped.
- Building the body: `function build(n: Node): globalThis.Node` with one `case` per `t`; `h` becomes `<p class="notes-h">` (no real headings, they would flood the outline of a list row); `a` gets `href` and opens through one delegated `click` listener on the box that calls `AppService.OpenURL` and `preventDefault()`; an unknown `t` renders its children. No other attribute is ever set from data.

### Accessibility and layout

- Native `<details>/<summary>`: Enter and Space toggle, the tag text is part of the accessible name (»Lieferschein, 3 Releases seit 1.4.0, Achtung«). Focus stays on the summary; `role="status"` announces loading, empty and error.
- The release list has `max-block-size: min(24rem, 60vh); overflow-y: auto`, `tabindex="0"`, `role="group"` and `aria-label="Release-Notizen"` so the keyboard can scroll it in WebKit; the footer stays outside the scroller. `pre` scrolls sideways on its own; long words use `overflow-wrap: anywhere`.
- Release rows: grid `minmax(7rem, 10rem) minmax(0, 1fr)`; below 640px (the breakpoint of `responsive.css`, rule kept in `notes.css`) one column, version and date on one line above the body; the history wraps.
- Motion: only the chevron's `rotate`, inside `prefers-reduced-motion: no-preference`; no height animation.
- Colour through tokens only (`--well`, `--cut`, `--ink-2`, `--express`, `--delivered`), so dark mode (mockup `29-2-…-dunkel`) needs no extra rule. »Achtung« is text plus colour, never colour alone.

## Tests

`go test ./internal/... ./cmd/...`:

- `forge`: `Body` arrives from GitHub and from Gitea JSON.
- `notes`: `Between` (semver range, pre-releases per channel, non-semver tags by position, `from` off the page, downgrade); `Breaking` (major jump, `BREAKING CHANGE`, `feat!:`, `feat(ui)!:`, not for »breaking news« in lower case, not for `0.3 → 0.4`); `Render` golden cases: generated GitHub notes (comment gone, »Full Changelog« gone, PR link → `#12`), `<script>` and `<img onerror>` leave no node, `[x](javascript:…)` and a foreign host become text, image → alt text, `<details>` keeps its Markdown, nested lists, 40 KiB body → `cut`; a check that every `T` in any output is in the allowlist; `Text` and `Teaser`.
- `state`: `Deliver` appends, skips the same tag, caps at 20; `Load` seeds from `Apps`; `Delete` clears; round trip through `Save`.
- `store`: after install and update, `History` has two entries with `Until`; `Status` carries `ReleasesBehind`, `Breaking`, `DeliveredAt`, `Previous`; `Notes` with empty range picks pending, then delivered.
- `cmd`: `notes` and `history` output, usage errors.

By hand on a Mac (PR 2): the five states (offline for `error`), a refresh while a note is open, update with the note open (turns into »Geliefert«), »Alle aktualisieren«, Lieferling updating itself, keyboard only, VoiceOver reading the summary, 520px window, dark mode, a release with very long notes, the notification with one and with two updates. `npm run build` (tsc) must pass.

## PR split

1. **`feat: release notes and delivery history on the command line (#29, Lieferung 1)`**: forge `Body`, `internal/notes`, state history, `store/notes.go`, the `Status` fields, both commands, README, `go.mod`. Ships alone: the command line gains two commands, the window is unchanged (bindings are generated at build time).
2. **`feat: delivery note under each parcel (#29, Lieferung 2)`**, stacked on 1: `DeliveryNote`, the notification, `features/notes.ts`, `styles/notes.css`, markup, README screenshot. Closes #29.

Shared files touched, each by a few lines: `forge.go`, `gitea.go`, `state.go`, `install.go` (one line in `record`), `list.go`, `cmd/lieferling/{main,commands}.go`, `service.go`, `main.go`, `index.html`, `main.ts`, `backend.ts`, `styles/index.css`. Everything else is new files.

## Consequences

- The count is taken from the newest 30 releases. An app more than 30 releases behind shows »30 Releases seit …«; the footer link leads to the full list. Paging is not worth a second request per app in `List`.
- History starts with the version installed when this ships; earlier versions are unknown.
- »Achtung« is a guess in both directions and worded as a hint, never as a block.
- Blockquotes, tables, strikethrough and raw HTML lose their formatting (text stays, except inside raw HTML blocks). Widening the allowlist later means one node type in Go and one `case` in TS.
- Opening a note costs one extra releases request; with #28's tokens that is negligible, without a token it counts against GitHub's 60 per hour.
- A CSP for the page would be a sensible second line of defence but is its own change (the Wails runtime needs checking) and not part of #29.

## Open points

- Whether »Geliefert« should open by itself after an update (mockup `29-3` shows it open; decided: no, the »Neu« tag invites).
- A menu entry »Zuletzt geliefert« and `--json` for `notes`/`history`: follow-ups if wanted.
- Not verified here: goldmark's size cost on darwin/arm64 (measured on linux/amd64 only), and the notification's line break in the body on macOS.
