package tts

import (
	"encoding/binary"
	"math"
	"testing"
)

func buildFloatWAV(rate, channels int, samples []float32) []byte {
	dataSize := len(samples) * 4
	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 3) // IEEE float
	binary.LittleEndian.PutUint16(buf[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(buf[24:28], uint32(rate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(rate*channels*4))
	binary.LittleEndian.PutUint16(buf[32:34], uint16(channels*4))
	binary.LittleEndian.PutUint16(buf[34:36], 32)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))
	for i, s := range samples {
		binary.LittleEndian.PutUint32(buf[44+i*4:48+i*4], math.Float32bits(s))
	}
	return buf
}

func TestParseFloat32WAVFromPiper19(t *testing.T) {
	// Mono float32 stereo-like mix and clipping checks.
	wav := buildFloatWAV(22050, 1, []float32{0, 0.5, -0.5, 2.0, -2.0})
	pcm, err := ParseWAV(wav)
	if err != nil {
		t.Fatalf("ParseWAV float32: %v", err)
	}
	if pcm.SampleRate != 22050 || len(pcm.Samples) != 5 {
		t.Fatalf("pcm = %+v", pcm)
	}
	want := []int16{0, 16384, -16384, 32767, -32767}
	for i := range want {
		if pcm.Samples[i] != want[i] {
			t.Fatalf("sample[%d] = %d, want %d", i, pcm.Samples[i], want[i])
		}
	}
	// Stereo float32 downmixes to mono.
	stereo := buildFloatWAV(16000, 2, []float32{0.5, 0.25, -1.0, 0.0})
	spcm, err := ParseWAV(stereo)
	if err != nil {
		t.Fatalf("stereo float: %v", err)
	}
	if len(spcm.Samples) != 2 || spcm.Samples[0] < 12286 || spcm.Samples[0] > 12290 || spcm.Samples[1] != -16384 {
		t.Fatalf("stereo float downmix = %v", spcm.Samples)
	}
	// Reject invalid float bit depth.
	bad := buildFloatWAV(16000, 1, []float32{0.1})
	binary.LittleEndian.PutUint16(bad[34:36], 16)
	if _, err := ParseWAV(bad); err == nil {
		t.Fatal("invalid float bit depth must fail")
	}
}
