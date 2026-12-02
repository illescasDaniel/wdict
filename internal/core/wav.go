package core

import "encoding/binary"

// minAudiblePeak is the peak 16-bit amplitude below which a WAV counts as
// silent: silence decodes to 0, audible speech is far above.
const minAudiblePeak = 1000

// wavAudible reports whether a RIFF/WAVE holds 16-bit PCM audio whose peak
// amplitude reaches minAudiblePeak. Malformed or too-short data is not audible.
func wavAudible(data []byte) bool {
	return WAVPeak(data) >= minAudiblePeak
}

// WAVPeak walks the RIFF chunks to the "data" chunk and returns the peak
// absolute 16-bit sample amplitude; 0 when the data is malformed or has no
// data chunk.
func WAVPeak(data []byte) int {
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return 0
	}
	for pos := 12; pos+8 <= len(data); {
		id := string(data[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		body := pos + 8
		if id == "data" {
			end := body + size
			if size < 0 || end > len(data) || end < body {
				end = len(data) // streamed WAVs may declare a bogus size
			}
			peak := 0
			for i := body; i+1 < end; i += 2 {
				sample := int(int16(binary.LittleEndian.Uint16(data[i:])))
				if sample < 0 {
					sample = -sample
				}
				if sample > peak {
					peak = sample
				}
			}
			return peak
		}
		next := body + size + size%2
		if size < 0 || next <= pos || next > len(data) {
			return 0
		}
		pos = next
	}
	return 0
}
