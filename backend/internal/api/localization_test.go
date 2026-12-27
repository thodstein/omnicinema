package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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
	var job map[string]any
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st, p := apiJSON(t, http.MethodGet, srv.URL+"/api/v1/localization/jobs/"+jobID, "secret-token", "")
		if st != http.StatusOK {
			t.Fatalf("get job status = %d", st)
		}
		job = p
		if p["status"] == "done" || p["status"] == "error" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if job["status"] != "done" {
		t.Fatalf("job did not finish: %v", job)
	}
	result, _ := job["result"].(map[string]any)
	if result == nil || result["translated"] != true || result["audio_url"] == "" || result["subtitle_url"] == "" {
		t.Fatalf("unexpected result: %v", job)
	}
	// Fetch subtitle artifact with auth.
	subPath, _ := result["subtitle_url"].(string)
	subReq, _ := http.NewRequest(http.MethodGet, srv.URL+subPath, nil)
	subReq.Header.Set("Authorization", "Bearer secret-token")
	subResp, err := http.DefaultClient.Do(subReq)
	if err != nil {
		t.Fatal(err)
	}
	subBody, _ := io.ReadAll(subResp.Body)
	_ = subResp.Body.Close()
	if subResp.StatusCode != http.StatusOK || !strings.Contains(string(subBody), "RU:Hello world") || !strings.Contains(subResp.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("subtitle artifact: %d %q ct=%q", subResp.StatusCode, subBody, subResp.Header.Get("Content-Type"))
	}
	// Fetch audio artifact with auth and verify RIFF.
	audioPath, _ := result["audio_url"].(string)
	audioReq, _ := http.NewRequest(http.MethodGet, srv.URL+audioPath, nil)
	audioReq.Header.Set("Authorization", "Bearer secret-token")
	audioResp, err := http.DefaultClient.Do(audioReq)
	if err != nil {
		t.Fatal(err)
	}
	audioBody, _ := io.ReadAll(audioResp.Body)
	_ = audioResp.Body.Close()
	if audioResp.StatusCode != http.StatusOK || audioResp.Header.Get("Content-Type") != "audio/wav" || len(audioBody) < 44 || string(audioBody[:4]) != "RIFF" {
		t.Fatalf("audio artifact: %d ct=%q len=%d", audioResp.StatusCode, audioResp.Header.Get("Content-Type"), len(audioBody))
	}
	// Artifact without token is rejected; unknown artifact is 404.
	if status, _ := apiJSON(t, http.MethodGet, srv.URL+subPath, "", ""); status != http.StatusUnauthorized {
		t.Fatalf("artifact without token = %d, want 401", status)
	}
	if status, _ := apiJSON(t, http.MethodGet, srv.URL+"/api/v1/localization/files/"+jobID+"/evil.txt", "secret-token", ""); status != http.StatusNotFound {
		t.Fatalf("unknown artifact = %d, want 404", status)
	}
	// Direct subtitle URL job (private httptest allowed only in tests).
	status, payload = apiJSON(t, http.MethodPost, srv.URL+"/api/v1/localization/jobs", "secret-token",
		`{"subtitle_url":"`+srv.URL+`/sub.srt","mode":"subtitles"}`)
	// The API server URL differs from the fixture server; this URL points to /sub.srt on the API server (404) -> job error, but creation must succeed or be validated.
	if status != http.StatusAccepted {
		t.Fatalf("direct subtitle job status = %d, want 202 (URL is syntactically valid)", status)
	}
}
