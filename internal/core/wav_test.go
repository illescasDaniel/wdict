package core

import (
	"context"
	"encoding/binary"
	"testing"
)

func pcmWAV(samples ...int16) []byte {
	data := make([]byte, 0, 44+2*len(samples))
	le := binary.LittleEndian
	data = append(data, "RIFF"...)
	data = le.AppendUint32(data, uint32(36+2*len(samples)))
	data = append(data, "WAVEfmt "...)
	data = le.AppendUint32(data, 16)
	data = le.AppendUint16(data, 1)
	data = le.AppendUint16(data, 1)
	data = le.AppendUint32(data, 22050)
	data = le.AppendUint32(data, 44100)
	data = le.AppendUint16(data, 2)
	data = le.AppendUint16(data, 16)
	data = append(data, "data"...)
	data = le.AppendUint32(data, uint32(2*len(samples)))
	for _, s := range samples {
		data = le.AppendUint16(data, uint16(s))
	}
	return data
}

func TestGivenSpellingPunctuationWhenEspeakReturnsSilentWavThenNoSynthesisMessage(t *testing.T) {
	// given (S7/F4): Piper refuses, eSpeak returns a valid but silent WAV
	for _, headword := range []string{"?!", "...", "-", "—"} {
		t.Run(headword, func(t *testing.T) {
			piper := &fakePiper{textErr: errFake("no phones")}
			voices := &fakeVoices{available: true, outputs: map[voiceCall][]byte{
				{voice: "en-us", text: headword}: pcmWAV(0, 0, 0, 0),
			}}
			s := piperService(piper, voices)
			// when
			result := s.Play(context.Background(), PlayRequest{Mode: PlaySpelling, Language: English, Headword: headword})
			// then
			if result.Message != CopyNoSynthesis || result.Audio != "" || result.Source != "" || result.Played {
				t.Fatalf("result %+v", result)
			}
		})
	}
}

func TestGivenSpellingWordWhenEspeakReturnsAudibleWavThenItPlaysUnchanged(t *testing.T) {
	// given (S3): Piper absent, eSpeak returns audible audio
	wav := pcmWAV(0, 5000, -5000, 0)
	piper := &fakePiper{available: func(Language) bool { return false }}
	voices := &fakeVoices{available: true, outputs: map[voiceCall][]byte{{voice: "en-us", text: "table"}: wav}}
	s := piperService(piper, voices)
	// when
	result := s.Play(context.Background(), PlayRequest{Mode: PlaySpelling, Language: English, Headword: "table"})
	// then
	if result.Source != PlayVoice || result.Message != "" || result.Audio != audioDataURI("audio/wav", wav) {
		t.Fatalf("result %+v", result)
	}
}

func TestGivenMalformedOrShortWavWhenCheckingAudibilityThenNotAudibleWithoutPanic(t *testing.T) {
	good := pcmWAV(0, 5000)
	cases := map[string][]byte{
		"nil":             nil,
		"short":           []byte("RIFF"),
		"header only":     good[:12],
		"truncated chunk": good[:30],
		"no data chunk":   good[:36],
		"not riff":        []byte("WAVDATA and some more bytes"),
		"huge chunk size": append(append([]byte{}, good[:16]...), 0xff, 0xff, 0xff, 0xff),
		"silent":          pcmWAV(0, 0, 999, -999),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			if wavAudible(data) {
				t.Fatalf("audible: %v", data)
			}
		})
	}
	if !wavAudible(good) || !wavAudible(pcmWAV(-1000)) {
		t.Fatal("audible wav reported silent")
	}
}

func TestGivenMalformedOrShortWavWhenWAVPeakThenZeroWithoutPanic(t *testing.T) {
	good := pcmWAV(0, 5000)
	for name, data := range map[string][]byte{"nil": nil, "short": []byte("RIFF"), "truncated": good[:30], "not riff": []byte("WAVDATA and some more bytes")} {
		if got := WAVPeak(data); got != 0 {
			t.Fatalf("%s: peak %d", name, got)
		}
	}
	if got := WAVPeak(good); got != 5000 {
		t.Fatalf("good peak %d", got)
	}
}

type errFake string

func (e errFake) Error() string { return string(e) }
