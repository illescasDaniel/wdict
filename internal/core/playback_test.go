package core

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"log"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// Verbatim failure copies (C6). The tests assert them byte for byte.
const (
	copyNoSource    = "No recording, and eSpeak-NG is not installed. Install eSpeak-NG (or use the AppImage build) to hear this transcription."
	copyNoSynthesis = "Could not synthesise this pronunciation."
)

// voiceCall records one synthesis attempt: phonemes marks the mnemonic mode
// (C5, revision 3); text marks the plain-text headword fallback (F4).
type voiceCall struct {
	phonemes bool
	voice    string
	text     string
}

type fakeVoices struct {
	available bool
	outputs   map[voiceCall][]byte
	errs      map[voiceCall]error
	calls     []voiceCall
}

func (f *fakeVoices) Available() bool { return f.available }
func (f *fakeVoices) SpeakPhonemes(_ context.Context, voice, mnemonics string) ([]byte, error) {
	call := voiceCall{phonemes: true, voice: voice, text: mnemonics}
	return f.speak(call)
}
func (f *fakeVoices) SpeakText(_ context.Context, voice, text string) ([]byte, error) {
	call := voiceCall{phonemes: false, voice: voice, text: text}
	return f.speak(call)
}

func (f *fakeVoices) speak(call voiceCall) ([]byte, error) {
	f.calls = append(f.calls, call)
	if err, ok := f.errs[call]; ok {
		return nil, err
	}
	if data, ok := f.outputs[call]; ok {
		return data, nil
	}
	return nil, errNoFakeOutput{call}
}

type errNoFakeOutput struct{ call voiceCall }

func (e errNoFakeOutput) Error() string {
	return "no fake output for " + e.call.voice + "/" + e.call.text
}

func service(voices *fakeVoices) *PronunciationAudioService {
	return &PronunciationAudioService{Voices: voices}
}

const wavBytes = "WAVDATA"

// audibleWAV is a valid PCM WAV with audible samples, as eSpeak writes it.
var audibleWAV = pcmWAV(0, 8000, -8000, 8000)

func spellingVoiceResult(voice, text string) map[voiceCall][]byte {
	return map[voiceCall][]byte{{voice: voice, text: text}: audibleWAV}
}

func voiceResult(voice, text string) map[voiceCall][]byte {
	return map[voiceCall][]byte{{voice: voice, text: text}: []byte(wavBytes)}
}

func phonemeResult(voice, mnemonics string) map[voiceCall][]byte {
	return map[voiceCall][]byte{{phonemes: true, voice: voice, text: mnemonics}: []byte(wavBytes)}
}

func TestVoiceForAccentMapsAccentNamesToEspeakVoices(t *testing.T) {
	for name, want := range map[string]string{
		"General American":       "en-us",
		"US":                     "en-us",
		"Received Pronunciation": "en-gb",
		"UK":                     "en-gb",
		"Australia":              "en-au",
		"New Zealand":            "en-nz",
		"Canada":                 "en-ca",
		"Ireland":                "en-ie",
		"South Africa":           "en-za",
		"general american":       "en-us", // case-insensitive
		"CANADA":                 "en-ca",
		"UK, dialectal":          "en-gb", // qualifiers ignored
		"US, Canada, dialectal":  "en-us",
	} {
		t.Run(name, func(t *testing.T) {
			if got := VoiceForAccent(English, name); got != want {
				t.Fatalf("got %q", got)
			}
		})
	}
}

func TestVoiceForAccentMapsFlagLabelsToEspeakVoices(t *testing.T) {
	for flags, want := range map[string]string{
		"🇺🇸": "en-us",
		"🇬🇧": "en-gb",
		"🇦🇺": "en-au",
		"🇳🇿": "en-nz",
		"🇨🇦": "en-ca",
		"🇮🇪": "en-ie",
		"🇿🇦": "en-za",
	} {
		t.Run(flags, func(t *testing.T) {
			if got := VoiceForAccent(English, flags); got != want {
				t.Fatalf("got %q", got)
			}
		})
	}
	if got := VoiceForAccent(English, "🇺🇸🇬🇧"); got != "en-us" { // generic → language default
		t.Fatalf("generic got %q", got)
	}
}

func TestVoiceForAccentUsesLanguageDefaults(t *testing.T) {
	// (S3): no label and an unknown accent part give the language default.
	if got := VoiceForAccent(English, ""); got != "en-us" {
		t.Fatalf("english default got %q", got)
	}
	if got := VoiceForAccent(Spanish, ""); got != "es" {
		t.Fatalf("spanish default got %q", got)
	}
	if got := VoiceForAccent(English, "Northumbria"); got != "en-us" {
		t.Fatalf("unknown accent got %q", got)
	}
}

func TestIPAToMnemonicsCoversEveryTableEntry(t *testing.T) {
	for _, language := range []Language{English, Spanish} {
		table, ok := MnemonicTable(language)
		if !ok {
			t.Fatalf("no mnemonic table for %s", language)
		}
		for ipa, want := range table {
			t.Run(string(language)+"/"+ipa, func(t *testing.T) {
				got, ok := IPAToMnemonics(language, ipa)
				if !ok || got != want {
					t.Fatalf("got %q (%v), want %q", got, ok, want)
				}
			})
		}
	}
}

func TestIPAToMnemonicsMatchesLongestFirst(t *testing.T) {
	// (C5, revision 3): two-symbol entries win over their prefixes.
	for ipa, want := range map[string]string{
		"ɜː": "3:", // before ɜ→3
		"əʊ": "oU", // not @U
		"eɪ": "eI", // not EI
		"ɑː": "A:", // bare ɑ has no entry: the pair is required
	} {
		t.Run(ipa, func(t *testing.T) {
			got, ok := IPAToMnemonics(English, ipa)
			if !ok || got != want {
				t.Fatalf("got %q (%v), want %q", got, ok, want)
			}
		})
	}
}

// engineCanonicalWords pairs Wiktionary-style IPA with the engine's own
// canonical mnemonic stream (`espeak-ng -v en-gb -q -x <word>`, espeak-ng
// 1.52, this machine, 2026-11-13). They encode the vowels the engine really
// uses — the per-entry echo oracle cannot catch a wrong-but-parseable
// phoneme, which is exactly how ɒ→Q shipped sounding wrong. The comparison
// ignores stress markers: the engine inserts its default stress even when
// the IPA has none (stress from IPA marks is covered by the dedicated
// stress tests), and words whose canonical diverges from the shown IPA
// through engine allophony (e.g. cinco's ŋ canonicalised to n) are excluded.
func TestIPAToMnemonicsMatchesTheEngineCanonical(t *testing.T) {
	normalize := func(s string) string { return strings.ReplaceAll(s, "'", "") }
	for _, tc := range []struct {
		language Language
		ipa      string
		want     string
	}{
		{English, "/ˈnɒl.ɪdʒ/", "n'0lIdZ"}, // knowledge
		{English, "/kæt/", "k'at"},         // cat
		{English, "/ˈθɔːt/", "T'O:t"},      // thought
		{English, "/strʌt/", "str'Vt"},     // strut
		{English, "/nɜːs/", "n'3:s"},       // nurse
		{English, "/kɪt/", "k'It"},         // kit
		{English, "/fliːs/", "fl'i:s"},     // fleece
		{English, "/drɛs/", "dr'Es"},       // dress
		{English, "/fʊt/", "f'Ut"},         // foot
		{English, "/ɡuːs/", "g'u:s"},       // goose
		{English, "/tʃiːz/", "tS'i:z"},     // cheese
		{English, "/dʒʌdʒ/", "dZ'VdZ"},     // judge
		{English, "/ˈθɪn/", "T'In"},        // thin
		{English, "/ðɪs/", "D'Is"},         // this
		{English, "/ˈsɪŋ/", "s'IN"},        // sing
		{English, "/ˈʃɪp/", "S'Ip"},        // ship
		{English, "/ˈvɪʒən/", "v'IZ@n"},    // vision
		{English, "/ˈkwaɪ.ə/", "kw'aI@"},   // choir
		{English, "/həˈləʊ/", "h@l'oU"},    // hello
		{English, "/deɪ/", "d'eI"},         // day
		{English, "/kɔɪn/", "k'OIn"},       // coin
		{English, "/haʊs/", "h'aUs"},       // house
		{English, "/skwɛə/", "skw'e@"},     // square
		{English, "/kjʊə/", "kj'U@"},       // cure
		{Spanish, "[ˈola]", "'ola"},        // hola
	} {
		t.Run(string(tc.language)+"/"+tc.ipa, func(t *testing.T) {
			got, ok := IPAToMnemonics(tc.language, tc.ipa)
			if !ok || normalize(got) != normalize(tc.want) {
				t.Fatalf("got %q (%v), want %q", got, ok, tc.want)
			}
		})
	}
}

func TestVowelMnemonicsStayInsideTheTables(t *testing.T) {
	// the stress anchoring treats these values as vowels; every one of them
	// must be a table value, or stress would anchor to nothing
	for _, language := range []Language{English, Spanish} {
		table, ok := MnemonicTable(language)
		if !ok {
			t.Fatalf("no mnemonic table for %s", language)
		}
		values := make(map[string]bool, len(table))
		for _, mnemonic := range table {
			values[mnemonic] = true
		}
		for mnemonic := range ipaVowelMnemonics[language] {
			if !values[mnemonic] {
				t.Fatalf("%s: vowel mnemonic %q is not in the table", language, mnemonic)
			}
		}
	}
}

func TestIPAToMnemonicsPlacesStressBeforeTheStressedVowel(t *testing.T) {
	// (C5, revision 3, engine-canonical style): the marker anchors to the
	// next vowel, never to an onset consonant (word → w'3:d, hola → 'ola)
	for ipa, want := range map[string]string{
		"ˈwɝːd": "w'3:d",
		"ˌwɝːd": "w'3:d", // secondary stress uses the same marker
		"ˈola":  "'ola",
	} {
		t.Run(ipa, func(t *testing.T) {
			language := English
			if want == "'ola" {
				language = Spanish
			}
			got, ok := IPAToMnemonics(language, ipa)
			if !ok || got != want {
				t.Fatalf("got %q (%v), want %q", got, ok, want)
			}
		})
	}
}

func TestIPAToMnemonicsDropsSyllableDots(t *testing.T) {
	if got, ok := IPAToMnemonics(English, "bʌt.ə"); !ok || got != "bVt@" {
		t.Fatalf("got %q (%v)", got, ok)
	}
	if got, ok := IPAToMnemonics(Spanish, "ˈpla.ʝa"); !ok || got != "pl'aJa" {
		t.Fatalf("got %q (%v)", got, ok)
	}
}

func TestIPAToMnemonicsCollapsesWhitespace(t *testing.T) {
	// multi-word IPA keeps one space; runs collapse and edges trim.
	if got, ok := IPAToMnemonics(English, "ˈhɛloʊ  ˈwɜːld"); !ok || got != "h'EloU w'3:ld" {
		t.Fatalf("got %q (%v)", got, ok)
	}
	if got, ok := IPAToMnemonics(English, "\t a  b \n"); !ok || got != "a b" {
		t.Fatalf("got %q (%v)", got, ok)
	}
}

func TestIPAToMnemonicsMergesTheLengthMark(t *testing.T) {
	// ː merges with the preceding vowel mnemonic (C5, revision 3).
	for ipa, want := range map[string]string{
		"iː": "i:", "uː": "u:", "ɜː": "3:", "ɑː": "A:", "ɔː": "O:", // table pairs
		"ɝː":   "3:",   // already long: the mark is consumed
		"ɛː":   "E:",   // generic merge on a table vowel
		"wɝ:d": "w3:d", // ASCII colon behaves like ː
	} {
		t.Run(ipa, func(t *testing.T) {
			got, ok := IPAToMnemonics(English, ipa)
			if !ok || got != want {
				t.Fatalf("got %q (%v), want %q", got, ok, want)
			}
		})
	}
	if _, ok := IPAToMnemonics(English, "tː"); ok {
		t.Fatal("ː merged with a consonant")
	}
	if _, ok := IPAToMnemonics(English, "ːd"); ok {
		t.Fatal("bare ː converted")
	}
}

func TestIPAToMnemonicsRejectsUnmappableSymbols(t *testing.T) {
	// (S7): any symbol outside the language's table fails the conversion, so
	// the caller falls back to the headword.
	for _, tc := range []struct {
		language Language
		ipa      string
	}{
		{English, "ø"}, // not in the en table (combining marks are stripped before conversion)
		{English, "β"}, // Spanish-only symbol
		{Spanish, "ɑː"},
		{Spanish, "ø"},
		{English, ""},
		{English, "   "},
		{English, "..."}, // everything dropped → nothing to speak
		{English, "/"},
	} {
		t.Run(string(tc.language)+"/"+tc.ipa, func(t *testing.T) {
			if got, ok := IPAToMnemonics(tc.language, tc.ipa); ok {
				t.Fatalf("converted %q to %q", tc.ipa, got)
			}
		})
	}
	if _, ok := IPAToMnemonics(Language("de"), "aɪ"); ok {
		t.Fatal("language without a table converted")
	}
}

func TestIPAToMnemonicsStripsTheDelimiters(t *testing.T) {
	if got, ok := IPAToMnemonics(English, "/wɝːd/"); !ok || got != "w3:d" {
		t.Fatalf("got %q (%v)", got, ok)
	}
	if got, ok := IPAToMnemonics(Spanish, "[ˈola]"); !ok || got != "'ola" {
		t.Fatalf("got %q (%v)", got, ok)
	}
}

func TestStripNonPhonemic(t *testing.T) {
	// eSpeak's mnemonic converter cannot represent diacritics, so notation and
	// marks are stripped only on that fallback path.
	for in, want := range map[string]string{
		"ˈvɛd͡ʒ.tə.bəl": "ˈvɛdʒtəbəl",
		"[ẽnˈrike]":     "[enˈrike]",
		"bʌtn̩":         "bʌtən",
		"ˈteɪbl̩":       "ˈteɪbəl",
		"ˈbʌt.ən":       "ˈbʌtən",
		"wɜːd":          "wɜːd",
		"":              "",
	} {
		if got := stripNonPhonemic(in); got != want {
			t.Fatalf("%q: got %q", in, got)
		}
	}
}

func TestNormalizePiperIPA(t *testing.T) {
	// Piper's raw phone inventory expects stress on the vowel; dots and tie
	// bars are IPA notation, while nasalization and syllabicity are phonemic.
	for _, tc := range []struct {
		language Language
		input    string
		want     string
	}{
		{English, "/ˈvɛd͡ʒ.tə.bəl/", "vˈɛdʒtəbəl"},
		{English, "/ˈteɪbl̩/", "tˈeɪbəl"},
		{English, "[ˈteɪbɫ̩]", "tˈeɪbəɫ"},
		{English, "ˈbʌtn̩", "bˈʌtən"},
		{English, "ˌɪnˈkriːs", "ˌɪnkrˈiːs"},
		{English, "/ˈɡᵻvən/", "ɡˈᵻvən"},
		// word-initial ə → ɐ (post-0.8.0 fix: "appearance" lost its start —
		// the voices are trained on eSpeak output, which writes ɐ there and
		// renders a word-initial ə as near-silence); mid-word ə stays
		{English, "/əˈpiɹ.əns/", "ɐpˈiɹəns"},
		{English, "/əˈbaʊt/", "ɐbˈaʊt"},
		{English, "/əˈpɪə.ɹəns/", "ɐpˈɪəɹəns"},
		{English, "/bəˈnɑnə/", "bənˈɑnə"},
		// superscript nasal release is spoken as n
		{English, "/ˈwɛdⁿnz.deɪ/", "wˈɛdnzdeɪ"},
		// stress-less transcriptions gain the default primary stress eSpeak's
		// own output always carries (eight → 'eIt): unstressed feeds render
		// weakly or garble
		{English, "/eɪt/", "ˈeɪt"},
		{English, "/kæt/", "kˈæt"},
		{English, "/oʊk/", "ˈoʊk"},
		{Spanish, "sol", "sˈol"},
		// Indian-English retroflex series folds to the nearest standard phone
		{English, "/eʈ/", "ˈet"},
		{English, "/ɛ(j)ʈ/", "ˈɛ(j)t"},
		// precomposed umlaut vowels fold to the base vowel (out /ˈäʊ̯t/)
		{English, "/ˈäʊ̯t/", "ˈaʊ̯t"},
		// affix hyphens are notation (it /-aɪt/)
		{English, "/-aɪt/", "ˈaɪt"},
		// Preserve the GB and US GOAT transcriptions independently.
		{English, "/ðəʊ/", "ðˈəʊ"},
		{English, "/ðoʊ/", "ðˈoʊ"},
		{English, "/əʊk/", "ˈəʊk"},
		{English, "/ˈəʊld/", "ˈəʊld"},
		{English, "/sləʊ/", "slˈəʊ"},
		// multi-word IPA is real dictionary data: whitespace feeds as one
		// space (the voice maps carry it), marked words keep their stress
		{English, "/ˈfæt ˈfɪŋɡə/", "fˈæt fˈɪŋɡə"},
		// and a stress-less stream gains one stress per word (eSpeak's phrase
		// output stresses every word: to say nothing of → t@ s'eI n'VTIN Vv)
		{English, "/aʊt tɒp/", "ˈaʊt tˈɒp"},
		{English, "/aɪ piː siː siː/", "ˈaɪ pˈiː sˈiː sˈiː"},
		{Spanish, "poɾ ke", "pˈoɾ kˈe"},
		// the liaison tie ‿ is notation (wɪ‿ðə): the joined sounds flow as
		// one prosodic word
		{English, "/wɪ‿ðə/", "wˈɪðə"},
		{Spanish, "[ẽnˈrike]", "ẽnrˈike"},
		{Spanish, "ˈẽn", "ˈẽn"},
	} {
		got, ok := NormalizePiperIPA(tc.language, tc.input)
		if !ok || got != tc.want {
			t.Errorf("NormalizePiperIPA(%s, %q) = %q (%v), want %q", tc.language, tc.input, got, ok, tc.want)
		}
	}
	// phones no engine of the language speaks are rejected so playback falls
	// back instead of synthesising untrained noise (the voice maps carry
	// every IPA symbol — e.g. the click ǂ — but no voice was trained on them)
	for _, input := range []string{"ˈ", "ˈˌa", "/eǂ/", "/ɓa/", "ǂ", "ǃ"} {
		if got, ok := NormalizePiperIPA(English, input); ok {
			t.Errorf("NormalizePiperIPA(%q) = %q, want rejection", input, got)
		}
	}
	if got, ok := NormalizePiperIPA(Language("de"), "ˈwort"); ok {
		t.Errorf("unsupported language converted to %q", got)
	}
}

func TestGivenTieBarredTranscriptionWhenPlayedThenTheConversionSucceeds(t *testing.T) {
	// (post-handoff fixes, sdd/audio-pronunciation.html): the real offline
	// "vegetable" items carry the d͡ʒ tie and syllable dots — they must be
	// spoken via the mnemonic conversion, not the headword fallback
	voices := &fakeVoices{available: true, outputs: phonemeResult("en-gb", "v'EdZt@b@l")}
	s := service(voices)
	result := s.Play(context.Background(), PlayRequest{
		Text: "/ˈvɛd͡ʒ.tə.bəl/", Label: "🇬🇧", LabelTitle: "Received Pronunciation", Language: English, Headword: "vegetable",
	})
	want := "data:audio/wav;base64," + base64.StdEncoding.EncodeToString([]byte(wavBytes))
	if result.Audio != want || result.Source != PlayVoice {
		t.Fatalf("got %+v", result)
	}
	if len(voices.calls) != 1 || voices.calls[0] != (voiceCall{phonemes: true, voice: "en-gb", text: "v'EdZt@b@l"}) {
		t.Fatalf("voice calls %+v", voices.calls)
	}
}

func TestGivenNasalisedTranscriptionWhenPlayedThenTheConversionSucceeds(t *testing.T) {
	// the real offline "Enrique" item is [ẽnˈrike] — the nasal tilde is
	// notation; the conversion now speaks it instead of falling back
	voices := &fakeVoices{available: true, outputs: phonemeResult("es", "enr'ike")}
	s := service(voices)
	result := s.Play(context.Background(), PlayRequest{
		Text: "[ẽnˈrike]", Language: Spanish, Headword: "Enrique",
	})
	if result.Audio == "" || result.Source != PlayVoice {
		t.Fatalf("got %+v", result)
	}
	if len(voices.calls) != 1 || voices.calls[0] != (voiceCall{phonemes: true, voice: "es", text: "enr'ike"}) {
		t.Fatalf("voice calls %+v", voices.calls)
	}
}

func TestStripPronunciationDelimiters(t *testing.T) {
	for in, want := range map[string]string{
		"/wɝːd/":     "wɝːd",
		"[ˈola]":     "ˈola",
		"wɝːd":       "wɝːd",
		"/wɜːd]":     "/wɜːd]", // unmatched delimiters are kept
		"  /ˈola/  ": "ˈola",
	} {
		if got := StripPronunciationDelimiters(in); got != want {
			t.Fatalf("%q: got %q", in, got)
		}
	}
}

func TestGivenNoURLAndNoSynthesiserWhenPlayedThenTheF1CopyIsShown(t *testing.T) {
	// given (S4, F1)
	voices := &fakeVoices{available: false}
	s := service(voices)
	// when
	result := s.Play(context.Background(), PlayRequest{Text: "/wɝːd/", Language: English, Headword: "word"})
	// then
	if result.Audio != "" || result.Message != copyNoSource {
		t.Fatalf("got %+v", result)
	}
	if len(voices.calls) != 0 {
		t.Fatalf("synthesis attempted without a synthesiser: %+v", voices.calls)
	}
}

func TestGivenMappableTranscriptionWhenPlayedThenTheMnemonicsAreSpoken(t *testing.T) {
	// given (S2, revision 3): the shown IPA is fully covered by the table
	voices := &fakeVoices{available: true, outputs: phonemeResult("en-us", "w3:d")}
	s := service(voices)
	// when
	result := s.Play(context.Background(), PlayRequest{
		Text: "/wɝːd/", Label: "🇺🇸", LabelTitle: "General American", Language: English, Headword: "word",
	})
	// then: eSpeak speaks the converted stream with the accent voice
	want := "data:audio/wav;base64," + base64.StdEncoding.EncodeToString([]byte(wavBytes))
	if result.Audio != want || result.Source != PlayVoice || result.Message != "" {
		t.Fatalf("got %+v", result)
	}
	if result.Voice != "en-us" {
		t.Fatalf("voice %q", result.Voice)
	}
	if len(voices.calls) != 1 || voices.calls[0] != (voiceCall{phonemes: true, voice: "en-us", text: "w3:d"}) {
		t.Fatalf("voice calls %+v", voices.calls)
	}
}

func TestGivenFailedRecordingWhenPlayedThenTheAccentVoicePlaysInstead(t *testing.T) {
	// given (S5, F2, revision 3): the mappable transcription is spoken as
	// mnemonic phonemes
	voices := &fakeVoices{available: true, outputs: phonemeResult("en-us", "w3:d")}
	s := service(voices)
	// when
	result := s.Play(context.Background(), PlayRequest{
		Text: "/wɝːd/", Label: "🇺🇸", LabelTitle: "General American", Language: English,
		AudioURL: "https://example.test/a.mp3", Headword: "word",
	})
	// then
	want := "data:audio/wav;base64," + base64.StdEncoding.EncodeToString([]byte(wavBytes))
	if result.Audio != want || result.Source != PlayVoice || result.Message != "" {
		t.Fatalf("got %+v", result)
	}
	if result.Voice != "en-us" {
		t.Fatalf("voice %q", result.Voice)
	}
	if len(voices.calls) != 1 || voices.calls[0] != (voiceCall{phonemes: true, voice: "en-us", text: "w3:d"}) {
		t.Fatalf("voice calls %+v", voices.calls)
	}
}

func TestGivenUnmappableTranscriptionWhenPlayedThenTheHeadwordIsSpoken(t *testing.T) {
	// given (S7, revision 3): ø is outside the table even after the
	// non-phonemic strip (the /ˈbʌtn̩/ syllabic case now CONVERTS: the mark
	// is notation, not sound)
	voices := &fakeVoices{available: true, outputs: voiceResult("en-us", "button")}
	s := service(voices)
	// when
	result := s.Play(context.Background(), PlayRequest{
		Text: "/bʌtø/", Label: "🇺🇸", LabelTitle: "General American", Language: English, Headword: "button",
	})
	// then: the headword is spoken as plain text, still as the espeak source
	want := "data:audio/wav;base64," + base64.StdEncoding.EncodeToString([]byte(wavBytes))
	if result.Audio != want || result.Source != PlayVoice || result.Message != "" {
		t.Fatalf("got %+v", result)
	}
	if result.Voice != "en-us" {
		t.Fatalf("voice %q", result.Voice)
	}
	if len(voices.calls) != 1 || voices.calls[0] != (voiceCall{voice: "en-us", text: "button"}) {
		t.Fatalf("voice calls %+v", voices.calls)
	}
}

func TestGivenMnemonicSynthesisFailureWhenPlayedThenTheHeadwordIsSpoken(t *testing.T) {
	// given (S7, revision 3): the phoneme synthesis fails, the headword retry
	// succeeds in the same accent voice
	voices := &fakeVoices{
		available: true,
		errs:      map[voiceCall]error{{phonemes: true, voice: "en-us", text: "w3:d"}: context.DeadlineExceeded},
		outputs:   voiceResult("en-us", "word"),
	}
	s := service(voices)
	// when
	result := s.Play(context.Background(), PlayRequest{
		Text: "/wɝːd/", Label: "🇺🇸", LabelTitle: "General American", Language: English, Headword: "word",
	})
	// then
	want := "data:audio/wav;base64," + base64.StdEncoding.EncodeToString([]byte(wavBytes))
	if result.Audio != want || result.Source != PlayVoice || result.Voice != "en-us" {
		t.Fatalf("got %+v", result)
	}
	if len(voices.calls) != 2 ||
		voices.calls[0] != (voiceCall{phonemes: true, voice: "en-us", text: "w3:d"}) ||
		voices.calls[1] != (voiceCall{voice: "en-us", text: "word"}) {
		t.Fatalf("voice calls %+v", voices.calls)
	}
}

func TestGivenSynthesisFailureWhenPlayedThenTheF4CopyIsShown(t *testing.T) {
	// given (S7, F4, revision 3): both voice-path attempts fail
	voices := &fakeVoices{available: true, errs: map[voiceCall]error{
		{phonemes: true, voice: "en-us", text: "w3:d"}: context.DeadlineExceeded,
		{voice: "en-us", text: "word"}:                 context.DeadlineExceeded,
	}}
	s := service(voices)
	// when
	result := s.Play(context.Background(), PlayRequest{
		Text: "/wɝːd/", Language: English, AudioURL: "https://example.test/a.mp3", Headword: "word",
	})
	// then
	if result.Audio != "" || result.Message != copyNoSynthesis {
		t.Fatalf("got %+v", result)
	}
	if len(voices.calls) != 2 {
		t.Fatalf("voice calls %+v", voices.calls)
	}
}

func TestGivenEmptyVoiceOutputWhenPlayedThenTheF4CopyIsShown(t *testing.T) {
	// given (S7): empty output counts as a failure on both attempts
	voices := &fakeVoices{
		available: true,
		outputs: map[voiceCall][]byte{
			{phonemes: true, voice: "en-us", text: "w3:d"}: nil,
		},
	}
	s := service(voices)
	// when
	result := s.Play(context.Background(), PlayRequest{
		Text: "/wɝːd/", Language: English, AudioURL: "https://example.test/a.mp3", Headword: "word",
	})
	// then
	if result.Audio != "" || result.Message != copyNoSynthesis {
		t.Fatalf("got %+v", result)
	}
	if len(voices.calls) != 2 {
		t.Fatalf("voice calls %+v", voices.calls)
	}
}

func TestGivenRecordingUnavailableWhenPlayedThenResultIsNeverAnError(t *testing.T) {
	// The chain always terminates in audio or copy; Play returns no error by signature,
	// so assert the result contract shape for the recorded path (C3).
	voices := &fakeVoices{available: true}
	s := service(voices)
	result := s.Play(context.Background(), PlayRequest{
		Text: "/wɝːd/", Language: English, AudioURL: "https://example.test/a.mp3", Headword: "word",
	})
	if (result.Audio != "" && result.Message != "") || (result.Audio == "" && result.Message == "") {
		t.Fatalf("result must be audio or copy: %+v", result)
	}
	if !strings.HasPrefix(result.Audio, "data:audio/") && result.Audio != "" {
		t.Fatalf("audio is not a data URI: %q", result.Audio)
	}
}

// piperCall records one Piper synthesis attempt (C5, piper-voices page).
type piperCall struct {
	language Language
	ipa      string
}

type fakePiper struct {
	available func(Language) bool
	name      func(Language) string
	spelling  func(Language) string // overrides name for SpellingVoice
	output    []byte
	err       error
	calls     []piperCall

	mu         sync.Mutex
	textCalls  []piperCall
	textOutput []byte
	textErr    error
	textFn     func(ctx context.Context, text string) ([]byte, error) // overrides textOutput/textErr
}

func (f *fakePiper) Available(language Language) bool {
	if f.available != nil {
		return f.available(language)
	}
	return true
}
func (f *fakePiper) Voice(language Language) string {
	if f.name != nil {
		return f.name(language)
	}
	return "alba"
}
func (f *fakePiper) SpellingVoice(language Language) string {
	if f.spelling != nil {
		return f.spelling(language)
	}
	return f.Voice(language)
}
func (f *fakePiper) Speak(_ context.Context, language Language, ipa string) ([]byte, error) {
	f.calls = append(f.calls, piperCall{language: language, ipa: ipa})
	return f.output, f.err
}

func (f *fakePiper) SpeakText(ctx context.Context, language Language, text string) ([]byte, error) {
	f.mu.Lock()
	f.textCalls = append(f.textCalls, piperCall{language: language, ipa: text})
	f.mu.Unlock()
	if f.textFn != nil {
		return f.textFn(ctx, text)
	}
	return f.textOutput, f.textErr
}

func piperService(piper *fakePiper, voices *fakeVoices) *PronunciationAudioService {
	return &PronunciationAudioService{Voices: voices, Piper: piper}
}

func TestGivenVoicePackInstalledWhenPlayedThenPiperGetsModelAlignedIPA(t *testing.T) {
	// given (S1): runtime + language voice installed, no recording
	piper := &fakePiper{output: []byte(wavBytes)}
	voices := &fakeVoices{available: true, outputs: phonemeResult("en-us", "w3:d")}
	s := piperService(piper, voices)
	// when
	result := s.Play(context.Background(), PlayRequest{
		Text: "/ˈnɒl.ɪdʒ/", Language: English, Headword: "knowledge",
	})
	// then: stress is moved to the vowel and syllable notation is removed
	if len(piper.calls) != 1 || piper.calls[0].ipa != "nˈɒlɪdʒ" || piper.calls[0].language != English {
		t.Fatalf("piper calls %+v", piper.calls)
	}
	if len(voices.calls) != 0 {
		t.Fatalf("eSpeak called despite a Piper result: %+v", voices.calls)
	}
	if result.Source != "piper" || result.Audio == "" || result.Voice != "alba" {
		t.Fatalf("result %+v", result)
	}
	if !strings.HasPrefix(result.Audio, "data:audio/wav;base64,") {
		t.Fatalf("audio %q", result.Audio)
	}
}

func TestGivenTableSyllabicLWhenPiperIsUnavailableThenEspeakReceivesSchwaL(t *testing.T) {
	// given: the shown IPA has a syllabic final lateral and Piper is absent
	voices := &fakeVoices{available: true, outputs: phonemeResult("en-us", "t'eIb@l")}
	s := service(voices)
	// when
	result := s.Play(context.Background(), PlayRequest{
		Text: "/ˈteɪbl̩/", Language: English, Headword: "table",
	})
	// then: the eSpeak fallback preserves the syllable as an explicit schwa+l
	if result.Source != PlayVoice || result.Audio == "" {
		t.Fatalf("result %+v", result)
	}
	if len(voices.calls) != 1 || voices.calls[0] != (voiceCall{phonemes: true, voice: "en-us", text: "t'eIb@l"}) {
		t.Fatalf("voice calls %+v", voices.calls)
	}
}

func TestGivenPackMissingWhenPlayedThenTheEspeakPathRunsUnchanged(t *testing.T) {
	// given (S2/F1): no pack for the language — Piper is never started
	piper := &fakePiper{available: func(Language) bool { return false }, output: []byte(wavBytes)}
	voices := &fakeVoices{available: true, outputs: phonemeResult("en-us", "w3:d")}
	s := piperService(piper, voices)
	// when
	result := s.Play(context.Background(), PlayRequest{
		Text: "/wɝːd/", Language: English, Headword: "word",
	})
	// then: today's eSpeak behaviour, no Piper call, no message
	if len(piper.calls) != 0 {
		t.Fatalf("piper called without a pack: %+v", piper.calls)
	}
	if result.Source != PlayVoice || result.Audio == "" {
		t.Fatalf("result %+v", result)
	}
}

func TestGivenPiperFailsWhenPlayedThenTheEspeakPathProducesAudio(t *testing.T) {
	// given (S4/F2): the subprocess fails; the chain falls back
	piper := &fakePiper{err: errors.New("piper exited 1")}
	voices := &fakeVoices{available: true, outputs: phonemeResult("en-us", "w3:d")}
	s := piperService(piper, voices)
	// when
	result := s.Play(context.Background(), PlayRequest{
		Text: "/wɝːd/", Language: English, Headword: "word",
	})
	// then
	if len(piper.calls) != 1 {
		t.Fatalf("piper calls %+v", piper.calls)
	}
	if result.Source != PlayVoice || result.Audio == "" || result.Message != "" {
		t.Fatalf("result %+v", result)
	}
}

func TestGivenNoPiperFieldWhenPlayedThenBehaviourIsExactlyTodayS(t *testing.T) {
	// (S2 regression guard): Piper nil = the feature is absent entirely.
	voices := &fakeVoices{available: true, outputs: phonemeResult("en-us", "w3:d")}
	s := service(voices)
	result := s.Play(context.Background(), PlayRequest{Text: "/wɝːd/", Language: English, Headword: "word"})
	if result.Source != PlayVoice || result.Audio == "" {
		t.Fatalf("result %+v", result)
	}
}

func TestGivenAudioURLOnRequestWhenPlayedThenNoRecordingIsUsedAndPiperSpeaks(t *testing.T) {
	// given: a request still carrying a legacy recording URL and skip flag
	piper := &fakePiper{output: []byte(wavBytes)}
	voices := &fakeVoices{available: true, outputs: phonemeResult("en-us", "w3:d")}
	s := piperService(piper, voices)
	// when
	result := s.Play(context.Background(), PlayRequest{
		Text: "/wɝːd/", Language: English, AudioURL: "https://example.test/a.mp3",
		SkipRecording: false, Headword: "word",
	})
	// then: the URL is ignored; the synthesised WAV comes back, never audio/mpeg
	if result.Source != PlayPiper || !strings.HasPrefix(result.Audio, "data:audio/wav;base64,") {
		t.Fatalf("result %+v", result)
	}
	if len(piper.calls) != 1 || len(voices.calls) != 0 {
		t.Fatalf("piper=%+v voices=%+v", piper.calls, voices.calls)
	}
}

func TestGivenAudioURLOnRequestWhenPiperIsAbsentThenEspeakSpeaksInsteadOfDownloading(t *testing.T) {
	// given
	voices := &fakeVoices{available: true, outputs: phonemeResult("en-us", "w3:d")}
	s := service(voices)
	// when
	result := s.Play(context.Background(), PlayRequest{
		Text: "/wɝːd/", Language: English, AudioURL: "https://example.test/a.mp3", Headword: "word",
	})
	// then
	if result.Source != PlayVoice || !strings.HasPrefix(result.Audio, "data:audio/wav;base64,") {
		t.Fatalf("result %+v", result)
	}
}

func TestGivenSpellingWordWhenPiperInstalledThenPiperSpeaksTheHeadword(t *testing.T) {
	// given (S1): Piper and its voice are installed, the word has no transcription
	piper := &fakePiper{textOutput: []byte(wavBytes), name: func(Language) string { return "amy" }}
	voices := &fakeVoices{available: true, outputs: voiceResult("en-us", "table")}
	s := piperService(piper, voices)
	// when
	result := s.Play(context.Background(), PlayRequest{Mode: PlaySpelling, Language: English, Headword: "table"})
	// then
	if len(piper.textCalls) != 1 || piper.textCalls[0] != (piperCall{language: English, ipa: "table"}) || len(piper.calls) != 0 {
		t.Fatalf("piper text calls %+v ipa calls %+v", piper.textCalls, piper.calls)
	}
	if len(voices.calls) != 0 {
		t.Fatalf("eSpeak called despite a Piper result: %+v", voices.calls)
	}
	if result.Source != PlayPiper || result.Voice != "amy" || !strings.HasPrefix(result.Audio, "data:audio/wav;base64,") {
		t.Fatalf("result %+v", result)
	}
}

func TestGivenAlbaAndAmyInstalledWhenSpellingThenTheLabelNamesTheVoiceThatSpoke(t *testing.T) {
	// given (S1): IPA voice is alba (first installed) but spelling speaks with amy
	var spoke string
	piper := &fakePiper{
		name:     func(Language) string { return "alba" },
		spelling: func(Language) string { return "amy" },
		textFn: func(context.Context, string) ([]byte, error) {
			spoke = "amy"
			return []byte(wavBytes), nil
		},
	}
	s := piperService(piper, &fakeVoices{available: true})
	// when
	result := s.Play(context.Background(), PlayRequest{Mode: PlaySpelling, Language: English, Headword: "table"})
	// then
	if result.Source != PlayPiper || result.Voice != "amy" || result.Voice != spoke {
		t.Fatalf("result %+v spoke %q", result, spoke)
	}
}

func TestGivenSpellingPhraseWhenPiperInstalledThenPiperSpeaksThePhrase(t *testing.T) {
	// given (S2)
	piper := &fakePiper{textOutput: []byte(wavBytes)}
	s := piperService(piper, &fakeVoices{available: true})
	// when
	result := s.Play(context.Background(), PlayRequest{Mode: PlaySpelling, Language: English, Headword: "New York"})
	// then
	if len(piper.textCalls) != 1 || piper.textCalls[0].ipa != "New York" || result.Source != PlayPiper || result.Audio == "" {
		t.Fatalf("piper text calls %+v result %+v", piper.textCalls, result)
	}
}

func TestGivenSpellingWordWhenPiperIsNotInstalledThenEspeakSpeaksPlainText(t *testing.T) {
	// given (S3/F1): no Piper voice for the language
	piper := &fakePiper{available: func(Language) bool { return false }, textOutput: []byte(wavBytes)}
	voices := &fakeVoices{available: true, outputs: spellingVoiceResult("en-us", "table")}
	s := piperService(piper, voices)
	// when
	result := s.Play(context.Background(), PlayRequest{Mode: PlaySpelling, Language: English, Headword: "table"})
	// then: today's eSpeak plain-text output, Piper never asked
	if len(piper.textCalls) != 0 || result.Source != PlayVoice || result.Voice != "en-us" || result.Audio != audioDataURI("audio/wav", audibleWAV) {
		t.Fatalf("piper text calls %+v result %+v", piper.textCalls, result)
	}
}

func TestGivenSpellingWordWhenPiperFailsThenEspeakAudioPlays(t *testing.T) {
	// given (S4/F2): the phonemiser errors; also an empty output is a failure
	cases := map[string]*fakePiper{
		"error": {textErr: errors.New("phonemiser failed")},
		"empty": {},
	}
	for name, piper := range cases {
		t.Run(name, func(t *testing.T) {
			voices := &fakeVoices{available: true, outputs: spellingVoiceResult("en-us", "table")}
			s := piperService(piper, voices)
			var logged bytes.Buffer
			log.SetOutput(&logged)
			defer log.SetOutput(os.Stderr)
			// when
			result := s.Play(context.Background(), PlayRequest{Mode: PlaySpelling, Language: English, Headword: "table"})
			// then
			if len(piper.textCalls) != 1 || result.Source != PlayVoice || result.Audio == "" || result.Message != "" {
				t.Fatalf("piper text calls %+v result %+v", piper.textCalls, result)
			}
			if !strings.Contains(logged.String(), "falls back to eSpeak") {
				t.Fatalf("failure reason not logged: %q", logged.String())
			}
		})
	}
}

func TestGivenSpellingWordWhenEspeakIsMissingThenPiperStillSpeaks(t *testing.T) {
	// given (S8/F5): Piper installed, no eSpeak-NG
	for name, voices := range map[string]VoiceSynthesiser{"nil": nil, "unavailable": &fakeVoices{available: false}} {
		t.Run(name, func(t *testing.T) {
			s := &PronunciationAudioService{Piper: &fakePiper{textOutput: []byte(wavBytes)}, Voices: voices}
			// when
			result := s.Play(context.Background(), PlayRequest{Mode: PlaySpelling, Language: English, Headword: "table"})
			// then
			if result.Source != PlayPiper || result.Audio == "" {
				t.Fatalf("result %+v", result)
			}
		})
	}
}

func TestGivenSpellingWordWhenEspeakIsMissingAndPiperFailsThenNoSourceMessage(t *testing.T) {
	// given (S9): the S8 condition and Piper fails
	for name, voices := range map[string]VoiceSynthesiser{"nil": nil, "unavailable": &fakeVoices{available: false}} {
		t.Run(name, func(t *testing.T) {
			s := &PronunciationAudioService{Piper: &fakePiper{textErr: errors.New("synthesis failed")}, Voices: voices}
			// when
			result := s.Play(context.Background(), PlayRequest{Mode: PlaySpelling, Language: English, Headword: "table"})
			// then
			if result.Message != CopyNoSource || result.Audio != "" || result.Source != "" || result.Played {
				t.Fatalf("result %+v", result)
			}
		})
	}
}

func TestGivenRunningPiperSynthesisWhenNewerPlayStartsThenOlderIsCancelledAndOnlyNewerPlays(t *testing.T) {
	// given (S16): the first synthesis blocks until its context is cancelled
	started := make(chan struct{})
	piper := &fakePiper{}
	piper.textFn = func(ctx context.Context, text string) ([]byte, error) {
		if text == "older" {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return []byte(wavBytes), nil
	}
	s := piperService(piper, &fakeVoices{available: true})
	older := make(chan PlayResult, 1)
	go func() {
		older <- s.Play(context.Background(), PlayRequest{Mode: PlaySpelling, Language: English, Headword: "older"})
	}()
	<-started
	// when
	newer := s.Play(context.Background(), PlayRequest{Mode: PlaySpelling, Language: English, Headword: "newer"})
	// then
	select {
	case got := <-older:
		if got != (PlayResult{}) {
			t.Fatalf("superseded result %+v, want empty", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("older synthesis was not cancelled")
	}
	if newer.Source != PlayPiper || newer.Audio == "" {
		t.Fatalf("newer result %+v", newer)
	}
}
