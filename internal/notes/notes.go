// Package notes turns release notes into something both the window and the
// command line can show: it picks the releases between two versions, guesses
// whether one of them breaks something, and parses their Markdown into a
// small tree of typed nodes.
//
// Release notes are written by whoever publishes a release, so they are
// untrusted. No HTML leaves this package: the window builds its elements
// from the node types listed at Node, and sets no attribute but a checked
// link. Raw HTML in the Markdown is dropped, images become their alt text.
package notes

import (
	"regexp"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"github.com/pklaschka/lieferling/internal/forge"
	"github.com/pklaschka/lieferling/internal/pick"
)

// Node is one element of rendered notes. T is one of:
//
//	blocks   "p" "h" "ul" "ol" "li" "pre"
//	inlines  "text" "strong" "em" "code" "a" "br"
//
// Text carries the text of "text", "code" and "pre"; Href the target of
// "a" (always https on the repository's own web host).
type Node struct {
	T    string `json:"t"`
	Text string `json:"text,omitempty"`
	Href string `json:"href,omitempty"`
	Kids []Node `json:"kids,omitempty"`
}

// Types lists every value Node.T can take.
var Types = []string{"p", "h", "ul", "ol", "li", "pre", "text", "strong", "em", "code", "a", "br"}

// Release is one release with its rendered notes.
type Release struct {
	Version     string `json:"version"`
	Tag         string `json:"tag"`
	PublishedAt string `json:"publishedAt"` // RFC 3339, "" when the forge gives none
	URL         string `json:"url"`
	Prerelease  bool   `json:"prerelease"`
	// Breaking is the guess that this release breaks something for someone
	// coming from the release before it.
	Breaking bool   `json:"breaking"`
	Body     []Node `json:"body"` // empty: no notes
	// Cut is set when the notes were longer than MaxBody and were shortened.
	Cut bool `json:"cut"`
}

// Between returns the releases newer than from and not newer than to,
// newest first, as the channel sees them: never drafts, pre-releases only in
// the prerelease channel (and to itself, whatever it is). With from empty,
// or when to is not newer than from (a downgrade), it is to alone. Only the
// releases given are known; forges hand out the newest 30.
func Between(releases []forge.Release, from, to, channel string) []forge.Release {
	var list []forge.Release
	toAt, fromAt := -1, -1
	for _, r := range releases {
		v := pick.Version(r.TagName)
		if r.Draft || r.Prerelease && channel != pick.Prerelease && !same(v, to) {
			continue
		}
		if toAt < 0 && same(v, to) {
			toAt = len(list)
		}
		if fromAt < 0 && same(v, from) {
			fromAt = len(list)
		}
		list = append(list, r)
	}
	if toAt < 0 {
		return nil
	}
	only := []forge.Release{list[toAt]}
	if from == "" {
		return only
	}
	vf, vt := semverOf(from), semverOf(to)
	if vf != "" && vt != "" {
		if semver.Compare(vt, vf) <= 0 {
			return only
		}
		var out []forge.Release
		for _, r := range list {
			v := semverOf(r.TagName)
			if v != "" && semver.Compare(v, vf) > 0 && semver.Compare(v, vt) <= 0 {
				out = append(out, r)
			}
		}
		return out
	}
	// no semantic versions: go by the forge's order, newest first
	if fromAt < 0 || fromAt <= toAt {
		return only
	}
	return list[toAt:fromAt]
}

func same(version, want string) bool {
	return want != "" && pick.Version(version) == pick.Version(want)
}

// semverOf is the version as golang.org/x/mod/semver reads it, or "".
func semverOf(s string) string {
	v := "v" + pick.Version(strings.TrimSpace(s))
	if semver.IsValid(v) {
		return v
	}
	return ""
}

var (
	breakingWord = regexp.MustCompile(`\bBREAKING\b`)
	// a Conventional Commit header with "!": feat!: or feat(ui)!:, at the
	// start of a line or of a list item
	bangHeader = regexp.MustCompile(`(?m)^\s*(?:[-*+]\s+|\d+[.)]\s+)?(?:\*\*)?\w+(?:\([^)\n]*\))?!:`)
)

// Breaking guesses whether rel breaks something for someone coming from
// version prev: a higher major version (0.x minor steps do not count), the
// word BREAKING in capitals, or a Conventional Commit header with "!".
func Breaking(prev string, rel forge.Release) bool {
	if a, b := semverOf(prev), semverOf(rel.TagName); a != "" && b != "" &&
		semver.Compare(semver.Major(b), semver.Major(a)) > 0 {
		return true
	}
	return breakingWord.MatchString(rel.Body) || bangHeader.MatchString(rel.Body)
}

// Describe is Between with Breaking and Render for each release.
func Describe(releases []forge.Release, from, to, channel string, repo forge.Repo) []Release {
	picked := Between(releases, from, to, channel)
	out := make([]Release, len(picked))
	for i, r := range picked {
		prev := from
		if i+1 < len(picked) {
			prev = picked[i+1].TagName
		}
		body, cut := Render(r.Body, repo)
		out[i] = Release{
			Version: pick.Version(r.TagName), Tag: r.TagName, URL: r.HTMLURL, Prerelease: r.Prerelease,
			Breaking: Breaking(prev, r), Body: body, Cut: cut,
		}
		if !r.PublishedAt.IsZero() {
			out[i].PublishedAt = r.PublishedAt.Format(time.RFC3339)
		}
	}
	return out
}

// Behind counts the releases between from and to and tells whether one of
// them looks breaking, without rendering anything.
func Behind(releases []forge.Release, from, to, channel string) (n int, breaking bool) {
	picked := Between(releases, from, to, channel)
	for i, r := range picked {
		prev := from
		if i+1 < len(picked) {
			prev = picked[i+1].TagName
		}
		breaking = breaking || Breaking(prev, r)
	}
	return len(picked), breaking
}
