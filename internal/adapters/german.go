package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/illescasDaniel/wdict/internal/core"
	"golang.org/x/net/html"
)

// GermanOnlineDictionary reads the German section of German Wiktionary. The
// endpoint is fixed in code; the query is never used to select a host or path.
type GermanOnlineDictionary struct{ Client *http.Client }

const germanWiktionaryAPI = "https://de.wiktionary.org/w/api.php"

// Find maps the provider outcome as the port contract requires: a missing page
// or a page without a German section is a genuine miss (found=false, nil error);
// transport failures, bad statuses, invalid bodies, unrecognised structure and
// ambiguous German sections are errors. A lowercase query that misses is retried
// once with its first letter capitalised, because German nouns are capitalised.
func (p GermanOnlineDictionary) Find(ctx context.Context, query string, language core.Language) ([]core.Entry, bool, error) {
	if language != core.German {
		return nil, false, errors.New("unsupported language")
	}
	entries, found, err := p.find(ctx, query, language)
	if err != nil || found {
		return entries, found, err
	}
	first, size := utf8.DecodeRuneInString(query)
	if first == utf8.RuneError || !unicode.IsLower(first) {
		return nil, false, nil
	}
	capitalised := string(unicode.ToUpper(first)) + query[size:]
	return p.find(ctx, capitalised, language)
}

func (p GermanOnlineDictionary) find(ctx context.Context, query string, language core.Language) ([]core.Entry, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	params := url.Values{"action": {"parse"}, "page": {query}, "prop": {"text"}, "format": {"json"}, "formatversion": {"2"}, "redirects": {"1"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, germanWiktionaryAPI+"?"+params.Encode(), nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", "wdict/0.4 (https://github.com/illescasDaniel/wdict)")
	client := p.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("provider status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024+1))
	if err != nil || len(body) > 2*1024*1024 {
		return nil, false, errors.New("invalid provider body")
	}
	var data struct {
		Parse struct {
			Title string `json:"title"`
			Text  string `json:"text"`
		} `json:"parse"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &data) != nil {
		return nil, false, errors.New("invalid provider response")
	}
	if data.Error.Code == "missingtitle" {
		return nil, false, nil
	}
	if data.Error.Code != "" || data.Parse.Title == "" || data.Parse.Text == "" {
		return nil, false, errors.New("invalid provider response")
	}
	root, err := html.Parse(strings.NewReader(data.Parse.Text))
	if err != nil {
		return nil, false, err
	}
	meanings, pronunciations, sections := germanContent(root, false)
	if sections > 1 {
		return nil, false, errors.New("ambiguous German sections")
	}
	if sections == 0 {
		return nil, false, nil
	}
	if len(meanings) == 0 {
		if germanFormPage(root) {
			return nil, false, nil // an inflected or conjugated form: no entry of its own
		}
		return nil, false, errors.New("unrecognized German entry")
	}
	source := core.Source{ID: "german-wiktionary", Name: "Wiktionary Deutsch", URL: "https://de.wiktionary.org/wiki/" + url.PathEscape(strings.ReplaceAll(data.Parse.Title, " ", "_")), Attribution: "Wiktionary contributors; adapted by wdict", LicenseURL: "https://creativecommons.org/licenses/by-sa/4.0/"}
	return []core.Entry{{Headword: data.Parse.Title, Language: language, Pronunciations: core.NormalizePronunciations(pronunciations), Meanings: meanings, Source: source}}, true, nil
}
