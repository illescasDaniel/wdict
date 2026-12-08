package adapters

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ianlewis/go-dictzip"
	"github.com/illescasDaniel/wdict/internal/core"
	"github.com/klauspost/compress/zstd"
	"golang.org/x/net/html"
)

// germanRoundTrip answers provider requests by their page parameter. Unknown
// pages get the missingtitle response.
type germanRoundTrip struct {
	status int
	pages  map[string]string
	calls  []string
	err    error
}

func (g *germanRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	if g.err != nil {
		return nil, g.err
	}
	page := r.URL.Query().Get("page")
	g.calls = append(g.calls, page)
	body, ok := g.pages[page]
	if !ok {
		body = `{"error":{"code":"missingtitle"}}`
	}
	status := g.status
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
}

func germanFixtureJSON(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "german", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestGivenGermanOnlineEntryWhenLookedUpThenHausIsFound(t *testing.T) {
	// Given (S1 backend): the trimmed de.wiktionary Haus page.
	transport := &germanRoundTrip{pages: map[string]string{"Haus": germanFixtureJSON(t, "haus-online.json")}}
	provider := GermanOnlineDictionary{Client: &http.Client{Transport: transport}}

	// When the word is looked up.
	entries, found, err := provider.Find(context.Background(), "Haus", core.German)

	// Then the German definitions of the Bedeutungen list are returned and the examples are not.
	if err != nil || !found || len(entries) != 1 {
		t.Fatalf("found=%t entries=%+v err=%v", found, entries, err)
	}
	if entries[0].Headword != "Haus" || entries[0].Language != core.German {
		t.Fatalf("entry %+v", entries[0])
	}
	meanings := entries[0].Meanings
	if len(meanings) != 3 || !strings.HasPrefix(meanings[0].Definitions[0], "[1] zu einem bestimmten Zweck erbautes Gebäude") {
		t.Fatalf("meanings %+v", meanings)
	}
	for _, m := range meanings {
		if strings.Contains(m.Definitions[0], "Beispielsatz ignoriert") {
			t.Fatalf("example leaked into definitions: %q", m.Definitions[0])
		}
	}
}

func TestGivenGermanProviderResponsesWhenLookedUpThenOutcomesAreClassified(t *testing.T) {
	// Given the provider mapping: misses are reliable, failures are errors.
	englishOnly := `{"parse":{"title":"Haus","text":"<h2 id=\"English\">English (English)</h2><h3>Noun</h3><dl><dd>wrong language</dd></dl>"}}`
	twoGerman := `{"parse":{"title":"Bank","text":"<h2 id=\"Bank_(Deutsch)\">Bank (Deutsch)</h2><p>Bedeutungen:</p><dl><dd>[1] eins</dd></dl><h2 id=\"Bank_(Deutsch)_2\">Bank (Deutsch)</h2><p>Bedeutungen:</p><dl><dd>[1] zwei</dd></dl>"}}`
	formOnly := `{"parse":{"title":"Hauses","text":"<h2 id=\"Hauses_(Deutsch)\">Hauses (Deutsch)</h2><h3>Deklinierte Form</h3><p>Grammatische Merkmale: Genitiv Singular des Substantivs Haus</p>"}}`
	noMeanings := `{"parse":{"title":"Xyz","text":"<h2 id=\"Xyz_(Deutsch)\">Xyz (Deutsch)</h2><h3>Substantiv</h3><p>no list here</p>"}}`
	tests := []struct {
		name      string
		status    int
		body      string
		wantFound bool
		wantErr   bool
	}{
		{name: "missingtitle is a genuine miss", body: `{"error":{"code":"missingtitle"}}`},
		{name: "page with only other languages is a genuine miss", body: englishOnly},
		{name: "form-only German section is a genuine miss", body: formOnly},
		{name: "bad status is an error", status: http.StatusInternalServerError, body: "error", wantErr: true},
		{name: "bad gateway is an error", status: http.StatusBadGateway, body: "error", wantErr: true},
		{name: "invalid JSON is an error", body: `{"parse":`, wantErr: true},
		{name: "two German sections are ambiguous", body: twoGerman, wantErr: true},
		{name: "German section without meanings or forms is unrecognised", body: noMeanings, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Given a page answer for the query.
			transport := &germanRoundTrip{status: tc.status, pages: map[string]string{"Haus": tc.body, "Hauses": tc.body, "Bank": tc.body, "Xyz": tc.body}}
			provider := GermanOnlineDictionary{Client: &http.Client{Transport: transport}}
			query := "Haus"
			if tc.name == "form-only German section is a genuine miss" {
				query = "Hauses"
			}
			if tc.name == "two German sections are ambiguous" {
				query = "Bank"
			}
			if tc.name == "German section without meanings or forms is unrecognised" {
				query = "Xyz"
			}

			// When the provider is asked.
			_, found, err := provider.Find(context.Background(), query, core.German)

			// Then the outcome is a miss without error, or an error, as mapped.
			if found || (err != nil) != tc.wantErr {
				t.Fatalf("found=%t err=%v, want found=false error=%t", found, err, tc.wantErr)
			}
		})
	}
}

func TestGivenGermanSectionWithoutSensesWhenFormMarkerIsOnlyInAnotherSectionThenErrorIsReturned(t *testing.T) {
	// Given: the German section has no senses and no form marker, and an English section carries "Deklinierte Form".
	page := `{"parse":{"title":"Xyz","text":"<h2 id=\"Xyz_(Deutsch)\">Xyz (Deutsch)</h2><h3>Substantiv</h3><p>no list here</p><h2 id=\"English\">English (English)</h2><h3>Deklinierte Form</h3><p>Grammatische Merkmale: plural</p>"}}`
	transport := &germanRoundTrip{pages: map[string]string{"Xyz": page}}
	provider := GermanOnlineDictionary{Client: &http.Client{Transport: transport}}

	// When the word is looked up.
	_, found, err := provider.Find(context.Background(), "Xyz", core.German)

	// Then the German section is unrecognised: an error, not a genuine miss.
	if err == nil || found {
		t.Fatalf("found=%t err=%v, want error and found=false", found, err)
	}
}

func TestGivenLowercaseNounWhenMissedThenProviderRetriesCapitalisedForm(t *testing.T) {
	// Given (architecture R3): "haus" answers with the verb form page, which
	// is a genuine miss for a noun query, and "Haus" answers with the entry.
	formPage := `{"parse":{"title":"haus","text":"<h2 id=\"haus_(Deutsch)\">haus (Deutsch)</h2><h3>Konjugierte Form</h3><p>Grammatische Merkmale: 2. Person Singular Imperativ</p>"}}`
	transport := &germanRoundTrip{pages: map[string]string{"haus": formPage, "Haus": germanFixtureJSON(t, "haus-online.json")}}
	provider := GermanOnlineDictionary{Client: &http.Client{Transport: transport}}

	// When the lowercase query is looked up.
	entries, found, err := provider.Find(context.Background(), "haus", core.German)

	// Then the capitalised retry finds the noun.
	if err != nil || !found || len(entries) != 1 || entries[0].Headword != "Haus" {
		t.Fatalf("found=%t entries=%+v err=%v calls=%v", found, entries, err, transport.calls)
	}
	if !reflect.DeepEqual(transport.calls, []string{"haus", "Haus"}) {
		t.Fatalf("calls %v", transport.calls)
	}
}

func TestGivenGermanProviderTransportFailureWhenLookedUpThenErrorIsReturned(t *testing.T) {
	// Given (S4): the connection fails.
	transport := &germanRoundTrip{err: errors.New("dial failed")}
	provider := GermanOnlineDictionary{Client: &http.Client{Transport: transport}}

	// When the word is looked up.
	_, found, err := provider.Find(context.Background(), "Haus", core.German)

	// Then the failure is reported as an error, not as a miss.
	if err == nil || found {
		t.Fatalf("found=%t err=%v", found, err)
	}
}

func TestGivenGermanStarDictPayloadWhenParsedThenOnlyBedeutungenBecomeDefinitions(t *testing.T) {
	// Given (S1, Q8): the trimmed offline HTML payload for Haus.
	data, err := os.ReadFile(filepath.Join("testdata", "german", "haus-stardict.html"))
	if err != nil {
		t.Fatal(err)
	}
	root, err := html.Parse(strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}

	// When the offline content is extracted.
	meanings, pronunciations, sections := germanContent(root, true)

	// Then three senses are returned, the examples are excluded, and the IPA is read.
	if len(meanings) != 3 || sections != 1 {
		t.Fatalf("meanings=%+v sections=%d", meanings, sections)
	}
	if meanings[0].PartOfSpeech != "Substantiv, n" || !strings.HasPrefix(meanings[0].Definitions[0], "[1] zu einem bestimmten Zweck erbautes Gebäude") {
		t.Fatalf("first meaning %+v", meanings[0])
	}
	if len(pronunciations) != 1 || pronunciations[0].Text != "/haʊ̯s/" {
		t.Fatalf("pronunciations %+v", pronunciations)
	}
}

// germanFixtureArchive builds a StarDict archive whose only entry is word with
// an HTML payload, as the German dictionary ships (sametypesequence=h).
func germanFixtureArchive(t *testing.T, word, payload string) []byte {
	t.Helper()
	var idx bytes.Buffer
	idx.WriteString(word + "\x00")
	binary.Write(&idx, binary.BigEndian, uint32(0))
	binary.Write(&idx, binary.BigEndian, uint32(len(payload)))
	var syn bytes.Buffer
	syn.WriteString("Haeuser\x00")
	binary.Write(&syn, binary.BigEndian, uint32(0))
	var dict bytes.Buffer
	dz, err := dictzip.NewWriter(&dict)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = dz.Write([]byte(payload)); err != nil {
		t.Fatal(err)
	}
	if err = dz.Close(); err != nil {
		t.Fatal(err)
	}
	ifo := fmt.Sprintf("StarDict's dict ifo file\nversion=3.0.0\nbookname=Fixture\nwordcount=1\nsynwordcount=1\nidxfilesize=%d\nsametypesequence=h\n", idx.Len())
	files := map[string][]byte{"de-de.ifo": []byte(ifo), "de-de.idx": idx.Bytes(), "de-de.syn": syn.Bytes(), "de-de.dict.dz": dict.Bytes()}
	var output bytes.Buffer
	z, err := zstd.NewWriter(&output)
	if err != nil {
		t.Fatal(err)
	}
	w := tar.NewWriter(z)
	for name, data := range files {
		if err = w.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

// germanInstaller serves archive with its pinned size and SHA-256.
func germanInstaller(t *testing.T, dir string, archive []byte) *Installer {
	t.Helper()
	sum := sha256.Sum256(archive)
	return &Installer{Dir: dir, Language: core.German, packageOverride: &packageMetadata{URL: "https://example.test/de-de.tar.zst", Size: int64(len(archive)), SHA: hex.EncodeToString(sum[:])}, Client: &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(archive)), Header: make(http.Header)}, nil
	})}}
}

func TestGivenGermanDictionaryInstalledWhenLookedUpThenHausIsFoundOffline(t *testing.T) {
	// Given (S1 backend): the German dictionary is installed from a fixture archive.
	payload := germanFixtureJSONPayload(t)
	dir := t.TempDir()
	installer := germanInstaller(t, dir, germanFixtureArchive(t, "Haus", payload))
	if err := installer.Download(context.Background(), installer.id(), nil); err != nil {
		t.Fatal(err)
	}
	dictionary := &OfflineDictionary{IFO: installer.CurrentIFO(), Source: GermanDictionarySourceInfo, Language: core.German}

	// When the word is looked up offline.
	entries, found, err := dictionary.Find(context.Background(), "Haus", core.German)

	// Then the German headword is found with its senses.
	if err != nil || !found || len(entries) != 1 || entries[0].Headword != "Haus" || entries[0].Language != core.German {
		t.Fatalf("found=%t entries=%+v err=%v", found, entries, err)
	}
	if got := entries[0].Meanings[0].Definitions[0]; !strings.HasPrefix(got, "[1] zu einem bestimmten Zweck") {
		t.Fatalf("definition %q", got)
	}
}

// germanFixtureJSONPayload returns the trimmed StarDict HTML payload for Haus.
func germanFixtureJSONPayload(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "german", "haus-stardict.html"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestGivenGermanArchiveWithWrongDigestWhenInstalledThenRefusedAndNotListed(t *testing.T) {
	// Given (S6): the download does not match its pinned SHA-256, and English is installed.
	dir := t.TempDir()
	english := fixtureInstaller(t, dir, fixtureArchiveLanguage(t, "en-en", "hello"))
	if err := english.Download(context.Background(), english.id(), nil); err != nil {
		t.Fatal(err)
	}
	archive := germanFixtureArchive(t, "Haus", germanFixtureJSONPayload(t))
	german := germanInstaller(t, dir, archive)
	german.packageOverride.SHA = strings.Repeat("0", 64)

	// When the user starts the German install.
	err := german.Download(context.Background(), german.id(), nil)

	// Then the install fails, German is not installed, and English still works.
	if err == nil {
		t.Fatal("expected checksum failure")
	}
	list, listErr := german.List(context.Background())
	if listErr != nil || len(list) != 1 || list[0].Installed {
		t.Fatalf("German listed as installed: %+v err=%v", list, listErr)
	}
	if err := english.validateInstalled(); err != nil {
		t.Fatalf("English damaged: %v", err)
	}
}

func TestGivenGermanPackageDescriptorWhenReadThenItMatchesTheApprovedPins(t *testing.T) {
	// Given (architecture pins): the German dictionary descriptor.
	p, ok := languagePackages[core.German]
	if !ok {
		t.Fatal("no German descriptor")
	}
	// Then the base, version, id, sample and pinned package match the approval.
	if p.base != "de-de" || p.version != "de-20261018" || p.id != "wiktionary-de-20261018" || p.sample != "Haus" {
		t.Fatalf("descriptor %+v", p)
	}
	want := packageMetadata{URL: "https://github.com/xxyzz/wiktionary_stardict/releases/download/20261018/de-de.tar.zst", SHA: "f7d3bba12976b516435f2842752a2ff6efe4357446cdd19ed57e0db8ad101f48", Size: 44621681}
	if p.metadata != want {
		t.Fatalf("metadata %+v", p.metadata)
	}
	if p.source.Name != "Wiktionary Deutsch-Deutsch" || p.source.Attribution != "Wiktionary contributors, CC BY-SA 4.0; compiled by xxyzz; adapted by wdict" || p.source.LicenseURL != "https://creativecommons.org/licenses/by-sa/4.0/" {
		t.Fatalf("source %+v", p.source)
	}
	if u, err := url.Parse(p.source.AdditionalURLs[0]); err != nil || u.String() != "https://xxyzz.github.io/wiktionary_stardict/" {
		t.Fatalf("additional URL %v %v", p.source.AdditionalURLs, err)
	}
}

func TestGivenGermanMnemonicsWhenWhitelistedThenPlainMnemonicsAreAcceptedAndPunctuationIsNot(t *testing.T) {
	// Given: the German table emits plain eSpeak mnemonics (no word-boundary markers).
	for _, mnemonic := range []string{"h'aUs", "'OYz@"} {
		// When the mnemonic is checked at the edge, then it is accepted.
		if !espeakMnemonicCharset.MatchString(mnemonic) {
			t.Fatalf("mnemonic %q rejected", mnemonic)
		}
	}
	// And punctuation, including the underscore and bar, stays rejected.
	for _, mnemonic := range []string{"a!b", "a?b", "a.b", "a,b", "a;b", "a$b", "a\"b", "a/b", "a_b", "a|b"} {
		if espeakMnemonicCharset.MatchString(mnemonic) {
			t.Fatalf("mnemonic %q accepted", mnemonic)
		}
	}
}

func TestGivenGermanVoicePinWhenDescribedThenItMatchesTheApprovedValues(t *testing.T) {
	// Given (S15, Q6): the pinned German Piper voice entry.
	var entry voicePackEntry
	for _, e := range voiceCatalog {
		if e.id == "de_DE-thorsten-medium" {
			entry = e
		}
	}
	// Then the model and config pins, language and licence match the approval.
	if entry.id == "" || entry.language != core.German || entry.size != 63221984 || entry.sha != "fd270eb3d1ebf91d763f8a0f949b1b1bebdfefaea18c3aaf8577dd34536e064f" {
		t.Fatalf("model pin %+v", entry)
	}
	if entry.extraSize != 6455 || entry.extraSHA != "e5bb7410dcbbcc0be6f4544f6bc66612b315ab5cb3099ec44bb46d860bc7cca9" {
		t.Fatalf("config pin %+v", entry)
	}
	if entry.url != "https://huggingface.co/rhasspy/piper-voices/resolve/0e65c26a78e9a841beb05f417d0240aca74d38cb/de/de_DE/thorsten/medium/de_DE-thorsten-medium.onnx" || entry.extraURL != entry.url+".json" {
		t.Fatalf("urls %q %q", entry.url, entry.extraURL)
	}
	if entry.source.Attribution != "Thorsten Müller, Thorsten-Voice dataset (CC0); Piper voice packaging by rhasspy" || entry.source.LicenseURL != "https://creativecommons.org/publicdomain/zero/1.0/" {
		t.Fatalf("source %+v", entry.source)
	}
}

// writeSynonymIndex adds a .syn file beside the dictionary at ifo that redirects
// word to the index position original, as StarDict alias entries do.
func writeSynonymIndex(t *testing.T, ifo, word string, original uint32) {
	t.Helper()
	var syn bytes.Buffer
	syn.WriteString(word)
	syn.WriteByte(0)
	_ = binary.Write(&syn, binary.BigEndian, original)
	if err := os.WriteFile(strings.TrimSuffix(ifo, ".ifo")+".syn", syn.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

// Index-order shapes where a folded or alias headword precedes the exact one.
// alias names the synonym that redirects to index position 0 ("" for none);
// englishFirst is the same shape's first headword for the English query "hello".
var misorderedIndexShapes = []struct {
	name         string
	first        string
	alias        string
	englishFirst string
}{
	{name: "alias", first: "Hau", alias: "Haus", englishFirst: "Hau"},
	{name: "folded", first: "Ha-us", englishFirst: "Hello-"},
}

func TestGivenGermanIndexWithFoldedOrAliasHeadwordBeforeExactWhenLookedUpThenExactComesFirst(t *testing.T) {
	for _, shape := range misorderedIndexShapes {
		t.Run(shape.name, func(t *testing.T) {
			// given: the non-exact headword precedes "Haus" in the index order.
			payload := germanFixtureJSONPayload(t)
			ifo := writeHTMLDictionary(t, [2]string{shape.first, payload}, [2]string{"Haus", payload})
			if shape.alias != "" {
				writeSynonymIndex(t, ifo, shape.alias, 0)
			}
			dictionary := &OfflineDictionary{IFO: ifo, Source: core.Source{ID: "fixture"}, Language: core.German}
			// when
			entries, found, err := dictionary.Find(context.Background(), "Haus", core.German)
			// then the exact headword leads, the other match follows.
			if err != nil || !found || len(entries) != 2 || entries[0].Headword != "Haus" || entries[1].Headword != shape.first {
				t.Fatalf("found=%t err=%v headwords=%v", found, err, headwords(entries))
			}
			if got := entries[0].Meanings[0].Definitions[0]; !strings.HasPrefix(got, "[1] zu einem bestimmten Zweck") {
				t.Fatalf("definition %q", got)
			}
		})
	}
}

func TestGivenEnglishIndexWithFoldedOrAliasHeadwordBeforeExactWhenLookedUpThenIndexOrderIsKept(t *testing.T) {
	for _, shape := range misorderedIndexShapes {
		t.Run(shape.name, func(t *testing.T) {
			// given: the same index shape as the German case, looked up in English.
			payload := fixture(t, "offline_en_hello_noun.html")
			ifo := writeHTMLDictionary(t, [2]string{shape.englishFirst, payload}, [2]string{"hello", payload})
			if shape.alias != "" {
				writeSynonymIndex(t, ifo, "hello", 0)
			}
			dictionary := &OfflineDictionary{IFO: ifo, Source: core.Source{ID: "fixture"}, Language: ""}
			// when
			entries, found, err := dictionary.Find(context.Background(), "hello", "en")
			// then English keeps the raw index order.
			if err != nil || !found || len(entries) != 2 || entries[0].Headword != shape.englishFirst || entries[1].Headword != "hello" {
				t.Fatalf("found=%t err=%v headwords=%v", found, err, headwords(entries))
			}
		})
	}
}

// germanFixtureArchiveWords builds a StarDict archive with one HTML entry per
// (word, payload) pair in index order, without a synonym index.
func germanFixtureArchiveWords(t *testing.T, pairs ...[2]string) []byte {
	t.Helper()
	var idx, data bytes.Buffer
	dz, err := dictzip.NewWriter(&data)
	if err != nil {
		t.Fatal(err)
	}
	offset := 0
	for _, p := range pairs {
		idx.WriteString(p[0] + "\x00")
		_ = binary.Write(&idx, binary.BigEndian, uint32(offset))
		_ = binary.Write(&idx, binary.BigEndian, uint32(len(p[1])))
		if _, err = dz.Write([]byte(p[1])); err != nil {
			t.Fatal(err)
		}
		offset += len(p[1])
	}
	if err = dz.Close(); err != nil {
		t.Fatal(err)
	}
	ifo := fmt.Sprintf("StarDict's dict ifo file\nversion=3.0.0\nbookname=Fixture\nwordcount=%d\nidxfilesize=%d\nsametypesequence=h\n", len(pairs), idx.Len())
	// The extractor requires a synonym file even when it holds no aliases.
	files := map[string][]byte{"de-de.ifo": []byte(ifo), "de-de.idx": idx.Bytes(), "de-de.syn": {}, "de-de.dict.dz": data.Bytes()}
	var output bytes.Buffer
	z, err := zstd.NewWriter(&output)
	if err != nil {
		t.Fatal(err)
	}
	w := tar.NewWriter(z)
	for name, content := range files {
		if err = w.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

// sameWords reports whether got holds exactly the want headwords, in any order.
func sameWords(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	seen := map[string]bool{}
	for _, word := range got {
		seen[word] = true
	}
	for _, word := range want {
		if !seen[word] {
			return false
		}
	}
	return true
}

func TestGivenGermanIndexWithSchönAndStraßeWhenSearchedThenFoldedQueriesFindBothHeadwords(t *testing.T) {
	// Given (S10): the German dictionary is installed with umlaut and eszett headwords.
	payload := germanFixtureJSONPayload(t)
	dir := t.TempDir()
	archive := germanFixtureArchiveWords(t, [2]string{"Haus", payload}, [2]string{"schon", payload}, [2]string{"Schön", payload}, [2]string{"Straße", payload})
	installer := germanInstaller(t, dir, archive)
	if err := installer.Download(context.Background(), installer.id(), nil); err != nil {
		t.Fatal(err)
	}
	dictionary := &OfflineDictionary{IFO: installer.CurrentIFO(), Source: GermanDictionarySourceInfo, Language: core.German}

	// When the folded queries are looked up offline.
	schon, schonFound, schonErr := dictionary.Find(context.Background(), "schon", core.German)
	strasse, strasseFound, strasseErr := dictionary.Find(context.Background(), "Strasse", core.German)

	// Then schon finds both umlaut headwords and Strasse finds Straße.
	if schonErr != nil || !schonFound || !sameWords(headwords(schon), "schon", "Schön") {
		t.Fatalf("schon: found=%t err=%v headwords=%v", schonFound, schonErr, headwords(schon))
	}
	if strasseErr != nil || !strasseFound || !sameWords(headwords(strasse), "Straße") {
		t.Fatalf("Strasse: found=%t err=%v headwords=%v", strasseFound, strasseErr, headwords(strasse))
	}
}

// germanWrongSizeInstaller serves a 2789-byte body against a pinned size of
// 4000. The pinned SHA-256 matches the body, so the size is the only mismatch.
func germanWrongSizeInstaller(t *testing.T, dir string) *Installer {
	t.Helper()
	body := bytes.Repeat([]byte("h"), 2789)
	sum := sha256.Sum256(body)
	return &Installer{Dir: dir, Language: core.German, packageOverride: &packageMetadata{URL: "https://example.test/de-de.tar.zst", Size: 4000, SHA: hex.EncodeToString(sum[:])}, Client: &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body)), Header: make(http.Header)}, nil
	})}}
}

func TestGivenGermanArchiveWrongSizeWhenInstalledThenRefusedAndNotListed(t *testing.T) {
	// Given (S6): the download is 2789 bytes, not the pinned size.
	german := germanWrongSizeInstaller(t, t.TempDir())

	// When the user starts the German install.
	err := german.Download(context.Background(), german.id(), nil)

	// Then the install is refused and German is not listed as installed.
	if err == nil {
		t.Fatal("expected size failure")
	}
	list, listErr := german.List(context.Background())
	if listErr != nil || len(list) != 1 || list[0].Installed {
		t.Fatalf("German listed as installed: %+v err=%v", list, listErr)
	}
}

func TestGivenInstalledEnglishWhenGermanInstallFailsThenEnglishStillLists(t *testing.T) {
	// Given (S6): English is installed and the German download is the wrong size.
	dir := t.TempDir()
	english := fixtureInstaller(t, dir, fixtureArchiveLanguage(t, "en-en", "hello"))
	if err := english.Download(context.Background(), english.id(), nil); err != nil {
		t.Fatal(err)
	}
	german := germanWrongSizeInstaller(t, dir)

	// When the German install fails.
	if err := german.Download(context.Background(), german.id(), nil); err == nil {
		t.Fatal("expected size failure")
	}

	// Then English still lists as installed.
	list, err := english.List(context.Background())
	if err != nil || len(list) != 1 || !list[0].Installed {
		t.Fatalf("English not listed as installed: %+v err=%v", list, err)
	}
}

// blockingRoundTrip never answers: it waits until the request context is done.
type blockingRoundTrip struct {
	calls atomic.Int32
}

func (b *blockingRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	b.calls.Add(1)
	<-r.Context().Done()
	return nil, r.Context().Err()
}

func TestGivenGermanProviderTimeoutWhenLookedUpThenErrorIsReturned(t *testing.T) {
	// Given (S4): the provider never answers before the deadline.
	transport := &blockingRoundTrip{}
	provider := GermanOnlineDictionary{Client: &http.Client{Transport: transport}}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	// When the word is looked up.
	_, found, err := provider.Find(ctx, "Haus", core.German)

	// Then the timeout is reported as an error, not as a miss.
	if transport.calls.Load() == 0 {
		t.Fatal("provider was never asked")
	}
	if err == nil || found {
		t.Fatalf("found=%t err=%v, want error and found=false", found, err)
	}
}

func TestGivenGermanIndexWithHäuserAndHausWhenSearchedThenDirectHeadwordComesFirst(t *testing.T) {
	// Given (S3): the index holds Haus, a folded alias hauser and the exact Häuser.
	payload := germanFixtureJSONPayload(t)
	ifo := writeHTMLDictionary(t, [2]string{"Haus", payload}, [2]string{"hauser", payload}, [2]string{"Häuser", payload})
	dictionary := &OfflineDictionary{IFO: ifo, Source: core.Source{ID: "fixture"}, Language: core.German}

	// When Häuser is looked up in the offline dictionary directly.
	entries, found, err := dictionary.Find(context.Background(), "Häuser", core.German)

	// Then the Häuser headword is the first match, found without the suggestion path.
	if err != nil || !found || len(entries) == 0 || entries[0].Headword != "Häuser" {
		t.Fatalf("found=%t err=%v headwords=%v", found, err, headwords(entries))
	}
}

func headwords(entries []core.Entry) []string {
	words := make([]string, len(entries))
	for i, entry := range entries {
		words[i] = entry.Headword
	}
	return words
}
