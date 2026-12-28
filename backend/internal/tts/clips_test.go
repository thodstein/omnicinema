package tts

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/subtitles"
)

type safeFakeSynth struct {
	mu         sync.Mutex
	calls      int
	scales     []float64
	active     int
	maxActive  int
	baseDur    time.Duration
	rate       int
	err        error
	block      chan struct{}
	onCallHook func()
}

func (s *safeFakeSynth) Synthesize(ctx context.Context, _ string, opts SynthOptions) ([]byte, error) {
	s.mu.Lock()
	s.calls++
	scale := opts.LengthScale
	if scale <= 0 {
		scale = 1
	}
	s.scales = append(s.scales, scale)
	s.active++
	if s.active > s.maxActive {
		s.maxActive = s.active
	}
	err := s.err
	hook := s.onCallHook
	block := s.block
	dur := s.baseDur
	if dur <= 0 {
		dur = 500 * time.Millisecond
	}
	dur = time.Duration(float64(dur) / scale)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.active--
		s.mu.Unlock()
	}()
	if hook != nil {
		hook()
	}
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, err
	}
	rate := s.rate
	if rate <= 0 {
		rate = 16000
	}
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

func TestBuildCueClipsTimelineFitSkipAndGain(t *testing.T) {
	cues := []subtitles.Cue{
		{Start: 0, End: 2 * time.Second, Text: "Hello world"},
		{Start: 2 * time.Second, End: 3 * time.Second, Text: "♪"},
		{Start: 3 * time.Second, End: 3400 * time.Millisecond, Text: "This is a long line that needs to be sped up significantly"},
	}
	synth := &safeFakeSynth{rate: 16000, baseDur: time.Second}
	var (
		clips    []ClipInfo
		wavs     [][]byte
		progress []int
	)
	result, err := BuildCueClips(context.Background(), synth, cues, ClipOptions{
		Voice:   "ru-test",
		Speed:   1.0,
		Workers: 1,
		Progress: func(done, total int) {
			if total != 3 {
				t.Errorf("progress total = %d, want 3", total)
			}
			progress = append(progress, done)
		},
		WriteClip: func(info ClipInfo, wav []byte) error {
			clips = append(clips, info)
			wavs = append(wavs, wav)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("BuildCueClips: %v", err)
	}
	if result.SpokenCues != 2 || result.TotalCues != 3 || result.TrimmedCues != 1 {
		t.Fatalf("spoken/total/trimmed = %d/%d/%d", result.SpokenCues, result.TotalCues, result.TrimmedCues)
	}
	if result.SampleRate != 16000 || result.DurationSeconds < 3.85 || result.DurationSeconds > 3.95 {
		t.Fatalf("timeline: rate=%d duration=%.2f", result.SampleRate, result.DurationSeconds)
	}
	if len(result.Clips) != 2 || len(clips) != 2 {
		t.Fatalf("clips = %d/%d, want 2/2", len(result.Clips), len(clips))
	}
	if result.Clips[0].Index != 1 || result.Clips[0].CueIndex != 0 || result.Clips[1].Index != 2 || result.Clips[1].CueIndex != 2 {
		t.Fatalf("clip indices = %+v", result.Clips)
	}
	if result.Clips[0].Start != 0 || result.Clips[1].Start != 3000*time.Millisecond {
		t.Fatalf("clip starts = %v, %v", result.Clips[0].Start, result.Clips[1].Start)
	}
	if result.Clips[1].Samples != 14400 || !result.Clips[1].Trimmed || result.Clips[0].Trimmed {
		t.Fatalf("trim info = %+v", result.Clips[1])
	}
	if result.TotalBytes != int64(len(wavs[0])+len(wavs[1])) {
		t.Fatalf("TotalBytes = %d", result.TotalBytes)
	}
	if len(progress) == 0 || progress[len(progress)-1] != 3 {
		t.Fatalf("progress = %v, want final 3", progress)
	}
	// Cue 3 (1s speech in a 0.9s effective window) triggers a faster retry:
	// 2 cues + 1 retry.
	synth.mu.Lock()
	calls := synth.calls
	scales := append([]float64(nil), synth.scales...)
	synth.mu.Unlock()
	if calls != 3 || len(scales) != 3 || scales[2] >= 0.6 || scales[2] < 0.45 {
		t.Fatalf("synth calls=%d scales=%v", calls, scales)
	}
	// Clips are valid WAVs, carry the 0.8 voice-over gain and a fade-out on the
	// trimmed clip.
	for i, wav := range wavs {
		pcm, err := ParseWAV(wav)
		if err != nil || pcm.SampleRate != 16000 || len(pcm.Samples) != clips[i].Samples {
			t.Fatalf("clip %d invalid: %v", i, err)
		}
		var maxAbs int16
		for _, s := range pcm.Samples {
			if s < 0 {
				s = -s
			}
			if s > maxAbs {
				maxAbs = s
			}
		}
		if maxAbs == 0 || maxAbs > 6500 {
			t.Fatalf("clip %d gain not applied (max=%d)", i, maxAbs)
		}
		if clips[i].Trimmed && pcm.Samples[len(pcm.Samples)-1] != 0 {
			t.Fatalf("trimmed clip %d must end with fade-out, last=%d", i, pcm.Samples[len(pcm.Samples)-1])
		}
	}
}

func TestBuildCueClipsParallelWorkersAndSortedManifest(t *testing.T) {
	cues := make([]subtitles.Cue, 0, 6)
	for i := 0; i < 6; i++ {
		start := time.Duration(i) * time.Second
		cues = append(cues, subtitles.Cue{Start: start, End: start + 900*time.Millisecond, Text: "Реплика"})
	}
	block := make(chan struct{})
	ready := make(chan struct{}, 6)
	synth := &safeFakeSynth{baseDur: 200 * time.Millisecond, block: block, onCallHook: func() {
		ready <- struct{}{}
	}}
	var written []int
	var mu sync.Mutex
	type outcome struct {
		res *ClipTimeline
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		res, err := BuildCueClips(context.Background(), synth, cues, ClipOptions{
			Voice: "ru-test", Workers: 2,
			WriteClip: func(info ClipInfo, _ []byte) error {
				mu.Lock()
				written = append(written, info.Index)
				mu.Unlock()
				return nil
			},
		})
		done <- outcome{res, err}
	}()
	for i := 0; i < 2; i++ {
		select {
		case <-ready:
		case <-time.After(3 * time.Second):
			t.Fatalf("worker %d did not start", i+1)
		}
	}
	close(block)
	var out outcome
	select {
	case out = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("BuildCueClips hung")
	}
	if out.err != nil {
		t.Fatalf("BuildCueClips: %v", out.err)
	}
	synth.mu.Lock()
	maxActive := synth.maxActive
	synth.mu.Unlock()
	if maxActive < 2 || maxActive > 2 {
		t.Fatalf("maxActive = %d, want 2", maxActive)
	}
	if out.res.SpokenCues != 6 || len(out.res.Clips) != 6 {
		t.Fatalf("spoken=%d clips=%d", out.res.SpokenCues, len(out.res.Clips))
	}
	for i, meta := range out.res.Clips {
		if meta.Index != i+1 || meta.CueIndex != i || meta.Start != time.Duration(i)*time.Second {
			t.Fatalf("manifest not sorted: [%d] = %+v", i, meta)
		}
	}
	mu.Lock()
	if len(written) != 6 {
		t.Fatalf("written clips = %d, want 6", len(written))
	}
	mu.Unlock()
}

func TestBuildCueClipsTrimNextCueAndSameStartSkip(t *testing.T) {
	cues := []subtitles.Cue{
		{Start: 0, End: 2 * time.Second, Text: "First long line"},
		{Start: time.Second, End: 2 * time.Second, Text: "Second at one second"},
		{Start: time.Second, End: 2 * time.Second, Text: "Same start duplicate"},
	}
	// Fake synth makes 2s audio for each line; with the next spoken cue at
	// 1s the first clip must be trimmed to 1s and faded.
	synth := &safeFakeSynth{baseDur: 2 * time.Second, rate: 8000}
	var (
		clips    []ClipInfo
		progress int
	)
	res, err := BuildCueClips(context.Background(), synth, cues, ClipOptions{
		Workers:  1,
		Progress: func(done, total int) { progress = done },
		WriteClip: func(info ClipInfo, _ []byte) error {
			clips = append(clips, info)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("BuildCueClips: %v", err)
	}
	if len(clips) != 2 || res.SpokenCues != 2 {
		t.Fatalf("clips = %d, spoken=%d (same-start cue must be skipped)", len(clips), res.SpokenCues)
	}
	if clips[0].CueIndex != 0 || clips[1].CueIndex != 1 {
		t.Fatalf("cue indices = %+v", clips)
	}
	if clips[0].Samples != 8000 || !clips[0].Trimmed || clips[0].Duration.Milliseconds() != 1000 {
		t.Fatalf("first clip trim = %+v", clips[0])
	}
	if clips[0].End != time.Second || clips[1].End != 2*time.Second {
		t.Fatalf("cue ends must be clamped to non-overlapping clip windows: %+v", clips)
	}
	if progress != 3 {
		t.Fatalf("progress = %d, want 3", progress)
	}
}

func TestBuildCueClipsTotalDurationMaxClipAndErrors(t *testing.T) {
	cues := []subtitles.Cue{{Start: time.Second, End: 2 * time.Second, Text: "Привет"}}
	result, err := BuildCueClips(context.Background(), &safeFakeSynth{baseDur: 300 * time.Millisecond}, cues, ClipOptions{
		TotalDuration: 10 * time.Second, Speed: 1.5,
		WriteClip: func(ClipInfo, []byte) error { return nil },
	})
	if err != nil {
		t.Fatalf("total duration: %v", err)
	}
	if result.DurationSeconds < 9.9 || result.DurationSeconds > 10.1 {
		t.Fatalf("total duration not honored: %.2f", result.DurationSeconds)
	}
	if result.Clips[0].Start != time.Second {
		t.Fatalf("cue start = %v", result.Clips[0].Start)
	}

	// MaxClipDuration trims a long clip even without a following cue.
	longCue := []subtitles.Cue{{Start: 0, End: 10 * time.Second, Text: "Long"}}
	longSynth := &safeFakeSynth{baseDur: 5 * time.Second, rate: 8000}
	var longClip ClipInfo
	res, err := BuildCueClips(context.Background(), longSynth, longCue, ClipOptions{
		MaxClipDuration: 2 * time.Second,
		WriteClip: func(info ClipInfo, _ []byte) error {
			longClip = info
			return nil
		},
	})
	if err != nil {
		t.Fatalf("max clip: %v", err)
	}
	// The cue window (10s) fits the 5s audio, so no speed-up retry; trimLimit
	// is 2s.
	if longClip.Samples != 16000 || !longClip.Trimmed || res.TrimmedCues != 1 {
		t.Fatalf("max clip trim = %+v / %+v", longClip, res)
	}
	if longClip.End != 2*time.Second {
		t.Fatalf("max clip end = %v, want 2s", longClip.End)
	}
	// TotalDuration cuts a long cue and clamps its end to the timeline end.
	var cutClip ClipInfo
	cutCues := []subtitles.Cue{{Start: time.Second, End: 5 * time.Second, Text: "Long cut"}}
	cutRes, err := BuildCueClips(context.Background(), &safeFakeSynth{baseDur: 5 * time.Second, rate: 8000}, cutCues, ClipOptions{
		TotalDuration: 2 * time.Second,
		WriteClip: func(info ClipInfo, _ []byte) error {
			cutClip = info
			return nil
		},
	})
	if err != nil {
		t.Fatalf("duration cut: %v", err)
	}
	if cutClip.Start != time.Second || cutClip.End != 2*time.Second || cutRes.DurationSeconds < 1.9 || cutRes.DurationSeconds > 2.1 {
		t.Fatalf("duration cut geometry wrong: clip=%+v timeline=%+v", cutClip, cutRes)
	}

	noop := func(ClipInfo, []byte) error { return nil }
	if _, err := BuildCueClips(context.Background(), nil, cues, ClipOptions{WriteClip: noop}); err == nil {
		t.Fatal("nil synth must fail")
	}
	if _, err := BuildCueClips(context.Background(), &safeFakeSynth{}, cues, ClipOptions{}); err == nil {
		t.Fatal("nil write callback must fail")
	}
	if _, err := BuildCueClips(context.Background(), &safeFakeSynth{}, nil, ClipOptions{WriteClip: noop}); err == nil {
		t.Fatal("empty cues must fail")
	}
	musicOnly := []subtitles.Cue{{Start: 0, End: time.Second, Text: "♪"}}
	if _, err := BuildCueClips(context.Background(), &safeFakeSynth{}, musicOnly, ClipOptions{WriteClip: noop}); err == nil {
		t.Fatal("music-only cues must fail")
	}
	errSynth := &safeFakeSynth{err: errors.New("boom")}
	if _, err := BuildCueClips(context.Background(), errSynth, cues, ClipOptions{WriteClip: noop}); err == nil || !strings.Contains(err.Error(), "boom") || !strings.Contains(err.Error(), "реплики 1") {
		t.Fatalf("synth error = %v", err)
	}
	writeErr := errors.New("disk full")
	if _, err := BuildCueClips(context.Background(), &safeFakeSynth{baseDur: 100 * time.Millisecond}, cues, ClipOptions{
		WriteClip: func(ClipInfo, []byte) error { return writeErr },
	}); err == nil || !errors.Is(err, writeErr) {
		t.Fatalf("write error = %v", err)
	}
	if _, err := BuildCueClips(context.Background(), &safeFakeSynth{baseDur: 100 * time.Millisecond}, cues, ClipOptions{
		MaxTotalBytes: 10,
		WriteClip:     noop,
	}); !errors.Is(err, ErrAudioLimitExceeded) {
		t.Fatalf("byte limit error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := BuildCueClips(ctx, &safeFakeSynth{}, cues, ClipOptions{WriteClip: noop}); err == nil {
		t.Fatal("cancelled context must fail")
	}
}

func TestBuildCueClipsResamplesToCommonRate(t *testing.T) {
	var call atomic.Int32
	synth := &sequenceRateSynth{calls: &call}
	cues := []subtitles.Cue{
		{Start: 0, End: 2 * time.Second, Text: "One"},
		{Start: 2 * time.Second, End: 4 * time.Second, Text: "Two"},
	}
	var clips []ClipInfo
	result, err := BuildCueClips(context.Background(), synth, cues, ClipOptions{
		Workers: 1,
		WriteClip: func(info ClipInfo, _ []byte) error {
			clips = append(clips, info)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("BuildCueClips: %v", err)
	}
	if result.SampleRate != 8000 {
		t.Fatalf("common rate = %d, want 8000", result.SampleRate)
	}
	if len(clips) != 2 || clips[1].SampleRate != 8000 {
		t.Fatalf("clips = %+v", clips)
	}
	// Second clip was 0.5s at 16000Hz and must be resampled to 0.5s at 8000Hz.
	if clips[1].Samples < 3900 || clips[1].Samples > 4100 {
		t.Fatalf("resampled samples = %d, want ~4000", clips[1].Samples)
	}
}

type sequenceRateSynth struct{ calls *atomic.Int32 }

func (s *sequenceRateSynth) Synthesize(_ context.Context, _ string, _ SynthOptions) ([]byte, error) {
	n := s.calls.Add(1)
	rate := 8000
	if n > 1 {
		rate = 16000
	}
	samples := make([]int16, rate/2) // 0.5s
	for i := range samples {
		samples[i] = 4000
	}
	return EncodeWAV(samples, rate), nil
}
