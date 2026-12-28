package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fakeChatRequest struct {
	Model       string  `json:"model"`
	Temperature float64 `json:"temperature"`
	Messages    []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
}

func TestTranslateAndBatchWithOpenAICompatibleServer(t *testing.T) {
	var requests atomic.Int32
	var lastAuth, lastModel string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		lastAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var req fakeChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		lastModel = req.Model
		var payload struct {
			SourceLanguage string   `json:"source_language"`
			TargetLanguage string   `json:"target_language"`
			Texts          []string `json:"texts"`
		}
		if err := json.Unmarshal([]byte(req.Messages[1].Content), &payload); err != nil {
			t.Errorf("user payload: %v", err)
		}
		out := make([]string, len(payload.Texts))
		for i, text := range payload.Texts {
			out[i] = "RU:" + text
		}
		resp := map[string]any{
			"choices": []any{
				map[string]any{
					"message": map[string]any{
						"content": "```json\n" + mustJSON(map[string]any{"translations": out}) + "\n```",
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	engine, err := New(Options{
		BaseURL:    server.URL + "/v1",
		APIKey:     "test-secret-key",
		Model:      "translate-test",
		HTTPClient: server.Client(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if engine.endpoint != server.URL+"/v1/chat/completions" {
		t.Fatalf("endpoint = %q", engine.endpoint)
	}

	got, err := engine.Translate(context.Background(), "  Hello world  ", "en", "ru")
	if err != nil {
		t.Fatalf("Translate: %v", err)
	}
	if got != "  RU:Hello world  " {
		t.Fatalf("Translate = %q", got)
	}
	if lastAuth != "Bearer test-secret-key" || lastModel != "translate-test" {
		t.Fatalf("auth/model = %q / %q", lastAuth, lastModel)
	}

	// Same line is served from cache without another HTTP call.
	if got2, err := engine.Translate(context.Background(), "Hello world", "en", "ru"); err != nil || got2 != "RU:Hello world" {
		t.Fatalf("cached Translate = %q, %v", got2, err)
	}
	if requests.Load() != 1 {
		t.Fatalf("cache miss: requests = %d, want 1", requests.Load())
	}

	// Batch deduplicates repeated source segments and reuses cache.
	batch, err := engine.TranslateBatch(context.Background(), []string{"Hello world", "New line", "New line", "  "}, "en", "ru")
	if err != nil {
		t.Fatalf("TranslateBatch: %v", err)
	}
	want := []string{"RU:Hello world", "RU:New line", "RU:New line", "  "}
	for i := range want {
		if batch[i] != want[i] {
			t.Fatalf("batch[%d] = %q, want %q", i, batch[i], want[i])
		}
	}
	if requests.Load() != 2 {
		t.Fatalf("requests = %d, want 2", requests.Load())
	}
	// Same language returns the original without network.
	if out, err := engine.TranslateBatch(context.Background(), []string{"Привет"}, "ru", "ru"); err != nil || out[0] != "Привет" {
		t.Fatalf("same language batch = %v, %v", out, err)
	}
}

func mustJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func TestTranslateBatchSurvivesCacheEviction(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req fakeChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var payload struct {
			Texts []string `json:"texts"`
		}
		if err := json.Unmarshal([]byte(req.Messages[1].Content), &payload); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		out := make([]string, len(payload.Texts))
		for i, text := range payload.Texts {
			out[i] = "RU:" + text
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{
				"content": mustJSON(map[string]any{"translations": out}),
			}}},
		})
	}))
	defer server.Close()
	engine, err := New(Options{
		BaseURL: server.URL, Model: "m", HTTPClient: server.Client(),
		MaxBatchItems: 100, MaxBatchRunes: 100000,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	texts := make([]string, maxCacheEntries+1)
	for i := range texts {
		texts[i] = fmt.Sprintf("segment-%04d", i)
	}
	got, err := engine.TranslateBatch(context.Background(), texts, "en", "ru")
	if err != nil {
		t.Fatalf("TranslateBatch: %v", err)
	}
	if len(got) != len(texts) {
		t.Fatalf("len = %d, want %d", len(got), len(texts))
	}
	for i, value := range got {
		if value != "RU:"+texts[i] {
			t.Fatalf("result[%d] = %q, want %q", i, value, "RU:"+texts[i])
		}
	}
}

func TestNewValidationAndEndpointHandling(t *testing.T) {
	bad := []Options{
		{BaseURL: "", Model: "m"},
		{BaseURL: "ftp://example.com", Model: "m"},
		{BaseURL: "http://user:pass@example.com", Model: "m"},
		{BaseURL: "http://api.example.com/v1", Model: "m"},
		{BaseURL: "https://example.com/v1", Model: " "},
	}
	for _, opts := range bad {
		if _, err := New(opts); err == nil {
			t.Errorf("New(%+v) must fail", opts)
		}
	}
	engine, err := New(Options{BaseURL: "https://example.com/v1/chat/completions/", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if engine.endpoint != "https://example.com/v1/chat/completions" {
		t.Fatalf("endpoint with full path = %q", engine.endpoint)
	}
	// Empty API key is allowed for local servers; no Authorization header then.
	engine2, err := New(Options{BaseURL: "http://127.0.0.1:11434/v1", Model: "local"})
	if err != nil || engine2.apiKey != "" {
		t.Fatalf("local endpoint: %+v, %v", engine2, err)
	}
}

func TestRetriesOnRetryableStatusesAndNotOn4xx(t *testing.T) {
	var attempts atomic.Int32
	var status atomic.Int32
	status.Store(http.StatusInternalServerError)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if status.Load() == http.StatusOK {
			if n >= 2 {
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"translations\":[\"RU:Hi\"]}"}}]}`))
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(int(status.Load()))
	}))
	defer server.Close()
	engine, err := New(Options{
		BaseURL: server.URL, Model: "m", HTTPClient: server.Client(),
		MaxRetries: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	// 500 is retryable; the second attempt succeeds.
	if _, err := engine.Translate(context.Background(), "Hi", "en", "ru"); err == nil {
		t.Fatal("persistent 500 must fail")
	}
	if attempts.Load() != 2 {
		t.Fatalf("attempts on 500 = %d, want 2", attempts.Load())
	}
	// A successful retry returns the translation.
	attempts.Store(0)
	status.Store(http.StatusOK)
	engine2, _ := New(Options{BaseURL: server.URL, Model: "m", HTTPClient: server.Client(), MaxRetries: 1})
	got, err := engine2.Translate(context.Background(), "Hi", "en", "ru")
	if err != nil || got != "RU:Hi" {
		t.Fatalf("retry success = %q, %v", got, err)
	}
	if attempts.Load() != 2 {
		t.Fatalf("attempts on success-after-500 = %d, want 2", attempts.Load())
	}
	// 401 is not retryable and must fail after one request.
	attempts.Store(0)
	status.Store(http.StatusUnauthorized)
	engine3, _ := New(Options{BaseURL: server.URL, Model: "m", HTTPClient: server.Client(), MaxRetries: 2})
	if _, err := engine3.Translate(context.Background(), "Hi2", "en", "ru"); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("401 error = %v", err)
	}
	if attempts.Load() != 1 {
		t.Fatalf("attempts on 401 = %d, want 1", attempts.Load())
	}
}

func TestTranslateErrorsAndMalformedResponses(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{"http error", http.StatusUnauthorized, `{"error":{"message":"bad key"}}`, "HTTP 401"},
		{"missing choices", http.StatusOK, `{"choices":[]}`, "без choices"},
		{"wrong count", http.StatusOK, `{"choices":[{"message":{"content":"{\"translations\":[\"a\",\"b\"]}"}}]}`, "вместо 1"},
		{"garbage content", http.StatusOK, `{"choices":[{"message":{"content":"not json"}}]}`, "разобрать"},
		{"empty translation", http.StatusOK, `{"choices":[{"message":{"content":"{\"translations\":[\"\"]}"}}]}`, "пустой ответ"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			engine, err := New(Options{BaseURL: server.URL, Model: "m", HTTPClient: server.Client()})
			if err != nil {
				t.Fatal(err)
			}
			_, err = engine.Translate(context.Background(), "Hello", "en", "ru")
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want contains %q", err, tc.wantErr)
			}
		})
	}

	// Timeout is mapped to a clear Russian error.
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(250 * time.Millisecond):
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer slow.Close()
	engine, err := New(Options{BaseURL: slow.URL, Model: "m", HTTPClient: slow.Client(), Timeout: 30 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Translate(context.Background(), "Hello", "en", "ru"); err == nil || !strings.Contains(err.Error(), "таймаут") {
		t.Fatalf("timeout error = %v", err)
	}

	// Provider error message is surfaced without leaking secrets.
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"error":{"message":"` + strings.Repeat("x", 500) + `"}}`))
	}))
	defer provider.Close()
	engine, err = New(Options{BaseURL: provider.URL, Model: "m", HTTPClient: provider.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Translate(context.Background(), "Hello", "en", "ru"); err == nil || len(err.Error()) > 400 {
		t.Fatalf("provider error = %v", err)
	}
}
