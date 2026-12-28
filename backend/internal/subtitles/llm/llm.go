// Package llm implements an optional OpenAI-compatible chat-completions
// translator for RU localization. It is disabled by default and only used when
// an operator explicitly configures a provider endpoint, model and key via
// environment variables referenced by the manifest. The embedded Bergamot
// engine remains the offline default/fallback.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/thodstein/omnicinema/backend/internal/subtitles"
)

const (
	// DefaultTimeout bounds a single translation request.
	DefaultTimeout = 45 * time.Second
	// DefaultMaxBatchItems is the maximum number of segments sent per request.
	DefaultMaxBatchItems = 40
	// DefaultMaxBatchRunes limits the payload size of one batch.
	DefaultMaxBatchRunes = 6000
	maxResponseBytes     = 2 << 20
	maxCacheEntries      = 2000
)

// Options configures the OpenAI-compatible translator.
type Options struct {
	BaseURL       string
	APIKey        string
	Model         string
	HTTPClient    *http.Client
	Timeout       time.Duration
	MaxBatchItems int
	MaxBatchRunes int
	MaxRetries    int // 0 = default 1; negative = no retries
}

// Engine translates segments through an OpenAI-compatible /chat/completions
// endpoint, deduplicating and caching repeated lines.
type Engine struct {
	endpoint      string
	apiKey        string
	model         string
	client        *http.Client
	timeout       time.Duration
	maxBatchItems int
	maxBatchRunes int
	maxRetries    int

	cacheMu    sync.RWMutex
	cache      map[string]string
	cacheOrder []string
}

// New validates options and builds an engine. The API key may be empty for
// local OpenAI-compatible servers that do not require authentication.
func New(opts Options) (*Engine, error) {
	endpoint, err := normalizeEndpoint(opts.BaseURL)
	if err != nil {
		return nil, err
	}
	model := strings.TrimSpace(opts.Model)
	if model == "" {
		return nil, errors.New("LLM: не задана модель")
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: timeout + 5*time.Second}
	}
	maxItems := opts.MaxBatchItems
	if maxItems <= 0 {
		maxItems = DefaultMaxBatchItems
	}
	maxRunes := opts.MaxBatchRunes
	if maxRunes <= 0 {
		maxRunes = DefaultMaxBatchRunes
	}
	retries := opts.MaxRetries
	if retries == 0 {
		retries = 1
	}
	if retries < 0 {
		retries = 0
	}
	if retries > 3 {
		retries = 3
	}
	return &Engine{
		endpoint:      endpoint,
		apiKey:        strings.TrimSpace(opts.APIKey),
		model:         model,
		client:        client,
		timeout:       timeout,
		maxBatchItems: maxItems,
		maxBatchRunes: maxRunes,
		maxRetries:    retries,
		cache:         make(map[string]string),
	}, nil
}

func normalizeEndpoint(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", errors.New("LLM: не задан base_url")
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", errors.New("LLM: base_url должен быть http(s) URL")
	}
	if parsed.User != nil {
		return "", errors.New("LLM: base_url не должен содержать логин/пароль")
	}
	if parsed.Scheme == "http" && !isLocalEndpointHost(parsed.Hostname()) {
		return "", errors.New("LLM: для публичного endpoint требуется https:// (http допустим только для localhost/локальной сети)")
	}
	value = strings.TrimRight(value, "/")
	path := strings.TrimRight(parsed.Path, "/")
	if !strings.HasSuffix(path, "/chat/completions") {
		value += "/chat/completions"
	}
	return value, nil
}

func isLocalEndpointHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
	}
	return false
}

// Translate implements subtitles.Translator.
func (e *Engine) Translate(ctx context.Context, text, sourceLang, targetLang string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return text, nil
	}
	leading := text[:len(text)-len(strings.TrimLeft(text, " \t\r\n"))]
	trailing := text[len(strings.TrimRight(text, " \t\r\n")):]
	core := strings.TrimSpace(text)
	if core == "" {
		return text, nil
	}
	src := normalizeLang(sourceLang, "en")
	dst := normalizeLang(targetLang, "ru")
	if src == dst {
		return text, nil
	}
	if cached, ok := e.cacheGet(src, dst, core); ok {
		return leading + cached + trailing, nil
	}
	out, err := e.translateBatchRemote(ctx, []string{core}, src, dst)
	if err != nil {
		return "", err
	}
	if len(out) != 1 || strings.TrimSpace(out[0]) == "" {
		return "", errors.New("LLM: пустой ответ перевода")
	}
	translated := strings.TrimSpace(out[0])
	e.cachePut(src, dst, core, translated)
	return leading + translated + trailing, nil
}

// TranslateBatch implements subtitles.BatchTranslator. Duplicate segments are
// translated once and reused from the in-memory cache.
func (e *Engine) TranslateBatch(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error) {
	out := make([]string, len(texts))
	if len(texts) == 0 {
		return out, nil
	}
	src := normalizeLang(sourceLang, "en")
	dst := normalizeLang(targetLang, "ru")
	if src == dst {
		copy(out, texts)
		return out, nil
	}
	type uniqueItem struct {
		text  string
		index []int
	}
	seen := make(map[string]int, len(texts))
	var unique []uniqueItem
	var missing []string
	for i, raw := range texts {
		core := strings.TrimSpace(raw)
		if core == "" {
			out[i] = raw
			continue
		}
		if pos, ok := seen[core]; ok {
			unique[pos].index = append(unique[pos].index, i)
			continue
		}
		seen[core] = len(unique)
		unique = append(unique, uniqueItem{text: core, index: []int{i}})
		if _, ok := e.cacheGet(src, dst, core); !ok {
			missing = append(missing, core)
		}
	}
	translated := make([]string, len(unique))
	for i, item := range unique {
		if cached, ok := e.cacheGet(src, dst, item.text); ok {
			translated[i] = cached
		}
	}
	for start := 0; start < len(missing); {
		end := start
		runes := 0
		for end < len(missing) && end-start < e.maxBatchItems {
			l := utf8.RuneCountInString(missing[end])
			if end > start && runes+l > e.maxBatchRunes {
				break
			}
			runes += l
			end++
		}
		if end == start {
			end = start + 1
		}
		batch := missing[start:end]
		res, err := e.translateBatchRemote(ctx, batch, src, dst)
		if err != nil {
			return nil, err
		}
		if len(res) != len(batch) {
			return nil, fmt.Errorf("LLM: получено %d переводов вместо %d", len(res), len(batch))
		}
		for i, text := range batch {
			value := strings.TrimSpace(res[i])
			if value == "" {
				return nil, fmt.Errorf("LLM: пустой перевод сегмента %d", start+i+1)
			}
			if pos, ok := seen[text]; ok {
				translated[pos] = value
			}
			e.cachePut(src, dst, text, value)
		}
		start = end
	}
	for i, item := range unique {
		value := translated[i]
		if value == "" {
			return nil, fmt.Errorf("LLM: отсутствует перевод сегмента %q", item.text)
		}
		for _, idx := range item.index {
			raw := texts[idx]
			leading := raw[:len(raw)-len(strings.TrimLeft(raw, " \t\r\n"))]
			trailing := raw[len(strings.TrimRight(raw, " \t\r\n")):]
			out[idx] = leading + value + trailing
		}
	}
	return out, nil
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model       string        `json:"model"`
	Temperature float64       `json:"temperature"`
	Messages    []chatMessage `json:"messages"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (e *Engine) translateBatchRemote(ctx context.Context, texts []string, src, dst string) ([]string, error) {
	payload, err := json.Marshal(map[string]any{
		"source_language": src,
		"target_language": dst,
		"texts":           texts,
	})
	if err != nil {
		return nil, err
	}
	system := "You translate film and series subtitles. Translate every text segment from " +
		src + " to " + dst + ". Keep names, numbers, punctuation, markup and meaning; " +
		"do not merge, split, omit or add segments. Reply with a single JSON object " +
		"{\"translations\":[\"...\"]} containing exactly the same number of strings " +
		"in the same order as the input texts array. Return JSON only."
	body, err := json.Marshal(chatRequest{
		Model:       e.model,
		Temperature: 0,
		Messages: []chatMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: string(payload)},
		},
	})
	if err != nil {
		return nil, err
	}
	var lastErr error
	for attempt := 0; attempt <= e.maxRetries; attempt++ {
		if attempt > 0 {
			delay := time.Duration(500*(1<<(attempt-1))) * time.Millisecond
			if delay > 3*time.Second {
				delay = 3 * time.Second
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, fmt.Errorf("LLM: запрос отменён: %w", ctx.Err())
			case <-timer.C:
			}
		}
		out, retryable, err := e.requestOnce(ctx, body, len(texts))
		if err == nil {
			return out, nil
		}
		lastErr = err
		if !retryable || attempt == e.maxRetries || ctx.Err() != nil {
			return nil, lastErr
		}
	}
	return nil, lastErr
}

func (e *Engine) requestOnce(ctx context.Context, body []byte, want int) ([]string, bool, error) {
	reqCtx, cancel := context.WithTimeout(ctx, e.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, e.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, false, fmt.Errorf("LLM: запрос: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	if e.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+e.apiKey)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		if errors.Is(reqCtx.Err(), context.DeadlineExceeded) {
			return nil, true, errors.New("LLM: превышен таймаут запроса")
		}
		if errors.Is(reqCtx.Err(), context.Canceled) {
			return nil, false, fmt.Errorf("LLM: запрос отменён: %w", reqCtx.Err())
		}
		return nil, true, fmt.Errorf("LLM: сеть недоступна: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, true, fmt.Errorf("LLM: чтение ответа: %w", err)
	}
	if len(data) > maxResponseBytes {
		return nil, false, errors.New("LLM: ответ превышает лимит")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		return nil, retryable, fmt.Errorf("LLM: HTTP %d", resp.StatusCode)
	}
	var parsed chatResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, false, fmt.Errorf("LLM: некорректный JSON ответа: %w", err)
	}
	if parsed.Error != nil {
		return nil, false, errors.New("LLM: ошибка провайдера")
	}
	if len(parsed.Choices) == 0 {
		return nil, false, errors.New("LLM: ответ без choices")
	}
	content := strings.TrimSpace(parsed.Choices[0].Message.Content)
	translations, err := parseTranslations(content, want)
	if err != nil {
		return nil, false, err
	}
	return translations, false, nil
}

func parseTranslations(content string, want int) ([]string, error) {
	cleaned := scrubFences(content)
	var obj struct {
		Translations []string `json:"translations"`
	}
	if err := json.Unmarshal([]byte(cleaned), &obj); err == nil && obj.Translations != nil {
		if len(obj.Translations) != want {
			return nil, fmt.Errorf("LLM: получено %d переводов вместо %d", len(obj.Translations), want)
		}
		return obj.Translations, nil
	}
	var arr []string
	if err := json.Unmarshal([]byte(cleaned), &arr); err == nil {
		if len(arr) != want {
			return nil, fmt.Errorf("LLM: получено %d переводов вместо %d", len(arr), want)
		}
		return arr, nil
	}
	start := strings.Index(cleaned, "{")
	end := strings.LastIndex(cleaned, "}")
	if start >= 0 && end > start {
		if err := json.Unmarshal([]byte(cleaned[start:end+1]), &obj); err == nil && obj.Translations != nil {
			if len(obj.Translations) != want {
				return nil, fmt.Errorf("LLM: получено %d переводов вместо %d", len(obj.Translations), want)
			}
			return obj.Translations, nil
		}
	}
	return nil, errors.New("LLM: не удалось разобрать JSON переводов")
}

func scrubFences(content string) string {
	value := strings.TrimSpace(content)
	if strings.HasPrefix(value, "```") {
		if idx := strings.Index(value, "\n"); idx >= 0 {
			value = value[idx+1:]
		} else {
			value = strings.TrimPrefix(value, "```json")
			value = strings.TrimPrefix(value, "```")
		}
		value = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(value), "```"))
	}
	return value
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "…"
}

func normalizeLang(value, fallback string) string {
	code := subtitles.NormalizeLanguage(value)
	if code == "" {
		return fallback
	}
	return code
}

func (e *Engine) cacheKey(src, dst, text string) string {
	return src + "\x00" + dst + "\x00" + text
}

func (e *Engine) cacheGet(src, dst, text string) (string, bool) {
	e.cacheMu.RLock()
	defer e.cacheMu.RUnlock()
	value, ok := e.cache[e.cacheKey(src, dst, text)]
	return value, ok
}

func (e *Engine) cachePut(src, dst, text, translated string) {
	key := e.cacheKey(src, dst, text)
	e.cacheMu.Lock()
	defer e.cacheMu.Unlock()
	if _, exists := e.cache[key]; !exists {
		e.cacheOrder = append(e.cacheOrder, key)
	}
	e.cache[key] = translated
	for len(e.cacheOrder) > maxCacheEntries {
		oldest := e.cacheOrder[0]
		e.cacheOrder = e.cacheOrder[1:]
		delete(e.cache, oldest)
	}
}
