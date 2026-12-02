package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/illescasDaniel/wdict/internal/core"
)

// fakePiperRunner stands in for the piper subprocess (C4 seams). When wav is
// set it writes the bytes to the command's -f output path, emulating piper.
type fakePiperRunner struct {
	calls int
	name  string
	args  []string
	stdin string
	err   error
	wav   []byte
}

func (f *fakePiperRunner) run(_ context.Context, name string, args []string, stdin string) error {
	f.calls++
	f.name, f.args, f.stdin = name, args, stdin
	if f.wav != nil && len(args) > 0 {
		return os.WriteFile(args[len(args)-1], f.wav, 0600)
	}
	return f.err
}

// fakeWav builds a minimal audible (or, with a small peak, near-silent) RIFF
// WAV for the guard tests.
func fakeWav(peak int) []byte {
	data := make([]byte, 48)
	copy(data, "RIFF")
	binary.LittleEndian.PutUint32(data[4:], 40)
	copy(data[8:], "WAVE")
	copy(data[12:], "fmt ")
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1) // PCM
	binary.LittleEndian.PutUint16(data[22:], 1) // mono
	binary.LittleEndian.PutUint32(data[24:], 22050)
	binary.LittleEndian.PutUint32(data[28:], 44100)
	binary.LittleEndian.PutUint16(data[32:], 2)
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], 4)
	binary.LittleEndian.PutUint16(data[44:], uint16(peak))
	binary.LittleEndian.PutUint16(data[46:], uint16(int16(-peak)))
	return data
}

func newTestPiper(t *testing.T, runner *fakePiperRunner, cacheDir string) *PiperVoices {
	t.Helper()
	dir := t.TempDir()
	pretendRuntime(t, dir)
	pretendVoice(t, dir, "en_GB-alba-medium")
	return &PiperVoices{Dir: dir, CacheDir: cacheDir, runner: runner.run}
}

func TestGivenVoicePackInstalledWhenSpokenThenTheSubprocessUsesModelPhones(t *testing.T) {
	// given: the adapter sends one phone per Unicode scalar to a Python helper
	// that merges the model's configured vowel clusters and rejects unknowns.
	runner := &fakePiperRunner{wav: fakeWav(2000)}
	p := newTestPiper(t, runner, t.TempDir())
	// when
	data, err := p.Speak(context.Background(), core.English, "nˈɒlɪdʒ")
	// then
	if err != nil || string(data) != string(fakeWav(2000)) {
		t.Fatalf("data len=%d err=%v", len(data), err)
	}
	if runner.calls != 1 {
		t.Fatalf("runner calls=%d", runner.calls)
	}
	if runner.name != filepath.Join(p.Dir, "venv", "bin", "python3") {
		t.Fatalf("name=%q", runner.name)
	}
	if len(runner.args) != 4 || runner.args[0] != "-c" ||
		!strings.Contains(runner.args[1], "voice.config.vowel_clusters") ||
		runner.args[2] != filepath.Join(p.Dir, "voices", "en_GB-alba-medium", "en_GB-alba-medium.onnx") ||
		!strings.HasSuffix(runner.args[3], ".wav") {
		t.Fatalf("args=%q", runner.args)
	}
	if runner.stdin != "[\"n\",\"ˈ\",\"ɒ\",\"l\",\"ɪ\",\"d\",\"ʒ\"]" {
		t.Fatalf("stdin=%q", runner.stdin)
	}
	// no shell
	if runner.name == "sh" || runner.name == "bash" || containsAll(runner.args, "sh", "-c") {
		t.Fatalf("shell involved: %q %q", runner.name, runner.args)
	}
	// Cache key includes the synthesis pipeline version.
	key := fmt.Sprintf("piper:v3:%s:%s", "en_GB-alba-medium", "nˈɒlɪdʒ")
	sum := sha256.Sum256([]byte(key))
	if _, err := os.Stat(filepath.Join(p.CacheDir, hex.EncodeToString(sum[:]))); err != nil {
		t.Fatalf("cache miss after synthesis: %v", err)
	}
}

func containsAll(args []string, want ...string) bool {
	for _, w := range want {
		found := false
		for _, a := range args {
			if a == w {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func TestGivenCachedResultWhenSpokenThenNoSubprocessRuns(t *testing.T) {
	// given (S9): a result cached under sha256("piper:v3:<voice id>:<ipa>")
	runner := &fakePiperRunner{wav: fakeWav(2000)}
	cacheDir := t.TempDir()
	p := newTestPiper(t, runner, cacheDir)
	ipa := "nˈɒlɪdʒ"
	key := fmt.Sprintf("piper:v3:%s:%s", "en_GB-alba-medium", ipa)
	sum := sha256.Sum256([]byte(key))
	if err := os.WriteFile(filepath.Join(cacheDir, hex.EncodeToString(sum[:])), fakeWav(3000), 0600); err != nil {
		t.Fatal(err)
	}
	// when
	data, err := p.Speak(context.Background(), core.English, ipa)
	// then: served from cache, no subprocess, no cache write
	if err != nil || string(data) != string(fakeWav(3000)) {
		t.Fatalf("data len=%d err=%v", len(data), err)
	}
	if runner.calls != 0 {
		t.Fatalf("runner called: %v %v", runner.name, runner.args)
	}
}

func TestGivenLegacyCacheEntryWhenSpokenThenTheUpdatedPipelineSynthesisesAgain(t *testing.T) {
	// given: an old pipeline's cache file exists for the same normalized input
	runner := &fakePiperRunner{wav: fakeWav(2000)}
	cacheDir := t.TempDir()
	p := newTestPiper(t, runner, cacheDir)
	ipa := "nˈɒlɪdʒ"
	legacyKey := fmt.Sprintf("piper:v2:%s:%s", "en_GB-alba-medium", ipa)
	legacySum := sha256.Sum256([]byte(legacyKey))
	if err := os.WriteFile(filepath.Join(cacheDir, hex.EncodeToString(legacySum[:])), fakeWav(3000), 0600); err != nil {
		t.Fatal(err)
	}
	// when
	data, err := p.Speak(context.Background(), core.English, ipa)
	// then
	if err != nil || string(data) != string(fakeWav(2000)) {
		t.Fatalf("data len=%d err=%v", len(data), err)
	}
	if runner.calls != 1 {
		t.Fatalf("runner calls=%d", runner.calls)
	}
}

func TestGivenFailedSynthesisWhenSpokenThenAnErrorIsReturnedAndNothingIsCached(t *testing.T) {
	// given (S4/C4): failed syntheses are never cached
	runner := &fakePiperRunner{err: errors.New("exit status 1")}
	p := newTestPiper(t, runner, t.TempDir())
	if _, err := p.Speak(context.Background(), core.English, "nˈɒlɪdʒ"); err == nil {
		t.Fatal("failed synthesis accepted")
	}
	entries, _ := os.ReadDir(p.CacheDir)
	if len(entries) != 0 {
		t.Fatalf("cache files=%v", entries)
	}
	// when: the subprocess recovers, the next play synthesises again
	runner.err = nil
	runner.wav = fakeWav(2000)
	if _, err := p.Speak(context.Background(), core.English, "nˈɒlɪdʒ"); err != nil {
		t.Fatal(err)
	}
	if runner.calls != 2 {
		t.Fatalf("runner calls=%d", runner.calls)
	}
}

func TestGivenNonWAVOrEmptyOrSilentOutputWhenSpokenThenAnErrorIsReturned(t *testing.T) {
	// (S4/C4 audibility guard): non-WAV, empty and silent outputs are errors.
	for name, tc := range map[string]struct {
		wav  []byte
		want string
	}{
		"not wav":      {wav: []byte("plain text, definitely not RIFF"), want: "not WAV"},
		"empty output": {wav: nil, want: ""},
		"silent":       {wav: fakeWav(5), want: "silent"},
	} {
		t.Run(name, func(t *testing.T) {
			runner := &fakePiperRunner{wav: tc.wav}
			p := newTestPiper(t, runner, t.TempDir())
			_, err := p.Speak(context.Background(), core.English, "nˈɒlɪdʒ")
			if err == nil {
				t.Fatal("invalid output accepted")
			}
			if tc.want != "" && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v", err)
			}
			entries, _ := os.ReadDir(p.CacheDir)
			if len(entries) != 0 {
				t.Fatalf("invalid output cached: %v", entries)
			}
		})
	}
}

func TestGivenNoVoiceForTheLanguageWhenSpokenThenNoSubprocessStarts(t *testing.T) {
	// (F1/C4): no installed voice, no process, an error the chain falls back on.
	runner := &fakePiperRunner{}
	dir := t.TempDir()
	pretendRuntime(t, dir)
	p := &PiperVoices{Dir: dir, CacheDir: t.TempDir(), runner: runner.run}
	if _, err := p.Speak(context.Background(), core.Spanish, "ˈola"); err == nil {
		t.Fatal("missing voice accepted")
	}
	if runner.calls != 0 {
		t.Fatalf("runner called: %v", runner.args)
	}
	if _, err := p.Speak(context.Background(), core.English, "  "); err == nil {
		t.Fatal("empty IPA accepted")
	}
	if runner.calls != 0 {
		t.Fatalf("runner called: %v", runner.args)
	}
}

func TestGivenLanguagesWhenVoicedThenTheFirstInstalledCatalogVoiceIsUsed(t *testing.T) {
	// (C5/C6): Available requires the runtime and a voice for the language;
	// the voice label is the short catalog name, first installed wins.
	dir := t.TempDir()
	p := &PiperVoices{Dir: dir}
	if p.Available(core.English) {
		t.Fatal("empty dir reported available")
	}
	pretendRuntime(t, dir)
	pretendVoice(t, dir, "en_US-amy-medium")
	if !p.Available(core.English) || p.Voice(core.English) != "amy" {
		t.Fatalf("english: available=%v voice=%q", p.Available(core.English), p.Voice(core.English))
	}
	if p.Available(core.Spanish) || p.Voice(core.Spanish) != "" {
		t.Fatalf("spanish: available=%v voice=%q", p.Available(core.Spanish), p.Voice(core.Spanish))
	}
	pretendVoice(t, dir, "es_ES-sharvard-medium")
	if !p.Available(core.Spanish) || p.Voice(core.Spanish) != "sharvard" {
		t.Fatalf("spanish: available=%v voice=%q", p.Available(core.Spanish), p.Voice(core.Spanish))
	}
	// catalog order: alba precedes amy for English
	pretendVoice(t, dir, "en_GB-alba-medium")
	if p.Voice(core.English) != "alba" {
		t.Fatalf("english voice=%q", p.Voice(core.English))
	}
	// (C6): a corrupted runtime (venv python missing) counts as not installed
	if err := os.Remove(filepath.Join(dir, "venv", "bin", "python3")); err != nil {
		t.Fatal(err)
	}
	if p.Available(core.English) {
		t.Fatal("corrupted runtime reported available")
	}
}

func TestGivenHangingPiperWhenSpokenThenItIsKilledAtTheTimeout(t *testing.T) {
	// given (C4): the subprocess is killed at 10 s; the test shrinks the deadline
	p := &PiperVoices{Timeout: 100 * time.Millisecond}
	start := time.Now()
	// when
	err := p.runDefault(context.Background(), "sh", []string{"-c", "sleep 10; :"}, "stdin text")
	// then
	if err == nil {
		t.Fatal("hanging subprocess produced output")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("took %v; subprocess or inherited stderr pipe was not released promptly", elapsed)
	}
}

func TestGivenRealRunnerWhenTheProcessFailsThenStderrReachesTheError(t *testing.T) {
	// (C4 diagnostics): the runner's errors carry the subprocess stderr.
	p := &PiperVoices{}
	err := p.runDefault(context.Background(), "sh", []string{"-c", "echo piper-boom >&2; exit 3"}, "")
	if err == nil || !strings.Contains(err.Error(), "piper-boom") {
		t.Fatalf("err=%v", err)
	}
}

func TestGivenAppImageEnvironmentWhenPiperEnvIsBuiltThenAppDirLibrariesAreDropped(t *testing.T) {
	// given
	environ := []string{"HOME=/home/u", "APPDIR=/tmp/.mount_x", "LD_LIBRARY_PATH=/tmp/.mount_x/usr/lib:/usr/local/lib:/tmp/.mount_x/lib64", "PYTHONHOME=/tmp/.mount_x/usr", "LD_PRELOAD=/tmp/.mount_x/x.so"}
	// when
	got := strings.Join(piperEnv(environ), "\n")
	// then
	want := "HOME=/home/u\nAPPDIR=/tmp/.mount_x\nLD_LIBRARY_PATH=/usr/local/lib"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestGivenNoAppImageWhenPiperEnvIsBuiltThenEnvironmentIsUnchanged(t *testing.T) {
	// given
	environ := []string{"LD_LIBRARY_PATH=/opt/lib", "PYTHONHOME=/opt/py"}
	// when
	got := piperEnv(environ)
	// then
	if strings.Join(got, ",") != strings.Join(environ, ",") {
		t.Fatalf("got %v", got)
	}
}

func TestGivenSpellingTextWhenSynthesisFailsTimesOutOrIsSilentThenNothingIsCachedAndTheNextPressRunsAgain(t *testing.T) {
	// given (S6/F3)
	for name, runner := range map[string]*fakePiperRunner{
		"fails":     {err: errors.New("exit status 1")},
		"times out": {err: context.DeadlineExceeded},
		"silent":    {wav: fakeWav(5)},
	} {
		t.Run(name, func(t *testing.T) {
			p := newTestPiper(t, runner, t.TempDir())
			// when
			_, first := p.SpeakText(context.Background(), core.English, "New York")
			_, second := p.SpeakText(context.Background(), core.English, "New York")
			// then
			if first == nil || second == nil {
				t.Fatalf("failed synthesis accepted: %v %v", first, second)
			}
			if entries, _ := os.ReadDir(p.CacheDir); len(entries) != 0 {
				t.Fatalf("cache files=%v", entries)
			}
			if runner.calls != 2 {
				t.Fatalf("runner calls=%d, want a new attempt per press", runner.calls)
			}
		})
	}
}

func TestGivenPhraseWithMetacharactersWhenSpokenThenItIsOnlyOnStdin(t *testing.T) {
	// given (S14): spaces, punctuation and shell metacharacters
	text := "New York; $(rm -rf /) `id` \"quoted\" | & > x"
	runner := &fakePiperRunner{wav: fakeWav(2000)}
	p := newTestPiper(t, runner, t.TempDir())
	// when
	_, err := p.SpeakText(context.Background(), core.English, text)
	// then
	if err != nil {
		t.Fatal(err)
	}
	want, _ := json.Marshal(text)
	if runner.stdin != string(want) {
		t.Fatalf("stdin=%q, want %q", runner.stdin, want)
	}
	for _, arg := range append([]string{runner.name}, runner.args...) {
		if strings.Contains(arg, text) || strings.Contains(arg, "New York") {
			t.Fatalf("text reached the command line: %q", arg)
		}
	}
	if len(runner.args) != 4 || runner.args[0] != "-c" || !strings.Contains(runner.args[1], "voice.phonemize(text)") {
		t.Fatalf("args=%q", runner.args)
	}
}

func TestGivenSpokenPhraseWhenPressedAgainThenTheCacheServesItWithoutSynthesis(t *testing.T) {
	// given (S15)
	runner := &fakePiperRunner{wav: fakeWav(2000)}
	p := newTestPiper(t, runner, t.TempDir())
	first, err := p.SpeakText(context.Background(), core.English, "New York")
	if err != nil {
		t.Fatal(err)
	}
	// when
	second, err := p.SpeakText(context.Background(), core.English, "New York")
	// then
	if err != nil || string(second) != string(first) || runner.calls != 1 {
		t.Fatalf("err=%v same=%v runner calls=%d", err, string(second) == string(first), runner.calls)
	}
	key := "piper-text:v1:en_GB-alba-medium:New York"
	sum := sha256.Sum256([]byte(key))
	if _, err := os.Stat(filepath.Join(p.CacheDir, hex.EncodeToString(sum[:]))); err != nil {
		t.Fatalf("cache key not as specified: %v", err)
	}
}

func TestGivenEmptyTextOrNoVoiceWhenSpokenAsTextThenNoSubprocessStarts(t *testing.T) {
	// given
	runner := &fakePiperRunner{wav: fakeWav(2000)}
	p := newTestPiper(t, runner, t.TempDir())
	// when
	_, empty := p.SpeakText(context.Background(), core.English, "  ")
	_, noVoice := p.SpeakText(context.Background(), core.Spanish, "mesa")
	// then
	if empty == nil || noVoice == nil || runner.calls != 0 {
		t.Fatalf("empty=%v noVoice=%v calls=%d", empty, noVoice, runner.calls)
	}
}

func TestGivenDefaultEspeakVoiceWhenMatchingThenRegionIsRequiredOnlyIfTheDefaultHasOne(t *testing.T) {
	cases := []struct {
		want string
		id   core.VoicePackID
		ok   bool
	}{
		{"en-us", "en_US-amy-medium", true},
		{"en-us", "en_GB-alba-medium", false},
		{"es", "es_ES-sharvard-medium", true},
		{"es", "es_MX-other-medium", true},
		{"fr", "fr_FR-siwis-medium", true},
		{"es", "fr_FR-siwis-medium", false},
	}
	for _, c := range cases {
		if got := matchesEspeakDefault(c.want, c.id); got != c.ok {
			t.Errorf("matchesEspeakDefault(%q, %q) = %v, want %v", c.want, c.id, got, c.ok)
		}
	}
}

func TestGivenInstalledVoicesWhenSpellingVoiceIsAskedThenItNamesTheVoiceSpeakTextUses(t *testing.T) {
	// given: alba and amy for English, the Spanish voice
	dir := t.TempDir()
	pretendRuntime(t, dir)
	p := &PiperVoices{Dir: dir}
	if p.SpellingVoice(core.English) != "" {
		t.Fatal("label without a voice")
	}
	pretendVoice(t, dir, "en_GB-alba-medium")
	pretendVoice(t, dir, "en_US-amy-medium")
	pretendVoice(t, dir, "es_ES-sharvard-medium")
	// then: the IPA voice stays alba, spelling uses the en-us default, amy
	if p.Voice(core.English) != "alba" || p.SpellingVoice(core.English) != "amy" {
		t.Fatalf("voice=%q spelling=%q", p.Voice(core.English), p.SpellingVoice(core.English))
	}
	if got := p.SpellingVoice(core.Spanish); got != "sharvard" {
		t.Fatalf("spanish spelling voice %q", got)
	}
}

func TestGivenSeveralEnglishVoicesWhenSpeakingTextThenTheEspeakDefaultVoiceIsChosen(t *testing.T) {
	// given: alba (en-gb) and amy (en-us) installed; the English eSpeak default is en-us
	runner := &fakePiperRunner{wav: fakeWav(2000)}
	dir := t.TempDir()
	pretendRuntime(t, dir)
	pretendVoice(t, dir, "en_GB-alba-medium")
	p := &PiperVoices{Dir: dir, runner: runner.run}
	// when: only alba is installed, then amy too
	if _, err := p.SpeakText(context.Background(), core.English, "table"); err != nil {
		t.Fatal(err)
	}
	onlyAlba := runner.args[2]
	pretendVoice(t, dir, "en_US-amy-medium")
	if _, err := p.SpeakText(context.Background(), core.English, "table"); err != nil {
		t.Fatal(err)
	}
	// then
	if !strings.Contains(onlyAlba, "en_GB-alba-medium") || !strings.Contains(runner.args[2], "en_US-amy-medium") {
		t.Fatalf("voices: %q then %q", onlyAlba, runner.args[2])
	}
}
