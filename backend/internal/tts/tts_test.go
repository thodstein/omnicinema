package tts

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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

func TestEnsureVoiceConcurrentSingleflight(t *testing.T) {
	archive := buildTarGzBytes(t, []testArchiveEntry{
		{Name: "voice.onnx", Body: []byte("onnx-model")},
		{Name: "voice.onnx.json", Body: []byte(`{"espeak":{"voice":"ru"}}`)},
	})
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(80 * time.Millisecond)
		_, _ = w.Write(archive)
	}))
	defer srv.Close()
	dataDir := t.TempDir()
	p, err := NewPiper(PiperOptions{
		DataDir: dataDir,
		Voices: []VoiceSpec{{
			ID:         "ru-conc",
			ArchiveURL: srv.URL + "/voice.tar.gz",
			SHA256:     sha256HexBytes(archive),
		}},
		DefaultVoice:      "ru-conc",
		AllowDownload:     true,
		AllowPrivateHosts: true,
	})
	if err != nil {
		t.Fatalf("NewPiper: %v", err)
	}
	const goroutines = 5
	var wg sync.WaitGroup
	voices := make([]*loadedVoice, goroutines)
	errs := make([]error, goroutines)
	start := make(chan struct{})
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			voices[i], errs[i] = p.ensureVoice(context.Background(), "ru-conc")
		}(i)
	}
	close(start)
	wg.Wait()
	for i := 0; i < goroutines; i++ {
		if errs[i] != nil {
			t.Fatalf("goroutine %d: %v", i, errs[i])
		}
		if voices[i] == nil {
			t.Fatalf("goroutine %d: nil loadedVoice", i)
		}
		if voices[i] != voices[0] {
			t.Fatalf("goroutine %d got a different *loadedVoice", i)
		}
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("HTTP requests = %d, want 1", got)
	}
}

func TestTwoPiperInstancesShareDataDirVoiceLock(t *testing.T) {
	archive := buildTarGzBytes(t, []testArchiveEntry{
		{Name: "voice.onnx", Body: []byte("onnx-model")},
		{Name: "voice.onnx.json", Body: []byte(`{"espeak":{"voice":"ru"}}`)},
	})
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(60 * time.Millisecond)
		_, _ = w.Write(archive)
	}))
	defer srv.Close()
	dataDir := t.TempDir()
	opts := PiperOptions{
		DataDir: dataDir,
		Voices: []VoiceSpec{{
			ID:         "ru-shared",
			ArchiveURL: srv.URL + "/voice.tar.gz",
			SHA256:     sha256HexBytes(archive),
		}},
		DefaultVoice:      "ru-shared",
		AllowDownload:     true,
		AllowPrivateHosts: true,
	}
	p1, err := NewPiper(opts)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := NewPiper(opts)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	voices := make([]*loadedVoice, 2)
	errs := make([]error, 2)
	start := make(chan struct{})
	for i, p := range []*Piper{p1, p2} {
		wg.Add(1)
		go func(i int, p *Piper) {
			defer wg.Done()
			<-start
			voices[i], errs[i] = p.ensureVoice(context.Background(), "ru-shared")
		}(i, p)
	}
	close(start)
	wg.Wait()
	for i := 0; i < 2; i++ {
		if errs[i] != nil || voices[i] == nil {
			t.Fatalf("instance %d: voice=%v err=%v", i, voices[i], errs[i])
		}
	}
	if voices[0].config.ModelFn != voices[1].config.ModelFn {
		t.Fatalf("model paths differ: %q vs %q", voices[0].config.ModelFn, voices[1].config.ModelFn)
	}
	if hits.Load() != 1 {
		t.Fatalf("HTTP requests across two instances = %d, want 1", hits.Load())
	}
}

func TestEnsureVoiceRetryAfterFailure(t *testing.T) {
	archive := buildTarGzBytes(t, []testArchiveEntry{
		{Name: "voice.onnx", Body: []byte("onnx-model")},
		{Name: "voice.onnx.json", Body: []byte(`{"espeak":{"voice":"ru"}}`)},
	})
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(archive)
	}))
	defer srv.Close()
	p, err := NewPiper(PiperOptions{
		DataDir: t.TempDir(),
		Voices: []VoiceSpec{{
			ID:         "ru-retry",
			ArchiveURL: srv.URL + "/voice.tar.gz",
			SHA256:     sha256HexBytes(archive),
		}},
		DefaultVoice:      "ru-retry",
		AllowDownload:     true,
		AllowPrivateHosts: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.ensureVoice(context.Background(), "ru-retry"); err == nil || !errors.Is(err, ErrVoiceUnavailable) {
		t.Fatalf("first ensureVoice error = %v, want ErrVoiceUnavailable", err)
	}
	voice, err := p.ensureVoice(context.Background(), "ru-retry")
	if err != nil || voice == nil {
		t.Fatalf("retry ensureVoice = %v, %v", voice, err)
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("HTTP requests = %d, want 2 (one failure + one retry)", got)
	}
}

func newLimiterTestPiper(t *testing.T, maxConcurrent int) *Piper {
	t.Helper()
	p, err := NewPiper(PiperOptions{
		DataDir:       t.TempDir(),
		Voices:        []VoiceSpec{{ID: "ru-test"}},
		DefaultVoice:  "ru-test",
		MaxConcurrent: maxConcurrent,
	})
	if err != nil {
		t.Fatalf("NewPiper: %v", err)
	}
	voiceDir := t.TempDir()
	p.mu.Lock()
	p.loaded["ru-test"] = &loadedVoice{
		config: VoiceConfig{
			VoiceName: "ru-test",
			ModelFn:   filepath.Join(voiceDir, "voice.onnx"),
			ConfigFn:  filepath.Join(voiceDir, "voice.onnx.json"),
		},
		dir: voiceDir,
	}
	p.binaries["embedded"] = &piperBinary{
		exe: filepath.Join(voiceDir, "piper"),
		dir: voiceDir,
	}
	p.mu.Unlock()
	return p
}

func TestNewPiperMaxConcurrentClamp(t *testing.T) {
	cases := []struct {
		in   int
		want int
	}{
		{in: 0, want: 2},
		{in: -3, want: 1},
		{in: 1, want: 1},
		{in: 2, want: 2},
		{in: 8, want: 8},
		{in: 100, want: 8},
	}
	for _, tc := range cases {
		p, err := NewPiper(PiperOptions{DataDir: t.TempDir(), MaxConcurrent: tc.in})
		if err != nil {
			t.Fatalf("NewPiper(%d): %v", tc.in, err)
		}
		if got := cap(p.sem); got != tc.want {
			t.Fatalf("MaxConcurrent(%d) semaphore = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestSynthesizeMaxConcurrentLimiter(t *testing.T) {
	p := newLimiterTestPiper(t, 2)
	var active, maxActive atomic.Int32
	p.runSynth = func(_ context.Context, _ *piperBinary, _ *loadedVoice, _ string, _ float64, _ time.Duration) ([]byte, error) {
		cur := active.Add(1)
		for {
			prev := maxActive.Load()
			if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(60 * time.Millisecond)
		active.Add(-1)
		return EncodeWAV([]int16{0, 1000}, 16000), nil
	}
	const goroutines = 6
	var wg sync.WaitGroup
	errs := make([]error, goroutines)
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = p.Synthesize(context.Background(), "Привет", SynthOptions{Voice: "ru-test"})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("goroutine %d: %v", i, err)
		}
	}
	if got := maxActive.Load(); got > 2 {
		t.Fatalf("max concurrent processes = %d, want <= 2", got)
	} else if got < 2 {
		t.Fatalf("max concurrent processes = %d, want > 1 (parallelism must be preserved)", got)
	}
}

func TestSynthesizeContextCancelWhileWaitingLimiter(t *testing.T) {
	p := newLimiterTestPiper(t, 1)
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	p.runSynth = func(_ context.Context, _ *piperBinary, _ *loadedVoice, _ string, _ float64, _ time.Duration) ([]byte, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-release
		return EncodeWAV([]int16{0, 10}, 16000), nil
	}
	firstDone := make(chan error, 1)
	go func() {
		_, err := p.Synthesize(context.Background(), "Первый", SynthOptions{Voice: "ru-test"})
		firstDone <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("first synthesis did not start")
	}
	ctx, cancel := context.WithCancel(context.Background())
	secondDone := make(chan error, 1)
	go func() {
		_, err := p.Synthesize(ctx, "Второй", SynthOptions{Voice: "ru-test"})
		secondDone <- err
	}()
	select {
	case err := <-secondDone:
		t.Fatalf("second synthesis returned before cancellation: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-secondDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("second synthesis error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("second synthesis did not respect context cancellation while waiting")
	}
	close(release)
	select {
	case err := <-firstDone:
		if err != nil {
			t.Fatalf("first synthesis: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("first synthesis did not finish")
	}
	canceledCtx, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if _, err := p.Synthesize(canceledCtx, "Третий", SynthOptions{Voice: "ru-test"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled synthesis error = %v, want context.Canceled", err)
	}
}

func TestCloseDoesNotBreakInFlightSynthesis(t *testing.T) {
	p := newLimiterTestPiper(t, 2)
	started := make(chan struct{})
	release := make(chan struct{})
	p.runSynth = func(_ context.Context, _ *piperBinary, _ *loadedVoice, _ string, _ float64, _ time.Duration) ([]byte, error) {
		close(started)
		<-release
		return EncodeWAV([]int16{0, 10}, 16000), nil
	}
	done := make(chan error, 1)
	go func() {
		_, err := p.Synthesize(context.Background(), "Привет", SynthOptions{Voice: "ru-test"})
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("synthesis did not start")
	}
	if err := p.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("in-flight synthesis failed after Close: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight synthesis did not finish after Close")
	}
	if _, err := p.Synthesize(context.Background(), "Привет", SynthOptions{Voice: "ru-test"}); err == nil || !strings.Contains(err.Error(), "остановлен") {
		t.Fatalf("new synthesis after Close = %v, want closed error", err)
	}
}

func TestVoicePathAndDownloadSecurityInvariants(t *testing.T) {
	base := t.TempDir()
	for _, id := range []string{"", ".", "..", "../x", "a/b", "a b", "ид"} {
		if _, err := voiceDirPath(base, id); err == nil {
			t.Errorf("voiceDirPath(%q) must fail", id)
		}
	}
	dir, err := voiceDirPath(base, "ru_RU-test.1")
	if err != nil {
		t.Fatalf("valid voiceDirPath: %v", err)
	}
	wantDir := filepath.Join(base, "voices", "ru_RU-test.1")
	if dir != wantDir {
		t.Fatalf("voiceDirPath = %q, want %q", dir, wantDir)
	}

	if err := validateVoiceURL("http://example.org/v.tar.gz", false); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("public HTTP voice URL error = %v", err)
	}
	if err := validateVoiceURL("https://127.0.0.1/v.tar.gz", false); err == nil {
		t.Fatal("private IP voice URL must be rejected")
	}
	if err := validateVoiceURL("https://example.org/v.tar.gz", false); err != nil {
		t.Fatalf("public HTTPS voice URL rejected: %v", err)
	}
	if err := validateVoiceURL("http://127.0.0.1/v.tar.gz", true); err != nil {
		t.Fatalf("private test HTTP voice URL rejected: %v", err)
	}

	specNoSHA := VoiceSpec{ID: "ru-nosha", ArchiveURL: "https://example.org/v.tar.gz"}
	if err := downloadAndExtractVoice(context.Background(), http.DefaultClient, specNoSHA, filepath.Join(base, "voices", "ru-nosha"), false); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("archive download without SHA error = %v", err)
	}
	specNoConfigSHA := VoiceSpec{
		ID: "ru-noconfigsha", ModelURL: "https://example.org/m.onnx", ConfigURL: "https://example.org/m.onnx.json",
		ModelSHA256: strings.Repeat("a", 64),
	}
	if err := downloadVoiceModelFiles(context.Background(), http.DefaultClient, specNoConfigSHA, filepath.Join(base, "voices", "ru-noconfigsha"), false); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("direct voice without config SHA error = %v", err)
	}

	redirectClient := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": []string{"http://example.org/voice.tar.gz"}},
			Body:       http.NoBody,
			Request:    req,
		}, nil
	})}
	specRedirect := VoiceSpec{ID: "ru-redirect", ArchiveURL: "https://example.org/voice.tar.gz", SHA256: strings.Repeat("a", 64)}
	if err := downloadAndExtractVoice(context.Background(), redirectClient, specRedirect, filepath.Join(base, "voices", "ru-redirect"), false); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("HTTP redirect from HTTPS voice URL error = %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestEnsureVoiceSharedInstallSurvivesCanceledCaller(t *testing.T) {
	archive := buildTarGzBytes(t, []testArchiveEntry{
		{Name: "voice.onnx", Body: []byte("onnx-model")},
		{Name: "voice.onnx.json", Body: []byte(`{"espeak":{"voice":"ru"}}`)},
	})
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		once.Do(func() { close(started) })
		<-release
		_, _ = w.Write(archive)
	}))
	defer srv.Close()
	p, err := NewPiper(PiperOptions{
		DataDir: t.TempDir(),
		Voices: []VoiceSpec{{
			ID:         "ru-cancel",
			ArchiveURL: srv.URL + "/voice.tar.gz",
			SHA256:     sha256HexBytes(archive),
		}},
		DefaultVoice:      "ru-cancel",
		AllowDownload:     true,
		AllowPrivateHosts: true,
	})
	if err != nil {
		t.Fatalf("NewPiper: %v", err)
	}
	ctx1, cancel1 := context.WithCancel(context.Background())
	err1 := make(chan error, 1)
	go func() {
		_, err := p.ensureVoice(ctx1, "ru-cancel")
		err1 <- err
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("shared download did not start")
	}
	err2 := make(chan error, 1)
	go func() {
		_, err := p.ensureVoice(context.Background(), "ru-cancel")
		err2 <- err
	}()
	// Give the second caller a moment to join the singleflight, then cancel
	// the first caller while the shared HTTP request is still blocked.
	time.Sleep(50 * time.Millisecond)
	cancel1()
	select {
	case err := <-err1:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("first caller error = %v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("canceled first caller did not return promptly")
	}
	close(release)
	select {
	case err := <-err2:
		if err != nil {
			t.Fatalf("second caller failed after first cancel: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second caller did not finish")
	}
	if hits.Load() != 1 {
		t.Fatalf("HTTP requests = %d, want 1", hits.Load())
	}
}

func TestParseWAVInvalidBitDepthDoesNotPanic(t *testing.T) {
	valid := EncodeWAV([]int16{100, -100}, 8000)
	for _, bits := range []uint16{0, 4, 24} {
		broken := append([]byte(nil), valid...)
		binary.LittleEndian.PutUint16(broken[34:36], bits)
		if _, err := ParseWAV(broken); err == nil {
			t.Errorf("ParseWAV with %d bits must fail", bits)
		}
	}
}
