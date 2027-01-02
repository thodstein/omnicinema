// Адаптировано из LavX/bazarr-provider-catalog (providers/gestdown/provider.py,
// MIT): публичный API Subvault (ранее Gestdown) api.subvault.tv —
// /shows/external/tvdb/{id} | /shows/search/{query} и
// /subtitles/get/{show}/{season}/{episode}/{language}.
package subtitles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	subvaultDefaultID        = "subvault"
	subvaultDefaultMaxBody   = 8 << 20
	subvaultDefaultRetryWait = 500 * time.Millisecond
	subvaultMaxShows         = 3
	subvaultMaxResults       = 80
)

// SubvaultOptions configures the Subvault (Addic7ed catalog) JSON API provider.
type SubvaultOptions struct {
	ID               string
	BaseURL          string
	HTTPClient       *http.Client
	AllowPrivate     bool
	MaxBodyBytes     int64
	LockedRetryDelay time.Duration
	UserAgent        string
}

// SubvaultProvider queries api.subvault.tv for episode subtitles by TVDB id or
// show title search.
type SubvaultProvider struct {
	id               string
	baseURL          string
	httpClient       *http.Client
	allowPrivate     bool
	maxBodyBytes     int64
	lockedRetryDelay time.Duration
	userAgent        string
}

var _ Provider = (*SubvaultProvider)(nil)
var _ CandidateDownloader = (*SubvaultProvider)(nil)

var subvaultLanguageNames = map[string]string{
	"ar": "Arabic",
	"az": "Azerbaijani",
	"bn": "Bengali",
	"bs": "Bosnian",
	"bg": "Bulgarian",
	"ca": "Català",
	"cs": "Czech",
	"da": "Danish",
	"de": "German",
	"el": "Greek",
	"en": "English",
	"eu": "Euskera",
	"fa": "Persian",
	"fi": "Finnish",
	"fr": "French",
	"gl": "Galego",
	"he": "Hebrew",
	"hr": "Croatian",
	"hu": "Hungarian",
	"hy": "Armenian",
	"id": "Indonesian",
	"it": "Italian",
	"ja": "Japanese",
	"ko": "Korean",
	"mk": "Macedonian",
	"ms": "Malay",
	"nl": "Dutch",
	"no": "Norwegian",
	"pl": "Polish",
	"pt": "Portuguese",
	"ro": "Romanian",
	"ru": "Russian",
	"sk": "Slovak",
	"sl": "Slovenian",
	"es": "Spanish",
	"sq": "Albanian",
	"sr": "Serbian",
	"sv": "Swedish",
	"th": "Thai",
	"tr": "Turkish",
	"uk": "Ukrainian",
	"vi": "Vietnamese",
	"zh": "Chinese (Simplified)",
}

var subvaultNoEpisodeTitle = map[string]bool{
	"": true, "n/a": true, "na": true, "unknown": true, "tbd": true, "tba": true, "-": true,
}

var (
	subvaultEpisodeMarkerRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s0*\d{1,2}[\s._-]*e0*\d{1,3}`)
	subvaultNxNNMarkerRe    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])\d{1,2}x0*\d{1,3}(?:[^a-z0-9]|$)`)
)

type subvaultShow struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	TVDBID *int   `json:"tvDbId"`
	TMDBID *int   `json:"tmdbId"`
	Slug   string `json:"slug"`
}

type subvaultShowLookup struct {
	Shows []subvaultShow `json:"shows"`
}

type subvaultSubtitleItem struct {
	SubtitleID      string   `json:"subtitleId"`
	Version         string   `json:"version"`
	Completed       bool     `json:"completed"`
	HearingImpaired bool     `json:"hearingImpaired"`
	Corrected       bool     `json:"corrected"`
	HD              bool     `json:"hd"`
	DownloadURI     string   `json:"downloadUri"`
	Language        string   `json:"language"`
	Discovered      string   `json:"discovered"`
	DownloadCount   int      `json:"downloadCount"`
	Source          string   `json:"source"`
	Qualities       []string `json:"qualities"`
}

type subvaultEpisodeInfo struct {
	Season *int   `json:"season"`
	Number *int   `json:"number"`
	Title  string `json:"title"`
	Show   string `json:"show"`
}

type subvaultSubtitlesResponse struct {
	MatchingSubtitles []subvaultSubtitleItem `json:"matchingSubtitles"`
	Episode           *subvaultEpisodeInfo   `json:"episode"`
}

// NewSubvaultProvider validates options and builds the provider.
func NewSubvaultProvider(opts SubvaultOptions) (*SubvaultProvider, error) {
	id := strings.TrimSpace(opts.ID)
	if id == "" {
		id = subvaultDefaultID
	}
	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if baseURL == "" {
		return nil, errors.New("провайдер субтитров: base_url не задан")
	}
	if err := validateRemoteURL(baseURL, opts.AllowPrivate); err != nil {
		return nil, fmt.Errorf("провайдер субтитров %s: %w", id, err)
	}
	maxBody := opts.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = subvaultDefaultMaxBody
	}
	retryDelay := opts.LockedRetryDelay
	if retryDelay <= 0 {
		retryDelay = subvaultDefaultRetryWait
	} else if retryDelay > 5*time.Second {
		retryDelay = 5 * time.Second
	}
	userAgent := strings.TrimSpace(opts.UserAgent)
	if userAgent == "" {
		userAgent = providerUserAgent
	}
	return &SubvaultProvider{
		id:               id,
		baseURL:          baseURL,
		httpClient:       newProviderClient(opts.HTTPClient, opts.AllowPrivate),
		allowPrivate:     opts.AllowPrivate,
		maxBodyBytes:     maxBody,
		lockedRetryDelay: retryDelay,
		userAgent:        userAgent,
	}, nil
}

// ID implements Provider.
func (p *SubvaultProvider) ID() string { return p.id }

// Search implements Provider. Subvault serves TV episode subtitles only.
func (p *SubvaultProvider) Search(ctx context.Context, q Query) ([]Candidate, error) {
	if q.Season <= 0 || q.Episode <= 0 {
		return []Candidate{}, nil
	}
	langCode := NormalizeLanguage(q.Language)
	if langCode == "" {
		langCode = "ru"
	}
	languageName, ok := subvaultLanguageNames[langCode]
	if !ok {
		return []Candidate{}, nil
	}
	title := firstNonEmpty(q.Title, q.OriginalTitle)
	if q.TVDBID <= 0 && title == "" {
		return []Candidate{}, nil
	}
	shows, err := p.lookupShows(ctx, q, title)
	if err != nil {
		return nil, err
	}
	if len(shows) == 0 {
		return []Candidate{}, nil
	}
	if len(shows) > subvaultMaxShows {
		shows = shows[:subvaultMaxShows]
	}
	var candidates []Candidate
	seen := map[string]bool{}
	var firstErr error
	successes := 0
	for _, show := range shows {
		if strings.TrimSpace(show.ID) == "" {
			continue
		}
		subURL := p.baseURL + "/subtitles/get/" + url.PathEscape(show.ID) + "/" +
			fmt.Sprintf("%d/%d", q.Season, q.Episode) + "/" + url.PathEscape(languageName)
		resp, getErr := p.getWithLockedRetry(ctx, subURL, p.maxBodyBytes, 20*time.Second)
		if getErr != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("субтитры %s: %w", p.id, getErr)
			}
			continue
		}
		if resp.StatusCode == http.StatusLocked {
			// Persistent 423 from Subvault's lock queue: answer empty rather
			// than failing the whole localization search.
			successes++
			continue
		}
		if resp.StatusCode == http.StatusNotFound {
			successes++
			continue
		}
		if resp.StatusCode != http.StatusOK {
			if firstErr == nil {
				firstErr = fmt.Errorf("субтитры %s: HTTP %d", p.id, resp.StatusCode)
			}
			continue
		}
		successes++
		var payload subvaultSubtitlesResponse
		if err := json.Unmarshal(resp.Body, &payload); err != nil {
			return nil, fmt.Errorf("субтитры %s: некорректный JSON: %w", p.id, err)
		}
		if payload.Episode != nil {
			if payload.Episode.Season != nil && *payload.Episode.Season != q.Season {
				continue
			}
			if payload.Episode.Number != nil && *payload.Episode.Number != q.Episode {
				continue
			}
			episodeTitle := strings.ToLower(strings.TrimSpace(payload.Episode.Title))
			if subvaultNoEpisodeTitle[episodeTitle] {
				// The API echoes the requested slot with "N/A" when the
				// episode is unknown; its payload is not episode-confirmed.
				continue
			}
		}
		showName := firstNonEmpty(show.Name, payload.Episode.ShowName(), title)
		for _, item := range payload.MatchingSubtitles {
			if !item.Completed {
				continue
			}
			subtitleID := strings.TrimSpace(item.SubtitleID)
			downloadURI := strings.TrimSpace(item.DownloadURI)
			if subtitleID == "" || downloadURI == "" {
				continue
			}
			downloadURL, resolveErr := resolveProviderURL(p.baseURL+"/", downloadURI)
			if resolveErr != nil {
				continue
			}
			if validateRemoteURL(downloadURL, p.allowPrivate) != nil {
				continue
			}
			if !sameHost(downloadURL, p.baseURL) {
				continue
			}
			key := subtitleID + "|" + langCode
			if seen[key] {
				continue
			}
			seen[key] = true
			releaseName := formatSubvaultRelease(item.Version, showName, q.Season, q.Episode, subtitleID)
			languageRaw := firstNonEmpty(item.Language, languageName)
			candidate := Candidate{
				ID:            p.id + ":" + subtitleID + ":" + langCode,
				Source:        p.id,
				Language:      langCode,
				LanguageRaw:   languageRaw,
				LanguageName:  LanguageLabel(langCode),
				ReleaseName:   releaseName,
				FileName:      fmt.Sprintf("subvault.%s.srt", subtitleID),
				ReleaseFormat: "srt",
				Encoding:      "UTF-8",
				DownloadURL:   downloadURL,
				Season:        q.Season,
				Episode:       q.Episode,
				DownloadCount: item.DownloadCount,
			}
			candidate.score = candidateScore(candidate)
			candidates = append(candidates, candidate)
		}
	}
	if successes == 0 && firstErr != nil {
		return nil, firstErr
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].DownloadCount != candidates[j].DownloadCount {
			return candidates[i].DownloadCount > candidates[j].DownloadCount
		}
		if candidates[i].ReleaseName != candidates[j].ReleaseName {
			return candidates[i].ReleaseName < candidates[j].ReleaseName
		}
		return candidates[i].ID < candidates[j].ID
	})
	if len(candidates) > subvaultMaxResults {
		candidates = candidates[:subvaultMaxResults]
	}
	if candidates == nil {
		candidates = []Candidate{}
	}
	return candidates, nil
}

// ShowName returns the episode's show name when present.
func (e *subvaultEpisodeInfo) ShowName() string {
	if e == nil {
		return ""
	}
	return strings.TrimSpace(e.Show)
}

func (p *SubvaultProvider) lookupShows(ctx context.Context, q Query, title string) ([]subvaultShow, error) {
	var lookupURL string
	if q.TVDBID > 0 {
		lookupURL = fmt.Sprintf("%s/shows/external/tvdb/%d", p.baseURL, q.TVDBID)
	} else {
		lookupURL = p.baseURL + "/shows/search/" + url.PathEscape(strings.TrimSpace(title))
	}
	resp, err := p.getWithLockedRetry(ctx, lookupURL, p.maxBodyBytes, 20*time.Second)
	if err != nil {
		return nil, fmt.Errorf("субтитры %s: поиск сериала: %w", p.id, err)
	}
	if resp.StatusCode == http.StatusLocked {
		return nil, nil
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("субтитры %s: HTTP %d", p.id, resp.StatusCode)
	}
	var payload subvaultShowLookup
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("субтитры %s: некорректный JSON: %w", p.id, err)
	}
	shows := make([]subvaultShow, 0, len(payload.Shows))
	for _, show := range payload.Shows {
		if strings.TrimSpace(show.ID) == "" {
			continue
		}
		if q.TVDBID > 0 && show.TVDBID != nil && *show.TVDBID != q.TVDBID {
			continue
		}
		shows = append(shows, show)
	}
	if len(shows) <= 1 || strings.TrimSpace(title) == "" {
		return shows, nil
	}
	type scored struct {
		show  subvaultShow
		score float64
		index int
	}
	ranked := make([]scored, len(shows))
	for i, show := range shows {
		ranked[i] = scored{show: show, score: ReleaseNameSimilarity(title, show.Name), index: i}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].index < ranked[j].index
	})
	out := make([]subvaultShow, len(ranked))
	for i := range ranked {
		out[i] = ranked[i].show
	}
	return out, nil
}

// getWithLockedRetry performs a bounded GET and retries once when Subvault
// answers HTTP 423 (temporary processing lock).
func (p *SubvaultProvider) getWithLockedRetry(ctx context.Context, rawURL string, maxBytes int64, timeout time.Duration) (*providerResponse, error) {
	for attempt := 0; attempt < 2; attempt++ {
		resp, err := doProviderRequest(ctx, p.httpClient, providerRequest{
			URL: rawURL,
			Headers: map[string]string{
				"Accept": "application/json",
			},
			MaxBytes:  maxBytes,
			UserAgent: p.userAgent,
			Timeout:   timeout,
		})
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusLocked && attempt == 0 {
			if err := waitForRetry(ctx, p.lockedRetryDelay); err != nil {
				return nil, err
			}
			continue
		}
		return resp, nil
	}
	return &providerResponse{StatusCode: http.StatusLocked}, nil
}

// DownloadCandidate implements CandidateDownloader for Subvault's same-origin
// /subtitles/download/{id} endpoint.
func (p *SubvaultProvider) DownloadCandidate(ctx context.Context, candidate Candidate, allowPrivate bool, maxBytes int64) ([]byte, error) {
	_ = allowPrivate
	rawURL := strings.TrimSpace(candidate.DownloadURL)
	if err := validateRemoteURL(rawURL, p.allowPrivate); err != nil {
		return nil, fmt.Errorf("субтитры %s: %w", p.id, err)
	}
	if !sameHost(rawURL, p.baseURL) {
		return nil, fmt.Errorf("субтитры %s: ссылка скачивания вне домена API", p.id)
	}
	limit := subtitleDownloadLimit(maxBytes)
	resp, err := p.getWithLockedRetry(ctx, rawURL, limit, 35*time.Second)
	if err != nil {
		return nil, fmt.Errorf("субтитры %s: загрузка: %w", p.id, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("субтитры %s: загрузка HTTP %d", p.id, resp.StatusCode)
	}
	if len(resp.Body) == 0 {
		return nil, fmt.Errorf("субтитры %s: пустой файл субтитров", p.id)
	}
	if int64(len(resp.Body)) > limit {
		return nil, fmt.Errorf("субтитры %s: файл больше лимита %d байт", p.id, limit)
	}
	return resp.Body, nil
}

// formatSubvaultRelease turns bare Addic7ed version tags ("LOL", "DVDRip
// ORPHEUS") into scene-style release names carrying the episode marker, while
// leaving tags that already name the episode untouched.
func formatSubvaultRelease(version, showName string, season, episode int, fallback string) string {
	parts := make([]string, 0, 2)
	for _, raw := range strings.Split(version, ",") {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		lower := strings.ToLower(item)
		if subvaultEpisodeMarkerRe.MatchString(lower) || subvaultNxNNMarkerRe.MatchString(lower) ||
			strings.Contains(lower, strings.ToLower(strings.TrimSpace(showName))) && showName != "" {
			parts = append(parts, item)
			continue
		}
		marker := fmt.Sprintf("S%02dE%02d", season, episode)
		tag := strings.ReplaceAll(item, " ", ".")
		show := strings.ReplaceAll(strings.TrimSpace(showName), " ", ".")
		if show != "" {
			parts = append(parts, show+"."+marker+"."+tag)
		} else {
			parts = append(parts, marker+"."+tag)
		}
	}
	if len(parts) == 0 {
		return strings.TrimSpace(fallback)
	}
	return strings.Join(parts, " / ")
}
