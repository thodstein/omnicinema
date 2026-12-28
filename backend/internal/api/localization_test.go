package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/localization"
	"github.com/thodstein/omnicinema/backend/internal/subtitles"
	"github.com/thodstein/omnicinema/backend/internal/tts"
)

type apiFakeTranslator struct{}

func (apiFakeTranslator) Translate(_ context.Context, text, src, dst string) (string, error) {
	return "RU:" + text, nil
}

type apiFakeSynth struct{}

func (apiFakeSynth) Synthesize(_ context.Context, text string, _ tts.SynthOptions) ([]byte, error) {
	return tts.EncodeWAV([]int16{100, 200, 300, 400}, 16000), nil
}

type apiFakeProvider struct{ baseURL string }

func (apiFakeProvider) ID() string { return "opensubtitles_v3" }
func (p apiFakeProvider) Search(context.Context, subtitles.Query) ([]subtitles.Candidate, error) {
	return []subtitles.Candidate{{
		ID: "opensubtitles_v3:1", Source: "opensubtitles_v3", Language: "en", LanguageName: "Английский",
		FileName: "movie.en.srt", DownloadURL: p.baseURL + "/sub.srt",
	}}, nil
}

func newLocalizationRouter(t *testing.T, enabled bool, allowPrivate bool) (*httptest.Server, *localization.Service) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sub.srt" {
			_, _ = io.WriteString(w, "1\n00:00:01,000 --> 00:00:02,000\nHello world\n")
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	svc, err := localization.NewService(localization.Options{
		Dir:               t.TempDir(),
		AllowPrivateHosts: allowPrivate,
		ClientFor:         func(string) *http.Client { return srv.Client() },
		Logger:            zap.NewNop(),
		Components: localization.Components{
			Enabled: enabled, TargetLanguage: "ru", SourceLanguage: "en",
			Providers: []subtitles.Provider{apiFakeProvider{baseURL: srv.URL}}, Translator: apiFakeTranslator{},
			Synthesizer: apiFakeSynth{}, DefaultVoice: "ru-test", Voices: []string{"ru-test"},
			MaxCues: 100, MaxSubtitleBytes: 1 << 20,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		svc.Close(ctx)
	})
	router := NewRouter(Deps{Token: "secret-token", Localization: svc, Logger: zap.NewNop()})
	apiSrv := httptest.NewServer(router)
	t.Cleanup(apiSrv.Close)
	return apiSrv, svc
}

func apiJSON(t *testing.T, method, url, token, body string) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = bytes.NewBufferString(body)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var payload map[string]any
	_ = json.Unmarshal(raw, &payload)
	return resp.StatusCode, payload
}

func apiGet(t *testing.T, url, token string, rangeHeader string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return resp, body
}

func waitAPIJob(t *testing.T, srvURL, jobID string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st, p := apiJSON(t, http.MethodGet, srvURL+"/api/v1/localization/jobs/"+jobID, "secret-token", "")
		if st != http.StatusOK {
			t.Fatalf("get job status = %d", st)
		}
		if p["status"] == "done" || p["status"] == "error" {
			return p
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("job %s did not finish", jobID)
	return nil
}

func TestLocalizationEndpointsAuthDisabledAndTranslate(t *testing.T) {
	srv, _ := newLocalizationRouter(t, true, true)
	if status, _ := apiJSON(t, http.MethodPost, srv.URL+"/api/v1/localization/jobs", "", `{}`); status != http.StatusUnauthorized {
		t.Fatalf("no token status = %d, want 401", status)
	}
	if status, _ := apiJSON(t, http.MethodGet, srv.URL+"/api/v1/subtitles/search?imdb_id=tt0133093", "secret-token", ""); status != http.StatusOK {
		t.Fatalf("search status = %d, want 200", status)
	}
	status, payload := apiJSON(t, http.MethodPost, srv.URL+"/api/v1/subtitles/translate", "secret-token",
		`{"format":"text","content":"Hello","source_language":"en","target_language":"ru"}`)
	if status != http.StatusOK || payload["content"] != "RU:Hello" || payload["format"] != "text" {
		t.Fatalf("translate = %d %v", status, payload)
	}
	if status, _ := apiJSON(t, http.MethodPost, srv.URL+"/api/v1/subtitles/translate", "secret-token", `{"format":"text","content":""}`); status != http.StatusBadRequest {
		t.Fatalf("empty translate status = %d, want 400", status)
	}
	if status, _ := apiJSON(t, http.MethodPost, srv.URL+"/api/v1/localization/jobs", "secret-token", `{"title":"x","mode":"invalid"}`); status != http.StatusBadRequest {
		t.Fatalf("invalid job status = %d, want 400", status)
	}
	if status, _ := apiJSON(t, http.MethodGet, srv.URL+"/api/v1/localization/jobs/0123456789abcdef", "secret-token", ""); status != http.StatusNotFound {
		t.Fatalf("unknown job status = %d, want 404", status)
	}
	status, cfg := apiJSON(t, http.MethodGet, srv.URL+"/api/v1/localization/config", "secret-token", "")
	if status != http.StatusOK || cfg["enabled"] != true || cfg["target_language"] != "ru" {
		t.Fatalf("config = %d %v", status, cfg)
	}
	if voices, _ := cfg["voices"].([]any); len(voices) != 1 || voices[0] != "ru-test" {
		t.Fatalf("config voices = %v", cfg["voices"])
	}
	if cfg["voice_streaming"] != true || cfg["voice_manifest_format"] != "oc-voice-cues-v1" ||
		cfg["translation_engine"] != "bergamot" {
		t.Fatalf("config new fields wrong: %v", cfg)
	}
	if _, has := cfg["translation_fallback"]; has {
		t.Fatalf("false translation_fallback must be omitted: %v", cfg)
	}
	oversized := `{"title":"` + strings.Repeat("a", 3<<20) + `"}`
	if status, _ := apiJSON(t, http.MethodPost, srv.URL+"/api/v1/localization/jobs", "secret-token", oversized); status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized job status = %d, want 413", status)
	}

	disabledSrv, _ := newLocalizationRouter(t, false, true)
	if status, _ := apiJSON(t, http.MethodPost, disabledSrv.URL+"/api/v1/localization/jobs", "secret-token", `{"title":"x"}`); status != http.StatusServiceUnavailable {
		t.Fatalf("disabled localization status = %d, want 503", status)
	}
	if status, _ := apiJSON(t, http.MethodGet, disabledSrv.URL+"/api/v1/subtitles/search?imdb_id=tt0133093", "secret-token", ""); status != http.StatusServiceUnavailable {
		t.Fatalf("disabled search status = %d, want 503", status)
	}
}

func TestLocalizationJobFlowAndArtifactsAPI(t *testing.T) {
	srv, _ := newLocalizationRouter(t, true, true)
	status, payload := apiJSON(t, http.MethodPost, srv.URL+"/api/v1/localization/jobs", "secret-token",
		`{"imdb_id":"tt0133093","title":"The Matrix","mode":"both","source_language":"en","duration_seconds":3}`)
	if status != http.StatusAccepted {
		t.Fatalf("create job status = %d payload=%v", status, payload)
	}
	jobID, _ := payload["id"].(string)
	if jobID == "" {
		t.Fatalf("job id missing: %v", payload)
	}
	job := waitAPIJob(t, srv.URL, jobID)
	if job["status"] != "done" {
		t.Fatalf("job did not finish: %v", job)
	}
	result, _ := job["result"].(map[string]any)
	if result == nil || result["translated"] != true || result["audio_url"] == "" || result["subtitle_url"] == "" {
		t.Fatalf("unexpected result: %v", job)
	}
	audioPath, _ := result["audio_url"].(string)
	manifestPath, _ := result["voice_manifest_url"].(string)
	if audioPath != "/api/v1/localization/files/"+jobID+"/voice.ru.wav" ||
		manifestPath != "/api/v1/localization/files/"+jobID+"/voice.cues.json" {
		t.Fatalf("artifact URLs wrong: audio=%q manifest=%q", audioPath, manifestPath)
	}
	if result["audio_format"] != "wav" || result["voice_manifest_format"] != "oc-voice-cues-v1" || result["voice_cues"] != float64(1) {
		t.Fatalf("voice result fields wrong: %v", result)
	}

	// Fetch subtitle artifact with auth.
	subPath, _ := result["subtitle_url"].(string)
	subResp, subBody := apiGet(t, srv.URL+subPath, "secret-token", "")
	if subResp.StatusCode != http.StatusOK || !strings.Contains(string(subBody), "RU:Hello world") ||
		!strings.Contains(subResp.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("subtitle artifact: %d %q ct=%q", subResp.StatusCode, subBody, subResp.Header.Get("Content-Type"))
	}

	// Fetch cue manifest and validate its document.
	manifestResp, manifestBody := apiGet(t, srv.URL+manifestPath, "secret-token", "")
	if manifestResp.StatusCode != http.StatusOK || !strings.HasPrefix(manifestResp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("manifest artifact: %d ct=%q", manifestResp.StatusCode, manifestResp.Header.Get("Content-Type"))
	}
	var manifest localization.VoiceManifest
	if err := json.Unmarshal(manifestBody, &manifest); err != nil {
		t.Fatalf("manifest JSON: %v", err)
	}
	if manifest.Format != "oc-voice-cues-v1" || manifest.Version != 1 || manifest.JobID != jobID ||
		len(manifest.Cues) != 1 || manifest.Cues[0].Clip != "voice.cue.00001.wav" ||
		manifest.Cues[0].StartSample != 16000 || manifest.Cues[0].Samples != 4 ||
		manifest.Cues[0].Bytes != 44+8 || manifest.TotalDurationMS != 3000 {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}

	// Fetch individual clip with auth.
	clipPath := "/api/v1/localization/files/" + jobID + "/voice.cue.00001.wav"
	clipResp, clipBody := apiGet(t, srv.URL+clipPath, "secret-token", "")
	if clipResp.StatusCode != http.StatusOK || clipResp.Header.Get("Content-Type") != "audio/wav" ||
		len(clipBody) != 52 || string(clipBody[:4]) != "RIFF" {
		t.Fatalf("clip artifact: %d ct=%q len=%d", clipResp.StatusCode, clipResp.Header.Get("Content-Type"), len(clipBody))
	}

	// Fetch virtual full WAV: 3s at 16000 Hz mono 16-bit + 44-byte header.
	audioResp, audioBody := apiGet(t, srv.URL+audioPath, "secret-token", "")
	if audioResp.StatusCode != http.StatusOK || audioResp.Header.Get("Content-Type") != "audio/wav" ||
		len(audioBody) != 44+48000*2 || string(audioBody[:4]) != "RIFF" {
		t.Fatalf("audio artifact: %d ct=%q len=%d", audioResp.StatusCode, audioResp.Header.Get("Content-Type"), len(audioBody))
	}
	if audioResp.Header.Get("Accept-Ranges") != "bytes" {
		t.Fatalf("Accept-Ranges = %q", audioResp.Header.Get("Accept-Ranges"))
	}

	// Range request on the virtual WAV -> 206 with the requested slice.
	rangeResp, rangeBody := apiGet(t, srv.URL+audioPath, "secret-token", "bytes=0-43")
	if rangeResp.StatusCode != http.StatusPartialContent {
		t.Fatalf("range status = %d, want 206", rangeResp.StatusCode)
	}
	if string(rangeBody) != string(audioBody[:44]) || string(rangeBody[:4]) != "RIFF" {
		t.Fatalf("range body mismatch: got %d bytes", len(rangeBody))
	}
	if cr := rangeResp.Header.Get("Content-Range"); cr != "bytes 0-43/96044" {
		t.Fatalf("Content-Range = %q", cr)
	}
	midStart := int64(44 + 16000*2)
	midEnd := midStart + 31
	midResp, midBody := apiGet(t, srv.URL+audioPath, "secret-token", "bytes=32044-32075")
	if midResp.StatusCode != http.StatusPartialContent || !bytes.Equal(midBody, audioBody[midStart:midEnd+1]) {
		t.Fatalf("middle range mismatch: status=%d len=%d", midResp.StatusCode, len(midBody))
	}

	// HEAD on the virtual WAV returns headers and Content-Length without body.
	headReq, err := http.NewRequest(http.MethodHead, srv.URL+audioPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	headReq.Header.Set("Authorization", "Bearer secret-token")
	headResp, err := srv.Client().Do(headReq)
	if err != nil {
		t.Fatalf("HEAD artifact: %v", err)
	}
	headBody, _ := io.ReadAll(headResp.Body)
	_ = headResp.Body.Close()
	if headResp.StatusCode != http.StatusOK || len(headBody) != 0 {
		t.Fatalf("HEAD artifact status=%d body=%d, want 200/0", headResp.StatusCode, len(headBody))
	}
	if got := headResp.Header.Get("Content-Length"); got != strconv.Itoa(44+48000*2) {
		t.Fatalf("HEAD Content-Length = %q, want %d", got, 44+48000*2)
	}

	// Artifacts without Bearer token are rejected.
	for _, path := range []string{manifestPath, clipPath, audioPath} {
		if resp, _ := apiGet(t, srv.URL+path, "", ""); resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("artifact %s without token = %d, want 401", path, resp.StatusCode)
		}
	}

	// Unknown/unlisted/foreign artifacts are rejected.
	if status, _ := apiJSON(t, http.MethodGet, srv.URL+"/api/v1/localization/files/"+jobID+"/evil.txt", "secret-token", ""); status != http.StatusNotFound {
		t.Fatalf("unknown artifact = %d, want 404", status)
	}
	if status, _ := apiJSON(t, http.MethodGet, srv.URL+"/api/v1/localization/files/"+jobID+"/voice.cue.00002.wav", "secret-token", ""); status != http.StatusNotFound {
		t.Fatalf("unlisted clip = %d, want 404", status)
	}
	if status, _ := apiJSON(t, http.MethodGet, srv.URL+"/api/v1/localization/files/"+jobID+"/..%2Fjob.json", "secret-token", ""); status != http.StatusNotFound {
		t.Fatalf("traversal artifact = %d, want 404", status)
	}

	// A second job without voice artifacts must not expose the first job's
	// manifest/clips ("foreign" artifacts).
	status, payload2 := apiJSON(t, http.MethodPost, srv.URL+"/api/v1/localization/jobs", "secret-token",
		`{"imdb_id":"tt0133093","title":"The Matrix","mode":"subtitles","source_language":"en"}`)
	if status != http.StatusAccepted {
		t.Fatalf("create subtitles job status = %d payload=%v", status, payload2)
	}
	job2ID, _ := payload2["id"].(string)
	job2 := waitAPIJob(t, srv.URL, job2ID)
	if job2["status"] != "done" {
		t.Fatalf("subtitles job did not finish: %v", job2)
	}
	if status, _ := apiJSON(t, http.MethodGet, srv.URL+"/api/v1/localization/files/"+job2ID+"/voice.cues.json", "secret-token", ""); status != http.StatusNotFound {
		t.Fatalf("foreign manifest = %d, want 404", status)
	}
	if status, _ := apiJSON(t, http.MethodGet, srv.URL+"/api/v1/localization/files/"+job2ID+"/voice.cue.00001.wav", "secret-token", ""); status != http.StatusNotFound {
		t.Fatalf("foreign clip = %d, want 404", status)
	}
	if status, _ := apiJSON(t, http.MethodGet, srv.URL+"/api/v1/localization/files/"+jobID+"/subs.ru.srt", "secret-token", ""); status != http.StatusOK {
		t.Fatalf("own subtitle artifact = %d, want 200", status)
	}

	// Direct subtitle URL job (private httptest allowed only in tests).
	status, payload = apiJSON(t, http.MethodPost, srv.URL+"/api/v1/localization/jobs", "secret-token",
		`{"subtitle_url":"`+srv.URL+`/sub.srt","mode":"subtitles"}`)
	// The API server URL differs from the fixture server; this URL points to /sub.srt on the API server (404) -> job error, but creation must succeed or be validated.
	if status != http.StatusAccepted {
		t.Fatalf("direct subtitle job status = %d, want 202 (URL is syntactically valid)", status)
	}
}
