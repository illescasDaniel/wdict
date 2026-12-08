package adapters

import (
	"strings"

	"github.com/illescasDaniel/wdict/internal/core"
	"golang.org/x/net/html"
)

// germanContent reads the Bedeutungen (senses) list of a German entry and its
// IPA pronunciations, one meaning per list item. Offline StarDict payloads are
// one section; online pages (offline false) are scoped to their German h2
// section, whose heading ends with "(Deutsch)". It returns the number of German sections it found (offline:
// always one). Examples, etymology, synonyms and other lists are not read.
func germanContent(root *html.Node, offline bool) ([]core.Meaning, []core.Pronunciation, int) {
	inScope := offline
	sections := 0
	if offline {
		sections = 1
	}
	partOfSpeech := ""
	var meanings []core.Meaning
	var pronunciations []core.Pronunciation
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch {
			case n.Data == "h2" && !offline:
				inScope = germanSectionHeading(n)
				partOfSpeech = ""
				if inScope {
					sections++
				}
			case inScope && (n.Data == "h3" || n.Data == "h4"):
				if text := germanText(n); text != "" && !strings.HasSuffix(text, ":") {
					partOfSpeech = text
				}
			case inScope && n.Data == "dl" && germanFollowsSensesMarker(n):
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if c.Type == html.ElementNode && c.Data == "dd" {
						if text := germanPlainText(c); text != "" {
							meanings = append(meanings, core.Meaning{PartOfSpeech: partOfSpeech, Definitions: []string{text}})
						}
					}
				}
			case inScope && n.Data == "dd":
				if text := germanText(n); strings.HasPrefix(text, "IPA") {
					for _, ipa := range germanIPASpans(n) {
						pronunciations = append(pronunciations, core.Pronunciation{Text: "/" + ipa + "/"})
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return meanings, pronunciations, sections
}

// germanFormPage reports whether the German section only describes an
// inflected or conjugated form (no senses of its own). Only the German h2
// section is read, so a marker in another section does not count.
func germanFormPage(root *html.Node) bool {
	found := false
	inScope := false
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if found {
			return
		}
		if n.Type == html.ElementNode {
			if n.Data == "h2" {
				inScope = germanSectionHeading(n)
			}
			if inScope && (n.Data == "h3" || n.Data == "h4" || n.Data == "p") {
				text := germanText(n)
				for _, prefix := range []string{"Deklinierte Form", "Konjugierte Form", "Grammatische Merkmale"} {
					if strings.HasPrefix(text, prefix) {
						found = true
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return found
}

// germanSectionHeading reports whether an h2 starts a German section. The
// heading text ends with "(Deutsch)"; ids are not used because MediaWiki
// suffixes repeated headings, which would hide an ambiguous page.
func germanSectionHeading(n *html.Node) bool {
	return strings.HasSuffix(germanText(n), "(Deutsch)")
}

// germanFollowsSensesMarker reports whether the element before dl is the
// "Bedeutungen:" label (an h4 offline, a paragraph online).
func germanFollowsSensesMarker(dl *html.Node) bool {
	for s := dl.PrevSibling; s != nil; s = s.PrevSibling {
		if s.Type != html.ElementNode {
			continue
		}
		return (s.Data == "h4" || s.Data == "p") && germanText(s) == "Bedeutungen:"
	}
	return false
}

// germanIPASpans returns the IPA transcriptions inside one pronunciation entry.
func germanIPASpans(n *html.Node) []string {
	var out []string
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode && node.Data == "span" && germanHasClass(node, "ipa") {
			if text := germanText(node); text != "" {
				out = append(out, text)
			}
			return
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return out
}

func germanHasClass(n *html.Node, name string) bool {
	for _, a := range n.Attr {
		if a.Key == "class" {
			for _, c := range strings.Fields(a.Val) {
				if c == name {
					return true
				}
			}
		}
	}
	return false
}

// germanText is the normalised text of a node, including nested inline markup.
func germanText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

// germanPlainText is the text of a sense entry without nested lists, sup or
// non-content elements.
func germanPlainText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode && (node.Data == "dl" || node.Data == "ul" || node.Data == "ol" || node.Data == "sup" || isNonContentElement(node)) {
			return
		}
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}
