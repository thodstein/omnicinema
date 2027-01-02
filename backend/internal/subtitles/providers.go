package subtitles

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Query describes a subtitle lookup request.
type Query struct {
	IMDBID  string
	Title   string
	Year    int
	Season  int
	Episode int

	// Optional hints for providers that do not rely on IMDb ids or need media
	// fingerprints / language preferences.
	OriginalTitle string
	ReleaseName   string
	Language      string
	VideoHash     string
	FileSize      int64
	TVDBID        int
}

// Candidate is a subtitle search result from a provider.
type Candidate struct {
	ID            string `json:"id"`
	Source        string `json:"source"`
	Language      string `json:"language"`
	LanguageRaw   string `json:"language_raw,omitempty"`
	LanguageName  string `json:"language_label"`
	ReleaseName   string `json:"release_name,omitempty"`
	FileName      string `json:"file_name,omitempty"`
	ReleaseGroup  string `json:"release_group,omitempty"`
	ReleaseFormat string `json:"release_format,omitempty"`
	Encoding      string `json:"encoding,omitempty"`
	DownloadURL   string `json:"download_url"`
	Season        int    `json:"season,omitempty"`
	Episode       int    `json:"episode,omitempty"`
	// Hash is the media fingerprint the candidate is bound to (e.g. BSPlayer
	// movie hash); used for ranking and deduplication.
	Hash          string `json:"hash,omitempty"`
	DownloadCount int    `json:"download_count,omitempty"`
	Rating        string `json:"rating,omitempty"`
	score         int
}

// Provider searches for subtitles.
type Provider interface {
	ID() string
	Search(ctx context.Context, q Query) ([]Candidate, error)
}

// CandidateDownloader is optionally implemented by providers whose download
// step needs more than a plain GET on Candidate.DownloadURL (HTML gate pages,
// POST forms, SOAP-specific headers or gzip payloads).
type CandidateDownloader interface {
	DownloadCandidate(ctx context.Context, candidate Candidate, allowPrivate bool, maxBytes int64) ([]byte, error)
}

// DownloadCandidate downloads the selected candidate using the provider that
// produced it when that provider implements CandidateDownloader, otherwise it
// falls back to a guarded DownloadSubtitle GET.
func DownloadCandidate(ctx context.Context, providers []Provider, candidate Candidate, client *http.Client, allowPrivate bool, maxBytes int64) ([]byte, error) {
	source := strings.TrimSpace(candidate.Source)
	if source != "" {
		for _, provider := range providers {
			if provider == nil || provider.ID() != source {
				continue
			}
			if downloader, ok := provider.(CandidateDownloader); ok {
				return downloader.DownloadCandidate(ctx, candidate, allowPrivate, maxBytes)
			}
			break
		}
	}
	return DownloadSubtitle(ctx, client, candidate.DownloadURL, allowPrivate, maxBytes)
}

var imdbPattern = regexp.MustCompile(`^tt\d{5,12}$`)

// StremioOptions configures a Stremio-compatible subtitle addon provider
// (OpenSubtitles v3 and similar addons expose /subtitles/movie/{imdb}.json and
// /subtitles/series/{imdb}:{season}:{episode}.json).
type StremioOptions struct {
	ID           string
	BaseURL      string
	HTTPClient   *http.Client
	AllowPrivate bool
	MaxBodyBytes int64
}

// StremioProvider queries a Stremio subtitle addon.
type StremioProvider struct {
	id           string
	baseURL      string
	httpClient   *http.Client
	allowPrivate bool
	maxBodyBytes int64
}

var _ Provider = (*StremioProvider)(nil)

// NewStremioProvider validates options and builds a provider.
func NewStremioProvider(opts StremioOptions) (*StremioProvider, error) {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = "stremio_addon"
	}
	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if baseURL == "" {
		return nil, errors.New("провайдер субтитров: base_url не задан")
	}
	if err := validateRemoteURL(baseURL, opts.AllowPrivate); err != nil {
		return nil, fmt.Errorf("провайдер субтитров %s: %w", id, err)
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 25 * time.Second}
	}
	maxBody := opts.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = 4 << 20
	}
	return &StremioProvider{
		id:           id,
		baseURL:      baseURL,
		httpClient:   client,
		allowPrivate: opts.AllowPrivate,
		maxBodyBytes: maxBody,
	}, nil
}

// ID implements Provider.
func (p *StremioProvider) ID() string { return p.id }

// Search implements Provider.
func (p *StremioProvider) Search(ctx context.Context, q Query) ([]Candidate, error) {
	imdb := strings.TrimSpace(strings.ToLower(q.IMDBID))
	if !imdbPattern.MatchString(imdb) {
		return nil, errors.New("для поиска субтитров требуется корректный imdb_id (tt...)")
	}
	var path string
	switch {
	case q.Season > 0 || q.Episode > 0:
		if q.Season <= 0 || q.Episode <= 0 {
			return nil, errors.New("для сериала нужны season и episode")
		}
		path = fmt.Sprintf("/subtitles/series/%s:%d:%d.json", imdb, q.Season, q.Episode)
	default:
		path = fmt.Sprintf("/subtitles/movie/%s.json", imdb)
	}
	reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, p.baseURL+path, nil)
	if err != nil {
		return nil, fmt.Errorf("субтитры %s: запрос: %w", p.id, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("субтитры %s: сеть: %w", p.id, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("субтитры %s: HTTP %d", p.id, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, p.maxBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("субтитры %s: чтение ответа: %w", p.id, err)
	}
	if int64(len(body)) > p.maxBodyBytes {
		return nil, fmt.Errorf("субтитры %s: ответ больше лимита %d байт", p.id, p.maxBodyBytes)
	}
	var payload struct {
		Subtitles []struct {
			ID               string `json:"id"`
			URL              string `json:"url"`
			Lang             string `json:"lang"`
			SubEncoding      string `json:"SubEncoding"`
			SubtitleFileName string `json:"subtitleFileName"`
			MovieReleaseName string `json:"movieReleaseName"`
			ReleaseGroup     string `json:"releaseGroup"`
			ReleaseFormat    string `json:"releaseFormat"`
			Season           int    `json:"season"`
			Episode          int    `json:"episode"`
		} `json:"subtitles"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("субтитры %s: некорректный JSON: %w", p.id, err)
	}
	candidates := make([]Candidate, 0, len(payload.Subtitles))
	seen := make(map[string]bool)
	for _, item := range payload.Subtitles {
		downloadURL := strings.TrimSpace(item.URL)
		if downloadURL == "" || validateRemoteURL(downloadURL, p.allowPrivate) != nil {
			continue
		}
		lang := NormalizeLanguage(item.Lang)
		if lang == "" {
			lang = "und"
		}
		fileName := strings.TrimSpace(item.SubtitleFileName)
		release := strings.TrimSpace(item.MovieReleaseName)
		if release == "" {
			release = strings.TrimSpace(item.ReleaseGroup)
		}
		key := lang + "|" + strings.ToLower(fileName) + "|" + strings.ToLower(release)
		if seen[key] {
			continue
		}
		seen[key] = true
		id := strings.TrimSpace(item.ID)
		if id == "" {
			id = fileName
		}
		c := Candidate{
			ID:            p.id + ":" + id,
			Source:        p.id,
			Language:      lang,
			LanguageRaw:   strings.TrimSpace(item.Lang),
			LanguageName:  LanguageLabel(lang),
			ReleaseName:   release,
			FileName:      fileName,
			ReleaseGroup:  strings.TrimSpace(item.ReleaseGroup),
			ReleaseFormat: strings.TrimSpace(item.ReleaseFormat),
			Encoding:      strings.TrimSpace(item.SubEncoding),
			DownloadURL:   downloadURL,
			Season:        item.Season,
			Episode:       item.Episode,
		}
		c.score = candidateScore(c)
		candidates = append(candidates, c)
	}
	SortCandidates(candidates)
	if len(candidates) > 80 {
		candidates = candidates[:80]
	}
	return candidates, nil
}

func candidateScore(c Candidate) int {
	score := 0
	switch c.Language {
	case "ru":
		score += 1000
	case "en":
		score += 500
	case "und":
		score += 100
	default:
		score += 300
	}
	enc := strings.ToLower(c.Encoding)
	if strings.Contains(enc, "utf") {
		score += 30
	}
	if strings.Contains(strings.ToLower(c.ReleaseFormat), "bluray") {
		score += 10
	}
	return score
}

// SortCandidates orders candidates by language preference (Russian first, then
// English), encoding quality and name for deterministic output.
func SortCandidates(candidates []Candidate) {
	sort.SliceStable(candidates, func(i, j int) bool {
		si, sj := candidateScore(candidates[i]), candidateScore(candidates[j])
		if si != sj {
			return si > sj
		}
		if candidates[i].Language != candidates[j].Language {
			return candidates[i].Language < candidates[j].Language
		}
		if candidates[i].ReleaseName != candidates[j].ReleaseName {
			return candidates[i].ReleaseName < candidates[j].ReleaseName
		}
		return candidates[i].FileName < candidates[j].FileName
	})
}

// PickBest selects the best candidate for translation: prefer a Russian
// subtitle if present, otherwise English, otherwise the highest ranked.
func PickBest(candidates []Candidate, preferLang string) (Candidate, bool) {
	if len(candidates) == 0 {
		return Candidate{}, false
	}
	prefer := NormalizeLanguage(preferLang)
	if prefer != "" {
		for _, c := range candidates {
			if c.Language == prefer {
				return c, true
			}
		}
	}
	for _, c := range candidates {
		if c.Language == "ru" {
			return c, true
		}
	}
	for _, c := range candidates {
		if c.Language == "en" {
			return c, true
		}
	}
	return candidates[0], true
}

// DownloadSubtitle fetches a subtitle file with strict URL/size checks.
func DownloadSubtitle(ctx context.Context, client *http.Client, rawURL string, allowPrivate bool, maxBytes int64) ([]byte, error) {
	if err := validateRemoteURL(rawURL, allowPrivate); err != nil {
		return nil, err
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	if maxBytes <= 0 {
		maxBytes = 5 << 20
	}
	reqCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("субтитры: запрос: %w", err)
	}
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	req.Header.Set("Accept", "text/plain, */*;q=0.5")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("субтитры: загрузка: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("субтитры: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("субтитры: чтение: %w", err)
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("субтитры: файл больше лимита %d байт", maxBytes)
	}
	// OpenSubtitles download links serve raw gzip archives without the
	// Content-Encoding header, so transparent HTTP decompression does not kick
	// in. Detect the gzip magic bytes and unpack within the same size budget.
	if len(body) >= 2 && body[0] == 0x1f && body[1] == 0x8b {
		unpacked, err := gunzipLimited(body, maxBytes)
		if err != nil {
			return nil, err
		}
		body = unpacked
	}
	// Some providers (subf2m, fansubs, ZIP mirrors) ship SRT files inside a
	// ZIP archive. Unpack one bounded subtitle member (max 4 MiB or the
	// caller budget, whichever is lower) without path traversal or zip bombs.
	if isZipArchive(body) {
		content, _, err := ExtractSubtitleFromZip(body, ZipSelectOptions{MaxBytes: maxBytes})
		if err != nil {
			return nil, fmt.Errorf("субтитры: распаковка ZIP: %w", err)
		}
		body = content
	}
	if len(body) == 0 {
		return nil, errors.New("субтитры: пустой файл")
	}
	return body, nil
}

// gunzipLimited decompresses raw gzip data enforcing maxBytes on the
// decompressed payload.
func gunzipLimited(data []byte, maxBytes int64) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("субтитры: распаковка gzip: %w", err)
	}
	defer reader.Close()
	out, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("субтитры: распаковка gzip: %w", err)
	}
	if int64(len(out)) > maxBytes {
		return nil, fmt.Errorf("субтитры: файл больше лимита %d байт", maxBytes)
	}
	return out, nil
}

// ValidateRemoteURL exposes the scheme/credential/private-host checks for
// callers that need early validation (e.g. localization job creation).
func ValidateRemoteURL(raw string, allowPrivate bool) error {
	return validateRemoteURL(raw, allowPrivate)
}

// validateRemoteURL performs scheme/credential checks and rejects local or
// private hosts unless allowPrivate is explicitly enabled (tests only).
func validateRemoteURL(raw string, allowPrivate bool) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errors.New("пустой URL")
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return errors.New("URL должен быть http(s)")
	}
	if parsed.User != nil {
		return errors.New("URL с учётными данными запрещён")
	}
	if allowPrivate {
		return nil
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "" {
		return errors.New("URL без хоста")
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") {
		return errors.New("локальный хост запрещён")
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast()) {
		return errors.New("приватный IP запрещён")
	}
	if !strings.Contains(host, ".") {
		return errors.New("односложный хост запрещён")
	}
	return nil
}
