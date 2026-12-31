package subtitles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/thodstein/omnicinema/backend/internal/transport"
)

const opensubtitlesRestDefaultID = "opensubtitles_rest"

// OpenSubtitlesRestOptions configures the legacy OpenSubtitles REST provider
// (rest.opensubtitles.org): GET /search/imdbid-{id}[/season-{s}/episode-{e}]/
// sublanguageid-rus,eng returns a JSON array of subtitle entries.
type OpenSubtitlesRestOptions struct {
	ID           string
	BaseURL      string
	HTTPClient   *http.Client
	AllowPrivate bool
	MaxBodyBytes int64
}

// OpenSubtitlesRESTProvider queries the legacy OpenSubtitles REST search API.
type OpenSubtitlesRESTProvider struct {
	id           string
	baseURL      string
	httpClient   *http.Client
	allowPrivate bool
	maxBodyBytes int64
}

var _ Provider = (*OpenSubtitlesRESTProvider)(nil)

type opensubtitlesRestItem struct {
	IDSubtitleFile   string `json:"IDSubtitleFile"`
	SubFileName      string `json:"SubFileName"`
	SubLanguageID    string `json:"SubLanguageID"`
	LanguageName     string `json:"LanguageName"`
	SubFormat        string `json:"SubFormat"`
	SubEncoding      string `json:"SubEncoding"`
	SubDownloadLink  string `json:"SubDownloadLink"`
	MovieReleaseName string `json:"MovieReleaseName"`
	MovieName        string `json:"MovieName"`
	SeriesSeason     string `json:"SeriesSeason"`
	SeriesEpisode    string `json:"SeriesEpisode"`
	SubSize          string `json:"SubSize"`
}

// NewOpenSubtitlesREST validates options and builds a provider.
func NewOpenSubtitlesREST(opts OpenSubtitlesRestOptions) (*OpenSubtitlesRESTProvider, error) {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = opensubtitlesRestDefaultID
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
	return &OpenSubtitlesRESTProvider{
		id:           id,
		baseURL:      baseURL,
		httpClient:   client,
		allowPrivate: opts.AllowPrivate,
		maxBodyBytes: maxBody,
	}, nil
}

// ID implements Provider.
func (p *OpenSubtitlesRESTProvider) ID() string { return p.id }

// Search implements Provider.
func (p *OpenSubtitlesRESTProvider) Search(ctx context.Context, q Query) ([]Candidate, error) {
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
		path = fmt.Sprintf("/search/imdbid-%s/season-%d/episode-%d/sublanguageid-rus,eng", imdb, q.Season, q.Episode)
	default:
		path = fmt.Sprintf("/search/imdbid-%s/sublanguageid-rus,eng", imdb)
	}
	reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, p.baseURL+path, nil)
	if err != nil {
		return nil, fmt.Errorf("субтитры %s: запрос: %w", p.id, transport.SafeNetworkError(err))
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	req.Header.Set("X-User-Agent", "OmniCinema Hub v1.0")
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("субтитры %s: сеть: %w", p.id, transport.SafeNetworkError(err))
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
	var items []opensubtitlesRestItem
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, fmt.Errorf("субтитры %s: некорректный JSON: %w", p.id, err)
	}
	candidates := make([]Candidate, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		downloadURL := strings.TrimSpace(item.SubDownloadLink)
		if downloadURL == "" || validateRemoteURL(downloadURL, p.allowPrivate) != nil {
			continue
		}
		langRaw := strings.TrimSpace(item.SubLanguageID)
		lang := NormalizeLanguage(langRaw)
		if lang == "" {
			lang = restLanguageFromName(item.LanguageName)
		}
		if lang == "" {
			lang = "und"
		}
		fileName := strings.TrimSpace(item.SubFileName)
		release := strings.TrimSpace(item.MovieReleaseName)
		if release == "" {
			release = strings.TrimSpace(item.MovieName)
		}
		id := strings.TrimSpace(item.IDSubtitleFile)
		if id == "" {
			id = fileName
		}
		if id == "" {
			continue
		}
		key := lang + "|" + strings.ToLower(fileName) + "|" + strings.ToLower(release)
		if seen[key] {
			continue
		}
		seen[key] = true
		c := Candidate{
			ID:            p.id + ":" + id,
			Source:        p.id,
			Language:      lang,
			LanguageRaw:   strings.TrimSpace(item.LanguageName),
			LanguageName:  LanguageLabel(lang),
			ReleaseName:   release,
			FileName:      fileName,
			ReleaseFormat: strings.TrimSpace(item.SubFormat),
			Encoding:      strings.TrimSpace(item.SubEncoding),
			DownloadURL:   downloadURL,
			Season:        parseRestInt(item.SeriesSeason),
			Episode:       parseRestInt(item.SeriesEpisode),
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

// restLanguageFromName maps OpenSubtitles display names to short language
// codes when SubLanguageID is missing or unrecognized.
func restLanguageFromName(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "russian":
		return "ru"
	case "english":
		return "en"
	case "ukrainian":
		return "uk"
	case "german":
		return "de"
	case "french":
		return "fr"
	case "spanish":
		return "es"
	case "italian":
		return "it"
	case "portuguese":
		return "pt"
	case "polish":
		return "pl"
	case "turkish":
		return "tr"
	case "japanese":
		return "ja"
	case "korean":
		return "ko"
	case "chinese":
		return "zh"
	case "arabic":
		return "ar"
	case "hebrew":
		return "he"
	case "czech":
		return "cs"
	case "dutch":
		return "nl"
	case "swedish":
		return "sv"
	default:
		return ""
	}
}

// parseRestInt parses a numeric string from the legacy REST API into a
// non-negative int (missing/invalid values become 0).
func parseRestInt(raw string) int {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || value < 0 {
		return 0
	}
	return value
}
