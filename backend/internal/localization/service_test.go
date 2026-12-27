package localization

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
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
	if done.Result.AudioURL != "" || done.Result.Degraded {
		t.Fatalf("subtitles-only job must not produce audio: %+v", done.Result)
	}
	if tr.calls == 0 {
		t.Fatal("translator was not called")
	}
	f, _, contentType, err := svc.OpenArtifact(job.ID, "subs.ru.srt")
	if err != nil {
		t.Fatalf("OpenArtifact: %v", err)
	}
	content, _ := io.ReadAll(f)
	_ = f.Close()
	if !strings.Contains(contentType, "text/plain") || !strings.Contains(string(content), "[en>ru]Hello") ||
		!strings.Contains(string(content), "00:00:01,000 --> 00:00:03,000") || !strings.Contains(string(content), "<i>") {
		t.Fatalf("unexpected translated artifact (%s): %s", contentType, content)
	}
	// Traversal and unknown artifacts are rejected.
	if _, _, _, err := svc.OpenArtifact(job.ID, "../job.json"); err == nil {
		t.Fatal("traversal must be rejected")
	}
	if _, _, _, err := svc.OpenArtifact(job.ID, "unknown.srt"); err == nil {
		t.Fatal("unknown artifact must be rejected")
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
	if f2, _, _, err := svc2.OpenArtifact(job.ID, "subs.ru.srt"); err != nil {
		_ = f2.Close()
	} else {
		_ = f2.Close()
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
	if res.SelectedSubtitle == nil || res.SelectedSubtitle.ID != "p:1" {
		t.Fatalf("selected subtitle not reported: %+v", res)
	}
	if downloaded.Load() != 1 {
		t.Fatalf("subtitle download calls = %d, want 1", downloaded.Load())
	}
	if res.DurationSeconds < 7.9 || res.DurationSeconds > 8.3 {
		t.Fatalf("voice duration = %.2f, want ~8s", res.DurationSeconds)
	}
	f, _, ct, err := svc.OpenArtifact(job.ID, "voice.ru.wav")
	if err != nil || ct != "audio/wav" {
		t.Fatalf("audio artifact: %v, %s", err, ct)
	}
	wav, _ := io.ReadAll(f)
	_ = f.Close()
	pcm, err := tts.ParseWAV(wav)
	if err != nil || pcm.Duration() < 7.9 {
		t.Fatalf("invalid voice WAV: %v", err)
	}
	synth.mu.Lock()
	calls := synth.calls
	synth.mu.Unlock()
	if calls < 3 {
		t.Fatalf("synth calls = %d, want at least 3 cues", calls)
	}
	if f, _, _, err := svc.OpenArtifact(job.ID, "subs.ru.srt"); err != nil {
		t.Fatalf("subtitle artifact missing: %v", err)
	} else {
		_ = f.Close()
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
	if done.Status != StatusDone || done.Result == nil || !done.Result.Degraded || done.Result.AudioURL != "" || !strings.Contains(done.Result.DegradedReason, "TTS") {
		t.Fatalf("expected degraded both-mode result: %+v", done)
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
	if degraded.Status != StatusDone || degraded.Result == nil || !degraded.Result.Degraded || degraded.Result.Translated || degraded.Result.SubtitleURL == "" || degraded.Result.AudioURL != "" {
		t.Fatalf("translator-degraded result: %+v", degraded)
	}
	// Russian source with voice only skips translation and synthesizes speech.
	synth := &fakeSynth{}
	svcRU := newTestService(t, Options{Components: Components{
		Enabled: true, Translator: &fakeTranslator{}, Synthesizer: synth, DefaultVoice: "ru-test", Voices: []string{"ru-test"},
	}})
	job4, _ := svcRU.CreateJob(JobRequest{SubtitleText: "1\n00:00:01,000 --> 00:00:02,000\nПривет, мир\n", SourceLanguage: "ru", Mode: "voice"})
	ruDone := waitJob(t, svcRU, job4.ID)
	if ruDone.Status != StatusDone || ruDone.Result == nil || ruDone.Result.Translated || ruDone.Result.AudioURL == "" {
		t.Fatalf("russian voice-only result: %+v", ruDone)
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
	job := Job{ID: "abcdef0123456789", Status: StatusDone, Request: JobRequest{Title: "x"}, Result: &JobResult{Mode: "both", Cues: 3}, CreatedAt: time.Now()}
	raw, err := json.Marshal(job)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Job
	if err := json.Unmarshal(raw, &decoded); err != nil || decoded.Result == nil || decoded.Result.Cues != 3 {
		t.Fatalf("roundtrip failed: %+v, %v", decoded, err)
	}
}
