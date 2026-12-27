package tts

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/subtitles"
)

func TestParseEncodeAndResampleWAV(t *testing.T) {
	samples := []int16{0, 1000, -1000, 32767}
	wav := EncodeWAV(samples, 22050)
	pcm, err := ParseWAV(wav)
	if err != nil {
		t.Fatalf("ParseWAV: %v", err)
	}
	if pcm.SampleRate != 22050 || len(pcm.Samples) != len(samples) {
		t.Fatalf("decoded WAV mismatch: %+v", pcm)
	}
	for i, s := range samples {
		if pcm.Samples[i] != s {
			t.Fatalf("sample %d = %d, want %d", i, pcm.Samples[i], s)
		}
	}
	// Stereo 8-bit WAV downmixes to mono.
	stereo := buildRawWAV(8000, 2, 8, []byte{128, 128, 255, 0})
	stereoPCM, err := ParseWAV(stereo)
	if err != nil || stereoPCM.SampleRate != 8000 || len(stereoPCM.Samples) != 2 {
		t.Fatalf("stereo 8-bit WAV: %+v, %v", stereoPCM, err)
	}
	if stereoPCM.Samples[0] != 0 || stereoPCM.Samples[1] != -128 {
		t.Fatalf("stereo downmix mismatch: %v", stereoPCM.Samples)
	}
	resampled := ResampleMono([]int16{0, 100, 200, 300}, 8000, 16000)
	if len(resampled) != 8 {
		t.Fatalf("resampled length = %d, want 8", len(resampled))
	}
	if _, err := ParseWAV([]byte("not a wav")); err == nil {
		t.Fatal("invalid WAV must fail")
	}
}

func buildRawWAV(rate int, channels, bits int, data []byte) []byte {
	buf := make([]byte, 44+len(data))
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+len(data)))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(buf[24:28], uint32(rate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(rate*channels*bits/8))
	binary.LittleEndian.PutUint16(buf[32:34], uint16(channels*bits/8))
	binary.LittleEndian.PutUint16(buf[34:36], uint16(bits))
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(len(data)))
	copy(buf[44:], data)
	return buf
}

type fakeSynth struct {
	calls      int
	scales     []float64
	err        error
	sampleRate int
	baseDur    time.Duration
	longFactor float64
}

func (f *fakeSynth) Synthesize(_ context.Context, text string, opts SynthOptions) ([]byte, error) {
	f.calls++
	scale := opts.LengthScale
	if scale <= 0 {
		scale = 1
	}
	f.scales = append(f.scales, scale)
	if f.err != nil {
		return nil, f.err
	}
	rate := f.sampleRate
	if rate <= 0 {
		rate = 16000
	}
	dur := f.baseDur
	if dur <= 0 {
		dur = 500 * time.Millisecond
	}
	if f.longFactor > 0 {
		dur = time.Duration(float64(dur) * f.longFactor)
	}
	dur = time.Duration(float64(dur) / scale)
	n := int(dur.Seconds() * float64(rate))
	if n < 1 {
		n = 1
	}
	samples := make([]int16, n)
	for i := range samples {
		samples[i] = int16(8000 * math.Sin(float64(i)*0.1))
	}
	return EncodeWAV(samples, rate), nil
}

func TestBuildVoiceTimelineMixingFitAndSkip(t *testing.T) {
	cues := []subtitles.Cue{
		{Start: 0, End: 2 * time.Second, Text: "Hello world"},
		{Start: 2 * time.Second, End: 3 * time.Second, Text: "♪ ♪"},
		{Start: 3 * time.Second, End: 500 * time.Millisecond * 2, Text: "This is a long line that needs to be sped up significantly"},
	}
	// The fake synth's baseDur is 1s; cue 3 window is ~2s? Make it tighter: 3.0-3.4s.
	cues[2].End = 3400 * time.Millisecond
	synth := &fakeSynth{sampleRate: 16000, baseDur: time.Second}
	var progressCalls int
	result, err := BuildVoiceTimeline(context.Background(), synth, cues, TimelineOptions{
		Voice:    "ru-test",
		Speed:    1.0,
		Progress: func(done, total int) { progressCalls++ },
	})
	if err != nil {
		t.Fatalf("BuildVoiceTimeline: %v", err)
	}
	if result.SpokenCues != 2 || result.TotalCues != 3 {
		t.Fatalf("spoken/total = %d/%d, want 2/3", result.SpokenCues, result.TotalCues)
	}
	if result.SampleRate != 16000 || result.DurationSeconds < 3.7 || result.DurationSeconds > 4.1 {
		t.Fatalf("unexpected track duration: %.2fs", result.DurationSeconds)
	}
	// Cue 3 (1s speech in 0.4s window) triggers a second, faster synthesis.
	if synth.calls != 3 {
		t.Fatalf("synth calls = %d, want 3 (2 cues + 1 speed-up for cue 3): scales=%v", synth.calls, synth.scales)
	}
	if len(synth.scales) < 3 || synth.scales[2] >= 0.6 || synth.scales[2] < 0.45 {
		t.Fatalf("speed-up length scale not applied sensibly: %v", synth.scales)
	}
	if progressCalls != 3 {
		t.Fatalf("progress calls = %d, want 3", progressCalls)
	}
	pcm, err := ParseWAV(result.WAV)
	if err != nil || pcm.SampleRate != 16000 {
		t.Fatalf("result WAV invalid: %v", err)
	}
	// Silence at 2.0-2.5s where the music-only cue was skipped.
	quiet := pcm.Samples[int(2.2*16000):int(2.4*16000)]
	for _, s := range quiet {
		if s != 0 {
			t.Fatalf("expected silence during skipped cue, got %d", s)
		}
	}
	// Audio present at cue 1 start.
	start := pcm.Samples[1000:2000]
	nonZero := false
	for _, s := range start {
		if s != 0 {
			nonZero = true
			break
		}
	}
	if !nonZero {
		t.Fatal("expected synthesized audio at the first cue")
	}
}

func TestBuildVoiceTimelineTotalDurationAndErrors(t *testing.T) {
	cues := []subtitles.Cue{{Start: time.Second, End: 2 * time.Second, Text: "Привет"}}
	result, err := BuildVoiceTimeline(context.Background(), &fakeSynth{baseDur: 300 * time.Millisecond}, cues, TimelineOptions{TotalDuration: 10 * time.Second, Speed: 1.5})
	if err != nil {
		t.Fatalf("timeline: %v", err)
	}
	if result.DurationSeconds < 9.9 || result.DurationSeconds > 10.1 {
		t.Fatalf("total duration not honored: %.2f", result.DurationSeconds)
	}
	synth := &fakeSynth{}
	if _, err := BuildVoiceTimeline(context.Background(), nil, cues, TimelineOptions{}); err == nil {
		t.Fatal("nil synth must fail")
	}
	if _, err := BuildVoiceTimeline(context.Background(), synth, nil, TimelineOptions{}); err == nil {
		t.Fatal("empty cues must fail")
	}
	if _, err := BuildVoiceTimeline(context.Background(), synth, []subtitles.Cue{{Start: 0, End: time.Second, Text: "♪"}}, TimelineOptions{}); err == nil {
		t.Fatal("music-only cues must fail")
	}
	if _, err := BuildVoiceTimeline(context.Background(), &fakeSynth{err: errors.New("boom")}, cues, TimelineOptions{}); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("synth error not propagated: %v", err)
	}
}

func TestNewPiperValidationAndVoiceArchive(t *testing.T) {
	if _, err := NewPiper(PiperOptions{}); err == nil {
		t.Fatal("empty data dir must fail")
	}
	p, err := NewPiper(PiperOptions{DataDir: t.TempDir(), Voices: []VoiceSpec{{ID: "ru-test", ArchiveURL: "https://example.com/v.tar.gz"}}, DefaultVoice: "ru-test", AllowDownload: false})
	if err != nil {
		t.Fatal(err)
	}
	if voices := p.AvailableVoices(); len(voices) != 1 || voices[0] != "ru-test" {
		t.Fatalf("voices = %v", voices)
	}
	if _, err := p.ensureVoice(context.Background(), "missing"); !errors.Is(err, ErrVoiceUnavailable) {
		t.Fatalf("missing voice error = %v", err)
	}
	if _, err := p.ensureVoice(context.Background(), "ru-test"); !errors.Is(err, ErrVoiceUnavailable) {
		t.Fatalf("not installed voice error = %v", err)
	}
	if err := validateVoiceURL("http://127.0.0.1/x", false); err == nil {
		t.Fatal("private voice URL must be rejected in production mode")
	}
}
