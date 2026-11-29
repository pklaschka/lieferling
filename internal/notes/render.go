package notes

import (
	"bytes"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"

	"github.com/pklaschka/lieferling/internal/forge"
)

// MaxBody is how much of a release's notes is read; longer notes are cut at
// the last line break before it.
const MaxBody = 32 << 10

// maxDepth is how deeply blocks nest before inner ones are flattened into
// their parent, so a hostile body cannot build an endless staircase.
const maxDepth = 6

var md = goldmark.New(goldmark.WithExtensions(extension.Linkify, extension.Strikethrough, extension.TaskList))

// Render parses the Markdown of a release's notes. Links stay links only
// when they lead over https to the repository's own web host (the only
// links the window opens); others keep their text. The paragraph »Full
// Changelog: …« that GitHub generates is left out, and a link to a pull
// request or issue of the same repository reads #123. Notes that are empty
// after that give no nodes.
func Render(body string, repo forge.Repo) (nodes []Node, cut bool) {
	if len(body) > MaxBody {
		i := strings.LastIndexByte(body[:MaxBody], '\n')
		if i <= 0 {
			i = MaxBody
			for i > 0 && !utf8.RuneStart(body[i]) {
				i--
			}
		}
		body, cut = body[:i], true
	}
	src := []byte(body)
	doc := md.Parser().Parse(text.NewReader(src))
	r := renderer{src: src, repo: repo}
	return r.blocks(doc, 0), cut
}

type renderer struct {
	src  []byte
	repo forge.Repo
}

// blocks renders the children of a block.
func (r *renderer) blocks(n ast.Node, depth int) []Node {
	var out []Node
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		out = append(out, r.block(c, depth)...)
	}
	return out
}

func (r *renderer) block(n ast.Node, depth int) []Node {
	wrap := func(t string, kids []Node) []Node {
		if len(kids) == 0 {
			return nil
		}
		if depth >= maxDepth {
			return kids
		}
		return []Node{{T: t, Kids: kids}}
	}
	switch n := n.(type) {
	case *ast.Heading:
		return wrap("h", r.inlines(n))
	case *ast.Paragraph:
		kids := r.inlines(n)
		if fullChangelog(kids) {
			return nil
		}
		return wrap("p", kids)
	case *ast.TextBlock:
		// the text of a tight list item: inline in the item, no paragraph
		return r.inlines(n)
	case *ast.List:
		t := "ul"
		if n.IsOrdered() {
			t = "ol"
		}
		return wrap(t, r.blocks(n, depth+1))
	case *ast.ListItem:
		return wrap("li", r.blocks(n, depth+1))
	case *ast.FencedCodeBlock, *ast.CodeBlock:
		var b strings.Builder
		lines := n.Lines()
		for i := 0; i < lines.Len(); i++ {
			seg := lines.At(i)
			b.Write(seg.Value(r.src))
		}
		code := strings.TrimRight(b.String(), "\n")
		if code == "" {
			return nil
		}
		return []Node{{T: "pre", Text: code}}
	case *ast.HTMLBlock, *ast.ThematicBreak:
		return nil
	}
	// blockquotes and anything else: their content in place
	return r.blocks(n, depth+1)
}

// inlines renders the inline children of n, merging neighbouring text.
func (r *renderer) inlines(n ast.Node) []Node {
	var out []Node
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		for _, k := range r.inline(c) {
			if k.T == "text" && len(out) > 0 && out[len(out)-1].T == "text" {
				out[len(out)-1].Text += k.Text
			} else {
				out = append(out, k)
			}
		}
	}
	// leading and trailing blanks from line breaks say nothing
	if len(out) > 0 && out[0].T == "text" {
		out[0].Text = strings.TrimLeft(out[0].Text, " \t")
	}
	if l := len(out) - 1; l >= 0 && out[l].T == "text" {
		out[l].Text = strings.TrimRight(out[l].Text, " \t")
	}
	return dropEmptyText(out)
}

func dropEmptyText(nodes []Node) []Node {
	out := nodes[:0]
	for _, k := range nodes {
		if k.T != "text" || k.Text != "" {
			out = append(out, k)
		}
	}
	return out
}

func (r *renderer) inline(n ast.Node) []Node {
	switch n := n.(type) {
	case *ast.Text:
		out := []Node{{T: "text", Text: string(n.Segment.Value(r.src))}}
		switch {
		case n.HardLineBreak():
			out = append(out, Node{T: "br"})
		case n.SoftLineBreak():
			out[0].Text += " "
		}
		return out
	case *ast.String:
		return []Node{{T: "text", Text: string(n.Value)}}
	case *ast.CodeSpan:
		var b strings.Builder
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			switch t := c.(type) {
			case *ast.Text:
				b.Write(t.Segment.Value(r.src))
			case *ast.String:
				b.Write(t.Value)
			}
		}
		return []Node{{T: "code", Text: b.String()}}
	case *ast.Emphasis:
		t := "em"
		if n.Level >= 2 {
			t = "strong"
		}
		kids := r.inlines(n)
		if len(kids) == 0 {
			return nil
		}
		return []Node{{T: t, Kids: kids}}
	case *ast.Link:
		return r.link(string(n.Destination), r.inlines(n))
	case *ast.AutoLink:
		href := string(n.URL(r.src))
		label := string(n.Label(r.src))
		if n.AutoLinkType == ast.AutoLinkEmail {
			return []Node{{T: "text", Text: label}}
		}
		if short := r.shortRef(href); short != "" {
			label = short
		}
		return r.link(href, []Node{{T: "text", Text: label}})
	case *ast.Image:
		// the alt text only: images from elsewhere would tell that host who reads
		return r.inlines(n)
	case *ast.RawHTML:
		return nil
	case *east.TaskCheckBox:
		return nil
	}
	return r.inlines(n) // strikethrough and the like: the text without the look
}

// link is an "a" when href may be opened, else its text.
func (r *renderer) link(href string, kids []Node) []Node {
	if len(kids) == 0 {
		return nil
	}
	if r.allowed(href) {
		return []Node{{T: "a", Href: href, Kids: kids}}
	}
	return kids
}

func (r *renderer) allowed(href string) bool {
	u, err := url.Parse(href)
	return err == nil && u.Scheme == "https" && u.User == nil && strings.EqualFold(u.Host, r.repo.WebHost())
}

// shortRef turns a link to a pull request or issue of the same repository
// into #123, as GitHub shows it on the release page.
func (r *renderer) shortRef(href string) string {
	m := refPattern.FindStringSubmatch(href)
	if m == nil || !strings.EqualFold(m[1], r.repo.WebHost()) ||
		!strings.EqualFold(m[2], r.repo.Owner) || !strings.EqualFold(m[3], r.repo.Name) {
		return ""
	}
	return "#" + m[4]
}

var refPattern = regexp.MustCompile(`^https://([^/]+)/([^/]+)/([^/]+)/(?:pull|pulls|issues)/([0-9]+)/?$`)

// fullChangelog spots GitHub's generated last line »**Full Changelog**: v1...v2«.
func fullChangelog(kids []Node) bool {
	return strings.HasPrefix(strings.TrimSpace(plain(kids)), "Full Changelog")
}

// plain is the text of nodes without any structure.
func plain(nodes []Node) string {
	var b bytes.Buffer
	var walk func([]Node)
	walk = func(ns []Node) {
		for _, n := range ns {
			switch n.T {
			case "text", "code", "pre":
				b.WriteString(n.Text)
			case "br":
				b.WriteByte(' ')
			}
			walk(n.Kids)
		}
	}
	walk(nodes)
	return b.String()
}
