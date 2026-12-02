package adapters

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGivenPhonemiserEmitsAPhoneTheModelLacksWhenScriptRunsThenItRefusesNamesThePhoneAndWritesNoWAV(t *testing.T) {
	// S5/F2: the real script against a stub piper package
	// given
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not on PATH")
	}
	stubs := t.TempDir()
	if err := os.MkdirAll(filepath.Join(stubs, "piper"), 0700); err != nil {
		t.Fatal(err)
	}
	// numpy is imported at the top of the script; an empty stub is enough
	// because the script aborts before using it
	if err := os.WriteFile(filepath.Join(stubs, "numpy.py"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	stubPiper := `class SynthesisConfig:
    pass


class _Config:
    phoneme_id_map = {"a": [1]}
    sample_rate = 22050


class PiperVoice:
    config = _Config()

    @classmethod
    def load(cls, path):
        return cls()

    def phonemize(self, text):
        return [["a", "t"]]
`
	if err := os.WriteFile(filepath.Join(stubs, "piper", "__init__.py"), []byte(stubPiper), 0600); err != nil {
		t.Fatal(err)
	}
	wavPath := filepath.Join(t.TempDir(), "out.wav")
	cmd := exec.Command(python, "-c", piperTextSynthesisScript, "unused.onnx", wavPath)
	cmd.Env = append(os.Environ(), "PYTHONPATH="+stubs)
	cmd.Stdin = strings.NewReader(`"hat"`)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// when
	err = cmd.Run()
	// then
	if err == nil {
		t.Fatal("script succeeded, want a refusal")
	}
	if !strings.Contains(stderr.String(), "'t'") {
		t.Fatalf("stderr does not name the phone: %q", stderr.String())
	}
	if bytes.Contains(stdout.Bytes(), []byte("RIFF")) {
		t.Fatal("stdout carries a WAV")
	}
	if info, statErr := os.Stat(wavPath); statErr == nil && info.Size() > 0 {
		t.Fatalf("a WAV was written (%d bytes)", info.Size())
	}
}
