//go:build integration

package adapters

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/illescasDaniel/wdict/internal/core"
)

// TestGivenRealPipAndVoiceWhenInstalledThenPiperSynthesisesAudibleWAV runs the
// real C2/C3/C4 chain end to end: a real python3 venv with piper-tts pinned,
// the real checksummed voice download and a real synthesis through the
// audibility guard. Heavy: it downloads ≈120 MB of runtime and a 63 MB voice
// into a temp dir. Skipped without python3.
func TestGivenRealPipAndVoiceWhenInstalledThenPiperSynthesisesAudibleWAV(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed")
	}
	dir := t.TempDir()
	installer := &VoicePackInstaller{Dir: dir}
	ctx := context.Background()
	// when: the real runtime install (C2/S5)
	started := time.Now()
	if err := installer.Install(ctx, piperRuntimeID, nil); err != nil {
		t.Fatalf("runtime install: %v", err)
	}
	t.Logf("runtime install took %v", time.Since(started))
	if !installer.runtimeInstalled() {
		t.Fatal("runtime reported absent after a successful install")
	}
	manifest, err := os.ReadFile(installer.manifestPath())
	if err != nil || !strings.Contains(string(manifest), "piper-tts") {
		t.Fatalf("manifest=%q err=%v", manifest, err)
	}
	// when: the real voice download (C3/S7)
	started = time.Now()
	if err := installer.Install(ctx, core.VoicePackID("en_GB-alba-medium"), nil); err != nil {
		t.Fatalf("voice install: %v", err)
	}
	t.Logf("voice install took %v", time.Since(started))
	if !installer.voiceInstalled("en_GB-alba-medium") {
		t.Fatal("voice reported absent after a successful install")
	}
	// when: real synthesis through the adapter (C4/S1)
	piper := &PiperVoices{Dir: dir, CacheDir: filepath.Join(t.TempDir(), "audio")}
	if !piper.Available(core.English) {
		t.Fatal("Piper reported unavailable with the pack installed")
	}
	started = time.Now()
	ipa, ok := core.NormalizePiperIPA(core.English, "ˈnɒl.ɪdʒ")
	if !ok {
		t.Fatal("test IPA was rejected")
	}
	data, err := piper.Speak(ctx, core.English, ipa)
	if err != nil {
		t.Fatalf("speak: %v", err)
	}
	t.Logf("first synthesis took %v (%d bytes)", time.Since(started), len(data))
	if !bytes.HasPrefix(data, []byte("RIFF")) {
		t.Fatalf("output is not WAV: head=%q", data[:min(4, len(data))])
	}
	if peak := core.WAVPeak(data); peak < 1000 {
		t.Fatalf("output is (near-)silent: peak amplitude %d over %d bytes", peak, len(data))
	}
	// then (S9): the replay comes from the cache — the identical normalized
	// stream (the cache key is the fed IPA, not the shown transcription)
	again, err := piper.Speak(ctx, core.English, ipa)
	if err != nil || !bytes.Equal(again, data) {
		t.Fatalf("replay: len=%d err=%v", len(again), err)
	}
	// (F2 shape): a non-installed language reports unavailable, never speaks
	if piper.Available(core.Spanish) {
		t.Fatal("spanish reported available with only an english voice")
	}
}

// installedPiperDir returns the installed Piper data directory (never
// downloads): WDICT_PIPER_TEST_DIR, else the default data directory.
func installedPiperDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("WDICT_PIPER_TEST_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Skip("no home directory")
		}
		dir = filepath.Join(home, ".local", "share", "wdict", "piper")
	}
	piper := &PiperVoices{Dir: dir}
	if !piper.Available(core.English) {
		t.Skipf("no installed Piper runtime and English voice under %s", dir)
	}
	return dir
}

// TestGivenInstalledPiperWhenPhrasesAreSpokenAsTextThenAudibleWAVIsReturned
// (S1/S2): the voice's own phonemiser speaks words and phrases.
func TestGivenInstalledPiperWhenPhrasesAreSpokenAsTextThenAudibleWAVIsReturned(t *testing.T) {
	piper := &PiperVoices{Dir: installedPiperDir(t), CacheDir: filepath.Join(t.TempDir(), "audio")}
	for _, text := range []string{"table", "New York", "ice cream; $(id)"} {
		started := time.Now()
		data, err := piper.SpeakText(context.Background(), core.English, text)
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		t.Logf("%q took %v (%d bytes)", text, time.Since(started), len(data))
		if !bytes.HasPrefix(data, []byte("RIFF")) || core.WAVPeak(data) < 1000 {
			t.Fatalf("%q: not audible WAV (peak %d)", text, core.WAVPeak(data))
		}
		started = time.Now()
		again, err := piper.SpeakText(context.Background(), core.English, text)
		if err != nil || !bytes.Equal(again, data) {
			t.Fatalf("%q replay: len=%d err=%v", text, len(again), err)
		}
		t.Logf("%q cached replay took %v", text, time.Since(started))
	}
	// no phones: punctuation only is refused before synthesis
	if _, err := piper.SpeakText(context.Background(), core.English, "?!"); err == nil {
		t.Fatal("punctuation-only text was synthesised")
	}
}

// TestGivenNoEspeakBinaryOnPathWhenPiperSpeaksTextThenAudioIsStillProduced
// (S8/F5): the venv's own phonemiser must not need a system eSpeak-NG.
func TestGivenNoEspeakBinaryOnPathWhenPiperSpeaksTextThenAudioIsStillProduced(t *testing.T) {
	dir := installedPiperDir(t)
	t.Setenv("PATH", filepath.Join(dir, "venv", "bin"))
	if _, err := exec.LookPath("espeak-ng"); err == nil {
		t.Fatal("espeak-ng is still on the restricted PATH")
	}
	piper := &PiperVoices{Dir: dir}
	data, err := piper.SpeakText(context.Background(), core.English, "table")
	if err != nil {
		t.Fatalf("speak without espeak-ng: %v", err)
	}
	if !bytes.HasPrefix(data, []byte("RIFF")) || core.WAVPeak(data) < 1000 {
		t.Fatalf("not audible WAV (peak %d)", core.WAVPeak(data))
	}
}
