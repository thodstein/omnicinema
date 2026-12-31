package localization

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"

	"github.com/thodstein/omnicinema/backend/internal/subtitles"
	"github.com/thodstein/omnicinema/backend/internal/tts"
)

type fakeProvider struct {
	id   string
	mu   sync.Mutex
	last subtitles.Query
	list []subtitles.Candidate
	err  error
}

func (f *fakeProvider) ID() string { return f.id }
func (f *fakeProvider) Search(_ context.Context, q subtitles.Query) ([]subtitles.Candidate, error) {
	f.mu.Lock()
	f.last = q
	f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return append([]subtitles.Candidate(nil), f.list...), nil
}

type fakeTranslator struct {
	mu    sync.Mutex
	calls int
	fail  bool
}

func (f *fakeTranslator) Translate(_ context.Context, text, src, dst string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.fail {
		return "", errors.New("translator offline")
	}
	return "[" + src + ">" + dst + "]" + text, nil
}

func (f *fakeTranslator) TranslateBatch(ctx context.Context, texts []string, src, dst string) ([]string, error) {
	out := make([]string, len(texts))
	for i, text := range texts {
		res, err := f.Translate(ctx, text, src, dst)
		if err != nil {
			return nil, err
		}
		out[i] = res
	}
	return out, nil
}

type fakeSynth struct {
	mu    sync.Mutex
	calls int
	fail  bool
}

func (f *fakeSynth) Synthesize(_ context.Context, text string, _ tts.SynthOptions) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.fail {
		return nil, errors.New("tts offline")
	}
	rate := 16000
	samples := make([]int16, rate/2) // 0.5s tone
	for i := range samples {
		samples[i] = 5000
	}
	return tts.EncodeWAV(samples, rate), nil
}

type slowSynth struct {
	delay time.Duration
}

func (s slowSynth) Synthesize(ctx context.Context, _ string, _ tts.SynthOptions) ([]byte, error) {
	timer := time.NewTimer(s.delay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	rate := 16000
	samples := make([]int16, rate/2)
	for i := range samples {
		samples[i] = 5000
	}
	return tts.EncodeWAV(samples, rate), nil
}

type blockingSynth struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *blockingSynth) Synthesize(ctx context.Context, _ string, _ tts.SynthOptions) ([]byte, error) {
	b.once.Do(func() { close(b.started) })
	select {
	case <-b.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	rate := 16000
	samples := make([]int16, rate/2)
	for i := range samples {
		samples[i] = 5000
	}
	return tts.EncodeWAV(samples, rate), nil
}

const srtFixtureEN = "1\n00:00:01,000 --> 00:00:03,000\n<i>Hello</i> world\n\n2\n00:00:04,000 --> 00:00:06,000\nSecond line\n"

func newTestService(t *testing.T, opts Options) *Service {
	t.Helper()
	if opts.Dir == "" {
		opts.Dir = t.TempDir()
	}
	if opts.Components.TargetLanguage == "" {
		opts.Components.TargetLanguage = "ru"
	}
	if opts.Components.SourceLanguage == "" {
		opts.Components.SourceLanguage = "en"
	}
	svc, err := NewService(opts)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		svc.Close(ctx)
	})
	return svc
}

func readArtifact(t *testing.T, svc *Service, jobID, name string) ([]byte, string) {
	t.Helper()
	artifact, err := svc.OpenArtifact(jobID, name)
	if err != nil {
		t.Fatalf("OpenArtifact(%q): %v", name, err)
	}
	if artifact == nil || artifact.Reader == nil {
		t.Fatalf("OpenArtifact(%q) returned empty artifact", name)
	}
	if artifact.Closer != nil {
		defer func() { _ = artifact.Closer.Close() }()
	}
	data, err := io.ReadAll(artifact.Reader)
	if err != nil {
		t.Fatalf("read artifact %q: %v", name, err)
	}
	return data, artifact.ContentType
}

func waitJob(t *testing.T, svc *Service, id string) *Job {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		job, ok := svc.GetJob(id)
		if !ok {
			t.Fatalf("job %s disappeared", id)
		}
		if job.Status == StatusDone || job.Status == StatusError {
			return job
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("job %s did not finish in time", id)
	return nil
}

func TestLocalizationSearchAndRequestValidation(t *testing.T) {
	provider := &fakeProvider{id: "stremio_test", list: []subtitles.Candidate{
		{ID: "p:1", Language: "en", LanguageName: "Английский", DownloadURL: "https://example.com/1.srt", ReleaseName: "A"},
		{ID: "p:2", Language: "ru", LanguageName: "Русский", DownloadURL: "https://example.com/2.srt", ReleaseName: "B"},
		{ID: "p:3", Language: "en", LanguageName: "Английский", DownloadURL: "https://example.com/1.srt", ReleaseName: "Dup"},
	}}
	svc := newTestService(t, Options{Components: Components{
		Enabled: true, Providers: []subtitles.Provider{provider}, Translator: &fakeTranslator{}, Synthesizer: &fakeSynth{},
		DefaultVoice: "ru-test", Voices: []string{"ru-test"},
	}})
	cands, err := svc.SearchSubtitles(context.Background(), subtitles.Query{IMDBID: "tt0133093"})
	if err != nil {
		t.Fatalf("SearchSubtitles: %v", err)
	}
	if len(cands) != 2 || cands[0].Language != "ru" {
		t.Fatalf("unexpected candidates: %+v", cands)
	}
	if provider.last.IMDBID != "tt0133093" {
		t.Fatalf("provider query = %+v", provider.last)
	}

	badRequests := []JobRequest{
		{},
		{Title: "x", Mode: "off"},
		{Title: "x", IMDBID: "bad"},
		{Title: "x", Mode: "voice", Voice: "unknown"},
		{Title: "x", Mode: "subtitles", Speed: 9},
		{Title: "x", Season: 1},
		{Title: "x", SubtitleText: "1\n00:00:01,000 --> 00:00:02,000\nHi\n", SubtitleURL: "https://example.com/x.srt"},
		{Title: "x", TargetLanguage: "de"},
		{Title: "x", SubtitleURL: "http://127.0.0.1/x.srt"},
		{Title: "x", DurationSeconds: 999999},
	}
	for _, req := range badRequests {
		if _, err := svc.CreateJob(req); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("request %+v error = %v, want ErrInvalidRequest", req, err)
		}
	}
	if _, _, err := svc.Translate(context.Background(), "text", "", "en", "ru"); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("empty translate error = %v", err)
	}
	outFormat, out, err := svc.Translate(context.Background(), "text", "Hello", "en", "ru")
	if err != nil || outFormat != "text" || out != "[en>ru]Hello" {
		t.Fatalf("Translate text = %q, %q, %v", outFormat, out, err)
	}
}

func TestLocalizationJobSubtitlesOnlyWithTitleLookupAndPersistence(t *testing.T) {
	var ytsHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/list_movies.json":
			ytsHits.Add(1)
			_, _ = io.WriteString(w, `{"status":"ok","data":{"movies":[{"imdb_code":"tt0133093","title":"The Matrix","year":1999}]}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	provider := &fakeProvider{id: "p", list: []subtitles.Candidate{
		{ID: "p:1", Source: "p", Language: "en", LanguageName: "Английский", FileName: "matrix.en.srt", DownloadURL: "https://example.com/x.srt"},
	}}
	// Avoid real network for the subtitle candidate by using subtitle_text.
	tr := &fakeTranslator{}
	svc := newTestService(t, Options{
		ClientFor: func(string) *http.Client { return server.Client() },
		Components: Components{
			Enabled: true, Providers: []subtitles.Provider{provider}, Translator: tr,
			YTSBaseURL: server.URL + "/api/v2", Synthesizer: &fakeSynth{}, DefaultVoice: "ru-test", Voices: []string{"ru-test"},
		},
	})
	// Title lookup works when YTS returns an IMDb code.
	if cands, err := svc.SearchSubtitles(context.Background(), subtitles.Query{Title: "Matrix"}); err != nil || len(cands) != 1 {
		t.Fatalf("title lookup search: %+v, %v", cands, err)
	}
	if ytsHits.Load() != 1 || provider.last.IMDBID != "tt0133093" {
		t.Fatalf("YTS lookup not used: hits=%d query=%+v", ytsHits.Load(), provider.last)
	}

	job, err := svc.CreateJob(JobRequest{
		Title: "Matrix", SubtitleText: srtFixtureEN, SourceLanguage: "en", Mode: "subtitles",
	})
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	if job.ID == "" || job.Status != StatusQueued {
		t.Fatalf("unexpected initial job: %+v", job)
	}
	done := waitJob(t, svc, job.ID)
	if done.Status != StatusDone || done.Progress != 100 || done.Result == nil {
		t.Fatalf("job failed: %+v", done)
	}
	if !done.Result.Translated || done.Result.TargetLanguage != "ru" || done.Result.Cues != 2 || done.Result.SubtitleFormat != "srt" {
		t.Fatalf("unexpected result: %+v", done.Result)
	}
	if done.Result.AudioURL != "" || done.Result.VoiceManifestURL != "" || done.Result.Degraded {
		t.Fatalf("subtitles-only job must not produce audio: %+v", done.Result)
	}
	if tr.calls == 0 {
		t.Fatal("translator was not called")
	}
	content, contentType := readArtifact(t, svc, job.ID, "subs.ru.srt")
	if !strings.Contains(contentType, "text/plain") || !strings.Contains(string(content), "[en>ru]Hello") ||
		!strings.Contains(string(content), "00:00:01,000 --> 00:00:03,000") || !strings.Contains(string(content), "<i>") {
		t.Fatalf("unexpected translated artifact (%s): %s", contentType, content)
	}
	// Traversal and unknown artifacts are rejected.
	if _, err := svc.OpenArtifact(job.ID, "../job.json"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("traversal error = %v, want ErrNotFound", err)
	}
	if _, err := svc.OpenArtifact(job.ID, "unknown.srt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown artifact error = %v, want ErrNotFound", err)
	}
	if _, ok := svc.GetJob("../../etc"); ok {
		t.Fatal("invalid job id must not resolve")
	}

	// Persistence: a fresh service on the same directory can read the job and
	// serve its artifact after restart.
	svc2 := newTestService(t, Options{Dir: svc.dir, Components: Components{Enabled: true}})
	persisted, ok := svc2.GetJob(job.ID)
	if !ok || persisted.Status != StatusDone || persisted.Result == nil || persisted.Result.SubtitleURL == "" {
		t.Fatalf("persisted job lost: %+v, %v", persisted, ok)
	}
	if _, ct := readArtifact(t, svc2, job.ID, "subs.ru.srt"); !strings.Contains(ct, "text/plain") {
		t.Fatalf("persisted subtitle content-type = %q", ct)
	}
}

func TestLocalizationJobVoiceAndBothWithDownloadedCP1251(t *testing.T) {
	cp1251, err := charmap.Windows1251.NewEncoder().Bytes([]byte(srtFixtureEN + "\n3\n00:00:07,000 --> 00:00:08,000\nПривет\n"))
	if err != nil {
		t.Fatal(err)
	}
	var downloaded atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/subs.srt" {
			downloaded.Add(1)
			_, _ = w.Write(cp1251)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	provider := &fakeProvider{id: "p", list: []subtitles.Candidate{
		{ID: "p:1", Source: "p", Language: "en", LanguageName: "Английский", FileName: "movie.srt", Encoding: "CP1251", DownloadURL: server.URL + "/subs.srt"},
	}}
	synth := &fakeSynth{}
	svc := newTestService(t, Options{
		ClientFor:         func(string) *http.Client { return server.Client() },
		AllowPrivateHosts: true,
		Components: Components{
			Enabled: true, Providers: []subtitles.Provider{provider}, Translator: &fakeTranslator{},
			Synthesizer: synth, DefaultVoice: "ru-test", Voices: []string{"ru-test"},
		},
	})
	job, err := svc.CreateJob(JobRequest{IMDBID: "tt0133093", Mode: "both", Title: "Matrix", DurationSeconds: 8})
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	done := waitJob(t, svc, job.ID)
	if done.Status != StatusDone {
		t.Fatalf("job failed: %+v", done)
	}
	res := done.Result
	if res == nil || !res.Translated || res.AudioURL == "" || res.AudioFormat != "wav" || res.Voice != "ru-test" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.VoiceManifestURL != fileURL(job.ID, voiceManifestFileName) || res.VoiceManifestFormat != VoiceManifestFormatV1 {
		t.Fatalf("voice manifest result fields wrong: %+v", res)
	}
	if res.AudioURL != fileURL(job.ID, voiceWAVFileName) || res.VoiceCues != 3 {
		t.Fatalf("voice audio result fields wrong: %+v", res)
	}
	if res.SelectedSubtitle == nil || res.SelectedSubtitle.ID != "p:1" {
		t.Fatalf("selected subtitle not reported: %+v", res)
	}
	if downloaded.Load() != 1 {
		t.Fatalf("subtitle download calls = %d, want 1", downloaded.Load())
	}
	if res.DurationSeconds < 7.9 || res.DurationSeconds > 8.3 {
		t.Fatalf("voice duration = %.2f, want ~8s", res.DurationSeconds)
	}
	jobDir := filepath.Join(svc.dir, "jobs", job.ID)
	if _, err := os.Stat(filepath.Join(jobDir, voiceWAVFileName)); !os.IsNotExist(err) {
		t.Fatalf("new job must not write physical %s (stat err=%v)", voiceWAVFileName, err)
	}
	for i := 1; i <= 3; i++ {
		clipPath := filepath.Join(jobDir, fmt.Sprintf("voice.cue.%05d.wav", i))
		info, err := os.Stat(clipPath)
		if err != nil || info.IsDir() || info.Size() != 16044 {
			t.Fatalf("clip %d missing or wrong size: info=%v err=%v", i, info, err)
		}
	}

	// Manifest artifact.
	manifestRaw, manifestCT := readArtifact(t, svc, job.ID, voiceManifestFileName)
	if manifestCT != "application/json; charset=utf-8" {
		t.Fatalf("manifest content-type = %q", manifestCT)
	}
	var manifest VoiceManifest
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		t.Fatalf("manifest JSON: %v (%s)", err, manifestRaw)
	}
	if err := manifest.validate(job.ID); err != nil {
		t.Fatalf("manifest validate: %v", err)
	}
	if manifest.Format != VoiceManifestFormatV1 || manifest.Version != 1 || manifest.JobID != job.ID ||
		manifest.Voice != "ru-test" || manifest.SampleRate != 16000 || manifest.Channels != 1 ||
		manifest.BitsPerSample != 16 || manifest.Container != "wav" || manifest.Encoding != "pcm_s16le" {
		t.Fatalf("manifest header fields wrong: %+v", manifest)
	}
	if len(manifest.Cues) != 3 || manifest.SpokenCues != 3 || manifest.TotalCues != 3 || manifest.TrimmedCues != 0 {
		t.Fatalf("manifest cue counters wrong: %+v", manifest)
	}
	if manifest.TotalDurationMS != 8000 || manifest.TotalBytes != 3*16044 || manifest.TotalSpeechMS != 3*500 {
		t.Fatalf("manifest totals wrong: %+v", manifest)
	}
	wantStarts := []int64{16000, 64000, 112000}
	for i, cue := range manifest.Cues {
		if cue.Index != i+1 || cue.CueIndex != i || cue.Clip != fmt.Sprintf("voice.cue.%05d.wav", i+1) {
			t.Fatalf("cue %d identity wrong: %+v", i, cue)
		}
		if cue.StartSample != wantStarts[i] || cue.Samples != 8000 || cue.Bytes != 16044 {
			t.Fatalf("cue %d geometry wrong: %+v", i, cue)
		}
		if cue.Bytes != int64(44+cue.Samples*2) {
			t.Fatalf("cue %d bytes != 44+samples*2: %+v", i, cue)
		}
	}
	if manifest.Cues[0].StartMS != 1000 || manifest.Cues[0].EndMS != 3000 ||
		manifest.Cues[1].StartMS != 4000 || manifest.Cues[1].EndMS != 6000 ||
		manifest.Cues[2].StartMS != 7000 || manifest.Cues[2].EndMS != 8000 {
		t.Fatalf("cue timings wrong: %+v", manifest.Cues)
	}

	// Clip artifact.
	clipData, clipCT := readArtifact(t, svc, job.ID, "voice.cue.00001.wav")
	if clipCT != "audio/wav" || len(clipData) != 16044 || string(clipData[:4]) != "RIFF" {
		t.Fatalf("clip artifact: ct=%q len=%d", clipCT, len(clipData))
	}
	clipPCM, err := tts.ParseWAV(clipData)
	if err != nil || clipPCM.SampleRate != 16000 || len(clipPCM.Samples) != 8000 {
		t.Fatalf("clip WAV invalid: %v", err)
	}
	if clipPCM.Samples[0] != 4000 {
		t.Fatalf("clip gain not applied: first sample = %d, want 4000", clipPCM.Samples[0])
	}

	// Virtual full WAV assembled from cues.
	wavData, wavCT := readArtifact(t, svc, job.ID, voiceWAVFileName)
	if wavCT != "audio/wav" {
		t.Fatalf("voice WAV content-type = %q", wavCT)
	}
	if wantLen := 44 + manifest.TotalSamples()*2; int64(len(wavData)) != wantLen {
		t.Fatalf("virtual WAV length = %d, want %d", len(wavData), wantLen)
	}
	pcm, err := tts.ParseWAV(wavData)
	if err != nil {
		t.Fatalf("virtual WAV parse: %v", err)
	}
	if pcm.Duration() < 7.9 || pcm.Duration() > 8.3 {
		t.Fatalf("virtual WAV duration = %.2f, want ~8s", pcm.Duration())
	}
	if len(pcm.Samples) < 120000 {
		t.Fatalf("virtual WAV too short: %d samples", len(pcm.Samples))
	}
	for _, sample := range []struct {
		idx  int
		want int16
	}{
		{0, 0},
		{15999, 0},
		{16000, 4000},
		{20000, 4000},
		{24000, 0},
		{64000, 4000},
		{112000, 4000},
		{120000, 0},
	} {
		if pcm.Samples[sample.idx] != sample.want {
			t.Fatalf("virtual WAV sample[%d] = %d, want %d", sample.idx, pcm.Samples[sample.idx], sample.want)
		}
	}

	// Unknown/unlisted clip names are not served.
	if _, err := svc.OpenArtifact(job.ID, "voice.cue.00099.wav"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unlisted clip error = %v, want ErrNotFound", err)
	}
	if _, err := svc.OpenArtifact(job.ID, "voice.cue.00000.wav"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unlisted clip 00000 error = %v, want ErrNotFound", err)
	}
	if _, err := svc.OpenArtifact(job.ID, "../job.json"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("traversal error = %v, want ErrNotFound", err)
	}

	synth.mu.Lock()
	calls := synth.calls
	synth.mu.Unlock()
	if calls < 3 {
		t.Fatalf("synth calls = %d, want at least 3 cues", calls)
	}
	if _, ct := readArtifact(t, svc, job.ID, "subs.ru.srt"); !strings.Contains(ct, "text/plain") {
		t.Fatalf("subtitle artifact missing: %q", ct)
	}

	// Persistence: fresh service on the same dir serves manifest, clip and
	// virtual WAV after restart.
	svc2 := newTestService(t, Options{Dir: svc.dir, Components: Components{Enabled: true}})
	persisted, ok := svc2.GetJob(job.ID)
	if !ok || persisted.Result == nil || persisted.Result.VoiceManifestURL != res.VoiceManifestURL ||
		persisted.Result.VoiceManifestFormat != VoiceManifestFormatV1 || persisted.Result.VoiceCues != 3 {
		t.Fatalf("persisted voice job lost: %+v", persisted)
	}
	manifest2Raw, _ := readArtifact(t, svc2, job.ID, voiceManifestFileName)
	if !bytes.Equal(manifestRaw, manifest2Raw) {
		t.Fatal("persisted manifest content changed")
	}
	if _, ct := readArtifact(t, svc2, job.ID, "voice.cue.00002.wav"); ct != "audio/wav" {
		t.Fatalf("persisted clip content-type = %q", ct)
	}
	persistedWAV, _ := readArtifact(t, svc2, job.ID, voiceWAVFileName)
	persistedPCM, err := tts.ParseWAV(persistedWAV)
	if err != nil || persistedPCM.Duration() < 7.9 {
		t.Fatalf("persisted virtual WAV invalid: %v", err)
	}
}

func TestLegacyVoiceArtifactWithoutManifest(t *testing.T) {
	svc := newTestService(t, Options{Components: Components{Enabled: true}})
	const legacyID = "0011223344556677"
	dir := filepath.Join(svc.dir, "jobs", legacyID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	wavData := tts.EncodeWAV([]int16{7, -7, 8, -8}, 16000)
	if err := os.WriteFile(filepath.Join(dir, voiceWAVFileName), wavData, 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	legacy := Job{
		ID: legacyID, Status: StatusDone, Progress: 100, Stage: "Готово",
		Request: JobRequest{Mode: ModeVoice},
		Result: &JobResult{
			Mode: ModeVoice, TargetLanguage: "ru", SourceLanguage: "en",
			AudioURL: fileURL(legacyID, voiceWAVFileName), AudioFormat: "wav", Cues: 1, Voice: "ru-test",
		},
		CreatedAt: now, UpdatedAt: now,
	}
	raw, err := json.MarshalIndent(legacy, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "job.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}

	svc2 := newTestService(t, Options{Dir: svc.dir, Components: Components{Enabled: true}})
	data, ct := readArtifact(t, svc2, legacyID, voiceWAVFileName)
	if ct != "audio/wav" || !bytes.Equal(data, wavData) {
		t.Fatalf("legacy physical voice.ru.wav not served: ct=%q len=%d", ct, len(data))
	}
	if _, err := svc2.OpenArtifact(legacyID, voiceManifestFileName); !errors.Is(err, ErrNotFound) {
		t.Fatalf("legacy manifest error = %v, want ErrNotFound", err)
	}
	if _, err := svc2.OpenArtifact(legacyID, "voice.cue.00001.wav"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("legacy clip error = %v, want ErrNotFound", err)
	}
}

func TestLocalizationDegradationAndVoiceOnlyErrors(t *testing.T) {
	// No synthesizer + both mode: subtitles are still produced, degraded flag set.
	svc := newTestService(t, Options{Components: Components{
		Enabled: true, Translator: &fakeTranslator{}, DefaultVoice: "ru-test", Voices: []string{"ru-test"},
	}})
	job, err := svc.CreateJob(JobRequest{SubtitleText: srtFixtureEN, SourceLanguage: "en", Mode: "both"})
	if err != nil {
		t.Fatal(err)
	}
	done := waitJob(t, svc, job.ID)
	if done.Status != StatusDone || done.Result == nil || !done.Result.Degraded || done.Result.AudioURL != "" ||
		done.Result.VoiceManifestURL != "" || done.Result.VoiceCues != 0 || !strings.Contains(done.Result.DegradedReason, "TTS") {
		t.Fatalf("expected degraded both-mode result: %+v", done.Result)
	}
	// Voice-only with missing synthesizer fails.
	job2, err := svc.CreateJob(JobRequest{SubtitleText: srtFixtureEN, SourceLanguage: "en", Mode: "voice"})
	if err != nil {
		t.Fatal(err)
	}
	if failed := waitJob(t, svc, job2.ID); failed.Status != StatusError || !strings.Contains(failed.Error, "TTS") {
		t.Fatalf("voice-only must fail without synthesizer: %+v", failed)
	}
	// Translator failure in both mode degrades to original subtitles.
	svcNoTr := newTestService(t, Options{Components: Components{
		Enabled: true, Translator: nil, Synthesizer: &fakeSynth{}, DefaultVoice: "ru-test", Voices: []string{"ru-test"},
	}})
	job3, _ := svcNoTr.CreateJob(JobRequest{SubtitleText: srtFixtureEN, SourceLanguage: "en", Mode: "both"})
	degraded := waitJob(t, svcNoTr, job3.ID)
	if degraded.Status != StatusDone || degraded.Result == nil || !degraded.Result.Degraded || degraded.Result.Translated ||
		degraded.Result.SubtitleURL == "" || degraded.Result.AudioURL != "" || degraded.Result.VoiceManifestURL != "" {
		t.Fatalf("translator-degraded result: %+v", degraded.Result)
	}
	// Russian source with voice only skips translation and synthesizes speech.
	synth := &fakeSynth{}
	svcRU := newTestService(t, Options{Components: Components{
		Enabled: true, Translator: &fakeTranslator{}, Synthesizer: synth, DefaultVoice: "ru-test", Voices: []string{"ru-test"},
	}})
	job4, _ := svcRU.CreateJob(JobRequest{SubtitleText: "1\n00:00:01,000 --> 00:00:02,000\nПривет, мир\n", SourceLanguage: "ru", Mode: "voice"})
	ruDone := waitJob(t, svcRU, job4.ID)
	if ruDone.Status != StatusDone || ruDone.Result == nil || ruDone.Result.Translated ||
		ruDone.Result.AudioURL == "" || ruDone.Result.VoiceManifestURL == "" ||
		ruDone.Result.AudioFormat != "wav" || ruDone.Result.VoiceManifestFormat != VoiceManifestFormatV1 {
		t.Fatalf("russian voice-only result: %+v", ruDone.Result)
	}
	// Disabled service returns ErrDisabled.
	disabled, err := NewService(Options{Dir: t.TempDir(), Components: Components{Enabled: false}})
	if err != nil {
		t.Fatal(err)
	}
	defer disabled.Close(context.Background())
	if _, err := disabled.SearchSubtitles(context.Background(), subtitles.Query{IMDBID: "tt0133093"}); !errors.Is(err, ErrDisabled) {
		t.Fatalf("disabled search error = %v", err)
	}
	if _, err := disabled.CreateJob(JobRequest{Title: "x"}); !errors.Is(err, ErrDisabled) {
		t.Fatalf("disabled job error = %v", err)
	}
}

func TestLocalizationAudioLimitDegradesOrFailsAndCleansClips(t *testing.T) {
	// 16044 bytes per clip: the first clip fits 17000, the second exceeds the limit.
	newLimited := func(t *testing.T) *Service {
		t.Helper()
		return newTestService(t, Options{Components: Components{
			Enabled: true, Translator: &fakeTranslator{}, Synthesizer: &fakeSynth{},
			DefaultVoice: "ru-test", Voices: []string{"ru-test"}, MaxAudioBytes: 17000,
		}})
	}
	assertNoVoiceArtifacts := func(t *testing.T, svc *Service, jobID string) {
		t.Helper()
		entries, err := os.ReadDir(filepath.Join(svc.dir, "jobs", jobID))
		if err != nil {
			t.Fatalf("read job dir: %v", err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if name == voiceManifestFileName || strings.HasPrefix(name, "voice.cue.") {
				t.Fatalf("partial voice artifact not cleaned: %s", name)
			}
		}
	}

	// mode both: subtitles remain, degraded with reason, no audio fields.
	svc := newLimited(t)
	job, err := svc.CreateJob(JobRequest{SubtitleText: srtFixtureEN, SourceLanguage: "en", Mode: "both"})
	if err != nil {
		t.Fatal(err)
	}
	done := waitJob(t, svc, job.ID)
	if done.Status != StatusDone || done.Result == nil || !done.Result.Degraded {
		t.Fatalf("both-mode limit job must degrade: %+v", done)
	}
	res := done.Result
	if res.AudioURL != "" || res.VoiceManifestURL != "" || res.VoiceManifestFormat != "" || res.VoiceCues != 0 {
		t.Fatalf("degraded result must have no voice fields: %+v", res)
	}
	if res.SubtitleURL == "" || !strings.Contains(res.DegradedReason, "озвучка недоступна") ||
		!strings.Contains(res.DegradedReason, "лимит") {
		t.Fatalf("degraded reason/subtitles wrong: %+v", res)
	}
	if _, ct := readArtifact(t, svc, job.ID, "subs.ru.srt"); !strings.Contains(ct, "text/plain") {
		t.Fatalf("degraded subtitles missing: %q", ct)
	}
	assertNoVoiceArtifacts(t, svc, job.ID)

	// mode voice: hard error, partial clips cleaned.
	svcVoice := newLimited(t)
	jobVoice, err := svcVoice.CreateJob(JobRequest{SubtitleText: srtFixtureEN, SourceLanguage: "en", Mode: "voice"})
	if err != nil {
		t.Fatal(err)
	}
	failed := waitJob(t, svcVoice, jobVoice.ID)
	if failed.Status != StatusError || !strings.Contains(failed.Error, "лимит") {
		t.Fatalf("voice limit job must fail with limit error: %+v", failed)
	}
	assertNoVoiceArtifacts(t, svcVoice, jobVoice.ID)
}

func TestLocalizationClipWriteFailure(t *testing.T) {
	newBlockingSynth := func() *blockingSynth {
		return &blockingSynth{started: make(chan struct{}), release: make(chan struct{})}
	}
	// Mode both: clip write failure degrades to subtitles and cleans artifacts.
	synth := newBlockingSynth()
	svc := newTestService(t, Options{Components: Components{
		Enabled: true, Translator: &fakeTranslator{}, Synthesizer: synth,
		DefaultVoice: "ru-test", Voices: []string{"ru-test"},
	}})
	job, err := svc.CreateJob(JobRequest{SubtitleText: srtFixtureEN, SourceLanguage: "en", Mode: "both"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-synth.started:
	case <-time.After(5 * time.Second):
		t.Fatal("synth was not called")
	}
	jobDir := filepath.Join(svc.dir, "jobs", job.ID)
	if err := os.MkdirAll(filepath.Join(jobDir, "voice.cue.00001.wav"), 0o755); err != nil {
		t.Fatal(err)
	}
	close(synth.release)
	done := waitJob(t, svc, job.ID)
	if done.Status != StatusDone || done.Result == nil || !done.Result.Degraded {
		t.Fatalf("clip write failure in both mode must degrade: %+v", done)
	}
	if done.Result.AudioURL != "" || done.Result.VoiceManifestURL != "" || done.Result.SubtitleURL == "" {
		t.Fatalf("unexpected degraded result after clip write failure: %+v", done.Result)
	}
	if !strings.Contains(done.Result.DegradedReason, "озвучка недоступна") {
		t.Fatalf("degraded reason missing voice error: %q", done.Result.DegradedReason)
	}
	if _, ct := readArtifact(t, svc, job.ID, "subs.ru.srt"); !strings.Contains(ct, "text/plain") {
		t.Fatalf("subtitles missing after clip write failure: %q", ct)
	}
	if entries, err := os.ReadDir(jobDir); err == nil {
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), "voice.cue.") || entry.Name() == voiceManifestFileName {
				t.Fatalf("partial voice artifact not cleaned: %s", entry.Name())
			}
		}
	}

	// Mode voice: clip write failure is a hard error without audio result.
	synthVoice := newBlockingSynth()
	svcVoice := newTestService(t, Options{Components: Components{
		Enabled: true, Translator: &fakeTranslator{}, Synthesizer: synthVoice,
		DefaultVoice: "ru-test", Voices: []string{"ru-test"},
	}})
	jobVoice, err := svcVoice.CreateJob(JobRequest{SubtitleText: srtFixtureEN, SourceLanguage: "en", Mode: "voice"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-synthVoice.started:
	case <-time.After(5 * time.Second):
		t.Fatal("synth was not called in voice mode")
	}
	voiceDir := filepath.Join(svcVoice.dir, "jobs", jobVoice.ID)
	if err := os.MkdirAll(filepath.Join(voiceDir, "voice.cue.00001.wav"), 0o755); err != nil {
		t.Fatal(err)
	}
	close(synthVoice.release)
	failed := waitJob(t, svcVoice, jobVoice.ID)
	if failed.Status != StatusError || failed.Error == "" || !strings.Contains(failed.Error, "озвучка") {
		t.Fatalf("clip write failure in voice mode must error: %+v", failed)
	}
	if failed.Result != nil && (failed.Result.AudioURL != "" || failed.Result.VoiceManifestURL != "") {
		t.Fatalf("failed voice job must not expose audio fields: %+v", failed.Result)
	}
	if entries, err := os.ReadDir(voiceDir); err == nil {
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), "voice.cue.") || entry.Name() == voiceManifestFileName {
				t.Fatalf("partial voice artifact not cleaned: %s", entry.Name())
			}
		}
	}
}

func TestLocalizationSynthesisProgressRange(t *testing.T) {
	svc := newTestService(t, Options{Components: Components{
		Enabled: true, Translator: &fakeTranslator{}, Synthesizer: slowSynth{delay: 50 * time.Millisecond},
		DefaultVoice: "ru-test", Voices: []string{"ru-test"}, TTSWorkers: 1,
	}})
	job, err := svc.CreateJob(JobRequest{SubtitleText: srtFixtureEN, SourceLanguage: "en", Mode: "voice"})
	if err != nil {
		t.Fatal(err)
	}
	sawSynthProgress := false
	deadline := time.Now().Add(10 * time.Second)
	var final *Job
	for time.Now().Before(deadline) {
		current, ok := svc.GetJob(job.ID)
		if !ok {
			t.Fatal("job disappeared")
		}
		if current.Status == StatusSynthesizing {
			if current.Progress < 62 || current.Progress > 95 {
				t.Fatalf("synthesizing progress %d out of range 62..95", current.Progress)
			}
			sawSynthProgress = true
		}
		if current.Status == StatusDone || current.Status == StatusError {
			final = current
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if final == nil || final.Status != StatusDone {
		t.Fatalf("job did not finish: %+v", final)
	}
	if !sawSynthProgress {
		t.Fatal("did not observe synthesizing progress in 62..95 range")
	}
	if final.Progress != 100 {
		t.Fatalf("final progress = %d, want 100", final.Progress)
	}
}

func TestComponentsNormalizationInfoAndHotReload(t *testing.T) {
	normalized := normalizeComponents(Components{})
	if normalized.TTSWorkers != 2 || normalized.TTSConcurrency != 2 ||
		normalized.MaxClipSeconds != 30 || normalized.MaxAudioBytes != 256<<20 {
		t.Fatalf("default normalization wrong: %+v", normalized)
	}
	if normalized.TranslationEngine != "unavailable" {
		t.Fatalf("engine without translator = %q, want unavailable", normalized.TranslationEngine)
	}
	tr := &fakeTranslator{}
	clamped := normalizeComponents(Components{
		Translator: tr, TTSWorkers: 99, TTSConcurrency: 99, MaxClipSeconds: 999, MaxAudioBytes: 1 << 40,
		TranslationEngine: "LLM",
	})
	if clamped.TTSWorkers != 4 || clamped.TTSConcurrency != 8 ||
		clamped.MaxClipSeconds != 120 || clamped.MaxAudioBytes != 2<<30 {
		t.Fatalf("clamp normalization wrong: %+v", clamped)
	}
	if clamped.TranslationEngine != "llm" {
		t.Fatalf("explicit engine = %q, want llm", clamped.TranslationEngine)
	}
	withTranslator := normalizeComponents(Components{Translator: tr, TTSWorkers: -3, TTSConcurrency: -1, MaxClipSeconds: -1, MaxAudioBytes: -5})
	if withTranslator.TranslationEngine != "bergamot" ||
		withTranslator.TTSWorkers != 2 || withTranslator.TTSConcurrency != 2 ||
		withTranslator.MaxClipSeconds != 30 || withTranslator.MaxAudioBytes != 256<<20 {
		t.Fatalf("fallback default normalization wrong: %+v", withTranslator)
	}

	svc := newTestService(t, Options{Components: Components{
		Enabled: true, Translator: tr, DefaultVoice: "ru-test", Voices: []string{"ru-test"},
		TranslationEngine: "llm+bergamot", TranslationFallback: true,
		TTSWorkers: 3, TTSConcurrency: 4, MaxClipSeconds: 12, MaxAudioBytes: 1 << 20,
	}})
	info := svc.Info()
	if !info.VoiceStreaming || info.VoiceManifestFormat != VoiceManifestFormatV1 ||
		info.TranslationEngine != "llm+bergamot" || !info.TranslationFallback {
		t.Fatalf("unexpected Info: %+v", info)
	}
	comp := svc.components()
	if comp.TTSWorkers != 3 || comp.TTSConcurrency != 4 || comp.MaxClipSeconds != 12 || comp.MaxAudioBytes != 1<<20 {
		t.Fatalf("components not preserved: %+v", comp)
	}
	infoJSON, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(infoJSON), `"voice_streaming":true`) ||
		!strings.Contains(string(infoJSON), `"voice_manifest_format":"oc-voice-cues-v1"`) ||
		!strings.Contains(string(infoJSON), `"translation_engine":"llm+bergamot"`) ||
		!strings.Contains(string(infoJSON), `"translation_fallback":true`) {
		t.Fatalf("Info JSON missing new fields: %s", infoJSON)
	}

	// Default Info omits translation_fallback=false and reports unavailable.
	plain := newTestService(t, Options{Components: Components{Enabled: true}})
	plainInfo := plain.Info()
	if plainInfo.TranslationEngine != "unavailable" || plainInfo.TranslationFallback {
		t.Fatalf("plain Info wrong: %+v", plainInfo)
	}
	plainJSON, err := json.Marshal(plainInfo)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plainJSON), "translation_fallback") {
		t.Fatalf("false translation_fallback must be omitted: %s", plainJSON)
	}

	// Hot reload must not accumulate duplicate retired engines.
	trA, trB := &fakeTranslator{}, &fakeTranslator{}
	reload := newTestService(t, Options{Components: Components{Enabled: true, Translator: trA}})
	reload.SetComponents(Components{Enabled: true, Translator: trA})
	reload.mu.RLock()
	retired := len(reload.retired)
	reload.mu.RUnlock()
	if retired != 0 {
		t.Fatalf("same translator must not be retired: %d", retired)
	}
	reload.SetComponents(Components{Enabled: true, Translator: trB})
	reload.SetComponents(Components{Enabled: true, Translator: trB})
	reload.mu.RLock()
	if len(reload.retired) != 1 || !sameEngine(reload.retired[0], trA) {
		reload.mu.RUnlock()
		t.Fatalf("unexpected retired after A->B: %+v", reload.retired)
	}
	reload.mu.RUnlock()
	reload.SetComponents(Components{Enabled: true, Translator: trA})
	reload.SetComponents(Components{Enabled: true, Translator: trB})
	reload.mu.RLock()
	defer reload.mu.RUnlock()
	if len(reload.retired) != 2 {
		t.Fatalf("retired must contain A and B once each, got %d", len(reload.retired))
	}
	if sameEngine(reload.retired[0], reload.retired[1]) {
		t.Fatal("retired engines contain duplicates")
	}
}

func TestLocalizationProviderFailureAndLimits(t *testing.T) {
	provider := &fakeProvider{id: "bad", err: errors.New("provider down")}
	svc := newTestService(t, Options{Components: Components{
		Enabled: true, Providers: []subtitles.Provider{provider}, Translator: &fakeTranslator{},
		MaxCues: 1, MaxSubtitleBytes: 100, Synthesizer: &fakeSynth{},
	}})
	if _, err := svc.SearchSubtitles(context.Background(), subtitles.Query{IMDBID: "tt0133093"}); err == nil || !strings.Contains(err.Error(), "недоступны") {
		t.Fatalf("provider failure error = %v", err)
	}
	job, err := svc.CreateJob(JobRequest{SubtitleText: srtFixtureEN})
	if err != nil {
		t.Fatal(err)
	}
	failed := waitJob(t, svc, job.ID)
	if failed.Status != StatusError {
		t.Fatalf("too-large/too-many-cues job must fail: %+v", failed)
	}
	smallSvc := newTestService(t, Options{Components: Components{Enabled: true, Translator: &fakeTranslator{}, MaxCues: 1}})
	job2, err := smallSvc.CreateJob(JobRequest{SubtitleText: srtFixtureEN})
	if err != nil {
		t.Fatal(err)
	}
	if failed2 := waitJob(t, smallSvc, job2.ID); failed2.Status != StatusError || !strings.Contains(failed2.Error, "реплик") {
		t.Fatalf("MaxCues error = %+v", failed2)
	}
}

func TestJobJSONSerializationRoundTrip(t *testing.T) {
	job := Job{
		ID: "abcdef0123456789", Status: StatusDone, Request: JobRequest{Title: "x"},
		Result: &JobResult{
			Mode: "both", Cues: 3, VoiceCues: 2,
			VoiceManifestURL:    "/api/v1/localization/files/abcdef0123456789/voice.cues.json",
			VoiceManifestFormat: VoiceManifestFormatV1,
		},
		CreatedAt: time.Now(),
	}
	raw, err := json.Marshal(job)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Job
	if err := json.Unmarshal(raw, &decoded); err != nil || decoded.Result == nil || decoded.Result.Cues != 3 {
		t.Fatalf("roundtrip failed: %+v, %v", decoded, err)
	}
	if decoded.Result.VoiceManifestURL != job.Result.VoiceManifestURL ||
		decoded.Result.VoiceManifestFormat != VoiceManifestFormatV1 || decoded.Result.VoiceCues != 2 {
		t.Fatalf("voice manifest fields lost in roundtrip: %+v", decoded.Result)
	}
}

func TestSearchSubtitlesMergesProvidersWithPartialFailure(t *testing.T) {
	ruProvider := &fakeProvider{id: "opensubtitles_rest", list: []subtitles.Candidate{
		{ID: "opensubtitles_rest:shared", Source: "opensubtitles_rest", Language: "ru", LanguageName: "Русский", DownloadURL: "https://example.com/ru.srt"},
	}}
	enProvider := &fakeProvider{id: "opensubtitles_v3", list: []subtitles.Candidate{
		// Same Source+ID with a different mirror URL must be deduplicated.
		{ID: "opensubtitles_rest:shared", Source: "opensubtitles_rest", Language: "ru", LanguageName: "Русский", DownloadURL: "https://mirror.example.com/ru.srt"},
		{ID: "opensubtitles_v3:en", Source: "opensubtitles_v3", Language: "en", LanguageName: "Английский", DownloadURL: "https://example.com/en.srt"},
	}}
	brokenProvider := &fakeProvider{id: "broken", err: errors.New("provider down")}
	svc := newTestService(t, Options{Components: Components{
		Enabled: true, Providers: []subtitles.Provider{brokenProvider, enProvider, ruProvider}, Translator: &fakeTranslator{},
	}})
	cands, err := svc.SearchSubtitles(context.Background(), subtitles.Query{IMDBID: "tt0133093"})
	if err != nil {
		t.Fatalf("SearchSubtitles with partial failure: %v", err)
	}
	if len(cands) != 2 {
		t.Fatalf("merged candidates = %d, want 2 (Source+ID duplicate dropped): %+v", len(cands), cands)
	}
	if cands[0].Language != "ru" || cands[0].Source != "opensubtitles_rest" {
		t.Fatalf("Russian candidate must rank first: %+v", cands[0])
	}
	if cands[1].Language != "en" || cands[1].Source != "opensubtitles_v3" {
		t.Fatalf("English candidate must rank second: %+v", cands[1])
	}
	if brokenProvider.last.IMDBID != "tt0133093" || ruProvider.last.IMDBID != "tt0133093" || enProvider.last.IMDBID != "tt0133093" {
		t.Fatalf("all providers must be queried: broken=%+v ru=%+v en=%+v", brokenProvider.last, ruProvider.last, enProvider.last)
	}

	// When every provider fails, the error is propagated.
	allFailed := newTestService(t, Options{Components: Components{
		Enabled: true,
		Providers: []subtitles.Provider{
			&fakeProvider{id: "a", err: errors.New("a down")},
			&fakeProvider{id: "b", err: errors.New("b down")},
		},
		Translator: &fakeTranslator{},
	}})
	if _, err := allFailed.SearchSubtitles(context.Background(), subtitles.Query{IMDBID: "tt0133093"}); err == nil || !strings.Contains(err.Error(), "недоступны") {
		t.Fatalf("all providers failed error = %v", err)
	}
}

func TestLocalizationJobGzipCP1251SubtitleSearchEndToEnd(t *testing.T) {
	srt := "1\r\n00:00:01,000 --> 00:00:02,500\r\nПривет, мир!\r\n"
	cp1251, err := charmap.Windows1251.NewEncoder().Bytes([]byte(srt))
	if err != nil {
		t.Fatal(err)
	}
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	if _, err := zw.Write(cp1251); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	var downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dl/222.gz" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		downloads.Add(1)
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(gz.Bytes())
	}))
	defer server.Close()
	provider := &fakeProvider{id: "opensubtitles_rest", list: []subtitles.Candidate{
		{
			ID: "opensubtitles_rest:222", Source: "opensubtitles_rest", Language: "ru", LanguageName: "Русский",
			FileName: "matrix.ru.srt", Encoding: "CP1251", DownloadURL: server.URL + "/dl/222.gz",
		},
	}}
	svc := newTestService(t, Options{
		AllowPrivateHosts: true,
		ClientFor:         func(string) *http.Client { return server.Client() },
		Components: Components{
			Enabled: true, Providers: []subtitles.Provider{provider}, Translator: &fakeTranslator{},
			Synthesizer: &fakeSynth{}, DefaultVoice: "ru-test", Voices: []string{"ru-test"},
		},
	})
	job, err := svc.CreateJob(JobRequest{IMDBID: "tt0133093", Mode: "subtitles"})
	if err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	done := waitJob(t, svc, job.ID)
	if done.Status != StatusDone || done.Result == nil {
		t.Fatalf("job failed: %+v", done)
	}
	if downloads.Load() != 1 {
		t.Fatalf("download calls = %d, want 1", downloads.Load())
	}
	if done.Result.SourceLanguage != "ru" || done.Result.Translated {
		t.Fatalf("unexpected result for Russian subtitle: %+v", done.Result)
	}
	if done.Result.SelectedSubtitle == nil || done.Result.SelectedSubtitle.Encoding != "CP1251" {
		t.Fatalf("selected subtitle encoding lost: %+v", done.Result.SelectedSubtitle)
	}
	content, _ := readArtifact(t, svc, job.ID, "subs.ru.srt")
	if !strings.Contains(string(content), "Привет, мир!") {
		t.Fatalf("decoded subtitle mismatch: %q", string(content))
	}
}
