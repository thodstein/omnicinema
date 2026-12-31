// Package localization orchestrates Russian localization of foreign content:
// subtitle search/download, offline Bergamot translation, Piper voice synthesis
// and asynchronous job storage with artifact serving.
package localization

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/subtitles"
	"github.com/thodstein/omnicinema/backend/internal/tts"
)

var (
	// ErrDisabled is returned when RU localization is disabled in the manifest.
	ErrDisabled = errors.New("RU-локализация отключена в манифесте")
	// ErrInvalidRequest marks client-side validation errors.
	ErrInvalidRequest = errors.New("некорректный запрос локализации")
	// ErrNotFound marks missing jobs/files.
	ErrNotFound = errors.New("не найдено")
)

const (
	DefaultTargetLanguage = "ru"
	DefaultSourceLanguage = "en"
	DefaultMaxCues        = 3000
	DefaultMaxSubtitle    = 1 << 20
	// MaxTextTranslateBytes bounds plain-text subtitle translation requests
	// (format empty/text/txt); subtitle documents keep MaxSubtitleBytes.
	MaxTextTranslateBytes = 16 << 10
	DefaultMaxJobs        = 2
	DefaultJobTTL         = 24 * time.Hour
	defaultSpeed          = 1.0
	maxJobDurationSeconds = 4 * 3600
	maxJobTimeout         = 4 * time.Hour
)

// Components are runtime engine/provider settings derived from the manifest.
type Components struct {
	Enabled             bool
	TargetLanguage      string
	SourceLanguage      string
	Providers           []subtitles.Provider
	Translator          subtitles.Translator
	Synthesizer         tts.Synthesizer
	DefaultVoice        string
	Voices              []string
	MaxCues             int
	MaxSubtitleBytes    int64
	MaxJobs             int
	JobTTL              time.Duration
	YTSBaseURL          string
	TTSWorkers          int
	TTSConcurrency      int
	MaxClipSeconds      int
	MaxAudioBytes       int64
	TranslationEngine   string
	TranslationFallback bool
}

// Options configures the localization service.
type Options struct {
	Dir               string
	ClientFor         func(rawURL string) *http.Client
	AllowPrivateHosts bool
	Logger            *zap.Logger
	Now               func() time.Time
	Components        Components
}

// Service owns localization jobs and artifacts.
type Service struct {
	dir          string
	clientFor    func(rawURL string) *http.Client
	allowPrivate bool
	logger       *zap.Logger
	now          func() time.Time

	ctx    context.Context
	cancel context.CancelFunc

	mu       sync.RWMutex
	comp     Components
	retired  []any
	shutting bool

	jobsMu sync.Mutex
	jobs   map[string]*Job
	jobsWG sync.WaitGroup
	sem    chan struct{}

	updateMu sync.Mutex
}

// NewService creates the localization service and its storage directories.
func NewService(opts Options) (*Service, error) {
	dir := strings.TrimSpace(opts.Dir)
	if dir == "" {
		dir = "data/localization"
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("локализация: каталог данных: %w", err)
	}
	for _, sub := range []string{"jobs", "cache"} {
		if err := os.MkdirAll(filepath.Join(abs, sub), 0o755); err != nil {
			return nil, fmt.Errorf("локализация: создание каталога %s: %w", sub, err)
		}
	}
	if opts.Logger == nil {
		opts.Logger = zap.NewNop()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	clientFor := opts.ClientFor
	if clientFor == nil {
		clientFor = func(string) *http.Client {
			return &http.Client{Timeout: 45 * time.Second}
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	maxJobs := opts.Components.MaxJobs
	if maxJobs <= 0 {
		maxJobs = DefaultMaxJobs
	}
	if maxJobs > 8 {
		maxJobs = 8
	}
	return &Service{
		dir:          abs,
		clientFor:    clientFor,
		allowPrivate: opts.AllowPrivateHosts,
		logger:       opts.Logger,
		now:          opts.Now,
		ctx:          ctx,
		cancel:       cancel,
		comp:         normalizeComponents(opts.Components),
		jobs:         make(map[string]*Job),
		sem:          make(chan struct{}, maxJobs),
	}, nil
}

func normalizeComponents(c Components) Components {
	c.TargetLanguage = subtitles.NormalizeLanguage(c.TargetLanguage)
	if c.TargetLanguage == "" {
		c.TargetLanguage = DefaultTargetLanguage
	}
	c.SourceLanguage = subtitles.NormalizeLanguage(c.SourceLanguage)
	if c.SourceLanguage == "" {
		c.SourceLanguage = DefaultSourceLanguage
	}
	if c.MaxCues <= 0 {
		c.MaxCues = DefaultMaxCues
	}
	if c.MaxSubtitleBytes <= 0 {
		c.MaxSubtitleBytes = DefaultMaxSubtitle
	}
	if c.MaxJobs <= 0 {
		c.MaxJobs = DefaultMaxJobs
	}
	if c.JobTTL <= 0 {
		c.JobTTL = DefaultJobTTL
	}
	if c.DefaultVoice == "" {
		c.DefaultVoice = "ru-irinia-medium"
	}
	if c.TTSWorkers <= 0 {
		c.TTSWorkers = 2
	} else if c.TTSWorkers > 4 {
		c.TTSWorkers = 4
	}
	if c.TTSConcurrency <= 0 {
		c.TTSConcurrency = 2
	} else if c.TTSConcurrency > 8 {
		c.TTSConcurrency = 8
	}
	if c.MaxClipSeconds <= 0 {
		c.MaxClipSeconds = 30
	} else if c.MaxClipSeconds > 120 {
		c.MaxClipSeconds = 120
	}
	if c.MaxAudioBytes <= 0 {
		c.MaxAudioBytes = 256 << 20
	} else if c.MaxAudioBytes > 2<<30 {
		c.MaxAudioBytes = 2 << 30
	}
	c.TranslationEngine = strings.ToLower(strings.TrimSpace(c.TranslationEngine))
	if c.TranslationEngine == "" {
		if c.Translator != nil {
			c.TranslationEngine = "bergamot"
		} else {
			c.TranslationEngine = "unavailable"
		}
	}
	return c
}

// sameEngine reports whether two engine objects reference the same value.
func sameEngine(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	if va.Type() != vb.Type() {
		return false
	}
	if !va.Comparable() {
		return false
	}
	return va.Interface() == vb.Interface()
}

func containsEngine(list []any, target any) bool {
	for _, item := range list {
		if sameEngine(item, target) {
			return true
		}
	}
	return false
}

// SetComponents swaps manifest-derived runtime settings (hot reload).
func (s *Service) SetComponents(c Components) {
	c = normalizeComponents(c)
	var oldTranslator any
	var oldSynth any
	s.mu.Lock()
	if !sameEngine(s.comp.Translator, c.Translator) && s.comp.Translator != nil {
		oldTranslator = s.comp.Translator
	}
	if !sameEngine(s.comp.Synthesizer, c.Synthesizer) && s.comp.Synthesizer != nil {
		oldSynth = s.comp.Synthesizer
	}
	s.comp = c
	if oldTranslator != nil && !containsEngine(s.retired, oldTranslator) {
		s.retired = append(s.retired, oldTranslator)
	}
	if oldSynth != nil && !containsEngine(s.retired, oldSynth) {
		s.retired = append(s.retired, oldSynth)
	}
	s.mu.Unlock()
}

// Close cancels in-flight jobs and closes translation/TTS engines.
func (s *Service) Close(ctx context.Context) {
	s.mu.Lock()
	s.shutting = true
	comp := s.comp
	retired := s.retired
	s.retired = nil
	s.comp.Translator = nil
	s.comp.Synthesizer = nil
	s.mu.Unlock()
	s.cancel()
	// Wait for in-flight job goroutines to stop persisting artifacts before
	// Closing engines and returning (otherwise directories can still be written
	// while callers clean up after Close).
	waitDone := make(chan struct{})
	go func() {
		s.jobsWG.Wait()
		close(waitDone)
	}()
	select {
	case <-waitDone:
	case <-ctx.Done():
	}
	if closer, ok := comp.Translator.(interface{ Close(context.Context) error }); ok && closer != nil {
		_ = closer.Close(ctx)
	}
	if closer, ok := comp.Synthesizer.(interface{ Close() error }); ok && closer != nil {
		_ = closer.Close()
	}
	for _, obj := range retired {
		if closer, ok := obj.(interface{ Close(context.Context) error }); ok {
			_ = closer.Close(ctx)
		} else if closer, ok := obj.(interface{ Close() error }); ok {
			_ = closer.Close()
		}
	}
}

// Enabled reports whether RU localization is enabled in the manifest.
func (s *Service) Enabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.comp.Enabled
}

func (s *Service) components() Components {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c := s.comp
	c.Providers = append([]subtitles.Provider(nil), c.Providers...)
	c.Voices = append([]string(nil), c.Voices...)
	return c
}

// Voices returns configured voice IDs and the default voice.
func (s *Service) Voices() ([]string, string) {
	c := s.components()
	return c.Voices, c.DefaultVoice
}

// Info describes localization capabilities for clients.
type Info struct {
	Enabled             bool     `json:"enabled"`
	TargetLanguage      string   `json:"target_language"`
	DefaultVoice        string   `json:"default_voice,omitempty"`
	Voices              []string `json:"voices"`
	Modes               []string `json:"modes"`
	MaxCues             int      `json:"max_cues"`
	MaxSubtitleBytes    int64    `json:"max_subtitle_bytes"`
	VoiceStreaming      bool     `json:"voice_streaming"`
	VoiceManifestFormat string   `json:"voice_manifest_format"`
	TranslationEngine   string   `json:"translation_engine"`
	TranslationFallback bool     `json:"translation_fallback,omitempty"`
}

// Info returns current localization capabilities.
func (s *Service) Info() Info {
	c := s.components()
	voices := append([]string(nil), c.Voices...)
	if len(voices) == 0 && c.DefaultVoice != "" {
		voices = []string{c.DefaultVoice}
	}
	return Info{
		Enabled:             c.Enabled,
		TargetLanguage:      c.TargetLanguage,
		DefaultVoice:        c.DefaultVoice,
		Voices:              voices,
		Modes:               []string{ModeSubtitles, ModeVoice, ModeBoth},
		MaxCues:             c.MaxCues,
		MaxSubtitleBytes:    c.MaxSubtitleBytes,
		VoiceStreaming:      true,
		VoiceManifestFormat: VoiceManifestFormatV1,
		TranslationEngine:   c.TranslationEngine,
		TranslationFallback: c.TranslationFallback,
	}
}

// TargetLanguage returns the configured target language.
func (s *Service) TargetLanguage() string {
	return s.components().TargetLanguage
}

// SearchSubtitles queries all configured subtitle providers in parallel.
func (s *Service) SearchSubtitles(ctx context.Context, q subtitles.Query) ([]subtitles.Candidate, error) {
	comp := s.components()
	if !comp.Enabled {
		return nil, ErrDisabled
	}
	q.IMDBID = strings.TrimSpace(strings.ToLower(q.IMDBID))
	q.Title = strings.TrimSpace(q.Title)
	if q.IMDBID == "" && q.Title != "" {
		imdb, err := lookupIMDBViaYTS(ctx, s.clientFor, comp.YTSBaseURL, q.Title, q.Year)
		if err != nil {
			return nil, invalid("не удалось определить imdb_id по названию %q: %v", q.Title, err)
		}
		q.IMDBID = imdb
	}
	if q.IMDBID == "" {
		return nil, invalid("укажите imdb_id или название (title)")
	}
	if (q.Season > 0 || q.Episode > 0) && (q.Season <= 0 || q.Episode <= 0) {
		return nil, invalid("для сериала нужны оба параметра season и episode")
	}
	if len(comp.Providers) == 0 {
		return nil, errors.New("источники субтитров не настроены")
	}
	return s.searchProviders(ctx, comp, q)
}

// Translate synchronously translates plain text or a subtitle document.
func (s *Service) Translate(ctx context.Context, format, content, sourceLang, targetLang string) (string, string, error) {
	comp := s.components()
	if !comp.Enabled {
		return "", "", ErrDisabled
	}
	if strings.TrimSpace(content) == "" {
		return "", "", invalid("пустой текст для перевода")
	}
	format = strings.ToLower(strings.TrimSpace(format))
	plainText := format == "" || format == "text" || format == "txt"
	if plainText {
		if int64(len(content)) > MaxTextTranslateBytes {
			return "", "", invalid("текст для перевода больше лимита %d байт", MaxTextTranslateBytes)
		}
	} else if int64(len(content)) > comp.MaxSubtitleBytes {
		return "", "", invalid("текст больше лимита %d байт", comp.MaxSubtitleBytes)
	}
	if comp.Translator == nil {
		return "", "", errors.New("переводчик недоступен")
	}
	target := subtitles.NormalizeLanguage(targetLang)
	if target == "" {
		target = comp.TargetLanguage
	}
	if target != comp.TargetLanguage {
		return "", "", invalid("поддерживается только целевой язык %q", comp.TargetLanguage)
	}
	src := subtitles.NormalizeLanguage(sourceLang)
	if src == "" {
		src = detectLanguage(content)
	}
	if src == "" {
		src = comp.SourceLanguage
	}
	if plainText {
		out, err := comp.Translator.Translate(ctx, content, src, target)
		if err != nil {
			return "", "", err
		}
		return "text", out, nil
	}
	subFormat := subtitles.Format(format)
	switch subFormat {
	case subtitles.FormatSRT, subtitles.FormatVTT, subtitles.FormatASS:
	default:
		return "", "", invalid("неизвестный формат субтитров %q", format)
	}
	doc, err := subtitles.Parse(subFormat, []byte(content), "")
	if err != nil {
		return "", "", invalid("%v", err)
	}
	if len(doc.Cues) > comp.MaxCues {
		return "", "", invalid("слишком много реплик: %d (лимит %d)", len(doc.Cues), comp.MaxCues)
	}
	outDoc, err := subtitles.TranslateDocument(ctx, doc, comp.Translator, src, target, nil)
	if err != nil {
		return "", "", err
	}
	return string(outDoc.Format), string(outDoc.Render()), nil
}

// --- job storage helpers ---

func (s *Service) jobsDir() string  { return filepath.Join(s.dir, "jobs") }
func (s *Service) cacheDir() string { return filepath.Join(s.dir, "cache") }

func (s *Service) jobDir(id string) string {
	return filepath.Join(s.jobsDir(), id)
}

func (s *Service) newJobID() (string, error) {
	var buf [8]byte
	for i := 0; i < 4; i++ {
		if _, err := rand.Read(buf[:]); err != nil {
			return "", err
		}
		id := hex.EncodeToString(buf[:])
		s.jobsMu.Lock()
		_, exists := s.jobs[id]
		s.jobsMu.Unlock()
		if exists {
			continue
		}
		if _, err := os.Stat(s.jobDir(id)); err == nil {
			continue
		}
		return id, nil
	}
	return "", errors.New("не удалось сгенерировать идентификатор задания")
}

func cloneJob(j *Job) *Job {
	if j == nil {
		return nil
	}
	copied := *j
	if j.Result != nil {
		res := *j.Result
		if j.Result.SelectedSubtitle != nil {
			sel := *j.Result.SelectedSubtitle
			res.SelectedSubtitle = &sel
		}
		copied.Result = &res
	}
	return &copied
}

func (s *Service) saveJob(j *Job) {
	data, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return
	}
	dir := s.jobDir(j.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	path := filepath.Join(dir, "job.json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

func (s *Service) loadJobFromDisk(id string) (*Job, bool) {
	data, err := os.ReadFile(filepath.Join(s.jobDir(id), "job.json"))
	if err != nil {
		return nil, false
	}
	var job Job
	if err := json.Unmarshal(data, &job); err != nil || job.ID != id {
		return nil, false
	}
	return &job, true
}

func (s *Service) updateJob(id string, fn func(j *Job)) *Job {
	s.jobsMu.Lock()
	defer s.jobsMu.Unlock()
	job := s.jobs[id]
	if job == nil {
		return nil
	}
	fn(job)
	job.UpdatedAt = s.now()
	return cloneJob(job)
}

func (s *Service) persistJob(id string) {
	s.jobsMu.Lock()
	job := s.jobs[id]
	var copied *Job
	if job != nil {
		copied = cloneJob(job)
	}
	s.jobsMu.Unlock()
	if copied != nil {
		s.saveJob(copied)
	}
}

// updateAndPersistJob mutates a job and writes job.json while holding the jobs
// lock, so terminal states (done/error) are never visible to GetJob callers
// before they are persisted on disk.
func (s *Service) updateAndPersistJob(id string, fn func(j *Job)) *Job {
	s.jobsMu.Lock()
	job := s.jobs[id]
	if job == nil {
		s.jobsMu.Unlock()
		return nil
	}
	fn(job)
	job.UpdatedAt = s.now()
	copied := cloneJob(job)
	s.saveJob(copied)
	s.jobsMu.Unlock()
	return copied
}

func fileURL(jobID, name string) string {
	return "/api/v1/localization/files/" + jobID + "/" + name
}

func writeJobFile(jobID, name string, data []byte, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, name)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
