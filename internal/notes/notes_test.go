package notes

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/pklaschka/lieferling/internal/forge"
	"github.com/pklaschka/lieferling/internal/pick"
)

func rel(tag string, pre bool, body string) forge.Release {
	return forge.Release{TagName: tag, Prerelease: pre, Body: body}
}

func tags(rs []forge.Release) string {
	var out []string
	for _, r := range rs {
		out = append(out, r.TagName)
	}
	return strings.Join(out, " ")
}

func TestBetween(t *testing.T) {
	list := []forge.Release{
		rel("v1.7.0-rc.1", true, ""), rel("v1.6.2", false, ""), rel("v1.6.0", false, ""),
		{TagName: "v1.5.1", Draft: true}, rel("v1.5.0", false, ""), rel("v1.4.0", false, ""), rel("v1.3.1", false, ""),
	}
	for _, c := range []struct{ from, to, channel, want string }{
		{"1.4.0", "1.6.2", pick.Stable, "v1.6.2 v1.6.0 v1.5.0"},
		{"1.4.0", "1.7.0-rc.1", pick.Prerelease, "v1.7.0-rc.1 v1.6.2 v1.6.0 v1.5.0"},
		{"1.4.0", "1.7.0-rc.1", pick.Stable, "v1.7.0-rc.1 v1.6.2 v1.6.0 v1.5.0"}, // to itself counts
		{"", "1.6.2", pick.Stable, "v1.6.2"},
		{"1.6.2", "1.4.0", pick.Stable, "v1.4.0"},                             // downgrade
		{"0.9.0", "1.6.2", pick.Stable, "v1.6.2 v1.6.0 v1.5.0 v1.4.0 v1.3.1"}, // from off the page
		{"1.4.0", "2.0.0", pick.Stable, ""},
	} {
		if got := tags(Between(list, c.from, c.to, c.channel)); got != c.want {
			t.Errorf("Between(%s, %s, %s) = %q, want %q", c.from, c.to, c.channel, got, c.want)
		}
	}
	dated := []forge.Release{rel("2026-11-20", false, ""), rel("2026-11-10", false, ""), rel("2026-11-01", false, ""), rel("2026-10-01", false, "")}
	if got := tags(Between(dated, "2026-10-01", "2026-11-20", pick.Stable)); got != "2026-11-20 2026-11-10 2026-11-01" {
		t.Errorf("by position: %q", got)
	}
	if got := tags(Between(dated, "nightly", "2026-11-20", pick.Stable)); got != "2026-11-20" {
		t.Errorf("from unknown: %q", got)
	}
}

func TestBreaking(t *testing.T) {
	for _, c := range []struct {
		prev, tag, body string
		want            bool
	}{
		{"1.4.0", "v2.0.0", "", true},
		{"0.3.0", "v0.4.0", "", false},
		{"1.5.0", "v1.6.0", "## BREAKING CHANGES\n- format", true},
		{"1.5.0", "v1.6.0", "- feat!: new project format", true},
		{"1.5.0", "v1.6.0", "* feat(ui)!: drop the old sidebar", true},
		{"1.5.0", "v1.6.0", "feat!: x", true},
		{"1.5.0", "v1.6.0", "Fixed breaking news widget", false},
		{"1.5.0", "v1.6.0", "- feat: works now!", false},
	} {
		if got := Breaking(c.prev, rel(c.tag, false, c.body)); got != c.want {
			t.Errorf("Breaking(%s, %s, %q) = %v", c.prev, c.tag, c.body, got)
		}
	}
	n, br := Behind([]forge.Release{rel("v2.0.0", false, ""), rel("v1.5.0", false, ""), rel("v1.4.0", false, "")}, "1.4.0", "2.0.0", pick.Stable)
	if n != 2 || !br {
		t.Errorf("Behind = %d, %v", n, br)
	}
}

var repo = forge.Repo{Owner: "pklaschka", Name: "feldspur"}

func render(t *testing.T, body string) string {
	t.Helper()
	nodes, _ := Render(body, repo)
	data, err := json.Marshal(nodes)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRenderGenerated(t *testing.T) {
	body := "<!-- Release notes generated using configuration in .github/release.yml -->\n\n" +
		"## What's Changed\n" +
		"* Export bricht nicht mehr ab by @zuri in https://github.com/pklaschka/feldspur/pull/12\n" +
		"* **Neues Projektformat.** Alte Projekte werden umgewandelt by @zuri in https://github.com/pklaschka/feldspur/pull/13\n\n" +
		"**Full Changelog**: https://github.com/pklaschka/feldspur/compare/v1.6.0...v1.6.2"
	got := render(t, body)
	want := `[{"t":"h","kids":[{"t":"text","text":"What's Changed"}]},` +
		`{"t":"ul","kids":[` +
		`{"t":"li","kids":[{"t":"text","text":"Export bricht nicht mehr ab by @zuri in "},{"t":"a","href":"https://github.com/pklaschka/feldspur/pull/12","kids":[{"t":"text","text":"#12"}]}]},` +
		`{"t":"li","kids":[{"t":"strong","kids":[{"t":"text","text":"Neues Projektformat."}]},{"t":"text","text":" Alte Projekte werden umgewandelt by @zuri in "},{"t":"a","href":"https://github.com/pklaschka/feldspur/pull/13","kids":[{"t":"text","text":"#13"}]}]}]}]`
	if got != want {
		t.Errorf("generated notes:\n got %s\nwant %s", got, want)
	}
}

func TestRenderHostile(t *testing.T) {
	for _, body := range []string{
		"<script>alert(1)</script>",
		`<img src=x onerror="alert(1)">`,
		"<iframe src=https://evil.example></iframe>",
	} {
		if got := render(t, body); got != "null" {
			t.Errorf("%q gave %s", body, got)
		}
	}
	for body, want := range map[string]string{
		"[klick](javascript:alert(1))":        `[{"t":"p","kids":[{"t":"text","text":"klick"}]}]`,
		"[fremd](https://evil.example/x)":     `[{"t":"p","kids":[{"t":"text","text":"fremd"}]}]`,
		"[http](http://github.com/x)":         `[{"t":"p","kids":[{"t":"text","text":"http"}]}]`,
		"![Bildschirmfoto](https://x/y.png)":  `[{"t":"p","kids":[{"t":"text","text":"Bildschirmfoto"}]}]`,
		"Text <b onclick=x>fett</b> danach":   `[{"t":"p","kids":[{"t":"text","text":"Text fett danach"}]}]`,
		"[Doku](https://github.com/o/n/wiki)": `[{"t":"p","kids":[{"t":"a","href":"https://github.com/o/n/wiki","kids":[{"t":"text","text":"Doku"}]}]}]`,
		"<details>\n\n- drin\n\n</details>":   `[{"t":"ul","kids":[{"t":"li","kids":[{"t":"text","text":"drin"}]}]}]`,
		"```sh\nnpm i\n```":                   `[{"t":"pre","text":"npm i"}]`,
		"> zitiert `x`":                       `[{"t":"p","kids":[{"t":"text","text":"zitiert "},{"t":"code","text":"x"}]}]`,
		"- [x] erledigt\n- ~~weg~~":           `[{"t":"ul","kids":[{"t":"li","kids":[{"t":"text","text":"erledigt"}]},{"t":"li","kids":[{"t":"text","text":"weg"}]}]}]`,
		"a  \nb":                              `[{"t":"p","kids":[{"t":"text","text":"a"},{"t":"br"},{"t":"text","text":"b"}]}]`,
	} {
		if got := render(t, body); got != want {
			t.Errorf("%q:\n got %s\nwant %s", body, got, want)
		}
	}
}

func TestRenderOnlyKnownTypes(t *testing.T) {
	body := "# h1\n###### h6\n\n1. a\n   - b\n     - c\n       - d\n         - e\n           - f\n             - g\n               - h\n\n" +
		"| a | b |\n|---|---|\n| 1 | 2 |\n\n---\n\n*em* **strong** ***both*** `code` <span>raw</span> https://github.com/pklaschka/feldspur/issues/4 mail@example.com"
	nodes, _ := Render(body, repo)
	depth := 0
	var walk func([]Node, int)
	walk = func(ns []Node, d int) {
		for _, n := range ns {
			if !slices.Contains(Types, n.T) {
				t.Errorf("unknown type %q", n.T)
			}
			if n.T == "a" && !strings.HasPrefix(n.Href, "https://github.com/") {
				t.Errorf("link %q", n.Href)
			}
			if n.Href != "" && n.T != "a" {
				t.Errorf("%s with href", n.T)
			}
			depth = max(depth, d)
			walk(n.Kids, d+1)
		}
	}
	walk(nodes, 1)
	if depth > maxDepth+2 {
		t.Errorf("nesting %d deep", depth)
	}
}

func TestRenderCut(t *testing.T) {
	body := strings.Repeat("- eine Zeile mit etwas Text\n", 40<<10/28)
	nodes, cut := Render(body, repo)
	if !cut || len(nodes) != 1 || len(nodes[0].Kids) == 0 {
		t.Fatalf("cut = %v, %d nodes", cut, len(nodes))
	}
	if _, cut := Render("kurz", repo); cut {
		t.Error("short notes cut")
	}
	if nodes, _ := Render("**Full Changelog**: https://github.com/o/n/compare/a...b", repo); len(nodes) != 0 {
		t.Errorf("only the changelog link: %+v", nodes)
	}
}

func TestTextAndTeaser(t *testing.T) {
	nodes, _ := Render("## Neu\n\n- Export bricht nicht mehr ab\n  - auch bei leeren Spuren\n- Schneller\n\n1. eins\n\n```\ncode\n```", repo)
	want := "Neu\n- Export bricht nicht mehr ab\n  - auch bei leeren Spuren\n- Schneller\n1. eins\n    code"
	if got := Text(nodes); got != want {
		t.Errorf("Text:\n%s\nwant\n%s", got, want)
	}
	if got := Teaser(nodes); got != "Export bricht nicht mehr ab" {
		t.Errorf("Teaser = %q", got)
	}
	long, _ := Render(strings.Repeat("Wort ", 60), repo)
	if got := Teaser(long); len([]rune(got)) > 120 || !strings.HasSuffix(got, "…") {
		t.Errorf("long teaser %q", got)
	}
	if Teaser(nil) != "" {
		t.Error("teaser of nothing")
	}
}
