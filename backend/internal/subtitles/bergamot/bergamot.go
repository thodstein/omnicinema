// Package bergamot embeds the open-source Bergamot/Marian machine translation
// engine (browsermt/bergamot-translator compiled to WebAssembly) via the pure Go
// gobergamot wrapper and wazero. No CGO, no Python, no external translation
// service is required.
package bergamot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	gobergamot "github.com/KSpaceer/gobergamot"

	"github.com/thodstein/omnicinema/backend/internal/subtitles"
)

//go:embed models/enru/*
var embeddedModels embed.FS

const (
	embeddedModelFile = "models/enru/model.enru.intgemm.alphas.bin"
	embeddedLexFile   = "models/enru/lex.50.50.enru.s2t.bin"
	embeddedVocabFile = "models/enru/vocab.enru.spm"
	maxModelBytes     = 200 << 20
)

// ErrModelUnavailable is returned when no model exists for a language pair and
// it cannot be downloaded.
var ErrModelUnavailable = errors.New("модель перевода для языковой пары недоступна")

// ModelSpec declares a downloadable Marian/Bergamot model for a language pair.
type ModelSpec struct {
	From        string `json:"from"`
	To          string `json:"to"`
	ModelURL    string `json:"model_url"`
	LexURL      string `json:"lex_url"`
	VocabURL    string `json:"vocab_url"`
	ModelSHA256 string `json:"model_sha256"`
	LexSHA256   string `json:"lex_sha256"`
	VocabSHA256 string `json:"vocab_sha256"`
	ModelFile   string `json:"model_file,omitempty"`
	LexFile     string `json:"lex_file,omitempty"`
	VocabFile   string `json:"vocab_file,omitempty"`
}

// Options configures the translation engine.
type Options struct {
	Models        []ModelSpec
	ModelDir      string
	HTTPClient    *http.Client
	AllowDownload bool
	PoolSize      int
}

type modelPair struct {
	model []byte
	lex   []byte
	vocab []byte
}

type pairKey struct {
	from string
	to   string
}

type pairPool struct {
	pool *gobergamot.Pool
}

// Engine is a lazy, concurrency-safe helper around gobergamot pools with an
// in-memory translation cache.
type Engine struct {
	opts Options

	mu    sync.Mutex
	pools map[pairKey]*pairPool
	specs map[pairKey]ModelSpec

	cacheMu    sync.RWMutex
	cache      map[string]string
	cacheOrder []string
	cacheLimit int

	closed bool
}

// New creates a Bergamot engine. Models for en->ru are embedded in the binary,
// so no network access is required for the primary scenario.
func New(opts Options) *Engine {
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{Timeout: 60 * time.Second}
	}
	if opts.PoolSize <= 0 {
		opts.PoolSize = 2
	}
	specs := make(map[pairKey]ModelSpec, len(opts.Models))
	for _, spec := range opts.Models {
		from := subtitles.NormalizeLanguage(spec.From)
		to := subtitles.NormalizeLanguage(spec.To)
		if from == "" || to == "" || from == to {
			continue
		}
		specs[pairKey{from: from, to: to}] = spec
	}
	return &Engine{
		opts:       opts,
		pools:      make(map[pairKey]*pairPool),
		specs:      specs,
		cache:      make(map[string]string),
		cacheLimit: 4000,
	}
}

// Translate translates text from sourceLang to targetLang.
func (e *Engine) Translate(ctx context.Context, text, sourceLang, targetLang string) (string, error) {
	src := subtitles.NormalizeLanguage(sourceLang)
	dst := subtitles.NormalizeLanguage(targetLang)
	if src == "" {
		src = "en"
	}
	if dst == "" {
		dst = "ru"
	}
	if strings.TrimSpace(text) == "" {
		return text, nil
	}
	if src == dst {
		return text, nil
	}
	leading := text[:len(text)-len(strings.TrimLeft(text, " \t\r\n"))]
	trailing := text[len(strings.TrimRight(text, " \t\r\n")):]
	core := strings.TrimSpace(text)
	if core == "" {
		return text, nil
	}
	if cached, ok := e.cacheGet(src, dst, core); ok {
		return leading + cached + trailing, nil
	}
	pair, err := e.pair(ctx, src, dst)
	if err != nil {
		return "", err
	}
	out, err := pair.pool.Translate(ctx, gobergamot.TranslationRequest{Text: core})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "", fmt.Errorf("Bergamot: перевод прерван: %w", err)
		}
		return "", fmt.Errorf("Bergamot: ошибка перевода: %w", err)
	}
	out = strings.TrimSpace(out)
	if out == "" {
		return "", errors.New("Bergamot: пустой результат перевода")
	}
	e.cachePut(src, dst, core, out)
	return leading + out + trailing, nil
}

// TranslateBatch implements subtitles.BatchTranslator. Duplicate segments are
// deduplicated within a batch.
func (e *Engine) TranslateBatch(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error) {
	out := make([]string, len(texts))
	seen := make(map[string]int, len(texts))
	uniq := make([]string, 0, len(texts))
	uniqIdx := make([]int, len(texts))
	for i, text := range texts {
		if pos, ok := seen[text]; ok {
			uniqIdx[i] = pos
			continue
		}
		seen[text] = len(uniq)
		uniqIdx[i] = len(uniq)
		uniq = append(uniq, text)
	}
	translated := make([]string, len(uniq))
	for i, text := range uniq {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		res, err := e.Translate(ctx, text, sourceLang, targetLang)
		if err != nil {
			return nil, err
		}
		translated[i] = res
	}
	for i := range texts {
		out[i] = translated[uniqIdx[i]]
	}
	return out, nil
}

// Close releases all WASM translator pools.
func (e *Engine) Close(ctx context.Context) error {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil
	}
	e.closed = true
	pools := e.pools
	e.pools = nil
	e.mu.Unlock()
	var firstErr error
	for _, p := range pools {
		if err := p.pool.Close(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (e *Engine) pair(ctx context.Context, src, dst string) (*pairPool, error) {
	key := pairKey{from: src, to: dst}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, errors.New("Bergamot: движок уже остановлен")
	}
	if p, ok := e.pools[key]; ok {
		return p, nil
	}
	files, err := e.loadModel(ctx, src, dst)
	if err != nil {
		return nil, err
	}
	pool, err := gobergamot.NewPool(ctx, gobergamot.PoolConfig{
		Config: gobergamot.Config{
			FilesBundle: gobergamot.FilesBundle{
				Model:            bytes.NewReader(files.model),
				LexicalShortlist: bytes.NewReader(files.lex),
				Vocabulary:       bytes.NewReader(files.vocab),
			},
			WASMUseContext: true,
		},
		PoolSize: uint(e.opts.PoolSize),
	})
	if err != nil {
		return nil, fmt.Errorf("Bergamot: инициализация движка: %w", err)
	}
	p := &pairPool{pool: pool}
	e.pools[key] = p
	return p, nil
}

func (e *Engine) loadModel(ctx context.Context, src, dst string) (*modelPair, error) {
	key := pairKey{from: src, to: dst}
	if spec, ok := e.specs[key]; ok {
		allURLEmpty := strings.TrimSpace(spec.ModelURL) == "" && strings.TrimSpace(spec.LexURL) == "" &&
			strings.TrimSpace(spec.VocabURL) == "" && strings.TrimSpace(spec.ModelFile) == "" &&
			strings.TrimSpace(spec.LexFile) == "" && strings.TrimSpace(spec.VocabFile) == ""
		if !allURLEmpty || !(src == "en" && dst == "ru") {
			return e.loadSpecModel(ctx, src, dst, spec)
		}
	}
	if src == "en" && dst == "ru" {
		model, err := embeddedModels.ReadFile(embeddedModelFile)
		if err != nil {
			return nil, fmt.Errorf("Bergamot: встроенная модель: %w", err)
		}
		lex, err := embeddedModels.ReadFile(embeddedLexFile)
		if err != nil {
			return nil, fmt.Errorf("Bergamot: встроенная модель: %w", err)
		}
		vocab, err := embeddedModels.ReadFile(embeddedVocabFile)
		if err != nil {
			return nil, fmt.Errorf("Bergamot: встроенная модель: %w", err)
		}
		return &modelPair{model: model, lex: lex, vocab: vocab}, nil
	}
	return nil, fmt.Errorf("%w: %s->%s", ErrModelUnavailable, src, dst)
}

func (e *Engine) loadSpecModel(ctx context.Context, src, dst string, spec ModelSpec) (*modelPair, error) {
	dir := filepath.Join(e.opts.ModelDir, src+dst)
	modelPath := firstNonEmpty(spec.ModelFile, filepath.Join(dir, filepath.Base(defaultString(spec.ModelURL, "model.bin"))))
	lexPath := firstNonEmpty(spec.LexFile, filepath.Join(dir, filepath.Base(defaultString(spec.LexURL, "lex.bin"))))
	vocabPath := firstNonEmpty(spec.VocabFile, filepath.Join(dir, filepath.Base(defaultString(spec.VocabURL, "vocab.spm"))))
	if e.opts.ModelDir == "" && (spec.ModelFile == "" || spec.LexFile == "" || spec.VocabFile == "") {
		return nil, fmt.Errorf("%w: %s->%s (не задан каталог моделей)", ErrModelUnavailable, src, dst)
	}
	model, err := e.loadFile(ctx, modelPath, spec.ModelURL, spec.ModelSHA256)
	if err != nil {
		return nil, err
	}
	lex, err := e.loadFile(ctx, lexPath, spec.LexURL, spec.LexSHA256)
	if err != nil {
		return nil, err
	}
	vocab, err := e.loadFile(ctx, vocabPath, spec.VocabURL, spec.VocabSHA256)
	if err != nil {
		return nil, err
	}
	return &modelPair{model: model, lex: lex, vocab: vocab}, nil
}

func (e *Engine) loadFile(ctx context.Context, path, rawURL, wantSHA string) ([]byte, error) {
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			if err := verifySHA256(data, wantSHA); err != nil {
				return nil, err
			}
			return data, nil
		}
	}
	if !e.opts.AllowDownload || strings.TrimSpace(rawURL) == "" {
		return nil, fmt.Errorf("%w: файл %q отсутствует", ErrModelUnavailable, filepath.Base(path))
	}
	if err := validateDownloadURL(rawURL); err != nil {
		return nil, fmt.Errorf("Bergamot: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("Bergamot: запрос модели: %w", err)
	}
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := e.opts.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Bergamot: загрузка модели: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Bergamot: загрузка модели: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxModelBytes+1))
	if err != nil {
		return nil, fmt.Errorf("Bergamot: чтение модели: %w", err)
	}
	if len(data) > maxModelBytes {
		return nil, errors.New("Bergamot: файл модели слишком большой")
	}
	if err := verifySHA256(data, wantSHA); err != nil {
		return nil, err
	}
	if path != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("Bergamot: каталог модели: %w", err)
		}
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, data, 0o644); err != nil {
			return nil, fmt.Errorf("Bergamot: сохранение модели: %w", err)
		}
		if err := os.Rename(tmp, path); err != nil {
			_ = os.Remove(tmp)
			return nil, fmt.Errorf("Bergamot: сохранение модели: %w", err)
		}
	}
	return data, nil
}

func verifySHA256(data []byte, want string) error {
	want = strings.ToLower(strings.TrimSpace(want))
	if want == "" {
		return nil
	}
	sum := sha256.Sum256(data)
	got := hex.EncodeToString(sum[:])
	if got != want {
		return fmt.Errorf("Bergamot: SHA-256 модели не совпадает (ожидалось %s, получено %s)", want, got)
	}
	return nil
}

func validateDownloadURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return errors.New("некорректный URL загрузки модели")
	}
	return nil
}

func (e *Engine) cacheKey(src, dst, text string) string {
	return src + "|" + dst + "|" + text
}

func (e *Engine) cacheGet(src, dst, text string) (string, bool) {
	e.cacheMu.RLock()
	defer e.cacheMu.RUnlock()
	v, ok := e.cache[e.cacheKey(src, dst, text)]
	return v, ok
}

func (e *Engine) cachePut(src, dst, text, translated string) {
	key := e.cacheKey(src, dst, text)
	e.cacheMu.Lock()
	defer e.cacheMu.Unlock()
	if _, exists := e.cache[key]; exists {
		e.cache[key] = translated
		return
	}
	e.cache[key] = translated
	e.cacheOrder = append(e.cacheOrder, key)
	if len(e.cacheOrder) > e.cacheLimit {
		evict := e.cacheOrder[0]
		e.cacheOrder = e.cacheOrder[1:]
		delete(e.cache, evict)
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}
