package core

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// germanOutcomes runs one search over the given resolver and returns every
// delivered outcome keyed by language.
func germanOutcomes(t *testing.T, resolver SourceResolver, query string) map[Language]LanguageOutcome {
	t.Helper()
	var mu sync.Mutex
	outcomes := map[Language]LanguageOutcome{}
	svc := BilingualService{Sources: resolver, Clock: fakeClock{now: time.Now()}}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := svc.Lookup(ctx, BilingualRequest{ID: "1", Query: query}, func(o LanguageOutcome) {
		mu.Lock()
		defer mu.Unlock()
		outcomes[o.Language] = o
	}); err != nil {
		t.Fatalf("lookup: %v", err)
	}
	return outcomes
}

func foundGerman(query string, language Language) ([]Entry, bool, error) {
	return []Entry{{Headword: query, Language: language, Meanings: []Meaning{{Definitions: []string{"definition"}}}}}, true, nil
}

func TestGivenFourLanguagesWhenSearchingThenEachLanguageDeliversItsOwnOutcome(t *testing.T) {
	// Given (S1, S2): every supported language has a source that finds the word.
	source := languageSource(func(_ context.Context, q string, l Language) ([]Entry, bool, error) { return foundGerman(q, l) })
	resolver := bilingualResolver{English: {Online: source}, Spanish: {Online: source}, French: {Online: source}, German: {Online: source}}

	// When a search runs.
	outcomes := germanOutcomes(t, resolver, "Haus")

	// Then each of the four languages delivers exactly one found outcome under its own key.
	if len(outcomes) != 4 {
		t.Fatalf("outcomes for %d languages, want 4: %+v", len(outcomes), outcomes)
	}
	for _, language := range []Language{English, Spanish, French, German} {
		o, ok := outcomes[language]
		if !ok || o.Language != language || o.Result.Status != Found || o.Result.Entries[0].Language != language {
			t.Fatalf("language %s outcome %+v", language, o)
		}
	}
}

func TestGivenGermanIsSlowWhenSearchingThenOtherLanguagesCompleteIndependently(t *testing.T) {
	// Given (S2): German is blocked while the other three answer at once.
	release := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	fast := languageSource(func(_ context.Context, q string, l Language) ([]Entry, bool, error) { return foundGerman(q, l) })
	slow := languageSource(func(ctx context.Context, q string, l Language) ([]Entry, bool, error) {
		select {
		case <-release:
			return foundGerman(q, l)
		case <-ctx.Done():
			return nil, false, ctx.Err()
		}
	})
	resolver := bilingualResolver{English: {Online: fast}, Spanish: {Online: fast}, French: {Online: fast}, German: {Online: slow}}
	outcomes := make(chan LanguageOutcome, 4)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	svc := BilingualService{Sources: resolver, Clock: fakeClock{now: time.Now()}}
	done := make(chan error, 1)
	go func() {
		done <- svc.Lookup(ctx, BilingualRequest{ID: "1", Query: "Haus"}, func(o LanguageOutcome) { outcomes <- o })
	}()

	// When the three fast languages have delivered.
	seen := map[Language]bool{}
	for len(seen) < 3 {
		select {
		case o := <-outcomes:
			if o.Language == German {
				t.Fatal("German delivered before it was released")
			}
			seen[o.Language] = true
		case <-ctx.Done():
			t.Fatal("fast languages were held back by German")
		}
	}

	// Then German is still pending, and the lookup completes only after it answers.
	select {
	case <-done:
		t.Fatal("lookup completed before German answered")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if o := <-outcomes; o.Language != German || o.Result.Status != Found {
		t.Fatalf("German outcome %+v", o)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestGivenNoGermanDictionaryInstalledWhenSearchingThenGermanOutcomeIsStillDelivered(t *testing.T) {
	// Given (coordinator request): no German offline index, and the online
	// German provider fails. Each case must still deliver a German outcome.
	source := languageSource(func(_ context.Context, q string, l Language) ([]Entry, bool, error) { return foundGerman(q, l) })
	failing := languageSource(func(context.Context, string, Language) ([]Entry, bool, error) {
		return nil, false, errors.New("offline")
	})
	tests := []struct {
		name   string
		online DictionarySource
		want   LookupStatus
	}{
		{name: "provider answers with no entry", online: languageSource(func(context.Context, string, Language) ([]Entry, bool, error) { return nil, false, nil }), want: NotFound},
		{name: "provider fails", online: failing, want: SourceUnavailable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resolver := bilingualResolver{English: {Online: source}, Spanish: {Online: source}, French: {Online: source}, German: {Offline: nil, Online: tc.online}}

			// When a search runs.
			outcomes := germanOutcomes(t, resolver, "Haus")

			// Then the German outcome is delivered with a status, not silence or an error.
			o, ok := outcomes[German]
			if !ok || o.Result.Status != tc.want {
				t.Fatalf("German outcome %+v, want status %v", o, tc.want)
			}
		})
	}
}

func TestGivenGermanRetryWhenRequestedThenOnlyGermanIsQueried(t *testing.T) {
	// Given (F6 retry): RetryLanguage accepts German and queries only German.
	var queried []Language
	var mu sync.Mutex
	source := languageSource(func(_ context.Context, q string, l Language) ([]Entry, bool, error) {
		mu.Lock()
		queried = append(queried, l)
		mu.Unlock()
		return foundGerman(q, l)
	})
	svc := BilingualService{Sources: bilingualResolver{English: {Online: source}, German: {Online: source}}, Clock: fakeClock{now: time.Now()}}
	var delivered []LanguageOutcome

	// When German is retried for the same search.
	err := svc.RetryLanguage(context.Background(), BilingualRequest{ID: "1", Query: "Haus"}, German, func(o LanguageOutcome) { delivered = append(delivered, o) })

	// Then one German outcome is delivered and no other language is queried.
	if err != nil || len(delivered) != 1 || delivered[0].Language != German || !reflect.DeepEqual(queried, []Language{German}) {
		t.Fatalf("err=%v delivered=%+v queried=%v", err, delivered, queried)
	}
}

func TestGivenLanguagePreferenceWhenCheckedThenOnlyTheFourCodesAreAccepted(t *testing.T) {
	// Given (S11, backend part): the approved language list.
	if want := []Language{English, Spanish, French, German}; !reflect.DeepEqual(SupportedLanguages, want) {
		t.Fatalf("SupportedLanguages = %v, want %v", SupportedLanguages, want)
	}
	// When each saved value is checked: then only the four codes pass.
	for _, value := range []Language{"de", "en", "es", "fr"} {
		if !IsSupportedLanguage(value) {
			t.Fatalf("%q rejected", value)
		}
	}
	for _, value := range []Language{"it", "DE", "", "de-DE"} {
		if IsSupportedLanguage(value) {
			t.Fatalf("%q accepted", value)
		}
	}
	// And RetryLanguage rejects an unsupported code without querying a source.
	svc := BilingualService{Sources: bilingualResolver{}}
	if err := svc.RetryLanguage(context.Background(), BilingualRequest{Query: "word"}, "DE", func(LanguageOutcome) {}); err == nil {
		t.Fatal("expected unsupported language error for DE")
	}
}

func TestGivenGermanMissWhenSuggestingThenSuffixBasesMustBeInstalledHeadwords(t *testing.T) {
	// Given (S3): German suffix rules with an installed index.
	tests := []struct {
		name  string
		query string
		words []string
		want  []string
	}{
		{name: "Hauses finds Haus", query: "Hauses", words: []string{"Haus", "Hund"}, want: []string{"Haus"}},
		{name: "Männer finds Mann", query: "Männer", words: []string{"Mann"}, want: []string{"Mann"}},
		{name: "Häuser finds Haus through the umlaut fold", query: "Häuser", words: []string{"Haus"}, want: []string{"Haus"}},
		{name: "ging has no suggestion", query: "ging", words: []string{"gehen", "Haus"}, want: nil},
		{name: "no headword means no suggestion", query: "Hauses", words: []string{"Hund"}, want: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			index := &fakeAlternativesIndex{words: tc.words}
			svc := AlternativesService{Index: index}

			// When the suggestion pass runs for a German miss.
			result, err := svc.FindAlternatives(context.Background(), AlternativesRequest{SearchID: "1", Attempt: 1, Query: tc.query, Language: German})

			// Then only verified headwords appear as base forms.
			if err != nil || result.Status != AlternativesReady {
				t.Fatalf("result %+v err %v", result, err)
			}
			if !reflect.DeepEqual(result.BaseForms, tc.want) && !(len(result.BaseForms) == 0 && len(tc.want) == 0) {
				t.Fatalf("base forms %v, want %v", result.BaseForms, tc.want)
			}
		})
	}
}

func TestGivenManyGermanBaseFormsWhenSuggestingThenAtMostFiveAreShown(t *testing.T) {
	// Given (S3, cap): seven installed headwords that all fold to the base haus.
	index := &fakeAlternativesIndex{words: []string{"Haus", "haus", "HAUS", "Häus", "hAus", "HaUs", "haUs"}}
	svc := AlternativesService{Index: index}

	// When the suggestion pass runs for Hauses.
	result, err := svc.FindAlternatives(context.Background(), AlternativesRequest{SearchID: "1", Attempt: 1, Query: "Hauses", Language: German})

	// Then no more than five base forms are shown.
	if err != nil || result.Status != AlternativesReady || len(result.BaseForms) == 0 || len(result.BaseForms) > 5 {
		t.Fatalf("result %+v err %v", result, err)
	}
}

func TestGivenGermanFoldWhenMatchingThenUmlautsAndEszettShareOneKey(t *testing.T) {
	// Given (S10): the shared fold is unchanged (Q4).
	// When German spellings are folded.
	// Then Schön and schon share a key, Straße and Strasse share a key, and
	// the suggestion fold maps Häuser to hauser.
	if FoldWord("Schön") != FoldWord("schon") {
		t.Fatalf("FoldWord(Schön)=%q FoldWord(schon)=%q", FoldWord("Schön"), FoldWord("schon"))
	}
	if FoldWord("Straße") != FoldWord("Strasse") {
		t.Fatalf("FoldWord(Straße)=%q FoldWord(Strasse)=%q", FoldWord("Straße"), FoldWord("Strasse"))
	}
	if got := alternativeFold("Häuser"); got != "hauser" {
		t.Fatalf("alternativeFold(Häuser)=%q", got)
	}
}

func TestGivenGermanSuggestionsDeadlineWhenPassedThenTimedOutWithNoCandidates(t *testing.T) {
	// Given (S9): the headword scan never finishes within its 2 s deadline.
	index := &blockingAlternativesIndex{}
	svc := AlternativesService{Index: index}

	// When the suggestion pass runs for a German miss.
	result, err := svc.FindAlternatives(context.Background(), AlternativesRequest{SearchID: "1", Attempt: 1, Query: "Hauses", Language: German})

	// Then the status is timed out and no partial list is returned.
	if err != nil || result.Status != AlternativesTimedOut || len(result.BaseForms) != 0 || len(result.Spelling) != 0 {
		t.Fatalf("result %+v err %v", result, err)
	}
}

func TestGivenGermanIndexFailureWhenSuggestingThenUnavailableWithNoCandidates(t *testing.T) {
	// Given (S9): the headword scan fails.
	index := &fakeAlternativesIndex{words: []string{"Haus"}, scanErr: errors.New("read failed")}
	svc := AlternativesService{Index: index}

	// When the suggestion pass runs for a German miss.
	result, err := svc.FindAlternatives(context.Background(), AlternativesRequest{SearchID: "1", Attempt: 1, Query: "Hauses", Language: German})

	// Then the result is unavailable with no candidates.
	if err != nil || result.Status != AlternativesUnavailable || len(result.BaseForms) != 0 {
		t.Fatalf("result %+v err %v", result, err)
	}
}

func TestGivenSupersededGermanSearchWhenSourceAnswersLateThenNoOutcomeIsDelivered(t *testing.T) {
	// Given (S12): a German lookup is running when a newer search starts.
	started := make(chan struct{})
	source := languageSource(func(ctx context.Context, _ string, _ Language) ([]Entry, bool, error) {
		close(started)
		<-ctx.Done()
		return nil, false, ctx.Err()
	})
	svc := BilingualService{Sources: bilingualResolver{German: {Online: source}}, Clock: fakeClock{now: time.Now()}}
	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	var delivered []LanguageOutcome
	done := make(chan error, 1)
	go func() {
		done <- svc.RetryLanguage(ctx, BilingualRequest{ID: "old", Query: "Haus"}, German, func(o LanguageOutcome) {
			mu.Lock()
			delivered = append(delivered, o)
			mu.Unlock()
		})
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("German lookup never started")
	}

	// When the newer search cancels the older work.
	cancel()

	// Then the older German work returns without delivering an outcome.
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled German lookup did not return")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(delivered) != 0 {
		t.Fatalf("superseded German outcome delivered: %+v", delivered)
	}
}

// blockingAlternativesIndex waits for the context deadline before it returns.
type blockingAlternativesIndex struct{}

func (blockingAlternativesIndex) VerifyHeadword(context.Context, string, Language) (string, bool, error) {
	return "", false, nil
}
func (blockingAlternativesIndex) IterateHeadwords(ctx context.Context, _ Language, _ func(string) error) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestGivenGermanVoiceInstalledWhenPlayedThenPiperSpeaksTheNormalizedIPA(t *testing.T) {
	// Given (S16): the German Piper voice is installed and Haus is transcribed
	// with the non-syllabic mark that the voice inventory does not carry.
	piper := &fakePiper{output: []byte(wavBytes)}
	voices := &fakeVoices{available: true}
	s := piperService(piper, voices)

	// When the user plays the pronunciation.
	result := s.Play(context.Background(), PlayRequest{Text: "/ˈhaʊ̯s/", Language: German, Headword: "Haus"})

	// Then Piper receives the normalised German phone sequence and speaks it.
	if len(piper.calls) != 1 || piper.calls[0].language != German || piper.calls[0].ipa != "hˈaʊs" {
		t.Fatalf("piper calls %+v", piper.calls)
	}
	if len(voices.calls) != 0 || result.Source != PlayPiper || result.Audio == "" {
		t.Fatalf("result %+v eSpeak calls %+v", result, voices.calls)
	}
}

func TestGivenGermanPiperFailsWhenPlayedThenEspeakSpeaksTheGermanMnemonics(t *testing.T) {
	// Given (S7, S16): Piper fails for Haus; the eSpeak German voice is available.
	piper := &fakePiper{err: errors.New("piper exited 1")}
	voices := &fakeVoices{available: true, outputs: phonemeResult("de", "h'aUs")}
	s := piperService(piper, voices)

	// When the user plays the pronunciation.
	result := s.Play(context.Background(), PlayRequest{Text: "/ˈhaʊ̯s/", Language: German, Headword: "Haus"})

	// Then eSpeak speaks the German mnemonics with the German voice.
	if result.Source != PlayVoice || result.Voice != "de" || result.Audio == "" || result.Message != "" {
		t.Fatalf("result %+v voice calls %+v", result, voices.calls)
	}
}

func TestGivenGermanPiperAndEspeakFailWhenPlayedThenSpellingOnlyOutcomeAndNoAudio(t *testing.T) {
	// Given (S7, F4): Piper fails for Haus and the eSpeak German voice fails
	// too; both engines are available, so the failure is not a missing voice.
	piper := &fakePiper{err: errors.New("piper exited 1")}
	voices := &fakeVoices{available: true}
	s := piperService(piper, voices)

	// When the user plays the German pronunciation.
	result := s.Play(context.Background(), PlayRequest{Text: "/ˈhaʊ̯s/", Language: German, Headword: "Haus"})

	// Then the playback reports the verbatim failure copy as a result, not an
	// error, with no audio; the definition is not part of the playback result.
	if result.Message != CopyNoSynthesis || result.Source != "" || result.Audio != "" || result.Played {
		t.Fatalf("result %+v", result)
	}
	if len(piper.calls) != 1 || len(voices.calls) == 0 {
		t.Fatalf("piper calls %+v eSpeak calls %+v", piper.calls, voices.calls)
	}
	if last := voices.calls[len(voices.calls)-1]; last.phonemes || last.voice != "de" || last.text != "Haus" {
		t.Fatalf("last eSpeak call %+v, want the headword in the German voice", last)
	}
}

func TestGivenGermanIPAWhenPiperNormalizesThenUnspeakablePhonesAreRejected(t *testing.T) {
	// Given (S16): a glottal stop has no training data for the German voice.
	if got, ok := NormalizePiperIPA(German, "ˈʔaʊs"); ok {
		t.Fatalf("glottal stop accepted as %q", got)
	}
	// And an ordinary German transcription keeps its trained phones and stress.
	if got, ok := NormalizePiperIPA(German, "ʃtɾˈɑːsə"); !ok || got != "ʃtɾˈɑːsə" {
		t.Fatalf("Straße normalised to %q ok=%t", got, ok)
	}
	if got, ok := NormalizePiperIPA(German, "ˈʁaːt"); !ok || got != "rˈaːt" {
		t.Fatalf("Rat normalised to %q ok=%t", got, ok)
	}
}

func TestGivenGermanWordWithCedillaWhenNormalizedForPiperThenItIsSpeakable(t *testing.T) {
	// Given (S16): reich is transcribed with ç, which NFD splits into c plus the
	// cedilla; the voice speaks plain c, so the word must not fall back to eSpeak.
	// When the German IPA is normalised for Piper.
	got, ok := NormalizePiperIPA(German, "/ʁaɪ̯ç/")

	// Then it is accepted as r, stress, a, ɪ, then c and the combining cedilla.
	if !ok || got != "rˈaɪç" {
		t.Fatalf("reich normalised to %q ok=%t", got, ok)
	}
}

func TestGivenGermanTranscriptionWhenConvertedThenEspeakTableCoversWiktionaryNotation(t *testing.T) {
	// Given (S7): Wiktionary transcriptions as the dictionary ships them.
	tests := map[string]string{
		"ˈhaʊ̯s":   "h'aUs",
		"ˈɔɪ̯zɐ":   "'OYz@",
		"ʃtɾˈɑːsə": "Str'A:s@",
		"ˈʃøːn":    "S'Y:n",
		"ˈɪç":      "'IC",
		"ˈbɛːɾ":    "b'E:r",
	}
	for ipa, want := range tests {
		// When the IPA is converted, then every symbol maps and the mnemonic matches.
		got, ok := IPAToMnemonics(German, stripNonPhonemic(ipa))
		if !ok || got != want {
			t.Fatalf("IPAToMnemonics(%q) = %q, %t; want %q", ipa, got, ok, want)
		}
	}
}

func TestGermanMnemonicTableMatchesInstalledEspeakNG(t *testing.T) {
	// Golden (S7): the German table reproduces espeak-ng's own German output.
	binary, err := exec.LookPath("espeak-ng")
	if err != nil {
		t.Skip("espeak-ng not installed: German golden tests skipped")
	}
	for _, word := range []string{"Haus", "Häuser", "ich", "Mann", "Männer", "Straße", "schön", "Bär", "Tschüss", "Abend", "Ei", "Ohr", "Eule", "Auto", "Bahn", "Bett", "Blume", "Brot", "Buch", "Dach", "Fisch", "Frau", "Fuß", "Garten", "Geld", "Glück", "Hand", "Hund", "Kaffee", "Katze", "Kirsche", "Küche", "Löwe", "Milch", "Mund", "Nacht", "Name", "Ofen", "Papier", "Pferd", "Schiff", "Schnee", "Schuh", "Sonne", "Stadt", "Tisch", "Tür", "Vogel", "Wasser", "Welt", "Zeit", "Österreich", "Bücher", "Sprache", "Wirtschaft", "Gebäude", "Euro", "Mädchen", "Chemie", "Garage", "Jacke", "Pizza", "Regen", "Strand", "Stern", "Wagen"} {
		ipa, err := exec.Command(binary, "-v", "de", "-q", "--ipa", word).Output()
		if err != nil {
			t.Fatalf("espeak-ng --ipa %s: %v", word, err)
		}
		mnemonics, err := exec.Command(binary, "-v", "de", "-q", "-x", word).Output()
		if err != nil {
			t.Fatalf("espeak-ng -x %s: %v", word, err)
		}
		espeakIPA := strings.NewReplacer("‍", "", "\n", "").Replace(string(ipa))
		// espeak-ng shows the uvular and the alveolar R both as IPA r, so the
		// comparison folds R into r; the table maps the Wiktionary uvular ʁ to R.
		// The shared converter marks secondary stress with ' as it does for the
		// other languages, so espeak's , is compared as '.
		want := strings.NewReplacer("_!", "", "_|", "", "_", "", ",", "'", "|", "", "\n", "", "R", "r").Replace(string(mnemonics))
		got, ok := IPAToMnemonics(German, espeakIPA)
		if !ok || got != want {
			t.Fatalf("%s: IPAToMnemonics(%q) = %q, %t; espeak-ng -x = %q", word, espeakIPA, got, ok, want)
		}
	}
}
