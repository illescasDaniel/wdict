package adapters

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"

	stardict "github.com/ianlewis/go-stardict"
	"github.com/ianlewis/go-stardict/dict"
	"github.com/ianlewis/go-stardict/idx"
	"github.com/ianlewis/go-stardict/syn"
	"github.com/illescasDaniel/wdict/internal/core"
	"golang.org/x/net/html"
)

// OfflineDictionary opens the dictionary lazily and scans its compact indexes.
type OfflineDictionary struct {
	IFO        string
	Source     core.Source
	Language   core.Language
	mu         sync.Mutex
	dictionary *stardict.Stardict
	cache      map[string][]core.Entry
	cacheOrder []string
}

func (d *OfflineDictionary) Find(ctx context.Context, query string, language core.Language) ([]core.Entry, bool, error) {
	if (d.Language == "" && language != "en") || (d.Language != "" && language != d.Language) {
		return nil, false, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if _, err := os.Stat(d.IFO); os.IsNotExist(err) {
		return nil, false, nil
	} else if err != nil {
		return nil, false, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	key := foldWord(query)
	if key == "" {
		key = "\x00" + query
	}
	if result, ok := d.cache[key]; ok {
		d.remember(key, result)
		return result, true, nil
	}
	if d.dictionary == nil {
		var err error
		d.dictionary, err = stardict.Open(filepath.Clean(d.IFO), nil)
		if err != nil {
			return nil, false, err
		}
	}
	scan := scanIndex
	if language == core.German {
		// German ranks exact, folded, then alias matches ahead of index order;
		// the other languages keep the canonical index order.
		scan = scanDictionary
	}
	matches, err := scan(ctx, d.dictionary, d.IFO, query)
	if err != nil {
		return nil, false, err
	}
	dictionary, err := d.dictionary.Dict()
	if err != nil {
		return nil, false, err
	}
	var entries []core.Entry
	for _, m := range matches {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		var meanings []core.Meaning
		var rawPronunciations []core.Pronunciation
		word, err := dictionary.Word(m)
		if err != nil {
			return nil, false, err
		}
		for payload, data := range word.Data {
			if data.Type == dict.HTMLType {
				if language == core.French {
					document, parseErr := html.Parse(strings.NewReader(string(data.Data)))
					if parseErr != nil {
						return nil, false, parseErr
					}
					extracted, pronunciations, _, _ := frenchContent(document, true)
					meanings = append(meanings, extracted...)
					rawPronunciations = append(rawPronunciations, pronunciations...)
				} else if language == core.German {
					document, parseErr := html.Parse(strings.NewReader(string(data.Data)))
					if parseErr != nil {
						return nil, false, parseErr
					}
					extracted, pronunciations, _ := germanContent(document, true)
					meanings = append(meanings, extracted...)
					rawPronunciations = append(rawPronunciations, pronunciations...)
				} else if language == core.Spanish {
					document, parseErr := html.Parse(strings.NewReader(string(data.Data)))
					if parseErr != nil {
						return nil, false, parseErr
					}
					extracted, _ := spanishMeanings(document, true)
					for i := range extracted {
						if extracted[i].SenseGroup != "" {
							extracted[i].SenseGroup = fmt.Sprintf("p%d:%s", payload, extracted[i].SenseGroup)
						}
					}
					meanings = append(meanings, extracted...)
					rawPronunciations = append(rawPronunciations, spanishOfflinePronunciations(document)...)
				} else if document, parseErr := html.Parse(strings.NewReader(string(data.Data))); parseErr == nil {
					meanings = append(meanings, meaningsFromDocument(document)...)
					rawPronunciations = append(rawPronunciations, englishOfflinePronunciations(document)...)
				}
			} else if text := strings.TrimSpace(data.String()); text != "" {
				meanings = append(meanings, core.Meaning{Definitions: []string{text}})
			}
		}
		if len(meanings) > 0 {
			source := d.Source
			if source.ID == dictionaryID || source.ID == "wiktionary-es-20261018" || source.ID == "wiktionary-fr-20261018" || source.ID == "wiktionary-de-20261018" {
				host := "https://en.wiktionary.org/wiki/"
				if language == "de" {
					host = "https://de.wiktionary.org/wiki/"
				}
				if language == "fr" {
					host = "https://fr.wiktionary.org/wiki/"
				}
				if language == "es" {
					host = "https://es.wiktionary.org/wiki/"
				}
				source.URL = host + url.PathEscape(strings.ReplaceAll(m.Word, " ", "_"))
			}
			entries = append(entries, core.Entry{Headword: m.Word, Language: language, Pronunciations: core.NormalizePronunciations(rawPronunciations), Meanings: meanings, Source: source})
		}
	}
	if len(entries) == 0 {
		return nil, false, nil
	}
	d.remember(key, entries)
	return entries, true, nil
}

func (d *OfflineDictionary) remember(key string, entries []core.Entry) {
	if d.cache == nil {
		d.cache = make(map[string][]core.Entry)
	}
	for i, k := range d.cacheOrder {
		if k == key {
			d.cacheOrder = append(d.cacheOrder[:i], d.cacheOrder[i+1:]...)
			break
		}
	}
	d.cache[key] = entries
	d.cacheOrder = append(d.cacheOrder, key)
	if len(d.cacheOrder) > 128 {
		delete(d.cache, d.cacheOrder[0])
		d.cacheOrder = d.cacheOrder[1:]
	}
}

func foldWord(word string) string { return core.FoldWord(word) }
func ascii(s string) bool {
	for i := range len(s) {
		if s[i] >= 128 {
			return false
		}
	}
	return true
}

func foldedMatch(word, key string) bool {
	if !ascii(word) {
		return foldWord(word) == key
	}
	i := 0
	started, space := false, false
	for j := 0; j < len(word); j++ {
		c := word[j]
		if c == ' ' || (c >= '\t' && c <= '\r') {
			if started {
				space = true
			}
			continue
		}
		if space {
			if i >= len(key) || key[i] != ' ' {
				return false
			}
			i++
			space = false
		}
		started = true
		if unicode.IsPunct(rune(c)) {
			continue
		}
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if i >= len(key) || key[i] != c {
			return false
		}
		i++
	}
	return i == len(key)
}

// scanIndex is a seam so tests can count index scans.
var scanIndex = scanDictionaryCanonical

// Match tiers of a scanned index word, in ranking order: lower tiers come
// first, and within a tier the raw index order is preserved.
const (
	exactTier  = iota + 1 // the raw word equals the raw query ignoring case, without diacritic or punctuation folding
	foldedTier            // the word matches after StarDict folding (case, accents, punctuation)
	aliasTier             // the word matched only through a .syn alias redirect
)

// tieredWord keeps the match tier found during the single scan pass so the
// results can be stably sorted by tier at the end.
type tieredWord struct {
	word *idx.Word
	tier int
}

// scanDictionary reads the original StarDict indexes without constructing a
// multi-million-entry in-memory search index. Alias positions refer to .idx.
func scanDictionary(ctx context.Context, d *stardict.Stardict, path, query string) ([]*idx.Word, error) {
	return scanDictionaryWithOrder(ctx, d, path, query, false)
}
func scanDictionaryCanonical(ctx context.Context, d *stardict.Stardict, path, query string) ([]*idx.Word, error) {
	return scanDictionaryWithOrder(ctx, d, path, query, true)
}
func scanDictionaryWithOrder(ctx context.Context, d *stardict.Stardict, path, query string, canonical bool) ([]*idx.Word, error) {
	key := foldWord(query)
	matches := func(word string) bool {
		if key == "" {
			return word == query
		}
		return foldedMatch(word, key)
	}
	aliases := make(map[uint32]int)
	file, err := syn.Open(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		s, err := syn.NewScanner(file)
		if err != nil {
			file.Close()
			return nil, err
		}
		for count := 0; s.Scan(); count++ {
			if count%8192 == 0 {
				if err := ctx.Err(); err != nil {
					s.Close()
					return nil, err
				}
			}
			w := s.Word()
			if matches(w.Word) {
				aliases[w.OriginalWordIndex]++
			}
		}
		err = s.Err()
		closeErr := s.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
	}
	s, err := d.IndexScanner()
	if err != nil {
		return nil, err
	}
	defer s.Close()
	var results []tieredWord
	for i := uint32(0); s.Scan(); i++ {
		if i%8192 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		w := s.Word()
		// The word is reported once even when matching synonym aliases, which
		// can repeat or fold to the word itself, also point at its index
		// entry. The recorded tier ranks the results afterwards: the app shows
		// the pronunciation line of the first card only, so alias-redirected
		// and folded matches must not outrank the queried headword ("año" vs
		// the "-ano" suffix card, "thought" vs think's .syn redirects, "sing"
		// vs the censored "s****ing" aliases that fold to "sing").
		tier := 0
		switch {
		case strings.EqualFold(w.Word, query):
			tier = exactTier
		case matches(w.Word):
			tier = foldedTier
		case aliases[i] > 0:
			tier = aliasTier
		}
		if tier != 0 {
			results = append(results, tieredWord{word: w, tier: tier})
		}
		delete(aliases, i)
	}
	if err := s.Err(); err != nil {
		return nil, err
	}
	if len(aliases) != 0 {
		return nil, errors.New("invalid synonym index")
	}
	if !canonical {
		sort.SliceStable(results, func(a, b int) bool { return results[a].tier < results[b].tier })
	}
	words := make([]*idx.Word, len(results))
	for i, r := range results {
		words[i] = r.word
	}
	return words, nil
}

// htmlMeanings extracts the entry's ordered definition list, without exposing
// link destinations or treating dictionary markup as executable content.
func htmlMeanings(raw string) []core.Meaning {
	doc, err := html.Parse(strings.NewReader(raw))
	if err != nil {
		return nil
	}
	return meaningsFromDocument(doc)
}

func meaningsFromDocument(doc *html.Node) []core.Meaning {
	var meanings []core.Meaning
	var heading string
	var visit func(*html.Node, bool)
	visit = func(n *html.Node, nestedSection bool) {
		if n.Type == html.ElementNode && n.Data == "section" {
			if nestedSection {
				return
			}
			nestedSection = true
		}
		if n.Type == html.ElementNode && (n.Data == "h3" || n.Data == "h4") {
			heading = nodeText(n)
		}
		if n.Type == html.ElementNode && n.Data == "ol" {
			var defs []string
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				if child.Type == html.ElementNode && child.Data == "li" {
					if text := nodeText(child); text != "" {
						defs = append(defs, text)
					}
				}
			}
			if len(defs) > 0 {
				meanings = append(meanings, core.Meaning{PartOfSpeech: heading, Definitions: defs})
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c, nestedSection)
		}
	}
	visit(doc, false)
	if len(meanings) == 0 {
		if text := htmlFallbackText(doc); text != "" {
			meanings = append(meanings, core.Meaning{Definitions: []string{text}})
		}
	}
	return meanings
}

func htmlFallbackText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style" || n.Data == "noscript") {
			return
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if n.Type == html.ElementNode && (n.Data == "p" || n.Data == "li" || n.Data == "br") {
			b.WriteString(" ")
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style" || n.Data == "noscript" || n.Data == "dl" || n.Data == "ol" || n.Data == "ul") {
			return
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

func hasClass(n *html.Node, class string) bool {
	for _, a := range n.Attr {
		if a.Key == "class" {
			for _, c := range strings.Fields(a.Val) {
				if c == class {
					return true
				}
			}
		}
	}
	return false
}

// ownDescendants visits the descendants of a list item that do not belong to a
// nested list, and stops when visit returns true.
func ownDescendants(li *html.Node, visit func(*html.Node) bool) {
	var walk func(*html.Node) bool
	walk = func(n *html.Node) bool {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && (c.Data == "ul" || c.Data == "ol" || c.Data == "li") {
				continue
			}
			if visit(c) || walk(c) {
				return true
			}
		}
		return false
	}
	walk(li)
}

var ipaLead = regexp.MustCompile(`(^|\s)IPA:`)

// englishOfflinePronunciations reads the first IPA value of every list item
// led by the "IPA:" label, labelled by the accent qualifier of the same item.
// enPR respellings, "Rhymes:" items and items inside a definition list are ignored.
func englishOfflinePronunciations(doc *html.Node) []core.Pronunciation {
	var found []core.Pronunciation
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "ol" {
			return
		}
		if n.Type == html.ElementNode && n.Data == "li" && ipaLead.MatchString(nodeText(n)) {
			var text, label string
			var hasIPA bool
			ownDescendants(n, func(c *html.Node) bool {
				if c.Type != html.ElementNode {
					return false
				}
				if !hasIPA && hasClass(c, "IPA") {
					hasIPA, text = true, nodeText(c)
				}
				if label == "" && hasClass(c, "usage-label-accent") {
					label = strings.Trim(nodeText(c), "() ")
				}
				return false
			})
			if hasIPA {
				found = append(found, core.Pronunciation{Text: text, Label: label})
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(doc)
	return found
}

// spanishOfflinePronunciations reads the IPA values of the "pronunciación (AFI)" list item.
func spanishOfflinePronunciations(doc *html.Node) []core.Pronunciation {
	var found []core.Pronunciation
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "li" && strings.HasPrefix(nodeText(n), "pronunciación (AFI)") {
			ownDescendants(n, func(c *html.Node) bool {
				if c.Type == html.ElementNode && hasClass(c, "IPA") {
					found = append(found, core.Pronunciation{Text: nodeText(c)})
				}
				return false
			})
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(doc)
	return found
}
