package localization

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"golang.org/x/sync/errgroup"

	"github.com/thodstein/omnicinema/backend/internal/subtitles"
	"github.com/thodstein/omnicinema/backend/internal/tts"
)

// Job modes.
const (
	ModeSubtitles = "subtitles"
	ModeVoice     = "voice"
	ModeBoth      = "both"
)

// Job statuses.
const (
	StatusQueued       = "queued"
	StatusSearching    = "searching"
	StatusDownloading  = "downloading"
	StatusTranslating  = "translating"
	StatusSynthesizing = "synthesizing"
	StatusDone         = "done"
	StatusError        = "error"
)

// JobRequest is the body of POST /api/v1/localization/jobs.
type JobRequest struct {
	IMDBID          string  `json:"imdb_id,omitempty"`
	Title           string  `json:"title,omitempty"`
	Year            int     `json:"year,omitempty"`
	Season          int     `json:"season,omitempty"`
	Episode         int     `json:"episode,omitempty"`
	SubtitleURL     string  `json:"subtitle_url,omitempty"`
	SubtitleText    string  `json:"subtitle_text,omitempty"`
	SubtitleFormat  string  `json:"subtitle_format,omitempty"`
	SourceLanguage  string  `json:"source_language,omitempty"`
	TargetLanguage  string  `json:"target_language,omitempty"`
	Mode            string  `json:"mode,omitempty"`
	Voice           string  `json:"voice,omitempty"`
	Speed           float64 `json:"speed,omitempty"`
	DurationSeconds float64 `json:"duration_seconds,omitempty"`
}

// JobResult describes produced artifacts.
type JobResult struct {
	Mode             string               `json:"mode"`
	TargetLanguage   string               `json:"target_language"`
	SourceLanguage   string               `json:"source_language"`
	SubtitleFormat   string               `json:"subtitle_format,omitempty"`
	SubtitleURL      string               `json:"subtitle_url,omitempty"`
	AudioURL         string               `json:"audio_url,omitempty"`
	AudioFormat      string               `json:"audio_format,omitempty"`
	Voice            string               `json:"voice,omitempty"`
	Speed            float64              `json:"speed,omitempty"`
	Cues             int                  `json:"cues"`
	DurationSeconds  float64              `json:"duration_seconds,omitempty"`
	Translated       bool                 `json:"translated"`
	Degraded         bool                 `json:"degraded,omitempty"`
	DegradedReason   string               `json:"degraded_reason,omitempty"`
	SelectedSubtitle *subtitles.Candidate `json:"selected_subtitle,omitempty"`
}

// Job is the persisted localization job state.
type Job struct {
	ID        string     `json:"id"`
	Status    string     `json:"status"`
	Progress  int        `json:"progress"`
	Stage     string     `json:"stage"`
	Error     string     `json:"error,omitempty"`
	Request   JobRequest `json:"request"`
	Result    *JobResult `json:"result,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

var (
	imdbRe     = regexp.MustCompile(`^tt\d{5,12}$`)
	jobIDRe    = regexp.MustCompile(`^[a-f0-9]{16}$`)
	langCodeRe = regexp.MustCompile(`^[a-z]{2,3}$`)
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidRequest, fmt.Sprintf(format, args...))
}

// CreateJob validates a job request, persists it and starts async processing.
func (s *Service) CreateJob(req JobRequest) (*Job, error) {
	s.mu.RLock()
	shutting := s.shutting
	comp := s.comp
	s.mu.RUnlock()
	if !comp.Enabled {
		return nil, ErrDisabled
	}
	if shutting {
		return nil, errors.New("сервис локализации останавливается")
	}
	normalized, err := s.validateRequest(req, comp)
	if err != nil {
		return nil, err
	}
	id, err := s.newJobID()
	if err != nil {
		return nil, err
	}
	now := s.now()
	job := &Job{
		ID:        id,
		Status:    StatusQueued,
		Progress:  0,
		Stage:     "В очереди",
		Request:   normalized,
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.jobsMu.Lock()
	s.jobs[id] = job
	s.jobsMu.Unlock()
	s.saveJob(cloneJob(job))
	go s.executeJob(id, normalized, comp)
	return cloneJob(job), nil
}

func (s *Service) validateRequest(req JobRequest, comp Components) (JobRequest, error) {
	req.IMDBID = strings.ToLower(strings.TrimSpace(req.IMDBID))
	req.Title = strings.TrimSpace(req.Title)
	req.SubtitleURL = strings.TrimSpace(req.SubtitleURL)
	req.SubtitleFormat = strings.ToLower(strings.TrimSpace(req.SubtitleFormat))
	req.SourceLanguage = subtitles.NormalizeLanguage(req.SourceLanguage)
	req.TargetLanguage = subtitles.NormalizeLanguage(req.TargetLanguage)
	req.Mode = strings.ToLower(strings.TrimSpace(req.Mode))
	req.Voice = strings.TrimSpace(req.Voice)
	if req.Mode == "" {
		req.Mode = ModeSubtitles
	}
	switch req.Mode {
	case ModeSubtitles, ModeVoice, ModeBoth:
	default:
		return req, invalid("mode должен быть subtitles, voice или both (получено %q)", req.Mode)
	}
	if len([]rune(req.Title)) > 300 {
		return req, invalid("слишком длинное название")
	}
	if req.IMDBID != "" && !imdbRe.MatchString(req.IMDBID) {
		return req, invalid("некорректный imdb_id")
	}
	if req.Year != 0 && (req.Year < 1800 || req.Year > 2200) {
		return req, invalid("некорректный год")
	}
	if req.Season < 0 || req.Season > 1000 || req.Episode < 0 || req.Episode > 10000 {
		return req, invalid("некорректный номер сезона или серии")
	}
	if (req.Season > 0) != (req.Episode > 0) {
		return req, invalid("для сериала нужны оба параметра season и episode")
	}
	if req.TargetLanguage != "" && req.TargetLanguage != comp.TargetLanguage {
		return req, invalid("поддерживается только целевой язык %q", comp.TargetLanguage)
	}
	req.TargetLanguage = comp.TargetLanguage
	if req.SourceLanguage != "" && !langCodeRe.MatchString(req.SourceLanguage) {
		return req, invalid("некорректный код исходного языка")
	}
	if req.SubtitleFormat != "" {
		switch req.SubtitleFormat {
		case "srt", "vtt", "ass":
		case "ssa":
			req.SubtitleFormat = "ass"
		case "text", "txt":
			return req, invalid("subtitle_format для субтитров: srt, vtt или ass")
		default:
			return req, invalid("неизвестный subtitle_format %q", req.SubtitleFormat)
		}
	}
	if req.SubtitleText != "" && req.SubtitleURL != "" {
		return req, invalid("укажите либо subtitle_text, либо subtitle_url")
	}
	if req.SubtitleText != "" && int64(len(req.SubtitleText)) > comp.MaxSubtitleBytes {
		return req, invalid("субтитры больше лимита %d байт", comp.MaxSubtitleBytes)
	}
	if req.SubtitleURL != "" {
		if len(req.SubtitleURL) > 500 {
			return req, invalid("слишком длинный subtitle_url")
		}
		if err := subtitles.ValidateRemoteURL(req.SubtitleURL, s.allowPrivate); err != nil {
			return req, invalid("subtitle_url: %v", err)
		}
	}
	if req.SubtitleText == "" && req.SubtitleURL == "" && req.IMDBID == "" && req.Title == "" {
		return req, invalid("нужен imdb_id/title или subtitle_url/subtitle_text")
	}
	if req.Mode == ModeVoice || req.Mode == ModeBoth {
		if req.Voice == "" {
			req.Voice = comp.DefaultVoice
		}
		if len(req.Voice) > 100 {
			return req, invalid("слишком длинное имя голоса")
		}
		if len(comp.Voices) > 0 && !containsString(comp.Voices, req.Voice) {
			return req, invalid("неизвестный голос %q (доступны: %s)", req.Voice, strings.Join(comp.Voices, ", "))
		}
		if req.Voice != comp.DefaultVoice && len(comp.Voices) == 0 && req.Voice != "" {
			return req, invalid("неизвестный голос %q", req.Voice)
		}
	}
	if req.Speed == 0 {
		req.Speed = defaultSpeed
	}
	if req.Speed < 0.5 || req.Speed > 2.0 {
		return req, invalid("speed должен быть в диапазоне 0.5..2.0")
	}
	if req.DurationSeconds < 0 || req.DurationSeconds > maxJobDurationSeconds {
		return req, invalid("duration_seconds должен быть в диапазоне 0..%d", maxJobDurationSeconds)
	}
	return req, nil
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func (s *Service) setJobError(jobID, message string) {
	s.updateJob(jobID, func(j *Job) {
		j.Status = StatusError
		j.Stage = "Ошибка"
		j.Error = message
	})
	s.persistJob(jobID)
}

type subtitleInput struct {
	raw       []byte
	filename  string
	encoding  string
	language  string
	candidate *subtitles.Candidate
}

func (s *Service) executeJob(jobID string, req JobRequest, comp Components) {
	// Concurrency limit (bounded queue).
	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-s.ctx.Done():
		s.setJobError(jobID, "сервис локализации остановлен")
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, maxJobTimeout)
	defer cancel()
	fail := func(err error) {
		s.setJobError(jobID, err.Error())
	}

	result := &JobResult{
		Mode:           req.Mode,
		TargetLanguage: comp.TargetLanguage,
		Speed:          req.Speed,
	}

	// 1. Obtain subtitle source.
	var input subtitleInput
	switch {
	case strings.TrimSpace(req.SubtitleText) != "":
		input.raw = []byte(req.SubtitleText)
		input.filename = "manual." + defaultSubtitleExt(req.SubtitleFormat)
		input.language = req.SourceLanguage
		s.updateJob(jobID, func(j *Job) {
			j.Status = StatusTranslating
			j.Stage = "Обработка субтитров"
			j.Progress = 10
		})
	case req.SubtitleURL != "":
		s.updateJob(jobID, func(j *Job) {
			j.Status = StatusDownloading
			j.Stage = "Загрузка субтитров"
			j.Progress = 5
		})
		raw, err := subtitles.DownloadSubtitle(ctx, s.clientFor(req.SubtitleURL), req.SubtitleURL, s.allowPrivate, comp.MaxSubtitleBytes)
		if err != nil {
			fail(fmt.Errorf("не удалось загрузить субтитры: %w", err))
			return
		}
		input.raw = raw
		input.filename = filenameFromURL(req.SubtitleURL)
		input.language = req.SourceLanguage
		s.persistJob(jobID)
	default:
		s.updateJob(jobID, func(j *Job) {
			j.Status = StatusSearching
			j.Stage = "Поиск субтитров"
			j.Progress = 3
		})
		imdb := req.IMDBID
		if imdb == "" {
			resolved, err := lookupIMDBViaYTS(ctx, s.clientFor, comp.YTSBaseURL, req.Title, req.Year)
			if err != nil {
				fail(fmt.Errorf("не удалось определить imdb_id по названию %q: %w", req.Title, err))
				return
			}
			imdb = resolved
		}
		cands, err := s.searchProviders(ctx, comp, subtitles.Query{
			IMDBID: imdb, Title: req.Title, Year: req.Year, Season: req.Season, Episode: req.Episode,
		})
		if err != nil {
			fail(err)
			return
		}
		candidate, ok := subtitles.PickBest(cands, req.SourceLanguage)
		if !ok {
			fail(errors.New("субтитры для этого фильма/серии не найдены"))
			return
		}
		s.updateJob(jobID, func(j *Job) {
			j.Status = StatusDownloading
			j.Stage = "Загрузка субтитров"
			j.Progress = 7
		})
		raw, err := subtitles.DownloadSubtitle(ctx, s.clientFor(candidate.DownloadURL), candidate.DownloadURL, s.allowPrivate, comp.MaxSubtitleBytes)
		if err != nil {
			fail(fmt.Errorf("не удалось скачать выбранные субтитры: %w", err))
			return
		}
		copied := candidate
		input = subtitleInput{
			raw:       raw,
			filename:  candidate.FileName,
			encoding:  candidate.Encoding,
			language:  candidate.Language,
			candidate: &copied,
		}
		result.SelectedSubtitle = &copied
	}

	// 2. Decode and parse.
	decoded := subtitles.DecodeCharset(input.raw, input.encoding)
	if strings.TrimSpace(decoded) == "" {
		fail(errors.New("файл субтитров пуст"))
		return
	}
	if int64(len(decoded)) > comp.MaxSubtitleBytes {
		fail(fmt.Errorf("субтитры больше лимита %d байт", comp.MaxSubtitleBytes))
		return
	}
	format := subtitles.Format(req.SubtitleFormat)
	if format == "" {
		format = subtitles.DetectFormat([]byte(decoded), input.filename)
	}
	doc, err := subtitles.Parse(format, []byte(decoded), input.filename)
	if err != nil {
		fail(fmt.Errorf("не удалось разобрать субтитры: %w", err))
		return
	}
	if len(doc.Cues) > comp.MaxCues {
		fail(fmt.Errorf("слишком много реплик: %d (лимит %d)", len(doc.Cues), comp.MaxCues))
		return
	}
	sourceLang := input.language
	if sourceLang == "" || sourceLang == "und" {
		sourceLang = detectLanguage(decoded)
	}
	if sourceLang == "" || sourceLang == "und" {
		sourceLang = comp.SourceLanguage
	}
	result.SourceLanguage = sourceLang
	result.Cues = len(doc.Cues)

	// 3. Translate (unless already target language or explicitly degraded).
	outDoc := doc
	translated := false
	degraded := false
	degradedReason := ""
	if sourceLang == comp.TargetLanguage {
		translated = false
	} else {
		s.updateJob(jobID, func(j *Job) {
			j.Status = StatusTranslating
			j.Stage = "Перевод субтитров"
			j.Progress = 12
		})
		if comp.Translator == nil {
			if req.Mode == ModeVoice {
				fail(errors.New("переводчик недоступен"))
				return
			}
			degraded = true
			degradedReason = "переводчик недоступен: возвращены оригинальные субтитры"
		} else {
			progressFn := func(done, total int) {
				if total <= 0 {
					return
				}
				pct := 12 + done*48/total
				if pct > 60 {
					pct = 60
				}
				s.updateJob(jobID, func(j *Job) {
					j.Progress = pct
				})
			}
			translatedDoc, err := subtitles.TranslateDocument(ctx, doc, comp.Translator, sourceLang, comp.TargetLanguage, progressFn)
			if err != nil {
				if req.Mode == ModeVoice {
					fail(fmt.Errorf("перевод субтитров: %w", err))
					return
				}
				degraded = true
				degradedReason = "перевод недоступен: " + err.Error()
				outDoc = doc
				translated = false
			} else {
				outDoc = translatedDoc
				translated = true
			}
		}
	}

	// 4. Write subtitle artifact.
	ext := subtitleExt(outDoc.Format)
	langForName := comp.TargetLanguage
	if !translated {
		langForName = sourceLang
	}
	subName := fmt.Sprintf("subs.%s.%s", langForName, ext)
	jobDir := s.jobDir(jobID)
	if err := writeJobFile(jobID, subName, outDoc.Render(), jobDir); err != nil {
		fail(fmt.Errorf("не удалось сохранить субтитры: %w", err))
		return
	}
	result.SubtitleFormat = string(outDoc.Format)
	result.SubtitleURL = fileURL(jobID, subName)
	result.Translated = translated
	result.Degraded = degraded
	result.DegradedReason = degradedReason

	// 5. Optional voice track.
	if req.Mode == ModeVoice || req.Mode == ModeBoth {
		if degraded {
			if req.Mode == ModeVoice {
				fail(errors.New(degradedReason))
				return
			}
			result.Degraded = true
			result.DegradedReason = appendReason(result.DegradedReason, "озвучка недоступна без перевода")
		} else if comp.Synthesizer == nil {
			if req.Mode == ModeVoice {
				fail(errors.New("TTS-движок недоступен"))
				return
			}
			result.Degraded = true
			result.DegradedReason = appendReason(result.DegradedReason, "TTS-движок недоступен")
		} else {
			s.updateJob(jobID, func(j *Job) {
				j.Status = StatusSynthesizing
				j.Stage = "Синтез голоса"
				j.Progress = 62
			})
			progressFn := func(done, total int) {
				if total <= 0 {
					return
				}
				pct := 62 + done*33/total
				if pct > 95 {
					pct = 95
				}
				s.updateJob(jobID, func(j *Job) {
					j.Progress = pct
				})
			}
			timeline, err := tts.BuildVoiceTimeline(ctx, comp.Synthesizer, outDoc.Cues, tts.TimelineOptions{
				Voice:         req.Voice,
				Speed:         req.Speed,
				TotalDuration: time.Duration(req.DurationSeconds * float64(time.Second)),
				Progress:      progressFn,
			})
			if err != nil {
				if req.Mode == ModeVoice {
					fail(fmt.Errorf("синтез голоса: %w", err))
					return
				}
				result.Degraded = true
				result.DegradedReason = appendReason(result.DegradedReason, "озвучка недоступна: "+err.Error())
			} else {
				audioName := "voice.ru.wav"
				if err := writeJobFile(jobID, audioName, timeline.WAV, jobDir); err != nil {
					if req.Mode == ModeVoice {
						fail(fmt.Errorf("не удалось сохранить аудио: %w", err))
						return
					}
					result.Degraded = true
					result.DegradedReason = appendReason(result.DegradedReason, "не удалось сохранить аудио")
				} else {
					result.AudioURL = fileURL(jobID, audioName)
					result.AudioFormat = "wav"
					result.Voice = req.Voice
					result.Speed = req.Speed
					result.DurationSeconds = timeline.DurationSeconds
				}
			}
		}
	}

	// 6. Complete.
	s.updateJob(jobID, func(j *Job) {
		j.Status = StatusDone
		j.Stage = "Готово"
		j.Progress = 100
		j.Error = ""
		j.Result = result
	})
	s.persistJob(jobID)
}

func appendReason(existing, addition string) string {
	if existing == "" {
		return addition
	}
	return existing + "; " + addition
}

func defaultSubtitleExt(format string) string {
	if format == "" {
		return "srt"
	}
	return format
}

func subtitleExt(f subtitles.Format) string {
	switch f {
	case subtitles.FormatVTT:
		return "vtt"
	case subtitles.FormatASS:
		return "ass"
	default:
		return "srt"
	}
}

func filenameFromURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	name := path.Base(parsed.Path)
	if name == "." || name == "/" {
		return ""
	}
	return name
}

// GetJob returns a job by ID (from memory or persisted storage).
func (s *Service) GetJob(id string) (*Job, bool) {
	id = strings.TrimSpace(id)
	if !jobIDRe.MatchString(id) {
		return nil, false
	}
	s.jobsMu.Lock()
	if job, ok := s.jobs[id]; ok {
		copied := cloneJob(job)
		s.jobsMu.Unlock()
		return copied, true
	}
	s.jobsMu.Unlock()
	job, ok := s.loadJobFromDisk(id)
	if !ok {
		return nil, false
	}
	s.jobsMu.Lock()
	s.jobs[id] = job
	s.jobsMu.Unlock()
	return cloneJob(job), true
}

var errArtifactNotFound = ErrNotFound

// OpenArtifact returns a produced file for a finished job.
func (s *Service) OpenArtifact(jobID, name string) (*os.File, time.Time, string, error) {
	job, ok := s.GetJob(jobID)
	if !ok || job.Result == nil {
		return nil, time.Time{}, "", errArtifactNotFound
	}
	if !validArtifactName(name) {
		return nil, time.Time{}, "", errArtifactNotFound
	}
	allowed := map[string]string{}
	if job.Result.SubtitleURL != "" {
		base := path.Base(job.Result.SubtitleURL)
		allowed[base] = "text/plain; charset=utf-8"
		if strings.HasSuffix(base, ".vtt") {
			allowed[base] = "text/vtt; charset=utf-8"
		} else if strings.HasSuffix(base, ".ass") {
			allowed[base] = "text/x-ssa; charset=utf-8"
		}
	}
	if job.Result.AudioURL != "" {
		base := path.Base(job.Result.AudioURL)
		allowed[base] = "audio/wav"
	}
	contentType, ok := allowed[name]
	if !ok {
		return nil, time.Time{}, "", errArtifactNotFound
	}
	filePath := filepath.Join(s.jobDir(jobID), name)
	f, err := os.Open(filePath)
	if err != nil {
		return nil, time.Time{}, "", errArtifactNotFound
	}
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		_ = f.Close()
		return nil, time.Time{}, "", errArtifactNotFound
	}
	return f, info.ModTime(), contentType, nil
}

func validArtifactName(name string) bool {
	if name == "" || len(name) > 100 {
		return false
	}
	if strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

// CleanupOldJobs removes persisted jobs older than TTL that are not active.
func (s *Service) CleanupOldJobs() {
	s.mu.RLock()
	ttl := s.comp.JobTTL
	s.mu.RUnlock()
	if ttl <= 0 {
		return
	}
	entries, err := os.ReadDir(s.jobsDir())
	if err != nil {
		return
	}
	cutoff := s.now().Add(-ttl)
	for _, entry := range entries {
		if !entry.IsDir() || !jobIDRe.MatchString(entry.Name()) {
			continue
		}
		id := entry.Name()
		s.jobsMu.Lock()
		active := false
		if job, ok := s.jobs[id]; ok {
			switch job.Status {
			case StatusQueued, StatusSearching, StatusDownloading, StatusTranslating, StatusSynthesizing:
				active = true
			}
		}
		s.jobsMu.Unlock()
		if active {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.RemoveAll(s.jobDir(id))
			s.jobsMu.Lock()
			delete(s.jobs, id)
			s.jobsMu.Unlock()
		}
	}
}

// searchProviders searches subtitles using an explicit component snapshot.
func (s *Service) searchProviders(ctx context.Context, comp Components, q subtitles.Query) ([]subtitles.Candidate, error) {
	if len(comp.Providers) == 0 {
		return nil, errors.New("источники субтитров не настроены")
	}
	type result struct {
		candidates []subtitles.Candidate
		err        error
	}
	results := make([]result, len(comp.Providers))
	group, groupCtx := errgroup.WithContext(ctx)
	for i, provider := range comp.Providers {
		i, provider := i, provider
		group.Go(func() error {
			cands, err := provider.Search(groupCtx, q)
			results[i] = result{candidates: cands, err: err}
			return nil
		})
	}
	_ = group.Wait()
	seen := make(map[string]bool)
	merged := make([]subtitles.Candidate, 0)
	successes := 0
	var firstErr error
	for _, res := range results {
		if res.err != nil {
			if firstErr == nil {
				firstErr = res.err
			}
			continue
		}
		successes++
		for _, c := range res.candidates {
			key := strings.ToLower(c.DownloadURL)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			merged = append(merged, c)
		}
	}
	if successes == 0 {
		if firstErr != nil {
			return nil, fmt.Errorf("источники субтитров недоступны: %v", firstErr)
		}
		return nil, errors.New("источники субтитров недоступны")
	}
	subtitles.SortCandidates(merged)
	if len(merged) > 80 {
		merged = merged[:80]
	}
	return merged, nil
}

func detectLanguage(text string) string {
	cyr, lat := 0, 0
	for _, r := range text {
		if unicode.Is(unicode.Cyrillic, r) {
			cyr++
		} else if unicode.Is(unicode.Latin, r) {
			lat++
		}
	}
	total := cyr + lat
	if total == 0 {
		return ""
	}
	if cyr*100 >= total*40 {
		return "ru"
	}
	if lat*100 >= total*60 {
		return "en"
	}
	return ""
}
