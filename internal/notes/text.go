package notes

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// Text prints rendered notes as plain text for the command line: one block
// per line, list items with "- " or "1. ", nested lists indented, code
// blocks indented by four spaces.
func Text(nodes []Node) string {
	var b strings.Builder
	writeBlocks(&b, nodes, "")
	return strings.TrimRight(b.String(), "\n")
}

func writeBlocks(b *strings.Builder, nodes []Node, indent string) {
	var line []Node // inline nodes waiting for their line
	flush := func() {
		if s := strings.TrimSpace(plain(line)); s != "" {
			b.WriteString(indent + s + "\n")
		}
		line = nil
	}
	for _, n := range nodes {
		switch n.T {
		case "p", "h":
			flush()
			b.WriteString(indent + strings.TrimSpace(plain(n.Kids)) + "\n")
		case "ul", "ol":
			flush()
			for i, li := range n.Kids {
				marker := "- "
				if n.T == "ol" {
					marker = strconv.Itoa(i+1) + ". "
				}
				var item strings.Builder
				writeBlocks(&item, li.Kids, "")
				lines := strings.Split(strings.TrimRight(item.String(), "\n"), "\n")
				pad := strings.Repeat(" ", len(marker))
				for j, l := range lines {
					if j == 0 {
						b.WriteString(indent + marker + l + "\n")
					} else {
						b.WriteString(indent + pad + l + "\n")
					}
				}
			}
		case "pre":
			flush()
			for _, l := range strings.Split(n.Text, "\n") {
				b.WriteString(indent + "    " + l + "\n")
			}
		default:
			line = append(line, n)
		}
	}
	flush()
}

// teaserLength is how many characters Teaser keeps.
const teaserLength = 120

// Teaser is the first line of prose in rendered notes: the first paragraph
// or list item, headings skipped, at most 120 characters.
func Teaser(nodes []Node) string {
	var found string
	var walk func([]Node) bool
	walk = func(ns []Node) bool {
		for _, n := range ns {
			switch n.T {
			case "h", "pre":
				continue
			case "p":
				found = plain(n.Kids)
			case "li":
				// the item's own text, without nested lists
				var own []Node
				for _, k := range n.Kids {
					if k.T != "ul" && k.T != "ol" {
						own = append(own, k)
					}
				}
				found = plain(own)
			case "ul", "ol":
				if walk(n.Kids) {
					return true
				}
				continue
			default:
				continue
			}
			found = strings.Join(strings.Fields(found), " ")
			if found != "" {
				return true
			}
		}
		return false
	}
	walk(nodes)
	if utf8.RuneCountInString(found) > teaserLength {
		r := []rune(found)[:teaserLength-1]
		found = strings.TrimRight(string(r), " ,;:") + "…"
	}
	return found
}
