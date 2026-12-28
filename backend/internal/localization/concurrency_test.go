package localization

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/tts"
)

type barrierSynth struct {
	mu        sync.Mutex
	active    int
	maxActive int
	started   chan struct{}
	release   chan struct{}
}

func (b *barrierSynth) Synthesize(ctx context.Context, _ string, _ tts.SynthOptions) ([]byte, error) {
	b.mu.Lock()
	b.active++
	if b.active > b.maxActive {
		b.maxActive = b.active
	}
	b.mu.Unlock()
	b.started <- struct{}{}
	defer func() {
		b.mu.Lock()
		b.active--
		b.mu.Unlock()
	}()
	select {
	case <-b.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	samples := make([]int16, 200)
	return tts.EncodeWAV(samples, 16000), nil
}

func (b *barrierSynth) snapshot() (active, maxActive int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.active, b.maxActive
}

type parallelProbeSynth struct {
	mu        sync.Mutex
	active    int
	maxActive int
	calls     int
	delay     time.Duration
}

func (p *parallelProbeSynth) Synthesize(ctx context.Context, _ string, _ tts.SynthOptions) ([]byte, error) {
	p.mu.Lock()
	p.calls++
	p.active++
	if p.active > p.maxActive {
		p.maxActive = p.active
	}
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.active--
		p.mu.Unlock()
	}()
	timer := time.NewTimer(p.delay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	samples := make([]int16, 200)
	for i := range samples {
		samples[i] = 1000
	}
	return tts.EncodeWAV(samples, 16000), nil
}

func (p *parallelProbeSynth) stats() (calls, maxActive int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls, p.maxActive
}

func TestJobsRunInParallelRespectingMaxJobs(t *testing.T) {
	synth := &barrierSynth{
		started: make(chan struct{}, 8),
		release: make(chan struct{}),
	}
	svc := newTestService(t, Options{Components: Components{
		Enabled: true, Translator: &fakeTranslator{}, Synthesizer: synth,
		DefaultVoice: "ru-test", Voices: []string{"ru-test"},
		MaxJobs: 2, TTSWorkers: 1,
	}})
	create := func() string {
		job, err := svc.CreateJob(JobRequest{
			SubtitleText: srtFixtureEN, SourceLanguage: "en", Mode: "voice", DurationSeconds: 8,
		})
		if err != nil {
			t.Fatalf("CreateJob: %v", err)
		}
		return job.ID
	}
	job1, job2 := create(), create()
	for i := 0; i < 2; i++ {
		select {
		case <-synth.started:
		case <-time.After(5 * time.Second):
			t.Fatalf("job %d did not reach synthesizing", i+1)
		}
	}
	active, maxActive := synth.snapshot()
	if active != 2 || maxActive != 2 {
		t.Fatalf("expected 2 active synths, got active=%d max=%d", active, maxActive)
	}
	for _, id := range []string{job1, job2} {
		snapshot, ok := svc.GetJob(id)
		if !ok || snapshot.Status != StatusSynthesizing {
			t.Fatalf("job %s status = %+v, want synthesizing", id, snapshot)
		}
	}
	// The queue is full: a third job must stay queued until a slot is freed.
	job3 := create()
	time.Sleep(100 * time.Millisecond)
	third, ok := svc.GetJob(job3)
	if !ok {
		t.Fatal("third job missing")
	}
	if third.Status != StatusQueued {
		t.Fatalf("third job status = %q, want queued while both slots are busy", third.Status)
	}
	if _, maxNow := synth.snapshot(); maxNow > 2 {
		t.Fatalf("MaxJobs=2 exceeded: maxActive=%d", maxNow)
	}
	close(synth.release)
	for _, id := range []string{job1, job2, job3} {
		done := waitJob(t, svc, id)
		if done.Status != StatusDone {
			t.Fatalf("job %s status = %q error=%q", id, done.Status, done.Error)
		}
		if done.Result == nil || done.Result.AudioURL == "" || done.Result.VoiceManifestURL == "" {
			t.Fatalf("job %s missing voice result: %+v", id, done.Result)
		}
	}
	if _, maxFinal := synth.snapshot(); maxFinal != 2 {
		t.Fatalf("max concurrent synth calls = %d, want 2", maxFinal)
	}
}

func makeCuesSRT(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		start := i * 2
		end := start + 1
		fmt.Fprintf(&b, "%d\n00:00:%02d,000 --> 00:00:%02d,000\nLine %d\n\n", i+1, start, end, i+1)
	}
	return b.String()
}

func TestCueSynthesisWorkersWithinJob(t *testing.T) {
	const cuesCount = 12
	probe := &parallelProbeSynth{delay: 25 * time.Millisecond}
	svc := newTestService(t, Options{Components: Components{
		Enabled: true, Translator: &fakeTranslator{}, Synthesizer: probe,
		DefaultVoice: "ru-test", Voices: []string{"ru-test"}, TTSWorkers: 3,
	}})
	job, err := svc.CreateJob(JobRequest{
		SubtitleText: makeCuesSRT(cuesCount), SourceLanguage: "en", Mode: "voice", DurationSeconds: 25,
	})
	if err != nil {
		t.Fatal(err)
	}
	done := waitJob(t, svc, job.ID)
	if done.Status != StatusDone || done.Result == nil {
		t.Fatalf("job failed: %+v", done)
	}
	if done.Result.VoiceCues != cuesCount {
		t.Fatalf("voice_cues = %d, want %d", done.Result.VoiceCues, cuesCount)
	}
	calls, maxActive := probe.stats()
	if calls != cuesCount {
		t.Fatalf("synth calls = %d, want %d", calls, cuesCount)
	}
	if maxActive > 3 || maxActive < 2 {
		t.Fatalf("max concurrent synth workers = %d, want 2..3", maxActive)
	}

	manifestRaw, _ := readArtifact(t, svc, job.ID, voiceManifestFileName)
	var manifest VoiceManifest
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		t.Fatalf("manifest JSON: %v", err)
	}
	if err := manifest.validate(job.ID); err != nil {
		t.Fatalf("manifest validate: %v", err)
	}
	if len(manifest.Cues) != cuesCount || manifest.SpokenCues != cuesCount {
		t.Fatalf("manifest cues = %d, want %d", len(manifest.Cues), cuesCount)
	}
	for i, cue := range manifest.Cues {
		if cue.Index != i+1 || cue.CueIndex != i {
			t.Fatalf("cue order unstable at %d: %+v", i, cue)
		}
		if cue.Clip != fmt.Sprintf("voice.cue.%05d.wav", i+1) {
			t.Fatalf("cue %d clip = %q", i, cue.Clip)
		}
		wantStart := int64(i*2) * 16000
		if cue.StartSample != wantStart || cue.Samples != 200 || cue.Bytes != 44+200*2 {
			t.Fatalf("cue %d geometry wrong: %+v", i, cue)
		}
		if cue.StartMS != int64(i*2)*1000 || cue.EndMS != int64(i*2+1)*1000 {
			t.Fatalf("cue %d timing wrong: %+v", i, cue)
		}
	}
	if _, ct := readArtifact(t, svc, job.ID, "voice.cue.00012.wav"); ct != "audio/wav" {
		t.Fatalf("last clip content-type = %q", ct)
	}
}
